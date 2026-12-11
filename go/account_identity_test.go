package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestLoginMethodsUseDistinctAccountIdentities(t *testing.T) {
	for _, kind := range []string{"api_key", "oauth"} {
		t.Run(kind, func(t *testing.T) {
			c := Credential{Type: "factory", UserID: "user_42", AuthKind: kind}
			var a pluginapi.AuthData
			var err error
			wantLabel, wantName := "user_42", "factory-user_42.json"
			if kind == "oauth" {
				c.Email = "person@example.test"
				c.AccessToken, c.RefreshToken = "mock-access", "mock-refresh"
				c.ExpiresAt = time.Now().Add(time.Hour).Unix()
				a, err = oauthAuth(c, "")
				wantLabel, wantName = c.Email, "factory-person@example.test.json"
				if a.Metadata["email"] != c.Email {
					t.Fatal("OAuth account email missing")
				}
			} else {
				c.Key = "fk-mock"
				b, _ := json.Marshal(c)
				var parsed pluginapi.AuthParseResponse
				parsed, err = parseAuth(pluginapi.AuthParseRequest{RawJSON: b, FileName: wantName})
				a = parsed.Auth
				if _, ok := a.Metadata["email"]; ok {
					t.Fatal("API key account must use userId")
				}
			}
			if err != nil || a.Label != wantLabel || a.ID != wantName {
				t.Fatalf("unexpected login identity: %v", err)
			}
		})
	}
}

func TestOAuthRequiresSafeEmailForNewAccount(t *testing.T) {
	for _, email := range []string{"", "../user@example.test", `user\42@example.test`, "user 42@example.test", "Name <user@example.test>", strings.Repeat("u", 161) + "@example.test"} {
		c := Credential{Type: "factory", AuthKind: "oauth", AccessToken: "mock-access", RefreshToken: "mock-refresh", ExpiresAt: time.Now().Add(time.Hour).Unix(), Email: email, UserID: "user_42"}
		if _, err := oauthAuth(c, ""); err == nil {
			t.Fatal("unsafe account email accepted")
		}
	}
}

func TestCustomAccountLabelIsPreserved(t *testing.T) {
	c := Credential{Type: "factory", Key: "fk-mock", UserID: "user_42", Label: "My account"}
	b, _ := json.Marshal(c)
	p, err := parseAuth(pluginapi.AuthParseRequest{RawJSON: b, FileName: "factory-user_42.json"})
	if err != nil || p.Auth.Label != c.Label {
		t.Fatal("custom account label was replaced")
	}
}
