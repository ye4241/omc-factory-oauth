package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestPluginIdentityAndLogo(t *testing.T) {
	var entry struct {
		Metadata pluginapi.Metadata `json:"metadata"`
	}
	if err := json.Unmarshal(raw(registration()), &entry); err != nil {
		t.Fatal(err)
	}
	if entry.Metadata.Name != "OMC Factory OAuth" || entry.Metadata.Author != "ye4241" || entry.Metadata.GitHubRepository != "https://github.com/ye4241/omc-factory-oauth" || entry.Metadata.Logo != pluginLogo {
		t.Fatal("incomplete plugin display metadata")
	}
	encoded := bytes.TrimPrefix([]byte(pluginLogo), []byte("data:image/png;base64,"))
	decoded, err := base64.StdEncoding.DecodeString(string(encoded))
	if err != nil || !bytes.Equal(decoded, pluginLogoPNG) || !bytes.HasPrefix(decoded, []byte("\x89PNG\r\n\x1a\n")) || len(decoded) > 512*1024 {
		t.Fatal("plugin logo must be a bounded self-contained PNG")
	}
}

func TestPublicPluginResources(t *testing.T) {
	s := newService(func(string, any) (json.RawMessage, error) {
		t.Fatal("public resources must not access credentials or the network")
		return nil, nil
	})
	for _, path := range []string{"/logo.png", "/factory.svg", "/omc.json", "/login"} {
		r, err := s.handleLoginPage(pluginapi.ManagementRequest{Method: http.MethodGet, Path: resourcePrefix + path}, "")
		if err != nil || len(r.Body) == 0 || (r.StatusCode != 0 && r.StatusCode != http.StatusOK) {
			t.Fatalf("public resource failed: %s, %v", path, err)
		}
		if path == "/omc.json" {
			var declaration struct {
				ID      string `json:"plugin_id"`
				Version string `json:"plugin_version"`
				I18n    struct {
					Description map[string]string `json:"description"`
				} `json:"i18n"`
			}
			if json.Unmarshal(r.Body, &declaration) != nil || declaration.ID != pluginID || declaration.Version != pluginVersion || len(declaration.I18n.Description) != 4 {
				t.Fatal("runtime declaration must match release identity and descriptions")
			}
			if !bytes.Equal(r.Body, omcDescriptor) || r.Headers.Get("Cache-Control") != "no-cache" {
				t.Fatal("runtime declaration bytes or cache policy differs")
			}
		}
	}
	menus := 0
	for _, resource := range loginRoutes().Resources {
		if resource.Menu != "" {
			menus++
		}
	}
	if menus != 1 || loginResourcePath != "/v0/resource/plugins/omc-factory-oauth/login" {
		t.Fatal("unexpected resource namespace or sidebar menus")
	}
}
