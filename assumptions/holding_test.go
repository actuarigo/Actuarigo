package assumptions

import (
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// holdingRate decodes src as one holding assumption, rate.
func holdingRate(t *testing.T, src string) (HoldingRules[float64], error) {
	t.Helper()
	var x struct {
		Rate HoldingRules[float64] `yaml:"rate"`
	}
	err := yaml.Unmarshal([]byte(src), &x)
	return x.Rate.Named("rate"), err
}

func mustHoldingRate(t *testing.T, src string) HoldingRules[float64] {
	t.Helper()
	h, err := holdingRate(t, src)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

var bond = Holding{ID: "B1", File: "bonds.csv", Kind: "bonds", Rating: "BBB", Sector: "corporate", Portfolio: "general", Attrs: map[string]string{"issuer_type": "public"}}

// with is bond with some fields changed.
func with(f func(*Holding)) Holding {
	h := bond
	h.Attrs = map[string]string{}
	for k, v := range bond.Attrs {
		h.Attrs[k] = v
	}
	f(&h)
	return h
}

// TestHoldingRuleKeys: each key, one value or a list, and a holdings
// attribute; the first matching rule applies.
func TestHoldingRuleKeys(t *testing.T) {
	r := mustHoldingRate(t, `rate:
  - {rating: [AAA, AA], value: 0.0002}
  - {rating: [A, BBB], sector: corporate, value: 0.0015}
  - {kind: external, value: 0.0030}
  - {issuer_type: [private, municipal], value: 0.0040}
  - {portfolio: surplus, value: 0.0050}
  - {value: 0.0020}
`)
	for name, tc := range map[string]struct {
		h    Holding
		want float64
	}{
		"rating list":        {with(func(h *Holding) { h.Rating = "AA" }), 0.0002},
		"rating and sector":  {bond, 0.0015},
		"sector differs":     {with(func(h *Holding) { h.Sector = "government" }), 0.0020},
		"kind":               {with(func(h *Holding) { h.Kind, h.Rating = "external", "B" }), 0.0030},
		"attribute":          {with(func(h *Holding) { h.Rating, h.Attrs["issuer_type"] = "B", "municipal" }), 0.0040},
		"portfolio":          {with(func(h *Holding) { h.Rating, h.Portfolio = "B", "surplus" }), 0.0050},
		"first rule applies": {with(func(h *Holding) { h.Kind = "external" }), 0.0015},
		"everyone else":      {with(func(h *Holding) { h.Rating = "BB" }), 0.0020},
	} {
		if got, err := r.ForHolding(tc.h); err != nil || got != tc.want {
			t.Errorf("%s: %v, %v; want %v", name, got, err, tc.want)
		}
	}
	if got := r.Attributes(); !slices.Equal(got, []string{"kind", "rating", "sector", "portfolio", "issuer_type"}) {
		t.Errorf("Attributes %v", got)
	}
	if r.IsFlat() || r.ReadsHoldings() {
		t.Error("a rule list is neither flat nor a from_holdings read")
	}
}

func TestHoldingNoRuleMatches(t *testing.T) {
	r := mustHoldingRate(t, "rate:\n  - {rating: AAA, value: 0.0002}\n")
	_, err := r.ForHolding(bond)
	if err == nil || !strings.Contains(err.Error(), "rate: no rule matches holding B1 (bonds.csv)") || !strings.Contains(err.Error(), `rating "BBB"`) {
		t.Errorf("err %v", err)
	}
}

// Matches reports whether some rule reaches a holding, whatever its value.
func TestHoldingMatches(t *testing.T) {
	r := mustHoldingRate(t, "rate:\n  - {rating: AAA, value: 0.0002}\n  - {kind: mortgages, value: 0.01}\n")
	loan := bond
	loan.Kind = "mortgages"
	if r.Matches(bond) || !r.Matches(loan) || !mustHoldingRate(t, "rate: 0.01\n").Matches(bond) {
		t.Error("Matches")
	}
}

func TestHoldingFlat(t *testing.T) {
	r := mustHoldingRate(t, "rate: 0.002\n")
	if got, err := r.ForHolding(bond); err != nil || got != 0.002 || !r.IsFlat() {
		t.Errorf("%v %v", got, err)
	}
	if got, err := HoldingFlat(0.5).ForHolding(bond); err != nil || got != 0.5 {
		t.Errorf("HoldingFlat %v %v", got, err)
	}
	// A policy assumption's single value serves a holding too; its rules
	// do not.
	if got, err := Flat(0.3).ForHolding(bond); err != nil || got != 0.3 {
		t.Errorf("Flat %v %v", got, err)
	}
	var p struct {
		X Varying[float64] `yaml:"x"`
	}
	if err := yaml.Unmarshal([]byte("x: [{sex: male, value: 1}, {value: 2}]\n"), &p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.X.ForHolding(bond); err == nil || !strings.Contains(err.Error(), "its rules match policies, not holdings") {
		t.Errorf("policy rules for a holding: %v", err)
	}
}

func TestFromHoldings(t *testing.T) {
	r := mustHoldingRate(t, "rate: {from_holdings: inv_exp_bps, default: 0.0010}\n")
	if !r.ReadsHoldings() {
		t.Error("ReadsHoldings")
	}
	if got, err := r.ForHolding(with(func(h *Holding) { h.Attrs["inv_exp_bps"] = "0.0025" })); err != nil || got != 0.0025 {
		t.Errorf("read: %v %v", got, err)
	}
	if got, err := r.ForHolding(bond); err != nil || got != 0.0010 {
		t.Errorf("blank takes the default: %v %v", got, err)
	}
	if _, err := r.ForHolding(with(func(h *Holding) { h.Attrs["inv_exp_bps"] = "abc" })); err == nil || !strings.Contains(err.Error(), `holding B1 (bonds.csv): holdings attribute inv_exp_bps = "abc" is not a`) {
		t.Errorf("text: %v", err)
	}

	// In a rule, without a default: a blank cell is an error naming the
	// holding.
	r = mustHoldingRate(t, "rate:\n  - {kind: bonds, from_holdings: inv_exp_bps}\n  - {value: 0.001}\n")
	if got, err := r.ForHolding(with(func(h *Holding) { h.Attrs["inv_exp_bps"] = "0.003" })); err != nil || got != 0.003 {
		t.Errorf("rule read: %v %v", got, err)
	}
	if got, err := r.ForHolding(with(func(h *Holding) { h.Kind = "external" })); err != nil || got != 0.001 {
		t.Errorf("other rule: %v %v", got, err)
	}
	if _, err := r.ForHolding(bond); err == nil || err.Error() != "rate: holding B1 (bonds.csv): holdings attribute inv_exp_bps is blank, and from_holdings has no default" {
		t.Errorf("blank: %v", err)
	}

	// A check runs on each value read.
	if errs := r.Validate(func(x float64) error {
		if x < 0 {
			return errorString("negative")
		}
		return nil
	}); len(errs) > 0 {
		t.Fatal(errs)
	}
	if _, err := r.ForHolding(with(func(h *Holding) { h.Attrs["inv_exp_bps"] = "-1" })); err == nil || !strings.Contains(err.Error(), "negative") {
		t.Errorf("validated read: %v", err)
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }

func TestHoldingCodes(t *testing.T) {
	// On a holding key: rating's codes.
	r := mustHoldingRate(t, "rate: {from_holdings: rating, codes: {AAA: 0.0002, BBB: 0.0015}, default: 0.002}\n")
	for rating, want := range map[string]float64{"AAA": 0.0002, "BBB": 0.0015, "B": 0.002} {
		if got, err := r.ForHolding(with(func(h *Holding) { h.Rating = rating })); err != nil || got != want {
			t.Errorf("%s: %v %v, want %v", rating, got, err, want)
		}
	}
	// On a holdings attribute, without a default.
	r = mustHoldingRate(t, "rate: {from_holdings: issuer_type, codes: {private: 0.004}}\n")
	if got, err := r.ForHolding(with(func(h *Holding) { h.Attrs["issuer_type"] = "private" })); err != nil || got != 0.004 {
		t.Errorf("attribute code: %v %v", got, err)
	}
	if _, err := r.ForHolding(bond); err == nil || err.Error() != `rate: holding B1 (bonds.csv): issuer_type = "public" is not in codes, and there is no default` {
		t.Errorf("no code: %v", err)
	}
}

// TestHoldingOperators: the 16b operators as a holding assumption's file
// keeps them (yamlx resolves rule values on the tree).
func TestHoldingOperators(t *testing.T) {
	r := mustHoldingRate(t, "rate:\n  - {rating: AAA, from_holdings: bps, default: 1, apply: [{times: 2}, {plus: 0.5}]}\n  - {value: 0.1}\n")
	if got, err := r.ForHolding(with(func(h *Holding) { h.Rating, h.Attrs["bps"] = "AAA", "3" })); err != nil || got != 6.5 {
		t.Errorf("apply: %v %v, want 3 × 2 + 0.5", got, err)
	}
	r = mustHoldingRate(t, "rate: {from_holdings: bps, apply: [{times: 3}]}\n")
	if got, err := r.ForHolding(with(func(h *Holding) { h.Attrs["bps"] = "2" })); err != nil || got != 6 {
		t.Errorf("mapping apply: %v %v", got, err)
	}
	if _, err := holdingRate(t, "rate:\n  - {rating: AAA, value: 1, apply: [{times: 2}]}\n"); err == nil || !strings.Contains(err.Error(), "apply goes with from_holdings") {
		t.Errorf("apply on a value: %v", err)
	}

	// Over an absent base: pending, found by the walk of the file.
	var x struct {
		Rate HoldingRules[float64] `yaml:"rate"`
	}
	if err := yaml.Unmarshal([]byte("rate: {times: 2}\n"), &x); err != nil {
		t.Fatal(err)
	}
	if !x.Rate.v.HasPending() {
		t.Fatal("not pending")
	}
	if errs, _ := unusedOperators(&x); len(errs) != 1 {
		t.Errorf("unused operators %v", errs)
	}
	x.Rate.v.orDefault(0.001)
	if got, err := x.Rate.ForHolding(bond); err != nil || got != 0.002 || !x.Rate.v.holdings {
		t.Errorf("default step: %v %v (holdings %v)", got, err, x.Rate.v.holdings)
	}
}

// TestHoldingRuleSubject: a holding rule refuses the policy keys, and a
// policy rule the holding keys.
func TestHoldingRuleSubject(t *testing.T) {
	for src, want := range map[string]string{
		"rate:\n  - {sex: male, value: 1}\n  - {value: 2}\n":     "sex is a policy field; holding rules match kind, rating, sector, portfolio, statement_schedule or a holdings attribute",
		"rate:\n  - {issue_age: [0, 50], value: 1}\n":            "issue_age is a policy field",
		"rate:\n  - {plan: A, value: 1}\n":                       "plan is a policy field",
		"rate:\n  - {from_inforce: x}\n":                         "from_inforce is a policy field",
		"rate: {from_inforce: x, default: 1}\n":                  "from_inforce is a policy field",
		"rate:\n  - {kind: stocks, value: 1}\n":                  `kind "stocks"`,
		"rate:\n  - {from_holdings: sex}\n":                      `attribute name "sex" is a policy rule's key`,
		"rate: {from_holdings: rating, default: 1}\n":            `attribute name "rating" is a reserved rule key`,
		"rate:\n  - {rating: AAA, from_holdings: x, value: 1}\n": "give value or from_holdings, not both",
		"rate:\n  - {rating: AAA, codes: {A: 1}}\n":              "codes goes in the mapping form, {from_holdings: <attribute>, codes: {...}}",
		"rate: {from_holdings: x, value: 1}\n":                   `unknown key "value" with from_holdings`,
	} {
		if _, err := holdingRate(t, src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", src, err, want)
		}
	}
	for src, want := range map[string]string{
		"x:\n  - {rating: AAA, value: 1}\n":          "rating is a holding field; policy rules match sex, issue_age, plan, uw_class, smoker, cohort or an in-force attribute",
		"x:\n  - {kind: bonds, value: 1}\n":          "kind is a holding field",
		"x:\n  - {sector: corporate, value: 1}\n":    "sector is a holding field",
		"x:\n  - {portfolio: [a, b], value: 1}\n":    "portfolio is a holding field",
		"x:\n  - {from_holdings: bps}\n":             "from_holdings is a holding field",
		"x: {from_holdings: bps, default: 1}\n":      "from_holdings is a holding field",
		"x: {from_inforce: rating, codes: {A: 1}}\n": `attribute name "rating" is a holding rule's key`,
		"x:\n  - {plan: A, from_inforce: sector}\n":  `attribute name "sector" is a holding rule's key`,
	} {
		var p struct {
			X Varying[float64] `yaml:"x"`
		}
		if err := yaml.Unmarshal([]byte(src), &p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", src, err, want)
		}
	}
}

func TestCheckHoldingAttributeName(t *testing.T) {
	for _, ok := range []string{"issuer_type", "inv_exp_bps", "channel"} {
		if err := CheckHoldingAttributeName(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"kind", "rating", "sector", "portfolio", "value", "from_holdings", "codes", "default", "apply", "sex", "issue_age", "plan", "uw_class", "smoker", "cohort", "from_inforce", "Issuer", "1x"} {
		if err := CheckHoldingAttributeName(bad); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
	// An in-force attribute cannot take a holding key's name either.
	for _, bad := range []string{"kind", "rating", "sector", "portfolio", "from_holdings"} {
		if err := CheckAttributeName(bad); err == nil {
			t.Errorf("in-force %s: accepted", bad)
		}
	}
	if err := CheckAttributeName("channel"); err != nil {
		t.Error(err)
	}
	// The structure's tag columns are reserved on both files (VB01_2c).
	for _, bad := range []string{"segment", "block", "entity"} {
		if err := CheckHoldingAttributeName(bad); err == nil || !strings.Contains(err.Error(), "a reserved column: map it as the Segment field") {
			t.Errorf("holdings %s: %v", bad, err)
		}
		if err := CheckAttributeName(bad); err == nil || !strings.Contains(err.Error(), "reserved column") {
			t.Errorf("in-force %s: %v", bad, err)
		}
	}
}

func TestMapHoldingRules(t *testing.T) {
	r := mustHoldingRate(t, "rate:\n  - {rating: AAA, value: 2}\n  - {from_holdings: bps}\n")
	m, err := MapHoldingRules(r, "rate_pct", func(x float64) (float64, error) { return x * 100, nil })
	if err != nil {
		t.Fatal(err)
	}
	if got, err := m.ForHolding(with(func(h *Holding) { h.Rating = "AAA" })); err != nil || got != 200 {
		t.Errorf("value: %v %v", got, err)
	}
	if got, err := m.ForHolding(with(func(h *Holding) { h.Attrs["bps"] = "0.5" })); err != nil || got != 50 {
		t.Errorf("read: %v %v", got, err)
	}
	if _, err := m.ForHolding(bond); err == nil || !strings.HasPrefix(err.Error(), "rate_pct: ") {
		t.Errorf("named: %v", err)
	}
}
