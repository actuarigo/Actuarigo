//go:build e2e && sweep

package e2e

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ACT-436, every page: each box typed in is typed over, left, and typed
// back, with real keys; then Save, and the files hold what they held.

// tbBox is a box on the page: its kind, label and value, and its place
// among the page's boxes.
type tbBox struct {
	Kind, Label, Value string
	N                  int
}

// tbBoxes are the page's boxes typed in, left on window.__tb; not a grid's
// blank last row, which adds a row once typed in.
const tbBoxes = `(() => {
	const main = document.getElementById("main");
	const all = [...main.querySelectorAll("input, textarea")].filter((x) => x.getClientRects().length && !x.disabled && !["search", "radio", "hidden", "file", "checkbox", "date"].includes(x.type) && (!x.readOnly || x.dataset.default !== undefined) && !x.closest(".ksheet tr.blank"));
	window.__tb = all;
	const kind = (x) => x.tagName === "TEXTAREA" ? "textarea"
		: x.matches(".ctext") ? "cell" : x.closest(".ktablepage, [data-table-page-of]") ? "table page" : x.closest(".ksheet") ? "grid" : x.matches(".rto") ? "range end" : x.matches(".rv") ? "range value"
		: x.closest("table.rules, .varyby") ? "rule" : x.dataset.operand !== undefined ? "operand" : x.closest(".num") ? "source field" : "other";
	return all.map((x, i) => ({ Kind: kind(x), Label: x.getAttribute("aria-label") || x.id || "", Value: x.value, N: i }));
})()`

var tbDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// tbOther is another value of the same sort.
func tbOther(v string) string {
	if tbDate.MatchString(v) {
		return "2027-02-28"
	}
	if v == "" {
		return "7"
	}
	if n, err := strconv.Atoi(v); err == nil {
		return strconv.Itoa(n + 1)
	}
	if x, err := strconv.ParseFloat(v, 64); err == nil {
		return strconv.FormatFloat(x*1.1, 'g', 8, 64)
	}
	return v + "x"
}

// tbWalk is a model and the pages walked: from the first ones, every link on
// a page or its index the expression follow matches. least is what the walk
// must have typed in, by kind, and pages how many pages it must have seen.
type tbWalk struct {
	name, follow string
	env          func(t *testing.T) *env
	first        []string
	pages        int
	least        map[string]int // "cleared": boxes cleared in the second pass
	// drops are the boxes that do not keep the value typed (a table named by
	// its file; a choice; a format shared with other products, which asks
	// first), "route: label; label"; every other box does, and each of these
	// is seen.
	drops []string
	// same matches the lines of the comparison that say the same thing
	// another way ("" none).
	same string
}

func TestCellTypedBackWalk(t *testing.T) {
	const lifetime = 25 * time.Minute
	fixture := func(f string) func(t *testing.T) *env {
		return func(t *testing.T) *env {
			return newModelEnvWithTimeout(t, lifetime, "e2e_run.yaml", "projection: reporting/"+f+"/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", nil)
		}
	}
	starter := func(folder string) func(t *testing.T) *env {
		return func(t *testing.T) *env { e, _ := newStarterEnv(t, folder); return e }
	}
	products := func(t *testing.T) *env { return newEnvSetUpFor(t, e2eProjection, nil, nil, lifetime) }
	for _, w := range []tbWalk{
		{name: "ebs", follow: `^/valuation/ebs(/|$)`, env: fixture("ebs"), first: []string{"/valuation/ebs"}, pages: 14, least: map[string]int{"cell": 8, "source field": 10, "table page": 20, "cleared": 35},
			drops: []string{"/valuation/ebs/scenarios: Risk margin curve; Risk-free curve; Standard approach discount curve"}},
		{name: "ifrs17", follow: `^/valuation/ifrs17(/|$)`, env: fixture("ifrs17"), first: []string{"/valuation/ifrs17"}, pages: 10, least: map[string]int{"cell": 16, "source field": 10, "table page": 10},
			// A curve in the market file, edited, is a new table of the current
			// close.
			same: `/market/2026-01-31\.yaml\.curves\[0\]\.|/curves/2026-01-31/current_discount\.csv: new`},
		{name: "us_stat", follow: `^/valuation/a_stat(/|$)`, env: fixture("us_stat_two_entities"), first: []string{"/valuation/a_stat"}, pages: 15, least: map[string]int{"cell": 11, "source field": 4, "table page": 20, "cleared": 40}},
		{name: "structure", follow: `^/structure/`, env: func(t *testing.T) *env { return groupModelEnv(t, true) }, first: []string{"/structure/entities", "/structure/mapping"}, pages: 5, least: map[string]int{"cell": 7, "cleared": 6}},
		{name: "classes", follow: `^/(assets|portfolio|asset)(/|$)`, env: starter("assets_coverage"), first: []string{"/assets/classes", "/asset/Bonds/credit", "/assets/portfolios"}, pages: 30, least: map[string]int{"source field": 40, "cleared": 20},
			drops: []string{"/asset/Bonds/principal: Amount is", "/asset/Bonds/classification: Sector; Statement schedule", "/asset/Commercial%20mortgage%20loans/classification: Sector; Statement schedule",
				"/asset/CMBS%20tranches/classification: Sector; Statement schedule", "/asset/CLO%20tranches/classification: Sector; Statement schedule", "/asset/ABS%20tranches/classification: Sector; Statement schedule"}},
		{name: "strategies", follow: `^/strategy/`, env: starter("alm"), first: []string{"/assets/strategies"}, pages: 3, least: map[string]int{"other": 12, "table page": 12, "cleared": 20}},
		{name: "term", follow: `^/product/term/`, env: products, first: []string{"/product/term/policies"}, pages: 24, least: map[string]int{"source field": 35, "table page": 15, "cleared": 40},
			drops: []string{"/product/term/balances: Premiums paid to date", "/product/term/premiums: Premium by policy year; Premium face",
				"/product/term/features: Extended term amount; Extended term endowment; Extended term expiry month; Face before the change; Face change policy year; Graded death benefit; Graded percentages; Return of premium; Return of premium interest; Return of premium paid on; Return of premium share; Return of premium years"}},
		{name: "iul", follow: `^/product/iul/`, env: products, first: []string{"/product/iul/policies"}, pages: 50, least: map[string]int{"source field": 110, "table page": 30, "rule": 3, "cleared": 60},
			// index: SP500 is index: {scenario: SP500}.
			same: `strategies\[\d\]\.index(\.scenario)?: `},
		{name: "ceded", follow: `^/(product/preneed_re/(reinsurance|features)|liabilities/deals|deal)(/|$)`, env: products, first: []string{"/product/preneed_re/reinsurance", "/product/preneed_re/reinsurance/1", "/liabilities/deals"}, pages: 9, least: map[string]int{"source field": 15, "rule": 3, "range value": 30, "range end": 15, "table page": 12, "cleared": 20},
			drops: []string{"/product/preneed_re/features: Extended term amount; Extended term endowment; Extended term expiry month; Face before the change; Face change policy year"}},
		{name: "projection", follow: `^/projection/`, env: products, first: []string{"/projection/e2e_run/dates"}, pages: 5, least: map[string]int{"source field": 1},
			// The run's first edit gives it a projection file of its own, over the
			// shared one, and writes the run file whole.
			same: `^e2e_run\.projection\.yaml\.(extends: |horizon_years: new 50$|time_step: new "monthly"$|valuation_date: new "2026-01-31"$)|^e2e_run\.yaml\.(projection: |detail: new ""$|(policy_summary|seriatim): new false$|workers: new 0$)`},
		{name: "new sales", follow: `^/product/fda/policies/new_sales`, env: func(t *testing.T) *env { e, _ := act383Sales(t, act383Years); return e }, first: []string{"/product/fda/policies/new_sales"}, pages: 2, least: map[string]int{"grid": 25, "cleared": 20}},
	} {
		t.Run(w.name, func(t *testing.T) {
			e := w.env(t)
			follow := regexp.MustCompile(w.follow)
			seen, queue, typed, dropped := map[string]bool{}, append([]string{}, w.first...), map[string]int{}, map[string]bool{}
			for len(queue) > 0 {
				route := queue[0]
				queue = queue[1:]
				if seen[route] {
					continue
				}
				seen[route] = true
				e.open(route)
				e.quietPage()
				var links []string
				e.js(`[...document.querySelectorAll("#main a[href^='#/'], #rail a[href^='#/']")].map((a) => a.getAttribute("href").slice(1).split("?")[0])`, &links)
				for _, l := range links {
					if follow.MatchString(l) && !seen[l] {
						queue = append(queue, l)
					}
				}
				e.tbPage(route, w.same, typed, dropped)
				e.tbClear(route, typed)
			}
			t.Logf("%d pages, typed in %v", len(seen), typed)
			if len(seen) < w.pages {
				t.Errorf("%d pages walked, want at least %d", len(seen), w.pages)
			}
			for k, n := range w.least {
				if typed[k] < n {
					t.Errorf("%d boxes of kind %q typed in, want at least %d", typed[k], k, n)
				}
			}
			got := slices.Sorted(maps.Keys(dropped))
			var want []string
			for _, d := range w.drops {
				at, labels, _ := strings.Cut(d, ": ")
				for _, l := range strings.Split(labels, "; ") {
					want = append(want, at+": "+l)
				}
			}
			if slices.Sort(want); !slices.Equal(got, want) {
				t.Errorf("the boxes that do not keep what is typed:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// tbTyped are the page's boxes the walk types in: a table page's cells are
// one piece of code, so its first dozen.
func (e *env) tbTyped() (all, some []tbBox) {
	e.t.Helper()
	e.js(tbBoxes, &all)
	cells := 0
	for _, b := range all {
		if b.Kind == "table page" {
			if cells++; cells > 12 {
				continue
			}
		}
		some = append(some, b)
	}
	return all, some
}

func tbAt(n int) string { return fmt.Sprintf(`window.__tb[%d]`, n) }

// tbPage types over each box of the open page and types the original back,
// saves, and compares the files but for the lines same matches.
func (e *env) tbPage(route, same string, typed map[string]int, dropped map[string]bool) {
	e.t.Helper()
	before := e.tbFiles()
	var now []tbBox
	boxes, some := e.tbTyped()
	for _, b := range some {
		e.js(tbBoxes, &now)
		if len(now) != len(boxes) || now[b.N].Value != b.Value || now[b.N].Kind != b.Kind {
			e.t.Errorf("%s: %s %q: the page is not as it was before its boxes were typed in", route, b.Kind, b.Label)
			break
		}
		other := tbOther(b.Value)
		e.tbKeys(tbAt(b.N), other)
		var dialog bool
		e.js(`(() => { const d = document.querySelector("dialog[open]"); if (d) [...d.querySelectorAll("button")].find((b) => b.textContent === "Cancel").click(); return !!d; })()`, &dialog)
		e.js(tbBoxes, &now)
		if dialog || b.N >= len(now) || now[b.N].Value != other {
			dropped[route+": "+b.Label] = true
			e.act350Drop()
			e.reload()
			e.quietPage()
			continue
		}
		e.tbKeys(tbAt(b.N), b.Value)
		typed[b.Kind]++
	}
	var unsaved, saved bool
	e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &unsaved)
	if unsaved {
		if e.js(saveClick, &saved); !saved {
			var why string
			e.js(`window.__saveError || ""`, &why)
			e.t.Errorf("%s: every box as it was, and Save is refused: %s %s", route, e.banners(), why)
		}
	}
	var wrote []string
	for _, d := range strings.Split(tbDiff(tbLeaves(before), tbLeaves(e.tbFiles())), "\n") {
		if d != "" && (same == "" || !regexp.MustCompile(same).MatchString(d)) {
			wrote = append(wrote, d)
		}
	}
	if len(wrote) > 0 {
		e.t.Errorf("%s: every box typed back, and Save wrote\n%s", route, strings.Join(wrote, "\n"))
	}
	e.noErrors(route)
	e.tbReset(before)
}

func (e *env) tbReset(files map[string]string) {
	e.t.Helper()
	e.tbRestore(files)
	e.act350Drop()
	e.reload()
	e.quietPage()
}

// tbClear clears every box of the page that holds something, once alone and
// once with another value typed first, and saves each time: Save sends the
// same and the files hold the same, taken or refused. A box whose clearing
// draws other boxes, or that is filled again, is left out of both.
func (e *env) tbClear(route string, typed map[string]int) {
	e.t.Helper()
	before := e.tbFiles()
	skip := map[int]bool{}
	pass := func(first bool) (sent string, leaves map[string]string, n int, ok bool) {
		boxes, some := e.tbTyped()
		var now []tbBox
		for _, b := range some {
			// (A range's end cleared refuses Save, until the next row typed in
			// draws the table again with the end it kept: TestRangeEndCleared.)
			if b.Value == "" || skip[b.N] || b.Kind == "range end" {
				continue
			}
			if first {
				e.tbKeys(tbAt(b.N), tbOther(b.Value))
				if e.js(tbBoxes, &now); len(now) != len(boxes) {
					skip[b.N] = true
					return "", nil, 0, false
				}
			}
			e.tbKeys(tbAt(b.N), "")
			var dialog bool
			e.js(`!!document.querySelector("dialog[open]")`, &dialog)
			if e.js(tbBoxes, &now); dialog || len(now) != len(boxes) || now[b.N].Value != "" {
				skip[b.N] = true
				return "", nil, 0, false
			}
			n++
		}
		if n == 0 {
			return "", nil, 0, true
		}
		// (What a document's save sends, its keys in one order.)
		e.js(`(() => {
			const f = window.fetch, order = (x) => Array.isArray(x) ? x.map(order) : x && typeof x === "object" ? Object.fromEntries(Object.keys(x).sort().map((k) => [k, order(x[k])])) : x;
			window.__sent = [];
			window.fetch = (...a) => {
				if (a[1]?.method === "POST" && /^\/api\/(doc|valuation|structure|projection|run)\b/.test(String(a[0]))) { const b = JSON.parse(a[1].body); window.__sent.push(String(a[0]) + " " + JSON.stringify(order(b.values || b.edits || b))); }
				return f(...a);
			};
			document.getElementById("btnSave").click();
		})()`, nil)
		e.js(`new Promise((r) => setTimeout(r, 300))`, nil)
		e.quietPage()
		e.js(`[...new Set(window.__sent)].sort().join("\n")`, &sent)
		return sent, tbLeaves(e.tbFiles()), n, true
	}
	run := func(first bool) (string, map[string]string, int) {
		for {
			sent, leaves, n, ok := pass(first)
			e.errors = nil // a refusal's own
			if ok && n == 0 {
				return "", nil, 0
			}
			e.tbReset(before)
			if ok {
				return sent, leaves, n
			}
		}
	}
	sentA, a, n := run(false)
	if n > 0 {
		alone := len(skip)
		sentB, b, _ := run(true)
		if len(skip) > alone { // one left out of the second is left out of the first
			sentA, a, n = run(false)
		}
		typed["cleared"] += n
		if d := tbDiff(a, b); d != "" {
			e.t.Errorf("%s: typed and then cleared, the files are not what the boxes cleared save\n%s", route, d)
		} else if sentA != sentB {
			i := 0
			for i < min(len(sentA), len(sentB)) && sentA[i] == sentB[i] {
				i++
			}
			from := max(0, i-100)
			e.t.Errorf("%s: typed and then cleared, Save sends\n…%.300s\nand the boxes cleared\n…%.300s", route, sentB[from:], sentA[from:])
		}
	}
}
