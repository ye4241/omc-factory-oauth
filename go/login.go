package main

// WorkOS device-code and token-rotation logic is adapted from Magpie; see NOTICE.md for attribution and licensing.
import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

const workOSBase = "https://api.workos.com/user_management"
const factoryClientID = "client_01HNM792M5G5G1A2THWPXKFMXB"

type deviceSession struct {
	mu       sync.Mutex
	code     string
	expires  time.Time
	next     time.Time
	interval time.Duration
	auth     *pluginapi.AuthData
	failure  string
}

type workOSTokens struct {
	Access       string `json:"access_token"`
	Refresh      string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	Organization string `json:"organization_id"`
	Error        string `json:"error"`
	User         struct {
		Email string `json:"email"`
		ID    string `json:"id"`
	} `json:"user"`
}

func safeToken(v string) bool {
	return v != "" && strings.TrimSpace(v) == v && !strings.ContainsAny(v, "\r\n\t ")
}
func validOAuthEmail(email string) bool {
	if len(email) == 0 || len(email) > 160 {
		return false
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email {
		return false
	}
	for _, ch := range email {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || strings.ContainsRune("@._+-", ch)) {
			return false
		}
	}
	return true
}
func oauthID(c Credential) string {
	return "factory-" + c.Email + ".json"
}
func jwtClaims(access string) map[string]any {
	parts := strings.Split(access, ".")
	if len(parts) != 3 {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}
	var c map[string]any
	_ = json.Unmarshal(b, &c)
	return c // hints only; no local signature/authentication decisions
}
func claimString(c map[string]any, key string) string { v, _ := c[key].(string); return v }
func (s *Service) applyTokens(c Credential, t workOSTokens) (Credential, error) {
	if !safeToken(t.Access) {
		return c, fault("upstream_error", "factory: WorkOS returned no valid access token", 502)
	}
	c.Type, c.AuthKind, c.Key, c.AccessToken = "factory", "oauth", "", t.Access
	if t.Refresh != "" {
		c.RefreshToken = t.Refresh
	}
	if !safeToken(c.RefreshToken) {
		return c, fault("upstream_error", "factory: WorkOS returned no valid refresh token", 502)
	}
	claims := jwtClaims(t.Access)
	c.ExpiresAt = 0
	if exp, ok := claims["exp"].(float64); ok && exp > 0 {
		c.ExpiresAt = int64(exp)
	}
	if c.ExpiresAt == 0 && t.ExpiresIn > 0 {
		c.ExpiresAt = s.now().Unix() + t.ExpiresIn
	}
	if c.ExpiresAt <= s.now().Unix() {
		return c, fault("upstream_error", "factory: WorkOS returned no live token expiry", 502)
	}
	c.LastRefresh = s.now().UTC().Format(time.RFC3339)
	if t.Organization != "" {
		c.OrgID = t.Organization
	} else if org := claimString(claims, "org_id"); org != "" {
		c.OrgID = org
	}
	if t.User.Email != "" {
		c.Email = t.User.Email
	} else if c.Email == "" {
		c.Email = claimString(claims, "email")
	}
	if t.User.ID != "" {
		c.UserID = t.User.ID
	} else if c.UserID == "" {
		c.UserID = claimString(claims, "sub")
	}
	return c, nil
}
func (s *Service) workOS(callback, path string, form url.Values, out any) (int, error) {
	form.Set("client_id", factoryClientID)
	r, err := s.do(callback, http.MethodPost, workOSBase+path, http.Header{"Content-Type": {"application/x-www-form-urlencoded"}, "Accept": {"application/json"}}, []byte(form.Encode()))
	if err != nil {
		return 0, err
	}
	if json.Unmarshal(r.Body, out) != nil {
		return r.StatusCode, fault("upstream_error", "factory: invalid WorkOS response", 502)
	}
	return r.StatusCode, nil
}
func (s *Service) startLogin(r pluginapi.AuthLoginStartRequest, callback string) (pluginapi.AuthLoginStartResponse, error) {
	if r.Provider != "factory" {
		return pluginapi.AuthLoginStartResponse{}, fault("request_scoped", "factory: API keys require JSON credential upload; no native key input contract", 400)
	}
	var dc struct {
		Device   string `json:"device_code"`
		User     string `json:"user_code"`
		URI      string `json:"verification_uri"`
		Complete string `json:"verification_uri_complete"`
		Interval int64  `json:"interval"`
		Expires  int64  `json:"expires_in"`
	}
	status, err := s.workOS(callback, "/authorize/device", url.Values{}, &dc)
	if err != nil {
		return pluginapi.AuthLoginStartResponse{}, err
	}
	if status != 200 || !safeToken(dc.Device) || dc.User == "" || dc.Expires <= 0 || dc.Expires > 86400 {
		return pluginapi.AuthLoginStartResponse{}, fault("upstream_error", "factory: device authorization failed", 502)
	}
	target := dc.Complete
	if target == "" {
		target = dc.URI
		if u, e := url.Parse(target); e == nil {
			q := u.Query()
			q.Set("user_code", dc.User)
			u.RawQuery = q.Encode()
			target = u.String()
		}
	}
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !(u.Hostname() == "factory.ai" || strings.HasSuffix(u.Hostname(), ".factory.ai") || u.Hostname() == "workos.com" || strings.HasSuffix(u.Hostname(), ".workos.com")) || strings.Contains(target, dc.Device) {
		return pluginapi.AuthLoginStartResponse{}, fault("upstream_error", "factory: invalid device verification URL", 502)
	}
	interval := time.Duration(dc.Interval) * time.Second
	if interval < time.Second {
		interval = time.Second
	}
	if interval > time.Minute {
		interval = time.Minute
	}
	now := s.now()
	state := uuid.NewString()
	expires := now.Add(time.Duration(dc.Expires) * time.Second)
	s.mu.Lock()
	// Session contents, especially device_code, never leave process memory.
	for id, sess := range s.loginSessions {
		if !now.Before(sess.expires) {
			delete(s.loginSessions, id)
		}
	}
	if len(s.loginSessions) >= 256 {
		s.mu.Unlock()
		return pluginapi.AuthLoginStartResponse{}, fault("request_scoped", "factory: too many pending logins", 429)
	}
	s.loginSessions[state] = &deviceSession{code: dc.Device, expires: expires, next: now.Add(interval), interval: interval}
	s.mu.Unlock()
	return pluginapi.AuthLoginStartResponse{Provider: "factory", URL: target, State: state, ExpiresAt: expires}, nil
}
func loginFailure(message string) pluginapi.AuthLoginPollResponse {
	return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusError, Message: message}
}
func (s *Service) pollLogin(r pluginapi.AuthLoginPollRequest, callback string) (pluginapi.AuthLoginPollResponse, error) {
	s.mu.Lock()
	sess := s.loginSessions[r.State]
	s.mu.Unlock()
	if r.Provider != "factory" || sess == nil {
		return loginFailure("Factory login state is unknown or expired; start again"), nil
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if !s.now().Before(sess.expires) {
		sess.code = ""
		return loginFailure("Factory device code expired; start again"), nil
	}
	if sess.failure != "" {
		return loginFailure(sess.failure), nil
	}
	if sess.auth != nil {
		return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusSuccess, Auth: *sess.auth}, nil
	}
	pending := pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusPending}
	if s.now().Before(sess.next) {
		return pending, nil
	}
	sess.next = s.now().Add(sess.interval)
	var t workOSTokens
	status, err := s.workOS(callback, "/authenticate", url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "device_code": {sess.code}}, &t)
	// A transient failure must not destroy a still usable device session.
	if err != nil {
		return pending, nil
	}
	switch t.Error {
	case "authorization_pending":
		return pending, nil
	case "slow_down":
		sess.interval += time.Second
		sess.next = s.now().Add(sess.interval)
		return pending, nil
	case "expired_token":
		sess.failure = "Factory device code expired; start again"
	case "access_denied":
		sess.failure = "Factory sign-in was declined"
	case "":
		if status == 429 || status >= 500 {
			return pending, nil
		}
		if status == 200 {
			c, e := s.applyTokens(Credential{}, t)
			if e != nil {
				sess.failure = "Factory sign-in returned invalid tokens"
				break
			}
			// Clear the code as soon as exchanged. Subsequent failures cannot re-spend it.
			sess.code = ""
			c, e = s.finishLogin(c, callback)
			if e != nil {
				sess.failure = "Factory sign-in could not establish account identity"
				break
			}
			a, e := oauthAuth(c, "")
			if e != nil {
				sess.failure = "Factory sign-in returned invalid credentials"
				break
			}
			sess.auth = &a
			return pluginapi.AuthLoginPollResponse{Status: pluginapi.AuthLoginStatusSuccess, Auth: a}, nil
		}
		sess.failure = "Factory sign-in failed; start again"
	default:
		sess.failure = "Factory sign-in was refused; start again"
	}
	sess.code = ""
	return loginFailure(sess.failure), nil
}

func (s *Service) renew(c Credential, callback, org string) (Credential, error) {
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.RefreshToken}}
	if org != "" {
		form.Set("organization_id", org)
	}
	var t workOSTokens
	status, err := s.workOS(callback, "/authenticate", form, &t)
	if err != nil {
		return c, err
	}
	if status != 200 || t.Error != "" {
		if status >= 400 && status < 500 && status != 429 {
			return c, fault("invalid_grant", "factory: invalid_grant: refresh token refused; sign in again", 401)
		}
		return c, fault("upstream_error", "factory: token refresh temporarily unavailable", 502)
	}
	return s.applyTokens(c, t)
}
func (s *Service) finishLogin(c Credential, callback string) (Credential, error) {
	if c.OrgID == "" && claimString(jwtClaims(c.AccessToken), "external_org_id") == "" {
		h := headers(c.AccessToken)
		if r, e := s.do(callback, "GET", regionBase(c.Region)+"/api/cli/org", h, nil); e == nil && r.StatusCode == 200 {
			var orgs struct {
				IDs []string `json:"workosOrgIds"`
			}
			if json.Unmarshal(r.Body, &orgs) == nil && len(orgs.IDs) > 0 && orgs.IDs[0] != "" {
				renewed, e := s.renew(c, callback, orgs.IDs[0])
				if e != nil {
					return c, e
				}
				c = renewed
				c.OrgID = orgs.IDs[0]
			}
		}
	}
	c = s.reconcileOAuth(c, callback)
	if c.Email == "" && c.UserID == "" {
		return c, fault("upstream_error", "factory: account identity unavailable", 502)
	}
	return c, nil
}
func (s *Service) reconcileOAuth(c Credential, callback string) Credential {
	h := headers(c.AccessToken)
	h.Set("X-Factory-Whoami-Extended", "true")
	if c.ActiveOrganizationID != "" {
		h.Set("X-Factory-Org-Id", c.ActiveOrganizationID)
	}
	target := regionBase(c.Region) + "/api/cli/whoami"
	r, e := s.do(callback, "GET", target, h, nil)
	if e == nil && r.StatusCode == 403 && c.ActiveOrganizationID != "" {
		h.Del("X-Factory-Org-Id")
		r, e = s.do(callback, "GET", target, h, nil)
	}
	if e != nil || r.StatusCode != 200 {
		return c
	}
	var who struct {
		Org    string `json:"orgId"`
		Region string `json:"region"`
		Host   string `json:"premBaseHostV2"`
		Email  string `json:"email"`
		User   string `json:"userId"`
	}
	if json.Unmarshal(r.Body, &who) != nil || (who.Region != "" && who.Region != "us" && who.Region != "eu") || strings.ContainsAny(who.Org, "\r\n") {
		return c
	}
	if who.Host != "" {
		if _, e := s.validateHost(context.Background(), who.Host); e != nil {
			return c
		}
	}
	c.ActiveOrganizationID, c.Region, c.Host = who.Org, who.Region, who.Host
	if c.Email == "" {
		c.Email = who.Email
	}
	if validUserID(who.User) {
		c.UserID = who.User
	}
	return c
}
func oauthAuth(c Credential, id string) (pluginapi.AuthData, error) {
	if id == "" {
		if !validOAuthEmail(c.Email) {
			return pluginapi.AuthData{}, fault("upstream_error", "factory: account email unavailable or invalid", 502)
		}
		c.Label = c.Email
		id = oauthID(c)
	}
	c.Key = "" // Never duplicate OAuth tokens in api_key.
	b, err := json.Marshal(c)
	if err != nil {
		return pluginapi.AuthData{}, err
	}
	p, err := parseAuth(pluginapi.AuthParseRequest{RawJSON: b, FileName: id})
	return p.Auth, err
}
func (s *Service) refreshAuth(r pluginapi.AuthRefreshRequest, callback string) (pluginapi.AuthRefreshResponse, error) {
	c, err := credential(r.StorageJSON)
	if err != nil {
		return pluginapi.AuthRefreshResponse{}, err
	}
	if c.AuthKind != "oauth" {
		p, e := parseAuth(pluginapi.AuthParseRequest{RawJSON: r.StorageJSON, FileName: r.AuthID})
		return pluginapi.AuthRefreshResponse{Auth: p.Auth}, e
	}
	// Per-auth and per-spent-token locks cover retries, including two records
	// referring to the same rotating refresh token. No network under Service.mu.
	lockKey := "auth:" + oauthID(c)
	lock, _ := s.refreshLocks.LoadOrStore(lockKey, &sync.Mutex{})
	l := lock.(*sync.Mutex)
	l.Lock()
	defer l.Unlock()
	spent := keyID(c.RefreshToken)
	lock, _ = s.refreshLocks.LoadOrStore("token:"+spent, &sync.Mutex{})
	l2 := lock.(*sync.Mutex)
	l2.Lock()
	defer l2.Unlock()
	s.mu.Lock()
	got, already := s.renewed[spent]
	if already {
		c = got
		// Follow rotations so even a much older snapshot never spends an old token.
		for i := 0; i < 64; i++ {
			next, ok := s.renewed[keyID(c.RefreshToken)]
			if !ok || next.RefreshToken == c.RefreshToken {
				break
			}
			c = next
		}
	}
	s.mu.Unlock()
	if !already || c.ExpiresAt <= s.now().Add(30*time.Second).Unix() {
		currentSpent := keyID(c.RefreshToken)
		c, err = s.renew(c, callback, "")
		if err != nil {
			return pluginapi.AuthRefreshResponse{}, err
		}
		// Remember the rotation before optional reconciliation or host persistence.
		s.mu.Lock()
		s.renewed[currentSpent] = c
		s.renewed[spent] = c
		s.mu.Unlock()
		c = s.reconcileOAuth(c, callback)
		s.mu.Lock()
		s.renewed[currentSpent] = c
		s.renewed[spent] = c
		s.mu.Unlock()
	}
	a, err := oauthAuth(c, r.AuthID)
	if err != nil {
		return pluginapi.AuthRefreshResponse{}, err
	}
	next := time.Unix(c.ExpiresAt, 0).Add(-5 * time.Minute)
	if !next.After(s.now()) {
		next = s.now().Add(time.Second)
	}
	a.NextRefreshAfter = next
	return pluginapi.AuthRefreshResponse{Auth: a, NextRefreshAfter: next}, nil
}
