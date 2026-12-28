//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ACT-358: the pages that had their own copy of picker.js relTo write a
// picked file as the shared helper does: relative inside the model's
// folder, and by a path that is still that file's outside it, a folder
// whose name begins with the model folder's included. Each is saved from
// its page and read from disk. The Windows forms of a path are TestRelTo's;
// nothing here runs on Windows.
func TestPagePathsThroughSharedHelper(t *testing.T) {
	for _, p := range []struct {
		name, src, file, key string
		pick                 func(e *env, path string)
		text, projection     string // of the file picked; of the model
	}{
		{"a table's page (tablepage.js)", "", "liability_assumptions_term.yaml", "from_table", func(e *env, path string) {
			e.open("/product/term/lapse/table:lapse.rates_by_policy_year")
			e.wait(`!!document.querySelector("#main [data-table-file] [data-table-pick]")`)
			e.clickSel("#main [data-table-file] [data-table-pick]")
			e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
			e.clickSel(".kbrowser [data-browser-browse]")
			e.pickPath(path)
			e.wait(`document.querySelector("[data-table-name]")?.textContent === ` + jsString(filepath.Base(path)))
			var saved bool
			if e.js(saveClick, &saved); !saved {
				t.Errorf("%s: not saved: %s", path, e.banners())
			}
		}, "", ""},
		{"the legacy statutory settings file (reserverows.js)", "us_stat/fixture_basis.yaml", "e2e_projection.yaml", "statutory_basis", func(e *env, path string) {
			e.open("/product/fda/valuation")
			e.wait(`!!document.querySelector("#statutory-basis [data-browse]")`)
			e.clickSel(`#statutory-basis [data-browse="statutory_basis"]`)
			e.pickPath(path)
			e.wait(`document.querySelector("#statutory-basis [data-file-name]").textContent === ` + jsString(filepath.Base(path)))
			e.save()
		}, "", ""},
		{"the in-force file (policies.js)", "modelpoints_term.csv", "e2e_projection.yaml", "inforce", func(e *env, path string) {
			e.chooseInforce("term", path)
		}, "", ""},
		// A file with no headings to match and a line with no format: the
		// page writes the file itself, not the attach's answer.
		{"an in-force file with no headings (product.js)", "", "e2e_projection.yaml", "inforce", func(e *env, path string) {
			e.open("/product/term/policies/inforce")
			e.wait(`!!document.getElementById("inforce-file")`)
			e.quietPage()
			e.clickSel("#inforce-file")
			e.pickPath(path)
		}, "1,2,3\n4,5,6\n", strings.Replace(e2eProjection, "inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, ", "inforce: modelpoints_term.csv, ", 1)},
	} {
		t.Run(p.name, func(t *testing.T) {
			if p.projection == "" {
				p.projection = e2eProjection
			}
			e := newEnvWith(t, p.projection)
			fresh, text, ext := e.readFile(p.file), "policy_year,rate\n1,0.05\n2,0.04\n", ".csv"
			if p.src != "" {
				text, ext = e.readFile(p.src), filepath.Ext(p.src)
			}
			written := regexp.MustCompile(`\b` + p.key + `: ([^\s,}]*act358` + regexp.QuoteMeta(ext) + `)`)
			if p.text != "" {
				text = p.text
			}
			for _, c := range []struct{ name, path, want string }{
				{"subfolder", filepath.Join(e.td, "sub", "act358"+ext), "sub/act358" + ext},
				{"the model's folder", filepath.Join(e.td, "act358"+ext), "act358" + ext},
				{"sibling whose name begins with the folder's", filepath.Join(e.td+"2", "act358"+ext), ""},
				{"parent's tables", filepath.Join(filepath.Dir(e.td), "tables", "act358"+ext), ""},
			} {
				writeTo(t, filepath.Join(e.td, p.file), fresh)
				if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
					t.Fatal(err)
				}
				writeTo(t, c.path, text)
				e.open("/home")
				e.reload()
				p.pick(e, c.path)
				waitFor(t, func() bool { return written.MatchString(e.readFile(p.file)) })
				got := written.FindStringSubmatch(e.readFile(p.file))[1]
				if p.key == "from_table" && c.want == "" { // a table is copied into the model (ACT-378)
					act378Same(t, c.name, e.td, got, c.path, text, "tables/act358"+ext)
					continue
				}
				act355Same(t, c.name, e.td, got, c.path, c.want)
				if to := yamlx.Rel(filepath.Join(e.td, p.file), got); to != c.path {
					t.Errorf("%s: the loader reads %s, not %s", c.name, to, c.path)
				}
			}
			e.noErrors(p.name)
		})
	}
}

// The same on a strategy's page (strategies.js): the file of what it buys,
// from the strategy's own folder.
func TestStrategyUniversePath(t *testing.T) {
	e := newALMEnv(t)
	e.open("/assets/strategies")
	e.wait(`!!document.getElementById("new-strategy")`)
	e.clickSel("#new-strategy")
	e.wait(`!!document.getElementById("strategy-name")`)
	e.typeIn("#strategy-name", "core")
	e.dialogNext("Kind")
	e.wait(`location.hash === "#/strategy/core" && !!document.getElementById("universe-choose")`)
	dir := filepath.Join(e.td, "strategies")
	fresh := e.readFile("strategies/core.yaml")
	for _, c := range []struct{ path, want string }{
		{filepath.Join(dir, "sub", "act358a.csv"), "sub/act358a.csv"},
		{filepath.Join(dir, "act358b.csv"), "act358b.csv"},
		{filepath.Join(dir+"2", "act358c.csv"), "../strategies2/act358c.csv"},
	} {
		if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTo(t, c.path, "name,term_years,frequency,rating,spread\nust_5y,5,2,AAA,0.002\n")
		writeTo(t, filepath.Join(dir, "core.yaml"), fresh)
		e.open("/home")
		e.reload()
		e.open("/strategy/core")
		e.wait(`!!document.getElementById("advanced-toggle")`)
		e.js(`document.getElementById("universe-choose")?.offsetParent || document.getElementById("advanced-toggle").click()`, nil)
		e.wait(`!!document.getElementById("universe-choose")?.offsetParent`)
		e.clickSel("#universe-choose")
		e.pickPath(c.path)
		e.save() // the file is written; that the strategy has no mix yet is said beside it
		written := regexp.MustCompile(`\bfile: ([^\s,}]*` + regexp.QuoteMeta(filepath.Base(c.path)) + `)`)
		waitFor(t, func() bool { return written.MatchString(e.readFile("strategies/core.yaml")) })
		got := written.FindStringSubmatch(e.readFile("strategies/core.yaml"))
		act355Same(t, filepath.Base(c.path), dir, got[1], c.path, c.want)
	}
	e.noErrors("strategy")
}
