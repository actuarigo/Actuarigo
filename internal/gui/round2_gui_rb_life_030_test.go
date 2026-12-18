//go:build audit

package gui

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func auditFlat(v any) []any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }

// gui-rb-life-03: the dynamic lapse read-back drops market_rate.scalar.
func TestAuditDynamicLapseScalarDropped(t *testing.T) {
	vals := map[string]any{
		lapseRatesKey: auditFlat([]any{0.05}),
		lapseDynamicKey: auditFlat(map[string]any{
			"market_rate": map[string]any{"tenor": "5y", "scalar": 0.9, "spread": 0.01},
			"sensitivity": 10.0, "floor": 0.5, "cap": 3.0}),
	}
	d := describeLapse(assumptionField{}, "fda", vals, lapseRatesKey)
	t.Logf("read-back: %q errors %v", d.Text, d.Errors)
	// The loader reads the scale: the engine's market rate is 0.9 × 5y + 0.01.
	l, err := assumptions.ReadLapse([]byte("rates_by_policy_year: [0.05]\ndynamic: {market_rate: {tenor: 5y, scalar: 0.9, spread: 0.01}, sensitivity: 10, floor: 0.5, cap: 3}\n"))
	if err != nil {
		t.Fatal(err)
	}
	m := l.Dynamic.Values()[0].Market
	t.Logf("loader: tenor %s scalar %v spread %v", m.Tenor, m.Scalar, m.Spread)
	if m.Scalar != 0.9 {
		t.Fatalf("loader scalar %v", m.Scalar)
	}
	if !strings.Contains(d.Text, "0.9") {
		t.Errorf("the read-back names the market rate without its 0.9 scale: %q", d.Text)
	}
}

// gui-rb-life-04: rates blank or 0 with an addition: "No policy lapses or
// surrenders." although the engine lapses at the addition.
func TestAuditNoLapsesWithAdditive(t *testing.T) {
	for _, rates := range []any{nil, auditFlat([]any{}), auditFlat([]any{0.0})} {
		vals := map[string]any{lapseRatesKey: rates, lapseAdditiveKey: auditFlat(0.03)}
		d := describeLapse(assumptionField{}, "whole_life", vals, lapseRatesKey)
		t.Logf("rates %v: read-back %q errors %v", rates, d.Text, d.Errors)
		// The engine's rate for any policy year: base 0 × 1 + 0.03.
		el := assumptions.ExperienceLapse{Scalar: 1, Additive: 0.03}
		if w := el.Wx(1).W; w != 0.03 || el.None() {
			t.Fatalf("engine rate %v none %v", w, el.None())
		}
		if strings.HasPrefix(d.Text, "No policy lapses or surrenders.") {
			t.Errorf("rates %v + 0.03: the read-back says no policy lapses; the engine lapses 0.03 a year", rates)
		}
	}
}

// gui-rb-life-05: the treaty drawer's default retention basis for a YRT
// band given none. The engine's default is per policy
// (projection's deathBenefitLevel): on whole life, preneed, endowment and
// term a policy with a level death benefit holds the share of its face
// (proportional), one whose benefit changes (dividends as PUAs, graded,
// ROP on death, face growth, a reduced endowment) the amount at risk
// (constant). The drawer must not show one default for the product; on a
// product whose death benefit always varies (UL) it is constant.
func TestAuditRetentionDefaultProductLevel(t *testing.T) {
	ps := reinsuranceProducts()
	for _, p := range []string{projection.ProductWholeLife, projection.ProductPreneed, projection.ProductEndowment, projection.ProductTerm} {
		r := ps[p]
		t.Logf("%s: default %q note %q", p, r.RetentionDefault, r.RetentionDefaultNote)
		if r.RetentionDefault != "" {
			t.Errorf("%s: the drawer shows %q as the default for every policy; the engine's default depends on whether the policy's death benefit stays level", p, r.RetentionDefault)
		}
		if !strings.Contains(r.RetentionDefaultNote, "Proportional") || !strings.Contains(r.RetentionDefaultNote, "Constant") {
			t.Errorf("%s: the drawer does not say which policies take which default: %q", p, r.RetentionDefaultNote)
		}
	}
	if r := ps[projection.ProductUL]; r.RetentionDefault != "constant" || r.RetentionDefaultNote != "" {
		t.Errorf("ul: default %q note %q; the death benefit always varies, so the default is constant", r.RetentionDefault, r.RetentionDefaultNote)
	}
}
