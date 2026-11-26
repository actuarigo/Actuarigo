package compile

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
)

func (c *compiler) omitUnusedVM20OptionIndices() {
	chapter := c.setup.USStat.Chapters["vm20"]
	if len(chapter.OptionPricing.Indices) == 0 {
		return
	}
	known := map[string]bool{}
	for _, line := range c.model.Lines() {
		if !projection.ProductTakesIndexedULOptionPricing(line.Product) {
			continue
		}
		names, err := c.model.IndexNames(line.Name)
		if err != nil {
			continue // the line's own run reports its loading errors
		}
		for _, name := range names {
			known[name] = true
		}
	}
	var unused []string
	for _, index := range slices.Sorted(maps.Keys(chapter.OptionPricing.Indices)) {
		if !known[index] {
			unused = append(unused, fmt.Sprintf("%q", index))
		}
	}
	if len(unused) > 0 {
		chapter.OptionPricing.Indices = maps.Clone(chapter.OptionPricing.Indices)
		maps.DeleteFunc(chapter.OptionPricing.Indices, func(index string, _ reporting.IndexOptionRates) bool { return !known[index] })
		c.setup.USStat.Chapters = maps.Clone(c.setup.USStat.Chapters)
		c.setup.USStat.Chapters["vm20"] = chapter
		c.unusedSettings = append(c.unusedSettings, "VM-20 option pricing is unused for indices absent from the current indexed universal life lines: "+strings.Join(unused, ", ")+".")
	}
}

const (
	nprOptionPricingToken = "{{option_pricing}}"
	// VM20OptionFloorNote is said once in the close's information and linked
	// to the option pricing inputs from Results.
	VM20OptionFloorNote = "Where option pricing is blank, the net premium reserve for indexed universal life uses the floor with no option cost."
)

func nprOptionPricing(pricing reporting.OptionPricing) (string, error) {
	rates := make(map[string]reporting.IndexOptionRates)
	for index, row := range pricing.Indices {
		if pricing.Complete(index) {
			rates[index] = row
		}
	}
	if len(rates) == 0 {
		return "", nil
	}
	// JSON is a deterministic YAML flow mapping and preserves index names
	// containing YAML syntax characters.
	raw, err := json.Marshal(struct {
		RiskFree float64                               `json:"risk_free"`
		ByIndex  map[string]reporting.IndexOptionRates `json:"by_index"`
	}{RiskFree: *pricing.RiskFree, ByIndex: rates})
	if err != nil {
		return "", err
	}
	return ", ag35_pricing: " + string(raw), nil
}

func iulOptionMarketBlank(s *projection.Summary, pricing reporting.OptionPricing) bool {
	if s.UniversalLife == nil || s.Deferred.FIA == nil {
		return false
	}
	for _, name := range s.ModelPoint.FIA.Strategies {
		strategy, ok := s.Deferred.FIA.Strategy(name)
		if ok && strategy.Method.ReadsIndex() && strategy.IndexName != "" && !pricing.Complete(strategy.IndexName) {
			return true
		}
	}
	return false
}
