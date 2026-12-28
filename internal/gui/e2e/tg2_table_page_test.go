//go:build e2e

package e2e

import (
	"bytes"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func tableBody(t *testing.T, raw []byte) string {
	t.Helper()
	_, r, _, err := yamlx.TableMetadataReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	rest, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(rest)
}

func tgSelectUltimate(t *testing.T, e *env) {
	t.Helper()
	if s := e.tb5Shape(); s.Format != "generic" || s.Rows != "" || s.Cols != "" || s.IndexCells {
		t.Fatalf("the new table's starting shape is %+v", s)
	}
	e.typeIn("select[data-shape-rows]", "issue_age")
	e.typeIn("select[data-shape-cols]", "policy_year")
	e.typeIn("select[data-shape-past-column]", "continue_by_attained_age")
	e.typeIn("[data-index-cell][data-row='0']", "40")
	e.clickSel("[data-row-add]")
	e.clickSel("[data-col-add]")
	e.clickSel("[data-col-add]")
	for r, row := range [][]string{{"0.001", "0.002", "0.003"}, {"0.0011", "0.0021", "0.0031"}} {
		for c, x := range row {
			e.tb5Cell("input[data-row='"+itoa(r)+"'][data-col='"+itoa(c)+"']", x)
		}
	}
	e.wait(`document.querySelector("[data-table-readback]").textContent.includes("Rows: issue age 40–41 · Columns: policy year 1–2, then ultimate by attained age")`)
}

func TestTG2IndexedConstant(t *testing.T) {
	e := fdaQualified(t, nil, nil, "fda_q")
	csv := filepath.Join(e.td, "indexed.csv")
	body := "# actuarigo table: 1\n# name: Mortality scale study\n# source: Internal experience\n# units: multiple\n# between rows: step\n# past last row: hold\n# past last column: hold\npolicy_year,rate\n1,1.1\n2,0.9\n"
	if err := os.WriteFile(csv, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/product/fda_q/mortality")
	e.openMenu(scalSel)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-col=table] button[data-table$='/indexed.csv']")`)
	e.clickSel(".kbrowser [data-col=table] button[data-table$='/indexed.csv']")
	// The browser's details (CL4b): the header's name and its source.
	e.wait(`(document.querySelector(".kbrowser [data-browser-where]") || {}).textContent === "Internal experience" && !!document.querySelector("[data-browser-use]") && !document.querySelector("[data-browser-use]").disabled`)
	e.wait(`document.querySelector(".kbrowser [data-browser-name]").textContent === "Mortality scale study"`)
	e.clickSel("[data-browser-use]")
	e.wait(`!!document.querySelector('` + scalSel + ` .num.warn .kwarn')`)
	e.act(`(document.querySelector('` + scalSel + ` .num.warn').focus(), true)`)
	e.wait(`!!document.querySelector("[data-warn-tip]") && document.querySelector("[data-warn-tip]").textContent.includes("only its first value (policy year 1) is used")`)
	var controls []string
	e.js(`[...document.querySelectorAll('[id="field-mortality.table"] [data-warn-words], [id="field-mortality.improvement.scale"] [data-warn-words]')].map(x => x.textContent)`, &controls)
	for _, words := range controls {
		if strings.Contains(words, "only its first value") {
			t.Errorf("an over-time mortality input is incorrectly reported as a constant: %s", words)
		}
	}
	e.screenshot("tg2_constant_amber")
	e.clickSel(scalSel + ` a[data-table-open]`)
	e.wait(`document.querySelector("[data-shape-rows]")?.value === "policy_year" && document.querySelector("[data-shape-cols]")?.value === ""`)
	e.wait(`document.querySelector("[data-table-coverage]")?.textContent.includes("only its first value (policy year 1) is used")`)
	e.screenshot("tg2_constant_table")
	e.tb5Cell("input[data-row='0'][data-col='0']", "1.25")
	e.save()
	raw, err := os.ReadFile(csv)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, []byte(strings.Replace(body, "1,1.1", "1,1.25", 1))) {
		t.Errorf("the edited table or its metadata changed unexpectedly: %.240s", raw)
	}
}

func TestTG2COINew(t *testing.T) {
	e := newEnv(t)
	key := "universal_life.coi.table"
	e.open("/product/ul/charges/table:" + key + "?new=1")
	e.wait(`!!document.querySelector("[data-shape-rows]")`)
	tgSelectUltimate(t, e)
	e.screenshot("tg2_coi_table")
	e.save()
	raw, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_ul.yaml"))
	match := regexp.MustCompile(`(tables/[^,}\s]+coi_table(?:_\d+)?\.csv)`).FindSubmatch(raw)
	if match == nil || !bytes.Contains(raw, []byte("continue_by_attained_age")) {
		t.Fatalf("the new table pick is missing: %s", raw)
	}
	tbl, err := assumptions.LoadCOITableCSV(filepath.Join(e.td, string(match[1])))
	if err != nil {
		t.Fatal(err)
	}
	if got := tbl.Qx(40, 4); got != .0031 {
		t.Errorf("past the ultimate column, got %v want .0031", got)
	}
}

func TestTG2SpreadByRatingAndTenor(t *testing.T) {
	e, model := newStarterEnv(t, "alm")
	p := filepath.Join(model, "assets", "spreads.csv")
	if err := os.WriteFile(p, []byte("rating,tenor,value\nA,10y,0.013\nBBB,1y,0.007\nA,6m,0.003\nA,1y,0.006\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/strategy/starter_fixed/table:spreads.table")
	e.wait(`document.querySelector("[data-shape-rows]")?.value === "rating" && document.querySelector("[data-shape-cols]")?.value === "tenor"`)
	var columns []string
	e.js(`[...document.querySelectorAll("[data-col-index]")].map(i => i.value)`, &columns)
	if strings.Join(columns, ",") != "6m,1y,10y" {
		t.Errorf("spread tenors in displayed order: %v", columns)
	}
	e.wait(`document.querySelector("[data-table-readback]")?.textContent.includes("Rows: rating")`)

	e.open("/strategy/starter_fixed/table:spreads.table?new=1")
	e.wait(`document.querySelector("[data-shape-between]")?.value === "interpolate"`)
	e.typeIn("select[data-shape-rows]", "tenor")
	e.clickSel("[data-row-add]")
	e.typeIn("[data-index-cell][data-row='1']", "3y")
	e.tb5Cell("input[data-row='0'][data-col='0']", "0.01")
	e.tb5Cell("input[data-row='1'][data-col='0']", "0.02")
	// Both ratings the strategy buys: it refuses a table without one.
	e.clickSel("[data-varies-add]")
	e.clickSel(".kmenu[data-menu=varies-add] button[data-value=rating]")
	e.wait(`!!document.querySelector("dialog [data-varies-values]")`)
	e.typeIn("dialog [data-varies-values]", "A, BBB")
	e.clickSel("dialog .dfoot .primary")
	e.save()
	e.wait(`!location.hash.includes("new=1")`)
	files, err := filepath.Glob(filepath.Join(model, "strategies", "tables", "*.csv"))
	if err != nil || len(files) != 1 {
		t.Fatalf("the saved spread file: %v, %v", files, err)
	}
	table, err := assets.LoadSpreadTable(files[0], "spreads.table")
	if err != nil {
		t.Fatal(err)
	}
	for _, rating := range []string{"A", "BBB"} {
		if got, ok := table.At(rating, 2); !ok || math.Abs(got-0.015) > 1e-12 {
			t.Fatalf("the saved %s spread at 2y = %v, %v, want 0.015", rating, got, ok)
		}
	}
}

func TestTG2MortalityPickRule(t *testing.T) {
	e := newEnv(t)
	path := filepath.Join(e.td, "tg2_mortality.csv")
	csv := "# actuarigo table: 1\n# name: Test mortality study\n# source: Synthetic fixture\n# units: rate\n# between rows: step\n# past last row: hold\n# past last column: continue_by_attained_age\nissue_age,policy_year,rate\n40,1,0.001\n40,2,0.002\n42,1,0.003\n42,2,0.004\n"
	if err := os.WriteFile(path, []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	basis := filepath.Join(e.td, "liability_assumptions_term.yaml")
	before, err := os.ReadFile(basis)
	if err != nil {
		t.Fatal(err)
	}
	ref := "table: {file: tg2_mortality.csv, between: interpolate, past_last_column: hold}"
	after := strings.Replace(string(before),
		"table: ../tables/USA_Mortality/2015_preneed_basic_alb.csv", ref, 1)
	if err := os.WriteFile(basis, []byte(after), 0o644); err != nil {
		t.Fatal(err)
	}
	route := "/product/term/mortality/table:mortality.table"
	e.open(route)
	e.wait(`document.querySelector("[data-shape-between]")?.value === "interpolate" &&
		document.querySelector("[data-shape-past-column]")?.value === "hold"`)
	e.tb5Cell("input[data-row='0'][data-col='0']", "0.0015")
	e.save()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != strings.Replace(csv, "40,1,0.001\n", "40,1,0.0015\n", 1) {
		t.Fatalf("the edited rate or file metadata changed unexpectedly: %s (%v)", got, err)
	}
	got, err = os.ReadFile(basis)
	if err != nil || !strings.Contains(string(got), ref) {
		t.Fatalf("the explicitly overridden rules were lost: %s (%v)", got, err)
	}
	e.open(route + "?new=1")
	e.wait(`document.querySelector("[data-shape-rows]")?.value === "" &&
		document.querySelector("[data-shape-cols]")?.value === "" &&
		document.querySelector("[data-shape-between]")?.value === "step"`)
	e.typeIn("[data-shape-rows]", "issue_age")
	e.typeIn("[data-shape-cols]", "policy_year")
	e.wait(`document.querySelector("[data-shape-past-column]")?.value === "hold"`)
}

func TestTG2DeclaredPastRules(t *testing.T) {
	e := newEnv(t)
	path := filepath.Join(e.td, "ul_sc_per_1000.csv")
	csv := "# actuarigo table: 1\n# past last row: hold\n# past last column: hold\nissue_age,policy_year,rate\n35,1,12\n35,2,10\n36,1,13\n36,2,11\n"
	if err := os.WriteFile(path, []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/product/ul/features/table:universal_life.surrender_charge_per_1000.table")
	e.wait(`document.querySelector("[data-shape-past]")?.textContent === "Holds the last row" &&
		document.querySelector("[data-shape-past-column]")?.value === "hold"`)
	e.tb5Cell("input[data-row='1'][data-col='1']", "14")
	e.save()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != strings.Replace(csv, "36,2,11", "36,2,14", 1) {
		t.Fatalf("the edited value or metadata changed unexpectedly: %s (%v)", got, err)
	}
	tbl, err := assumptions.LoadSurrenderChargeCSV(path)
	if err != nil {
		t.Fatal(err)
	}
	if n, ok := tbl.Per1000(37, 3); !ok || n != 14 {
		t.Errorf("past the last row and column, got %v (%v), want 14", n, ok)
	}
}
