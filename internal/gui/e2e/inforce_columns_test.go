//go:build e2e

package e2e

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// UI01_6c: every In-force list on a number input is every column of the
// line's in-force file, in file order, by its header; a column with no
// numbers greyed; a column picked declared as an attribute with no dialog
// (alongside a standard field reading it), its warnings under the row.

// fdaQualified writes an FDA line's in-force file (the rates fixture with
// a Y/N column qualified, then extra columns, each a header and its four
// cells) and its format, declaring only qualified, with the format's
// changes (old, new pairs); lines are the projection's lines on it.
func fdaQualified(t *testing.T, extra [][]string, change []string, lines ...string) *env {
	t.Helper()
	proj := e2eProjection
	for _, l := range lines {
		proj += "  - {name: " + l + ", product: fda, inforce: modelpoints_fda_q.csv, inforce_layout: inforce/fda_q.yaml, assumptions: liability_assumptions_fda.yaml}\n"
	}
	e := newEnvWith(t, proj)
	raw, _ := os.ReadFile(filepath.Join(e.td, "modelpoints_fda_rates.csv"))
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
	for i := range rows {
		cell := []string{"qualified", "Y", "N", "Y", "N"}[i]
		rows[i] += "," + cell
		for _, x := range extra {
			rows[i] += "," + x[i]
		}
	}
	os.WriteFile(filepath.Join(e.td, "modelpoints_fda_q.csv"), []byte(strings.Join(rows, "\n")+"\n"), 0o644)
	layout, _ := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_fda_rates.yaml"))
	s := strings.Replace(string(layout), "  guaranteed_min_rate: {column: guaranteed_min_rate}", "  qualified: {column: qualified}", 1)
	for i := 0; i+1 < len(change); i += 2 {
		if !strings.Contains(s, change[i]) {
			t.Fatalf("test setup: no %q in the format", change[i])
		}
		s = strings.Replace(s, change[i], change[i+1], 1)
	}
	os.WriteFile(filepath.Join(e.td, "inforce", "fda_q.yaml"), []byte(s), 0o644)
	return e
}

// menuColumn is one entry of an open source menu's In-force section.
type menuColumn struct {
	Label    string `json:"label"`
	Disabled bool   `json:"disabled"`
	Small    string `json:"small"`
}

// menuColumns are the open source menu's In-force entries, in order (the
// entries under the "In-force column" heading).
func (e *env) menuColumns() []menuColumn {
	e.t.Helper()
	var out []menuColumn
	e.js(`(() => { const out = [];
	  for (const k of document.querySelectorAll(".kmenu.kflyout[data-menu=columns] .kmitems > button")) {
	    out.push({ label: k.querySelector(".kml").textContent, disabled: k.disabled, small: k.querySelector("small")?.textContent || "" });
	  }
	  return out; })()`, &out)
	return out
}

// openMenu opens the source menu of the source field matched by sel.
func (e *env) openMenu(sel string) {
	e.t.Helper()
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
	e.wait(`!!document.querySelector(` + jsString(sel+" .num .src") + `)`)
	e.clickSel(sel + " .num .src")
	e.wait(`!!document.querySelector(".kmenu")`)
}

const (
	floorSel = `[data-crediting="account_value.crediting"] [data-part="floor"]`
	stubSel  = `[data-crediting="account_value.crediting"] [data-part="stub"]`
	scalSel  = `[id="field-mortality.scalar"]`
)

// The guaranteed minimum's In-force list is the current credited rate's:
// every column of the file in file order; the columns of text (sex,
// plan_code, issue_date, qualified) greyed with their type (text, date), the column blank
// in every record greyed with that.
func TestInforceListEveryColumn(t *testing.T) {
	e := fdaQualified(t, nil, nil, "fda_q")
	e.open("/product/fda_q/crediting")
	e.wait(`!!document.querySelector('` + floorSel + `')`)
	e.js(`(document.querySelector('`+floorSel+`').scrollIntoView({block: "start"}), true)`, nil)
	e.openMenu(floorSel)
	floor := e.menuColumns()
	e.screenshot("ui01_6c_floor_menu")
	e.openMenu(stubSel)
	stub := e.menuColumns()
	label := func(cs []menuColumn) []string {
		var out []string
		for _, c := range cs {
			out = append(out, c.Label)
		}
		return out
	}
	header := strings.Split("id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,current_credited_rate,guaranteed_min_rate,cohort,qualified", ",")
	if !slices.Equal(label(floor), header) || !slices.Equal(label(stub), header) {
		t.Fatalf("floor's list %v\nstub's list %v\nwant %v", label(floor), label(stub), header)
	}
	for i, c := range floor {
		if c != stub[i] {
			t.Errorf("%s: floor %+v, stub %+v", c.Label, c, stub[i])
		}
	}
	for _, c := range floor {
		switch c.Label {
		case "sex", "plan_code", "issue_date", "qualified", "id", "premium_mode", "cohort":
			want := "text"
			if c.Label == "issue_date" {
				want = "date"
			}
			if !c.Disabled || c.Small != want {
				t.Errorf("%s: %+v, want greyed %s", c.Label, c, want)
			}
		case "minimum_cash_value":
			if !c.Disabled || c.Small != "blank in every record" {
				t.Errorf("%s: %+v, want greyed blank in every record", c.Label, c)
			}
		default:
			if c.Disabled {
				t.Errorf("%s greyed: %+v", c.Label, c)
			}
		}
	}
	// The flyout's search box is always there, the column count its
	// placeholder (TB2a, D2).
	var ph string
	e.js(`document.querySelector(".kmenu.kflyout .kmsearch")?.placeholder || ""`, &ph)
	if ph != "Find a column (15)" {
		t.Errorf("the flyout's search box %q", ph)
	}
	e.noErrors("the in-force lists")
}

// readRecords reads a line's in-force file through its format: each
// record's account value and attributes.
func readRecords(t *testing.T, layoutPath, inforce string) []projection.ModelPoint {
	t.Helper()
	l, err := projection.LoadInforceLayout(layoutPath)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(inforce)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rd, err := projection.NewInforceReader(bufio.NewReader(f), l)
	if err != nil {
		t.Fatal(err)
	}
	var out []projection.ModelPoint
	for {
		mp, err := rd.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, mp)
	}
}

// Picking a column nothing reads for the guaranteed minimum declares it
// (kind: number) with no dialog and reads it: saved floor: {from_inforce},
// the basis loads and each record gives its cell.
func TestInforcePickDeclares(t *testing.T) {
	e := fdaQualified(t, nil, nil, "fda_q")
	e.open("/product/fda_q/crediting")
	e.openMenu(floorSel)
	e.clickSel(".kmenu button[data-value='inforce:guaranteed_min_rate']")
	e.wait(`document.querySelector('` + floorSel + ` .num.linked .txt')?.textContent === "guaranteed_min_rate"`)
	if e.has("dialog") {
		t.Error("a dialog on the pick")
	}
	format, _ := os.ReadFile(filepath.Join(e.td, "inforce", "fda_q.yaml"))
	if !regexp.MustCompile(`(?m)^  guaranteed_min_rate:\s*\{column: guaranteed_min_rate, kind: number\}`).Match(format) {
		t.Errorf("the format:\n%s", format)
	}
	got := e.saveCrediting("liability_assumptions_fda.yaml")
	if !strings.Contains(got, "floor: {from_inforce: guaranteed_min_rate}") {
		t.Errorf("saved crediting: %s", got)
	}
	if _, err := assumptions.LoadBasis(filepath.Join(e.td, "liability_assumptions_fda.yaml")); err != nil {
		t.Fatal(err)
	}
	for _, mp := range readRecords(t, filepath.Join(e.td, "inforce", "fda_q.yaml"), filepath.Join(e.td, "modelpoints_fda_q.csv")) {
		if x, err := strconv.ParseFloat(mp.Attrs["guaranteed_min_rate"], 64); err != nil || x <= 0 {
			t.Errorf("%s: guaranteed_min_rate %q", mp.ID, mp.Attrs["guaranteed_min_rate"])
		}
	}
	e.noErrors("the floor picked")
}

// Picking account_value for a number that varies by policy (the
// mortality scale) declares account_value_col on the same column; the
// account value still reads it, and both give the same cells.
func TestInforcePickAlongside(t *testing.T) {
	e := fdaQualified(t, nil, nil, "fda_q")
	e.open("/product/fda_q/mortality")
	e.openMenu(scalSel)
	e.screenshot("ui01_6c_varied_menu")
	e.clickSel(".kmenu button[data-value='inforce:account_value']")
	e.wait(`document.querySelector('` + scalSel + ` .num.linked .txt')?.textContent === "account_value"`)
	format, _ := os.ReadFile(filepath.Join(e.td, "inforce", "fda_q.yaml"))
	if !regexp.MustCompile(`(?m)^  account_value_col:\s*\{column: account_value, kind: number\}`).Match(format) ||
		!regexp.MustCompile(`(?m)^  account_value:\s*\{column: account_value\}`).Match(format) {
		t.Errorf("the format:\n%s", format)
	}
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the save did not complete")
	}
	body, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_fda.yaml"))
	if !strings.Contains(string(body), "scalar: {from_inforce: account_value_col}") {
		t.Errorf("saved:\n%s", body)
	}
	if _, err := assumptions.LoadBasis(filepath.Join(e.td, "liability_assumptions_fda.yaml")); err != nil {
		t.Fatal(err)
	}
	mps := readRecords(t, filepath.Join(e.td, "inforce", "fda_q.yaml"), filepath.Join(e.td, "modelpoints_fda_q.csv"))
	if len(mps) == 0 {
		t.Fatal("no records")
	}
	for _, mp := range mps {
		x, err := strconv.ParseFloat(mp.Attrs["account_value_col"], 64)
		if err != nil || x != mp.AccountValue.Value || x == 0 {
			t.Errorf("%s: account value %v, account_value_col %q", mp.ID, mp.AccountValue.Value, mp.Attrs["account_value_col"])
		}
	}
	e.noErrors("a column read alongside")
}

// The warnings under the row: a column with some cells not numbers names
// them and their count; a column whose field reads it through a scale
// says the attribute reads it as written. With more than 15 columns the
// menu has its search box, which narrows the list.
func TestInforcePickWarnings(t *testing.T) {
	e := fdaQualified(t, [][]string{{"adj", "1.0", "N/A", "1.1", "TBD"}, {"extra", "1", "2", "3", "4"}},
		[]string{"  modal_premium:      {column: modal_premium}", "  modal_premium:      {column: modal_premium, scale: 0.01}"}, "fda_q")
	e.open("/product/fda_q/mortality")
	e.openMenu(scalSel)
	if !e.has(".kmenu .kmsearch") {
		t.Fatal("no search box with 17 columns")
	}
	e.typeIn(".kmenu .kmsearch", "rate")
	var shown []string
	e.js(`[...document.querySelectorAll(".kmenu .kmitems button[data-value^='inforce:']:not([hidden]) .kml")].map(x => x.textContent)`, &shown)
	if !slices.Equal(shown, []string{"current_credited_rate", "guaranteed_min_rate"}) {
		t.Errorf("narrowed to %v", shown)
	}
	e.openMenu(scalSel)
	e.clickSel(".kmenu button[data-value='inforce:adj']")
	warn := `[...document.querySelectorAll('` + scalSel + ` [data-column-warn]')].map(x => x.textContent).join(" | ")`
	e.wait(warn + ` !== ""`)
	var w string
	e.js(warn, &w)
	if w != "2 of 4 records are not numbers (N/A, TBD): the run stops on them" {
		t.Errorf("not numbers: %q", w)
	}
	e.openMenu(scalSel)
	e.clickSel(".kmenu button[data-value='inforce:modal_premium']")
	e.wait(`document.querySelector('` + scalSel + ` .num.linked .txt')?.textContent === "modal_premium"`)
	e.js(warn, &w)
	if w != "Read as the file writes it (100000.00), not as modal premium reads it (1000)" {
		t.Errorf("scale: %q", w)
	}
	e.noErrors("the warnings")
}

// A format shared by two products asks "every product or this one" before
// it declares a column; one product's asks nothing (TestInforcePickDeclares).
func TestInforcePickSharedFormat(t *testing.T) {
	e := fdaQualified(t, nil, nil, "fda_q", "fda_q2")
	e.open("/product/fda_q/crediting")
	e.openMenu(floorSel)
	e.clickSel(".kmenu button[data-value='inforce:guaranteed_min_rate']")
	e.wait(`!!document.getElementById("shared-format")`)
	var text string
	e.js(`document.getElementById("shared-format").textContent`, &text)
	if text != "Also used by fda_q2." {
		t.Errorf("the question: %q", text)
	}
	e.js(`([...document.querySelectorAll("dialog button")].find(b => b.textContent === "Change it for every product").click(), true)`, nil)
	e.wait(`!document.querySelector("dialog") && document.querySelector('` + floorSel + ` .num.linked .txt')?.textContent === "guaranteed_min_rate"`)
	format, _ := os.ReadFile(filepath.Join(e.td, "inforce", "fda_q.yaml"))
	if !strings.Contains(string(format), "guaranteed_min_rate:") {
		t.Errorf("the shared format:\n%s", format)
	}
	e.noErrors("a shared format")
}
