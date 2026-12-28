package runner

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// Part of a block typed on every product, in a file in another folder, over a
// product whose own part of the block reads a table: the run reads the table
// beside the product, never one of its name beside the sensitivity, equals the
// same change in the product's own file, and lists the table. A table the
// sensitivity names is the one beside the sensitivity.
func TestAllLinesPartKeepsProductTable(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	scale := mustReadFile(t, filepath.Join(td, "..", "tables", "USA_Improvements", "scale_g2_anb.csv"))
	other := strings.ReplaceAll(scale, "0.01", "0.03")
	if other == scale {
		t.Fatal("the two scales are one")
	}
	const dynamic = "{market_rate: {tenor: 5y, spread: 0.03}, sensitivity: 2, floor: 0.5, cap: {from_table: t.csv}}"
	for _, c := range []struct {
		name, own, part string
		hand            string // the part by hand; "" for the same
		product, decoy  string // t.csv beside the product and beside the sensitivity
		typed           bool   // the sensitivity names its own
	}{
		{"an improvement's scale", "mortality:\n  improvement: {scale: t.csv, type: generational, base_year: 2012}\n", "mortality:\n  improvement: {base_year: 2000}\n", "", scale, other, false},
		{"an improvement's scale as one rule", "mortality:\n  improvement:\n    - {value: {scale: t.csv, type: generational, base_year: 2012}}\n", "mortality:\n  improvement: {base_year: 2000}\n",
			"mortality:\n  improvement: {scale: t.csv, type: generational, base_year: 2000}\n", scale, other, false},
		{"a dynamic lapse's cap", "lapse:\n  dynamic: " + dynamic + "\n", "lapse:\n  dynamic: {sensitivity: 60}\n", "", bySex(1.3), bySex(2.5), false},
		{"a dynamic lapse's cap as one rule", "lapse:\n  dynamic:\n    - {value: " + dynamic + "}\n", "lapse:\n  dynamic: {sensitivity: 60}\n",
			"lapse:\n  dynamic: " + strings.Replace(dynamic, "sensitivity: 2", "sensitivity: 60", 1) + "\n", bySex(1.3), bySex(2.5), false},
		{"a table the sensitivity names", "lapse:\n  dynamic: " + strings.Replace(dynamic, "sensitivity: 2", "sensitivity: 60", 1) + "\n", "lapse:\n  dynamic: {cap: {from_table: t.csv}}\n",
			"lapse:\n  dynamic: {cap: {from_table: ../sens/t.csv}}\n", bySex(1.3), bySex(2.5), true},
	} {
		for _, path := range []string{"absolute", "relative"} {
			t.Run(c.name+", "+path, func(t *testing.T) {
				dir := t.TempDir()
				hand := c.hand
				if hand == "" {
					hand = c.part
				}
				for name, body := range map[string]string{
					"projection.yaml": "valuation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\nscenarios: {interest: " + td + "/interest_scenarios_3.yaml, index: " + td + "/index_scenarios.yaml, run: 1}\nlines_of_business:\n" +
						"  - {name: fda, product: fda, inforce: " + td + "/modelpoints_fda.csv, inforce_layout: " + td + "/inforce/actuarigo_fda.yaml, assumptions: products/fda.yaml, reserve_method: pv_cash_flows}\n",
					"products/fda.yaml":  "format_version: 2\nextends: " + td + "/liability_assumptions_fda.yaml\n" + c.own,
					"products/hand.yaml": "format_version: 2\nextends: fda.yaml\n" + hand,
					"products/t.csv":     c.product,
					"sens/t.csv":         c.decoy,
					"sens/every.yaml":    "format_version: 2\n" + c.part,
					"sensitivities.yaml": "sensitivities:\n  - {name: every, all_lines: sens/every.yaml}\n  - {name: hand, lines: {fda: products/hand.yaml}}\n",
				} {
					writeTable(t, filepath.Join(dir, name), body)
				}
				at := dir
				if path == "relative" {
					t.Chdir(dir)
					at = ""
				}
				out := t.TempDir()
				run := func(sensitivities string) map[string]string {
					o := Options{Projection: filepath.Join(at, "projection.yaml"), Sensitivities: filepath.Join(at, sensitivities), Out: out, Nonforfeiture: "none", Financials: "none", Workers: 1}
					if err := Run(context.Background(), o); err != nil {
						t.Fatal(err)
					}
					_, roles := readInputs(t, out)
					return roles
				}
				run("sensitivities.yaml")
				read := func(at ...string) string {
					return mustReadFile(t, filepath.Join(append(append([]string{out}, at...), "fda", "aggregate_cashflows.csv")...))
				}
				got := read("sensitivities", "every")
				if got != read("sensitivities", "hand") {
					t.Error("not the run with the part in the product's own file")
				}
				if got == read() {
					t.Error("the sensitivity changes nothing")
				}

				// Alone, so that the by-hand file lists nothing for it.
				writeTable(t, filepath.Join(dir, "alone.yaml"), "sensitivities:\n  - {name: every, all_lines: sens/every.yaml}\n")
				roles := run("alone.yaml")
				listed := func(name string) (is bool) {
					for p, role := range roles {
						if role == "table" && strings.HasSuffix(filepath.ToSlash(p), name) {
							is = true
						}
					}
					return is
				}
				if !listed("products/t.csv") || listed("sens/t.csv") != c.typed {
					t.Errorf("run_inputs.csv lists %v", roles)
				}
			})
		}
	}
}
