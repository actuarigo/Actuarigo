package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// declaredList is a list of numbers a loader declares: its key path ("[]" a
// list's item, "k" a map's), and whether it is a list of such lists.
type declaredList struct {
	path   []string
	nested bool
}

func isNumberType(t reflect.Type) bool { return t.Kind() >= reflect.Int && t.Kind() <= reflect.Float64 }

// ruleType is what a varying key's rules give (assumptions.Varying[T],
// HoldingRules[T]): T; nil for any other type.
func ruleType(t reflect.Type) reflect.Type {
	switch name := t.Name(); {
	case strings.HasPrefix(name, "HoldingRules["):
		return ruleType(t.Field(0).Type)
	case strings.HasPrefix(name, "Varying["):
		rules, _ := t.FieldByName("rules")
		value, _ := rules.Type.Elem().FieldByName("value")
		return value.Type
	}
	return nil
}

func declaredLists(t reflect.Type, path []string, depth int, out *[]declaredList) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if depth > 14 { // a type that holds itself
		return
	}
	at := func(k string) []string { return append(append([]string(nil), path...), k) }
	isList := func(t reflect.Type) bool { return t.Kind() == reflect.Slice || t.Kind() == reflect.Array }
	if r := ruleType(t); r != nil {
		declaredLists(r, path, depth+1, out)
		return
	}
	switch {
	case isList(t) && isNumberType(t.Elem()):
		*out = append(*out, declaredList{path, false})
	case isList(t) && isList(t.Elem()) && isNumberType(t.Elem().Elem()):
		*out = append(*out, declaredList{path, true})
	case isList(t):
		declaredLists(t.Elem(), at("[]"), depth+1, out)
	case t.Kind() == reflect.Map:
		declaredLists(t.Elem(), at("k"), depth+1, out)
	case t.Kind() == reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			name, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			switch {
			case strings.Contains(opts, "inline"):
				declaredLists(f.Type, path, depth+1, out)
			case !f.IsExported() && (isList(f.Type) && isNumberType(f.Type.Elem()) || ruleType(f.Type) != nil):
				declaredLists(f.Type, path, depth+1, out) // a type that reads its own YAML into it
			case f.IsExported() && name != "" && name != "-":
				declaredLists(f.Type, at(name), depth+1, out)
			}
		}
	}
}

func flowDoc(path []string, value string) string {
	if len(path) == 0 {
		return value
	}
	if path[0] == "[]" {
		return "[" + flowDoc(path[1:], value) + "]"
	}
	return "{" + path[0] + ": " + flowDoc(path[1:], value) + "}"
}

// Every list of numbers a loader declares refuses a blank inside it, naming
// its place: none reads one as 0. The lists are found from the loaders' own
// types, so a new one is checked here the day it is declared.
func TestBlankInEveryDeclaredList(t *testing.T) {
	shapes := map[string]any{
		"liability": assumptions.FileShape(), "portfolio": assets.PortfolioFileShape(), "asset class": assets.ClassFileShape(),
		"portfolio stress": assets.PortfolioLayerShape(), "strategy": assets.StrategyFileShape(), "overlay": assets.OverlayFileShape(),
		"financials": financials.FileShape(), "reinsurance": reinsurance.FileShape(), "market": scenarios.MarketFileShape(),
		"generator": generate.FileShape(), "projection": projection.SettingsFileShape(), "entities": projection.EntitiesFileShape(),
		"blocks": projection.BlocksFileShape(), "segments": projection.SegmentsFileShape(), "valuation": reporting.ValuationFileShape(),
		"sales plan": runner.PlanFileShape(), "sensitivities": runner.SensitivitiesFileShape(), "in-force format": layout.FileShape(),
		"run": runner.RunFile{},
	}
	total := 0
	for name, shape := range shapes {
		var lists []declaredList
		declaredLists(reflect.TypeOf(shape), nil, 0, &lists)
		total += len(lists)
		for _, l := range lists {
			for _, value := range []string{"[1, ~]", "[~]"} {
				if l.nested {
					value = "[[1, 2], " + value + "]"
				}
				doc := flowDoc(l.path, value)
				if err := yamlx.Decode([]byte(doc), reflect.New(reflect.TypeOf(shape)).Interface()); err == nil || !strings.Contains(err.Error(), "in the list is blank: give a number") {
					t.Errorf("%s: %s: %v", name, doc, err)
				}
			}
		}
	}
	if total < 150 { // 159 when written: the walk still reaches them
		t.Errorf("only %d lists of numbers found", total)
	}
}

// The page's words for it: the input's label, a link to it, and the rule.
func TestBlankInListWords(t *testing.T) {
	for _, c := range []struct{ value, want string }{
		{"[0.1, ~]", "lapse rates by policy year: number 2 in the list is blank: give a number (0 for none)"},
		{"[{sex: male, value: [0.1]}, {value: [0.1, ~]}]", "lapse rates by policy year: rule 2: number 2 in the list is blank: give a number (0 for none)"},
	} {
		path := t.TempDir() + "/zz.yaml"
		writeFile(t, path, "format_version: 2\nbasis_name: zz\nlapse:\n  rates_by_policy_year: "+c.value+"\n")
		_, err := assumptions.LoadBasis(path)
		found := false
		for _, m := range uiMessages(err) {
			if strings.HasSuffix(m.Text, c.want) && len(m.Refs) == 1 && m.Refs[0].Key == "lapse.rates_by_policy_year" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: the page says %v", c.value, uiTexts(err))
		}
	}
}

// A blank already in a list stops no save of another input, in a product's own
// file and in one based on another: the list is left as the file has it. One a
// save leaves in a list it changes is refused.
func TestBlankInListLeavesOtherInputs(t *testing.T) {
	for _, child := range []bool{false, true} {
		path := fieldCopy(t, "liability_assumptions_term.yaml")
		if child {
			base := filepath.Base(path)
			path = filepath.Join(filepath.Dir(path), "child.yaml")
			writeFile(t, path, "format_version: 3\nextends: "+base+"\nlapse:\n  rates_by_policy_year: [0.1, ~, 0.05]\n  additive: 0.002\n")
		} else {
			raw, _ := os.ReadFile(path)
			i, j := bytes.Index(raw, []byte("  rates_by_policy_year:")), bytes.Index(raw, []byte("paid_up_lapse:"))
			writeFile(t, path, string(raw[:i])+"  rates_by_policy_year: [0.1, ~, 0.05]\n  additive: 0.002\n"+string(raw[j:]))
		}
		save := func(key string, v any) (map[string]any, string) {
			s := fixtureRun(t, path)
			d := apiGetDoc(t, s, docLiability, path, "term")
			req := reqFrom(d, "term")
			req.Values = d.Values
			req.Values[key] = v
			if child && !slices.Contains(req.Overrides, key) {
				req.Overrides = append(req.Overrides, key)
			}
			r := apiSaveDoc(t, s, req)
			after, _ := os.ReadFile(path)
			return r, string(after)
		}
		r, after := save("lapse.additive", everyone(0.001))
		if r["saved"] != true || r["ok"] != false || !strings.Contains(joinedErrors(r), "number 2 in the list is blank") ||
			!strings.Contains(after, "rates_by_policy_year: [0.1, ~, 0.05]") || !strings.Contains(after, "additive: 0.001") {
			t.Errorf("child %v: %v\n%s", child, r, after)
		}
		list := []any{map[string]any{"when": map[string]any{}, "value": []any{0.1, nil, 0.07}}}
		r, now := save("lapse.rates_by_policy_year", list)
		if r["saved"] != false || now != after || !strings.Contains(joinedErrors(r), "number 2 in the list is blank: give a number (0 for none)") {
			t.Errorf("child %v, the list changed: %v\n%s", child, r, now)
		}
	}
}
