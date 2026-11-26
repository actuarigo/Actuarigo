package projection

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Each dividends switch at its non-default values. The defaults are what
// the identity tests (dividends_test.go) and check/independent_par.py run.

// cell returns the fixture cell with this id.
func cell(t *testing.T, id string) ModelPoint {
	t.Helper()
	for _, mp := range parCells(t) {
		if mp.ID == id {
			return mp
		}
	}
	t.Fatalf("no cell %s", id)
	return ModelPoint{}
}

// anniversaries lists the months that end a policy year.
func anniversaries(r Result) []int {
	var out []int
	for m := range r.Flows.InForce {
		if (r.ModelPoint.DurationMonths+m+1)%12 == 0 {
			out = append(out, m)
		}
	}
	return out
}

// scaleD is the scale dividend per policy, for a policy with no PUAs.
func scaleD(t *testing.T, b *assumptions.Basis, mp ModelPoint, y int) float64 {
	t.Helper()
	d, err := b.Dividends.Scale.Values()[0].Per1000(mp.IssueAge, y)
	if err != nil {
		t.Fatal(err)
	}
	return d * mp.Face / 1000
}

// premium_credit_on_exit: refund pays an exit's credit at once;
// next_anniversary pays the same amounts at the next
// anniversary; forfeit pays none of it.
func TestParCreditOnExit(t *testing.T) {
	mp := cell(t, "PAR_PREM_BIG_M60_M") // monthly premiums, a 4,000 credit at the start
	run := func(rule string) Result {
		b := parBasis(t)
		b.Dividends.CreditOnExit = rule
		return project(t, parEngine(t, b), mp)
	}
	refund, next, forfeit := run("refund"), run("next_anniversary"), run("forfeit")
	// Month 1: the credit left after its premium goes with every death and
	// lapse.
	c := refund.Flows
	want := (c.Deaths[0] + c.Lapses[0]) * (mp.Participating.PremiumCredit - mp.ModalPremium)
	if !relNear(c.Par.DividendsCash[0], want, 1e-12) {
		t.Errorf("refund month 1: cash %v, want %v", c.Par.DividendsCash[0], want)
	}
	anniv := map[int]bool{}
	for _, m := range anniversaries(refund) {
		anniv[m] = true
	}
	// Every exit's credit is paid by the next anniversary under
	// next_anniversary: so by the last one in the horizon, as much as under
	// refund up to then.
	ann := anniversaries(refund)
	last := ann[len(ann)-1]
	var sumRefund, sumNext, sumForfeit float64
	for m := range c.InForce {
		if m <= last {
			sumRefund += refund.Flows.Par.DividendsCash[m]
		}
		sumNext += next.Flows.Par.DividendsCash[m]
		sumForfeit += forfeit.Flows.Par.DividendsCash[m]
		if !anniv[m] && (next.Flows.Par.DividendsCash[m] != 0 || forfeit.Flows.Par.DividendsCash[m] != 0) {
			t.Fatalf("month %d: cash outside an anniversary (next %v, forfeit %v)", m+1, next.Flows.Par.DividendsCash[m], forfeit.Flows.Par.DividendsCash[m])
		}
	}
	if !relNear(sumNext, sumRefund, 1e-10) || !(sumForfeit < sumRefund) {
		t.Errorf("total cash: refund %v, next_anniversary %v, forfeit %v", sumRefund, sumNext, sumForfeit)
	}
	if forfeit.PV.CashDividends >= next.PV.CashDividends || next.PV.CashDividends >= refund.PV.CashDividends {
		t.Errorf("PV cash: refund %v, next %v, forfeit %v", refund.PV.CashDividends, next.PV.CashDividends, forfeit.PV.CashDividends)
	}
}

// premium_reduction_without_premiums, on a 10-pay policy past its premiums:
// hold pays each dividend in cash over the next year, cash pays it at the
// anniversary, pua buys PUAs with it.
func TestParReductionWithoutPremiums(t *testing.T) {
	mp := cell(t, "PAR_PREM_BIG_M60_M")
	mp.Participating.PremiumCredit = 0
	run := func(rule string) Result {
		b := parBasis(t)
		b.Dividends.ReductionWithoutPremiums = rule
		return project(t, parEngine(t, b), mp)
	}
	hold, cash, pua := run("hold"), run("cash"), run("pua")
	ann := anniversaries(hold)
	paidUp := 0
	for i, m := range ann[:len(ann)-1] {
		if mp.PayYears*12 > hold.ModelPoint.DurationMonths+m+12 {
			continue // premiums in the year starting
		}
		paidUp++
		// hold: the dividend, held, is paid in cash by the next anniversary.
		paid := 0.0
		for k := m + 1; k <= ann[i+1]; k++ {
			paid += hold.Flows.Par.DividendsCash[k]
		}
		if !relNear(paid, hold.Flows.Par.Dividends[m], 1e-10) {
			t.Errorf("hold month %d: dividend %v, paid over the year %v", m+1, hold.Flows.Par.Dividends[m], paid)
		}
		if i > 0 && mp.PayYears*12 <= hold.ModelPoint.DurationMonths+ann[i-1]+12 {
			if !relNear(cash.Flows.Par.DividendsCash[m], cash.Flows.Par.Dividends[m], 1e-12) {
				t.Errorf("cash month %d: paid %v, dividend %v", m+1, cash.Flows.Par.DividendsCash[m], cash.Flows.Par.Dividends[m])
			}
		}
		survivors := pua.Flows.InForce[m] - pua.Flows.Deaths[m] // none at the end of the mortality table
		if pua.Flows.Par.DividendsToPUA[m] != pua.Flows.Par.Dividends[m] || pua.Flows.Par.PUAPurchased[m] <= 0 && survivors > 0 {
			t.Errorf("pua month %d: to PUA %v, dividend %v", m+1, pua.Flows.Par.DividendsToPUA[m], pua.Flows.Par.Dividends[m])
		}
		if hold.Flows.Par.PremiumReductions[m+1] != 0 {
			t.Fatalf("month %d: premium reductions with no premiums", m+2)
		}
	}
	if paidUp < 3 {
		t.Fatalf("only %d anniversaries without premiums", paidUp)
	}
}

// anniversary_exits_get_dividend: the policies lapsing in the anniversary
// month get the year's dividend, in cash.
func TestParAnniversaryExits(t *testing.T) {
	mp := withOption(cell(t, "PAR_CASH_M40_A"), DividendCash)
	for _, on := range []bool{false, true} {
		b := parBasis(t)
		b.Dividends.AnniversaryExits = on
		r := project(t, parEngine(t, b), mp)
		c := r.Flows
		for _, m := range anniversaries(r) {
			y := c.PolicyYear[m]
			if y < int(b.Dividends.FirstDividendYear.Values()[0]) {
				continue
			}
			paid := c.InForce[m] - c.Deaths[m] - c.Lapses[m]
			if on {
				paid += c.Lapses[m]
			}
			if want := paid * scaleD(t, b, mp, y); !relNear(c.Par.Dividends[m], want, 1e-12) || !relNear(c.Par.DividendsCash[m], want, 1e-12) {
				t.Errorf("exits %v month %d: dividend %v, cash %v, want %v", on, m+1, c.Par.Dividends[m], c.Par.DividendsCash[m], want)
			}
		}
	}
}

// post_mortem_dividend: full pays the year's dividend on death, pro_rata
// its share of the year to the death, both in death benefits.
func TestParPostMortemDividend(t *testing.T) {
	mp := withOption(cell(t, "PAR_CASH_M40_A"), DividendCash)
	run := func(rule string) Result {
		b := parBasis(t)
		b.Dividends.PostMortem = rule
		return project(t, parEngine(t, b), mp)
	}
	none, full, pro := run("none"), run("full"), run("pro_rata")
	b := parBasis(t)
	for m := range none.Flows.InForce {
		c := full.Flows
		d := scaleD(t, b, mp, c.PolicyYear[m]) * c.Deaths[m]
		share := (float64((full.ModelPoint.DurationMonths+m)%12) + 0.5) / 12
		if !relNear(c.Par.PostMortemDividends[m], d, 1e-12) || !relNear(pro.Flows.Par.PostMortemDividends[m], d*share, 1e-12) {
			t.Fatalf("month %d: post-mortem full %v, pro rata %v, want %v and %v", m+1, c.Par.PostMortemDividends[m], pro.Flows.Par.PostMortemDividends[m], d, d*share)
		}
		if !relNear(c.DeathBenefits[m], none.Flows.DeathBenefits[m]+d, 1e-12) || none.Flows.Par.PostMortemDividends[m] != 0 {
			t.Fatalf("month %d: death benefits %v, without %v", m+1, c.DeathBenefits[m], none.Flows.DeathBenefits[m])
		}
	}
	if !(full.Summary.PVDividendsPaid > pro.Summary.PVDividendsPaid && pro.Summary.PVDividendsPaid > none.Summary.PVDividendsPaid) {
		t.Errorf("PV dividends paid: full %v, pro rata %v, none %v", full.Summary.PVDividendsPaid, pro.Summary.PVDividendsPaid, none.Summary.PVDividendsPaid)
	}
}

// pua_scale_by attained_age reads the PUA dividend by the attained age in
// the policy year ending; pua_purchase_age last buys at that age too.
func TestParPUAScaleByAgeAndPurchaseAge(t *testing.T) {
	b, err := assumptions.LoadBasis(writeParFixture(t, "  pua_scale: {table: par/div_scale_pua.csv}",
		"  pua_scale: {table: par/div_scale_pua_attained.csv}\n  pua_scale_by: attained_age\n  pua_purchase_age: last"))
	if err != nil {
		t.Fatal(err)
	}
	byAge, purchase := b.Dividends.PUAScaleByAge, b.Dividends.PUAPurchaseRate.Values()[0]
	// No nonforfeiture basis.
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 600, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	mp := withOption(cell(t, "PAR_PUA_F50_OPEN"), DividendPUA)
	r := project(t, e, mp)
	c := r.Flows
	tested := 0
	for _, m := range anniversaries(r) {
		y := c.PolicyYear[m]
		if y < int(b.Dividends.FirstDividendYear.Values()[0]) || c.InForce[m] == 0 { // none in force past the end of the mortality table
			continue
		}
		tested++
		age := mp.IssueAge + y - 1
		survivors := c.InForce[m] - c.Deaths[m] - c.Lapses[m]
		pr, _ := byAge.Rate(age)
		rate, _ := purchase.Rate(age)
		want := survivors * (scaleD(t, b, mp, y) + pr*c.Par.PUAFace[m]/c.InForce[m]/1000)
		if !relNear(c.Par.Dividends[m], want, 1e-12) {
			t.Errorf("month %d: dividend %v, want %v", m+1, c.Par.Dividends[m], want)
		}
		if !relNear(c.Par.PUAPurchased[m]*rate, c.Par.DividendsToPUA[m], 1e-12) {
			t.Errorf("month %d: bought %v at the age ending, dividend %v", m+1, c.Par.PUAPurchased[m]*rate, c.Par.DividendsToPUA[m])
		}
	}
	if tested == 0 {
		t.Fatal("no anniversary tested")
	}
}

// writeParFixture writes the par fixture basis with old replaced by new,
// its table paths made absolute.
func writeParFixture(t *testing.T, old, new string) string {
	t.Helper()
	raw, err := os.ReadFile("../testdata/liability_assumptions_wl_par.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), old) {
		t.Fatalf("test setup: %q not in the fixture", old)
	}
	td, _ := filepath.Abs("../testdata")
	text := strings.NewReplacer("../tables/", td+"/../tables/", "table: par/", "table: "+td+"/par/").Replace(strings.Replace(string(raw), old, new, 1))
	p := filepath.Join(t.TempDir(), "basis.yaml")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// terminal_dividend_on_maturity pays the terminal dividend to the policies
// whose cover ends; terminal_dividend_scalar cuts it on its own. A preneed
// record: a whole life one has no cover end.
func TestParTerminalOnMaturityAndScalar(t *testing.T) {
	mp := withOption(cell(t, "PAR_TD_M42_A"), DividendAccumulate)
	mp.Traditional.CoverageToAge = 70 // cover ends in policy year 28
	mp.PayYears = 20
	run := func(onMaturity bool, scalar float64) Result {
		b := parBasis(t)
		b.Dividends.TerminalOnMaturity = onMaturity
		if scalar >= 0 {
			b.Dividends.TerminalScalar = assumptions.Flat(scalar)
		}
		return project(t, parEngineFor(t, b, ProductPreneed), mp)
	}
	off, on, half := run(false, -1), run(true, -1), run(true, 0.5)
	b := parBasis(t)
	tds := b.Dividends.TerminalDividend.Values()[0]
	expired := false
	for m := range off.Flows.InForce {
		c := on.Flows
		extra := c.Par.TerminalDividends[m] - off.Flows.Par.TerminalDividends[m]
		if c.Expiries[m] > 0 {
			expired = true
			want := c.Expiries[m] * assumptions.RepeatingVector(tds).At(c.PolicyYear[m]) * mp.Face / 1000
			if !relNear(extra, want, 1e-12) || !relNear(c.Surrenders[m]-off.Flows.Surrenders[m], want, 1e-12) {
				t.Errorf("month %d: terminal dividend at maturity %v, want %v", m+1, extra, want)
			}
		} else if extra != 0 {
			t.Fatalf("month %d: terminal dividends differ without an expiry", m+1)
		}
		if !relNear(half.Flows.Par.TerminalDividends[m], c.Par.TerminalDividends[m]/2, 1e-12) {
			t.Fatalf("month %d: terminal scalar 0.5 gives %v, want half of %v", m+1, half.Flows.Par.TerminalDividends[m], c.Par.TerminalDividends[m])
		}
	}
	if !expired {
		t.Fatal("test setup: cover never ends")
	}
	// A terminal scalar apart from the scale scalar: plan PAR0's scale is
	// cut to 0, its terminal dividend not.
	b = parBasis(t)
	b.Dividends.TerminalScalar = assumptions.Flat(1.0)
	b.Dividends.TerminalDividend = assumptions.Flat(tds)
	zero := cell(t, "PAR_ZERO_M40_A")
	r := project(t, parEngine(t, b), zero)
	got := 0.0
	for m := range r.Flows.InForce {
		got += r.Flows.Par.TerminalDividends[m]
		if r.Flows.Par.Dividends[m] != 0 {
			t.Fatal("plan PAR0 declared a dividend")
		}
	}
	if got <= 0 {
		t.Error("plan PAR0 paid no terminal dividend with a terminal scalar of 1")
	}
}

// The PUA cash value paid on lapse is at τ: linear between the rates at the
// start and the end of the month, each interpolated within the policy year
// (WL E5), on the PUA face held.
func TestParPUASurrenderAtTau(t *testing.T) {
	b := parBasis(t)
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 600, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC),
		CashFlowTiming: ptr(0.25)})
	if err != nil {
		t.Fatal(err)
	}
	// No nonforfeiture basis: every lapse takes cash.
	mp := withOption(cell(t, "PAR_PUA_F50_OPEN"), DividendPUA)
	mp.Participating.PUAFace = 6000
	r := project(t, e, mp)
	c, cv := r.Flows, b.Dividends.PUACashValueRate.Values()[0]
	for m := range c.InForce {
		if c.InForce[m] == 0 { // past the end of the mortality table
			if c.Par.PUASurrenders[m] != 0 {
				t.Fatalf("month %d: PUA surrenders %v with none in force", m+1, c.Par.PUASurrenders[m])
			}
			continue
		}
		at := func(s int) float64 { // the rate s months from issue
			x, f := mp.IssueAge+s/12, float64(s%12)/12
			lo, _ := cv.Rate(x)
			if f == 0 {
				return lo
			}
			hi, _ := cv.Rate(x + 1)
			return (1-f)*lo + f*hi
		}
		s := r.ModelPoint.DurationMonths + m
		want := c.Lapses[m] * c.Par.PUAFace[m] / c.InForce[m] * (0.75*at(s) + 0.25*at(s+1))
		if !relNear(c.Par.PUASurrenders[m], want, 1e-12) || math.IsNaN(want) {
			t.Fatalf("month %d: PUA surrenders %v, want %v", m+1, c.Par.PUASurrenders[m], want)
		}
	}
}

func ptr(x float64) *float64 { return &x }
