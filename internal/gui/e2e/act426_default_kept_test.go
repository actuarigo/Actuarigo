//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// ACT-426: on a sensitivity, Any other put on Default is the sensitivity's
// own, though the product leaves the field blank: the page shows Default
// before and after a save, and a later change of the product does not reach
// it. The row beside it, never touched, is on Base and follows the product.
// Base picked for it puts it back.
func TestACT426DefaultKept(t *testing.T) {
	const route = "/sensitivity/act426/product/term/lapse"
	male, female, rest := act351Scale+` [data-branch="male"]`, act351Scale+` [data-branch="female"]`, act351Scale+" [data-branch-rest]"
	for _, c := range []struct {
		name, product string
		rest, control string // as saved; the rules every value typed, the product at 1.5
	}{
		{"blank product", "", "- {value: ~}", "[{sex: male, value: 0.8}, {value: 1}]"},
		{"product at the default", "1", "- {value: ~}", "[{sex: male, value: 0.8}, {sex: female, value: 1.5}, {value: 1}]"},
		{"product 0.7", "0.7", "- {value: ~}", "[{sex: male, value: 0.8}, {sex: female, value: 1.5}, {value: 1}]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			path := filepath.Join(e.td, "liability_assumptions_term.yaml")
			plain := kb8Read(t, path)
			product := func(v string) {
				text := plain
				if v != "" {
					if text = strings.Replace(plain, "\nlapse:\n", "\nlapse:\n  scalar: "+v+"\n", 1); text == plain {
						t.Fatal("fixture moved")
					}
				}
				writeTo(t, path, text)
			}
			product(c.product)
			file := e.sensFile("act426", "liability_assumptions_term.yaml")
			e.openSens("act426", "term", file, "lapse")
			e.wait(`!!document.querySelector(` + jsString(act351Scale+" .src") + `)`)
			e.sensPick(act351Scale, "more:Varies by…")
			e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
			e.clickSel(`.kmenu button[data-value="dim:sex"]`)
			e.wait(`!!document.querySelector(` + jsString(male) + `)`)
			e.sensPick(male, "value")
			e.wait(`!!document.querySelector(` + jsString(male+" input:not([readonly])") + `)`)
			e.typeIn(male+" input", "0.8")
			shows := func(when, row, want string) {
				t.Helper()
				var got string
				e.js(`((document.querySelector(`+jsString(row+" .num[data-source]")+`) || {}).dataset || {}).source || ""`, &got)
				if got != want {
					t.Errorf("%s: %s is on %q, want %q", when, row, got, want)
				}
			}
			shows("untouched", rest, "base")
			e.sensPick(rest, "default")
			shows("Default picked", rest, "default")
			e.saveSens("Any other on Default")
			if text := kb8Read(t, file); !strings.Contains(text, c.rest) {
				t.Errorf("Default is not written %s:\n%s", c.rest, text)
			}
			reopen := func() {
				e.coldOpen(route)
				e.wait(`!!document.querySelector(` + jsString(act351Scale+" [data-varied-summary]") + `)`)
				e.clickSel(act351Scale + " [data-varied-summary]")
				e.wait(`!!document.querySelector(` + jsString(rest) + `)`)
			}
			// The male row edited again, on the page as saved and reopened.
			edit := func(when, v string) {
				t.Helper()
				e.typeIn(male+" input", v)
				shows(when, rest, "default")
				e.saveSens(when)
				if text := kb8Read(t, file); !strings.Contains(text, "- {sex: male, value: "+v+"}") || !strings.Contains(text, c.rest) {
					t.Errorf("%s: Default is lost:\n%s", when, text)
				}
			}
			edit("edited after the save", "0.75")
			reopen()
			shows("reopened", rest, "default")
			edit("edited after reopening", "0.8")
			reopen()
			shows("reopened again", rest, "default")
			if c.product != "" {
				shows("reopened", female, "base")
			}
			before := e.kb8Run("term", file)
			product("1.5")
			got := e.kb8Run("term", file)
			control := e.sensFile("control", "liability_assumptions_term.yaml")
			writeTo(t, control, kb8Read(t, control)+"lapse:\n  scalar: "+c.control+"\n")
			if d := kb8Differ(e.kb8Run("term", control), got); len(d) > 0 {
				t.Errorf("the product changed: runs otherwise than %s: %v", c.control, d)
			}
			if moved := len(kb8Differ(before, got)) > 0; moved != (c.product != "") {
				t.Errorf("the product changed: the results moved %v", moved)
			}
			reopen()
			shows("the product changed", rest, "default")
			// Base picked, with no reload after: a link again.
			e.sensPick(rest, "base")
			e.js(`(() => { const b = [...document.querySelectorAll("dialog[open] button")].find((b) => b.textContent === "Use the base"); if (b) b.click(); return true; })()`, nil)
			e.wait(`(document.querySelector(` + jsString(rest+" .num[data-source=base]") + `) || null) !== null`)
			e.saveSens("Any other back on Base")
			if text := kb8Read(t, file); !strings.Contains(text, "- {from_base: true}") {
				t.Errorf("Base picked, and Any other is not a link:\n%s", text)
			}
			e.noErrors("lapse")
		})
	}
}

// act426Rows opens sel's rows by sex on a sensitivity.
func (e *env) act426Rows(sel string) {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
	e.sensPick(sel, "more:Varies by…")
	e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
	e.clickSel(`.kmenu button[data-value="dim:sex"]`)
	e.wait(`!!document.querySelector(` + jsString(sel+` [data-branch="male"]`) + `)`)
}

// act426Type puts a row on Value and types into it.
func (e *env) act426Type(row, v string) {
	e.t.Helper()
	if !e.has(row + " input:not([readonly])") {
		e.sensPick(row, "value")
		e.wait(`!!document.querySelector(` + jsString(row+" input:not([readonly])") + `)`)
	}
	e.typeIn(row+" input", v)
}

// act426Source is what a row says it is on.
func (e *env) act426Source(row string) string {
	e.t.Helper()
	var got string
	e.js(`((document.querySelector(`+jsString(row+" .num[data-source]")+`) || {}).dataset || {}).source || ""`, &got)
	return got
}

// The same on a list by year, on every product's file, and on a row inside a
// list's item (an expense, which the sensitivity holds whole): Any other put
// on Default, saved, the row beside it edited, saved and reopened.
func TestACT426DefaultKeptElsewhere(t *testing.T) {
	const years = `[id="field-lapse.rates_by_policy_year"]`
	for _, c := range []struct{ name, line, sel, section, base, want string }{
		{"list by year", "preneed", years, "lapse", "liability_assumptions.yaml", "- {value: ~}"},
		{"every product", "", act351Scale, "lapse", "", "- {value: ~}"},
		{"an expense's rate", "preneed", `.kcostitem [data-row="rate"]`, "expenses/0", "liability_assumptions.yaml", "- {}"},
		{"an expense's blank inflation", "preneed", `.kcostitem [data-row="inflation"]`, "expenses/0", "liability_assumptions.yaml", "- {}"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			file := e.sensFile("act426", c.base)
			e.openSens("act426", c.line, file, c.section)
			male, rest := c.sel+` [data-branch="male"]`, c.sel+" [data-branch-rest]"
			e.act426Rows(c.sel)
			e.act426Type(male, "0.05")
			e.sensPick(rest, "default")
			if got := e.act426Source(rest); got != "default" {
				t.Errorf("Default picked: Any other is on %q", got)
			}
			e.saveSens("Any other on Default")
			for i, v := range []string{"0.06", "0.07"} {
				if i == 1 {
					e.coldOpen(sensRoute("act426", c.line, c.section))
					e.wait(`!!document.querySelector(` + jsString(c.sel+" [data-varied-summary]") + `)`)
					e.clickSel(c.sel + " [data-varied-summary]")
					e.wait(`!!document.querySelector(` + jsString(rest) + `)`)
				}
				if got := e.act426Source(rest); got != "default" {
					t.Errorf("before edit %d Any other is on %q", i+1, got)
				}
				e.act426Type(male, v)
				e.saveSens("the male row edited")
				if text := kb8Read(t, file); !strings.Contains(text, v) || !strings.Contains(text, c.want) {
					t.Errorf("after edit %d, no rule %s:\n%s", i+1, c.want, text)
				}
			}
			e.noErrors(c.section)
		})
	}
}

// Any other put on Default and saved, then the field no longer varied, then
// varied again: Any other is not on Default until it is picked again.
func TestACT426DefaultNotKeptAfterOneValue(t *testing.T) {
	for _, saved := range []bool{false, true} {
		e := newEnv(t)
		file := e.sensFile("act426", "liability_assumptions_term.yaml")
		e.openSens("act426", "term", file, "lapse")
		male, rest := act351Scale+` [data-branch="male"]`, act351Scale+" [data-branch-rest]"
		e.act426Rows(act351Scale)
		e.act426Type(male, "0.8")
		e.sensPick(rest, "default")
		if saved {
			e.saveSens("Any other on Default")
		}
		e.clickSel(act351Scale + " [data-varied-collapse]")
		e.wait(`!!document.querySelector("dialog[open] .dfoot .primary")`)
		e.clickSel("dialog[open] .dfoot .primary")
		e.wait(`!document.querySelector("dialog[open]") && !document.querySelector(` + jsString(act351Scale+" [data-varied-summary]") + `)`)
		e.act426Rows(act351Scale)
		if got := e.act426Source(rest); got != "base" {
			t.Errorf("saved %v: varied again, Any other is on %q", saved, got)
		}
		e.noErrors("lapse")
	}
}

// What Any other holds is what is saved, however it got there: a value typed
// and cleared is Default, as picked is, and a value typed equal to the
// product's after a saved Default is on Base at once, as when reopened.
func TestACT426AnyOtherAsShown(t *testing.T) {
	male, rest := act351Scale+` [data-branch="male"]`, act351Scale+" [data-branch-rest]"
	for _, product := range []string{"", "0.7", "1"} {
		for _, how := range []string{"cleared", "cleared after a save", "equal to the product"} {
			if product == "" && how == "equal to the product" {
				continue
			}
			t.Run("product "+product+", "+how, func(t *testing.T) {
				e := newEnv(t)
				path := filepath.Join(e.td, "liability_assumptions_term.yaml")
				if product != "" {
					writeTo(t, path, strings.Replace(kb8Read(t, path), "\nlapse:\n", "\nlapse:\n  scalar: "+product+"\n", 1))
				}
				file := e.sensFile("act426", "liability_assumptions_term.yaml")
				e.openSens("act426", "term", file, "lapse")
				e.act426Rows(act351Scale)
				e.act426Type(male, "0.8")
				source, rule, runs := "default", "- {value: ~}", "1"
				if how == "equal to the product" {
					source, rule, runs = "base", "- {from_base: true}", product
					e.sensPick(rest, "default")
					e.saveSens("Default")
					e.act426Type(rest, product)
				} else {
					e.act426Type(rest, "0.9")
					if how == "cleared after a save" {
						e.saveSens("a value")
					}
					e.typeIn(rest+" input", "")
				}
				e.saveSens(how)
				if got := e.act426Source(rest); got != source {
					t.Errorf("saved, Any other is on %q, want %q", got, source)
				}
				if text := kb8Read(t, file); !strings.Contains(text, rule) {
					t.Errorf("no rule %s:\n%s", rule, text)
				}
				e.coldOpen(sensRoute("act426", "term", "lapse"))
				e.wait(`!!document.querySelector(` + jsString(act351Scale+" [data-varied-summary]") + `)`)
				e.clickSel(act351Scale + " [data-varied-summary]")
				e.wait(`!!document.querySelector(` + jsString(rest) + `)`)
				if got := e.act426Source(rest); got != source {
					t.Errorf("reopened, Any other is on %q, want %q", got, source)
				}
				control := e.sensFile("control", "liability_assumptions_term.yaml")
				women := product
				if women == "" {
					women = "1"
				}
				writeTo(t, control, kb8Read(t, control)+"lapse:\n  scalar: [{sex: male, value: 0.8}, {sex: female, value: "+women+"}, {value: "+runs+"}]\n")
				if d := kb8Differ(e.kb8Run("term", control), e.kb8Run("term", file)); len(d) > 0 {
					t.Errorf("runs otherwise than every value typed: %v", d)
				}
				e.noErrors("lapse")
			})
		}
	}
}

// Where the rows offer Default on Any other is where a save keeps it
// (keepsDefault, rule_links.go): numbers and lists by year. (One with no
// default, no_default, would offer none; these pages draw none.) Every input drawn on these pages that varies by sex.
func TestACT426WhereDefaultIsOffered(t *testing.T) {
	kinds := map[string]int{}
	for _, c := range []struct {
		line, base string
		sections   []string
	}{
		{"preneed", "liability_assumptions.yaml", []string{"lapse", "mortality", "premiums"}},
		{"ulsg", "liability_assumptions_ulsg.yaml", []string{"lapse", "charges"}},
		{"fia", "liability_assumptions_fia.yaml", []string{"lapse"}},
	} {
		for _, section := range c.sections {
			e := newEnv(t)
			e.openSens("offered", c.line, e.sensFile("offered", c.base), section)
			e.wait(`!!document.querySelector(".kpage")`)
			var got []struct {
				Key, Kind     string
				None, Offered bool
			}
			e.js(`(async () => {
				const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
				const until = async (f, ms = 1500) => { const end = Date.now() + ms; for (;;) { const x = f(); if (x || Date.now() > end) return x; await sleep(20); } };
				const close = () => document.querySelectorAll(".kmenu").forEach((m) => { m.unplace && m.unplace(); m.remove(); });
				const { api } = await import("./api.js");
				const found = {};
				(function walk(x) { if (Array.isArray(x)) x.forEach(walk); else if (x && typeof x === "object") { if (typeof x.key === "string" && /^v_/.test(x.kind || "")) found[x.key] = found[x.key] || x; Object.values(x).forEach(walk); } })(await api.schema());
				const out = [];
				for (const key of [...document.querySelectorAll('[id^="field-"]')].map((n) => n.id.slice(6))) {
					const f = found[key], at = () => document.getElementById("field-" + key), src = f && at() && at().querySelector(".src");
					if (!src || src.tagName !== "BUTTON" || src.disabled) continue;
					close();
					src.click();
					const vary = await until(() => document.querySelector('.kmenu button[data-value="more:Varies by…"]'), 500);
					if (!vary || vary.disabled) { close(); continue; }
					vary.click();
					const sex = await until(() => document.querySelector('.kmenu button[data-value="dim:sex"]'), 500);
					if (sex) sex.click();
					const rest = await until(() => at().querySelector("[data-branch-rest] .src"), 800);
					close();
					if (!rest) continue;
					rest.click();
					await until(() => document.querySelector(".kmenu button"), 800);
					out.push({ Key: key, Kind: f.kind, None: !!f.no_default, Offered: !!document.querySelector('.kmenu button[data-value="default"]:not([disabled])') });
					close();
				}
				return out;
			})()`, &got)
			for _, f := range got {
				kinds[f.Kind]++
				keeps := (f.Kind == "v_number" || f.Kind == "v_vector" || f.Kind == "v_vector_ending") && !f.None
				if f.Offered != keeps {
					t.Errorf("%s %s (%s, no default %v): Default offered %v, a save keeps it %v", c.line, f.Key, f.Kind, f.None, f.Offered, keeps)
				}
			}
			t.Logf("%s %s: %d inputs", c.line, section, len(got))
		}
	}
	if kinds["v_number"] < 5 || kinds["v_vector"]+kinds["v_vector_ending"] < 3 {
		t.Errorf("too few inputs read: %v", kinds)
	}
}
