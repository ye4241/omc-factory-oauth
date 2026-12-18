package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestOAuthFileNamesExpirationAndRefreshRefusal(t *testing.T) {
	now := time.Unix(1800000000, 0)
	for _, email := range []string{"offline@example.invalid", "person+test@example.invalid"} {
		c := Credential{Type: "factory", AuthKind: "oauth", AccessToken: "mock-access", RefreshToken: "mock-refresh", ExpiresAt: now.Add(time.Hour).Unix(), Email: email, UserID: "mock-user"}
		a, err := oauthAuth(c, "")
		if err != nil {
			t.Fatal(err)
		}
		if a.FileName != "factory-"+email+".json" || a.Label != email || a.Metadata["email"] != email {
			t.Fatal("OAuth identity must use email")
		}
		auth := &coreauth.Auth{Provider: a.Provider, Metadata: a.Metadata, Attributes: a.Attributes}
		expiry, ok := auth.ExpirationTime()
		if !ok || !expiry.Equal(now.Add(time.Hour)) || a.Metadata["auth_kind"] != "oauth" || a.Metadata["refresh_interval_seconds"] != 300 || !a.NextRefreshAfter.Equal(now.Add(55*time.Minute)) {
			t.Fatal("CPA v8.0.67 does not recognize OAuth expiration")
		}
		if _, hasLast := a.Metadata["last_refresh"]; hasLast {
			t.Fatal("unset last_refresh should be omitted")
		}
	}
	keyParsed, err := parseAuth(pluginapi.AuthParseRequest{RawJSON: raw(map[string]any{"type": "factory", "api_key": "fk-offline-key", "region": "us"}), FileName: "factory-user.json"})
	if err != nil || !keyParsed.Handled {
		t.Fatalf("API key parse failed: %v", err)
	}
	for _, k := range []string{"refresh_interval_seconds", "expires_at", "last_refresh"} {
		if _, exists := keyParsed.Auth.Metadata[k]; exists {
			t.Fatalf("API key credential must not expose OAuth refresh metadata %s", k)
		}
	}
	if !keyParsed.Auth.NextRefreshAfter.IsZero() {
		t.Fatal("API key credential must not set NextRefreshAfter")
	}
	for _, status := range []int{400, 401, 429, 503} {
		s := loginService(t, func(string, http.Header, url.Values) (int, any) {
			return status, map[string]any{"error": "invalid_grant", "error_description": "private-token-not-for-errors"}
		})
		s.Now = func() time.Time { return now }
		c := Credential{Type: "factory", AuthKind: "oauth", AccessToken: "mock-access", RefreshToken: "mock-refresh", ExpiresAt: now.Add(time.Hour).Unix()}
		a, err := oauthAuth(c, "test-oauth.json")
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.refreshAuth(pluginapi.AuthRefreshRequest{AuthID: a.ID, StorageJSON: a.StorageJSON}, "offline-host")
		if err == nil {
			t.Fatal("refresh refusal swallowed")
		}
		e := asABI(err)
		if strings.Contains(e.Message, "private-token") || (status < 429 && (e.Code != "invalid_grant" || e.HTTPStatus != 401)) || (status >= 429 && e.HTTPStatus != 502) {
			t.Fatal("incorrect refresh error scope", e)
		}
	}
}

// No sockets, DNS, OAuth, or inference: the host HTTP ABI is answered in-memory.
func loginService(t *testing.T, handler func(string, http.Header, url.Values) (int, any)) *Service {
	t.Helper()
	s := newService(func(method string, payload any) (json.RawMessage, error) {
		t.Helper()
		if method != pluginabi.MethodHostHTTPDo {
			t.Fatalf("unexpected RPC %s", method)
		}
		var r struct {
			Callback string      `json:"host_callback_id"`
			Method   string      `json:"method"`
			URL      string      `json:"url"`
			Headers  http.Header `json:"headers"`
			Body     []byte      `json:"body"`
		}
		if err := json.Unmarshal(raw(payload), &r); err != nil {
			t.Fatal(err)
		}
		if r.Callback != "offline-host" {
			t.Fatal("host callback was not forwarded")
		}
		u, err := url.Parse(r.URL)
		if err != nil {
			t.Fatal(err)
		}
		if u.Scheme != "https" || (u.Host != "api.workos.com" && u.Host != "api.factory.ai" && u.Host != "api.eu.factory.ai") {
			t.Fatal("unexpected upstream URL")
		}
		if u.Host == "api.workos.com" && (r.Method != "POST" || r.Headers.Get("Content-Type") != "application/x-www-form-urlencoded" || r.Headers.Get("Authorization") != "") {
			t.Fatal("invalid WorkOS request headers")
		}
		form, err := url.ParseQuery(string(r.Body))
		if err != nil {
			t.Fatal(err)
		}
		if u.Host == "api.workos.com" && form.Get("client_id") != factoryClientID {
			t.Fatal("missing WorkOS client ID")
		}
		status, body := handler(u.Path, r.Headers, form)
		return raw(pluginapi.HTTPResponse{StatusCode: status, Body: raw(body)}), nil
	})
	s.Policy.Resolve = goodResolve
	return s
}
func deviceReply() any {
	return map[string]any{"device_code": "private-device-mock", "user_code": "USER-CODE", "verification_uri_complete": "https://auth.factory.ai/device?user_code=USER-CODE", "interval": 2, "expires_in": 300}
}
func jwtMock(exp time.Time, org bool) string {
	claims := map[string]any{"exp": exp.Unix(), "sub": "mock-user", "email": "offline@example.invalid"}
	if org {
		claims["org_id"] = "org-mock"
	}
	return "mock." + base64.RawURLEncoding.EncodeToString(raw(claims)) + ".signature"
}
func startOffline(t *testing.T, s *Service) pluginapi.AuthLoginStartResponse {
	t.Helper()
	out, err := s.dispatch(pluginabi.MethodAuthLoginStart, raw(map[string]any{"Provider": "factory", "host_callback_id": "offline-host", "Metadata": map[string]any{"device_code": "do-not-trust-query", "api_key": "do-not-echo-query"}}))
	if err != nil {
		t.Fatal(err)
	}
	r := out.(pluginapi.AuthLoginStartResponse)
	if r.State == "" || r.State == "private-device-mock" || strings.Contains(r.URL, "private-device-mock") || len(r.Metadata) != 0 {
		t.Fatal("sensitive session leaked")
	}
	return r
}
func pollOffline(t *testing.T, s *Service, state string) pluginapi.AuthLoginPollResponse {
	t.Helper()
	out, err := s.dispatch(pluginabi.MethodAuthLoginPoll, raw(map[string]any{"Provider": "factory", "State": state, "host_callback_id": "offline-host"}))
	if err != nil {
		t.Fatal(err)
	}
	return out.(pluginapi.AuthLoginPollResponse)
}
func TestDeviceLoginPendingSlowDownAndSuccess(t *testing.T) {
	now := time.Unix(1800000000, 0)
	polls := 0
	s := loginService(t, func(path string, h http.Header, form url.Values) (int, any) {
		switch path {
		case "/user_management/authorize/device":
			return 200, deviceReply()
		case "/user_management/authenticate":
			if form.Get("device_code") != "private-device-mock" || form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:device_code" {
				t.Fatal("bad device form")
			}
			polls++
			if polls == 1 {
				return 400, map[string]any{"error": "authorization_pending"}
			}
			if polls == 2 {
				return 400, map[string]any{"error": "slow_down"}
			}
			return 200, map[string]any{"access_token": jwtMock(now.Add(time.Hour), true), "refresh_token": "refresh-offline-1"}
		case "/api/cli/whoami":
			if !strings.HasPrefix(h.Get("Authorization"), "Bearer mock.") || h.Get("X-Factory-Whoami-Extended") != "true" {
				t.Fatal("missing OAuth identity headers")
			}
			return 200, map[string]any{"orgId": "active-org", "region": "eu", "premBaseHostV2": "tenant.factory.ai", "userId": "user_factory_42"}
		default:
			t.Fatalf("unexpected request %s", path)
			return 500, nil
		}
	})
	s.Now = func() time.Time { return now }
	started := startOffline(t, s)
	if r := pollOffline(t, s, started.State); r.Status != pluginapi.AuthLoginStatusPending || polls != 0 {
		t.Fatal("did not throttle initial poll")
	}
	now = now.Add(2 * time.Second)
	if r := pollOffline(t, s, started.State); r.Status != pluginapi.AuthLoginStatusPending || polls != 1 {
		t.Fatal("pending failed")
	}
	now = now.Add(2 * time.Second)
	if r := pollOffline(t, s, started.State); r.Status != pluginapi.AuthLoginStatusPending || polls != 2 {
		t.Fatal("slowdown failed")
	}
	now = now.Add(2 * time.Second)
	_ = pollOffline(t, s, started.State)
	if polls != 2 {
		t.Fatal("slowdown not honored")
	}
	now = now.Add(time.Second)
	r := pollOffline(t, s, started.State)
	if r.Status != pluginapi.AuthLoginStatusSuccess || r.Auth.Provider != "factory" || r.Auth.ID != "factory-offline@example.invalid.json" {
		t.Fatalf("login failed: %+v", r)
	}
	c, err := credential(r.Auth.StorageJSON)
	if err != nil || c.Key != c.AccessToken || c.ActiveOrganizationID != "active-org" || c.Region != "eu" || c.Host != "tenant.factory.ai" || c.Email != "offline@example.invalid" || c.UserID != "user_factory_42" {
		t.Fatal("OAuth identity storage failed", err)
	}
	var stored map[string]any
	_ = json.Unmarshal(r.Auth.StorageJSON, &stored)
	if stored["api_key"] != "" || stored["auth_kind"] != "oauth" {
		t.Fatal("OAuth persisted as api_key")
	}
	if credentialHeaders(c).Get("X-Factory-Org-Id") != "active-org" {
		t.Fatal("missing OAuth organization")
	}
	meta := string(raw(r.Auth.Metadata))
	if strings.Contains(meta, "refresh-offline") || strings.Contains(meta, "mock.") || strings.Contains(meta, "private-device") || r.Auth.Metadata["refresh_interval_seconds"] != 300 || r.Auth.Metadata["expires_at"] != c.ExpiresAt || r.Auth.Metadata["last_refresh"] != now.UTC().Format(time.RFC3339) || r.Auth.NextRefreshAfter.IsZero() {
		t.Fatal("incorrect refresh metadata")
	}
	again := pollOffline(t, s, started.State)
	if again.Status != pluginapi.AuthLoginStatusSuccess || polls != 3 || string(again.Auth.StorageJSON) != string(r.Auth.StorageJSON) {
		t.Fatal("successful device grant spent twice")
	}
	if s.loginSessions[started.State].code != "" {
		t.Fatal("spent device code retained")
	}
}
func TestDeviceTerminalStatusesAndRestart(t *testing.T) {
	for _, scenario := range []string{"expired_token", "access_denied", "unknown_error", "local-expiry", "restart"} {
		t.Run(scenario, func(t *testing.T) {
			now := time.Unix(1800000000, 0)
			calls := 0
			s := loginService(t, func(path string, _ http.Header, _ url.Values) (int, any) {
				if path == "/user_management/authorize/device" {
					return 200, deviceReply()
				}
				calls++
				return 400, map[string]any{"error": scenario, "error_description": "do-not-echo-device-or-token"}
			})
			s.Now = func() time.Time { return now }
			started := startOffline(t, s)
			now = now.Add(3 * time.Second)
			if scenario == "local-expiry" {
				now = now.Add(10 * time.Minute)
			}
			if scenario == "restart" {
				s.mu.Lock()
				s.loginSessions = map[string]*deviceSession{}
				s.mu.Unlock()
			}
			r := pollOffline(t, s, started.State)
			if r.Status != pluginapi.AuthLoginStatusError || strings.Contains(r.Message, "do-not-echo") {
				t.Fatal("terminal failure not sanitized")
			}
			_ = pollOffline(t, s, started.State)
			if calls > 1 || ((scenario == "local-expiry" || scenario == "restart") && calls != 0) {
				t.Fatal("terminal device re-polled")
			}
		})
	}
}
func TestDeviceOrgSelectionAndWhoami(t *testing.T) {
	now := time.Unix(1800000000, 0)
	renewals := 0
	s := loginService(t, func(path string, h http.Header, f url.Values) (int, any) {
		switch path {
		case "/user_management/authorize/device":
			return 200, deviceReply()
		case "/user_management/authenticate":
			if f.Get("grant_type") == "refresh_token" {
				renewals++
				if f.Get("organization_id") != "chosen-org" || f.Get("refresh_token") != "initial-refresh" {
					t.Fatal("wrong org refresh")
				}
				return 200, map[string]any{"access_token": jwtMock(now.Add(time.Hour), true), "refresh_token": "selected-refresh"}
			}
			return 200, map[string]any{"access_token": jwtMock(now.Add(time.Hour), false), "refresh_token": "initial-refresh"}
		case "/api/cli/org":
			if h.Get("X-Factory-Org-Id") != "" {
				t.Fatal("org lookup sent org header")
			}
			return 200, map[string]any{"workosOrgIds": []string{"chosen-org"}}
		case "/api/cli/whoami":
			return 200, map[string]any{"orgId": "chosen-org", "region": "us"}
		default:
			t.Fatal(path)
			return 500, nil
		}
	})
	s.Now = func() time.Time { return now }
	started := startOffline(t, s)
	now = now.Add(3 * time.Second)
	r := pollOffline(t, s, started.State)
	c, err := credential(r.Auth.StorageJSON)
	if r.Status != pluginapi.AuthLoginStatusSuccess || err != nil || c.OrgID != "chosen-org" || c.RefreshToken != "selected-refresh" || renewals != 1 {
		t.Fatal("organization selection failed", err)
	}
}
func TestRefreshRotationConcurrentStaleSnapshots(t *testing.T) {
	now := time.Unix(1800000000, 0)
	var countMu sync.Mutex
	renewals := 0
	s := loginService(t, func(path string, h http.Header, f url.Values) (int, any) {
		if path == "/api/cli/whoami" {
			if h.Get("X-Factory-Org-Id") != "active-org" {
				t.Error("refresh lost org")
			}
			return 200, map[string]any{"orgId": "active-org", "region": "eu"}
		}
		if path != "/user_management/authenticate" || f.Get("grant_type") != "refresh_token" || f.Get("organization_id") != "" {
			t.Error("invalid refresh request")
		}
		countMu.Lock()
		defer countMu.Unlock()
		renewals++
		if renewals == 1 && f.Get("refresh_token") == "" {
			t.Error("wrong initial refresh")
		}
		if renewals == 2 && f.Get("refresh_token") != "rotated-refresh" {
			t.Error("stale token spent")
		}
		refresh := "rotated-refresh"
		if renewals > 1 {
			refresh = "newest-refresh"
		}
		return 200, map[string]any{"access_token": jwtMock(now.Add(time.Hour), true), "refresh_token": refresh}
	})
	s.Now = func() time.Time { return now }
	c := Credential{Type: "factory", AuthKind: "oauth", AccessToken: jwtMock(now.Add(-time.Second), true), RefreshToken: "spent-refresh", ExpiresAt: now.Add(-time.Second).Unix(), Email: "offline@example.invalid", UserID: "mock-user", OrgID: "org-mock", ActiveOrganizationID: "active-org"}
	a, err := oauthAuth(c, "existing-oauth.json")
	if err != nil {
		t.Fatal(err)
	}
	r := pluginapi.AuthRefreshRequest{AuthID: a.ID, StorageJSON: a.StorageJSON}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, e := s.dispatch(pluginabi.MethodAuthRefresh, raw(map[string]any{"AuthID": r.AuthID, "StorageJSON": r.StorageJSON, "host_callback_id": "offline-host"}))
			if e != nil {
				t.Error(e)
				return
			}
			got := out.(pluginapi.AuthRefreshResponse)
			if got.Auth.Metadata["expires_at"] != now.Add(time.Hour).Unix() || got.Auth.Metadata["refresh_interval_seconds"] != 300 || got.Auth.Metadata["last_refresh"] != now.UTC().Format(time.RFC3339) || got.Auth.Attributes["auth_kind"] != "oauth" || got.NextRefreshAfter.IsZero() {
				t.Error("missing auto refresh metadata")
			}
		}()
	}
	wg.Wait()
	if renewals != 1 {
		t.Fatalf("spent token reused %d times", renewals)
	}
	now = now.Add(2 * time.Hour)
	got, err := s.refreshAuth(r, "offline-host")
	if err != nil {
		t.Fatal(err)
	}
	newest, _ := credential(got.Auth.StorageJSON)
	if renewals != 2 || newest.RefreshToken != "newest-refresh" {
		t.Fatal("expired cached rotation not advanced")
	}
	got, err = s.refreshAuth(r, "offline-host")
	if err != nil || renewals != 2 {
		t.Fatal("stale snapshot spent twice after chain advancement")
	}
	if got.Auth.ID != "existing-oauth.json" || got.Auth.Provider != "factory" {
		t.Fatal("refresh changed auth identity")
	}
}
func TestKeyImportUnaffectedAndNoBrokenKeyEntry(t *testing.T) {
	s := newService(func(string, any) (json.RawMessage, error) {
		t.Fatal("key import/refresh made network call")
		return nil, nil
	})
	p, err := parseAuth(pluginapi.AuthParseRequest{RawJSON: keyJSON(), FileName: "existing-key.json"})
	if err != nil || p.Auth.Attributes["auth_kind"] != "api_key" {
		t.Fatal("key parse changed")
	}
	r, err := s.refreshAuth(pluginapi.AuthRefreshRequest{AuthID: p.Auth.ID, StorageJSON: p.Auth.StorageJSON}, "")
	if err != nil || string(r.Auth.StorageJSON) != string(p.Auth.StorageJSON) {
		t.Fatal("key refresh changed")
	}
	key, _ := credential(keyJSON())
	key.ActiveOrganizationID = "must-not-send"
	if credentialHeaders(key).Get("X-Factory-Org-Id") != "" {
		t.Fatal("key sent org")
	}
	entries, err := s.dispatch(pluginabi.MethodAuthIdentifier, raw(map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	b := string(raw(entries))
	if !strings.Contains(b, `"name":"Factory"`) || strings.Contains(b, "账号登录") || strings.Contains(b, "factory-key") {
		t.Fatal("provider name repeats login text or publishes broken key entry")
	}
	if _, err = s.startLogin(pluginapi.AuthLoginStartRequest{Provider: "factory-key"}, ""); err == nil {
		t.Fatal("key login accepted without secure input contract")
	}
}
func TestOAuthCredentialValidationAndLiveIdentity(t *testing.T) {
	now := time.Unix(1800000000, 0)
	base := Credential{Type: "factory", AuthKind: "oauth", AccessToken: "live-access", RefreshToken: "mock-refresh", ExpiresAt: now.Add(time.Hour).Unix(), ActiveOrganizationID: "active-org"}
	for _, bad := range []Credential{
		{Type: "factory", AuthKind: "oauth", RefreshToken: "refresh", ExpiresAt: 1},
		{Type: "factory", AuthKind: "oauth", AccessToken: "access", ExpiresAt: 1},
		{Type: "factory", AuthKind: "oauth", AccessToken: "access\r\ninjected", RefreshToken: "refresh", ExpiresAt: 1},
		{Type: "factory", AuthKind: "api_key", Key: "fk-mock", AccessToken: "mixed"},
		{Type: "factory", AuthKind: "unknown", Key: "fk-mock"},
	} {
		if _, err := credential(raw(bad)); err == nil {
			t.Fatal("invalid credential accepted")
		}
	}
	s := loginService(t, func(path string, h http.Header, _ url.Values) (int, any) {
		if path != "/api/cli/whoami" || h.Get("Authorization") != "Bearer live-access" || h.Get("X-Factory-Org-Id") != "active-org" {
			t.Fatal("wrong OAuth identity request")
		}
		return 200, map[string]any{"orgId": "active-org", "region": "eu"}
	})
	s.Now = func() time.Time { return now }
	c, err := credential(raw(base))
	if err != nil {
		t.Fatal(err)
	}
	c, err = s.identity(context.Background(), c, "offline-host")
	if err != nil || c.Key != "live-access" {
		t.Fatal(err)
	}
	// A cache entry must never overwrite a newer caller access token or expiry.
	s.identities[keyID(c.Key+"\x00"+c.ActiveOrganizationID)] = Identity{Credential: Credential{Key: "obsolete-access", Region: "eu", ActiveOrganizationID: "active-org"}, Expires: now.Add(time.Hour)}
	c, err = s.identity(context.Background(), c, "offline-host")
	if err != nil || c.Key != "live-access" {
		t.Fatal("identity cache replaced live bearer", err)
	}
	now = now.Add(2 * time.Hour)
	if _, err = s.identity(context.Background(), c, "offline-host"); err == nil {
		t.Fatal("expired OAuth accepted instead of host refresh")
	}
}
