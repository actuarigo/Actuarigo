package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The number fields take an operator; others do not (assumptions.
// NumericKeys, the loader's file shape).
func TestFieldOperatorFlag(t *testing.T) {
	for key, want := range map[string]bool{"lapse.scalar": true, "mortality.additive": true, "discount_rate": true,
		"commissions.trail_pct_of_premium_by_policy_year": true, "mortality.table": false, "lapse.on_due_date": false, "basis_name": false} {
		f, ok := fieldByKey(key)
		if !ok || f.Operator != want {
			t.Errorf("%s: operator %v, want %v", key, f.Operator, want)
		}
	}
	if err := checkOps(map[string]fieldOp{"mortality.table": {Op: "times", Operand: 2}}); err == nil {
		t.Error("an operator on a file should be refused")
	}
	if err := checkOps(map[string]fieldOp{"lapse.scalar": {Op: "minus", Operand: 2}}); err == nil {
		t.Error("an unknown operator should be refused")
	}
}

// An override with × and +: saved as {times: x} and {plus: x}, read back
// as operators with the merged result as the value and the base's value
// beside it; the file loads to the base × and + the operands; Set and
// Revert take the operator out (all through /api/doc).
func TestOverridesOperators(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	base := filepath.Join(dir, "base.yaml")
	os.WriteFile(base, []byte("extends: "+td+"/liability_assumptions_wl.yaml\nlapse:\n  scalar: 0.65\n"), 0o644)
	child := filepath.Join(dir, "child.yaml")
	os.WriteFile(child, []byte("extends: base.yaml\n"), 0o644)
	r := getOverrides(t, child, "whole_life")
	ops := map[string]fieldOp{"lapse.scalar": {Op: "times", Operand: 1.2}, "expenses.per_policy_annual": {Op: "plus", Operand: 5}}
	req := docReq{Kind: docLiability, Path: child, Product: "whole_life", Values: viaJSON(t, r.Values), Extends: r.ExtendsPath,
		Overrides: []string{"lapse.scalar", "expenses.per_policy_annual"}, Operators: ops}
	if out := apiSaveDoc(t, &Server{}, req); out["ok"] != true {
		t.Fatalf("save: %v", out)
	}
	raw, _ := os.ReadFile(child)
	if !strings.Contains(string(raw), "lapse:\n  scalar: {times: 1.2}\n") || !strings.Contains(string(raw), "per_policy_annual: {plus: 5}") {
		t.Fatalf("saved:\n%s", raw)
	}
	r = getOverrides(t, child, "whole_life")
	if !slices.Equal(r.Overrides, []string{"lapse.scalar", "expenses.per_policy_annual"}) || r.Operators["lapse.scalar"] != ops["lapse.scalar"] ||
		r.Operators["expenses.per_policy_annual"] != ops["expenses.per_policy_annual"] {
		t.Fatalf("read back: %v %v", r.Overrides, r.Operators)
	}
	if got := one(t, r.Values["lapse.scalar"]); got != 0.65*1.2 {
		t.Errorf("value %v, want the result 0.65 × 1.2", got)
	}
	if got := one(t, r.BaseValues["lapse.scalar"]); got != 0.65 {
		t.Errorf("base value %v", got)
	}
	b, err := assumptions.LoadBasis(child)
	if err != nil {
		t.Fatal(err)
	}
	if x, _ := b.LapseScalar.For(assumptions.Policy{}); x != 0.65*1.2 {
		t.Errorf("loaded lapse.scalar %v", x)
	}
	// The patch path: changing one operand rewrites that key only.
	ops["lapse.scalar"] = fieldOp{Op: "times", Operand: 1.5}
	req.Values, req.Operators = viaJSON(t, r.Values), ops
	if out := apiSaveDoc(t, &Server{}, req); out["ok"] != true {
		t.Fatalf("save: %v", out)
	}
	raw, _ = os.ReadFile(child)
	if !strings.Contains(string(raw), "scalar: {times: 1.5}") || !strings.Contains(string(raw), "per_policy_annual: {plus: 5}") {
		t.Fatalf("patched:\n%s", raw)
	}
	// Set: the value replaces again.
	r = getOverrides(t, child, "whole_life")
	r.Values["lapse.scalar"] = []any{map[string]any{"when": map[string]any{}, "value": 0.9}}
	req.Values, req.Operators = viaJSON(t, r.Values), map[string]fieldOp{"expenses.per_policy_annual": ops["expenses.per_policy_annual"]}
	if out := apiSaveDoc(t, &Server{}, req); out["ok"] != true {
		t.Fatalf("save: %v", out)
	}
	raw, _ = os.ReadFile(child)
	if strings.Contains(string(raw), "times") || !strings.Contains(string(raw), "0.9") {
		t.Fatalf("set:\n%s", raw)
	}
}

// one is a Varying value's single number, as the page holds it.
func one(t *testing.T, v any) float64 {
	t.Helper()
	rules, err := decodeRules(v)
	if err != nil || len(rules) != 1 {
		t.Fatalf("not one value: %v (%v)", v, err)
	}
	x, err := num(rules[0].Value)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// An all-lines file with × opens with the operator and its operand as the
// value, saves as {times: x}, and the effects say what it makes of each
// line's own.
func TestAllLinesOperators(t *testing.T) {
	s, dir := newModel(t)
	td, _ := filepath.Abs("../../testdata")
	raw, _ := os.ReadFile(filepath.Join(td, "liability_assumptions.yaml"))
	os.WriteFile(filepath.Join(dir, "liability_assumptions.yaml"), bytes.ReplaceAll(raw, []byte("../tables/"), []byte(filepath.Join(td, "../tables")+"/")), 0o644)
	if out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Name: "lapse_x", AllLines: true}); out["ok"] != true {
		t.Fatalf("create: %v", out)
	}
	all := filepath.Join(dir, "sens", "all_lapse_x.yaml")
	get := func() docResp {
		rec := httptest.NewRecorder()
		handle(s.getDoc)(rec, httptest.NewRequest("GET", "/api/doc?all_lines=1&path="+all, nil))
		var d docResp
		json.Unmarshal(rec.Body.Bytes(), &d)
		return d
	}
	d := get()
	d.Values["lapse.scalar"] = []any{map[string]any{"when": map[string]any{}, "value": 1}}
	req := docReq{Kind: docLiability, Path: all, Values: d.Values, Overrides: []string{"lapse.scalar"}, AllLines: true,
		Operators: map[string]fieldOp{"lapse.scalar": {Op: "times", Operand: 1.1}}}
	if out := apiSaveDoc(t, s, req); out["ok"] != true {
		t.Fatalf("save: %v", out)
	}
	text, _ := os.ReadFile(all)
	if !strings.HasSuffix(string(text), "format_version: 2\n\nlapse:\n  scalar: {times: 1.1}\n") {
		t.Fatalf("saved:\n%s", text)
	}
	d = get()
	if len(d.Errors) > 0 || !slices.Equal(d.Overrides, []string{"lapse.scalar"}) || d.Operators["lapse.scalar"] != (fieldOp{Op: "times", Operand: 1.1}) || one(t, d.Values["lapse.scalar"]) != 1.1 {
		t.Fatalf("opened: %+v", d)
	}
	rec := httptest.NewRecorder()
	handle(s.sensitivityEffects)(rec, httptest.NewRequest("GET", "/api/sensitivities/effects", nil))
	if !strings.Contains(rec.Body.String(), `"op":"× 1.1"`) || !strings.Contains(rec.Body.String(), `"result":"its default × 1.1"`) {
		t.Errorf("effects: %s", rec.Body.String())
	}
}
