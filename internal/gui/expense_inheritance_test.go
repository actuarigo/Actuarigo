package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func TestExpenseItemInheritance(t *testing.T) {
	for _, rewrite := range []bool{false, true} {
		t.Run(map[bool]string{false: "patch", true: "rewrite"}[rewrite], func(t *testing.T) {
			testExpenseInheritance(t, rewrite)
		})
	}
}

func testExpenseInheritance(t *testing.T, rewrite bool) {
	td := copyTree(t)
	base := filepath.Join(td, "liability_assumptions_endowment.yaml")
	read := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write := func(p, body string) {
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	original := read(base)
	p := filepath.Join(td, "sens", "expense.yaml")
	write(p, "format_version: 2\nextends: ../liability_assumptions_endowment.yaml\nbasis_name: Expenses\n")
	s := sensServer(t, td, p)
	const key = "expenses.items"
	open := func() docReq { return reqFrom(apiGetDoc(t, s, docLiability, p, "endowment"), "endowment") }
	save := func(req docReq) {
		req.Rewrite = rewrite
		before := read(base)
		if out := apiSaveDoc(t, s, req); out["saved"] != true {
			t.Fatalf("save: %v", out["errors"])
		}
		if read(base) != before {
			t.Fatal("sensitivity wrote to base")
		}
	}
	req := open()
	items := req.Values[key].([]any)

	items[0].(map[string]any)["rate"] = []any{
		map[string]any{"when": map[string]any{"issue_age": []any{25, 25}}, "value": 250.0},
		map[string]any{"when": map[string]any{}, "value": 150.0},
	}
	req.Overrides = append(req.Overrides, key)
	save(req)
	if strings.Contains(read(p), "Maintenance share of premium") {
		t.Error("save copied an untouched expense")
	}
	if !sameValue(open().Values[key], items) {
		t.Fatalf("edited rule did not reopen: %s", read(p))
	}
	// A later base can briefly match the edited rule. Rewriting the
	// unchanged sensitivity must not turn that coincidence into a list pin.
	matching := strings.Replace(original, "rate: 150.00", "rate:\n        - {issue_age: [25, 25], value: 250}\n        - {value: 150}", 1)
	write(base, matching)
	same := open()
	if !sameValue(s.baseForSave(same)[key], same.Values[key]) {
		t.Fatal("fixture did not match")
	}
	save(same)
	if strings.Contains(read(p), "Maintenance share of premium") {
		t.Error("matching base caused whole-list pin")
	}
	// Editing another item must not reset the original matching pin.
	second := open()
	second.Values[key].([]any)[1].(map[string]any)["rate"] = []any{map[string]any{"when": map[string]any{}, "value": 3.0}}
	save(second)
	if !strings.Contains(read(p), "Acquisition per policy") {
		t.Error("editing a second item lost the first pin")
	}
	// Reset just the second item. The first is still explicitly owned.
	second = open()
	second.Values[key] = s.baseForSave(second)[key]
	save(second)
	if !strings.Contains(read(p), "Acquisition per policy") || strings.Contains(read(p), "Acquisition per 1,000") {
		t.Error("reset failed to preserve exactly the matching pin")
	}
	start := strings.Index(original, "    - name: Acquisition per policy")
	next := strings.Index(original, "    - name: Acquisition per 1,000")
	end := strings.Index(original, "\ncommissions:")
	if start < 0 || next <= start || end <= next {
		t.Fatal("missing expense fixture")
	}
	reordered := original[:start] + original[next:end] + original[start:next] + original[end:]
	write(base, strings.Replace(reordered, "rate: 0.025", "rate: 0.04", 1))
	req = open()
	got := req.Values[key].([]any)
	want := s.baseForSave(req)[key].([]any)
	want[4] = items[0]
	if !sameValue(got, want) {
		t.Errorf("after reorder got %#v want %#v", got, want)
	}
	req = open()
	req.Values[key] = s.baseForSave(req)[key]
	save(req)
	if childSets(ownOf(t, p), key) || !sameValue(open().Values[key], req.Values[key]) {
		t.Fatal("reset left an override")
	}
}

// When an explicit item happens to match its base, a rewrite still needs
// the page's typed source values for the normal expense renderer.
func TestExpenseRewriteMatchingSources(t *testing.T) {
	td := copyTree(t)
	base := filepath.Join(td, "liability_assumptions_endowment.yaml")
	child := filepath.Join(td, "matching.yaml")
	s := sensServer(t, td, child)
	original, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"{from_inforce: cost}", "{from_table: costs.csv}"} {
		body := strings.Replace(string(original), "rate: 150.00", "rate: "+source, 1)
		if err := os.WriteFile(base, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		over := "format_version: 2\nextends: liability_assumptions_endowment.yaml\nexpenses:\n  items:\n    change_by_name:\n      - name: Acquisition per policy\n        rate: " + source + "\n"
		if err := os.WriteFile(child, []byte(over), 0644); err != nil {
			t.Fatal(err)
		}
		req := reqFrom(apiGetDoc(t, s, docLiability, child, "endowment"), "endowment")
		req.Rewrite = true
		if !sameValue(s.baseForSave(req)[expenseListKey], req.Values[expenseListKey]) {
			t.Fatal("fixture did not match")
		}
		out, _, err := s.emitDoc(req)
		if err != nil || !strings.Contains(string(out), source) || strings.Contains(string(out), "Maintenance share of premium") {
			t.Fatalf("rewrite %s: %v\n%s", source, err, out)
		}
	}
}

// A row sends the whole field even when the user picked Base. Exercise
// that wire contract across an external reorder and a second save.
func TestExpenseOpenDraft(t *testing.T) {
	for _, key := range []string{expenseListKey, "commissions.items"} {
		t.Run(key, func(t *testing.T) {
			td := copyTree(t)
			base := filepath.Join(td, "liability_assumptions_endowment.yaml")
			child := filepath.Join(td, "sens", "draft.yaml")
			write := func(path, body string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(body), 0644); err != nil {
					t.Fatal(err)
				}
			}
			const header = "format_version: 2\nextends: ../liability_assumptions_endowment.yaml\n# Keep this comment\n"
			write(child, header)
			s := sensServer(t, td, child)
			open := func() docReq {
				d := apiGetDoc(t, s, docLiability, child, "endowment")
				r := reqFrom(d, "endowment")
				r.OpenedBase = map[string]any{key: d.BaseValues[key]}
				return r
			}
			save := func(r docReq) map[string]any {
				t.Helper()
				out := apiSaveDoc(t, s, r)
				if out["saved"] != true || out["ok"] != true {
					t.Fatal(out)
				}
				if !strings.Contains(string(readFile(t, child)), "# Keep this comment") {
					t.Fatal("lost comment")
				}
				return out
			}
			r := open()
			r.Overrides = append(r.Overrides, key)
			item := r.Values[key].([]any)[0].(map[string]any)
			item["rate"] = []any{map[string]any{"when": map[string]any{}, "value": 0.12}}
			save(r)
			r = open()
			original := string(readFile(t, base))
			external := strings.Replace(original, "rate: 0.025\n", "rate: 0.04\n", 1)
			if key == expenseListKey {
				start := strings.Index(external, "    - name: Acquisition per policy")
				next := strings.Index(external, "    - name: Acquisition per 1,000")
				end := strings.Index(external, "\ncommissions:")
				external = external[:start] + external[next:end] + external[start:next] + external[end:]
			} else {
				external = strings.Replace(original, "value: 0.40", "value: 0.45", 1)
			}
			if external == original {
				t.Fatal("unchanged fixture")
			}
			write(base, external)
			r.Values["discount_rate"] = 0.03
			r.Overrides = append(r.Overrides, "discount_rate")
			if key == expenseListKey {
				save(r)
				file := string(readFile(t, child))
				if strings.Contains(file, "Maintenance") || !strings.Contains(file, "Acquisition per policy") {
					t.Fatal(file)
				}
				if expenseName(open().Values[key].([]any)[4]) != "Acquisition per policy" {
					t.Fatal("lost product order")
				}
			} else {
				// The rate is the sensitivity's own already: typed again, it
				// stays its own. Another item's inflation, typed over one the
				// product changed too, is the sensitivity's as typed, alone.
				before := string(readFile(t, child))
				clash := open()
				clash.OpenedBase = r.OpenedBase
				item := clash.Values[key].([]any)[1].(map[string]any)
				item["inflation"] = anyRule(0.03)
				write(base, strings.Replace(external, "from_policy_year: 2", "from_policy_year: 2\n      inflation: 0.01", 1))
				save(clash)
				if file := string(readFile(t, child)); !strings.Contains(file, "- name: Renewal commission\n        inflation: 0.03\n") || strings.Contains(file, "0.05") {
					t.Fatal(file)
				}
				write(child, before)
				write(base, external)
				r.Values[key].([]any)[0].(map[string]any)["rate"] = anyRule(0.14)
				save(r)
				if file := string(readFile(t, child)); !strings.Contains(file, "rate: 0.14") || strings.Contains(file, "Renewal") {
					t.Fatal(file)
				}
			}
			r.Values[key] = r.OpenedBase[key]
			for range 2 {
				save(r)
				if childSets(ownOf(t, child), key) || !childSets(ownOf(t, child), "discount_rate") || string(readFile(t, base)) != external {
					t.Fatal(string(readFile(t, child)))
				}
			}
			write(base, original)
			got := open()
			if !sameValue(got.Values[key], got.OpenedBase[key]) {
				t.Fatal("later base edit did not flow through")
			}
		})
	}
}

// Two writers change one expense: the product its inflation, while a page
// open on the sensitivity edits its rate. The save gives the rate alone, so it
// does not restore the inflation the page was opened with. Where the file holds
// the whole item (an earlier version's), the two cannot be told apart: the save
// is refused, saying why, and the file is left as it was.
func TestExpenseConcurrentItemEdit(t *testing.T) {
	const item = "Maintenance per policy"
	open := func(whole string) (listModel, docReq) {
		m := newListModel(t, listFollows[1])
		writeTestFile(t, m.child, string(readFile(t, m.child))+whole)
		d := apiGetDoc(t, m.s, docLiability, m.child, m.product)
		draft := reqFrom(d, m.product)
		draft.OpenedBase = map[string]any{m.key: jsonRound(d.BaseValues[m.key])}
		setItem(t, draft.Values[m.key], itemEdit{item, "rate", anyRule(90.0)})
		draft.Overrides = append(draft.Overrides, m.key)
		m.edit(t, m.base, itemEdit{item, "inflation", anyRule(0.08)}) // the other writer
		return m, draft
	}
	m, draft := open("")
	if out := apiSaveDoc(t, m.s, draft); out["saved"] != true {
		t.Fatal(out)
	}
	if text := string(readFile(t, m.child)); strings.Contains(text, "inflation") {
		t.Errorf("the inflation was copied:\n%s", text)
	}
	doc, _, _, err := yamlx.LoadMergedWith(m.child, assumptions.Options(nil))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range doc.At(m.key).Items {
		if it.Get("name").Str == item {
			found = true
			if rate, inflation := it.Get("rate").Flow(), it.Get("inflation").Flow(); rate != "90" || inflation != "0.08" {
				t.Errorf("runs at rate %s, inflation %s, want 90 and 0.08", rate, inflation)
			}
		}
	}
	if !found {
		t.Fatalf("no %s", item)
	}

	m, draft = open("expenses:\n  items:\n    replace_by_name:\n      - {name: " + item + ", counts_as: maintenance, charged_on: per_policy, rate: 80, inflation: 0.01}\n")
	before := string(readFile(t, m.child))
	if out := apiSaveDoc(t, m.s, draft); out["saved"] != false || !strings.Contains(fmt.Sprint(out["errors"]), "The product changed while this sensitivity was open") {
		t.Errorf("a whole item edited over a changed product: %v", out)
	}
	if got := string(readFile(t, m.child)); got != before {
		t.Errorf("a refused save wrote\n%s", got)
	}
}
