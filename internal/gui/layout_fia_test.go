package gui

import (
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// The FIA has its own page (SPEC_38i): every key it takes is placed by its
// layout (TestLayoutsPlaceEveryKey), in the group the spec gives it, and
// a new FIA requires the contract terms, a strategy, the mortality table
// and the surrender rates.
func TestFIALayoutCoverage(t *testing.T) {
	l := layoutFor(projection.ProductFIA)
	if l != &fiaLayout {
		t.Fatal("the FIA is drawn by the fallback")
	}
	for key, group := range map[string]string{
		"fixed_indexed_annuity.contract.surrender_charge_by_policy_year": "Product features",
		"fixed_indexed_annuity.rider_fee_pct_of_av":                      "Fees",
		"maturity_age":                                                     "Fees",
		"premium.bonus_by_policy_year":                                     "Premiums",
		"fixed_indexed_annuity.premium_type":                               "Premiums",
		"fixed_indexed_annuity.strategies":                                 "Index strategies",
		"commissions.items":                                                "Commissions",
		"fixed_indexed_annuity.contract.glwb":                              "Riders",
		"fixed_indexed_annuity.contract.minimum_cash_value.rate":           "Product features", // What a surrender pays (SPEC_V7)
		"fixed_indexed_annuity.contract.partial_withdrawal_by_policy_year": "Partial withdrawals",
		"fixed_indexed_annuity.contract.annuitization_rate":                "Annuitization",
		"fixed_indexed_annuity.default_premium_allocation":                 "Index strategies",
		"fixed_indexed_annuity.hedge.cash_flows":                           "Index strategies",
		"fixed_indexed_annuity.hedge.term_in_progress_payoff":              "Index strategies",
		"lapse.dynamic":                                                    "Surrenders",
		"expenses.items":                                                   "Expenses",
		"lapse_at_horizon":                                                 "Modeling",
	} {
		if got := l.sectionOf(key); got != group {
			t.Errorf("%s is in %q, want %q", key, got, group)
		}
	}
	// A new FIA starts these blank (nothing is required, UI02_2a); the free
	// amount and its full-surrender switch show the loader's defaults.
	want := []string{"fixed_indexed_annuity.contract.surrender_charge_by_policy_year", "fixed_indexed_annuity.strategies",
		"fixed_indexed_annuity.contract.policy_fee", "maturity_age"}
	td := t.TempDir()
	d := apiGetDoc(t, &Server{}, docLiability, filepath.Join(td, "fia.yaml"), projection.ProductFIA)
	if len(d.Errors) != 0 {
		t.Errorf("a new FIA lists %v", d.Errors)
	}
	for _, k := range append(want, "mortality.table", "lapse.rates_by_policy_year") { // the experience items start blank too
		if d.Values[k] != nil {
			t.Errorf("a new FIA holds %s: %v", k, d.Values[k])
		}
	}
}

// The FIA's premium type is a pick on Premiums (no setup card), and a new
// FIA saved with flexible premiums keeps it.
func TestFIAPremiumType(t *testing.T) {
	var pick bool
	fiaLayout.walk(func(it layoutItem, _ string) {
		if it.Key == "fixed_indexed_annuity.premium_type" && it.Pick {
			pick = true
		}
	})
	if !pick {
		t.Error("the premium type is not a pick on the page")
	}
	writes := map[string]any{"ongoing": "flexible"}
	td := t.TempDir()
	s := &Server{}
	path := filepath.Join(td, "fia.yaml")
	d := apiGetDoc(t, s, docLiability, path, projection.ProductFIA)
	d.Values["fixed_indexed_annuity.premium_type"] = writes["ongoing"]
	req := reqFrom(withPath(d, path), projection.ProductFIA)
	req.Draft = true
	if r := apiSaveDoc(t, s, req); r["saved"] != true {
		t.Fatalf("not saved: %v", r["errors"])
	}
	if v, _ := lookup(parsedDoc(readFile(t, path)), "fixed_indexed_annuity.premium_type"); v != "flexible" {
		t.Errorf("saved, premium_type is %v, want flexible:\n%s", v, readFile(t, path))
	}
}

// A new FIA's file holds no contract terms, strategies or lapse values, nor
// the 9% to 3% surrender charges.
func TestBlankFIAHoldsNoValues(t *testing.T) {
	td := t.TempDir()
	s := &Server{}
	path := filepath.Join(td, "fia.yaml")
	d := apiGetDoc(t, s, docLiability, path, projection.ProductFIA)
	req := reqFrom(withPath(d, path), projection.ProductFIA)
	req.Draft = true
	if r := apiSaveDoc(t, s, req); r["saved"] != true {
		t.Fatalf("not saved: %v", r["errors"])
	}
	doc := parsedDoc(readFile(t, path))
	for _, k := range blankKeys(projection.ProductFIA) {
		if v, ok := lookup(doc, k); ok {
			t.Errorf("a new FIA writes %s: %v", k, v)
		}
	}
	for _, k := range []string{"fixed_indexed_annuity.contract.minimum_cash_value", "fixed_indexed_annuity.contract.glwb"} {
		if v, ok := lookup(doc, k); ok {
			t.Errorf("a new FIA writes %s: %v", k, v)
		}
	}
	again := apiGetDoc(t, s, docLiability, path, projection.ProductFIA)
	for _, k := range blankKeys(projection.ProductFIA) {
		if again.Values[k] != nil {
			t.Errorf("reopened, %s holds %v, want blank", k, again.Values[k])
		}
	}
	if len(again.Errors) != 0 {
		t.Errorf("reopened, a blank FIA lists %v", again.Errors)
	}
}
