package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func raw(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
func goodResolve(context.Context, string) ([]net.IPAddr, error) {
	return []net.IPAddr{{IP: net.ParseIP("8.8.8.8")}}, nil
}
func keyJSON() []byte {
	return raw(map[string]string{"type": "factory", "api_key": "fk-" + "local-mock-only"})
}
func allLimits(standard, core float64, end any) []byte {
	pool := func(n float64) any {
		return map[string]any{"fiveHour": map[string]any{"usedPercent": n, "windowEnd": end}, "weekly": map[string]any{"usedPercent": n, "windowEnd": end}, "monthly": map[string]any{"usedPercent": n, "windowEnd": end}}
	}
	return raw(map[string]any{"limits": map[string]any{"standard": pool(standard), "core": pool(core)}, "extraUsageBalanceCents": 1234, "extraUsageAllowed": true})
}
func request(model string) Request {
	return Request{ExecutorRequest: pluginapi.ExecutorRequest{AuthID: "account.json", Model: model, Format: "openai", SourceFormat: "openai", StorageJSON: keyJSON(), Payload: []byte(`{"messages":[{"role":"system","content":"Preserve exact user instructions"},{"role":"user","content":"hello"}],"tools":[{"type":"function","function":{"name":"weather","description":"get weather","parameters":{"type":"object","properties":{"city":{"type":"string"}}}}}],"max_tokens":1000,"temperature":0.2}`)}}
}

type mockBridge struct {
	t      *testing.T
	s      *httptest.Server
	mu     sync.Mutex
	stream map[string][]byte
	next   int
	out    [][]byte
	ended  chan map[string]any
}

func bridge(t *testing.T, handler http.HandlerFunc) (*Service, *mockBridge) {
	m := &mockBridge{t: t, s: httptest.NewServer(handler), stream: map[string][]byte{}, ended: make(chan map[string]any, 10)}
	t.Cleanup(m.s.Close)
	s := newService(m.Call)
	s.Policy.Resolve = goodResolve
	return s, m
}
func (m *mockBridge) Call(method string, v any) (json.RawMessage, error) {
	b := raw(v)
	var p map[string]json.RawMessage
	_ = json.Unmarshal(b, &p)
	str := func(k string) string { var x string; _ = json.Unmarshal(p[k], &x); return x }
	switch method {
	case pluginabi.MethodHostHTTPDo, pluginabi.MethodHostHTTPDoStream:
		target := str("url")
		at := strings.Index(target, "://")
		path := target[at+3:]
		path = path[strings.Index(path, "/"):]
		var body []byte
		_ = json.Unmarshal(p["body"], &body)
		r, e := http.NewRequest(str("method"), m.s.URL+path, strings.NewReader(string(body)))
		if e != nil {
			return nil, e
		}
		_ = json.Unmarshal(p["headers"], &r.Header)
		r.Host = strings.Split(target[at+3:], "/")[0]
		resp, e := m.s.Client().Do(r)
		if e != nil {
			return nil, e
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		if method == pluginabi.MethodHostHTTPDo {
			return raw(pluginapi.HTTPResponse{StatusCode: resp.StatusCode, Headers: resp.Header, Body: data}), nil
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		m.next++
		id := fmt.Sprint(m.next)
		m.stream[id] = data
		return raw(map[string]any{"status_code": resp.StatusCode, "headers": resp.Header, "stream_id": id}), nil
	case pluginabi.MethodHostHTTPStreamRead:
		m.mu.Lock()
		defer m.mu.Unlock()
		id := str("stream_id")
		b := m.stream[id]
		if len(b) == 0 {
			return raw(readChunk{Done: true}), nil
		}
		n := 7
		if len(b) < n {
			n = len(b)
		}
		m.stream[id] = b[n:]
		return raw(readChunk{Payload: b[:n]}), nil
	case pluginabi.MethodHostHTTPStreamClose:
		m.mu.Lock()
		delete(m.stream, str("stream_id"))
		m.mu.Unlock()
		return raw(map[string]any{}), nil
	case pluginabi.MethodHostStreamEmit:
		var out []byte
		_ = json.Unmarshal(p["payload"], &out)
		m.mu.Lock()
		m.out = append(m.out, out)
		m.mu.Unlock()
		return raw(map[string]any{}), nil
	case pluginabi.MethodHostStreamClose:
		var obj map[string]any
		_ = json.Unmarshal(b, &obj)
		m.ended <- obj
		return raw(map[string]any{}), nil
	}
	return nil, fmt.Errorf("unsupported mock RPC %s", method)
}
func basicHandler(t *testing.T, serve func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Factory-Org-Id") != "" {
			t.Error("key sent org header")
		}
		if r.Header.Get("Authorization") != "Bearer fk-local-mock-only" {
			t.Error("missing key header")
		}
		switch r.URL.Path {
		case "/api/cli/whoami":
			_, _ = io.WriteString(w, `{"region":"eu","premBaseHostV2":"tenant.factory.ai"}`)
		case "/api/billing/limits":
			_, _ = w.Write(allLimits(10, 20, time.Now().Add(time.Hour).UnixMilli()))
		default:
			serve(w, r)
		}
	}
}
func TestFactoryPreambleEveryWire(t *testing.T) {
	s, _ := bridge(t, basicHandler(t, func(http.ResponseWriter, *http.Request) {}))
	for _, model := range []string{"factory/glm-5.3-flash", "factory/claude-sonnet-5-5", "factory/gpt-5.4", "factory/gemini-3.5-flash"} {
		t.Run(model, func(t *testing.T) {
			prepared, err := s.prepare(request(model))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(prepared.Body), "You are Droid, an AI software engineering agent built by Factory.") {
				t.Fatal("missing Factory request preamble")
			}
			if !strings.Contains(string(prepared.Body), "Preserve exact user instructions") {
				t.Fatal("original instructions lost")
			}
		})
	}
}

func TestCatalogEveryModelRoutesAndStripsPrefix(t *testing.T) {
	if len(catalog) != 77 {
		t.Fatalf("catalog=%d", len(catalog))
	}
	published := models()
	seen := map[string]bool{}
	for _, m := range published.Models {
		if !strings.HasPrefix(m.ID, "factory/") || seen[m.ID] {
			t.Fatal("bare/duplicate model")
		}
		seen[m.ID] = true
	}
	s, _ := bridge(t, basicHandler(t, func(w http.ResponseWriter, r *http.Request) {}))
	for _, m := range catalog {
		t.Run(m.ID, func(t *testing.T) {
			r := request("factory/" + m.ID)
			p, e := s.prepare(r)
			if e != nil {
				t.Fatal(e)
			}
			var body map[string]any
			_ = json.Unmarshal(p.Body, &body)
			if body["model"] != m.ID {
				t.Fatalf("prefix leaked %v", body["model"])
			}
			if p.C.Host != "https://tenant.factory.ai" || p.M.Path() != m.Path() {
				t.Fatal("incorrect custom host/path")
			}
			if p.Headers.Get("X-Api-Provider") != m.Upstream {
				t.Fatal("incorrect upstream provider")
			}
			if !strings.Contains(string(p.Body), "Preserve exact user instructions") {
				t.Fatal("user content rewritten")
			}
			if m.Wire == "gemini" {
				if _, ok := body["stream"]; ok {
					t.Fatal("Google generate has stream")
				}
				if _, ok := body["contents"]; !ok {
					t.Fatal("Google payload missing")
				}
			}
			if m.Wire == "claude" && body["messages"] == nil {
				t.Fatal("Messages payload missing")
			}
			if m.Wire == "openai-response" && body["input"] == nil {
				t.Fatal("Responses payload missing")
			}
			if m.Wire == "openai" && body["tools"] == nil {
				t.Fatal("tools lost")
			}
		})
	}
	for _, id := range []string{"muse-spark-1.2", "muse-spark-open"} {
		if m, err := lookup(id); err != nil || m.Pool() != "Standard" {
			t.Fatalf("%s wrongly Core: %+v err=%v", id, m, err)
		}
	}
	if _, e := lookup("factory/factory/glm-5.3"); e == nil {
		t.Fatal("double prefix accepted")
	}
}
func TestAuthAndCustomHostPolicy(t *testing.T) {
	p, e := parseAuth(pluginapi.AuthParseRequest{RawJSON: keyJSON(), FileName: "key.json"})
	if e != nil || !p.Handled || p.Auth.Attributes["auth_kind"] != "api_key" {
		t.Fatal("parse failed")
	}
	if _, e := credential([]byte(`{"type":"factory","api_key":"not-key"}`)); e == nil {
		t.Fatal("invalid key accepted")
	}
	policy := HostPolicy{Resolve: goodResolve, Allow: []string{"tenant.example.com"}}
	for _, host := range []string{"tenant.factory.ai", "https://tenant.factory.ai/", "https://tenant.example.com"} {
		if _, e := policy.Validate(context.Background(), host); e != nil {
			t.Fatal(e)
		}
	}
	for _, host := range []string{"http://api.factory.ai", "https://api.factory.ai.evil.com", "https://evil.com", "https://127.0.0.1", "https://[::1]", "https://localhost", "https://x.localhost", "https://api.factory.ai:8443", "https://user@api.factory.ai", "https://api.factory.ai/path", "https://api.factory.ai?key=x", "https://api.factory.ai#frag", "https://api.factory.ai."} {
		if _, e := policy.Validate(context.Background(), host); e == nil {
			t.Fatalf("accepted bad host %s", host)
		}
	}
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "::1", "fc00::1", "0.0.0.0"} {
		policy.Resolve = func(context.Context, string) ([]net.IPAddr, error) { return []net.IPAddr{{IP: net.ParseIP(ip)}}, nil }
		if _, e := policy.Validate(context.Background(), "api.factory.ai"); e == nil {
			t.Fatalf("accepted private DNS %s", ip)
		}
	}
}
func TestUnknownWhoamiHostFailsClosed(t *testing.T) {
	s, _ := bridge(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/cli/whoami" {
			t.Fatal("untrusted host used")
		}
		_, _ = io.WriteString(w, `{"premBaseHostV2":"evil.example"}`)
	})
	if _, e := s.prepare(request("factory/glm-5.3")); e == nil {
		t.Fatal("untrusted host accepted")
	}
}
func TestQuotaSixWindowsAndPoolScheduler(t *testing.T) {
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	q, e := normalizeQuota(allLimits(100, 25, now.Add(time.Hour).UnixMilli()))
	if e != nil {
		t.Fatal(e)
	}
	if len(q.Groups) != 2 || len(q.Groups[0].Buckets) != 3 || len(q.Groups[1].Buckets) != 3 || q.Summary[0].Value != 12.34 {
		t.Fatalf("bad quota %+v", q)
	}
	s := newService(nil)
	s.Now = func() time.Time { return now }
	s.quotas["a"] = QuotaState{Data: q, Fetched: now, Attempt: now}
	candidates := []pluginapi.SchedulerAuthCandidate{{ID: "a", Provider: "factory"}}
	pick := func(model string) pluginapi.SchedulerPickResponse {
		return s.pick(pluginapi.SchedulerPickRequest{Provider: "factory", Model: model, Candidates: candidates})
	}
	if !pick("factory/claude-sonnet-5").Reject || pick("factory/glm-5.3").AuthID != "a" || !pick("factory/muse-spark-1.2").Reject {
		t.Fatal("pool isolation broken")
	}
	now = now.Add(2 * time.Hour)
	if pick("factory/claude-sonnet-5").AuthID != "a" {
		t.Fatal("reset not recovered")
	}
	// Known exhaustion without a reset must not recover automatically; missing quota is not sufficient quota.
	q.Groups[0].Buckets[0].ResetTime = ""
	s.quotas["a"] = QuotaState{Data: q, Failed: true, Attempt: now}
	if !pick("factory/claude-sonnet-5").Reject {
		t.Fatal("failed refresh erased exhausted state")
	}
	if _, e := normalizeQuota([]byte(`{"limits":{"standard":{}}}`)); e == nil {
		t.Fatal("missing windows accepted")
	}
	s.quotas["a"] = QuotaState{Failed: true}
	if pick("factory/claude-sonnet-5").AuthID != "a" {
		t.Fatal("unknown cannot probe")
	}
	core, _ := normalizeQuota(allLimits(20, 100, now.Add(time.Hour).Format(time.RFC3339)))
	s.quotas["a"] = QuotaState{Data: core, Attempt: now}
	if !pick("factory/glm-5.3").Reject || pick("factory/claude-sonnet-5").Reject {
		t.Fatal("reverse pool isolation broken")
	}
	candidates = append(candidates, pluginapi.SchedulerAuthCandidate{ID: "b", Provider: "factory"})
	if pick("factory/glm-5.3").AuthID != "b" {
		t.Fatal("did not switch key")
	}
	if s.pick(pluginapi.SchedulerPickRequest{Provider: "devin"}).Handled {
		t.Fatal("captured unrelated provider")
	}
}
func TestQuotaFailurePreservesCacheAndErrorScopes(t *testing.T) {
	now := time.Now()
	s, _ := bridge(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) })
	s.Now = func() time.Time { return now }
	q, _ := normalizeQuota(allLimits(100, 0, now.Add(time.Hour).UnixMilli()))
	s.quotas["a"] = QuotaState{Data: q, Fetched: now, Attempt: now}
	c, _ := credential(keyJSON())
	if _, e := s.fetchQuota("a", "", c); e == nil {
		t.Fatal("bad fetch accepted")
	}
	if !s.quotas["a"].Failed || quotaAllows(s.quotas["a"], "Standard", now) {
		t.Fatal("failed cache treated full")
	}
	h := http.Header{"Retry-After": {"23"}}
	rpm := s.upstreamError("b", "Core", 429, h, nil)
	if rpm.Code != pluginabi.ErrorCodeTransientRateLimit || rpm.RetryAfterSeconds != 23 || rpm.IsCredentialScoped() {
		t.Fatal("RPM scope")
	}
	quota := s.upstreamError("b", "Core", 402, h, nil)
	if !quota.IsRequestScoped() || quota.IsCredentialScoped() || quota.HTTPStatus != 402 || quota.RetryAfterSeconds != 23 {
		t.Fatal("402 scope")
	}
	if quotaAllows(s.quotas["b"], "Core", now) || !quotaAllows(s.quotas["b"], "Standard", now) {
		t.Fatal("402 cross-pool pollution")
	}
	now = now.Add(24 * time.Second)
	if !quotaAllows(s.quotas["b"], "Core", now) {
		t.Fatal("402 reset stuck")
	}
	h.Set("Retry-After", now.Add(90*time.Second).UTC().Format(http.TimeFormat))
	if retrySeconds(h, now) != 90 {
		t.Fatal("HTTP-date RetryAfter")
	}
	denied := s.upstreamError("b", "Standard", 403, nil, []byte("Bearer fk-do-not-echo"))
	if strings.Contains(denied.Message, "fk-") || !denied.IsRequestScoped() {
		t.Fatal("403 leaking/polluting")
	}
}

func TestAllWireSSEAndToolUsageAggregation(t *testing.T) {
	fixtures := []struct{ model, wire, data string }{
		{"factory/glm-5.3", "openai", `data: {"id":"chat1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"hello","tool_calls":[{"index":0,"id":"call1","type":"function","function":{"name":"weather","arguments":"{\"city\":"}}]},"finish_reason":null}]}` + "\n\n" + `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"Paris\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":9,"completion_tokens":3,"total_tokens":12,"prompt_tokens_details":{"cached_tokens":4}}}` + "\n\n" + "data: [DONE]\n\n"},
		{"factory/claude-sonnet-5", "claude", `data: {"type":"message_start","message":{"id":"msg1","type":"message","role":"assistant","model":"claude-sonnet-5","content":[],"usage":{"input_tokens":9,"output_tokens":0,"cache_read_input_tokens":4}}}` + "\n\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"call1","name":"weather","input":{}}}` + "\n\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"city\":\"Paris\"}"}}` + "\n\n" + `data: {"type":"content_block_stop","index":0}` + "\n\n" + `data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":3}}` + "\n\n" + `data: {"type":"message_stop"}` + "\n\n"},
		{"factory/gpt-5.4", "openai-response", `data: {"type":"response.created","response":{"id":"resp1","created_at":1,"model":"gpt-5.4"}}` + "\n\n" + `data: {"type":"response.output_item.added","output_index":0,"item":{"id":"fc1","type":"function_call","call_id":"call1","name":"weather","arguments":""}}` + "\n\n" + `data: {"type":"response.function_call_arguments.delta","item_id":"fc1","output_index":0,"delta":"{\"city\":\"Paris\"}"}` + "\n\n" + `data: {"type":"response.output_item.done","output_index":0,"item":{"id":"fc1","type":"function_call","call_id":"call1","name":"weather","arguments":"{\"city\":\"Paris\"}"}}` + "\n\n" + `data: {"type":"response.completed","response":{"id":"resp1","output":[{"id":"fc1","type":"function_call","call_id":"call1","name":"weather","arguments":"{\"city\":\"Paris\"}"}],"usage":{"input_tokens":9,"output_tokens":3,"total_tokens":12,"input_tokens_details":{"cached_tokens":4}}}}` + "\n\n"},
		{"factory/gemini-3.8-flash", "gemini", `data: {"responseId":"g1","candidates":[{"index":0,"content":{"role":"model","parts":[{"functionCall":{"name":"weather","args":{"city":"Paris"}}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":9,"candidatesTokenCount":3,"totalTokenCount":12,"cachedContentTokenCount":4}}` + "\n\n"},
	}
	for _, f := range fixtures {
		t.Run(f.wire, func(t *testing.T) {
			s, m := bridge(t, basicHandler(t, func(w http.ResponseWriter, r *http.Request) {
				model, _ := lookup(f.model)
				if r.Host != "tenant.factory.ai" || r.URL.Path != model.Path() {
					t.Errorf("wrong endpoint %s %s", r.Host, r.URL.Path)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, f.data)
			}))
			result, e := s.execute(request(f.model), false)
			if e != nil {
				t.Fatal(e)
			}
			res := result.(pluginapi.ExecutorResponse)
			var obj map[string]any
			_ = json.Unmarshal(res.Payload, &obj)
			if obj["model"] != f.model || !strings.Contains(string(res.Payload), "weather") || !strings.Contains(string(res.Payload), "Paris") || obj["usage"] == nil {
				t.Fatalf("tool/usage lost: %s", res.Payload)
			}
			if !strings.Contains(string(res.Payload), "cached_tokens") {
				t.Fatalf("cache usage lost: %s", res.Payload)
			}
			choices := obj["choices"].([]any)
			message := choices[0].(map[string]any)["message"].(map[string]any)
			calls, ok := message["tool_calls"].([]any)
			if !ok || len(calls) != 1 {
				t.Fatalf("tool calls invalid: %s", res.Payload)
			}
			function := calls[0].(map[string]any)["function"].(map[string]any)
			var args map[string]string
			if json.Unmarshal([]byte(function["arguments"].(string)), &args) != nil || args["city"] != "Paris" || function["name"] != "weather" {
				t.Fatalf("tool arguments corrupted: %s", res.Payload)
			}
			r := request(f.model)
			r.StreamID = "downstream"
			if _, e = s.execute(r, true); e != nil {
				t.Fatal(e)
			}
			select {
			case end := <-m.ended:
				if end["error_detail"] != nil {
					t.Fatalf("stream error %v", end)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("stream hang")
			}
			m.mu.Lock()
			joined := strings.Join(func() []string {
				var out []string
				for _, b := range m.out {
					out = append(out, string(b))
				}
				return out
			}(), "")
			m.mu.Unlock()
			if strings.Count(joined, "data: [DONE]") != 1 || !strings.Contains(joined, "weather") {
				t.Fatalf("invalid SSE %s", joined)
			}
		})
	}
}
func TestTruncatedAndErrorSSE(t *testing.T) {
	for _, f := range []struct{ name, data, code string }{{"truncated", `data: {"choices":[{"index":0,"delta":{"content":"partial"}}]}` + "\n\n", "stream_truncated"}, {"incomplete", `data: {"x":1}`, "stream_truncated"}, {"quota", `data: {"error":{"type":"quota_exceeded","status":402}}` + "\n\n", "request_scoped"}, {"RPM", `data: {"error":{"type":"rate_limit_error"}}` + "\n\n", "transient_rate_limit"}} {
		t.Run(f.name, func(t *testing.T) {
			s, _ := bridge(t, basicHandler(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, f.data) }))
			_, e := s.execute(request("factory/glm-5.3"), false)
			if e == nil || asABI(e).Code != f.code {
				t.Fatalf("err=%v", e)
			}
		})
	}
}
func TestContentPolicyRefusalIsNotQuota(t *testing.T) {
	for _, tc := range []struct {
		name, body, upstreamMarker string
		wantStatus                 int
		wantPolicy                 bool
	}{
		{"factory_top_level", `{"code":"content_policy_rejected","detail":"synthetic-private-detail"}`, "", 400, true},
		{"factory_nested", `{"error":{"code":"content_policy_rejected","message":"synthetic-private-detail"}}`, "", 400, true},
		{"marked_upstream", `{"error":{"code":"content_policy_rejected","message":"synthetic-private-detail"}}`, "1", 403, false},
		{"permission", `{"error":{"code":"permission_denied","message":"synthetic-private-detail"}}`, "", 403, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, transport := bridge(t, basicHandler(t, func(w http.ResponseWriter, r *http.Request) {
				if tc.upstreamMarker != "" {
					w.Header().Set("X-Factory-Upstream-Error", tc.upstreamMarker)
				}
				w.WriteHeader(http.StatusForbidden)
				_, _ = io.WriteString(w, tc.body)
			}))
			r := request("factory/claude-sonnet-5")
			_, err := s.execute(r, false)
			if err == nil {
				t.Fatal("refused request unexpectedly succeeded")
			}
			failure := asABI(err)
			if failure.HTTPStatus != tc.wantStatus || !failure.IsRequestScoped() || failure.IsCredentialScoped() || failure.Retryable {
				t.Fatalf("unexpected refusal mapping: %+v", failure)
			}
			if strings.Contains(failure.Message, "content_policy_rejected") != tc.wantPolicy || strings.Contains(failure.Message, "synthetic-private-detail") {
				t.Fatalf("unexpected refusal message: %s", failure.Message)
			}
			if !quotaAllows(s.quotas[r.AuthID], "Standard", s.now()) || transport.next != 1 || len(transport.stream) != 0 {
				t.Fatal("refusal blocked quota, retried inference, or leaked a stream")
			}
		})
	}
}

func TestExplicitFastModeUsesCatalogVariant(t *testing.T) {
	for _, tc := range []struct {
		name, model, options, wantModel, wantBeta string
	}{
		{"messages_fast", "claude-opus-5-5", `,"speed":"fast"`, "claude-opus-5-5-fast", "fast-mode-2026-02-01"},
		{"messages_default", "claude-opus-5-5", "", "claude-opus-5-5", ""},
		{"messages_without_variant", "claude-sonnet-5", `,"speed":"fast"`, "claude-sonnet-5", ""},
		{"responses_priority", "gpt-5.4", `,"service_tier":"priority"`, "gpt-5.4-fast", ""},
		{"responses_default", "gpt-5.4", "", "gpt-5.4", ""},
		{"chat_unchanged", "glm-5.2", `,"service_tier":"priority"`, "glm-5.2", ""},
		{"explicit_fast_model", "claude-opus-5-5-fast", "", "claude-opus-5-5-fast", "fast-mode-2026-02-01"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := bridge(t, basicHandler(t, func(w http.ResponseWriter, r *http.Request) {
				t.Error("preparing a request must not send inference")
			}))
			r := request("factory/" + tc.model)
			r.Payload = []byte(`{"messages":[{"role":"user","content":"What is 2 + 2?"}],"max_tokens":32` + tc.options + `}`)
			p, err := s.prepare(r)
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			if err := json.Unmarshal(p.Body, &body); err != nil {
				t.Fatal(err)
			}
			if p.M.ID != tc.wantModel || body["model"] != tc.wantModel || p.Headers.Get("Anthropic-Beta") != tc.wantBeta {
				t.Fatalf("unexpected model/metadata: %s, %v, %q", p.M.ID, body["model"], p.Headers.Get("Anthropic-Beta"))
			}
			if tc.wantBeta != "" && body["speed"] != "fast" {
				t.Fatal("missing explicit fast speed")
			}
			if tc.name == "responses_priority" && (body["service_tier"] != "priority" || body["max_output_tokens"] != float64(32)) {
				t.Fatal("lost requested priority or output budget")
			}
			if !strings.Contains(string(p.Body), "What is 2 + 2?") {
				t.Fatal("request adaptation changed the user message")
			}
		})
	}
}

func TestIndependentRequestSucceedsAfterPolicyRefusal(t *testing.T) {
	var requests int
	s, transport := bridge(t, basicHandler(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		var payload struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Messages) == 0 {
			t.Error("expected a chat request with messages")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if requests == 1 {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":{"code":"content_policy_rejected"}}`)
			return
		}
		last := payload.Messages[len(payload.Messages)-1]
		if last.Role != "user" || last.Content != "What is 2 + 2?" {
			t.Errorf("independent request did not preserve the user message: %+v", last)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"4\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	refused := request("factory/glm-5.3")
	if _, err := s.execute(refused, false); err == nil || asABI(err).HTTPStatus != http.StatusBadRequest {
		t.Fatalf("expected a request-scoped policy refusal: %v", err)
	}
	normal := request(refused.Model)
	normal.Payload = []byte(`{"messages":[{"role":"user","content":"What is 2 + 2?"}],"max_tokens":32}`)
	result, err := s.execute(normal, false)
	if err != nil {
		t.Fatalf("independent request failed: %v", err)
	}
	if !strings.Contains(string(result.(pluginapi.ExecutorResponse).Payload), `"content":"4"`) || transport.next != 2 {
		t.Fatal("expected a successful response without retrying either request")
	}
}

func TestStandardQuotaWithoutStandaloneManagement(t *testing.T) {
	s := newService(nil)
	var manifest map[string]any
	if err := json.Unmarshal(raw(registration()), &manifest); err != nil {
		t.Fatal(err)
	}
	caps := manifest["capabilities"].(map[string]any)
	if caps["quota_provider"] != true || caps["scheduler"] != true {
		t.Fatalf("unexpected capabilities: %v", caps)
	}
	routes := loginRoutes()
	if len(routes.Resources) != 4 || routes.Resources[0].Menu != "Factory" || len(routes.Routes) != 1 || routes.Routes[0].Path != "/factory/login/key" {
		t.Fatalf("unexpected standalone routes: %+v", routes)
	}
	if _, err := s.handleLoginPage(pluginapi.ManagementRequest{Method: "GET", Path: resourcePrefix + "/quota"}, ""); err == nil {
		t.Fatal("unexpected quota HTML resource")
	}
	description, err := s.dispatch(pluginabi.MethodQuotaDescribe, raw(map[string]any{}))
	if err != nil || description.(pluginapi.QuotaDescribeResponse).DisplayName != "Factory" {
		t.Fatalf("standard quota capability lost: %v", err)
	}
}
func TestRegistrationDescriptionsUseEnglish(t *testing.T) {
	var manifest struct {
		Metadata pluginapi.Metadata `json:"metadata"`
	}
	if err := json.Unmarshal(raw(registration()), &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Metadata.ConfigFields) != 2 ||
		manifest.Metadata.ConfigFields[0].Name != "model_prefix" ||
		manifest.Metadata.ConfigFields[0].Description != "Prefix prepended to published model IDs (default: factory/; set empty string to disable)" ||
		manifest.Metadata.ConfigFields[1].Name != "allowed_hosts" ||
		manifest.Metadata.ConfigFields[1].Description != "Additional trusted LLM HTTPS hostnames (exact match; private IPs remain blocked)" {
		t.Fatalf("unexpected config descriptions: %+v", manifest.Metadata.ConfigFields)
	}
	routes := loginRoutes()
	if len(routes.Routes) != 1 || routes.Routes[0].Description != "Factory API key sign-in" {
		t.Fatalf("unexpected management route descriptions: %+v", routes.Routes)
	}
	want := map[string]string{
		"/login":       "Factory API key sign-in",
		"/logo.png":    "OMC Factory OAuth icon",
		"/factory.svg": "Factory logo",
		"/omc.json":    "OMC plugin information",
	}
	if len(routes.Resources) != len(want) {
		t.Fatalf("unexpected resource count: %d", len(routes.Resources))
	}
	for _, resource := range routes.Resources {
		if description, ok := want[resource.Path]; !ok || resource.Description != description {
			t.Fatalf("unexpected resource description: %+v", resource)
		}
	}
}

func TestOpenAIOnlyAndRPCRegistration(t *testing.T) {
	s := newService(nil)
	r := request("factory/glm-5.3")
	r.Format = "claude"
	if _, e := s.prepare(r); e == nil {
		t.Fatal("non-OpenAI accepted")
	}
	b := raw(registration())
	if !strings.Contains(string(b), `"scheduler":true`) || !strings.Contains(string(b), `"executor_input_formats":["openai"]`) {
		t.Fatal("bad registration")
	}
}

func TestVendorBlockSurvivesStaleBillingAndPreflightRecovers(t *testing.T) {
	now := time.Now()
	s, _ := bridge(t, basicHandler(t, func(w http.ResponseWriter, r *http.Request) { t.Fatal("preflight must not infer") }))
	s.Now = func() time.Time { return now }
	err := s.upstreamError("account.json", "Core", 402, http.Header{"Retry-After": {"120"}}, nil)
	if err.HTTPStatus != 402 {
		t.Fatal(err)
	}
	c, _ := credential(keyJSON())
	if _, e := s.fetchQuota("account.json", "", c); e != nil {
		t.Fatal(e)
	}
	if quotaAllows(s.quotas["account.json"], "Core", now) {
		t.Fatal("stale billing cleared vendor block")
	}
	q, _ := normalizeQuota(allLimits(100, 100, now.Add(time.Hour).UnixMilli()))
	s.quotas["account.json"] = QuotaState{Data: q, Attempt: now.Add(-2 * time.Minute), Fetched: now.Add(-2 * time.Minute)}
	pick := s.pick(pluginapi.SchedulerPickRequest{Provider: "factory", Model: "factory/glm-5.3", Candidates: []pluginapi.SchedulerAuthCandidate{{ID: "account.json", Provider: "factory"}}})
	if pick.AuthID != "account.json" {
		t.Fatal("expired cache cannot preflight")
	}
	if !s.pick(pluginapi.SchedulerPickRequest{Provider: "factory", Model: "factory/glm-5.3", Candidates: []pluginapi.SchedulerAuthCandidate{{ID: "account.json", Provider: "factory"}}}).Reject {
		t.Fatal("parallel preflight not reserved")
	}
	if _, e := s.prepare(request("factory/glm-5.3")); e != nil {
		t.Fatal("fresh quota did not recover", e)
	}
}
func TestNoCodeQuotaResetAndAccountBilling(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	s := newService(nil)
	s.Now = func() time.Time { return now }
	b := raw(map[string]any{"error": map[string]any{"message": "Weekly usage limit reached", "resetAt": now.Add(time.Hour).Format(time.RFC3339)}})
	e := s.upstreamError("a", "Core", 429, nil, b)
	if !e.IsRequestScoped() || e.RetryAfterSeconds != 3600 || quotaAllows(s.quotas["a"], "Core", now) || !quotaAllows(s.quotas["a"], "Standard", now) {
		t.Fatal("no-code quota misclassified", e)
	}
	e = s.upstreamError("b", "Core", 402, nil, []byte(`{"error":{"code":"insufficient_quota","message":"billing balance exhausted"}}`))
	if !e.IsRequestScoped() || quotaAllows(s.quotas["b"], "Standard", now) || quotaAllows(s.quotas["b"], "Core", now) {
		t.Fatal("account billing not isolated", e)
	}
}
func TestHostTranslatedPayloadAcceptedAndEmptyKeyRejected(t *testing.T) {
	if _, e := credential(raw(map[string]string{"type": "factory", "api_key": "fk-"})); e == nil {
		t.Fatal("empty key suffix accepted")
	}
	s, _ := bridge(t, basicHandler(t, func(w http.ResponseWriter, r *http.Request) {}))
	r := request("factory/glm-5.3")
	r.SourceFormat = "claude"
	if _, e := s.prepare(r); e != nil {
		t.Fatal("host translated payload rejected", e)
	}
}

func TestClientVersionAndGeminiNeonSampling(t *testing.T) {
	s, _ := bridge(t, basicHandler(t, func(w http.ResponseWriter, r *http.Request) {}))
	for _, id := range []string{"gemini-4-neon", "gemini-4-argon", "gemini-4-carbon", "gemini-helium"} {
		r := request("factory/" + id)
		r.Payload = raw(map[string]any{
			"model":       "factory/" + id,
			"temperature": 0.7,
			"top_p":       0.9,
			"messages":    []map[string]string{{"role": "user", "content": "hi"}},
		})
		p, e := s.prepare(r)
		if e != nil {
			t.Fatalf("%s: %v", id, e)
		}
		if p.Headers.Get("X-Client-Version") != "1.24.0" || p.Headers.Get("User-Agent") != "factory-cli/1.24.0" {
			t.Fatalf("unexpected client headers: version=%q ua=%q", p.Headers.Get("X-Client-Version"), p.Headers.Get("User-Agent"))
		}
		var body map[string]any
		if err := json.Unmarshal(p.Body, &body); err != nil {
			t.Fatal(err)
		}
		if gc, ok := body["generationConfig"].(map[string]any); ok {
			for _, k := range []string{"temperature", "topP", "topK", "top_p", "top_k"} {
				if _, exists := gc[k]; exists {
					t.Fatalf("%s must strip %s from generationConfig", id, k)
				}
			}
		}
	}
	rHydrogen := request("factory/gemini-4-hydrogen")
	rHydrogen.Payload = raw(map[string]any{
		"model":       "factory/gemini-4-hydrogen",
		"temperature": 0.7,
		"top_p":       0.9,
		"messages":    []map[string]string{{"role": "user", "content": "hi"}},
	})
	pHydrogen, e := s.prepare(rHydrogen)
	if e != nil {
		t.Fatal(e)
	}
	var hydrogenBody map[string]any
	if err := json.Unmarshal(pHydrogen.Body, &hydrogenBody); err != nil {
		t.Fatal(err)
	}
	if gc, ok := hydrogenBody["generationConfig"].(map[string]any); !ok || gc["temperature"] != 0.7 {
		t.Fatalf("gemini-4-hydrogen should preserve sampling parameters, got %+v", hydrogenBody["generationConfig"])
	}

	for _, base := range []string{"gpt-6.2-astra", "gpt-6.3-astra"} {
		rFast := request("factory/" + base)
		rFast.Payload = raw(map[string]any{
			"model":        "factory/" + base,
			"service_tier": "priority",
			"messages":     []map[string]string{{"role": "user", "content": "hi"}},
		})
		pFast, e := s.prepare(rFast)
		if e != nil {
			t.Fatal(e)
		}
		if pFast.M.ID != base+"-fast" {
			t.Fatalf("expected %s-fast, got %s", base, pFast.M.ID)
		}
		var fastBody map[string]any
		if err := json.Unmarshal(pFast.Body, &fastBody); err != nil {
			t.Fatal(err)
		}
		if fastBody["model"] != base+"-fast" || fastBody["service_tier"] != "priority" {
			t.Fatalf("unexpected fast payload for %s: model=%v service_tier=%v", base, fastBody["model"], fastBody["service_tier"])
		}
		if pFast.M.Pool() != "Standard" || pFast.M.Path() != "/api/llm/o/v1/responses" || pFast.Headers.Get("X-Api-Provider") != "openai" {
			t.Fatalf("unexpected fast routing for %s: pool=%s path=%s provider=%s", base, pFast.M.Pool(), pFast.M.Path(), pFast.Headers.Get("X-Api-Provider"))
		}
	}
	base63, err := lookup("factory/gpt-6.3-astra")
	if err != nil || base63.Name != "GPT-6.3 Astra" || base63.Context != 1050000 || base63.Output != 128000 || base63.Rate != 3.2 || !base63.Images {
		t.Fatalf("unexpected gpt-6.3-astra catalog entry: %+v err=%v", base63, err)
	}
	fast63, err := lookup("factory/gpt-6.3-astra-fast")
	if err != nil || fast63.Name != "GPT-6.3 Astra Fast Mode" || fast63.Context != 1050000 || fast63.Output != 128000 || fast63.Rate != 6.4 || !fast63.Images {
		t.Fatalf("unexpected gpt-6.3-astra-fast catalog entry: %+v err=%v", fast63, err)
	}
	if catalog[len(catalog)-1].ID != "gpt-6.3-astra-fast" {
		t.Fatalf("expected gpt-6.3-astra-fast at end of Fast block, got %s", catalog[len(catalog)-1].ID)
	}
	muse, err := lookup("factory/muse-spark-1.2")
	if err != nil || !muse.Images || muse.Pool() != "Standard" {
		t.Fatalf("unexpected muse-spark-1.2 catalog entry: %+v err=%v", muse, err)
	}
	for _, want := range []struct {
		id       string
		name     string
		wire     string
		upstream string
		context  int64
		output   int64
		efforts  []string
		rate     float64
		pool     string
		path     string
	}{
		{"gemini-helium", "Gemini Helium", "gemini", "google", 1048576, 65536, []string{"minimal", "low", "medium", "high", "xhigh"}, 0.6, "Standard", "/api/llm/g/v1/generate"},
		{"inkling-2-small", "Inkling 2 Small", "openai", "fireworks", 1040000, 32768, []string{"minimal", "low", "medium", "high", "xhigh", "max"}, 0.12, "Core", "/api/llm/o/v1/chat/completions"},
		{"mistral-5-flash", "Mistral 5 Flash", "openai", "mistral", 524288, 64000, []string{"low", "high", "max"}, 0.084, "Core", "/api/llm/o/v1/chat/completions"},
		{"mistral-5-nano", "Mistral 5 Nano", "openai", "mistral", 524288, 64000, []string{"low", "high", "max"}, 0.042, "Core", "/api/llm/o/v1/chat/completions"},
		{"glm-5.4", "GLM-5.4", "openai", "baseten", 1040000, 131072, []string{"low", "high", "max"}, 0.56, "Core", "/api/llm/o/v1/chat/completions"},
		{"claude-opus-5-6", "Opus 5.6", "claude", "anthropic", 872000, 128000, []string{"low", "medium", "high", "xhigh", "max"}, 1.6, "Standard", "/api/llm/a/v1/messages"},
		{"claude-sonnet-5-6", "Sonnet 5.6", "claude", "anthropic", 872000, 128000, []string{"low", "medium", "high", "xhigh", "max"}, 0.8, "Standard", "/api/llm/a/v1/messages"},
		{"deepseek-v4.1-flash-1214", "DeepSeek V4.1 Flash 1214", "openai", "baseten", 1040000, 131072, []string{"none", "low", "high", "max"}, 0.1, "Core", "/api/llm/o/v1/chat/completions"},
	} {
		got, err := lookup("factory/" + want.id)
		if err != nil || got.Name != want.name || got.Wire != want.wire || got.Upstream != want.upstream || got.Context != want.context || got.Output != want.output || !slices.Equal(got.Efforts, want.efforts) || got.Rate != want.rate || !got.Images || got.Pool() != want.pool || got.Path() != want.path {
			t.Fatalf("unexpected catalog entry for %s: got=%+v pool=%s path=%s err=%v", want.id, got, got.Pool(), got.Path(), err)
		}
	}
	ids := make([]string, len(catalog))
	for i, m := range catalog {
		ids[i] = m.ID
	}
	glmIdx := slices.Index(ids, "glm-5.4")
	wantOrder := []string{"claude-opus-5-6", "claude-sonnet-5-6", "deepseek-v4.1-flash-1214", "claude-opus-5-5-fast"}
	if glmIdx < 0 || glmIdx+1+len(wantOrder) > len(ids) || !slices.Equal(ids[glmIdx+1:glmIdx+1+len(wantOrder)], wantOrder) {
		t.Fatalf("expected new models between glm-5.4 and Fast Mode block, got order around glm-5.4: %v", ids)
	}
	for _, base := range []string{"claude-opus-5-6", "claude-sonnet-5-6"} {
		rNoFast := request("factory/" + base)
		rNoFast.Payload = raw(map[string]any{
			"model":    "factory/" + base,
			"speed":    "fast",
			"messages": []map[string]string{{"role": "user", "content": "hi"}},
		})
		pNoFast, err := s.prepare(rNoFast)
		if err != nil {
			t.Fatalf("%s: %v", base, err)
		}
		var noFastBody map[string]any
		if err := json.Unmarshal(pNoFast.Body, &noFastBody); err != nil {
			t.Fatal(err)
		}
		if pNoFast.M.ID != base || noFastBody["model"] != base || pNoFast.Headers.Get("Anthropic-Beta") != "" {
			t.Fatalf("%s must not redirect to Fast Mode: id=%s bodyModel=%v beta=%q", base, pNoFast.M.ID, noFastBody["model"], pNoFast.Headers.Get("Anthropic-Beta"))
		}
	}
}

func TestConfigurableModelPrefix(t *testing.T) {
	s, _ := bridge(t, basicHandler(t, func(w http.ResponseWriter, r *http.Request) {}))
	cred := raw(map[string]any{"type": "factory", "api_key": "fk-test"})
	modelReq := raw(pluginapi.AuthModelRequest{AuthProvider: "factory", AuthID: "a", StorageJSON: cred})

	// Registration declares model_prefix with default "factory/".
	regRaw, err := json.Marshal(registration())
	if err != nil {
		t.Fatal(err)
	}
	var reg struct {
		Metadata pluginapi.Metadata `json:"metadata"`
	}
	if err := json.Unmarshal(regRaw, &reg); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, f := range reg.Metadata.ConfigFields {
		if f.Name == "model_prefix" {
			found = true
			if f.Type != pluginapi.ConfigFieldTypeString || f.Default != "factory/" {
				t.Fatalf("unexpected model_prefix field: %+v", f)
			}
		}
	}
	if !found {
		t.Fatal("model_prefix config field missing from registration")
	}

	reconfigure := func(yamlText string) error {
		_, err := s.dispatch(pluginabi.MethodPluginReconfigure, raw(map[string]any{"config_yaml": []byte(yamlText)}))
		return err
	}
	firstModelID := func() string {
		res, err := s.dispatch(pluginabi.MethodModelForAuth, modelReq)
		if err != nil {
			t.Fatal(err)
		}
		return res.(pluginapi.ModelResponse).Models[0].ID
	}

	// Omitted model_prefix uses default "factory/".
	if err := reconfigure("allowed_hosts: []\n"); err != nil {
		t.Fatal(err)
	}
	if got := firstModelID(); !strings.HasPrefix(got, "factory/") {
		t.Fatalf("default prefix expected factory/, got %q", got)
	}

	// Custom prefix updates published IDs, prepare, and scheduler pick.
	if err := reconfigure("model_prefix: \"droid/\"\n"); err != nil {
		t.Fatal(err)
	}
	if got := firstModelID(); !strings.HasPrefix(got, "droid/") {
		t.Fatalf("custom prefix expected droid/, got %q", got)
	}
	if p, err := s.prepare(request("droid/glm-5.3")); err != nil || p.M.ID != "glm-5.3" {
		t.Fatalf("custom prefix prepare failed: p=%+v err=%v", p.M.ID, err)
	}
	if pick := s.pick(pluginapi.SchedulerPickRequest{Provider: "factory", Model: "droid/glm-5.3", Candidates: []pluginapi.SchedulerAuthCandidate{{ID: "a", Provider: "factory"}}}); pick.Reject || pick.AuthID != "a" {
		t.Fatalf("custom prefix pick failed: %+v", pick)
	}
	if _, err := s.prepare(request("droid/droid/glm-5.3")); err == nil {
		t.Fatal("double custom prefix should be rejected")
	}
	if _, err := s.prepare(request("factory/glm-5.3")); err == nil {
		t.Fatal("old default prefix should be rejected when custom prefix is configured")
	}

	// Explicit empty string disables prefix and publishes bare model IDs.
	if err := reconfigure("model_prefix: \"\"\n"); err != nil {
		t.Fatal(err)
	}
	if got := firstModelID(); strings.Contains(got, "/") {
		t.Fatalf("empty prefix expected bare model ID, got %q", got)
	}
	if p, err := s.prepare(request("glm-5.3")); err != nil || p.M.ID != "glm-5.3" {
		t.Fatalf("bare model prepare failed: p=%+v err=%v", p.M.ID, err)
	}
	if _, err := s.prepare(request("factory/glm-5.3")); err == nil {
		t.Fatal("prefixed model should be rejected when prefix is empty")
	}

	// Invalid prefixes are rejected without mutating the active prefix.
	for _, bad := range []string{"bad prefix/", "bad\t/", "bad\n/", strings.Repeat("a", 65)} {
		if err := reconfigure(fmt.Sprintf("model_prefix: %q\n", bad)); err == nil {
			t.Fatalf("expected invalid prefix %q to fail", bad)
		}
	}
	if got := firstModelID(); strings.Contains(got, "/") {
		t.Fatalf("invalid reconfigure must not alter active prefix, got %q", got)
	}
}
