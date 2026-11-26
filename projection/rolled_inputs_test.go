package projection

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The rolled snapshot's in-force fields are checked as any other (VB01_4d,
// QA round 1): premium_face does not stop Validate checking the rest of
// the record, a negative one is refused, and it is refused where nothing
// would read it; the grace fields are range-checked.

// premium_face given, with another field invalid: the other is still
// rejected; a negative premium_face is rejected.
func TestPremiumFaceValidateContinues(t *testing.T) {
	mp := rateTerm()
	mp.PremiumFace = paidPtr(200000)
	if err := mp.Validate(); err != nil {
		t.Fatalf("valid record with premium_face: %v", err)
	}
	mp.AccountValue.Value = -1
	if err := mp.Validate(); err == nil || !strings.Contains(err.Error(), "account_value") {
		t.Errorf("premium_face and a negative account_value: err = %v, want the account_value refusal", err)
	}
	for _, v := range []float64{-5, math.NaN()} { // NaN too: a < 0 guard would pass it
		mp = rateTerm()
		mp.PremiumFace = paidPtr(v)
		if err := mp.Validate(); err == nil || !strings.Contains(err.Error(), "premium_face") {
			t.Errorf("premium_face %v: err = %v, want refused", v, err)
		}
	}
}

// premium_face is read by a rate_per_1000 premium only: it projects there,
// and is refused on a record whose premium is another type and on an
// account value product.
func TestPremiumFaceOnlyRatePer1000(t *testing.T) {
	cfg := Config{Product: ProductTerm, HorizonMonths: 240}
	b := basisWith(flatTable(t, 0))
	b.Premium = ratePremium(t, levelRates("1.20"), 60, assumptions.ModalFactors{Monthly: 0.0875})
	mp := rateTerm()
	mp.PremiumFace = paidPtr(200000)
	r, err := Project(mp, b, cfg)
	if err != nil {
		t.Fatalf("rate_per_1000: %v", err)
	}
	if want := (1.20*200 + 60) * 0.0875; !near(r.Flows.Premiums[0], want, 1e-12) {
		t.Errorf("rate_per_1000 on premium_face: premium %v, want %v", r.Flows.Premiums[0], want)
	}
	plain := basisWith(flatTable(t, 0)) // no premium block: the record's own modal_premium
	if _, err := Project(mp, plain, cfg); err == nil || !strings.Contains(err.Error(), "premium is not rate_per_1000") {
		t.Errorf("fixed premium with premium_face: err = %v, want refused", err)
	}
	fda := fdaTestBasis(t, 0.01, 0.05, 0.02, nil, assumptions.AVMinimumCashValue{})
	f := fdaPoint(24, 500)
	f.PremiumFace = paidPtr(1000)
	if _, err := Project(f, fda, Config{Product: ProductFDA, HorizonMonths: 60}); err == nil || !strings.Contains(err.Error(), "product fda has an account value") {
		t.Errorf("FDA with premium_face: err = %v, want refused", err)
	}
}

// The grace fields: months in default at least 0 and below the basis'
// grace_period_months, arrears at least 0.
func TestGraceFieldsRange(t *testing.T) {
	months := func(m int) *int { return &m }
	for name, c := range map[string]struct {
		g    GraceTerms
		want string
	}{
		"months < 0": {GraceTerms{MonthsInDefault: months(-1)}, "grace_months_in_default -1 is below 0"},
		"fees < 0":   {GraceTerms{MonthsInDefault: months(0), ArrearsFees: -1}, "grace_arrears_fees"},
		"coi < 0":    {GraceTerms{MonthsInDefault: months(0), ArrearsCOI: -2}, "grace_arrears_coi"},
		"fees NaN":   {GraceTerms{MonthsInDefault: months(0), ArrearsFees: math.NaN()}, "grace_arrears_fees"}, // a < 0 guard would pass it
		"coi NaN":    {GraceTerms{MonthsInDefault: months(0), ArrearsCOI: math.NaN()}, "grace_arrears_coi"},
	} {
		mp := ModelPoint{ID: "g", IssueAge: 40, PolicyCount: 1}
		mp.UniversalLife.Grace = c.g
		if err := mp.Validate(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
	ul := &assumptions.PolicyUniversalLife{UniversalLife: &assumptions.UniversalLife{}, GracePeriodMonths: 2}
	for m, want := range map[int]string{0: "", 1: "", 2: "R1: grace_months_in_default 2 must be below universal_life.grace_period_months 2", 5: "grace_months_in_default 5 must be below"} {
		mp := ModelPoint{ID: "R1", PremiumMode: Annual, PayYears: 20}
		mp.UniversalLife.Grace.MonthsInDefault = months(m)
		err := ulChecks(&mp, ul, ProductUL, "universal_life")
		switch {
		case want == "" && err != nil:
			t.Errorf("months %d: %v", m, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("months %d: err = %v, want %q", m, err, want)
		}
	}
}
