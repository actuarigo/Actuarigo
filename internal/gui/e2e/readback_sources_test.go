//go:build e2e

package e2e

// A read-back names the in-force column or the table a value was saved
// from (ACT-270 to ACT-273; the words themselves: readback_sources_test.go
// in internal/gui). Each test picks the source on the page, saves, opens
// the page afresh from disk and reads the words.

import (
	"path/filepath"
	"strings"
	"testing"
)

// says waits for the read-back at sel to hold every one of want, with no
// loader error under it.
func (e *env) says(where, sel string, want ...string) {
	e.t.Helper()
	q := `(document.querySelector(` + jsString(sel) + `)?.textContent || "")`
	var text, errs string
	for _, w := range want {
		e.js(`(async () => { for (let i = 0; i < 100 && !`+q+`.includes(`+jsString(w)+`); i++) await new Promise((r) => setTimeout(r, 50)); return `+q+`; })()`, &text)
		if !strings.Contains(text, w) {
			e.t.Errorf("%s: no %q in the read-back %q", where, w, text)
		}
	}
	e.js(`[...document.querySelectorAll("[data-readback-err], .readback .errtext")].map((x) => x.textContent).join(" | ")`, &errs)
	if errs != "" {
		e.t.Errorf("%s: the read-back's errors: %s", where, errs)
	}
}

// ACT-270 (K26): a preneed's improvement and lapse rates and a fixed
// indexed annuity's surrender rates.
func TestReadBackDecrementSourcesReopened(t *testing.T) {
	e := newItemSrcEnv(t)
	own := e.readFile("riders_preneed.yaml")
	writeTo(t, filepath.Join(e.td, "riders_preneed.yaml"), own+"\nmortality:\n  improvement: {rate: 0.01, type: generational, base_year: 2017}\n")
	const lapse = "[id='field-lapse.rates_by_policy_year']"
	for _, c := range []struct{ name, route, sel, source, block, file, saved, want string }{
		{"improvement column", "/product/rpre/mortality", "[data-part=rate]", "column", "mortality", "riders_preneed.yaml", "from_inforce: src_rate",
			"improving by a yearly rate read per policy from the in-force column src_rate, from 2017"},
		{"lapse column", "/product/rpre/lapse", lapse, "column", "lapse.rates_by_policy_year", "riders_preneed.yaml", "from_inforce: src_rate",
			"Lapses run at yearly rates read per policy from the in-force column src_rate"},
		{"surrender column", "/product/fia/lapse", lapse, "column", "lapse.rates_by_policy_year", "liability_assumptions_fia.yaml", "from_inforce: src_rate",
			"Surrenders run at yearly rates read per policy from the in-force column src_rate"},
		{"surrender table", "/product/fia/lapse", lapse, "table", "lapse.rates_by_policy_year", "liability_assumptions_fia.yaml", "is_rate_by_year.csv",
			"Surrenders run at yearly rates read per policy from the table is_rate_by_year.csv"},
	} {
		e.coldOpen(c.route)
		e.srcSet(c.sel, c.source, srcOfList)
		if msg := e.isSave(); msg != "" {
			t.Fatalf("%s: not saved: %s", c.name, msg)
		}
		if raw := e.readFile(c.file); !strings.Contains(raw, c.saved) {
			t.Fatalf("%s: no %q saved:\n%s", c.name, c.saved, raw)
		}
		e.coldOpen(c.route)
		e.says(c.name, `[data-readback-for="`+c.block+`"]`, c.want)
	}
	e.noErrors("decrement sources")
}

// ACT-271 (K41): what the loans' collateral earns, from a table: on a
// universal life product and an indexed universal life sensitivity.
func TestReadBackCollateralTableReopened(t *testing.T) {
	e := newEnvWith(t, e2eProjection+`  - {name: ull, product: ul, inforce: modelpoints_ul_loans.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: ul_loans.yaml, reserve_method: pv_cash_flows}
`)
	write := func(name, text string) { writeTo(t, filepath.Join(e.td, name), text) }
	write("collateral.csv", "sex,value\nM,0.031\nF,0.043\n")
	iul := e.readFile("liability_assumptions_iul.yaml")
	if strings.Contains(iul, "\npolicy_loans:") {
		t.Fatal("the IUL fixture has loans already")
	}
	write("liability_assumptions_iul.yaml", iul+"\npolicy_loans:\n  charged_rate: 0.05\n  credited_rate_on_collateral: 0.03\n")
	write("sens/rb_iul.yaml", "format_version: 2\nextends: ../liability_assumptions_iul.yaml\n")
	write("sensitivities.yaml", e.readFile("sensitivities.yaml")+"  - name: rb\n    lines:\n      iul: sens/rb_iul.yaml\n")
	const coll = "[id='field-policy_loans.credited_rate_on_collateral']"
	for _, c := range []struct{ name, route, file string }{
		{"UL", "/product/ull/loans", "ul_loans.yaml"},
		{"IUL sensitivity", "/sensitivity/rb/product/iul/loans", "sens/rb_iul.yaml"},
	} {
		e.coldOpen(c.route)
		e.srcTable(coll, filepath.Join(e.td, "collateral.csv"))
		if msg := e.isSave(); msg != "" {
			t.Fatalf("%s: not saved: %s", c.name, msg)
		}
		if raw := e.readFile(c.file); !strings.Contains(raw, "collateral.csv") {
			t.Fatalf("%s: no table saved:\n%s", c.name, raw)
		}
		e.coldOpen(c.route)
		e.says(c.name, `[data-readback-for="policy_loans.charged_rate"]`, "The collateral earns a rate read per policy from the table collateral.csv.")
	}
	e.noErrors("collateral table")
}

// ACT-272 (K48): who takes income, from a table by attained age and by
// policy year; each field's link opens that table (ACT-345).
func TestReadBackIncomeTableReopened(t *testing.T) {
	e := act161Env(t)
	writeTo(t, filepath.Join(e.td, "use_age.csv"), "attained_age,rate\n60,0.1\n65,0.3\n70,0.5\n")
	writeTo(t, filepath.Join(e.td, "use_year.csv"), "policy_year,rate\n1,0.05\n2,0.15\n3,0.25\n")
	for i, c := range []struct{ key, table, cell string }{{"utilization_by_age", "use_age.csv", "0.5"}, {"utilization_by_policy_year", "use_year.csv", "0.25"}} {
		row := ".kincome [data-row='" + c.key + "']"
		act161Open(e, i)
		e.srcTable(row, filepath.Join(e.td, c.table))
		act161Saved(t, e, c.key)
		if raw := e.readFile("probe_fia_rider.yaml"); !strings.Contains(raw, c.table) {
			t.Fatalf("%s: no table saved:\n%s", c.key, raw)
		}
		act161Open(e, i)
		e.says(c.key, `[data-readback="income-rider"]`, "Policyholders take income: a share read per policy from the table "+c.table)
		act161Run(t, e, "probe_fia_rider.yaml")

		// The table's words open the table itself.
		e.wait(`!!document.querySelector(` + jsString(row+" a.txt[data-table-open]") + `)`)
		e.clickSel(row + " a.txt[data-table-open]")
		e.wait(`!!document.querySelector("[data-table-page-of] [data-shape-rows]")`)
		var page struct{ Source, Text, Cells string }
		e.js(`(() => { const p = document.querySelector("[data-table-page-of]"); return { Source: p.dataset.tableSource, Text: p.textContent, Cells: [...p.querySelectorAll("td, td input")].map((x) => x.value ?? x.textContent).join(" ") }; })()`, &page)
		if page.Source != "file" || strings.Contains(page.Text, "No table yet") || !strings.Contains(page.Text, c.table) || !strings.Contains(page.Cells, c.cell) {
			t.Errorf("%s: the table link opened %s %q, cells %q", c.key, page.Source, page.Text, page.Cells)
		}
	}
	e.noErrors("income tables")
}

// ACT-273 (K50): an index strategy's and the fixed account's rates by
// policy year, from a table or a column, on the product and a sensitivity.
func TestReadBackStrategySourcesReopened(t *testing.T) {
	const table, column = "read per policy from the table is_rate_by_year.csv", "read per policy from the in-force column src_rate"
	cases := []struct {
		route, scope, key, source string
		sens                      bool
		want                      string
	}{
		{"strategies/0", "[data-strategy=SP500_CAP]", "cap_by_policy_year", "table", false, "capped at a rate " + table},
		{"strategies/0", "[data-strategy=SP500_CAP]", "option_budget_pct_by_policy_year", "table", false, "The option budget is " + table},
		{"strategies/1", "[data-strategy=SP500_PAR]", "participation_by_policy_year", "table", false, "times a rate " + table},
		{"strategies/2", "[data-strategy=SP500_SPREAD]", "spread_by_policy_year", "table", false, "less a spread " + table},
		{"strategies/3", "[data-strategy=SP500_TRIGGER]", "trigger_rate_by_policy_year", "column", false, "This term: a rate " + column},
		{"strategies/7", "[data-strategy=SPEC_3Y]", "credit_by_policy_year", "table", false, "This term: a rate " + table},
		{"strategies/9", "[data-strategy=SP500_SUM]", "monthly_cap_by_policy_year", "table", false, "each capped at a rate " + table},
		{"fixed", "[data-fixed-account] [data-strategy=FIXED]", "declared_rate_by_policy_year", "table", false, "each renewal takes a rate " + table},
		{"strategies/0", "[data-strategy=SP500_CAP]", "cap_by_policy_year", "table", true, "capped at a rate " + table},
		{"strategies/3", "[data-strategy=SP500_TRIGGER]", "trigger_rate_by_policy_year", "column", true, "This term: a rate " + column},
	}
	for i := range 2 { // each half on its own model, side by side
		t.Run([]string{"index", "others"}[i], func(t *testing.T) {
			e := newItemSrcEnv(t)
			for j, c := range cases {
				if j%2 != i {
					continue
				}
				name := c.route + " " + c.key
				if c.sens {
					name = "sensitivity " + name
				}
				p := isPage{name, "fia", c.route, c.scope, "liability_assumptions_fia.yaml"}
				e.isOpen(p, c.sens)
				row := c.scope + ` [data-row="` + c.key + `"]`
				e.srcSet(row, c.source, srcOfList)
				if msg := e.isSave(); msg != "" {
					t.Fatalf("%s: not saved: %s", name, msg)
				}
				e.isOpen(p, c.sens)
				if src, text := e.srcShown(row); !strings.Contains(text, "is_rate_by_year") && !strings.Contains(text, "src_rate") {
					t.Errorf("%s: reopened on %s %q", name, src, text)
				}
				e.says(name, "#main [data-readback]", c.want)
			}
			e.noErrors("strategy sources")
		})
	}
}
