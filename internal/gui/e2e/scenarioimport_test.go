//go:build e2e

package e2e

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// importProjection is a UL-only model with no scenario set: the user's
// starting point (a UL product crediting at the 5-year rate plus a
// spread, and a scenario CSV from outside Actuarigo).
const importProjection = `valuation_date: 2026-01-31
horizon_years: 5
time_step: monthly
lines_of_business:
  - {name: ul, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: liability_assumptions_ul.yaml}
`

// creditAtFiveYear makes the copy's UL credit, from the valuation date
// and at issue, the scenarios' 5-year rate plus 0.50%, read from the
// projection's scenario set.
func creditAtFiveYear(t *testing.T, td string) {
	t.Helper()
	p := filepath.Join(td, "liability_assumptions_ul.yaml")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for old, repl := range map[string]string{
		"    stub:    {rate: 0.0400}\n": "    stub:    {tenor: 5y, scalar: 1.0, spread: 0.0050}\n",
		"    issue:   {rate: 0.0400}\n": "    issue:   {tenor: 5y, scalar: 1.0, spread: 0.0050}\n",
	} {
		if !strings.Contains(s, old) {
			t.Fatalf("liability_assumptions_ul.yaml: no %q", old)
		}
		s = strings.Replace(s, old, repl, 1)
	}
	os.WriteFile(p, []byte(s), 0o644)
}

// The 5btest user's path (SCN_1): Browse on Interest rates takes the
// scenario CSV, the Describe this file sheet is filled in from its header
// and Save writes the description in the model's scenarios/ folder; the
// row names the set, the run credits the file's 5-year rate plus the
// spread; Economics › Scenario sets lists it with Edit. A file that is not
// a scenario file, or a description of the other kind, is one line under
// the row.
func TestBringYourOwnScenarios(t *testing.T) {
	e := newEnvWith(t, importProjection)
	creditAtFiveYear(t, e.td)
	root := filepath.Dir(e.td)
	out := filepath.Join(root, "out")
	os.WriteFile(filepath.Join(e.td, "e2e_run.yaml"), []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: none\nout: "+out+"\ndetail: UL_A_M35_NEW\n"), 0o644)
	data, err := os.ReadFile(filepath.Join(e.td, "scenarios", "import", "user_rates.csv"))
	if err != nil {
		t.Fatal(err)
	}
	userCSV := filepath.Join(root, "05_scenarios", "interest_scenarios.csv")
	os.MkdirAll(filepath.Dir(userCSV), 0o755)
	os.WriteFile(userCSV, data, 0o644)

	// 1. Browse, the CSV: the sheet, everything detected.
	e.open("/projection?s=scenarios")
	e.wait(`!!document.getElementById("field-scenarios.interest")`)
	var title string
	e.js(`document.querySelector("[data-browse='scenarios.interest']").title`, &title)
	if title != "Choose a scenario file (.csv) or its description (.yaml)" {
		t.Errorf("Browse's title: %q", title)
	}
	e.clickSel("[data-browse='scenarios.interest']")
	e.pickPath(userCSV)
	e.wait(`!!document.getElementById("sheet-summary") && /scenarios ·/.test(document.getElementById("sheet-summary").textContent)`)
	var sheet struct {
		Summary, Scenario, Month, Error string
		Tenors                          []string
	}
	e.js(`({ Summary: document.getElementById("sheet-summary").textContent,
		Scenario: document.querySelector("dialog select[aria-label='Scenario column']").value,
		Month: document.querySelector("dialog select[aria-label='Month column']").value,
		Error: document.getElementById("sheet-error").textContent,
		Tenors: [...document.querySelectorAll("dialog [data-tenor]")].map((i) => i.value) })`, &sheet)
	if sheet.Summary != "interest_scenarios: 3 scenarios · months 0–12 · tenors 3m, 1y, 5y, 10y, 30y" || sheet.Scenario != "scenario" || sheet.Month != "time" ||
		strings.Join(sheet.Tenors, ",") != "3m,1y,5y,10y,30y" || sheet.Error != "" {
		t.Errorf("the sheet: %+v", sheet)
	}
	e.screenshot("scn1_describe_sheet")
	e.click("dialog .dfoot", "Save")
	e.wait(`!document.querySelector("dialog") && /3 scenarios on tenors 3m, 1y, 5y, 10y, 30y/.test(document.getElementById("field-scenarios.interest").textContent)`)
	var setName string
	e.js(`document.querySelector("[id='field-scenarios.interest'] [data-file-name]").textContent`, &setName)
	if text := e.setRow("scenarios.interest"); !strings.HasPrefix(text, "Interest rates") || setName != "interest_scenarios" {
		t.Errorf("the row: %q (the set's name %q)", text, setName)
	}
	desc := filepath.Join(e.td, "scenarios", "interest_scenarios.yaml")
	raw, err := os.ReadFile(desc)
	if err != nil || !strings.HasPrefix(string(raw), "# Described in the Actuarigo GUI from interest_scenarios.csv.") || !strings.Contains(string(raw), `path: "../../05_scenarios/interest_scenarios.csv"`) {
		t.Fatalf("the description: %s %v", raw, err)
	}
	var saved bool
	e.js(saveClick, &saved)
	if raw, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml")); !regexp.MustCompile(`(?m)^  interest: "?scenarios/interest_scenarios\.yaml"?$`).Match(raw) {
		t.Fatalf("the model:\n%s", raw)
	}

	// 2. Run: month 1 credits the file's 5-year rate at the valuation date
	// (scenario 1, 0.0414) plus the spread.
	e.open("/projection")
	e.pressRun()
	var detail string
	filepath.WalkDir(out, func(p string, d os.DirEntry, err error) error {
		if err == nil && filepath.Base(p) == "UL_A_M35_NEW_cashflows.csv" && (detail == "" || strings.Contains(p, "scenario_1")) {
			detail = p
		}
		return nil
	})
	f, err := os.Open(detail)
	if err != nil {
		t.Fatalf("UL_A_M35_NEW's detail: %v", err)
	}
	rows, err := csv.NewReader(f).ReadAll()
	f.Close()
	if err != nil || len(rows) < 2 {
		t.Fatalf("UL_A_M35_NEW's detail: %v", err)
	}
	col := -1
	for i, h := range rows[0] {
		if h == "credited_rate" {
			col = i
		}
	}
	if col < 0 || rows[1][col] != "0.0464000000" {
		t.Errorf("month 1's credited rate (column %d): %v", col, rows[1])
	}

	// 3. Economics › Scenario sets: listed, with Edit reopening the sheet.
	e.open("/economics/sets")
	setRow := "tr[data-path='" + desc + "']"
	e.wait(`!!document.querySelector("` + setRow + ` [data-edit]")`)
	var text string
	e.js(`document.querySelector("`+setRow+`").textContent`, &text)
	if !strings.Contains(text, "3m, 1y, 5y, 10y, 30y") || !strings.Contains(text, "e2e_run") {
		t.Errorf("the set's row: %q", text)
	}
	var addButton bool
	e.js(`!!document.getElementById("add-set-from-file")`, &addButton)
	if !addButton {
		t.Error("no Add a set from a file")
	}
	e.clickSel(setRow + " [data-edit]")
	e.wait(`!!document.getElementById("sheet-summary") && /3 scenarios ·/.test(document.getElementById("sheet-summary").textContent)`)
	e.click("dialog .dfoot", "Cancel")
	e.wait(`!document.querySelector("dialog")`)

	// 4. A wrong file: one line under the row, the set unchanged.
	png := filepath.Join(root, "05_scenarios", "chart.png")
	os.WriteFile(png, []byte("\x89PNG\r\n"), 0o644)
	e.open("/projection?s=scenarios")
	e.wait(`!!document.getElementById("field-scenarios.interest")`)
	e.clickSel("[data-browse='scenarios.interest']")
	e.pickPath(png)
	e.wait(`!!document.querySelector("[data-set-note='scenarios.interest']")`)
	e.js(`document.querySelector("[data-set-note='scenarios.interest']").textContent`, &text)
	if text != "chart.png isn't a scenario file. Choose the scenario CSV, or its description file." {
		t.Errorf("a .png: %q", text)
	}
	e.clickSel("[data-browse='scenarios.interest']")
	e.pickPath(filepath.Join(e.td, "index_scenarios.yaml"))
	e.wait(`/describes index/.test(document.querySelector("[data-set-note='scenarios.interest']").textContent)`)
	e.js(`document.querySelector("[data-set-note='scenarios.interest']").textContent`, &text)
	if text != "index_scenarios.yaml describes index scenarios; choose it under Indices." {
		t.Errorf("an index description: %q", text)
	}
	if row := e.setRow("scenarios.interest"); !strings.Contains(row, "interest_scenarios") {
		t.Errorf("the row after wrong files: %q", row)
	}
	e.noErrors("bring your own scenarios")
}

// A projection naming the scenario CSV itself (the old mistake): the
// page says so once, in plain words, with none of the file.
func TestScenarioCSVNamedOnce(t *testing.T) {
	e := newEnvWith(t, e2eProjectionNoScenarios+"scenarios:\n  interest: interest_scenarios_3.csv\n")
	e.open("/projection?s=scenarios")
	e.wait(`!!document.getElementById("field-scenarios.interest") && /scenario data file/.test(document.getElementById("main").textContent)`)
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	if n := strings.Count(text, "is a scenario data file, not its description"); n != 1 {
		t.Errorf("the message is shown %d times: %q", n, text)
	}
	if strings.Contains(text, "scenario,time") {
		t.Error("the page prints the CSV back")
	}
	e.noErrors("scenario csv named")
}

// A preview may still be reading the CSV when Save starts. Hold both
// requests, reject the write, then let the retry reach the real server.
func TestScenarioDescriptionSave(t *testing.T) {
	e := newEnvWith(t, importProjection)
	dir := filepath.Join(e.td, "scenarios")
	e.open("/projection?s=scenarios")
	e.wait(`!!document.querySelector("[data-browse='scenarios.interest']")`)
	e.clickSel("[data-browse='scenarios.interest']")
	e.pickPath(filepath.Join(dir, "import", "user_rates.csv"))
	e.wait(`!!document.querySelector("#sheet-name")`)

	var state struct {
		Writes, Previews int
		Locked           bool
	}
	e.js(`(async () => {
		const {api} = await import("/api.js");
		const save = api.scenarioSave;
		const s = window.sheetTest = {writes: [], previews: []};
		api.scenarioSave = req => {
			if (req.dry) {
				s.previews.push(req);
				return new Promise(resolve => s.preview = resolve);
			}
			s.writes.push(req);
			if (s.writes.length === 1) return new Promise((_, reject) => s.reject = reject);
			return save(req);
		};
		s.name = document.querySelector("#sheet-name");
		s.tenor = document.querySelector("[data-tenor]");
		s.save = document.querySelector("dialog .dfoot .primary");
		s.edit = (el, value) => {
			el.value = value;
			el.dispatchEvent(new Event("input"));
		};
		s.edit(s.name, "first");
		s.name.dispatchEvent(new Event("change"));
		s.save.click();
		s.save.click();
		s.name.focus();
		return {Writes: s.writes.length, Previews: s.previews.length,
			Locked: s.save.disabled && s.name.disabled && s.tenor.disabled &&
				!document.querySelector("dialog :is(input, select, button):enabled")};
	})()`, &state)
	if state.Writes != 1 || state.Previews != 1 || !state.Locked {
		t.Fatalf("while saving: %+v", state)
	}
	e.key("x")
	e.js(`sheetTest.save.dispatchEvent(new MouseEvent("click"))`, nil)
	e.js(`document.querySelector("dialog").dispatchEvent(new Event("cancel", {cancelable: true}))`, nil)
	e.js(`sheetTest.reject(new Error("Write failed"))`, nil)
	e.wait(`document.querySelector("#sheet-error").textContent === "Write failed"`)
	e.js(`sheetTest.preview({error: "Old preview"})`, nil)
	var ready bool
	e.js(`!sheetTest.save.disabled && !sheetTest.name.disabled && !sheetTest.tenor.disabled &&
		sheetTest.name.value === "first" && document.querySelector("#sheet-error").textContent === "Write failed"`, &ready)
	if !ready {
		t.Fatal("failed save did not preserve the draft and error for retry")
	}
	var writes string
	e.js(`(() => {
		const s = sheetTest;
		s.edit(s.name, "accepted");
		s.edit(s.tenor, "6m");
		s.save.click();
		return s.writes.map(r => r.name + "/" + r.columns[0].tenor).join(",");
	})()`, &writes)
	if writes != "first/3m,accepted/6m" {
		t.Fatalf("submitted values: %s", writes)
	}
	e.wait(`!document.querySelector("dialog") && document.getElementById("field-scenarios.interest").textContent.includes("accepted")`)
	raw, err := os.ReadFile(filepath.Join(dir, "accepted.yaml"))
	if err != nil || !strings.Contains(string(raw), `tenor: "6m"`) {
		t.Fatalf("retry description: %s, %v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "first.yaml")); !os.IsNotExist(err) {
		t.Fatalf("unexpected description for rejected save: %v", err)
	}
	e.noErrors("scenario description retry")
}
