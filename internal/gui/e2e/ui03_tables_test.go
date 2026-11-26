//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// tableOffers opens a table field's source menu and lists what it offers
// (the UI03 walk's words), closing it again.
func (e *env) tableOffers(key string) []string {
	e.t.Helper()
	var out []string
	e.js(`(async () => {
		const src = document.querySelector("[data-table-std='`+key+`'] .src");
		if (!src) return [];
		src.click();
		for (let i = 0; i < 40 && !document.querySelector(".kmenu"); i++) await new Promise(r => setTimeout(r, 25));
		const vals = [...document.querySelectorAll(".kmenu button")].map(b => b.dataset.value || "");
		const heads = [...document.querySelectorAll(".kmenu .kmh, .kmenu button.kmsub .kml")].map(h => h.textContent);
		document.querySelectorAll(".kmenu").forEach(m => { m.unplace && m.unplace(); m.remove(); });
		const out = [];
		if (vals.includes("default")) out.push("Default");
		if (vals.includes("value")) out.push("Value");
		if (vals.some(v => v.startsWith("inforce:")) || heads.includes("In-force column")) out.push("In-force");
		if (vals.some(v => v.startsWith("table:") || v === "browse" || v === "drawer")) out.push("Table");
		if (vals.includes("more:Varies by…")) out.push("Varies by");
		return out;
	})()`, &out)
	return out
}

// pickTableSource opens a table field's source menu and picks the entry whose
// value is v.
func (e *env) pickTableSource(key, v string) {
	e.t.Helper()
	e.clickSel("[data-table-std='" + key + "'] .src")
	sel := ".kmenu button[data-value='" + v + "']"
	e.wait(`!!document.querySelector(` + jsString(sel) + `)`)
	e.clickSel(sel)
}

// A table file's field (UI03, ui.js tableField) is the standard source
// field: Default · Value · In-force · Table · Varies by…, for the COI
// table (a table with a page of its own), the guaranteed maximum (the COI
// maximum's row) and the surrender charge (a table drawn by the form).
// Value is a flat rate, saved as a number in place of the file name and
// read back as Value; In-force is a column of codes, each code a table or
// a flat rate, saved as {from_inforce, codes, default} and read back as
// In-force.
func TestTableFieldStandardSources(t *testing.T) {
	e := newEnv(t)
	withMaximums(t, e)
	// An attribute reading the death benefit option column: the codes the
	// COI table is chosen by.
	lay := filepath.Join(e.td, "inforce", "actuarigo_ul.yaml")
	b, _ := os.ReadFile(lay)
	os.WriteFile(lay, append(b, []byte("\nattributes:\n  coi_class: {column: db_option}\n")...), 0o644)
	e.ulCharges()
	want := []string{"Default", "Value", "In-force", "Table", "Varies by"}
	for _, k := range []string{"universal_life.coi.table", "universal_life.coi.guaranteed_table"} {
		if got := e.tableOffers(k); !slices.Equal(got, want) {
			t.Errorf("%s offers %v, want %v", k, got, want)
		}
	}

	// Value: a flat COI rate per 1,000.
	const coi = "universal_life.coi.table"
	e.pickTableSource(coi, "value")
	e.wait(`document.querySelector("[data-table-std='` + coi + `']").dataset.tableMode === "value"`)
	e.setIn("[data-table-std='"+coi+"']", "input", "1.5")
	e.save()
	y, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_ul.yaml"))
	if !strings.Contains(string(y), "table: 1.5\n") {
		t.Fatalf("the flat COI rate is not saved as a number:\n%s", y)
	}
	e.ulCharges()
	var got struct {
		Mode, Value, Tab string
	}
	read := func() {
		e.js(`(() => { const b = document.querySelector("[data-table-std='`+coi+`']"); const i = b.querySelector("input"); return { Mode: b.dataset.tableMode, Value: i ? i.value : "", Tab: b.querySelector(".src").textContent.replace(" ▾", "") }; })()`, &got)
	}
	read()
	if got.Mode != "value" || got.Value != "1.5" || got.Tab != "Value" {
		t.Errorf("the flat rate reads back as %+v", got)
	}

	// In-force: the COI table by the coi_class codes.
	e.pickTableSource(coi, "inforce:db_option")
	e.wait(`!!document.querySelector("dialog [data-code-row]")`)
	e.js(`(() => {
		const set = (i, v) => { i.value = v; i.dispatchEvent(new Event("input", {bubbles: true})); };
		const rows = [...document.querySelectorAll("dialog [data-code-row]")];
		for (const r of rows) set(r.querySelector("[data-code-table]"), r.querySelector("[data-code]").value === "A" ? "0.8" : "ul_coi_select_ultimate.csv");
		set(document.querySelector("dialog [data-code-default]"), "ul_coi_select_ultimate.csv");
		[...document.querySelectorAll("dialog .dfoot button")].find(b => b.textContent === "Use these").click();
		return rows.map(r => r.querySelector("[data-code]").value);
	})()`, nil)
	e.wait(`document.querySelector("[data-table-std='` + coi + `']") && document.querySelector("[data-table-std='` + coi + `']").dataset.tableMode === "inforce"`)
	e.save()
	y, _ = os.ReadFile(filepath.Join(e.td, "liability_assumptions_ul.yaml"))
	if s := string(y); !strings.Contains(s, "from_inforce: coi_class") || !strings.Contains(s, "A: 0.8") || !strings.Contains(s, "default: ul_coi_select_ultimate.csv") {
		t.Fatalf("the codes are not saved:\n%s", y)
	}
	e.ulCharges()
	read()
	var codes string
	e.js(`(document.querySelector("[data-table-codes]") || {}).textContent || ""`, &codes)
	if got.Mode != "inforce" || got.Tab != "In-force" || !strings.Contains(codes, "A: 0.8") {
		t.Errorf("the codes read back as %+v, %q", got, codes)
	}

	// Default: the key left out.
	e.pickTableSource(coi, "default")
	e.save()
	y, _ = os.ReadFile(filepath.Join(e.td, "liability_assumptions_ul.yaml"))
	if strings.Contains(string(y), "coi_class") {
		t.Errorf("Default left the codes in the file:\n%s", y)
	}

	// The surrender charge per 1,000, a table the form draws.
	e.open("/product/ul/features/surrender")
	e.wait(`!!document.querySelector("[data-table-std='universal_life.surrender_charge_per_1000.table']")`)
	if got := e.tableOffers("universal_life.surrender_charge_per_1000.table"); !slices.Equal(got, want) {
		t.Errorf("the surrender charge offers %v, want %v", got, want)
	}
	e.noErrors("table fields")
}
