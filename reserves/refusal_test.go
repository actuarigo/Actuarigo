package reserves

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// UC1a: RecordRefusal, read on the record and its policy basis without
// projecting, is the refusal the projection meets (the same constructor,
// its message unchanged). Multiple ULSG guarantees and a
// market value adjustment under
// CARVM since UC2e are both accepted.
func TestRecordRefusalBeforeProjecting(t *testing.T) {
	policy := func(exp *assumptions.Basis, mp projection.ModelPoint) func() (*assumptions.PolicyBasis, bool) {
		return func() (*assumptions.PolicyBasis, bool) {
			pb, err := exp.For(mp.Policy())
			return &pb, err == nil
		}
	}
	// CARVM.
	basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "")
	rb, err := Load(filepath.Join(filepath.Dir(basis), "reserves.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	fda := rb.ForProduct(projection.ProductFDA)
	mp := d1MP()
	if r := fda.RecordRefusal(&mp, policy(assumptionsWith(t), mp)); r != nil {
		t.Errorf("D1's contract refused: %v", r)
	}
	mva := assumptionsWith(t, "account_value:\n", "account_value:\n  interest_scenarios: "+mustAbs(t, "../testdata/interest_scenarios.yaml")+"\n", "  contract:\n", "  contract:\n    market_value_adjustment: {period_months: 60, renews: true, market_rate: {tenor: 5y, scalar: 1.0, spread: 0.0}, floor: -0.10, cap: 0.10}\n")
	// A market value adjustment is valued since UC2e: no refusal, and the
	// projection values it.
	if r := fda.RecordRefusal(&mp, policy(mva, mp)); r != nil {
		t.Errorf("MVA contract refused: %v", r)
	}
	if _, err = carvmRun(t, basis, mva, mp, 12); err != nil {
		t.Errorf("MVA contract: %v", err)
	}
	// The VM-20 NPR, with and without secondary guarantees.
	two := filepath.Join(t.TempDir(), "two.yaml")
	body := "format_version: 2\nextends: " + mustAbs(t, "../testdata/us_stat/fixture_ulsg.yaml") + `
universal_life:
  secondary_guarantees:
    - {name: spec, kind: specified_premium, to_age: 90, specified_premium_annual: 2400, catch_up: not_allowed}
    - {name: spec2, kind: specified_premium, to_age: 80, specified_premium_annual: 3000, catch_up: not_allowed}
`
	if err := os.WriteFile(two, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "reserves.yaml")
	if err := os.WriteFile(cfg, []byte("method: us_stat\nvaluation_basis: "+mustAbs(t, vm20OtherBasis)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	vb, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ul := vb.ForProduct(projection.ProductUL)
	ump := vm20ULPoint(t, "min", assumptions.Female, 50, "2022-06-01", 200000, 15, 50, 2400, 3800)
	for name, c := range map[string]struct {
		file    string
		refused bool
	}{"two guarantees": {two, false}, "one guarantee": {"../testdata/us_stat/fixture_ulsg.yaml", false}, "none": {"../testdata/liability_assumptions_ul_guaranteed.yaml", false}} {
		exp, err := assumptions.LoadBasis(c.file)
		if err != nil {
			t.Fatal(err)
		}
		r := ul.RecordRefusal(&ump, policy(exp, ump))
		if (r != nil) != c.refused {
			t.Errorf("%s: %v", name, r)
			continue
		}
		if _, err := vm20ULRun(t, c.file, vm20OtherBasis, ump); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// UF3a: coinsurance and yearly renewable term are accepted by the VM-20
// ULSG method.
func TestRecordRefusalCedingYRT(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "reserves.yaml")
	if err := os.WriteFile(cfg, []byte("method: us_stat\nvaluation_basis: "+mustAbs(t, vm20OtherBasis)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	vb, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ul := vb.ForProduct(projection.ProductUL)
	exp, err := assumptions.LoadBasis("../testdata/us_stat/fixture_ulsg.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mp := vm20ULPoint(t, "min", assumptions.Female, 50, "2022-06-01", 200000, 15, 50, 2400, 3800)
	policy := func() (*assumptions.PolicyBasis, bool) {
		pb, err := exp.For(mp.Policy())
		return &pb, err == nil
	}
	if r := ul.RecordRefusalCeding(&mp, policy, []projection.CededFlows{{Form: reinsurance.Coinsurance}}); r != nil {
		t.Errorf("coinsurance: %v", r)
	}
	if r := ul.RecordRefusalCeding(&mp, policy, []projection.CededFlows{{Form: reinsurance.YRT}}); r != nil {
		t.Errorf("YRT: %v", r)
	}
}
