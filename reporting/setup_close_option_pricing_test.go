package reporting

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCloseOptionMarketsCarryByDate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "valuation.yaml")
	body := `basis: us_stat
us_stat:
  vm20: {asset_rules: standing.yaml, index_funds: {"Index.A": Large Cap}}
at_close:
  2026-01-31:
    us_stat:
      vm20:
        option_pricing: {risk_free: 0, indices: {"Index.A": {volatility: 0.18, dividend_yield: 0}}}
  2026-02-28:
    us_stat:
      vm20: {asset_rules: assets.yaml}
  2026-03-31:
    us_stat:
      vm20:
        option_pricing: {risk_free: 0.035, indices: {"Index.A": {volatility: 0.18}}}
  2026-05-31:
    us_stat:
      vm20: {option_pricing: null}
`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSetup(path, "option market")
	if err != nil {
		t.Fatal(err)
	}
	for _, date := range []string{"2026-01-31", "2026-02-28"} {
		pricing := s.AtDate(date).USStat.Chapters["vm20"].OptionPricing
		if !pricing.Complete("Index.A") || *pricing.RiskFree != 0 || *pricing.Indices["Index.A"].DividendYield != 0 {
			t.Errorf("%s: complete named market with zero interest and dividend yield: %+v", date, pricing)
		}
	}
	feb := s.AtDate("2026-02-28").USStat.Chapters["vm20"]
	if feb.AssetRules != filepath.Join(filepath.Dir(path), "assets.yaml") || feb.IndexFunds["Index.A"] != "Large Cap" {
		t.Errorf("option input overrides changed other chapter choices: %+v", feb)
	}
	for _, date := range []string{"2025-12-31", "2026-03-31", "2026-04-30", "2026-05-31"} {
		if s.AtDate(date).USStat.Chapters["vm20"].OptionPricing.Complete("Index.A") {
			t.Errorf("%s: option market should be incomplete", date)
		}
	}
	if s.CloseOptionPricing("2026-05-31").RiskFree != nil {
		t.Error("explicitly blank market should clear the carried rate")
	}
	if err := os.WriteFile(path, []byte(strings.Replace(body, "dividend_yield: 0", "other_key: 0", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSetup(path, "option market"); err == nil || !strings.Contains(err.Error(), "other_key") {
		t.Errorf("unknown option market input: %v", err)
	}
}
