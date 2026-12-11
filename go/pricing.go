package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Provider reference prices and Factory quota multipliers use different units; do not
// multiply them or use them for Forge billing. Match exact models under the original
// provider (including confirmed spelling aliases), never similar models.
//
//go:embed reference-prices.json
var referencePricesJSON []byte

type referenceCost struct {
	Input      *float64        `json:"input"`
	Output     *float64        `json:"output"`
	CacheRead  *float64        `json:"cache_read"`
	CacheWrite *float64        `json:"cache_write"`
	Tiers      json.RawMessage `json:"tiers"`
}

type referencePrice struct {
	Provider string        `json:"provider"`
	Model    string        `json:"model"`
	Cost     referenceCost `json:"cost"`
}

type referenceCatalog struct {
	Source      string                    `json:"source"`
	RetrievedAt string                    `json:"retrieved_at"`
	Currency    string                    `json:"currency"`
	Unit        string                    `json:"unit"`
	Models      map[string]referencePrice `json:"models"`
}

var referencePrices = func() referenceCatalog {
	var prices referenceCatalog
	if err := json.Unmarshal(referencePricesJSON, &prices); err != nil {
		panic(err)
	}
	return prices
}()

type promotion struct {
	Model    string
	Discount float64
	From     string
	Until    string
}

// Factory 0.1.46 promotion windows revert to catalog.json rates after expiry.
// Source: magpie-community/plugins@7b42e404 packages/factory/index.mjs PROMOTIONS.
var promotions = []promotion{
	{"gpt-5.6-sol", 0.2, "2026-08-22T00:00:00Z", "2026-11-22T00:00:00Z"},
	{"gpt-5.6-sol-fast", 0.2, "2026-08-22T00:00:00Z", "2026-11-22T00:00:00Z"},
	{"mistral-large-4", 0.5, "2026-10-06T00:00:00Z", "2026-10-20T00:00:00Z"},
	{"gemini-4-argon", 0.5, "2026-10-13T16:00:00Z", "2026-12-01T08:00:00Z"},
	{"gemini-4-carbon", 0.5, "2026-11-10T16:00:00Z", "2026-12-01T08:00:00Z"},
	{"gemini-3.8-flash", 0.5, "2026-08-17T21:10:19Z", "2027-01-01T08:00:00Z"},
	{"gemini-3.7-flash", 0.5, "2026-08-17T21:10:19Z", "2027-01-01T08:00:00Z"},
}

func displayNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func (m Model) currentRate(now time.Time) (float64, string) {
	for _, p := range promotions {
		if p.Model != m.ID {
			continue
		}
		from, _ := time.Parse(time.RFC3339, p.From)
		until, _ := time.Parse(time.RFC3339, p.Until)
		if !now.Before(from) && now.Before(until) {
			// Match the source plugin's four-decimal rounding to avoid floating-point noise in the UI.
			value, _ := strconv.ParseFloat(strconv.FormatFloat(m.Rate*(1-p.Discount), 'f', 4, 64), 64)
			return value, p.Until
		}
	}
	return m.Rate, ""
}

func priceNumber(value *float64) string {
	if value == nil {
		return "unknown"
	}
	return displayNumber(*value)
}

func (m Model) priceDisplay(now time.Time) (string, string) {
	rate, until := m.currentRate(now)
	multiplier := "Factory " + displayNumber(rate) + "×"
	note := "Factory quota multiplier (not a USD discount); base multiplier " + displayNumber(m.Rate) + "×"
	if until != "" {
		multiplier += " (base " + displayNumber(m.Rate) + "×)"
		note += "; promotion ends " + until + ", then reverts to the base multiplier"
	}
	ref, ok := referencePrices.Models[m.ID]
	if !ok {
		return m.Name, multiplier + "; " + note + "; provider reference price unknown; models.dev has no exact original-provider model price; standard/similar model prices are not substituted"
	}
	cost := ref.Cost
	price := "Provider price USD/1M tokens: input " + priceNumber(cost.Input) + "/output " + priceNumber(cost.Output) +
		"/cache read " + priceNumber(cost.CacheRead) + "/cache write " + priceNumber(cost.CacheWrite)
	if len(cost.Tiers) > 0 && string(cost.Tiers) != "null" && string(cost.Tiers) != "[]" {
		price += " (base tier; additional tiers available)"
	}
	// Keep provenance and full tier data in Description; OMC's account model list only shows DisplayName.
	costJSON, _ := json.Marshal(cost)
	description := fmt.Sprintf("%s; API reference prices, not actual Factory charges or Forge prices; source %s [%s/%s], retrieved %s; prices %s",
		note, referencePrices.Source, ref.Provider, ref.Model, referencePrices.RetrievedAt, strings.TrimSpace(string(costJSON)))
	return m.Name, multiplier + "; " + price + "; " + description
}
