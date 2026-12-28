package gui

// A part of a block on every product (ACT-464). A sensitivity extends each
// product: its every-product file holds what the user typed and nothing else,
// so a block is written as a map of the parts typed, which merges into each
// product's own (yamlx.Merge). A list of rules replaces a product's block
// whole: it is written for a block that varies by policy, for a value that is
// not a map, for a kind whose page shows every setting with a choice made
// (partKinds), and over one the file already gives as rules (a file saved
// before keeps what it says).

import (
	"slices"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// partKinds are the blocks written part by part: those whose page shows a
// setting not typed on Default. The others (a cash value, a face pattern, a
// limited death benefit) show every setting with a choice made, so what they
// hold is whole, and replaces each product's.
var partKinds = map[string]bool{kindVCrediting: true, kindVMVA: true, kindVDynamicLapse: true, kindVImprove: true, kindVART: true, kindVModalFactors: true, kindVRate: true}

// partRows are the settings of a block as its page's rows label them, by the
// block's kind, for a sentence that asks for one (TestPartLabels: every
// setting, each label in the pages' own text). A rate's own row is the
// field's label, its floor's the field's Floor.
var partRows = map[string]map[string]string{
	kindVCrediting: {"guarantee_months": "Declared every", "stub": "Current credited rate", "issue": "At-issue rate for new sales",
		"renewal": "Renewal rate", "hold_stub": "Renewal rate", "floor": "Guaranteed minimum rate", "ceiling": "Ceiling"},
	kindVMVA: {"period_months": "Period", "renews": "Renews", "market_rate": "Market rate", "floor": "MVA floor", "cap": "MVA cap",
		"formula": "MVA formula", "limit_to_surrender_charge": "Limit the MVA to the surrender charge", "reference_rate": "Reference rate"},
	kindVDynamicLapse: {"market_rate": "Market rate", "sensitivity": "Sensitivity", "floor": "Minimum multiple", "cap": "Maximum multiple"},
	kindVImprove: {"rate": "Improves by", "scale": "Improves by", "type": "Improvement", "base_year": "From base year",
		"last_year": "Last calendar year", "years": "Years from valuation"},
	kindVART:          {"start_age": "From age", "rates": "Rates per 1,000 by attained age"},
	kindVModalFactors: {"annual": "Annual", "semiannual": "Semiannual", "quarterly": "Quarterly", "monthly": "Monthly"},
	kindVRate:         {"tenor": "Scenario tenor", "scalar": "× the tenor's rate", "spread": "Spread"},
}

// partLabel is a block's setting as its page labels it, "" for one it has no
// row of its own for.
func partLabel(block, part string) string {
	f, ok := fieldByKey(block)
	switch {
	case !ok:
		return ""
	case f.Kind == kindVRate && part == "rate":
		return keyLabel(block)
	case f.Kind == kindVRate && part == "floor" && f.Floor != nil:
		return f.Floor.Name
	case part == "renews" && block == fdaContract+"market_value_adjustment":
		return "After the period"
	}
	return partRows[f.Kind][part]
}

// blockFilled is a part the emitter writes though the value gives none, by
// kind: not typed, so not written.
var blockFilled = map[string]string{kindVImprove: "type", kindVART: "rates"}

// partsText is a block's one value (v of field f, and emitValue's text of it)
// as the map of its parts an every-product file merges into each product's;
// ok is false for a value that is not a map of parts (a kind written whole;
// none; a rate read whole from a column or table). A part typed takes the
// place of the ones it stands for (assumptions.Alternatives), and a rate's
// source, one part, of every key of it: those are cleared (~), or a product
// would hold both its own and the one typed.
func partsText(f assumptionField, v any, text string) (parts string, ok bool) {
	text = strings.TrimSpace(text)
	if !partKinds[f.Kind] {
		return "", false
	}
	if f.Kind == kindVRate && !strings.HasPrefix(text, "{") {
		text = "{rate: " + text + "}" // the number alone: the rate, a floor each product's own
	}
	if !strings.HasPrefix(text, "{") || strings.HasPrefix(text, "{from_") {
		return "", false
	}
	var m yaml.MapSlice
	if err := yamlx.Unmarshal([]byte(text), &m, yaml.UseOrderedMap()); err != nil {
		return "", false
	}
	if givesPart(m, "rate") || givesPart(m, "tenor") {
		m = cleared(m, assumptions.SourceKeys(f.Key)...)
	}
	if typed, isMap := v.(map[string]any); isMap && typed[blockFilled[f.Kind]] == nil {
		m = slices.DeleteFunc(m, func(it yaml.MapItem) bool { return it.Key == blockFilled[f.Kind] })
	}
	for i, it := range m {
		if src, isMap := it.Value.(yaml.MapSlice); isMap {
			m[i].Value = cleared(src, assumptions.SourceKeys(f.Key+"."+it.Key.(string))...)
		}
	}
	for _, it := range slices.Clone(m) {
		if it.Value != nil {
			m = cleared(m, assumptions.Alternatives(f.Key, it.Key.(string))...)
		}
	}
	return flowOrdered(m), true
}

// noPart is whether a block's one value, for every policy, gives no part.
func noPart(v any) bool {
	rs, err := decodeRules(v)
	if err != nil || len(rs) != 1 || len(rs[0].When) > 0 {
		return false
	}
	m, isMap := rs[0].Value.(map[string]any)
	for _, x := range m {
		if x != nil {
			return false
		}
	}
	return isMap
}

func givesPart(m yaml.MapSlice, key string) bool {
	return slices.ContainsFunc(m, func(it yaml.MapItem) bool { return it.Key == key })
}

// cleared is m with each of keys it does not give as ~.
func cleared(m yaml.MapSlice, keys ...string) yaml.MapSlice {
	for _, k := range keys {
		if !givesPart(m, k) {
			m = append(m, yaml.MapItem{Key: k})
		}
	}
	return m
}

// rulesKept are the fields an every-product file (raw) gives as rules, by
// key: a value typed over one is written as rules too.
func rulesKept(raw []byte) func(key string) bool {
	own, _ := ownMap(raw)
	return func(key string) bool {
		v, _ := lookup(own, key)
		_, rules := v.([]any)
		return rules
	}
}

// wholeParts are the blocks written part by part (partKinds) that an
// every-product file (raw) gives as rules.
func wholeParts(raw []byte) []string {
	rules := rulesKept(raw)
	var out []string
	for _, f := range assumptionFields {
		if partKinds[f.Kind] && rules(f.Key) {
			out = append(out, f.Key)
		}
	}
	return out
}

// withoutCleared is a block's value without its parts cleared (~), which the
// page shows as any part not typed.
func withoutCleared(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{}
	for k, x := range m {
		if x != nil {
			out[k] = withoutCleared(x)
		}
	}
	return out
}
