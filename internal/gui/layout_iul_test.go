package gui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// The IUL's page (SPEC_38g, UI01_1): its sections, Index strategies in
// place of Crediting rates and no crediting anywhere, the charge source
// last on Modeling; the secondary guarantees a sub-page of Product
// features under its own switch, Loans and Riders switchable sections.
func TestIULLayout(t *testing.T) {
	l := layoutFor(projection.ProductIUL)
	if l != &iulLayout {
		t.Fatal("the IUL is drawn by the fallback")
	}
	var titles []string
	for _, g := range l.Sections {
		titles = append(titles, g.Title)
	}
	if want := []string{"Policies", "Current balances", "Product features", "Premiums", "Fixed account", "Index strategies", "COI and charges", "Mortality", "Lapse", "Partial withdrawals", "Loans",
		"Commissions", "Expenses", "Riders", "Reinsurance", "Valuation settings", "Modeling"}; !slices.Equal(titles, want) {
		t.Errorf("sections %v, want %v", titles, want)
	}
	l.walk(func(it layoutItem, _ string) {
		if strings.Contains(it.Key, "crediting") {
			t.Errorf("the IUL's page places %s", it.Key)
		}
	})
	for _, g := range l.Sections {
		for _, b := range g.Blocks {
			if b.Heading == "Crediting guarantees" || b.Heading == "Credited rate" {
				t.Errorf("%s has a %s block", g.Title, b.Heading)
			}
		}
	}
	// The fixed strategies' view; the account value is on Current
	// balances (CB1).
	if fixed := l.Sections[4]; fixed.ID != secFixed || fixed.Switch != "fixed_account" || !fixed.Listed || fixed.Blocks[0].Items[0].Kind != itemView {
		t.Errorf("Fixed account is %+v", fixed)
	}
	strategies := l.Sections[5].Blocks[0]
	if !l.Sections[5].Listed || strategies.Items[0].Key != "indexed_universal_life.strategies" || !strategies.Items[0].BlankStart || !strategies.Items[0].Groups ||
		!slices.Equal(strategies.Items[0].Draws, []string{"indexed_universal_life.default_premium_allocation", "indexed_universal_life.account_value_bonus_pct_by_policy_year",
			"indexed_universal_life.hedge.cash_flows", "indexed_universal_life.hedge.term_in_progress_payoff"}) {
		t.Errorf("Index strategies opens with %+v", strategies)
	}
	if g := l.sectionOf("indexed_universal_life.grace_period_months"); g != "Lapse" {
		t.Errorf("the grace period is in %q (UI01_4a moves it to Lapse)", g)
	}
	if g := l.sectionOf("indexed_universal_life.charge_source"); g != "COI and charges" {
		t.Errorf("the charge source is in %q (UI01_3c moves it to COI and charges)", g)
	}
	if g := l.sectionOf("indexed_universal_life.default_premium_allocation"); g != "Index strategies" {
		t.Errorf("the premium allocation is in %q", g)
	}
	i := slices.IndexFunc(l.Sections[2].Blocks, func(b layoutBlock) bool { return b.Sub == "secondary_guarantees" })
	sg := l.Sections[2].Blocks[max(i, 0)]
	if sg.Sub != "secondary_guarantees" || sg.Switch != "secondary_guarantees" {
		t.Errorf("the secondary guarantees are %+v", sg)
	}
	if l.Sections[10].Switch != "policy_loans" || l.Sections[13].Switch != "riders" {
		t.Errorf("Loans switch %q, Riders switch %q", l.Sections[10].Switch, l.Sections[13].Switch)
	}
}

// A new IUL's file holds none of its required inputs, and lists each as
// still needed, the strategies among them; the shipped test basis, which
// gives them all, lists none.
func TestBlankIULHoldsNoValues(t *testing.T) {
	td := t.TempDir()
	s := &Server{}
	path := filepath.Join(td, "iul.yaml")
	d := apiGetDoc(t, s, docLiability, path, projection.ProductIUL)
	req := reqFrom(withPath(d, path), projection.ProductIUL)
	req.Draft = true
	if r := apiSaveDoc(t, s, req); r["saved"] != true {
		t.Fatalf("not saved: %v", r["errors"])
	}
	doc := parsedDoc(readFile(t, path))
	blank := blankKeys(projection.ProductIUL)
	if !slices.Contains(blank, "indexed_universal_life.strategies") {
		t.Errorf("the strategies do not start blank: %v", blank)
	}
	for _, k := range blank {
		if v, ok := lookup(doc, k); ok {
			t.Errorf("a new IUL writes %s: %v", k, v)
		}
	}
	// Reopened, nothing is listed: a blank is never needed (UI02_2a).
	again := apiGetDoc(t, s, docLiability, path, projection.ProductIUL)
	if len(again.Errors) != 0 {
		t.Errorf("reopened, a blank IUL lists %v", again.Errors)
	}
}
