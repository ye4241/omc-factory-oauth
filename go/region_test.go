package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestKeyLoginRequiresExplicitRegionBeforeAnyCallback(t *testing.T) {
	s := newService(func(string, any) (json.RawMessage, error) {
		t.Fatal("invalid region reached upstream or save")
		return nil, nil
	})
	for _, region := range []string{"", "auto", "unknown"} {
		_, err := s.handleLoginPage(pluginapi.ManagementRequest{Method: "POST", Path: keyLoginPath,
			Headers: http.Header{"Content-Type": {"application/json"}},
			Body:    raw(map[string]string{"api_key": "fk-local-mock-only", "region": region})}, "mock")
		if err == nil {
			t.Fatalf("invalid region accepted: %q", region)
		}
	}
}

func TestExplicitKeyRegionMismatchIsNotSilentlyReplaced(t *testing.T) {
	calls := 0
	s := newService(func(method string, input any) (json.RawMessage, error) {
		if method != pluginabi.MethodHostHTTPDo {
			t.Fatal("unexpected callback")
		}
		calls++
		body := raw(input)
		var req struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(body, &req)
		if req.URL != "https://api.factory.ai/api/cli/whoami" {
			t.Fatalf("selected US was not used: %s", req.URL)
		}
		return raw(pluginapi.HTTPResponse{StatusCode: 200, Body: raw(map[string]string{"region": "eu"})}), nil
	})
	_, err := s.identity(context.Background(), Credential{Type: "factory", Key: "fk-local-mock-only", Region: "us"}, "mock")
	if err == nil || asABI(err).HTTPStatus != 409 {
		t.Fatalf("region mismatch not rejected: %v", err)
	}
	if calls != 1 {
		t.Fatal("silently retried a different region")
	}
}
