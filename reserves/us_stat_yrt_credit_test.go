package reserves

import (
	"fmt"
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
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
