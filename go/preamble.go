package main

import "strings"

// Factory inference routes require this client preamble. Preserve existing client
// identity, task instructions and history; never encode rejected text.
const factoryPreamble = "You are Droid, an AI software engineering agent built by Factory."

func withFactoryPreamble(wire string, body map[string]any) {
	switch wire {
	case "openai-response":
		instructions, _ := body["instructions"].(string)
		if !strings.HasPrefix(instructions, factoryPreamble) {
			body["instructions"] = prependFactory(instructions)
		}
	case "claude":
		switch system := body["system"].(type) {
		case string:
			body["system"] = []any{map[string]any{"type": "text", "text": prependFactory(system)}}
		case []any:
			if !firstTextHasPreamble(system) {
				body["system"] = append([]any{map[string]any{"type": "text", "text": factoryPreamble}}, system...)
			}
		default:
			body["system"] = []any{map[string]any{"type": "text", "text": factoryPreamble}}
		}
	case "gemini":
		system, _ := body["systemInstruction"].(map[string]any)
		if system == nil {
			system = map[string]any{}
		}
		parts, _ := system["parts"].([]any)
		if !firstTextHasPreamble(parts) {
			system["parts"] = append([]any{map[string]any{"text": factoryPreamble}}, parts...)
		}
		delete(system, "role")
		body["systemInstruction"] = system
	case "openai":
		messages, _ := body["messages"].([]any)
		if len(messages) > 0 {
			if first, ok := messages[0].(map[string]any); ok && first["role"] == "system" {
				switch content := first["content"].(type) {
				case string:
					first["content"] = prependFactory(content)
					return
				case []any:
					if !firstTextHasPreamble(content) {
						first["content"] = append([]any{map[string]any{"type": "text", "text": factoryPreamble}}, content...)
					}
					return
				}
			}
		}
		body["messages"] = append([]any{map[string]any{"role": "system", "content": factoryPreamble}}, messages...)
	}
}

func prependFactory(text string) string {
	if strings.HasPrefix(text, factoryPreamble) {
		return text
	}
	if text == "" {
		return factoryPreamble
	}
	return factoryPreamble + "\n" + text
}

func firstTextHasPreamble(parts []any) bool {
	if len(parts) == 0 {
		return false
	}
	first, _ := parts[0].(map[string]any)
	text, _ := first["text"].(string)
	return strings.HasPrefix(text, factoryPreamble)
}
