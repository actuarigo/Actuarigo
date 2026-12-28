package reserves

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// OT2a §2 (D5; SSAP 61R paragraph 37): a YRT-ceded legacy whole life
// policy's credit at the valuation date is the one year term reserve on
// the ceded net amount at risk on the legacy band's own table and rate:
// under the mean reserve with immediate claims at i/δ, half the year's
// cost of insurance on the ceded amount, by hand; and it is the VM-20
// NPR's calculation (8.B) on the same inputs, an All Other band of the
// same table and rate. A coinsured or unceded policy takes no YRT credit,
// and the legacy line writes no NPR columns.
func TestLegacyYRTReserveCredit(t *testing.T) {
	const i = 0.04
	tbl := cso17Rates(t)
	mp := projection.ModelPoint{ID: "wl", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 35, IssueDate: date(t, "2010-06-01"),
		Face: 500_000, PolicyCount: 10, PremiumMode: projection.Annual, PayYears: 30, ModalPremium: 6000}
	yrt := "format_version: 2\ntreaties:\n  - name: yrt\n    form: yrt\n    excess_of_retention: 200000\n    nar_basis: death_benefit\n    rates: {table: " + mustAbs(t, "../testdata/yrt_rates_made_up.csv") + ", scalar: 1.0}\n"
	opts := "timing: mean, immediate_claims: i_over_delta"
	r := statEngine(t, projection.ProductWholeLife, fmt.Sprint(i), methodCRVM, opts, yrt, mp)
	start := r.Summary.ModelPoint.DurationMonths
	if start <= 12 || start%12 == 0 {
		t.Fatalf("the test wants a valuation date inside a policy year after the first: start %d", start)
	}
	if r.Flows.NPR != nil {
		t.Errorf("a legacy line writes NPR columns")
	}
	c := &r.Flows.Ceded[0]
	if nar := c.NAR[0] / r.Flows.InForce[0]; math.Abs(nar-300_000) > 1e-6 {
		t.Fatalf("ceded NAR %v per policy: the test should cede 300,000", nar)
	}
	f := i / math.Log(1+i) / (1 + i)
	y := (start-1)/12 + 1
	want := r.Flows.InForce[0] * 300_000 * 0.5 * tbl.Qx(35, y) * f
	check(t, "legacy YRT opening credit", c.OpeningYRTCredit, want, 1e-9*want)

	// The VM-20 NPR's credit on the same inputs (All Other: CRVM, mean,
	// i/δ prescribed).
	v := statEngine(t, projection.ProductWholeLife, fmt.Sprint(i), methodVM20NPR, "", yrt, mp)
	if v.Flows.NPR == nil {
		t.Fatal("no VM-20 NPR columns")
	}
	check(t, "VM-20 YRT opening credit", v.Flows.NPR.OpeningCredit, c.OpeningYRTCredit, 1e-12*want)

	// Summed into the line's aggregate and its treaty's.
	a := projection.NewAggregate(len(r.Flows.InForce))
	a.AddPolicy(&r.Flows, r.Summary)
	if a.OpeningYRTCredit != c.OpeningYRTCredit || len(a.ByTreaty) != 1 || a.ByTreaty[0].OpeningYRTCredit != c.OpeningYRTCredit {
		t.Errorf("aggregate YRT credit %v (treaties %+v), the policy's %v", a.OpeningYRTCredit, a.ByTreaty, c.OpeningYRTCredit)
	}

	coins := "format_version: 2\ntreaties:\n  - name: coins\n    form: coinsurance\n    quota_share: 0.40\n    allowance_pct_of_premium_by_policy_year: [0.10]\n"
	if rc := statEngine(t, projection.ProductWholeLife, fmt.Sprint(i), methodCRVM, opts, coins, mp); rc.Flows.Ceded[0].OpeningYRTCredit != 0 {
		t.Errorf("coinsurance: YRT credit %v", rc.Flows.Ceded[0].OpeningYRTCredit)
	}
	if rn := statEngine(t, projection.ProductWholeLife, fmt.Sprint(i), methodCRVM, opts, "", mp); rn.Flows.NPR != nil || len(rn.Flows.Ceded) != 0 {
		t.Errorf("no treaty: NPR %v, ceded %d", rn.Flows.NPR, len(rn.Flows.Ceded))
	}
}

// VM-20 3.C.4 and 8.B.1: a ULSG policy ceded on YRT takes its credit on the
// NPR's immediate-claims basis. At an anniversary the credit per unit of
// ceded net amount at risk is the year's death probability discounted a
// year, times i / ln(1 + i), as the ULSG NPR values its deaths.
func TestULSGYRTCreditImmediateClaims(t *testing.T) {
	const i, q = 0.035, 0.002
	mp := projection.ModelPoint{ID: "ulsg", IssueAge: 45, Face: 1, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: 2}
	term := ulsgYRTTerm(&mp, []float64{q, q}, i)
	want := q / (1 + i) * i / math.Log(1+i)
	for _, m := range []int{0, 12} {
		if got := term(m); math.Abs(got-want) > 1e-15 {
			t.Errorf("credit per unit at policy month %d = %.12g, want %.12g (curtate %.12g)", m, got, want, q/(1+i))
		}
	}
	if got := term(24); got != 0 {
		t.Errorf("credit past the last year = %g, want 0", got)
	}
}

// A dated YRT treaty's credit waits for the first close at which the treaty
// is in force, though the credit is measured on the next month's ceded net
// amount at risk (valued 2021-01-31, so month 0 is February). From then on,
// and for a treaty in force at the close, it is the undated treaty's. The
// legacy formula reserve and the VM-20 NPR read the one rule. Coinsurance
// effective after the close, the comparison, has no opening credit either
// and starts at the same month-end.
func TestYRTCreditWaitsForInception(t *testing.T) {
	mp := projection.ModelPoint{ID: "wl", Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, IssueAge: 35, IssueDate: date(t, "2010-06-01"),
		Face: 500_000, PolicyCount: 10, PremiumMode: projection.Annual, PayYears: 30, ModalPremium: 6000}
	yrt := "format_version: 2\ntreaties:\n  - name: yrt\n    form: yrt\n    quota_share: 0.5\n    nar_basis: death_benefit\n    rates: {table: " + mustAbs(t, "../testdata/yrt_rates_made_up.csv") + ", scalar: 1.0}\n"
	coins := "format_version: 2\ntreaties:\n  - name: coins\n    form: coinsurance\n    quota_share: 0.5\n    allowance_pct_of_premium_by_policy_year: [0.10]\n"
	legacy := func(r projection.Result) (float64, []float64) {
		return r.Flows.Ceded[0].OpeningYRTCredit, r.Flows.Ceded[0].YRTReserveCreditEOM
	}
	npr := func(r projection.Result) (float64, []float64) {
		return r.Flows.NPR.OpeningCredit, r.Flows.NPR.ReinsuranceCredit
	}
	ceded := func(r projection.Result) (float64, []float64) {
		return r.Flows.Ceded[0].ReserveBOM[0], r.Flows.Ceded[0].ReserveEOM
	}
	for _, m := range []struct {
		name, method, treaty string
		credit               func(projection.Result) (float64, []float64)
	}{{"legacy", methodCRVM, yrt, legacy}, {"VM-20 NPR", methodVM20NPR, yrt, npr}, {"coinsurance", methodCRVM, coins, ceded}} {
		undated, monthly := m.credit(statEngine(t, projection.ProductWholeLife, "0.04", m.method, "", m.treaty, mp))
		if undated <= 0 || monthly[0] <= 0 {
			t.Fatalf("%s: the undated treaty takes no credit: %v, %v", m.name, undated, monthly[0])
		}
		for _, tc := range []struct {
			effective string
			first     int // the first month-end with a credit, -1 the valuation date
		}{
			{"valuation_date", -1}, {"2021-01-31", -1}, // in force at the close
			{"2021-02-01", 0}, {"2021-02-15", 0}, {"2021-02-28", 0}, // the month after it
			{"2021-03-15", 1}, {"2022-02-15", 12},
		} {
			if m.name == "coinsurance" && tc.first < 0 {
				continue // its settlement at the date takes the opening credit's place
			}
			opening, got := m.credit(statEngine(t, projection.ProductWholeLife, "0.04", m.method, "", m.treaty+"    effective: "+tc.effective+"\n", mp))
			want := 0.0
			if tc.first < 0 {
				want = undated
			}
			if opening != want {
				t.Errorf("%s effective %s: credit at the valuation date %v, want %v", m.name, tc.effective, opening, want)
			}
			for k := range got {
				want := 0.0
				if k >= tc.first {
					want = monthly[k]
				}
				if got[k] != want {
					t.Errorf("%s effective %s: credit at the end of month %d %v, want %v", m.name, tc.effective, k, got[k], want)
					break
				}
			}
		}
	}

	// In force before the close, read as a valuation reads it (AtClose).
	path := filepath.Join(t.TempDir(), "treaty.yaml")
	if err := os.WriteFile(path, []byte(yrt+"    effective: 2020-06-15\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ts, err := reinsurance.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	ts.AtClose = true
	want, monthly := legacy(statEngine(t, projection.ProductWholeLife, "0.04", methodCRVM, "", yrt, mp))
	opening, got := legacy(statEngineTreaties(t, projection.ProductWholeLife, "0.04", methodCRVM, "", ts, 25, date(t, "2021-01-31"), mp))
	if opening != want || !slices.Equal(got, monthly) {
		t.Errorf("effective before the close: opening credit %v, want %v, or a month-end differs", opening, want)
	}
}
