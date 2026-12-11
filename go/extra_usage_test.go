package main

import (
	"encoding/json"
	"testing"
)

func TestExtraUsageSwitchPreservesTrueFalseAndAbsent(t *testing.T) {
	for _, state := range []string{"true", "false", "absent"} {
		t.Run(state, func(t *testing.T) {
			var payload map[string]any
			_ = json.Unmarshal(allLimits(10, 20, nil), &payload)
			if state == "absent" {
				delete(payload, "extraUsageAllowed")
			} else {
				payload["extraUsageAllowed"] = state == "true"
			}
			q, err := normalizeQuota(raw(payload))
			if err != nil {
				t.Fatal(err)
			}
			for _, metric := range q.Summary {
				if metric.Key != "extra_allowed" {
					continue
				}
				if state == "absent" {
					t.Fatal("missing upstream switch invented as disabled")
				}
				want := float64(0)
				if state == "true" {
					want = 1
				}
				if metric.Value != want {
					t.Fatalf("switch value=%v want=%v", metric.Value, want)
				}
				return
			}
			if state != "absent" {
				t.Fatal("upstream switch omitted")
			}
		})
	}
}
