package gui

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

// strategyDrawnElsewhere are the keys of a strategy file that are on none of
// strategies.js's four key lists, each with where they are handled instead
// (TD1d). The YAML-only keys (strategyYAMLOnly) are not listed again here.
var strategyDrawnElsewhere = map[string]string{}

// strategyShapeKeys is the dotted keys of a strategy file's shape
// (assets.StrategyFileShape): each yaml key, and a nested block's keys under
// its name (universe.file). A rate (cash.rate) and a holding rule list are one key.
func strategyShapeKeys(t *testing.T) []string {
	t.Helper()
	var out []string
	var walk func(rt reflect.Type, prefix string)
	walk = func(rt reflect.Type, prefix string) {
		for i := 0; i < rt.NumField(); i++ {
			tag := strings.Split(rt.Field(i).Tag.Get("yaml"), ",")[0]
			if tag == "" || tag == "-" {
				continue
			}
			ft := rt.Field(i).Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct && ft.Name() != "rateSpec" && !strings.HasPrefix(ft.Name(), "HoldingRules") {
				walk(ft, prefix+tag+".")
				continue
			}
			out = append(out, prefix+tag)
		}
	}
	walk(reflect.TypeOf(assets.StrategyFileShape()), "")
	return out
}

// jsKeyList is the quoted keys inside the first match of re in js.
func jsKeyList(t *testing.T, js string, re string) []string {
	t.Helper()
	m := regexp.MustCompile(re).FindStringSubmatch(js)
	if m == nil {
		t.Fatalf("strategies.js: no match for %s (the test reads its key lists: update it if the lists moved)", re)
	}
	var out []string
	for _, q := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(m[1], -1) {
		out = append(out, q[1])
	}
	return out
}

// The strategy page's key lists (BUY_KEYS, MIX_KEYS, FORM_KEYS, PAGE_KEYS in
// strategies.js) hold only keys of the strategy file's shape (a key the
// loader dropped is still written otherwise), and every key of the shape is
// on a list, YAML only (strategyYAMLOnly) or drawn elsewhere
// (strategyDrawnElsewhere): a key the loader gains is not put aside or drawn
// otherwise.
func TestStrategyKeyListsTieToTheLoader(t *testing.T) {
	raw, err := os.ReadFile("web/pages/strategies.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(raw)
	shape := strategyShapeKeys(t)
	lists := map[string][]string{
		"BUY_KEYS":  jsKeyList(t, js, `(?s)const BUY_KEYS = \[(.*?)\];`),
		"MIX_KEYS":  jsKeyList(t, js, `(?s)const MIX_KEYS = \[(.*?)\];`),
		"FORM_KEYS": jsKeyList(t, js, `(?s)const FORM_KEYS = \[(.*?)\];`),
		"PAGE_KEYS": jsKeyList(t, js, `(?s)const PAGE_KEYS = \{(.*?)\n\};`),
	}
	onAList := map[string]bool{"kind": true}
	for name, keys := range lists {
		if len(keys) == 0 {
			t.Errorf("%s (strategies.js) read as empty: the test's reading of it is wrong", name)
		}
		for _, k := range keys {
			onAList[k] = true
			if !slices.Contains(shape, k) {
				t.Errorf("%s (strategies.js) lists %q, which is not a key of the strategy file (assets/strategyfile.go, strategyDoc)", name, k)
			}
		}
	}
	var missing []string
	for _, k := range shape {
		_, elsewhere := strategyDrawnElsewhere[k]
		if !onAList[k] && !elsewhere && !slices.Contains(strategyYAMLOnly, k) {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)
	for _, k := range missing {
		t.Errorf("strategy file key %q (assets/strategyfile.go) is on none of BUY_KEYS, MIX_KEYS, FORM_KEYS or PAGE_KEYS (strategies.js): add it to the list that draws or puts it aside, or to strategyYAMLOnly / strategyDrawnElsewhere (strategykeys_test.go)", k)
	}
	for k := range strategyDrawnElsewhere {
		if !slices.Contains(shape, k) {
			t.Errorf("strategyDrawnElsewhere names %q, which is not a key of the strategy file", k)
		}
	}
}
