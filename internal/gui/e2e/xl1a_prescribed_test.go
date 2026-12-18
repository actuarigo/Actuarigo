//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// XL1a: a table carrying "# prescribed: yes" keeps the line, once, when
// its tags are set and saved on the table page; nothing else changes.
func TestXL1aPrescribedLineKept(t *testing.T) {
	e := newEnv(t)
	mine := filepath.Join(e.td, "mine.csv")
	const body = "# Transcribed from the regulation.\n# actuarigo table: 1\n# name: Our prescribed mortality\n# source: The regulation\n# prescribed: yes\n# units: rate\n# between rows: step\n# past last row: hold\n# past last column: hold\nsex,attained_age,rate\nmale,0,0.001\nmale,1,0.002\nfemale,0,0.0008\nfemale,1,0.0015\n"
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
	e.save()
	if after, _ := os.ReadFile(mine); string(after) != body {
		t.Errorf("saved with no change:\n%s", after)
	}
	e.typeIn("[data-table-tag=Kind] select", "mortality")
	e.typeIn("[data-table-for]", "life")
	e.save()
	want := strings.Replace(body, "# name: Our prescribed mortality\n", "# name: Our prescribed mortality\n# kind: mortality\n# for: life\n", 1)
	if after, _ := os.ReadFile(mine); string(after) != want {
		t.Errorf("saved:\n%s\nwant:\n%s", after, want)
	}
	e.noErrors("the table page with a prescribed table")
}
