package main

import (
	"strings"
	"testing"
	"time"
)

func pricingTime(value string) time.Time {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return t
}

func TestFactoryRatePromotionBoundaries(t *testing.T) {
	m, _ := lookup("gpt-5.6-sol")
	for _, test := range []struct {
		at   string
		want float64
	}{
		{"2026-08-21T23:59:59Z", 2},
		{"2026-08-22T00:00:00Z", 1.6},
		{"2026-11-21T23:59:59Z", 1.6},
		{"2026-11-22T00:00:00Z", 2},
	} {
		got, _ := m.currentRate(pricingTime(test.at))
		if got != test.want {
			t.Fatalf("at %s: rate=%v want=%v", test.at, got, test.want)
		}
	}
	m, _ = lookup("mistral-large-4")
	got, until := m.currentRate(pricingTime("2026-11-13T00:00:00Z"))
	if got != m.Rate || until != "" {
		t.Fatal("expired promotion applied")
	}
}

func TestReferencePricesAreExactAndKeepUnknownFields(t *testing.T) {
	if referencePrices.Currency != "USD" || referencePrices.Unit != "per_1m_tokens" || referencePrices.Source != "https://models.dev/api.json" {
		t.Fatal("reference units/source missing")
	}
	if len(referencePrices.Models) != 41 {
		t.Fatalf("reference models=%d", len(referencePrices.Models))
	}
	for id, ref := range referencePrices.Models {
		if _, err := lookup(id); err != nil {
			t.Fatalf("unlisted reference model %s", id)
		}
		if ref.Provider == "" || ref.Model == "" || ref.Cost.Input == nil || ref.Cost.Output == nil {
			t.Fatalf("incomplete reference %s", id)
		}
	}
	m, _ := lookup("gpt-5.4")
	name, description := m.priceDisplay(pricingTime("2026-11-13T00:00:00Z"))
	if name != m.Name || !strings.Contains(description, "input 2.5/output 15/cache read 0.25/cache write unknown") || !strings.Contains(description, "additional tiers available") {
		t.Fatalf("price polluted name or missing metadata: name=%s description=%s", name, description)
	}
	if !strings.Contains(description, "not actual Factory charges or Forge prices") || !strings.Contains(description, "openai/gpt-5.4") {
		t.Fatal("price provenance lost")
	}
	for _, id := range []string{"gpt-5.4-fast", "nemotron-3-ultra", "beam-1.0"} {
		m, _ = lookup(id)
		name, description = m.priceDisplay(pricingTime("2026-11-13T00:00:00Z"))
		if name != m.Name || !strings.Contains(description, "provider reference price unknown") {
			t.Fatalf("unverified variant must not inherit another model price: %s", id)
		}
	}
}

func TestAllModelsPublishExplicitMultiplierWithoutChangingID(t *testing.T) {
	out := modelsAt(pricingTime("2026-11-13T00:00:00Z"))
	if len(out.Models) != len(catalog) {
		t.Fatal("model count changed")
	}
	for i, info := range out.Models {
		if info.ID != "factory/"+catalog[i].ID || info.Name != catalog[i].ID {
			t.Fatal("pricing changed request model identity")
		}
		if info.DisplayName != catalog[i].Name || !strings.Contains(info.Description, "Factory ") || !strings.Contains(info.Description, "×") || !strings.Contains(info.Description, "not a USD discount") {
			t.Fatalf("display name polluted or pricing metadata lost: %s", info.ID)
		}
	}
}
