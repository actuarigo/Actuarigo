//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCloseTableAKeepsOwnReinvestmentSpreads(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", usWalkRun("us_stat_two_entities"), func(td string) {
		dir := filepath.Join(td, "reporting", "us_stat_two_entities", "a")
		valuation := filepath.Join(dir, "valuation.yaml")
		val, err := os.ReadFile(valuation)
		if err != nil {
			t.Fatal(err)
		}
		rules, err := os.ReadFile(filepath.Join(dir, "asset_rules.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		own := strings.Replace(string(rules), ", current_spread_table: ../naic/2026-01-31/tables_f_g.csv, long_term_spread_table: ../naic/2026-01-31/tables_h_i.csv", "", 1)
		if err := os.WriteFile(filepath.Join(dir, "own_rules.yaml"), []byte(own), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(valuation, append(val, []byte("    us_stat:\n      vm20:\n        asset_rules: own_rules.yaml\n")...), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	model := filepath.Join(e.td, "reporting", "us_stat_two_entities")
	e.usAt("a_stat", "assets", "Assets")
	e.usDrawerTable(usTableA, filepath.Join(model, "naic", "2027-01-31", "table_a.csv"))
	e.saved()
	rules, err := os.ReadFile(filepath.Join(model, "a", "own_rules.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"baseline_table: ../naic/2027-01-31/table_a.csv", "table: ../naic/2026-01-31/tables_f_g.csv"} {
		if !bytes.Contains(rules, []byte(want)) {
			t.Errorf("saved asset rules lack %q:\n%s", want, rules)
		}
	}
	e.noErrors("saving Table A over own asset rules")
}

func TestUF1aCloseTableNeeds(t *testing.T) {
	e := newUSModelA(t, defaultBrowserLifetime)
	model := filepath.Join(e.td, "reporting", "us_stat_two_entities")
	const valuation = "a_walk"
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.usNewValuation(valuation, []string{"a"}, "2026-01-31", "")

	// One request can contain edits from different sections. Start with no
	// market of the close and put the long-term table in that same save.
	const date = "2026-01-31"
	naic := filepath.Join(model, "naic", date)
	const scenario = "goes_stochastic_20260131.csv"
	e.usPost(valuation, map[string]any{
		usTableHI: filepath.Join(naic, "tables_h_i.csv"),
		usSto:     filepath.Join(model, "goes", date, scenario),
	})

	e.usAt(valuation, "reinvestment", "Reinvestment")
	const long = `[data-row="` + usTableHI + `"]`
	e.wait(`!!document.querySelector('` + long + ` [data-needs]')`)
	if r := e.up2dRow(usTableHI); r.Field != "" || r.Val != "Reinvestment uses each block’s own spreads while current spreads are blank." {
		t.Errorf("long-term spreads with current spreads blank: %+v", r)
	}
	usWalkCheck(e, "Reinvestment with current spreads blank")
	e.upShot("us_reinvestment_current_spreads_blank")

	e.usDrawerTable(usTableFG, filepath.Join(naic, "tables_f_g.csv"))
	e.saved()
	e.usAt(valuation, "scenarios", "Scenarios and rates")
	e.wait(`document.querySelector('[data-row="` + usSto + `"]')?.textContent.includes(` + jsString(scenario) + `)`)
	e.usAt(valuation, "reinvestment", "Reinvestment")
	e.wait(`document.querySelector('` + long + ` input')?.value === "#tables_h_i"`)
	usWalkCheck(e, "Reinvestment with both spreads set")
	e.upShot("us_reinvestment_spreads_set")
	e.noErrors("close table and scenario save")
}
