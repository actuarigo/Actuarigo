package gui

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// Whole life has a layout of its own (SPEC_38c): the traditional life
// page preneed shares (wholeLifeBlocks), every key it takes placed once or
// listed as not on the page (TestLayoutsPlaceEveryKey).
func TestWholeLifeLayout(t *testing.T) {
	l, ok := productLayouts[projection.ProductWholeLife]
	if !ok || slices.Contains(fallbackProducts, projection.ProductWholeLife) {
		t.Fatal("whole life is drawn by the fallback")
	}
	var titles []string
	for _, g := range l.Sections {
		titles = append(titles, g.Title)
	}
	if want := []string{"Policies", "Current balances", "Product features", "Premiums", "Dividends", "Mortality", "Lapse", "Loans", "Commissions", "Expenses", "Riders", "Reinsurance", "Valuation settings", "Modeling"}; !slices.Equal(titles, want) {
		t.Errorf("sections %v, want %v", titles, want)
	}
	// The face is on Current balances (CB1).
	benefits := l.Sections[2].Blocks[0]
	if benefits.Heading != "Benefits and maturity" || benefits.Items[0].Feature != "death_benefit_options" ||
		benefits.Items[1].Key != "maturity_age" || !benefits.Items[1].BlankStart {
		t.Errorf("Benefits and maturity: %+v", benefits)
	}
	for key, want := range map[string]string{
		"premium.type": "Premiums", "death_benefit": "Product features", "cash_values": "Product features", "eti_election": "Product features",
		"eti_amount": "Product features", "commissions.upfront_pct_of_premium": "Commissions", "commissions.chargebacks.base": "Commissions",
		"dividends.method": "Dividends", "dividends.bonus.kind": "Dividends", "dividends.interest_adjustment.scale_rate": "Dividends",
		"policy_loans.charged_rate": "Loans", "riders": "Riders", "limited_death_benefit": "Product features",
		"mortality.table": "Mortality", "paid_up_lapse.rates_by_policy_year": "Lapse", "expenses.per_policy_annual": "Expenses", "expenses.premium_tax": "Premiums",
		"discount_rate": "Modeling", "lapse.on_due_date": "Lapse", "lapse_at_horizon": "Modeling",
	} {
		if got := l.sectionOf(key); got != want {
			t.Errorf("%s is in %q, want %q", key, got, want)
		}
	}
	var blank []string
	l.walk(func(it layoutItem, chunk string) {
		if it.BlankStart && chunk == "" {
			blank = append(blank, it.Key)
		}
	})
	if want := []string{"maturity_age", "eti_mortality_scalar", "premium.policy_fee_annual", "expenses.premium_tax", "mortality.table", "mortality.additive", "accidental_death_share", "lapse.rates_by_policy_year", "lapse.scalar", "lapse.additive", "paid_up_lapse.scalar", "paid_up_lapse.additive"}; !slices.Equal(blank, want) {
		t.Errorf("starting blank: %v, want %v", blank, want)
	}
	if got := l.labelOf("lapse.rates_by_policy_year"); got != "Lapse rate, by policy year" {
		t.Errorf("the lapse rates read %q", got)
	}
}

// Whole life's and preneed's pages have the same sections and switches.
func TestWholeLifeSectionsArePreneeds(t *testing.T) {
	ids := func(l *pageLayout) []string {
		var out []string
		for _, s := range l.Sections {
			out = append(out, s.ID+"/"+s.Switch)
		}
		return out
	}
	if a, b := ids(&wholeLifeLayout), ids(layoutFor(projection.ProductPreneed)); !reflect.DeepEqual(a, b) {
		t.Errorf("whole life %v, preneed %v", a, b)
	}
}

// A new whole life's file holds no maturity age, mortality table or lapse
// rates: the maturity age is listed as still needed, by its name on the
// page; a blank mortality table and lapse rates are none (SPEC_E1b).
func TestBlankWholeLifeHoldsNoValues(t *testing.T) {
	s := &Server{}
	p := projection.ProductWholeLife
	path := filepath.Join(t.TempDir(), "wl.yaml")
	d := apiGetDoc(t, s, docLiability, path, p)
	req := reqFrom(withPath(d, path), p)
	req.Draft = true
	if r := apiSaveDoc(t, s, req); r["saved"] != true {
		t.Fatalf("not saved: %v", r["errors"])
	}
	raw := readFile(t, path)
	doc := parsedDoc(raw)
	for _, k := range []string{"maturity_age", "mortality.table", "lapse.rates_by_policy_year", "dividends", "policy_loans", "death_benefit", "cash_values"} {
		if v, ok := lookup(doc, k); ok {
			t.Errorf("a new whole life writes %s: %v", k, v)
		}
	}
	// Nothing is listed: a blank maturity age is none (UI02_2a).
	again := apiGetDoc(t, s, docLiability, path, p)
	if len(again.Errors) != 0 {
		t.Errorf("a new whole life lists %v:\n%s", again.Errors, raw)
	}
}
