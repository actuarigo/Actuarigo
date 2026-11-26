package assets

import (
	"math"
	"strings"
	"testing"
)

func TestDefaultScalarByProjectionYear(t *testing.T) {
	run := func(method string, scalars []float64) *Result {
		c := load(t)
		c.InvestmentExpense, c.DefaultRate, c.DefaultMethod, c.DefaultScalars = 0, 0.02, method, scalars
		c.Bonds = c.Bonds[1:2] // B2, maturing in 2036
		return project(t, c, nil)
	}
	base := run(DefaultParDecrement, nil)
	// [1, 2, 1]: year 2's rate doubled. Under par decrement the year's
	// write-off is 1 − (1 − 2 × 2%) = 4% of par, twice year 1's 2%.
	r := run(DefaultParDecrement, []float64{1, 2, 1})
	if !same(r.Par[:12], base.Par[:12]) {
		t.Fatal("year 1 moved")
	}
	y1 := 1 - r.Par[11]/r.OpeningPar
	y2 := 1 - r.Par[23]/r.Par[11]
	if !near(y1, 0.02, 1e-12) || !near(y2, 0.04, 1e-12) {
		t.Fatalf("par written off: year 1 %v, year 2 %v; want 2%% and 4%%", y1, y2)
	}
	// Year 3 on carries the last value (1): back to 2%.
	if y3 := 1 - r.Par[35]/r.Par[23]; !near(y3, 0.02, 1e-12) {
		t.Fatalf("year 3 %v", y3)
	}
	// Both methods still give the same expected cash, month by month.
	h := run(DefaultHaircut, []float64{1, 2.5, 2.5, 1})
	p := run(DefaultParDecrement, []float64{1, 2.5, 2.5, 1})
	for k := range h.Coupons {
		if !near(h.Coupons[k]+h.Principal[k], p.Coupons[k]+p.Principal[k], 1e-9) {
			t.Fatalf("month %d: haircut cash %v, par decrement %v", k+1, h.Coupons[k]+h.Principal[k], p.Coupons[k]+p.Principal[k])
		}
	}
	// Loading [1] (every value 1) is no scalar at all.
	c := loadWith(t, "defaults: {rate: 0.002, method: haircut, scalar_by_projection_year: [1, 1]}\n")
	if c.DefaultScalars != nil {
		t.Fatalf("scalars %v", c.DefaultScalars)
	}
	c = loadWith(t, "defaults: {rate: 0.002, method: haircut, scalar_by_projection_year: [1, 2.5]}\n")
	if len(c.DefaultScalars) != 2 {
		t.Fatalf("scalars %v", c.DefaultScalars)
	}
	for _, bad := range []string{"[-1]", "[]"} {
		if _, err := loadWithErr(t, "defaults: {rate: 0.002, method: haircut, scalar_by_projection_year: "+bad+"}\n"); err == nil || !strings.Contains(err.Error(), "scalar_by_projection_year") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestDefaultScalarOnExternals(t *testing.T) {
	c, err := LoadConfig("../testdata/assets/assets_external.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var pp *Bond
	for i := range c.Bonds {
		if c.Bonds[i].ID == "PP1" {
			pp = &c.Bonds[i]
		}
	}
	if pp == nil || !pp.ext.ApplyDefaults {
		t.Fatal("no PP1 with apply_defaults")
	}
	c.Bonds = []Bond{*pp}
	c.InvestmentExpense, c.DefaultScalars = 0, []float64{3}
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 60, Strategy: NoTrades{}})
	if err != nil {
		t.Fatal(err)
	}
	q := 1 - math.Pow(1-3*c.annualDefault(pp), 1.0/12)
	for k := 0; k < 60; k++ {
		f := pp.ext.flows
		if want := (f.Interest[k] + f.Principal[k]) * math.Pow(1-q, float64(k+1)); !near(r.Coupons[k]+r.Principal[k], want, 1e-9) {
			t.Fatalf("month %d: cash %v, want %v", k+1, r.Coupons[k]+r.Principal[k], want)
		}
	}
}
