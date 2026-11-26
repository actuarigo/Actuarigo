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
)

// Appendix A's payout examples (the US statutory spec's
// appendix_a_worked_examples.md, A.P; the arithmetic is printed by
// us_stat/oracles/appendix_a_payout.py). The shared basis: the 2012 IAR
// generational from the shipped 2012 IAM Period and Scale G2 CSVs, issue
// 1 January 2026, 4.50%, 10,000 a year, compared at policy anniversaries.

const (
	iam2012 = "../tables/USA_Mortality/2012_iam_period_anb.csv"
	scaleG2 = "../tables/USA_Improvements/scale_g2_anb.csv"
)

// payoutBasisFile writes a valuation-basis file with one spia band and
// returns its path. rate is the band's valuation_rate, options its options
// (both YAML flow maps, "" for none).
func payoutBasisFile(t *testing.T, rate, options string, extra ...string) string {
	t.Helper()
	dir := t.TempDir()
	band := "{name: S, issued_from: 2000-01-01, issued_to: 2099-12-31, mortality: " + mustAbs(t, iam2012) + ", valuation_rate: " + rate
	if options != "" {
		band += ", options: " + options
	}
	body := "label: {valuation_basis: payout test, regulatory_regime: \"US statutory (NAIC), unvetted\"}\n" +
		strings.Join(extra, "") + "products:\n  spia:\n    bands:\n      - " + band + "}\n"
	p := filepath.Join(dir, "basis.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// iarOptions is the shared basis' generational 2012 IAR, with the
// fractional ages.
func iarOptions(t *testing.T, fractional string) string {
	return "{mortality_improvement: {scale: " + mustAbs(t, scaleG2) + ", base_year: 2012}, fractional_ages: " + fractional + "}"
}

// loadSpiaBand loads a basis and returns its spia band.
func loadSpiaBand(t *testing.T, path string) *usStatBand {
	t.Helper()
	b, err := loadUSStatBasis(path)
	if err != nil {
		t.Fatal(err)
	}
	bands, err := b.bands(projection.ProductSPIA)
	if err != nil {
		t.Fatal(err)
	}
	return &bands[0]
}

// sharedBand is the shared basis at rate (fixed).
func sharedBand(t *testing.T, rate, fractional string) *usStatBand {
	return loadSpiaBand(t, payoutBasisFile(t, "{fixed: "+rate+"}", iarOptions(t, fractional)))
}

// payoutMP is a new issue of 1 January 2026: one contract, life only,
// annual immediate payments of 10,000.
func payoutMP(sex assumptions.Sex, age int) projection.ModelPoint {
	return projection.ModelPoint{ID: "p", Sex: sex, IssueAge: age, IssueDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		PolicyCount: 1, PremiumMode: projection.Single, PayYears: 1, ModalPremium: 100000,
		Annuity: projection.AnnuityTerms{Form: projection.AnnuityLife, Payment: 10000, Frequency: projection.Annual}}
}

func value(t *testing.T, mp projection.ModelPoint, band *usStatBand) *payoutValues {
	t.Helper()
	pv, err := valuePayout(&mp, band)
	if err != nil {
		t.Fatal(err)
	}
	return pv
}

// rel checks got against want to a relative tolerance.
func rel(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if d := math.Abs(got-want) / math.Abs(want); !(d <= tol) {
		t.Errorf("%s: %.6f, want %.6f (relative difference %.1e, tolerance %.0e)", what, got, want, d, tol)
	} else {
		t.Logf("%s: %.6f (want %.6f, relative %.1e ≤ %.0e)", what, got, want, d, tol)
	}
}

// P1: certain only, annual (3.25%) and monthly (4.50%), immediate and due.
func TestUSStatP1CertainOnly(t *testing.T) {
	certain := func(k projection.PremiumMode, years int, payment float64, due bool) projection.ModelPoint {
		mp := payoutMP(assumptions.Male, 65)
		a := &mp.Annuity
		a.Form, a.CertainYears, a.Frequency, a.Payment = projection.AnnuityCertain, years, k, payment
		if due {
			a.Timing = projection.PaymentDue
		}
		return mp
	}
	// (a) certain only needs no fractional ages: no life-contingent payment.
	band := loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.0325}", ""))
	imm := value(t, certain(projection.Annual, 10, 10000, false), band)
	due := value(t, certain(projection.Annual, 10, 10000, true), band)
	rel(t, "(a) immediate at issue", imm.at(stPrimary, 0), 84223.950804, 1e-9)
	rel(t, "(a) due at issue", due.at(stPrimary, 0), 86961.229206, 1e-9)
	rel(t, "(a) after 1 payment (immediate)", imm.after(stPrimary, 12), 76961.229206, 1e-9)
	rel(t, "(a) after 1 payment (due)", due.after(stPrimary, 0), 76961.229206, 1e-9)
	rel(t, "(a) after 5 payments", imm.after(stPrimary, 60), 45471.991113, 1e-9)
	// (b) 120 monthly payments of 1,000 at 4.50%.
	band = loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.045}", ""))
	imm = value(t, certain(projection.Monthly, 10, 1000, false), band)
	due = value(t, certain(projection.Monthly, 10, 1000, true), band)
	rel(t, "(b) immediate at issue", imm.at(stPrimary, 0), 96895.452027, 1e-9)
	rel(t, "(b) due at issue", due.at(stPrimary, 0), 97251.524345, 1e-9)
	rel(t, "(b) immediate after 60 payments", imm.after(stPrimary, 60), 53757.605354, 1e-9)
	rel(t, "(b) due at month 60 before payment", due.at(stPrimary, 60), 53955.154307, 1e-9)
}

// P3: life only, annual, male 65; the roll-forward identity.
func TestUSStatP3LifeOnlyAnnual(t *testing.T) {
	band := sharedBand(t, "0.045", "udd")
	imm := value(t, payoutMP(assumptions.Male, 65), band)
	dueMP := payoutMP(assumptions.Male, 65)
	dueMP.Annuity.Timing = projection.PaymentDue
	due := value(t, dueMP, band)
	rel(t, "immediate at issue", imm.at(stPrimary, 0), 138884.365564, 1e-8)
	rel(t, "due at issue", due.at(stPrimary, 0), 148884.365564, 1e-8)
	for i, want := range []float64{136092.529004, 133192.405863, 130185.022598, 127072.488861, 123857.730832} {
		rel(t, "immediate at duration "+string(rune('1'+i)), imm.after(stPrimary, 12*(i+1)), want, 1e-8)
	}
	rel(t, "due at duration 5 (before the 6th payment)", due.at(stPrimary, 60), 133857.730832, 1e-8)
	// Roll-forward: V_t × 1.045 = p_t × (P + V_{t+1}), the q of the cohort.
	q := []float64{0.006560, 0.006814, 0.007126, 0.007508, 0.007971}
	for d := range 5 {
		lhs := imm.after(stPrimary, 12*d) * 1.045
		rhs := (1 - q[d]) * (10000 + imm.after(stPrimary, 12*(d+1)))
		if r := math.Abs(lhs-rhs) / lhs; r > 1e-10 {
			t.Errorf("roll-forward at %d: %.6f vs %.6f (relative %.1e)", d, lhs, rhs, r)
		}
	}
}

// P4: life only, monthly 1,000, UDD and constant force.
func TestUSStatP4LifeOnlyMonthly(t *testing.T) {
	monthly := func(due bool) projection.ModelPoint {
		mp := payoutMP(assumptions.Male, 65)
		mp.Annuity.Frequency, mp.Annuity.Payment = projection.Monthly, 1000
		if due {
			mp.Annuity.Timing = projection.PaymentDue
		}
		return mp
	}
	udd := sharedBand(t, "0.045", "udd")
	imm := value(t, monthly(false), udd)
	rel(t, "UDD immediate at issue", imm.at(stPrimary, 0), 172101.493394, 1e-8)
	rel(t, "UDD due at issue", value(t, monthly(true), udd).at(stPrimary, 0), 173101.493394, 1e-8)
	rel(t, "UDD after 60 payments", imm.after(stPrimary, 60), 154066.640360, 1e-8)
	cf := sharedBand(t, "0.045", "constant_force")
	rel(t, "constant force immediate at issue", value(t, monthly(false), cf).at(stPrimary, 0), 172069.767893, 1e-8)
	// fractional_ages is required for monthly life-contingent payments.
	none := loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.045}", "{mortality_improvement: {scale: "+mustAbs(t, scaleG2)+", base_year: 2012}}"))
	mp := monthly(false)
	if _, err := valuePayout(&mp, none); err == nil || !strings.Contains(err.Error(), "fractional_ages") {
		t.Errorf("monthly life payments with no fractional_ages: %v", err)
	}
}

// P5: 10 years certain and life (certain_temporary to the table's end).
func TestUSStatP5CertainAndLife(t *testing.T) {
	mp := payoutMP(assumptions.Male, 65)
	mp.Annuity.Form, mp.Annuity.CertainYears, mp.Annuity.TemporaryYears = projection.AnnuityCertainTemporary, 10, 100
	pv := value(t, mp, sharedBand(t, "0.045", "udd"))
	rel(t, "at issue", pv.at(stPrimary, 0), 141941.287732, 1e-8)
	rel(t, "duration 5 alive", pv.after(stPrimary, 60), 125055.813963, 1e-8)
	rel(t, "duration 5 annuitant dead", pv.after(stCertain, 60), 43899.767444, 1e-9)
	rel(t, "duration 12 alive", pv.after(stPrimary, 144), 98844.693172, 1e-8)
}

// P6: joint and survivor, male 65 and female 62.
func TestUSStatP6JointAndSurvivor(t *testing.T) {
	band := sharedBand(t, "0.045", "udd")
	joint := func(pct float64, reduce projection.ReduceOn) *payoutValues {
		mp := payoutMP(assumptions.Male, 65)
		a := &mp.Annuity
		a.Joint, a.JointSex, a.JointIssueAge, a.SurvivorPct, a.ReduceOn = true, assumptions.Female, 62, pct, reduce
		return value(t, mp, band)
	}
	full, half, contingent := joint(1, projection.ReduceOnAnyDeath), joint(0.5, projection.ReduceOnAnyDeath), joint(0.5, projection.ReduceOnPrimaryDeath)
	rel(t, "100% J&S at issue", full.at(stBoth, 0), 165198.762893, 1e-8)
	rel(t, "50% J&S at issue", half.at(stBoth, 0), 145758.394131, 1e-8)
	rel(t, "50% contingent at issue", contingent.at(stBoth, 0), 152041.564228, 1e-8)
	rel(t, "duration 5 both alive, 100%", full.after(stBoth, 60), 152359.215610, 1e-8)
	rel(t, "duration 5 both alive, 50%", half.after(stBoth, 60), 131548.643195, 1e-8)
	rel(t, "duration 5 female only, 50%", half.after(stSecondary, 60), 69619.777779, 1e-8)
	rel(t, "duration 5 female only, 100%", full.after(stSecondary, 60), 139239.555557, 1e-8)
	rel(t, "duration 5 male only, 50%", half.after(stPrimary, 60), 61928.865416, 1e-8)
}

// P7: cash refund, premium 150,000.
func TestUSStatP7CashRefund(t *testing.T) {
	band := sharedBand(t, "0.045", "udd")
	mp := payoutMP(assumptions.Male, 65)
	mp.ModalPremium, mp.Annuity.Refund = 150000, projection.RefundCash
	pv := value(t, mp, band)
	life := value(t, payoutMP(assumptions.Male, 65), band)
	rel(t, "refund PV at issue", pv.at(stPrimary, 0)-life.at(stPrimary, 0), 7853.896632, 1e-8)
	rel(t, "reserve at issue", pv.at(stPrimary, 0), 146738.262195, 1e-8)
	rel(t, "reserve at duration 5", pv.after(stPrimary, 60), 128792.206493, 1e-8)
}

// P8: installment refund, premium 145,000.
func TestUSStatP8InstallmentRefund(t *testing.T) {
	mp := payoutMP(assumptions.Male, 65)
	mp.ModalPremium, mp.Annuity.Refund = 145000, projection.RefundInstallment
	pv := value(t, mp, sharedBand(t, "0.045", "udd"))
	if pv.sch.RefundPayments != 15 || pv.sch.RefundRemainder != 5000 {
		t.Errorf("schedule: RefundPayments %d, RefundRemainder %v; want 15, 5000", pv.sch.RefundPayments, pv.sch.RefundRemainder)
	}
	rel(t, "reserve at issue", pv.at(stPrimary, 0), 144998.712917, 1e-8)
	rel(t, "duration 5 alive", pv.after(stPrimary, 60), 127829.105508, 1e-8)
	rel(t, "duration 5 refund group", pv.after(stRefund, 60), 75907.543361, 1e-9)
}

// P9: 2% compound COLA.
func TestUSStatP9COLA(t *testing.T) {
	mp := payoutMP(assumptions.Male, 65)
	mp.Annuity.COLARate = 0.02
	pv := value(t, mp, sharedBand(t, "0.045", "udd"))
	rel(t, "reserve at issue", pv.at(stPrimary, 0), 171879.197226, 1e-8)
	rel(t, "reserve at duration 5", pv.after(stPrimary, 60), 164336.526703, 1e-8)
}

// p10 is P10's DIA: male 55, 10,000 a year for life from 1 January 2036.
func p10(rop bool) projection.ModelPoint {
	mp := payoutMP(assumptions.Male, 55)
	mp.Annuity.FirstPaymentDate = time.Date(2036, 1, 1, 0, 0, 0, 0, time.UTC)
	if rop {
		mp.Annuity.DeferralDeathBenefit = projection.DeferralReturnOfPremium
	}
	return mp
}

// P10: DIA, with and without return of premium in the deferral.
func TestUSStatP10DIA(t *testing.T) {
	// A DIA fails AG IX's immediate annuity test (first payment after 13
	// months), so it takes deferred_valuation_rate (us_stat_ag9.go).
	band := loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.05}, deferred_valuation_rate: {fixed: 0.045}", iarOptions(t, "udd")))
	none, rop := value(t, p10(false), band), value(t, p10(true), band)
	if none.sch.FirstMonth != 120 {
		t.Fatalf("first payment month %d, want 120", none.sch.FirstMonth)
	}
	rel(t, "no ROP at issue", none.at(stPrimary, 0), 94165.836838, 1e-8)
	rel(t, "ROP at issue", rop.at(stPrimary, 0), 97052.081728, 1e-8)
	rel(t, "duration 5 no ROP", none.at(stPrimary, 60), 119186.230217, 1e-8)
	rel(t, "duration 5 ROP", rop.at(stPrimary, 60), 121134.703926, 1e-8)
	rel(t, "duration 10 before the first payment", none.at(stPrimary, 120), 151921.087521, 1e-8)
	rel(t, "duration 10 before the first payment (ROP expired)", rop.at(stPrimary, 120), 151921.087521, 1e-8)
}

// The rate forms: spia_080 on the 1b fixture, and vmv with P11's inputs.
func TestUSStatPayoutRates(t *testing.T) {
	series := mustAbs(t, "../testdata/us_stat/moodys_june30.csv")
	band := loadSpiaBand(t, payoutBasisFile(t, "{formula: spia_080, series: "+series+", column: moodys_12m}", iarOptions(t, "udd")))
	mp := payoutMP(assumptions.Male, 65)
	mp.IssueDate = time.Date(2019, 3, 1, 0, 0, 0, 0, time.UTC)
	if pv := value(t, mp, band); pv.rate != 0.04 {
		t.Errorf("spia_080, 2019 issue: %v, want 0.04", pv.rate)
	}
	// vmv: P11's published 2 March 2018 contract, life only, monthly
	// immediate, age 68: bucket D (P12 case a); the fixture's 2018Q1 bucket
	// D rate is P11's R + S − D − E rounded.
	if got := VMVRate(pctRaw(t, "2.62017"), pctRaw(t, "1.29698"), pctRaw(t, "0.29670"), pctRaw(t, "0.25")); got != 325 {
		t.Fatalf("P11 non-jumbo rate %v, want 3.25%%", got)
	}
	rates := mustAbs(t, "../testdata/us_stat/vmv_quarterly_p11.csv")
	band = loadSpiaBand(t, payoutBasisFile(t, "{formula: vmv, rates: "+rates+", jumbo_threshold: 250000000}", iarOptions(t, "udd")))
	mp = payoutMP(assumptions.Male, 68)
	mp.IssueDate = time.Date(2018, 3, 2, 0, 0, 0, 0, time.UTC)
	mp.Annuity.Frequency, mp.Annuity.Payment = projection.Monthly, 1000
	pv := value(t, mp, band)
	if rp, bucket := vmvBucket(&mp, &pv.sch); rp != 0 || bucket != 'D' {
		t.Errorf("bucket: RP %d, %c; want 0, D", rp, bucket)
	}
	if pv.rate != 0.0325 {
		t.Errorf("vmv, 2 March 2018 at 68: %v, want 0.0325", pv.rate)
	}
	mp.ModalPremium = 300000000
	if _, err := valuePayout(&mp, band); err == nil || !strings.Contains(err.Error(), "jumbo") {
		t.Errorf("a jumbo contract: %v", err)
	}
}

// ag9b_rate_year: P10's DIA on a {table} rate by calendar year.
func TestUSStatPayoutRateYear(t *testing.T) {
	table := "rate_tables:\n  by_year: " + mustAbs(t, "../testdata/us_stat/payout_rate_year.csv") + "\n"
	for _, c := range []struct {
		year string
		want float64
	}{{"", 0.045}, {"issue", 0.045}, {"premium_received", 0.045}, {"payments_start", 0.0375}} {
		opts := "{mortality_improvement: {scale: " + mustAbs(t, scaleG2) + ", base_year: 2012}, fractional_ages: udd"
		if c.year != "" {
			opts += ", ag9b_rate_year: " + c.year
		}
		// The DIA fails AG IX's test: its rate is deferred_valuation_rate.
		band := loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.05}, deferred_valuation_rate: {table: by_year}", opts+"}", table))
		pv := value(t, p10(false), band)
		if pv.rate != c.want {
			t.Errorf("ag9b_rate_year %q: rate %v, want %v", c.year, pv.rate, c.want)
		}
		if c.want == 0.045 {
			rel(t, "P10 under "+c.year, pv.at(stPrimary, 0), 94165.836838, 1e-8)
		}
	}
	p := payoutBasisFile(t, "{fixed: 0.045}", "{ag9b_rate_year: payment_start}")
	if _, err := loadUSStatBasis(p); err == nil || !strings.Contains(err.Error(), "ag9b_rate_year") {
		t.Errorf("unknown ag9b_rate_year: %v", err)
	}
}

// The band's payout keys: each error names its key.
func TestUSStatPayoutBasisErrors(t *testing.T) {
	series := mustAbs(t, "../testdata/us_stat/moodys_june30.csv")
	for _, c := range []struct{ rate, options, want string }{
		{"{fixed: 0.045}", "{fractional_ages: linear}", "fractional_ages"},
		{"{fixed: 0.045}", "{death_benefit_timing: mid_month}", "death_benefit_timing"},
		{"{fixed: 0.045}", "{method: crvm}", `unknown key "method"`},
		{"{fixed: 0.045}", "{mortality_improvement: {base_year: 2012}}", "mortality_improvement.scale"},
		{"{formula: spia_080, series: " + series + "}", "", "valuation_rate.column"},
		{"{formula: spia_080, series: " + series + ", column: nope}", "", "nope"},
		{"{formula: vmv, rates: " + series + "}", "", "jumbo_threshold"},
		{"{formula: crvm}", "", "formula"},
		{"{fixed: 0.045, formula: spia_080}", "", "one of fixed, table and formula"},
	} {
		if _, err := loadUSStatBasis(payoutBasisFile(t, c.rate, c.options)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s: %v, want %q", c.rate, c.options, err, c.want)
		}
	}
	// A life band takes no formula and no payout option.
	p := filepath.Join(t.TempDir(), "life.yaml")
	body := "label: {valuation_basis: x, regulatory_regime: y}\nproducts:\n  term:\n    bands:\n      - {name: A, issued_from: 2000-01-01, issued_to: 2099-12-31, mortality: " +
		mustAbs(t, "../tables/USA_Mortality/1980_cso_ultimate_alb.csv") + ", valuation_rate: {formula: spia_080}, nonforfeiture_rate: {fixed: 0.05}, options: {fractional_ages: udd}}\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := loadUSStatBasis(p)
	if err == nil || !strings.Contains(err.Error(), "for a spia band") || !strings.Contains(err.Error(), `unknown key "fractional_ages"`) {
		t.Errorf("a life band with payout keys: %v", err)
	}
}

// Through the engine: the router holds each state's value for the contracts
// the projection has in it at each month-end; a run cut short values its
// last month-end as a longer run does.
func TestUSStatPayoutThroughProjection(t *testing.T) {
	basis := payoutBasisFile(t, "{fixed: 0.045}", iarOptions(t, "udd"))
	cfg := filepath.Join(filepath.Dir(basis), "reserves.yaml")
	if err := os.WriteFile(cfg, []byte("method: us_stat\nvaluation_basis: basis.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rb, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := rb.CheckLine(projection.ProductSPIA, false); err != nil {
		t.Fatal(err)
	}
	rb = rb.ForProduct(projection.ProductSPIA)
	exp, err := assumptions.LoadBasis("../testdata/liability_assumptions_spia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	band := loadSpiaBand(t, basis)
	val := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) // the issue date: a new issue
	project := func(mp projection.ModelPoint, months int) projection.Result {
		t.Helper()
		e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductSPIA, HorizonMonths: months, ValuationDate: val})
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(rb)
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	for name, mp := range map[string]projection.ModelPoint{
		"life monthly": func() projection.ModelPoint {
			mp := payoutMP(assumptions.Male, 65)
			mp.Annuity.Frequency, mp.Annuity.Payment, mp.PolicyCount = projection.Monthly, 1000, 10
			return mp
		}(),
		"joint 50% with 10 certain": func() projection.ModelPoint {
			mp := payoutMP(assumptions.Male, 65)
			a := &mp.Annuity
			a.Form, a.CertainYears, a.TemporaryYears = projection.AnnuityCertainTemporary, 10, 100
			a.Joint, a.JointSex, a.JointIssueAge, a.SurvivorPct = true, assumptions.Female, 62, 0.5
			mp.PolicyCount = 10
			return mp
		}(),
		"installment refund": func() projection.ModelPoint {
			mp := payoutMP(assumptions.Male, 65)
			mp.ModalPremium, mp.Annuity.Refund, mp.PolicyCount = 145000, projection.RefundInstallment, 10
			return mp
		}(),
	} {
		long, short := project(mp, 240), project(mp, 150)
		pv := value(t, mp, band)
		s0 := stPrimary
		if mp.Annuity.Joint {
			s0 = stBoth
		}
		start := long.ModelPoint.DurationMonths
		rel(t, name+": opening reserve", long.Summary.OpeningReserve, 10*pv.at(s0, start), 1e-12)
		a := long.Flows.Annuity
		for _, m := range []int{0, 11, 59, 149} {
			e := start + m + 1
			want := a.BothAlive[m+1]*pv.at(stBoth, e) + a.PrimaryOnly[m+1]*pv.at(stPrimary, e) + a.SecondaryOnly[m+1]*pv.at(stSecondary, e) +
				long.Flows.CertainInForce[m+1]*pv.at(stCertain, e) + a.RefundInForce[m+1]*pv.at(stRefund, e)
			rel(t, name+": month-end reserve", long.Flows.Reserves[m], want, 1e-12)
		}
		rel(t, name+": last month-end of a shorter run", short.Flows.Reserves[149], long.Flows.Reserves[149], 1e-12)
	}
}

// premium_received reads the issue date, and the run log says so once per
// line (Basis.Notes).
func TestUSStatPayoutPremiumReceivedNote(t *testing.T) {
	basis := payoutBasisFile(t, "{fixed: 0.045}", "{ag9b_rate_year: premium_received}")
	cfg := filepath.Join(filepath.Dir(basis), "reserves.yaml")
	if err := os.WriteFile(cfg, []byte("method: us_stat\nvaluation_basis: basis.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rb, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if n := rb.Notes(projection.ProductSPIA); len(n) != 1 || !strings.Contains(n[0], "premium_received") || !strings.Contains(n[0], "issue date stands for it") {
		t.Errorf("notes %q", n)
	}
	if n := rb.Notes(projection.ProductTerm); len(n) != 0 {
		t.Errorf("notes for another product %q", n)
	}
}
