package reserves

import (
	"math"
	"os"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// handPUANSP sums annual-end deaths directly from the published CSV, without
// calling the reserve stream, net premium method or projection's table reader.
func handPUANSP(t *testing.T, age, years int, maturity, rate float64) float64 {
	t.Helper()
	f, err := os.Open(cso80)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	reader := yamlx.NewCSVReader(f)
	reader.Comment = '#'
	rows, err := reader.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	// The hand calculation uses the published male rates.
	q := map[int]float64{}
	for _, r := range rows[1:] {
		if r[0] != "male" {
			continue
		}
		a, e := yamlx.ParseFinite(r[1])
		if e != nil {
			t.Fatal(e)
		}
		v, e := yamlx.ParseFinite(r[2])
		if e != nil {
			t.Fatal(e)
		}
		q[int(a)] = v
	}
	if years == 0 {
		years = 100 - age
	}
	pv, survival := 0.0, 1.0
	for j := 0; j < years; j++ {
		mort, ok := q[age+j]
		if !ok {
			t.Fatalf("missing age %d", age+j)
		}
		pv += survival * mort / math.Pow(1+rate, float64(j+1))
		survival *= 1 - mort
	}
	return pv + survival*maturity/math.Pow(1+rate, float64(years))
}

func TestWLStatPar(t *testing.T) {
	e := parEngine(t, parStat(t, projection.ProductWholeLife, "crvm", "timing: terminal_interpolated"), 12)
	mp := parRecord(t)
	base, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	mp.Participating.PUAFace, mp.Participating.DividendAccumulations = 10000, 2000
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	wantPUA := 10000 * handPUANSP(t, 55, 0, 0, .045)
	if math.Abs(wantPUA-4269.058598) > 1e-6 {
		t.Fatalf("independent NSP %.12f", wantPUA)
	}
	if r.Flows.PUAReserve == nil {
		t.Fatal("missing PUA reserve")
	}
	if math.Abs(r.Flows.PUAReserve.Opening-wantPUA) > 1e-8 {
		t.Fatalf("opening PUA %.12f want %.12f", r.Flows.PUAReserve.Opening, wantPUA)
	}
	if math.Abs(r.Summary.OpeningReserve-base.Summary.OpeningReserve-wantPUA) > 1e-8 {
		t.Fatal("total excludes additions")
	}
	s := parStatement(t, r)
	if math.Abs(s.OpeningLiabilities()-22103.786506) > 1e-6 {
		t.Fatalf("opening liabilities %.12f", s.OpeningLiabilities())
	}
	t.Logf("base %.12f PUA %.12f total reserve %.12f liabilities %.12f; death %.12f -> %.12f", base.Summary.OpeningReserve, wantPUA, r.Summary.OpeningReserve, s.OpeningLiabilities(), base.Flows.DeathBenefits[0], r.Flows.DeathBenefits[0])
	// A new record with no additions must also clear the optional output state.
	mp.Participating.PUAFace = 0
	if _, err := e.ProjectInto(mp, &r.Flows); err != nil {
		t.Fatal(err)
	}
	if r.Flows.PUAReserve != nil {
		t.Fatal("PUA reserve retained in reused buffer")
	}
}

func TestParReserveAnnualPurchases(t *testing.T) {
	e := parEngine(t, parStat(t, projection.ProductWholeLife, "crvm", "timing: terminal_interpolated"), 60)
	mp := parRecord(t)
	mp.Participating.DividendOption = projection.DividendPUA
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	if r.Flows.PUAReserve == nil {
		t.Fatal("missing purchased additions")
	}
	for j := 12; j <= 60; j += 12 {
		i := j - 1
		face := r.Flows.Par.PUAFace[i]/r.Flows.InForce[i]*inForceAtEnd(&r.Flows, i) + r.Flows.Par.PUAPurchased[i]
		want := face * handPUANSP(t, 55+j/12, 0, 0, .045)
		if math.Abs(r.Flows.PUAReserve.Reserve[i]-want) > 1e-7 {
			t.Fatalf("anniversary %d PUA reserve %.12f want %.12f", j, r.Flows.PUAReserve.Reserve[i], want)
		}
	}
}

func TestParReserveEndowment(t *testing.T) {
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_endowment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// Reuse the whole-life dividend scale; only the endowment contract differs.
	par, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl_par.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b.Dividends = par.Dividends
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductEndowment, HorizonMonths: 12, ValuationDate: date(t, "2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(parStat(t, projection.ProductEndowment, "crvm", "timing: terminal_interpolated"))
	mp := parRecord(t)
	mp.Traditional.CoverageYears = 20
	mp.PayYears = 20
	mp.Participating.PUAFace = 10000
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	want := 10000 * handPUANSP(t, 55, 10, 1, .045)
	if math.Abs(r.Flows.PUAReserve.Opening-want) > 1e-7 {
		t.Fatalf("endowment PUA %.12f want %.12f", r.Flows.PUAReserve.Opening, want)
	}
}

func TestParReserveBonusCoinsurance(t *testing.T) {
	b, err := assumptions.LoadBasis("../testdata/bonus_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductWholeLife, HorizonMonths: 24, ValuationDate: date(t, "2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(parStat(t, projection.ProductWholeLife, "crvm", "timing: terminal_interpolated"))
	ts := &reinsurance.Treaties{Treaties: []*reinsurance.Treaty{{Name: "half", Form: reinsurance.Coinsurance, QuotaShare: assumptions.Flat(.5), Allowance: assumptions.Flat([]float64{})}}}
	if err := e.SetTreaties(ts); err != nil {
		t.Fatal(err)
	}
	mp := parRecord(t)
	mp.Participating = projection.ParTerms{PUAFace: 10000}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	if r.Flows.Ceded[0].ReserveBOM[0] != .5*r.Summary.OpeningReserve {
		t.Fatal("opening credit excludes bonus reserve")
	}
	for i, v := range r.Flows.Reserves {
		if r.Flows.Ceded[0].ReserveEOM[i] != .5*v {
			t.Fatalf("month %d credit excludes bonus reserve", i)
		}
	}
}

func TestParReserveTimingAndVM20(t *testing.T) {
	for _, tc := range []struct {
		method, timing, claims string
		factor                 float64
	}{
		{"crvm", "terminal_interpolated", "none", 1},
		{"crvm", "terminal_interpolated_plus_unearned", "none", 1},
		{"crvm", "mean", "none", 1},
		{"crvm", "terminal_interpolated", "half_year", math.Sqrt(1.045)},
		{"crvm", "terminal_interpolated", "ag32_third", 1 + .045/3},
		{"vm20_npr", "terminal_interpolated", "none", .045 / math.Log1p(.045)},
	} {
		t.Run(tc.method+"/"+tc.timing+"/"+tc.claims, func(t *testing.T) {
			opts := "timing: " + tc.timing
			if tc.method != methodVM20NPR {
				opts += ", immediate_claims: " + tc.claims
			}
			rb := parStat(t, projection.ProductWholeLife, tc.method, opts)
			e := parEngine(t, rb, 12)
			mp := parRecord(t)
			mp.Participating.PUAFace = 10000
			r, err := e.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			want := 10000 * handPUANSP(t, 55, 0, 0, .045) * tc.factor
			if tc.timing == "mean" {
				want = 5000 * (handPUANSP(t, 54, 0, 0, .045) + handPUANSP(t, 55, 0, 0, .045))
			}
			if math.Abs(r.Flows.PUAReserve.Opening-want) > 1e-7 {
				t.Fatalf("opening %.12f want %.12f", r.Flows.PUAReserve.Opening, want)
			}
			if r.Summary.ReserveIncludesAccumulations {
				t.Fatal("statutory route declares deposits included")
			}
			if r.Flows.DeferredPremium != nil && r.Flows.DeferredPremium.Opening < 0 {
				t.Fatal("invalid deferred asset")
			}
		})
	}
}

func TestParReserveFloorIncludesAdditions(t *testing.T) {
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_endowment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	par, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl_par.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b.Dividends = par.Dividends
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductEndowment, HorizonMonths: 12, ValuationDate: date(t, "2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	rb := parStat(t, projection.ProductEndowment, "crvm", "timing: terminal_interpolated, cash_value_floor: true")
	e.SetReserveBasis(rb)
	mp := parRecord(t)
	mp.Traditional.CoverageYears = 20
	mp.PayYears = 20
	mp.Participating.PUAFace = 10000
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	if r.Summary.OpeningReserve < r.Summary.OpeningCashValue {
		t.Fatal("floor excludes additions' cash value")
	}
	// When the cash floor binds it compares the complete reserve, avoiding a
	// second PUA reserve on top of an already complete cash value floor.
	raw := parStat(t, projection.ProductEndowment, "crvm", "timing: terminal_interpolated")
	e.SetReserveBasis(raw)
	nofloor, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	if r.Summary.OpeningReserve != math.Max(nofloor.Summary.OpeningReserve, r.Summary.OpeningCashValue) {
		t.Fatal("opening floor applies before PUA reserve")
	}
	for i, v := range r.Flows.Reserves {
		want := math.Max(nofloor.Flows.Reserves[i], inForceAtEnd(&r.Flows, i)*capturedFloorCash(i+1, 10000))
		if math.Abs(v-want) > 1e-8 {
			t.Fatalf("month %d reserve %g want %g", i, v, want)
		}
	}
}

func TestParMidTerminalArithmetic(t *testing.T) {
	rb := parStat(t, projection.ProductWholeLife, methodCRVM, "timing: mean")
	mp := parRecord(t)
	mp.Participating.PUAFace = 10000
	pb, err := rb.basis.resolve(rb.product, &mp)
	if err != nil {
		t.Fatal(err)
	}
	pb.band.life.tm.convention = timingMidTerminal
	const duration = 120
	values, err := parNetSinglePremium(&mp, pb, duration, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := 5000 * (handPUANSP(t, 54, 0, 0, .045) + handPUANSP(t, 55, 0, 0, .045))
	check(t, "opening mid-terminal paid-up addition", mp.Participating.PUAFace*values[duration], want, 1e-7)
}
