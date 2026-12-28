package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ACT-346, ACT-261: a fraction typed where a whole number is needed is
// refused at its field, the file kept byte for byte, never cut or rounded:
// preneed's maturity age (by rules too) and the whole numbers inside a
// block (an improvement's years, an MVA's period). The whole number saves.
func TestFractionInWholePartRefused(t *testing.T) {
	imp := func(k string, v float64) any {
		m := map[string]any{"rate": 0.01, "type": "generational", "base_year": 2012.0}
		m[k] = v
		return m
	}
	const iswl = "interest_sensitive_whole_life.market_value_adjustment"
	male := map[string]any{"sex": "male"}
	for _, c := range []struct {
		name, base, product, key string
		bad, good                any
		words, writes            string
	}{
		{"maturity age", "liability_assumptions.yaml", "preneed", "maturity_age", 0.0123, 95.0, "Maturity age = 0.0123 must be a whole age", "95"},
		{"base year", "liability_assumptions_fda.yaml", "fda", "mortality.improvement", imp("base_year", 2012.5), imp("base_year", 2013), "base year = 2012.5 must be a whole number", "base_year: 2013"},
		{"last year", "liability_assumptions_fda.yaml", "fda", "mortality.improvement", imp("last_year", 2040.5), imp("last_year", 2040), "2040.5 must be a whole number", "last_year: 2040"},
		{"years", "liability_assumptions_fda.yaml", "fda", "mortality.improvement", imp("years", 5.5), imp("years", 5), "5.5 must be a whole number", "years: 5"},
		{"MVA period", "liability_assumptions_iswl.yaml", "iswl", iswl, map[string]any{"market_rate": map[string]any{"rate": 0.05}, "period_months": 12.5},
			map[string]any{"market_rate": map[string]any{"rate": 0.05}, "period_months": 12.0}, "12.5 must be a whole number", "period_months: 12"},
	} {
		for _, sens := range []bool{false, true} {
			for _, ruled := range []bool{false, true} {
				name := c.name
				if sens {
					name += ", sensitivity"
				}
				if ruled {
					name += ", rules"
				}
				t.Run(name, func(t *testing.T) {
					cs := act258Case{base: c.base, product: c.product, key: c.key, sens: sens}
					path := act258File(t, cs)
					par, _ := filepath.Abs("../../testdata/par") // the ISWL fixture's own tables
					root := filepath.Dir(path)
					if sens {
						root = filepath.Dir(root)
					}
					if err := os.Symlink(par, filepath.Join(root, "par")); err != nil {
						t.Fatal(err)
					}
					s := fixtureRun(t, path)
					before, _ := os.ReadFile(path)
					rules := func(v any) []any {
						if ruled {
							return []any{act258Rule(male, v), act258Rule(nil, c.good)}
						}
						return []any{act258Rule(nil, v)}
					}
					r := act258Save(t, s, cs, path, rules(c.bad), false)
					after, _ := os.ReadFile(path)
					if r["saved"] != false || r["refused"] != true || !bytes.Equal(before, after) {
						t.Fatalf("saved %v refused %v, file kept %v: %v", r["saved"], r["refused"], bytes.Equal(before, after), r["errors"])
					}
					got := joinedErrors(r)
					if !strings.Contains(got, c.words) || strings.Contains(got, "_") {
						t.Errorf("the message: %q, want %q in the page's words", got, c.words)
					}
					if !messageAt(r, c.key) {
						t.Errorf("no message at %s: %v", c.key, r["messages"])
					}
					if r := act258Save(t, s, cs, path, rules(c.good), false); r["saved"] != true || r["ok"] != true {
						t.Fatalf("the whole number: %v", r["errors"])
					}
					if text := string(readFile(t, path)); !strings.Contains(text, c.writes) {
						t.Errorf("the file lacks %q:\n%s", c.writes, text)
					}
				})
			}
		}
	}
}
