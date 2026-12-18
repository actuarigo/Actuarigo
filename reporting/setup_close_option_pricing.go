package reporting

import (
	"fmt"
	"maps"
	"slices"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// CloseOptionPricingKey is the VM-20 chapter's option market at a close.
const CloseOptionPricingKey = "option_pricing"

// OptionPricing holds annual decimals for the AG 36 indexed credit market:
// the risk-free rate and each index's dividend yield annual effective.
// A complete market needs the common rate and both inputs for the index.
type OptionPricing struct {
	RiskFree *float64                    `yaml:"risk_free,omitempty" blank:"The floor reserve with no option cost" blankclass:"rate"`
	Indices  map[string]IndexOptionRates `yaml:"indices,omitempty"`
}

type IndexOptionRates struct {
	Volatility    *float64 `json:"volatility" yaml:"volatility,omitempty" blank:"The floor reserve with no option cost" blankclass:"rate"`
	DividendYield *float64 `json:"dividend_yield" yaml:"dividend_yield,omitempty" blank:"The floor reserve with no option cost" blankclass:"rate"`
}

func (p OptionPricing) Complete(index string) bool {
	r := p.Indices[index]
	return p.RiskFree != nil && r.Volatility != nil && r.DividendYield != nil
}

func (s *Setup) loadCloseOptionPricing(date string, value any) error {
	var pricing OptionPricing
	raw, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	if value != nil {
		if err := yamlx.Decode(raw, &pricing); err != nil {
			return err
		}
	}
	if err := pricing.CheckRates(); err != nil {
		return err
	}
	if s.USStat.CloseOptionMarkets == nil {
		s.USStat.CloseOptionMarkets = map[string]OptionPricing{}
	}
	s.USStat.CloseOptionMarkets[date] = pricing
	return nil
}

// CheckRates validates the supplied annual decimals. Blank rates are allowed.
func (p OptionPricing) CheckRates() error {
	if p.RiskFree != nil && *p.RiskFree <= -1 {
		return fmt.Errorf("the risk-free rate must be above −100%%")
	}
	for _, index := range slices.Sorted(maps.Keys(p.Indices)) {
		row := p.Indices[index]
		if row.Volatility != nil && (*row.Volatility < 0 || *row.Volatility > 5) {
			return fmt.Errorf("%s implied volatility must be between 0%% and 500%%", index)
		}
		if row.DividendYield != nil && (*row.DividendYield < 0 || *row.DividendYield >= 1) {
			return fmt.Errorf("%s dividend yield must be at least 0%% and below 100%%", index)
		}
	}
	return nil
}

// CloseOptionPricing returns the market from the latest entry on or before
// this close. An explicitly blank entry replaces the previously carried one.
func (s Setup) CloseOptionPricing(date string) OptionPricing {
	pricing, _ := s.closeOptionPricing(date)
	return pricing
}

func (s Setup) closeOptionPricing(date string) (OptionPricing, bool) {
	var from string
	for d := range s.USStat.CloseOptionMarkets {
		if d <= date && d > from {
			from = d
		}
	}
	pricing, given := s.USStat.CloseOptionMarkets[from]
	return pricing, given
}
