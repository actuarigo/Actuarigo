//go:build e2e

package e2e

import (
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// ACT-427: a setting whose value is a block of parts or a list of items (a
// mortality improvement, the crediting, the expenses) offered the table page
// of its whole key on each of its parts, by the arrow beside a table and by
// Table… › New table…: an empty grid, whose Save wrote one table over the
// block. The improvement scale now opens as itself, and each part has its own
// table; a block has no table page.

// act427Files are the model's files with their size and time.
func (e *env) act427Files() map[string]string {
	e.t.Helper()
	out := map[string]string{}
	for _, root := range []string{e.td, filepath.Join(filepath.Dir(e.td), "tables")} {
		if err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), "more_run_") {
				return err
			}
			i, err := d.Info()
			if err != nil {
				return err
			}
			out[p] = fmt.Sprint(i.Size(), " ", i.ModTime().UnixNano())
			return nil
		}); err != nil {
			e.t.Fatal(err)
		}
	}
	return out
}

// act427Changed are the files added, removed or written since had.
func (e *env) act427Changed(had map[string]string) []string {
	e.t.Helper()
	var out []string
	now := e.act427Files()
	for p, v := range now {
		if had[p] != v {
			out = append(out, p)
		}
	}
	for p := range had {
		if _, ok := now[p]; !ok {
			out = append(out, p)
		}
	}
	return out
}

func (e *env) act427Numbers(line, base, file string) map[string]string {
	e.t.Helper()
	return act258Numbers(e.t, e.moreRun(line, "assumptions: "+base+",", file))
}

const act427Improvement = "  improvement: {scale: ../tables/USA_Improvements/scale_g2_anb.csv, type: generational, base_year: 2012}\n"

const act427Grid = "[data-table-page-of='mortality.improvement.scale'] "

// act427OpenScale clicks the arrow beside the improvement scale and waits
// for the scale's own grid.
func (e *env) act427OpenScale(route string) {
	e.t.Helper()
	e.open(route)
	e.wait(`!!document.querySelector("[data-improvement] [data-part=scale] a.chev")`)
	e.clickSel("[data-improvement] [data-part=scale] a.chev")
	e.wait(`location.hash.endsWith("/table:mortality.improvement.scale") && !!document.querySelector("` + act427Grid + `input[data-row='0'][data-col='0']")`)
	if s := e.tb5Shape(); s.Rows != "attained_age" {
		e.t.Fatalf("the scale's page opens as %+v", s)
	}
}

func (e *env) act427Cell() string {
	e.t.Helper()
	var x string
	e.js(`document.querySelector("`+act427Grid+`input[data-row='0'][data-col='0']").value`, &x)
	return x
}

func TestImprovementScaleOpensAsItself(t *testing.T) {
	for _, line := range []string{"fda", "spia"} {
		t.Run(line, func(t *testing.T) {
			e := newEnv(t)
			file := "liability_assumptions_" + line + ".yaml"
			scale := filepath.Join(filepath.Dir(e.td), "tables", "USA_Improvements", "scale_g2_anb.csv")
			was, wasScale := e.readFile(file), tableBody(t, readBytes(t, scale))
			if !strings.Contains(was, act427Improvement) {
				t.Fatal("the fixture's improvement is not the one tested")
			}
			numbers := e.act427Numbers(line, file, file)
			e.act427OpenScale("/product/" + line + "/mortality")
			first := e.act427Cell()
			if first == "" {
				t.Fatal("the scale opens blank")
			}
			// A cell retyped as it was: Save writes the same scale, and the
			// improvement and the run stay as they were.
			e.typeIn(act427Grid+"input[data-row='0'][data-col='0']", first)
			if msg := e.isSave(); msg != "" {
				t.Fatalf("Save: %s", msg)
			}
			if got := e.readFile(file); got != was {
				t.Errorf("Save changed the assumptions file:\n%s", improvementOf(got))
			}
			if got := tableBody(t, readBytes(t, scale)); got != wasScale {
				t.Error("Save with no value changed rewrote the scale's rows")
			}
			if !act258Same(t, "the run after Save", numbers, e.act427Numbers(line, file, file)) {
				t.Error("the run changed")
			}
			// A cell changed is saved in the scale, the improvement as it was.
			e.typeIn(act427Grid+"input[data-row='0'][data-col='0']", "0.0123")
			if msg := e.isSave(); msg != "" {
				t.Fatalf("Save of a changed cell: %s", msg)
			}
			if got := e.readFile(file); got != was {
				t.Errorf("a changed cell changed the assumptions file:\n%s", improvementOf(got))
			}
			got, want := strings.Split(tableBody(t, readBytes(t, scale)), "\n"), strings.Split(wasScale, "\n")
			var differ []string
			for i := range min(len(got), len(want)) {
				if got[i] != want[i] {
					differ = append(differ, got[i])
				}
			}
			if len(got) != len(want) || len(differ) != 1 || !strings.Contains(differ[0], "0.0123") {
				t.Errorf("one cell changed: %d rows of %d, %q differ", len(got), len(want), differ)
			}
			e.act427Numbers(line, file, file)
			e.noErrors("the improvement scale")
		})
	}
}

// On a sensitivity the arrow shows the base's scale, read only; looking
// leaves no file. Changed there, the sensitivity reads its own copy, the type
// and base year still the base's, and runs.
func TestSensImprovementScaleOpensAsItself(t *testing.T) {
	for _, line := range []string{"fda", "spia"} {
		t.Run(line, func(t *testing.T) {
			e := newEnv(t)
			const file = "sens/act427.yaml"
			base := "liability_assumptions_" + line + ".yaml"
			if err := os.WriteFile(filepath.Join(e.td, file), []byte("format_version: 2\nextends: ../"+base+"\nmortality:\n  scalar: 1.1\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			e.addSens("act427", line, filepath.Join(e.td, file))
			numbers, had := e.act427Numbers(line, base, file), e.act427Files()
			route := sensRoute("act427", line, "mortality")
			e.act427OpenScale(route)
			if !e.has("[data-table-page-of][data-sens-base] [data-sens-copy]") {
				t.Error("the base's scale opens editable on a sensitivity")
			}
			e.walkBack427(route)
			if ch := e.act427Changed(had); len(ch) > 0 {
				t.Errorf("looking at the scale wrote %v", ch)
			}
			e.act427OpenScale(route)
			first := e.act427Cell()
			e.clickSel("[data-sens-copy]")
			e.wait(`!document.querySelector("[data-sens-copy]") && !!document.querySelector("` + act427Grid + `input[data-row='0'][data-col='0']")`)
			e.typeIn(act427Grid+"input[data-row='0'][data-col='0']", first)
			if msg := e.isSave(); msg != "" {
				t.Fatalf("Save: %s", msg)
			}
			text := e.readFile(file)
			m := regexp.MustCompile(`scale: (tables/\S+?\.csv)`).FindStringSubmatch(text)
			if m == nil || strings.Contains(text, "from_table") {
				t.Fatalf("the sensitivity does not name its own scale:\n%s", text)
			}
			if _, err := os.Stat(filepath.Join(e.td, "sens", m[1])); err != nil {
				t.Error(err)
			}
			// The same rates, type and base year: the same run.
			if !act258Same(t, "the sensitivity on its copy", numbers, e.act427Numbers(line, base, file)) {
				t.Error("the sensitivity's run changed")
			}
			e.noErrors("a sensitivity's improvement scale")
		})
	}
}

// walkBack427 goes back to the page the table was opened from.
func (e *env) walkBack427(route string) {
	e.t.Helper()
	e.js(`(location.hash = `+jsString("#"+route)+`, true)`, nil)
	e.wait(`!document.querySelector("[data-table-page-of]") && !!document.querySelector("[data-improvement]")`)
}

// act427Case is a block, by its key, and a part of it put on a table: row
// the part's row on page (line's), table the file picked.
type act427Case struct{ line, page, key, row, table string }

var act427Cases = []act427Case{
	{"endowment", "expenses/0", "expenses.items", "[data-row=rate]", "is_amt_by_sex.csv"},
	{"endowment", "commissions/0", "commissions.items", "[data-row=to_policy_year]", "is_year_by_sex.csv"},
	{"fiag", "riders/0", "fixed_indexed_annuity.contract.glwb", "[data-row=fee_pct]", "is_rate_by_sex.csv"},
	{"fdag", "riders/0", "account_value.contract.glwb", "[data-row=fee_pct]", "is_rate_by_sex.csv"},
	{"rterm", "riders/0", "riders", "[data-row=commission_pct_of_premium]", "is_rate_by_sex.csv"},
	{"fia", "fixed/12", "fixed_indexed_annuity.strategies", "[data-row='declared_rate_by_policy_year.spread']", "is_rate_by_sex.csv"},
	{"fdag", "crediting", "account_value.crediting", "[data-key='account_value.crediting'] [data-part=floor]", "is_rate_by_sex.csv"},
}

// A part of a block put on a table: the arrow and New table… lead to the
// part's own table, never the block's, Save changes that part alone, and the line
// runs. On a product and on a sensitivity.
func TestBlockPartOnTableKeepsBlock(t *testing.T) {
	for _, c := range act427Cases {
		for _, where := range []string{"product", "sensitivity"} {
			t.Run(c.key+"/"+where, func(t *testing.T) {
				e := newItemSrcEnv(t)
				base := itemSrcBases[c.line]
				route, file := "/product/"+c.line+"/"+c.page, base
				if where == "sensitivity" {
					route, file = sensRoute(itemSrcSens, c.line, c.page), "sens/is_"+c.line+".yaml"
				}
				e.open(route)
				e.wait(`!!document.querySelector(` + jsString(c.row+" .src") + `)`)
				if to := strings.TrimSuffix(e.newTable427(c.row), "?new=1"); strings.HasSuffix(to, "/table:"+c.key) || !strings.Contains(to, "/table:"+c.key) {
					t.Errorf("New table… leads to %q, not the part's own table", to)
				}
				was := e.values427(file)
				e.srcTable(c.row, filepath.Join(e.td, c.table))
				var links []string
				e.js(`[...document.querySelectorAll(`+jsString(c.row+" a[href*='table:']")+`)].map((a) => a.getAttribute("href"))`, &links)
				for _, l := range links {
					if strings.HasSuffix(l, "/table:"+c.key) || !strings.Contains(l, "/table:"+c.key) {
						t.Errorf("the arrow leads to %s, not the part's own table", l)
					}
				}
				if where == "product" && len(links) != 1 {
					t.Errorf("the part on a table has the arrows %v", links)
				}
				if msg := e.isSave(); msg != "" {
					t.Fatalf("Save: %s", msg)
				}
				if got := e.readFile(file); !strings.Contains(got, c.table) {
					t.Fatalf("the part's table is not in the file:\n%s", got)
				}
				// What else the file held is as it was.
				now := e.values427(file)
				var moved []string
				for k, v := range was {
					if x, ok := now[k]; !ok || x != v {
						moved = append(moved, k+": "+v+" → "+x)
					}
				}
				if len(moved) > 1 {
					t.Errorf("Save changed more than the part: %v", moved)
				}
				e.act427Numbers(c.line, base, file)
				e.noErrors(c.key)
			})
		}
	}
}

// values427 are a YAML file's values by their path.
func (e *env) values427(file string) map[string]string {
	e.t.Helper()
	var doc any
	if err := yaml.Unmarshal([]byte(e.readFile(file)), &doc); err != nil {
		e.t.Fatal(err)
	}
	out := map[string]string{}
	var walk func(at string, v any)
	walk = func(at string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, y := range x {
				walk(at+"."+k, y)
			}
		case []any:
			for i, y := range x {
				walk(fmt.Sprintf("%s[%d]", at, i), y)
			}
		default:
			out[at] = fmt.Sprint(x)
		}
	}
	walk("", doc)
	return out
}

// newTable427 is where New table… leads in the table picker of the row's
// field ("" when it is not offered).
func (e *env) newTable427(row string) string {
	e.t.Helper()
	e.clickSel(row + " .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value=drawer]")`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
	var href string
	e.js(`(() => { const d = document.querySelector(".kbrowser"), h = d.querySelector("[data-browser-new]")?.dataset.browserNew || ""; d.close ? d.close(null) : d.remove(); return h; })()`, &href)
	e.wait(`!document.querySelector(".kbrowser")`)
	return href
}

// Every block of every product, read from the schema: no input drawn on its
// pages leads to its own table page, and the old address (a link kept from
// before) draws no grid and writes nothing.
func TestBlocksHaveNoTablePage(t *testing.T) {
	for _, line := range []string{"preneed", "wl", "term", "endowment", "spia", "fda", "fia", "ul", "ulsg", "iul", "iswl"} {
		t.Run(line, func(t *testing.T) {
			e := newEnvWith(t, featuresProjection)
			e.open("/product/" + line + "/mortality")
			e.wait(`!!document.querySelector(".kpage[data-section=mortality]")`)
			had := e.act427Files()
			var blocks []string
			e.js(`import("./api.js").then(async ({ api }) => (await api.schema()).kinds.liability.fields.filter((f) => f.no_table_page).map((f) => f.key))`, &blocks)
			if len(blocks) < 20 {
				t.Fatalf("the schema marks %d blocks: %v", len(blocks), blocks)
			}
			var offered []string
			e.js(`import("./kit.js").then(({ tablePages }) => `+jsString(strings.Join(blocks, " "))+`.split(" ").filter((k) => tablePages.href(k) || tablePages.href(k, "?new=1")))`, &offered)
			if len(offered) > 0 {
				t.Errorf("table pages offered for whole blocks: %v", offered)
			}
			var page string
			e.js(`import("./kit.js").then(({ tablePages }) => tablePages.href("mortality.table"))`, &page)
			if !strings.HasSuffix(page, "/table:mortality.table") {
				t.Errorf("a table of its own has lost its page: %q", page)
			}
			for _, k := range blocks {
				for _, q := range []string{"", "?new=1"} {
					e.js(`(location.hash = `+jsString("#/product/"+line+"/mortality/table:"+k+q)+`, true)`, nil)
					e.quietPage()
					if e.has("[data-table-page-of]") {
						t.Errorf("table:%s%s draws a grid for the whole block", k, q)
					}
				}
			}
			if ch := e.act427Changed(had); len(ch) > 0 {
				t.Errorf("wrote %v", ch)
			}
			e.noErrors("blocks on " + line)
		})
	}
}

// The Tables page opens the full table of a file a part of a block names: the
// improvement's scale on its own page, a rider's rates on the riders' page of
// that file, where a saved cell changes the file and never the riders.
func TestBlockPartFileFromTablesPage(t *testing.T) {
	e := newItemSrcEnv(t)
	hrefOf := func(file, words string) string {
		var href string
		e.js(`import("./api.js").then(async ({ api }) => ((await api.tableGrid(`+jsString(file)+`)).used_by || []).filter((u) => u.table_href && u.words.startsWith(`+jsString(words)+`)).map((u) => u.table_href)[0] || "")`, &href)
		return href
	}
	e.open("/product/rterm/riders")
	scale := filepath.Join(filepath.Dir(e.td), "tables", "USA_Improvements", "scale_g2_anb.csv")
	if href := hrefOf(scale, "fia "); !strings.HasSuffix(href, "/mortality/table:mortality.improvement.scale") {
		t.Errorf("the scale's full table opens at %q", href)
	}
	const riders = "riders_term.yaml"
	m := regexp.MustCompile(`premium_per_1000: \{table: (\S+?\.csv)`).FindStringSubmatch(e.readFile(riders))
	if m == nil {
		t.Fatal("the fixture's riders name no premium table")
	}
	file := filepath.Join(e.td, m[1])
	href := hrefOf(file, "rterm ")
	if !strings.HasSuffix(href, "/table:riders") {
		t.Fatalf("a rider's full table opens at %q", href)
	}
	was, table := e.readFile(riders), e.readFile(m[1])
	e.open(strings.TrimPrefix(href, "#") + "?file=" + url.QueryEscape(file))
	cell := "[data-table-page-of=riders] input[data-row='0'][data-col='0']"
	e.wait(`!!document.querySelector(` + jsString(cell) + `)`)
	if e.has("[data-table-page-of=riders] [data-table-pick]") {
		t.Error("the riders' page of a file offers another table for all the riders")
	}
	e.typeIn(cell, "0.0123")
	if msg := e.isSave(); msg != "" {
		t.Fatalf("Save: %s", msg)
	}
	if e.readFile(riders) != was {
		t.Errorf("saving a rider's table changed the riders:\n%s", e.readFile(riders))
	}
	if got := e.readFile(m[1]); got == table || !strings.Contains(got, "0.0123") {
		t.Error("the cell typed is not in the rider's table")
	}
	e.act427Numbers("rterm", riders, riders)
	e.noErrors("a rider's table from the Tables page")
}
