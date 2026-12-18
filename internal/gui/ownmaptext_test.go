package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A map kind's one value for every policy in a file over a base is written
// plainly: the parts that differ from the base's (a part kept the same
// stays the base's, never the file's own), or the map itself over no base
// value; a one-rule list (nothing to say plainly) only where the plain
// form cannot say it.
func TestOwnMapText(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base.yaml")
	if err := os.WriteFile(base, []byte("format_version: 2\nlapse:\n  dynamic:\n    market_rate: {tenor: 5y, scalar: 1.0, spread: -0.01}\n    sensitivity: 10\n    floor: 0.5\n    cap: 3.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, _, _, err := yamlx.LoadMergedWith(base, assumptions.Options(nil))
	if err != nil {
		t.Fatal(err)
	}
	mr := func(spread float64) map[string]any {
		return map[string]any{"tenor": "5y", "scalar": 1.0, "spread": spread}
	}
	for _, c := range []struct {
		name  string
		v     map[string]any
		over  bool
		first firstValue
		want  string
		ok    bool
	}{
		{"one part", map[string]any{"market_rate": mr(-0.01), "sensitivity": 12.0, "floor": 0.5, "cap": 3.0}, true, firstValue{}, " {sensitivity: 12}", true},
		{"a part the file held, at the base's value", map[string]any{"market_rate": mr(-0.01), "sensitivity": 12.0, "floor": 0.5, "cap": 3.0}, true,
			firstValue{map[string]any{"sensitivity": 11, "cap": 3.0}, true}, " {sensitivity: 12, cap: 3}", true},
		{"the file held rules then", map[string]any{"market_rate": mr(-0.01), "sensitivity": 12.0, "floor": 0.5, "cap": 3.0}, true,
			firstValue{[]any{map[string]any{"value": map[string]any{}}}, true}, "", false},
		{"parts in the kind's order", map[string]any{"market_rate": mr(-0.015), "sensitivity": 12.0, "floor": 0.4, "cap": 3.0}, true, firstValue{}, " {market_rate: {spread: -0.015}, sensitivity: 12, floor: 0.4}", true},
		{"a nested part the file held, at the base's value", map[string]any{"market_rate": mr(-0.01), "sensitivity": 12.0, "floor": 0.5, "cap": 3.0}, true,
			firstValue{map[string]any{"market_rate": map[string]any{"spread": -0.01}}, true}, " {market_rate: {spread: -0.01}, sensitivity: 12}", true},
		{"the base's value", map[string]any{"market_rate": mr(-0.01), "sensitivity": 10.0, "floor": 0.5, "cap": 3.0}, true, firstValue{}, "", false},
		{"a part of the base's left out", map[string]any{"market_rate": mr(-0.01), "sensitivity": 12.0, "floor": 0.5}, true, firstValue{}, "", false},
		{"no base value", map[string]any{"market_rate": mr(-0.01), "sensitivity": 10.0, "floor": 0.5, "cap": 3.0}, false, firstValue{}, " {market_rate: {tenor: 5y, scalar: 1, spread: -0.01}, sensitivity: 10, floor: 0.5, cap: 3}", true},
	} {
		var b *yamlx.Node
		if c.over {
			b = doc.At("lapse.dynamic")
		}
		got, ok := ownMapText(kindVDynamicLapse, c.v, b, c.first, dir)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: %q %v, want %q %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// A file over a base: a key it did not hold when the session first found
// it on disk, made its own in the session (rules entered and saved), put
// back to the base's value is the base's again (left out, the file as it
// was). A key it held then stays its own at the base's value (a pin), as
// does every key it holds in a new session (no memory of the file).
func TestRulesPutBackOverABase(t *testing.T) {
	td := copyTree(t)
	p := filepath.Join(td, "sens", "put_back.yaml")
	head := "format_version: 2\n\nextends: ../liability_assumptions.yaml\nbasis_name: \"put back\"\n"
	save := func(s *Server, v any) map[string]any {
		t.Helper()
		req := reqFrom(apiGetDoc(t, s, docLiability, p, "preneed"), "preneed")
		req.Values["mortality.scalar"] = v
		if !slices.Contains(req.Overrides, "mortality.scalar") {
			req.Overrides = append(req.Overrides, "mortality.scalar")
		}
		if out := apiSaveDoc(t, s, req); out["saved"] != true {
			t.Fatalf("not saved: %v", out["errors"])
		}
		return parsedDoc(readFile(t, p))
	}
	base := apiGetDoc(t, &Server{}, docLiability, filepath.Join(td, "liability_assumptions.yaml"), "preneed").Values["mortality.scalar"]
	rules := []any{map[string]any{"when": map[string]any{"sex": "female"}, "value": 0.06}, map[string]any{"when": map[string]any{}, "value": 0.07}}

	// Made own in the session, put back: left out.
	os.WriteFile(p, []byte(head), 0o644)
	s := &Server{}
	save(s, rules)
	if own := save(s, base); ownScalar(own) != nil {
		t.Errorf("a key made own in the session, put back to the base's value, stays: %v", ownScalar(own))
	}
	// Held when first found: kept at the base's value.
	os.WriteFile(p, []byte(head+"mortality:\n  scalar: 1.25\n"), 0o644)
	if own := save(&Server{}, base); ownScalar(own) == nil {
		t.Errorf("a key the file held, set to the base's value, left out:\n%s", readFile(t, p))
	}
	// A new session over rules saved before it: kept.
	os.WriteFile(p, []byte(head), 0o644)
	save(&Server{}, rules)
	if own := save(&Server{}, base); ownScalar(own) == nil {
		t.Error("in a new session, a key the file holds, set to the base's value, left out")
	}
}

// ownScalar is the file's own mortality scalar (nil: not its own).
func ownScalar(own map[string]any) any {
	v, _ := lookup(own, "mortality.scalar")
	return v
}

// A part changed inside a nested map (the dynamic lapse's market rate's
// spread) is written alone: the map's other parts (its tenor and scalar)
// stay the base's, so a later change to the base reaches the file, which
// keeps its own spread and loads.
func TestNestedPartFollowsTheBase(t *testing.T) {
	td := copyTree(t)
	base := filepath.Join(td, "fia_flex.yaml")
	p := filepath.Join(td, "nested_child.yaml")
	os.WriteFile(p, []byte("format_version: 2\n\nextends: fia_flex.yaml\nbasis_name: child\n"), 0o644)
	s := &Server{}
	req := reqFrom(apiGetDoc(t, s, docLiability, p, "fia"), "fia")
	// The page's one rule for every policy.
	rules, _ := jsonRound(req.Values["lapse.dynamic"]).([]any)
	var dyn, mr map[string]any
	if len(rules) == 1 {
		r, _ := rules[0].(map[string]any)
		dyn, _ = r["value"].(map[string]any)
		mr, _ = dyn["market_rate"].(map[string]any)
	}
	if mr == nil {
		t.Fatalf("test setup: no market rate in %v", req.Values["lapse.dynamic"])
	}
	mr["spread"] = -0.02
	req.Values["lapse.dynamic"] = rules
	if !slices.Contains(req.Overrides, "lapse.dynamic") {
		req.Overrides = append(req.Overrides, "lapse.dynamic")
	}
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	saved := string(readFile(t, p))
	if strings.Contains(saved, "tenor") || strings.Contains(saved, "scalar") {
		t.Errorf("the spread changed wrote the base's tenor or scalar as the file's own:\n%s", saved)
	}
	// The base's tenor changes: the file follows it, keeping its spread.
	b := string(readFile(t, base))
	os.WriteFile(base, []byte(strings.Replace(b, "market_rate: {tenor: 5y,", "market_rate: {tenor: 7y,", 1)), 0o644)
	doc, _, _, err := yamlx.LoadMergedWith(p, assumptions.Options(nil))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	doc.At("lapse.dynamic.market_rate").Decode(&got)
	if fmt.Sprint(got["tenor"]) != "7y" || fmt.Sprint(got["spread"]) != "-0.02" || fmt.Sprint(got["scalar"]) != "1" {
		t.Errorf("merged over the changed base, the market rate is %v, want tenor 7y, scalar 1, spread -0.02", got)
	}
	// It loads as its base does (the base alone asks for this fixture's
	// scenarios: the same messages, no other).
	msg := func(path string) string {
		_, err := assumptions.LoadBasis(path)
		if err == nil {
			return ""
		}
		return strings.ReplaceAll(err.Error(), path, "FILE")
	}
	if got, want := msg(p), msg(base); got != want {
		t.Errorf("the saved file loads as\n%s\nwant as its base\n%s", got, want)
	}
}
