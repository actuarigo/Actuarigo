//go:build e2e

package e2e

// The app walk of 2026-12-10,
// finding 51: on an Endowment sensitivity, a named Maintenance expense
// added with a rate that differs in its first three policy years (12, 14,
// 16), saved and reopened; changing the first year to 18 on its Rate by
// policy year table put the cell back to 12 at once (the sensitivity's
// own item's table was drawn as the base's, read only), Save and check
// said saved, and the table still read 12, 14, 16.

import (
	"context"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// gridCells are the values of the open table page's grid, row by row.
func (e *env) gridCells() []string {
	e.t.Helper()
	var out []string
	e.js(`[...document.querySelectorAll(".ktablepage [data-group=Values] tr[data-table-row]")].map(r => (r.querySelector("input.cell[data-col]") || {}).value ?? "")`, &out)
	return out
}

// gridCell is the value cell of row i of the table page of key.
func gridCell(key string, i int) string {
	return `.ktablepage[data-table-page-of="` + key + `"] [data-group=Values] tr[data-table-row="` + strconv.Itoa(i) + `"] input.cell[data-col]`
}

// retype clicks the cell sel and types text over what it holds, key by
// key, as a person does: a cell the page does not let one into keeps its
// value.
func (e *env) retype(sel, text string) {
	e.t.Helper()
	if err := chromedp.Run(e.ctx, chromedp.Click(sel, chromedp.ByQuery), chromedp.KeyEvent(kb.End+strings.Repeat(kb.Backspace, 12)+text+kb.Tab)); err != nil {
		e.t.Fatalf("typing %q into %s: %v", text, sel, err)
	}
}

// fileState is a file's bytes and modification time.
type fileState struct {
	b   string
	mod int64
}

func (e *env) stateOf(name string) fileState {
	e.t.Helper()
	fi, err := os.Stat(filepath.Join(e.td, name))
	if err != nil {
		e.t.Fatal(err)
	}
	return fileState{e.readFile(name), fi.ModTime().UnixNano()}
}

func TestWalk51ItemRateTableEdit(t *testing.T) {
	e := newItemSrcEnv(t)
	const sensFile = "sens/is_endowment.yaml"
	const baseFile = "liability_assumptions_endowment.yaml"
	const list = "expenses.items"
	const key = "expenses.items[5].rate_by_policy_year"
	base0 := e.stateOf(baseFile)
	item := sensRoute(itemSrcSens, "endowment", "expenses/5")
	page := `.ktablepage[data-table-page-of="` + key + `"]`
	// reopen reads the item afresh from the files and opens its table from
	// the Rate's link.
	reopen := func() {
		e.open(item)
		e.reload()
		link := costRow(list, "rate_by_policy_year") + " a[data-table-open]"
		e.wait(`!!document.querySelector(` + jsString(link) + `)`)
		e.clickSel(link)
		e.wait(`!!document.querySelector(` + jsString(gridCell(key, 2)) + `)`)
	}
	editable := func(when string) {
		var st struct{ SensBase, Inert bool }
		e.js(`(() => { const p = document.querySelector(`+jsString(page)+`); return { SensBase: "sensBase" in p.dataset, Inert: p.querySelector("[data-group=Values]").inert }; })()`, &st)
		if st.SensBase || st.Inert {
			t.Errorf("%s: the sensitivity's own expense's table is drawn as the base's, read only: %+v", when, st)
		}
	}

	// The sensitivity's Expenses › Add expense, named Maintenance (a
	// maintenance expense per policy); Rate › By policy year opens its
	// table: 12, 14 and 16 in policy years 1 to 3, typed.
	e.open(sensRoute(itemSrcSens, "endowment", "expenses"))
	add := "[data-list='" + list + "/maintenance'] .addrow"
	e.wait(`!!document.querySelector(` + jsString(add) + `)`)
	e.clickSel(add)
	e.wait(`/\/expenses\/5$/.test(location.hash.split("?")[0]) && !!document.querySelector("` + costRow(list, "name") + ` input")`)
	e.typeIn(costRow(list, "name")+" input", "Maintenance")
	e.pickSource(costRow(list, "rate"), "more:By policy year")
	e.wait(`location.hash.includes("table:` + key + `") && !!document.querySelector(` + jsString(gridCell(key, 0)) + `)`)
	editable("Rate › By policy year")
	var src string
	e.js(`document.querySelector(`+jsString(page)+`).dataset.tableSource`, &src)
	if src != "inline" {
		t.Errorf("the new item's table opens as %q, not its list by policy year", src)
	}
	e.retype(gridCell(key, 0), "12")
	for i, v := range []string{"14", "16"} {
		e.clickSel(page + " [data-row-add]")
		e.wait(`!!document.querySelector(` + jsString(gridCell(key, i+1)) + `)`)
		e.retype(gridCell(key, i+1), v)
	}
	if got := e.gridCells(); strings.Join(got, ",") != "12,14,16" {
		t.Fatalf("the new table reads %v", got)
	}
	if msg := e.isSave(); msg != "" {
		t.Fatalf("the new expense: not saved: %s", msg)
	}
	text := e.readFile(sensFile)
	if k := strings.Index(text, "name: Maintenance\n"); k < 0 || !strings.Contains(text[k:], "rate_by_policy_year: [12, 14, 16]") {
		t.Fatalf("the new expense is not saved as typed:\n%s", text)
	}
	saved := e.stateOf(sensFile)

	// Reopen the named expense, then its Rate by policy year table; year
	// 1 to 18: the cell reads 18.
	reopen()
	if got := e.gridCells(); strings.Join(got, ",") != "12,14,16" {
		t.Fatalf("reopened, the table reads %v", got)
	}
	editable("reopened")
	e.retype(gridCell(key, 0), "18")
	if got := e.gridCells(); strings.Join(got, ",") != "18,14,16" {
		t.Errorf("after typing 18 in year 1, the table reads %v", got)
	}
	if msg := e.isSave(); msg != "" {
		t.Fatalf("Save and check: %s", msg)
	}
	// The file holds 18; reopened, the table reads 18, 14, 16.
	text = e.readFile(sensFile)
	if k := strings.Index(text, "name: Maintenance\n"); k < 0 || !strings.Contains(text[k:], "rate_by_policy_year: [18, 14, 16]") {
		t.Errorf("the sensitivity's file does not hold 18 in year 1:\n%s", text)
	}
	reopen()
	if got := e.gridCells(); strings.Join(got, ",") != "18,14,16" {
		t.Errorf("reopened after the save, the table reads %v", got)
	}

	// The run: one new policy in its first policy year, its monthly detail
	// on the base and on the sensitivity.
	// The item's own column, per policy per year: 18 in policy year 1,
	// 14 in year 2, monthly on the policies in force; the base has no
	// such item, and the line's maintenance expense is the base's plus it.
	baseRun, sensRun := e.w51Run(baseFile), e.w51Run(sensFile)
	if _, ok := baseRun[0]["expense_maintenance"]; ok {
		t.Error("the base's run has the sensitivity's Maintenance expense")
	}
	for _, m := range []int{0, 12} {
		s, b := sensRun[m], baseRun[m]
		rate := map[string]float64{"1": 18, "2": 14}[s["policy_year"].s]
		want := s["inforce_bom"].f * rate / 12
		got := s["expense_maintenance"].f
		t.Logf("month %d, policy year %s: base maintenance %.4f; sensitivity maintenance %.4f, of which Maintenance %.4f (%.4f policies × %.0f / 12)",
			m+1, s["policy_year"].s, b["maintenance_expenses"].f, s["maintenance_expenses"].f, got, s["inforce_bom"].f, rate)
		if rate == 0 || math.Abs(got-want) > 1e-6 || math.Abs(s["maintenance_expenses"].f-b["maintenance_expenses"].f-got) > 1e-6 {
			t.Errorf("month %d (policy year %s): the run's Maintenance is %v, want %v; maintenance %v over the base's %v",
				m+1, s["policy_year"].s, got, want, s["maintenance_expenses"].f, b["maintenance_expenses"].f)
		}
	}

	// Put back: 12 in year 1 leaves the file as the first save wrote it.
	e.retype(gridCell(key, 0), "12")
	if msg := e.isSave(); msg != "" {
		t.Fatalf("put back: %s", msg)
	}
	if got := e.readFile(sensFile); got != saved.b {
		t.Errorf("put back, the sensitivity's file is not as it was:\n%s\nwas:\n%s", got, saved.b)
	}
	if now := e.stateOf(baseFile); now != base0 {
		t.Error("the sensitivity wrote its base's file")
	}
	e.noErrors("finding 51")
}

// A new expense or commission's Rate › By policy year opens its table as
// the item's list by policy year, its first row blank, on a product and
// on a sensitivity: typed and saved, the list is the item's (it opened
// as a blank new table file, Rows None, before).
func TestNewItemByYearTable(t *testing.T) {
	e := newItemSrcEnv(t)
	for _, c := range []struct {
		sens       bool
		section    string
		list, name string
		file       string
	}{
		{false, "expenses", "expenses.items", "Maintenance", "liability_assumptions_endowment.yaml"},
		{false, "commissions", "commissions.items", "Trail", "liability_assumptions_endowment.yaml"},
		// The sensitivity already inherits Trail and its output column.
		{true, "commissions", "commissions.items", "Extra trail", "sens/is_endowment.yaml"},
	} {
		where := map[bool]string{false: "product", true: "sensitivity"}[c.sens] + " " + c.section
		route := "/product/endowment/" + c.section
		if c.sens {
			route = sensRoute(itemSrcSens, "endowment", c.section)
		}
		base := e.stateOf("liability_assumptions_endowment.yaml")
		e.open(route)
		e.reload()
		add := "[data-add-item='" + c.list + "']"
		e.wait(`!!document.querySelector(` + jsString(add) + `)`)
		e.clickSel(add)
		e.wait(`/\/\d+$/.test(location.hash.split("?")[0]) && !!document.querySelector("` + costRow(c.list, "name") + ` input")`)
		var n string
		e.js(`location.hash.split("?")[0].split("/").pop()`, &n)
		key := c.list + "[" + n + "].rate_by_policy_year"
		e.typeIn(costRow(c.list, "name")+" input", c.name)
		e.pickSource(costRow(c.list, "rate"), "more:By policy year")
		e.wait(`!!document.querySelector(` + jsString(gridCell(key, 0)) + `)`)
		var src string
		e.js(`document.querySelector('.ktablepage[data-table-page-of="`+key+`"]').dataset.tableSource`, &src)
		if src != "inline" {
			t.Errorf("%s: the new item's table opens as %q, not its list by policy year", where, src)
		}
		e.retype(gridCell(key, 0), "0.03")
		e.clickSel(`.ktablepage [data-row-add]`)
		e.wait(`!!document.querySelector(` + jsString(gridCell(key, 1)) + `)`)
		e.retype(gridCell(key, 1), "0.02")
		if msg := e.saveDocument(filepath.Join(e.td, c.file)); msg != "" {
			t.Fatalf("%s: not saved: %s", where, msg)
		}
		if c.sens && e.stateOf("liability_assumptions_endowment.yaml") != base {
			t.Fatal("sensitivity changed the base")
		}
		text := e.readFile(c.file)
		if k := strings.Index(text, "name: "+c.name+"\n"); k < 0 || !strings.Contains(text[k:], "rate_by_policy_year: [0.03, 0.02]") {
			t.Errorf("%s: the new item is not saved as typed:\n%s", where, text)
		}
		e.coldOpen(route + "/" + n)
		link := costRow(c.list, "rate_by_policy_year") + " a[data-table-open]"
		e.wait(`!!document.querySelector(` + jsString(link) + `)`)
		e.clickSel(link)
		for i, want := range []string{"0.03", "0.02"} {
			e.wait(`document.querySelector(` + jsString(gridCell(key, i)) + `)?.value === ` + jsString(want))
		}
	}
	e.noErrors("new item by year")
}

// w51Cell is a detail cell: its text and its number.
type w51Cell struct {
	s string
	f float64
}

// w51Run runs the Endowment line on assumptions (its base, or the
// sensitivity's file over it) for one policy issued in the month before
// the valuation date (in its first policy year for the projection's first
// eleven months), and gives its monthly detail.
func (e *env) w51Run(assumptions string) []map[string]w51Cell {
	e.t.Helper()
	in := e.readFile("is_endowment.csv")
	lines := strings.Split(strings.TrimSpace(in), "\n")
	var rec string
	for _, l := range lines {
		if strings.HasPrefix(l, "MB20_F45_Q,") {
			rec = strings.Replace(strings.Replace(l, "MB20_F45_Q,", "W51_NEW,", 1), ",2025-02-01,", ",2026-01-01,", 1)
		}
	}
	if rec == "" {
		e.t.Fatal("the Endowment in-force has no MB20_F45_Q")
	}
	if err := os.WriteFile(filepath.Join(e.td, "w51_endowment.csv"), []byte(lines[0]+"\n"+rec+"\n"), 0o644); err != nil {
		e.t.Fatal(err)
	}
	head := itemSrcProjection[:strings.Index(itemSrcProjection, "lines_of_business:")]
	proj := filepath.Join(e.td, "w51_run.yaml")
	spec := "  - {name: endowment, product: endowment, inforce: w51_endowment.csv, inforce_layout: inforce/is_endowment.yaml, assumptions: " + assumptions + ", reserve_method: pv_cash_flows}\n"
	if err := os.WriteFile(proj, []byte(head+"lines_of_business:\n"+spec), 0o644); err != nil {
		e.t.Fatal(err)
	}
	out := e.t.TempDir()
	if err := runner.Run(context.Background(), runner.Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Out: out, Detail: "W51_NEW", Workers: 1, Batch: 10}); err != nil {
		e.t.Fatalf("the run on %s: %v", assumptions, err)
	}
	f, err := os.Open(filepath.Join(out, "endowment", "W51_NEW_cashflows.csv"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		e.t.Fatal(err)
	}
	var rows []map[string]w51Cell
	for _, r := range recs[1:] {
		m := map[string]w51Cell{}
		for j, h := range recs[0] {
			var x float64
			fmt.Sscan(r[j], &x)
			m[h] = w51Cell{r[j], x}
		}
		rows = append(rows, m)
	}
	return rows
}
