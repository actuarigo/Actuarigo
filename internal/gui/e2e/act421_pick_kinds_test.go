//go:build e2e

package e2e

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// act421Kind is a control that reads a picked in-force column by its own menu.
type act421Kind struct {
	name, route, away string
	setUp             func(t *testing.T, e *env)
	// ready puts the page's controls as the test needs them, sel the control
	// (its row), other an input of the page's own, typed what is typed there.
	ready             func(e *env)
	sel, other, typed string
	// same is typed in the control itself once its section is opened again
	// ("": it has no box of its own).
	same string
	// format: the pick is written to the in-force format, before any Save,
	// and a section opened waits for that write.
	format bool
	// asks is the answer to the question the pick asks first ("": none).
	asks string
	// drops: opened again, the control takes no pick of the page before.
	drops bool
}

var act421Kinds = []act421Kind{
	{name: "improvement rate", asks: "Change it for every product", route: "/product/preneed/mortality", away: "/product/preneed/modeling",
		sel: `[data-part="rate"]`, other: `[data-part="base_year"] input`, typed: "2005", same: "0.02"},
	{name: "rate table", route: "/product/ul/lapse", away: "/product/ul/modeling",
		setUp: func(t *testing.T, e *env) {
			e.importLapseTable(e.writeTable("act421_lapse.csv", "policy_year,rate\n1,0.09\n"))
		},
		sel: `[data-rate-table="lapse.rates_table"]`, other: `[id="field-lapse.scalar"] input`, typed: "0.93"},
	{name: "income rider", route: "/product/fia/riders/0", away: "/product/fia/modeling", setUp: act355Pages[1].setUp,
		ready: func(e *env) { e.srcValueFirst(`.kincome [data-row="fee_pct"]`, "0.01") },
		sel:   `.kincome [data-row="withdrawal_pct_by_age"]`, other: `.kincome [data-row="fee_pct"] input`, typed: "0.0085"},
	{name: "guaranteed balance", route: "/product/ulsg/features", away: "/product/ulsg/modeling",
		ready: func(e *env) {
			e.srcValueFirst(`[data-sg-balance="nlg:opening_value"]`, "100")
			e.srcValueFirst(`[data-sg-balance="min85:premiums_paid"]`, "200")
		},
		sel: `[data-sg-balance="nlg:opening_value"]`, other: `[data-sg-balance="min85:premiums_paid"] input`, typed: "345", same: "123"},
	{name: "treaty YRT rates", asks: "Change it for every product", route: "/product/preneed_re/reinsurance/1", away: "/product/preneed_re/modeling",
		sel: `#treaty-page [data-row="rates"]`, other: `#treaty-page [data-row="reinsurer"] input`, typed: "Late Re", drops: true},
	{name: "guaranteed minimum rate", route: "/product/fda/crediting", away: "/product/fda/modeling",
		sel: `[data-part="floor"]`, other: `[data-part="ceiling"] input`, typed: "0.19", same: "0.012"},
	{name: "current credited rate", asks: "Read it for both", route: "/product/fda/crediting", away: "/product/fda/modeling", format: true,
		sel: `[data-part="stub"]`, other: `[data-part="ceiling"] input`, typed: "0.19"},
	{name: "face schedule", asks: "Change it for every product", route: "/product/term/features/death_benefit", away: "/product/term/modeling",
		setUp: act429Block("death_benefit: {face_by_policy_year: [0.5]}"),
		sel:   `[id="field-death_benefit"] [data-part="face_by_policy_year"]`, same: "0.6"},
	{name: "cash value share of face", asks: "Change it for every product", route: "/product/term/features/cash_values", away: "/product/term/modeling",
		setUp: act429Block("cash_values: {pct_of_face: {by_policy_year: [0.05]}}"),
		sel:   `[id="field-cash_values"] [data-part="by_policy_year"]`, same: "0.06"},
	{name: "loan rate charged", route: "/product/act355_loans/loans", away: "/product/act355_loans/modeling", format: true, setUp: act355Pages[0].setUp,
		sel: "[data-loan-rate]"},
}

// act429Block adds a block to the term product's file.
func act429Block(text string) func(t *testing.T, e *env) {
	return func(t *testing.T, e *env) {
		const file = "liability_assumptions_term.yaml"
		writeTo(t, filepath.Join(e.td, file), e.readFile(file)+"\n"+text+"\n")
	}
}

// act421Page is every source field of the page as it reads: "label [source]
// text".
func (e *env) act421Page() []string {
	e.t.Helper()
	var out []string
	e.js(`[...document.querySelectorAll("#main .num")].map((n) => (n.dataset.field || "") + " [" + n.dataset.source + "] " + (n.querySelector("input") ? n.querySelector("input").value : n.querySelector(".txt")?.textContent || ""))`, &out)
	return out
}

// Every kind of control that reads a picked column: what the page shows once
// the read is in is what is saved, whatever was typed or opened meanwhile and
// whenever Save was pressed. What the file holds is read by opening the page
// afresh.
func TestLateColumnEveryControl(t *testing.T) {
	for _, k := range act421Kinds {
		for _, do := range []string{"typed elsewhere", "section and back", "section and back, typed on it"} {
			if do == "typed elsewhere" && k.other == "" || do == "section and back, typed on it" && k.same == "" {
				continue
			}
			for _, save := range []string{"save after", "save while pending"} {
				t.Run(k.name+"/"+do+"/"+save, func(t *testing.T) { act421KindCase(t, k, do, save) })
			}
		}
	}
}

func act421KindCase(t *testing.T, k act421Kind, do, save string) {
	e := newEnvWith(t, act355Projection)
	if k.setUp != nil {
		k.setUp(t, e)
	}
	open := func(route string) {
		e.js(`(location.hash = `+jsString("#"+route)+`, true)`, nil)
		// (The section drawn, not only its address: a route is taken once the
		// writes before it are done, and one changed again before is skipped.)
		e.wait(`document.querySelector("#main .kpage")?.dataset.section === ` + jsString(strings.Split(route, "/")[3]) + ` && !/^Opening/.test(document.getElementById("main").textContent)`)
	}
	e.open(k.route)
	e.wait(`!!document.querySelector(` + jsString(k.sel+" .src") + `)`)
	if k.ready != nil {
		k.ready(e)
	}
	e.act421Hold()
	// (The read after a column's write is held, not the write, where a
	// section is opened: it waits for the write.)
	back := strings.HasPrefix(do, "section")
	e.js(`(() => { const f = window.fetch; window.__asked = 0; window.fetch = (...a) => { if (a[0] === "/api/layouts/attribute" || a[0] === "/api/layouts/save") window.__asked++; return f(...a); }; return true; })()`, nil)
	e.clickSel(k.sel + " .src")
	const col = `.kmenu button[data-value="inforce:issue_age"]`
	e.wait(`!!document.querySelector('` + col + `')`)
	e.clickSel(col)
	e.act421Answer(k.asks)
	if !k.format {
		e.wait(`window.__asked === 1`)
	}
	switch {
	case back:
		if !k.format {
			e.js(`(window.__summary = true, window.__one(), true)`, nil)
		}
		open(k.away)
		open(k.route)
		e.wait(`!!document.querySelector(` + jsString(k.sel+" .src") + `) || ` + fmt.Sprint(k.format || k.name == "rate table"))
		if strings.HasSuffix(do, "typed on it") {
			e.typeIn(k.sel+" input", k.same)
		}
	default:
		e.typeIn(k.other, k.typed)
	}
	if save == "save while pending" {
		e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	}
	e.act378Release()
	e.act421Landed()
	shown := e.act421Page()
	var other string
	if k.other != "" {
		e.js(`document.querySelector(`+jsString(k.other)+`)?.value || ""`, &other)
	}
	if do == "typed elsewhere" && other != k.typed {
		t.Errorf("typed elsewhere: the page shows %q, want %q", other, k.typed)
	}
	has := slices.ContainsFunc(shown, func(s string) bool { return strings.HasSuffix(s, "[inforce] issue_age") })
	if lost := strings.HasSuffix(do, "typed on it") || back && k.drops; has == lost {
		t.Errorf("the pick is on the page: %v\n%s", has, strings.Join(shown, "\n"))
	} else if lost {
		var said bool
		if e.js(act421Lost, &said); !said {
			t.Errorf("the pick was dropped and nothing said: %q", e.banners())
		}
	}
	if !e.has("#unsaved.hidden") {
		var ok bool
		if e.js(saveClick, &ok); !ok {
			t.Logf("the save: %s", e.banners())
		}
		shown = e.act421Page()
	}
	e.js(`import("./shell.js").then((m) => { m.shell.setDirty(false); return true; })`, nil)
	e.open("/home")
	e.open(k.route)
	e.wait(`document.querySelectorAll("#main .num").length > 0`)
	e.quietPage()
	if saved := e.act421Page(); !slices.Equal(saved, shown) {
		t.Errorf("the page showed\n%s\nthe file holds\n%s", strings.Join(shown, "\n"), strings.Join(saved, "\n"))
	}
	e.noErrors(filepath.Base(k.route) + ", a late column")
}

// The rules editor reads a column the format does not use to vary by it. A
// value typed in a rule after the page is drawn again, or in the section opened
// again, is kept and saved.
func TestLateColumnInRulesEditor(t *testing.T) {
	for _, do := range []string{"redrawn", "section and back"} {
		t.Run(do, func(t *testing.T) {
			e := newEnv(t)
			var rows []string
			for i, l := range strings.Split(strings.TrimSpace(e.readFile("modelpoints_fda.csv")), "\n") {
				rows = append(rows, l+","+[]string{"act421_region", "north", "south"}[min(i, 1+i%2)])
			}
			writeTo(t, filepath.Join(e.td, "modelpoints_fda.csv"), strings.Join(rows, "\n")+"\n")
			editor := func() {
				e.srcPick(act421Scale, "more:Varies by…")
				e.wait(`!!document.querySelector('.kmenu button[data-value="more"]')`)
				e.clickSel(`.kmenu button[data-value="more"]`)
				e.wait(`!!document.querySelector('` + act421Scale + ` table.rules input')`)
			}
			e.open("/product/fda/lapse")
			editor()
			e.act421Hold()
			e.clickSel(act421Scale + ` [data-col="act421_region"]`)
			if do == "redrawn" {
				e.clickSel(act421Shock)
			} else {
				e.js(`(window.__summary = true, window.__one(), true)`, nil)
				e.act421Section("mortality")
				e.act421Section("lapse")
				editor()
			}
			e.typeIn(act421Scale+" table.rules input", "0.888")
			e.act378Release()
			e.act421Landed()
			if do == "redrawn" {
				e.wait(`!!document.querySelector('` + act421Skew + `')`)
			}
			e.quietPage()
			var ok bool
			if e.js(saveClick, &ok); !ok {
				t.Fatalf("not saved: %s", e.banners())
			}
			var shown bool
			e.js(`[...document.querySelectorAll('`+act421Scale+` input')].some((i) => i.value === "0.888")`, &shown)
			if s := e.act421Saved(); !shown || !strings.Contains(s, "0.888") {
				t.Errorf("the page shows 0.888: %v; the file holds:%s", shown, s)
			}
			e.noErrors("a column to vary by, late")
		})
	}
}
