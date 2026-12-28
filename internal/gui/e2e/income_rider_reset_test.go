//go:build e2e

package e2e

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
)

func TestIncomeRiderTableReset(t *testing.T) {
	e := newEnvSetUpFor(t, walkProjection, nil, nil, 4*time.Minute)
	read := e.readFile
	write := func(name, s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(e.td, name), []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
	const base = "fia_glwb.yaml"
	const child = "sens/named_fiag.yaml"
	prefix, _, ok := strings.Cut(read(base), "    glwb:\n")
	if !ok {
		t.Fatal("missing income rider")
	}
	original := prefix + `    glwb:
      - name: Income A
        withdrawal_pct_by_age: [{age: 55, value: 0.045}, {age: 65, value: 0.055}]
        utilization_by_age: [{age: 60, value: 0.10}, {age: 65, value: 0.50}]
        fee_pct: 0.0095
      - name: Income B
        withdrawal_pct_by_age: [{age: 55, value: 0.040}, {age: 65, value: 0.050}]
        utilization_by_policy_year: [0.10, 0.35, 0.65]
        fee_pct: 0.0100
`
	write(base, original)
	const points = "modelpoints_fia_glwb.csv"
	rows := strings.Split(strings.TrimSpace(read(points)), "\n")
	rows[0] += ",glwb_rider"
	for i := range rows[1:] {
		rows[i+1] += []string{",Income A", ",Income B"}[i%2]
	}
	write(points, strings.Join(rows, "\n")+"\n")
	const layout = "inforce/actuarigo_fia_glwb.yaml"
	write(layout, read(layout)+"  glwb_rider: {column: glwb_rider}\n")
	write(child, "format_version: 2\nextends: ../fia_glwb.yaml\n")
	const named = "  - name: named\n    lines:\n      fiag: sens/named_fiag.yaml\n"
	write("sensitivities.yaml", read("sensitivities.yaml")+named)
	write("named.yaml", "format_version: 2\nsensitivities:\n"+named)

	project := func(stage string, equal bool) string {
		t.Helper()
		run := filepath.Join(e.td, "e2e_run.yaml")
		rf, err := runner.LoadRunFile(run)
		if err != nil {
			t.Fatal(err)
		}
		o := rf.Options(run)
		o.Lines, o.Out, o.Sensitivities = "fiag", t.TempDir(), filepath.Join(e.td, "named.yaml")
		if err := runner.Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(filepath.Join(o.Out, "sensitivity_summary.csv"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		records, err := csv.NewReader(f).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		col := slices.Index(records[0], "pv_death_benefits")
		if col < 0 {
			t.Fatalf("missing pv_death_benefits in %v", records[0])
		}
		pv := map[string]string{}
		for _, row := range records[1:] {
			if row[2] == "fiag" {
				pv[row[0]] = row[col]
			}
		}
		t.Logf("%s pv_death_benefits %v", stage, pv)
		if pv["base"] == "" || pv["named"] == "" || (pv["base"] == pv["named"]) != equal {
			t.Fatalf("%s: expected equal=%t, got %v", stage, equal, pv)
		}
		return pv["base"]
	}
	tables := []struct{ key, from, edit, next string }{
		{"glwb[0].utilization_by_age", "0.1", "0.12", "0.16"},
		{"glwb[1].utilization_by_policy_year", "0.1", "0.14", "0.18"},
		{"glwb[0].withdrawal_pct_by_age", "0.045", "0.047", "0.049"},
		{"glwb[1].withdrawal_pct_by_age", "0.04", "0.042", "0.044"},
	}
	const contract = "fixed_indexed_annuity.contract."
	save := func(wantBase string) {
		t.Helper()
		if msg := e.saveDocument(filepath.Join(e.td, child)); msg != "" {
			t.Fatal(msg)
		}
		if read(base) != wantBase {
			t.Fatal("saving the sensitivity changed the base")
		}
	}
	check := func(i int, want string) {
		t.Helper()
		e.wait(`!!document.querySelector(` + jsString(gridCell(contract+tables[i].key, 0)) + `)`)
		cells := e.gridCells()
		if len(cells) == 0 || cells[0] != want {
			t.Fatalf("%s want first value %s in %v", tables[i].key, want, cells)
		}
	}
	open := func(i int, want string) {
		t.Helper()
		e.open("/sensitivities/all")
		e.open("/sensitivity/named/product/fiag/riders/table:" + contract + tables[i].key)
		check(i, want)
	}
	reset := func(key string) {
		t.Helper()
		var msg string
		e.js(`(()=>{document.querySelectorAll(".toast").forEach(t=>t.remove()); document.querySelector("#reset-base").click(); return document.querySelector(".toast")?.textContent||""})()`, &msg)
		if !strings.Contains(msg, "Reset to Base · 1 input") {
			t.Fatalf("%s: %q", key, msg)
		}
	}
	for i, c := range tables {
		open(i, c.from)
		e.retype(gridCell(contract+c.key, 0), c.edit)
		save(original)
		open(i, c.edit)
	}
	before := project("edited", false)
	for i, c := range tables {
		open(i, c.edit)
		reset(c.key)
		check(i, c.from)
		save(original)
		open(i, c.from)
		for j := i + 1; j < len(tables); j++ {
			open(j, tables[j].edit)
		}
	}
	// Cells typed and not saved, the page drawn again since: Reset to Base
	// drops them, and the Save after it writes none.
	open(0, tables[0].from)
	e.retype(gridCell(contract+tables[0].key, 0), "0.3")
	e.advanced(true)
	e.advanced(false)
	check(0, "0.3")
	reset(tables[0].key)
	check(0, tables[0].from)
	save(original)
	if strings.Contains(read(child), "glwb:") || read(base) != original {
		t.Fatalf("base changed or explicit override retained: %s", read(child))
	}
	if project("reset", true) != before {
		t.Fatal("base projection changed")
	}
	changed := strings.NewReplacer("0.10}", "0.16}", "[0.10,", "[0.18,", "0.045}", "0.049}", "0.040}", "0.044}").Replace(original)
	write(base, changed)
	for i, c := range tables {
		open(i, c.next)
	}
	if project("new base", true) == before {
		t.Fatal("new base did not move projection")
	}

	// A sensitivity can choose a different utilization basis. Reset must
	// restore the base schedule even when another edit keeps the list local.
	_, designs, _ := strings.Cut(changed, "    glwb:\n")
	designs = strings.Replace(designs, "utilization_by_age: [{age: 60, value: 0.16}, {age: 65, value: 0.50}]", "utilization_by_policy_year: [0.23, 0.55]", 1)
	designs = strings.Replace(designs, "fee_pct: 0.0095", "fee_pct: 0.011", 1)
	write(child, "format_version: 2\nextends: ../fia_glwb.yaml\nfixed_indexed_annuity:\n  contract:\n    glwb:\n"+designs)
	const switched = "glwb[0].utilization_by_policy_year"
	e.open("/sensitivities/all")
	e.open("/sensitivity/named/product/fiag/riders/table:" + contract + switched)
	if cells := e.gridCells(); len(cells) == 0 || cells[0] != "0.23" {
		t.Fatalf("switched table: %v", cells)
	}
	reset(switched)
	save(changed)
	if got := read(child); !strings.Contains(got, "fee_pct: 0.011") || strings.Contains(got, "utilization") {
		t.Fatalf("reset of switched schedule: %s", got)
	}
	open(0, tables[0].next)
}

// Test the document shapes actually served to the table editor. The
// sensitivity is a directory below the base and its withdrawal CSV.
func TestFIAResetTableSources(t *testing.T) {
	const (
		single = "{withdrawal_pct_by_age: [{age: 55, value: 0.045}], utilization_by_age: [{age: 60, value: 0.1}]}"
		named  = "[{name: Income, withdrawal_pct_by_age: [{age: 55, value: 0.045}], utilization_by_age: [{age: 60, value: 0.1}]}]"
		edited = "[{name: Income, withdrawal_pct_by_age: [{age: 55, value: 0.045}], utilization_by_age: [{age: 60, value: 0.12}], fee_pct: 0.011}]"
		age    = "[0].utilization_by_age"
		csv    = "attained_age,years_waited,rate\n55,0,0.045\n"
	)
	for _, tc := range []struct{ name, base, child, field, from, want string }{
		{"unsaved", named, "", age, "0.1", "0.1"},
		{"single", single, strings.Replace(single, "0.1", "0.12", 1), ".utilization_by_age", "0.12", "0.1"},
		{"named over single", single, edited, age, "0.12", "0.1"},
		{"spaces", named, strings.Replace(edited, "Income", `" Income "`, 1), age, "0.12", "0.1"},
		{"spaces only", named, strings.NewReplacer("Income", `" Income "`, "0.1", "0.12").Replace(named), age, "0.12", "0.1"},
		{"relative CSV", strings.Replace(named, "withdrawal_pct_by_age: [{age: 55, value: 0.045}]", "withdrawal_pct_table: wd.csv", 1), edited, "[0].withdrawal_pct_by_age", "0.045", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnvWith(t, walkProjection)
			prefix, _, ok := strings.Cut(e.readFile("fia_glwb.yaml"), "    glwb:\n")
			if !ok {
				t.Fatal("missing rider")
			}
			base := prefix + "    glwb: " + tc.base + "\n"
			e.writeTable("fia_glwb.yaml", base)
			e.writeTable("wd.csv", csv)
			child := "format_version: 2\nextends: ../fia_glwb.yaml\n"
			if tc.child != "" {
				child += "fixed_indexed_annuity:\n  contract:\n    glwb: " + tc.child + "\n"
			}
			path := e.writeTable("sens/named_fiag.yaml", child)
			e.writeTable("sensitivities.yaml", e.readFile("sensitivities.yaml")+"  - name: named\n    lines:\n      fiag: sens/named_fiag.yaml\n")
			const parent = "fixed_indexed_annuity.contract.glwb"
			key := parent + tc.field
			route := "/sensitivity/named/product/fiag/riders/table:" + key
			e.open(route)
			check := func(want string) {
				t.Helper()
				e.wait(`!!document.querySelector(` + jsString(gridCell(key, 0)) + `)`)
				if cells := e.gridCells(); len(cells) == 0 || cells[0] != want {
					t.Fatalf("want %s, grid %v", want, cells)
				}
			}
			check(tc.from)
			if tc.child == "" {
				e.retype(gridCell(key, 0), "0.12")
				check("0.12")
			}
			if tc.name == "relative CSV" {
				var shapes []string
				e.js(`(async () => {
                    const {api} = await import("./api.js");
                    const doc = await api.doc("liability", `+jsString(filepath.ToSlash(path))+`, "fia");
                    const k = "`+parent+`";
                    return [doc.values[k][0].name, doc.base_values[k][0].name, doc.base_values[k][0].withdrawal_pct_table];
                })()`, &shapes)
				if !slices.Equal(shapes, []string{"Income", "Income", "../wd.csv"}) {
					t.Fatalf("page rider names and base path: %v", shapes)
				}
			}
			var msg string
			e.js(`(()=>{document.querySelectorAll(".toast").forEach(t=>t.remove());document.querySelector("#reset-base").click();return document.querySelector(".toast")?.textContent||""})()`, &msg)
			if !strings.Contains(msg, "Reset to Base · 1 input") {
				t.Errorf("reset: %q", msg)
			}
			if err := e.saveDocument(path); err != "" {
				t.Fatal(err)
			}
			got := e.readFile("sens/named_fiag.yaml")
			if e.readFile("fia_glwb.yaml") != base || e.readFile("wd.csv") != csv {
				t.Fatal("base or shared table changed")
			}
			if strings.Contains(tc.child, "fee_pct") {
				if !strings.Contains(got, "fee_pct: 0.011") {
					t.Fatalf("lost fee: %s", got)
				}
			} else if strings.Contains(got, "glwb:") {
				t.Errorf("unexpected override: %s", got)
			}
			e.open("/sensitivities/all")
			if tc.want == "" {
				if strings.Contains(got, "withdrawal") { // the product's own table, on Base
					t.Fatalf("wrong withdrawal source: %s", got)
				}
				e.open(strings.Replace(route, "withdrawal_pct_by_age", "withdrawal_pct_table", 1))
				e.wait(`!!document.querySelector("[data-sens-copy]")`)
			} else {
				e.open(route)
				check(tc.want)
			}
		})
	}
}
