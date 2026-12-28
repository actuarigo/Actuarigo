package gui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// TestOperatorOverAsLoaded: assumptions.OperatorOver, which an every-product
// sensitivity asks of each product, says what the loader does with the same
// operator on that product alone, for every number of every fixture with the
// key left out, as rules left blank, and as the fixture gives it.
func TestOperatorOverAsLoaded(t *testing.T) {
	for _, op := range []string{"{times: 1}", "{plus: 0}"} {
		t.Run(op, func(t *testing.T) { operatorOverAsLoaded(t, op) })
	}
}

func operatorOverAsLoaded(t *testing.T, op string) {
	td := copyTree(t)
	base, child := filepath.Join(td, "over_base.yaml"), filepath.Join(td, "over_child.yaml")
	seen, told := map[string]int{}, map[string]bool{}
	for _, file := range append([]string{"liability_assumptions_ulsg.yaml"}, recordBases...) {
		flat, _, _, err := yamlx.LoadMergedWith(filepath.Join(td, file), assumptions.Options(nil))
		if err != nil {
			t.Fatal(err)
		}
		text, _ := flat.Canonical()
		opts := fixtureOptions(t, filepath.Join("../../testdata", file))
		product := productOfFixture(file)
		for _, k := range assumptions.NumericKeys() {
			if strings.Contains(k.Key, "[]") || !projection.TakesKey(product, k.Key) {
				continue
			}
			for _, form := range []string{"left out", "left out as it stands", "blank rules", "given"} {
				doc := map[string]any{}
				if err := yamlx.Decode(text, &doc); err != nil {
					t.Fatal(err)
				}
				if setup := recordSetup[k.Key]; setup != nil && form != "left out as it stands" {
					setup(doc)
				} else if form == "left out as it stands" {
					if setup == nil {
						continue // no setup: "left out" is it
					}
				}
				form := strings.TrimSuffix(form, " as it stands")
				parts := strings.Split(k.Key, ".")
				parent := doc
				for _, p := range parts[:len(parts)-1] {
					parent, _ = parent[p].(map[string]any)
				}
				if v := parent[parts[len(parts)-1]]; form == "given" && v == nil {
					continue
				}
				if form != "given" {
					delete(parent, parts[len(parts)-1])
				}
				if form == "blank rules" {
					if parent == nil {
						continue
					}
					parent[parts[len(parts)-1]] = []any{map[string]any{"value": nil}}
				}
				raw, err := yaml.Marshal(doc)
				if err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, base, "format_version: 2\n"+strings.TrimPrefix(string(raw), "format_version: 2\n"))
				if _, err := assumptions.LoadBasisWith(base, opts); err != nil {
					continue
				}
				var over strings.Builder
				over.WriteString("format_version: 2\nextends: over_base.yaml\n")
				for i, p := range parts {
					over.WriteString(strings.Repeat("  ", i) + p + ":")
					if i == len(parts)-1 {
						over.WriteString(" " + op)
					}
					over.WriteString("\n")
				}
				writeTestFile(t, child, over.String())
				merged, _, _, err := yamlx.LoadMergedWith(base, assumptions.Options(nil))
				if err != nil {
					t.Fatal(err)
				}
				reaches, stops := assumptions.OperatorOver(k.Key, merged, nil)
				b, err := assumptions.LoadBasisWith(child, opts)
				got := "reaches"
				switch {
				case err != nil && strings.Contains(err.Error(), "has nothing to apply to"):
					got = "stops"
				case err != nil:
					got = "refused: " + strings.Join(strings.Fields(err.Error()), " ")
				case strings.Contains(strings.Join(b.Operators, "\n"), "does not change it"):
					got = "leaves"
				case len(b.Operators) == 0:
					got = "silent"
				case form == "blank rules" || form == "given" && merged.At(k.Key).Kind == yamlx.SeqNode && len(merged.At(k.Key).Items) == 0: // []
					after, _, _, err := yamlx.LoadMergedWith(child, assumptions.Options(nil))
					if err != nil {
						t.Fatal(err)
					}
					was, _ := merged.At(k.Key).Canonical()
					if is, _ := after.At(k.Key).Canonical(); string(is) == string(was) {
						got = "leaves"
					}
				}
				want := map[[2]bool]string{{true, false}: "reaches", {false, true}: "stops", {false, false}: "leaves"}[[2]bool{reaches, stops}]
				if !strings.HasPrefix(got, "refused: ") {
					seen[form+" "+got]++
				}
				if why := operatorNotDeclared[k.Key]; why != "" && form == "left out" && want == "reaches" && (got == "stops" || strings.HasPrefix(got, "refused: ")) {
					told[k.Key] = true
					continue
				}
				if got != want {
					t.Errorf("%s, %s %s (%s): the loader %s; OperatorOver says %s", form, k.Key, strings.TrimSuffix(strings.TrimPrefix(file, "liability_assumptions_"), ".yaml"), map[bool]string{true: "no block", false: "block"}[parent == nil], got, want)
				}
			}
		}
	}
	n := 0
	for _, x := range seen {
		n += x
	}
	if n < 900 { // 995 on 2026-12-24
		t.Errorf("only %d inputs and forms were compared: %v", n, seen)
	}
	for _, s := range []string{"left out reaches", "left out leaves", "left out stops", "blank rules reaches", "blank rules leaves", "given reaches"} {
		if seen[s] == 0 {
			t.Errorf("no input shows %q: %v", s, seen)
		}
	}
	for k := range operatorNotDeclared {
		if !told[k] {
			t.Errorf("%s: no fixture has a product that refuses it; take it off operatorNotDeclared", k)
		}
	}
}

// operatorNotDeclared are the numbers with a declared blank that some
// products refuse whatever the value, for a reason their declaration does
// not say (yamlx.BlankDefault.Beside says only which keys of the block are
// given): an operator on every product stops the run on such a product.
var operatorNotDeclared = map[string]string{
	"premium.policy_fee_annual":                "premium.type is not rate_per_1000",
	"dividends.dividend_scale_scalar":          "dividends.method is reversionary_bonus",
	"dividends.interest_adjustment.scale_rate": "dividends.method is reversionary_bonus",
	"dividends.first_dividend_year":            "dividends.method is reversionary_bonus",
	"dividends.terminal_dividend_from_year":    "dividends.method is reversionary_bonus",
	"dividends.bonus.first_bonus_year":         "dividends.method is not reversionary_bonus",
	"dividends.terminal_bonus.from_year":       "dividends.method is not reversionary_bonus",
	"lapse.scalar_while_guaranteed":            "the product has no secondary guarantee",
}

// productOfFixture is the product a fixture's file is for, by its name.
func productOfFixture(file string) string {
	name := strings.TrimSuffix(strings.TrimPrefix(file, "liability_assumptions_"), ".yaml")
	for prefix, product := range map[string]string{"term": "term", "wl": "whole_life", "bonus_wl": "whole_life", "endowment": "endowment",
		"spia": "spia", "fda": "fda", "fia": "fia", "ul": "ul", "iul": "iul", "iswl": "iswl"} {
		if strings.HasPrefix(name, prefix) {
			return product
		}
	}
	return "preneed"
}
