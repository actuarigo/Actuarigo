package assets

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestForbidNotEligiblePurchases (LIM-EBS-004, owner 2026-12-02 group 28):
// under forbid: not_eligible_purchases, what the strategy gives a template
// marked not eligible stays in cash, and the overlay says so once. The
// bond pays 1,000 at month 1; half is meant for an eligible template and
// half for one marked not eligible.
func TestForbidNotEligiblePurchases(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("holdings.csv", holdingsHead+"Z1,,fixed,1000,1000,1000,0,1,2026-02-28,,,,,,,\n")
	write("assets.yaml", "inforce: holdings.csv\nvaluation_date: \"2026-01-31\"\ninvestment_expense: 0\n"+
		"defaults: {rate: 0, method: par_decrement}\nratings: {scheme: letters}\ntemplates:\n"+
		"  - {name: ok, term_years: 5, frequency: 2, rating: A, spread: 0.01}\n"+
		"  - {name: bad, term_years: 5, frequency: 2, rating: A, spread: 0.01, sba_category: not_eligible}\n"+
		"strategy: {kind: invest_new_money, weights: {ok: 0.5, bad: 0.5}, shortfall: sell_pro_rata}\n"+
		"cash: {rate: 0, borrowing_rate: 0}\n")
	c, err := legacyPool(filepath.Join(dir, "assets.yaml"), LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	o := Options{ValuationDate: c.ValuationDate, Months: 3, LiabilityCashFlow: make([]float64, 3), MarketValues: true}
	plain, err := Project(c, o)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(plain.Purchases[0]-1000) > 1e-6 {
		t.Fatalf("control: purchases %v, want 1,000 split over both templates", plain.Purchases[0])
	}
	ov, err := LoadOverlay(writeOverlay(t, t.TempDir(), "forbid: [not_eligible_purchases]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !ov.HasNotes() {
		t.Error("the overlay carries a note, but HasNotes is false")
	}
	held, err := ov.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Project(held, o)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(r.Purchases[0]-500) > 1e-6 || math.Abs(r.Cash[0]-500) > 1e-6 {
		t.Errorf("purchases %v and cash %v at month 1, want 500 bought and 500 held in cash", r.Purchases[0], r.Cash[0])
	}
	note := "reinvestment is held in cash where the strategy buys assets marked not eligible (bad)"
	n := 0
	for _, w := range held.Warnings {
		if w == note {
			n++
		}
	}
	if n != 1 || slices.Contains(c.Warnings, note) {
		t.Errorf("want the note once on the overlaid config only: %q", held.Warnings)
	}
}
