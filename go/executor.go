package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
	tr "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/translator/builtin"
)

var registry = builtin.Registry()

// CPA registers the Responses wire as codex; the endpoint remains Factory Responses.
func translationFormat(wire string) tr.Format {
	if wire == "openai-response" {
		return tr.FormatCodex
	}
	return tr.FromString(wire)
}

func omitsGeminiSamplingParams(modelID string) bool {
	switch modelID {
	case "gemini-4-neon", "gemini-4-argon", "gemini-4-carbon", "gemini-helium":
		return true
	default:
		return false
	}
}

type Request struct {
	pluginapi.ExecutorRequest
	Callback string `json:"host_callback_id"`
	StreamID string `json:"stream_id"`
}
type prepared struct {
	C        Credential
	M        Model
	Body     []byte
	Original []byte
	Headers  http.Header
}

func (s *Service) prepare(r Request) (prepared, error) {
	p := prepared{}
	if r.Format != "openai" && !(r.Format == "" && (r.SourceFormat == "" || r.SourceFormat == "openai")) {
		return p, fault("request_scoped", "factory: only OpenAI Chat Completions is supported", 400)
	}
	c, e := credential(r.StorageJSON)
	if e != nil {
		return p, e
	}
	if c.Disabled {
		return p, fault("request_scoped", "factory: key is disabled", 403)
	}
	m, e := s.lookupModel(r.Model)
	if e != nil {
		return p, fault("request_scoped", e.Error(), 404)
	}
	original := r.Payload
	if len(original) == 0 {
		original = r.OriginalRequest
	}
	if !json.Valid(original) {
		return p, fault("request_scoped", "factory: invalid JSON payload", 400)
	}
	if m.Wire == "claude" || m.Wire == "openai-response" {
		var options struct {
			Speed       string `json:"speed"`
			ServiceTier string `json:"service_tier"`
		}
		_ = json.Unmarshal(original, &options)
		if (m.Wire == "claude" && options.Speed == "fast") || (m.Wire == "openai-response" && options.ServiceTier == "priority") {
			if fast, err := lookup(m.ID + "-fast"); err == nil && fast.Wire == m.Wire && fast.Upstream == m.Upstream && fast.Pool() == m.Pool() {
				m = fast
			}
		}
	}
	s.mu.Lock()
	q := s.quotas[r.AuthID]
	s.mu.Unlock()
	// Expired exhausted-quota caches must allow read-only preflight, not inference on failure.
	c, e = s.identity(context.Background(), c, r.Callback)
	if e != nil {
		return p, e
	}
	// Preflight uses only the read-only billing endpoint; retain cached quota on failure.
	s.mu.Lock()
	q = s.quotas[r.AuthID]
	s.mu.Unlock()
	if s.now().Sub(q.Attempt) > quotaTTL {
		_, _ = s.fetchQuota(r.AuthID, r.Callback, c)
		s.mu.Lock()
		q = s.quotas[r.AuthID]
		s.mu.Unlock()
	}
	if !quotaAllows(q, m.Pool(), s.now()) {
		return p, fault("request_scoped", "factory: selected key pool exhausted", 402)
	}
	b := bytes.Clone(original)
	if m.Wire != "openai" {
		to := translationFormat(m.Wire)
		if !registry.HasRequestTransformer(tr.FormatOpenAI, to) {
			return p, fault("request_scoped", "factory: request translator missing", 501)
		}
		env := registry.TranslateRequestEnvelope(context.Background(), tr.FormatOpenAI, to, tr.RequestEnvelope{Model: m.ID, Stream: true, Body: b})
		if env.Err != nil {
			return p, fault("request_scoped", "factory: request cannot be represented on upstream protocol", 400)
		}
		b = env.Body
	}
	var obj map[string]any
	if json.Unmarshal(b, &obj) != nil {
		return p, fault("request_scoped", "factory: translated payload invalid", 400)
	}
	obj["model"] = m.ID
	// The SDK Codex translator targets subscription endpoints. Preserve explicit parameters
	// supported by Factory Responses despite its defaults; map fields without changing message text.
	if m.Wire == "openai-response" {
		var source map[string]any
		_ = json.Unmarshal(original, &source)
		for _, key := range []string{"temperature", "top_p", "metadata", "store", "user", "prompt_cache_key", "prompt_cache_retention"} {
			if v, ok := source[key]; ok {
				obj[key] = v
			}
		}
		if _, ok := source["reasoning_effort"]; !ok {
			delete(obj, "reasoning")
		}
	}
	if m.Wire == "gemini" {
		delete(obj, "stream")
		if omitsGeminiSamplingParams(m.ID) {
			if gc, ok := obj["generationConfig"].(map[string]any); ok {
				for _, key := range []string{"temperature", "topP", "topK", "top_p", "top_k"} {
					delete(gc, key)
				}
			}
		}
		if si, ok := obj["systemInstruction"].(map[string]any); ok {
			delete(si, "role")
		}
	} else {
		obj["stream"] = true
	}
	if m.Wire == "openai" {
		obj["stream_options"] = map[string]any{"include_usage": true}
	}
	withFactoryPreamble(m.Wire, obj)
	h := credentialHeaders(c)
	h.Set("Accept", "text/event-stream")
	h.Set("X-Api-Provider", m.Upstream)
	h.Set("X-Session-Id", s.Session)
	h.Set("X-Assistant-Message-Id", uuid.NewString())
	h.Set("X-Provider-Routing-Source", "registry_default")
	if m.Wire == "claude" {
		h.Set("X-Api-Key", "placeholder")
	}
	if strings.HasSuffix(m.ID, "-fast") {
		switch m.Wire {
		case "claude":
			obj["speed"] = "fast"
			h.Set("Anthropic-Beta", "fast-mode-2026-02-01")
		case "openai-response":
			obj["service_tier"] = "priority"
		}
	}
	if m.Wire == "claude" {
		h.Set("Anthropic-Version", "2023-06-01")
	}
	b, e = json.Marshal(obj)
	if e != nil {
		return p, e
	}
	return prepared{c, m, b, original, h}, nil
}

type upstreamStream struct {
	Status  int         `json:"status_code"`
	Headers http.Header `json:"headers"`
	ID      string      `json:"stream_id"`
}
type readChunk struct {
	Payload []byte `json:"payload"`
	Error   string `json:"error"`
	Done    bool   `json:"done"`
}

func (s *Service) open(r Request, p prepared) (upstreamStream, error) {
	raw, e := s.RPC(pluginabi.MethodHostHTTPDoStream, map[string]any{"host_callback_id": r.Callback, "method": "POST", "url": p.C.Host + p.M.Path(), "headers": p.Headers, "body": p.Body})
	if e != nil {
		return upstreamStream{}, fault("upstream_error", "factory: stream open failed", 502)
	}
	var up upstreamStream
	if json.Unmarshal(raw, &up) != nil || up.ID == "" {
		return up, fault("upstream_error", "factory: invalid stream handle", 502)
	}
	if up.Status < 200 || up.Status >= 300 {
		defer s.closeUp(up.ID)
		var b []byte
		for len(b) < 65536 {
			ch, e := s.read(up.ID)
			if e != nil {
				break
			}
			b = append(b, ch.Payload...)
			if ch.Done || ch.Error != "" {
				break
			}
		}
		return up, s.upstreamError(r.AuthID, p.M.Pool(), up.Status, up.Headers, b)
	}
	s.mu.Lock()
	if s.stopping {
		s.mu.Unlock()
		s.closeUp(up.ID)
		return up, fault("upstream_error", "factory: stopping", 503)
	}
	s.streams[up.ID] = true
	s.wg.Add(1)
	s.mu.Unlock()
	return up, nil
}
func (s *Service) read(id string) (readChunk, error) {
	raw, e := s.RPC(pluginabi.MethodHostHTTPStreamRead, map[string]string{"stream_id": id})
	if e != nil {
		return readChunk{}, e
	}
	var c readChunk
	e = json.Unmarshal(raw, &c)
	return c, e
}
func (s *Service) closeUp(id string) {
	_, _ = s.RPC(pluginabi.MethodHostHTTPStreamClose, map[string]string{"stream_id": id})
}
func (s *Service) release(id string) {
	s.closeUp(id)
	s.mu.Lock()
	delete(s.streams, id)
	s.mu.Unlock()
}
func (s *Service) execute(r Request, stream bool) (any, error) {
	if stream && r.StreamID == "" {
		return nil, fault("request_scoped", "factory: output stream missing", 400)
	}
	p, e := s.prepare(r)
	if e != nil {
		return nil, e
	}
	up, e := s.open(r, p)
	if e != nil {
		return nil, e
	}
	if stream {
		go func() {
			defer s.wg.Done()
			e := s.pump(r, p, up, func(b []byte) error {
				_, e := s.RPC(pluginabi.MethodHostStreamEmit, map[string]any{"stream_id": r.StreamID, "payload": b})
				return e
			})
			close := map[string]any{"stream_id": r.StreamID}
			if e != nil {
				close["error_detail"] = asABI(e)
			}
			_, _ = s.RPC(pluginabi.MethodHostStreamClose, close)
		}()
		return map[string]any{"headers": http.Header{"Content-Type": {"text/event-stream"}, "Cache-Control": {"no-cache"}}}, nil
	}
	defer s.wg.Done()
	a := newAccumulator("factory/" + p.M.ID)
	e = s.pump(r, p, up, func(b []byte) error { return a.Add(b) })
	if e != nil {
		return nil, e
	}
	b, e := json.Marshal(a.Result())
	if e != nil {
		return nil, e
	}
	return pluginapi.ExecutorResponse{Payload: b, Headers: http.Header{"Content-Type": {"application/json"}}}, nil
}

// decoder preserves SSE frames across network chunks; framing and multiline data are not model text.
type decoder struct{ buf []byte }

func (d *decoder) Feed(b []byte) ([][]byte, error) {
	d.buf = append(d.buf, b...)
	if len(d.buf) > 8<<20 {
		return nil, fmt.Errorf("SSE frame too large")
	}
	d.buf = bytes.ReplaceAll(d.buf, []byte("\r\n"), []byte("\n"))
	var out [][]byte
	for {
		i := bytes.Index(d.buf, []byte("\n\n"))
		if i < 0 {
			break
		}
		out = append(out, bytes.Clone(d.buf[:i]))
		d.buf = d.buf[i+2:]
	}
	return out, nil
}
func dataOf(frame []byte) []byte {
	var lines [][]byte
	for _, line := range bytes.Split(frame, []byte("\n")) {
		if bytes.HasPrefix(line, []byte("data:")) {
			line = line[5:]
			line = bytes.TrimPrefix(line, []byte(" "))
			lines = append(lines, line)
		}
	}
	return bytes.Join(lines, []byte("\n"))
}
func (s *Service) pump(r Request, p prepared, up upstreamStream, emit func([]byte) error) error {
	defer s.release(up.ID)
	d := decoder{}
	terminal := false
	var state any
	from := translationFormat(p.M.Wire)
	if p.M.Wire != "openai" && !registry.HasStreamResponseTransformer(tr.FormatOpenAI, from) {
		return fault("upstream_error", "factory: stream translator unavailable", 501)
	}
	event := func(payload []byte) error {
		if len(payload) == 0 {
			return nil
		}
		if bytes.Equal(payload, []byte("[DONE]")) {
			if p.M.Wire == "openai" {
				terminal = true
			}
			return nil
		}
		var obj map[string]any
		if json.Unmarshal(payload, &obj) != nil {
			return fault("stream_truncated", "factory: malformed SSE JSON", 502)
		}
		typ, _ := obj["type"].(string)
		if typ == "error" || typ == "response.failed" || obj["error"] != nil {
			if typ == "response.failed" {
				if response, ok := obj["response"].(map[string]any); ok {
					obj = response
				}
			}
			status := 502
			code := ""
			if er, ok := obj["error"].(map[string]any); ok {
				code, _ = er["type"].(string)
				if code == "" {
					code, _ = er["code"].(string)
				}
				if n, ok := er["status"].(float64); ok {
					status = int(n)
				}
			}
			if strings.Contains(code, "quota") {
				status = 402
			} else if strings.Contains(code, "rate_limit") {
				status = 429
			}
			return s.upstreamError(r.AuthID, p.M.Pool(), status, up.Headers, payload)
		}
		switch p.M.Wire {
		case "claude":
			if typ == "message_stop" {
				terminal = true
			}
		case "openai-response":
			if typ == "response.completed" || typ == "response.incomplete" {
				terminal = true
			}
		case "gemini":
			if cs, ok := obj["candidates"].([]any); ok {
				for _, x := range cs {
					if c, ok := x.(map[string]any); ok && c["finishReason"] != nil {
						terminal = true
					}
				}
			}
		case "openai":
			if cs, ok := obj["choices"].([]any); ok {
				for _, x := range cs {
					if c, ok := x.(map[string]any); ok && c["finish_reason"] != nil {
						terminal = true
					}
				}
			}
		}
		chunks := [][]byte{payload}
		if p.M.Wire != "openai" {
			chunks = registry.TranslateStream(context.Background(), from, tr.FormatOpenAI, "factory/"+p.M.ID, p.Original, p.Body, append([]byte("data: "), payload...), &state)
		}
		for _, b := range chunks {
			if len(bytes.TrimSpace(b)) == 0 {
				continue
			}
			b = bytes.TrimSpace(b)
			if bytes.HasPrefix(b, []byte("data:")) {
				b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte("data:")))
			}
			if bytes.Equal(b, []byte("[DONE]")) {
				continue
			}
			var chunk map[string]any
			if json.Unmarshal(b, &chunk) != nil {
				return fault("stream_truncated", "factory: invalid translated chunk", 502)
			}
			chunk["model"] = "factory/" + p.M.ID
			b, _ = json.Marshal(chunk)
			if e := emit(append(append([]byte("data: "), b...), []byte("\n\n")...)); e != nil {
				return fault("request_scoped", "factory: downstream disconnected", 499)
			}
		}
		return nil
	}
	for {
		ch, e := s.read(up.ID)
		if e != nil || ch.Error != "" {
			return fault("stream_truncated", "factory: upstream stream interrupted", 502)
		}
		frames, e := d.Feed(ch.Payload)
		if e != nil {
			return fault("stream_truncated", "factory: oversized SSE frame", 502)
		}
		for _, f := range frames {
			if e = event(dataOf(f)); e != nil {
				return e
			}
		}
		if ch.Done {
			if len(bytes.TrimSpace(d.buf)) > 0 {
				return fault("stream_truncated", "factory: incomplete SSE frame", 502)
			}
			if !terminal {
				return fault("stream_truncated", "factory: stream ended before completion", 502)
			}
			return emit([]byte("data: [DONE]\n\n"))
		}
	}
}

// Non-streaming responses aggregate OpenAI deltas from the same upstream SSE path,
// avoiding separate tool/usage converters for each wire format.
type accumulator struct {
	Model   string
	ID      any
	Created any
	Choices map[int]map[string]any
	Usage   any
}

func newAccumulator(model string) *accumulator {
	return &accumulator{Model: model, Choices: map[int]map[string]any{}}
}
func (a *accumulator) Add(frame []byte) error {
	b := dataOf(bytes.TrimSpace(frame))
	if bytes.Equal(b, []byte("[DONE]")) {
		return nil
	}
	var o map[string]any
	if json.Unmarshal(b, &o) != nil {
		return io.ErrUnexpectedEOF
	}
	if o["id"] != nil {
		a.ID = o["id"]
	}
	if o["created"] != nil {
		a.Created = o["created"]
	}
	if o["usage"] != nil {
		a.Usage = o["usage"]
	}
	cs, _ := o["choices"].([]any)
	for _, raw := range cs {
		c, _ := raw.(map[string]any)
		idx := int(number(c["index"]))
		dst := a.Choices[idx]
		if dst == nil {
			dst = map[string]any{"index": idx, "message": map[string]any{"role": "assistant", "content": ""}, "finish_reason": nil}
			a.Choices[idx] = dst
		}
		if c["finish_reason"] != nil {
			dst["finish_reason"] = c["finish_reason"]
		}
		msg := dst["message"].(map[string]any)
		delta, _ := c["delta"].(map[string]any)
		for k, v := range delta {
			switch k {
			case "content", "reasoning_content":
				if text, ok := v.(string); ok {
					prior, _ := msg[k].(string)
					msg[k] = prior + text
				}
			case "tool_calls":
				calls, _ := msg[k].([]any)
				ds, _ := v.([]any)
				for _, raw := range ds {
					d, _ := raw.(map[string]any)
					i := int(number(d["index"]))
					if i < 0 || i > 1024 {
						return fmt.Errorf("invalid tool index")
					}
					for len(calls) <= i {
						calls = append(calls, map[string]any{"type": "function", "function": map[string]any{"name": "", "arguments": ""}})
					}
					call := calls[i].(map[string]any)
					if d["id"] != nil {
						call["id"] = d["id"]
					}
					fn, _ := d["function"].(map[string]any)
					out := call["function"].(map[string]any)
					for _, key := range []string{"name", "arguments"} {
						if txt, ok := fn[key].(string); ok {
							out[key] = out[key].(string) + txt
						}
					}
				}
				msg[k] = calls
			default:
				msg[k] = v
			}
		}
	}
	return nil
}
func number(v any) float64 { n, _ := v.(float64); return n }
func (a *accumulator) Result() any {
	choices := make([]any, 0, len(a.Choices))
	indices := make([]int, 0, len(a.Choices))
	for i := range a.Choices {
		indices = append(indices, i)
	}
	sort.Ints(indices)
	for _, i := range indices {
		choices = append(choices, a.Choices[i])
	}
	r := map[string]any{"id": a.ID, "created": a.Created, "object": "chat.completion", "model": a.Model, "choices": choices}
	if a.Usage != nil {
		r["usage"] = a.Usage
	}
	return r
}
