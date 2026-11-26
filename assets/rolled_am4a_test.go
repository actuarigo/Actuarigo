package assets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// AM4a: the rolled snapshot writes the new records back.

// am4aMortgages are mortgage loans beside AM2d's: M5 balloons at month 30
// (extended in the base and rates-up scenarios, so in extension at year
// 3), M6 prepays after its lockout with a step-down penalty, M7 with yield
// maintenance. Made up.
const am4aMortgages = `asset_id,coupon_type,par,book_value,market_value,coupon_rate,index,spread,floor,payment_frequency,origination_date,maturity_date,amortization_months,io_months,rating,property_type,ltv,dscr,lockout_end_date,penalty_type
M5,fixed,800000,800000,790000,0.0400,,,,12,2021-07-31,2028-07-31,360,0,CM2,office,0.70,1.25,,
M6,fixed,1000000,990000,1000000,0.0650,,,,4,2022-03-31,2034-03-31,300,,CM1,industrial,0.55,1.90,2027-03-31,step_down
M7,fixed,700000,705000,720000,0.0550,,,,12,2025-01-31,2035-01-31,360,,CM2,multifamily,0.60,1.50,2026-12-31,yield_maintenance
`

const am4aPenalties = `asset_id,start_date,penalty
M6,2027-03-31,0.05
M6,2028-03-31,0.04
M6,2029-03-31,0.03
M6,2030-03-31,0.02
M6,2031-03-31,0.01
M6,2032-03-31,0
`

// am4aStructured are one tranche of each structure: a CMBS whose window
// ends at month 33 (extended in the base and rates-up scenarios), a
// floating CLO with a reinvestment period and an expected call, a card
// ABS bullet and an auto ABS whose window is in progress. Made up.
const am4aStructured = `asset_id,structure,coupon_type,par,book_value,market_value,coupon_rate,frequency,index,spread,window_start_date,window_end_date,legal_final_date,rating,reinvestment_end_date,expected_call_date,collateral
T1,cmbs,fixed,600000,595000,590000,0.0450,4,,,2027-04-30,2028-10-31,2035-10-31,AA,,,
T2,clo,float,500000,500000,498000,0.0560,4,3m,0.0150,,2033-01-31,2040-01-31,AAA,2028-01-31,2031-01-31,
T3,abs,fixed,300000,300000,301000,0.0380,12,,,,2030-06-30,2032-06-30,AAA,,,card
T4,abs,fixed,400000,398000,399000,0.0400,12,,,2025-06-30,2030-12-31,2033-12-31,AA,,,auto
`

// am4aRules are the prepayment and extension rules over AM2d's
// assumptions (trigger 0: a balloon extends when the curve plus the
// spread reaches the coupon).
const am4aRules = `prepayment:
  cpr:
    - {kind: mortgages, rating: CM1, value: [0, 0.02, 0.04]}
    - {kind: mortgages, value: 0.03}
extension:
  trigger: [{kind: mortgages, value: 0}, {sector: cmbs, value: 0}]
  share: [{kind: mortgages, value: 0.6}, {sector: cmbs, value: 1}]
  months: [{kind: mortgages, value: 24}, {sector: cmbs, value: 12}]
`

// am4aPool loads AM2d's scheduled portfolio (sinkers, a principal
// schedule, par calls with a step-down call schedule, level-payment
// mortgages) with the mortgages, penalties and tranches above, under
// defaults by haircut or by par decrement.
func am4aPool(t *testing.T, method string) (*Config, string, *scenarios.InterestRates) {
	t.Helper()
	td := filepath.Join("..", "testdata", "assets_scheduled")
	rates, err := scenarios.LoadInterestRates(filepath.Join(td, "interest_scenarios.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// AM2d's assumptions and loans, frozen in am2d/ (AM4d since added its
	// own loans and rules to the shared files).
	am2d := filepath.Join(td, "am2d")
	base, err := os.ReadFile(filepath.Join(am2d, "portfolio_assumptions.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	d := newPoolDir(t)
	body := strings.Replace(string(base), "method: haircut", "method: "+method, 1) + am4aRules
	assume := d.write("assumptions.yaml", body)
	ref := func(file, layout string) FileRef {
		return FileRef{File: filepath.Join(td, file), Layout: filepath.Join(td, "formats", layout)}
	}
	p := oldSpec(oldPortfolio{Name: "scheduled", Assumptions: assume, Holdings: []FileRef{
		ref("bonds.csv", "bonds.yaml"), ref("principal_schedule.csv", "principal_schedule.yaml"), ref("call_schedule.csv", "call_schedule.yaml"),
		{File: filepath.Join(am2d, "mortgages.csv"), Layout: filepath.Join(am2d, "formats", "mortgages.yaml")}, d.holdings("more_mortgages", RecordMortgageHoldings, am4aMortgages),
		d.holdings("penalties", RecordMortgagePenalties, am4aPenalties), d.holdings("tranches", RecordStructuredHoldings, am4aStructured)}})
	c, err := LoadPool(d.spec(p), LoadOptions{InterestRates: &rates})
	if err != nil {
		t.Fatal(err)
	}
	return c, assume, &rates
}

// The benchmark (the spec's round trip): AM2d's portfolio with one holding
// of each new kind and feature, rolled at year 3 and projected from the
// rolled files from year 3, gives every monthly series of the original
// run from month 37 on, to 1e-10 relative, in each scenario and under both
// default methods: a mortgage and a CMBS window in extension, a callable
// sinker (C2) and a loan prepaying with a step-down penalty among them.
func TestRolledScheduledRoundTrip(t *testing.T) {
	const m = 36
	for _, method := range []string{"haircut", "par_decrement"} {
		c0, assume, rates := am4aPool(t, method)
		for sc := 1; sc <= 3; sc++ {
			c, err := c0.ForScenario(sc)
			if err != nil {
				t.Fatal(err)
			}
			opts := Options{ValuationDate: poolVal, Months: 120, Strategy: NoTrades{}, MarketValues: true, SnapshotMonths: []int{m, 48, 55, 60, 84}}
			r, err := Project(c, opts)
			if err != nil {
				t.Fatal(err)
			}
			rows := map[string]HoldingRow{}
			for _, h := range r.Snapshots[0].Holdings {
				rows[h.ID] = h
			}
			tr := func(id string) HoldingTrace {
				if p := rows[id].Trace; p != nil {
					return *p
				}
				return HoldingTrace{}
			}
			if sc != 2 {
				// Rates up or level: M5's balloon and T1's window extended
				// before year 3.
				for _, id := range []string{"M5", "T1"} {
					if !tr(id).Extended {
						t.Fatalf("%s scenario %d: %s is not in extension at month %d", method, sc, id, m)
					}
				}
			}
			if h, ok := rows["C2"]; (sc != 2 || ok) && (!h.Callable || tr("C2").Shape != ShapeSchedule || h.rollOf() == nil || h.rollOf().rest == nil) {
				t.Fatalf("%s scenario %d: C2 is not a callable sinker at month %d: %+v", method, sc, m, h)
			}
			got := rollTrip(t, r, opts, m, "scheduled", assume, rates, sc, 1e-10)
			if r.PrepaymentPenalties == nil || got.PrepaymentPenalties == nil || r.ExtendedBalance == nil || got.ExtendedBalance == nil {
				t.Fatalf("%s scenario %d: penalties or extension series missing", method, sc)
			}
			if sc != 2 && got.OpeningExtendedBalance == 0 {
				t.Fatalf("%s scenario %d: the rolled holdings have nothing in extension", method, sc)
			}
		}
	}
}

// The rolled files at year 3: a sinker's schedule as amounts on its
// current par, C2's call schedule rows, the extended loan's maturity and
// extended flag, M6's penalty rows still in effect, the extended CMBS
// window (its start the first payment left), and none of AM2d's bullet bonds in a record file.
func TestRolledScheduledFiles(t *testing.T) {
	const m = 36
	c, _, _ := am4aPool(t, "haircut")
	r, err := Project(c, Options{ValuationDate: poolVal, Months: 120, Strategy: NoTrades{}, MarketValues: true, SnapshotMonths: []int{m}})
	if err != nil {
		t.Fatal(err)
	}
	files, err := RolledHoldings(r, m)
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]string{}
	for _, f := range files {
		body[f.Name] = string(f.Body)
	}
	rec := RolledRecordFiles(m)
	for _, f := range rec {
		if body[f.File] == "" || !strings.Contains(body[f.Layout], "record: "+f.Record) {
			t.Fatalf("no %s file", f.Record)
		}
	}
	hf, lf, _ := RolledHoldingsFiles(m)
	if !strings.Contains(body[lf], "call_date: {column: call_date}") || !strings.Contains(body[hf], "\nC1,") {
		t.Errorf("bonds file:\n%s", body[hf])
	}
	sched, calls, loans, pens, tranches := body[rec[0].File], body[rec[1].File], body[rec[2].File], body[rec[3].File], body[rec[4].File]
	for _, want := range []string{"\nS1,", "\nS3,2029-03-31,", "\nC2,2030-07-31,"} {
		if !strings.Contains(sched, want) {
			t.Errorf("principal schedule has no %q:\n%s", want, sched)
		}
	}
	if strings.Contains(sched, "\nB1,") || strings.Contains(calls, "\nC1,") || !strings.Contains(calls, "\nC2,2027-07-31,1.08\n") {
		t.Errorf("call schedule:\n%s", calls)
	}
	// M5 extended 24 months from 2028-07-31; M6 keeps the 2028 row (in
	// effect at 2029-01-31) and the later ones.
	if !strings.Contains(loans, "\nM5,fixed,") || !strings.Contains(loans, ",2030-07-31,") || !strings.HasSuffix(lineOf(loans, "M5"), ",1") {
		t.Errorf("mortgages:\n%s", loans)
	}
	if strings.Contains(pens, "2027-03-31") || !strings.Contains(pens, "M6,2028-03-31,0.04") || !strings.Contains(pens, "M6,2032-03-31,0") {
		t.Errorf("penalties:\n%s", pens)
	}
	if l := lineOf(tranches, "T1"); !strings.Contains(l, ",2029-04-30,2029-10-31,") || !strings.HasSuffix(l, ",1") {
		t.Errorf("tranches:\n%s", tranches)
	}
}

// lineOf is the line of a CSV body whose first cell is id.
func lineOf(body, id string) string {
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, id+",") {
			return l
		}
	}
	return ""
}

// An extension that ends off the payment grid cannot be written as a
// row: the rolled snapshot refuses it, naming the holding.
func TestRolledRefusesOffGridExtension(t *testing.T) {
	c, err := loadExt(t, extAssumptions+"extension: {trigger: 0, share: 0.5, months: 7, refinance_term_years: 10}\n", dropRates(1, 0.06),
		strings.Replace(ioLoan("M1"), ",12,", ",4,", 1), "")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Project(c, Options{ValuationDate: poolVal, Months: 72, Strategy: NoTrades{}, MarketValues: true, SnapshotMonths: []int{62}})
	if err != nil {
		t.Fatal(err)
	}
	if h := r.Snapshots[0].Holdings; len(h) != 1 || h[0].Trace == nil || !h[0].Trace.Extended {
		t.Fatalf("not in extension at month 62: %+v, extended balance %v", h, r.ExtendedBalance[59:63])
	}
	if _, err := RolledHoldings(r, 62); err == nil || !strings.Contains(err.Error(), "asset M1 is in balloon extension for 7 months, not a multiple of its 3 months between payments") {
		t.Fatalf("rolled: %v", err)
	}
}

// The snapshot's trace fields: record, shape, rating scale, final
// principal date (an extended loan's new one), the weighted average life
// (a bullet's term) and the flags.
func TestSnapshotTraceFields(t *testing.T) {
	c, _, _ := am4aPool(t, "haircut")
	if !c.HasScheduledHoldings() {
		t.Fatal("HasScheduledHoldings is false")
	}
	r, err := Project(c, Options{ValuationDate: poolVal, Months: 120, Strategy: NoTrades{}, MarketValues: true, SnapshotMonths: []int{0, 36}})
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]HoldingTrace{}
	callable := map[string]bool{}
	for _, h := range r.Snapshots[1].Holdings {
		rows[h.ID], callable[h.ID] = *h.Trace, h.Callable
	}
	for id, want := range map[string][3]string{"B1": {"bonds", ShapeBullet, RatingsLetters}, "S1": {"bonds", ShapeSchedule, RatingsLetters},
		"M5": {KindMortgages, ShapeLevelPayment, RatingsCM}, "T2": {KindStructured, ShapeWindow, RatingsLetters}} {
		h := rows[id]
		if [3]string{h.Record, h.Shape, h.RatingScale} != want {
			t.Errorf("%s: %s %s %s, want %v", id, h.Record, h.Shape, h.RatingScale, want)
		}
	}
	if b := rows["B1"]; !b.HasWAL || !near(b.WAL, float64(monthOf(poolVal, b.FinalPrincipal)-36)/12, 1e-12) || callable["B1"] || b.Extended {
		t.Errorf("B1: %+v", b)
	}
	if m5 := rows["M5"]; m5.FinalPrincipal.Format("2006-01-02") != "2030-07-31" || !m5.Extended || !(m5.WAL > 0 && m5.WAL < 1.5) {
		t.Errorf("M5: final %v, extended %v, wal %v", m5.FinalPrincipal, m5.Extended, m5.WAL)
	}
	if !callable["C1"] {
		t.Errorf("C1 not callable")
	}
	// T2's expected call is its final principal date.
	if t2 := rows["T2"]; t2.FinalPrincipal.Format("2006-01-02") != "2031-01-31" {
		t.Errorf("T2 final %v", t2.FinalPrincipal)
	}
}

// ValuationHoldings (AM5a): every holding at the valuation date with its
// trace, the same as a run's month-0 snapshot of a pool with a scheduled
// holding, and a pool of bullet bonds alone traced too (a run traces it
// only with a scheduled holding).
func TestValuationHoldings(t *testing.T) {
	c, err := loadAM4b(t, am4bAssumptions, flatSix(t, newPoolDir(t)), cmLoan("M", 100, "CM1", 60), "B,fixed,100,100,100,0.05,2,2031-06-30,A\n", "")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := ValuationHoldings(c)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Project(c, Options{ValuationDate: poolVal, Months: 12, Strategy: NoTrades{}, SnapshotMonths: []int{0}})
	if err != nil {
		t.Fatal(err)
	}
	want := r.Snapshots[0].Holdings
	if len(rows) != 2 || len(want) != 2 {
		t.Fatalf("%d rows, want 2 (%d)", len(rows), len(want))
	}
	for i := range rows {
		if rows[i].ID != want[i].ID || rows[i].Trace == nil || want[i].Trace == nil || traceOf(rows[i]) != traceOf(want[i]) {
			t.Errorf("row %d: %+v, want %+v", i, rows[i].Trace, want[i].Trace)
		}
	}
	bc, err := loadAM4b(t, am4bAssumptions, flatSix(t, newPoolDir(t)), "", "B,fixed,100,100,100,0.05,2,2031-06-30,A\n", "")
	if err != nil {
		t.Fatal(err)
	}
	if bc.HasScheduledHoldings() {
		t.Fatal("a bullet bond is a scheduled holding")
	}
	br, err := ValuationHoldings(bc)
	if err != nil {
		t.Fatal(err)
	}
	if len(br) != 1 || br[0].Trace == nil || br[0].Trace.Shape != ShapeBullet || !br[0].Trace.HasWAL || !(br[0].Trace.WAL > 0) {
		t.Errorf("bullet: %+v", br)
	}
}

// traceOf is a row's trace fields without the roll state.
func traceOf(h HoldingRow) HoldingTrace { tr := *h.Trace; tr.roll = nil; return tr }
