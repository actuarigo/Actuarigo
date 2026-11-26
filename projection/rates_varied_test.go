package projection

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// parOver is the par fixture with its keys overridden by extra (YAML at the
// file's top level: the dividends and policy_loans blocks).
func parOver(t *testing.T, extra string) *assumptions.Basis {
	t.Helper()
	base, err := filepath.Abs("../testdata/liability_assumptions_wl_par.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "basis.yaml")
	if err := os.WriteFile(p, []byte("format_version: 2\nextends: "+base+"\n"+extra), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// UI03: the dividend accumulation rate and its floor, the interest
// adjustment's dividend rate and its floor, and the loan rate, each read
// per policy (from the record's attributes), project the record exactly as
// the same numbers given as one value for every policy.
func TestRatesPerPolicyProjectAsFlat(t *testing.T) {
	flat := parOver(t, `dividends:
  accumulation_rate: {rate: 0.03, floor: 0.045}
  interest_adjustment: {dividend_rate: {rate: 0.04, floor: 0.06}, scale_rate: 0.05}
policy_loans:
  charged_rate: 0.07
`)
	varied := parOver(t, `dividends:
  accumulation_rate: {rate: {from_inforce: acc, default: 0}, floor: {from_inforce: acc_floor}}
  interest_adjustment: {dividend_rate: {rate: {from_inforce: div}, floor: {from_inforce: div_floor}}, scale_rate: 0.05}
policy_loans:
  charged_rate:
    - {plan: NONE, value: 0.01}
    - {value: {rate: {from_inforce: loan}}}
`)
	ef, ev := parEngine(t, flat), parEngine(t, varied)
	n := 0
	for _, mp := range parAdjustedCells(t) {
		if mp.Participating.DividendOption != DividendAccumulate {
			continue
		}
		mp.Loans.Balance = 1 // a loan every cell's cash value covers
		want, err := ef.Project(mp)
		if err != nil {
			continue // a cell with no cash value at the valuation date: no loan to grow
		}
		mp.Attrs = map[string]string{"acc": "0.03", "acc_floor": "0.045", "div": "0.04", "div_floor": "0.06", "loan": "0.07"}
		got := project(t, ev, mp)
		if !reflect.DeepEqual(want.Flows.Par, got.Flows.Par) || !reflect.DeepEqual(want.Flows.Loans, got.Flows.Loans) || netOf(want.Flows) != netOf(got.Flows) {
			t.Errorf("%s: the rates read per policy project differently from the same rates given flat", mp.ID)
		}
		sum := func(xs []float64) (s float64) {
			for _, x := range xs {
				s += x
			}
			return s
		}
		gotInterest, gotAcc := sum(got.Flows.Loans.InterestAccrued), sum(got.Flows.Par.AccumulationInterest)
		// Another record's own rates give another projection.
		mp.Attrs = map[string]string{"acc": "0.01", "acc_floor": "0.02", "div": "0.02", "div_floor": "0.03", "loan": "0.09"}
		other := project(t, ev, mp)
		if sum(other.Flows.Loans.InterestAccrued) == gotInterest || sum(other.Flows.Par.AccumulationInterest) == gotAcc {
			t.Errorf("%s: other rates project the same", mp.ID)
		}
		n++
	}
	if n == 0 {
		t.Fatal("no cell takes accumulations")
	}
}

// The SPIA's experience grade-off, its start age read per policy, projects
// as the same grade-off given flat.
func TestRatedGradeOffPerPolicyProjectsAsFlat(t *testing.T) {
	var csv strings.Builder
	csv.WriteString("attained_age,rate\n")
	for age := 0; age <= 120; age++ {
		fmt.Fprintf(&csv, "%d,%.6f\n", age, float64(age)/1000)
	}
	table, err := assumptions.ReadSelectUltimateCSV("age-specific", strings.NewReader(csv.String()))
	if err != nil {
		t.Fatal(err)
	}
	b := basisWith(table)
	mp := spia(AnnuityLife, 0, 0)
	mp.IssueAge, mp.Annuity.RatedYears = 65, 5
	mp.DurationMonths = 20 * 12
	cfg := Config{Product: ProductSPIA, HorizonMonths: 240}
	b.MortalityRatedAgeGradeOff = assumptions.FlatRatedAgeGradeOff(&assumptions.RatedAgeGradeOff{StartAge: 80, EndAge: 90})
	want, err := Project(mp, b, cfg)
	if err != nil {
		t.Fatal(err)
	}
	wantQ := slices.Clone(want.Flows.QxTable)
	b.MortalityRatedAgeGradeOff = &assumptions.RatedAgeGrading{StartAge: fromInforce(t, "mortality.rated_age_grade_off.start_age", "grade_from", 0), EndAge: assumptions.Flat(90.0)}
	mp.Attrs = map[string]string{"grade_from": "80"}
	got, err := Project(mp, b, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(wantQ, got.Flows.QxTable) || !reflect.DeepEqual(want.Flows.AnnuityPayments, got.Flows.AnnuityPayments) {
		t.Error("the grade-off read per policy projects differently from the same grade-off given flat")
	}
	mp.Attrs = map[string]string{"grade_from": "70"}
	other, err := Project(mp, b, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(other.Flows.QxTable, wantQ) {
		t.Error("another start age projects the same")
	}
	mp.Attrs = map[string]string{"grade_from": "95"}
	if _, err := Project(mp, b, cfg); err == nil {
		t.Error("a start age past the end age: no error")
	}
}

// netOf is the sum of a projection's net cash flows.
func netOf(cf CashFlows) float64 {
	s := 0.0
	for t := range cf.Discount {
		s += cf.Net(t)
	}
	return s
}
