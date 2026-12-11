package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
	"gopkg.in/yaml.v3"
)

const quotaTTL = time.Minute

var pluginVersion = "0.1.67"

func registration() any {
	return map[string]any{"schema_version": pluginabi.SchemaVersion, "metadata": pluginapi.Metadata{Name: pluginName, Version: pluginVersion, Author: "ye4241", GitHubRepository: "https://github.com/ye4241/omc-factory-oauth", Logo: pluginLogo, ConfigFields: []pluginapi.ConfigField{{Name: "model_prefix", Type: pluginapi.ConfigFieldTypeString, Default: defaultModelPrefix, Description: "Prefix prepended to published model IDs (default: factory/; set empty string to disable)"}, {Name: "allowed_hosts", Type: pluginapi.ConfigFieldTypeArray, Description: "Additional trusted LLM HTTPS hostnames (exact match; private IPs remain blocked)"}}}, "capabilities": map[string]any{"auth_provider": true, "model_provider": true, "executor": true, "executor_model_scope": "oauth", "executor_input_formats": []string{"openai"}, "executor_output_formats": []string{"openai"}, "scheduler": true, "quota_provider": true, "management_api": true}}
}
func dispatch(method string, b []byte) (any, error) { return service.dispatch(method, b) }
func (s *Service) dispatch(method string, b []byte) (any, error) {
	decode := func(v any) error {
		if json.Unmarshal(b, v) != nil {
			return fault("request_scoped", "factory: invalid RPC JSON", 400)
		}
		return nil
	}
	switch method {
	case pluginabi.MethodPluginRegister, pluginabi.MethodPluginReconfigure:
		var r struct {
			ConfigYAML []byte `json:"config_yaml"`
		}
		if e := decode(&r); e != nil {
			return nil, e
		}
		var cfg struct {
			Allow       []string `yaml:"allowed_hosts"`
			ModelPrefix *string  `yaml:"model_prefix"`
		}
		if len(r.ConfigYAML) > 0 && yaml.Unmarshal(r.ConfigYAML, &cfg) != nil {
			return nil, fault("request_scoped", "factory: invalid config YAML", 400)
		}
		prefix := defaultModelPrefix
		if cfg.ModelPrefix != nil {
			prefix = *cfg.ModelPrefix
			if err := validateModelPrefix(prefix); err != nil {
				return nil, fault("request_scoped", err.Error(), 400)
			}
		}
		s.mu.Lock()
		s.Policy.Allow = cfg.Allow
		s.modelPrefix = prefix
		s.identities = map[string]Identity{}
		s.mu.Unlock()
		return registration(), nil
	case pluginabi.MethodPluginQuiesce, pluginabi.MethodPluginShutdown:
		s.Shutdown()
		return map[string]any{}, nil
	case pluginabi.MethodAuthIdentifier:
		return map[string]any{"identifier": "factory", "credential_providers": []string{"factory"}, "entries": []pluginapi.AuthProviderEntry{{Identifier: "factory", Name: "Factory", Logo: providerLogo}}}, nil
	case pluginabi.MethodExecutorIdentifier, pluginabi.MethodQuotaIdentifier:
		return map[string]string{"identifier": "factory"}, nil
	case pluginabi.MethodAuthLoginStart:
		var r struct {
			pluginapi.AuthLoginStartRequest
			Callback string `json:"host_callback_id"`
		}
		if e := decode(&r); e != nil {
			return nil, e
		}
		return s.startLogin(r.AuthLoginStartRequest, r.Callback)
	case pluginabi.MethodAuthLoginPoll:
		var r struct {
			pluginapi.AuthLoginPollRequest
			Callback string `json:"host_callback_id"`
		}
		if e := decode(&r); e != nil {
			return nil, e
		}
		return s.pollLogin(r.AuthLoginPollRequest, r.Callback)
	case pluginabi.MethodAuthParse:
		var r pluginapi.AuthParseRequest
		if e := decode(&r); e != nil {
			return nil, e
		}
		return parseAuth(r)
	case pluginabi.MethodAuthRefresh:
		var r struct {
			pluginapi.AuthRefreshRequest
			Callback string `json:"host_callback_id"`
		}
		if e := decode(&r); e != nil {
			return nil, e
		}
		return s.refreshAuth(r.AuthRefreshRequest, r.Callback)
	case pluginabi.MethodModelStatic:
		return pluginapi.ModelResponse{Provider: "factory", Models: []pluginapi.ModelInfo{}}, nil
	case pluginabi.MethodModelForAuth:
		var r pluginapi.AuthModelRequest
		if e := decode(&r); e != nil {
			return nil, e
		}
		if _, e := credential(r.StorageJSON); e != nil {
			return nil, e
		}
		return s.models(), nil
	case pluginabi.MethodSchedulerPick:
		var r pluginapi.SchedulerPickRequest
		if e := decode(&r); e != nil {
			return nil, e
		}
		return s.pick(r), nil
	case pluginabi.MethodExecutorExecute, pluginabi.MethodExecutorExecuteStream:
		var r Request
		if e := decode(&r); e != nil {
			return nil, e
		}
		return s.execute(r, method == pluginabi.MethodExecutorExecuteStream)
	case pluginabi.MethodManagementRegister:
		return loginRoutes(), nil
	case pluginabi.MethodManagementHandle:
		var r struct {
			pluginapi.ManagementRequest
			Callback string `json:"host_callback_id"`
		}
		if err := decode(&r); err != nil {
			return nil, err
		}
		response, err := s.handleLoginPage(r.ManagementRequest, r.Callback)
		if err != nil {
			failure := asABI(err)
			body, _ := json.Marshal(map[string]string{"error": failure.Message})
			return pluginapi.ManagementResponse{StatusCode: failure.HTTPStatus,
				Headers: map[string][]string{"Content-Type": {"application/json"}, "Cache-Control": {"no-store"}}, Body: body}, nil
		}
		return response, nil
	case pluginabi.MethodQuotaDescribe:
		return pluginapi.QuotaDescribeResponse{SupportedProviders: []string{"factory"}, DisplayName: "Factory", SupportsReset: false}, nil
	case pluginabi.MethodQuotaFetch:
		var r struct {
			pluginapi.QuotaFetchRequest
			Callback string `json:"host_callback_id"`
		}
		if e := decode(&r); e != nil {
			return nil, e
		}
		c, e := credential(r.StorageJSON)
		if e != nil {
			return nil, e
		}
		c, e = s.identity(context.Background(), c, r.Callback)
		if e != nil {
			return nil, e
		}
		return s.fetchQuota(r.AuthID, r.Callback, c)
	default:
		return nil, fault("request_scoped", "factory: unsupported operation", 501)
	}
}
func handleMethod(method string, b []byte) ([]byte, bool) {
	v, e := dispatch(method, b)
	if e != nil {
		raw, _ := json.Marshal(pluginabi.Envelope{OK: false, Error: asABI(e)})
		return raw, true
	}
	raw, _ := json.Marshal(v)
	out, _ := json.Marshal(pluginabi.Envelope{OK: true, Result: raw})
	return out, false
}
func errorEnvelope(code, message string, status int, retry bool) []byte {
	b, _ := json.Marshal(pluginabi.Envelope{OK: false, Error: &pluginabi.Error{Code: code, Message: message, HTTPStatus: status, Retryable: retry}})
	return b
}
