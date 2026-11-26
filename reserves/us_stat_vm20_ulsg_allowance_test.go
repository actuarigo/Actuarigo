package reserves

// OT1b: the expense allowance balance of the VM-20 ULSG net premium reserve
// (3.B.5.c.i.3): on the 1% issue lapse rate, and at a duration between
// anniversaries.

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// vm20HandULSG projects a fixture-style ULSG record and gives the engine's
// set-up beside 3.B.5 typed a second time (the specified premium guarantee
// of fixture_ulsg.yaml: 2,400 a year to age 90).
func vm20HandULSG(t *testing.T, mp projection.ModelPoint) (*vm20ULSG, *handULSG) {
	t.Helper()
	b, err := loadUSStatBasis(vm20OtherBasis)
	if err != nil {
		t.Fatal(err)
	}
	r, err := vm20ULRun(t, "../testdata/us_stat/fixture_ulsg.yaml", vm20OtherBasis, mp)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductUL, &r.ModelPoint)
	if err != nil {
		t.Fatal(err)
	}
	tbl, err := pb.band.life.tableFor(pb.band.table, pb.band.tableKey, r.ModelPoint.TableKey())
	if err != nil {
		t.Fatal(err)
	}
	nMat, _, _, gb, err := ulContract(&r.Summary, pb)
	if err != nil {
		t.Fatal(err)
	}
	q := make([]float64, nMat)
	for y := range q {
		q[y] = tbl.Qx(mp.IssueAge, y+1)
	}
	ia, ib, err := vm20Rates(pb.band.valuation, mp.IssueDate.Year(), pb.durationBand)
	if err != nil {
		t.Fatal(err)
	}
	v, err := newVM20ULSG(&r.Summary, pb)
	if err != nil {
		t.Fatal(err)
	}
	return v, newHandULSG(mp.Face, 2400, 90-mp.IssueAge, q, ia, ib, gb.roll, handGPTCorridor(mp.IssueAge))
}

// vm20FundingCases are amounts of funding above the requirements to date at
// anniversary T of an n-year guarantee of 2,400 a year: from the minimum to
// past full funding.
func vm20FundingCases(n, T int) []float64 {
	left := 2400 * float64(n-T)
	return []float64{0, 2400, 0.5 * left, left, 2400 * float64(n)}
}

// D8: the 3.B.5.c expense allowance balance at each anniversary is the
// formula with every annuity at the 1% issue lapse rate, whatever the
// funding; at one funding ratio, a change in the level lapse rate (through
// the account value's r) moves the reserve only through the net single
// premium.
func TestVM20NPRULSGAllowanceAtIssueLapse(t *testing.T) {
	v, h := vm20HandULSG(t, vm20ULPoint(t, "paid", assumptions.Male, 45, "2021-03-01", 250000, 10, 50, 9000, 2000))
	tol := 1e-6 * h.face / 1000
	if v.n != h.n || len(v.e) != h.n+1 {
		t.Fatalf("guarantee years %d with %d allowance balances, want %d", v.n, len(v.e), h.n)
	}
	moved := 0
	for T := 0; T <= h.n; T++ {
		want := h.eC(T)
		if math.Abs(v.e[T]-want) > tol {
			t.Errorf("anniversary %d: allowance %.6f, the formula at 1%% %.6f", T, v.e[T], want)
		}
		if T == 0 || T >= h.n {
			continue
		}
		k := 12 * T
		for _, excess := range vm20FundingCases(h.n, T) {
			asg, ffsg, lsg := v.measures(k, excess)
			rho := math.Min(1, math.Max(0, asg)/ffsg)
			var cs, nsps, lapses [2]float64
			for i, av := range []float64{0.2 * h.f[T], 2 * h.f[T]} { // r = 0.2 and 1
				c, _, ok := v.parts(k, av, excess, true)
				if !ok {
					t.Fatalf("anniversary %d: 3.B.5.c not in effect", T)
				}
				lapses[i] = lapse3C3c(asg, ffsg, lsg, math.Min(1, av/h.f[T]))
				cs[i], nsps[i] = c, h.nspC(T, lapses[i])
				if got := rho*nsps[i] - c; math.Abs(got-want) > tol {
					t.Errorf("anniversary %d, funding %.0f, account value %.0f: allowance in the reserve %.6f, the formula at 1%% %.6f", T, asg, av, got, want)
				}
			}
			if lapses[0] != lapses[1] {
				moved++
				if got, want := cs[1]-cs[0], rho*(nsps[1]-nsps[0]); math.Abs(got-want) > tol {
					t.Errorf("anniversary %d, funding %.0f: lapse %.5f to %.5f moves the reserve %.6f, the net single premium part %.6f", T, asg, lapses[0], lapses[1], got, want)
				}
			}
		}
	}
	if moved < h.n {
		t.Errorf("the lapse rate changed in %d cases: the test checks too little", moved)
	}
	// The earlier reading (the annuities at the valuation date's lapse) is a different number.
	old := handE(10, h.n, h.vnc, h.spec+2.5*h.face/1000, 0.1*h.spec, func(t int) float64 { return h.annC(t, 0.0025) })
	if math.Abs(old-h.eC(10)) < 100*tol {
		t.Errorf("the allowance at 0.25%% lapse %.6f is the 1%% one %.6f: the test would not tell the readings apart", old, h.eC(10))
	}
}

// P4: at a valuation date between anniversaries the 3.B.5.c allowance
// balance is the next anniversary's, discounted by hand for the part year
// left at the 3.C.2.b rate, the policy year's rate of death and the
// valuation date's level lapse rate; it is not the straight line between
// the two anniversaries. The net single premium part stays interpolated.
func TestVM20NPRULSGAllowanceMidYear(t *testing.T) {
	v, h := vm20HandULSG(t, vm20ULPoint(t, "paid", assumptions.Male, 45, "2021-03-01", 250000, 10, 50, 9000, 2000))
	tol := 1e-6 * h.face / 1000
	apart := 0
	for _, T := range []int{0, 1, 2, 5, 6, 20, h.n - 2, h.n - 1} {
		for _, m := range []int{1, 5, 11} {
			k, f := 12*T+m, float64(m)/12
			for _, excess := range vm20FundingCases(h.n, T) {
				asg, ffsg, lsg := v.measures(k, excess)
				rho := math.Min(1, math.Max(0, asg)/ffsg)
				gmf := (1-f)*h.f[T] + f*h.f[T+1]
				L := lapse3C3c(asg, ffsg, lsg, 0.6)
				c, _, ok := v.parts(k, 0.6*gmf, excess, true)
				if !ok {
					t.Fatalf("month %d: 3.B.5.c not in effect", k)
				}
				left := float64(12-m) / 12
				want := h.eC(T+1) * math.Pow(1+h.ib, -left) * math.Pow(1-h.q[T], left) * math.Pow(1-L, left)
				nsp := (1-f)*h.nspC(T, L) + f*h.nspC(T+1, L)
				if got := rho*nsp - c; math.Abs(got-want) > tol {
					t.Errorf("month %d, funding %.0f: allowance in the reserve %.6f, the next anniversary's discounted %.6f", k, asg, got, want)
				}
				if got := v.allowance(k, L); math.Abs(got-want) > tol {
					t.Errorf("month %d, funding %.0f: allowance %.6f, the next anniversary's discounted %.6f", k, asg, got, want)
				}
				if line := (1-f)*h.eC(T) + f*h.eC(T+1); math.Abs(line-want) > 100*tol {
					apart++
				}
			}
		}
	}
	if apart < 50 {
		t.Errorf("the discounted allowance differs from the straight line in %d cases: the test would not tell them apart", apart)
	}
	// At the anniversary itself the allowance is the formula's, undiscounted.
	if got, want := v.allowance(12*6, 0.004), h.eC(6); math.Abs(got-want) > tol {
		t.Errorf("anniversary 6: allowance %.6f, the formula's %.6f", got, want)
	}
}
