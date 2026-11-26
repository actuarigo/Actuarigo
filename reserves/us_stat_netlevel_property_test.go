package reserves

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// A metamorphic property (USL01_5a, spec item 5): a line on us_stat whose
// band says method: net_level, timing: terminal_interpolated and no other
// option holds, at every month-end, the textbook net level reserve built
// here by hand from the band's table and rate, whatever the projection's
// own assumptions: annual curtate functions, deaths at the end of the
// policy year, P = A_x / ä_x:m, V_t = A_x+t − P ä_x+t:m−t per 1,000, held
// at 0 where negative, linear between anniversaries, times the policies in
// force at the month-end.
func TestUSStatNetLevelEqualsHandBuilt(t *testing.T) {
	tbl, err := assumptions.LoadSelectUltimateCSV(cso80)
	if err != nil {
		t.Fatal(err)
	}
	const rate = 0.045
	// The projection's assumptions: not the valuation basis (lapses, a
	// scaled table), so the reserve per policy must not depend on them.
	b := &assumptions.Basis{
		MortalityTable:    assumptions.Flat(tbl),
		MortalityScalar:   assumptions.Flat(0.6),
		LapseByPolicyYear: assumptions.Flat([]float64{0.07, 0.04}),
		DiscountRate:      0.06,
	}
	cfg := filepath.Join(t.TempDir(), "reserves.yaml")
	basis := lifeBasisFile(t, projection.ProductWholeLife, cso80, fmt.Sprint(rate), "net_level", "timing: terminal_interpolated")
	if err := os.WriteFile(cfg, []byte("method: us_stat\nvaluation_basis: "+basis+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rb, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name       string
		sex        assumptions.Sex
		age, pay   int
		issue      string
		face, prem float64
	}{
		{"life pay M45", assumptions.Male, 45, 55, "2014-03-01", 100000, 2100},
		{"20 pay F35", assumptions.Female, 35, 20, "2019-08-01", 50000, 900},
		{"10 pay M60", assumptions.Male, 60, 10, "2023-01-01", 25000, 1900},
	} {
		t.Run(c.name, func(t *testing.T) {
			mp := projection.ModelPoint{ID: "nl", Sex: c.sex, IssueAge: c.age, IssueDate: date(t, c.issue), Face: c.face,
				PolicyCount: 10, PremiumMode: projection.Annual, PayYears: c.pay, ModalPremium: c.prem}
			const months = 240
			e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductWholeLife, HorizonMonths: months,
				ValuationDate: date(t, "2026-01-31")})
			if err != nil {
				t.Fatal(err)
			}
			e.SetReserveBasis(rb.ForProduct(projection.ProductWholeLife).ReserveBasis)
			r, err := e.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			// The hand-built net level reserve per 1,000, by policy year end.
			block, err := tbl.For("", mp.TableKey())
			if err != nil {
				t.Fatal(err)
			}
			n := block.LastAttainableAge(c.age) - c.age + 1
			q := make([]float64, n)
			for y := range q {
				q[y] = block.Qx(c.age, y+1)
			}
			q[n-1] = 1
			v := 1 / (1 + rate)
			ins := func(s int) float64 { // A at duration s: 1,000 at the end of the year of death
				a, p := 0.0, 1.0
				for k := s; k < n; k++ {
					a += p * q[k] * math.Pow(v, float64(k-s+1))
					p *= 1 - q[k]
				}
				return 1000 * a
			}
			ann := func(s int) float64 { // ä at duration s, to the end of the premium period
				a, p := 0.0, 1.0
				for k := s; k < min(c.pay, n); k++ {
					a += p * math.Pow(v, float64(k-s))
					p *= 1 - q[k]
				}
				return a
			}
			P := ins(0) / ann(0)
			V := make([]float64, n+1)
			for s := 0; s < n; s++ {
				V[s] = max(ins(s)-P*ann(s), 0)
			}
			V[n] = 1000 // past the table's end a death is certain
			start := r.Summary.ModelPoint.DurationMonths
			checked := 0
			for m := range months - 1 {
				k := start + m + 1 // the policy month the month-end closes
				if k >= 12*n {
					break
				}
				y := (k + 11) / 12
				s := float64(k-12*(y-1)) / 12
				want := ((1-s)*V[y-1] + s*V[y]) * c.face / 1000 * r.Flows.InForce[m+1]
				got := r.Flows.Reserves[m]
				if math.Abs(got-want) > 1e-9*math.Max(1, math.Abs(want)) {
					t.Fatalf("month-end %d (policy month %d): reserve %.10f, hand-built net level %.10f", m, k, got, want)
				}
				checked++
			}
			if checked < 100 {
				t.Fatalf("only %d month-ends compared", checked)
			}
		})
	}
}
