package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFactoryPreambleIsIdempotentAndPreservesInstructions(t *testing.T) {
	for _, wire := range []string{"openai", "claude", "openai-response", "gemini"} {
		t.Run(wire, func(t *testing.T) {
			body := map[string]any{}
			original := "Keep every original instruction exactly."
			switch wire {
			case "openai":
				body["messages"] = []any{map[string]any{"role": "system", "content": original}}
			case "claude":
				body["system"] = []any{map[string]any{"type": "text", "text": original, "cache_control": map[string]any{"type": "ephemeral"}}}
			case "openai-response":
				body["instructions"] = original
			case "gemini":
				body["systemInstruction"] = map[string]any{"parts": []any{map[string]any{"text": original}}}
			}
			withFactoryPreamble(wire, body)
			once, _ := json.Marshal(body)
			withFactoryPreamble(wire, body)
			twice, _ := json.Marshal(body)
			if string(once) != string(twice) {
				t.Fatal("preamble duplicated")
			}
			if !strings.Contains(string(twice), original) {
				t.Fatal("original instructions changed")
			}
			if wire == "claude" && !strings.Contains(string(twice), `"cache_control":{"type":"ephemeral"}`) {
				t.Fatal("cache marker changed")
			}
		})
	}
}
