//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// ACT-208 (K61): the indexed universal life account value bonus read from a
// table, on an every-product sensitivity: found by searching, the field is
// on Table, opens the table's page and takes another source. It read as raw
// text, "edit it in the file". The product's own search is the same field.
func TestIULBonusTableReopens(t *testing.T) {
	const key = "indexed_universal_life.account_value_bonus_pct_by_policy_year"
	const field = `[id="field-` + key + `"]`
	for _, kind := range []string{"product", "every product"} {
		t.Run(kind, func(t *testing.T) {
			e := newEnv(t)
			base := filepath.Join(e.td, "liability_assumptions_iul.yaml")
			path, route, file := base, "/product/iul/strategies", "iul_bonus.csv"
			if kind == "every product" {
				path = e.sensFile("bonus", "")
				e.addSens("bonus", "", path)
				route, file = sensRoute("bonus", "", "strategies"), "sens/iul_bonus.csv"
				writeTo(t, path, string(mustRead(t, path))+"indexed_universal_life:\n  account_value_bonus_pct_by_policy_year: {from_table: iul_bonus.csv}\n")
			} else {
				writeTo(t, path, strings.Replace(string(mustRead(t, path)), "\nindexed_universal_life:\n", "\nindexed_universal_life:\n  account_value_bonus_pct_by_policy_year: {from_table: iul_bonus.csv}\n", 1))
			}
			writeTo(t, filepath.Join(e.td, file), "issue_age,policy_year,rate\n0,1,0.001\n0,2,0.002\n0,3,0.003\n50,1,0.0015\n50,2,0.0025\n50,3,0.0035\n")
			before := string(mustRead(t, path))
			// bonus is the first year's bonus at issue age 60, as loaded.
			bonus := func() float64 {
				t.Helper()
				load := path
				if kind == "every product" {
					load = filepath.Join(e.td, "sens", "over_iul.yaml")
					writeTo(t, load, strings.Replace(string(mustRead(t, path)), "format_version: 2\n", "format_version: 2\nextends: ../liability_assumptions_iul.yaml\n", 1))
					defer os.Remove(load)
				}
				b, err := loadBasisScenarios(e, load)
				if err != nil {
					t.Fatal(err)
				}
				iul, err := b.IndexedUniversalLife.For(assumptions.Policy{PlanCode: "IUL1", IssueAge: 60})
				if err != nil {
					t.Fatal(err)
				}
				return iul.PolicyUL.AVBonus.AtMonth(iul.PolicyUL.AVBonusIndex, 0)
			}
			if got := bonus(); got != 0.0015 {
				t.Fatalf("the table gives a bonus of %v, want 0.0015", got)
			}
			search := route + "?q=Account%20value%20bonus"
			e.open(search)
			e.wait(`!!document.querySelector('` + field + `')`)
			var shown struct {
				Source, Text, Href string
			}
			const read = `(() => { const f = document.querySelector('` + field + `'), n = f.querySelector(".num"), a = f.querySelector("a[href]");
				return { Source: n ? n.dataset.source : "", Text: f.innerText.replace(/\s+/g, " "), Href: a ? a.getAttribute("href") : "" }; })()`
			e.js(read, &shown)
			e.screenshot("act208_" + strings.ReplaceAll(kind, " ", "_"))
			if shown.Source != "table" || strings.Contains(shown.Text, "edit it in the file") || !strings.Contains(shown.Text, "iul_bonus.csv") || !strings.Contains(shown.Href, "table:"+key) {
				t.Fatalf("the saved table shows as %+v", shown)
			}
			// Its page: a cell changed is saved to the CSV and read.
			e.open(strings.TrimPrefix(shown.Href, "#"))
			e.wait(`[...document.querySelectorAll("#main input.cell")].some((i) => i.value === "0.0015")`)
			e.js(`(() => { const i = [...document.querySelectorAll("#main input.cell")].find((i) => i.value === "0.0015"); i.focus(); i.value = "0.0045"; i.dispatchEvent(new Event("input", { bubbles: true })); i.dispatchEvent(new Event("change", { bubbles: true })); i.blur(); return true; })()`, nil)
			var saved bool
			e.js(saveClick, &saved)
			if !saved {
				t.Fatal("the table did not save")
			}
			if got := bonus(); got != 0.0045 {
				t.Errorf("the changed table gives a bonus of %v, want 0.0045", got)
			}
			if got := string(mustRead(t, path)); kind == "product" && got != before || !strings.Contains(got, "{from_table: ") {
				t.Errorf("changing the table changed the assumptions:\n%s", got)
			}
			// The field's other sources: on a sensitivity, Base.
			table := string(mustRead(t, path))
			if kind == "every product" {
				e.open(search)
				e.reload()
				e.wait(`!!document.querySelector('` + field + ` .src')`)
				e.sensPick(field, "base")
				e.clickSel("dialog .dfoot .primary")
				e.wait(`document.querySelector('` + field + ` .num').dataset.sens === "base"`)
				e.js(saveClick, &saved)
				if got := string(mustRead(t, path)); !saved || strings.Contains(got, "bonus_pct") {
					t.Errorf("Base left (saved %v)\n%s", saved, got)
				}
				writeTo(t, path, table)
			}
			// One value.
			e.open(search)
			e.reload()
			e.wait(`!!document.querySelector('` + field + ` .src')`)
			e.sensPick(field, "value")
			e.typeIn(field+" input[type=text]", "0.002")
			e.js(saveClick, &saved)
			if got := bonus(); !saved || got != 0.002 {
				t.Errorf("one value: saved %v, a bonus of %v, want 0.002", saved, got)
			}
			e.noErrors("the bonus read from a table")
		})
	}
}
