//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// A table picked on the page of a block's part, its copy landing once the page
// was left and opened again: it is in that part alone, over what the rest of
// the block became meanwhile; over a cell typed there since, it is not used and
// that is said.
func TestPartTablePickedLate(t *testing.T) {
	for _, c := range []struct {
		name, line, page, key, file, row, setUp, table string
		env                                            func(*testing.T) *env
	}{
		{"improvement scale", "fda", "mortality", "mortality.improvement.scale", "liability_assumptions_fda.yaml", "", "", "", newEnv},
		{"crediting floor", "fdag", "crediting", "account_value.crediting.floor", itemSrcBases["fdag"], "[data-key='account_value.crediting'] [data-part=floor]", "is_rate_by_sex.csv", "sex,value\nM,0.013\nF,0.014\n", newItemSrcEnv},
	} {
		for _, since := range []string{"nothing", "cell typed", "another part changed"} {
			if since == "another part changed" && c.name != "improvement scale" {
				continue
			}
			t.Run(c.name+"/"+since, func(t *testing.T) {
				e := c.env(t)
				picked := filepath.Join(filepath.Dir(e.td), "act427_late.csv")
				table := c.table
				if table == "" {
					table = act421Scale2(t)
				}
				writeTo(t, picked, table)
				section, page := "/product/"+c.line+"/"+c.page, "/product/"+c.line+"/"+c.page+"/table:"+c.key
				if c.setUp != "" {
					e.open(section)
					e.wait(`!!document.querySelector(` + jsString(c.row+" .src") + `)`)
					e.srcTable(c.row, filepath.Join(e.td, c.setUp))
					if msg := e.isSave(); msg != "" {
						t.Fatalf("Save: %s", msg)
					}
				}
				goTo := func(route, there string) {
					e.js(`(location.hash = `+jsString("#"+route)+`, true)`, nil)
					e.wait(`!!document.querySelector(` + jsString(there) + `)`)
					e.quietPage()
				}
				cell := `[data-table-page-of='` + c.key + `'] input[data-row='0'][data-col='0']`
				e.open(page)
				e.wait(`!!document.querySelector(` + jsString(cell) + `)`)
				was := e.values427(c.file)
				e.act421HoldPath("/api/tables/pick")
				e.clickSel("#main [data-table-file] [data-table-pick]")
				e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
				e.clickSel(".kbrowser [data-browser-browse]")
				e.pickPath(picked)
				e.wait(`window.__held > 0 && !document.querySelector("dialog[open]")`)
				goTo(section, ".kpage[data-section="+c.page+"]")
				want := 1
				if since == "another part changed" {
					e.segIn("#main", "Improvement", "Static")
					want = 2
				}
				goTo(page, cell)
				if since == "cell typed" {
					e.typeIn(cell, "0.0177")
				}
				e.js(`window.__let()`, nil)
				e.act421Landed()
				if said := strings.Contains(e.banners(), "was not used"); said != (since == "cell typed") {
					t.Errorf("the page says the pick was not used: %v: %q", said, e.banners())
				}
				if msg := e.isSave(); msg != "" {
					t.Fatalf("Save: %s", msg)
				}
				got := e.readFile(c.file)
				if has := strings.Contains(got, "act427_late"); has != (since != "cell typed") {
					t.Errorf("the file names the table picked: %v\n%s", has, got)
				}
				now := e.values427(c.file)
				var moved []string
				for k, v := range was {
					if now[k] != v {
						moved = append(moved, k+": "+v+" → "+now[k])
					}
				}
				if since == "cell typed" {
					want = 0
				}
				if len(moved) != want {
					t.Errorf("%d values of the file changed, want %d: %v", len(moved), want, moved)
				}
				e.act427Numbers(c.line, c.file, c.file)
				e.noErrors(c.name)
			})
		}
	}
}

// A new table of a block's part whose save is refused leaves no file and the
// block as it was; corrected, it is saved in that part alone. On a product and
// on a sensitivity.
func TestRefusedPartTableLeavesNoFile(t *testing.T) {
	for _, c := range []struct{ line, page, key, bad, good string }{
		{"endowment", "expenses", "expenses.items[3].rate", "-4", "70"},
		{"rterm", "riders", "riders[0].commission_pct_of_premium", "-2", "0.02"},
	} {
		for _, where := range []string{"product", "sensitivity"} {
			t.Run(c.key+"/"+where, func(t *testing.T) {
				e := newItemSrcEnv(t)
				route, file := "/product/"+c.line+"/"+c.page, itemSrcBases[c.line]
				if where == "sensitivity" {
					route, file = sensRoute(itemSrcSens, c.line, c.page), "sens/is_"+c.line+".yaml"
				}
				e.open(route + "/table:" + c.key + "?new=1")
				const cell = "[data-table-page-of] input[data-row='0'][data-col='0']"
				e.wait(`!!document.querySelector("[data-table-page-of] table.tsheet")`)
				if e.has("[data-sens-copy]") {
					e.clickSel("[data-sens-copy]")
					e.wait(`!document.querySelector("[data-sens-copy]")`)
				}
				had := moreFiles(e.td)
				for range 2 {
					e.act350Type(cell, c.bad)
					if e.isSave() == "" {
						t.Fatalf("%s is saved:\n%s", c.bad, e.readFile(file))
					}
					if now := moreFiles(e.td); len(now) != len(had) || act350Texts(had, now) != "" {
						t.Fatalf("a refused save left %d files of %d, changed:\n%s", len(now), len(had), act350Texts(had, now))
					}
				}
				was := e.values427(file)
				e.act350Type(cell, c.good)
				if msg := e.isSave(); msg != "" {
					t.Fatalf("corrected, Save: %s", msg)
				}
				now := e.values427(file)
				var moved []string
				for k, v := range was {
					if now[k] != v {
						moved = append(moved, k+": "+v+" → "+now[k])
					}
				}
				if len(moved) > 1 {
					t.Errorf("Save changed more than the part: %v", moved)
				}
				if now := moreFiles(e.td); len(now) != len(had)+1 {
					t.Errorf("Save left %d files of %d, want one table more", len(now), len(had))
				}
				e.act427Numbers(c.line, itemSrcBases[c.line], file)
				e.noErrors(c.key)
			})
		}
	}
}
