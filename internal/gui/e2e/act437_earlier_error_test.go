//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

const act437Table = "/product/ul/features/table:universal_life.surrender_charge_per_1000.table"

// ACT-437: a table of a product that already has an error. A bad value was
// written to the file, the page saying "Saved": the loader says only the
// table's error, or only the earlier one, and neither was taken for the
// table's. It is refused, said and put back; a good value is saved.
func TestACT437BadTableOnAProductWithAnError(t *testing.T) {
	const csv = "ul_sc_per_1000.csv"
	year := "[data-table-page-of] input[data-col-index='1']"
	for _, c := range []struct {
		name, projection string
		give             func(e *env)
	}{
		{"no scenarios chosen", e2eProjectionNoScenarios, func(*env) {}},
		{"a missing file", e2eProjection, func(e *env) {
			ul := e.readFile("liability_assumptions_ul.yaml")
			if !strings.Contains(ul, "table: ul_coi_select_ultimate.csv") {
				t.Fatal("the fixture's cost of insurance table moved")
			}
			writeTo(t, filepath.Join(e.td, "liability_assumptions_ul.yaml"), strings.Replace(ul, "table: ul_coi_select_ultimate.csv", "table: coi_to_come.csv", 1))
		}},
		{"no error", e2eProjection, func(*env) {}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnvWith(t, c.projection)
			c.give(e)
			open := func() {
				e.open("/liabilities/products")
				e.open(act437Table)
				e.wait(`!!document.querySelector("` + act383Cell("1") + `")`)
			}
			open()
			files := moreFiles(e.td)
			was := e.appFixValue(act383Cell("1"))
			for _, bad := range []struct{ box, text, put string }{{act383Cell("1"), "x", was}, {act383Cell("1"), "-5", was}, {year, "2.5", "2"}} {
				e.act350Type(bad.box, bad.text)
				var saved bool
				e.js(saveClick, &saved)
				banners, toasts, unsaved := e.act383Page()
				if saved || !unsaved || !strings.Contains(banners, "Not saved:") || !strings.Contains(banners, bad.text) || strings.Contains(banners+toasts, "Saved") {
					t.Errorf("%s: saved %v, unsaved %v, the page says %q, %q", bad.text, saved, unsaved, banners, toasts)
				}
				if strings.Contains(banners, "to_come") || strings.Contains(banners, "scenario") || strings.Contains(banners, "actuarigo-table-check") {
					t.Errorf("%s: refused for something else: %q", bad.text, banners)
				}
				if d := act350Texts(files, moreFiles(e.td)); d != "" {
					t.Errorf("%s: the files changed:\n%.500s", bad.text, d)
				}
				if got := e.appFixValue(bad.box); got != bad.text {
					t.Errorf("%s: after Save the box holds %q", bad.text, got)
				}
				e.act350Type(bad.box, bad.put)
			}
			e.act350Type(act383Cell("1"), "15.25")
			e.js(saveClick, nil)
			banners, _, unsaved := e.act383Page()
			if got := e.readFile(csv); unsaved || strings.Contains(banners, "Not saved") || !strings.Contains(got, "\n1,1,15.25\n") {
				t.Errorf("a good value: unsaved %v, the page says %q, the file:\n%.200s", unsaved, banners, got)
			}
			open()
			if got := e.appFixValue(act383Cell("1")); got != "15.25" {
				t.Errorf("reopened, the cell holds %q", got)
			}
		})
	}
}

// A bad table in a save refused for another field (a loan's collateral rate
// left blank): put back, its reason said beside the field's, its cell kept as
// typed. A good one stays saved, and the page says so.
func TestACT437TableBesideARefusedField(t *testing.T) {
	const csv = "ul_sc_per_1000.csv"
	for _, projection := range []string{e2eProjection, e2eProjectionNoScenarios} {
		for _, typed := range []string{"-5", "15.25"} {
			e := newEnvWith(t, projection)
			writeTo(t, filepath.Join(e.td, "liability_assumptions_ul.yaml"), e.readFile("liability_assumptions_ul.yaml")+
				"\npolicy_loans:\n  loan_basis: account_value\n  charged_rate: 0.061\n  credited_rate_on_collateral: 0.034\n")
			was := e.readFile(csv)
			e.open(act437Table)
			e.wait(`!!document.querySelector("` + act383Cell("1") + `")`)
			e.js(`(() => { const f = window.fetch; window.fetch = (u, o) => {
				if (u === "/api/doc" && o && o.method === "POST") { const b = JSON.parse(o.body); for (const k in b.values) if (k === "policy_loans.credited_rate_on_collateral") b.values[k] = null; o = { ...o, body: JSON.stringify(b) }; }
				return f(u, o); }; return true; })()`, nil)
			e.act350Type(act383Cell("1"), typed)
			e.js(saveClick, nil)
			banners, toasts, _ := e.act383Page()
			bad := typed == "-5"
			if !strings.Contains(banners, "ollateral") || strings.Contains(banners, "Table not saved:") != bad || strings.Contains(banners, "Saved all the same:") == bad || strings.Contains(toasts, "Saved") {
				t.Errorf("%s, %s: the page says %q, %q", projection, typed, banners, toasts)
			}
			if got := e.readFile(csv); (got == was) != bad {
				t.Errorf("%s, %s: the table on disk changed: %v", projection, typed, got != was)
			}
			if got := e.appFixValue(act383Cell("1")); got != typed {
				t.Errorf("%s, %s: the cell holds %q", projection, typed, got)
			}
		}
	}
}

// A table the server could not check (its answer given here: few documents
// stop it) is saved, and the page says so once, quietly, and why.
func TestACT437TableNotChecked(t *testing.T) {
	e := newEnvWith(t, e2eProjectionNoScenarios)
	e.open(act437Table)
	e.wait(`!!document.querySelector("` + act383Cell("1") + `")`)
	e.js(`(() => { const f = window.fetch; window.fetch = async (...a) => { const r = await f(...a);
		if (a[0] !== "/api/doc" || !a[1] || a[1].method !== "POST") return r;
		const b = await r.json(); b.tables_unchecked = ["the file base.yaml cannot be found"]; return new Response(JSON.stringify(b), { status: r.status, headers: { "Content-Type": "application/json" } }); }; return true; })()`, nil)
	e.act350Type(act383Cell("1"), "15.25")
	e.js(saveClick, nil)
	banners, toasts, unsaved := e.act383Page()
	if unsaved || strings.Contains(toasts, "Saved") || strings.Count(banners, "could not be checked") != 1 || !strings.Contains(banners, "base.yaml") {
		t.Errorf("unsaved %v, the page says %q, %q", unsaved, banners, toasts)
	}
	if !strings.Contains(e.readFile("ul_sc_per_1000.csv"), "\n1,1,15.25\n") {
		t.Error("the table is not saved")
	}
}
