package projection

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/goccy/go-yaml"
)

// fromInforce is a number assumption read from the in-force attribute attr
// (default def), named key.
func fromInforce(t *testing.T, key, attr string, def float64) assumptions.Varying[float64] {
	t.Helper()
	var v assumptions.Varying[float64]
	if err := yaml.Unmarshal([]byte("{from_inforce: "+attr+", default: "+yamlNum(def)+"}"), &v); err != nil {
		t.Fatal(err)
	}
	return v.Named(key)
}

func yamlNum(x float64) string { b, _ := yaml.Marshal(x); return string(b[:len(b)-1]) }

// mustResolve is terms resolved for a policy no rule singles out.
func mustResolve(t *testing.T, terms *assumptions.ContractTerms) *assumptions.PolicyContractTerms {
	t.Helper()
	r, err := terms.Resolve(assumptions.Policy{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A deferred annuity's policy fee, annuitization rate and minimum cash
// value are each policy's own: read from the record's attributes, the
// projection is the one the same numbers for every policy give.
func TestFDAContractTermsPerPolicy(t *testing.T) {
	sc := []float64{0.07, 0.06, 0.05}
	flat := fdaTestBasis(t, 0.01, 0.05, 0.02, sc, assumptions.AVMinimumCashValue{PremiumPct: 0.9, Rate: 0.03, AnnualFee: 20})
	flat.AccountValue.PolicyFee, flat.AccountValue.AnnuitizationRate = assumptions.Flat(30.0), assumptions.Flat(0.02)
	varied := fdaTestBasis(t, 0.01, 0.05, 0.02, sc, assumptions.AVMinimumCashValue{Rate: 0.03})
	varied.AccountValue.PolicyFee = fromInforce(t, "account_value.contract.policy_fee", "fee", 0)
	varied.AccountValue.AnnuitizationRate = fromInforce(t, "account_value.contract.annuitization_rate", "ann", 0)
	varied.AccountValue.MinimumCashValue.PremiumPct = fromInforce(t, "account_value.contract.minimum_cash_value.premium_pct", "pct", 0)
	varied.AccountValue.MinimumCashValue.AnnualFee = fromInforce(t, "account_value.contract.minimum_cash_value.annual_fee", "mfee", 0)
	cfg := Config{Product: ProductFDA, HorizonMonths: 120}
	want, err := Project(fdaPoint(0, 0), flat, cfg)
	if err != nil {
		t.Fatal(err)
	}
	mp := fdaPoint(0, 0)
	mp.Attrs = map[string]string{"fee": "30", "ann": "0.02", "pct": "0.9", "mfee": "20"}
	got, err := Project(mp, varied, cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, g := want.Flows, got.Flows
	for _, c := range []struct {
		name      string
		want, got []float64
	}{{"account value", w.AccountValue, g.AccountValue}, {"surrenders", w.Surrenders, g.Surrenders}, {"cash value", w.CashValue, g.CashValue},
		{"annuitizations", w.AnnuitizationAV, g.AnnuitizationAV}, {"top-up", w.MCVTopUp, g.MCVTopUp}} {
		if !slices.Equal(c.want, c.got) {
			t.Errorf("%s differs: %v, want %v", c.name, c.got[:13], c.want[:13])
		}
	}
	if slices.Max(g.AnnuitizationAV) == 0 || slices.Max(g.MCVTopUp) == 0 {
		t.Error("the test reads no annuitization or minimum: make it")
	}
	// Another record's own numbers give another projection.
	mp.Attrs = map[string]string{"fee": "0", "ann": "0", "pct": "0.9", "mfee": "20"}
	other, err := Project(mp, varied, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Max(other.Flows.AnnuitizationAV) != 0 || slices.Equal(other.Flows.AccountValue, g.AccountValue) {
		t.Error("a record with no fee and no annuitization projects as one with them")
	}
}
