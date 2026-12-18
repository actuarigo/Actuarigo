//go:build e2e

package e2e

// A named item's rate by policy year read from a CSV table (PR #554's
// review): on a sensitivity whose expense is the base's, the Rate opens
// the base's table read only; Change it in this sensitivity copies it into
// the sensitivity's folder, the item names the copy ({from_table}), the
// copy takes typed cells and Save stores them; the base's file and its
// CSV never change, and the run reads the edit. Before the fix the copy
// was made but written as a key of its own, never into the item: the
// table stayed read only, Save said saved, the file held no change and
// the run kept the base's rate.

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

func TestSensItemFileTableCopied(t *testing.T) {
	e := newItemSrcEnv(t)
	const baseFile = "liability_assumptions_endowment.yaml"
	const sensFile = "sens/is_endowment.yaml"
	const csvFile = "is_rate_by_year.csv"
	const list = "expenses.items"
	const key = "expenses.items[3].rate_by_policy_year"
	// The base's maintenance expense per policy: its rate by policy year
	// from the CSV (21, 32, 30 in years 1 to 3).
	e.seed(baseFile, "      rate: 60.00\n      inflation: 0.02\n", "      rate_by_policy_year: {from_table: "+csvFile+"}\n")
	if err := os.WriteFile(filepath.Join(e.td, csvFile), []byte("policy_year,rate\n1,21\n2,32\n3,30\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base0, csv0, sens0 := e.stateOf(baseFile), e.stateOf(csvFile), e.stateOf(sensFile)
	page := `.ktablepage[data-table-page-of="` + key + `"]`
	open := func() {
		e.open(sensRoute(itemSrcSens, "endowment", "expenses/3"))
		e.reload()
		link := costRow(list, "rate_by_policy_year") + " a[data-table-open]"
		e.wait(`!!document.querySelector(` + jsString(link) + `)`)
		e.clickSel(link)
		e.wait(`!!document.querySelector(` + jsString(gridCell(key, 2)) + `)`)
	}
	editable := func() bool {
		var ok bool
		e.js(`(() => { const p = document.querySelector(`+jsString(page)+`); return !("readOnly" in p.dataset) && !p.querySelector("[data-group=Values]").inert; })()`, &ok)
		return ok
	}

	// The base's table, read only, until Change it in this sensitivity.
	open()
	if got := strings.Join(e.gridCells(), ","); got != "21,32,30" {
		t.Fatalf("the base's table reads %s", got)
	}
	if editable() || !e.has(page+" [data-sens-copy]") {
		t.Fatal("the base's CSV table opens editable, or with no Change it in this sensitivity")
	}
	e.clickSel(page + " [data-sens-copy]")
	e.wait(`!!document.querySelector(` + jsString(gridCell(key, 2)) + `) && !document.querySelector(` + jsString(page+" [data-sens-copy]") + `)`)
	if !editable() {
		t.Fatal("after Change it in this sensitivity, the copy is still read only")
	}
	e.retype(gridCell(key, 0), "50")
	if got := strings.Join(e.gridCells(), ","); got != "50,32,30" {
		t.Errorf("after typing 50 in year 1, the table reads %s", got)
	}
	if msg := e.isSave(); msg != "" {
		t.Fatalf("Save and check: %s", msg)
	}

	// The sensitivity's file names the copy, in its own folder; the copy
	// holds the edit; the base's file and CSV keep their bytes.
	text := e.readFile(sensFile)
	m := regexp.MustCompile(`(?m)name: Maintenance per policy\n(?:\s+\S.*\n)*?\s+rate_by_policy_year: \{from_table: ([^}\s]+)\}`).FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("the sensitivity's file names no copy for the expense:\n%s", text)
	}
	copyRel := filepath.Join("sens", m[1])
	if strings.Contains(m[1], "..") || filepath.Clean(copyRel) == csvFile {
		t.Errorf("the sensitivity's expense names %s, not a copy in its folder", m[1])
	}
	if c := e.readFile(copyRel); !strings.Contains(c, "1,50") || !strings.Contains(c, "2,32") || !strings.Contains(c, "3,30") {
		t.Errorf("the copy %s does not hold the edit:\n%s", copyRel, c)
	}
	if e.stateOf(baseFile) != base0 || e.stateOf(csvFile) != csv0 {
		t.Error("the sensitivity wrote its base's file or the base's CSV")
	}
	if e.stateOf(sensFile) == sens0 {
		t.Error("the sensitivity's file did not change")
	}
	// Reopened: the copy, editable, 50, 32, 30.
	open()
	if got := strings.Join(e.gridCells(), ","); got != "50,32,30" || !editable() {
		t.Errorf("reopened, the table reads %s (editable %v)", got, editable())
	}

	// The run: a policy in its first policy year, its maintenance expense
	// per policy at 50 a year on the sensitivity, 21 on the base.
	sensRun, baseRun := e.w51Run(sensFile), e.w51Run(baseFile)
	col := "expense_maintenance_per_policy"
	for _, c := range []struct {
		run  []map[string]w51Cell
		rate float64
		who  string
	}{{baseRun, 21, "base"}, {sensRun, 50, "sensitivity"}} {
		row := c.run[0]
		want := row["inforce_bom"].f * c.rate / 12
		if row["policy_year"].s != "1" || abs(row[col].f-want) > 1e-6 {
			t.Errorf("the %s's run: policy year %s, %s %v, want %v", c.who, row["policy_year"].s, col, row[col].f, want)
		}
		t.Logf("%s: month 1, policy year 1, %s %.4f (%.4f policies × %.0f / 12)", c.who, col, row[col].f, row["inforce_bom"].f, c.rate)
	}
	e.noErrors("item CSV table copied")
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// A secondary guarantee's premium load by policy year read from a CSV,
// on the sensitivity over the base: Change it in this sensitivity copies
// it, the guarantee names the copy and the copy takes the edit; the run
// reads the edit: the line run on the sensitivity's file is, policy by
// policy, the line run on the same file with the copy's numbers written
// in (and not the base's run).
func TestSensGuaranteeFileTableRun(t *testing.T) {
	e := newByYearEnv(t)
	var c byYearCase
	for _, x := range byYearCases {
		if x.name == "UL guarantee premium load" {
			c = x
		}
	}
	e.seed(c.p.file, c.seed[0], c.seed[1])
	const csvFile = "sg_load.csv"
	e.fileForm(c, csvFile)
	const sensFile = "sens/is_ulsg.yaml"
	keep := map[string]fileState{c.p.file: e.stateOf(c.p.file), csvFile: e.stateOf(csvFile)}
	form := byYearForm{csv: csvFile, sens: sensFile}
	// The grid's trip through the page: Change it in this sensitivity, the
	// copy's first, middle and last year typed over, saved, reopened, put
	// back. Then the copy's year 1 is changed in the file, for the run.
	if out := e.byYearTrip(c, byYearPage{"sensitivity, from its base", true, false}, form, keep); out.fail != "" {
		t.Fatal(out.fail)
	}
	text := e.readFile(sensFile)
	m := regexp.MustCompile(c.row + `: \{from_table: ([^}\s]+)\}`).FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("the sensitivity's guarantee names no copy:\n%s", text)
	}
	copyRel := filepath.Join("sens", m[1])
	// The copy edited: year 1's load 0.25 (the base's 0.1).
	cp := e.readFile(copyRel)
	cp2 := regexp.MustCompile(`(?m)^1,[^,\n]+$`).ReplaceAllString(cp, "1,0.25")
	if cp2 == cp {
		t.Fatalf("the copy has no year 1:\n%s", cp)
	}
	if err := os.WriteFile(filepath.Join(e.td, copyRel), []byte(cp2), 0o644); err != nil {
		t.Fatal(err)
	}
	// The same numbers written in.
	var vals []string
	for _, l := range strings.Split(strings.TrimSpace(cp2), "\n") {
		if cells := strings.SplitN(l, ",", 2); len(cells) == 2 && !strings.HasPrefix(l, "#") && cells[0] != "policy_year" {
			vals = append(vals, cells[1])
		}
	}
	inline := strings.Replace(text, "{from_table: "+m[1]+"}", "["+strings.Join(vals, ", ")+"]", 1)
	if err := os.WriteFile(filepath.Join(e.td, "sens", "inline_ulsg.yaml"), []byte(inline), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(assumptions string) string {
		var spec string
		for _, l := range strings.Split(walkProjection, "\n") {
			if strings.Contains(l, "{name: ulsg,") {
				spec = strings.Replace(l, "assumptions: liability_assumptions_ulsg.yaml", "assumptions: "+assumptions, 1)
			}
		}
		head := walkProjection[:strings.Index(walkProjection, "lines_of_business:")]
		proj := filepath.Join(e.td, "sg_run.yaml")
		if err := os.WriteFile(proj, []byte(head+"lines_of_business:\n"+spec+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		out := t.TempDir()
		if err := runner.Run(context.Background(), runner.Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Out: out, Detail: "SG_PLAN_EXH", Workers: 1, Batch: 10}); err != nil {
			t.Fatalf("the run on %s: %v", assumptions, err)
		}
		return e.readAbs(filepath.Join(out, "ulsg", "SG_PLAN_EXH_cashflows.csv"))
	}
	viaCopy, written, base := run(sensFile), run("sens/inline_ulsg.yaml"), run(c.p.file)
	if viaCopy != written {
		t.Error("the run on the sensitivity's copy differs from the run with the same numbers written in")
	}
	if viaCopy == base {
		t.Error("the run on the sensitivity's copy is the base's: the edit is not read")
	}
	e.noErrors("guarantee CSV run")
}

// readAbs is a file's text by its full path.
func (e *env) readAbs(p string) string {
	e.t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}
