package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// ACT-258: on a product's or a sensitivity's file that loads, a save giving
// a field a value it cannot take (a fraction where a whole number is
// needed, a number where only a table file is read) is refused as a value
// outside its range is: saved false, the file byte for byte as it was, the
// message at the field in the page's words. The corrected value then saves,
// reopens and loads as a file written by hand. A blank, a table file not
// there yet, a flat improvement rate, a whole number written 95.0, a file
// that did not load before, and an unrelated error the file already had
// keep their behavior.

// act258Rule is one rule as the page sends it.
func act258Rule(when map[string]any, v any) map[string]any {
	if when == nil {
		when = map[string]any{}
	}
	return map[string]any{"when": when, "value": v}
}

// act258Improvement is an improvement rule's value; a scale under tables/
// is written from the repository's tables folder, absolute, so a product
// and a sensitivity a folder down name the same file.
func act258Improvement(scale any) map[string]any {
	if p, ok := scale.(string); ok && strings.HasPrefix(p, "../tables/") {
		abs, _ := filepath.Abs("../../" + strings.TrimPrefix(p, "../"))
		scale = abs
	}
	return map[string]any{"scale": scale, "type": "generational", "base_year": 2012.0}
}

var (
	act258Female = map[string]any{"sex": "female", "issue_age": []any{40.0, 59.0}}
	act258Male   = map[string]any{"sex": "male"}
	act258Scale  = "../tables/USA_Improvements/scale_g2_anb.csv"
)

// act258Case is one of the four inputs the sweep found, on a product or a
// sensitivity over one.
type act258Case struct {
	name, base, product, key string
	sens                     bool  // a sensitivity over base
	bad, good                []any // three rules: the bad ones, then corrected
	words                    []string
	control                  string // the corrected rules as a hand-written file's key
}

func act258Cases() []act258Case {
	stopBad := []any{act258Rule(act258Female, 0.0123), act258Rule(act258Male, 0.0456), act258Rule(nil, 95.0)}
	stopGood := []any{act258Rule(act258Female, 85.0), act258Rule(act258Male, 90.0), act258Rule(nil, 95.0)}
	impBad := []any{act258Rule(act258Female, act258Improvement(0.0123)), act258Rule(act258Male, act258Improvement(0.0456)), act258Rule(nil, act258Improvement(act258Scale))}
	impGood := []any{act258Rule(act258Female, act258Improvement(act258Scale)), act258Rule(act258Male, map[string]any{"rate": 0.01, "type": "generational", "base_year": 2012.0}), act258Rule(nil, act258Improvement(act258Scale))}
	stopWords := []string{"Premium stop age = 0.0123 must be a whole number", "Premium stop age = 0.0456 must be a whole number"}
	impWords := []string{"improvement scale 0.0123: give a table file", "improvement scale 0.0456: give a table file"}
	stopControl := "  premium_stop_age: [{sex: female, issue_age: [40, 59], value: 85}, {sex: male, value: 90}, {value: 95}]\n"
	impControl := "  improvement: [{sex: female, issue_age: [40, 59], value: {scale: SCALE, type: generational, base_year: 2012}}, {sex: male, value: {rate: 0.01, type: generational, base_year: 2012}}, {value: {scale: SCALE, type: generational, base_year: 2012}}]\n"
	return []act258Case{
		{"iul product stop age", "liability_assumptions_iul.yaml", "iul", "indexed_universal_life.premium_stop_age", false, stopBad, stopGood, stopWords, stopControl},
		{"iul sensitivity stop age", "liability_assumptions_iul.yaml", "iul", "indexed_universal_life.premium_stop_age", true, stopBad, stopGood, stopWords, stopControl},
		{"fda product improvement", "liability_assumptions_fda.yaml", "fda", "mortality.improvement", false, impBad, impGood, impWords, impControl},
		{"fdag sensitivity improvement", "fda_glwb.yaml", "fda", "mortality.improvement", true, impBad, impGood, impWords, impControl},
		{"fia sensitivity improvement", "liability_assumptions_fia.yaml", "fia", "mortality.improvement", true, impBad, impGood, impWords, impControl},
	}
}

// act258File is the file the case saves: the base product's copy, or a
// sensitivity extending it.
func act258File(t *testing.T, c act258Case) string {
	t.Helper()
	path := fieldCopy(t, c.base)
	if !c.sens {
		return path
	}
	dir := filepath.Join(filepath.Dir(path), "sens")
	os.MkdirAll(dir, 0o755)
	over := filepath.Join(dir, "more_"+c.product+".yaml")
	if err := os.WriteFile(over, []byte("extends: ../"+c.base+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return over
}

// act258Save sets the case's key to rules on the file at path, as the page
// saves it (overrides mode on a sensitivity).
func act258Save(t *testing.T, s *Server, c act258Case, path string, rules []any, draft bool) map[string]any {
	t.Helper()
	d := apiGetDoc(t, s, docLiability, path, c.product)
	req := reqFrom(d, c.product)
	req.Values = viaJSON(t, d.Values)
	req.Values[c.key] = viaJSON(t, map[string]any{"x": rules})["x"]
	req.Draft = draft
	if req.Extends != "" && !slices.Contains(req.Overrides, c.key) {
		req.Overrides = append(slices.Clone(req.Overrides), c.key)
	}
	return apiSaveDoc(t, s, req)
}

func act258Check(t *testing.T, s *Server, c act258Case, path string) error {
	t.Helper()
	return s.saveCheck(docReq{Kind: docLiability, Path: path, Product: c.product})
}

func TestTypedValueRefusedFileKept(t *testing.T) {
	for _, c := range act258Cases() {
		t.Run(c.name, func(t *testing.T) {
			path := act258File(t, c)
			s := fixtureRun(t, path)
			if err := act258Check(t, s, c, path); err != nil {
				t.Fatalf("the starting file does not load: %v", err)
			}
			before, _ := os.ReadFile(path)
			base, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "..", c.base))
			r := act258Save(t, s, c, path, c.bad, false)
			after, _ := os.ReadFile(path)
			if r["saved"] != false || r["ok"] != false || r["refused"] != true {
				t.Errorf("answer: saved %v ok %v refused %v, want false false true", r["saved"], r["ok"], r["refused"])
			}
			if !bytes.Equal(before, after) {
				t.Errorf("the file changed:\n%s", after)
			}
			if c.sens {
				if b2, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "..", c.base)); !bytes.Equal(base, b2) {
					t.Error("the base file changed")
				}
			}
			got := joinedErrors(r)
			t.Logf("refused: %q", got)
			for _, w := range c.words {
				if !strings.Contains(got, w) {
					t.Errorf("errors %q lack %q", got, w)
				}
			}
			if strings.Contains(got, c.key) || strings.Contains(got, "universal_life") {
				t.Errorf("the message names a key: %q", got)
			}
			if !messageAt(r, c.key) {
				m, _ := json.Marshal(r["messages"])
				t.Errorf("no message at %s: %s", c.key, m)
			}
			if err := act258Check(t, s, c, path); err != nil {
				t.Errorf("the kept file does not load: %v", err)
			}
			// Corrected: saved, reopened with the rules, and loaded as the
			// same rules written by hand.
			r = act258Save(t, s, c, path, c.good, false)
			if r["saved"] != true || r["ok"] != true {
				t.Fatalf("corrected: %v", r)
			}
			d := apiGetDoc(t, fixtureRun(t, path), docLiability, path, c.product)
			if rules, _ := d.Values[c.key].([]any); len(rules) != 3 {
				t.Errorf("reopened: %s = %v", c.key, d.Values[c.key])
			}
			act258SameAsControl(t, c, path)
		})
	}
}

// act258SameAsControl compares the corrected file's loaded rules with a
// hand-written control of the same base: each branch (female 40–59, male,
// everyone else) resolves alike.
func act258SameAsControl(t *testing.T, c act258Case, path string) {
	t.Helper()
	// The control: a file written by hand over the base as shipped (its
	// copy beside the saved file's base), setting the corrected rules.
	dir := filepath.Dir(path)
	if c.sens {
		dir = filepath.Dir(dir)
	}
	shipped, err := os.ReadFile(filepath.Join("../../testdata", c.base))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "shipped_"+c.base), shipped, 0o644)
	ctrl := filepath.Join(dir, "control_"+c.product+".yaml")
	block := map[string]string{"indexed_universal_life.premium_stop_age": "indexed_universal_life", "mortality.improvement": "mortality"}[c.key]
	abs, _ := filepath.Abs("../../tables/USA_Improvements/scale_g2_anb.csv")
	text := "extends: shipped_" + c.base + "\n" + block + ":\n" + strings.ReplaceAll(c.control, "SCALE", abs)
	os.WriteFile(ctrl, []byte(text), 0o644)
	opts := fixtureRun(t, path).runLiabilityOptions()
	got, err := assumptions.LoadBasisWith(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	want, err := assumptions.LoadBasisWith(ctrl, opts)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	defer func() {
		if len(seen) < 2 {
			t.Errorf("the branches resolve alike (%v): the comparison proves nothing", seen)
		}
	}()
	for _, p := range []assumptions.Policy{
		{Sex: assumptions.Female, IssueAge: 45}, {Sex: assumptions.Female, IssueAge: 65},
		{Sex: assumptions.Male, IssueAge: 45}, {Sex: assumptions.Male, IssueAge: 70},
	} {
		if c.key == "indexed_universal_life.premium_stop_age" {
			g, err1 := got.IndexedUniversalLife.UL.PremiumStopAge.For(p)
			w, err2 := want.IndexedUniversalLife.UL.PremiumStopAge.For(p)
			seen[fmt.Sprint(g)] = true
			if err1 != nil || err2 != nil || g != w {
				t.Errorf("%+v: stop age %v, control %v (%v %v)", p, g, w, err1, err2)
			}
			continue
		}
		g, err1 := got.Improvement.For(p)
		w, err2 := want.Improvement.For(p)
		if err1 != nil || err2 != nil {
			t.Fatal(err1, err2)
		}
		g, err1 = g.ForSex(p.Sex)
		w, err2 = w.ForSex(p.Sex)
		if err1 != nil || err2 != nil {
			t.Fatal(err1, err2)
		}
		for _, y := range []int{2030, 2050} {
			gf, wf := g.Factor(70, y, 2026), w.Factor(70, y, 2026)
			seen[fmt.Sprint(gf)] = true
			if gf != wf {
				t.Errorf("%+v %d: improvement factor %v, control %v", p, y, gf, wf)
			}
		}
	}
}

// What a save could do before, it still does.
func TestTypedValueIncrementalSavesKept(t *testing.T) {
	iul := act258Cases()[0]
	fda := act258Cases()[2]
	fdaSens := act258Cases()[3]
	t.Run("blank stop age saves", func(t *testing.T) {
		path := act258File(t, iul)
		s := fixtureRun(t, path)
		d := apiGetDoc(t, s, docLiability, path, iul.product)
		d.Values[iul.key] = nil
		r := apiSaveDoc(t, s, docReq{Kind: docLiability, Path: path, Product: iul.product, Values: d.Values})
		if r["saved"] != true || r["ok"] != true {
			t.Errorf("%v", r)
		}
	})
	t.Run("whole number written 95.0 and rules of whole numbers save", func(t *testing.T) {
		path := act258File(t, iul)
		s := fixtureRun(t, path)
		for _, rules := range [][]any{{act258Rule(nil, 95.0)}, iul.good} {
			if r := act258Save(t, s, iul, path, rules, false); r["saved"] != true || r["ok"] != true {
				t.Errorf("%v: %v", rules, r)
			}
		}
	})
	t.Run("a table file to come saves, listed", func(t *testing.T) {
		for _, c := range []act258Case{fda, fdaSens} {
			path := act258File(t, c)
			s := fixtureRun(t, path)
			before, _ := os.ReadFile(path)
			r := act258Save(t, s, c, path, []any{act258Rule(nil, act258Improvement("scale_to_come.csv"))}, false)
			after, _ := os.ReadFile(path)
			if r["saved"] != true || r["ok"] != false || r["refused"] == true || bytes.Equal(before, after) {
				t.Errorf("%s: saved %v ok %v refused %v", c.name, r["saved"], r["ok"], r["refused"])
			}
		}
	})
	t.Run("a flat improvement rate saves", func(t *testing.T) {
		path := act258File(t, fda)
		s := fixtureRun(t, path)
		r := act258Save(t, s, fda, path, []any{act258Rule(nil, map[string]any{"rate": 0.0123, "type": "generational", "base_year": 2012.0})}, false)
		if r["saved"] != true || r["ok"] != true {
			t.Errorf("%v", r)
		}
	})
	t.Run("a product that does not load yet still saves", func(t *testing.T) {
		// A product being finished (its surrender charge table not there
		// yet): a valid value saves and the file is listed, as before.
		path := act258File(t, iul)
		raw, _ := os.ReadFile(path)
		os.WriteFile(path, bytes.Replace(raw, []byte("table: ul_sc_per_1000.csv"), []byte("table: sc_to_come.csv"), 1), 0o644)
		s := fixtureRun(t, path)
		if act258Check(t, s, iul, path) == nil {
			t.Fatal("the file loads")
		}
		r := act258Save(t, s, iul, path, iul.good, false)
		if r["saved"] != true || r["ok"] != false {
			t.Errorf("valid value: %v", r)
		}
		// An invalid value there is treated as a value outside its range
		// is on the same file: the loader stops at the missing table before
		// its checks, so neither is found, and both are written as before.
		for _, v := range []struct {
			key   string
			rules []any
		}{{iul.key, iul.bad}, {"indexed_universal_life.charges.policy_fee_monthly", everyone(-10)}} {
			d := apiGetDoc(t, s, docLiability, path, iul.product)
			d.Values[v.key] = viaJSON(t, map[string]any{"x": v.rules})["x"]
			r := apiSaveDoc(t, s, docReq{Kind: docLiability, Path: path, Product: iul.product, Values: d.Values})
			if r["saved"] != true || r["refused"] == true {
				t.Errorf("%s on a file that does not load: saved %v refused %v", v.key, r["saved"], r["refused"])
			}
		}
	})
	t.Run("a fraction the file already had does not stop another save", func(t *testing.T) {
		path := act258File(t, iul)
		raw, _ := os.ReadFile(path)
		os.WriteFile(path, bytes.Replace(raw, []byte("  premium_stop_age: 95\n"), []byte("  premium_stop_age: 95.5\n"), 1), 0o644)
		s := fixtureRun(t, path)
		d := apiGetDoc(t, s, docLiability, path, iul.product)
		d.Values["indexed_universal_life.maturity_age"] = everyone(120)
		before, _ := os.ReadFile(path)
		r := apiSaveDoc(t, s, docReq{Kind: docLiability, Path: path, Product: iul.product, Values: d.Values})
		after, _ := os.ReadFile(path)
		if r["saved"] != true || r["ok"] != false || bytes.Equal(before, after) || !strings.Contains(joinedErrors(r), "95.5 must be a whole number") {
			t.Errorf("%v", r)
		}
	})
	t.Run("a valid rule beside invalid ones is named alone", func(t *testing.T) {
		path := act258File(t, fda)
		s := fixtureRun(t, path)
		r := act258Save(t, s, fda, path, fda.bad, false)
		got := joinedErrors(r)
		if strings.Contains(got, "scale_g2") || strings.Count(got, "give a table file") != 2 {
			t.Errorf("errors %q", got)
		}
	})
}

// IUL range errors (as on UL and FIA) are now refused at their field too:
// the IUL loader's rename of its halves' keys kept their type.
func TestIULRangeErrorRefused(t *testing.T) {
	path := fieldCopy(t, "liability_assumptions_iul.yaml")
	r, before, after := fieldSave(t, path, "iul", "indexed_universal_life.charges.policy_fee_monthly", everyone(-10))
	if r["saved"] != false || r["refused"] != true || !bytes.Equal(before, after) {
		t.Errorf("answer %v", r)
	}
	if got := joinedErrors(r); !strings.Contains(got, "-10 must not be negative") {
		t.Errorf("errors %q", got)
	}
}
