package gui

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/internal/yamlx"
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

// A block renamed or removed in Structure is followed in VM-20's lists: the
// stochastic reserve sets, the exclusion test groups, and the certifications
// and amounts of a group no one named ("<block>/<category>"). A group the
// file names keeps its name, though it reads as one.
func TestSetupTextVM20Groups(t *testing.T) {
	raw := []byte("basis: us_stat\nus_stat:\n  vm20:\n    subgroups:\n      # Offset together.\n      - {name: g, blocks: [ul, wl]}\n    exclusion_groups:\n      - {name: one, blocks: [wl]}\n      - {name: ul/own, blocks: [ul, term]}\n    elections: {run_det: false, set_certified: [ul/ulsg, one, ul/own], det_certified: [wl/all_other]}\n    amounts:\n      - {group: ul/ulsg, pimr: 100000}\n      - {group: one, additional_amount: 5}\n")
	after := func(edits ...entityEdit) map[string]any {
		t.Helper()
		text, changed, err := setupText(raw, edits)
		if err != nil || !changed || !strings.Contains(string(text), "run_det: false") {
			t.Fatalf("%v: changed %v, %v\n%s", edits, changed, err, text)
		}
		var doc map[string]any
		if err := yaml.Unmarshal(text, &doc); err != nil {
			t.Fatalf("%v:\n%s", err, text)
		}
		return doc
	}
	same := func(doc map[string]any, key string, want any) {
		t.Helper()
		if got := lookupPath(doc, "us_stat.vm20."+key); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: %v, want %v", key, got, want)
		}
	}
	doc := after(entityEdit{Kind: "block", Name: "ul", To: "ul2"})
	same(doc, "subgroups", "[map[blocks:[ul2 wl] name:g]]")
	same(doc, "exclusion_groups", "[map[blocks:[wl] name:one] map[blocks:[ul2 term] name:ul/own]]")
	same(doc, "elections.set_certified", "[ul2/ulsg one ul/own]")
	same(doc, "elections.det_certified", "[wl/all_other]")
	same(doc, "amounts", "[map[group:ul2/ulsg pimr:100000] map[additional_amount:5 group:one]]")
	doc = after(entityEdit{Kind: "block", Name: "wl", Remove: true})
	same(doc, "subgroups", "[map[blocks:[ul] name:g]]")
	same(doc, "exclusion_groups", "[map[blocks:[ul term] name:ul/own]]")
	same(doc, "elections.set_certified", "[ul/ulsg ul/own]")
	same(doc, "elections.det_certified", nil)
	same(doc, "amounts", "[map[group:ul/ulsg pimr:100000]]")
}

// A block renamed in Structure moves no reserve: the group's allocated PIMR
// follows it (the term block's: its reserve is above the net premium
// reserve at this horizon, so the PIMR counts). Removed, the dialog says once what it leaves.
func TestBlockRenameKeepsReserves(t *testing.T) {
	s, dir := usStatServer(t)
	file := filepath.Join(dir, "a", "valuation.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(strings.Replace(string(raw), "    subgroups:\n", "    amounts:\n      - {group: a_term/term, pimr: 5000}\n    subgroups:\n", 1), "horizon_years: 60", "horizon_years: 3", 1)
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	reserves := func() string {
		t.Helper()
		if end := runValuationOf(t, s, "a_stat"); end.Error != "" {
			t.Fatal(end.Error)
		}
		found, _ := filepath.Glob(filepath.Join(dir, "a", "closes", "*", "vm20_reserves.csv"))
		if len(found) != 1 {
			t.Fatalf("the close's VM-20 reserves: %v", found)
		}
		b, err := os.ReadFile(found[0])
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	before := reserves()
	// The term block's 16,976.30 has the PIMR taken off; without it, as when
	// the amount kept the old name after a rename, it is 21,976.57.
	var term float64
	for _, line := range strings.Split(before, "\n") {
		if cells := strings.Split(line, ","); cells[0] == "a_term" {
			x, err := strconv.ParseFloat(cells[7], 64) // reserve
			if err != nil {
				t.Fatal(err)
			}
			term += x
		}
	}
	if math.Abs(term-16976.302503) > 0.005 {
		t.Errorf("the term block's reserve is %.2f, want 16976.30:\n%s", term, before)
	}
	_, plan, err := s.structureEditFiles([]entityEdit{{Kind: "block", Name: "a_term", Remove: true}}, []string{file})
	if err != nil || strings.Count(plan.Also, "a_term leaves the VM-20 groups") != 1 {
		t.Errorf("a block removed says %q (%v)", plan.Also, err)
	}
	if _, err := saveEntities(t, s, entityChange{Op: "rename_block", Name: "a_term", To: "renamed"}); err != nil {
		t.Fatal(err)
	}
	if after := reserves(); after != strings.ReplaceAll(before, ",a_term,a_term/", ",renamed,renamed/") {
		t.Errorf("the reserves after a block is renamed:\n%s\nbefore:\n%s", after, before)
	}
}

// A valuation file whose US statutory choices are in a form the program does
// not read does not stop a rename: they stay as they are, the rest of the
// file follows, and the page says so once. Nothing is said of a file with
// none, nor when no block changes.
func TestBlockRenameUSStatNotRead(t *testing.T) {
	s, dir := usStatServer(t)
	const settings = "basis: us_stat\nentities: [a]\nsettings:\n  elections: {entities: {a: [vm20_early]}}\n  x: {blocks: {old: 1}}\n"
	block := []entityEdit{{Kind: "block", Name: "old", To: "new"}}
	for _, x := range []struct {
		usStat string
		edits  []entityEdit
		says   int
	}{
		{"us_stat: legacy\n", block, 1},
		{"us_stat: [old]\n", block, 1},
		{"us_stat: {vm20: [old]}\n", block, 1},
		{"us_stat:\n", block, 0},
		{"", block, 0},
		{"us_stat: legacy\n", []entityEdit{{Kind: "entity", Name: "a", To: "b"}}, 0},
	} {
		file := filepath.Join(dir, "made_up.yaml")
		if err := os.WriteFile(file, []byte(settings+x.usStat), 0o644); err != nil {
			t.Fatal(err)
		}
		changes, plan, err := s.structureEditFiles(x.edits, []string{file, file})
		if err != nil {
			t.Fatalf("%q: %v", x.usStat, err)
		}
		if n := strings.Count(plan.Also, "The US statutory choices in made_up.yaml cannot be read, so the names in them stay as they are."); n != x.says {
			t.Errorf("%q: said %d times, want %d: %q", x.usStat, n, x.says, plan.Also)
		}
		i := slices.IndexFunc(changes, func(c yamlx.FileChange) bool { return c.Path == file })
		if i < 0 || !strings.HasSuffix(string(changes[i].Data), x.usStat) || strings.Contains(string(changes[i].Data), "old: 1") == (x.edits[0].Kind == "block") {
			t.Errorf("%q: the file is not followed as it should be: %+v", x.usStat, changes)
		}
	}
}

// A block removed or renamed beside a file two of whose exclusion test
// groups have one name, or whose names the new one meets (ACT-441, ACT-451):
// what names the group is the first's and stays with it; a group named as
// the renamed block's own groups are is said in the dialog; an amount left
// for a block's name that the renamed one takes is one given twice, which
// the valuation's page puts right.
func TestBlockEditMeetsGroupNames(t *testing.T) {
	const two = "    exclusion_groups: [{name: b1, blocks: [a_wl]}, {name: b1, blocks: [a_ulsg]}]\n    elections: {set_certified: [b1]}\n    amounts: [{group: b1, pimr: 7}]\n"
	for removed, kept := range map[string]bool{"a_ulsg": true, "a_wl": false} {
		text, _, err := setupText([]byte("basis: us_stat\nus_stat:\n  vm20:\n"+two), []entityEdit{{Kind: "block", Name: removed, Remove: true}})
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := yaml.Unmarshal(text, &doc); err != nil {
			t.Fatal(err)
		}
		if n := len(asList(lookupPath(doc, "us_stat.vm20.exclusion_groups"))); n != 1 {
			t.Errorf("%s removed leaves %d groups:\n%s", removed, n, text)
		}
		if got := lookupPath(doc, "us_stat.vm20.amounts") != nil && lookupPath(doc, "us_stat.vm20.elections.set_certified") != nil; got != kept {
			t.Errorf("%s removed: the first b1's amounts and certifications kept %v, want %v:\n%s", removed, got, kept, text)
		}
	}

	s, dir := usStatServer(t)
	// What the dialog says when the first goes and its namesake stays: all
	// that was given for the name, by what it is.
	for _, c := range []struct{ removed, vm20, says string }{
		{"a_wl", two, "Exclusion test group “b1” goes with block a_wl. The other group named “b1” stays, without what was given for the one removed: certified for the stochastic exclusion test, Allocated PIMR 7."},
		{"a_wl", strings.Replace(strings.Replace(two, "set_certified: [b1]", "det_certified: [b1], non_material_sg: [b1]", 1), "pimr: 7", "additional_amount: 25000000", 1), "certified for the deterministic exclusion test, secondary guarantee marked not material, Additional amount for the stochastic reserve 25000000."},
		{"a_ulsg", two, ""},                            // the first and what is given for it stay
		{"a_wl", strings.SplitAfter(two, "\n")[0], ""}, // nothing given
		{"a_wl", strings.Replace(two, "{name: b1, blocks: [a_ulsg]}", "{name: b2, blocks: [a_ulsg]}", 1), ""}, // no namesake
	} {
		file, _ := fileToPutRight(t, dir, c.vm20)
		_, plan, err := s.structureEditFiles([]entityEdit{{Kind: "block", Name: c.removed, Remove: true}}, []string{file})
		if err != nil || strings.Contains(plan.Also, "The other group named") != (c.says != "") || !strings.Contains(plan.Also, c.says) {
			t.Errorf("%s removed beside %s says %q (%v)", c.removed, c.vm20, plan.Also, err)
		}
		if err := os.WriteFile(file, []byte(strings.Replace(read(t, file), c.vm20, "    subgroups:\n      - {name: ulsg_and_wl, blocks: [a_ulsg, a_wl]}\n", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		groups string
		said   int
	}{
		{"[{name: life/term, blocks: [a_wl]}]", 1},
		{"[{name: life__term, blocks: [a_wl]}]", 1},
		{"[{name: life, blocks: [a_wl]}]", 0},
		{"[{name: life/term, blocks: [a_wl, a_term]}]", 0}, // the block is in it: it has no group of its own
	} {
		file, _ := fileToPutRight(t, dir, "    exclusion_groups: "+c.groups+"\n")
		_, plan, err := s.structureEditFiles([]entityEdit{{Kind: "block", Name: "a_term", To: "life"}}, []string{file})
		if err != nil || strings.Count(plan.Also, "is named as block life's own groups are.") != c.said {
			t.Errorf("%s: %q (%v)", c.groups, plan.Also, err)
		}
		if err := os.WriteFile(file, []byte(strings.Replace(read(t, file), "    exclusion_groups: "+c.groups+"\n", "    subgroups:\n      - {name: ulsg_and_wl, blocks: [a_ulsg, a_wl]}\n", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	file, _ := fileToPutRight(t, dir, "    amounts: [{group: life/term, pimr: 1}, {group: a_term/term, pimr: 2}]\n")
	if _, err := saveEntities(t, s, entityChange{Op: "rename_block", Name: "a_term", To: "life"}); err != nil {
		t.Fatal(err)
	}
	if _, err := reporting.LoadSetup(file, "a_stat"); err == nil || !strings.Contains(err.Error(), `group "life/term" is given twice`) {
		t.Errorf("the renamed block's amounts beside those left for its new name: %v", err)
	}
	if note := fmt.Sprint(usStatPage(t, s, "a_stat")["shared_note"]); !strings.Contains(note, "The first amounts for “life/term” are shown here; the second are Allocated PIMR 2.") {
		t.Errorf("the page says %q", note)
	}
	if code := doJSON(t, s, "POST", "/api/valuation?name=a_stat", map[string]any{"values": map[string]any{}}, &map[string]any{}); code != 200 {
		t.Errorf("the page does not put it right: %d", code)
	}
	if _, err := reporting.LoadSetup(file, "a_stat"); err != nil {
		t.Error(err)
	}
}
