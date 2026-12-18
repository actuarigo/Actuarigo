package projection

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/layout"
)

func TestCoverageMonths(t *testing.T) {
	cases := []struct {
		years, toAge, want int
	}{
		{0, 0, -1},    // whole life
		{10, 0, 120},  // 10-year term
		{0, 65, 180},  // term to 65 from issue age 50
		{20, 65, 180}, // the earlier end wins
		{10, 65, 120},
	}
	for _, c := range cases {
		mp := ModelPoint{IssueAge: 50, Traditional: TraditionalTerms{CoverageYears: c.years, CoverageToAge: c.toAge}}
		if got := mp.CoverageMonths(); got != c.want {
			t.Errorf("years %d to age %d: %d months, want %d", c.years, c.toAge, got, c.want)
		}
		if mp.WholeLife() != (c.want < 0) {
			t.Errorf("years %d to age %d: WholeLife %v", c.years, c.toAge, mp.WholeLife())
		}
	}
}

func TestCoverageValidation(t *testing.T) {
	base := ModelPoint{ID: "a", IssueAge: 50, Face: 1000, PolicyCount: 1, PremiumMode: Annual, PayYears: 10, ModalPremium: 30}
	cases := map[string]struct {
		edit    func(*ModelPoint)
		wantErr string
	}{
		"to age at issue age": {func(m *ModelPoint) { m.Traditional.CoverageToAge = 50 }, "coverage_to_age"},
		"negative years":      {func(m *ModelPoint) { m.Traditional.CoverageYears = -1 }, "coverage_years"},
		"pay past cover":      {func(m *ModelPoint) { m.Traditional.CoverageYears = 5 }, "pay_years"},
		"pay past to age":     {func(m *ModelPoint) { m.Traditional.CoverageToAge = 55 }, "pay_years"},
	}
	for name, c := range cases {
		mp := base
		c.edit(&mp)
		if err := mp.Validate(); err == nil || !strings.Contains(err.Error(), c.wantErr) {
			t.Errorf("%s: err = %v, want mention of %q", name, err, c.wantErr)
		}
	}
	mp := base
	mp.Traditional.CoverageYears = 10
	if err := mp.Validate(); err != nil {
		t.Fatalf("pay period equal to cover rejected: %v", err)
	}
}

// A term policy follows the whole life policy month for month until its cover
// ends, then every survivor expires and nothing more is paid.
func TestTermExpiry(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	b.DiscountRate = 0.05
	wl := ModelPoint{ID: "wl", IssueAge: 50, Face: 1000, PolicyCount: 1, PremiumMode: Annual, PayYears: 10, ModalPremium: 30, DurationMonths: 24}
	term := wl
	term.ID, term.Traditional.CoverageYears = "term", 10
	cfg := Config{Product: ProductTerm, HorizonMonths: 240}
	rw, err := Project(wl, b, Config{Product: ProductWholeLife, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	rt, err := Project(term, b, cfg)
	if err != nil {
		t.Fatal(err)
	}
	const last = 120 - 24 - 1 // projection month in which cover ends
	w, c := rw.Flows, rt.Flows
	pvDB := 0.0
	for m := 0; m <= last; m++ {
		if c.InForce[m] != w.InForce[m] || c.Deaths[m] != w.Deaths[m] || c.DeathBenefits[m] != w.DeathBenefits[m] || c.Premiums[m] != w.Premiums[m] {
			t.Fatalf("month %d differs from whole life before expiry", m)
		}
		if m < last && c.Expiries[m] != 0 {
			t.Fatalf("month %d: expiries %v before the end of cover", m, c.Expiries[m])
		}
		pvDB += w.DeathBenefits[m] * w.Discount[m]
	}
	if c.Expiries[last] != w.InForce[last+1] || c.Expiries[last] <= 0 {
		t.Fatalf("expiries %v, want the survivors %v", c.Expiries[last], w.InForce[last+1])
	}
	for m := last + 1; m < c.Len(); m++ {
		if c.InForce[m] != 0 || c.Deaths[m] != 0 || c.DeathBenefits[m] != 0 || c.Expenses[m] != 0 || c.Expiries[m] != 0 {
			t.Fatalf("month %d: activity after cover ended", m)
		}
	}
	if rt.EndInForce != 0 || math.Abs(rt.PV.DeathBenefits-pvDB) > 1e-12 {
		t.Fatalf("end in force %v, PV death benefits %v want %v", rt.EndInForce, rt.PV.DeathBenefits, pvDB)
	}
	for m := range w.Expiries {
		if w.Expiries[m] != 0 {
			t.Fatal("whole life should never expire")
		}
	}
}

func TestCoverEndedBeforeStart(t *testing.T) {
	b := basisWith(flatTable(t, 0.01))
	mp := ModelPoint{ID: "old", IssueAge: 50, Face: 1000, PolicyCount: 1, DurationMonths: 120, Traditional: TraditionalTerms{CoverageYears: 10}}
	if _, err := Project(mp, b, Config{Product: ProductTerm, HorizonMonths: 12}); err == nil || !strings.HasSuffix(err.Error(), "old: cover ended at the valuation date") {
		t.Fatalf("err = %v, want cover ended at the valuation date", err)
	}
	mp.DurationMonths = 123
	if _, err := Project(mp, b, Config{Product: ProductTerm, HorizonMonths: 12}); err == nil || !strings.HasSuffix(err.Error(), "old: cover ended 3 months before the projection start") {
		t.Fatalf("err = %v, want cover ended 3 months before", err)
	}
}

func TestCoverageFieldsRead(t *testing.T) {
	fields := minimalFields + "  coverage_years:  {position: 7}\n  coverage_to_age: {position: 8}\n"
	layout := writeTemp(t, "l.yaml", "name: cover test\nfile: {type: delimited, delimiter: pipe, header: false}\n"+fields)
	data := "P1|1|55|20200315|2.5|1800|10|\nP2|2|40|20251201|1|900||65\nP3|1|40|20251201|1|900||\n"
	l, err := LoadInforceLayout(layout)
	if err != nil {
		t.Fatal(err)
	}
	// A term record with no cover end runs to age 121 (its blank, UI02_2a);
	// a whole life record with one is refused (WL B5), and without one it
	// has none.
	if mps, err := ReadInforce(strings.NewReader(data), l, ProductTerm); err != nil || mps[2].Traditional.CoverageToAge != 121 {
		t.Fatalf("term with no cover end: err %v", err)
	}
	_, err = ReadInforce(strings.NewReader(data), l, ProductWholeLife)
	for _, want := range []string{"P1: product whole_life has no cover end: coverage_years is for term", "P2: product whole_life has no cover end: coverage_to_age is for term"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("whole life with a cover end: err %v, want %q", err, want)
		}
	}
	terms, _, _ := strings.Cut(data, "P3")
	mps, err := ReadInforce(strings.NewReader(terms), l, ProductTerm)
	if err != nil {
		t.Fatal(err)
	}
	got := [][2]int{}
	for _, m := range mps {
		got = append(got, [2]int{m.Traditional.CoverageYears, m.Traditional.CoverageToAge})
	}
	if want := [][2]int{{10, 0}, {0, 65}}; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("coverage %v, want %v", got, want)
	}
	if mps[0].CoverageMonths() != 120 || mps[1].CoverageMonths() != 300 {
		t.Fatal("coverage months wrong")
	}
	wl, err := ReadInforce(strings.NewReader("P3|1|40|20251201|1|900||\n"), l, ProductWholeLife)
	if err != nil || len(wl) != 1 || !wl[0].WholeLife() {
		t.Fatalf("whole life: %v, %v", wl, err)
	}
}

// One year of premiums on a periodic mode is refused on a traditional
// line, naming both fields; single premium and pay_years above 1 load.
func TestOnePayYearModeRefused(t *testing.T) {
	fields := strings.Replace(strings.Replace(minimalFields, "premium_mode:  {value: single}", "premium_mode:  {position: 7}", 1),
		"pay_years:     {value: 1}", "pay_years:     {position: 8}", 1) + "  coverage_years: {value: 10}\n"
	path := writeTemp(t, "l.yaml", "name: pay test\nfile: {type: delimited, delimiter: pipe, header: false}\n"+fields)
	l, err := LoadInforceLayout(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = ReadInforce(strings.NewReader("P1|1|45|20200315|500|1800|annual|1\n"), l, ProductTerm)
	if err == nil || !strings.Contains(err.Error(), "premium_mode annual with pay_years 1") {
		t.Fatalf("err = %v, want the one-pay-year refusal", err)
	}
	if f := layout.ErrFields(err); !slices.Equal(f, []string{"pay_years", "premium_mode"}) {
		t.Errorf("fields %v, want pay_years and premium_mode", f)
	}
	if _, err := ReadInforce(strings.NewReader("P1|1|45|20200315|500|1800|single|1\nP2|1|45|20200315|500|1800|annual|2\n"), l, ProductTerm); err != nil {
		t.Fatalf("single premium and two pay years: %v", err)
	}
}

func TestDefaultCoverageGrouping(t *testing.T) {
	fields := minimalFields + "  coverage_to_age: {position: 7}\n"
	path := writeTemp(t, "l.yaml", "name: cover test\nfile: {type: delimited, delimiter: pipe, header: false}\n"+fields)
	layout, err := LoadInforceLayout(path)
	if err != nil {
		t.Fatal(err)
	}
	data := "blank|1|40|20251201|10|900|\nexplicit|1|40|20251201|10|900|121\n"
	for _, product := range []string{ProductTerm, ProductEndowment} {
		points, err := ReadInforce(strings.NewReader(data), layout, product)
		if err != nil {
			t.Fatal(err)
		}
		e, err := NewEngine(basisWith(flatTable(t, 0.01)), Config{Product: product, HorizonMonths: 12})
		if err != nil {
			t.Fatal(err)
		}
		blank, err := e.keyOf(&points[0])
		if err != nil {
			t.Fatal(err)
		}
		explicit, err := e.keyOf(&points[1])
		if err != nil {
			t.Fatal(err)
		}
		if got, want := blank != explicit, product == ProductTerm; got != want {
			t.Errorf("%s grouping distinguishes inferred and stated expiry = %t, want %t", product, got, want)
		}
	}
}
