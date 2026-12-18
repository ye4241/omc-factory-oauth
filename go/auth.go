package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

type Credential struct {
	Type                 string `json:"type"`
	Key                  string `json:"api_key"`
	Label                string `json:"label"`
	Disabled             bool   `json:"disabled"`
	Region               string `json:"region"`
	Host                 string `json:"premBaseHostV2"`
	AuthKind             string `json:"auth_kind,omitempty"`
	AccessToken          string `json:"access_token,omitempty"`
	RefreshToken         string `json:"refresh_token,omitempty"`
	ExpiresAt            int64  `json:"expires_at,omitempty"`
	LastRefresh          string `json:"last_refresh,omitempty"`
	Email                string `json:"email,omitempty"`
	UserID               string `json:"userid,omitempty"`
	OrgID                string `json:"orgId,omitempty"`
	ActiveOrganizationID string `json:"activeOrganizationId,omitempty"`
}

func credential(raw []byte) (Credential, error) {
	var c Credential
	if json.Unmarshal(raw, &c) != nil || c.Type != "factory" {
		return c, fault("request_scoped", "factory: invalid credential JSON", 400)
	}
	if c.AuthKind == "oauth" {
		if !safeToken(c.AccessToken) || !safeToken(c.RefreshToken) || c.ExpiresAt <= 0 || c.Key != "" || strings.ContainsAny(c.ActiveOrganizationID, "\r\n") {
			return c, fault("request_scoped", "factory: invalid OAuth credential JSON", 400)
		}
		// Key is only the in-memory bearer used by executor/quota, never persisted for OAuth.
		c.Key = c.AccessToken
	} else if (c.AuthKind != "" && c.AuthKind != "api_key") || !strings.HasPrefix(c.Key, "fk-") || len(c.Key) <= 3 || !safeToken(c.Key) || c.AccessToken != "" || c.RefreshToken != "" {
		return c, fault("request_scoped", "factory: invalid key credential JSON", 400)
	}
	if c.Region != "" && c.Region != "us" && c.Region != "eu" {
		return c, fault("request_scoped", "factory: unknown region", 400)
	}
	return c, nil
}
func parseAuth(r pluginapi.AuthParseRequest) (pluginapi.AuthParseResponse, error) {
	var typ struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(r.RawJSON, &typ) != nil || typ.Type != "factory" {
		return pluginapi.AuthParseResponse{}, nil
	}
	c, e := credential(r.RawJSON)
	if e != nil {
		return pluginapi.AuthParseResponse{}, e
	}
	id := r.FileName
	if id == "" {
		if c.AuthKind == "oauth" {
			if !validOAuthEmail(c.Email) {
				return pluginapi.AuthParseResponse{}, fault("request_scoped", "factory: invalid account email", 400)
			}
			id = oauthID(c)
		} else {
			id = keyID(c.Key) + ".json"
		}
	}
	label := c.Label
	if label == "" {
		label = c.UserID
		if c.AuthKind == "oauth" {
			label = c.Email
		}
		if label == "" {
			label = id
		}
	}
	if c.AuthKind == "oauth" {
		meta := map[string]any{"type": "factory", "auth_kind": "oauth", "label": label, "email": c.Email, "userid": c.UserID, "orgId": c.OrgID, "expires_at": c.ExpiresAt, "refresh_interval_seconds": 300}
		if c.LastRefresh != "" {
			meta["last_refresh"] = c.LastRefresh
		}
		nextRefresh := time.Unix(c.ExpiresAt, 0).Add(-5 * time.Minute)
		return pluginapi.AuthParseResponse{Handled: true, Auth: pluginapi.AuthData{Provider: "factory", ID: id, FileName: r.FileName, Label: label, Disabled: c.Disabled, StorageJSON: r.RawJSON, Attributes: map[string]string{"auth_kind": "oauth"}, Metadata: meta, NextRefreshAfter: nextRefresh}}, nil
	}
	return pluginapi.AuthParseResponse{Handled: true, Auth: pluginapi.AuthData{Provider: "factory", ID: id, FileName: r.FileName, Label: label, Disabled: c.Disabled, StorageJSON: r.RawJSON, Attributes: map[string]string{"auth_kind": "api_key"}, Metadata: map[string]any{"type": "factory", "label": label}}}, nil
}
func validUserID(id string) bool {
	if len(id) == 0 || len(id) > 160 {
		return false
	}
	for _, ch := range id {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '_' || ch == '-') {
			return false
		}
	}
	return true
}

func keyID(key string) string { b := sha256.Sum256([]byte(key)); return hex.EncodeToString(b[:12]) }
func fault(code, msg string, status int) *pluginabi.Error {
	return &pluginabi.Error{Code: code, Message: msg, HTTPStatus: status}
}

// Never forward client headers to Factory or set an org header for API key authentication.
func headers(key string) http.Header {
	return http.Header{"Authorization": {"Bearer " + key}, "Content-Type": {"application/json"}, "Accept": {"application/json"}, "X-Factory-Client": {"cli"}, "X-Client-Version": {"1.24.0"}, "User-Agent": {"factory-cli/1.24.0"}}
}
func credentialHeaders(c Credential) http.Header {
	h := headers(c.Key)
	if c.AuthKind == "oauth" && c.ActiveOrganizationID != "" {
		h.Set("X-Factory-Org-Id", c.ActiveOrganizationID)
	}
	return h
}
func regionBase(region string) string {
	if region == "eu" {
		return "https://api.eu.factory.ai"
	}
	return "https://api.factory.ai"
}

type resolver func(context.Context, string) ([]net.IPAddr, error)
type HostPolicy struct {
	Allow   []string
	Resolve resolver
}

func (p HostPolicy) Validate(ctx context.Context, host string) (string, error) {
	if !strings.Contains(host, "://") {
		host = "https://" + host
	}
	u, e := url.Parse(host)
	fail := func() (string, error) { return "", fault("request_scoped", "factory: untrusted upstream host", 400) }
	if e != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Port() != "" && u.Port() != "443") {
		return fail()
	}
	h := strings.ToLower(u.Hostname())
	if h == "" || strings.HasSuffix(h, ".") || net.ParseIP(h) != nil || h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return fail()
	}
	trusted := h == "factory.ai" || strings.HasSuffix(h, ".factory.ai")
	for _, a := range p.Allow {
		if h == strings.ToLower(a) {
			trusted = true
		}
	}
	if !trusted {
		return fail()
	}
	resolve := p.Resolve
	if resolve == nil {
		resolve = net.DefaultResolver.LookupIPAddr
	}
	ips, e := resolve(ctx, h)
	if e != nil || len(ips) == 0 {
		return fail()
	}
	for _, a := range ips {
		if !a.IP.IsGlobalUnicast() || a.IP.IsPrivate() || a.IP.IsLoopback() || a.IP.IsLinkLocalUnicast() || a.IP.IsUnspecified() {
			return fail()
		}
	}
	return "https://" + h, nil
}

type RPC func(string, any) (json.RawMessage, error)
type Identity struct {
	Credential Credential
	Expires    time.Time
}
type Service struct {
	RPC           RPC
	Policy        HostPolicy
	Now           func() time.Time
	mu            sync.Mutex
	modelPrefix   string
	identities    map[string]Identity
	quotas        map[string]QuotaState
	next          uint64
	streams       map[string]bool
	stopping      bool
	Session       string
	Reserved      map[string]time.Time
	loginSessions map[string]*deviceSession
	refreshLocks  sync.Map              // keyed by SHA-256 refresh token, never raw token
	renewed       map[string]Credential // spent refresh hash -> latest persisted credential

	wg sync.WaitGroup
}

func newService(rpc RPC) *Service {
	return &Service{RPC: rpc, Now: time.Now, modelPrefix: defaultModelPrefix, loginSessions: map[string]*deviceSession{}, renewed: map[string]Credential{}, identities: map[string]Identity{}, quotas: map[string]QuotaState{}, streams: map[string]bool{}, Session: uuid.NewString(), Reserved: map[string]time.Time{}}
}

var service = newService(callHost)

func (s *Service) now() time.Time { return s.Now() }
func (s *Service) currentModelPrefix() string {
	s.mu.Lock()
	prefix := s.modelPrefix
	s.mu.Unlock()
	return prefix
}
func (s *Service) lookupModel(id string) (Model, error) {
	return lookupWithPrefix(id, s.currentModelPrefix())
}
func (s *Service) models() pluginapi.ModelResponse {
	return modelsWithPrefix(s.now(), s.currentModelPrefix())
}
func (s *Service) do(callback, method, target string, h http.Header, b []byte) (pluginapi.HTTPResponse, error) {
	raw, e := s.RPC(pluginabi.MethodHostHTTPDo, map[string]any{"host_callback_id": callback, "method": method, "url": target, "headers": h, "body": b})
	if e != nil {
		return pluginapi.HTTPResponse{}, fault("upstream_error", "factory: upstream transport failed", 502)
	}
	var r pluginapi.HTTPResponse
	if json.Unmarshal(raw, &r) != nil {
		return r, fault("upstream_error", "factory: invalid host HTTP response", 502)
	}
	return r, nil
}
func (s *Service) validateHost(ctx context.Context, host string) (string, error) {
	s.mu.Lock()
	policy := s.Policy
	policy.Allow = append([]string(nil), policy.Allow...)
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return policy.Validate(ctx, host)
}

func (s *Service) identity(ctx context.Context, c Credential, callback string) (Credential, error) {
	if c.AuthKind == "oauth" && c.ExpiresAt <= s.now().Unix() {
		return c, fault("auth_invalid", "factory: access token expired; host refresh required", 401)
	}
	id := keyID(c.Key + "\x00" + c.ActiveOrganizationID)
	if c.AuthKind != "oauth" {
		id = keyID(c.Key + "\x00" + c.Region)
	}
	s.mu.Lock()
	cached, ok := s.identities[id]
	s.mu.Unlock()
	if ok && s.now().Before(cached.Expires) {
		// Cached routing must not replace the caller's live OAuth bearer or expiry.
		if c.AuthKind == "oauth" || c.Region == "" {
			c.Region = cached.Credential.Region
		}
		c.Host = cached.Credential.Host
		c.Email = cached.Credential.Email
		c.UserID = cached.Credential.UserID
		if c.AuthKind == "oauth" {
			c.ActiveOrganizationID = cached.Credential.ActiveOrganizationID
		}
	} else {
		// Query whoami on the regional control plane; never send a key to an unvalidated custom host.
		h := credentialHeaders(c)
		h.Set("X-Factory-Whoami-Extended", "true")
		r, e := s.do(callback, "GET", regionBase(c.Region)+"/api/cli/whoami", h, nil)
		if e != nil {
			return c, e
		}
		if r.StatusCode != 200 {
			return c, s.upstreamError(id, "", r.StatusCode, r.Headers, r.Body)
		}
		var who struct {
			OrgID  string `json:"orgId"`
			Region string `json:"region"`
			Host   string `json:"premBaseHostV2"`
			Email  string `json:"email"`
			UserID string `json:"userId"`
		}
		if json.Unmarshal(r.Body, &who) != nil {
			return c, fault("upstream_error", "factory: invalid whoami JSON", 502)
		}
		if who.Region != "" && who.Region != "us" && who.Region != "eu" {
			return c, fault("upstream_error", "factory: unknown whoami region", 502)
		}
		if c.AuthKind != "oauth" && c.Region != "" && who.Region != "" && c.Region != who.Region {
			return c, fault("request_scoped", "factory: account region does not match selected region", 409)
		}
		if c.AuthKind == "oauth" || c.Region == "" {
			c.Region = who.Region
		}
		if !strings.ContainsAny(who.Email, "\r\n") && len(who.Email) <= 320 && who.Email != "" {
			c.Email = who.Email
		}
		if !strings.ContainsAny(who.UserID, "\r\n") && len(who.UserID) <= 256 && who.UserID != "" {
			c.UserID = who.UserID
		}
		if c.AuthKind == "oauth" && who.OrgID != "" && !strings.ContainsAny(who.OrgID, "\r\n") {
			c.ActiveOrganizationID = who.OrgID
		}
		c.Host = who.Host
		target := c.Host
		if target == "" {
			target = regionBase(c.Region)
		}
		if _, e = s.validateHost(ctx, target); e != nil {
			return c, e
		}
		s.mu.Lock()
		s.identities[id] = Identity{c, s.now().Add(10 * time.Minute)}
		s.mu.Unlock()
	}
	target := c.Host
	if target == "" {
		target = regionBase(c.Region)
	}
	// Revalidate DNS before each call; the host transport still controls connections and proxy policy.
	valid, e := s.validateHost(ctx, target)
	if e != nil {
		return c, e
	}
	c.Host = valid
	return c, nil
}
func (s *Service) Shutdown() {
	s.mu.Lock()
	s.stopping = true
	ids := make([]string, 0, len(s.streams))
	for id := range s.streams {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		_, _ = s.RPC(pluginabi.MethodHostHTTPStreamClose, map[string]string{"stream_id": id})
	}
	s.wg.Wait()
}
func asABI(e error) *pluginabi.Error {
	var pe *pluginabi.Error
	if errors.As(e, &pe) {
		return pe
	}
	return fault("upstream_error", "factory: operation failed", 502)
}
