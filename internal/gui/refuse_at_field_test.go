package gui

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fieldCopy copies the frozen fixtures (the files at testdata's top level)
// to a temporary testdata folder, the repository's tables beside it, and
// returns the copy of name in it.
func fieldCopy(t *testing.T, name string) string {
	t.Helper()
	root := t.TempDir()
	td := filepath.Join(root, "testdata")
	if err := os.MkdirAll(td, 0o755); err != nil {
		t.Fatal(err)
	}
	des, err := os.ReadDir("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, de := range des {
		if de.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("../../testdata", de.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(td, de.Name()), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tables, _ := filepath.Abs("../../tables")
	if err := os.Symlink(tables, filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(td, name)
}

// fieldSave opens the product file at path as the page does, sets key to
// v and saves it: the answer, the file before and the file after.
func fieldSave(t *testing.T, path, product, key string, v any) (map[string]any, []byte, []byte) {
	t.Helper()
	s := fixtureRun(t, path)
	d := apiGetDoc(t, s, docLiability, path, product)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d.Values[key] = v
	r := apiSaveDoc(t, s, docReq{Kind: docLiability, Path: path, Product: product, Values: d.Values})
	after, _ := os.ReadFile(path)
	return r, before, after
}

// everyone is a varied number's value as the page sends one value for
// every policy: one rule with no conditions.
func everyone(v float64) []any {
	return []any{map[string]any{"when": map[string]any{}, "value": v}}
}

func joinedErrors(r map[string]any) string {
	var out []string
	list, _ := r["errors"].([]any)
	for _, e := range list {
		s, _ := e.(string)
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

// A value the loader refuses for its range is not saved: the answer is
// saved false with the message in the page's words at the field, and the
// file is left byte for byte as it was (IV_source_input_abuse.md B1;
// IV_source_minus_one.md row 18). The value one step inside the range
// saves and loads.
func TestRangeErrorNotSaved(t *testing.T) {
	for _, c := range []struct {
		file, product, key string
		v, inside          any
		want               string
	}{
		{"liability_assumptions.yaml", "preneed", "mortality.scalar", everyone(-1), everyone(1.1), "Mortality scalar = -1 must not be negative"},
		{"liability_assumptions_wl.yaml", "whole_life", "mortality.scalar", everyone(-1), everyone(0), "Mortality scalar = -1 must not be negative"},
		{"liability_assumptions_ulsg.yaml", "ul", "universal_life.charges.policy_fee_monthly", everyone(-10), everyone(0), "Policy fee = -10 must not be negative"},
		{"liability_assumptions_term.yaml", "term", "discount_rate", -1.0, -0.9999, "Discount rate = -1 must be greater than -1"},
		{"liability_assumptions_term.yaml", "term", "discount_rate", -1.5, -0.9999, "Discount rate = -1.5 must be greater than -1"},
	} {
		t.Run(c.file+"/"+c.key, func(t *testing.T) {
			path := fieldCopy(t, c.file)
			r, before, after := fieldSave(t, path, c.product, c.key, c.v)
			if r["saved"] != false || r["ok"] != false || r["mode"] != nil {
				t.Errorf("answer %v", r)
			}
			if !bytes.Equal(before, after) {
				t.Errorf("the file changed:\n%s", after)
			}
			if got := joinedErrors(r); got != c.want {
				t.Errorf("errors %q, want %q", got, c.want)
			}
			if !messageAt(r, c.key) {
				t.Errorf("the message is not at %s: %v", c.key, r["messages"])
			}
			r, before, after = fieldSave(t, path, c.product, c.key, c.inside)
			if r["saved"] != true || r["ok"] != true || bytes.Equal(before, after) {
				t.Errorf("one step inside: %v", r)
			}
		})
	}
}

// A range error the file already had (on a key the save does not change)
// does not stop the save: it is written, the error listed, as today.
func TestRangeErrorUntouchedSaves(t *testing.T) {
	path := fieldCopy(t, "liability_assumptions_term.yaml")
	raw, _ := os.ReadFile(path)
	bad := strings.Replace(string(raw), "\ndiscount_rate: 0.05\n", "\ndiscount_rate: -1\n", 1)
	if bad == string(raw) {
		t.Fatal("not the fixture this test knows")
	}
	os.WriteFile(path, []byte(bad), 0o644)
	r, before, after := fieldSave(t, path, "term", "mortality.scalar", everyone(0.95))
	if r["saved"] != true || r["ok"] != false || bytes.Equal(before, after) {
		t.Errorf("answer %v", r)
	}
	if got := joinedErrors(r); !strings.Contains(got, "Discount rate = -1 must be greater than -1") {
		t.Errorf("errors %q", got)
	}
	// The bad value changed to another bad value is the save's: refused.
	r, before, after = fieldSave(t, path, "term", "discount_rate", -2.0)
	if r["saved"] != false || !bytes.Equal(before, after) || joinedErrors(r) != "Discount rate = -2 must be greater than -1" {
		t.Errorf("another bad value: %v", r)
	}
}

// A blank is never refused: a field left blank saves as today.
func TestBlankNotRefused(t *testing.T) {
	path := fieldCopy(t, "liability_assumptions_term.yaml")
	r, _, after := fieldSave(t, path, "term", "discount_rate", nil)
	if r["saved"] != true {
		t.Errorf("answer %v\n%s", r, after)
	}
}

// messageAt reports whether a save's messages place one at key.
func messageAt(r map[string]any, key string) bool {
	list, _ := r["messages"].([]any)
	for _, m := range list {
		refs, _ := m.(map[string]any)["refs"].([]any)
		for _, ref := range refs {
			if ref.(map[string]any)["key"] == key {
				return true
			}
		}
	}
	return false
}

// A file that is merely incomplete (a limited death benefit switched on
// with no schedule yet) is saved as today, with today's message.
func TestIncompleteStillSaved(t *testing.T) {
	path := fieldCopy(t, "liability_assumptions.yaml")
	none := []any{map[string]any{"when": map[string]any{}, "value": map[string]any{"periods": []any{}}}}
	r, before, after := fieldSave(t, path, "preneed", "limited_death_benefit", none)
	if r["saved"] != true || r["ok"] != false || bytes.Equal(before, after) {
		t.Errorf("answer %v", r)
	}
	if got, want := joinedErrors(r), "Limited death benefit: periods: give at least one period (to_month, face_share)"; got != want {
		t.Errorf("errors %q, want %q", got, want)
	}
}

// A projection's own date that breaks its range is not written: its own
// file is left as it was; one inside the range is written (PJ1a: the dates
// are saved with the projection's own document).
func TestProjectionOverrideRangeNotSaved(t *testing.T) {
	s, model := projectionsModel(t)
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "create", Name: "p5", Lines: []string{"fda"}}); code != 200 {
		t.Fatalf("create: %d %s", code, body)
	}
	own := filepath.Join(model, "projections", "p5.projection.yaml")
	save := func(years float64) map[string]any {
		d := apiGetDoc(t, s, docProjection, own, "")
		values := map[string]any{}
		for k, v := range d.Values {
			values[k] = v
		}
		values["horizon_years"] = years
		return apiSaveDoc(t, s, docReq{Kind: docProjection, Path: own, Values: values})
	}
	before, _ := os.ReadFile(own)
	if r := save(-5); r["saved"] == true || !strings.Contains(joinedErrors(r), "Projection horizon = -5 must be positive") {
		t.Errorf("-5 years: %v", r)
	}
	if after, _ := os.ReadFile(own); !bytes.Equal(before, after) {
		t.Errorf("the own file after -5 years:\n%s", after)
	}
	if r := save(1); r["saved"] != true {
		t.Fatalf("one year: %v", r)
	}
	before, _ = os.ReadFile(own)
	if r := save(0); r["saved"] == true || !strings.Contains(joinedErrors(r), "Projection horizon = 0 must be positive") {
		t.Errorf("0 years: %v", r)
	}
	if after, _ := os.ReadFile(own); !bytes.Equal(before, after) {
		t.Errorf("the own file after 0 years:\n%s", after)
	}
}

// VM-20 net premium reserve starting rate, 10 years or less, at -1, -1.5
// and 0.25 (IV_source_minus_one.md row 13; the range is IV1b's): not
// saved, the valuation file as it was, the message at the row in its
// label's words; 0.035 saves.
func TestNPRSeedRefusedAtField(t *testing.T) {
	s, dir, _ := up2bServer(t)
	file := filepath.Join(dir, "a", "valuation.yaml")
	const seed = "block:us_stat.vm20.npr_rates.seed"
	for _, c := range []struct{ v, want string }{
		{"-1", "10 years or less = -1 is outside [0, 0.2]"},
		{"-1.5", "10 years or less = -1.5 is outside [0, 0.2]"},
		{"0.25", "10 years or less = 0.25 is outside [0, 0.2]"},
	} {
		before, _ := os.ReadFile(file)
		var page map[string]any
		code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"members": map[string]any{seed: map[string]any{"le10": c.v}}}, &page)
		after, _ := os.ReadFile(file)
		var got []string
		for _, r := range asList(page["refused"]) {
			m := r.(map[string]any)
			got = append(got, m["input"].(string)+": "+m["text"].(string))
		}
		if code != http.StatusOK || !bytes.Equal(before, after) || strings.Join(got, " | ") != seed+": "+c.want {
			t.Errorf("%s: %d, refused %q, file changed %v", c.v, code, got, !bytes.Equal(before, after))
		}
	}
	var page map[string]any
	if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", map[string]any{"members": map[string]any{seed: map[string]any{"le10": "0.035"}}}, &page); code != http.StatusOK || len(asList(page["refused"])) != 0 {
		t.Errorf("0.035: %d %v", code, page["refused"])
	}
	if raw, _ := os.ReadFile(file); !strings.Contains(string(raw), "le10: 0.035") {
		t.Errorf("0.035 not written:\n%s", raw)
	}
}
