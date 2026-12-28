//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ACT-378: a table picked outside the model, for a product's number
// (from_table) and for a rate table key: the page says once that it was
// copied, shows the copy, saves its path in the model, and the run reads the
// copy (the original gone). One that cannot be copied leaves the field as it
// was, the reason said.
func TestOutsideTableCopied(t *testing.T) {
	for _, c := range []struct{ name, line, route, file, sel, table, want string }{
		{"a number from a table", "fda", "/product/fda/crediting", "liability_assumptions_fda.yaml", `[data-crediting="account_value.crediting"] [data-part="floor"]`,
			"sex,value\nM,0.01\nF,0.012\n", "from_table: tables/act355.csv"},
		{"a rate table key", "ul", "/product/ul/lapse", "liability_assumptions_ul.yaml", `[data-rate-table="lapse.rates_table"]`,
			"policy_year,rate\n1,0.05\n2,0.04\n", "rates_table: tables/act355.csv"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnvWith(t, act355Projection)
			if c.line == "ul" {
				e.importLapseTable(e.writeTable("act378_lapse.csv", "policy_year,rate\n1,0.09\n"))
			}
			out := filepath.Join(filepath.Dir(e.td), "elsewhere")
			if err := os.MkdirAll(out, 0o755); err != nil {
				t.Fatal(err)
			}
			picked := filepath.Join(out, "act355.csv")
			writeTo(t, picked, c.table)
			writeTo(t, filepath.Join(out, "act355.txt"), c.table)
			e.open(c.route)
			e.act355Pick(c.sel, filepath.Join(out, "act355.txt"))
			e.wait(`document.body.textContent.includes("act355.txt was not added: it is not a CSV file.")`)
			if !e.has("#unsaved.hidden") {
				t.Error("a refused table changed the page")
			}
			e.act355Pick(c.sel, picked)
			e.wait(`(document.querySelector(".toasts") || { textContent: "" }).textContent === "Copied act355.csv into this model's tables. Later changes to the original file do not reach the model."`)
			e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
			e.wait(`(document.querySelector(` + jsString(c.sel) + `).textContent + [...document.querySelectorAll(` + jsString(c.sel+" input") + `)].map((i) => i.value).join()).includes("act355")`)
			var saved bool
			if e.js(saveClick, &saved); !saved {
				t.Fatalf("not saved: %s", e.banners())
			}
			if text := e.readFile(c.file); !strings.Contains(text, c.want) || strings.Contains(text, "elsewhere") {
				t.Errorf("saved:\n%s", text)
			}
			if got := e.readFile("tables/act355.csv"); got != c.table {
				t.Errorf("the copy holds %q", got)
			}
			if err := os.RemoveAll(out); err != nil {
				t.Fatal(err)
			}
			if err := e.act355Run(c.line); err != nil {
				t.Errorf("the run with the original gone: %v", err)
			}
		})
	}
}

// relTable (kit.js) names a table in the model relative to the folder of the
// file that names it, ../ included; one outside, or named from outside, as
// relTo does.
func TestRelTable(t *testing.T) {
	e := newEnv(t)
	e.open("/help")
	for _, c := range []struct{ root, dir, file, want string }{
		{"/m", "/m", "/m/tables/t.csv", "tables/t.csv"},
		{"/m", "/m/config", "/m/tables/t.csv", "../tables/t.csv"},
		{"/m", "/m/config/", "/m/tables/t.csv", "../tables/t.csv"},
		{"/m", "/m/config/sens/a", "/m/tables/t.csv", "../../../tables/t.csv"},
		{"/m", "/m/config", "/m/config/sub/t.csv", "sub/t.csv"},
		{"/m", "/m/config", "/m/config2/t.csv", "../config2/t.csv"},
		{"/m", "/shared", "/m/tables/t.csv", "/m/tables/t.csv"},
		{"/m", "/m/config", "/m2/t.csv", "/m2/t.csv"},
		{"", "/m/config", "/m/tables/t.csv", "/m/tables/t.csv"},
		{"/m", "", "/m/tables/t.csv", "/m/tables/t.csv"},
		{"/m", "/m/config", "../tables/t.csv", "../tables/t.csv"},
		{`C:\m`, `C:\m`, `C:\m\t.csv`, "t.csv"},
		{`C:\m`, `C:\m\config`, `C:\m\tables\t.csv`, "../tables/t.csv"},
		{`C:\m`, `C:\m\config`, `C:\m\config2\t.csv`, "../config2/t.csv"},
		{`C:\m`, `C:\m`, `c:\m\tables\t.csv`, "tables/t.csv"},
		{`C:\m`, `C:\m\config`, `c:\m\tables\t.csv`, "../tables/t.csv"},
		{`C:\m`, `C:\m\config`, `D:\m\tables\t.csv`, `D:\m\tables\t.csv`},
		{`\\srv\share\m`, `\\srv\share\m\config`, `\\srv\share\m\tables\t.csv`, "../tables/t.csv"},
	} {
		var got string
		e.js(`Promise.all([import("./picker.js"), import("./kit.js"), import("./api.js")]).then(async ([p, k, a]) => {
			const was = a.api.tablePick;
			a.api.tablePick = async (file) => ({ file, root: `+jsString(c.root)+` });
			const f = await p.tableIntoModel(`+jsString(c.file)+`);
			a.api.tablePick = was;
			return k.relTable(`+jsString(c.dir)+`, f);
		})`, &got)
		if got != c.want {
			t.Errorf("model %s, from %s, %s: %q, want %q", c.root, c.dir, c.file, got, c.want)
		}
	}
}

// Save pressed while a picked table is still being copied waits for it: the
// file it writes names the copy.
func TestSaveWaitsForPickedTable(t *testing.T) {
	e := newEnvWith(t, act355Projection)
	picked := filepath.Join(filepath.Dir(e.td), "act355.csv")
	writeTo(t, picked, act355ByYear)
	for _, p := range act355Pages {
		if p.line != "term" {
			continue
		}
		e.open(p.route)
		p.reach(e) // the page has a change to save before the pick
		e.js(`(() => { const f = window.fetch; window.fetch = async (...a) => {
			if (a[0] === "/api/tables/pick") await new Promise((r) => setTimeout(r, 1500));
			return f(...a); }; return true; })()`, nil)
		e.act355Pick(p.sel, picked)
		e.wait(`!document.querySelector("dialog")`)
		e.js(`(document.getElementById("btnSave").click(), true)`, nil)
		waitFor(t, func() bool { return strings.Contains(e.readFile(p.file), "from_table: tables/act355.csv") })
		e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
		// A table that is refused: Save stops there, the reason still shown,
		// and nothing is written.
		saved := e.readFile(p.file)
		text := filepath.Join(filepath.Dir(e.td), "act355.txt")
		writeTo(t, text, act355ByYear)
		e.act355Pick(p.sel, text)
		e.wait(`!document.querySelector("dialog")`)
		e.js(`(window.__saves = 0, (() => { const f = window.fetch; window.fetch = (...a) => {
			if (a[0] === "/api/doc" && a[1]?.method === "POST") window.__saves++;
			return f(...a); }; })(), document.getElementById("btnSave").click(), true)`, nil)
		e.wait(`document.body.textContent.includes("act355.txt was not added: it is not a CSV file.")`)
		var saves int
		if e.js(`new Promise((r) => setTimeout(() => r(window.__saves), 500))`, &saves); saves != 0 || e.readFile(p.file) != saved {
			t.Errorf("Save went on after the table was refused: %d saves", saves)
		}
		return
	}
	t.Fatal("no page")
}

// The plain file box (ui.js pathInput) follows the rule too: an asset table
// by its schema row, a rider's rate and a corridor's factors copied in, a
// file that is not a table named where it is.
func TestOutsideTablePlainBox(t *testing.T) {
	e := newEnv(t)
	out := filepath.Join(filepath.Dir(e.td), "elsewhere")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, make string }{
		{"asset", `u.field(row("spreads.pbr_rating_table"), "", set, ctx)`},
		{"rider", `u.field({ key: "claim_rate", name: "Claim rate", kind: "v_rider_rate" }, {}, (v) => set(v.table), ctx)`},
		{"corridor", `u.field({ key: "corridor", name: "Corridor", kind: "corridor" }, "", set, ctx)`},
		{"layout", `u.field(row("universe.layout"), "", set, ctx)`},
	} {
		file := filepath.Join(out, c.name+".csv")
		writeTo(t, file, "a,b\n1,2\n")
		e.open("/help")
		e.wait(`!!document.querySelector("#main *")`)
		e.js(`Promise.all([import("./ui.js"), import("./api.js")]).then(async ([u, a]) => {
			const sch = await a.api.schema();
			const row = (k) => sch.kinds.strategy.fields.find((x) => x.key === k);
			window.__picked = "";
			const set = (p) => { window.__picked = p; }, ctx = { dir: `+jsString(e.td)+` };
			document.querySelector("#main").replaceChildren(`+c.make+`);
			[...document.querySelectorAll("#main .path-input button")].find((b) => b.textContent === "Browse").click();
			return true; })`, nil)
		e.pickPath(file)
		want := filepath.Join(e.td, "tables", c.name+".csv")
		if c.name == "layout" {
			want = file
		}
		e.wait(`window.__picked !== ""`)
		var got string
		if e.js(`window.__picked`, &got); got != want {
			t.Errorf("%s: picked %s, want %s", c.name, got, want)
		}
		if _, err := os.Stat(filepath.Join(e.td, "tables", c.name+".csv")); (err == nil) != (want != file) {
			t.Errorf("%s: a copy in the model: %v", c.name, err)
		}
	}
}
