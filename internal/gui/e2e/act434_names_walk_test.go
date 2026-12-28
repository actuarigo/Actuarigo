//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/goccy/go-yaml"
)

// namePlace is one place a page has the user name an item of a keyed list:
// how to get to its name box, and the name of another item typed there.
type namePlace struct {
	what  string // the item, and Add, Rename or Duplicate
	lists string // the schema's lists and maps it names items of ("kind.key", space between)
	route string
	at    func(e *env) // from the route to the name box (nil: it is there)
	box   string       // the name box
	name  string       // a name another item has
	ok    string       // a dialog's button ("": typed in place, then Save)
	both  string       // a product's file, always written: it holds both items, and Home says why the product does not run
}

const nameBox = `dialog input[aria-label="Name"]`

// nameUsed are the words that refuse a name in use, whichever the place.
var nameUsed = regexp.MustCompile(`[^|]*(" is already used|is already in use\.|is used twice|both write the output column|Another treaty is called)[^|]*`)

// nameWalk tries each place in turn on e: the name is refused in words, and
// no YAML or CSV of the model changes. It returns what each list was tried
// for.
func nameWalk(t *testing.T, e *env, places []namePlace) {
	t.Helper()
	files := func() map[string]string {
		out := map[string]string{}
		filepath.WalkDir(e.td, func(p string, d os.DirEntry, err error) error {
			if ext := filepath.Ext(p); err == nil && !d.IsDir() && (ext == ".yaml" || ext == ".csv") {
				raw, _ := os.ReadFile(p)
				out[p] = string(raw)
			}
			return nil
		})
		return out
	}
	for _, p := range places {
		if p.lists != "" && !slices.ContainsFunc(strings.Fields(p.lists), func(k string) bool { return modelNames(e.td, k, p.name) }) {
			t.Errorf("%s: no file of the model has an item named %s in %s", p.what, p.name, p.lists)
		}
		// A page of its own each time: an edit refused is not carried on.
		if e.loaded {
			e.quietPage()
			e.js(`(async () => { (await import("./shell.js")).shell.setDirty(false); return true; })()`, nil)
			e.loaded = false
		}
		if err := chromedp.Run(e.ctx, chromedp.Navigate("about:blank")); err != nil {
			t.Fatal(err)
		}
		e.open(p.route)
		if p.at != nil {
			p.at(e)
		}
		e.wait("!!document.querySelector(" + jsString(p.box) + ")")
		e.quietPage()
		was := files()
		e.typeIn(p.box, p.name)
		if p.ok != "" {
			e.click("dialog", p.ok)
		}
		// The words are read where they are said: beside the box typed in,
		// in the dialog, or in the save's answer; Home for a product's list.
		said := ""
		read := func(sel string) {
			var s string
			e.js(`(() => { const box = document.querySelector(`+jsString(p.box)+`); const near = box && box.closest("dialog, td, tr, .row, [data-part]");
				return [near, ...document.querySelectorAll(`+jsString(sel)+`)].filter(Boolean).map((x) => x.textContent).join("|"); })()`, &s)
			said += "|" + s
		}
		read("#banners .banner, .toast")
		if p.ok == "" {
			e.save()
			if p.both != "" {
				e.open("/home")
				e.wait(`/Skips /.test(document.getElementById("main").innerText)`)
				read("#main")
			}
			read("#banners .banner, .toast")
		}
		words := nameUsed.FindString(said)
		if words == "" {
			t.Errorf("%s: %q is not refused in words: %.400s", p.what, p.name, said)
		}
		now := files()
		for f, text := range now {
			if p.both != "" && f == filepath.Join(e.td, p.both) {
				if n := strings.Count(text, "name: "+p.name+"\n") + strings.Count(text, "name: "+p.name+","); n != 2 {
					t.Errorf("%s: %s holds %d named %s, want both", p.what, p.both, n, p.name)
				}
				continue
			}
			if was[f] != text {
				t.Errorf("%s: %q written to %s:\n%.1500s", p.what, p.name, strings.TrimPrefix(f, e.td), text)
			}
		}
		for f, text := range was { // as it was, for the next place
			if now[f] != text {
				os.WriteFile(f, []byte(text), 0o644)
			}
		}
		t.Logf("%s: %q", p.what, strings.TrimSpace(words))
	}
}

// modelNames reports whether a file under td has an item named name in the
// schema's list or map key ("kind.key").
func modelNames(td, key, name string) bool {
	_, path, _ := strings.Cut(key, ".")
	var has func(v any, at []string) bool
	has = func(v any, at []string) bool {
		if list, ok := v.([]any); ok && len(at) > 0 {
			return slices.ContainsFunc(list, func(x any) bool { return has(x, at) })
		}
		if m, ok := v.(map[string]any); ok && len(at) > 0 {
			return has(m[at[0]], at[1:])
		}
		switch v := v.(type) {
		case map[string]any:
			_, ok := v[name]
			return ok
		case []any:
			return slices.ContainsFunc(v, func(x any) bool { m, _ := x.(map[string]any); return m["name"] == name })
		}
		return false
	}
	found := false
	filepath.WalkDir(td, func(p string, d os.DirEntry, err error) error {
		if err == nil && !found && filepath.Ext(p) == ".yaml" {
			raw, _ := os.ReadFile(p)
			var doc map[string]any
			if yaml.Unmarshal(raw, &doc) == nil {
				found = has(doc, strings.Split(strings.ReplaceAll(path, "[]", ""), "."))
			}
		}
		return nil
	})
	return found
}

func (e *env) menuPick(sel, item string) {
	e.t.Helper()
	e.wait("!!document.querySelector(" + jsString(sel) + ")")
	e.clickSel(sel)
	e.wait(`[...document.querySelectorAll(".kmenu button")].some((b) => b.textContent.trim() === ` + jsString(item) + `)`)
	e.js(`[...document.querySelectorAll(".kmenu button")].find((b) => b.textContent.trim() === `+jsString(item)+`).click(), true`, nil)
}

func click(sel string) func(*env) {
	return func(e *env) { e.wait("!!document.querySelector(" + jsString(sel) + ")"); e.clickSel(sel) }
}

func menu(sel, item string) func(*env) { return func(e *env) { e.menuPick(sel, item) } }

// The places, by the model each is tried on.
func productPlaces() []namePlace {
	guarantee := func(e *env) {
		e.wait("!!document.querySelector(" + jsString(sgItem("min85")) + ")")
		e.openGuarantee("min85")
	}
	const itemName = `[data-row="name"] input`
	return []namePlace{
		{what: "an FIA's index strategy, Rename", lists: "liability.fixed_indexed_annuity.strategies", route: "/product/fia/strategies/1", box: itemName, name: "SP500_CAP"},
		{what: "an IUL's index strategy, Rename", lists: "liability.indexed_universal_life.strategies", route: "/product/iul/strategies/1", box: itemName, name: "SP500_CAP"},
		{what: "an expense, Rename", lists: "liability.expenses.items", route: "/product/fia/expenses/1", box: itemName, name: "Acquisition per policy", both: "liability_assumptions_fia.yaml"},
		{what: "a commission, Rename", lists: "liability.commissions.items", route: "/product/fia/commissions/1", box: itemName, name: "First-year commission", both: "liability_assumptions_fia.yaml"},
		{what: "a secondary guarantee, Rename", lists: "liability.universal_life.secondary_guarantees liability.indexed_universal_life.secondary_guarantees", route: "/product/ulsg/features/secondary_guarantees", at: guarantee,
			box: sgItem("min85") + ` [data-part="name"] input[aria-label="Name"]`, name: "nlg", both: "liability_assumptions_ulsg.yaml"},
		{what: "a treaty, Rename", lists: "reinsurance.treaties", route: "/product/preneed_re/reinsurance/1", box: `#treaty-page [data-row="name"] input`, name: "coins_mp5_50"},
		{what: "a product, Duplicate", lists: "projection.lines_of_business", route: "/liabilities/products", at: func(e *env) {
			e.wait(`!!document.querySelector("[data-line='term'] .acts")`)
			e.js(`[...document.querySelectorAll("[data-line='term'] .acts button")].find((b) => b.textContent === "Duplicate").click(), true`, nil)
		}, box: nameBox, name: "spia", ok: "Duplicate"},
		{what: "a sensitivity, Rename", lists: "sensitivities.sensitivities", route: "/sensitivities/all", at: menu("[data-row-more=lapse_down_20]", "Rename…"), box: nameBox, name: "mort_up_10", ok: "Rename"},
		{what: "a sensitivity, Duplicate", lists: "sensitivities.sensitivities", route: "/sensitivities/all", at: menu("[data-row-more=lapse_down_20]", "Duplicate…"), box: nameBox, name: "mort_up_10", ok: "Create"},
		{what: "a projection, Rename", route: "/home", at: func(e *env) { e.rowAct("e2e_run", "rename") }, box: nameBox, name: "other", ok: "Rename"},
		{what: "a projection, Duplicate", route: "/home", at: func(e *env) { e.rowAct("e2e_run", "duplicate") }, box: nameBox, name: "other", ok: "Duplicate"},
		{what: "a format's attribute, Rename", route: "/assets/formats/edit?layout=" + "%LAYOUT%", box: `input[aria-label="Attribute name for Issuer Type"]`, name: "zone"},
	}
}

func riderPlaces() []namePlace {
	return []namePlace{{what: "a rider, Rename", lists: "liability.riders", route: "/product/rterm/riders/1", box: `[data-row="name"] input`, name: "ADB", both: "riders_term.yaml"}}
}

func incomePlaces() []namePlace {
	return []namePlace{{what: "a lifetime income rider, Rename", lists: "liability.account_value.contract.glwb liability.fixed_indexed_annuity.contract.glwb", route: "/product/fdatwo/riders/1", box: `.kincome [data-row="name"] input`, name: "INC5", both: "e2e_glwb_two.yaml"}}
}

func strategyPlaces() []namePlace {
	return []namePlace{
		{what: "a strategy's bond, Rename", lists: "strategy.templates strategy.weights strategy.weights_by_projection_year[].weights strategy.targets_by_projection_year[].weights", route: "/strategy/names_mix", box: `input[aria-label="Name of bond 2"]`, name: "corp_a_10y"},
		{what: "a strategy's bond named as its cash share", route: "/strategy/names_mix", box: `input[aria-label="Name of bond 2"]`, name: "cash"},
		{what: "a strategy's bucket, Rename", lists: "strategy.buckets strategy.targets strategy.targets_by_projection_year[].targets strategy.weights_by_projection_year[].targets", route: "/strategy/names_mix", box: `input[aria-label="Name of bucket 2"]`, name: "short"},
		{what: "a strategy, New", lists: "projection.asset_strategies", route: "/assets/strategies", at: click("#new-strategy"), box: "dialog #strategy-name", name: "names_mix", ok: "Create"},
		{what: "a portfolio, New", lists: "projection.asset_portfolios", route: "/assets/portfolios", at: click("#new-portfolio"), box: "dialog #portfolio-name", name: "starter", ok: "Create"},
	}
}

func ebsPlaces() []namePlace {
	return []namePlace{
		{what: "EBS, a rating in Annual default rate by rating, Rename", lists: "asset_overlay.replace.defaults.by_rating", route: "/valuation/ebs/assets/costs",
			box: `[data-table="rules:replace.defaults.by_rating"] tbody tr:nth-child(2) input.ctext`, name: "A"},
		{what: "a file's page, a map of names and numbers, Rename", lists: "asset_overlay.replace.defaults.by_rating", route: "/doc/asset_overlay/%RULES%", at: func(e *env) { e.advanced(true) }, box: `[id="field-replace.defaults.by_rating"] .rowtable tr:nth-child(2) input[aria-label="name"]`, name: "A"},
	}
}

func structurePlaces() []namePlace {
	return []namePlace{
		{what: "a legal entity, Rename", lists: "entities.entities", route: "/structure/entities", box: `[data-entity-name="a"]`, name: "b"},
		{what: "a legal entity, Add", lists: "entities.entities", route: "/structure/entities", at: click("#add-entity"), box: nameBox, name: "b", ok: "Add"},
		{what: "a block, Rename", lists: "blocks.blocks", route: "/structure/entities", at: menu(`[data-row-menu="block:a_wl"]`, "Rename"), box: nameBox, name: "a_term", ok: "Rename"},
		{what: "a valuation, Rename", route: "/home", at: func(e *env) {
			e.wait(`!!document.querySelector('[data-valuation="a_stat"] [data-act="rename"], [data-valuation="a_stat"] [data-more], [data-valuation="a_stat"] .more')`)
			e.js(`(() => { const r = document.querySelector('[data-valuation="a_stat"]'); (r.querySelector('[data-act="rename"]') || r.querySelector("[data-more], .more")).click(); const x = r.querySelector('[data-act="rename"]'); if (!document.querySelector("dialog") && x) x.click(); return true; })()`, nil)
		}, box: "dialog #valuation-rename", name: "b_stat", ok: "Rename"},
		{what: "US statutory, an aggregation set, Rename", lists: "valuation.us_stat.vm20.subgroups", route: "/valuation/a_stat/liabilities/aggregation", at: click("#add-set"), box: setName("set"), name: "ulsg_and_wl"},
		{what: "US statutory, an exclusion test group, Combine groups…", lists: "valuation.us_stat.vm20.exclusion_groups", route: "/valuation/a_stat/liabilities/exclusion_groups", at: func(e *env) {
			click("#combine-groups")(e)
			click(`dialog input[data-block="a_term"]`)(e)
		}, box: "dialog [data-combine-name]", name: "ulsg_wl", ok: "Combine"},
	}
}

// noNameTyped are the schema's lists of named items and maps no page has the
// user name an item of, and why.
var noNameTyped = map[string]string{
	"market.curves":                                     "each curve's name is the page's own (valuation_scenarios.go)",
	"market.parameters":                                 "no page writes one",
	"segments.segments":                                 "the structure pages name blocks; a segment follows its block",
	"projection.asset_portfolios[].classes":             "New asset class asks it (askName, its taken names: TestNamesAskedKnowThoseTaken)",
	"asset_overlay.reinvest_as.mix":                     "the program's own rules files; no page writes one",
	"asset_overlay.replace.templates":                   "What it buys, the strategy page's table",
	"financials.nier_by_line":                           "a row for each product: no name typed",
	"generator.starting_curve.values":                   "a row for each tenor",
	"liability.dividends.scale_scalar_by_calendar_year": "a table's calendar years",
	"valuation.us_stat.vm20.index_funds":                "a row for each index the products credit on",
}

// ACT-434, the class: at every place a page has the user name an item of a
// list kept by name, a name another item has is refused in words, on Add
// and on Rename, and nothing is written (a product's own list: both items
// are, and Home says why the product does not run).
func TestNamesInUseProducts(t *testing.T) {
	e := newEnv(t)
	os.MkdirAll(filepath.Join(e.td, "formats", "assets"), 0o755)
	lay := filepath.Join(e.td, "formats", "assets", "names_bonds.yaml")
	os.WriteFile(lay, []byte("name: Names bonds\nrecord: bond_holdings\nfile: {type: delimited, delimiter: \",\", header: true}\n"+
		"attributes:\n  issuer_type: {column: Issuer Type}\n  zone: {value: N}\n"+
		"fields:\n  asset_id: {column: CUSIP}\n  coupon_type: {value: fixed}\n  par: {column: Face}\n  book_value: {column: BV}\n  market_value: {column: MV}\n  coupon_rate: {column: Coupon, scale: 0.01}\n"+
		"  maturity_date: {column: Maturity, date_format: MM/DD/YYYY}\n  frequency: {column: Pay Freq}\n"), 0o644)
	os.MkdirAll(filepath.Join(e.td, "projections"), 0o755)
	raw, _ := os.ReadFile(filepath.Join(e.td, "e2e_run.yaml"))
	other := strings.NewReplacer("projection: ", "projection: ../", "financials: ", "financials: ../", "sensitivities: ", "sensitivities: ../").Replace(string(raw))
	os.WriteFile(filepath.Join(e.td, "projections", "other.yaml"), []byte(other), 0o644)
	places := productPlaces()
	last := &places[len(places)-1]
	last.route = strings.Replace(last.route, "%LAYOUT%", enc(lay)+"&sample="+enc(filepath.Join(e.td, "assets", "vendor_like", "bonds_sp.csv")), 1)
	nameWalk(t, e, places)
}

func TestNamesInUseStrategies(t *testing.T) {
	e := starterModel(t)
	walk3Strategies(t, e, mixStrategy, []string{"names_mix"})
	nameWalk(t, e, strategyPlaces())
}

func TestNamesInUseRiders(t *testing.T) { nameWalk(t, ridersEnv(t), riderPlaces()) }

func TestNamesInUseIncomeRiders(t *testing.T) { nameWalk(t, incomeEnv(t), incomePlaces()) }

func TestNamesInUseEBS(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	places := ebsPlaces()
	last := &places[len(places)-1]
	last.route = strings.Replace(last.route, "%RULES%", enc(filepath.Join(e.td, "reporting", "ebs", "reporting", "sba_asset_rules.yaml")), 1)
	nameWalk(t, e, places)
}

// A strategy renamed with the keyboard, one key at a time. Typed on the way
// through another's name (SP500_CAP to SP500_CAP_NEW), the other's share of
// the premium stays and the renamed one's goes to its new name (before, the
// other's was lost). Stopped on the other's name and left with Tab, the
// name is refused beneath the box, in the quiet style, the box back to the
// name it had, and the file as it was.
func TestStrategyNameTypedThroughAnother(t *testing.T) {
	e := newEnv(t)
	const file, at = "liability_assumptions_fia.yaml", "\nfixed_indexed_annuity:\n"
	text := strings.Replace(e.readFile(file), at, at+"  default_premium_allocation: {SP500_CAP: 0.6, SP500_PAR: 0.4}\n", 1)
	if !strings.Contains(text, "default_premium_allocation: {SP500_CAP") {
		t.Fatal("the fixture moved")
	}
	os.WriteFile(filepath.Join(e.td, file), []byte(text), 0o644)
	const box = `[data-row="name"] input`
	e.open("/product/fia/strategies/1")
	typed := func(s string) {
		t.Helper()
		e.wait("!!document.querySelector(" + jsString(box) + ")")
		e.quietPage()
		e.js(`(() => { const i = document.querySelector(`+jsString(box)+`); i.focus(); i.select(); return true; })()`, nil)
		if err := chromedp.Run(e.ctx, chromedp.KeyEvent(s)); err != nil {
			t.Fatal(err)
		}
	}
	typed("SP500_CAP\t")
	var got struct{ Box, Said, Color, Muted string }
	e.js(`(() => { const i = document.querySelector(`+jsString(box)+`), m = i.closest(".row").querySelector("[data-name-taken]");
		const q = document.createElement("span"); q.style.color = "var(--muted)"; document.body.append(q); const muted = getComputedStyle(q).color; q.remove();
		return { Box: i.value, Said: m ? m.textContent : "", Color: m ? getComputedStyle(m).color : "", Muted: muted }; })()`, &got)
	if got.Box != "SP500_PAR" || got.Said != "SP500_CAP is already in use. Type another name." || got.Color != got.Muted {
		t.Errorf("left on another's name: %+v", got)
	}
	e.save()
	if e.readFile(file) != text {
		t.Error("left on another's name, the file changed")
	}
	typed("SP500_CAP_NEW\t")
	e.save()
	var doc struct {
		FIA struct {
			Shares map[string]float64 `yaml:"default_premium_allocation"`
		} `yaml:"fixed_indexed_annuity"`
	}
	if err := yaml.Unmarshal([]byte(e.readFile(file)), &doc); err != nil {
		t.Fatal(err)
	}
	if s := fmt.Sprint(doc.FIA.Shares); s != "map[SP500_CAP:0.6 SP500_CAP_NEW:0.4]" {
		t.Errorf("the shares saved: %s", s)
	}
	e.noErrors("a strategy renamed through another's name")
}

// EBS ratings: AA renamed B, then AA again, then saved: the file is what
// the box shows, AA with its rate.
func TestRatingNamedBack(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	e.open("/valuation/ebs/assets/costs")
	const box = `[data-table="rules:replace.defaults.by_rating"] tbody tr:nth-child(2) input.ctext`
	e.wait("!!document.querySelector(" + jsString(box) + ")")
	for _, name := range []string{"B", "AA"} {
		e.typeIn(box, name)
	}
	var shown string
	e.js(`document.querySelector(`+jsString(box)+`).value`, &shown)
	e.save()
	var doc struct {
		Replace struct {
			Defaults struct {
				Rates map[string]float64 `yaml:"by_rating"`
			}
		}
	}
	if err := yaml.Unmarshal([]byte(e.readFile("reporting/ebs/reporting/sba_asset_rules.yaml")), &doc); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%s %v", shown, doc.Replace.Defaults.Rates); got != "AA map[A:0.001 AA:0.0005]" {
		t.Errorf("the box and the file: %s", got)
	}
}

// Every list of named items and every map in the schema is one a place above
// tries, or one no page has the user name an item of: a new one fails here
// until it is.
func TestNamePlacesCoverSchema(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	var keys []string
	e.js(`(async () => { const { api } = await import("./api.js"); const s = await api.schema(); const out = [];
		const walk = (at, fs) => { for (const f of fs || []) { const k = at + f.key;
			if (f.kind === "map" || (f.item || []).some((x) => x.key === "name")) out.push(k);
			walk(k + "[].", f.item); } };
		for (const [kind, d] of Object.entries(s.kinds)) walk(kind + ".", d.fields);
		return out; })()`, &keys)
	if len(keys) < 25 {
		t.Fatalf("the schema's named lists and maps: %v", keys)
	}
	tried := map[string]bool{}
	for _, p := range slices.Concat(productPlaces(), riderPlaces(), incomePlaces(), strategyPlaces(), ebsPlaces(), structurePlaces()) {
		for _, k := range strings.Fields(p.lists) {
			tried[k] = true
		}
	}
	for _, k := range keys {
		if _, listed := noNameTyped[k]; tried[k] == listed {
			t.Errorf("%s: tried by a place %v, listed as never named on a page %v: want one", k, tried[k], listed)
		}
	}
	for k := range noNameTyped {
		if !slices.Contains(keys, k) {
			t.Errorf("noNameTyped lists %s, which the schema does not have", k)
		}
	}
}

// A strategy's own name typed again with the keyboard, from empty, its
// letters passing through another's (FIXED_MKT through FIXED; before,
// FIXED's share of the premium moved to it), on the Fixed account and the
// Index strategies pages: no share moves, nothing is said of the name, and
// the file is as it was after Save.
func TestStrategyOwnNameTypedAgain(t *testing.T) {
	for _, c := range []struct{ line, section, name, through string }{
		{"iul", "fixed", "FIXED_MKT", "FIXED"},
		{"fia", "fixed", "FIXED_MKT", "FIXED"},
		{"iul", "strategies", "SP500_CAP_OWN", "SP500_CAP"},
		{"fia", "strategies", "SP500_CAP_OWN", "SP500_CAP"},
	} {
		t.Run(c.line+"_"+c.section, func(t *testing.T) {
			e := newEnv(t)
			file := "liability_assumptions_" + c.line + ".yaml"
			block := map[string]string{"iul": "indexed_universal_life", "fia": "fixed_indexed_annuity"}[c.line]
			// SP500_PAR takes a name that begins with SP500_CAP; the
			// allocation gives the name passed through a share, and the
			// item none (as the IUL's fixture has it).
			text := strings.ReplaceAll(e.readFile(file), "SP500_PAR ", "SP500_CAP_OWN ")
			text = regexp.MustCompile(`(?m)^  default_premium_allocation:.*\n(?:    .*\n)*`).ReplaceAllString(text, "")
			text = strings.Replace(text, "\n"+block+":\n", "\n"+block+":\n  default_premium_allocation: {"+c.through+": 0.25, NDX_CAP: 0.75}\n", 1)
			if !strings.Contains(text, "name: "+c.name) || !strings.Contains(text, c.through+": 0.25") {
				t.Fatalf("the fixture moved:\n%s", text)
			}
			os.WriteFile(filepath.Join(e.td, file), []byte(text), 0o644)
			e.open("/product/" + c.line + "/" + c.section)
			row := `.klist a.row[data-item="` + c.name + `"]`
			e.wait("!!document.querySelector(" + jsString(row) + ")")
			e.clickSel(row)
			const box = `[data-row="name"] input`
			e.wait("(document.querySelector(" + jsString(box) + ")||{}).value === " + jsString(c.name))
			e.quietPage()
			e.js(`(() => { const i = document.querySelector(`+jsString(box)+`); i.focus(); i.select(); return true; })()`, nil)
			if err := chromedp.Run(e.ctx, chromedp.KeyEvent("\b"+c.name+"\t")); err != nil {
				t.Fatal(err)
			}
			var got struct{ Box, Said string }
			e.js(`(() => { const i = document.querySelector(`+jsString(box)+`), m = i.closest(".row").querySelector("[data-name-taken]"); return { Box: i.value, Said: m ? m.textContent : "" }; })()`, &got)
			if got.Box != c.name || got.Said != "" {
				t.Errorf("typed again: %+v", got)
			}
			e.save()
			if now := e.readFile(file); now != text {
				t.Errorf("the file changed: %s", regexp.MustCompile(`(?s)default_premium_allocation.{0,120}`).FindString(now))
			}
			e.noErrors("a strategy's own name typed again")
		})
	}
}
