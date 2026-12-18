package gui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/reporting"
)

// removeValuationsModel is removeModel with two valuations: books (IFRS
// 17), which gives c and b IFRS 17 facts and per-product settings and
// c's treaty coins_c and the shared treaty facts, and capital (EBS),
// which names no product.
func removeValuationsModel(t *testing.T) (*Server, string) {
	t.Helper()
	treaty := func(name string) string {
		return "format_version: 2\ntreaties:\n  - name: " + name + "\n    form: coinsurance\n    quota_share: 0.50\n    allowance_pct_of_premium_by_policy_year: [0.60, 0.05]\n"
	}
	return removeModel(t, map[string]string{
		"projection.yaml": `# The model.
valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
valuations:
  - {name: books, file: valuations/books.yaml}
  - {name: capital, file: valuations/capital.yaml}
lines_of_business:
  - {name: a, product: fda, inforce: a.csv, inforce_layout: inforce/used.yaml, assumptions: a.yaml, reinsurance: treaty.yaml, new_business: plan.yaml}
  - {name: b, product: spia, inforce: b.csv, inforce_layout: inforce/used.yaml, assumptions: b.yaml, reinsurance: treaty.yaml}
  - {name: c, product: term, inforce: c.csv, inforce_layout: inforce/used.yaml, assumptions: c.yaml, reinsurance: treaty_c.yaml}
`,
		"treaty.yaml":   treaty("shared"),
		"treaty_c.yaml": treaty("coins_c"),
		"valuations/books.yaml": `# Books, kept as written.
format_version: 1
basis: ifrs17
first_valuation_date: 2026-01-31
closes: closes
settings:
  current_curve: rf
  # The method by product.
  ra_method:
    lines:
      b: stressed_pv
      c: supplied
  maintenance_expense_share:
    lines:
      c: 0.5
at_close:
  2026-01-31: {market: m.yaml}
  2026-04-30:
    market: m2.yaml
    acquisition_expense_share:
      lines:
        c: 0.6
ifrs17:
  lines:
    # b's facts.
    b: {coverage_units: premium}
    c: {finance_income: oci}
  treaties:
    coins_c: {non_performance: 0.01}
    shared: {non_performance: 0.02}
`,
		"valuations/capital.yaml": "# Capital.\nformat_version: 1\nbasis: ebs\nfirst_valuation_date: 2026-01-31\ncloses: closes_ebs\nsettings:\n  bel_method:\n    blocks:\n      general: run_off\n",
	})
}

// Remove drops a removed product's IFRS 17 entries from every valuation
// file, and its treaty's when no product left has it: the dry run lists
// the valuation (by name), nothing written; the removal writes it, the
// rest of the file (comments, the other products' and the shared treaty's
// entries, the closes' markets) as it was, a close's per-product setting
// left with no product an empty map; the EBS valuation is untouched.
func TestRemoveLineDropsIFRS17Entries(t *testing.T) {
	s, model := removeValuationsModel(t)
	books := filepath.Join(model, "valuations", "books.yaml")
	capital := filepath.Join(model, "valuations", "capital.yaml")
	before, capitalBefore := read(t, books), read(t, capital)

	code, plan, body := postRemove(t, s, removeReq{Kind: "line", Name: "c", Dry: true})
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if !slices.Equal(plan.Valuations, []string{"books"}) || len(plan.Refused) != 0 {
		t.Fatalf("plan: valuations %v, refused %v", plan.Valuations, plan.Refused)
	}
	if read(t, books) != before {
		t.Fatal("the dry run wrote the valuation file")
	}

	code, plan, body = postRemove(t, s, removeReq{Kind: "line", Name: "c"})
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if !slices.Contains(plan.Changed, books) || slices.Contains(plan.Changed, capital) {
		t.Errorf("changed %v", plan.Changed)
	}
	after := read(t, books)
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(after), &doc); err != nil {
		t.Fatalf("%v:\n%s", err, after)
	}
	for _, path := range []string{"ifrs17.lines.c", "ifrs17.treaties.coins_c", "settings.ra_method.lines.c", "settings.maintenance_expense_share"} {
		if got := lookupPath(doc, path); got != nil {
			t.Errorf("%s still written: %v\n%s", path, got, after)
		}
	}
	for path, want := range map[string]any{
		"ifrs17.lines.b.coverage_units":                 "premium",
		"ifrs17.treaties.shared":                        map[string]any{"non_performance": 0.02},
		"settings.ra_method.lines.b":                    "stressed_pv",
		"settings.current_curve":                        "rf",
		"at_close.2026-01-31.market":                    "m.yaml",
		"at_close.2026-04-30.market":                    "m2.yaml",
		"at_close.2026-04-30.acquisition_expense_share": map[string]any{"lines": map[string]any{}},
	} {
		if got := lookupPath(doc, path); !sameValue(jsonRound(got), jsonRound(want)) {
			t.Errorf("%s: %v, want %v\n%s", path, got, want, after)
		}
	}
	for _, c := range []string{"# Books, kept as written.", "# The method by product.", "# b's facts."} {
		if !strings.Contains(after, c) {
			t.Errorf("comment %q went:\n%s", c, after)
		}
	}
	if _, err := reporting.LoadSetup(books, "books"); err != nil {
		t.Errorf("the valuation file does not load after: %v\n%s", err, after)
	}
	if read(t, capital) != capitalBefore {
		t.Errorf("the EBS valuation changed:\n%s", read(t, capital))
	}

	// Removing a, whose treaty b still has, changes no valuation file.
	booksNow := read(t, books)
	if code, plan, body = postRemove(t, s, removeReq{Kind: "line", Name: "a"}); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if len(plan.Valuations) != 0 || read(t, books) != booksNow {
		t.Errorf("removing a changed the valuations %v:\n%s", plan.Valuations, read(t, books))
	}
}

// setupText's IFRS 17 blocks: a block removed or renamed on Structure ›
// Entities takes its IFRS 17 facts with it; Remove's block edit (a block
// left with none of the model's products) drops only the IFRS 17 facts,
// never a per-block setting of another basis.
func TestSetupTextIFRS17Blocks(t *testing.T) {
	raw := []byte("basis: ifrs17\nsettings:\n  bel_method:\n    blocks:\n      deal: run_off\n      general: run_off\nifrs17:\n  blocks:\n    # The deal's cohorts.\n    deal: {cohorts_by: whole_block}\n    general: {cohorts_by: whole_block}\n")
	look := func(text []byte, path string) any {
		var doc map[string]any
		if err := yaml.Unmarshal(text, &doc); err != nil {
			t.Fatalf("%v:\n%s", err, text)
		}
		return lookupPath(doc, path)
	}
	text, changed, err := setupText(raw, []entityEdit{{Kind: "block", Name: "deal", Remove: true}})
	if err != nil || !changed || look(text, "ifrs17.blocks.deal") != nil || look(text, "settings.bel_method.blocks.deal") != nil || look(text, "ifrs17.blocks.general") == nil {
		t.Errorf("a block removed (%v):\n%s", err, text)
	}
	text, _, err = setupText(raw, []entityEdit{{Kind: "block", Name: "deal", To: "deal_2"}})
	if err != nil || look(text, "ifrs17.blocks.deal_2.cohorts_by") != "whole_block" || look(text, "ifrs17.blocks.deal") != nil || !strings.Contains(string(text), "# The deal's cohorts.") {
		t.Errorf("a block renamed (%v):\n%s", err, text)
	}
	text, _, err = setupText(raw, []entityEdit{{Kind: editIFRS17Block, Name: "deal", Remove: true}})
	if err != nil || look(text, "ifrs17.blocks.deal") != nil || look(text, "settings.bel_method.blocks.deal") != "run_off" {
		t.Errorf("Remove's block edit (%v):\n%s", err, text)
	}
}
