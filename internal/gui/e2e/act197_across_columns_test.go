//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// acrossShape is a table page's shape and grid as drawn.
type acrossShape struct {
	Rows, Cols, RowIndex, ColIndex, Cells, Line string
}

func (e *env) acrossShape() acrossShape {
	e.t.Helper()
	var s acrossShape
	e.js(`(() => { const p = "[data-table-page-of] ", all = (q) => [...document.querySelectorAll(p + q)].map((x) => x.value).join();
		return { Rows: document.querySelector("select[data-shape-rows]").value, Cols: document.querySelector("select[data-shape-cols]").value,
			RowIndex: all("input[data-index-cell]"), ColIndex: all("input[data-col-index]"), Cells: all("input[data-row][data-col]"),
			Line: (document.querySelector("[data-readback-line]") || {}).textContent || "" }; })()`, &s)
	return s
}

// ACT-197 (K39): Share of policies paying as a new table with ages across
// the columns reopens that way, twice, with its ages and rates; the same
// table by plan too. The run reads it as the same table down the rows
// (the control), and moved back down the rows it reopens so.
func TestTableAcrossColumnsReopens(t *testing.T) {
	e := newEnv(t)
	const field = "universal_life.premium_persistency_by_policy_year"
	doc := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	const rules = "  premium_persistency_by_policy_year:\n    - {plan: ULP, value: [1.0, 0.90, 0.85, 0.80]}\n    - {value: [1.0]}\n"
	replaceIn(t, doc, rules, "")
	e.open("/product/ul/premiums/table:" + field + "?new=1")
	e.wait(`!!document.querySelector("[data-table-page-of] [data-shape-rows]")`)
	e.typeIn("select[data-shape-rows]", "attained_age")
	e.typeIn("select[data-shape-cols]", "attained_age")
	e.clickSel("[data-col-add]")
	e.typeIn("[data-table-page-of] input[data-col-index='0']", "40")
	e.typeIn("[data-table-page-of] input[data-col-index='1']", "45")
	e.typeIn("[data-table-page-of] input[data-row='0'][data-col='0']", "0.90")
	e.typeIn("[data-table-page-of] input[data-row='0'][data-col='1']", "0.87")
	want := e.acrossShape()
	if want.Rows != "" || want.Cols != "attained_age" || want.ColIndex != "40,45" || want.Cells != "0.90,0.87" || !strings.HasPrefix(want.Line, "Rows: none · Columns: attained age 40–45") {
		t.Fatalf("laid out: %+v", want)
	}
	e.save()

	csv := filepath.Join(e.td, "tables", "liability_assumptions_ul_premium_persistency.csv")
	saved := readText(t, csv)
	if !strings.HasSuffix(saved, "attained_age,rate\n40,0.90\n45,0.87\n") || !strings.Contains(saved, "# index across columns: yes\n") {
		t.Errorf("the file:\n%s", saved)
	}
	reopen := func() acrossShape {
		e.open("/product/ul/premiums")
		e.reload()
		e.open("/product/ul/premiums/table:" + field)
		e.wait(`!!document.querySelector("[data-table-page-of] [data-shape-rows]")`)
		return e.acrossShape()
	}
	for i := range 2 {
		if got := reopen(); got != want {
			t.Errorf("reopened (%d): %+v, want %+v", i+1, got, want)
		}
	}

	// The control: the file without the line is the same table to a run.
	run := func(name, text string) map[string][]byte {
		writeTo(t, csv, text)
		out := filepath.Join(t.TempDir(), name)
		e.runLine(filepath.Join(e.td, "e2e_projection.yaml"), "ul", out)
		return unsigned(t, filepath.Join(out, "ul"))
	}
	across := run("across", saved)
	if d := differing(across, run("down", strings.Replace(saved, "# index across columns: yes\n", "", 1))); len(d) > 0 {
		t.Errorf("across the columns, these results differ: %v", d)
	}
	if len(differing(across, run("other", strings.Replace(saved, "45,0.87", "45,0.37", 1)))) == 0 {
		t.Error("the run does not depend on the table's rates")
	}
	writeTo(t, csv, saved)

	// An edit keeps the layout and touches its own record alone.
	reopen()
	e.typeIn("[data-table-page-of] input[data-row='0'][data-col='1']", "0.86")
	e.save()
	if got := readText(t, csv); got != strings.Replace(saved, "45,0.87", "45,0.86", 1) {
		t.Errorf("one rate edited, the file is:\n%s", got)
	}
	want.Cells = "0.90,0.86"
	if got := reopen(); got != want {
		t.Errorf("edited and reopened: %+v, want %+v", got, want)
	}

	// Down the rows again: every age and rate kept (ACT-346).
	e.typeIn("select[data-shape-rows]", "attained_age")
	e.save()
	if got := readText(t, csv); strings.Contains(got, "across") || !strings.HasSuffix(got, "attained_age,rate\n40,0.90\n45,0.86\n") {
		t.Errorf("down the rows, the file:\n%s", got)
	}
	if got := reopen(); got.Rows != "attained_age" || got.Cols != "" || got.RowIndex != "40,45" || got.Cells != "0.90,0.86" {
		t.Errorf("down the rows, reopened as %+v", got)
	}

	// By plan too: a file with a key column.
	writeTo(t, csv, "# actuarigo table: 1\n# name: x\n# source: y\n# index across columns: yes\nplan_code,attained_age,rate\nULP,40,0.9\nULP,45,0.8\nUL2,40,0.7\nUL2,45,0.6\n")
	if got := reopen(); got.Rows != "" || got.Cols != "attained_age" || got.ColIndex != "40,45" || got.Cells != "0.9,0.8" {
		t.Errorf("by plan, reopened as %+v", got)
	}
	e.noErrors("ages across the columns")
}

// ACT-346: an index turned from the rows to the columns, or back, keeps
// every value with its index: in one pick, through None, by plan too, and
// with an index on each axis (the two change places). Saved and reopened,
// the run reads what it read before.
func TestTableTurnKeepsValues(t *testing.T) {
	e := newEnv(t)
	const field = "universal_life.premium_persistency_by_policy_year"
	const rows, cols = "select[data-shape-rows]", "select[data-shape-cols]"
	csv := filepath.Join(e.td, "turn.csv")
	const rules = "  premium_persistency_by_policy_year:\n    - {plan: ULP, value: [1.0, 0.90, 0.85, 0.80]}\n    - {value: [1.0]}\n"
	replaceIn(t, filepath.Join(e.td, "liability_assumptions_ul.yaml"), rules, "  premium_persistency_by_policy_year: {from_table: turn.csv}\n")
	reopen := func() acrossShape {
		e.open("/product/ul/premiums")
		e.reload()
		e.open("/product/ul/premiums/table:" + field)
		e.wait(`!!document.querySelector("[data-table-page-of] [data-shape-rows]")`)
		return e.acrossShape()
	}
	run := func() map[string][]byte {
		out := filepath.Join(t.TempDir(), "out")
		e.runLine(filepath.Join(e.td, "e2e_projection.yaml"), "ul", out)
		return unsigned(t, filepath.Join(out, "ul"))
	}
	const one = "policy_year,rate\n1,1\n2,0.93\n3,0.87\n4,0.81\n5,0.76\n"
	const byPlan = "plan_code,policy_year,rate\nULP,1,0.99\nULP,2,0.93\nULP,3,0.87\nUL1,1,0.98\nUL1,2,0.91\nUL1,3,0.85\n"
	const two = "issue_age,policy_year,rate\n30,1,0.99\n30,2,0.93\n30,3,0.87\n50,1,0.98\n50,2,0.91\n50,3,0.85\n"
	for _, c := range []struct {
		name, csv string
		picks     [][2]string
		want      acrossShape // its line left out
	}{
		{"to the columns", one, [][2]string{{cols, "policy_year"}}, acrossShape{Cols: "policy_year", ColIndex: "1,2,3,4,5", Cells: "1,0.93,0.87,0.81,0.76"}},
		{"there and back", one, [][2]string{{cols, "policy_year"}, {rows, "policy_year"}}, acrossShape{Rows: "policy_year", RowIndex: "1,2,3,4,5", Cells: "1,0.93,0.87,0.81,0.76"}},
		{"through none", one, [][2]string{{rows, ""}, {cols, "policy_year"}}, acrossShape{Cols: "policy_year", ColIndex: "1,2,3,4,5", Cells: "1,0.93,0.87,0.81,0.76"}},
		{"through none and back", one, [][2]string{{cols, "policy_year"}, {cols, ""}, {rows, "policy_year"}}, acrossShape{Rows: "policy_year", RowIndex: "1,2,3,4,5", Cells: "1,0.93,0.87,0.81,0.76"}},
		{"by plan", byPlan, [][2]string{{cols, "policy_year"}}, acrossShape{Cols: "policy_year", ColIndex: "1,2,3", Cells: "0.99,0.93,0.87"}},
		{"two indexes", two, [][2]string{{rows, "policy_year"}}, acrossShape{Rows: "policy_year", Cols: "issue_age", RowIndex: "1,2,3", ColIndex: "30,50", Cells: "0.99,0.98,0.93,0.91,0.87,0.85"}},
	} {
		writeTo(t, csv, c.csv)
		before := run()
		reopen()
		for _, p := range c.picks {
			e.typeIn(p[0], p[1])
		}
		check := func(when string) {
			t.Helper()
			got := e.acrossShape()
			got.Line = ""
			if got != c.want {
				t.Errorf("%s, %s: %+v, want %+v", c.name, when, got, c.want)
			}
		}
		check("turned")
		if c.name != "there and back" && c.name != "through none and back" {
			e.save()
			reopen()
			check("reopened")
		} else {
			e.save()
		}
		if d := differing(before, run()); len(d) > 0 {
			t.Errorf("%s: the run moved: %v\n%s", c.name, d, readText(t, csv))
		}
	}
	e.noErrors("a table turned")
}
