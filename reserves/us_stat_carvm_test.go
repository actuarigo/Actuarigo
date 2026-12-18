package reserves

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// Appendix A's CARVM examples D1 and D2 (the US statutory spec's
// appendix_a_worked_examples.md, A.D; the arithmetic is printed by
// us_stat/oracles/appendix_a_deferred.py D1 D2): a male aged 65 (ANB)
// issued 1 January 2026 on the 2012 IAR generational, surrender at 4.25%
// (Plan C), death and annuitization at 5.00% (Plan A), the guaranteed
// purchase basis static 2012 IAM male at 1.5%, annual and compared at
// anniversaries (τ = 0: the projection credits a whole year by the first
// anniversary).

const d1Assumptions = "../testdata/us_stat/d1_fda.yaml"

// carvmBasisFile writes a valuation-basis file with one fda band and
// returns its path: surrender and plan A rates (YAML flow maps), and the
// band's options (a flow map's inside, "" for none beyond the horizon).
func carvmBasisFile(t *testing.T, surrender, planA, basis, options string, extra ...string) string {
	t.Helper()
	dir := t.TempDir()
	opts := "stream_horizon_years: 30"
	if options != "" {
		opts += ", " + options
	}
	band := "{name: D, issued_from: 2000-01-01, issued_to: 2099-12-31, mortality: " + mustAbs(t, iam2012) +
		", surrender_rate: " + surrender + ", plan_a_rate: " + planA + ", annuity_rate_basis: " + basis + ", options: {" + opts + "}}"
	body := "label: {valuation_basis: carvm test, regulatory_regime: \"US statutory (NAIC), unvetted\"}\n" +
		strings.Join(extra, "") + "products:\n  fda:\n    bands:\n      - " + band + "\n"
	p := filepath.Join(dir, "basis.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// d1Options are the shared basis' generational table.
func d1Options(t *testing.T, more string) string {
	o := "mortality_improvement: {scale: " + mustAbs(t, scaleG2) + ", base_year: 2012}"
	if more != "" {
		o += ", " + more
	}
	return o
}

// assumptionsWith writes D1's assumptions with each edit (old, new pairs)
// made, the table paths absolute, and loads them.
func assumptionsWith(t *testing.T, edits ...string) *assumptions.Basis {
	t.Helper()
	return assumptionsOn(t, assumptions.LoadOptions{}, edits...)
}

// assumptionsOn is assumptionsWith on the scenario files of opts (the
// projection's).
func assumptionsOn(t *testing.T, opts assumptions.LoadOptions, edits ...string) *assumptions.Basis {
	t.Helper()
	b, err := os.ReadFile(d1Assumptions)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(string(b), "../../tables/", mustAbs(t, "../tables")+"/")
	for i := 0; i+1 < len(edits); i += 2 {
		if !strings.Contains(s, edits[i]) {
			t.Fatalf("assumptions edit: no %q", edits[i])
		}
		s = strings.Replace(s, edits[i], edits[i+1], 1)
	}
	p := filepath.Join(t.TempDir(), "fda.yaml")
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	exp, err := assumptions.LoadBasisWith(p, opts)
	if err != nil {
		t.Fatal(err)
	}
	return exp
}

// d2Edits turn D1's contract into D2's SPDA: 4.5% for 3 years then the
// 1.5% minimum, 7% to 1% charges, a 10% free withdrawal that does not apply
// on a full surrender.
var d2Edits = []string{
	"guarantee_months: 60", "guarantee_months: 36",
	"stub:    {rate: 0.05}", "stub:    {rate: 0.045}",
	"issue:   {rate: 0.05}", "issue:   {rate: 0.045}",
	"renewal: {rate: 0.01}", "renewal: {rate: 0.015}",
	"floor: 0.01", "floor: 0.015",
	"free_withdrawal: 0.00", "free_withdrawal: 0.10\n    free_withdrawal_on_full_surrender: false",
	"[0.05, 0.04, 0.03, 0.02, 0.01]", "[0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01]",
}

// d1MP is D1's contract, issued 1 January 2026 and valued that day: one
// policy, its single premium of 100,000 paid, the account value 100,000.
func d1MP() projection.ModelPoint {
	return projection.ModelPoint{ID: "d1", Sex: assumptions.Male, IssueAge: 65, IssueDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		PolicyCount: 1, PremiumMode: projection.Single, PayYears: 1, ModalPremium: 100000, PaidMonths: 1,
		AccountValue: projection.AccountValueTerms{Value: 100000}}
}

// carvmRun projects mp on the assumptions with the basis' us_stat
// reserves, valued at the issue date, τ = 0.
func carvmRun(t *testing.T, basis string, exp *assumptions.Basis, mp projection.ModelPoint, months int) (projection.Result, error) {
	t.Helper()
	rb, err := NewStatutory(basis, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := rb.CheckLine(projection.ProductFDA, false); err != nil {
		t.Fatal(err)
	}
	tau := 0.0
	e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductFDA, HorizonMonths: months,
		ValuationDate: mp.IssueDate, CashFlowTiming: &tau})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(rb.ForProduct(projection.ProductFDA))
	return e.Project(mp)
}

func mustCarvmRun(t *testing.T, basis string, exp *assumptions.Basis, mp projection.ModelPoint, months int) projection.Result {
	t.Helper()
	r, err := carvmRun(t, basis, exp, mp, months)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// carvmPolicyOf is the CARVM set-up of a projected policy on the basis.
func carvmPolicyOf(t *testing.T, basis string, r *projection.Result) *carvmPolicy {
	t.Helper()
	b, err := loadUSStatBasis(basis)
	if err != nil {
		t.Fatal(err)
	}
	bands, err := b.bands(projection.ProductFDA)
	if err != nil {
		t.Fatal(err)
	}
	p, err := newCARVMPolicy(&r.Summary, &bands[0])
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// atAnniversary is the reserve per policy at the end of policy year y of a
// run from issue, with the stream that binds and its duration.
func atAnniversary(r *projection.Result, y int) (reserve float64, b projection.CARVMBinding, years float64) {
	t := 12*y - 1
	staying := inForceAtEnd(&r.Flows, t)
	return r.Flows.Reserves[t] / staying, projection.CARVMBinding(r.Flows.CARVM.Stream[t]), r.Flows.CARVM.Duration[t]
}

func checkBinding(t *testing.T, what string, got projection.CARVMBinding, years float64, want projection.CARVMBinding, wantYears float64) {
	t.Helper()
	if got != want || years != wantYears {
		t.Errorf("%s: binding %s at %v years, want %s at %v", what, got, years, want, wantYears)
	}
}

// D1 Part A: no mortality, surrender only, everything at 4.25%: the pure
// kernel.
func TestUSStatD1PartAKernel(t *testing.T) {
	band := &carvmBand{horizonYears: 30}
	p := &carvmPolicy{band: band, charges: []float64{0.05, 0.04, 0.03, 0.02, 0.01}, guaranteeMonths: 60, floor: 0.01,
		q: make([]float64, 200), iC: 0.0425, iA: 0.0425}
	v, err := p.value(0, 100000, 0, 0.05)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "D1 A reserve at issue", v.reserve, 103649.2532, 1e-8)
	rel(t, "D1 A reserve / AV", v.reserve/100000, 1.036493, 1e-6)
	checkBinding(t, "D1 A", v.binding, v.years, projection.CARVMSurrender, 5)

	band.chargeEnding = true
	v, _ = p.value(0, 100000, 0, 0.05)
	rel(t, "D1 A, ending_policy_year", v.reserve, 102612.7606, 1e-8)
	checkBinding(t, "D1 A ending_policy_year", v.binding, v.years, projection.CARVMSurrender, 5)

	band.chargeEnding = false
	v, _ = p.value(0, 100000, 0, 0.01) // a 1% guarantee throughout
	rel(t, "D1 A, 1% throughout", v.reserve, 95000, 1e-12)
	checkBinding(t, "D1 A 1%", v.binding, v.years, projection.CARVMCashValue, 0)
}

// D1 Part B: generational mortality, death, surrender and annuitization
// streams, through a projection; Part C on the static table.
func TestUSStatD1PartB(t *testing.T) {
	basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", d1Options(t, ""))
	r := mustCarvmRun(t, basis, assumptionsWith(t), d1MP(), 72)
	p := carvmPolicyOf(t, basis, &r)
	if p.q[0] != 0.006560 {
		t.Fatalf("q(65, 2026) = %v, want 0.006560", p.q[0])
	}
	v, err := p.value(0, 100000, 0, 0.05)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "D1 B reserve at duration 0", v.reserve, 103519.8305, 1e-6)
	rel(t, "D1 B opening reserve (the valuation date, duration 0)", r.Summary.OpeningReserve, 103519.8305, 1e-6)
	checkBinding(t, "D1 B duration 0", v.binding, v.years, projection.CARVMSurrender, 5)
	for _, c := range []struct {
		y    int
		want float64
	}{{1, 107965.4759}, {3, 117408.3638}} {
		got, b, years := atAnniversary(&r, c.y)
		rel(t, "D1 B reserve at duration "+string(rune('0'+c.y)), got, c.want, 1e-6)
		checkBinding(t, "D1 B", b, years, projection.CARVMSurrender, 5)
	}
	_, ratio, err := p.annuitization(5)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(ratio-0.797088) > 1e-6 {
		t.Errorf("annuity factor ratio at t = 5: %.7f, want 0.797088", ratio)
	}
	// Annuitization never binds: the best annuitization stream is well below.
	for m := 0; m < 72; m++ {
		if projection.CARVMBinding(r.Flows.CARVM.Stream[m]) == projection.CARVMAnnuitization {
			t.Errorf("month %d: annuitization binds", m)
		}
	}

	// Part C: static 2012 IAM (the stand-in for an older table).
	static := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "")
	pc := carvmPolicyOf(t, static, &r)
	v, err = pc.value(0, 100000, 0, 0.05)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "D1 C reserve at duration 0", v.reserve, 103484.7899, 1e-6)
	checkBinding(t, "D1 C", v.binding, v.years, projection.CARVMSurrender, 5)
}

// D2: an SPDA with a declining charge and a minimum guarantee, with and
// without the 10% free withdrawal streams.
func TestUSStatD2SPDA(t *testing.T) {
	exp := assumptionsWith(t, d2Edits...)
	for _, c := range []struct {
		name, options string
		want          [3]float64
		bind          [3]projection.CARVMBinding
	}{
		{"no withdrawal streams", "withdrawal_streams: none", [3]float64{96740.0988, 100842.6846, 109551.9480},
			[3]projection.CARVMBinding{projection.CARVMSurrender, projection.CARVMSurrender, projection.CARVMCashValue}},
		{"10% free withdrawal streams", "withdrawal_streams: free_pct", [3]float64{97424.7723, 101232.9662, 109551.9480},
			[3]projection.CARVMBinding{projection.CARVMWithdrawal, projection.CARVMWithdrawal, projection.CARVMCashValue}},
	} {
		basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", d1Options(t, c.options))
		r := mustCarvmRun(t, basis, exp, d1MP(), 120)
		p := carvmPolicyOf(t, basis, &r)
		v, err := p.value(0, 100000, 0, 0.045)
		if err != nil {
			t.Fatal(err)
		}
		rel(t, "D2 "+c.name+" duration 0", v.reserve, c.want[0], 1e-6)
		checkBinding(t, "D2 "+c.name+" duration 0", v.binding, v.years, c.bind[0], 3)
		for i, y := range []int{1, 3} {
			got, b, years := atAnniversary(&r, y)
			rel(t, "D2 "+c.name+" duration "+string(rune('0'+y)), got, c.want[i+1], 1e-6)
			checkBinding(t, "D2 "+c.name, b, years, c.bind[i+1], 3)
		}
		// Never below the cash value.
		for m := range r.Flows.Reserves {
			if staying := inForceAtEnd(&r.Flows, m); staying > 0 && r.Flows.Reserves[m] < staying*r.Flows.CashValueEOM[m]*(1-1e-12) {
				t.Errorf("D2 %s month %d: reserve %v below the cash value %v", c.name, m, r.Flows.Reserves[m]/staying, r.Flows.CashValueEOM[m])
			}
		}
	}
}

// Flexible premium on the issue-year basis (our own tests: Appendix A has
// no example).
func TestUSStatCARVMFlexiblePremium(t *testing.T) {
	basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", d1Options(t, ""))
	flex := func(extra ...string) *assumptions.Basis {
		return assumptionsWith(t, append([]string{"premium_type: single", "premium_type: flexible"}, extra...)...)
	}
	guaranteed := []string{"partial_withdrawal_by_policy_year: []", "partial_withdrawal_by_policy_year: []\n    future_premium_rate_guarantee: true"}
	flexMP := func(premiums ...float64) projection.ModelPoint {
		mp := d1MP()
		mp.PremiumMode, mp.PayYears = projection.Annual, len(premiums)
		if len(premiums) > 1 {
			mp.PremiumByPolicyYear = assumptions.RepeatingVector(premiums)
		}
		return mp
	}

	// One deposit of 100,000 at issue and nothing after: D1 Part B.
	exp := flex(guaranteed...)
	r := mustCarvmRun(t, basis, exp, flexMP(100000), 48)
	for _, c := range []struct {
		y    int
		want float64
	}{{1, 107965.4759}, {3, 117408.3638}} {
		got, _, _ := atAnniversary(&r, c.y)
		rel(t, "flexible, one deposit", got, c.want, 1e-6)
	}
	p := carvmPolicyOf(t, basis, &r)
	v0, err := p.value(0, 100000, 0, 0.05)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "flexible, one deposit, duration 0", v0.reserve, 103519.8305, 1e-6)

	// Scheduled future premiums of 10,000 a year never enter: the same
	// reserve at duration 0, and later the kernel on the account value
	// then (which holds the premiums paid).
	r2 := mustCarvmRun(t, basis, exp, flexMP(100000, 10000, 10000, 10000, 10000), 48)
	if a, b := r2.Summary.OpeningReserve, r.Summary.OpeningReserve; !(math.Abs(a-b) <= 1e-12*b) {
		t.Errorf("opening reserve (duration 0) with future premiums: %.10f, want %.10f as with one deposit", a, b)
	}
	rel(t, "flexible, one deposit, opening reserve", r.Summary.OpeningReserve, 103519.8305, 1e-6)
	av3 := r2.Flows.AccountValue[35] / inForceAtEnd(&r2.Flows, 35)
	rel(t, "account value at duration 3 with premiums", av3, 100000*1.05*1.05*1.05+10000*1.05*1.05+10000*1.05, 1e-12)
	got, _, _ := atAnniversary(&r2, 3)
	rel(t, "flexible with premiums, duration 3", got, 117408.3638*av3/115762.5, 1e-6)

	// Two deposits: 100,000 at issue and 20,000 at the first anniversary:
	// at duration 1, after the deposit, the kernel on 125,000 with the
	// remaining guarantee (recomputed in check/independent_carvm.py's
	// self-test).
	v1, err := p.value(12, 125000, 0, 0.05)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "two deposits, duration 1 on 125,000", v1.reserve, twoDepositReserve, 1e-9)
	checkBinding(t, "two deposits", v1.binding, v1.years, projection.CARVMSurrender, 5)
	r3 := mustCarvmRun(t, basis, exp, flexMP(100000, 20000), 24)
	p3 := carvmPolicyOf(t, basis, &r3)
	av13 := r3.Flows.AccountValue[12] / inForceAtEnd(&r3.Flows, 12)
	v13, err := p3.value(13, av13, 0, 0.05)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "two deposits, the month after the deposit", r3.Flows.Reserves[12]/inForceAtEnd(&r3.Flows, 12), v13.reserve, 1e-12)

	// A flexible premium contract on us_stat needs
	// future_premium_rate_guarantee.
	if _, err := carvmRun(t, basis, flex(), flexMP(100000), 24); err == nil || !strings.Contains(err.Error(), "future_premium_rate_guarantee") {
		t.Errorf("flexible premium without future_premium_rate_guarantee: %v", err)
	}
}

// twoDepositReserve is the reserve per policy at duration 1 on an account
// value of 125,000 (D1's guarantees, 4 years of the 5% guarantee left; our
// own figure: Appendix A has no flexible premium example), recomputed by
// check/independent_carvm.py's self-test. With no minimum cash value it is
// D1's duration 1 reserve × 125,000 / 105,000.
const twoDepositReserve = 128530.328474

// The annuity formula's add-on for no interest guarantee on future
// premiums: a 2025 issue, guarantee duration 5 years or less (NY Tables D
// and E, Appendix A R6). The add-on is for contracts with cash settlement
// only: the Plan A rate of a death or annuitization stream has none, so it
// is 5.00% either way (it was 5.25% with the add-on); the Plan C surrender
// rate takes it.
func TestUSStatCARVMRateAddOn(t *testing.T) {
	series := "rate_tables:\n  moodys: " + mustAbs(t, "../testdata/us_stat/moodys_june30.csv") + "\n"
	basis := carvmBasisFile(t, "{formula: annuity, series: moodys, plan: C}", "{formula: annuity, series: moodys}", "issue_year", "", series)
	b, err := loadUSStatBasis(basis)
	if err != nil {
		t.Fatal(err)
	}
	bands, _ := b.bands(projection.ProductFDA)
	c := bands[0].carvm
	for _, x := range []struct {
		guarantee bool
		want      float64
	}{{true, 0.05}, {false, 0.05}} {
		got, err := carvmRate(c.planA, 2025, 0, x.guarantee)
		if err != nil {
			t.Fatal(err)
		}
		if got != x.want {
			t.Errorf("2025 Plan A ≤5, future_premium_rate_guarantee %v: %v, want %v", x.guarantee, got, x.want)
		}
	}
	with, _ := carvmRate(c.surrender, 2025, 0, true)
	without, _ := carvmRate(c.surrender, 2025, 0, false)
	if !(without > with) {
		t.Errorf("2025 Plan C ≤5: %v without the future guarantee, %v with it: the add-on should raise it", without, with)
	}
	// The annuitization rate varies by the election date: the guarantee
	// duration is the years from issue to the election.
	r6, _ := carvmRate(c.planA, 2025, 6, true)
	r21, _ := carvmRate(c.planA, 2025, 21, true)
	if !(r21 < r6) {
		t.Errorf("Plan A at 6 years %v, at 21 years %v: the longer guarantee duration should take the lower weight", r6, r21)
	}
}

// An fda band's missing or misplaced keys are refused (an MVA contract is
// valued, UC2e); the change-in-fund basis loads (UC2f,
// us_stat_carvm_cif_test.go).
func TestUSStatCARVMRefusals(t *testing.T) {
	cif := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "change_in_fund", "")
	if _, err := loadUSStatBasis(cif); err != nil {
		t.Errorf("change_in_fund: %v", err)
	}
	noHorizon := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "")
	if err := os.WriteFile(noHorizon, []byte(strings.Replace(readText(t, noHorizon), "stream_horizon_years: 30", "charge_at_surrender: next_policy_year", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadUSStatBasis(noHorizon); err == nil || !strings.Contains(err.Error(), "stream_horizon_years") {
		t.Errorf("no stream_horizon_years: %v", err)
	}
	for name, edit := range map[string][2]string{
		"valuation_rate on fda":  {"annuity_rate_basis: issue_year", "annuity_rate_basis: issue_year, valuation_rate: {fixed: 0.05}"},
		"no annuity_rate_basis":  {", annuity_rate_basis: issue_year", ""},
		"unknown option":         {"stream_horizon_years: 30", "stream_horizon_years: 30, glwb: yes"},
		"plan on a fixed rate":   {"surrender_rate: {fixed: 0.0425}", "surrender_rate: {fixed: 0.0425, plan: C}"},
		"expense floor above 7%": {"stream_horizon_years: 30", "stream_horizon_years: 30, expense_allowance_floor_pct: 0.08"},
	} {
		p := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "")
		if err := os.WriteFile(p, []byte(strings.Replace(readText(t, p), edit[0], edit[1], 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := loadUSStatBasis(p); err == nil {
			t.Errorf("%s: no error", name)
		}
	}

	basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "")
	r := mustCarvmRun(t, basis, assumptionsWith(t), d1MP(), 12)
	terms := *r.Summary.Deferred.Terms
	terms.MVA = &assumptions.AVMarketValueAdjustment{PeriodMonths: 60}
	s := r.Summary
	s.Deferred.Terms = &terms
	b, _ := loadUSStatBasis(basis)
	bands, _ := b.bands(projection.ProductFDA)
	if _, err := newCARVMPolicy(&s, &bands[0]); err != nil { // valued since UC2e
		t.Errorf("MVA contract: %v", err)
	}
	terms.MVA, terms.Terms.AnnuitizationPurchase = nil, nil
	if _, err := newCARVMPolicy(&s, &bands[0]); err == nil || !strings.Contains(err.Error(), "annuitization_purchase") {
		t.Errorf("no purchase basis: %v", err)
	}
}

func readText(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A valuation age plus the stream horizon past the valuation table's last
// age (3d's accepted finding, fixed in USL01_5a): D1's contract at
// stream_horizon_years 50, projected 50 years from issue at 65, so the
// streams from every month-end after policy year 5 run past age 120. The
// streams stop at the table's end (survival 0 there), where the
// annuitization stream used to fail ("issue age 121 is outside the table").
func TestUSStatCARVMStreamsPastTableEnd(t *testing.T) {
	exp := assumptionsWith(t)
	basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", d1Options(t, ""))
	if err := os.WriteFile(basis, []byte(strings.Replace(readText(t, basis), "stream_horizon_years: 30", "stream_horizon_years: 50", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := carvmRun(t, basis, exp, d1MP(), 600)
	if err != nil {
		t.Fatalf("projected 50 years at a 50-year stream horizon: %v", err)
	}
	checked := 0
	for m := range r.Flows.Reserves {
		staying := inForceAtEnd(&r.Flows, m)
		if !(staying > 0) {
			continue
		}
		v := r.Flows.Reserves[m] / staying
		if math.IsNaN(v) || math.IsInf(v, 0) || v < r.Flows.CashValueEOM[m]*(1-1e-12) {
			t.Errorf("month %d: reserve per policy %v, cash value %v", m, v, r.Flows.CashValueEOM[m])
		}
		checked++
	}
	if checked < 12*30 {
		t.Errorf("only %d month-ends with policies in force", checked)
	}
	// Valued directly at policy year 40 (age 105): the grid runs to age 155.
	p := carvmPolicyOf(t, basis, &r)
	v, err := p.value(12*40, 100000, 0, 0.01)
	if err != nil {
		t.Fatalf("value at age 105, horizon 50: %v", err)
	}
	if !(v.reserve >= 100000) || math.IsInf(v.reserve, 0) { // no surrender charge after year 5: the cash value is the account
		t.Errorf("value at age 105: %v, below the cash value 100000", v.reserve)
	}
}

// The review's D_M65 cell (USL02_1 1a, H‑4): valued in the months before
// the anniversary where the last surrender charge steps down, the stream
// that surrenders at that anniversary takes the whole account value. The
// review's synthetic table is not in the repository, so the kernel is
// checked on D1 Part A's footing (no mortality, everything at the
// surrender rate) against a hand value: at policy month 58, 2 months
// before the 5th anniversary, with charges 7/6/5/4/3% and no free
// withdrawal on a full surrender, the reserve is the account value grown
// two months at the declared 5% and discounted 2/12 of a year at 4.25%.
func TestUSStatReviewD_M65AnniversaryGrid(t *testing.T) {
	band := &carvmBand{horizonYears: 30}
	p := &carvmPolicy{band: band, charges: []float64{0.07, 0.06, 0.05, 0.04, 0.03}, guaranteeMonths: 60, floor: 0.01,
		q: make([]float64, 200), iC: 0.0425, iA: 0.0425}
	av := 127110.0
	v, err := p.value(58, av, 0, 0.05)
	if err != nil {
		t.Fatal(err)
	}
	want := av * math.Pow(1.05, 2.0/12) * math.Pow(1.0425, -2.0/12)
	rel(t, "month 58 reserve", v.reserve, want, 1e-12)
	checkBinding(t, "month 58", v.binding, v.years, projection.CARVMSurrender, 5)
	if cv := av * 0.97; !(v.reserve > cv*1.025) {
		t.Errorf("month 58: reserve %v should exceed the cash value %v by the step (about 3%%)", v.reserve, cv)
	}
	// The first interval's survival is the policy year's rate at a constant
	// force: with q = 0.01 in year 5 and deaths paying the account value at
	// the surrender rate, the stream is unchanged (the death benefit equals
	// the surrender value at the anniversary, both discounted alike).
	for i := range p.q {
		p.q[i] = 0.01
	}
	v2, _ := p.value(58, av, 0, 0.05)
	rel(t, "month 58 with mortality", v2.reserve, want, 1e-12)
}

// A mid-year property (USL02_1 1a): no surrender charge and a level
// guaranteed rate equal to the surrender and Plan A rates, so every stream
// is worth the account value: the reserve is the account value at every
// month-end, between anniversaries as at them.
func TestUSStatCARVMMidYearEqualsAccountValue(t *testing.T) {
	exp := assumptionsWith(t,
		"stub:    {rate: 0.05}", "stub:    {rate: 0.0425}",
		"issue:   {rate: 0.05}", "issue:   {rate: 0.0425}",
		"renewal: {rate: 0.01}", "renewal: {rate: 0.0425}",
		"floor: 0.01", "floor: 0.0425",
		"[0.05, 0.04, 0.03, 0.02, 0.01]", "[]",
		"rate: 0.015}", "rate: 0.0}") // a purchase annuity above the valuation one: annuitization never binds
	basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.0425}", "issue_year", d1Options(t, ""))
	r := mustCarvmRun(t, basis, exp, d1MP(), 48)
	for m := range r.Flows.Reserves {
		staying := inForceAtEnd(&r.Flows, m)
		rel(t, "month-end "+strconv.Itoa(m), r.Flows.Reserves[m]/staying, r.Flows.AccountValue[m]/staying, 1e-11)
	}
}

// withdrawal_streams defaults to free_pct when the contract has a free
// withdrawal and to none when it has none; an explicit value wins
// (USL02_1 1e). death_benefit_rate: surrender_rate discounts deaths at the
// surrender rate (1f).
func TestUSStatCARVMOptionDefaults(t *testing.T) {
	exp := assumptionsWith(t, d2Edits...)
	reserveAt0 := func(options string, e *assumptions.Basis) float64 {
		basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", d1Options(t, options))
		r := mustCarvmRun(t, basis, e, d1MP(), 12)
		p := carvmPolicyOf(t, basis, &r)
		v, err := p.value(0, 100000, 0, 0.045)
		if err != nil {
			t.Fatal(err)
		}
		return v.reserve
	}
	rel(t, "D2 default streams (free withdrawal 10%)", reserveAt0("", exp), 97424.7723, 1e-6)
	rel(t, "D2 explicit none", reserveAt0("withdrawal_streams: none", exp), 96740.0988, 1e-6)
	if a, b := reserveAt0("", assumptionsWith(t)), reserveAt0("withdrawal_streams: none", assumptionsWith(t)); a != b {
		t.Errorf("D1 (no free withdrawal): default %v, none %v", a, b)
	}

	basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", d1Options(t, "death_benefit_rate: surrender_rate"))
	r := mustCarvmRun(t, basis, assumptionsWith(t), d1MP(), 12)
	p := carvmPolicyOf(t, basis, &r)
	if p.iA != p.iC || p.iC != 0.0425 {
		t.Errorf("death_benefit_rate: surrender_rate: death rate %v, surrender rate %v", p.iA, p.iC)
	}
	plain := carvmPolicyOf(t, carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", d1Options(t, "death_benefit_rate: plan_a")), &r)
	if plain.iA != 0.05 {
		t.Errorf("death_benefit_rate: plan_a: death rate %v", plain.iA)
	}
	bad := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "death_benefit_rate: plan_c")
	if _, err := loadUSStatBasis(bad); err == nil {
		t.Error("death_benefit_rate: plan_c: no error")
	}
}

func TestAG33ContractAnniversaryStub(t *testing.T) {
	p := &carvmPolicy{band: &carvmBand{horizonYears: 1}, charges: []float64{.1}, guaranteeMonths: 12, q: []float64{.12, 0}, iC: .04, iA: .05}
	got, err := p.value(6, 100, 0, .12)
	if err != nil {
		t.Fatal(err)
	}
	q := 1 - math.Sqrt(1-.12)
	want := 100 * math.Sqrt(1.12) * (q/math.Sqrt(1.05) + (1-q)/math.Sqrt(1.04))
	rel(t, "six-month stub with constant-force mortality", got.reserve, want, 1e-12)
	checkBinding(t, "anniversary rather than twelve months after valuation", got.binding, got.years, projection.CARVMSurrender, 1)
}

func TestAG33WithdrawalThenAnnuitization(t *testing.T) {
	g := grid{n: 3, p: []float64{1, 1, 1}, q: []float64{0, 0, 0}, cv: make([]float64, 3), db: make([]float64, 3), cvw: make([]float64, 3), dbw: make([]float64, 3), w: []float64{0, 10, 5}, ann: []float64{0, 100, 90}, annw: []float64{0, 100, 95}}
	got := g.kernel(0, 0, true)
	if got.reserve != 105 || got.binding != projection.CARVMWithdrawalAnnuitization || got.t != 2 {
		t.Fatalf("blended stream: %+v", got)
	}
	if got.binding.String() != "withdrawal_annuitization" {
		t.Fatal("missing detail label")
	}
}

func TestAG33UnknownPurchaseRatesFloor(t *testing.T) {
	p := &carvmPolicy{band: &carvmBand{}, purchase: &assumptions.AnnuityPurchaseBasis{CurrentRatesIfBetter: true}}
	got := p.expenseFloor(100, kernelResult{reserve: 80})
	if got.reserve != 93 || got.binding != projection.CARVMExpenseFloor {
		t.Fatalf("7 percent allowance: %+v", got)
	}
	p.band.expenseFloorSet = true
	if got := p.expenseFloor(100, kernelResult{reserve: 80}); got.reserve != 100 {
		t.Fatalf("explicit zero expense allowance: %+v", got)
	}
	p.band.expenseFloor = .05
	if got := p.expenseFloor(100, kernelResult{reserve: 80}); got.reserve != 95 {
		t.Fatalf("5 percent allowance: %+v", got)
	}
}

// A missing band option must use each contract's guarantee, including
// the two statutory rate families' different duration boundaries.
func TestCARVMGuaranteeDurationFromContract(t *testing.T) {
	exp := assumptionsWith(t)
	mp := d1MP()
	mp.IssueDate = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	table := filepath.Join(dir, "rates.csv")
	if err := os.WriteFile(table, []byte("issue_year,duration_band,rate\n2025,le10,0.05\n2025,10to20,0.04\n2025,gt20,0.03\n"), 0600); err != nil {
		t.Fatal(err)
	}
	reference := filepath.Join(dir, "reference.csv")
	if err := os.WriteFile(reference, []byte("year,moodys_12m,moodys_36m\n2025,0.06,0.06\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, family := range []struct{ name, rate, sources string }{
		{"formula", "{formula: annuity, series: moodys, plan: A}", "rate_tables:\n  moodys: " + reference + "\n"},
		{"table", "{table: durations}", "rate_tables:\n  durations: " + table + "\n"},
	} {
		for _, tc := range []struct {
			months int
			option string
			years  int
		}{{60, "", 5}, {61, "", 6}, {120, "", 10}, {121, "", 11}, {240, "", 20}, {241, "", 21}, {120, "guarantee_duration_years: 1", 1}, {120, "guarantee_duration_years: 0", 0}, {12, "guarantee_duration_years: 11", 11}} {
			t.Run(family.name+"/"+strconv.Itoa(tc.months)+"/"+tc.option, func(t *testing.T) {
				file := carvmBasisFile(t, family.rate, "{fixed: 0.05}", "issue_year", tc.option, family.sources)
				b, err := loadUSStatBasis(file)
				if err != nil {
					t.Fatal(err)
				}
				bands, _ := b.bands(projection.ProductFDA)
				resolved, err := exp.AccountValue.ContractTerms.Resolve(mp.Policy())
				if err != nil {
					t.Fatal(err)
				}
				terms := &assumptions.PolicyAccountValue{AccountValue: exp.AccountValue, Terms: *resolved, Crediting: assumptions.AVCrediting{GuaranteeMonths: tc.months}}
				p, err := newCARVMPolicy(&projection.Summary{ModelPoint: mp, Deferred: projection.DeferredValuation{Terms: terms}}, &bands[0])
				if err != nil {
					t.Fatal(err)
				}
				want, err := carvmRate(bands[0].carvm.surrender, 2025, tc.years, true)
				if err != nil {
					t.Fatal(err)
				}
				if p.iC != want {
					t.Fatalf("%d months, option %q: rate %v, want %v for %d years", tc.months, tc.option, p.iC, want, tc.years)
				}
				if family.name == "formula" && tc.months == 120 && tc.option == "" {
					short, _ := carvmRate(bands[0].carvm.surrender, 2025, 1, true)
					if p.iC >= short {
						t.Fatalf("10-year guarantee rate %v must be below short rate %v", p.iC, short)
					}
					p.purchase = nil
					p.q = make([]float64, 30)
					p.band.horizonYears = 10
					p.floor = .07
					longValue, err := p.value(0, 100, 0, .07)
					if err != nil {
						t.Fatal(err)
					}
					p.iC = short
					shortValue, err := p.value(0, 100, 0, .07)
					if err != nil {
						t.Fatal(err)
					}
					if longValue.reserve <= shortValue.reserve {
						t.Fatalf("derived guarantee did not correct reserve understatement: %v <= %v", longValue.reserve, shortValue.reserve)
					}
				}
			})
		}
	}
}
