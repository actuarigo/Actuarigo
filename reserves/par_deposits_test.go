package reserves

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
)

func parStat(t *testing.T, product, method, opts string) *USStat {
	t.Helper()
	b, err := loadUSStatBasis(lifeBasisFile(t, product, cso80, "0.045", method, opts))
	if err != nil {
		t.Fatal(err)
	}
	return &USStat{basis: b, product: product}
}
func parRecord(t *testing.T) projection.ModelPoint {
	return projection.ModelPoint{ID: "parstat", IssueAge: 45, Sex: assumptions.Male, IssueDate: date(t, "2016-02-01"), Face: 100000, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: 55, ModalPremium: 2000, Participating: projection.ParTerms{DividendOption: projection.DividendAccumulate}}
}
func parEngine(t *testing.T, r projection.ReserveBasis, horizon int) *projection.Engine {
	t.Helper()
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl_par.yaml")
	if err != nil {
		t.Fatal(err)
	}
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductWholeLife, HorizonMonths: horizon, ValuationDate: date(t, "2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(r)
	return e
}
func parStatement(t *testing.T, r projection.Result) *financials.Statement {
	t.Helper()
	a := projection.NewAggregate(r.Flows.Len())
	a.AddPolicy(&r.Flows, r.Summary)
	s, err := financials.Build("parstat", a, r.Flows.PeriodStart, &financials.Config{}, 0, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestParStatDepositLiability(t *testing.T) {
	e := parEngine(t, parStat(t, projection.ProductWholeLife, "crvm", "timing: terminal_interpolated"), 12)
	mp := parRecord(t)
	mp.Participating.DividendAccumulations = 2000
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	s := parStatement(t, r)
	if math.Abs(s.OpeningLiabilities()-17834.727908205) > 1e-6 {
		t.Fatalf("opening liabilities %.9f", s.OpeningLiabilities())
	}
	for i, v := range s.Reserves {
		if math.Abs(v-r.Flows.Reserves[i]) > 1e-9 {
			t.Fatalf("month %d reserves %.9f want %.9f", i, v, r.Flows.Reserves[i])
		}
	}
}

// Changing just the deposit independently determines whether a method values it.
// PV values its payouts rather than the nominal balance: its measured positive
// difference is retained, including the finite horizon and rate mismatch.
func TestReserveDepositDeclarations(t *testing.T) {
	cases := map[string]struct {
		includes bool
		options  string
	}{
		"account_value": {includes: false},
		"cash_value":    {includes: true},
		"pv_cash_flows": {includes: true},
		"us_stat":       {includes: false, options: "valuation_basis: " + filepath.ToSlash(lifeBasisFile(t, projection.ProductWholeLife, cso80, "0.045", "crvm", "timing: terminal_interpolated")) + "\n"},
	}
	for _, name := range Methods() {
		t.Run(name, func(t *testing.T) {
			tc, ok := cases[name]
			if !ok {
				t.Fatal("registered method needs an explicit dividend deposit expectation")
			}
			delete(cases, name)
			rb, err := Load(writeFile(t, "method: "+name+"\n"+tc.options))
			if err != nil {
				t.Fatal(err)
			}
			e := parEngine(t, rb.ForProduct(projection.ProductWholeLife).ForLine(.05), 12)
			mp := parRecord(t)
			a, err := e.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			mp.Participating.DividendAccumulations = 2000
			b, err := e.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			delta := b.Summary.OpeningReserve - a.Summary.OpeningReserve
			declared := b.Summary.ReserveIncludesAccumulations
			t.Logf("opening deposit delta %.12f includes=%t", delta, declared)
			if declared != tc.includes || b.Flows.Par.ReserveIncludesAccumulations != tc.includes {
				t.Fatalf("summary declares %t and cash flows declare %t, want %t", declared, b.Flows.Par.ReserveIncludesAccumulations, tc.includes)
			}
			if tc.includes && delta <= 0 || !tc.includes && delta != 0 {
				t.Fatalf("deposit changes the opening reserve by %g, want inclusion %t", delta, tc.includes)
			}
			if name == "cash_value" && delta != 2000 {
				t.Fatalf("cash value delta %g", delta)
			}
			for i, v := range b.Flows.Reserves {
				d := v - a.Flows.Reserves[i]
				if !tc.includes && d != 0 {
					t.Fatalf("month %d deposit delta %g", i, d)
				}
			}
			s := parStatement(t, b)
			want := b.Summary.OpeningReserve + 2000
			if tc.includes {
				want -= 2000
			}
			if s.OpeningLiabilities() != want {
				t.Fatalf("statement %.12f want %.12f", s.OpeningLiabilities(), want)
			}
		})
	}
	for name := range cases {
		t.Errorf("deposit expectation for unregistered method %q", name)
	}
}

func TestStatLifeDepositDeclarations(t *testing.T) {
	for _, product := range []string{projection.ProductWholeLife, projection.ProductEndowment, projection.ProductPreneed} {
		for _, method := range []string{methodCRVM, methodNetLevel, methodVM20NPR} {
			if product == projection.ProductPreneed && method == methodVM20NPR {
				continue
			}
			t.Run(product+"/"+method, func(t *testing.T) {
				name := "../testdata/liability_assumptions_wl_par.yaml"
				if product == projection.ProductEndowment {
					name = "../testdata/endowment_par.yaml"
				}
				b, err := assumptions.LoadBasis(name)
				if err != nil {
					t.Fatal(err)
				}
				e, err := projection.NewEngine(b, projection.Config{Product: product, HorizonMonths: 12, ValuationDate: date(t, "2026-01-31")})
				if err != nil {
					t.Fatal(err)
				}
				e.SetReserveBasis(parStat(t, product, method, "timing: terminal_interpolated"))
				mp := parRecord(t)
				if product == projection.ProductEndowment {
					mp.Traditional.CoverageYears = 20
					mp.PayYears = 20
				}
				a, err := e.Project(mp)
				if err != nil {
					t.Fatal(err)
				}
				mp.Participating.DividendAccumulations = 2000
				z, err := e.Project(mp)
				if err != nil {
					t.Fatal(err)
				}
				if z.Summary.ReserveIncludesAccumulations || a.Summary.OpeningReserve != z.Summary.OpeningReserve {
					t.Fatal("statutory route values deposits")
				}
				for i, v := range a.Flows.Reserves {
					if v != z.Flows.Reserves[i] {
						t.Fatalf("month %d deposit affects statutory reserve", i)
					}
				}
			})
		}
	}
}
