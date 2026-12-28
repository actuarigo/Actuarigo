//go:build e2e

package e2e

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	yaml "github.com/goccy/go-yaml"
)

// act427Ages is a mortality table of one rate, a row for each age from 30.
var act427Ages = func() string {
	b := "attained_age,rate\n"
	for age := 30; age <= 121; age++ {
		b += fmt.Sprintf("%d,0.004\n", age)
	}
	return b
}()

// act427SensCases are inputs given by two rules, each on a table of its own:
// the fixture's text, the same by rules, and a cell typed in the second rule's
// table.
var act427SensCases = []struct {
	name, line, page, key, was, by, table, typed string
	baseArrow                                    bool // the rules of the base show their arrows on a sensitivity
}{
	{"a rider's claim rate", "rterm", "riders/2", "riders[2].claim_rate.table", "claim_rate: {table: riders/adb_q.csv}",
		"claim_rate:\n      - {sex: male, value: {table: act427_r1.csv, scalar: 1}}\n      - {value: {table: act427_r2.csv, scalar: 0.5}}", "attained_age,rate\n0,0.004\n", "0.0123", true},
	{"the mortality table", "endowment", "mortality", "mortality.table", "", "\nmortality:\n  table:\n    - {sex: male, value: act427_r1.csv}\n    - {value: act427_r2.csv}\n", act427Ages, "0.5", true},
	{"the mortality scale", "endowment", "mortality", "mortality.scalar", "", "\nmortality:\n  scalar:\n    - {sex: male, from_table: act427_r1.csv}\n    - {from_table: act427_r2.csv}\n", "value\n1\n", "1.7", false},
	{"a specified premium guarantee", "ulsg", "features/secondary_guarantees", "universal_life.secondary_guarantees[2].specified_premium_annual",
		"specified_premium_annual:\n        - {sex: female, value: 1800}\n        - {value: 2400}", "specified_premium_annual:\n        - {sex: female, from_table: act427_r1.csv}\n        - {from_table: act427_r2.csv}", "value\n1800\n", "4000", false},
	{"an expense", "endowment", "expenses/3", "expenses.items[3].rate", "", "expense", "value\n60\n", "95", false},
	{"a commission", "endowment", "commissions/0", "commissions.items[0].to_policy_year", "", "commission", "value\n1\n", "30", false},
	{"an index strategy's floor", "fia", "strategies/0", "fixed_indexed_annuity.strategies[0].floor", "", "floor", "value\n0\n", "0.03", false},
	{"an income rider's fee", "fiag", "riders/0", "fixed_indexed_annuity.contract.glwb.fee_pct", "", "fee", "value\n0.0095\n", "0.03", false},
}

var act427Step = regexp.MustCompile(`\[(\d+)\]|([^.\[\]]+)`)

// act427Doc is a file's text with the value at key replaced, the settings its
// base files give taken in when the file does not have them.
func (e *env) act427Doc(file, key string, v any) string {
	e.t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(e.readFile(file)), &doc); err != nil {
		e.t.Fatal(err)
	}
	steps := act427Step.FindAllStringSubmatch(key, -1)
	var o any = doc
	for i, s := range steps {
		if s[1] != "" {
			o = o.([]any)[int(s[1][0]-'0')]
			continue
		}
		m := o.(map[string]any)
		if i == len(steps)-1 {
			m[s[2]] = v
			break
		}
		if m[s[2]] == nil {
			m[s[2]] = map[string]any{}
		}
		o = m[s[2]]
	}
	raw, err := yaml.Marshal(doc)
	if err != nil {
		e.t.Fatal(err)
	}
	return string(raw)
}

// act427SensRuns is how many of the cases of TestSensRuleTableRunsAsByHand reach
// a run: the others are ways a page does not offer (the base's rules shown with
// no arrow, a rider's rate in the picker), and check only that.
const act427SensRuns = 34

// One rule's table changed on a sensitivity, by its arrow, by another table
// opened from the picker and by its address: the sensitivity has the same
// rules, that one on its own copy, nothing else of the setting lost, and runs
// as the same change made by hand. The sensitivity says nothing of the input
// before, or has the whole of it.
func TestSensRuleTableRunsAsByHand(t *testing.T) {
	csvs := regexp.MustCompile(`[\w./]+\.csv`)
	var ran atomic.Int32 // the cases that changed a table and ran
	t.Cleanup(func() {
		if n := ran.Load(); !t.Failed() && int(n) < act427SensRuns {
			t.Errorf("%d cases reached a run, want at least %d", n, act427SensRuns)
		}
	})
	for _, c := range act427SensCases {
		for _, own := range []bool{false, true} {
			for _, way := range []string{"arrow", "picker", "address"} {
				t.Run(c.name+map[bool]string{false: "/no entry/", true: "/its own/"}[own]+way, func(t *testing.T) {
					var e *env
					if _, ok := itemSrcBases[c.line]; ok {
						e = newItemSrcEnv(t)
					} else {
						e = newEnvWith(t, featuresProjection)
					}
					base := e.lineFile(c.line)
					for _, f := range []string{"act427_r1.csv", "act427_r2.csv", "act427_r3.csv"} {
						e.writeTable(f, c.table)
					}
					text := e.readFile(base)
					switch {
					case c.was != "":
						if !strings.Contains(text, c.was) {
							t.Fatalf("the fixture has no %s", c.was)
						}
						text = strings.Replace(text, c.was, c.by, 1)
					default:
						key := "from_table"
						if c.key == "mortality.table" {
							key = "value"
						}
						text = e.act427Doc(base, c.key, []any{map[string]any{"sex": "male", key: "act427_r1.csv"}, map[string]any{key: "act427_r2.csv"}})
					}
					e.writeTable(base, text)
					// By hand: the second rule on a table of its own.
					i := strings.LastIndex(text, "act427_r2.csv")
					e.writeTable("act427_hand.yaml", text[:i]+"act427_hand.csv"+text[i+len("act427_r2.csv"):])
					row, rows := 0, strings.Split(strings.TrimSpace(c.table), "\n")
					if len(rows) > 30 {
						row = 25 // (an age a policy reaches)
					}
					rows[row+1] = rows[row+1][:strings.LastIndex(rows[row+1], ",")+1] + c.typed
					e.writeTable("act427_hand.csv", strings.Join(rows, "\n")+"\n")
					cell := fmt.Sprintf(".ktablepage table.tsheet input[data-row='%d'][data-col]:not([data-index-cell])", row)
					sens := "sens/act427s.yaml"
					entry := "format_version: 2\nextends: ../" + base + "\n"
					if own {
						var doc map[string]any
						yaml.Unmarshal([]byte(text), &doc)
						top := act427Step.FindString(c.key)
						raw, _ := yaml.Marshal(map[string]any{top: doc[top]})
						entry += csvs.ReplaceAllStringFunc(string(raw), func(p string) string { return "../" + p })
					}
					e.writeTable(sens, entry)
					e.addSens("act427s", c.line, filepath.Join(e.td, sens))
					had := moreFiles(e.td)
					before := e.act427Numbers(c.line, base, base)
					want := e.act427Numbers(c.line, base, "act427_hand.yaml")
					if act258Same(nil, "", before, want) {
						t.Fatal("the change moves no number: the comparison proves nothing")
					}

					page := sensRoute("act427s", c.line, c.page)
					e.open(page)
					e.quietPage()
					e.openRules427()
					const arrows = `[...document.querySelectorAll("#main a[data-table-page], #main a[data-table-open]")].filter((a) => a.getClientRects().length && /act427_r2/.test(decodeURIComponent(a.getAttribute("href"))))`
					switch way {
					case "arrow":
						var ok bool
						e.js(`(() => { const a = `+arrows+`.at(-1); if (a) a.click(); return !!a; })()`, &ok)
						if ok != (own || c.baseArrow) {
							t.Errorf("the rule shows an arrow: %v", ok)
						}
						if !ok {
							return // (the base's rules, shown on Base alone)
						}
					case "picker":
						var said string
						e.js(`(async () => { const until = async (f) => { for (let i = 0; i < 150; i++) { const x = f(); if (x) return x; await new Promise((r) => setTimeout(r, 20)); } return null; };
							const a = `+arrows+`.at(-1); if (!a) return "none"; const src = a.closest(".num")?.querySelector(".src") || a.parentNode.querySelector(".src"); src.click();
							const d = await until(() => document.querySelector(".kmenu button[data-value=drawer]")); if (!d) return "no drawer"; d.click();
							await until(() => document.querySelector(".kbrowser [data-col=group] button[data-group]")); const row = () => [...document.querySelectorAll(".kbrowser [data-col=table] button[data-table]")].find((b) => b.dataset.table.endsWith("act427_r3.csv"));
							if (!row()) for (const g of document.querySelectorAll(".kbrowser [data-col=group] button[data-group]")) { g.click(); await new Promise((r) => setTimeout(r, 40)); if (row()) break; }
							if (!row()) return "no table"; row().click(); const o = await until(() => { const b = document.querySelector(".kbrowser [data-browser-open]"); return b && !b.disabled && b; }); if (!o) { document.querySelector(".kbrowser")?.close?.(null); return "Open the full table is not offered"; } o.click(); await until(() => /table:/.test(location.hash)); return location.hash; })()`, &said)
						if !strings.Contains(said, "table:") {
							// (A rider's rate by rules has no page of its own for a
							// table picked and not yet saved.)
							if want := map[bool]string{true: "Open the full table is not offered", false: "none"}[c.page == "riders/2"]; said != want || own && said == "none" {
								t.Errorf("the picker: %s", said)
							}
							return
						}
					case "address":
						r2 := filepath.Join(e.td, "act427_r2.csv") // (as the Tables page names one)
						e.js(`(location.hash = `+jsString("#"+sensRoute("act427s", c.line, strings.Split(c.page, "/")[0])+"/table:"+c.key+"?file="+url.QueryEscape(r2))+`, true)`, nil)
					}
					e.wait(`!!document.querySelector(".ktablepage table.tsheet, .ktablepage [data-table-err]")`)
					e.wait(`!!document.querySelector(".ktablepage [data-sens-copy]")`)
					e.clickSel(".ktablepage [data-sens-copy]")
					e.wait(`!document.querySelector("[data-sens-copy]") && !!document.querySelector("` + cell + `:not([readonly])")`)
					e.typeIn(cell, c.typed)
					if msg := e.isSave(); msg != "" {
						t.Fatalf("Save: %s", msg)
					}
					now := moreFiles(e.td)
					for p, b := range had {
						if now[p] != b && filepath.ToSlash(p) != sens {
							t.Errorf("%s changed", p)
						}
					}
					got := e.readFile(sens)
					if strings.Contains(got, "{}") {
						t.Errorf("a setting is lost:\n%s", got)
					}
					if !act258Same(t, "the sensitivity against the change by hand", want, e.act427Numbers(c.line, base, sens)) {
						t.Errorf("the sensitivity's file:\n%s", got)
					}
					ran.Add(1)
					// Opened again, the rule's own copy is what the page reads, and
					// every table the file names is there.
					e.reload()
					e.open(page)
					e.quietPage()
					e.openRules427()
					var shown bool
					e.js(`[...document.querySelectorAll("#main a[data-table-page], #main a[data-table-open]")].some((a) => /_act427s\.csv/.test(decodeURIComponent(a.getAttribute("href"))))`, &shown)
					if !shown {
						t.Error("opened again, the page does not show the copy")
					}
					for _, p := range csvs.FindAllString(got, -1) {
						if _, err := os.Stat(filepath.Join(e.td, "sens", filepath.FromSlash(p))); err != nil {
							t.Errorf("the sensitivity names %s, which is not there", p)
						}
					}
					e.noErrors(c.name)
				})
			}
		}
	}
}

// openRules427 opens the cards of the page's lists and the inputs that show
// their rules folded.
func (e *env) openRules427() {
	e.t.Helper()
	e.js(`(async () => { const next = () => [...document.querySelectorAll("#main .item > .ihead")].find((x) => !x.parentNode.querySelector(":scope > .ibody")) || [...document.querySelectorAll("#main [data-varied-toggle][aria-expanded=false]")].find((x) => x.getClientRects().length && !x.disabled);
		for (let n = 0, b; n < 40 && (b = next()); n++) { b.click(); await new Promise((r) => setTimeout(r, 40)); } return true; })()`, nil)
	e.quietPage()
}
