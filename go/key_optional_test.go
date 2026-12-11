package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestKeyLoginUsesOnlyValidUserID(t *testing.T) {
	for _, tc := range []struct {
		name, email, user string
		valid             bool
	}{
		{"with_email", "server@example.test", "user_42", true},
		{"without_email", "", "user_42", true},
		{"different_user", "server@example.test", "user_43", true},
		{"missing_user", "server@example.test", "", false},
		{"path_separator", "", "../user", false},
		{"backslash", "", `user\42`, false},
		{"space", "", "user 42", false},
		{"too_long", "", strings.Repeat("u", 161), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, transport := bridge(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/cli/whoami" {
					t.Fatal("unexpected upstream request")
				}
				_ = json.NewEncoder(w).Encode(map[string]string{"email": tc.email, "userId": tc.user, "region": "eu", "premBaseHostV2": "tenant.factory.ai"})
			})
			saved := false
			s.RPC = func(method string, payload any) (json.RawMessage, error) {
				if method != pluginabi.MethodHostAuthSave {
					return transport.Call(method, payload)
				}
				if !tc.valid {
					t.Fatal("invalid userId must not be saved")
				}
				x := payload.(map[string]any)
				var c Credential
				if err := json.Unmarshal(x["json"].(json.RawMessage), &c); err != nil {
					t.Fatal(err)
				}
				if c.Region != "eu" || c.Email != "" || c.UserID != tc.user {
					t.Fatal("upstream identity not preserved")
				}
				if c.Label != tc.user {
					t.Fatal("account label must use userId")
				}
				var stored map[string]any
				_ = json.Unmarshal(x["json"].(json.RawMessage), &stored)
				if _, exposed := stored["email"]; exposed {
					t.Fatal("email must not override account identity")
				}
				name := x["name"].(string)
				if name != "factory-"+tc.user+".json" {
					t.Fatalf("expected userId-only filename, got %s", name)
				}
				saved = true
				return raw(pluginapi.HostAuthSaveResponse{Name: name}), nil
			}
			_, err := s.handleLoginPage(pluginapi.ManagementRequest{Method: "POST", Path: keyLoginPath,
				Headers: http.Header{"Content-Type": {"application/json"}}, Body: raw(map[string]string{"api_key": "fk-" + "local-mock-only", "region": "eu"})}, "mock")
			if tc.valid && (err != nil || !saved) {
				t.Fatalf("login failed: %v", err)
			}
			if !tc.valid && (err == nil || saved) {
				t.Fatal("invalid userId was accepted")
			}
		})
	}
}
