package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

// Model wire/upstream values are explicit per-model data, never inferred from name prefixes.
//
//go:embed catalog.json
var catalogFS embed.FS

type Model struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Wire     string   `json:"wire"`
	Upstream string   `json:"upstream"`
	Context  int64    `json:"context"`
	Output   int64    `json:"output"`
	Efforts  []string `json:"efforts"`
	Images   bool     `json:"images"`
	Rate     float64  `json:"rate"`
}

var catalog = func() []Model {
	b, _ := catalogFS.ReadFile("catalog.json")
	var m []Model
	if e := json.Unmarshal(b, &m); e != nil {
		panic(e)
	}
	return m
}()

func lookup(id string) (Model, error) {
	// Publish only namespaced IDs; accept raw IDs already normalized by CPA internally.
	id = strings.TrimPrefix(id, "factory/")
	for _, m := range catalog {
		if m.ID == id {
			return m, nil
		}
	}
	return Model{}, fmt.Errorf("factory: unknown model")
}
func (m Model) Pool() string {
	switch m.Upstream {
	case "anthropic", "openai", "xai", "google":
		return "Standard"
	}
	if m.ID == "muse-spark-1.2" {
		return "Standard"
	}
	return "Core"
}
func (m Model) Path() string {
	switch m.Wire {
	case "claude":
		return "/api/llm/a/v1/messages"
	case "openai-response":
		return "/api/llm/o/v1/responses"
	case "gemini":
		return "/api/llm/g/v1/generate"
	default:
		return "/api/llm/o/v1/chat/completions"
	}
}
func models() pluginapi.ModelResponse {
	return modelsAt(time.Now())
}

func modelsAt(now time.Time) pluginapi.ModelResponse {
	out := pluginapi.ModelResponse{Provider: "factory"}
	for _, m := range catalog {
		modalities := []string{"text"}
		if m.Images {
			modalities = append(modalities, "image")
		}
		displayName, description := m.priceDisplay(now)
		out.Models = append(out.Models, pluginapi.ModelInfo{ID: "factory/" + m.ID, Name: m.ID, Object: "model", OwnedBy: "factory", DisplayName: displayName, Description: description, Type: "factory", ContextLength: m.Context, InputTokenLimit: m.Context, OutputTokenLimit: m.Output, MaxCompletionTokens: m.Output, SupportedInputModalities: modalities, SupportedOutputModalities: []string{"text"}, SupportedParameters: []string{"tools", "tool_choice", "temperature", "top_p", "max_tokens", "reasoning_effort", "stream"}})
	}
	return out
}
