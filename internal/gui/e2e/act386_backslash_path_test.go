//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/backslash"
)

// ACT-386: a product's file naming its table with \, as 0.3.0 saved it on
// Windows, opens on the table's own page with the table's values, and
// opening it writes nothing.
func TestBackslashTablePathOpens(t *testing.T) {
	e := newEnvWith(t, e2eProjection)
	const file = "liability_assumptions_term.yaml"
	if err := os.MkdirAll(filepath.Join(e.td, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTo(t, filepath.Join(e.td, "sub", "act386.csv"), "policy_year,rate\n1,0.0123\n2,0.0456\n")
	text := e.readFile(file)
	const rule = "\n    - {plan: T10, value: [0.10, 0.08, 0.06, 0.05]}\n    - {value: [0.08, 0.06, 0.05, 0.04, 0.035, 0.03]}"
	if !strings.Contains(text, rule) {
		t.Fatalf("%s has no lapse rule to replace", file)
	}
	text = strings.Replace(text, rule, "\n      {from_table: sub\\act386.csv}", 1)
	writeTo(t, filepath.Join(e.td, file), text)
	e.open("/home")
	e.reload()
	e.open("/product/term/lapse/table:lapse.rates_by_policy_year")
	e.wait(`document.querySelector("[data-table-name]")?.textContent === "act386.csv"`)
	e.wait(`/1\.23|0\.0123/.test([...document.querySelectorAll(".kgridbox input, .kgridbox td")].map((x) => x.value || x.textContent).join(" "))`)
	if got := e.readFile(file); got != text {
		t.Errorf("opening the page changed the file:\n%s", got)
	}
	e.noErrors("a table named with a backslash")
}

// ACT-386: the starter model with every relative path written with \, as
// one moved from Windows, opens on its Policies, Holdings, Scenarios and
// valuation pages as the model written with / does: the same page, no
// error, nothing written.
func TestBackslashStarterPagesOpen(t *testing.T) {
	routes := []string{"/home", "/liabilities/inforce", "/product/us_term/policies/inforce", "/product/us_term/reinsurance", "/assets/holdings", "/portfolio/p_us_wl", "/economics/sets", "/valuation/us_stat/scenarios", "/valuation/bermuda_ebs/scenarios"}
	// words are each page's text once it stops changing. A path the page
	// shows is as its file writes it.
	words := func(change func(config string)) map[string]string {
		e, config := starterEnv(t, change)
		before := map[string]string{}
		each := func(f func(rel, text string)) {
			err := filepath.WalkDir(config, func(p string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() || filepath.Ext(p) != ".yaml" {
					return err
				}
				raw, err := os.ReadFile(p)
				f(p, string(raw))
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		each(func(p, text string) { before[p] = text })
		out := map[string]string{}
		for _, r := range routes {
			e.open(r)
			last, same := "", 0
			for i := 0; same < 8 && i < 200; i++ {
				var now string
				e.js(`document.querySelector("main")?.innerText || ""`, &now)
				if now == last && len(now) > 40 && !strings.Contains(now, "Loading") {
					same++
				} else {
					last, same = now, 0
				}
				time.Sleep(100 * time.Millisecond)
			}
			if same < 8 {
				t.Errorf("%s does not settle:\n%.400s", r, last)
			}
			if strings.Contains(last, "can't be found") || strings.Contains(last, "cannot be found") {
				t.Errorf("%s misses a file:\n%.800s", r, last)
			}
			out[r] = strings.ReplaceAll(strings.ReplaceAll(last, config, "CONFIG"), `\`, "/")
			e.noErrors(r)
		}
		each(func(p, text string) {
			if was, ok := before[p]; ok && was != text { // the store's own files are new
				t.Errorf("opening the pages changed %s", p)
			}
		})
		return out
	}
	want := words(nil)
	got := words(func(config string) {
		if n, err := backslash.Rewrite(config, backslash.Options{}); err != nil || n < 80 {
			t.Fatalf("%d paths written with \\, %v", n, err)
		}
	})
	for _, r := range routes {
		if got[r] != want[r] {
			g, w := strings.Split(got[r], "\n"), strings.Split(want[r], "\n")
			for i := range g {
				if i >= len(w) || g[i] != w[i] {
					t.Errorf("%s line %d: %q, want %q", r, i+1, g[i], w[min(i, len(w)-1)])
					break
				}
			}
		}
	}
}
