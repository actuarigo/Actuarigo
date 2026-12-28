//go:build e2e

package e2e

import (
	"encoding/csv"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// ACT-428: a list of numbers typed or pasted as text split a number at its
// thousands comma: 1,000 was two years of sales, 1 and 0, and said saved.

const act428How = ", and separate values with a space, a new line or a comma and a space"

var act428Sold = regexp.MustCompile(`policies_per_year: ([^\s,}]+)`)

// act428Premiums are the fda_nb line's premiums a calendar year, from 2027,
// run from the model's files.
func (e *env) act428Premiums(n int) []float64 {
	e.t.Helper()
	rows, err := csv.NewReader(strings.NewReader(e.act383Run("fda_nb"))).ReadAll()
	if err != nil {
		e.t.Fatal(err)
	}
	col := -1
	for i, h := range rows[0] {
		if strings.EqualFold(h, "premiums") || strings.EqualFold(h, "premium") {
			col = i
		}
	}
	if col < 0 {
		e.t.Fatalf("no premium column in %v", rows[0])
	}
	out := make([]float64, n)
	for i, r := range rows[1:] { // the first row is February 2026
		if y := (i+1)/12 - 1; y >= 0 && y < n {
			x, err := strconv.ParseFloat(r[col], 64)
			if err != nil {
				e.t.Fatal(err)
			}
			out[y] += x
		}
	}
	return out
}

// Sales by year as text: a number with a comma in it is refused and named,
// with what to type; the numbers typed so are saved and are what the run uses.
func TestSalesByYearThousandsComma(t *testing.T) {
	e, open := act383Sales(t, act383Years)
	const grid = `#ns-sales [data-sheet="Sales by year"]`
	files := moreFiles(e.td)
	for _, c := range []struct{ text, said string }{
		{"1,000\n2,000\n3,000", "Must be a number in Single premium sold, row 1 — you typed 1,000: type 1000" + act428How},
		{"100 1,000 300", "row 2 — you typed 1,000: type 1000" + act428How},
		{"100, 1,000, 300", "row 2 — you typed 1,000: type 1000" + act428How},
		{"0,05", "row 1 — you typed 0,05: type 0.05" + act428How},
		{"100,200", "row 1 — you typed 100,200"},
		{"1\u00a0000\n2\u202f000", "type 1000" + act428How},
	} {
		e.act383Text(grid, c.text)
		var saved bool
		e.js(saveClick, &saved)
		if b := e.banners(); saved || !strings.Contains(b, c.said) {
			t.Errorf("%q: saved %v, the page says %q, want %q", c.text, saved, b, c.said)
		}
		if d := act350Texts(files, moreFiles(e.td)); d != "" {
			t.Errorf("%q: the files changed:\n%s", c.text, d)
		}
	}
	for _, text := range []string{"1000\n2000\n3000", "1000, 2000, 3000", "1000 2000;3000"} {
		e.act383Text(grid, text)
		e.salesSave()
		var sold []string
		for _, m := range act428Sold.FindAllStringSubmatch(e.readFile("plan.yaml"), -1) {
			sold = append(sold, m[1])
		}
		if strings.Join(sold, " ") != "1000 2000 3000" {
			t.Errorf("%q: the plan sells %v", text, sold)
		}
		p := e.act428Premiums(4)
		if p[0] <= 0 || p[1] < 1.99*p[0] || p[1] > 2.01*p[0] || p[2] < 2.99*p[0] || p[2] > 3.01*p[0] || p[3] != 0 {
			t.Errorf("%q: the run's premiums from 2027: %v, want 1 : 2 : 3 : 0", text, p)
		}
		open()
	}
}

// A blank line of a pasted column keeps its place: that year sells nothing.
// It was left out, and every later year's sales moved up a year.
func TestSalesByYearBlankLine(t *testing.T) {
	e, open := act383Sales(t, act383Years)
	for _, c := range []struct {
		text, sold string
		first      int // the first year that sells
	}{
		{"100\n\n300", "100 0 300", 0},
		{"100, , 300", "100 0 300", 0},
		{"\n100\n\n300\n\n", "0 100 0 300", 1},
	} {
		e.act383Text(`#ns-sales [data-sheet="Sales by year"]`, c.text)
		e.salesSave()
		var sold []string
		for _, m := range act428Sold.FindAllStringSubmatch(e.readFile("plan.yaml"), -1) {
			sold = append(sold, m[1])
		}
		if strings.Join(sold, " ") != c.sold {
			t.Errorf("%q: the plan sells %v, want %s", c.text, sold, c.sold)
		}
		p, i := e.act428Premiums(5), c.first
		if p[i] <= 0 || p[i+1] != 0 || p[i+2] < 2.99*p[i] || p[i+2] > 3.01*p[i] || p[i+3] != 0 || i == 1 && p[0] != 0 {
			t.Errorf("%q: the run's premiums from 2027: %v", c.text, p)
		}
		open()
	}
}

// The other lists: each refuses 1,000 by name, nothing written, and takes the
// same numbers without it.
func TestNumberListsThousandsComma(t *testing.T) {
	t.Run("sales by period, a line with no tab", func(t *testing.T) {
		e, _ := act383Sales(t, act383Periods)
		const grid = `#ns-sales [data-sheet="Sales by period"]`
		files := moreFiles(e.td)
		e.act383Text(grid, "2026-02 2026-12 5,000 month 0")
		e.act383Said("in Amount, row 1 — you typed 5,000: type 5000"+act428How, files)
		e.act383Text(grid, "2026-02\t2026-12\t5,000\tmonth\t0")
		e.act383Said("in Amount, row 1 — you typed 5,000: type 5000. Then save again.", files)
		e.act383Text(grid, "2026-02, 2026-12, 5000, month, 0")
		e.salesSave()
		if got := e.readFile("plan.yaml"); !strings.Contains(got, "issues:\n  - {from: 2026-02, to: 2026-12, policies_per_month: 5000}\nsize:") {
			t.Errorf("the plan:\n%s", got)
		}
	})
	t.Run("a range editor's list, typed and pasted", func(t *testing.T) {
		e := newCoverageEnv(t)
		file := filepath.Join(e.td, "assets_scheduled", "class_assumptions.yaml")
		e.open("/doc/asset_class/" + enc(file))
		e.wait(`!!document.querySelector('[id="field-prepayment.cpr"] [data-ranges] [data-paste]')`)
		files := moreFiles(e.td)
		put := func(text string, paste bool) {
			e.js(`(() => { const r = document.querySelector('[id="field-prepayment.cpr"] [data-ranges]'); let i = r.querySelector("input.mono"); if (i.classList.contains("hidden")) r.querySelector("[data-paste]").click(); i = r.querySelector("input.mono");
				i.focus(); i.select();
				if (`+strconv.FormatBool(paste)+`) { const d = new DataTransfer(); d.setData("text", `+jsonString(text)+`); i.dispatchEvent(new ClipboardEvent("paste", { clipboardData: d, bubbles: true, cancelable: true })); } else { i.value = `+jsonString(text)+`; i.dispatchEvent(new Event("change", { bubbles: true })); }
				return true; })()`, nil)
		}
		for _, c := range []struct {
			text  string
			paste bool
			said  string
		}{
			{"0.01, 1,000, 0.03", false, "you typed 1,000: type 1000" + act428How},
			{"0,01\n0,02", true, "you typed 0,01: type 0.01" + act428How},
			{"1 000\n2 000", true, "you typed 1 000: type 1000" + act428How},
			{"0.01\n\n0.03", true, "Must be a number in place 2 of the list — you typed a blank"},
			{"\n0.01\n0.03", true, "Must be a number in place 1 of the list — you typed a blank"},
			{"0.01, , 0.03", false, "Must be a number in place 2 of the list — you typed a blank"},
		} {
			put(c.text, c.paste)
			e.act383Said(c.said, files)
		}
		put("0.01\n0.02\n0.03\n\n", true) // blank lines at the end are none
		e.js(saveClick, new(bool))
		if got := string(mustRead(t, file)); !strings.Contains(got, "value: [0.01, 0.02, 0.03]") {
			t.Errorf("pasted, the file:\n%s", got)
		}
	})
	t.Run("a range editor's columns", func(t *testing.T) {
		e := newEnv(t)
		e.open("/home")
		e.mount(`return ui.rangeEditor({ name: "Charges", cell: "policy year", columns: [{ name: "Current", label: "Current" }, { name: "Guaranteed", label: "Guaranteed" }],
			values: [[1, 2], [3, 4]], onChange: (v) => { window.out = v; } });`)
		put := func(text string) (out, said string) {
			e.js(`(() => { window.out = null; const a = document.querySelector('#harness textarea[aria-label="Charges as columns"]'); a.value = `+jsonString(text)+`; a.dispatchEvent(new Event("change")); return true; })()`, nil)
			e.js(`document.querySelector("#harness [data-list-err]").textContent`, &said)
			return e.out(), said
		}
		for text, want := range map[string]string{
			"1,000\t2\n3\t4": "Must be a number in Current, line 1 — you typed 1,000: type 1000",
			"1 2\n3 4,000":   "Must be a number in Guaranteed, line 2 — you typed 4,000: type 4000" + act428How,
			"1\t\n3\t4":      "Must be a number in Guaranteed, line 1 — you typed a blank",
			"1\t2\n\n3\t4":   "Must be a number in Current, line 2 — you typed a blank",
		} {
			if out, said := put(text); out != "null" || said != want {
				t.Errorf("%q: gave %s, says %q, want %q", text, out, said, want)
			}
		}
		for _, text := range []string{"1000\t2\n3\t4", "1000, 2\n3 4", "1000\t2\n3\t4\n\n"} {
			if out, said := put(text); out != "[[1000,3],[2,4]]" || said != "" {
				t.Errorf("%q: gave %s, says %q", text, out, said)
			}
		}
	})
	t.Run("a strategy bucket's term band in a sensitivity", func(t *testing.T) {
		e, model := sn3aEnv(t, "alm", `{name: "hold", strategy: "none"}`)
		bases, _ := filepath.Glob(filepath.Join(model, "strategies", "starter_fixed.yaml"))
		if len(bases) != 1 {
			t.Fatalf("the model's strategy: %v", bases)
		}
		writeTo(t, bases[0], mixStrategy)
		e.open("/sensitivity/hold/strategy")
		e.wait(`!!document.getElementById("sens-strategy")`)
		e.js(`(() => { const s = document.querySelector("#sens-strategy select"); s.value = "*variant"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
		e.wait(`location.hash.startsWith("#/sensitivity/hold/strategy/") && !!document.querySelector(".kpage")`)
		const box = "[data-item-groups=buckets] [data-row='term_band'] input"
		var at string
		e.js(`(async () => { const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
			for (const a of [...new Set([...document.querySelectorAll('a[href^="#/sensitivity/hold/strategy/"]')].map((x) => x.getAttribute("href")))]) { location.hash = a; for (let i = 0; i < 20; i++) { await sleep(100); if (document.querySelector("[data-item-groups=buckets]")) return a.slice(1); } }
			return ""; })()`, &at)
		if at == "" {
			t.Fatal("no section draws the buckets")
		}
		e.open(at)
		e.wait(`!!document.querySelector("[data-item-groups=buckets] [data-row='term_band'] .src")`)
		if !e.has(box + ":not([readonly])") {
			e.sensPick("[data-item-groups=buckets] [data-row='term_band']", "value")
			e.wait(`!!document.querySelector("` + box + `:not([readonly])")`)
		}
		files := moreFiles(model)
		e.act350Type(box, "0,5")
		var saved bool
		e.js(saveClick, &saved)
		if d := act350Texts(files, moreFiles(model)); saved || d != "" || !strings.Contains(e.banners(), "you typed 0,5: type 0.5 for one number, or 0, 5 for two") {
			t.Errorf("0,5: saved %v, the page says %q, the files changed:\n%s", saved, e.banners(), d)
		}
		e.act350Type(box, "0, , 6")
		e.js(saveClick, &saved)
		if d := act350Texts(files, moreFiles(model)); saved || d != "" || !strings.Contains(e.banners(), "you typed a blank") {
			t.Errorf("0, , 6: saved %v, the page says %q, the files changed:\n%s", saved, e.banners(), d)
		}
		e.act350Type(box, "0, 6")
		e.saveNow("0, 6")
		if d := act350Texts(files, moreFiles(model)); !regexp.MustCompile(`term_band: \[0, 6\]|term_band:\s+- 0\s+- 6`).MatchString(d) {
			t.Errorf("0, 6: the files changed:\n%s", d)
		}
	})
}

// Every text view of a grid and every paste box the pages draw, found by
// opening each page the pages link to: 1,000 is said not to be a number,
// never split; a blank line keeps its place (a grid of one column) or is said
// (a paste box), and the values after it never move up. A box the walk cannot
// bring on screen fails it, and so does a kind of page with fewer than it has.
func TestEveryNumberListRefusesAComma(t *testing.T) {
	type counts struct{ Grid, Ranges int }
	walk := func(e *env, roots []string, within ...string) (pages int, found counts) {
		t.Helper()
		seen, todo := map[string]bool{}, roots
		defer func() { pages = len(seen) }()
		for len(todo) > 0 {
			page := todo[0]
			todo = todo[1:]
			if seen[page] {
				continue
			}
			seen[page] = true
			// (The route may lead on to the page's first section.)
			var at string
			e.js(`(async () => { if (location.hash !== `+jsonString("#"+page)+`) { const went = new Promise((r) => addEventListener("hashchange", r, { once: true })); location.hash = `+jsonString(page)+`; await went; await new Promise((r) => setTimeout(r, 0)); } return true; })()`, nil)
			e.quietPage()
			e.js(`location.hash.slice(1).split("?")[0]`, &at)
			if at != page && seen[at] {
				continue
			}
			seen[at] = true
			var links []string
			e.js(`[...document.querySelectorAll('a[href^="#/"]')].map((a) => a.getAttribute("href").slice(1).split("?")[0]).filter((h) => !h.includes("/table:"))`, &links)
			for _, l := range links {
				for _, w := range within {
					if l == w || strings.HasPrefix(l, w+"/") {
						todo = append(todo, l)
					}
				}
			}
			var got []struct{ Kind, Name, Said, Blank string }
			e.js(`(() => { const out = [];
				const put = (kind, name, box, host) => { box.value = Array(8).fill("1,000").join(box.matches("textarea") ? "\t" : " "); box.dispatchEvent(new Event("change", { bubbles: true })); const o = { Kind: kind, Name: name, Said: host.querySelector("[data-list-err]")?.textContent || "", Blank: "" }; out.push(o); return o; };
				const line = (x) => Array(8).fill(x).join("\t");
				const blankGrid = (g) => { const a = g.querySelector("textarea"); a.value = "1\n\n3"; a.dispatchEvent(new Event("change", { bubbles: true })); g.querySelector("[data-sheet-text]").click();
					if (g.querySelectorAll('input.cell[data-row="0"]').length !== 1) return "rows"; return [0, 1, 2].map((r) => g.querySelector('input.cell[data-row="' + r + '"]')?.value).join("|"); };
				const blankBox = (g) => { const b = g.querySelector(".mono");
					if (b.matches("textarea")) { b.value = line("1") + "\n\n" + line("3"); b.dispatchEvent(new Event("change", { bubbles: true })); }
					else { b.focus(); b.select(); const d = new DataTransfer(); d.setData("text", "1\n\n3"); b.dispatchEvent(new ClipboardEvent("paste", { clipboardData: d, bubbles: true, cancelable: true })); }
					return g.querySelector("[data-list-err]")?.textContent || ""; };
				const shown = (kind, name, b) => { for (let d = b.closest("details"); d; d = d.parentElement.closest("details")) d.open = true;
					for (let x = b; x && x.id !== "main"; x = x.parentElement) if (getComputedStyle(x).display === "none") x.parentElement.querySelector("button")?.click(); // Advanced, closed
					if (!b.getClientRects().length) out.push({ Kind: kind, Name: name, Said: "not on screen", Blank: "" }); return b.getClientRects().length > 0; };
				for (const g of document.querySelectorAll("#main .ksheet")) { const b = g.querySelector("[data-sheet-text]"), name = g.dataset.sheet; if (!b || !shown("grid", name, b)) continue; b.click(); put("grid", name, g.querySelector("textarea"), g).Blank = blankGrid(g); }
				for (const g of document.querySelectorAll("#main .ranges")) { const b = g.querySelector("[data-paste]"), name = g.dataset.ranges; if (!b || !shown("ranges", name, b)) continue; b.click(); put("ranges", name, g.querySelector(".mono"), g).Blank = blankBox(g); }
				return out; })()`, &got)
			for _, g := range got {
				if g.Kind == "grid" {
					found.Grid++
				} else {
					found.Ranges++
				}
				if !strings.Contains(g.Said, "you typed 1,000: type 1000") {
					t.Errorf("%s, %s %q says %q", page, g.Kind, g.Name, g.Said)
				}
				// (A grid of several columns has rows that say their own place.)
				if g.Blank != "rows" && g.Blank != "1||3" && !strings.Contains(g.Blank, "you typed a blank") {
					t.Errorf("%s, %s %q, a blank line: %q", page, g.Kind, g.Name, g.Blank)
				}
			}
			if len(got) > 0 {
				e.act350Drop()
				e.open("/home") // the texts go with the page
			}
		}
		return 0, found
	}
	// want are the lists the pages have today: fewer is a page the walk no
	// longer reaches, or a list it no longer sees.
	check := func(kind string, want counts, pages int, found counts) {
		t.Logf("%s: %d pages, %+v", kind, pages, found)
		if found.Grid < want.Grid || found.Ranges < want.Ranges {
			t.Errorf("%s: the walk found %+v on %d pages, fewer than the pages have (%+v)", kind, found, pages, want)
		}
	}
	sales, _ := act383Sales(t, act383Years)
	n, found := walk(sales, []string{"/product/fda"}, "/product/fda")
	check("new sales", counts{Grid: 2}, n, found)

	products := newEnv(t)
	products.open("/liabilities/products")
	n, found = walk(products, []string{"/liabilities/products"}, "/product")
	check("products", counts{Ranges: 18}, n, found)

	assets := newCoverageEnv(t)
	assets.open("/assets/classes")
	n, found = walk(assets, []string{"/assets/classes", "/assets/portfolios", "/doc/asset_class/" + enc(filepath.Join(assets.td, "assets_scheduled", "class_assumptions.yaml"))}, "/assets", "/portfolio", "/class", "/doc/asset_class")
	check("asset classes and portfolios", counts{Ranges: 5}, n, found)

	starter, _ := starterEnv(t, nil)
	starter.open("/assets/strategies")
	n, found = walk(starter, []string{"/assets/strategies"}, "/strategy")
	check("strategies", counts{Ranges: 2}, n, found)
	// No list of numbers as text on these today; one added is walked.
	n, found = walk(starter, []string{"/valuation/us_stat", "/valuation/bermuda_ebs", "/valuation/ifrs17"}, "/valuation")
	check("valuations", counts{}, n, found)

	sens, _ := sn3aEnv(t, "alm", `{name: "hold", strategy: "none"}`)
	sens.open("/sensitivity/hold/strategy")
	n, found = walk(sens, []string{"/sensitivity/hold/strategy"}, "/sensitivity/hold")
	check("sensitivities", counts{}, n, found)
}
