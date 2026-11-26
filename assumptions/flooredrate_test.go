package assumptions

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// oneRate is a rate that is one value for every policy.
func oneRate(v Varying[FlooredRate]) FlooredRate { return v.Values()[0] }

// withTable writes a CSV beside the basis at path and loads the basis.
func withTable(t *testing.T, path, name, body string) (*Basis, error) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return LoadBasis(path)
}

// The table the per-policy tests read: plan P1 one value, every other plan
// another.
const ratesCSV = "plan_code,value\nP1,0.041\nP2,0.052\n"

// UI03: the accumulation rate and the interest adjustment's dividend rate,
// each with its floor, read per policy: a leaf from an in-force column, a
// leaf from a table, the whole rate from a column, rules; one value for
// every policy loads as it did.
func TestDividendRatesPerPolicy(t *testing.T) {
	div := func(acc, ia string) string {
		s := strings.Replace(dividendsYAML, "accumulation_rate: 0.03", "accumulation_rate: "+acc, 1)
		if ia != "" {
			s += "  interest_adjustment: {dividend_rate: " + ia + ", scale_rate: 0.05}\n"
		}
		return s
	}
	resolve := func(b *Basis, p Policy) *PolicyDividends {
		t.Helper()
		pb, err := b.For(p)
		if err != nil {
			t.Fatal(err)
		}
		return pb.Dividends
	}
	// One value for every policy: a number and the map give the same rate,
	// and every policy takes it.
	plain, err := LoadBasis(writeParBasis(t, div("0.03", "0.04")))
	if err != nil {
		t.Fatal(err)
	}
	mapped, err := LoadBasis(writeParBasis(t, div("{rate: 0.03}", "{rate: 0.04}")))
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{IssueAge: 35, PlanCode: "P1"}
	a, m := resolve(plain, p), resolve(mapped, p)
	if !plain.Dividends.AccumulationRate.IsFlat() || a.AccumulationRate != m.AccumulationRate || a.AccumulationRate.Rate != 0.03 || a.AccumulationFloor != nil ||
		a.DividendRate.Rate != 0.04 || a.DividendRate != m.DividendRate || a.DividendRateFloor != nil {
		t.Fatalf("flat: %+v / %+v", a, m)
	}

	// The accumulation rate's rate from a column, its floor from a table;
	// the dividend rate from rules.
	b, err := withTable(t, writeParBasis(t, div("{rate: {from_inforce: acc}, floor: {from_table: rates.csv}}",
		"[{plan: P2, value: {rate: 0.06, floor: 0.02}}, {value: 0.04}]")), "rates.csv", ratesCSV)
	if err != nil {
		t.Fatal(err)
	}
	if b.Dividends.AccumulationRate.IsFlat() || len(b.Attributes()) != 1 || b.Attributes()[0] != "acc" {
		t.Fatalf("attributes %v", b.Attributes())
	}
	d := resolve(b, Policy{IssueAge: 35, PlanCode: "P1", Attrs: map[string]string{"acc": "0.025"}})
	if d.AccumulationRate.Rate != 0.025 || d.AccumulationFloor == nil || *d.AccumulationFloor != 0.041 || d.DividendRate.Rate != 0.04 || d.DividendRateFloor != nil {
		t.Errorf("P1: rate %+v floor %v, dividend rate %+v", d.AccumulationRate, d.AccumulationFloor, d.DividendRate)
	}
	d = resolve(b, Policy{IssueAge: 35, PlanCode: "P2", Attrs: map[string]string{"acc": "0.035"}})
	if d.AccumulationRate.Rate != 0.035 || *d.AccumulationFloor != 0.052 || d.DividendRate.Rate != 0.06 || *d.DividendRateFloor != 0.02 {
		t.Errorf("P2: rate %+v floor %v, dividend rate %+v floor %v", d.AccumulationRate, *d.AccumulationFloor, d.DividendRate, d.DividendRateFloor)
	}
	// A blank cell without a default, and a rate below -1: the record's
	// error, naming the key.
	for cell, want := range map[string]string{"": "acc is blank", "-2": "dividends.accumulation_rate"} {
		if _, err := b.For(Policy{IssueAge: 35, PlanCode: "P1", Attrs: map[string]string{"acc": cell}}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("acc %q: error %v, want %q", cell, err, want)
		}
	}

	// The whole rate from a column ({from_inforce, default}): that rate,
	// no floor.
	b, err = LoadBasis(writeParBasis(t, div("{from_inforce: acc, default: 0.02}", "")))
	if err != nil {
		t.Fatal(err)
	}
	for cell, want := range map[string]float64{"0.045": 0.045, "": 0.02} {
		d := resolve(b, Policy{IssueAge: 35, Attrs: map[string]string{"acc": cell}})
		if d.AccumulationRate.Rate != want || d.AccumulationRate.Scalar != 1 || d.AccumulationFloor != nil {
			t.Errorf("acc %q: %+v, want %v", cell, d.AccumulationRate, want)
		}
	}
	// A floor below -1 in a rule is the file's error.
	if _, err := LoadBasis(writeParBasis(t, div("[{plan: P1, value: {rate: 0.03, floor: -2}}, {value: 0.03}]", ""))); err == nil || !strings.Contains(err.Error(), "accumulation_rate.floor") {
		t.Errorf("a rule's floor below -1: %v", err)
	}
}

// UI03: the loan rate per policy; it takes no floor, and a tenor of a rule
// is checked against the scenario file.
func TestChargedRatePerPolicy(t *testing.T) {
	flat, err := LoadBasis(writeEndowmentBasis(t, "policy_loans:\n  charged_rate: 0.06\n"))
	if err != nil {
		t.Fatal(err)
	}
	mapped, err := LoadBasis(writeEndowmentBasis(t, "policy_loans:\n  charged_rate: {rate: 0.06}\n"))
	if err != nil {
		t.Fatal(err)
	}
	pf, err1 := flat.For(Policy{IssueAge: 35})
	pm, err2 := mapped.For(Policy{IssueAge: 35})
	if err1 != nil || err2 != nil || !reflect.DeepEqual(pf.PolicyLoans, pm.PolicyLoans) || pf.PolicyLoans.ChargedRate.Rate != 0.06 || !flat.PolicyLoans.ChargedRate.IsFlat() {
		t.Fatalf("flat: %v %v %+v %+v", err1, err2, pf.PolicyLoans, pm.PolicyLoans)
	}
	b, err := withTable(t, writeEndowmentBasis(t, "policy_loans:\n  charged_rate:\n    - {plan: P2, value: {rate: {from_table: rates.csv}}}\n    - {value: {rate: {from_inforce: lr, default: 0.05}}}\n"), "rates.csv", ratesCSV)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		p    Policy
		want float64
	}{
		{Policy{IssueAge: 35, PlanCode: "P2"}, 0.052},
		{Policy{IssueAge: 35, PlanCode: "P1", Attrs: map[string]string{"lr": "0.08"}}, 0.08},
		{Policy{IssueAge: 35, PlanCode: "P1"}, 0.05},
	} {
		pb, err := b.For(c.p)
		if err != nil || pb.PolicyLoans.ChargedRate.Rate != c.want {
			t.Errorf("%+v: %v %+v, want %v", c.p, err, pb, c.want)
		}
	}
	if _, err := b.For(Policy{IssueAge: 35, Attrs: map[string]string{"lr": "-0.01"}}); err == nil || !strings.Contains(err.Error(), "policy_loans.charged_rate") {
		t.Errorf("a negative rate read: %v", err)
	}
	if _, err := LoadBasis(writeEndowmentBasis(t, "policy_loans:\n  charged_rate: {rate: 0.06, floor: 0.01}\n")); err == nil || !strings.Contains(err.Error(), "takes no floor") {
		t.Errorf("a floor: %v", err)
	}
	if _, err := LoadBasis(writeEndowmentBasis(t, "policy_loans:\n  charged_rate: [{plan: P1, value: {tenor: 5y}}, {value: 0.06}]\n")); err == nil || !strings.Contains(err.Error(), "tenor 5y") {
		t.Errorf("a rule's tenor with no scenario file: %v", err)
	}
}

// UI03: the SPIA grade-off's ages per policy: a column, a table, rules;
// both flat load the one grade-off every policy shares.
func TestRatedAgeGradeOffPerPolicy(t *testing.T) {
	load := func(block string) (*Basis, error) {
		p := filepath.Join(t.TempDir(), "basis.yaml")
		body := "discount_rate: 0.05\nexpenses: {per_policy_annual: 0, pct_of_premium: 0, inflation: 0, acquisition: {per_policy: 0, per_1000_face: 0, pct_of_first_year_premium: 0}}\ncommissions: {upfront_pct_of_premium: 0, trail_pct_of_premium_by_policy_year: []}\nmortality:\n  rated_age_grade_off: " + block + "\n"
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return withTable(t, p, "ages.csv", "plan_code,value\nP1,95\nP2,85\n")
	}
	b, err := load("{start_age: 80, end_age: 90}")
	if err != nil {
		t.Fatal(err)
	}
	m1, _ := b.MortalityFor(Policy{IssueAge: 65})
	m2, _ := b.MortalityFor(Policy{IssueAge: 70})
	if m1.RatedAgeGradeOff == nil || m1.RatedAgeGradeOff != m2.RatedAgeGradeOff || *m1.RatedAgeGradeOff != (RatedAgeGradeOff{80, 90}) {
		t.Fatalf("flat: %+v %+v", m1.RatedAgeGradeOff, m2.RatedAgeGradeOff)
	}
	b, err = load("{start_age: [{plan: P2, value: 80}, {from_inforce: grade_from, default: 80}], end_age: {from_table: ages.csv}}")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		p    Policy
		want RatedAgeGradeOff
	}{
		{Policy{IssueAge: 65, PlanCode: "P1", Attrs: map[string]string{"grade_from": "70"}}, RatedAgeGradeOff{70, 95}},
		{Policy{IssueAge: 65, PlanCode: "P2"}, RatedAgeGradeOff{80, 85}},
	} {
		m, err := b.MortalityFor(c.p)
		if err != nil || m.RatedAgeGradeOff == nil || *m.RatedAgeGradeOff != c.want {
			t.Errorf("%+v: %v %+v, want %+v", c.p, err, m.RatedAgeGradeOff, c.want)
		}
	}
	// start_age at or past end_age for a policy, or not a whole age: the
	// record's error.
	for cell, want := range map[string]string{"96": "start_age 96, end_age 95", "80.5": "whole ages"} {
		if _, err := b.MortalityFor(Policy{IssueAge: 65, PlanCode: "P1", Attrs: map[string]string{"grade_from": cell}}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("grade_from %s: %v, want %q", cell, err, want)
		}
	}
	if _, err := load("[{plan: P1, value: {start_age: 80, end_age: 90}}]"); err == nil {
		t.Error("the block as rules: no error (each age varies, not the block)")
	}
	if _, err := load("{start_age: [{plan: P1, value: 80.5}, {value: 80}], end_age: 90}"); err == nil || !strings.Contains(err.Error(), "whole ages") {
		t.Errorf("a rule's start age not whole: %v", err)
	}
}
