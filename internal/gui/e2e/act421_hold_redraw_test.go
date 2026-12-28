//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// The FDA's lapse Scale, varied by sex, and what the tests of ACT-421 do on
// its page.
const (
	act421Scale    = `[id="field-lapse.scalar"]`
	act421Additive = `[id="field-lapse.additive"]`
	act421File     = "liability_assumptions_fda.yaml"
	act421Shock    = `#main input[aria-label="Shock surrender at an anniversary"]`
	act421Copying  = `/^(Copying|Reading)/.test(document.getElementById("btnSave").textContent)`
)

// act421Replaced is what a page says when a pick lands over a value typed in
// its input meanwhile.
const act421Replaced = "you picked replaced the value typed in"

// act421Landed waits until no pick is on its way, no save waits for one, and
// what the page asks for then is in.
func (e *env) act421Landed() {
	e.t.Helper()
	e.wait(`import("./picker.js").then((m) => !m.pickPending() && !(` + act421Copying + `))`)
	e.quietPage()
}

func act421Row(sex string) string { return act421Scale + ` [data-branch="` + sex + `"]` }

// act421Hold keeps the server's answers to a picked table and to a column
// read for the first time back until act378Release (window.__one: the next
// one alone). A refused answer is 400 (window.__refuse, set before it is
// released), and the in-force summary read after it is held with
// window.__summary. window.__marks is the marks the desktop window was sent.
func (e *env) act421Hold() {
	e.t.Helper()
	e.js(`(() => { const f = window.fetch, waiting = []; let open = false;
		window.__marks = [];
		window.__one = () => { const next = waiting.shift(); if (next) next(); return !!next; };
		window.__release = () => { open = true; while (window.__one()); };
		window.fetch = async (...a) => {
			if (a[0] === "/api/unsaved") window.__marks.push(JSON.parse(a[1].body).unsaved);
			if ((a[0] === "/api/tables/pick" || a[0] === "/api/layouts/attribute" || window.__summary && a[0].startsWith("/api/inforce/summary")) && !open) {
				await new Promise((r) => waiting.push(r));
				if (window.__refuse) return new Response(JSON.stringify({ error: window.__refuse }), { status: 400 });
			}
			return f(...a);
		};
		return true; })()`, nil)
}

// act421Open opens the FDA's Lapse page with Scale varied by sex, 1 on each
// row, and the server's answers to a pick held.
func (e *env) act421Open() {
	e.t.Helper()
	writeTo(e.t, filepath.Join(filepath.Dir(e.td), "act421.csv"), act355BySex)
	e.open("/product/fda/lapse")
	e.wait(`!!document.querySelector('` + act421Scale + `')`)
	e.srcRules(act421Scale, "sex", []string{"1", "1", "1"})
	e.act421Hold()
}

// act421Pick picks a table outside the model, or a column of the file the
// format does not read yet, for a sex's row.
func (e *env) act421Pick(kind, sex string) {
	e.t.Helper()
	if kind == "table" {
		e.act355Pick(act421Row(sex), filepath.Join(filepath.Dir(e.td), "act421.csv"))
	} else {
		e.srcPick(act421Row(sex), "inforce:pay_years")
	}
	e.wait(`!document.querySelector("dialog[open]")`)
}

// act421Shown is each row of Scale as the page shows it: "source value".
func (e *env) act421Shown() map[string]string {
	e.t.Helper()
	got := map[string]string{}
	e.js(`Object.fromEntries([...document.querySelectorAll('`+act421Scale+` [data-branch], `+act421Scale+` [data-branch-rest]')].map((r) => { const n = r.querySelector(".num");
		return [r.dataset.branch || "rest", n.dataset.source + " " + (n.querySelector("input") ? n.querySelector("input").value : n.querySelector(".txt").textContent)]; }))`, &got)
	return got
}

// act421Saved is lapse.scalar as the file holds it.
func (e *env) act421Saved() string {
	e.t.Helper()
	_, s, _ := strings.Cut(e.readFile(act421File), "\nlapse:")
	s, _, _ = strings.Cut(s, "\npaid_up_lapse:")
	_, s, ok := strings.Cut(s, "\n  scalar:")
	if !ok {
		return ""
	}
	var out []string
	for i, l := range strings.Split(s, "\n") {
		if i > 0 && !strings.HasPrefix(l, "   ") {
			break
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// ACT-421: a table or a column picked for one row lands in what the page
// holds, whatever was typed meanwhile and whether or not a switch had the page
// drawn again: what the page shows is what Save writes.
func TestPickLandsAfterRedraw(t *testing.T) {
	for _, kind := range []string{"table", "column"} {
		for _, typed := range []string{"other row", "same row", "other field", "nothing"} {
			for _, drawn := range []string{"redrawn", "not redrawn"} {
				for _, save := range []string{"save after", "save while pending"} {
					t.Run(kind+"/"+typed+"/"+drawn+"/"+save, func(t *testing.T) {
						e := newEnv(t)
						e.act421Open()
						e.act421Pick(kind, "female")
						if drawn == "redrawn" {
							e.clickSel(act421Shock)
						}
						male, additive := "1", ""
						switch typed {
						case "other row":
							male = "0.888"
							e.typeIn(act421Row("male")+" input", male)
						case "same row":
							e.typeIn(act421Row("female")+" input", "0.777")
						case "other field":
							additive = "0.0125"
							e.typeIn(act421Additive+" input", additive)
						}
						if save == "save while pending" {
							e.js(`(document.getElementById("btnSave").click(), true)`, nil)
							e.wait(act421Copying)
							if s := e.act421Saved(); s != "" {
								t.Errorf("saved before the pick landed:%s", s)
							}
						}
						e.act378Release()
						if save == "save while pending" {
							e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !(` + act421Copying + `)`)
						} else {
							e.wait(`document.querySelector('` + act421Row("female") + ` .num').dataset.source !== "value"`)
						}
						want := map[string]string{"female": "table tables/act421.csv", "male": "value " + male, "rest": "value 1"}
						source := "from_table: tables/act421.csv"
						if kind == "column" {
							want["female"], source = "inforce pay_years", "from_inforce: pay_years"
						}
						check := func(when string) {
							t.Helper()
							got := e.act421Shown()
							for k, w := range want {
								if got[k] != w {
									t.Errorf("%s: %s shows %q, want %q", when, k, got[k], w)
								}
							}
							if drawn == "redrawn" != e.has(`[id="field-lapse.skew_by_policy_year"]`) {
								t.Errorf("%s: the section switched on is not on the page", when)
							}
						}
						check("landed")
						// What was typed in the row itself after the pick is replaced,
						// and that is said, once.
						if n := strings.Count(e.banners(), act421Replaced); (n == 1) != (typed == "same row") || n > 1 {
							t.Errorf("the page says %d times that the pick replaced what was typed: %q", n, e.banners())
						}
						if save == "save after" {
							var ok bool
							if e.js(saveClick, &ok); !ok {
								t.Fatalf("not saved: %s", e.banners())
							}
							check("saved")
						}
						got := e.act421Saved()
						if !strings.Contains(got, source) || typed == "other row" && !strings.Contains(got, "0.888") || strings.Contains(got, "0.777") {
							t.Errorf("the file holds:%s", got)
						}
						if additive != "" && !strings.Contains(e.readFile(act421File), "additive: "+additive) {
							t.Error("the other field's value was not saved")
						}
						e.noErrors("a pick landing")
					})
				}
			}
		}
	}
}
