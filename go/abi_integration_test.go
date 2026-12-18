//go:build abi_integration

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginhost"
)

// Run separately: FACTORY_ABI_LIBRARY=/tmp/cpa-factory-darwin-arm64.dylib go test -tags abi_integration -run TestSDKHostABI -v .
// Use a library built from this project, never an unknown external plugin.
func TestSDKHostABI(t *testing.T) {
	path := os.Getenv("FACTORY_ABI_LIBRARY")
	if path == "" {
		t.Skip("FACTORY_ABI_LIBRARY not configured")
	}
	dir := t.TempDir()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	target := filepath.Join(dir, pluginID+filepath.Ext(path))
	if e = os.WriteFile(target, b, 0700); e != nil {
		t.Fatal(e)
	}
	h := pluginhost.New()
	defer h.ShutdownAll()
	enabled := true
	h.ApplyConfig(context.Background(), pluginhost.RuntimeConfig{Enabled: true, Dir: dir, AuthDir: t.TempDir(), Configs: map[string]pluginhost.PluginInstanceConfig{pluginID: {Enabled: &enabled}}})
	if len(h.RegisteredPlugins()) != 1 || !h.HasAuthProvider("factory") || !h.HasScheduler() {
		t.Fatalf("host failed plugin registration: %+v", h.RegisteredPlugins())
	}
	registered := h.RegisteredPlugins()
	if len(registered) != 1 || registered[0].ID != pluginID || registered[0].Metadata.Name != pluginName || registered[0].Metadata.Logo != pluginLogo {
		t.Fatalf("default plugin identity not registered: %+v", registered)
	}
	auth, handled, e := h.ParseAuth(context.Background(), pluginapi.AuthParseRequest{RawJSON: keyJSON(), FileName: "test-factory.json", Provider: "factory"})
	if e != nil || !handled || auth == nil {
		t.Fatalf("ParseAuth handled=%v err=%v", handled, e)
	}
	result := h.ModelsForAuth(context.Background(), auth)
	if result.Err != nil || !result.Handled || len(result.Models) != len(catalog) {
		t.Fatalf("Models handled=%v count=%d want=%d err=%v", result.Handled, len(result.Models), len(catalog), result.Err)
	}
	for _, m := range result.Models {
		if m.ID[:8] != "factory/" {
			t.Fatal("host lost model prefix")
		}
	}
	pick, handled, e := h.PickAuth(context.Background(), pluginapi.SchedulerPickRequest{Provider: "factory", Model: "factory/glm-5.3", Candidates: []pluginapi.SchedulerAuthCandidate{{ID: auth.ID, Provider: "factory"}}})
	if e != nil || !handled || pick.AuthID != auth.ID {
		t.Fatalf("scheduler=%+v handled=%v err=%v", pick, handled, e)
	}
	if !h.HasQuotaProviderContext(context.Background(), "factory") {
		t.Fatal("quota provider not registered")
	}
	// The dynamic SDK adapter does not pass req.HTTPClient through the C ABI.
	// Check only quota metadata/registration here; FetchQuota uses a separate C ABI mock host.
	providers := h.QuotaProviders(context.Background())
	if len(providers) != 1 {
		t.Fatal("quota metadata missing")
	}
	q2, handled, e := h.PickAuth(context.Background(), pluginapi.SchedulerPickRequest{Provider: "factory", Model: "factory/claude-sonnet-5", Candidates: []pluginapi.SchedulerAuthCandidate{{ID: auth.ID, Provider: "factory"}}})
	if e != nil || !handled || q2.AuthID != auth.ID {
		t.Fatal("unknown quota probe scheduler failed")
	}
}
