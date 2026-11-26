package projection

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

const selectTestHeader = "# actuarigo table: 1\n# past last column: continue_by_attained_age\nissue_age,policy_year,rate\n"

func addSelectTestRates(w *strings.Builder, age int, rates ...string) {
	for i, rate := range rates {
		w.WriteString(strconv.Itoa(age) + "," + strconv.Itoa(i+1) + "," + rate + "\n")
	}
}

// flatTable builds a select & ultimate table with the same q everywhere.
func flatTable(t testing.TB, q float64) *assumptions.SelectUltimateTable {
	t.Helper()
	var sb strings.Builder
	sb.WriteString(selectTestHeader)
	for a := 0; a <= 120; a++ {
		qs := strconv.FormatFloat(q, 'g', -1, 64)
		addSelectTestRates(&sb, a, qs, qs, qs)
	}
	tbl, err := assumptions.ReadSelectUltimateCSV("flat", strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

func basisWith(tbl *assumptions.SelectUltimateTable) *assumptions.Basis {
	return &assumptions.Basis{
		MortalityTable:  assumptions.Flat(tbl),
		MortalityScalar: assumptions.Flat(1.0),
		Improvement:     assumptions.Flat(assumptions.MortalityImprovement{Type: assumptions.Generational, BaseYear: 2000}),
	}
}

func TestExpensesOnlyAnnuity(t *testing.T) {
	// No deaths: PV expenses = (E/12) * sum v^((t+0.5)/12).
	b := basisWith(flatTable(t, 0))
	b.DiscountRate, b.ExpensePerPolicyPA = 0.05, assumptions.Flat(10.0)
	r, err := Project(ModelPoint{ID: "a", IssueAge: 50, Face: 1000, PolicyCount: 1}, b, Config{Product: ProductWholeLife, HorizonMonths: 600})
	if err != nil {
		t.Fatal(err)
	}
	v := math.Pow(1.05, -1.0/12)
	want := 10.0 / 12 * math.Sqrt(v) * (1 - math.Pow(v, 600)) / (1 - v)
	if !near(r.PV.Expenses, want, 1e-9) || r.PV.DeathBenefits != 0 {
		t.Fatalf("PV = %+v, want expenses %v", r.PV, want)
	}
}

func TestFaceGrowsMonthly(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	r, _ := Project(ModelPoint{ID: "a", IssueAge: 50, Face: 1000, FaceGrowth: 0.02, PolicyCount: 1}, b, Config{Product: ProductWholeLife, HorizonMonths: 25})
	if !near(r.Flows.Face[12], 1020, 1e-9) || !near(r.Flows.Face[24], 1040.4, 1e-9) {
		t.Fatalf("face at 12, 24 = %v, %v", r.Flows.Face[12], r.Flows.Face[24])
	}
	if !near(r.Flows.Face[6], 1000*math.Pow(1.02, 0.5), 1e-9) {
		t.Fatalf("face at 6 = %v", r.Flows.Face[6])
	}
}

func TestAnnualSurvivalMatchesTable(t *testing.T) {
	b := basisWith(flatTable(t, 0.03))
	r, _ := Project(ModelPoint{ID: "a", IssueAge: 50, Face: 1000, PolicyCount: 1}, b, Config{Product: ProductWholeLife, HorizonMonths: 13})
	if !near(r.Flows.InForce[12], 0.97, 1e-12) {
		t.Fatalf("in force after 1 year = %v, want 0.97", r.Flows.InForce[12])
	}
}

func TestUDDMonthlyMortality(t *testing.T) {
	b := basisWith(flatTable(t, 0.03))
	b.MortalityMonthly = assumptions.UDD
	r, err := Project(ModelPoint{ID: "a", IssueAge: 50, Face: 1000, PolicyCount: 1}, b, Config{Product: ProductWholeLife, HorizonMonths: 13})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Flows
	if c.QxMonthly[0] != 0.0025 || !near(c.QxMonthly[11], 0.0025/(1-11*0.0025), 1e-15) {
		t.Fatalf("qx_monthly %v, %v, want 0.0025 and %v", c.QxMonthly[0], c.QxMonthly[11], 0.0025/(1-11*0.0025))
	}
	for m := 0; m < 12; m++ { // a twelfth of the year's deaths every month
		if !near(c.Deaths[m], 0.0025, 1e-15) {
			t.Fatalf("deaths in month %d %v, want 0.0025", m, c.Deaths[m])
		}
	}
	if !near(c.InForce[12], 0.97, 1e-12) {
		t.Fatalf("in force after 1 year %v, want 0.97", c.InForce[12])
	}
	// q = 1 leaves no survivors at the year-end.
	b = basisWith(flatTable(t, 1))
	b.MortalityMonthly = assumptions.UDD
	if r, err = Project(ModelPoint{ID: "a", IssueAge: 50, Face: 1000, PolicyCount: 1}, b, Config{Product: ProductWholeLife, HorizonMonths: 13}); err != nil {
		t.Fatal(err)
	}
	if r.Flows.InForce[11] <= 0 || r.Flows.InForce[12] != 0 {
		t.Fatalf("q = 1: in force %v at month 11, %v at the year-end, want > 0 and 0", r.Flows.InForce[11], r.Flows.InForce[12])
	}
}

func TestSOATableLookup(t *testing.T) {
	tbl, err := assumptions.LoadSelectUltimateCSV("../testdata/tables/2015_preneed_basic_male_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		issue, py int
		want      float64
	}{
		{50, 1, 0.0819},   // select, duration 1
		{50, 10, 0.02249}, // select, duration 10
		{50, 11, 0.02413}, // ultimate, attained 60 (issue-age-50 row)
		{50, 12, 0.02461}, // ultimate, attained 61 (issue-age-51 row)
		{50, 50, 0.32449}, // ultimate, attained 99 (issue-age-89 row)
		{100, 11, 0.5},    // ultimate, attained 110+
		{100, 30, 0.5},    // beyond table: last rate
		{0, 1, 0.16895},   // first cell
	}
	for _, c := range cases {
		if got := tbl.Qx(c.issue, c.py); got != c.want {
			t.Errorf("Qx(%d, %d) = %v, want %v", c.issue, c.py, got, c.want)
		}
	}
}

func TestDurationFromIssueAndValuationDates(t *testing.T) {
	d := func(s string) time.Time { x, _ := yamlx.ParseDate(s); return x }
	cases := []struct {
		issue, val string
		want       int
	}{
		{"2026-01-01", "2026-01-31", 1},  // projection starts 2026-02-01: one month complete
		{"2026-01-31", "2026-01-31", 0},  // issued on the valuation date
		{"2025-01-01", "2026-01-31", 13}, // policy year 2, month 2
		{"2025-12-15", "2026-01-31", 1},  // part months are not counted
	}
	for _, c := range cases {
		if got := CompletedMonths(d(c.issue), d(c.val).AddDate(0, 0, 1)); got != c.want {
			t.Errorf("issue %s, val %s: duration %d, want %d", c.issue, c.val, got, c.want)
		}
	}
}

func TestIssueDateDrivesSelectDuration(t *testing.T) {
	tbl, err := assumptions.LoadSelectUltimateCSV("../testdata/tables/2015_preneed_basic_male_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	val, _ := yamlx.ParseDate("2026-01-31")
	issue, _ := yamlx.ParseDate("2026-01-01")
	r, err := Project(ModelPoint{ID: "a", IssueAge: 50, IssueDate: issue, Face: 1000, PolicyCount: 1},
		basisWith(tbl), Config{Product: ProductWholeLife, HorizonMonths: 13, ValuationDate: val})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Flows
	// Months 0-10 (Feb-Dec 2026) are policy year 1; month 11 (Jan 2027) is year 2.
	if c.PolicyYear[10] != 1 || c.PolicyYear[11] != 2 || c.QxAnnual[10] != 0.0819 || c.QxAnnual[11] != 0.02797 {
		t.Fatalf("policy years %v, qx %v", c.PolicyYear, c.QxAnnual)
	}
	if got := c.PeriodStart[11].Format(yamlx.DateLayout); got != "2027-01-01" {
		t.Fatalf("month 11 starts %s, want 2027-01-01", got)
	}
	if _, err := Project(ModelPoint{ID: "late", IssueAge: 50, IssueDate: val.AddDate(0, 0, 1), PolicyCount: 1},
		basisWith(tbl), Config{Product: ProductWholeLife, HorizonMonths: 1, ValuationDate: val}); err == nil {
		t.Fatal("issue after valuation date should be an error")
	}
}

func TestGenerationalImprovementChangesAtCalendarYear(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	b.Improvement = assumptions.Flat(assumptions.MortalityImprovement{Rate: 0.02, Type: assumptions.Generational, BaseYear: 2000})
	val, _ := yamlx.ParseDate("2026-01-31")
	r, err := Project(ModelPoint{ID: "a", IssueAge: 50, DurationMonths: 0, Face: 1000, PolicyCount: 1},
		b, Config{Product: ProductWholeLife, HorizonMonths: 13, ValuationDate: val})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Flows
	// Months 0-10 are Feb-Dec 2026 (26 years of improvement), month 11 is Jan 2027 (27).
	if !near(c.ImproveFactor[10], math.Pow(0.98, 26), 1e-15) || !near(c.ImproveFactor[11], math.Pow(0.98, 27), 1e-15) {
		t.Fatalf("factors %v, %v", c.ImproveFactor[10], c.ImproveFactor[11])
	}
	if !near(c.QxAnnual[11], 0.01*math.Pow(0.98, 27), 1e-15) || c.QxTable[11] != 0.01 {
		t.Fatalf("qx %v, table %v", c.QxAnnual[11], c.QxTable[11])
	}
	if _, err := Project(ModelPoint{ID: "a", IssueAge: 50, PolicyCount: 1}, b, Config{Product: ProductWholeLife, HorizonMonths: 1}); err == nil {
		t.Fatal("improvement without a valuation date should be an error")
	}
}

func TestDefaultsReproducePreviousRun(t *testing.T) {
	// With scalar 1.00 and 0% improvement, results must equal the run before
	// these assumptions were added (A1_M50_G2: PV outgo 683.0874), but for
	// the face in force on the valuation date (SPEC_39): 684.0185.
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	issue, _ := yamlx.ParseDate("2026-01-01")
	r, err := Project(ModelPoint{ID: "a", IssueAge: 50, IssueDate: issue, Face: 1000, FaceGrowth: 0.02, PolicyCount: 1}, b, s.Config(Line{Product: ProductPreneed}))
	if err != nil {
		t.Fatal(err)
	}
	if got := math.Round(r.PV.Total()*1e4) / 1e4; got != 684.0185 {
		t.Fatalf("PV outgo %v, want 684.0185", got)
	}
}

// Every product sets a valid timing, and a timing off the three discount
// columns is refused.
func TestTimingValidate(t *testing.T) {
	mixed := Timing{Maintenance: 0.5, DeathBenefits: 0.5, Surrenders: 1, AnnuityPayments: 1}
	for _, tm := range []Timing{mixed, uniformTiming(0.3)} {
		if err := tm.Validate(); err != nil {
			t.Fatalf("%+v: %v", tm, err)
		}
	}
	bad := mixed
	bad.Commissions = 0.25
	if err := bad.Validate(); err == nil {
		t.Fatal("commissions at 0.25 accepted")
	}
	bad = uniformTiming(1.5)
	if err := bad.Validate(); err == nil {
		t.Fatal("τ 1.5 accepted")
	}
}

// cash_flow_timing sets when every cash flow is paid: at τ = 0 premiums are
// discounted from the start of the month and surrenders take the cash value
// at the start of the month.
func TestCashFlowTiming(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	b.DiscountRate = 0.05
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.1})
	mp := ModelPoint{ID: "a", IssueAge: 50, PolicyCount: 1, Face: 1000, PremiumMode: Annual, PayYears: 3, ModalPremium: 100}
	for _, tau := range []float64{0, 0.5, 1} {
		e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 24, CashFlowTiming: &tau})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.SetCashValueBasis(CashValueBasis{Paid: PctOfFace{ByPolicyYear: []float64{0.1, 0.2}, Interpolate: true}}); err != nil {
			t.Fatal(err)
		}
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		f := r.Flows
		want := 0.0
		for m := 0; m < 24; m++ {
			want += f.Premiums[m] * math.Pow(1.05, -(float64(m)+tau)/12)
			if d := math.Pow(1.05, -(float64(m)+tau)/12); !near(f.Discount[m], d, 1e-12) || !near(f.DiscountBOM[m], math.Pow(1.05, -float64(m)/12), 1e-12) ||
				!near(f.DiscountEOM[m], math.Pow(1.05, -float64(m+1)/12), 1e-12) {
				t.Fatalf("τ %v month %d: discount %v (start %v, end %v), want %v", tau, m, f.Discount[m], f.DiscountBOM[m], f.DiscountEOM[m], d)
			}
			start := 1000 * (0.1 * float64(m) / 12) // the cash value at the start of month m (policy year 1)
			if m >= 12 {
				start = 1000 * (0.1 + 0.1*float64(m-12)/12)
			}
			if paid := (1-tau)*start + tau*f.CashValue[m]; !near(f.Surrenders[m], f.Lapses[m]*paid, 1e-9) {
				t.Fatalf("τ %v month %d: surrenders %v, want %v", tau, m, f.Surrenders[m], f.Lapses[m]*paid)
			}
		}
		if !near(r.PV.Premiums, want, 1e-9) {
			t.Fatalf("τ %v: PV premiums %v, want %v", tau, r.PV.Premiums, want)
		}
	}
	bad := 1.5
	if _, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 24, CashFlowTiming: &bad}); err == nil {
		t.Fatal("τ 1.5 accepted")
	}
}

// The deprecated account_value.timing is accepted, with a warning, when it
// equals cash_flow_timing, and an error when it does not.
func TestDeprecatedAccountValueTiming(t *testing.T) {
	b := fdaTestBasis(t, 0.01, 0.05, 0.03, nil, assumptions.AVMinimumCashValue{})
	half, other := 0.5, 0.3
	b.AccountValue.Timing = &half
	e, err := NewEngine(b, Config{Product: ProductFDA, HorizonMonths: 12})
	if err != nil || len(e.Warnings()) != 1 || !strings.Contains(e.Warnings()[0], "account_value.timing is deprecated") {
		t.Fatalf("equal timing: %v, warnings %q", err, e.Warnings())
	}
	b.AccountValue.Timing = &other
	if _, err := NewEngine(b, Config{Product: ProductFDA, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "differs from cash_flow_timing") {
		t.Fatalf("different timing: %v", err)
	}
}
