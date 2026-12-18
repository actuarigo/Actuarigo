//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// CL4a item 8: a user's own table page has two rows in its header block,
// Kind (the server's list, Other while blank) and For (text); nothing asks
// for them. Set and saved, they are the table's two header lines, read back
// as set; the table's rates and other lines are as they were. With
// VP_SHOTS set, the page is captured at 1400×1100 (cl4a_table_tags).
func TestCL4aTableTags(t *testing.T) {
	e := newEnv(t)
	mine := filepath.Join(e.td, "mine.csv")
	const body = "# actuarigo table: 1\n# name: Our term mortality\n# source: Company experience 2024\n# units: rate\n# between rows: step\n# past last row: hold\n# past last column: hold\nsex,attained_age,rate\nmale,0,0.001\nmale,1,0.002\nfemale,0,0.0008\nfemale,1,0.0015\n"
	if err := os.WriteFile(mine, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	raw, _ := os.ReadFile(file)
	const was = "mortality:\n  table: ../tables/USA_Mortality/2015_preneed_basic_alb.csv"
	if !strings.Contains(string(raw), was) {
		t.Fatalf("the UL fixture's mortality table moved:\n%.400s", raw)
	}
	os.WriteFile(file, []byte(strings.Replace(string(raw), was, "mortality:\n  table: mine.csv", 1)), 0o644)

	e.open("/product/ul/mortality/table")
	e.wait(`!!document.querySelector("[data-table-tag=Kind] select") && !!document.querySelector("[data-shape-rows]")`)
	var tags struct {
		Kind, For string
		Kinds     []string
		Order     []string
	}
	read := func() {
		e.js(`(() => { const k = document.querySelector("[data-table-tag=Kind] select");
			return { Kind: k.selectedOptions[0].textContent, For: document.querySelector("[data-table-for]").value,
				Kinds: [...k.options].map((o) => o.textContent),
				Order: [...document.querySelector("[data-group=Table] .group").children].map((x) => x.dataset.tableTag || (x.matches("[data-table-file]") ? "Table" : x.textContent.split(" ")[0])) }; })()`, &tags)
	}
	read()
	if tags.Kind != "Other" || tags.For != "" || strings.Join(tags.Kinds, "|") != "Mortality|Mortality improvement|Lapse|Asset|Margin|Other" {
		t.Errorf("an untagged table: %+v", tags)
	}
	if got := strings.Join(tags.Order, "|"); !strings.HasPrefix(got, "Table|Name|Source|Units|Kind|For") {
		t.Errorf("the header block's rows: %s", got)
	}
	// Opened and left: nothing written.
	e.save()
	if after, _ := os.ReadFile(mine); string(after) != body {
		t.Errorf("saved with no change:\n%s", after)
	}
	e.typeIn("[data-table-tag=Kind] select", "mortality")
	e.typeIn("[data-table-for]", "term")
	e.vpShot("cl4a_table_tags")
	e.save()
	want := strings.Replace(body, "# name: Our term mortality\n", "# name: Our term mortality\n# kind: mortality\n# for: term\n", 1)
	if after, _ := os.ReadFile(mine); string(after) != want {
		t.Errorf("saved:\n%s\nwant:\n%s", after, want)
	}
	e.open("/product/ul/mortality")
	e.open("/product/ul/mortality/table")
	e.wait(`!!document.querySelector("[data-table-tag=Kind] select")`)
	read()
	if tags.Kind != "Mortality" || tags.For != "term" {
		t.Errorf("read back: %+v", tags)
	}
	e.noErrors("the table page's tags")
}
