package reserves

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// The change-in-fund basis (UC2f). Expected values are typed here from the
// formulas, never read from the code under test.

// cifRate is an annuity-formula rate on a reference series whose 12- and
// 36-month averages are the same: m12 in basis points by year.
func cifRate(plan AnnuityPlan, m12 map[int]BP) usStatRate {
	av := map[int]RateAverages{}
	for y, r := range m12 {
		av[y] = RateAverages{M12: r, M36: r}
	}
	return usStatRate{kind: rateAnnuity, plan: plan, tie: TieHalfDown, averages: av, seriesName: "test"}
}

// cifPolicy is a contract with no charges, no fee, no mortality and no
// purchase basis, 5% declared for a year, issued in 2015, valued on its
// surrender stream at the next anniversary only (a one-year horizon), on
// the change-in-fund basis with shares (nil: none).
func cifPolicy(t *testing.T, shares []projection.DepositShare, m12 map[int]BP) *carvmPolicy {
	t.Helper()
	band := &carvmBand{horizonYears: 1, surrender: cifRate(PlanC, m12), planA: cifRate(PlanA, m12), rateBand: carvmRateBand{changeInFund: true}}
	mp := &projection.ModelPoint{AccountValue: projection.AccountValueTerms{FundByDepositYear: deposits(shares)}}
	p := &carvmPolicy{band: band, table: &usStatBand{name: "CIF"}, mp: mp, guaranteeMonths: 12, floor: 0.05,
		q: make([]float64, 200), issueYear: 2015, futureGuarantee: true, annRate: map[int]float64{}, annRatio: map[int]float64{}}
	var err error
	if p.rates, err = newCARVMRates(p); err != nil {
		t.Fatal(err)
	}
	if p.iC, p.iA, err = p.rates.benefitRates(p); err != nil {
		t.Fatal(err)
	}
	return p
}

// roundQuarter is a rate in decimals to the nearest 0.25%, ties down.
func roundQuarter(x float64) float64 {
	q := x / 0.0025
	f := math.Floor(q)
	if q-f > 0.5+1e-12 {
		f++
	}
	return f * 0.0025
}

// Half the fund from 2015, half from 2020, one surrender stream a year away:
// each half discounted one year at its own year's rate, Plan C, guarantee
// one year: I = 3% + (W + 0.05)(R − 3%) with W = 0.50 (A-820 section 4b,
// the change-in-fund add-on for Plan C 0.05).
func TestCARVMChangeInFundTwoHalves(t *testing.T) {
	m12 := map[int]BP{2015: 600, 2020: 450}
	i15 := roundQuarter(0.03 + 0.55*(0.06-0.03))  // 4.65% → 4.75%
	i20 := roundQuarter(0.03 + 0.55*(0.045-0.03)) // 3.825% → 3.75%
	if math.Abs(i15-0.0475) > 1e-12 || math.Abs(i20-0.0375) > 1e-12 {
		t.Fatalf("typed rates %v %v", i15, i20)
	}
	av := 100000.0
	want := 0.5*av*1.05/(1+i15) + 0.5*av*1.05/(1+i20)

	shares := []projection.DepositShare{{Year: 2015, Share: 0.5}, {Year: 2020, Share: 0.5}}
	v, err := cifPolicy(t, shares, m12).value(0, av, 0, 0.05)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "two halves", v.reserve, want, 1e-12)
	checkBinding(t, "two halves", v.binding, v.years, projection.CARVMSurrender, 1)

	// Shares that do not sum to 1 (2 and 2) are scaled to the halves.
	f, err := projection.ReadFundByDepositYear(strings.NewReader("id,deposit_year,fund_share\nX,2015,2\nX,2020,2\n"), "fund.csv")
	if err != nil {
		t.Fatal(err)
	}
	scaled, wasScaled := f.Of("X").SharesOf(), f.Of("X").Scaled
	if !wasScaled {
		t.Error("shares 2 and 2 not scaled")
	}
	v2, err := cifPolicy(t, scaled, m12).value(0, av, 0, 0.05)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "shares scaled to 1", v2.reserve, want, 1e-12)

	// All of the fund from 2020: one year at 2020's rate.
	v3, err := cifPolicy(t, []projection.DepositShare{{Year: 2020, Share: 1}}, m12).value(0, av, 0, 0.05)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "all from 2020", v3.reserve, av*1.05/(1+i20), 1e-12)

	// No shares: the whole fund from the issue year, on the change-in-fund
	// weights.
	v4, err := cifPolicy(t, nil, m12).value(0, av, 0, 0.05)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "no shares: the issue year's", v4.reserve, av*1.05/(1+i15), 1e-12)

	// A deposit year the series has no averages for says so.
	if _, err := newCARVMRates(cifPolicy(t, nil, m12).withShares([]projection.DepositShare{{Year: 2015, Share: 0.5}, {Year: 2030, Share: 0.5}})); err == nil || !strings.Contains(err.Error(), "deposit year 2030") {
		t.Errorf("deposit year without averages: %v", err)
	}
}

// withShares is p with its record's shares replaced.
func (p *carvmPolicy) withShares(s []projection.DepositShare) *carvmPolicy {
	q := *p
	mp := *p.mp
	mp.AccountValue.FundByDepositYear = deposits(s)
	q.mp = &mp
	return &q
}

// A fund entirely from the issue year on the change-in-fund basis equals the
// issue-year basis exactly on the same rates (fixed rates: the basis changes
// only the annuity formula's weights); so does a record with no shares, and
// a two-year fund on rates the same for every year. Through a projection on
// D1 Part B (mortality, deaths, annuitization), every month-end.
func TestCARVMChangeInFundEqualsIssueYear(t *testing.T) {
	issue := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", d1Options(t, ""))
	cif := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "change_in_fund", d1Options(t, ""))
	exp := assumptionsWith(t)
	base := mustCarvmRun(t, issue, exp, d1MP(), 72)
	for name, shares := range map[string][]projection.DepositShare{
		"no shares":       nil,
		"all issue year":  {{Year: 2026, Share: 1}},
		"two years, flat": {{Year: 2026, Share: 0.5}, {Year: 2027, Share: 0.5}},
	} {
		mp := d1MP()
		mp.AccountValue.FundByDepositYear = deposits(shares)
		r := mustCarvmRun(t, cif, exp, mp, 72)
		if r.Summary.OpeningReserve != base.Summary.OpeningReserve {
			t.Errorf("%s: opening reserve %.10f, want %.10f", name, r.Summary.OpeningReserve, base.Summary.OpeningReserve)
		}
		for m := range base.Flows.Reserves {
			if r.Flows.Reserves[m] != base.Flows.Reserves[m] {
				t.Errorf("%s: month %d reserve %.10f, want %.10f", name, m, r.Flows.Reserves[m], base.Flows.Reserves[m])
				break
			}
		}
	}
}

// On the annuity formula, a fund all from the issue year differs from the
// issue-year basis by the change-in-fund weight alone: Plan A at a short
// guarantee, W 0.80 + 0.15.
func TestCARVMChangeInFundFormulaWeights(t *testing.T) {
	m12 := map[int]BP{2015: 600}
	p := cifPolicy(t, nil, m12)
	if want := roundQuarter(0.03 + 0.95*(0.06-0.03)); math.Abs(p.iA-want) > 1e-12 {
		t.Errorf("Plan A death rate on the change-in-fund basis: %v, want %v", p.iA, want)
	}
	iy, _ := carvmRate(p.band.planA, 2015, 0, true)
	if want := roundQuarter(0.03 + 0.80*(0.06-0.03)); math.Abs(iy-want) > 1e-12 {
		t.Errorf("Plan A issue-year rate: %v, want %v", iy, want)
	}
}

func TestCARVMChangeInFundIndexedTwoDepositYears(t *testing.T) {
	p := cifPolicy(t, []projection.DepositShare{{Year: 2015, Share: .5}, {Year: 2020, Share: .5}}, map[int]BP{2015: 600, 2020: 450})
	p.table.ag35 = &ag35Pricing{riskFree: .08}
	v, err := p.indexedValue(0, 100, 0, 90, capStrategy(), projection.IndexTerms{Months: 12}, 0, nil, p.table.ag35)
	if err != nil {
		t.Fatal(err)
	}
	// The year-2015 and year-2020 rates on this basis are 4.75% and 3.75%.
	// Each part's own discount cancels its accumulation of the option.
	want := (50/1.0475 + 4/1.08) + (50/1.0375 + 4/1.08)
	rel(t, "indexed surrender on two deposit years", v.reserve, want, 1e-12)
	checkBinding(t, "indexed deposit years", v.binding, v.years, projection.CARVMSurrender, 1)
}

// cifTableBasis is D1 Part B's band on the change-in-fund basis with rate
// tables: surrender 4.25% and Plan A 5% for 2026, 3.75% and 4.5% for 2027,
// at every guarantee duration.
func cifTableBasis(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, r26, r27 float64) string {
		var b strings.Builder
		b.WriteString("issue_year,duration_band,rate\n")
		for _, d := range []string{"le10", "10to20", "gt20"} {
			fmt.Fprintf(&b, "2026,%s,%v\n2027,%s,%v\n", d, r26, d, r27)
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	tables := "rate_tables:\n  surrender: " + write("surrender.csv", 0.0425, 0.0375) + "\n  plan_a: " + write("plan_a.csv", 0.05, 0.045) + "\n"
	return carvmBasisFile(t, "{table: surrender}", "{table: plan_a}", "change_in_fund", d1Options(t, ""), tables)
}

// The two-cohort record check/independent_carvm.py recomputes (gate 1):
// D1's contract at duration 1 on 125,000, 84% of it from the 2026 deposit
// and 16% from the 2027 deposit, each on its year's table rates; each part
// valued along each stream and added, then the greatest.
func TestCARVMChangeInFundTwoCohortRecord(t *testing.T) {
	basis := cifTableBasis(t)
	r := mustCarvmRun(t, basis, assumptionsWith(t), d1MP(), 24)
	p := carvmPolicyOf(t, basis, &r).withShares([]projection.DepositShare{{Year: 2026, Share: 0.84}, {Year: 2027, Share: 0.16}})
	var err error
	if p.rates, err = newCARVMRates(p); err != nil {
		t.Fatal(err)
	}
	if p.iC, p.iA, err = p.rates.benefitRates(p); err != nil {
		t.Fatal(err)
	}
	v, err := p.value(12, 125000, 0, 0.05)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "two-cohort record", v.reserve, twoCohortReserve, 1e-9)
	checkBinding(t, "two-cohort record", v.binding, v.years, projection.CARVMSurrender, 5)
	// Between the parts valued on their own: above the 2027 rates' value,
	// below the 2026 rates'.
	lo, hi := p.withShares([]projection.DepositShare{{Year: 2026, Share: 1}}), p.withShares([]projection.DepositShare{{Year: 2027, Share: 1}})
	for _, q := range []*carvmPolicy{lo, hi} {
		if q.rates, err = newCARVMRates(q); err != nil {
			t.Fatal(err)
		}
		q.iC, q.iA, _ = q.rates.benefitRates(q)
		q.annRate, q.annRatio = map[int]float64{}, map[int]float64{}
	}
	a, _ := lo.value(12, 125000, 0, 0.05)
	b, _ := hi.value(12, 125000, 0, 0.05)
	rel(t, "all from 2026: the issue-year two-deposit case", a.reserve, twoDepositReserve, 1e-9)
	if !(a.reserve < v.reserve && v.reserve < b.reserve) {
		t.Errorf("two cohorts %v not between all 2026 %v and all 2027 %v", v.reserve, a.reserve, b.reserve)
	}
}

// twoCohortReserve is the two-cohort record's reserve per policy, recomputed
// in check/independent_carvm.py's gate 1.
const twoCohortReserve = 128925.4882161146

// deposits is a record's fund by deposit year of shares (nil for none).
func deposits(s []projection.DepositShare) *projection.DepositYears {
	if s == nil {
		return nil
	}
	return &projection.DepositYears{Shares: s}
}

// On the change-in-fund basis every part reads the surrender rate the
// surrender value hook names (a market value adjustment's plan type, UC2e):
// here Plan B on the annuity formula, each part at its own year's rate.
func TestCARVMChangeInFundReadsTheSurrenderHooksRate(t *testing.T) {
	m12 := map[int]BP{2015: 600, 2020: 450}
	p := cifPolicy(t, nil, m12)
	p.surrender = planBSurrender{rate: cifRate(PlanB, m12)}
	p = p.withShares([]projection.DepositShare{{Year: 2015, Share: 0.5}, {Year: 2020, Share: 0.5}})
	r, err := newCARVMRates(p)
	if err != nil {
		t.Fatal(err)
	}
	parts := r.(*changeInFundRates).parts
	// Plan B, guarantee 5 years or less: W 0.60 + 0.25 (change in fund).
	for i, want := range []float64{roundQuarter(0.03 + 0.85*(0.06-0.03)), roundQuarter(0.03 + 0.85*(0.045-0.03))} {
		if math.Abs(parts[i].p.iC-want) > 1e-12 {
			t.Errorf("part %d surrender rate %v, want Plan B's %v", i, parts[i].p.iC, want)
		}
	}
}
