//go:build e2e

package e2e

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The follow-ups of the 0.3.1 known-issue fixes (ACT-345, ACT-346). Each
// saves on the page, opens it again from disk and checks the file, the
// loaded model or the words shown; what a run reads is compared with a file
// written by hand.

// refusedKept saves the page, which refuses it: the model's files byte for
// byte as they were, and want said on the page, which keeps its edits.
func (e *env) refusedKept(want string) {
	e.t.Helper()
	files := moreFiles(e.td)
	var saved bool
	e.js(saveClick, &saved)
	if d := moreChanged(files, moreFiles(e.td)); saved || d != "" {
		e.t.Errorf("saved %v, wrote %q: want the save refused", saved, d)
	}
	var said string
	e.js(`[...document.querySelectorAll(".banner, .errtext, .note, [data-num-err]")].map((x) => x.textContent.trim()).filter(Boolean).join("\n")`, &said)
	if !strings.Contains(said, want) {
		e.t.Errorf("the page says %q, want %q", said, want)
	}
	if !e.act112Unsaved() {
		e.t.Error("the page dropped its edits")
	}
}

// ACT-346: Partial withdrawals and Survival benefits switched On with
// nothing typed reopen On, saved as a share of 0, and run as with the switch
// off.
func TestSwitchedOnBlankReopensOn(t *testing.T) {
	const master = "[data-master=partial_withdrawals] .switch"
	block := func(key, indent string) *regexp.Regexp { // a key and its rules
		return regexp.MustCompile(`(?m)^` + indent + key + `:.*\n(?:` + indent + `  .*\n)*`)
	}
	pw := "partial_withdrawal_by_policy_year"
	for _, c := range []struct {
		line, sel, route, key, indent, want string
	}{
		{"fia", master, "withdrawals", pw, "    ", "[0]"},
		{"iul", master, "withdrawals", pw, "  ", "[0]"},
		{"fda", master, "withdrawals", pw, "    ", "[0]"},
		{"ul", master, "withdrawals", pw, "  ", "[0]"},
		{"endowment", "#feature-survival_benefits .switch", "features", "survival_benefits", "  ", "- policy_year: 1\n      pct_of_face: 0\n"},
	} {
		t.Run(c.line, func(t *testing.T) {
			e := newEnv(t)
			name := e.lineFile(c.line)
			file := filepath.Join(e.td, name)
			text := e.readFile(name)
			off := block(c.key, c.indent).ReplaceAllString(text, "")
			if off == text {
				t.Fatalf("the fixture has no %s", c.key)
			}
			writeTo(t, file, off)
			ran := e.lineNumbers(c.line, name)
			route := "/product/" + c.line + "/" + c.route
			on := func() bool {
				e.coldOpen(route)
				e.wait(`!!document.querySelector("` + c.sel + `")`)
				var on bool
				e.js(`(() => { const s = document.querySelector("`+c.sel+`"); const i = s.matches("input") ? s : s.querySelector("input"); return i ? i.checked : s.getAttribute("aria-checked") === "true"; })()`, &on)
				return on
			}
			if on() {
				t.Fatal("opens On")
			}
			e.clickSel(c.sel)
			e.saveSens("On with nothing typed")
			if !on() {
				t.Error("reopened Off")
			}
			after := e.readFile(name)
			if got := block(c.key, c.indent).FindString(after); !strings.Contains(got, c.want) {
				t.Errorf("the file holds %q, want %s", got, c.want)
			}
			if !act258Same(t, "On with nothing typed against Off", ran, e.lineNumbers(c.line, name)) {
				t.Error("On with nothing typed does not run as Off")
			}
			e.noErrors("switched on blank " + c.line)
		})
	}
}

// ACT-346: preneed's Maturity age of 0.0123 by rules is refused at its
// field, the file kept; a whole age saves, reopens and loads.
func TestMaturityAgeFractionRefused(t *testing.T) {
	e := newItemSrcEnv(t)
	const sel = "[id='field-maturity_age']"
	route := "/product/rpre/features"
	e.coldOpen(route)
	e.srcRules(sel, "sex", []string{"0.0123", "0.0456", "95"})
	e.refusedKept("Must be a whole age")
	e.srcRules(sel, "sex", []string{"90", "92", "95"})
	e.saveSens("whole ages")
	e.coldOpen(route)
	if msg := e.srcWant(sel, "rules3", itemSrcValues{vals: []string{"90", "92", "95"}}); msg != "" {
		t.Error(msg)
	}
	b, err := loadBasis(filepath.Join(e.td, "riders_preneed.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for sex, want := range map[assumptions.Sex]float64{assumptions.Female: 90, assumptions.Male: 92} {
		if got, err := b.MaturityAge.For(assumptions.Policy{Sex: sex}); err != nil || got != want {
			t.Errorf("sex %v loads a maturity age of %v (%v), want %v", sex, got, err, want)
		}
	}
	e.noErrors("maturity age")
}

// ACT-346, ACT-261: Mortality improvement › From base year takes Default
// (2015, as the loader reads it left out) and refuses a fraction, never
// rounded.
func TestImprovementBaseYear(t *testing.T) {
	const row = "[data-improvement] [data-part='base_year']"
	const improving = "mortality:\n  improvement: {rate: 0.01, type: generational, base_year: 2004}\n"
	for _, sens := range []bool{false, true} {
		t.Run(map[bool]string{false: "product", true: "sensitivity"}[sens], func(t *testing.T) {
			e := newEnvWith(t, strings.Replace(e2eProjection, "assumptions: liability_assumptions.yaml", "assumptions: k_preneed.yaml", 1))
			file, route := e.over("k_preneed.yaml", "liability_assumptions.yaml", improving), "/product/preneed/mortality"
			if sens {
				p := e.sensFile("k", "liability_assumptions.yaml")
				writeTo(t, p, readText(t, p)+improving)
				e.addSens("k", "preneed", p)
				file, route = "sens/k.yaml", sensRoute("k", "preneed", "mortality")
			}
			had := e.lineNumbers("preneed", file)
			e.coldOpen(route)
			e.wait(`!!document.querySelector("` + row + ` .num input")`)
			e.typeIn(row+" .num input", "2012.5")
			e.refusedKept("Must be a whole number. 2012.5 is not saved")
			e.typeIn(row+" .num input", "2012")
			e.saveSens("a whole base year")
			if text := e.readFile(file); !strings.Contains(text, "base_year: 2012") {
				t.Errorf("the file:\n%s", text)
			}
			e.coldOpen(route)
			if text := e.pickDefault(route, row); !strings.Contains(text, "2015") {
				t.Errorf("From base year on Default reads %q, want 2015", text)
			}
			if text := e.readFile(file); strings.Contains(text, "base_year") || !strings.Contains(text, "rate: 0.01") {
				t.Errorf("the file:\n%s", text)
			}
			got := e.lineNumbers("preneed", file)
			control := e.over("k_control.yaml", "liability_assumptions.yaml", strings.Replace(improving, "2004", "2015", 1))
			if !act258Same(t, "Default against 2015", e.lineNumbers("preneed", control), got) {
				t.Error("Default does not run as 2015")
			}
			if act258Same(nil, "", had, got) {
				t.Error("2004 runs as Default: the comparison proves nothing")
			}
			e.noErrors("improvement base year")
		})
	}
}

// ACT-346: the ISWL market value adjustment's Floor, Cap and Period left
// out reopen on Default, with what it means, and a Default picked saves.
func TestISWLMVALimitsDefault(t *testing.T) {
	e := newEnvWith(t, strings.NewReplacer("modelpoints_iswl.csv", "modelpoints_iswl_mva.csv",
		"assumptions: liability_assumptions_iswl.yaml", "assumptions: k_iswl.yaml").Replace(e2eProjection))
	const mva = "interest_sensitive_whole_life:\n  market_value_adjustment: "
	file := e.over("k_iswl.yaml", "iswl_mva.yaml", mva+"{market_rate: {rate: 0.05}, floor: -0.01, cap: 0.01}\n")
	had := e.lineNumbers("iswl", file)
	route := "/product/iswl/features/surrender"
	row := func(part string) string {
		return "[id='field-interest_sensitive_whole_life.market_value_adjustment'] [data-part='" + part + "']"
	}
	e.coldOpen(route)
	for part, means := range map[string]string{"floor": "no limit", "cap": "no limit"} {
		if text := e.pickDefault(route, row(part)); !strings.Contains(text, means) {
			t.Errorf("%s on Default reads %q, want %s", part, text, means)
		}
	}
	var period string
	e.js(`document.querySelector("`+row("period_months")+` .num").dataset.source`, &period)
	if period != "default" {
		t.Errorf("a period left out reopened as %q, want default", period)
	}
	if text := e.readFile(file); strings.Contains(text, "floor") || strings.Contains(text, "cap") {
		t.Errorf("the file:\n%s", text)
	}
	got := e.lineNumbers("iswl", file)
	if !act258Same(t, "Default against left out", e.lineNumbers("iswl", e.over("k_control.yaml", "iswl_mva.yaml", mva+"{market_rate: {rate: 0.05}}\n")), got) {
		t.Error("Default does not run as the limits left out")
	}
	if act258Same(nil, "", had, got) {
		t.Error("the limits run as Default: the comparison proves nothing")
	}
	e.noErrors("ISWL MVA limits")
}

// ACT-346: Base on a sensitivity's one-value schedule, over a base of one
// value and one of two: the sensitivity's own goes, and it reopens on Base.
func TestSensOneValueScheduleBase(t *testing.T) {
	for base, own := range map[string]string{"[1.3]": "[1.2]", "[1.3, 1.1]": "[1.3]", "[1.4]": "[1.3, 1.1]"} {
		t.Run(base+" "+own, func(t *testing.T) {
			e := switchOffEnv(t)
			file := filepath.Join(e.td, "liability_assumptions_term_plt.yaml")
			writeTo(t, file, string(act166Basis(t, e.td, base)))
			sens := e.sensFile("fm", filepath.Base(file))
			writeTo(t, sens, readText(t, sens)+"post_level_term:\n  flat_multiple: "+own+"\n")
			e.openSens("fm", "term", sens, "features/post_level_term")
			e.wait(`!!document.querySelector("` + act166Field + ` .num[data-source]")`)
			e.pickBase(act166Field)
			e.saveSens("Base")
			if v, ok := ownAt(t, sens, "post_level_term.flat_multiple"); ok {
				t.Errorf("Base kept the sensitivity's %v", v)
			}
			e.coldOpen(sensRoute("fm", "term", "features/post_level_term"))
			e.wait(`(document.querySelector("` + act166Field + ` .num[data-source]") || {dataset: {}}).dataset.source === "base"`)
			if d := e.act166Run(file, sens).diff(e.act166Run(file, ""), 1, 1<<30); d != "" {
				t.Errorf("back on Base against the base's run: %s", d)
			}
			e.noErrors("one value schedule")
		})
	}
}

// ACT-345: a strategy's floor from a table or a column reads back with its
// source, on the product and a sensitivity, the run reading it unchanged.
func TestReadBackStrategyFloorReopened(t *testing.T) {
	for _, sens := range []bool{false, true} {
		t.Run(map[bool]string{false: "product", true: "sensitivity"}[sens], func(t *testing.T) {
			e := newItemSrcEnv(t)
			p := isPage{"floor", "fia", "strategies/0", "[data-strategy=SP500_CAP]", "liability_assumptions_fia.yaml"}
			row := p.scope + ` [data-row="floor"]`
			for source, want := range map[string]string{"table": "from the table is_rate_by_sex.csv", "column": "from the in-force column src_rate"} {
				e.isOpen(p, sens)
				e.srcSet(row, source, srcOfRate)
				if msg := e.isSave(); msg != "" {
					t.Fatalf("%s: not saved: %s", source, msg)
				}
				e.isOpen(p, sens)
				e.says(source, "#main [data-readback]", "never below a floor read per policy "+want)
			}
			e.noErrors("strategy floor")
		})
	}
}

// ACT-345: a field varied on a sensitivity's page shows no stray "null"
// under its rows.
func TestSensRowsShowNoNull(t *testing.T) {
	e := newItemSrcEnv(t)
	e.coldOpen(sensRoute(itemSrcSens, "fia", "lapse"))
	const sel = "[id='field-lapse.rates_by_policy_year']"
	e.srcRules(sel, "sex", []string{"0.01", "0.02", "0.03"})
	e.wait(`!!document.querySelector("` + sel + ` [data-branch-rest]")`)
	stray := func(where string) {
		t.Helper()
		var found []string
		e.js(`(() => { const out = [], w = document.createTreeWalker(document.getElementById("main"), NodeFilter.SHOW_TEXT); while (w.nextNode()) if (/^\s*(null|undefined)\s*$/.test(w.currentNode.data)) out.push(w.currentNode.parentElement.className + ": " + w.currentNode.data); return out; })()`, &found)
		if len(found) > 0 {
			t.Errorf("%s: the page shows %q", where, found)
		}
	}
	stray("varied")
	e.saveSens("rows by sex")
	e.coldOpen(sensRoute(itemSrcSens, "fia", "lapse"))
	stray("reopened")
	e.noErrors("null under rows")
}

// ACT-345 (from ACT-212): a plan table whose value column is headed rate
// cannot be a shadow account's Bonus rate, one number per policy: the save
// is refused in the page's words and the file kept; the same table headed
// value saves and loads.
func TestShadowBonusRateHeaderRefused(t *testing.T) {
	e := newEnv(t)
	path := e.sensFile("shadow", "liability_assumptions_ulsg.yaml")
	writeTo(t, filepath.Join(e.td, "sens", "bonus_rate_header.csv"), "plan,rate\nUL1,0.006\nSGRS,0.004\nSGWD,0.004\n")
	writeTo(t, filepath.Join(e.td, "sens", "bonus_value_header.csv"), "plan,value\nUL1,0.006\nSGRS,0.004\nSGWD,0.004\n")
	base := e.readFile("liability_assumptions_ulsg.yaml")
	i := strings.Index(base, "      interest_bonus_from_year: 11\n")
	if i < 0 {
		t.Fatal("test setup: the ulsg fixture's bonus moved")
	}
	var guarantee string
	for _, l := range strings.Split(base[:i], "\n") {
		if s, ok := strings.CutPrefix(strings.TrimSpace(l), "- name: "); ok {
			guarantee = s
		}
	}
	e.openSens("shadow", "ulsg", path, "features/secondary_guarantees")
	e.openGuarantee(guarantee)
	num := sgItem(guarantee) + ` [data-part="interest_bonus"]`
	e.srcTable(num, filepath.Join(e.td, "sens", "bonus_rate_header.csv"))
	e.refusedKept("no value column")
	e.openGuarantee(guarantee)
	e.srcTable(num, filepath.Join(e.td, "sens", "bonus_value_header.csv"))
	e.saveSens("the table headed value")
	if text := readText(t, path); !strings.Contains(text, "bonus_value_header.csv") {
		t.Errorf("the file:\n%s", text)
	}
	if _, err := loadBasisScenarios(e, path); err != nil {
		t.Errorf("the saved file does not load: %v", err)
	}
	e.noErrors("shadow bonus table")
}

// ACT-346: Premium mode varied with a blank for everyone else saves and
// runs each policy left out on its own mode; a table picked with Choose a
// file… from outside the model's folder is saved relative to it, the page
// says what a policy with no row runs at, and the run does so.
func TestPremiumModeBlankAndTableMiss(t *testing.T) {
	e := newItemSrcEnv(t)
	const file, sel = "riders_preneed.yaml", "[id='field-premium.mode']"
	own := e.readFile(file)
	with := func(name, mode string) string {
		writeTo(t, filepath.Join(e.td, name), own+"\npremium:\n  mode: "+mode+"\n")
		return name
	}
	with(file, "[{plan: MP10, value: semiannual}, {value: annual}]")
	e.coldOpen("/product/rpre/premiums")
	e.wait(`!!document.querySelector("` + sel + ` [data-varied-toggle]")`)
	e.clickSel(sel + " [data-varied-toggle]")
	e.wait(`!!document.querySelector("` + sel + ` [data-branch-rest] select")`)
	e.typeIn(sel+" [data-branch-rest] select", "")
	e.saveSens("a blank for every other plan")
	if text := e.readFile(file); !strings.Contains(text, "{plan: MP10, value: semiannual}") || strings.Contains(text, "value: annual") {
		t.Errorf("the file:\n%s", text)
	}
	ruled := e.lineNumbers("rpre", file)

	// A table outside the model's folder (copied in, ACT-378), with a row for one
	// plan only.
	table := filepath.Join(filepath.Dir(e.td), "elsewhere", "modes.csv")
	writeTo(t, table, "plan_code,value\nMP10,semiannual\n")
	writeTo(t, filepath.Join(e.td, file), own)
	plain := e.lineNumbers("rpre", file)
	e.coldOpen("/product/rpre/premiums")
	e.srcTable(sel, table)
	e.saveSens("a table of modes")
	if text := e.readFile(file); !strings.Contains(text, "from_table: tables/modes.csv") {
		t.Errorf("the table is not named by its copy in the model:\n%s", text)
	}
	e.coldOpen("/product/rpre/premiums")
	e.wait(`(document.querySelector("` + sel + `") || {textContent: ""}).textContent.includes("find no row") || !!document.querySelector("` + sel + ` [title*='find no row']") || document.body.textContent.includes("find no row")`)
	if text := e.act112PageText(); !strings.Contains(text, "each policy's own mode") || strings.Contains(text, "default, none") {
		t.Errorf("the page does not say what a policy with no row runs at: %q", text)
	}
	got := e.lineNumbers("rpre", file)
	if !act258Same(t, "a table with one plan", ruled, got) {
		t.Error("policies with no row do not run on their own mode")
	}
	if act258Same(nil, "", plain, got) {
		t.Error("the table moves nothing: the comparison proves nothing")
	}
	e.noErrors("premium mode")
}
