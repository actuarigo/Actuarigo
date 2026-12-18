package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// changedOf is GET /api/valuation's closes' What changed for name on
// close ("" the current close), decoded; nil when it has none.
func changedOf(t *testing.T, s *Server, name, close string) *closeInputs {
	t.Helper()
	c := closesOf(t, s, name, close)
	if c == nil {
		return nil
	}
	return c.Changed
}

// entryOf is the input of key in a list.
func entryOf(t *testing.T, list *closeInputs, key string) changedEntry {
	t.Helper()
	for _, x := range list.Inputs {
		if x.Key == key {
			return x
		}
	}
	t.Fatalf("no input %s in %+v", key, list.Inputs)
	return changedEntry{}
}

// editFile replaces from with to in the file at path.
func editFile(t *testing.T, path, from, to string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), from) {
		t.Fatalf("%s: no %q", path, from)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), from, to, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// On the EBS fixture with two closes, the model edited between them (a
// product's assumptions, the mortality table's values and shape, the
// projection's cash flow timing, the valuation's cost of capital rate and
// a modified ECR at the new close, a comment in an in-force file's format
// and in the reserve basis): Results' What changed, with the
// earlier close not signed off, lists exactly those inputs, each named as
// the pages name it; the assumptions file's rows are its inputs' labels
// with the earlier and the new value, the settings' too down to the value
// that changed; the table says each close's rows, size and shape; a
// comment's change says only that. Once the earlier
// close is signed and this one run, the Analysis of change lists each
// under the step that swaps it, every other step none, and the reserve
// basis (no step's) under the table's last line, "Other inputs that
// differ". The earlier close's copy gone from the store: the file
// changed, no values. The earlier close chosen: nothing (no close before
// it).
func TestWhatChangedEBS(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	if c := changedOf(t, s, "ebs", ""); c != nil {
		t.Fatalf("a first close's What changed: %+v", c)
	}
	editFile(t, filepath.Join(dir, "term.yaml"), "rate: 60.00", "rate: 65.00") // the maintenance per policy item
	table := filepath.Join(dir, "../../../tables/USA_Mortality/2015_preneed_basic_alb.csv")
	// The table's shape changes: issue age 100 goes.
	raw, err := os.ReadFile(table)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, line := range strings.SplitAfter(string(raw), "\n") {
		if !strings.HasPrefix(line, "M,100,") && !strings.HasPrefix(line, "F,100,") {
			kept = append(kept, line)
		}
	}
	if err := os.WriteFile(table, []byte(strings.Join(kept, "")), 0o644); err != nil {
		t.Fatal(err)
	}
	// The projection's settings (carried by the expected step) and the
	// valuation's: a setting and a value of the new close.
	editFile(t, filepath.Join(dir, "projection.yaml"), "cash_flow_timing: 0.5", "cash_flow_timing: 0.4")
	setup := filepath.Join(dir, "reporting/setup.yaml")
	editFile(t, setup, "coc_rate: 0.06", "coc_rate: 0.07")
	text, err := os.ReadFile(setup)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(text), "    market: market.yaml\n") {
		t.Fatalf("the valuation file's last entry moved:\n%s", text)
	}
	if err := os.WriteFile(setup, append(text, "  2026-04-30:\n    ecr: {entities: {reinsurer_a: 6000}}\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	editFile(t, filepath.Join(dir, "inforce/layout.yaml"), "\n", "\n# A note.\n")
	editFile(t, filepath.Join(dir, "financials.yaml"), "\n", "\n# A note.\n")
	reportingOK(t, s, "POST", "/api/valuation/close?name=ebs", map[string]any{"date": "2026-04-30"})

	const tableKey = "../../../tables/USA_Mortality/2015_preneed_basic_alb.csv"
	check := func(list *closeInputs) {
		t.Helper()
		if list == nil || list.Link != "What changed" || list.Heading != "Inputs that differ from the 2026-01-31 close" || list.Empty != "" ||
			!slices.Equal(list.Columns, []string{"Input", "2026-01-31 close", "2026-04-30 close"}) {
			t.Fatalf("What changed: %+v", list)
		}
		var keys []string
		for _, x := range list.Inputs {
			keys = append(keys, x.Key)
		}
		if want := []string{tableKey, "financials.yaml", "inforce/layout.yaml", "projection.yaml", "reporting/setup.yaml", "term.yaml"}; !slices.Equal(keys, want) {
			t.Fatalf("the inputs %v, want %v", keys, want)
		}
		term := entryOf(t, list, "term.yaml")
		label := "Maintenance per policy › " + placeOfLabel(t, "expenses.items[].rate") // a named item's leaf, by the item's name
		if term.Name != "term assumptions" || term.Change != "Changed" || term.State != "changed" || term.Note != "" ||
			!slices.Equal(term.Rows, []changedRow{{Label: label, Was: "60", Now: "65"}}) {
			t.Errorf("the assumptions file: %+v", term)
		}
		tb := entryOf(t, list, tableKey)
		if tb.Name != "2015 Preneed Basic, age last birthday" || tb.Change != "Changed" || len(tb.Rows) != 3 {
			t.Fatalf("the table: %+v", tb)
		}
		shape := "Rows: issue age 0–%d · Columns: policy year 1–10, then ultimate by attained age · Varies by sex"
		if r := tb.Rows; r[0].Label != "Rows" || r[0].Was != "2222" || r[0].Now == "2222" || r[1].Label != "Size" || r[1].Was == r[1].Now ||
			r[2] != (changedRow{Label: "Shape", Was: fmt.Sprintf(shape, 100), Now: fmt.Sprintf(shape, 99)}) {
			t.Errorf("the table's rows: %+v", tb.Rows)
		}
		if p := entryOf(t, list, "projection.yaml"); p.Name != "Projection settings" || !slices.Equal(p.Rows, []changedRow{{Label: "Cash flow timing", Was: "0.5", Now: "0.4"}}) {
			t.Errorf("the projection's settings: %+v", p)
		}
		if v := entryOf(t, list, "reporting/setup.yaml"); v.Name != "Valuation settings" || !slices.Equal(v.Rows, []changedRow{{Label: "Cost of capital rate", Was: "0.06", Now: "0.07"},
			{Label: "Modified ECR at 2026-04-30 › entities › reinsurer_a", Was: resultsDash, Now: "6000"}}) {
			t.Errorf("the valuation's settings: %+v", v)
		}
		for key, name := range map[string]string{"inforce/layout.yaml": "term and wl in-force file format", "financials.yaml": "Financial statements"} {
			if x := entryOf(t, list, key); x.Name != name || x.Note != changedSame || len(x.Rows) != 0 {
				t.Errorf("%s: %+v", key, x)
			}
		}
	}
	// The earlier close not signed off: What changed on Results, and the
	// Analysis of change's sentence with no inputs.
	check(changedOf(t, s, "ebs", ""))
	if c, _ := changeOf(t, s, "ebs", ""); c == nil || c.Inputs != nil || !strings.Contains(c.Empty, "is not signed off") {
		t.Fatalf("the change, the earlier close unsigned: %+v", c)
	}
	if c := changedOf(t, s, "ebs", "2026-01-31"); c != nil {
		t.Errorf("the earlier close chosen: %+v", c)
	}

	signVia(t, s, "ebs", "2026-01-31", "A")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the second run: %+v", end)
	}
	check(changedOf(t, s, "ebs", ""))
	c, _ := changeOf(t, s, "ebs", "")
	if c == nil || c.Inputs == nil || c.Inputs.Toggle != "Inputs that differ" || c.Inputs.StepNone != "No input differs in this step." || c.Inputs.List == nil {
		t.Fatalf("the change's inputs: %+v", c)
	}
	check(c.Inputs.List)
	want := map[string][]string{"model_setup": {"reporting/setup.yaml"}, "expected": {"projection.yaml"}, "non_economic": {tableKey, "term.yaml"},
		"experience_liability": {"inforce/layout.yaml"}, changedOtherRow: {"financials.yaml"}}
	for _, st := range ebsSteps {
		if _, ok := want[st]; !ok {
			want[st] = []string{}
		}
	}
	if len(c.Inputs.Steps) != len(want) {
		t.Errorf("the steps' inputs %v, want %v", c.Inputs.Steps, want)
	}
	for st, keys := range want {
		if !slices.Equal(c.Inputs.Steps[st], keys) {
			t.Errorf("%s's inputs %v, want %v", st, c.Inputs.Steps[st], keys)
		}
	}
	for _, v := range c.Views {
		last := v.Lines[len(v.Lines)-1]
		if last.Name != changedOtherRow || last.Label != "Other inputs that differ" || last.Kind != "quiet" || v.Lines[len(v.Lines)-2].Name != "closing" {
			t.Errorf("%s's last lines: %+v", v.Key, v.Lines[len(v.Lines)-2:])
		}
	}

	// The earlier close's copy of the assumptions file gone from the store.
	vc, err := s.valuationContext("ebs")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(vc.setup, s.modelPath(), period.Options{})
	if err != nil {
		t.Fatal(err)
	}
	first, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	in, err := first.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	var gone store.Hash
	for _, x := range in {
		if filepath.Base(x.File) == "term.yaml" {
			gone = x.Hash
		}
	}
	st, err := store.Open(vc.setup.StoreFolder(s.modelPath()))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(st.Path(gone)); err != nil {
		t.Fatal(err)
	}
	term := entryOf(t, changedOf(t, s, "ebs", ""), "term.yaml")
	if term.Change != "Changed" || len(term.Rows) != 0 || term.Note != "The 2026-01-31 close's copy of this file is no longer kept, so its values are not shown." {
		t.Errorf("an earlier copy gone: %+v", term)
	}
}

// placeOfLabel is a liability key's label on the product pages.
func placeOfLabel(t *testing.T, key string) string {
	t.Helper()
	p, ok := placeOf(key)
	if !ok || p.label == "" || p.label == key {
		t.Fatalf("no label for %s", key)
	}
	return p.label
}

// A changed YAML file's rows: the inputs whose values differ, each by its
// label with the earlier and the new value (a list in YAML's one-line
// form, a dash where a copy has none), the keys with no label after, by
// their keys in the monospace face; a copy differing only in comments
// says so; one that does not read as YAML says its values are not
// compared.
func TestWhatChangedRows(t *testing.T) {
	was := []byte("# a\nzz_note: a\ndiscount_rate: 0.05\nexpenses:\n  premium_tax: 0.02\nlapse:\n  rates_by_policy_year: [0.1, 0.08]\n")
	now := []byte("discount_rate: 0.05\nexpenses:\n  premium_tax: 0.025\nlapse:\n  rates_by_policy_year: [0.1, 0.07]\nzz_note: b\nzz_new: 1\n")
	rows, note := yamlDiff("assumptions", was, now)
	want := []changedRow{
		{Label: placeOfLabel(t, "expenses.premium_tax"), Was: "0.02", Now: "0.025"},
		{Label: placeOfLabel(t, "lapse.rates_by_policy_year"), Was: "[0.1, 0.08]", Now: "[0.1, 0.07]"},
		{Label: "zz_note", Mono: true, Was: "a", Now: "b"},
		{Label: "zz_new", Mono: true, Was: resultsDash, Now: "1"},
	}
	if note != "" || !slices.Equal(rows, want) {
		t.Errorf("the rows %+v %q, want %+v", rows, note, want)
	}
	if rows, note := yamlDiff("assumptions", was, append([]byte("# another comment\n"), was...)); rows != nil || note != changedSame {
		t.Errorf("only a comment: %+v %q", rows, note)
	}
	if rows, note := yamlDiff("assumptions", was, []byte("a: [")); rows != nil || note != changedUnread {
		t.Errorf("not YAML: %+v %q", rows, note)
	}
}

// A valuation file, a market file and a projection file: each changed
// value down to its leaf, by the label its page shows (the valuation
// page's for a setting, a per-close value with its close's date and a
// member's name; the market and projection schemas', a named item by its
// name), never the container holding it; a value with no label by its
// key path, at the end.
func TestWhatChangedLeaves(t *testing.T) {
	check := func(role, was, now string, want []changedRow) {
		t.Helper()
		rows, note := yamlDiff(role, []byte(was), []byte(now))
		if note != "" || !slices.Equal(rows, want) {
			t.Errorf("%s: the rows %+v %q, want %+v", role, rows, note, want)
		}
	}
	check(period.RoleSetup,
		"basis: ebs\nsettings:\n  coc_rate: 0.06\n  rm_curve: rf\nat_close:\n  2026-01-31:\n    ecr: {entities: {reinsurer_a: 5000}}\n",
		"basis: ebs\nsettings:\n  coc_rate: 0.07\n  rm_curve: rf\n  zz: 1\nat_close:\n  2026-01-31:\n    ecr: {entities: {reinsurer_a: 5000}}\n  2026-04-30:\n    ecr: {entities: {reinsurer_a: 6000}}\n    market: m.yaml\n",
		[]changedRow{
			{Label: "Cost of capital rate", Was: "0.06", Now: "0.07"},
			{Label: "Modified ECR at 2026-04-30 › entities › reinsurer_a", Was: resultsDash, Now: "6000"},
			{Label: "Market data at 2026-04-30", Was: resultsDash, Now: "m.yaml"},
			{Label: "settings.zz", Mono: true, Was: resultsDash, Now: "1"},
		})
	check("input:market",
		"curves:\n  - {name: rf, values: {1y: 0.03, 10y: 0.04}}\n  - {name: sa, values: {1y: 0.03}}\n",
		"curves:\n  - {name: rf, values: {1y: 0.03, 10y: 0.041}}\n  - {name: sa, values: {1y: 0.03}}\n",
		[]changedRow{{Label: "rf › Rates by tenor › 10y", Was: "0.04", Now: "0.041"}})
	check(period.RoleModel,
		"cash_flow_timing: 0.5\nlines_of_business:\n  - {name: term, product: term, assumptions: term.yaml}\n",
		"cash_flow_timing: 0.4\nlines_of_business:\n  - {name: term, product: term, assumptions: term2.yaml}\n",
		[]changedRow{{Label: "Cash flow timing", Was: "0.5", Now: "0.4"}, {Label: "term › Assumptions", Was: "term.yaml", Now: "term2.yaml"}})
}

// Every sentence and label of What changed says "close", never VP D28's
// "period" or "reporting".
func TestWhatChangedWords(t *testing.T) {
	for _, x := range []string{changedLink, changedHeading, changedNone, changedToggle, changedStepNone, changedOther, changedChanged, changedAdded,
		changedRemoved, changedClose, changedInput, changedGone, changedSame, changedUnread, changedRows, changedSize, changedShape, changedAssumptions,
		changedInforce, changedLayout, changedHoldings, changedHoldFormat, changedPortfolio, changedClass, changedStrategy, changedCalculation,
		changedProjection, changedValuation, changedStructure, changedReserves, changedNonforfeit, changedFinancials, changedMarket, changedOpening} {
		low := strings.ToLower(x)
		if strings.Contains(low, "period") || strings.Contains(low, "reporting") || strings.Contains(low, "re-run") || strings.Contains(x, "_") {
			t.Errorf("%q", x)
		}
	}
}
