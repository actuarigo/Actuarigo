package gui

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

var updateLists = flag.Bool("update-lists", false, "rewrite testdata/gui_lists from the list edit tests")

// changedLines lists the lines of b that are not in a (by position-free
// comparison), as a quick measure of what a save touched.
func changedLines(a, b []byte) []string {
	old := map[string]int{}
	for _, l := range strings.Split(string(a), "\n") {
		old[l]++
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if old[l] > 0 {
			old[l]--
			continue
		}
		out = append(out, l)
	}
	return out
}

// One edit rewrites that key's line only, and the file loads with it.
func TestDocEditOneValue(t *testing.T) {
	td := copyTree(t)
	s := &Server{}
	p := filepath.Join(td, "liability_assumptions_fda.yaml")
	before, _ := os.ReadFile(p)
	d := apiGetDoc(t, s, docLiability, p, "fda")
	d.Values["mortality.scalar"] = []any{map[string]any{"when": map[string]any{}, "value": 1.1}}
	out := apiSaveDoc(t, s, reqFrom(d, "fda"))
	if !loads(out) || out["mode"] != "patched" {
		t.Fatalf("%v", out)
	}
	after, _ := os.ReadFile(p)
	if ch := changedLines(before, after); len(ch) != 1 || strings.TrimSpace(ch[0]) != "scalar: 1.1" {
		t.Errorf("changed lines %q", ch)
	}
	b, err := assumptions.LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	if v := b.MortalityScalar.Values(); len(v) != 1 || v[0] != 1.1 {
		t.Errorf("scalar %v", v)
	}
}

// mortality.improvement is optional (default none): a file without it opens
// with the feature off, and saves without it.
func TestDocImprovementAbsentStaysAbsent(t *testing.T) {
	td := copyTree(t)
	s := &Server{}
	p := filepath.Join(td, "liability_assumptions_fda.yaml")
	raw, _ := os.ReadFile(p)
	block := `  improvement: {scale: ../tables/USA_Improvements/scale_g2_anb.csv, type: generational, base_year: 2012}
`
	if !strings.Contains(string(raw), block) {
		t.Fatal("test setup: improvement block not found in the FDA file")
	}
	os.WriteFile(p, []byte(strings.Replace(string(raw), block, "", 1)), 0o644)
	d := apiGetDoc(t, s, docLiability, p, "fda")
	if v, ok := d.Values["mortality.improvement"]; ok && v != nil {
		t.Errorf("mortality.improvement opens as %v, want absent", v)
	}
	d.Values["mortality.scalar"] = []any{map[string]any{"when": map[string]any{}, "value": 1.1}}
	if out := apiSaveDoc(t, s, reqFrom(d, "fda")); !loads(out) {
		t.Fatalf("%v", out)
	}
	after, _ := os.ReadFile(p)
	if strings.Contains(string(after), "improvement") {
		t.Errorf("saved with an improvement key:\n%s", after)
	}
	if _, err := assumptions.LoadBasis(p); err != nil {
		t.Fatal(err)
	}
}

// listEdit opens a fixture, edits one list field's items, saves, and
// checks the result against testdata/gui_lists/NAME (rewritten with
// -update-lists after a look).
func listEdit(t *testing.T, fixture, product, key, golden string, edit func(items []any) []any) {
	t.Helper()
	td := copyTree(t)
	s := &Server{}
	p := filepath.Join(td, fixture)
	if product == projection.ProductUL {
		// The maturity age the UL page requires (SPEC_38f), at the
		// loader's default.
		raw, _ := os.ReadFile(p)
		os.WriteFile(p, []byte(strings.Replace(string(raw), "\nuniversal_life:\n", "\nuniversal_life:\n  maturity_age: 0\n", 1)), 0o644)
	}
	before, _ := os.ReadFile(p)
	d := apiGetDoc(t, s, docLiability, p, product)
	items, _ := d.Values[key].([]any)
	if len(items) < 3 {
		t.Fatalf("%s: %d items", key, len(items))
	}
	d.Values[key] = edit(items)
	out := apiSaveDoc(t, s, reqFrom(d, product))
	// A fixture leaving out a key saves clean: a blank is never an error
	// (UI02_2a).
	if out["saved"] != true || out["ok"] != true || out["mode"] != "patched" {
		t.Fatalf("%v", out)
	}
	after, _ := os.ReadFile(p)
	gp := filepath.Join("../../testdata/gui_lists", golden)
	if *updateLists {
		os.MkdirAll(filepath.Dir(gp), 0o755)
		os.WriteFile(gp, after, 0o644)
	}
	want, err := os.ReadFile(gp)
	if err != nil {
		t.Fatalf("%v (run with -update-lists)", err)
	}
	if !bytes.Equal(after, want) {
		t.Errorf("%s: the saved file differs from %s:\n%s", fixture, gp, firstDiff(want, after))
	}
	// Outside the list, the file is as it was.
	beforeLines, afterLines := strings.Split(string(before), "\n"), strings.Split(string(after), "\n")
	if beforeLines[0] != afterLines[0] || beforeLines[len(beforeLines)-1] != afterLines[len(afterLines)-1] {
		t.Error("the save touched the file outside the list")
	}
}

func itemName(it any) string { s, _ := it.(map[string]any)["name"].(string); return s }

// Add, reorder and remove on the FIA strategies and the ULSG guarantees.
func TestDocEditLists(t *testing.T) {
	edit := func(items []any) []any {
		// Remove the second, move the last to the front, add a copy of the
		// first at the end under a new name.
		items = slices.Delete(slices.Clone(items), 1, 2)
		last := items[len(items)-1]
		items = append([]any{last}, items[:len(items)-1]...)
		cp := map[string]any{}
		for k, v := range items[1].(map[string]any) {
			cp[k] = v
		}
		cp["name"] = itemName(items[1]) + "_COPY"
		return append(items, cp)
	}
	listEdit(t, "liability_assumptions_fia.yaml", "fia", "fixed_indexed_annuity.strategies", "fia_strategies.yaml", edit)
	listEdit(t, "liability_assumptions_ulsg.yaml", "ul", "universal_life.secondary_guarantees", "ulsg_guarantees.yaml", edit)
}

// In overrides mode, reverting a field to the base takes its key out of the
// file, and overriding one more adds only that key.
func TestDocEditOverrides(t *testing.T) {
	td := copyTree(t)
	s := &Server{}
	p := filepath.Join(td, "sens", "preneed_mort_up_10.yaml")
	d := apiGetDoc(t, s, docLiability, p, "preneed")
	if d.ExtendsPath == "" || !slices.Contains(d.Overrides, "mortality.scalar") {
		t.Fatalf("not opened in overrides mode: %+v", d.Overrides)
	}
	// Revert the scalar; override the discount rate.
	req := reqFrom(d, "preneed")
	req.Overrides = slices.DeleteFunc(slices.Clone(d.Overrides), func(k string) bool { return k == "mortality.scalar" })
	req.Overrides = append(req.Overrides, "discount_rate")
	req.Values["discount_rate"] = 0.04
	out := apiSaveDoc(t, s, req)
	// The base gives no maturity age: blank, none, never needed (UI02_2a),
	// as its lapse rates ([]) are none (SPEC_E1b).
	if errs := fmt.Sprint(out["errors"]); out["saved"] != true || out["mode"] != "patched" || errs != "[]" {
		t.Fatalf("%v", out)
	}
	got, _ := os.ReadFile(p)
	want := "# TEST FIXTURE. Made up for testing: preneed mortality +10%.\nformat_version: 2\n\nextends: ../liability_assumptions.yaml\nbasis_name: \"preneed mort_up_10\"\ndiscount_rate: 0.04\n"
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
