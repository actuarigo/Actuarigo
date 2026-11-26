//go:build e2e && sweep

package e2e

import (
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
)

// The sweep (UI01_5): every product's sections and sub-pages, each switch
// on, checked against UI01_decisions § Rules: no explanatory line under a
// label (a row's small line is a value summary, a source or a crumb), no
// state in the index but Policies' count and a switchable section's Off or On (UI02_3d), a key drawn in one place, and
// nothing drawn by the old widgets' markup (a feature's .desc line, a
// field's .label/.control box outside a kit row). With E2E_REPORT naming a
// file, the sections, their groups and rows are written there as Markdown
// tables, one per product (the sweep PR's tables).

// sweepPage is what one page of a product holds.
type sweepPage struct {
	Route  string
	Title  string
	Groups []struct {
		Heading string
		Rows    []string
	}
	Help  []string // explanatory lines under a kit row's label
	Desc  []string // a feature's description line
	Old   []string // fields drawn outside a kit row (.label/.control)
	Keys  []string // the keys drawn as inputs
	Subs  []string // the sub-pages its rows lead to
	State []string // the index's states but Policies'
}

// sweepJS reads the page open now: its groups and rows, its violations,
// the keys it draws and the sub-pages its rows lead to.
const sweepJS = `(() => {
	const main = document.getElementById("main");
	const txt = (el) => (el ? el.textContent.trim().replace(/\s+/g, " ") : "");
	const groups = [...main.querySelectorAll(".kpage .kgroup")].filter(g => !g.parentElement.closest(".kgroup")).map(g => ({
		Heading: txt(g.querySelector(":scope > .gh > span")) || txt(g.querySelector(":scope > .gh")),
		Rows: [...g.querySelectorAll(".row > .lbl > span:first-child, .field.krow > .label > .fname, .field.wide > .label > .fname, .ksheet .ttl")]
			.filter(x => x.offsetParent !== null).map(txt).filter(Boolean),
	}));
	const shown = (x) => x.offsetParent !== null;
	const help = [...main.querySelectorAll(".kpage .field.krow > .label > small.help:not([data-note])")].filter(shown).map(x => txt(x.closest(".field").querySelector(".fname")) + ": " + txt(x));
	const desc = [...main.querySelectorAll(".kpage .feature > .desc")].filter(shown).map(x => txt(x.closest(".feature").querySelector(".name, .lbl")) + ": " + txt(x));
	const old = [...main.querySelectorAll([".kpage .group > .field", ".kpage .group > .fields > .field", ".kpage .group > .feature > .fields > .field"].map(x => x + ":not(.krow):not(.krows):not(.wide):not(.readonly-line)").join(", "))].filter(shown).map(x => x.dataset.key || x.id);
	const keys = [...main.querySelectorAll(".kpage [data-key]")].filter(x => !x.closest("[id^=view-]") && !x.classList.contains("readonly-line") && !x.parentElement.closest("[data-key]")).map(x => x.dataset.key);
	const subs = [...main.querySelectorAll(".kpage a.row[data-sub]")].map(a => a.dataset.sub);
	// The index shows names only: no Off, On, count or other word (UI04).
	const state = [...document.querySelectorAll("#rail nav.list a")].filter(a => a.children.length > 1 || txt(a) !== txt(a.firstElementChild || a)).map(a => a.dataset.section + ": " + txt(a));
	return { Route: location.hash, Title: txt(document.getElementById("page-title")), Groups: groups, Help: help, Desc: desc, Old: old, Keys: [...new Set(keys)], Subs: subs, State: state };
})()`

// switchAllOn turns on the page's master switch and its groups' switches
// (unsaved: the same document as the sections' links keep).
func (e *env) switchAllOn() {
	e.t.Helper()
	e.js(`(async () => {
		const wait = () => new Promise(r => setTimeout(r, 60));
		for (let i = 0; i < 30; i++) {
			const off = [...document.querySelectorAll("#main [data-master] .switch input:not(:checked), #main .feature:not(.on) > .fhead .switch input")][0];
			if (!off) break;
			off.click(); await wait();
		}
		return true; })()`, nil)
	e.quietPage()
}

// sweepLine reads every section and sub-page of a line's product page.
func (e *env) sweepLine(line string) []sweepPage {
	e.t.Helper()
	// Leave the last line's page without keeping its switches: Discard.
	e.js(`(async () => {
		location.hash = "#/product/`+line+`";
		for (let i = 0; i < 40; i++) {
			await new Promise(r => setTimeout(r, 50));
			const d = [...document.querySelectorAll("dialog .dfoot button")].find(b => b.textContent === "Discard");
			if (d) { d.click(); break; }
		}
		return true; })()`, nil)
	e.wait(`location.hash.startsWith("#/product/` + line + `/") && !!document.getElementById("page-title")`)
	e.quietPage()
	var ids []string
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map(a => a.dataset.section)`, &ids)
	var out []sweepPage
	for _, id := range ids {
		if id == "policies" || id == "reinsurance" {
			continue // the page's own bodies (UI01_4c, UI01_6a)
		}
		e.toSection(id)
		e.switchAllOn()
		var p sweepPage
		e.js(sweepJS, &p)
		e.sweepShot(line, id)
		out = append(out, p)
		for _, sub := range p.Subs {
			e.toSection(id + "/" + sub)
			e.switchAllOn()
			var s sweepPage
			e.js(sweepJS, &s)
			e.sweepShot(line, id+"_"+sub)
			out = append(out, s)
		}
	}
	return out
}

// sweepLines are the lines swept: one of each product type.
var sweepLines = []string{"preneed", "wl", "term", "endowment", "spia", "fda", "fia", "ul", "ulsg", "iul", "iswl"}

func TestSweepEveryProduct(t *testing.T) {
	useFixtureSnapshots(t)
	parallel(t)
	e := &env{t: t}
	if os.Getenv("E2E_SHOTS") != "" {
		e = newEnvWith(t, featuresProjection)
		e.open("/product/preneed")
	}
	var report strings.Builder
	for _, line := range sweepLines {
		var pages []sweepPage
		if os.Getenv("E2E_SHOTS") != "" {
			pages = e.sweepLine(line)
		} else {
			snapshot := fixtureSnapshot(t, line)
			// A blocked collector cannot provide a passing partial UI01 walk.
			// Replay the original dialog assertion before using its observations.
			if len(snapshot.pages) > 0 && snapshot.pages[len(snapshot.pages)-1].dialog != "" {
				e.checkRuleLine(line, map[string][]string{}, false, snapshot.pages)
			}
			pages = snapshot.sweep
			e.errors = append([]string(nil), snapshot.errors...)
		}
		fmt.Fprintf(&report, "\n### %s\n\n| Section | Group | Rows |\n|---|---|---|\n", line)
		at := map[string][]string{}
		for _, p := range pages {
			route := strings.TrimPrefix(strings.SplitN(p.Route, "?", 2)[0], "#/product/"+line+"/")
			for i, g := range p.Groups {
				sec := ""
				if i == 0 {
					sec = route
				}
				fmt.Fprintf(&report, "| %s | %s | %s |\n", sec, g.Heading, strings.Join(g.Rows, " · "))
			}
			for _, k := range p.Keys {
				if !slices.Contains(at[k], route) {
					at[k] = append(at[k], route)
				}
			}
			for _, x := range p.Help {
				t.Errorf("%s %s: an explanatory line under a label: %s", line, route, x)
			}
			for _, x := range p.Desc {
				t.Errorf("%s %s: a feature's description line: %s", line, route, x)
			}
			for _, x := range p.Old {
				t.Errorf("%s %s: %s drawn outside a kit row", line, route, x)
			}
			for _, x := range p.State {
				t.Errorf("%s %s: the index shows a state: %s", line, route, x)
			}
		}
		var keys []string
		for k := range at {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if routes := at[k]; len(routes) > 1 {
				t.Errorf("%s: %s is drawn on %v", line, k, routes)
			}
		}
		e.noErrors("sweep " + line)
	}
	if path := os.Getenv("E2E_REPORT"); path != "" {
		os.WriteFile(path, []byte(report.String()), 0o644)
	}
}
