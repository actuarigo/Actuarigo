package compile

import (
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

func TestNPROptionPricingKeepsOnlyCompleteMarkets(t *testing.T) {
	zero, vol := 0.0, 0.18
	pricing := reporting.OptionPricing{
		RiskFree: &zero,
		Indices: map[string]reporting.IndexOptionRates{
			"BROAD":  {Volatility: &zero, DividendYield: &zero},
			"GROWTH": {Volatility: &vol},
		},
	}
	got, err := nprOptionPricing(pricing)
	want := `, ag35_pricing: {"risk_free":0,"by_index":{"BROAD":{"volatility":0,"dividend_yield":0}}}`
	if err != nil || got != want {
		t.Fatalf("generated market %q, %v, want %q", got, err, want)
	}
	pricing.RiskFree = nil
	if got, err := nprOptionPricing(pricing); err != nil || got != "" {
		t.Errorf("a blank common rate generated a market %q, %v", got, err)
	}
}
