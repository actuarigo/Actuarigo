//go:build e2e

package e2e

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	yaml "github.com/goccy/go-yaml"
)

const act427TypeCell = "[data-table-page-of] input[data-row='0'][data-col='0']"

// A rider's claim rate by two rules, each on its own table: either rule's arrow
// opens that rule's table, and a cell saved there changes that file alone.
func TestRiderRateRuleArrows(t *testing.T) {
	for _, rule := range []int{0, 1} {
		t.Run([]string{"male", "female"}[rule], func(t *testing.T) {
			e := newItemSrcEnv(t)
			const file, one = "riders_term.yaml", "claim_rate: {table: riders/adb_q.csv}"
			was := e.readFile(file)
			if !strings.Contains(was, one) {
				t.Fatal("the fixture's claim rate is not the one tested")
			}
			e.writeTable("riders/adb_f.csv", e.readFile("riders/adb_q.csv"))
			e.writeTable(file, strings.Replace(was, one, "claim_rate:\n      - {sex: male, value: {table: riders/adb_q.csv, scalar: 1}}\n      - {sex: female, value: {table: riders/adb_f.csv, scalar: 0.5}}", 1))
			had := moreFiles(e.td)
			e.open("/product/rterm/riders/2")
			const arrows = `[...document.querySelectorAll('[data-row=claim_rate] a[data-table-page]')].filter((a) => a.getClientRects().length)`
			e.wait(arrows + `.length === 2`)
			e.js(`(`+arrows+`[`+string(rune('0'+rule))+`].click(), true)`, nil)
			e.wait(`!!document.querySelector("` + act427TypeCell + `")`)
			if e.has("[data-table-pick]") {
				t.Error("the page of one rule's table offers another for the whole rate")
			}
			e.typeIn(act427TypeCell, "0.0123")
			if msg := e.isSave(); msg != "" {
				t.Fatalf("Save: %s", msg)
			}
			own := []string{"riders/adb_q.csv", "riders/adb_f.csv"}[rule]
			now := moreFiles(e.td)
			if !strings.Contains(now[own], "0.0123") {
				t.Errorf("%s does not hold the cell typed", own)
			}
			delete(had, own)
			delete(now, own)
			if d := act350Texts(had, now); d != "" || len(had) != len(now) {
				t.Errorf("Save also changed:\n%s", d)
			}
			e.act427Numbers("rterm", file, file)
			e.noErrors("a rider's rate by rules")
		})
	}
}

// A kept link to a place that takes no value now: a part of a setting that
// varies by rules, an item no longer in its list, one table of an input that
// has several. The page says why and draws no cells, for a new table too, and
// Save writes nothing.
func TestPlaceThatTakesNoTable(t *testing.T) {
	const crediting = "\naccount_value:\n  crediting:\n    - {sex: male, value: {method: portfolio, floor: 0.01}}\n    - {value: {method: portfolio, floor: 0.02}}\n"
	for _, c := range []struct{ name, line, route, seed, says string }{
		{"a part of a block by rules", "fdag", "crediting/table:account_value.crediting.floor", crediting, "varies by policy"},
		{"a part of a rider's rate by rules", "rterm", "riders/table:riders[2].claim_rate.table", "RULES", "varies by policy"},
		{"a rider that is gone", "rterm", "riders/table:riders[9].claim_rate.table", "", "no longer there"},
		{"an expense that is gone", "endowment", "expenses/table:expenses.items[40].rate", "", "no longer there"},
	} {
		for _, q := range []string{"", "?new=1"} {
			t.Run(c.name+q, func(t *testing.T) {
				e := newItemSrcEnv(t)
				file := itemSrcBases[c.line]
				switch c.seed {
				case "":
				case "RULES":
					e.writeTable(file, strings.Replace(e.readFile(file), "claim_rate: {table: riders/adb_q.csv}", "claim_rate:\n      - {sex: male, value: {table: riders/adb_q.csv}}\n      - {value: {table: riders/adb_q.csv, scalar: 0.5}}", 1))
				default:
					e.writeTable("act427_seed.yaml", "format_version: 2\nextends: "+file+"\n"+c.seed)
					e.writeTable("e2e_projection.yaml", strings.Replace(e.readFile("e2e_projection.yaml"), "assumptions: "+file, "assumptions: act427_seed.yaml", 1))
				}
				had := moreFiles(e.td)
				e.open("/product/" + c.line + "/" + c.route + q)
				e.wait(`!!document.querySelector(".ktablepage [data-table-err]")`)
				if said := e.textOfSel(".ktablepage [data-table-err]"); !strings.Contains(said, c.says) {
					t.Errorf("the page says %q", said)
				}
				if e.visible427(".ktablepage table.tsheet") || e.visible427("[data-table-pick]") {
					t.Error("the page offers cells, or another table")
				}
				e.clickSel("#btnSave")
				e.wait(`document.getElementById("banners").textContent.includes("Nothing to save")`)
				if d := act350Texts(had, moreFiles(e.td)); d != "" || len(moreFiles(e.td)) != len(had) {
					t.Errorf("Save changed\n%s", d)
				}
				e.noErrors(c.name)
			})
		}
	}
}

// The server not answering how a part's tables are named, nothing is written
// for it by a guess.
func TestPartPageWaitsForTheServer(t *testing.T) {
	e := newItemSrcEnv(t)
	had := moreFiles(e.td)
	e.open("/product/fdag/crediting")
	e.js(`(() => { const f = window.fetch; window.fetch = (...a) => String(a[0]).startsWith("/api/table/input") ? Promise.reject(new TypeError("cut")) : f(...a); return true; })()`, nil)
	e.js(`(location.hash = "#/product/fdag/crediting/table:account_value.crediting.floor?new=1", true)`, nil)
	e.wait(`!!document.querySelector(".ktablepage [data-table-err]")`)
	if e.visible427(".ktablepage table.tsheet") {
		t.Error("cells are drawn")
	}
	e.clickSel("#btnSave")
	e.wait(`document.getElementById("banners").textContent.includes("Nothing to save")`)
	if d := act350Texts(had, moreFiles(e.td)); d != "" {
		t.Errorf("Save changed\n%s", d)
	}
}

// A new table with nothing typed, and a table with every value cleared: Save
// says there is nothing to save, never Saved, and writes nothing.
func TestTableWithNoValueIsNotSaidSaved(t *testing.T) {
	e := newItemSrcEnv(t)
	had := moreFiles(e.td)
	save := func(what string) {
		e.clickSel("#btnSave")
		e.wait(`document.getElementById("banners").textContent.includes("Nothing to save") || !!document.querySelector(".toast")`)
		if e.has(".toast") || !strings.Contains(e.banners(), "Nothing to save") {
			t.Errorf("%s: Save says %q, %q", what, e.banners(), e.textOfSel("body .toasts"))
		}
		if d := act350Texts(had, moreFiles(e.td)); d != "" || len(moreFiles(e.td)) != len(had) {
			t.Errorf("%s: Save changed\n%s", what, d)
		}
	}
	e.open("/product/fdag/crediting/table:account_value.crediting.floor?new=1")
	e.wait(`!!document.querySelector("` + act427TypeCell + `")`)
	save("nothing typed")
	e.typeIn(act427TypeCell, "0.01")
	e.act350Type(act427TypeCell, "")
	save("cleared")
	e.typeIn(act427TypeCell, "0.01")
	if msg := e.isSave(); msg != "" {
		t.Errorf("typed again, Save: %s", msg)
	}
	e.noErrors("a table with no value")
}

// One rule's table given a value its loader refuses, on a product that has an
// error of its own and on one that has none (ACT-437), and on a sensitivity
// over each: refused in the table's words, every file as it was, the cell as
// typed; put right, it is saved in that rule's table alone.
func TestRefusedValueInARulesTable(t *testing.T) {
	for _, where := range []string{"product", "sensitivity"} {
		for _, earlier := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/an error already %v", where, earlier), func(t *testing.T) {
				e := newItemSrcEnv(t)
				const file, one = "riders_term.yaml", "claim_rate: {table: riders/adb_q.csv}"
				was := e.readFile(file)
				if !strings.Contains(was, one) {
					t.Fatal("the fixture's claim rate is not the one tested")
				}
				e.writeTable("riders/adb_f.csv", e.readFile("riders/adb_q.csv"))
				by := strings.Replace(was, one, "claim_rate:\n      - {sex: male, value: {table: riders/adb_q.csv, scalar: 1}}\n      - {sex: female, value: {table: riders/adb_f.csv, scalar: 0.5}}", 1)
				route, reads := "/product/rterm/riders", file
				if where == "sensitivity" {
					var doc map[string]any
					yaml.Unmarshal([]byte(by), &doc)
					raw, _ := yaml.Marshal(map[string]any{"riders": doc["riders"]})
					reads = "sens/act427r.yaml"
					e.writeTable(reads, "format_version: 2\nextends: ../"+file+"\n"+regexp.MustCompile(`[\w./]+\.csv`).ReplaceAllString(string(raw), "../$0"))
					e.addSens("act427r", "rterm", filepath.Join(e.td, reads))
					route = sensRoute("act427r", "rterm", "riders")
				}
				if earlier {
					by += "\nmortality:\n  table: q_to_come.csv\n"
				}
				e.writeTable(file, by)
				e.open(route + "/table:riders[2].claim_rate.table?file=" + url.QueryEscape(filepath.Join(e.td, "riders", "adb_f.csv")))
				e.wait(`!!document.querySelector("` + act427TypeCell + `")`)
				if where == "sensitivity" {
					e.clickSel(".ktablepage [data-sens-copy]")
					e.wait(`!document.querySelector("[data-sens-copy]") && !!document.querySelector("` + act427TypeCell + `:not([readonly])")`)
				}
				had := moreFiles(e.td)
				for range 2 {
					e.typeIn(act427TypeCell, "-5")
					said := e.isSave()
					if said == "" || strings.Contains(said, "to_come") {
						t.Errorf("-5: the page says %q", said)
					}
					if now := moreFiles(e.td); len(now) != len(had) || act350Texts(had, now) != "" {
						t.Fatalf("a refused save changed (%d files of %d)\n%s", len(now), len(had), act350Texts(had, now))
					}
					if got := e.appFixValue(act427TypeCell); got != "-5" {
						t.Errorf("after Save the cell holds %q", got)
					}
				}
				e.typeIn(act427TypeCell, "0.0123")
				if said := e.isSave(); said != "" && (!earlier || !strings.Contains(said, "to_come")) {
					t.Errorf("put right: %s", said)
				}
				now := moreFiles(e.td)
				var changed []string
				for p, b := range now {
					if had[p] != b {
						changed = append(changed, filepath.ToSlash(p))
					}
				}
				slices.Sort(changed)
				want := []string{"riders/adb_f.csv"}
				if where == "sensitivity" {
					want = changed[:0:0]
					for _, p := range changed {
						if strings.HasPrefix(p, "sens/") {
							want = append(want, p)
						}
					}
					if n := strings.Count(e.readFile(reads), "adb_f_act427r.csv"); n != 1 {
						t.Errorf("the sensitivity names its copy %d times:\n%s", n, e.readFile(reads))
					}
				}
				if len(changed) == 0 || !slices.Equal(changed, want) {
					t.Errorf("Save changed %v, want %v", changed, want)
				}
				e.noErrors("a refused value in a rule's table")
			})
		}
	}
}
