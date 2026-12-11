package main

import (
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

type quotaWindow struct {
	Used *float64        `json:"usedPercent"`
	End  json.RawMessage `json:"windowEnd"`
}
type quotaPool struct {
	Five  quotaWindow `json:"fiveHour"`
	Week  quotaWindow `json:"weekly"`
	Month quotaWindow `json:"monthly"`
}
type limits struct {
	Limits struct {
		Standard quotaPool `json:"standard"`
		Core     quotaPool `json:"core"`
	} `json:"limits"`
	Extra        *float64 `json:"extraUsageBalanceCents"`
	ExtraAllowed *bool    `json:"extraUsageAllowed"`
}
type QuotaState struct {
	Data    pluginapi.QuotaFetchResponse
	Fetched time.Time
	Attempt time.Time
	Failed  bool
	Block   map[string]time.Time
}

func endTime(raw json.RawMessage) string {
	var str string
	if json.Unmarshal(raw, &str) == nil {
		if t, e := time.Parse(time.RFC3339Nano, str); e == nil {
			return t.UTC().Format(time.RFC3339Nano)
		}
		raw = []byte(str)
	}
	n, e := strconv.ParseInt(string(raw), 10, 64)
	if e == nil && n > 0 {
		return time.UnixMilli(n).UTC().Format(time.RFC3339Nano)
	}
	return ""
}
func normalizeQuota(b []byte) (pluginapi.QuotaFetchResponse, error) {
	var l limits
	if json.Unmarshal(b, &l) != nil {
		return pluginapi.QuotaFetchResponse{}, fault("upstream_error", "factory: malformed quota", 502)
	}
	out := pluginapi.QuotaFetchResponse{}
	for i, p := range []quotaPool{l.Limits.Standard, l.Limits.Core} {
		group := pluginapi.QuotaGroup{DisplayName: []string{"Standard", "Core"}[i]}
		for j, w := range []quotaWindow{p.Five, p.Week, p.Month} {
			// Missing windows must not imply 0% usage; fail the fetch and preserve prior state.
			if w.Used == nil || math.IsNaN(*w.Used) || math.IsInf(*w.Used, 0) {
				return out, fault("upstream_error", "factory: incomplete quota windows", 502)
			}
			left := math.Max(0, math.Min(1, 1-*w.Used/100))
			group.Buckets = append(group.Buckets, pluginapi.QuotaBucket{Window: []string{"5h", "7d", "30d"}[j], RemainingFraction: left, ResetTime: endTime(w.End)})
		}
		out.Groups = append(out.Groups, group)
	}
	if l.Extra != nil {
		out.Summary = append(out.Summary, pluginapi.QuotaMetric{Key: "extra_balance", Label: "Extra Usage", Value: *l.Extra / 100, Format: "currency", Currency: "USD"})
	}
	if l.ExtraAllowed != nil {
		value := float64(0)
		if *l.ExtraAllowed {
			value = 1
		}
		out.Summary = append(out.Summary, pluginapi.QuotaMetric{Key: "extra_allowed", Label: "Extra Usage Enabled", Value: value, Format: "number"})
	}
	return out, nil
}
func (s *Service) fetchQuota(id, callback string, c Credential) (pluginapi.QuotaFetchResponse, error) {
	now := s.now()
	s.mu.Lock()
	old := s.quotas[id]
	old.Attempt = now
	s.quotas[id] = old
	s.mu.Unlock()
	r, e := s.do(callback, "GET", regionBase(c.Region)+"/api/billing/limits", credentialHeaders(c), nil)
	if e == nil && r.StatusCode != 200 {
		e = fault("upstream_error", "factory: quota endpoint rejected request", r.StatusCode)
	}
	var q pluginapi.QuotaFetchResponse
	if e == nil {
		q, e = normalizeQuota(r.Body)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old = s.quotas[id]
	if e != nil {
		old.Failed = true
		s.quotas[id] = old
		return q, e
	}
	// Replace quota only after fetching all six windows; failures must not clear blocks.
	old.Data = q
	old.Fetched = now
	old.Failed = false
	// Vendor 402/429 refusals are newer than potentially stale billing snapshots; retain unexpired blocks.
	for pool, until := range old.Block {
		if !now.Before(until) {
			delete(old.Block, pool)
		}
	}
	s.quotas[id] = old
	return q, nil
}
func quotaAllows(q QuotaState, pool string, now time.Time) bool {
	if until, ok := q.Block["Account"]; ok && now.Before(until) {
		return false
	}
	if until, ok := q.Block[pool]; ok && now.Before(until) {
		return false
	}
	for _, g := range q.Data.Groups {
		if g.DisplayName != pool {
			continue
		}
		for _, w := range g.Buckets {
			if w.RemainingFraction > 0 {
				continue
			}
			reset, e := time.Parse(time.RFC3339Nano, w.ResetTime)
			if e != nil || now.Before(reset) {
				return false
			}
		}
	}
	// Unknown or reset windows permit probing, not an assumption of sufficient quota.
	return true
}
func (s *Service) pick(r pluginapi.SchedulerPickRequest) pluginapi.SchedulerPickResponse {
	if r.Provider != "factory" {
		return pluginapi.SchedulerPickResponse{}
	}
	m, e := s.lookupModel(r.Model)
	if e != nil {
		return pluginapi.SchedulerPickResponse{Handled: true, Reject: true, RejectCode: "unknown_model", RejectReason: "factory: unknown model"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var available []string
	var rechecks []string
	for _, a := range r.Candidates {
		if a.Provider != "factory" {
			continue
		}
		q := s.quotas[a.ID]
		if quotaAllows(q, m.Pool(), s.now()) {
			available = append(available, a.ID)
		} else if s.now().Sub(q.Attempt) > quotaTTL && !s.now().Before(s.Reserved[a.ID]) {
			rechecks = append(rechecks, a.ID)
		}
	}
	if len(available) == 0 && len(rechecks) > 0 {
		id := rechecks[s.next%uint64(len(rechecks))]
		s.next++
		s.Reserved[id] = s.now().Add(quotaTTL)
		// Permit only the billing preflight in prepare, not inference on an exhausted pool.
		return pluginapi.SchedulerPickResponse{Handled: true, AuthID: id}
	}
	if len(available) == 0 {
		return pluginapi.SchedulerPickResponse{Handled: true, Reject: true, RejectCode: "factory_pool_exhausted", RejectReason: "factory: no available key for " + m.Pool()}
	}
	id := available[s.next%uint64(len(available))]
	s.next++
	return pluginapi.SchedulerPickResponse{Handled: true, AuthID: id}
}
func retrySeconds(h http.Header, now time.Time) int {
	val := h.Get("Retry-After")
	if n, e := strconv.Atoi(val); e == nil && n > 0 {
		return n
	}
	if t, e := http.ParseTime(val); e == nil && t.After(now) {
		return int(math.Ceil(t.Sub(now).Seconds()))
	}
	return 0
}
func (s *Service) upstreamError(id, pool string, status int, h http.Header, body []byte) *pluginabi.Error {
	n := retrySeconds(h, s.now())
	code := "upstream_error"
	// Never echo upstream bodies: they may leak keys, request content or account data into logs.
	message := "factory: upstream returned HTTP " + strconv.Itoa(status)
	if status == 429 {
		code = pluginabi.ErrorCodeTransientRateLimit
		message += " (RPM/capacity)"
	}
	isQuota := status == 402
	text := strings.ToLower(string(body))
	if status == http.StatusForbidden && h.Get("X-Factory-Upstream-Error") == "" {
		var refusal struct {
			Code  string          `json:"code"`
			Error json.RawMessage `json:"error"`
		}
		if json.Unmarshal(body, &refusal) == nil {
			var nested struct {
				Code string `json:"code"`
			}
			_ = json.Unmarshal(refusal.Error, &nested)
			if refusal.Code == "content_policy_rejected" || nested.Code == "content_policy_rejected" {
				return fault(pluginabi.ErrorCodeRequestScoped,
					"factory: content_policy_rejected (Factory usage policy; upstream HTTP 403, not an authentication or quota error)",
					http.StatusBadRequest)
			}
		}
	}
	accountBilling := strings.Contains(text, "insufficient_quota") || strings.Contains(text, "insufficient credit") || strings.Contains(text, "payment required") || strings.Contains(text, "billing") || strings.Contains(text, "balance")
	if status == 402 && accountBilling {
		pool = "Account"
	}
	if status == 429 {
		isQuota = strings.Contains(text, "quota") || strings.Contains(text, "usage limit") || strings.Contains(text, "usage_limit") || strings.Contains(text, "weekly limit") || strings.Contains(text, "monthly limit")
		if isQuota && accountBilling {
			pool = "Account"
		}
	}
	// Quota responses may use resetAt/resetTime/windowEnd; convert millisecond or ISO resets to RetryAfter.
	if isQuota && n == 0 {
		var obj map[string]any
		_ = json.Unmarshal(body, &obj)
		var walk func(map[string]any)
		walk = func(o map[string]any) {
			for k, v := range o {
				switch strings.ToLower(k) {
				case "resetat", "resettime", "resetsat", "windowend", "reset_at", "reset_time":
					b, _ := json.Marshal(v)
					if reset := endTime(b); reset != "" {
						if t, e := time.Parse(time.RFC3339Nano, reset); e == nil && t.After(s.now()) {
							n = int(math.Ceil(t.Sub(s.now()).Seconds()))
						}
					}
				}
				if sub, ok := v.(map[string]any); ok {
					walk(sub)
				}
			}
		}
		walk(obj)
	}
	if isQuota && pool != "" {
		s.mu.Lock()
		q := s.quotas[id]
		if q.Block == nil {
			q.Block = map[string]time.Time{}
		}
		delay := time.Minute
		if n > 0 {
			delay = time.Duration(n) * time.Second
		}
		q.Block[pool] = s.now().Add(delay)
		q.Failed = true
		s.quotas[id] = q
		s.mu.Unlock()
		// The ABI has no custom bucket scope. Cache blocks across models in the same pool;
		// request_scoped prevents host-wide account or long-lived model cooldowns for HTTP 402.
		// Never switch keys automatically within the current request.
		code = pluginabi.ErrorCodeRequestScoped
		message += " (" + pool + " quota exhausted)"
	} else if status == 400 || status == 403 || status == 404 || status == 413 || status == 422 {
		code = pluginabi.ErrorCodeRequestScoped
	}
	return &pluginabi.Error{Code: code, Message: message, HTTPStatus: status, RetryAfterSeconds: n, Retryable: status == 429 || status >= 500}
}
