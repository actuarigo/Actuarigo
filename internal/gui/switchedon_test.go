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
	"github.com/actuarigo/actuarigo/projection"
)

const shockKey = "lapse.skew_by_policy_year"

// Every OnBlank is a list of the key's declared blank (BlankDefault), or of
// one payment of its share's, so On with nothing typed can only be saved as
// what a blank means, and is not the none-value, which reads as Off.
func TestOnBlankIsDeclaredBlank(t *testing.T) {
	n := 0
	for _, ft := range features {
		for k, v := range ft.OnBlank {
			n++
			f, ok := fieldByKey(k)
			l, _ := v.([]any)
			if !ok || f.Feature != ft.Name || len(l) != 1 {
				t.Errorf("%s: %s is not a field of the feature written as a list of one", ft.Name, k)
				continue
			}
			if m, ok := l[0].(map[string]any); ok {
				// A payment: a share of the face, whose blank is 0.
				if m["pct_of_face"] != 0.0 || len(m) != 2 {
					t.Errorf("%s: a blank is written %v, not a payment of 0", k, v)
				}
			} else if b := f.BlankDefault; b == nil || b.Class != yamlx.FeatureOff && fmt.Sprint(l[0]) != fmt.Sprint(b.Value) || fmt.Sprint(l[0]) != "0" {
				t.Errorf("%s: a blank is written %v, declared %v", k, v, f.BlankDefault)
			}
			if noneValue(ft, f, v) {
				t.Errorf("%s: %v reads as off", k, v)
			}
		}
	}
	if n == 0 {
		t.Error("no feature has an OnBlank")
	}
}

// The shock lapse On with nothing typed (ACT-169), each way the page holds
// a blank, on a file of the product's own and on one over a base: written
// [0], reopened on; a share typed is written as typed; not on, a blank
// stays off.
func TestShockLapseOnBlankSaved(t *testing.T) {
	rule := func(v any) any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }
	for _, c := range []struct {
		name, file, product string
	}{
		{"whole life", "liability_assumptions_wl.yaml", projection.ProductWholeLife},
		{"term", "liability_assumptions_term.yaml", projection.ProductTerm},
		{"over a base", "", projection.ProductTerm},
	} {
		for _, v := range []struct {
			name  string
			value any
			on    bool
			want  string // the shares loaded
		}{
			{"none", nil, true, "[0]"},
			{"an empty list", rule([]any{}), true, "[0]"},
			{"a cleared rule", rule(nil), true, "[0]"},
			{"typed", rule([]any{0.4}), true, "[0.4]"},
			{"off", rule([]any{}), false, "[]"},
		} {
			t.Run(c.name+"/"+v.name, func(t *testing.T) {
				s, td := &Server{}, copyTree(t)
				path := filepath.Join(td, c.file)
				if c.file == "" {
					path = filepath.Join(td, "term_over.yaml")
					if err := os.WriteFile(path, []byte("extends: liability_assumptions_term.yaml\nlapse:\n  scalar: 1.1\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				req := reqFrom(withPath(apiGetDoc(t, s, docLiability, path, c.product), path), c.product)
				req.Values[shockKey] = v.value
				if v.on {
					req.On = append(req.On, "skew")
				}
				if req.Extends != "" {
					req.Overrides = append(req.Overrides, shockKey)
				}
				if r := apiSaveDoc(t, s, req); r["saved"] != true {
					t.Fatalf("not saved: %v", r["errors"])
				}
				b, err := assumptions.LoadBasis(path)
				if err != nil {
					t.Fatal(err)
				}
				got, err := b.LapseSkew.For(assumptions.Policy{})
				if err != nil || fmt.Sprint(got) != v.want {
					t.Errorf("loaded %v (%v), want %s:\n%s", got, err, v.want, readFile(t, path))
				}
				again := apiGetDoc(t, s, docLiability, path, c.product)
				i := slices.IndexFunc(features, func(ft feature) bool { return ft.Name == "skew" })
				if on := featureOnIn(features[i], again.Values, c.product, again.On); on != v.on {
					t.Errorf("reopened on %v, want %v:\n%s", on, v.on, readFile(t, path))
				}
				if c.file == "" && !strings.Contains(string(readFile(t, path)), "scalar: 1.1") {
					t.Errorf("another setting moved:\n%s", readFile(t, path))
				}
			})
		}
	}
}

// Partial withdrawals and survival benefits On with nothing typed are saved
// as #668's shock lapse is (ACT-346): a share of 0, reopened on. What the
// file reads otherwise (rates, a withdrawals table beside a blank list) is
// saved as given, never both keys.
func TestSwitchedOnBlankSaved(t *testing.T) {
	rule := func(v any) any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }
	const w = "partial_withdrawal_by_policy_year"
	for _, c := range []struct {
		file, product, feature, key string
		typed                       any
		blank, given                string // the file's value
	}{
		{"liability_assumptions_fda.yaml", projection.ProductFDA, "partial_withdrawals", "account_value.contract." + w, []any{0.05}, "[0]", "[0.05]"},
		{"liability_assumptions_fia.yaml", projection.ProductFIA, "partial_withdrawals", "fixed_indexed_annuity.contract." + w, []any{0.05}, "[0]", "[0.05]"},
		{"liability_assumptions_ul.yaml", projection.ProductUL, "partial_withdrawals", "universal_life." + w, []any{0.05}, "[0]", "[0.05]"},
		{"liability_assumptions_iul.yaml", projection.ProductIUL, "partial_withdrawals", "indexed_universal_life." + w, []any{0.05}, "[0]", "[0.05]"},
		{"liability_assumptions_endowment.yaml", projection.ProductEndowment, "survival_benefits", "endowment.survival_benefits",
			[]any{map[string]any{"policy_year": 5.0, "pct_of_face": 0.2}}, "[map[pct_of_face:0 policy_year:1]]", "[map[pct_of_face:0.2 policy_year:5]]"},
	} {
		for _, v := range []struct {
			name  string
			value any
			on    bool
			want  string
		}{
			{"none", nil, true, c.blank},
			{"an empty list", rule([]any{}), true, c.blank},
			{"typed", rule(c.typed), true, c.given},
			{"off", rule([]any{}), false, "[]"},
		} {
			t.Run(c.product+"/"+v.name, func(t *testing.T) {
				path := fieldCopy(t, c.file)
				s := fixtureRun(t, path)
				req := reqFrom(withPath(apiGetDoc(t, s, docLiability, path, c.product), path), c.product)
				req.Values[c.key] = v.value
				req.On = slices.DeleteFunc(req.On, func(n string) bool { return n == c.feature })
				if v.on {
					req.On = append(req.On, c.feature)
				}
				if r := apiSaveDoc(t, s, req); r["saved"] != true || r["ok"] != true {
					t.Fatalf("not saved: %v", r["errors"])
				}
				again := apiGetDoc(t, s, docLiability, path, c.product)
				f, _ := fieldByKey(c.key)
				if got := fmt.Sprint(plainOf(f, again.Values[c.key])); got != v.want {
					t.Errorf("reopened as %s, want %s:\n%s", got, v.want, readFile(t, path))
				}
				i := slices.IndexFunc(features, func(ft feature) bool { return ft.Name == c.feature })
				if on := featureOnIn(features[i], again.Values, c.product, again.On); on != v.on {
					t.Errorf("reopened on %v, want %v", on, v.on)
				}
			})
		}
	}
	// Withdrawals from a table: the list left blank stays none.
	req := docReq{Kind: docLiability, Product: projection.ProductFDA, On: []string{"partial_withdrawals"}, Values: map[string]any{
		"account_value.contract." + w: rule([]any{}), "account_value.contract.partial_withdrawal_table": "withdrawals.csv"}}
	if got := (&Server{}).switchedOnBlank(req).Values["account_value.contract."+w]; fmt.Sprint(got) != fmt.Sprint(rule([]any{})) {
		t.Errorf("beside a table the list is written %v", got)
	}
}
