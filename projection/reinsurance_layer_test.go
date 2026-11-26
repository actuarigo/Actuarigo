package projection

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// layerPoint is wlPoint with a face (the death benefit, and the NAR on
// nar_basis death_benefit).
func layerPoint(face float64) ModelPoint {
	mp := wlPoint()
	mp.Face = face
	return mp
}

// coinsuranceExcess is a coinsurance treaty above a retention.
func coinsuranceExcess(name string, retention float64) *reinsurance.Treaty {
	c := coinsurance(name, 0)
	c.QuotaShare, c.ExcessOfRetention = assumptions.Varying[float64]{}, &retention
	return c
}

// namedQuotaYRT is a YRT quota share of the NAR, named.
func namedQuotaYRT(t *testing.T, name string, share float64) *reinsurance.Treaty {
	y := quotaYRT(t, share, reinsurance.NARDeathBenefit)
	y.Name = name
	return y
}

// layerError projects mp on the treaties and returns the layer error, or
// fails when the projection does not stop with one.
func layerError(t *testing.T, e *Engine, mp ModelPoint) *LayerError {
	t.Helper()
	_, err := e.Project(mp)
	var le *LayerError
	if !errors.As(err, &le) {
		t.Fatalf("want a layer error, got %v", err)
	}
	return le
}

func checkLayerError(t *testing.T, le *LayerError, names []string, lower, share float64, says ...string) {
	t.Helper()
	if strings.Join(le.Treaties, ",") != strings.Join(names, ",") || le.Lower != lower || !near(le.Share, share, 1e-12) {
		t.Errorf("layer error %+v: want treaties %v, band from %v, share %v", le, names, lower, share)
	}
	for _, s := range says {
		if !strings.Contains(le.Error(), s) {
			t.Errorf("error %q does not say %q", le, s)
		}
	}
}

// Two YRT excess of retention treaties at 1,000,000 (constant) both cede
// the NAR above it: the treaty set is refused when it loads, whatever the
// policies. Behind that check, per month: a policy with NAR 1,500,000 cedes
// the band from 1,000,000 up at 200%, though each takes a third of the NAR
// (66.7% in all, which the mortality check passes). Below the retention
// neither cedes.
func TestLayersTwoExcessYRT(t *testing.T) {
	a := constantYRT(t, "excess_a", 1e6, reinsurance.NARDeathBenefit, 0)
	b := constantYRT(t, "excess_b", 1e6, reinsurance.NARDeathBenefit, 0)
	bandRefused(t, wlBasis(t), ProductWholeLife, []string{"the net amount at risk from 1,000,000 up — 200% in total (excess_a 100%, excess_b 100%)"}, a, b)
	le := layerError(t, bandUncheckedEngine(t, wlBasis(t), ProductWholeLife, 24, a, b), layerPoint(1.5e6))
	checkLayerError(t, le, []string{"excess_a", "excess_b"}, 1e6, 2,
		"month 1: YRT treaties excess_a and excess_b cede the band of the net amount at risk from 1,000,000 up at 200% (more than all of it)", "quota_share")
	if _, err := bandUncheckedEngine(t, wlBasis(t), ProductWholeLife, 24, a, b).Project(layerPoint(9e5)); err != nil {
		t.Errorf("NAR below the retention: %v", err)
	}
}

// A YRT quota share of 90% and an excess of retention at 1,000,000, both
// on the whole NAR, cede the amount above 1,000,000 at 190%: refused at
// load, and per month behind that.
func TestLayersQuotaAndExcessYRT(t *testing.T) {
	for _, basis := range []reinsurance.RetentionBasis{reinsurance.RetentionConstant, reinsurance.RetentionProportional} {
		x := yrt(t, "excess", 1e6, reinsurance.NARDeathBenefit, 0)
		x.RetentionBasis, x.RetentionBasisSet = basis, true
		bandRefused(t, wlBasis(t), ProductWholeLife, []string{"from 1,000,000 up — 190% in total (quota 90%, excess 100%)"}, namedQuotaYRT(t, "quota", 0.9), x)
		le := layerError(t, bandUncheckedEngine(t, wlBasis(t), ProductWholeLife, 24, namedQuotaYRT(t, "quota", 0.9), x), layerPoint(1.05e6))
		checkLayerError(t, le, []string{"quota", "excess"}, 1e6, 1.9, "at 190%")
	}
}

// Two coinsurance excess of retention treaties at 500,000 each take
// (face − R) / face of a policy with face 800,000: the same slice twice,
// refused at load, and per month behind that.
func TestLayersTwoExcessCoinsurance(t *testing.T) {
	bandRefused(t, wlBasis(t), ProductWholeLife, []string{"the face from 500,000 up — 200% in total (a 100%, b 100%)"}, coinsuranceExcess("a", 5e5), coinsuranceExcess("b", 5e5))
	e := bandUncheckedEngine(t, wlBasis(t), ProductWholeLife, 24, coinsuranceExcess("a", 5e5), coinsuranceExcess("b", 5e5))
	le := layerError(t, e, layerPoint(8e5))
	checkLayerError(t, le, []string{"a", "b"}, 5e5, 2, "coinsurance and modco treaties a and b cede the band of the face from 500,000 up")
}

// Coinsurance of 50% and a YRT excess of retention on the retained NAR are
// in different groups: no layer error.
func TestLayersCoinsuranceAndRetainedYRT(t *testing.T) {
	y := retainedYRT(constantYRT(t, "y", 5e5, reinsurance.NARDeathBenefit, 0))
	project(t, treatyEngine(t, wlBasis(t), ProductWholeLife, 24, coinsurance("c", 0.5), y), layerPoint(1.5e6))
}

// Treaties on the same layer that cede in different months don't overlap.
// At load: A recaptured at a date, B effective from that date on, are
// accepted; B effective before A's recapture date overlaps from its
// effective date, and so does B after a recapture by policy year (a policy
// issued later is still ceded by A). Per month, for one policy: A
// recaptured after policy year 10 and B effective from a date after that
// don't overlap; B effective before A's recapture does, from its effective
// month.
func TestLayersTiming(t *testing.T) {
	dated := constantYRT(t, "a", 1e6, reinsurance.NARDeathBenefit, 0)
	dated.RecaptureDate = date(2036, 1, 1)
	later := constantYRT(t, "b", 1e6, reinsurance.NARDeathBenefit, 0)
	later.Effective = &reinsurance.Effective{Date: date(2036, 1, 1)}
	project(t, datedTreatyEngine(t, 240, dated, later), layerPoint(1.5e6))
	sooner := constantYRT(t, "b", 1e6, reinsurance.NARDeathBenefit, 0)
	sooner.Effective = &reinsurance.Effective{Date: date(2030, 1, 15)}
	bandRefused(t, wlBasis(t), ProductWholeLife, []string{"from 1,000,000 up (from 2030-01-15, until 2036-01-01) — 200% in total (a 100%, b 100%)"}, dated, sooner)

	a := constantYRT(t, "a", 1e6, reinsurance.NARDeathBenefit, 0)
	a.RecaptureAfterPolicyYear = 10 // wlPoint is 6 months in: from month 115
	bandRefused(t, wlBasis(t), ProductWholeLife, []string{"from 1,000,000 up (from 2036-01-01) — 200% in total"}, a, later)
	project(t, datedBandUncheckedEngine(t, 240, a, later), layerPoint(1.5e6))
	le := layerError(t, datedBandUncheckedEngine(t, 240, a, sooner), layerPoint(1.5e6))
	if le.Month != 48 {
		t.Errorf("overlap from month %d, want 48 (January 2030)", le.Month)
	}
}

// datedBandUncheckedEngine is datedTreatyEngine without the load-time band
// check (bandUncheckedEngine).
func datedBandUncheckedEngine(t *testing.T, months int, ts ...*reinsurance.Treaty) *Engine {
	t.Helper()
	e := datedTreatyEngine(t, months)
	if err := e.useTreaties(&reinsurance.Treaties{Treaties: ts, SourceFile: "test.yaml"}); err != nil {
		t.Fatal(err)
	}
	return e
}

// A YRT quota share pool of 40%, 30% and 20% cedes 90% of the NAR; one of
// 40%, 40% and 30% cedes 110% of it: refused at load, and per month behind
// that.
func TestLayersQuotaPool(t *testing.T) {
	members := func(shares ...float64) []*reinsurance.Treaty {
		var ts []*reinsurance.Treaty
		for i, s := range shares {
			ts = append(ts, namedQuotaYRT(t, string(rune('a'+i)), s))
		}
		return ts
	}
	project(t, treatyEngine(t, wlBasis(t), ProductWholeLife, 24, members(0.4, 0.3, 0.2)...), layerPoint(1.5e6))
	bandRefused(t, wlBasis(t), ProductWholeLife, []string{"from 0 up — 110% in total (a 40%, b 40%, c 30%)"}, members(0.4, 0.4, 0.3)...)
	le := layerError(t, bandUncheckedEngine(t, wlBasis(t), ProductWholeLife, 24, members(0.4, 0.4, 0.3)...), layerPoint(1.5e6))
	checkLayerError(t, le, []string{"a", "b", "c"}, 0, 1.1, "a, b and c", "from 0 up at 110%")
}

// YRT excess of retention treaties held on different bases can't be
// compared per month: an error naming both bases. (These sets also cede
// a band twice, which the load refuses; the per-month check is reached
// past it.)
func TestLayersRetentionBases(t *testing.T) {
	p := yrt(t, "prop", 1e6, reinsurance.NARDeathBenefit, 0)
	p.RetentionBasis, p.RetentionBasisSet = reinsurance.RetentionProportional, true
	c := constantYRT(t, "const", 2e6, reinsurance.NARDeathBenefit, 0)
	bandRefused(t, wlBasis(t), ProductWholeLife, []string{"from 2,000,000 up — 200% in total (prop 100%, const 100%)"}, p, c)
	_, err := bandUncheckedEngine(t, wlBasis(t), ProductWholeLife, 24, p, c).Project(layerPoint(1.5e6))
	if err == nil || !strings.Contains(err.Error(), "prop (proportional) and const (constant)") || !strings.Contains(err.Error(), "retention_basis") {
		t.Errorf("error %v does not name both bases", err)
	}
	// A quota share fits with either basis (here on a policy below both
	// retentions: above one, quota and excess on the whole NAR overlap).
	*p.ExcessOfRetention = 2e6
	project(t, bandUncheckedEngine(t, wlBasis(t), ProductWholeLife, 24, p, namedQuotaYRT(t, "q", 0.1)), layerPoint(1.5e6))
	project(t, bandUncheckedEngine(t, wlBasis(t), ProductWholeLife, 24, c, namedQuotaYRT(t, "q", 0.1)), layerPoint(1.5e6))
}

// YRT treaties on one policy apply to the retained NAR all or none. Beside
// coinsurance a YRT treaty on the whole NAR is refused when the treaties
// are set (CheckTreatySet); the per-month check is reached past it.
func TestLayersRetainedAndWhole(t *testing.T) {
	q := namedQuotaYRT(t, "whole", 0.2)
	r := retainedYRT(namedQuotaYRT(t, "retained", 0.2))
	e, err := NewEngine(wlBasis(t), Config{Product: ProductWholeLife, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(testReserves{})
	if err := e.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{coinsurance("c", 0.5), q, r}, SourceFile: "test.yaml"}); err == nil ||
		!strings.Contains(err.Error(), "whole cedes from the whole net amount at risk") {
		t.Errorf("at load: %v", err)
	}
	_, err = bandUncheckedEngine(t, wlBasis(t), ProductWholeLife, 24, coinsurance("c", 0.5), q, r).Project(layerPoint(1.5e6))
	if err == nil || !strings.Contains(err.Error(), "must all apply to the retained share, or none") || !strings.Contains(err.Error(), "whole on the whole") {
		t.Errorf("error %v", err)
	}
	// Not when one of them does not cede the policy (its treaty field).
	r.AppliesToTreatyField = true
	project(t, bandUncheckedEngine(t, wlBasis(t), ProductWholeLife, 24, coinsurance("c", 0.5), q, r), layerPoint(1.5e6))
}

// PolicyTreaty.Layer: an excess of retention is all of the amount above
// it, a quota share its share of all of it, a layer limit the top of the
// band, and a treaty that does not cede the policy none.
func TestPolicyTreatyLayer(t *testing.T) {
	r, u := 1e6, 1e7
	x, err := (&reinsurance.Treaty{Form: reinsurance.Coinsurance, ExcessOfRetention: &r}).For(assumptions.Policy{}, 1.5e6, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if l := x.Layer(); l.Lower != 1e6 || l.Share != 1 || l.Upper < 1e300 || !near(x.Share, 1.0/3, 1e-15) {
		t.Errorf("excess: %+v, share %v", l, x.Share)
	}
	q, err := (&reinsurance.Treaty{Form: reinsurance.Coinsurance, QuotaShare: assumptions.Flat(0.3)}).For(assumptions.Policy{}, 1.5e6, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if l := q.Layer(); l.Lower != 0 || l.Share != 0.3 || q.Share != 0.3 {
		t.Errorf("quota share: %+v", l)
	}
	b, err := (&reinsurance.Treaty{Form: reinsurance.Coinsurance, ExcessOfRetention: &r, LayerLimit: &u, QuotaShare: assumptions.Flat(0.4), QuotaShareSet: true}).
		For(assumptions.Policy{}, 1.5e7, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if l := b.Layer(); l.Lower != 1e6 || l.Upper != 1e7 || l.Share != 0.4 || !near(b.Share, 0.4*9e6/1.5e7, 1e-15) {
		t.Errorf("band: %+v, share %v", l, b.Share)
	}
	x.Excluded = true
	if l := x.Layer(); l.Share != 0 {
		t.Errorf("excluded: %+v", l)
	}
}

// layerStress is a policy with 20 treaties for the timing checks: ten YRT
// excess of retention treaties at 5,000,000 held constant, recaptured
// after policy years 1 to 10 (eleven sets of treaties in turn), which
// over-cede the band from 5,000,000 up but never reach it on a NAR of
// 1,500,000, so every month is read; and ten YRT quota shares of 5%.
func layerStress(t *testing.T) []*reinsurance.Treaty {
	var ts []*reinsurance.Treaty
	for i := range 10 {
		x := constantYRT(t, "x"+string(rune('a'+i)), 5e6, reinsurance.NARDeathBenefit, 0)
		x.RecaptureAfterPolicyYear = i + 1
		ts = append(ts, x, namedQuotaYRT(t, "q"+string(rune('a'+i)), 0.05))
	}
	return ts
}

// The layer check of a policy with 20 treaties over 50 years, at its worst
// (every month read), takes well under a millisecond. (The load refuses
// these treaties; the per-month check is timed past it.)
func TestLayersCheckTime(t *testing.T) {
	const months = 600
	e := bandUncheckedEngine(t, wlBasis(t), ProductWholeLife, months, layerStress(t)...)
	mp := layerPoint(1.5e6)
	r := project(t, e, mp)
	pts, err := e.treaties.For(mp.Policy(), mp.RetentionFace(), e.deathBenefitLevel(&mp), mp.Treaty)
	if err != nil {
		t.Fatal(err)
	}
	const runs = 200
	start := time.Now()
	for range runs {
		if err := e.checkLayers(&r.Flows, &mp, pts, r.Summary.OpeningReserve); err != nil {
			t.Fatal(err)
		}
	}
	each := time.Since(start) / runs
	t.Logf("layer check, 20 treaties, %d months: %v a policy", months, each)
	if each > time.Millisecond {
		t.Errorf("layer check takes %v a policy, over a millisecond", each)
	}
	if allocs := testing.AllocsPerRun(20, func() { _ = e.checkLayers(&r.Flows, &mp, pts, r.Summary.OpeningReserve) }); allocs > 0 {
		t.Errorf("layer check allocates %v times a policy", allocs)
	}
}
