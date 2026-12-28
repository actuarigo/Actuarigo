//go:build e2e

package e2e

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The product page's Index strategies row (SPEC_I3a), on Policies ›
// In-force file's Columns used by input pages (UI01_6a).

// fiaProjection is a projection of the FIA line alone, valued after the
// synthetic FIA + GLWB file's last issue.
const fiaProjection = `valuation_date: 2026-12-31
horizon_years: 50
time_step: monthly
scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}
lines_of_business:
  - {name: fia, product: fia, inforce: modelpoints_fia.csv, inforce_layout: inforce/actuarigo_fia.yaml, assumptions: liability_assumptions_fia.yaml}
`

// fiaEnv is an env on fiaProjection, its run file with no sensitivities
// (theirs are on other lines).
func fiaEnv(t *testing.T) *env {
	e := newEnvWith(t, fiaProjection)
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, err := os.ReadFile(run)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(run, []byte(strings.Replace(string(raw), "sensitivities: sensitivities.yaml\n", "", 1)), 0o644)
	return e
}

// stratRow is the Index strategies line as drawn (SPEC_C3), with the
// descriptions File columns lists with no strategy while it is open.
type stratRow struct {
	Kind, State, Line string
	Pending           []string
}

func (e *env) stratRow() stratRow {
	e.t.Helper()
	var r stratRow
	e.js(`(() => { const r = document.getElementById("src-strategies"); return {
		Kind: r.dataset.kind, State: r.dataset.state, Line: r.dataset.strategiesLine,
		Pending: [...document.querySelectorAll("#file-columns [data-pending='1']")].map((n) => n.dataset.descRow) }; })()`, &r)
	return r
}

// fileColumns opens File columns from the line's chip; closeFileColumns
// closes it.
func (e *env) fileColumns() {
	e.t.Helper()
	e.onPolicies()
	e.clickSel(`#src-strategies [data-chip="strategies"]`)
	e.wait(`!!document.querySelector("dialog#file-columns #strategies-body")`)
}

func (e *env) closeFileColumns() {
	e.t.Helper()
	e.js(`(() => { const d = document.querySelector("dialog#file-columns"); if (d) d.close(); return true; })()`, nil)
	e.wait(`!document.querySelector("dialog#file-columns")`)
}

// fineReturns takes the returns to date as 0: the card's item's Taking 0
// is fine.
func (e *env) fineReturns() {
	e.t.Helper()
	// A blank return to date is taken as 0 with nothing to confirm
	// (UI02_3a): the page just stays quiet.
	e.onPolicies()
	e.quietPage()
}

// onPolicies goes to the product page's Policies › In-force file, unless
// it is there.
func (e *env) onPolicies() {
	e.t.Helper()
	e.onInforceFile()
}

// changeFile attaches a file to the FIA line through the In-force file
// page's File row, and waits for the page drawn again with the strategies
// row.
func (e *env) changeFile(path string) {
	e.t.Helper()
	e.open("/product/fia/policies/inforce")
	e.wait(`!!document.getElementById("inforce-file") && !!document.getElementById("src-strategies")`)
	e.js(`document.getElementById("inforce-page").dataset.before = "1"`, nil)
	e.clickSel("#inforce-file")
	e.pickPath(path)
	e.wait(`/attached=/.test(location.hash) && !document.getElementById("inforce-page").dataset.before && !!document.getElementById("src-strategies")`)
}

// freshFile attaches a file to the FIA line as a line with no format yet,
// so the choice builds its format from the file's headings: choosing a
// file for a line that has a format keeps the format (owner's decision,
// 2026-12-15), so the line's format is set aside first.
func (e *env) freshFile(path string) {
	e.t.Helper()
	p := filepath.Join(e.td, "e2e_projection.yaml")
	raw, err := os.ReadFile(p)
	if err != nil {
		e.t.Fatal(err)
	}
	re := regexp.MustCompile(`(name: fia, product: fia, inforce: [^,]+), inforce_layout: [^,]+,`)
	if !re.Match(raw) {
		e.t.Fatalf("not the FIA line freshFile knows:\n%s", raw)
	}
	os.WriteFile(p, re.ReplaceAll(raw, []byte("$1,")), 0o644)
	e.open("/product/fia/policies/inforce")
	e.reload()
	e.changeFile(path)
}

// fiaFormat is the FIA line's format as the projection names it now.
func (e *env) fiaFormat() string {
	e.t.Helper()
	proj, err := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	if err != nil {
		e.t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)name: fia\b.*?inforce_layout: ([^,}\s]+)`).FindSubmatch(proj)
	if m == nil {
		e.t.Fatalf("the FIA line reads no format:\n%s", proj)
	}
	raw, err := os.ReadFile(filepath.Join(e.td, string(m[1])))
	if err != nil {
		e.t.Fatal(err)
	}
	return string(raw)
}

// pickStrategy picks a description's strategy in File columns.
func (e *env) pickStrategy(desc, choice string) {
	e.t.Helper()
	e.js(`(() => { const s = document.querySelector("#strategies-body select[data-desc="+CSS.escape(`+jsString(desc)+`)+"]"); s.value = `+jsString(choice)+`; s.dispatchEvent(new Event("change")); return true; })()`, nil)
}

// The FIA's own format reads its strategies from one column, | between
// them: the line says so, and File columns has links to switch. The
// synthetic FIA + GLWB file (a column per strategy): attached, the columns
// per strategy are found from their headers, the line reads them and is
// all green, and the run works.
func TestStrategiesRowColumns(t *testing.T) {
	e := fiaEnv(t)
	// The fixture's format: one column, | between strategies, with links
	// to switch.
	e.open("/product/fia/policies/inforce")
	e.wait(`!!document.getElementById("src-strategies")`)
	if r := e.stratRow(); !strings.HasPrefix(r.Line, "One column, | between strategies") || r.State == "confirm" {
		t.Errorf("the | form: %+v", r)
	}
	e.fileColumns()
	e.wait(`!!document.getElementById("strat-one") && document.querySelectorAll("#strat-one [data-switch]").length === 2`)
	e.closeFileColumns()
	e.freshFile(filepath.Join(e.td, "inforce", "fia_glwb_columns.csv"))
	r := e.stratRow()
	if r.Kind != "column" || r.State == "confirm" || !strings.HasPrefix(r.Line, "3 strategies · $") || !strings.Contains(r.Line, "add up to the account value ✓") {
		t.Errorf("the line: %+v", r)
	}
	if f := e.fiaFormat(); !strings.Contains(f, "value: [FIXED, SP500_CAP, SP500_PAR]") || !strings.Contains(f, "columns: [fixed_value, sp500_cap_value, sp500_par_value]") {
		t.Errorf("the format:\n%s", f)
	}
	// File columns, closed again.
	e.fileColumns()
	var shown struct {
		Detected, How string
		Amounts       []string
	}
	e.js(`({ Detected: document.getElementById("strat-detected").dataset.detected, How: document.querySelector("[data-strathow]:checked").value,
		Amounts: [...document.querySelectorAll("#strat-per-strategy select[data-role=amount]")].map((s) => s.value) })`, &shown)
	if shown.Detected != "columns" || shown.How != "columns" || !slices.Contains(shown.Amounts, "sp500_cap_value") {
		t.Errorf("expanded: %+v", shown)
	}
	e.closeFileColumns()
	e.fineReturns()
	e.onPolicies()
	e.screenshot("strategies_row_columns")
	e.open("/projection")
	e.wait(`[...document.querySelectorAll("button")].some((b) => b.textContent === "Run")`)
	e.pressRun()
	e.noErrors("strategies row, a column per strategy")
}

// A five-pair admin file with a description the code table lacks: the
// card lists it, its link opens the strategy page at it, Run refuses;
// picking a strategy in File columns clears it, which a reload keeps; next
// quarter's file, with one new description, asks only about that one.
func TestStrategiesRowPairs(t *testing.T) {
	e := fiaEnv(t)
	e.freshFile(filepath.Join(e.td, "inforce", "fia_pairs.csv"))
	r := e.stratRow()
	if r.State != "confirm" || !strings.Contains(r.Line, "1 description isn't a strategy yet · add up to the account value ✓") {
		t.Errorf("the line: %+v", r)
	}
	f := e.fiaFormat()
	for _, want := range []string{"columns: [STRAT1_DESC, STRAT2_DESC, STRAT3_DESC, STRAT4_DESC, STRAT5_DESC]", "columns: [STRAT1_AMT, STRAT2_AMT, STRAT3_AMT, STRAT4_AMT, STRAT5_AMT]", `"SP500_CAP": SP500_CAP`} {
		if !strings.Contains(f, want) {
			t.Errorf("the format lacks %s:\n%s", want, f)
		}
	}
	// The card's link opens File columns, where the description is given
	// its strategy (UI01_3b: no longer the strategy page).
	e.onPolicies()
	e.js(`document.querySelector('#src-strategies [data-chip="strategies"]').click()`, nil)
	e.wait(`!!document.querySelector("dialog#file-columns #strategies-body select[data-desc]")`)
	var sug string
	e.js(`document.querySelector("[data-suggest]").textContent`, &sug)
	if !strings.HasPrefix(sug, "Suggested: SP500_CAP (SP500, cap)") {
		t.Errorf("suggestion %q", sug)
	}
	var checks map[string]string
	e.js(`Object.fromEntries([...document.querySelectorAll("[data-strat-check]")].map((n) => [n.dataset.stratCheck, n.className + ": " + n.textContent]))`, &checks)
	if checks["add_up"] != "ok: The pairs add up to the account value on 80 of 80 policies" || !strings.HasSuffix(checks["skipped"], "empty pairs (no description, no amount) skipped") {
		t.Errorf("checks %v", checks)
	}
	e.screenshot("strategies_row_pairs")
	e.closeFileColumns()

	// Run refuses, and opens the product's page.
	e.open("/projection")
	e.wait(`[...document.querySelectorAll("button")].some((b) => b.textContent === "Run")`)
	e.js(`(async () => { await new Promise((r) => setTimeout(r, 500)); [...document.querySelectorAll("button")].find((b) => b.textContent === "Run").click(); return true; })()`, nil)
	// The run's refusal opens the description's File columns.
	e.wait(`location.hash.startsWith("#/product/fia/") && !!document.querySelector("dialog#file-columns #strategies-body select[data-desc]")`)
	var ran bool
	e.js(`!!document.getElementById("runpanel-bar")`, &ran)
	if ran {
		t.Error("the run started")
	}

	// Picked: the item gone, the code table has it, a reload keeps it.
	e.pickStrategy("S&P 500 Annual Cap", "SP500_CAP")
	e.onPolicies()
	e.wait(`document.getElementById("src-strategies").dataset.state !== "confirm"`)
	if f := e.fiaFormat(); !strings.Contains(f, `"S&P 500 Annual Cap": SP500_CAP`) {
		t.Errorf("not in the code table:\n%s", f)
	}
	if r := e.stratRow(); len(r.Pending) != 0 {
		t.Errorf("after the pick: %+v", r)
	}
	e.open("/product/fia/policies/inforce")
	e.onPolicies()
	e.wait(`!!document.getElementById("src-strategies")`)
	if r := e.stratRow(); r.State == "confirm" {
		t.Errorf("after a reload: %+v", r)
	}

	// Next quarter: only the new description is asked about.
	e.changeFile(filepath.Join(e.td, "inforce", "fia_pairs_q2.csv"))
	e.fileColumns()
	if r := e.stratRow(); !slices.Equal(r.Pending, []string{"Nasdaq 100 Two Year Par"}) {
		t.Errorf("next quarter: %+v", r)
	}
	e.noErrors("strategies row, pairs")
}

// Five pairs to four: the fifth pair's columns leave the format.
func TestStrategiesRowPairCount(t *testing.T) {
	e := fiaEnv(t)
	e.freshFile(filepath.Join(e.td, "inforce", "fia_pairs.csv"))
	e.fileColumns()
	e.wait(`!!document.getElementById("strat-npairs")`)
	e.js(`(() => { const i = document.getElementById("strat-npairs"); i.value = "4"; i.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`document.querySelectorAll("#strat-pairs select[data-role=description]").length === 4`)
	e.js(`document.getElementById("strat-npairs").dataset.before = "1"`, nil)
	e.clickSel("#strat-save-columns")
	// Read again: the panel drawn again, its four pairs from the format.
	e.wait(`!!document.getElementById("strat-npairs") && !document.getElementById("strat-npairs").dataset.before && document.querySelectorAll("#strat-pairs select[data-role=description]").length === 4`)
	f := e.fiaFormat()
	read := regexp.MustCompile(`(?m)^  [a-z_]+: .*$`).FindAllString(f, -1)
	if slices.ContainsFunc(read, func(l string) bool { return strings.Contains(l, "STRAT5") }) || !strings.Contains(f, "columns: [STRAT1_DESC, STRAT2_DESC, STRAT3_DESC, STRAT4_DESC]") {
		t.Errorf("the format:\n%s", f)
	}
	// The code table is kept.
	if !strings.Contains(f, `"SP500_CAP": SP500_CAP`) {
		t.Errorf("the code table was dropped:\n%s", f)
	}
	e.noErrors("strategies row, number of pairs")
}

// A number of pairs that is not a number stays in its box, marked, and Save
// columns is refused: it was read as one pair. A number typed clears it.
func TestStrategiesRowPairCountMistyped(t *testing.T) {
	e := fiaEnv(t)
	e.freshFile(filepath.Join(e.td, "inforce", "fia_pairs.csv"))
	e.fileColumns()
	e.wait(`!!document.getElementById("strat-npairs")`)
	const box, pairs = `document.getElementById("strat-npairs")`, `document.querySelectorAll("#strat-pairs select[data-role=description]").length`
	was := e.fiaFormat()
	var before, now int
	var held string
	var marked bool
	e.js(pairs, &before)
	e.sfType(box, "1e")
	e.js(`(`+box+`.blur(), true)`, nil)
	e.js(box+`.value`, &held)
	e.js(box+`.classList.contains("invalid")`, &marked)
	if e.js(pairs, &now); held != "1e" || !marked || now != before {
		t.Errorf("1e typed: the box holds %q, marked %v, %d pairs drawn, were %d", held, marked, now, before)
	}
	e.clickSel("#strat-save-columns")
	e.sfRest()
	var said string
	if e.js(`document.getElementById("strategies-body").textContent`, &said); !strings.Contains(said, "“1e” in Number of pairs is not a number.") || e.fiaFormat() != was {
		t.Errorf("Save columns with 1e: not said, or the format written:\n%s", e.fiaFormat())
	}
	e.sfType(box, "4")
	e.js(`(`+box+`.blur(), true)`, nil)
	e.wait(pairs + ` === 4 && !` + box + `.classList.contains("invalid")`)
	e.clickSel("#strat-save-columns")
	waitFor(t, func() bool {
		return strings.Contains(e.fiaFormat(), "columns: [STRAT1_DESC, STRAT2_DESC, STRAT3_DESC, STRAT4_DESC]")
	})
	e.noErrors("strategies row, a mistyped number of pairs")
}

// Leave these policies out: the description is written to leave_out, the
// card no longer lists it, and a run that skips bad records reports those
// rows rejected with the reason.
func TestStrategiesRowLeaveOut(t *testing.T) {
	e := fiaEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	os.WriteFile(run, append(raw, []byte("reject_rows: true\n")...), 0o644)
	e.freshFile(filepath.Join(e.td, "inforce", "fia_pairs.csv"))
	e.fileColumns()
	e.wait(`!!document.querySelector("#strategies-body select[data-desc]")`)
	e.pickStrategy("S&P 500 Annual Cap", "__leave")
	e.onPolicies()
	e.wait(`!!document.querySelector("[data-strat-check=left_out]")`)
	if f := e.fiaFormat(); !strings.Contains(f, `leave_out: [S&P 500 Annual Cap]`) {
		t.Errorf("not left out in the format:\n%s", f)
	}
	var left string
	e.js(`document.querySelector("[data-strat-check=left_out]").textContent`, &left)
	if left != "10 policies left out (Leave these policies out)" {
		t.Errorf("%q", left)
	}
	e.closeFileColumns()
	e.open("/projection")
	e.wait(`[...document.querySelectorAll("button")].some((b) => b.textContent === "Run")`)
	e.pressRun()
	var rejected []string
	filepath.WalkDir(filepath.Dir(e.td), func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == "rejected_records.csv" {
			b, _ := os.ReadFile(p)
			rejected = strings.Split(strings.TrimSpace(string(b)), "\n")
		}
		return nil
	})
	n := 0
	for _, l := range rejected {
		if strings.Contains(l, "S&P 500 Annual Cap") && strings.Contains(l, "is set to be left out") {
			n++
		}
	}
	if n != 10 {
		t.Errorf("%d rows rejected as left out:\n%s", n, strings.Join(rejected, "\n"))
	}
	e.noErrors("strategies row, leave out")
}
