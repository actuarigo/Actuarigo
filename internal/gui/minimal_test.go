package gui

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/goccy/go-yaml"
)

// Minimal liability files, shared by the option and default tests: each
// product's new-product template (the file the page writes for a new
// product, TestBlankProductSaves) completed with the smallest valid inputs.
// A blank template does not load: it needs a mortality table, and UL and IUL
// also a COI table and a surrender charge table, ISWL a COI table and a
// PUA purchase rate table. The tables are testdata's,
// so the tests run on a fresh clone.

var (
	templatesOnce sync.Once
	templates     map[string]map[string]any
	templatesErr  error
)

// testdataFile is the absolute path of a file in testdata.
func testdataFile(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("../../testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// completions are the keys each product's template is given, beyond the
// mortality table every product needs.
func completions(t *testing.T, product string) map[string]any {
	ul := map[string]any{
		"coi.table":                       testdataFile(t, "ul_coi_select_ultimate.csv"),
		"surrender_charge_per_1000.table": testdataFile(t, "ul_sc_per_1000.csv"),
	}
	out := map[string]any{}
	// The inputs a product's layout leaves blank: their field defaults.
	if l, ok := productLayouts[product]; ok {
		l.walk(func(it layoutItem, chunk string) {
			if f, ok := fieldByKey(it.Key); ok && it.BlankStart && !f.Defaulted && chunk == "" { // a Defaulted key left out loads at its default (UI02_2d)
				out[it.Key] = f.Default
			}
		})
	}
	out["mortality.table"] = testdataFile(t, "no_mortality.csv")
	switch product {
	case projection.ProductUL:
		for k, v := range ul {
			out["universal_life."+k] = v
		}
	case projection.ProductIUL:
		for k, v := range ul {
			out["indexed_universal_life."+k] = v
		}
	case projection.ProductISWL:
		out["interest_sensitive_whole_life.coi.table"] = testdataFile(t, "ul_coi_select_ultimate.csv")
		out["interest_sensitive_whole_life.pua_purchase_rate.table"] = testdataFile(t, "par/pua_purchase_rate.csv")
	}
	return out
}

// minimalLiability is a copy of a product's completed template, as a YAML
// tree to edit (setKey, deleteKey) and write (writeDoc).
func minimalLiability(t *testing.T, product string) map[string]any {
	t.Helper()
	templatesOnce.Do(func() {
		templates = map[string]map[string]any{}
		dir, err := os.MkdirTemp("", "actuarigo_templates")
		if err != nil {
			templatesErr = err
			return
		}
		defer os.RemoveAll(dir)
		s := &Server{}
		for _, p := range projection.ProductTypes {
			path := filepath.Join(dir, p+".yaml")
			d := apiGetDoc(t, s, docLiability, path, p)
			req := reqFrom(withPath(d, path), p)
			req.Draft = true // a blank product: written though it does not load yet
			apiSaveDoc(t, s, req)
			raw, err := os.ReadFile(path)
			if err != nil {
				templatesErr = err
				return
			}
			var doc map[string]any
			if err := yaml.Unmarshal(raw, &doc); err != nil {
				templatesErr = err
				return
			}
			templates[p] = doc
		}
	})
	if templatesErr != nil {
		t.Fatal(templatesErr)
	}
	doc := deepCopy(templates[product]).(map[string]any)
	for k, v := range completions(t, product) {
		setKey(doc, k, v)
	}
	return doc
}

func deepCopy(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = deepCopy(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = deepCopy(e)
		}
		return out
	}
	return v
}

// setKey sets a dotted key, making the maps above it. A part ending in []
// is a list's first item (made when the list is empty).
func setKey(doc map[string]any, key string, v any) {
	parts := strings.Split(key, ".")
	cur := doc
	for _, part := range parts[:len(parts)-1] {
		if name, ok := strings.CutSuffix(part, "[]"); ok {
			list, _ := cur[name].([]any)
			if len(list) == 0 {
				list = []any{map[string]any{}}
			}
			cur[name] = list
			cur = list[0].(map[string]any)
			continue
		}
		next, ok := cur[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[part] = next
		}
		cur = next
	}
	cur[parts[len(parts)-1]] = v
}

// deleteKey removes a dotted key (no-op when absent).
func deleteKey(doc map[string]any, key string) {
	parts := strings.Split(key, ".")
	cur := doc
	for _, part := range parts[:len(parts)-1] {
		if name, ok := strings.CutSuffix(part, "[]"); ok {
			list, _ := cur[name].([]any)
			if len(list) == 0 {
				return
			}
			cur = list[0].(map[string]any)
			continue
		}
		next, ok := cur[part].(map[string]any)
		if !ok {
			return
		}
		cur = next
	}
	delete(cur, parts[len(parts)-1])
}

// writeDoc writes a YAML tree to a file in dir and returns its path.
func writeDoc(t *testing.T, dir, name string, doc map[string]any) string {
	t.Helper()
	raw, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// testPolicy is the policy the per-policy comparisons resolve.
var testPolicy = assumptions.Policy{Sex: assumptions.Male, IssueAge: 45, PlanCode: "A"}

// loadLiability loads a liability file for a product: the basis (checked
// against the product's feature table) and its values for testPolicy.
func loadLiability(product, path string) (assumptions.PolicyBasis, error) {
	b, err := assumptions.LoadBasis(path)
	if err != nil {
		return assumptions.PolicyBasis{}, err
	}
	if err := projection.CheckBasis(product, b); err != nil {
		return assumptions.PolicyBasis{}, err
	}
	return b.For(testPolicy)
}

// Every product's completed template loads.
func TestMinimalLiabilityFilesLoad(t *testing.T) {
	dir := t.TempDir()
	for _, p := range projection.ProductTypes {
		path := writeDoc(t, dir, p+".yaml", minimalLiability(t, p))
		if _, err := loadLiability(p, path); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}
