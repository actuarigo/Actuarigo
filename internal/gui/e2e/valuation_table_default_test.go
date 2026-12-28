//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// ACT-181: a valuation's tables of the asset rules file go back to Default
// once one of your own is chosen and saved: the two cost tables to the
// shipped ones, the current spreads to each portfolio's own. The rules then
// hold what they held, and the close gives the results it gave.
func TestValuationTablesBackToDefault(t *testing.T) {
	const blankRules = "# The file's own comment.\nformat_version: 1\nasset_overlay: synthetic_sba\nreplace:\n  strategy: {kind: invest_new_money, weights: {short: 0.3, middle: 0.4, long: 0.3}, shortfall: sell_pro_rata, min_trade: 0.000001}\n  spreads: {table: ../assets/spreads.csv}\n  transaction_costs_bps: 1\ncash: {rate: 0.02, minimum_pct: 0.01}\nforbid: [borrowing]\n"
	at := func(td string) string { return filepath.Join(td, "reporting", "ebs", "reporting") }
	e := newModelEnv(t, "e2e_run.yaml", ebsRunFile, func(td string) {
		ownTableFixture(td) // the close's curves
		writeTo(t, filepath.Join(at(td), "sba_asset_rules.yaml"), blankRules)
	})
	rules := filepath.Join(at(e.td), "sba_asset_rules.yaml")
	shipped := filepath.Join(filepath.Dir(e.td), "regimes", "ebs", "tables")
	lossier := func(from, to string) string {
		raw, err := os.ReadFile(filepath.Join(shipped, from))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
		for i, l := range lines {
			if c := strings.Split(l, ","); !strings.HasPrefix(l, "#") && len(c) == 3 && c[0] != "rating" {
				lines[i] = c[0] + "," + c[1] + ",0.05"
			}
		}
		p := filepath.Join(at(e.td), to)
		writeTo(t, p, strings.Join(lines, "\n")+"\n")
		return p
	}
	el := lossier("dd_sr_unsecured_expected_loss.csv", "my_loss.csv")
	dg := lossier("dd_sr_unsecured_downgrade.csv", "my_downgrade.csv")
	results := func() string {
		t.Helper()
		var out string
		e.js(`(async () => { const { api } = await import("./api.js"); await api.runValuation("ebs");
			for (let i = 0; i < 600; i++) { await new Promise((r) => setTimeout(r, 100)); const v = await api.valuation("ebs"); if (v.results && !v.results.empty) return JSON.stringify([v.results.lines, v.results.scenarios, v.results.missing]); }
			return ""; })()`, &out)
		if len(out) < 100 {
			t.Fatalf("no results: %s", out)
		}
		return out
	}
	e.open("/valuation/ebs/assets")
	want := results()
	was := yamlOf(t, rules)
	for _, c := range []struct{ page, key, table string }{
		{"assets/costs", "replace.defaults.expected_loss_table", el},
		{"assets/costs", "replace.defaults.downgrade_table", dg},
	} {
		row := `[data-row="rules:` + c.key + `"]`
		e.coldOpen("/valuation/ebs/" + c.page)
		e.wait(`!!document.querySelector(` + jsString(row+" .num input") + `)`)
		e.typeIn(row+" .num input", c.table)
		e.save()
		e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
		if v, _ := ownAt(t, rules, c.key); v == nil {
			t.Fatalf("%s was not saved:\n%s", c.key, readText(t, rules))
		}
		if c.table == el {
			if got := results(); got == want {
				t.Errorf("the replacement table moves nothing: the control proves nothing:\n%s\n%s", got, readText(t, rules))
			}
		}
		e.coldOpen("/valuation/ebs/" + c.page)
		e.wait(`!!document.querySelector(` + jsString(row+` [data-table-mode="table"]`) + `)`)
		e.sensPick(row, "default")
		e.save()
		e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
		e.coldOpen("/valuation/ebs/" + c.page)
		e.wait(`!!document.querySelector(` + jsString(row+` [data-table-mode="default"]`) + `)`)
		if v, _ := ownAt(t, rules, c.key); v != nil {
			t.Errorf("%s on Default is still %v", c.key, v)
		}
	}
	got := yamlOf(t, rules)
	if a, b := yamlText(t, got), yamlText(t, was); a != b {
		t.Errorf("back on Default the rules are not what they were:\n%s\nwas\n%s", a, b)
	}
	if back := results(); back != want {
		t.Errorf("back on Default the close differs:\n%s\nwant\n%s", back, want)
	}
	// The current spreads, named in the file as it was: Default too.
	const row = `[data-row="rules:replace.spreads.table"]`
	e.coldOpen("/valuation/ebs/reinvestment")
	e.wait(`!!document.querySelector(` + jsString(row+` [data-table-mode="table"]`) + `)`)
	e.sensPick(row, "default")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	e.coldOpen("/valuation/ebs/reinvestment")
	e.wait(`!!document.querySelector(` + jsString(row+` [data-table-mode="default"]`) + `)`)
	if v, _ := ownAt(t, rules, "replace.spreads"); v != nil {
		t.Errorf("the spreads on Default are still %v", v)
	}
	e.noErrors("a valuation's tables back to Default")
}

// yamlOf is a YAML file as data.
func yamlOf(t *testing.T, path string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := yaml.Unmarshal([]byte(readText(t, path)), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// yamlText is data as YAML, its keys in order.
func yamlText(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
