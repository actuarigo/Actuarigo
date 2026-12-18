//go:build e2e

package e2e

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// reserveMenu picks an entry of the Reserve method dropdown by its value
// ("" for None), and waits for the row to show it.
func (e *env) reserveMenu(value string) {
	e.t.Helper()
	e.clickSel("#reserve-method")
	e.wait(`!!document.querySelector('.kmenu[data-menu="reserve-method"] button[data-value=` + jsString(value) + `]')`)
	e.clickSel(`.kmenu[data-menu="reserve-method"] button[data-value=` + jsString(value) + `]`)
	e.wait(`document.querySelector("#reserve-method").dataset.value === ` + jsString(value))
}

// reserveEntries are the Reserve method dropdown's entries' values, the
// menu opened and closed again.
func (e *env) reserveEntries(shot string) []string {
	e.t.Helper()
	e.clickSel("#reserve-method")
	e.wait(`!!document.querySelector('.kmenu[data-menu="reserve-method"] button')`)
	if shot != "" {
		e.screenshot(shot)
	}
	var vals []string
	e.js(`[...document.querySelectorAll('.kmenu[data-menu="reserve-method"] button')].map((b) => b.dataset.value)`, &vals)
	e.js(`(() => { document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })); return true; })()`, nil)
	e.wait(`!document.querySelector('.kmenu[data-menu="reserve-method"]')`)
	return vals
}

// fdaLine is the fda line of the model's file, its keys.
func fdaLine(t *testing.T, td string) map[string]any {
	t.Helper()
	raw, _ := os.ReadFile(filepath.Join(td, "e2e_projection.yaml"))
	var p struct {
		Lines []map[string]any `yaml:"lines_of_business"`
	}
	if err := yaml.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	for _, l := range p.Lines {
		if l["name"] == "fda" {
			return l
		}
	}
	t.Fatalf("the model's file has no fda line:\n%s", raw)
	return nil
}

// PJ2b: a product's reserve method on its Valuation settings. On a
// deferred annuity whose settings file cannot be found: the page's red
// line; Browse sets the file. Each method picked and saved is the model's
// file's, and the reopened page shows it; the ledger rows only under
// Present value of cash flows; the unvetted note only under Legacy US
// statutory. A term product is not offered Account value, a SPIA not Cash
// value. A run on Present value of cash flows writes a reserve that is
// not zero.
func TestProductReserveMethod(t *testing.T) {
	e := newEnvWith(t, strings.Replace(e2eProjection, "assumptions: liability_assumptions_fda.yaml, reserve_method: pv_cash_flows}",
		"assumptions: liability_assumptions_fda.yaml, reserve_method: pv_cash_flows, statutory_basis: us_stat/no_such_basis.yaml}", 1))
	e.open("/product/fda/valuation")
	e.wait(`!!document.querySelector("#reserve-method") && !!document.querySelector("#statutory-basis") && !!document.querySelector("#product-belongs-to a.row")`)

	// The section's groups, in order.
	var groups []string
	e.js(`[...document.querySelectorAll(".kpage .kgroup")].map((g) => g.dataset.group || (g.querySelector(".gh span") || g.querySelector(".gh") || {}).textContent || "")`, &groups)
	want := []string{"Reserve in projections", "Legacy US statutory reserve", "US statutory reserve (CARVM)", "Belongs to"}
	groups = slices.DeleteFunc(groups, func(g string) bool { return !slices.Contains(want, g) })
	if !slices.Equal(groups, want) {
		t.Errorf("Valuation settings' groups %q, want %q", groups, want)
	}
	var small string
	e.js(`document.querySelector('[data-row="reserve_method"] .lbl small').textContent`, &small)
	if small != "What a projection holds as this product's reserve" {
		t.Errorf("the method's small print %q", small)
	}

	// A settings file that cannot be found: the page's red line.
	e.wait(`(document.querySelector("#readiness [data-file-error]") || {}).textContent?.includes("no_such_basis.yaml cannot be found")`)
	e.screenshot("pj2b_fda_settings_missing")
	// Browse sets it.
	e.clickSel(`#statutory-basis [data-browse="statutory_basis"]`)
	e.pickPath(filepath.Join(e.td, "us_stat", "fixture_basis.yaml"))
	e.wait(`document.querySelector("#statutory-basis [data-file-name]").textContent === "fixture_basis.yaml"`)
	e.wait(`document.querySelector("#readiness").classList.contains("hidden")`)
	e.save()
	fileHas(t, filepath.Join(e.td, "e2e_projection.yaml"), "statutory_basis: us_stat/fixture_basis.yaml")

	// Present value of cash flows: the ledger rows.
	if got := e.reserveEntries("pj2b_fda_reserve_menu"); !slices.Equal(got, []string{"", "pv_cash_flows", "account_value", "cash_value", "us_stat"}) {
		t.Errorf("the fda's entries %q", got)
	}
	e.clickSel("#reserve-anchor input")
	e.wait(`!!document.querySelector("#reserve-missing-unscaled")`)
	e.pick(`[data-row="reserve_anchor_missing_groups"]`, "Left unscaled")
	e.screenshot("pj2b_fda_reserve_pv_ledger")
	e.save()
	if l := fdaLine(t, e.td); l["reserve_anchor"] != "ledger" || l["reserve_anchor_missing_groups"] != "unscaled" {
		t.Errorf("the fda line after scaling to the ledger: %s", l)
	}

	// Each method, saved and reopened.
	for _, m := range []struct{ value, label string }{
		{"account_value", "Account value"},
		{"cash_value", "Cash value"},
		{"us_stat", "Legacy US statutory"},
		{"", "None"},
		{"pv_cash_flows", "Present value of cash flows"},
	} {
		e.reserveMenu(m.value)
		var anchor, unvetted bool
		e.js(`!!document.querySelector("#reserve-anchor")`, &anchor)
		e.js(`!!document.querySelector("[data-unvetted]")`, &unvetted)
		if anchor != (m.value == "pv_cash_flows") {
			t.Errorf("%s: the ledger row shown %v", m.label, anchor)
		}
		if unvetted != (m.value == "us_stat") {
			t.Errorf("%s: the unvetted note shown %v", m.label, unvetted)
		}
		if m.value == "us_stat" {
			var text string
			e.js(`document.querySelector("[data-unvetted]").textContent`, &text)
			if text != "These calculations have not been vetted. Do not rely on them for valuation reporting." {
				t.Errorf("the unvetted note %q", text)
			}
			e.screenshot("pj2b_fda_reserve_legacy")
		}
		e.save()
		l := fdaLine(t, e.td)
		if got, _ := l["reserve_method"].(string); got != m.value {
			t.Errorf("%s: the fda line %v", m.label, l)
		}
		if _, ok := l["reserve_anchor"]; ok {
			t.Errorf("%s: the fda line keeps its ledger keys: %v", m.label, l)
		}
		e.open("/product/term/valuation")
		e.wait(`!!document.querySelector("#reserve-method")`)
		e.open("/product/fda/valuation")
		e.wait(`!!document.querySelector("#reserve-method") && document.querySelector("#reserve-method").textContent === ` + jsString(m.label))
	}

	// Clear takes the settings file away; saved, the line names none. Browse
	// sets it again.
	e.clickSel(`#statutory-basis [data-clear="statutory_basis"]`)
	e.wait(`document.querySelector("#statutory-basis [data-file-name]").textContent === "None"`)
	e.save()
	if _, ok := fdaLine(t, e.td)["statutory_basis"]; ok {
		t.Errorf("the fda line keeps its settings file after Clear: %v", fdaLine(t, e.td))
	}
	e.clickSel(`#statutory-basis [data-browse="statutory_basis"]`)
	e.pickPath(filepath.Join(e.td, "us_stat", "fixture_basis.yaml"))
	e.wait(`document.querySelector("#statutory-basis [data-file-name]").textContent === "fixture_basis.yaml"`)
	e.save()

	// A route to the Settings file row (a table's Used by, the search)
	// lands on it once the rows arrive.
	e.open("/projection")
	e.open("/product/fda/valuation?s=statutory-basis")
	e.wait(`!!document.querySelector("#statutory-basis.landed")`)

	// Account value is not offered on a term product, nor Cash value on a
	// SPIA, which has no cash values.
	e.open("/product/term/valuation")
	e.wait(`!!document.querySelector("#reserve-method")`)
	if got := e.reserveEntries(""); slices.Contains(got, "account_value") || !slices.Contains(got, "pv_cash_flows") {
		t.Errorf("term's entries %q", got)
	}
	e.open("/product/spia/valuation")
	e.wait(`!!document.querySelector("#reserve-method")`)
	if got := e.reserveEntries(""); slices.Contains(got, "cash_value") {
		t.Errorf("spia's entries %q", got)
	}

	// A run of the fda on Present value of cash flows: its reserve.
	run := filepath.Join(e.td, "e2e_run.yaml")
	out := filepath.Join(filepath.Dir(e.td), "out_pj2b")
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: none\nout: "+out+"\nlines: [fda]\n"), 0o644)
	e.runFromPage(out)
	f, err := os.Open(filepath.Join(out, "aggregate_cashflows.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("aggregate_cashflows.csv: %v, %d rows", err, len(rows))
	}
	i := slices.Index(rows[0], "reserve_eom")
	if i < 0 {
		t.Fatalf("aggregate_cashflows.csv has no reserve_eom: %v", rows[0])
	}
	if x, _ := strconv.ParseFloat(rows[1][i], 64); x == 0 {
		t.Errorf("reserve_eom in the first row %q, want the present value of cash flows", rows[1][i])
	}
	e.noErrors("product reserve method")
}
