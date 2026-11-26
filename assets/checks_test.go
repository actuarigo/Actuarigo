package assets

import (
	"strings"
	"testing"
)

// A holdings row's ranges print the value (key = value tail), and its enums
// are trimmed and case-insensitive.
func TestBondRowChecks(t *testing.T) {
	const head = "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,accrued_interest,source,asset_class,rating\n"
	for row, want := range map[string]string{
		"A,fixed,0,1000,1000,0.05,2,2031-03-15,,,,,,\n":        "par = 0 must be positive",
		"A,fixed,1000,-1,1000,0.05,2,2031-03-15,,,,,,\n":       "book_value = -1 must be positive",
		"A,fixed,1000,1000,0,0.05,2,2031-03-15,,,,,,\n":        "market_value = 0 must be positive",
		"A,fixed,1000,1000,1000,0.05,2,2031-03-15,,,-2,,,\n":   "accrued_interest = -2 must not be negative",
		"A,fixed,1000,1000,1000,0.05,2,2031-03-15,,,NaN,,,\n":  `accrued_interest "NaN" is not a finite number`,
		"A,zero,1000,1000,1000,0.05,2,2031-03-15,,,,,,\n":      `coupon_type "zero" must be fixed or float`,
		"A,fixed,1000,1000,1000,0.05,2,2031-03-15,,,,loan,,\n": `source "loan" must be bond or external`,
	} {
		_, err := ReadBonds(strings.NewReader(head + row))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", row, err, want)
		}
	}
	bs, err := ReadBonds(strings.NewReader(head + "A, Fixed ,1000,1000,1000,0.05,2,2031-03-15,,,,BOND,Corporate,aa\n"))
	if err != nil {
		t.Fatal(err)
	}
	if b := bs[0]; b.Floating || b.AssetClass != "corporate" {
		t.Errorf("got floating %v, class %q", b.Floating, b.AssetClass)
	}
	if r, err := checkRating(RatingsLetters, " bbb "); err != nil || r != "BBB" {
		t.Errorf("rating: got %q, %v; want BBB", r, err)
	}
}
