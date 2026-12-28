//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRiderMortalityRuleSelections(t *testing.T) {
	e := newEnvWith(t, walkProjection)
	base := filepath.Join(e.td, "riders_term.yaml")
	before, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(e.td, "sens", "spouse.yaml")
	if err := os.WriteFile(p, []byte("format_version: 2\nextends: ../riders_term.yaml\n"), 0644); err != nil {
		t.Fatal(err)
	}
	e.openSens("spouse", "rterm", p, "riders")
	route := sensRoute("spouse", "rterm", "riders/0")
	e.open(route)
	const field = "[data-table-std='mortality']"
	e.wait(`!!document.querySelector("[data-table-std='mortality'] [data-base]")`)
	if result := e.more(field, "more"); result.Editors != 1 {
		t.Fatalf("rule editor: %+v", result)
	}
	if result := e.rules([]string{"sex", "issue_age"}, 2, []map[string]string{{"sex": "female", "issue_age": "40-59"}, {"sex": "male"}}, nil); result.Err != "" || result.Rules != 3 {
		t.Fatalf("rules: %+v", result)
	}
	const cells = ".krider .varies table.rules [data-table-std='mortality']"
	check := func(i int, file string) {
		t.Helper()
		var got string
		e.js(fmt.Sprintf(`document.querySelectorAll(%s)[%d]?.querySelector("input")?.value || ""`, jsString(cells), i), &got)
		if !strings.HasSuffix(got, file) {
			t.Fatalf("row %d shows %q, want %q", i+1, got, file)
		}
	}
	for i := range 3 {
		file := fmt.Sprintf("spouse%d.csv", i+1)
		path := filepath.Join(e.td, file)
		if err := os.WriteFile(path, []byte(fmt.Sprintf("attained_age,rate\n0,0.0001\n40,0.0%d\n", i+1)), 0644); err != nil {
			t.Fatal(err)
		}
		e.js(fmt.Sprintf(`document.querySelectorAll(%s)[%d].dataset.pickRow = "%d"`, jsString(cells), i, i), nil)
		e.srcTable(fmt.Sprintf("[data-pick-row='%d']", i), path)
		check(i, file)
	}
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("save refused")
	}
	e.open(sensRoute("spouse", "rterm", "riders"))
	e.open(route)
	e.wait(`document.querySelectorAll(` + jsString(cells) + `).length===3`)
	for i := range 3 {
		check(i, fmt.Sprintf("spouse%d.csv", i+1))
	}
	e.open(sensRoute("spouse", "rterm", "riders"))
	e.wait(`!!document.querySelector("[data-sens-list]") && !!document.querySelector("[data-page-more]")`)
	e.frameMenuPick("Base: the base's riders")
	e.wait(`!document.querySelector("[data-sens-list]")`)
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("reset refused")
	}
	e.open(route)
	e.wait(`!!document.querySelector("[data-table-std='mortality'] [data-base]")`)
	if after, err := os.ReadFile(base); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("base changed: %v", err)
	}
}
