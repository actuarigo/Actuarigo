package gui

import (
	"context"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// partialMapProducts are the lines run, and the blocks each is given as a
// map where its file has none (give): between them, every block that can be
// one, on a line it moves.
var partialMapProducts = []struct{ name, product, inforce, layout, file, give string }{
	{"preneed", "preneed", "modelpoints.csv", "actuarigo_standard", "liability_assumptions.yaml", ""},
	{"whole_life", "whole_life", "modelpoints_wl.csv", "actuarigo_standard", "liability_assumptions_wl.yaml", ""},
	{"wl_par", "whole_life", "modelpoints_wl_par.csv", "actuarigo_par", "liability_assumptions_wl_par.yaml",
		"dividends:\n  accumulation_rate: {tenor: 10y, scalar: 1, spread: 0.01}\n"},
	{"wl_loans", "whole_life", "modelpoints_wl_loans.csv", "actuarigo_loans", "wl_loans_variable.yaml",
		"cash_values:\n  pct_of_face: {by_policy_year: [0.5]}\n"},
	{"term_plt", "term", "modelpoints_term_plt.csv", "actuarigo_term_plt", "liability_assumptions_term_plt.yaml",
		"post_level_term:\n  art_premium_per_1000: {start_age: 40, rates: [2.0, 2.1, 2.15, 2.2, 2.3, 2.39, 2.54, 2.71, 2.89, 3.1, 3.32, 3.56, 3.83, 4.12, 4.44, 4.8, 5.18, 5.61, 6.08, 6.59, 7.15, 7.77, 8.45, 9.2, 10.02, 10.92, 11.91, 12.99, 14.18, 15.49, 16.93, 18.5, 20.24, 22.14, 24.22, 26.52, 29.03, 31.8, 34.83, 38.16, 41.82, 45.84, 50.25, 55.09, 60.41, 66.25, 72.66, 79.7, 87.43, 95.91, 105.23, 115.46, 126.7, 139.03, 152.58]}\n"},
	{"term_rates", "term", "modelpoints_term_rates.csv", "actuarigo_standard", "liability_assumptions_term_rates.yaml", ""},
	{"endowment", "endowment", "modelpoints_endowment.csv", "actuarigo_standard", "liability_assumptions_endowment.yaml", ""},
	{"spia", "spia", "modelpoints_spia.csv", "actuarigo_spia", "liability_assumptions_spia.yaml", ""},
	{"fda", "fda", "modelpoints_fda.csv", "actuarigo_fda", "liability_assumptions_fda.yaml",
		"lapse:\n  dynamic: {market_rate: {tenor: 5y, scalar: 1, spread: 0.01}, sensitivity: 10, floor: 0.5, cap: 3}\naccount_value:\n  contract:\n    market_value_adjustment: {period_months: 12, renews: true, market_rate: {rate: 0.05}, floor: -0.10, cap: 0.10}\n"},
	{"ul", "ul", "modelpoints_ul.csv", "actuarigo_ul", "liability_assumptions_ul.yaml",
		"lapse:\n  dynamic: {market_rate: {tenor: 5y, scalar: 1, spread: 0.01}, sensitivity: 10, floor: 0.5, cap: 3}\n"},
	{"ul_loans", "ul", "modelpoints_ul_loans.csv", "actuarigo_ul_loans", "ul_loans_variable.yaml", ""},
	{"fia", "fia", "modelpoints_fia.csv", "actuarigo_fia", "liability_assumptions_fia.yaml",
		"fixed_indexed_annuity:\n  contract:\n    market_value_adjustment: {period_months: 84, reference_rate: 0.03, market_rate: {rate: 0.05}, floor: -0.10, cap: 0.10}\n"},
	{"fia_flex", "fia", "modelpoints_fia_flex.csv", "actuarigo_fia", "fia_flex.yaml", ""},
	{"iul", "iul", "modelpoints_iul.csv", "actuarigo_iul", "liability_assumptions_iul.yaml",
		"lapse:\n  dynamic: {market_rate: {tenor: 5y, scalar: 1, spread: 0.01}, sensitivity: 10, floor: 0.5, cap: 3}\n"},
	{"iswl", "iswl", "modelpoints_iswl_mva.csv", "actuarigo_iswl_mva", "iswl_mva.yaml",
		"interest_sensitive_whole_life:\n  market_value_adjustment: {market_rate: {tenor: 10y, scalar: 1, spread: 0}, floor: -0.20, cap: 0.20}\n"},
}

// onePart is a map with one of base's numbers alone, changed, and where it
// is; the n-th of them, in order.
func onePart(base map[string]any, n int) (map[string]any, string, bool) {
	for _, k := range slices.Sorted(maps.Keys(base)) {
		switch x := base[k].(type) {
		case map[string]any:
			if m, at, ok := onePart(x, 0); ok {
				if n == 0 {
					return map[string]any{k: m}, k + "." + at, true
				}
				n--
			}
		case float64:
			if n > 0 {
				n--
				continue
			}
			v := math.Round(x*1.5e6) / 1e6
			if x == 0 {
				v = 0.01
			} else if x == math.Trunc(x) && x > 1 {
				v = x + 1 // a count of months, a year
			}
			return map[string]any{k: v}, k, true
		}
	}
	return nil, "", false
}

// An every-product file that gives part of a block as a map, merged into
// each product's own: another field changed on the page and saved, the run
// is that of the file edited by hand. Every block of every product that is
// a map, one number of each in turn. (Before, the save wrote the part as a
// rule, which replaced each product's whole block: ACT-460.)
func TestPartialMapRunsTheSame(t *testing.T) {
	td := copyTree(t)
	for i, p := range partialMapProducts {
		if p.give != "" {
			file := "act460_" + p.name + ".yaml"
			writeTestFile(t, filepath.Join(td, file), "format_version: 2\nextends: "+p.file+"\n"+p.give)
			partialMapProducts[i].file = file
		}
	}
	proj := func(line string, abs bool) string {
		for _, p := range partialMapProducts {
			if p.name == line {
				at := ""
				if abs {
					at = td + "/"
				}
				return fmt.Sprintf("valuation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\nscenarios: {interest: %sinterest_scenarios_3.yaml, index: %sindex_scenarios.yaml, run: 1}\nlines_of_business:\n"+
					"  - {name: %s, product: %s, inforce: %s%s, inforce_layout: %sinforce/%s.yaml, assumptions: %s%s, reserve_method: pv_cash_flows}\n", at, at, p.name, p.product, at, p.inforce, at, p.layout, at, p.file)
			}
		}
		t.Fatal(line)
		return ""
	}
	type partial struct {
		field, part, line string
		text              string
	}
	var cases []partial
	blocks := map[string]bool{}
	for _, p := range partialMapProducts {
		doc, _, _, err := yamlx.LoadMergedWith(filepath.Join(td, p.file), assumptions.Options(nil))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range assumptionFields {
			var v any
			if n := doc.At(f.Key); n == nil || n.Decode(&v) != nil {
				continue
			}
			block, ok := jsonRound(plain(v)).(map[string]any)
			if !ok || !mapKinds[f.Kind] && f.Kind != kindVRate {
				continue
			}
			for n := range 6 {
				part, at, ok := onePart(block, n)
				if !ok || len(block) < 2 && !strings.Contains(at, ".") {
					break
				}
				own := map[string]any{}
				putPath(own, f.Key, part)
				m, _ := own["mortality"].(map[string]any)
				if m == nil {
					m = map[string]any{}
				}
				m["scalar"] = 0.5
				own["mortality"] = m
				cases = append(cases, partial{f.Key, at, p.name, "format_version: 2\n" + mapText(own, "")})
			}
		}
	}
	saved, moved := 0, 0
	var unrun []string
	for i, c := range cases {
		t.Run(c.line+"/"+c.field+"."+c.part, func(t *testing.T) {
			dir := t.TempDir()
			projection := filepath.Join(dir, "projection.yaml")
			writeTestFile(t, projection, proj(c.line, true))
			all := filepath.Join(td, fmt.Sprintf("act460_all_%d.yaml", i))
			writeTestFile(t, all, c.text)
			s := &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}
			d, err := s.loadAllLinesDoc(all)
			if err != nil {
				t.Fatal(err)
			}
			d.Values = jsonRoundMap(d.Values)
			q := reqFrom(*d, "")
			q.AllLines, q.Overrides, q.Operators = true, d.Overrides, d.Operators
			q.Values["mortality.scalar"] = []any{map[string]any{"when": map[string]any{}, "value": 0.6}}
			if out := apiSaveDoc(t, s, q); out["saved"] != true {
				t.Fatalf("not saved: %v\n%s", out["errors"], c.text)
			}
			hand := strings.Replace(c.text, "scalar: 0.5\n", "scalar: 0.6\n", 1)
			if got, _ := os.ReadFile(all); string(got) != hand {
				t.Errorf("the file: %s", sameLines([]byte(hand), got))
			}
			writeTestFile(t, filepath.Join(td, fmt.Sprintf("act460_hand_%d.yaml", i)), hand)
			writeTestFile(t, filepath.Join(td, fmt.Sprintf("act460_none_%d.yaml", i)), "format_version: 2\nmortality:\n  scalar: 0.6\n")
			sens := filepath.Join(td, fmt.Sprintf("act460_sens_%d.yaml", i))
			writeTestFile(t, sens, fmt.Sprintf("sensitivities:\n  - {name: saved, all_lines: act460_all_%d.yaml}\n  - {name: hand, all_lines: act460_hand_%d.yaml}\n  - {name: none, all_lines: act460_none_%d.yaml}\n", i, i, i))
			out := filepath.Join(dir, "out")
			if err := runner.Run(context.Background(), runner.Options{Projection: projection, Out: out, Sensitivities: sens, Nonforfeiture: "none", Financials: "none", Workers: 2, Log: io.Discard}); err != nil {
				if strings.Contains(err.Error(), "hand") && !strings.Contains(err.Error(), "none") {
					unrun = append(unrun, c.line+" "+c.field+"."+c.part) // no part a file can give: by hand too
					return
				}
				t.Fatalf("%v\n%s", err, c.text)
			}
			flows := func(name string) map[string]string {
				return map[string]string{"flows": string(readFile(t, filepath.Join(out, "sensitivities", name, c.line, "aggregate_cashflows.csv")))}
			}
			saved++
			blocks[c.line+" "+c.field] = true
			if diff := cashFlowDiff(flows("hand"), flows("saved")); diff != "" {
				t.Errorf("the saved file runs to other results: %s", diff)
			}
			if cashFlowDiff(flows("hand"), flows("none")) != "" {
				moved++
			}
		})
	}
	t.Logf("%d saves of %d blocks, %d of them moving results: %v", saved, len(blocks), moved, slices.Sorted(maps.Keys(blocks)))
	t.Logf("%d the model refuses, by hand too: %v", len(unrun), unrun)
	if len(blocks) < 26 || moved < 40 || len(unrun) > 8 {
		t.Errorf("only %d blocks, %d parts moving results; %d refused", len(blocks), moved, len(unrun))
	}
}

// mapText is a map as block YAML.
func mapText(m map[string]any, ind string) string {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if x, ok := m[k].(map[string]any); ok {
			fmt.Fprintf(&b, "%s%s:\n%s", ind, k, mapText(x, ind+"  "))
			continue
		}
		fmt.Fprintf(&b, "%s%s: %v\n", ind, k, m[k])
	}
	return b.String()
}
