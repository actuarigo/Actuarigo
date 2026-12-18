package assets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAssetClassSums(t *testing.T) {
	c := tradingFixture(t, "cash: {rate: 0.02, minimum: 1000}\nstrategy: {kind: invest_new_money, weights: {corp_a_10y: 0.5, float_3m_5y: 0.5}, shortfall: sell_pro_rata}\n")
	c.Bonds[0].AssetClass, c.Bonds[1].AssetClass = "corporate", "treasury" // the others blank: other
	c.Templates[0].AssetClass = "corporate"
	c.Templates[2].AssetClass = "mbs"
	c.HasAssetClass = true
	liab := make([]float64, 48)
	for k := range liab {
		liab[k] = 20000 - 2000*float64(k)
	}
	r := runStrategy(t, c, 48, 5e5, liab)
	if len(r.ByClass) != len(alwaysReportedClasses) {
		t.Fatalf("classes %d", len(r.ByClass))
	}
	sum := func(k int, get func(ClassValues) []float64) float64 {
		s := 0.0
		for _, cv := range r.ByClass {
			s += get(cv)[k]
		}
		return s
	}
	for k := 0; k < r.Len(); k++ {
		if !near(sum(k, func(c ClassValues) []float64 { return c.BookValue }), r.BookValue[k], 1e-12) ||
			!near(sum(k, func(c ClassValues) []float64 { return c.MarketValue }), r.MarketValue[k], 1e-12) {
			t.Fatalf("month %d: class sums differ from the totals", k+1)
		}
	}
	opening := 0.0
	for _, cv := range r.OpeningByClass {
		opening += cv.BookValue[0]
	}
	if !near(opening, r.OpeningBookValue, 1e-12) {
		t.Fatalf("opening by class %v, total %v", opening, r.OpeningBookValue)
	}
	// The floater template's purchases are mbs here.
	if r.ByClass[5].Class != "mbs" || r.ByClass[5].BookValue[r.Len()-1] <= 0 {
		t.Fatalf("mbs %+v", r.ByClass[5].Class)
	}
	// Without classes nothing is collected.
	c.HasAssetClass = false
	if r := runStrategy(t, c, 12, 5e5, liab[:12]); r.ByClass != nil {
		t.Fatal("classes without asset_class")
	}
}

func TestAssetClassLoads(t *testing.T) {
	dir := t.TempDir()
	write := func(class string) (*Config, error) {
		os.WriteFile(filepath.Join(dir, "h.csv"), []byte("asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,asset_class\n"+
			"A,fixed,1000,1000,1000,0.05,2,2031-03-15,,,"+class+"\nB,fixed,1000,1000,1000,0.05,2,2031-03-15,,,\n"), 0o644)
		os.WriteFile(filepath.Join(dir, "a.yaml"), []byte("inforce: h.csv\nvaluation_date: \"2026-01-31\"\ninvestment_expense: 0\ndefaults: {rate: 0, method: par_decrement}\nstrategy: none\n"), 0o644)
		return legacyPool(filepath.Join(dir, "a.yaml"), LoadOptions{})
	}
	c, err := write("municipal")
	if err != nil || !c.HasAssetClass || c.Bonds[0].Class() != "municipal" || c.Bonds[1].Class() != "other" {
		t.Fatalf("%v %+v", err, c)
	}
	if c, err := write(""); err != nil || c.HasAssetClass {
		t.Fatalf("blank column: %v", err)
	}
	if _, err := write("equity"); err == nil || !strings.Contains(err.Error(), `asset_class "equity" must be treasury, agency`) {
		t.Fatalf("bad class: %v", err)
	}
	name, years, freq, rating, spread := "x", 5.0, 2, "A", 0.01
	for class, want := range map[string]string{"agency": "", "loans": `asset_class "loans"`} {
		cl := class
		tp, err := templateFile{Name: &name, TermYears: &years, Frequency: &freq, Rating: &rating, Spread: &spread, AssetClass: &cl}.build(0, RatingsLetters, nil, false, c.ValuationDate)
		if (want == "" && (err != nil || tp.AssetClass != class)) || (want != "" && (err == nil || !strings.Contains(err.Error(), want))) {
			t.Errorf("template class %s: %v", class, err)
		}
	}
}
