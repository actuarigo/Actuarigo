package projection

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// B2 item 1 (S-B): a minimum payer pays the longest-lasting premium-based
// guarantee still alive. With a cumulative premium guarantee to 65 at 1,200
// and a lifetime specified premium guarantee at 3,000, it pays 3,000, from
// the premiums rebuilt before the projection on, and the specified
// guarantee holds to the horizon, past 65 when the other ends.
func TestB2MinimumPayerPaysTheLongest(t *testing.T) {
	cum := sgCumulative("cum65", 1200, 0)
	cum.Lifetime, cum.ToAge = false, 65
	spec := sgSpecified("life", 3000)
	spec.CatchUp = false
	b := sgBasis(t, 0.002, 0, cum, spec)
	mp := sgPoint(180, 0) // at 60
	mp.UniversalLife.PremiumPattern = PayMinimum
	r := projectUL(t, mp, b, 480)
	f := r.Flows
	life := sgGuarantee(f.SG, "life")
	for m := 0; m < 480; m++ {
		want := 0.0
		if m%12 == 0 {
			want = 3000 * f.InForce[m]
		}
		if !near(f.Premiums[m], want, 1e-9*want) {
			t.Fatalf("month %d (age %d): premiums %v, want %v", m, 60+m/12, f.Premiums[m], want)
		}
		if f.InForce[m] > 0 && life.Pass[m] != 1 {
			t.Fatalf("month %d (age %d): the specified guarantee fails", m, 60+m/12)
		}
	}
	if r.Summary.MinimumUnguaranteed != 0 {
		t.Fatalf("unguaranteed %v, want 0", r.Summary.MinimumUnguaranteed)
	}
}

// B2 item 1: when the guarantee paid is lost the payer pays the next one;
// when that ends it pays nothing, and the summary keeps the policies left
// then, for the run log.
func TestB2MinimumPayerNextThenNone(t *testing.T) {
	cum := sgCumulative("cum65", 1200, 0)
	cum.Lifetime, cum.ToAge = false, 65
	spec := sgSpecified("life", 3000)
	spec.CatchUp = false
	b := sgBasis(t, 0.002, 0, cum, spec)
	mp := sgPoint(180, 0)
	mp.UniversalLife.PremiumPattern = PayMinimum
	// the specified test is far behind: it fails, for good, in month 0
	mp.UniversalLife.SGPremiumsPaid = []*float64{ptr(0), ptr(0)}
	mp.UniversalLife.SGMinimumDue = []*float64{ptr(0), ptr(1e6)}
	r := projectUL(t, mp, b, 120)
	f := r.Flows
	for m := 0; m < 120; m++ {
		want := 0.0
		switch {
		case m == 0:
			want = 3000 // the specified guarantee is still alive at the start of month 0
		case m%12 == 0 && m < 60:
			want = 1200
		}
		if want *= f.InForce[m]; !near(f.Premiums[m], want, 1e-9*want) {
			t.Fatalf("month %d (age %d): premiums %v, want %v", m, 60+m/12, f.Premiums[m], want)
		}
	}
	if got := r.Summary.MinimumUnguaranteed; got != f.InForce[60] || got == 0 {
		t.Fatalf("unguaranteed %v, want the in force at 65, %v", got, f.InForce[60])
	}
	sgLost := mp
	sgLost.UniversalLife.SGStatus = SGLost
	sgLost.UniversalLife.SGPremiumsPaid, sgLost.UniversalLife.SGMinimumDue = nil, nil
	r = projectUL(t, sgLost, b, 120)
	for m, x := range r.Flows.Premiums {
		if x != 0 {
			t.Fatalf("sg_status lost: premiums %v in month %d, want none", x, m)
		}
	}
	if r.Summary.MinimumUnguaranteed != r.Flows.InForce[0] {
		t.Fatalf("sg_status lost: unguaranteed %v, want %v", r.Summary.MinimumUnguaranteed, r.Flows.InForce[0])
	}
}

// B2 item 1: of two guarantees ending together, the higher minimum.
func TestB2MinimumPayerTie(t *testing.T) {
	low, high := sgCumulative("low", 1000, 0), sgCumulative("high", 1500, 0)
	b := sgBasis(t, 0.002, 0, low, high)
	mp := sgPoint(0, 0)
	mp.UniversalLife.PremiumPattern = PayMinimum
	f := projectUL(t, mp, b, 24).Flows
	if want := 1500 * f.InForce[12]; !near(f.Premiums[12], want, 1e-9*want) {
		t.Fatalf("premiums %v, want %v", f.Premiums[12], want)
	}
}

// B2 item 2 (S-C): every zero-AV lapse while a catch-up guarantee fails is a
// guarantee lapse, inside the lapses. With no other lapses, they are all
// of them.
func TestB2GuaranteeLapsesUnderCatchUp(t *testing.T) {
	g := sgCumulative("cum", 1200, 0) // catch-up allowed, for life
	b := sgBasis(t, 0.002, 0, g)
	mp := sgPoint(0, 600) // half the minimum: failing from the second half of year 1
	f := projectUL(t, mp, b, 120).Flows
	total := 0.0
	for m := range f.Lapses {
		if f.SG.GuaranteeLapses[m] != f.Lapses[m] {
			t.Fatalf("month %d: guarantee lapses %v, lapses %v", m, f.SG.GuaranteeLapses[m], f.Lapses[m])
		}
		total += f.SG.GuaranteeLapses[m]
	}
	if total == 0 {
		t.Fatal("test setup: nothing lapsed")
	}
}

// B2 item 3 (S-D): a shadow account that is not floored stays finite: its
// net amount at risk is on max(S, 0), so a negative account grows at its
// own rate and its COI is on the death benefit only.
func TestB2NegativeShadowFinite(t *testing.T) {
	coi := make([]float64, 121)
	for i := range coi {
		coi[i] = 10 + float64(i)/2
	}
	b := sgBasis(t, 0.0005, 0, sgShadow("sh", 0.04, 20, coi))
	mp := sgPoint(240, 0) // rebuilt from issue on no premium: a negative opening
	r := projectUL(t, mp, b, 600)
	g := sgGuarantee(r.Flows.SG, "sh")
	if r.Summary.SG.OpeningShadow[0] >= 0 {
		t.Fatalf("test setup: opening %v, want negative", r.Summary.SG.OpeningShadow[0])
	}
	for m, s := range g.ShadowAtTiming {
		if math.IsNaN(s) || s < -10*mp.Face {
			t.Fatalf("month %d: shadow %v per policy, below 10 × the face", m, s)
		}
		if r.Flows.InForce[m] > 0 {
			if want := r.Flows.InForce[m] * mp.Face * coi[45+(240+m)/12] / 1000 / 12; s < 0 && !near(g.ShadowCOI[m], want, 1e-9*want) && g.Shadow[max(m-1, 0)] < 0 {
				t.Fatalf("month %d: COI %v, want %v on the face", m, g.ShadowCOI[m], want)
			}
		}
	}
}

// tableTo is a flat mortality table of rate q to attained age last.
func tableTo(t *testing.T, q float64, last int) *assumptions.SelectUltimateTable {
	t.Helper()
	var sb strings.Builder
	sb.WriteString("attained_age,rate\n")
	for a := 0; a <= last; a++ {
		sb.WriteString(strconv.Itoa(a) + "," + strconv.FormatFloat(q, 'g', -1, 64) + "\n")
	}
	tbl, err := assumptions.ReadSelectUltimateCSV("q", strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

// B2 item 4 (A1): shadow COI rates are needed only to the earliest of the
// guarantee's end, maturity, the horizon and the last attainable age.
func TestB2ShadowCOIOnlyToTheContractEnd(t *testing.T) {
	rates := func(last int) []float64 { // per 1,000 by attained age from 0
		r := make([]float64, last+1)
		for i := range r {
			r[i] = 5
		}
		return r
	}
	mp := sgPoint(0, 1200)
	for _, c := range []struct {
		name      string
		mortTo    int // the mortality table's last age
		maturity  int
		toAge     int // the guarantee's, 0 for life
		ratesTo   int
		lastMonth int // the last month in force
	}{
		{"maturity 121", 130, 121, 0, 120, (121-45)*12 - 1},
		{"guarantee to 100", 130, 121, 100, 99, (121-45)*12 - 1},
		{"last attainable age", 110, 121, 0, 110, (111-45)*12 + 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := sgShadow("sh", 0.04, 5, rates(c.ratesTo))
			if c.toAge > 0 {
				g.Lifetime, g.ToAge = false, c.toAge
			}
			b := basisWith(tableTo(t, 0.001, c.mortTo))
			ul := ulTestBasis(t, 0, 0).UniversalLife
			ul.SecondaryGuarantees, ul.LapseScalarWhileGuaranteed, ul.MaturityAge = []assumptions.SecondaryGuarantee{g}, assumptions.Flat(1.0), assumptions.Flat(float64(c.maturity))
			b.UniversalLife, b.DiscountRate = ul, 0.04
			r := projectUL(t, mp, b, 1000)
			f, sh := r.Flows, sgGuarantee(r.Flows.SG, "sh")
			if f.InForce[c.lastMonth] <= 0 || f.InForce[c.lastMonth+1] != 0 {
				t.Fatalf("in force %v in month %d, %v after", f.InForce[c.lastMonth], c.lastMonth, f.InForce[c.lastMonth+1])
			}
			for m := c.lastMonth + 1; m < 1000; m++ {
				if sh.ShadowAtTiming[m] != 0 || sh.Pass[m] != 0 || f.SG.Exhausted[m] != 0 {
					t.Fatalf("month %d, after the contract: shadow %v, pass %v, exhausted %v", m, sh.ShadowAtTiming[m], sh.Pass[m], f.SG.Exhausted[m])
				}
			}
			if c.toAge > 0 {
				end := (c.toAge - 45) * 12
				if sh.ShadowAtTiming[end-1] == 0 || sh.ShadowAtTiming[end] != 0 || sh.Shadow[end] != 0 {
					t.Fatalf("at the guarantee's end: shadow %v then %v (month-end %v)", sh.ShadowAtTiming[end-1], sh.ShadowAtTiming[end], sh.Shadow[end])
				}
			}
		})
	}
}

// B2 item 5 (ISWL 4.2): an 85-year-old on a 50-year horizon runs with PUA
// tables ending at the mortality table's last age (122 on flatTable's
// select-ultimate layout); a table short of it is an error.
func TestB2ISWLPUATablesToTheLastAge(t *testing.T) {
	b := iswlTestBasis(t, 0.002, 0, 0.05)
	pb, err := b.For(policyOfPoint(iswlPoint(0, 0)))
	if err != nil {
		t.Fatal(err)
	}
	last := pb.Mortality.Table.LastAge()
	table := func(step float64, to int) *assumptions.AgeRates {
		r := &assumptions.AgeRates{Name: "pua"}
		for a := 0; a <= to; a++ {
			r.Rates = append(r.Rates, math.Min(0.2+step*float64(a), 1))
		}
		return r
	}
	b.ISWL.PUAPurchaseRate, b.ISWL.PUACashValueRate = assumptions.Flat(table(0.01, last)), assumptions.Flat(table(0.009, last))
	mp := iswlPoint(40*12, 30000) // at 85
	mp.PayYears = 10
	f := projectISWLTest(t, mp, b, 600).Flows
	reached := false
	for m, n := range f.InForce {
		age := 45 + (480+m)/12
		reached = reached || age == last && n > 0
		if age > last+1 && n != 0 {
			t.Fatalf("month %d: %v in force at %d", m, n, age)
		}
	}
	if !reached {
		t.Fatalf("test setup: never in force at %d", last)
	}
	b.ISWL.PUAPurchaseRate = assumptions.Flat(table(0.01, last-1))
	if _, err := Project(mp, b, Config{Product: ProductISWL, HorizonMonths: 600}); err == nil || !strings.Contains(err.Error(), "no attained age "+strconv.Itoa(last)) {
		t.Fatalf("a table short of the last attainable age: %v", err)
	}
}
