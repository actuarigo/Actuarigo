//go:build e2e

package e2e

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// toastText waits for the toast and gives its text.
func (e *env) toastText() string {
	e.t.Helper()
	e.wait(`!!document.querySelector(".toast")`)
	var text string
	e.js(`[...document.querySelectorAll(".toast")].map((x) => x.textContent).join(" | ")`, &text)
	return text
}

// nameIn types a name in the open dialog's Name box and clicks its action.
func (e *env) nameIn(name string) {
	e.t.Helper()
	e.typeIn(`dialog input[aria-label="Name"]`, name)
	e.js(`document.querySelector("dialog .dfoot .primary").click(), true`, nil)
}

// New scenario generator with the name of a config in the scenarios folder
// (in another case) is refused in the dialog, and the file is as it was.
func TestNewGeneratorNameTaken(t *testing.T) {
	e := newEnv(t)
	dir := e.genConfigs()
	path := filepath.Join(dir, "airg.yaml")
	before, _ := os.ReadFile(path)
	e.open("/economics/generators")
	e.wait(`[...document.querySelectorAll("#main button")].some((b) => b.textContent === "New generator…")`)
	e.click("#main", "New generator…")
	e.wait(`!!document.querySelector('dialog input[aria-label="Name"]')`)
	e.nameIn("AIRG")
	if got := e.toastText(); !strings.Contains(got, `"AIRG" is already used`) {
		t.Errorf("the toast: %q", got)
	}
	var open bool
	e.js(`!!document.querySelector("dialog")`, &open)
	if !open {
		t.Error("the dialog closed")
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("airg.yaml changed:\n%s", after)
	}
	e.noErrors("new generator name taken")
}

// A portfolio named Total and a strategy named None are refused in the
// dialog, saying they are reserved; nothing is created.
func TestReservedNamesRefused(t *testing.T) {
	e := starterModel(t)
	e.open("/assets/portfolios")
	e.wait(`!!document.getElementById("new-portfolio")`)
	e.clickSel("#new-portfolio")
	e.wait(`!!document.getElementById("portfolio-name")`)
	e.nameIn("Total")
	if got := e.toastText(); !strings.Contains(got, `"Total" is reserved`) {
		t.Errorf("the portfolio toast: %q", got)
	}
	e.js(`document.querySelector("dialog .dfoot button").click(), true`, nil)
	e.open("/assets/strategies")
	e.wait(`!!document.getElementById("new-strategy")`)
	e.clickSel("#new-strategy")
	e.wait(`!!document.getElementById("strategy-name")`)
	e.nameIn("None")
	if got := e.toastText(); !strings.Contains(got, `"None" is reserved`) {
		t.Errorf("the strategy toast: %q", got)
	}
	for _, p := range []string{filepath.Join(e.td, "assets", "Total_assumptions.yaml"), filepath.Join(e.td, "strategies", "None.yaml")} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s was written", p)
		}
	}
	e.noErrors("reserved names")
}

// Duplicate product over an existing file no line uses is refused by the
// server: the file is as it was and no line is added.
func TestDuplicateProductOverFile(t *testing.T) {
	e := newEnv(t)
	unused := filepath.Join(e.td, "liability_assumptions_term_2.yaml")
	os.WriteFile(unused, []byte("basis_name: kept\n"), 0o644)
	proj := filepath.Join(e.td, "e2e_projection.yaml")
	before, _ := os.ReadFile(proj)
	e.open("/liabilities/products")
	e.wait(`!!document.querySelector("[data-line='term'] .acts")`)
	e.js(`[...document.querySelectorAll("[data-line='term'] .acts button")].find(b => b.textContent === "Duplicate").click()`, nil)
	e.wait(`!!document.querySelector('dialog input[aria-label="Name"]')`)
	e.js(`document.querySelector("dialog .dfoot .primary").click(), true`, nil)
	e.wait(`/Not duplicated/.test(document.body.textContent) && /liability_assumptions_term_2.yaml already exists/.test(document.body.textContent)`)
	if got, _ := os.ReadFile(unused); string(got) != "basis_name: kept\n" {
		t.Errorf("the unused file changed: %q", got)
	}
	if after, _ := os.ReadFile(proj); string(after) != string(before) {
		t.Errorf("the projection changed:\n%s", after)
	}
	var cards int
	e.js(`document.querySelectorAll("[data-line='term_2']").length`, &cards)
	if cards != 0 {
		t.Error("a term_2 card was drawn")
	}
	e.noErrors("duplicate product over a file")
}

// A sensitivity whose override, outside sens/, names a mortality table by
// a relative path is duplicated: the copy in sens/ names the same table,
// and a run reads it, the copy's numbers the source's.
func TestDuplicateSensitivityTable(t *testing.T) {
	e := newEnv(t)
	os.WriteFile(filepath.Join(e.td, "term_tbl.yaml"), []byte("format_version: 2\nextends: liability_assumptions_term.yaml\nbasis_name: term tbl\nmortality:\n  table: ../tables/USA_Mortality/1980_cso_ultimate_alb.csv\n"), 0o644)
	os.WriteFile(filepath.Join(e.td, "sens_tbl.yaml"), []byte("format_version: 2\n\nsensitivities:\n  - name: tbl\n    lines:\n      term: term_tbl.yaml\n"), 0o644)
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	os.WriteFile(run, []byte(strings.Replace(string(raw), "sensitivities: sensitivities.yaml\n", "sensitivities: sens_tbl.yaml\nlines: [term]\n", 1)), 0o644)
	e.open("/sensitivities/all")
	// The row's ⋯ › Duplicate… (SN3b).
	e.wait(`!!document.querySelector("[data-row-more=tbl]")`)
	e.clickSel("[data-row-more=tbl]")
	e.wait(`[...document.querySelectorAll(".kmenu button")].some((b) => b.textContent === "Duplicate…")`)
	e.js(`[...document.querySelectorAll(".kmenu button")].find((b) => b.textContent === "Duplicate…").click(), true`, nil)
	e.wait(`!!document.querySelector('dialog input[aria-label="Name"]')`)
	e.nameIn("tbl_2")
	copy := filepath.Join(e.td, "sens", "term_tbl_2.yaml")
	e.wait(`/Added tbl_2/.test(document.body.textContent)`)
	text, err := os.ReadFile(copy)
	if err != nil || !strings.Contains(string(text), "../../tables/USA_Mortality/1980_cso_ultimate_alb.csv") {
		t.Fatalf("the copy (%v):\n%s", err, text)
	}
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out = filepath.Join(t.TempDir(), "out")
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(filepath.Join(o.Out, "sensitivity_summary.csv"))
	rows, err := csv.NewReader(f).ReadAll()
	f.Close()
	if err != nil || len(rows) < 2 {
		t.Fatalf("sensitivity_summary.csv: %v %v", err, rows)
	}
	by := map[string]string{}
	for _, r := range rows[1:] {
		if r[0] == "tbl" || r[0] == "tbl_2" || r[0] == "base" {
			// Each copy has its own basis name; every number is the same.
			var nums []string
			for _, x := range r[3:] {
				if !strings.HasPrefix(x, "term tbl") {
					nums = append(nums, x)
				}
			}
			by[r[0]+"/"+strings.Join(r[1:3], "/")] = strings.Join(nums, ",")
		}
	}
	n := 0
	for k, v := range by {
		if !strings.HasPrefix(k, "tbl/") {
			continue
		}
		n++
		if w := by["tbl_2/"+strings.TrimPrefix(k, "tbl/")]; w != v {
			t.Errorf("%s: tbl %s, tbl_2 %s", k, v, w)
		}
	}
	if n == 0 {
		t.Errorf("no tbl rows: %v", rows)
	}
	e.noErrors("duplicate sensitivity table")
}
