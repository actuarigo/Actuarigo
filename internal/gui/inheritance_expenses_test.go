package gui

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// ACT-121 concerns ownership of list items, independent of the age picker.
func TestACT121UntouchedExpenseFollowsBase(t *testing.T) {
	fixture := func(mode string) resetModel {
		return resetFixture(t, mode, "whole_life", "liability_assumptions_wl", "modelpoints_wl", "actuarigo_standard")
	}
	direct, m := fixture("direct"), fixture("sensitivity")
	own := ownOf(t, m.path)
	defer m.protect(t, "modelpoints_wl.csv", "inforce/actuarigo_standard.yaml", "interest_scenarios_3.yaml", "interest_scenarios_3.csv")()
	const perPolicy = "Maintenance per policy"
	const premium = "Maintenance share of premium"
	original := m.project(t, m.base)
	unchanged := m.protect(t, filepath.Base(m.base))
	changeExpense(t, direct, direct.base, perPolicy, 90)
	changeExpense(t, m, m.path, perPolicy, 90)
	edited := direct.project(t, direct.base)
	if original.difference(edited) == nil {
		t.Fatal("rule did not change expenses")
	}
	edited.check(t, m.project(t, m.path))
	unchanged()
	// Save again while the base coincides with the explicit rule.
	changeExpense(t, m, m.base, perPolicy, 90)
	matched := m.protect(t, filepath.Base(m.base))
	d := apiGetDoc(t, m.server, docLiability, m.path, m.product)
	if !sameValue(d.Values[expenseItemsKey], d.BaseValues[expenseItemsKey]) {
		t.Fatal("base did not match")
	}
	if out := apiSaveDoc(t, m.server, reqFrom(d, m.product)); out["saved"] != true {
		t.Fatal(out)
	}
	matched()
	changeExpense(t, m, m.base, perPolicy, 40)
	edited.check(t, m.project(t, m.path))
	for _, model := range []resetModel{direct, m} {
		items := apiGetDoc(t, model.server, docLiability, model.base, model.product).Values[expenseItemsKey].([]any)
		slices.Reverse(items)
		model.edit(t, model.base, expenseItemsKey, items)
	}
	changeExpense(t, direct, direct.base, premium, 0.04)
	changeExpense(t, m, m.base, premium, 0.04)
	unchanged = m.protect(t, filepath.Base(m.base))
	want := direct.project(t, direct.base)
	base := m.project(t, m.base)
	if edited.difference(want) == nil || base.difference(want) == nil {
		t.Fatal("both edits must influence the comparison")
	}
	want.check(t, m.project(t, m.path))
	reopened := apiGetDoc(t, m.server, docLiability, m.path, m.product)
	control := apiGetDoc(t, direct.server, docLiability, direct.base, direct.product)
	if !sameValue(reopened.Values[expenseItemsKey], control.Values[expenseItemsKey]) || reopened.Values[expenseItemsKey].([]any)[0].(map[string]any)["name"] != premium {
		t.Error("reopened items differ from reordered control")
	}
	raw := string(readFile(t, m.path))
	if !strings.Contains(raw, perPolicy) || strings.Contains(raw, premium) {
		t.Errorf("wrong expense ownership: %s", raw)
	}
	t.Logf("WLP100_M60_Q month 2 edited %.6f, later %.6f, reset control %.6f", edited["WLP100_M60_Q"][1].Expenses, want["WLP100_M60_Q"][1].Expenses, base["WLP100_M60_Q"][1].Expenses)
	m.edit(t, m.path, expenseItemsKey, nil)
	if !reflect.DeepEqual(own, ownOf(t, m.path)) {
		t.Error("reset changed original keys")
	}
	base.check(t, m.project(t, m.path))
	unchanged()
}

func changeExpense(t *testing.T, model resetModel, path, name string, rate float64) {
	t.Helper()
	d := apiGetDoc(t, model.server, docLiability, path, model.product)
	v := d.Values[expenseItemsKey]
	items, ok := v.([]any)
	if !ok {
		t.Fatalf("missing expense list: %v, %v", v, d.Errors)
	}
	for _, entry := range items {
		item := entry.(map[string]any)
		if item["name"] == name {
			rates, ok := item["rate"].([]any)
			if !ok || len(rates) == 0 {
				t.Fatalf("missing rates: %v", item)
			}
			rates[0].(map[string]any)["value"] = rate
			model.edit(t, path, expenseItemsKey, v)
			return
		}
	}
	t.Fatalf("missing expense %s in %v", name, items)
}

// A second, distinct override must not hide the first one's ownership.
func TestACT121MatchingExpenseWithAnotherEdit(t *testing.T) {
	m := resetFixture(t, "sensitivity", "whole_life", "liability_assumptions_wl", "modelpoints_wl", "actuarigo_standard")
	const rule = "Maintenance per policy"
	changeExpense(t, m, m.path, rule, 90)
	changeExpense(t, m, m.base, rule, 90)
	direct := resetFixture(t, "direct", "whole_life", "liability_assumptions_wl", "modelpoints_wl", "actuarigo_standard")
	changeExpense(t, direct, direct.base, rule, 90)
	expected := direct.project(t, direct.base)
	expected.check(t, m.project(t, m.path))
	changeExpense(t, m, m.path, "Maintenance share of premium", 0.04)
	changeExpense(t, direct, direct.base, "Maintenance share of premium", 0.04)
	both := direct.project(t, direct.base)
	both.check(t, m.project(t, m.path))
	if expected.difference(both) == nil {
		t.Fatal("premium edit had no effect")
	}
	changeExpense(t, m, m.base, rule, 40)
	if raw := string(readFile(t, m.path)); !strings.Contains(raw, rule) {
		t.Error("missing explicit maintenance rule", raw)
	}
	if err := both.difference(m.project(t, m.path)); err != nil {
		t.Errorf("lost explicit 90 after temporary match: %v\n%s", err, readFile(t, m.path))
	}
}
