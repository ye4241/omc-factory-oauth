package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

const keyLoginPath = "/v0/management/factory/login/key"
const loginResourcePath = resourcePrefix + "/login"

func loginRoutes() pluginapi.ManagementRegistrationResponse {
	return pluginapi.ManagementRegistrationResponse{
		Routes: []pluginapi.ManagementRoute{{Method: "POST", Path: "/factory/login/key", Description: "Factory API key sign-in"}},
		Resources: []pluginapi.ResourceRoute{
			{Path: "/login", Menu: "Factory", Description: "Factory API key sign-in"},
			{Path: "/logo.png", Description: "OMC Factory OAuth icon"},
			{Path: "/factory.svg", Description: "Factory logo"},
			{Path: "/omc.json", Description: "OMC plugin information"},
		},
	}
}

func (s *Service) handleLoginPage(r pluginapi.ManagementRequest, callback string) (pluginapi.ManagementResponse, error) {
	if response, ok := publicResource(r); ok {
		return response, nil
	}
	if r.Path == loginResourcePath && r.Method == http.MethodGet {
		return pluginapi.ManagementResponse{Headers: http.Header{
			"Content-Type": {"text/html; charset=utf-8"}, "Cache-Control": {"no-store"},
			"X-Content-Type-Options": {"nosniff"}, "Referrer-Policy": {"no-referrer"},
			"Content-Security-Policy": {"default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'self'; base-uri 'none'; form-action 'none'"},
		}, Body: []byte(loginPage)}, nil
	}
	// The resource serves only a static form. Submit keys through the authenticated
	// host management route, never GET requests or URL parameters.
	if r.Path != keyLoginPath || r.Method != http.MethodPost {
		return pluginapi.ManagementResponse{}, fault("request_scoped", "factory: login route not found", 404)
	}
	if len(r.Body) == 0 || len(r.Body) > 16*1024 || !strings.HasPrefix(strings.ToLower(r.Headers.Get("Content-Type")), "application/json") || len(r.Query) != 0 {
		return pluginapi.ManagementResponse{}, fault("request_scoped", "factory: invalid key login request", 400)
	}
	var input struct {
		Key    string `json:"api_key"`
		Region string `json:"region"`
	}
	decoder := json.NewDecoder(bytes.NewReader(r.Body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return pluginapi.ManagementResponse{}, fault("request_scoped", "factory: invalid key login request", 400)
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return pluginapi.ManagementResponse{}, fault("request_scoped", "factory: invalid key login request", 400)
	}
	if input.Region != "us" && input.Region != "eu" {
		return pluginapi.ManagementResponse{}, fault("request_scoped", "factory: select US or EU", 400)
	}
	c := Credential{Type: "factory", Key: input.Key, AuthKind: "api_key", Label: "Factory", Region: input.Region}
	encoded, _ := json.Marshal(c)
	if _, err := credential(encoded); err != nil {
		return pluginapi.ManagementResponse{}, err
	}
	c, err := s.identity(context.Background(), c, callback)
	if err != nil {
		return pluginapi.ManagementResponse{}, err
	}
	// Reject invalid characters rather than merging distinct userIds into one filename.
	if !validUserID(c.UserID) {
		return pluginapi.ManagementResponse{}, fault("upstream_error", "factory: whoami returned no valid userId", 502)
	}
	c.Label = c.UserID
	c.Email = ""
	name := "factory-" + c.UserID + ".json"
	encoded, _ = json.Marshal(c)
	_, err = s.RPC(pluginabi.MethodHostAuthSave, map[string]any{
		"host_callback_id": callback, "name": name, "json": json.RawMessage(encoded),
	})
	if err != nil {
		return pluginapi.ManagementResponse{}, fault("upstream_error", "factory: credential save failed", 502)
	}
	body, _ := json.Marshal(map[string]string{"name": name, "label": c.Label})
	return pluginapi.ManagementResponse{StatusCode: http.StatusCreated,
		Headers: http.Header{"Content-Type": {"application/json"}, "Cache-Control": {"no-store"}}, Body: body}, nil
}
