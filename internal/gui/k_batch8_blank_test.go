package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// K batch 8 (ACT-179, ACT-195, ACT-207): what a page sends once a field is
// cleared, its last rule or item removed, or a feature switched on with
// nothing typed is a blank: it saves, and loads as the key left out.

func kb8Text(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ACT-179: a rate source with none of its parts is a blank, at a
// document's own key and in an item; a part alone is not.
func TestBlankRateSource(t *testing.T) {
	f := assumptionField{Key: "rate", Kind: kindRateSource}
	for _, c := range []struct {
		v    any
		want bool
	}{
		{map[string]any{}, true},
		{map[string]any{"rate": nil}, true},
		{map[string]any{"rate": ""}, true},
		{map[string]any{"rate": 0.0}, false},
		{map[string]any{"tenor": "5y"}, false},
		{map[string]any{"scalar": 1.1}, false},
		{0.02, false},
		{nil, false},
	} {
		if got := blankRate(f, c.v); got != c.want {
			t.Errorf("blankRate(%v) = %v", c.v, got)
		}
	}
	m, err := rawItem([]assumptionField{f}, map[string]any{"rate": map[string]any{"rate": nil}})
	if err != nil || len(m) != 0 {
		t.Errorf("an item's cleared rate: %v %v", m, err)
	}
}

func TestCashRateClears(t *testing.T) {
	const own = "# kept\nformat_version: 1\nasset_overlay: rules\nlabel: Rules\nforbid: [borrowing]\n"
	path := filepath.Join(t.TempDir(), "rules.yaml")
	if err := os.WriteFile(path, []byte(own), 0o644); err != nil {
		t.Fatal(err)
	}
	s := fixtureRun(t, fieldCopy(t, "liability_assumptions_ul.yaml"))
	set := func(key string, v any) {
		t.Helper()
		d := apiGetDoc(t, s, docAssetOverlay, path, "")
		req := docReq{Kind: docAssetOverlay, Path: path, Values: viaJSON(t, d.Values)}
		req.Values[key] = v
		if r := apiSaveDoc(t, s, req); r["ok"] != true {
			t.Fatalf("%s = %v: %v", key, v, r)
		}
	}
	for _, key := range []string{"cash.rate", "cash.borrowing_rate"} {
		set(key, map[string]any{"rate": 0.02})
		if !strings.Contains(kb8Text(t, path), "0.02") {
			t.Fatalf("%s not written", key)
		}
		set(key, map[string]any{"rate": nil})
		if got := kb8Text(t, path); got != own {
			t.Errorf("%s cleared:\n%s", key, got)
		}
	}
}

// kb8Save sets key to v on the file at path (a sensitivity: its own).
func kb8Save(t *testing.T, s *Server, path, product, key string, v any) map[string]any {
	t.Helper()
	d := apiGetDoc(t, s, docLiability, path, product)
	req := reqFrom(d, product)
	req.Values = viaJSON(t, d.Values)
	req.Values[key] = viaJSON(t, map[string]any{"x": v})["x"]
	if req.Extends != "" {
		req.Overrides = append(req.Overrides, key)
	}
	return apiSaveDoc(t, s, req)
}

// ACT-195: every rule removed is the key left out; over a base that gives
// the key, none.
func TestLastRuleRemoved(t *testing.T) {
	const key = "universal_life.coi.additive"
	const rules = "    additive:\n      - {issue_age: 30-39, sex: M, value: 0.0011}\n"
	path := fieldCopy(t, "liability_assumptions_ul.yaml")
	plain := kb8Text(t, path)
	ruled := strings.Replace(plain, "  coi:\n", "  coi:\n"+rules, 1)
	if ruled == plain {
		t.Fatal("fixture moved")
	}
	os.WriteFile(path, []byte(ruled), 0o644)
	s := fixtureRun(t, path)
	over := filepath.Join(filepath.Dir(path), "over.yaml")
	os.WriteFile(over, []byte("extends: "+filepath.Base(path)+"\n"), 0o644)
	if r := kb8Save(t, s, over, "ul", key, []any{}); r["ok"] != true || !strings.Contains(kb8Text(t, over), "additive: ~") {
		t.Errorf("over a base: %v\n%s", r, kb8Text(t, over))
	}
	if r := kb8Save(t, s, path, "ul", key, []any{}); r["ok"] != true {
		t.Fatalf("not saved: %v", r)
	}
	if got := kb8Text(t, path); got != plain {
		t.Errorf("the rest of the file changed")
	}
}

// ACT-207: a feature switched on with nothing typed saves on a product and
// on a sensitivity, stays on when read again, and loads.
func TestFeatureOnBlankSaves(t *testing.T) {
	blankRule := []any{map[string]any{"when": map[string]any{}, "value": nil}}
	for _, c := range []struct {
		base, product, key string
		v                  any
		holds              string
	}{
		{"liability_assumptions_term.yaml", "term", "riders", []any{}, "riders: []"},
		{"liability_assumptions_ul.yaml", "ul", "riders", []any{}, "riders: []"},
		{"liability_assumptions_ul.yaml", "ul", "universal_life.secondary_guarantees", []any{}, "secondary_guarantees: []"},
		{"liability_assumptions_fda.yaml", "fda", "account_value.contract.market_value_adjustment", blankRule, "market_value_adjustment: {}"},
		{"liability_assumptions_fia.yaml", "fia", "fixed_indexed_annuity.contract.market_value_adjustment", blankRule, "market_value_adjustment: {}"},
	} {
		for _, sens := range []bool{false, true} {
			name := c.product + " " + c.key
			path := fieldCopy(t, c.base)
			s := fixtureRun(t, path)
			if sens {
				name += " sensitivity"
				over := filepath.Join(filepath.Dir(path), "over.yaml")
				os.WriteFile(over, []byte("extends: "+c.base+"\n"), 0o644)
				path = over
			}
			if r := kb8Save(t, s, path, c.product, c.key, c.v); r["ok"] != true {
				t.Errorf("%s: %v", name, r)
				continue
			}
			if got := kb8Text(t, path); !strings.Contains(got, c.holds) && !strings.Contains(got, "- {value: {}}") {
				t.Errorf("%s: the file does not keep it on:\n%s", name, got)
			}
			if v := apiGetDoc(t, s, docLiability, path, c.product).Values[c.key]; v == nil {
				t.Errorf("%s: reads back off", name)
			}
		}
	}
}

// The last item removed where the file cannot do without it: refused in
// the page's words, the file that ran kept byte for byte.
func TestLastItemNeededKept(t *testing.T) {
	path := fieldCopy(t, "liability_assumptions_iul.yaml")
	s := fixtureRun(t, path)
	if err := s.saveCheck(docReq{Kind: docLiability, Path: path, Product: "iul"}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	r := kb8Save(t, s, path, "iul", "indexed_universal_life.secondary_guarantees", []any{})
	after, _ := os.ReadFile(path)
	if r["saved"] != false || r["refused"] != true || !bytes.Equal(before, after) {
		t.Errorf("saved %v refused %v, file kept %v", r["saved"], r["refused"], bytes.Equal(before, after))
	}
	msg := joinedErrors(r)
	t.Log(msg)
	for _, k := range []string{"when_guaranteed", "scalar_while", "secondary_guarantees", "expected a"} {
		if strings.Contains(msg, k) {
			t.Errorf("the message names %q: %s", k, msg)
		}
	}
}

// A list by year with no value (ACT-436) is left out of a document's file, and
// is ~ over a base; one with no blank meaning is sent as it is, to be refused.
func TestClearedBlanks(t *testing.T) {
	const key = "defaults.scalar_by_projection_year"
	for _, c := range []struct {
		name    string
		req     docReq
		key     string
		empty   bool // still an empty list
		blanked []string
	}{
		{"a class", docReq{Kind: docAssetClass, Values: map[string]any{key: []any{}}}, key, false, nil},
		{"a stress", docReq{Kind: docPortfolioStress, Extends: "base.yaml", Overrides: []string{key}, Values: map[string]any{key: []any{}}}, key, false, []string{key}},
		{"a stress not setting it", docReq{Kind: docPortfolioStress, Extends: "base.yaml", Values: map[string]any{key: []any{}}}, key, false, nil},
		{"every portfolio", docReq{Kind: docPortfolioStress, AllLines: true, Overrides: []string{key}, Values: map[string]any{key: []any{}}}, key, false, []string{key}},
		{"a generator's shifts", docReq{Kind: docGenerator, Values: map[string]any{"forward.shifts": []any{}}}, "forward.shifts", true, nil},
	} {
		got := clearedBlanks(c.req)
		if l, ok := got.Values[c.key].([]any); ok != c.empty || !slices.Equal(got.Blanked, c.blanked) {
			t.Errorf("%s: %v, blanked %v", c.name, l, got.Blanked)
		}
		if _, ok := c.req.Values[c.key].([]any); !ok {
			t.Errorf("%s: the request's own values changed", c.name)
		}
	}
	kept := docReq{Kind: docAssetClass, Values: map[string]any{key: []any{0.0}}}
	if l, _ := clearedBlanks(kept).Values[key].([]any); len(l) != 1 {
		t.Errorf("a list with a zero became %v", l)
	}
}

// Every number field, and every other with a blank meaning (a table, the sale
// priority), of every kind saved over a base, and of an every-portfolio file
// (ACT-439): cleared, its key is written ~, never left out
// for the base's value to run under a page that says blank. Only a field with
// no blank meaning is left to the base, and its page then shows the base's.
func TestClearedNumbersWritten(t *testing.T) {
	number := regexp.MustCompile(`^(v_)?(number|integer|vector)$|^map$|^rate_source$`)
	noBlank := []string{"strategy cash.rate", "strategy cash.borrowing_rate"}
	var left []string
	for kind := range overrideKinds {
		sch, err := schemaFor(kind)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range sch.Fields {
			if !number.MatchString(f.Kind) && f.Blank == "" && f.BlankDefault == nil {
				continue
			}
			var cleared any
			if isVarying(f.Kind) {
				cleared = []any{map[string]any{"when": map[string]any{}, "value": nil}}
			}
			values := map[string]any{f.Key: cleared}
			for _, req := range []docReq{{Extends: "base.yaml"}, {AllLines: true}} {
				req.Kind, req.Overrides, req.Values = kind, []string{f.Key}, values
				got := clearedBlanks(req)
				if !reflect.DeepEqual(values, map[string]any{f.Key: cleared}) {
					t.Errorf("%s %s: the request's own values changed", kind, f.Key)
				}
				switch {
				case f.Key == "nier":
					if got.Values[f.Key] != 0.0 || len(got.Blanked) > 0 {
						t.Errorf("nier: %v, blanked %v, want 0 written", got.Values[f.Key], got.Blanked)
					}
				case f.Blank == "" && f.BlankDefault == nil:
					if name := string(kind) + " " + f.Key; !slices.Contains(left, name) {
						left = append(left, name)
					}
				case !slices.Equal(got.Blanked, []string{f.Key}):
					t.Errorf("%s %s: blanked %v", kind, f.Key, got.Blanked)
				}
				// Scaled or left on Base, it is not blank.
				req.Operators = map[string]fieldOp{f.Key: {Op: "times", Operand: 2}}
				if got := clearedBlanks(req); len(got.Blanked) > 0 {
					t.Errorf("%s %s scaled: blanked %v", kind, f.Key, got.Blanked)
				}
				req.Operators, req.Overrides = nil, nil
				if got := clearedBlanks(req); len(got.Blanked) > 0 {
					t.Errorf("%s %s on Base: blanked %v", kind, f.Key, got.Blanked)
				}
			}
		}
	}
	if slices.Sort(left); !slices.Equal(left, slices.Sorted(slices.Values(noBlank))) {
		t.Errorf("fields with no blank meaning: %v, want %v", left, noBlank)
	}
	// The statements' rate stays none where they earn the portfolios' income,
	// which takes no rate.
	req := docReq{Kind: docFinancials, Extends: "base.yaml", Overrides: []string{"nier"}, Values: map[string]any{"nier": nil, "investment_income": "asset_portfolio"}}
	if got := clearedBlanks(req); got.Values["nier"] != nil || !slices.Equal(got.Blanked, []string{"nier"}) {
		t.Errorf("nier under asset_portfolio: %v, blanked %v", got.Values["nier"], got.Blanked)
	}
}

// A key a file holds blank keeps how the file writes it.
func TestWriteBlankedKeepsForm(t *testing.T) {
	const text = "investment_expense: null\ncalls:\n  threshold:\n"
	got, err := writeBlanked([]byte(text), []string{"investment_expense", "calls.threshold"})
	if err != nil || string(got) != text {
		t.Errorf("%v: %q", err, got)
	}
}

// A key the file holds blank that the save no longer sets (Base picked) leaves
// the file, on every kind saved over a base and on an every-portfolio file.
func TestBlanksReverted(t *testing.T) {
	for kind := range overrideKinds {
		sch, err := schemaFor(kind)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range sch.Fields {
			raw, err := writeBlanked([]byte("format_version: 3\n"), []string{f.Key})
			if err != nil {
				t.Fatal(err)
			}
			if got := blanksReverted(sch, docReq{Kind: kind}, raw); len(got) != 1 || !got[f.Key] {
				t.Errorf("%s %s on Base: %v", kind, f.Key, got)
			}
			if got := blanksReverted(sch, docReq{Kind: kind, Overrides: []string{f.Key}}, raw); len(got) != 0 {
				t.Errorf("%s %s kept blank: %v", kind, f.Key, got)
			}
		}
	}
}

// One entry of several cleared in a map a document sets over its base (a
// strategy's weights and targets, the earned rate by product) is written as
// none, not left for the base's to come back, and the others stay as given.
// Every such map is here: a new one fails until it has a case.
func TestClearedMapEntryOverABase(t *testing.T) {
	bases := map[string]string{
		"strategy weights":        "weights: {one: 0.6, two: 0.4}\n",
		"strategy targets":        "targets: {one: 0.4, two: 0.6}\n",
		"financials nier_by_line": "nier_by_line: {one: 0.04, two: 0.03}\n",
	}
	for kind := range overrideKinds {
		sch, err := schemaFor(kind)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range sch.Fields {
			if f.Kind != kindMap {
				continue
			}
			name := string(kind) + " " + f.Key
			base, ok := bases[name]
			if !ok {
				t.Errorf("%s: a map with no case here", name)
				continue
			}
			delete(bases, name)
			p := filepath.Join(t.TempDir(), "base.yaml")
			if err := os.WriteFile(p, []byte("format_version: 3\n"+base), 0o644); err != nil {
				t.Fatal(err)
			}
			own := map[string]any{f.Key: map[string]any{"one": 0.5}}
			req := docReq{Kind: kind, Extends: p, Overrides: []string{f.Key}, Values: own}
			(&Server{}).assetRemovalOverrides(sch, req, []byte("format_version: 3\nextends: base.yaml\n"), own)
			raw, _ := own[f.Key].(rawYAML)
			if want := map[string]any{"one": 0.5, "two": nil}; !reflect.DeepEqual(raw.v, want) {
				t.Errorf("%s, one entry cleared: %v, want %v", name, own[f.Key], want)
			}
		}
	}
	for name := range bases {
		t.Errorf("%s is no longer a map", name)
	}
}
