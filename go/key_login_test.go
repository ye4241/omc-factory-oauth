package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestKeyLoginUpdatesSameUserAccountWithoutKeyResponse(t *testing.T) {
	s, transport := bridge(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/cli/whoami" {
			t.Fatal("unexpected inference")
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"userId": "user_42", "email": "server@example.test", "region": "eu", "premBaseHostV2": "tenant.factory.ai"})
	})
	var mu sync.Mutex
	var files []string
	s.RPC = func(method string, payload any) (json.RawMessage, error) {
		if method != pluginabi.MethodHostAuthSave {
			return transport.Call(method, payload)
		}
		m := payload.(map[string]any)
		name := m["name"].(string)
		if name != "factory-user_42.json" {
			t.Fatalf("account identity missing: %s", name)
		}
		var c Credential
		if err := json.Unmarshal(m["json"].(json.RawMessage), &c); err != nil {
			t.Fatal(err)
		}
		if c.Key != "fk-local-mock-only" || c.Email != "" || c.AuthKind != "api_key" || c.ActiveOrganizationID != "" {
			t.Fatal("credential identity/key incorrectly saved")
		}
		mu.Lock()
		files = append(files, name)
		mu.Unlock()
		return raw(pluginapi.HostAuthSaveResponse{Name: name}), nil
	}
	for i := 0; i < 2; i++ {
		r := pluginapi.ManagementRequest{Method: "POST", Path: keyLoginPath,
			Headers: http.Header{"Content-Type": {"application/json"}},
			Body:    raw(map[string]string{"api_key": "fk-" + "local-mock-only", "region": "eu"})}
		response, err := s.handleLoginPage(r, "mock")
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != 201 || strings.Contains(string(response.Body), "fk-") {
			t.Fatalf("unsafe/invalid response: %s", response.Body)
		}
	}
	if len(files) != 2 || files[0] != files[1] {
		t.Fatal("same user must update the same account file")
	}
}

func TestKeyLoginRejectsUntrustedShapesBeforeAnyCallback(t *testing.T) {
	s := newService(func(string, any) (json.RawMessage, error) { t.Fatal("invalid input reached callback"); return nil, nil })
	valid := `{"api_key":"fk-mock","region":"us"}`
	for _, test := range []struct {
		method, path, body, contentType string
		query                           url.Values
	}{
		{"GET", keyLoginPath, valid, "application/json", nil},
		{"POST", loginResourcePath, valid, "application/json", nil},
		{"POST", keyLoginPath, valid, "text/plain", nil},
		{"POST", keyLoginPath, valid, "application/json", url.Values{"api_key": {"never-in-url"}}},
		{"POST", keyLoginPath, valid + `{}`, "application/json", nil},
		{"POST", keyLoginPath, `{"api_key":"fk-mock","email":"person@example.test","region":"us"}`, "application/json", nil},
		{"POST", keyLoginPath, `{"api_key":"fk-","email":"person@example.test"}`, "application/json", nil},
		{"POST", keyLoginPath, `{"api_key":"fk-mock","email":"person@example.test","host":"https://evil.test"}`, "application/json", nil},
	} {
		_, err := s.handleLoginPage(pluginapi.ManagementRequest{Method: test.method, Path: test.path, Body: []byte(test.body), Headers: http.Header{"Content-Type": {test.contentType}}, Query: test.query}, "")
		if err == nil {
			t.Fatalf("invalid request accepted: %+v", test)
		}
	}
}

func TestKeyLoginWhoamiRefusalDoesNotSave(t *testing.T) {
	s, _ := bridge(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) })
	_, err := s.handleLoginPage(pluginapi.ManagementRequest{Method: "POST", Path: keyLoginPath,
		Headers: http.Header{"Content-Type": {"application/json"}},
		Body:    raw(map[string]string{"api_key": "fk-" + "local-mock-only", "region": "us"})}, "mock")
	if err == nil {
		t.Fatal("refused key saved")
	}
}

func TestLoginResourceIsStaticShellWithoutQuotaUI(t *testing.T) {
	s := newService(func(string, any) (json.RawMessage, error) { t.Fatal("static resource called host"); return nil, nil })
	r, err := s.handleLoginPage(pluginapi.ManagementRequest{Method: "GET", Path: loginResourcePath}, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(r.Body), "localStorage") || strings.Contains(string(r.Body), "fk-local") {
		t.Fatal("unsafe static login shell")
	}
	if r.Headers.Get("Cache-Control") != "no-store" {
		t.Fatal("login resource cached")
	}
}
