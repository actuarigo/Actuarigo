package reserves

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// ag36IndexPricingSpec overrides the band's pricing for one named index.
// A blank override uses the band's inputs, where supplied. The dividend
// yield is annual effective, as the band's.
type ag36IndexPricingSpec struct {
	Volatility    *float64 `yaml:"volatility" blank:"The band volatility, or no option cost" blankclass:"rate"`
	DividendYield *float64 `yaml:"dividend_yield" blank:"The band dividend yield, or 0" blankclass:"rate"`
}

// IULOptionIndices lists the named pricing entries across a basis's IUL bands,
// including entries whose rates are blank.
func (b *Basis) IULOptionIndices() []string {
	if b == nil {
		return nil
	}
	u, ok := b.ReserveBasis.(*USStat)
	if !ok {
		return nil
	}
	var names []string
	for _, band := range u.basis.products[u.product] {
		names = append(names, band.ag36IndexNames...)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// parseAG36IndexPricing uses the same pricing parser as a flat IUL band.
// A band with no default volatility can price just the indices it names.
func parseAG36IndexPricing(k func(string) string, path string, band *usStatBandSpec, byIndex map[string]ag36IndexPricingSpec) (map[string]*indexOptionMarket, error) {
	if len(byIndex) == 0 {
		return nil, nil
	}
	byName := make(map[string]*indexOptionMarket, len(byIndex))
	for _, index := range slices.Sorted(maps.Keys(byIndex)) {
		if strings.TrimSpace(index) == "" {
			return nil, fmt.Errorf("%s: name an index", k("ag35_pricing.by_index"))
		}
		override := byIndex[index]
		row := *band.AG35Pricing
		if override.Volatility != nil {
			row.Volatility = override.Volatility
		}
		if override.DividendYield != nil {
			row.DividendYield = override.DividendYield
		}
		if row.Volatility == nil || row.RiskFree == nil {
			continue
		}
		perIndexBand := *band
		perIndexBand.AG35Pricing = &row
		pricing, err := parseAG36Pricing(func(key string) string {
			suffix := strings.TrimPrefix(key, "ag35_pricing")
			return k("ag35_pricing.by_index." + index + suffix)
		}, path, &perIndexBand)
		if err != nil {
			return nil, err
		}
		market := pricing.market()
		byName[index] = &market
	}
	return byName, nil
}

// ag36Markets preserves the flat band and adds independently selected
// markets for any named indices its pricing overrides.
func ag36Markets(k func(string) string, configPath string, band *usStatBandSpec, byIndex map[string]ag36IndexPricingSpec) (*ag35Pricing, map[string]*indexOptionMarket, error) {
	if len(byIndex) == 0 {
		flat, err := parseAG36Pricing(k, configPath, band)
		return flat, nil, err
	}
	var flat *ag35Pricing
	if band.AG35Pricing.Volatility != nil || band.AG35Method != nil {
		var err error
		if flat, err = parseAG36Pricing(k, configPath, band); err != nil {
			return nil, nil, err
		}
	}
	markets, err := parseAG36IndexPricing(k, configPath, band, byIndex)
	return flat, markets, err
}
