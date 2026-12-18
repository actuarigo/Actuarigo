package gui

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/goccy/go-yaml"
)

// getOverrides opens a file in the assumption manager.
// getOverrides opens a file in overrides mode through /api/doc.
func getOverrides(t *testing.T, path, product string) docResp {
	t.Helper()
	d := apiGetDoc(t, fixtureRun(t, path), docLiability, path, product)
	if errs := onlyStillNeeded(d.Errors); len(errs) > 0 {
		t.Fatal(errs)
	}
	return d
}

// saveOverrides saves a file in overrides mode: the overrides named, from
// values.
func saveOverrides(t *testing.T, path, product, extends string, values map[string]any, overrides []string) map[string]any {
	t.Helper()
	return apiSaveDoc(t, fixtureRun(t, path), docReq{Kind: docLiability, Path: path, Product: product, Values: viaJSON(t, values), Extends: extends, Overrides: overrides})
}

func topKeys(t *testing.T, path string) []string {
	t.Helper()
	raw, _ := os.ReadFile(path)
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var out []string
	var walk func(prefix string, m map[string]any)
	walk = func(prefix string, m map[string]any) {
		for k, v := range m {
			if sub, ok := v.(map[string]any); ok && len(sub) > 0 {
				walk(prefix+k+".", sub)
				continue
			}
			out = append(out, prefix+k)
		}
	}
	walk("", doc)
	sort.Strings(out)
	return out
}

// A file that extends another opens with its merged values and the keys it
// sets; Save writes only those keys, plus extends and basis_name; Revert
// takes a key out; switching a block off writes ~ (all through /api/doc); and the merged values
// load to the same basis as the saved file.
func TestOverridesMode(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	// A middle base with a dynamic lapse block, extending the FDA fixture.
	mid := filepath.Join(dir, "fda_dyn.yaml")
	os.WriteFile(mid, []byte("extends: "+td+"/liability_assumptions_fda.yaml\nbasis_name: fda dyn\ndynamic_lapse: {market_rate: {tenor: 5y}, sensitivity: 10, floor: 0.5, cap: 3}\n"), 0o644)
	os.MkdirAll(filepath.Join(dir, "sens"), 0o755)
	child := filepath.Join(dir, "sens", "fda_x.yaml")
	os.WriteFile(child, []byte("extends: ../fda_dyn.yaml\nbasis_name: \"fda x\"\n"), 0o644)

	r := getOverrides(t, child, "fda")
	if got := r.Overrides; !slices.Equal(got, []string{"basis_name"}) {
		t.Fatalf("overrides %v", got)
	}
	if r.Extends != "../fda_dyn.yaml" {
		t.Fatalf("extends %v", r.Extends)
	}
	ext := r.ExtendsPath
	values := r.Values
	if values["lapse.dynamic"] == nil || values["account_value.crediting"] == nil {
		t.Fatal("the form should show the merged values")
	}

	// Change one field and save: the file has extends, basis_name and it.
	values["lapse.scalar"] = []any{map[string]any{"when": map[string]any{}, "value": 0.8}}
	if out := saveOverrides(t, child, "fda", ext, values, []string{"basis_name", "lapse.scalar"}); !loads(out) {
		t.Fatalf("save: %v", out)
	}
	if got := topKeys(t, child); !slices.Equal(got, []string{"basis_name", "extends", "format_version", "lapse.scalar"}) {
		t.Fatalf("saved keys %v", got)
	}
	if raw, _ := os.ReadFile(child); !strings.Contains(string(raw), "extends: ../fda_dyn.yaml\n") {
		t.Errorf("extends should stay relative:\n%s", raw)
	}
	// The merged values load to the same basis as the saved file.
	r = getOverrides(t, child, "fda")
	if got := r.Overrides; !slices.Equal(got, []string{"basis_name", "lapse.scalar"}) {
		t.Fatalf("overrides after save %v", got)
	}
	sch, err := schemaFor(docLiability)
	if err != nil {
		t.Fatal(err)
	}
	old, err := liabilityToOld(sch, viaJSON(t, r.Values)) // the page's values as the emitter reads them, as a save does
	if err != nil {
		t.Fatal(err)
	}
	full, err := emitAssumptions(old, filepath.Dir(child))
	if err != nil {
		t.Fatal(err)
	}
	fullPath := filepath.Join(filepath.Dir(child), "merged.yaml")
	os.WriteFile(fullPath, full, 0o644)
	opts := fixtureOptions(t, child) // the same scenario files for both
	want, err := assumptions.LoadBasisWith(fullPath, opts)
	if err != nil {
		t.Fatalf("%v\n%s", err, full)
	}
	got, err := assumptions.LoadBasisWith(child, opts)
	if err != nil {
		t.Fatal(err)
	}
	sameBasis(t, want, got, string(full))

	// Revert: the key is gone.
	if out := saveOverrides(t, child, "fda", ext, getOverrides(t, child, "fda").Values, []string{"basis_name"}); !loads(out) {
		t.Fatalf("save: %v", out)
	}
	if got := topKeys(t, child); !slices.Equal(got, []string{"basis_name", "extends", "format_version"}) {
		t.Fatalf("after revert %v", got)
	}

	// Switching the dynamic lapse block off writes lapse.dynamic: ~.
	values = getOverrides(t, child, "fda").Values
	values["lapse.dynamic"] = nil
	if out := saveOverrides(t, child, "fda", ext, values, []string{"basis_name", "lapse.dynamic"}); !loads(out) {
		t.Fatalf("save: %v", out)
	}
	raw, _ := os.ReadFile(child)
	if !strings.Contains(string(raw), "\nlapse:\n  dynamic: ~\n") {
		t.Fatalf("expected lapse.dynamic: ~ in\n%s", raw)
	}
	b, err := loadFixture(t, child)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.DynamicLapse.Values()) != 0 {
		t.Error("the block should be removed")
	}
	if r := getOverrides(t, child, "fda"); r.Values["lapse.dynamic"] != nil || !slices.Contains(r.Overrides, "lapse.dynamic") {
		t.Errorf("a removed block shows as off and overridden: %v", r.Overrides)
	}

	// A map-valued assumption is written as a rule list, so it replaces the
	// base's whole: a crediting rule with no issue rate drops the base's,
	// and its renewal on the earned rate is the issue rate's source too.
	values = getOverrides(t, child, "fda").Values
	values["account_value.crediting"] = []any{map[string]any{"when": map[string]any{}, "value": map[string]any{"guarantee_months": 12.0, "stub": map[string]any{"rate": 0.04}, "renewal": map[string]any{"earned_rate": "portfolio", "scalar": 1.0}, "floor": 0.01}}}
	if out := saveOverrides(t, child, "fda", ext, values, []string{"basis_name", "account_value.crediting"}); out["saved"] != true {
		t.Fatalf("save: %v", out)
	}
	if b, err := loadFixture(t, child); err != nil {
		t.Fatalf("crediting override: %v", err)
	} else if c := b.CreditingRules(); len(c) != 1 || !c[0].Issue.Portfolio || !c[0].Renewal.Portfolio || c[0].Stub.Rate != 0.04 {
		t.Errorf("crediting should be the stub and the earned rate alone: %+v", c)
	}
}
