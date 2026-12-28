//go:build e2e

package e2e

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// act355Page is a page with a table pick: the file it saves, a change to
// the fixture before it opens, how the field is reached once it is open,
// and the row of the field.
type act355Page struct {
	name, line, route, file string
	setUp                   func(t *testing.T, e *env)
	reach                   func(e *env)
	sel                     string
	// pick picks the table at path when the row's menu does not (nil: it does).
	pick  func(e *env, path string)
	table string // the table picked, of values the field takes
}

const (
	act355BySex  = "sex,value\nM,0.05\nF,0.06\n"
	act355ByYear = "policy_year,rate\n1,0.02\n2,0.03\n"
	act355COI    = "[data-table-std='universal_life.coi.table']"
)

// act355Projection is the tests' projection with a line that has loans.
const act355Projection = e2eProjection + "  - {name: act355_loans, product: whole_life, inforce: modelpoints_wl_loans.csv, inforce_layout: inforce/act355_loans.yaml, assumptions: wl_loans.yaml}\n"

// act355Pages has a page of each module that writes a picked table's path.
var act355Pages = []act355Page{
	{name: "loan rate (loans.js)", line: "act355_loans", route: "/product/act355_loans/loans", file: "wl_loans.yaml", sel: "[data-loan-rate]", table: act355BySex,
		setUp: func(t *testing.T, e *env) {
			// The loans fixture's format without its loan_rate column: the
			// rate is the product's.
			format := e.readFile("inforce/actuarigo_loans.yaml")
			writeTo(t, filepath.Join(e.td, "inforce", "act355_loans.yaml"), regexp.MustCompile(`(?m)^  loan_rate:.*\n`).ReplaceAllString(format, ""))
			writeTo(t, filepath.Join(e.td, "wl_loans.yaml"), e.readFile("wl_loans.yaml")+"\ncash_values: {pct_of_face: {by_policy_year: [0.5]}}\n")
		}},
	{name: "income rider by age (incomeriders.js)", line: "fia", route: "/product/fia/riders/0", file: "liability_assumptions_fia.yaml", sel: ".kincome [data-row='withdrawal_pct_by_age']", table: "attained_age,value\n50,0.04\n65,0.05\n",
		setUp: func(t *testing.T, e *env) {
			writeTo(t, filepath.Join(e.td, "liability_assumptions_fia.yaml"), strings.Replace(e.readFile("liability_assumptions_fia.yaml"), "  contract:\n", "  contract:\n    glwb:\n      withdrawal_pct_by_age: [{age: 65, value: 0.05}]\n", 1))
		}},
	{name: "current credited rate (crediting.js)", line: "fda", route: "/product/fda/crediting", file: "liability_assumptions_fda.yaml", sel: `[data-crediting="account_value.crediting"] [data-part="stub"]`, table: act355BySex},
	{name: "guaranteed minimum rate (widgets.js leafSource)", line: "fda", route: "/product/fda/crediting", file: "liability_assumptions_fda.yaml", sel: `[data-crediting="account_value.crediting"] [data-part="floor"]`, table: "sex,value\nM,0.01\nF,0.012\n"},
	{name: "scheduled premium (premiums.js)", line: "term", route: "/product/term/premiums", file: "liability_assumptions_term.yaml", sel: "[data-scheduled-premium]", table: act355ByYear,
		reach: func(e *env) {
			e.wait(`!!document.querySelector('` + premiumSource + ` [role=radiogroup]')`)
			e.segIn(premiumSource, "The premium comes from", "Share of face")
			e.wait(`!!document.querySelector("[data-scheduled-premium='fixed_pct'] .num[data-source=value] input")`)
		}},
	{name: "in-force field (inforcemap.js)", line: "ul", route: "/product/ul/balances", file: "inforce/actuarigo_ul.yaml", sel: `[data-inforce-key="face"]`, table: "sex,value\nM,100000\nF,120000\n"},
	{name: "table by code (tablesource.js)", line: "ul", route: "/product/ul/charges", file: "liability_assumptions_ul.yaml", sel: act355COI, table: "",
		setUp: func(t *testing.T, e *env) {
			lay := filepath.Join("inforce", "actuarigo_ul.yaml")
			writeTo(t, filepath.Join(e.td, lay), e.readFile(lay)+"\nattributes:\n  coi_class: {column: db_option}\n")
		},
		pick: func(e *env, path string) {
			e.srcPick(act355COI, "inforce:db_option")
			e.wait(`!!document.querySelector("dialog [data-code-row] button")`)
			e.js(`(document.querySelector("dialog [data-code-default]").value = "ul_coi_select_ultimate.csv", true)`, nil)
			for i := 0; e.has(`dialog [data-code-row]:nth-child(` + itoa(i+1) + `)`); i++ {
				row := `dialog [data-code-row]:nth-child(` + itoa(i+1) + `)`
				e.clickSel(row + " button")
				e.act355PickPath(path)
				e.wait(`document.querySelector("` + row + ` [data-code-table]").value.includes("act355")`)
			}
			e.js(`([...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Use these").click(), true)`, nil)
		}},
	{name: "varied rate (varies.js)", line: "endowment", route: "/product/endowment/commissions/0", file: "liability_assumptions_endowment.yaml", sel: `.kcostitem [data-row="to_policy_year"]`, table: "sex,value\nM,2\nF,3\n"},
}

// act355PickPath is pickPath in the file browser on top of another dialog.
func (e *env) act355PickPath(path string) {
	e.t.Helper()
	e.wait(`!!document.querySelector('dialog input[aria-label="Go to a folder or file"]')`)
	var ok bool
	e.js(`(async () => {
		const box = document.querySelector('dialog input[aria-label="Go to a folder or file"]'), dlg = box.closest("dialog");
		for (let i = 0; i < 20; i++) {
			box.value = `+jsString(path)+`;
			[...dlg.querySelectorAll("button")].find((b) => b.textContent === "Go").click();
			await new Promise((r) => setTimeout(r, 300));
			if (dlg.querySelector('.entry.sel[data-name=`+jsString(filepath.Base(path))+`]')) { dlg.querySelector(".dfoot .primary").click(); return true; }
		}
		return false; })()`, &ok)
	if !ok {
		e.t.Fatalf("could not pick %s", path)
	}
}

// act355Written are the paths a file gives the picked table.
var act355Written = regexp.MustCompile(`[^\s{}\[\]:,"']*act355(_\d+)?\.csv`)

// ACT-355, ACT-378: a table picked inside the model is saved by its path
// from the file that names it. One picked outside (a folder beside the
// model's whose name begins with the model folder's, once written
// "2/act355.csv"; an unrelated folder; the parent) is copied into the
// model's tables folder and saved by the copy's path: the same table again
// reads the same copy, another of the same name a copy of its own. The
// file at the wrong path is another table, never read.
func TestPickedTablePathIsThePickedFile(t *testing.T) {
	for _, p := range act355Pages {
		t.Run(p.name, func(t *testing.T) {
			e := newEnvWith(t, act355Projection)
			if p.setUp != nil {
				p.setUp(t, e)
			}
			table := p.table
			if table == "" {
				table = e.readFile("ul_coi_select_ultimate.csv")
			}
			model := filepath.Dir(filepath.Join(e.td, p.file)) // the folder the file's paths start from
			fresh := e.readFile(p.file)
			// Another table where the wrong path led: read without a word.
			if err := os.MkdirAll(filepath.Join(model, "2"), 0o755); err != nil {
				t.Fatal(err)
			}
			writeTo(t, filepath.Join(model, "2", "act355.csv"), table)
			up := "" // the model's folder from the file's
			if model != filepath.Clean(e.td) {
				up = "../"
			}
			for _, c := range []struct{ name, path, want, text string }{
				{"sibling whose name begins with the model folder's", filepath.Clean(e.td) + "2/act355.csv", up + "tables/act355.csv", table},
				{"unrelated folder, the same table", filepath.Join(filepath.Dir(e.td), "elsewhere", "act355.csv"), up + "tables/act355.csv", table},
				{"parent folder, another table of the name", filepath.Join(filepath.Dir(e.td), "act355.csv"), up + "tables/act355_2.csv", table + "\n"},
				{"subfolder", filepath.Join(model, "sub", "act355.csv"), "sub/act355.csv", table},
				{"the file's own folder", filepath.Join(model, "act355.csv"), "act355.csv", table},
			} {
				writeTo(t, filepath.Join(e.td, p.file), fresh)
				if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
					t.Fatal(err)
				}
				writeTo(t, c.path, c.text)
				e.open("/home")
				e.reload()
				e.open(p.route)
				if p.reach != nil {
					p.reach(e)
				}
				if p.pick != nil {
					p.pick(e, c.path)
				} else {
					e.act355Pick(p.sel, c.path)
				}
				if strings.HasPrefix(p.file, "inforce/") { // written at once
					waitFor(t, func() bool { return act355Written.MatchString(e.readFile(p.file)) })
				} else {
					e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
					var saved bool
					if e.js(saveClick, &saved); !saved {
						t.Errorf("%s: not saved: %s", c.name, e.banners())
					}
				}
				got := act355Written.FindAllString(e.readFile(p.file), -1)
				if len(got) == 0 {
					t.Errorf("%s: the table is not in %s:\n%s", c.name, p.file, e.readFile(p.file))
					continue
				}
				for _, x := range got {
					act378Same(t, c.name, model, x, c.path, c.text, c.want)
				}
				if err := e.act355Run(p.line); err != nil {
					t.Errorf("%s: the run: %v", c.name, err)
				}
			}
			e.noErrors(p.name)
		})
	}
}

// (For a file that is not copied into the model: ACT-358's in-force and settings files.)
// act355Same checks that the path written in a file of the folder dir is
// the picked file's, as the loaders read it, and written as want ("": any
// way).
func act355Same(t *testing.T, name, dir, written, picked, want string) {
	t.Helper()
	t.Logf("%s: written %s", name, written)
	if to := yamlx.Resolve(dir, filepath.FromSlash(written)); to != filepath.Clean(picked) {
		t.Errorf("%s: %s is written as %q, which is %s", name, picked, written, to)
	}
	if want != "" && written != want {
		t.Errorf("%s: written %q, want %q", name, written, want)
	}
}

// act378Same checks that the path written in a file of the folder dir is
// want, and that the file there, as the loaders read it, holds the picked
// file's text, the picked file left as it was.
func act378Same(t *testing.T, name, dir, written, picked, text, want string) {
	t.Helper()
	t.Logf("%s: written %s", name, written)
	for _, p := range []string{yamlx.Resolve(dir, filepath.FromSlash(written)), picked} {
		if raw, err := os.ReadFile(p); err != nil || string(raw) != text {
			t.Errorf("%s: %s is written as %q, and %s holds %q (%v)", name, picked, written, p, raw, err)
		}
	}
	if written != want {
		t.Errorf("%s: written %q, want %q", name, written, want)
	}
}

// act355Pick opens the row sel's Table… and chooses the file at path.
func (e *env) act355Pick(sel, path string) {
	e.t.Helper()
	e.srcPick(sel, "drawer")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
	e.clickSel(".kbrowser [data-browser-browse]")
	e.pickPath(path)
}

// act355Run runs the line as saved.
func (e *env) act355Run(line string) error {
	e.t.Helper()
	head, lines, _ := strings.Cut(act355Projection, "lines_of_business:\n")
	for _, l := range strings.Split(lines, "\n") {
		if strings.Contains(l, "{name: "+line+",") {
			head += "lines_of_business:\n" + l + "\n"
		}
	}
	proj := filepath.Join(e.td, "act355_projection.yaml")
	writeTo(e.t, proj, head)
	return runner.Run(context.Background(), runner.Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Out: e.t.TempDir(), Workers: 1, Batch: 100})
}

// relTo (picker.js) cuts a path only at a separator, and writes a relative
// path with /. For paths with / it writes what the pages' own copies wrote
// before: old, those of ACT-355 (but in a folder whose name begins with
// dir's), and slash, those of ACT-358, which knew / alone and so left every
// file of a Windows folder whole. The Varies by… control's tablePick, which
// names a file outside dir from it (../), never had either fault.
func TestRelTo(t *testing.T) {
	e := newEnv(t)
	e.open("/help")
	for _, c := range []struct{ dir, picked, rel, varies string }{
		{"/m/a", "/m/a/t.csv", "t.csv", "t.csv"},
		{"/m/a", "/m/a/sub/t.csv", "sub/t.csv", "sub/t.csv"},
		{"/m/a", "/m/ab/t.csv", "/m/ab/t.csv", "../ab/t.csv"},
		{"/m/a", "/m/tables/t.csv", "/m/tables/t.csv", "../tables/t.csv"},
		{"/m/a", "/x/t.csv", "/x/t.csv", "../../x/t.csv"},
		{"/m/a/", "/m/a/t.csv", "t.csv", "t.csv"},
		{"/m/a/", "/m/ab/t.csv", "/m/ab/t.csv", "../ab/t.csv"},
		{"/m/a", "sub/t.csv", "sub/t.csv", "sub/t.csv"},
		{`C:\m\a`, `C:\m\a\t.csv`, "t.csv", "t.csv"},
		{`C:\m\a`, `C:\m\a\sub\t.csv`, "sub/t.csv", "sub/t.csv"},
		{`C:\m\a`, `C:\m\ab\t.csv`, `C:\m\ab\t.csv`, "../ab/t.csv"},
		{`C:\m\a`, `C:\m\tables\t.csv`, `C:\m\tables\t.csv`, "../tables/t.csv"},
		{`C:\m\a`, `C:\x\t.csv`, `C:\x\t.csv`, "../../x/t.csv"},
		{`C:\m\a`, `D:\x\t.csv`, `D:\x\t.csv`, `D:\x\t.csv`},
		{`C:\m\a\`, `C:\m\a\t.csv`, "t.csv", "t.csv"},
		{`C:\m\a\`, `C:\m\ab\t.csv`, `C:\m\ab\t.csv`, "../ab/t.csv"},
		{`C:\m\a`, `C:\m\a/sub/t.csv`, "sub/t.csv", "sub/t.csv"},
		{`C:\m\a`, `C:\m\ab/t.csv`, `C:\m\ab/t.csv`, "../ab/t.csv"},
		{`C:\m\a`, `C:/m/a/sub\t.csv`, "sub/t.csv", "sub/t.csv"},
		{`C:/m/a`, `C:\m\a\sub\t.csv`, "sub/t.csv", "sub/t.csv"},
		{`C:\m\a`, `c:\m\a\sub\t.csv`, "sub/t.csv", ""},
		{`c:\m\a`, `C:\m\ab\t.csv`, `C:\m\ab\t.csv`, ""},
		{`C:\m\a`, `sub\t.csv`, `sub\t.csv`, ""},
		{`C:\`, `C:\t.csv`, "t.csv", ""},
		{`\\srv\share\a`, `\\srv\share\a\sub\t.csv`, "sub/t.csv", ""},
		{`\\srv\share\a`, `\\srv\share\ab\t.csv`, `\\srv\share\ab\t.csv`, ""},
		{"/m/a", `/m/a/we\ird.csv`, `we\ird.csv`, ""}, // \ is a letter here
	} {
		var got struct{ Rel, Old, Slash, Varies string }
		e.js(`Promise.all([import("./picker.js"), import("./kit.js")]).then(([m, k]) => {
			const d = `+jsString(c.dir)+`, p = `+jsString(c.picked)+`;
			return { Rel: m.relTo(d, p), Varies: k.tablePick({ dir: d, relative: true }).valueOf(p),
				Slash: p.startsWith(d.replace(/[\\/]$/, "") + "/") ? p.slice(d.replace(/[\\/]$/, "").length + 1) : p,
				Old: d && p.startsWith(d) ? p.slice(d.length).replace(/^[\\/]+/, "") : p };
		})`, &got)
		if got.Rel != c.rel || c.varies != "" && got.Varies != c.varies {
			t.Errorf("%s picked from %s: relTo %q, want %q; tablePick %q, want %q", c.picked, c.dir, got.Rel, c.rel, got.Varies, c.varies)
		}
		sibling := strings.Contains(c.picked, "ab/") || strings.Contains(c.picked, `ab\`)
		if strings.HasPrefix(c.dir, "/") && (!sibling && got.Old != got.Rel || got.Slash != got.Rel) {
			t.Errorf("%s picked from %s: written %q, and %q or %q before", c.picked, c.dir, got.Rel, got.Old, got.Slash)
		}
		t.Logf("dir %s, picked %s: before ACT-355 %s, a copy knowing / alone %s, now %s, Varies by… %s", c.dir, c.picked, got.Old, got.Slash, got.Rel, got.Varies)
	}
	// No folder, and the root.
	var edge []string
	e.js(`import("./picker.js").then((m) => [m.relTo("", "/m/t.csv"), m.relTo("/", "/t.csv")])`, &edge)
	if strings.Join(edge, " ") != "/m/t.csv t.csv" {
		t.Errorf("no folder, and the root: %q", edge)
	}
}
