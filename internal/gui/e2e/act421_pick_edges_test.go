//go:build e2e

package e2e

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

const act421Skew = `[id="field-lapse.skew_by_policy_year"]`

// act421Same fails unless the page shows want and, once saved, the file holds
// every one of parts and none of nots, and the page still shows want.
func (e *env) act421Same(want map[string]string, parts, nots []string) {
	e.t.Helper()
	check := func(when string) {
		e.t.Helper()
		got := e.act421Shown()
		for k, w := range want {
			if got[k] != w {
				e.t.Errorf("%s: %s shows %q, want %q", when, k, got[k], w)
			}
		}
	}
	check("landed")
	var ok bool
	if e.js(saveClick, &ok); !ok {
		e.t.Fatalf("not saved: %s", e.banners())
	}
	check("saved")
	got := e.act421Saved()
	for _, p := range parts {
		if !strings.Contains(got, p) {
			e.t.Errorf("the file has no %q:%s", p, got)
		}
	}
	for _, p := range nots {
		if strings.Contains(got, p) {
			e.t.Errorf("the file has %q:%s", p, got)
		}
	}
	e.noErrors("a pick landing")
}

func act421Source(kind string) (shown, saved string) {
	if kind == "column" {
		return "inforce pay_years", "from_inforce: pay_years"
	}
	return "table tables/act421.csv", "from_table: tables/act421.csv"
}

func act421Each(t *testing.T, fn func(t *testing.T, e *env, kind string)) {
	for _, kind := range []string{"table", "column"} {
		t.Run(kind, func(t *testing.T) {
			e := newEnv(t)
			e.act421Open()
			fn(t, e, kind)
		})
	}
}

// act421Section opens a section of the FDA's page. (Not e.toSection, which
// waits for the page's requests.)
func (e *env) act421Section(id string) {
	e.t.Helper()
	e.js(`(location.hash = "#/product/fda/`+id+`", true)`, nil)
	e.wait(`document.querySelector("#main .kpage")?.dataset.section === "` + id + `"`)
}

// act421PickAway picks for the female row and opens Mortality with the pick on
// its way. A section opened waits for a column's own write, so a column's is
// answered and what is read after it held.
func (e *env) act421PickAway(kind string) {
	e.t.Helper()
	e.act421Pick(kind, "female")
	if kind == "column" {
		e.js(`(window.__summary = true, window.__one(), true)`, nil)
	}
	e.act421Section("mortality")
}

const act421Lost = `document.getElementById("banners").textContent.includes("was changed while your pick for it was being read, so the pick was not used. Pick it again.")`

// The section left and opened again while a pick is on its way. Typed on the
// same field there, the typed value stays, the pick is not used, and that is
// said: a Save that waited for the pick stops. Typed on another field, or on
// none, the pick is in its row.
func TestPickAfterSectionAndBack(t *testing.T) {
	for _, kind := range []string{"table", "column"} {
		for _, typed := range []string{"other row", "same row", "other field", "nothing"} {
			for _, save := range []string{"save after", "save while pending"} {
				t.Run(kind+"/"+typed+"/"+save, func(t *testing.T) {
					e := newEnv(t)
					e.act421Open()
					e.act421PickAway(kind)
					e.act421Section("lapse")
					e.act421Unfold()
					shown, source := act421Source(kind)
					want, parts, nots := map[string]string{"female": "value 1", "male": "value 1"}, []string{}, []string{source}
					lost := true
					switch typed {
					case "other row":
						e.typeIn(act421Row("male")+" input", "0.888")
						want["male"], parts = "value 0.888", []string{"0.888"}
					case "same row":
						e.typeIn(act421Row("female")+" input", "0.777")
						want["female"], parts = "value 0.777", []string{"0.777"}
					default:
						if typed == "other field" {
							e.typeIn(act421Additive+" input", "0.0125")
						}
						lost, want["female"], parts, nots = false, shown, []string{source}, nil
					}
					if save == "save while pending" {
						e.js(`(document.getElementById("btnSave").click(), true)`, nil)
						e.wait(act421Copying)
					}
					e.act378Release()
					if lost {
						e.wait(act421Lost)
						if e.act421Saved() != "" {
							t.Error("saved without the pick, and said nothing")
						}
					} else if save == "save while pending" {
						e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !(` + act421Copying + `)`)
					}
					e.act421Unfold()
					if !lost {
						e.wait(`document.querySelector('` + act421Row("female") + ` .num').dataset.source !== "value"`)
					}
					e.act421Same(want, parts, nots)
					if typed == "other field" && !strings.Contains(e.readFile(act421File), "additive: 0.0125") {
						t.Error("the other field's value was not saved")
					}
				})
			}
		}
	}
}

// The section left for good: the pick is in its row when it is opened again,
// and the box typed in on the section shown keeps the caret.
func TestPickAfterSectionLeft(t *testing.T) {
	act421Each(t, func(t *testing.T, e *env, kind string) {
		e.act421Pick(kind, "female")
		e.clickSel(act421Shock) // a redraw waits
		if kind == "column" {
			e.js(`(window.__summary = true, window.__one(), true)`, nil)
		}
		e.act421Section("mortality")
		e.act421Section("modeling")
		const box = `#main input[aria-label='Discount rate']`
		e.wait(`!!document.querySelector("` + box + `")`)
		e.js(`(() => { const i = document.querySelector("`+box+`"); i.focus(); i.setSelectionRange(1, 1); return true; })()`, nil)
		e.act378Release()
		e.act421Landed()
		var at int
		e.js(`(() => { const i = document.querySelector("`+box+`"); return document.activeElement === i ? i.selectionStart : -1; })()`, &at)
		if at != 1 {
			t.Errorf("the caret is at %d, want 1", at)
		}
		e.act421Section("lapse")
		e.act421Unfold()
		shown, source := act421Source(kind)
		e.act421Same(map[string]string{"female": shown, "male": "value 1"}, []string{source}, nil)
	})
}

// act421Unfold opens Scale's rows when they are folded.
func (e *env) act421Unfold() {
	e.t.Helper()
	e.wait(`!!document.querySelector('` + act421Scale + `')`)
	e.js(`(() => { if (!document.querySelector('`+act421Row("male")+`')) document.querySelector('`+act421Scale+` [data-varied-toggle]').click(); return true; })()`, nil)
	e.wait(`!!document.querySelector('` + act421Row("male") + ` input')`)
}

// A pick lands while another row's menu, or its table browser, is open, a
// redraw waiting: what is then picked there is on the page and in the file.
func TestPickLandsUnderAnOpenMenu(t *testing.T) {
	act421Each(t, func(t *testing.T, e *env, kind string) {
		shown, source := act421Source(kind)
		e.act421Pick(kind, "female")
		e.clickSel(act421Shock)
		e.clickSel(act421Row("male") + " .src")
		e.wait(`!!document.querySelector(".kmenu button[data-value=drawer]")`)
		male := map[string]string{"table": "inforce issue_age", "column": "table tables/act421.csv"}[kind]
		if kind == "column" {
			e.clickSel(".kmenu button[data-value=drawer]")
			e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
		}
		e.act378Release()
		if kind == "column" {
			e.clickSel(".kbrowser [data-browser-browse]")
			e.pickPath(filepath.Join(filepath.Dir(e.td), "act421.csv"))
		} else {
			e.clickSel(`.kmenu button[data-value="inforce:issue_age"]`)
		}
		e.wait(`!!document.querySelector('` + act421Skew + `')`)
		e.wait(`document.querySelector('` + act421Row("male") + ` .num').dataset.source !== "value"`)
		e.act421Same(map[string]string{"female": shown, "male": male}, []string{source, "sex: male"}, nil)
	})
}

// A read the server never answers does not hold the page for ever: the page
// says what it waits for, and past the limit the pick is given up and said, the
// section switched on appears, what was typed stays, and an answer that comes
// later is not written.
func TestPickNeverAnswered(t *testing.T) {
	act421Each(t, func(t *testing.T, e *env, kind string) {
		e.js(`import("./picker.js").then((m) => { Object.assign(m.holdLimit, { ms: 4000, note: 300 }); return true; })`, nil)
		e.act421Pick(kind, "female")
		e.clickSel(act421Shock)
		e.typeIn(act421Row("male")+" input", "0.888")
		if e.has(act421Skew) {
			t.Error("drawn before the pick was in")
		}
		const waits = "Reading the table or column you picked."
		e.wait(`document.getElementById("banners").textContent.includes("` + waits + `")`)
		e.wait(`/Your pick was not in after .* minutes, so the page no longer waits for it. If its input does not show it, pick it again./.test(document.getElementById("banners").textContent)`)
		e.wait(`!!document.querySelector('` + act421Skew + `')`)
		if strings.Contains(e.banners(), waits) {
			t.Error("still says it waits")
		}
		e.act378Release()
		_, source := act421Source(kind)
		e.act421Same(map[string]string{"female": "value 1", "male": "value 0.888"}, []string{"0.888"}, []string{source})
	})
}

// Nothing held: the first read of a column of a 200,000-policy in-force file
// takes seconds. What is typed and switched on meanwhile is on the page and in
// the file, and the page says what it is doing.
func TestColumnOfALargeFile(t *testing.T) {
	e := newEnv(t)
	head, rows, _ := strings.Cut(strings.TrimSpace(e.readFile("modelpoints_fda.csv")), "\n")
	var b strings.Builder
	b.WriteString(head + "\n")
	for i, lines := 0, strings.Split(rows, "\n"); i < 200_000; i++ {
		_, rest, _ := strings.Cut(lines[i%len(lines)], ",")
		fmt.Fprintf(&b, "P%06d,%s\n", i, rest)
	}
	writeTo(t, filepath.Join(e.td, "modelpoints_fda.csv"), b.String())
	e.open("/product/fda/lapse")
	e.wait(`!!document.querySelector('` + act421Scale + `')`)
	e.srcRules(act421Scale, "sex", []string{"1", "1", "1"})
	e.js(`(() => { window.__said = false; new MutationObserver(() => { if (document.getElementById("banners").textContent.includes("Reading the table or column you picked.")) window.__said = true; }).observe(document.getElementById("banners"), { childList: true, subtree: true }); return import("./picker.js").then((m) => { m.holdLimit.note = 100; return true; }); })()`, nil)
	// (One call: the answer must not come between the steps.)
	e.clickSel(act421Row("female") + " .src")
	e.wait(`!!document.querySelector('.kmenu button[data-value="inforce:pay_years"]')`)
	e.js(`(async () => {
		document.querySelector('.kmenu button[data-value="inforce:pay_years"]').click();
		await new Promise((r) => setTimeout(r, 50));
		document.querySelector('`+act421Shock+`').click();
		const i = document.querySelector('`+act421Row("male")+` input');
		i.value = "0.888"; i.dispatchEvent(new Event("input")); i.dispatchEvent(new Event("change"));
		return true; })()`, nil)
	e.wait(`!!document.querySelector('` + act421Skew + `') && document.querySelector('` + act421Row("female") + ` .num').dataset.source === "inforce"`)
	var said bool
	if e.js(`window.__said`, &said); !said {
		t.Error("the page did not say it was reading the column")
	}
	e.act421Same(map[string]string{"female": "inforce pay_years", "male": "value 0.888"}, []string{"0.888", "from_inforce: pay_years"}, nil)
}

// A page whose pick is never answered can be left, with a Save waiting for it
// or not: the Save says it stopped, the page asks, and Discard leaves.
func TestLeaveWithPickNeverAnswered(t *testing.T) {
	act421Each(t, func(t *testing.T, e *env, kind string) {
		before := e.readFile(act421File)
		e.act421Pick(kind, "female")
		e.js(`(document.getElementById("btnSave").click(), true)`, nil)
		e.wait(act421Copying)
		e.js(`(location.hash = "#/product/fda/mortality", true)`, nil)
		e.wait(`document.querySelector("#main .kpage")?.dataset.section === "mortality" && document.getElementById("banners").textContent.includes("Not saved:") && !(` + act421Copying + `)`)
		e.js(`(location.hash = "#/liabilities/products", true)`, nil)
		e.leaveBy("Discard")
		e.wait(`location.hash === "#/liabilities/products" && !/^Opening/.test(document.getElementById("main").textContent)`)
		e.act378Release()
		if !e.has("#unsaved.hidden") || e.readFile(act421File) != before {
			t.Error("the page left was saved, or the next one marked")
		}
		e.noErrors("a page left with its pick on its way")
	})
}

// A UL's paying period: a table on its way to a row of the stop age as Fixed
// years is chosen is not written over the choice.
func TestPickAfterFixedYearsChosen(t *testing.T) {
	e := newEnv(t)
	writeTo(t, filepath.Join(filepath.Dir(e.td), "act421.csv"), "sex,value\nM,95\nF,90\n")
	e.open("/product/ul/premiums")
	const age = "[data-paying-period] [data-stop-age]"
	e.wait(`!!document.querySelector("` + age + ` .src")`)
	e.act421Hold()
	e.act355Pick(age, filepath.Join(filepath.Dir(e.td), "act421.csv"))
	e.wait(`!document.querySelector("dialog[open]")`)
	e.segIn("[data-paying-period]", "Paying period", "Fixed years")
	e.act378Release()
	e.wait(`!document.querySelector("` + age + `")`)
	var ok bool
	if e.js(saveClick, &ok); !ok {
		t.Fatalf("not saved: %s", e.banners())
	}
	if s := e.readFile("liability_assumptions_ul.yaml"); strings.Contains(s, "act421.csv") {
		t.Error("the page shows Fixed years, the file has the table")
	}
}

// A treaty's share ceded, varied by plan: a control that draws the treaty
// again while a table is on its way to one row keeps what is typed in the
// other. YRT rates on their way as the form is changed to one that takes none
// are not written to it.
func TestPickOnTreaty(t *testing.T) {
	const file = "reinsurance_preneed.yaml"
	open := func(t *testing.T, n, sel string) *env {
		e := newEnv(t)
		writeTo(t, filepath.Join(filepath.Dir(e.td), "act421.csv"), act355BySex)
		e.open("/product/preneed_re/reinsurance/" + n)
		e.wait(`!!document.querySelector('` + sel + ` .src')`)
		return e
	}
	save := func(e *env) string {
		var ok bool
		if e.js(saveClick, &ok); !ok {
			e.t.Fatalf("not saved: %s", e.banners())
		}
		return e.readFile(file)
	}
	t.Run("share ceded", func(t *testing.T) {
		const share = `#treaty-page [data-row="quota_share"]`
		const plan, rest = share + ` [data-branch="MP5"]`, share + ` [data-branch-rest]`
		e := open(t, "0", share)
		e.js(`(() => { if (!document.querySelector('`+plan+`')) document.querySelector('`+share+` [data-varied-toggle]').click(); return true; })()`, nil)
		e.wait(`!!document.querySelector('` + rest + ` input')`)
		e.act421Hold()
		e.act355Pick(plan, filepath.Join(filepath.Dir(e.td), "act421.csv"))
		e.wait(`!document.querySelector("dialog[open]")`)
		e.segIn("#treaty-page", "Takes effect", "The valuation date") // draws the treaty again
		e.typeIn(rest+" input", "0.0777")
		e.act378Release()
		e.wait(`document.querySelector('` + plan + ` .num')?.dataset.source === "table" && document.querySelector('` + rest + ` input')?.value === "0.0777"`)
		if s := save(e); !strings.Contains(s, "0.0777") || !strings.Contains(s, "act421.csv") {
			t.Errorf("the file holds:\n%s", s)
		}
	})
	t.Run("rates, the form changed", func(t *testing.T) {
		const rates = `#treaty-page [data-row="rates"]`
		e := open(t, "1", rates)
		e.act421Hold()
		e.act355Pick(rates, filepath.Join(filepath.Dir(e.td), "act421.csv"))
		e.wait(`!document.querySelector("dialog[open]")`)
		e.segIn("#treaty-page", "Form", "Coinsurance")
		e.act378Release()
		e.wait(`!document.querySelector('` + rates + `')`)
		if s := save(e); strings.Contains(s, "act421.csv") {
			t.Errorf("a coinsurance treaty with YRT rates:\n%s", s)
		}
	})
}

// A pick the server refuses: the page is drawn, the refusal said, and what
// was typed stays. A Save waiting for it stops.
func TestPickRefused(t *testing.T) {
	act421Each(t, func(t *testing.T, e *env, kind string) {
		e.act421Pick(kind, "female")
		e.clickSel(act421Shock)
		e.typeIn(act421Row("male")+" input", "0.888")
		e.js(`(document.getElementById("btnSave").click(), true)`, nil)
		e.wait(act421Copying)
		e.js(`(window.__refuse = "It was refused.", true)`, nil)
		e.act378Release()
		e.wait(`!!document.querySelector('` + act421Skew + `') && !(` + act421Copying + `)`)
		if s := e.act421Saved(); s != "" {
			t.Errorf("saved though the pick was refused:%s", s)
		}
		var said string
		e.js(`document.getElementById("banners").textContent + [...document.querySelectorAll(".toast")].map((x) => x.textContent).join()`, &said)
		if !strings.Contains(said, "It was refused.") || kind == "column" && !strings.Contains(said, "Not saved:") {
			t.Errorf("said %q", said)
		}
		_, source := act421Source(kind)
		e.act421Same(map[string]string{"female": "value 1", "male": "value 0.888"}, []string{"0.888"}, []string{source})
	})
}

// Two picks on their way, landing one at a time, a redraw asked for before
// either: both are on the page and in the file, and the page is drawn only
// once both are in.
func TestTwoPicksPending(t *testing.T) {
	act421Each(t, func(t *testing.T, e *env, kind string) {
		e.act421Pick("table", "female")
		e.clickSel(act421Shock)
		if kind == "table" {
			writeTo(t, filepath.Join(filepath.Dir(e.td), "act421_b.csv"), act355BySex)
			e.act355Pick(act421Row("male"), filepath.Join(filepath.Dir(e.td), "act421_b.csv"))
			e.wait(`!document.querySelector("dialog[open]")`)
		} else {
			e.act421Pick("column", "male")
		}
		e.js(`(window.__one(), true)`, nil)
		e.wait(`document.querySelector('` + act421Row("female") + ` .num').dataset.source === "table"`)
		if e.has(act421Skew) {
			t.Error("drawn with a pick still on its way")
		}
		e.js(`(document.getElementById("btnSave").click(), true)`, nil)
		e.wait(act421Copying)
		e.act378Release()
		e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !!document.querySelector('` + act421Skew + `')`)
		male, source := "table tables/act421_b.csv", "from_table: tables/act421_b.csv"
		if kind == "column" {
			male, source = act421Source(kind)
		}
		got := e.act421Shown()
		if got["female"] != "table tables/act421.csv" || got["male"] != male {
			t.Errorf("the page shows %v", got)
		}
		if s := e.act421Saved(); !strings.Contains(s, "from_table: tables/act421.csv") || !strings.Contains(s, source) {
			t.Errorf("the file holds:%s", s)
		}
	})
}

// A column whose name the server refuses asks for one. A Save waiting for the
// column goes on once it is answered: the name is written, then the page; with
// the question canceled, nothing is, and that is said.
func TestSaveWhileColumnAsksItsName(t *testing.T) {
	for _, answer := range []string{"Use it", "Cancel"} {
		t.Run(answer, func(t *testing.T) { act421AsksItsName(t, answer) })
	}
}

func act421AsksItsName(t *testing.T, answer string) {
	e := newEnv(t)
	const format = "inforce/actuarigo_fda.yaml"
	writeTo(t, filepath.Join(e.td, format), strings.Replace(e.readFile(format), "  cohort:             {column: cohort}\n", "", 1))
	e.act421Open()
	e.clickSel(act421Scale + " [data-varied-another]")
	e.wait(`!!document.querySelector(".kmenu button")`)
	var col string
	e.js(`(() => { const b = [...document.querySelectorAll(".kmenu button")].find((x) => (x.dataset.value || "").startsWith("col:") && !x.disabled); if (!b) return [...document.querySelectorAll(".kmenu button")].map((x) => x.dataset.value + "|" + x.disabled).join(" "); b.click(); return b.dataset.value; })()`, &col)
	if !strings.HasPrefix(col, "col:") {
		t.Fatalf("no column to vary by: %s", col)
	}
	e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	e.js(`(window.__refuse = "The name is taken.", window.__one(), true)`, nil)
	e.wait(`!!document.querySelector("dialog[open] [data-declare-name]")`)
	e.js(`(window.__refuse = "", document.querySelector("dialog[open] [data-declare-name]").value = "act421_name", true)`, nil)
	e.act378Release()
	e.click("dialog[open] .dfoot", answer)
	e.wait(`!document.querySelector("dialog[open]")`)
	e.act421Landed()
	used := answer == "Use it"
	if s := e.readFile(format); strings.Contains(s, "act421_name") != used {
		t.Errorf("the column's name is written: %v", !used)
	}
	if said := strings.Contains(e.banners(), "Not saved:"); said == used || e.has("#unsaved.hidden") != used {
		t.Errorf("not saved is said: %v, and the page is saved: %v", said, e.has("#unsaved.hidden"))
	}
}

// The desktop window's close check, the browser's and the question on leaving
// count a pick on its way, on a page with nothing else to save.
func TestClosingCountsPendingPick(t *testing.T) {
	act421Each(t, func(t *testing.T, e *env, kind string) {
		var ok bool
		if e.js(saveClick, &ok); !ok {
			t.Fatalf("not saved: %s", e.banners())
		}
		e.act421Unfold()
		e.js(`(window.__marks = [], true)`, nil)
		e.act421Pick(kind, "female")
		var got struct {
			Marks  []bool
			Asked  bool
			Marked bool
		}
		const read = `(() => { const ev = new Event("beforeunload", { cancelable: true }); window.dispatchEvent(ev); return { Marks: window.__marks, Asked: ev.defaultPrevented, Marked: !document.getElementById("unsaved").classList.contains("hidden") }; })()`
		e.js(read, &got)
		if len(got.Marks) != 1 || !got.Marks[0] || !got.Asked || got.Marked {
			t.Errorf("with a pick on its way: %+v", got)
		}
		e.js(`(window.__refuse = "It was refused.", true)`, nil)
		e.act378Release()
		e.js(read, &got)
		if len(got.Marks) != 2 || got.Marks[1] || got.Asked {
			t.Errorf("once it is refused: %+v", got)
		}
	})
}

// A write a control makes at once while a column is on its way is neither
// dropped nor made to wait for the page's Save; one made while Save waits for
// a table is written too.
func TestImmediateWriteWithColumnPending(t *testing.T) {
	act421Each(t, func(t *testing.T, e *env, kind string) {
		shown, source := act421Source(kind)
		e.act421Pick(kind, "female")
		e.clickSel(act421Shock)
		e.js(`import("./shell.js").then((m) => { window.__wrote = 0; m.shell.queueSave(async () => { window.__wrote++; }); document.getElementById("btnSave").click(); m.shell.queueSave(async () => { window.__wrote++; }); return true; })`, nil)
		e.act378Release()
		e.wait(`window.__wrote === 2 && document.getElementById("unsaved").classList.contains("hidden")`)
		if got := e.act421Shown(); got["female"] != shown {
			t.Errorf("the page shows %v", got)
		}
		if s := e.act421Saved(); !strings.Contains(s, source) {
			t.Errorf("the file holds:%s", s)
		}
	})
}

// The caret stays in the box being typed in when the page is drawn once a
// pick is in.
func TestCaretStaysWhenPickLands(t *testing.T) {
	act421Each(t, func(t *testing.T, e *env, kind string) {
		e.act421Pick(kind, "female")
		e.clickSel(act421Shock)
		e.typeIn(act421Additive+" input", "0.012")
		e.js(`(() => { const i = document.querySelector('`+act421Additive+` input'); i.focus(); i.setSelectionRange(3, 3); return true; })()`, nil)
		e.act378Release()
		e.wait(`!!document.querySelector('` + act421Skew + `')`)
		var at int
		e.js(`document.activeElement === document.querySelector('`+act421Additive+` input') ? document.activeElement.selectionStart : -1`, &at)
		if at != 3 {
			t.Errorf("the caret is at %d, want 3", at)
		}
	})
}

// The same on a sensitivity: a table picked for one row, Value picked on
// another field (which draws the page again) and on the other row, and typed.
func TestPickOnSensitivityRow(t *testing.T) {
	e := newEnv(t)
	writeTo(t, filepath.Join(e.td, "sens", "act421.yaml"), "format_version: 2\nextends: ../"+act421File+"\nbasis_name: act421\n")
	writeTo(t, filepath.Join(e.td, "sensitivities.yaml"), "format_version: 2\nsensitivities:\n  - name: act421\n    lines:\n      fda: sens/act421.yaml\n")
	writeTo(t, filepath.Join(e.td, act421File), strings.Replace(e.readFile(act421File), "\nlapse:\n", "\nlapse:\n  scalar: [{sex: female, value: 1}, {sex: male, value: 1}]\n", 1))
	writeTo(t, filepath.Join(filepath.Dir(e.td), "act421.csv"), act355BySex)
	e.open(sensRoute("act421", "fda", "lapse"))
	e.wait(`!!document.querySelector('` + act421Scale + ` .src')`)
	e.srcPick(act421Scale, "more:Varies by…") // the base's own rows
	e.wait(`!!document.querySelector('` + act421Row("female") + ` .src')`)
	e.act421Hold()
	e.act421Pick("table", "female")
	e.sensPick(act421Additive, "value") // draws the page again
	e.sensPick(act421Row("male"), "value")
	e.wait(`!!document.querySelector('` + act421Row("male") + ` input:not([readonly])')`)
	e.typeIn(act421Row("male")+" input", "0.888")
	e.act378Release()
	e.wait(`document.querySelector('` + act421Row("female") + ` .num').dataset.source === "table"`)
	if got := e.act421Shown(); got["male"] != "value 0.888" {
		t.Errorf("the page shows %v", got)
	}
	var ok bool
	if e.js(saveClick, &ok); !ok {
		t.Fatalf("not saved: %s", e.banners())
	}
	if s := e.readFile("sens/act421.yaml"); !strings.Contains(s, "0.888") || !strings.Contains(s, "tables/act421.csv") {
		t.Errorf("the sensitivity holds:\n%s", s)
	}
	if got := e.act421Shown(); got["male"] != "value 0.888" || !strings.HasSuffix(got["female"], "act421.csv") {
		t.Errorf("saved, the page shows %v", got)
	}
}
