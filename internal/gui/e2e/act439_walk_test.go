//go:build e2e && sweep

package e2e

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ACT-439, every number field of the schema on every kind of document saved
// over a base, the base giving it a number and giving none.

const (
	// (The prepayment rate as a list: one written as a plain number runs, but its
	// page draws an empty box, on every page and apart from ACT-439.)
	act439Bonds      = "format_version: 3\ninvestment_expense: 0.001\ndefaults: {rate: 0.002, scalar_by_projection_year: [1.5]}\ncalls: {threshold: 0.02}\n"
	act439Extension  = "extension: {trigger: 0.01, share: 0.5, months: 24, refinance_term_years: 7}\n"
	act439Loans      = "format_version: 3\ninvestment_expense: 0.001\ndefaults: {rate: 0.002, scalar_by_projection_year: [1.5]}\nprepayment: {cpr: [0.03]}\n" + act439Extension
	act439Calls      = "calls: {threshold: 0.02}\n"
	act439Weights    = "format_version: 3\nkind: invest_new_money\nweights: {corp_a_10y: 0.6, corp_bbb_5y: 0.4}\n"
	act439Targets    = "format_version: 3\nkind: target_mix\nweights: {corp_a_10y: 0.6, corp_bbb_5y: 0.4}\nbuckets:\n  - {name: short, term_band: [0, 7], templates: [corp_bbb_5y]}\n  - {name: long, term_band: [7, 30], templates: [corp_a_10y]}\ntargets: {short: 0.4, long: 0.6}\ntolerance: 0.05\nrebalance_months: 6\n"
	act439Templates  = "templates:\n  - {name: corp_a_10y, term_years: 10, frequency: 2, rating: A}\n  - {name: corp_bbb_5y, term_years: 5, frequency: 2, rating: BBB}\n"
	act439Strategy   = act439Templates + "shortfall: borrow\nbeyond_limit: sell_shortest\nmin_trade: 1000\nspreads: {table: ../assets/spreads.csv, long_term_table: ../assets/spreads.csv, grade_months: 12}\ncash: {rate: 0.02, borrowing_rate: 0.05, minimum: 500, minimum_pct: 0.01, maximum_pct: 0.2, borrowing_limit_pct: 0.1}\ntransaction_costs_bps: 5\nbought_assets:\n  investment_expense: 0.001\n  defaults: {rate: 0.002, scalar_by_projection_year: [1.5]}\n  sale_priority: 1\n"
	act439Bare       = act439Templates + "shortfall: sell_shortest\nspreads: {table: ../assets/spreads.csv}\ncash: {rate: 0.02}\n"
	act439Financials = "format_version: 3\ninvestment_income: nier\nnier: 0.045\nnier_by_line: {fda: 0.04}\ninitial_surplus: 250000\ntax: {rate: 0.2, tax_reserve_factor: 0.9}\n"
	act439NoValues   = "format_version: 3\n"
	act439OverBase   = "format_version: 3\nextends: base.yaml\n"
)

// act439Number is the first number in v (a list, rules or a map of them).
func act439Number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case uint64:
		return float64(x), true
	case []any:
		for _, w := range x {
			if n, ok := act439Number(w); ok {
				return n, true
			}
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			if n, ok := act439Number(x[k]); ok && k != "when" {
				return n, true
			}
		}
	}
	return 0, false
}

// act439At is what a file gives at a key, and whether it gives anything.
func act439At(t *testing.T, text, key string) (any, bool) {
	t.Helper()
	var v any
	if err := yamlx.Unmarshal([]byte(text), &v); err != nil {
		t.Fatal(err)
	}
	for _, k := range strings.Split(key, ".") {
		m, _ := v.(map[string]any)
		w, ok := m[k]
		if !ok {
			return nil, false
		}
		v = w
	}
	return v, true
}

// act439Try presses Save and gives the refusal's words, "" when saved.
func (e *env) act439Try() string {
	e.t.Helper()
	var saved bool
	if e.js(saveClick, &saved); saved {
		return ""
	}
	var why string
	e.js(`[...document.querySelectorAll("#banners .banner")].map((b) => b.textContent).join(" | ")`, &why)
	e.errors = nil // the refusal's own
	return "refused: " + why
}

func TestClearedNumberWalk(t *testing.T) {
	numbers := regexp.MustCompile(`^(v_)?(number|integer|vector.*)$|^rate_source$|^map$`)
	classes := map[string]string{"bonds": act439Bonds, "structured": act439Bonds, "cmbs": act439Bonds + act439Extension, "mortgage": act439Loans}
	noClasses := map[string]string{"bonds": act439NoValues, "structured": act439NoValues, "cmbs": act439NoValues, "mortgage": act439NoValues}
	files := func(folder string, m map[string]string) map[string]string {
		out := map[string]string{}
		for f, text := range m {
			out[folder+f+"_assumptions.yaml"] = text
		}
		return out
	}
	strategy := func(text string) map[string]string {
		return map[string]string{"strategies/coverage_fixed.yaml": text}
	}
	const (
		one, oneAt       = `{name: "up", portfolios: ["coverage"]}`, "/sensitivity/up/portfolio/coverage"
		every, everyAt   = `{name: "up", all_portfolios: true}`, "/sensitivity/up/portfolios"
		variant, stratAt = `{name: "up", strategy_variant: true}`, "/sensitivity/up/strategy"
		loans            = "/asset/Commercial%20mortgage%20loans"
		sum, targetSum   = "weights sum to", "targets sum to"
		duration         = "tolerance_years" // of a strategy kind the page does not offer
		beyond           = "is the sale rule beyond"
	)
	extension := []string{"extension.trigger", "extension.share", "extension.months", "extension.refinance_term_years"}
	for _, c := range []struct {
		name, kind, req, file, route string
		base                         map[string]string
		values                       string            // a number for each field: the base's, where it gives them
		hidden                       []string          // fields the page does not draw over this base
		refused                      map[string]string // a blank, or a number, the loader cannot run here, and its words
	}{
		{"a portfolio stress", "portfolio_stress", one, "sens/coverage_up.yaml", oneAt, files("assets/", classes), act439Loans + act439Calls, nil, nil},
		{"an every-portfolio stress", "portfolio_stress", every, "sens/all_portfolios_up.yaml", everyAt, files("assets/", classes), act439Loans + act439Calls, nil, nil},
		{"a strategy variant by weight", "strategy", variant, "sens/strategy_up.yaml", stratAt, strategy(act439Weights + act439Strategy), act439Weights + act439Strategy,
			[]string{"targets", "tolerance", "rebalance_months", duration}, map[string]string{"weights": sum, "cash.borrowing_limit_pct": beyond}},
		{"a strategy variant by target", "strategy", variant, "sens/strategy_up.yaml", stratAt, strategy(act439Targets + act439Strategy), act439Targets + act439Strategy,
			[]string{duration}, map[string]string{"weights": sum, "targets": targetSum, "tolerance": "the band around each target weight", "cash.borrowing_limit_pct": beyond}},
		{"a financials override", "financials", `{name: "up", financials: true}`, "sens/financials_up.yaml", "/sensitivity/up/financials", map[string]string{"financials.yaml": act439Financials}, act439Financials, nil, nil},
		{"a class over a class", "asset_class", "", "assets/mortgage_assumptions.yaml", loans, map[string]string{"assets/base.yaml": act439Loans, "assets/mortgage_assumptions.yaml": act439OverBase}, act439Loans,
			[]string{"calls.threshold"}, nil},
		{"a portfolio stress over blanks", "portfolio_stress", one, "sens/coverage_up.yaml", oneAt, files("assets/", noClasses), act439Loans + act439Calls, extension, nil},
		{"an every-portfolio stress over blanks", "portfolio_stress", every, "sens/all_portfolios_up.yaml", everyAt, files("assets/", noClasses), act439Loans + act439Calls, extension, nil},
		{"a strategy variant over blanks", "strategy", variant, "sens/strategy_up.yaml", stratAt, strategy(act439Weights + act439Bare), act439Weights + act439Strategy,
			[]string{"targets", "tolerance", "rebalance_months", duration}, map[string]string{"weights": sum, "cash.borrowing_limit_pct": "limits borrowing under"}},
		{"a class over blanks", "asset_class", "", "assets/mortgage_assumptions.yaml", loans, map[string]string{"assets/base.yaml": act439NoValues, "assets/mortgage_assumptions.yaml": act439OverBase}, act439Loans,
			append([]string{"calls.threshold"}, extension...), nil},
	} {
		// The number fields walked: a new one is walked too, and counted here.
		want := map[string]int{"a portfolio stress": 9, "an every-portfolio stress": 9, "a strategy variant by weight": 13, "a strategy variant by target": 16, "a financials override": 5,
			"a class over a class": 8, "a portfolio stress over blanks": 5, "an every-portfolio stress over blanks": 5, "a strategy variant over blanks": 13, "a class over blanks": 4}[c.name]
		t.Run(c.name, func(t *testing.T) {
			_, model := newStarterEnv(t, "assets_coverage")
			run := filepath.Join(model, "e2e_run.yaml")
			writeTo(t, run, kb8Read(t, run)+"sensitivities: sensitivities.yaml\n")
			for f, text := range c.base {
				writeTo(t, filepath.Join(model, f), text)
			}
			if _, ok := c.base["assets/cmbs_assumptions.yaml"]; ok { // the CMBS on a file of their own: they take the extension, CLO and ABS do not
				p := filepath.Join(model, "projection.yaml")
				head, tail, ok := strings.Cut(kb8Read(t, p), "name: CMBS tranches")
				if !ok || !strings.Contains(tail, "assets/structured_assumptions.yaml") {
					t.Fatal("fixture moved")
				}
				writeTo(t, p, head+"name: CMBS tranches"+strings.Replace(tail, "assets/structured_assumptions.yaml", "assets/cmbs_assumptions.yaml", 1))
			}
			e := sn4StartStarter(t, model) // a longer lifetime
			e.open("/home")
			if c.req != "" {
				e.sn4Create(c.req)
			}
			file := filepath.Join(model, c.file)
			untouched := kb8Read(t, file)
			var fields []struct{ Key, Kind string }
			e.js(`(async () => { const { api } = await import("./api.js"); return (await api.schema()).kinds[`+jsString(c.kind)+`].fields.map((f) => ({ Key: f.key, Kind: f.kind })); })()`, &fields)
			walked, blankPicks := 0, 0
			var hidden []string
			for _, f := range fields {
				if !numbers.MatchString(f.Kind) {
					continue
				}
				fail := func(what string, args ...any) {
					t.Helper()
					t.Errorf("%s (%s): "+what, append([]any{f.Key, f.Kind}, args...)...)
				}
				sel := `[id="field-` + f.Key + `"]`
				box := tbEl(sel + " .num input")
				start := func() bool {
					writeTo(t, file, untouched)
					e.act350Drop()
					e.open("/home")
					e.coldOpen(c.route + "?s=field-" + f.Key)
					e.quietPage()
					var drawn bool
					e.js(`!!document.querySelector(`+jsString(sel+" .num .src")+`)`, &drawn)
					return drawn
				}
				if !start() {
					hidden = append(hidden, f.Key)
					continue
				}
				v, _ := act439At(t, c.values, f.Key)
				n, ok := act439Number(v)
				if !ok {
					fail("the walk's base gives it no number: add one")
					continue
				}
				typed := strconv.FormatFloat(n*1.1, 'g', 6, 64)
				if n >= 1 {
					typed = strconv.Itoa(int(n) + 1)
				}
				walked++
				value := func() {
					e.sensPick(sel, "value")
					e.quietPage()
				}
				value()
				if f.Kind != "map" || c.kind != "strategy" { // (shares that sum to 1 take no other value for one alone)
					e.tbKeys(box, typed)
					if why := e.act439Try(); why != "" {
						if want := c.refused[f.Key]; want == "" || !strings.Contains(why, want) {
							fail("%s typed: %s", typed, why)
						}
						continue
					}
					e.reload()
					// (The balloon extension's fields leave an every-portfolio
					// stress's page once it changes one of them: cleared
					// before the first save.)
					var there bool
					if e.js(`!!(`+box+`)`, &there); !there {
						if !strings.HasPrefix(f.Key, "extension.") || !strings.Contains(c.name, "every") {
							fail("saved, its box is gone")
							continue
						}
						start()
						value()
						e.tbKeys(box, typed)
					}
				}
				had := kb8Read(t, file)
				e.tbKeys(box, "")
				why := e.act439Try()
				before := e.act439Look(sel)
				text := kb8Read(t, file)
				held, set := act439At(t, text, f.Key)
				if want, ok := c.refused[f.Key]; ok {
					if !strings.HasPrefix(why, "refused: ") || !strings.Contains(why, want) || text != had {
						fail("a blank the loader cannot run: %q, want it refused with %q; file kept %v", why, want, text == had)
					}
					continue
				}
				if why != "" {
					fail("cleared: %s", why)
					continue
				}
				e.reload()
				after := e.act439Look(sel)
				if before.Read != after.Read {
					fail("the read-back says %q, and opened again %q", before.Read, after.Read)
				}
				switch {
				case f.Kind == "rate_source": // no blank meaning: cleared, it follows the base at once
					if set || before.Source != "base" || after != before {
						fail("the file holds %v (%v); the page %+v, opened again %+v", held, set, before, after)
					}
				case f.Key == "nier": // its blank is written as the 0 it means
					if x, ok := act439Number(held); !ok || x != 0 || !before.blank() || after.Box != "0" {
						fail("the file holds %v; the page %+v, opened again %+v", held, before, after)
					}
				default:
					// (Blank, the extension is off, and its fields go: at once on
					// an every-portfolio stress.)
					off := func(x act439Shown) bool { return strings.HasPrefix(f.Key, "extension.") && x.Source == "" }
					if !set || held != nil || !before.blank() && !(off(before) && strings.Contains(c.name, "every")) || !after.blank() && !off(after) {
						fail("the file holds %v (%v); the page %+v, opened again %+v", held, set, before, after)
					}
				}
				// Value picked on the blank, none typed: an empty box is still the
				// blank, in the file too.
				if f.Kind != "rate_source" && after.Source == "default" {
					value()
					if picked := e.act439Look(sel); picked.Box == "" {
						if why := e.act439Try(); why != "" {
							fail("Value picked on a blank: %s", why)
						}
						if kept, there := act439At(t, kb8Read(t, file), f.Key); !there || kept != nil {
							fail("Value picked and none typed: the page %+v, the file holds %v (%v)", picked, kept, there)
						}
						blankPicks++
					}
				}
				// Base again: the key leaves the file, and the page says so opened
				// again.
				if f.Kind == "rate_source" || c.kind == "asset_class" {
					continue
				}
				if after.Source == "" { // (an extension that is off: its switch's Base)
					e.pickSwitch("balloon_extension", "base")
				} else {
					e.sensPick(sel, "base")
					e.js(`document.querySelector("dialog[open] .dfoot .primary")?.click()`, nil) // asked where a value is lost
				}
				e.quietPage()
				if why := e.act439Try(); why != "" {
					fail("Base after a clear: %s", why)
				}
				e.reload()
				again := e.act439Look(sel)
				back, still := act439At(t, kb8Read(t, file), f.Key)
				if still || again.Source != "base" {
					fail("Base after a clear: the file holds %v (%v), the page %+v", back, still, again)
				}
			}
			t.Logf("%d fields walked, Value picked on a blank with an empty box on %d", walked, blankPicks)
			if walked != want {
				t.Errorf("%d fields walked, want %d", walked, want)
			}
			if slices.Sort(hidden); !slices.Equal(hidden, slices.Sorted(slices.Values(c.hidden))) {
				t.Errorf("fields not drawn: %v, want %v", hidden, c.hidden)
			}
			e.noErrors(c.name)
		})
	}
}

// A valuation's asset rules lie over each portfolio's own and have no blank of
// their own to write: a rule cleared is the portfolio's again, and the page
// says so before and after it is opened again.
func TestClearedAssetRule(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	const route = "/valuation/ebs/assets"
	e.coldOpen(route)
	var rows []string
	e.js(`[...document.querySelectorAll('#main [data-row^="rules:"]')].filter((r) => r.querySelectorAll("input:not([type=radio]):not(:disabled):not([readonly])").length === 1).map((r) => r.dataset.row)`, &rows)
	t.Log(rows)
	if len(rows) < 5 {
		t.Fatalf("rules drawn: %v", rows)
	}
	rules := filepath.Join(e.td, "reporting", "sba_asset_rules.yaml")
	if _, err := os.Stat(rules); err != nil {
		rules = filepath.Join(e.td, "reporting", "ebs", "reporting", "sba_asset_rules.yaml")
	}
	held := func() bool { return strings.Contains(kb8Read(t, rules), ": 0.0371") }
	for _, row := range rows {
		box := tbEl(`[data-row="` + row + `"] input`)
		look := func() (s string) {
			e.quietPage()
			e.js(box+`.value + "|" + `+box+`.placeholder`, &s)
			return s
		}
		e.tbKeys(box, "0.0371")
		if why := e.act439Try(); why != "" || !held() {
			t.Errorf("%s: %q, in a file %v", row, why, held())
		}
		e.reload()
		e.tbKeys(box, "")
		if why := e.act439Try(); why != "" || held() {
			t.Errorf("%s cleared: %q, still in a file %v", row, why, held())
		}
		before := look()
		e.reload()
		if after := look(); before != after || after != "|Each portfolio's own" {
			t.Errorf("%s cleared: the page says %q, and opened again %q", row, before, after)
		}
	}
	e.noErrors("asset rules")
}
