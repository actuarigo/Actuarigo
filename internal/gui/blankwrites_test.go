package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A field's BlankWrites is its declared blank meaning (the loader's blank
// tag, BlankDefault), every element of it: Default writes what the page
// says Default is, never another number.
func TestBlankWritesIsDeclaredBlank(t *testing.T) {
	n := 0
	for _, f := range assumptionFields {
		if f.BlankWrites == nil {
			continue
		}
		n++
		if f.BlankDefault == nil {
			t.Errorf("%s: BlankWrites with no declared blank", f.Key)
			continue
		}
		want, ok := f.BlankDefault.Number()
		if !ok {
			t.Errorf("%s: BlankWrites over a blank that is not a number (%q)", f.Key, f.BlankDefault.Value)
			continue
		}
		xs, isList := f.BlankWrites.([]any)
		if !isList || len(xs) == 0 {
			t.Errorf("%s: BlankWrites %v is not a list", f.Key, f.BlankWrites)
			continue
		}
		for _, x := range xs {
			if v, _ := num(x); v != want {
				t.Errorf("%s: BlankWrites %v, its declared blank %v", f.Key, f.BlankWrites, want)
			}
		}
		if f.DependsOn == nil {
			t.Errorf("%s: BlankWrites with no DependsOn: a blank written everywhere is not a blank", f.Key)
		}
	}
	if n == 0 {
		t.Fatal("no field has BlankWrites (post_level_term.flat_multiple should)")
	}
}

// blankRulesWritten writes each blank as the value: none or blanked as one
// rule for every policy; a blank rule (none, an empty list) as that rule
// at the value; a value with no blank and a rule read as written (raw)
// stay as they are.
func TestBlankRulesWritten(t *testing.T) {
	one := []any{1.0}
	every := []any{map[string]any{"when": map[string]any{}, "value": one}}
	for name, c := range map[string]struct {
		v       any
		blanked bool
		want    any
		ok      bool
	}{
		"none":         {nil, false, every, true},
		"blanked":      {[]any{map[string]any{"when": map[string]any{}, "value": []any{1.3}}}, true, every, true},
		"no rules":     {[]any{}, false, every, true},
		"blank rule":   {[]any{map[string]any{"when": map[string]any{}, "value": nil}}, false, every, true},
		"empty list":   {[]any{map[string]any{"when": map[string]any{}, "value": []any{}}}, false, every, true},
		"given":        {[]any{map[string]any{"when": map[string]any{}, "value": []any{1.3, 1.1}}}, false, nil, false},
		"explicit one": {[]any{map[string]any{"when": map[string]any{}, "value": []any{1.0}}}, false, nil, false},
		"raw":          {[]any{map[string]any{"when": map[string]any{}, "raw": map[string]any{"from_table": "x.csv"}}}, false, nil, false},
		"rest blank": {[]any{map[string]any{"when": map[string]any{"plan": []any{"T10"}}, "value": []any{1.2}}, map[string]any{"when": map[string]any{}, "value": nil}}, false,
			[]any{map[string]any{"when": map[string]any{"plan": []any{"T10"}}, "value": []any{1.2}}, map[string]any{"when": map[string]any{}, "value": one}}, true},
	} {
		got, ok := blankRulesWritten(c.v, c.blanked, one)
		if ok != c.ok {
			t.Errorf("%s: ok %v, want %v", name, ok, c.ok)
		}
		if c.ok && !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %#v, want %#v", name, got, c.want)
		}
		if !c.ok && !reflect.DeepEqual(got, c.v) {
			t.Errorf("%s: changed to %#v", name, got)
		}
	}
}

// act166Block is a post-level term block on the flat multiple method with
// the multiples given.
func act166Block(multiples string) string {
	return "post_level_term:\n  art_premium_per_1000: {start_age: 50, rates: [3.05, 3.26, 3.56, 3.9, 4.26]}\n  art_policy_fee_annual: 65\n" +
		"  shock_lapse_by_jump_ratio: [[1.0, 0.0], [1.5, 0.40], [2.0, 0.65]]\n  deterioration_effectiveness: 0.75\n" +
		"  deterioration_method: flat_multiple\n  flat_multiple: " + multiples + "\n"
}

// act166File writes the term fixture with act166Block(multiples) and
// returns its path.
func act166File(t *testing.T, td, multiples string) string {
	t.Helper()
	p := filepath.Join(td, "liability_assumptions_term.yaml")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, append(raw, act166Block(multiples)...), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// act166Save opens the term file as the page does, sets the multiples'
// value and saves; it returns the answer.
func act166Save(t *testing.T, s *Server, path string, v any) map[string]any {
	t.Helper()
	d := apiGetDoc(t, s, docLiability, path, "term")
	req := reqFrom(d, "term")
	req.Values["post_level_term.flat_multiple"] = v
	return apiSaveDoc(t, s, req)
}

// multiplesOf is the multiples a loaded basis gives a T10 policy.
func multiplesOf(t *testing.T, path string) []float64 {
	t.Helper()
	b, err := assumptions.LoadBasis(path)
	if err != nil {
		t.Fatalf("the saved file does not load: %v", err)
	}
	pb, err := b.For(assumptions.Policy{Sex: assumptions.Male, IssueAge: 35, PlanCode: "T10"})
	if err != nil {
		t.Fatal(err)
	}
	var out []float64
	for y := 1; y <= 3; y++ {
		out = append(out, pb.PLT.FlatMultiple.At(y))
	}
	return out
}

func everyRule(v any) []any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }

// ACT-166 (K34): the multiples on Default, a blank, an explicit 1, other
// schedules and repeated saves, through the save the page makes. Each
// save loads; Default and a blank write the declared multiple of 1 every
// year, the same file as an explicit 1; the rest of the file is kept.
func TestFlatMultipleDefaultSaves(t *testing.T) {
	td := copyTree(t)
	s := &Server{}
	path := act166File(t, td, "[1.3, 1.1]")
	original, _ := os.ReadFile(path)
	if got := multiplesOf(t, path); !reflect.DeepEqual(got, []float64{1.3, 1.1, 1.1}) {
		t.Fatalf("the fixture's multiples %v", got)
	}
	// No edit: the file as it was.
	if out := act166Save(t, s, path, everyRule([]any{1.3, 1.1})); !loads(out) {
		t.Fatalf("no edit: %v", out)
	} else if after, _ := os.ReadFile(path); !bytes.Equal(original, after) {
		t.Fatalf("no edit changed the file:\n%s", after)
	}
	rest := func() string {
		raw, _ := os.ReadFile(path)
		var keep []string
		for _, l := range strings.Split(string(raw), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(l), "flat_multiple:") {
				keep = append(keep, l)
			}
		}
		return strings.Join(keep, "\n")
	}
	kept := rest()
	steps := []struct {
		name string
		v    any
		line string
		want []float64
	}{
		{"Default", everyRule(nil), "flat_multiple: [1]", []float64{1, 1, 1}},
		{"explicit 1.2", everyRule([]any{1.2}), "flat_multiple: [1.2]", []float64{1.2, 1.2, 1.2}},
		{"an empty value", everyRule([]any{}), "flat_multiple: [1]", []float64{1, 1, 1}},
		{"a schedule", everyRule([]any{1.5, 1.25, 1}), "flat_multiple: [1.5, 1.25, 1]", []float64{1.5, 1.25, 1}},
		{"no rules", []any{}, "flat_multiple: [1]", []float64{1, 1, 1}},
		{"explicit 1", everyRule([]any{1.0}), "flat_multiple: [1]", []float64{1, 1, 1}},
		{"Default again", everyRule(nil), "flat_multiple: [1]", []float64{1, 1, 1}},
	}
	var defaultText []byte
	for _, st := range steps {
		out := act166Save(t, s, path, st.v)
		if !loads(out) {
			t.Fatalf("%s: %v", st.name, out)
		}
		raw, _ := os.ReadFile(path)
		if !strings.Contains(string(raw), "\n  "+st.line+"\n") {
			t.Errorf("%s: want %q in\n%s", st.name, st.line, raw)
		}
		if got := rest(); got != kept {
			t.Errorf("%s: the rest of the file changed:\n%s", st.name, got)
		}
		if got := multiplesOf(t, path); !reflect.DeepEqual(got, st.want) {
			t.Errorf("%s: multiples %v, want %v", st.name, got, st.want)
		}
		switch st.name {
		case "Default":
			defaultText = raw
		case "explicit 1", "Default again":
			if !bytes.Equal(raw, defaultText) {
				t.Errorf("%s: a different file from Default's", st.name)
			}
		}
	}
	// A blank rest rule beside a given rule: the rest at 1.
	out := act166Save(t, s, path, []any{
		map[string]any{"when": map[string]any{"plan": []any{"T10"}}, "value": []any{1.2}},
		map[string]any{"when": map[string]any{}, "value": nil}})
	if !loads(out) {
		t.Fatalf("a blank rest rule: %v", out)
	}
	b, err := assumptions.LoadBasis(path)
	if err != nil {
		t.Fatal(err)
	}
	for plan, want := range map[string]float64{"T10": 1.2, "T20": 1} {
		pb, err := b.For(assumptions.Policy{Sex: assumptions.Male, IssueAge: 35, PlanCode: plan})
		if err != nil {
			t.Fatal(err)
		}
		if got := pb.PLT.FlatMultiple.At(1); got != want {
			t.Errorf("a blank rest rule: plan %s multiple %v, want %v", plan, got, want)
		}
	}
}

// A multiple that is not positive is refused at its field, the file kept
// byte for byte; the method other than Flat multiple leaves the multiples
// out (Default, as before); the other methods and settings are kept.
func TestFlatMultipleRefusedAndOtherMethods(t *testing.T) {
	td := copyTree(t)
	s := &Server{}
	path := act166File(t, td, "[1.3, 1.1]")
	before, _ := os.ReadFile(path)
	for _, bad := range []any{everyRule([]any{0.0}), everyRule([]any{1.2, -1.0})} {
		out := act166Save(t, s, path, bad)
		if out["saved"] != false || out["refused"] != true {
			t.Errorf("%v: %v", bad, out)
		}
		if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
			t.Fatalf("%v: the file changed:\n%s", bad, after)
		}
		if msg := strings.Join(texts(out["errors"]), " "); !strings.Contains(msg, "Deterioration multiple by post-level year") || strings.Contains(msg, "flat_multiple") {
			t.Errorf("%v: refusal %q, want the field's label and no key name", bad, msg)
		}
	}
	// The static method with the multiples on Default: none written.
	d := apiGetDoc(t, s, docLiability, path, "term")
	req := reqFrom(d, "term")
	req.Values["post_level_term.deterioration_method"] = "static"
	req.Values["post_level_term.flat_multiple"] = everyRule(nil)
	if out := apiSaveDoc(t, s, req); !loads(out) {
		t.Fatalf("static: %v", out)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "flat_multiple:") || !strings.Contains(string(raw), "deterioration_method: static") {
		t.Errorf("static with Default multiples:\n%s", raw)
	}
	for _, keep := range []string{"art_policy_fee_annual: 65", "deterioration_effectiveness: 0.75", "shock_lapse_by_jump_ratio:"} {
		if !strings.Contains(string(raw), keep) {
			t.Errorf("static: %q lost:\n%s", keep, raw)
		}
	}
	if _, err := assumptions.LoadBasis(path); err != nil {
		t.Errorf("static: %v", err)
	}
}

// Over a base. A sensitivity's Default (blanked: the page's key: ~) is its
// own multiple of 1, not a removal leaving the method without multiples;
// a file's own multiples put back to a base that gives none are refused,
// the file kept byte for byte.
func TestFlatMultipleOverABase(t *testing.T) {
	td := copyTree(t)
	s := &Server{}
	base := act166File(t, td, "[1.3, 1.1]")
	sens := filepath.Join(td, "sens", "act166_fm.yaml")
	os.MkdirAll(filepath.Dir(sens), 0o755)
	os.WriteFile(sens, []byte("format_version: 2\n\nextends: ../liability_assumptions_term.yaml\npost_level_term:\n  flat_multiple: [1.2]\n"), 0o644)
	d := apiGetDoc(t, s, docLiability, sens, "term")
	req := reqFrom(d, "term")
	req.Values["post_level_term.flat_multiple"] = nil
	req.Blanked = []string{"post_level_term.flat_multiple"}
	if out := apiSaveDoc(t, s, req); !loads(out) {
		t.Fatalf("the sensitivity's Default: %v", out)
	}
	raw, _ := os.ReadFile(sens)
	if !strings.Contains(string(raw), "flat_multiple: [1]") || strings.Contains(string(raw), "~") {
		t.Errorf("the sensitivity's Default:\n%s", raw)
	}
	if got := multiplesOf(t, sens); !reflect.DeepEqual(got, []float64{1, 1, 1}) {
		t.Errorf("the sensitivity's Default: multiples %v", got)
	}
	if got := multiplesOf(t, base); !reflect.DeepEqual(got, []float64{1.3, 1.1, 1.1}) {
		t.Errorf("the base changed: %v", got)
	}

	// A product over a base with no post-level term: its own multiples
	// put back to the base (none) are refused.
	own := filepath.Join(td, "act166_own.yaml")
	plain := filepath.Join(td, "act166_plain.yaml")
	orig, _ := os.ReadFile(filepath.Join(td, "liability_assumptions_term.yaml"))
	i := bytes.Index(orig, []byte("post_level_term:"))
	os.WriteFile(plain, orig[:i], 0o644)
	os.WriteFile(own, []byte("format_version: 2\n\nextends: act166_plain.yaml\n"+act166Block("[1.3, 1.1]")), 0o644)
	if _, err := assumptions.LoadBasis(own); err != nil {
		t.Fatalf("the product over a base does not load: %v", err)
	}
	before, _ := os.ReadFile(own)
	d = apiGetDoc(t, s, docLiability, own, "term")
	req = reqFrom(d, "term")
	var kept []string
	for _, k := range req.Overrides {
		if k != "post_level_term.flat_multiple" {
			kept = append(kept, k)
		}
	}
	if len(kept) == len(req.Overrides) {
		t.Fatalf("the multiples are not the file's own: %v", req.Overrides)
	}
	req.Overrides = kept
	req.Values["post_level_term.flat_multiple"] = nil
	out := apiSaveDoc(t, s, req)
	if out["saved"] != false {
		t.Errorf("Revert to a base with no multiples: %v", out)
	}
	if after, _ := os.ReadFile(own); !bytes.Equal(before, after) {
		t.Fatalf("Revert to a base with no multiples changed the file:\n%s", after)
	}
	if msg := strings.Join(texts(out["errors"]), " "); !strings.Contains(msg, "Deterioration multiple by post-level year") || strings.Contains(msg, "flat_multiple") {
		t.Errorf("the refusal %q, want the field's label and no key name", msg)
	}
}
