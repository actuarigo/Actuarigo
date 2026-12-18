package reserves

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// VF1i: a CARVM reserve is never below the cash value payable at its
// valuation point, that point's own market value adjustment included. The
// expected values are typed here from the contract's formula, never read
// from the code under test.

// floorAssumptions is D1's contract with a 10% free share (on a full
// surrender too), an optional GLWB rider, and an adjustment over the
// five-year guarantee period against market_rate, bounded by bounds (""
// for none).
func floorAssumptions(t *testing.T, opts assumptions.LoadOptions, market, bounds string, glwb bool) *assumptions.Basis {
	t.Helper()
	mva := "    market_value_adjustment: {period_months: 60, market_rate: " + market + bounds + "}\n"
	if glwb {
		mva += "    glwb: {ratchet: none, withdrawal_pct_by_age: [{age: 0, value: 0.04}], utilization_by_age: [{age: 0, value: 0}]}\n"
	}
	return assumptionsOn(t, opts, "free_withdrawal: 0.00", "free_withdrawal: 0.10", "  contract:\n", "  contract:\n"+mva)
}

// floorMP is D1's record three years after issue: 100,000 of fund, two
// years left in its 5% guarantee, policy year 4's 2% surrender charge.
func floorMP() projection.ModelPoint {
	mp := d1MP()
	mp.IssueDate = time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)
	return mp
}

// floorRun projects mp on the basis' us_stat reserves valued at
// 2026-01-01 (36 policy months after floorMP's issue), τ = 0.
func floorRun(t *testing.T, basis string, exp *assumptions.Basis, mp projection.ModelPoint, months int) projection.Result {
	t.Helper()
	rb, err := NewStatutory(basis, false)
	if err != nil {
		t.Fatal(err)
	}
	tau := 0.0
	e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductFDA, HorizonMonths: months,
		ValuationDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), CashFlowTiming: &tau})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(rb.ForProduct(projection.ProductFDA))
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// floorCash is the contract's cash value per policy on fund av with n years
// left in the adjustment period, market rate j, the 5% guarantee and the
// charge c: av × (1 + 0.9 × ((1.05 / (1 + j))^n − 1 − c)).
func floorCash(av, n, j, c float64) float64 {
	return av * (1 + 0.9*(math.Pow(1.05/(1+j), n)-1-c))
}

// 1. The audit's record: a 100,000 MYGA, two years left at 5%, market rate
// 0%, 2% surrender charge, 10% free share. On none (the blank), with and
// without a GLWB, the opening reserve is the cash value payable today,
// 100,000 × (1 + 0.9 × (1.05² − 1 − 0.02)) = 107,425, and the cash value
// binds at the valuation point.
func TestCARVMCashFloorNone(t *testing.T) {
	basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "")
	want := 100000 * (1 + 0.9*(1.05*1.05-1-0.02))
	for _, glwb := range []bool{false, true} {
		r := floorRun(t, basis, floorAssumptions(t, assumptions.LoadOptions{}, "{rate: 0.0}", "", glwb), floorMP(), 12)
		name := "none"
		if glwb {
			name += ", with a GLWB"
		}
		rel(t, name+": opening reserve", r.Summary.OpeningReserve, want, 1e-12)
		// Every month-end of the year to the next anniversary: the cash
		// value payable then (the fund at 5%, n years left, the 2% charge).
		for m := 1; m < 12; m++ {
			av := 100000 * math.Pow(1.05, float64(m)/12)
			got := r.Flows.Reserves[m-1] / inForceAtEnd(&r.Flows, m-1)
			rel(t, name+": month-end reserve", got, floorCash(av, float64(24-m)/12, 0, 0.02), 1e-12)
			checkBinding(t, name, projection.CARVMBinding(r.Flows.CARVM.Stream[m-1]), r.Flows.CARVM.Duration[m-1], projection.CARVMCashValue, float64(36+m)/12)
		}
	}
}

// floorRates is an interest scenario whose 5-year rate is 3% at the
// valuation date and 0% from the first month-end on.
func floorRates(t *testing.T) scenarios.InterestRates {
	t.Helper()
	dir := t.TempDir()
	csv := "scenario,time,5y\n1,0,0.03\n1,1,0.0\n"
	layout := "name: floor test\nfile: {path: rates.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 5y, column: 5y}\n"
	for name, body := range map[string]string{"rates.csv": csv, "rates.yaml": layout} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rates, err := scenarios.LoadInterestRates(filepath.Join(dir, "rates.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return rates
}

// 2. held: at the opening the held share is the adjustment payable today,
// so the floor does not move the reserve; at a month-end after the market
// rate falls from 3% to 0%, the reserve is that month's cash value payable.
func TestCARVMCashFloorHeld(t *testing.T) {
	held := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "market_value_adjustment_in_streams: held")
	rates := floorRates(t)
	exp := floorAssumptions(t, assumptions.LoadOptions{InterestRates: &rates}, "{tenor: 5y}", "", false)
	r := floorRun(t, held, exp, floorMP(), 12)
	p := carvmPolicyOf(t, held, &r)
	p.observeProjection(&usStatPolicyBasis{}, &r.Flows)
	rel(t, "held share", p.surrender.(*mvaSurrender).share, 0.9*(math.Pow(1.05/1.03, 2)-1), 1e-12)
	// The opening reserve is the held streams' (the floor equal or below).
	v, err := p.value(36, 100000, 0, 0.05)
	if err != nil {
		t.Fatal(err)
	}
	if r.Summary.OpeningReserve != v.reserve {
		t.Errorf("held opening reserve %v, the streams' %v", r.Summary.OpeningReserve, v.reserve)
	}
	if cash := floorCash(100000, 2, 0.03, 0.02); v.reserve < cash*(1-1e-12) {
		t.Errorf("held opening reserve %v below the cash value payable %v", v.reserve, cash)
	}
	// The first month-end: the market rate is 0%, the cash value payable
	// is above the held streams.
	av := 100000 * math.Pow(1.05, 1.0/12)
	got := r.Flows.Reserves[0] / inForceAtEnd(&r.Flows, 0)
	rel(t, "held month-end reserve", got, floorCash(av, 23.0/12, 0, 0.02), 1e-12)
	checkBinding(t, "held month-end", projection.CARVMBinding(r.Flows.CARVM.Stream[0]), r.Flows.CARVM.Duration[0], projection.CARVMCashValue, 37.0/12)
}

// streamsOnly checks that every reserve of r, the opening one and each
// month-end's, is the CARVM streams' value: the floor binds nowhere.
func streamsOnly(t *testing.T, name, basis string, r *projection.Result) {
	t.Helper()
	p := carvmPolicyOf(t, basis, r)
	p.observeProjection(&usStatPolicyBasis{}, &r.Flows)
	declared := r.Flows.DeferredDeclaredRates()
	v, err := p.value(36, r.Flows.AccountValueBOM[0]/r.Flows.InForce[0], 0, declared[0])
	if err != nil {
		t.Fatal(err)
	}
	if r.Summary.OpeningReserve != r.Flows.InForce[0]*v.reserve {
		t.Errorf("%s: opening reserve %v, the streams' %v", name, r.Summary.OpeningReserve, r.Flows.InForce[0]*v.reserve)
	}
	for m := range r.Flows.Reserves {
		staying := inForceAtEnd(&r.Flows, m)
		v, err := p.value(37+m, r.Flows.AccountValue[m]/staying, 0, declared[m+1])
		if err != nil {
			t.Fatal(err)
		}
		if r.Flows.Reserves[m] != staying*v.reserve {
			t.Errorf("%s: month-end %d reserve %v, the streams' %v", name, m+1, r.Flows.Reserves[m], staying*v.reserve)
		}
	}
}

// 3–5. A negative adjustment today on none, a contract with no adjustment,
// and bound: the floor binds nowhere (each reserve is the streams' value).
func TestCARVMCashFloorDoesNotBind(t *testing.T) {
	none := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "")
	bound := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "market_value_adjustment_in_streams: bound")
	plain := assumptionsWith(t, "free_withdrawal: 0.00", "free_withdrawal: 0.10")
	for _, c := range []struct {
		name, basis string
		exp         *assumptions.Basis
	}{
		{"none, market rate 10%", none, floorAssumptions(t, assumptions.LoadOptions{}, "{rate: 0.10}", "", false)},
		{"no adjustment", none, plain},
		{"bound at a 20% cap", bound, floorAssumptions(t, assumptions.LoadOptions{}, "{rate: 0.0}", ", cap: 0.20", false)},
	} {
		r := floorRun(t, c.basis, c.exp, floorMP(), 24)
		streamsOnly(t, c.name, c.basis, &r)
		if c.name == "none, market rate 10%" && !strings.Contains(r.Summary.ReserveMethod, "taken as zero") {
			t.Errorf("%s: label %q", c.name, r.Summary.ReserveMethod)
		}
	}
}
