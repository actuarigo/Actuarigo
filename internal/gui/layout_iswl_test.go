package gui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// ISWL's COI and charges are on COI and charges, its surrender value and
// excess interest under Product features.
func TestISWLLayoutSections(t *testing.T) {
	l := layoutFor(projection.ProductISWL)
	if l != &iswlLayout {
		t.Fatal("ISWL is drawn by the fallback")
	}
	for _, k := range []string{"interest_sensitive_whole_life.coi.table", "interest_sensitive_whole_life.coi.scalar", "interest_sensitive_whole_life.premium_load_by_policy_year",
		"interest_sensitive_whole_life.policy_fee_monthly", "interest_sensitive_whole_life.pct_of_fund_annual"} {
		if g := l.sectionOf(k); g != "COI and charges" {
			t.Errorf("%s is in %q, want COI and charges", k, g)
		}
	}
	for k, want := range map[string]string{"interest_sensitive_whole_life.market_value_adjustment": "Product features", "policy_loans.charged_rate": "Loans",
		"interest_sensitive_whole_life.surrender_charge_by_policy_year": "Product features", "interest_sensitive_whole_life.increase": "Product features",
		"interest_sensitive_whole_life.conversion": "Modeling",
		"riders": "Riders", "lapse.rates_by_policy_year": "Lapse", "commissions.upfront_pct_of_premium": "Commissions",
		"lapse_at_horizon": "Modeling", "interest_sensitive_whole_life.accumulation_rate": "Crediting rates",
		"interest_sensitive_whole_life.guaranteed_rate": "Crediting rates"} {
		if g := l.sectionOf(k); g != want {
			t.Errorf("%s is in %q, want %s", k, g, want)
		}
	}
}

// Excess interest is a pick on the page over increase's values; the PUA
// purchase table is required only while it buys paid-up additions
// (a field left out reads its default, paid_up_additions).
func TestISWLExcessInterest(t *testing.T) {
	var opts []string
	iswlLayout.walk(func(it layoutItem, _ string) {
		if it.Key == "interest_sensitive_whole_life.increase" {
			for _, o := range it.Options {
				opts = append(opts, o.Value)
			}
		}
	})
	if !slices.Equal(opts, []string{"paid_up_additions", "credited_to_fund"}) {
		t.Errorf("excess interest offers %v", opts)
	}

	td := t.TempDir()
	s := &Server{}
	path := filepath.Join(td, "iswl.yaml")
	d := apiGetDoc(t, s, docLiability, path, projection.ProductISWL)
	// The PUA purchase table is never needed: blank, 1 per 1 (UI02_2a).
	if len(d.Errors) != 0 {
		t.Errorf("a new ISWL lists %v", d.Errors)
	}

	// Saved with the pick, the file holds it and reopens on it.
	req := reqFrom(withPath(d, path), projection.ProductISWL)
	req.Draft = true
	req.Values["interest_sensitive_whole_life.increase"] = "credited_to_fund"
	if r := apiSaveDoc(t, s, req); r["saved"] != true {
		t.Fatalf("not saved: %v", r["errors"])
	}
	if v, _ := lookup(parsedDoc(readFile(t, path)), "interest_sensitive_whole_life.increase"); v != "credited_to_fund" {
		t.Errorf("the file's increase is %v:\n%s", v, readFile(t, path))
	}
	again := apiGetDoc(t, s, docLiability, path, projection.ProductISWL)
	if !valueHolds(valueIs("interest_sensitive_whole_life.increase", "credited_to_fund"), again.Values) {
		t.Errorf("reopened, the answer is not credited to the fund: %v", again.Values["interest_sensitive_whole_life.increase"])
	}
	if len(again.Errors) != 0 {
		t.Errorf("credited to the fund, the page lists %v", again.Errors)
	}
}

// A new ISWL holds none of its required inputs: no made-up COI, charges or
// rates.
func TestBlankISWLHoldsNoValues(t *testing.T) {
	td := t.TempDir()
	s := &Server{}
	path := filepath.Join(td, "iswl.yaml")
	d := apiGetDoc(t, s, docLiability, path, projection.ProductISWL)
	req := reqFrom(withPath(d, path), projection.ProductISWL)
	req.Draft = true
	if r := apiSaveDoc(t, s, req); r["saved"] != true {
		t.Fatalf("not saved: %v", r["errors"])
	}
	doc := parsedDoc(readFile(t, path))
	for _, k := range blankKeys(projection.ProductISWL) {
		if v, ok := lookup(doc, k); ok {
			t.Errorf("a new ISWL writes %s: %v", k, v)
		}
	}
	again := apiGetDoc(t, s, docLiability, path, projection.ProductISWL)
	if len(again.Errors) != 0 {
		t.Errorf("reopened, a blank ISWL lists %v", again.Errors)
	}
}

// UL's and IUL's COI addition is ISWL's row (DC2h item 3): an annual
// decimal rate per 1 of net amount at risk, as the loaders read it, never
// per 1,000; the flat extra stays per 1,000.
func TestULCOIAdditionAnnualDecimalRate(t *testing.T) {
	for _, p := range []string{"universal_life.", iulPrefix} {
		var add, flat layoutItem
		for _, b := range ulChargesSection(p) {
			for _, it := range b.Items {
				switch it.Key {
				case p + "coi.additive":
					add = it
				case p + "coi.flat_extra":
					flat = it
				}
			}
		}
		if want := coiAdditiveItem("interest_sensitive_whole_life.coi.additive"); add.Unit != want.Unit || add.Help != want.Help || add.Label != want.Label {
			t.Errorf("%scoi.additive: %q %q, want ISWL's %q %q", p, add.Unit, add.Help, want.Unit, want.Help)
		}
		if flat.Unit != "per 1,000 / yr" {
			t.Errorf("%scoi.flat_extra unit %q, want per 1,000 / yr", p, flat.Unit)
		}
	}
}

// The editor stores an annual decimal rate without a display-unit conversion.
func TestISWLCOIAnnualDecimalRate(t *testing.T) {
	const key = "interest_sensitive_whole_life.coi.additive"
	var help string
	iswlLayout.walk(func(it layoutItem, _ string) {
		if it.Key == key {
			help = it.Help
		}
		if it.Key == key && it.Unit != "annual decimal rate" {
			t.Errorf("COI addition unit = %q, want annual decimal rate", it.Unit)
		}
	})

	if !strings.Contains(help, "0.5 per 1,000 per year is entered as 0.0005") {
		t.Errorf("missing concrete decimal-rate example: %s", help)
	}
	s := &Server{}
	path := filepath.Join(t.TempDir(), "iswl.yaml")
	for _, rate := range []float64{0.0005, 0.5, 0.0005} {
		d := apiGetDoc(t, s, docLiability, path, projection.ProductISWL)
		req := reqFrom(withPath(d, path), projection.ProductISWL)
		req.Draft = true
		req.Values[key] = []any{map[string]any{"when": map[string]any{}, "value": rate}}
		if r := apiSaveDoc(t, s, req); r["saved"] != true {
			t.Fatalf("not saved: %v", r["errors"])
		}
		again := apiGetDoc(t, s, docLiability, path, projection.ProductISWL)
		if got := again.Values[key]; one(t, got) != rate {
			t.Errorf("saved %v, reloaded %v", rate, got)
		}
	}
}
