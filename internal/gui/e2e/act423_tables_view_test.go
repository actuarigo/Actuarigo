//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// act423Loads are the liability files under dir naming the table file, each
// with its loader's error ("" for none).
func act423Loads(t *testing.T, dir, file string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".yaml" {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil || !strings.Contains(string(raw), filepath.Base(file)) || !strings.Contains(string(raw), "mortality:") {
			return err
		}
		out[p] = ""
		if _, err := assumptions.LoadBasis(p); err != nil {
			lines := strings.Split(err.Error(), "\n") // in no fixed order
			slices.Sort(lines)
			out[p] = strings.Join(lines, "\n")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func act423JSON(xs []string) string {
	raw, _ := json.Marshal(xs)
	return string(raw)
}

// act423Bumped is a number's text with its last digit changed.
func act423Bumped(s string) string {
	if !strings.Contains(s, ".") {
		return s + ".01"
	}
	last := s[len(s)-1]
	if last == '9' {
		return s[:len(s)-1] + "8"
	}
	return s[:len(s)-1] + string(last+1)
}

// ACT-423: a table saved from the Tables view got header lines it did not
// have, among them "units: rate" for a premium per 1,000, and the products
// reading it no longer loaded. Every table of the test model and of the
// starter: saved untouched its file is the same, and with one cell changed
// only that cell's line is. Every table the server gives a page is walked:
// one that cannot be opened or typed in fails.
func TestTablesViewWritesOnlyTheCell(t *testing.T) {
	models := map[string]func(t *testing.T) (*env, string){
		"the test model": func(t *testing.T) (*env, string) { e := newEnv(t); return e, e.td },
		"the starter":    func(t *testing.T) (*env, string) { return starterEnv(t, nil) },
	}
	for name, open := range models {
		t.Run(name, func(t *testing.T) {
			e, dir := open(t)
			e.open("/liabilities/tables")
			var files []string
			e.js(`(async () => { const { api } = await import("./api.js"); const r = await api.tables({ view: "1" }); return r.places.find((p) => p.id === "model").tables.filter((x) => !x.missing).map((x) => x.path); })()`, &files)
			if len(files) == 0 {
				t.Fatal("no tables")
			}
			var pages []string
			e.js(`(async () => { const { api } = await import("./api.js"); const out = []; for (const f of `+act423JSON(files)+`) { const g = await api.tableGrid(f, ""); if ((g.used_by || []).some((u) => u.table_href)) out.push(f); } return out; })()`, &pages)
			if len(pages) < 10 { // 10 in the test model and 12 in the starter when written
				t.Errorf("only %d of %d tables have a page", len(pages), len(files))
			}
			var walked []string
			for _, file := range files {
				before := string(mustRead(t, file))
				loads := act423Loads(t, dir, file)
				e.open("/home")
				e.open("/liabilities/tables")
				e.browserShow("model", file)
				var how string
				e.js(`(async () => { for (let i = 0; i < 40; i++) { const b = document.querySelector(".kbrowser [data-browser-open]"); if (b && !b.disabled) { b.click(); return "open"; } await new Promise((r) => setTimeout(r, 50)); } return "no page"; })()`, &how)
				var cell string
				mark := func() {
					e.js(`(async () => { for (let i = 0; i < 100; i++) { const p = document.querySelector("[data-table-page-of]"); const c = p && [...p.querySelectorAll("input[data-row][data-col]:not([data-index-cell]):not([readonly]):not([disabled])")].find((x) => /^-?\d/.test(x.value)); if (c) { c.setAttribute("data-act423", ""); return c.value; } if (p && i > 40) return ""; await new Promise((r) => setTimeout(r, 50)); } return ""; })()`, &cell)
				}
				if how == "open" {
					mark()
				}
				if cell == "" {
					if slices.Contains(pages, file) {
						t.Errorf("%s has a page and no cell of it was found to type in (%s)", file, how)
					}
					t.Logf("not edited there: %s (%s)", filepath.Base(file), how)
					continue
				}
				walked = append(walked, file)
				e.js(saveClick, new(bool)) // answers once the save has ended
				if got := string(mustRead(t, file)); got != before {
					t.Errorf("%s saved untouched changed", file)
				}
				mark() // the page is drawn again after a save
				e.act350Type("[data-act423]", act423Bumped(cell))
				var saved bool
				e.js(saveClick, &saved)
				got := string(mustRead(t, file))
				was, now := strings.Split(before, "\n"), strings.Split(got, "\n")
				var changed []string
				for i := range now {
					if i >= len(was) || was[i] != now[i] {
						changed = append(changed, now[i])
					}
				}
				if len(was) != len(now) || len(changed) != 1 || !strings.Contains(changed[0], act423Bumped(cell)) {
					t.Errorf("%s: %s typed over %s (saved %v): %d lines, were %d, changed:\n%.600s", file, act423Bumped(cell), cell, saved, len(now), len(was), strings.Join(changed, "\n"))
				}
				for p, err := range act423Loads(t, dir, file) {
					if err != loads[p] {
						t.Errorf("%s edited, %s: %q, before %q", filepath.Base(file), filepath.Base(p), err, loads[p])
					}
				}
				e.js(`(window.onbeforeunload = null, true)`, nil)
				writeTo(t, file, before)
				e.reload()
			}
			if len(walked) != len(pages) {
				t.Errorf("%d tables edited, %d have a page", len(walked), len(pages))
			}
			if name == "the test model" && !slices.ContainsFunc(walked, func(f string) bool { return filepath.Base(f) == "ulsg_min_prem.csv" }) {
				t.Error("ulsg_min_prem.csv, the table that stopped loading, was not edited")
			}
			t.Logf("%d of %d tables edited", len(walked), len(files))
		})
	}
}
