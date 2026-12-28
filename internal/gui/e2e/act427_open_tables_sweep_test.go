//go:build e2e && sweep

package e2e

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every table of the fixtures' models, by every place the Tables page and its
// Used by lead to, and by the arrow of every input that names one; and every
// shipped table under the input it is for. Each opens on its grid, and one cell
// typed and saved is in a file: none opens with no grid, or says Saved with
// nothing written (ACT-427). A table the page shows read only says why.
// ACT427_REPORT names a file (.features, .items) for what each did.
func TestEveryTableOpensAndSaves(t *testing.T) {
	shipped := map[string]string{ // a shipped folder's input, on FDA's page
		"USA_Mortality": "mortality/table:mortality.table", "USA_Improvements": "mortality/table:mortality.improvement.scale", "USA_Lapse": "lapse/table:lapse.rates_by_policy_year",
	}
	for _, m := range []struct {
		name                   string
		open                   func(*testing.T) *env
		tables, places, arrows int // just under what the walk found on 2026-12-24
	}{
		{"features", func(t *testing.T) *env { return newEnvWith(t, featuresProjection) }, 550, 46, 80},
		{"items", newItemSrcEnv, 550, 22, 80},
	} {
		t.Run(m.name, func(t *testing.T) {
			open := m.open
			var report []string
			shippedOnly := map[string]bool{} // a shipped table under an input no model gives it to
			var e *env
			var root string
			var had map[string]string
			files := func() map[string]string { return moreFiles(root) }
			// (A browser lives four minutes: a new one every so many steps, in a
			// folder of its own, which the routes name as here.)
			const here = "{here}"
			fresh := func() {
				e = open(t)
				root = filepath.Dir(e.td)
				e.open("/projection")
				had = files()
			}
			fresh()
			var routes []string
			add := func(r string) {
				if r = strings.ReplaceAll(strings.TrimPrefix(r, "#"), url.QueryEscape(root), here); !slices.Contains(routes, r) {
					routes = append(routes, r)
				}
			}
			var csvs []string
			for p := range had {
				if strings.HasSuffix(p, ".csv") {
					csvs = append(csvs, p)
				}
			}
			slices.Sort(csvs)
			for _, p := range csvs {
				abs := filepath.Join(root, p)
				var hrefs []string
				e.js(`import("./api.js").then(async ({ api }) => ((await api.tableGrid(`+jsString(abs)+`)).used_by || []).map((u) => u.table_href || "").filter(Boolean))`, &hrefs)
				for _, h := range hrefs {
					add(h + "?file=" + url.QueryEscape(abs))
				}
				for dir, at := range shipped {
					if m.name == "features" && strings.Contains(filepath.ToSlash(p), "tables/"+dir+"/") {
						r := "/product/fda/" + at + "?file=" + url.QueryEscape(abs)
						shippedOnly[strings.ReplaceAll(r, url.QueryEscape(root), here)] = true
						add(r)
					}
				}
			}
			byFile := len(routes)
			// The arrows, on every page of every product.
			var todo []string
			for _, m := range regexp.MustCompile(`\{name: (\w+), product:`).FindAllStringSubmatch(e.readFile("e2e_projection.yaml"), -1) {
				todo = append(todo, "/product/"+m[1]+"/mortality")
			}
			seen := map[string]bool{}
			for i := 0; i < len(todo); i++ {
				page := todo[i]
				if seen[page] || !strings.HasPrefix(page, "/product/") || strings.Contains(page, "table:") {
					continue
				}
				if seen[page] = true; len(seen)%80 == 0 {
					fresh()
				}
				e.walkRoute(page)
				e.quietPage()
				var links, arrows []string
				e.js(`[...new Set([...document.querySelectorAll('#rail a[href^="#/product/"], #main a[href^="#/product/"]')].map((a) => a.getAttribute("href").slice(1).split("?")[0]))]`, &links)
				todo = append(todo, links...)
				e.js(`[...document.querySelectorAll("#main a[data-table-page], #main a[data-table-open]")].map((a) => a.getAttribute("href") || "").filter((h) => h.startsWith("#"))`, &arrows)
				for _, a := range arrows {
					add(a)
				}
			}
			t.Logf("%d tables, %d places of them, %d pages, %d arrows more", len(csvs), byFile, len(seen), len(routes)-byFile)
			if len(csvs) < m.tables || byFile < m.places || len(routes)-byFile < m.arrows {
				t.Errorf("the walk is too short: %d tables, %d places, %d arrows", len(csvs), byFile, len(routes)-byFile)
			}
			for i, r := range routes {
				if i%20 == 0 {
					fresh()
				}
				did := e.openAndSave427(strings.ReplaceAll(r, here, url.QueryEscape(root)), root, had, files)
				report = append(report, m.name+" | "+r+" | "+did)
				if !strings.HasPrefix(did, "saved") && !strings.HasPrefix(did, "read only, said") && !(strings.HasPrefix(did, "not read, said") && i < byFile && shippedOnly[r]) {
					t.Errorf("%s: %s", r, did)
				}
			}
			if p := os.Getenv("ACT427_REPORT"); p != "" {
				os.WriteFile(p+"."+m.name, []byte(strings.Join(report, "\n")+"\n"), 0o644)
			}
			e.noErrors(m.name)
		})
	}
}

// openAndSave427 opens a table page, types one cell and saves; the files are
// put back after.
func (e *env) openAndSave427(route, root string, had map[string]string, files func() map[string]string) string {
	e.t.Helper()
	e.walkRoute(route)
	e.quietPage()
	var s struct {
		Page, Grid, ReadOnly, Base bool
		Err, Was, Sel, Why         string
	}
	e.js(`(async () => {
		for (let i = 0; i < 150 && !document.querySelector(".ktablepage table.tsheet, .ktablepage [data-table-err]"); i++) await new Promise((r) => setTimeout(r, 20));
		const p = document.querySelector(".ktablepage");
		const all = () => p ? [...p.querySelectorAll("table.tsheet input[data-row][data-col]:not([data-index-cell])")].filter((x) => x.getClientRects().length) : [];
		// (A plan's own list can be empty, []: the values are under Any other.)
		if (p && !all().length) [...p.querySelectorAll("[data-values-switch] input, [data-values-switch] button")].at(-1)?.click();
		const cells = all(), cell = cells.find((x) => x.value !== "") || cells[0];
		return { Page: !!p, Grid: !!cell, ReadOnly: !!p && "readOnly" in p.dataset, Base: !!p && "sensBase" in p.dataset, Err: p?.querySelector("[data-table-err]")?.textContent || "", Was: cell?.value || "",
			Why: p?.querySelector("[data-read-only]")?.textContent || "", Sel: cell ? "[data-row='" + cell.dataset.row + "'][data-col='" + cell.dataset.col + "']" : "" };
	})()`, &s)
	switch {
	case !s.Page:
		return "NO TABLE PAGE"
	case s.Err != "":
		if msg := e.isSave(); !strings.Contains(msg+e.banners(), "Nothing to save") {
			return "NOT READ, AND SAVE SAYS " + msg
		}
		return "not read, said: " + s.Err
	case !s.Grid:
		return "NO GRID"
	case s.ReadOnly:
		if s.Why == "" && !s.Base {
			return "READ ONLY, NOT SAID"
		}
		return "read only, said: " + s.Why
	}
	v := "0.02"
	if s.Was == v {
		v = "0.03"
	}
	if strings.HasPrefix(s.Was, "1") || len(s.Was) > 1 && !strings.Contains(s.Was, ".") {
		v = "2"
	}
	e.typeIn(".ktablepage table.tsheet input"+s.Sel+":not([data-index-cell])", v)
	msg := e.isSave()
	if msg != "" { // (a share)
		e.typeIn(".ktablepage table.tsheet input"+s.Sel+":not([data-index-cell])", "0.5")
		msg = e.isSave()
	}
	now := files()
	var wrote []string
	for p, text := range now {
		if had[p] != text {
			wrote = append(wrote, filepath.Base(p))
			if old, ok := had[p]; ok {
				os.WriteFile(filepath.Join(root, p), []byte(old), 0o644)
			} else {
				os.Remove(filepath.Join(root, p))
			}
		}
	}
	e.js(`import("./shell.js").then((m) => { m.shell.setDirty(false); return true; })`, nil)
	e.walkRoute("/projection")
	e.reload()
	switch {
	case msg != "" && len(wrote) == 0:
		return fmt.Sprintf("REFUSED %s for %s: %.200s", v, s.Was, msg)
	case len(wrote) == 0:
		return "SAID SAVED, NOTHING WRITTEN"
	}
	slices.Sort(wrote)
	return "saved in " + strings.Join(wrote, ", ")
}
