package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// expenseSens is a product sensitivity over the endowment fixture that
// changes Acquisition per policy to 250 by name, saved through the page.
func expenseSens(t *testing.T) (s *Server, base, child string) {
	t.Helper()
	td := copyTree(t)
	base = filepath.Join(td, "liability_assumptions_endowment.yaml")
	child = filepath.Join(td, "sens", "held.yaml")
	if err := os.WriteFile(child, []byte("format_version: 2\nextends: ../liability_assumptions_endowment.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s = sensServer(t, td, child)
	r := reqFrom(apiGetDoc(t, s, docLiability, child, "endowment"), "endowment")
	r.Values[expenseListKey].([]any)[0].(map[string]any)["rate"] = []any{map[string]any{"when": map[string]any{}, "value": 250.0}}
	r.Overrides = append(r.Overrides, expenseListKey)
	if out := apiSaveDoc(t, s, r); out["saved"] != true {
		t.Fatal(out)
	}
	if !strings.Contains(string(readFile(t, child)), "Acquisition per policy") {
		t.Fatal(string(readFile(t, child)))
	}
	return s, base, child
}

func acquisitionRate(t *testing.T, d docResp) any {
	t.Helper()
	items, _ := d.Values[expenseListKey].([]any)
	for _, it := range items {
		if strings.HasPrefix(expenseName(it), "Acquisition") && strings.HasSuffix(expenseName(it), "policy") {
			return jsonRound(it.(map[string]any)["rate"])
		}
	}
	t.Fatalf("no acquisition per policy in %v", items)
	return nil
}

// A held expense that matches the product is the sensitivity's own until
// Base is picked for it; then it follows the product again.
func TestExpenseReleaseHeldMatch(t *testing.T) {
	s, base, child := expenseSens(t)
	original := string(readFile(t, base))
	writeTestFile(t, base, strings.Replace(original, "rate: 150.00", "rate: 250", 1))
	d := apiGetDoc(t, s, docLiability, child, "endowment")
	if h := d.HeldItems[expenseListKey]["Acquisition per policy"]; len(h) != 3 || h[2].Field != "rate" { // with what it is charged on and counts as
		t.Fatalf("held %v", d.HeldItems)
	}
	if !sameValue(d.Values[expenseListKey], d.BaseValues[expenseListKey]) {
		t.Fatal("fixture does not match the product")
	}
	// Saved untouched: still held.
	if out := apiSaveDoc(t, s, reqFrom(d, "endowment")); out["saved"] != true {
		t.Fatal(out)
	}
	if !strings.Contains(string(readFile(t, child)), "Acquisition per policy") {
		t.Fatal("an untouched save released the expense")
	}
	// Base picked for it: released, the override gone.
	for _, rewrite := range []bool{true, false, true} {
		r := reqFrom(apiGetDoc(t, s, docLiability, child, "endowment"), "endowment")
		r.Rewrite = rewrite
		r.ReleasedItems = map[string]itemFields{expenseListKey: {"Acquisition per policy": {"rate": nil}}}
		if out := apiSaveDoc(t, s, r); out["saved"] != true {
			t.Fatal(out)
		}
		if got := string(readFile(t, child)); strings.Contains(got, "expenses") || strings.Contains(got, "items") {
			t.Fatalf("release left the override (rewrite %v): %s", rewrite, got)
		}
		writeTestFile(t, child, "format_version: 2\nextends: ../liability_assumptions_endowment.yaml\nexpenses:\n  items:\n    change_by_name:\n      - name: Acquisition per policy\n        rate: 250\n")
	}
	// Released while another expense is still the sensitivity's own.
	r := reqFrom(apiGetDoc(t, s, docLiability, child, "endowment"), "endowment")
	r.Values[expenseListKey].([]any)[1].(map[string]any)["rate"] = []any{map[string]any{"when": map[string]any{}, "value": 3.0}}
	r.ReleasedItems = map[string]itemFields{expenseListKey: {"Acquisition per policy": {"rate": nil}}}
	if out := apiSaveDoc(t, s, r); out["saved"] != true {
		t.Fatal(out)
	}
	got := string(readFile(t, child))
	if strings.Contains(got, "Acquisition per policy") || !strings.Contains(got, "Acquisition per 1,000") {
		t.Fatalf("release with a sibling edit: %s", got)
	}
	writeTestFile(t, base, strings.Replace(original, "rate: 150.00", "rate: 300", 1))
	if rate := acquisitionRate(t, apiGetDoc(t, s, docLiability, child, "endowment")); !sameValue(rate, 300.0) && !sameValue(rate, []any{map[string]any{"when": map[string]any{}, "value": 300.0}}) {
		t.Fatalf("released expense did not follow the product: %v", rate)
	}
}

// A product save that renames an expense a sensitivity changes carries
// the new name into the sensitivity; one that removes it drops the change.
func TestExpenseRenameFollows(t *testing.T) {
	s, base, child := expenseSens(t)
	saveProduct := func(edit func(items []any) []any) map[string]any {
		t.Helper()
		r := reqFrom(apiGetDoc(t, s, docLiability, base, "endowment"), "endowment")
		r.Values[expenseListKey] = edit(r.Values[expenseListKey].([]any))
		out := apiSaveDoc(t, s, r)
		if out["saved"] != true || out["ok"] != true {
			t.Fatal(out)
		}
		return out
	}
	// An edit that keeps every name leaves the sensitivity as it is.
	before := string(readFile(t, child))
	out := saveProduct(func(items []any) []any {
		items[1].(map[string]any)["rate"] = []any{map[string]any{"when": map[string]any{}, "value": 2.0}}
		return items
	})
	if out["followed"] != nil || string(readFile(t, child)) != before {
		t.Fatalf("unrelated product edit touched the sensitivity: %v", out["followed"])
	}
	out = saveProduct(func(items []any) []any {
		items[0].(map[string]any)["name"] = "Acquisition each policy"
		return items
	})
	notes := followedOf(out)
	if len(notes) != 1 || !strings.Contains(notes[0], "Acquisition each policy") {
		t.Fatalf("followed %v", out["followed"])
	}
	got := string(readFile(t, child))
	if !strings.Contains(got, "Acquisition each policy") || strings.Contains(got, "Acquisition per policy") || !strings.Contains(got, "250") {
		t.Fatalf("rename not carried: %s", got)
	}
	d := apiGetDoc(t, s, docLiability, child, "endowment")
	if len(d.Errors) != 0 || !sameValue(acquisitionRate(t, d), []any{map[string]any{"when": map[string]any{}, "value": 250.0}}) && !sameValue(acquisitionRate(t, d), 250.0) {
		t.Fatalf("renamed sensitivity: %v %v", d.Errors, acquisitionRate(t, d))
	}
	out = saveProduct(func(items []any) []any { return items[1:] })
	notes = followedOf(out)
	if len(notes) != 1 || !strings.Contains(notes[0], "no longer changes") {
		t.Fatalf("followed %v", out["followed"])
	}
	if got := string(readFile(t, child)); strings.Contains(got, "expenses") {
		t.Fatalf("removal left the change: %s", got)
	}
	if d := apiGetDoc(t, s, docLiability, child, "endowment"); len(d.Errors) != 0 {
		t.Fatal(d.Errors)
	}
}

func TestExpenseRenameReading(t *testing.T) {
	renamed, removed := itemRenames([]string{"A", "B", "C"}, []string{"A", "B2", "C"})
	if renamed["B"] != "B2" || len(removed) != 0 {
		t.Fatal(renamed, removed)
	}
	// Remove one and add one: not a rename.
	renamed, removed = itemRenames([]string{"A", "B", "C"}, []string{"A", "C", "D"})
	if len(renamed) != 0 || !removed["B"] {
		t.Fatal(renamed, removed)
	}
	// Two names swapped: neither is gone.
	renamed, removed = itemRenames([]string{"A", "B"}, []string{"B", "A"})
	if len(renamed) != 0 || len(removed) != 0 {
		t.Fatal(renamed, removed)
	}
}

// The repair note and a run's stop say the expense in words.
func TestNamedItemWords(t *testing.T) {
	for _, reason := range []string{"has no matching base item", "matches multiple base items", "needs a nonempty, unique name"} {
		e := &yamlx.NamedItemError{File: "/m/sens/x.yaml", Line: 6, Key: expenseListKey, Name: "Maint", Reason: reason}
		got := uiErr(fmt.Errorf("cannot read x.yaml as liability assumptions: %w", e))
		if strings.Contains(got, ".yaml") || strings.Contains(got, "by_name") || strings.Contains(got, "items") || !strings.Contains(got, "expense") {
			t.Errorf("%s: %q", reason, got)
		}
	}
}

func followedOf(out map[string]any) []string {
	var notes []string
	switch x := out["followed"].(type) {
	case []string:
		notes = x
	case []any:
		for _, n := range x {
			s, _ := n.(string)
			notes = append(notes, s)
		}
	}
	return notes
}

func expenseName(v any) string {
	item, _ := v.(map[string]any)
	name, _ := item["name"].(string)
	return name
}
