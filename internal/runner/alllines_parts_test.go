package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// A part of a block on every product merges into each product's own. A product
// that gives the block by rules has none to merge into: the run stops, naming
// it and the part, and the save's check says so; it never replaces the rules.
// The product's own override that sets the whole block wins, as ever, and the
// file's whole block, as rules, still replaces each product's.
func TestAllLinesPartOverRules(t *testing.T) {
	const crediting = "  crediting:\n    guarantee_months: 12\n    stub:    {rate: 0.0400}\n    issue:   {rate: 0.0400}\n    renewal: {tenor: 5y, scalar: 1.0, spread: -0.0125}\n    floor: 0.02\n    ceiling: 0.20\n"
	const rules = "  crediting:\n    - {sex: male, value: {stub: {rate: 0.04}, renewal: {rate: 0.03}, floor: 0.02}}\n    - {value: {stub: {rate: 0.04}, renewal: {rate: 0.03}, floor: 0.01}}\n"
	const floor = "universal_life:\n  crediting: {floor: 0.06}\n"
	for _, c := range []struct {
		name, over, own string
		edit            string // ul's crediting
		typed           string // ul's, as the sensitivity runs it; "" where it stops
	}{
		{"a part", floor, "", "", strings.Replace(crediting, "floor: 0.02", "floor: 0.06", 1)},
		{"a part over rules", floor, "", rules, ""},
		{"a source over rules", "universal_life:\n  crediting: {renewal: {rate: 0.05, tenor: ~, scalar: ~, spread: ~}}\n", "", rules, ""},
		{"a declared rate over a scenario rate", "universal_life:\n  crediting: {renewal: {rate: 0.05, tenor: ~, scalar: ~, spread: ~, earned_rate: ~}, hold_stub: ~}\n", "", "",
			strings.Replace(crediting, "{tenor: 5y, scalar: 1.0, spread: -0.0125}", "{rate: 0.05}", 1)},
		{"a part over rules, the product's own whole block", floor, "universal_life:\n  crediting:\n    - {value: {stub: {rate: 0.05}, renewal: {rate: 0.05}}}\n", rules,
			"  crediting: {stub: {rate: 0.05}, renewal: {rate: 0.05}}\n"},
		{"the whole block over rules", "universal_life:\n  crediting:\n    - {value: {stub: {rate: 0.05}, renewal: {rate: 0.05}}}\n", "", rules,
			"  crediting: {stub: {rate: 0.05}, renewal: {rate: 0.05}}\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			edits := map[string][]string{}
			if c.edit != "" {
				edits["ul"] = []string{crediting, c.edit}
			}
			dir, o := unreachedModel(t, edits)
			every := filepath.Join(dir, "every.yaml")
			writeText(t, every, c.over)
			o.Sensitivities = filepath.Join(dir, "sensitivities.yaml")
			lines := ""
			if c.own != "" {
				writeText(t, filepath.Join(dir, "own.yaml"), "extends: ul.yaml\n"+c.own)
				lines = ", lines: {ul: own.yaml}"
			}
			writeText(t, o.Sensitivities, "sensitivities:\n  - {name: every, all_lines: every.yaml"+lines+"}\n")
			err := Run(context.Background(), o)
			stops, unchecked := AllLinesStops(o, every, every, []string{"universal_life.crediting"})
			if unchecked != nil {
				t.Fatal(unchecked)
			}
			if c.typed == "" {
				if err == nil || !strings.Contains(err.Error(), "ul") || !strings.Contains(err.Error(), "cannot be changed alone here: the product gives") {
					t.Errorf("the run: %v", err)
				}
				if len(stops) != 1 || stops[0].Line != "ul" || !stops[0].FromKeys {
					t.Errorf("the save's check: %+v", stops)
				}
				return
			}
			if err != nil || len(stops) > 0 {
				t.Fatalf("the run: %v; the save's check: %+v", err, stops)
			}
			_, control := unreachedModel(t, map[string][]string{"ul": {crediting, c.typed}})
			if err := Run(context.Background(), control); err != nil {
				t.Fatal(err)
			}
			read := func(out string) string { return mustReadFile(t, filepath.Join(out, "ul", "aggregate_cashflows.csv")) }
			got := read(filepath.Join(o.Out, "sensitivities", "every"))
			if got != read(control.Out) {
				t.Error("not the run with the product's own block changed by hand")
			}
			if got == read(o.Out) {
				t.Error("the sensitivity changes nothing")
			}
		})
	}
}

// A floor alone over a rate a product gives as one number keeps the number.
func TestAllLinesFloorBesideNumber(t *testing.T) {
	doc := func(text string) string {
		p := filepath.Join(t.TempDir(), "x.yaml")
		if err := os.WriteFile(p, []byte("format_version: 2\n"+text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, err := readAllLines(doc("dividends:\n  accumulation_rate: {floor: 0.02}\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	base, err := MergedLiability(doc("dividends:\n  accumulation_rate: 0.05\n"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := fitParts(a.doc, base, nil); err != nil {
		t.Fatal(err)
	}
	takeParts(base, a.doc)
	if got := yamlx.Merge(base, a.doc).At("dividends.accumulation_rate"); got.Get("rate") == nil || got.Get("rate").Raw != "0.05" || got.Get("floor") == nil {
		t.Errorf("merged as %s", got.Flow())
	}
}

// A table or a column typed for a whole block is no part of it: it replaces
// a product's rules, as a list does.
func TestAllLinesWholeSourceOverRules(t *testing.T) {
	node := func(text string) *yamlx.Node {
		n, err := yamlx.ParseText([]byte(text), "x.yaml")
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	base := node("lapse:\n  rates:\n    - {sex: male, value: 0.1}\n    - {value: 0.2}\n")
	for text, stops := range map[string]bool{
		"lapse: {rates: {from_table: a.csv}}\n":                false,
		"lapse: {rates: {from_inforce: rate, default: 0.1}}\n": false,
		"lapse: {rates: {file: a.csv, between: linear}}\n":     false,
		"lapse: {rates: {floor: 0.1}}\n":                       true,
		"lapse: {rates: {floor: {from_table: a.csv}}}\n":       true,
	} {
		if err := fitParts(node(text), base, nil); (err != nil) != stops {
			t.Errorf("%s: %v, want a stop %v", text, err, stops)
		}
	}
}

// What the parts of a block do to a product's own, by the form each gives it
// in: the settings merged.
func TestFitParts(t *testing.T) {
	node := func(text string) *yamlx.Node {
		n, err := yamlx.ParseText([]byte(text), "x.yaml")
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	const whole = "{guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.04}, renewal: {rate: 0.03}, floor: 0.01, ceiling: 0.2}"
	const rules = "[{sex: male, value: {floor: 0.01}}, {value: {floor: 0.02}}]"
	const rate, loan, crediting, improvement = "dividends.accumulation_rate", "policy_loans.charged_rate", "universal_life.crediting", "mortality.improvement"
	const column = "{from_inforce: loan_rate, default: 0.05}"
	for _, c := range []struct{ name, key, file, own, want string }{ // want "!...": the run stops, saying it
		{"every setting over rules", crediting, whole, rules, whole},
		{"all but one over rules", crediting, strings.Replace(whole, ", floor: 0.01", "", 1), rules, "!(not given: universal_life.crediting.floor)"},
		{"nothing given over rules", crediting, "{}", rules, rules},
		{"nothing given over a map", crediting, "{}", "{floor: 0.01}", "{floor: 0.01}"},
		{"one rule for every policy is its value", crediting, "{floor: 0.02}", "[{value: {guarantee_months: 12, floor: 0.01}}]", "{guarantee_months: 12, floor: 0.02}"},
		{"a rate over rules, no floor given", rate, "{rate: 0.06}", "[{sex: male, value: 0.03}, {value: 0.02}]", "!(not given: dividends.accumulation_rate.floor)"},
		{"a rate that takes no floor over rules", loan, "{rate: 0.06}", "[{sex: male, value: 0.03}, {value: 0.02}]", "{rate: 0.06}"},
		{"a scenario rate as 0.3.0 saved it over rules", loan, "{tenor: 5y}", "[{sex: male, value: 0.03}, {value: 0.02}]", "{tenor: 5y}"},
		{"a rate and floor over rules", rate, "{rate: 0.06, floor: 0.01}", "[{sex: male, value: 0.03}, {value: 0.02}]", "{rate: 0.06, floor: 0.01}"},
		{"a floor over a number", rate, "{floor: 0.02}", "0.05", "{rate: 0.05, floor: 0.02}"},
		{"a floor over a column", rate, "{floor: 0.02}", column, "{rate: " + column + ", floor: 0.02}"},
		{"a floor over a column as a rule", rate, "{floor: 0.02}", "[" + column + "]", "{rate: " + column + ", floor: 0.02}"},
		{"a rate over a column", rate, "{rate: 0.06, floor: 0.02}", column, "{rate: 0.06, floor: 0.02}"},
		{"a rate over one rule from the scenarios", rate, "{rate: 0.06, floor: 0.02}", "[{value: {tenor: 5y, scalar: 1, spread: 0.01}}]", "!dividends.accumulation_rate: x.yaml gives a fixed rate and the product's own is a rate from the scenarios"},
		{"a rate over a tenor", loan, "{rate: 0.06}", "{tenor: 5y}", "!policy_loans.charged_rate: x.yaml gives a fixed rate"},
		{"a tenor over a rate", rate, "{tenor: 5y}", "{rate: 0.03, floor: 0.01}", "!x.yaml gives a rate from the scenarios and the product's own is a fixed rate"},
		{"a tenor over a rate of 0", rate, "{tenor: 5y}", "{rate: 0.0, floor: 0.01}", "{rate: 0.0, floor: 0.01, tenor: 5y}"},
		{"a tenor over one rule from the scenarios", rate, "{tenor: 5y}", "[{value: {tenor: 5y, scalar: 1, spread: 0.01}}]", "{tenor: 5y, scalar: 1, spread: 0.01}"},
		{"a spread over one rule from the scenarios", rate, "{spread: 0.03}", "[{value: {tenor: 5y, scalar: 1, spread: 0.01}}]", "{tenor: 5y, scalar: 1, spread: 0.03}"},
		{"an improvement's rate over a scale", improvement, "{rate: 0.01}", "[{value: {scale: a.csv}}]", "!mortality.improvement: x.yaml gives a fixed rate and the product's own is a table"},
		{"a block that is no rate over a number", improvement, "{base_year: 2016}", "0.01", "{base_year: 2016}"},
	} {
		t.Run(c.name, func(t *testing.T) {
			at := func(value string) *yamlx.Node {
				block, key, _ := strings.Cut(c.key, ".")
				return node(block + ": {" + key + ": " + value + "}\n")
			}
			doc, own := at(c.file), at(c.own)
			was := own.Flow()
			err := fitParts(doc, own, nil)
			if stops, ok := strings.CutPrefix(c.want, "!"); ok {
				if err == nil || !strings.Contains(err.Error(), stops) {
					t.Errorf("%v, want %q", err, stops)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if own.Flow() != was { // the products share what is read once
				t.Errorf("the check changed the product's own: %s", own.Flow())
			}
			takeParts(own, doc)
			if got, want := yamlx.Merge(own, doc).At(c.key).Flow(), node("x: "+c.want+"\n").Get("x").Flow(); got != want {
				t.Errorf("runs as %s, want %s", got, want)
			}
		})
	}
}

// Two products and one sensitivity run twice: neither run changes what the
// other reads.
func TestAllLinesPartsShareNothing(t *testing.T) {
	dir, o := unreachedModel(t, nil)
	if err := os.MkdirAll(filepath.Join(dir, "sens"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeText(t, filepath.Join(dir, "sens", "every.yaml"), "universal_life:\n  crediting: {floor: 0.06}\n")
	o.Sensitivities = filepath.Join(dir, "sensitivities.yaml")
	writeText(t, o.Sensitivities, "sensitivities:\n  - {name: one, all_lines: sens/every.yaml}\n  - {name: two, all_lines: sens/every.yaml}\n")
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"ul", "ulsg"} {
		read := func(at ...string) string {
			return mustReadFile(t, filepath.Join(append(append([]string{o.Out}, at...), line, "aggregate_cashflows.csv")...))
		}
		if one := read("sensitivities", "one"); one != read("sensitivities", "two") || one == read() {
			t.Errorf("%s: the two runs differ, or change nothing", line)
		}
	}
}

// Some settings of a block on every product, where one product has the block
// and another has none: the first runs as with the same settings on its own
// page; the second as it does without the sensitivity, and the run log, the
// load report and the page's words name it. It never runs on the settings
// left out read as 0. With every setting given, the second has the block too.
func TestAllLinesPartWithoutTheBlock(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	type product struct{ product, records, layout, file string }
	fda := product{"fda", "modelpoints_fda", "actuarigo_fda", "liability_assumptions_fda.yaml"}
	iswl := product{"iswl", "modelpoints_iswl", "actuarigo_iswl", "liability_assumptions_iswl.yaml"}
	fia := product{"fia", "modelpoints_fia", "actuarigo_fia", "liability_assumptions_fia.yaml"}
	plt := product{"term", "modelpoints_term_plt", "actuarigo_term_plt", "liability_assumptions_term_plt.yaml"}
	term := product{"term", "modelpoints_term", "actuarigo_standard", "liability_assumptions_term.yaml"}
	const dynamic = "lapse:\n  dynamic: "
	const mva = "account_value:\n  contract:\n    market_value_adjustment: "
	const iswlMVA = "interest_sensitive_whole_life:\n  market_value_adjustment: "
	const fiaMVA = "fixed_indexed_annuity:\n  contract:\n    market_value_adjustment: "
	for _, c := range []struct {
		name, key   string
		has, none   product
		block, part string // the first's own, and what is typed
		without     string // the second's own
		whole       bool   // every setting typed
	}{
		{name: "dynamic lapse", key: "lapse.dynamic", has: fda, none: fda, block: dynamic + "{market_rate: {tenor: 5y}, sensitivity: 10, floor: 0.5, cap: 3}\n", part: dynamic + "{sensitivity: 40}\n"},
		{name: "a whole dynamic lapse", key: "lapse.dynamic", has: fda, none: fda, block: dynamic + "{market_rate: {tenor: 5y}, sensitivity: 10, floor: 0.5, cap: 3}\n", part: dynamic + "{market_rate: {tenor: 5y}, sensitivity: 40, floor: 0.6, cap: 2}\n", whole: true},
		{name: "fda mva", key: "account_value.contract.market_value_adjustment", has: fda, none: fda, block: mva + "{market_rate: {tenor: 5y}, renews: true, floor: -0.2}\n", part: mva + "{floor: -0.001}\n"},
		{name: "an fda mva, every setting its page asks for", key: "account_value.contract.market_value_adjustment", has: fda, none: fda, block: mva + "{market_rate: {tenor: 5y}, renews: true, floor: -0.2}\n", part: mva + "{market_rate: {tenor: 10y}, renews: true, floor: -0.001, cap: 0.001}\n", whole: true},
		{name: "an iswl mva, every setting its page asks for", key: "interest_sensitive_whole_life.market_value_adjustment", has: iswl, none: iswl, block: iswlMVA + "{market_rate: {tenor: 10y}}\n", part: iswlMVA + "{market_rate: {tenor: 5y}, renews: true, floor: -0.001, cap: 0.001}\n", whole: true},
		{name: "iswl mva", key: "interest_sensitive_whole_life.market_value_adjustment", has: iswl, none: iswl, block: iswlMVA + "{market_rate: {tenor: 10y}}\n", part: iswlMVA + "{floor: -0.001}\n"},
		{name: "fia mva", key: "fixed_indexed_annuity.contract.market_value_adjustment", has: fia, none: fia, block: fiaMVA + "{market_rate: {tenor: 5y}, reference_rate: 0.03, period_months: 60, renews: true}\n", part: fiaMVA + "{reference_rate: 0.06}\n"},
		{name: "art start age", key: "post_level_term.art_premium_per_1000", has: plt, none: term, block: "post_level_term:\n  art_premium_per_1000: {start_age: 18, rates: [" + strings.TrimSuffix(strings.Repeat("1, 2, 3, 4, 5, 6, 7, 8, 9, 10, ", 9), ", ") + "]}\n", part: "post_level_term:\n  art_premium_per_1000: {start_age: 17}\n"},
		{name: "art mode factors", key: "post_level_term.art_modal_factors", has: plt, none: term, part: "post_level_term:\n  art_modal_factors: {monthly: 0.09}\n"},
		{name: "improvement's base year", key: "mortality.improvement", has: term, none: term, without: "mortality:\n  improvement: ~\n", block: "mortality:\n  improvement: {rate: 0.01, base_year: 2015}\n", part: "mortality:\n  improvement: {base_year: 2000}\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			row := func(name string, p product, own string) string {
				writeText(t, filepath.Join(dir, name+".yaml"), "format_version: 2\nextends: "+filepath.Join(td, p.file)+"\n"+own)
				return "  - {name: " + name + ", product: " + p.product + ", inforce: " + filepath.Join(td, p.records) + ".csv, inforce_layout: " + filepath.Join(td, "inforce", p.layout) + ".yaml, assumptions: " + name + ".yaml, reserve_method: pv_cash_flows}\n"
			}
			writeText(t, filepath.Join(dir, "projection.yaml"), "valuation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\nscenarios: {interest: "+td+"/interest_scenarios_3.yaml, index: "+td+"/index_scenarios.yaml, run: 1}\nlines_of_business:\n"+
				row("has", c.has, c.block)+row("without", c.none, c.without))
			writeText(t, filepath.Join(dir, "every.yaml"), "format_version: 2\n"+c.part)
			writeText(t, filepath.Join(dir, "hand.yaml"), "format_version: 2\nextends: has.yaml\n"+c.part)
			writeText(t, filepath.Join(dir, "sensitivities.yaml"), "sensitivities:\n  - {name: every, all_lines: every.yaml}\n  - {name: hand, lines: {has: hand.yaml}}\n")
			var log strings.Builder
			o := Options{Projection: filepath.Join(dir, "projection.yaml"), Sensitivities: filepath.Join(dir, "sensitivities.yaml"), Out: filepath.Join(dir, "out"), Nonforfeiture: "none", Financials: "none", LoadReport: true, Log: &log}
			if err := Run(context.Background(), o); err != nil {
				t.Fatal(err)
			}
			read := func(line string, at ...string) string {
				return mustReadFile(t, filepath.Join(append(append([]string{o.Out}, at...), line, "aggregate_cashflows.csv")...))
			}
			if got := read("has", "sensitivities", "every"); got != read("has", "sensitivities", "hand") || got == read("has") {
				t.Error("the product with the block is not its run with the setting on its own page, or did not change")
			}
			if same := read("without", "sensitivities", "every") == read("without"); same == c.whole {
				t.Errorf("the product without the block unchanged: %v", same)
			}
			const words = "'s %s is not changed (its assumptions have none"
			for where, text := range map[string]string{"the log": log.String(), "the load report": mustReadFile(t, filepath.Join(o.Out, "sensitivities", "every", "without", "load_report.csv"))} {
				if said := strings.Contains(text, "without"+strings.Replace(words, "%s", InputLabel(c.key), 1)); said == c.whole {
					t.Errorf("%s names the product: %v\n%s", where, said, text)
				}
				if strings.Contains(text, "has"+strings.Replace(words, "%s", InputLabel(c.key), 1)) {
					t.Errorf("%s names the product with the block", where)
				}
			}
			lines := []projection.Line{{Name: "has", Product: c.has.product, Assumptions: filepath.Join(dir, "has.yaml")}, {Name: "without", Product: c.none.product, Assumptions: filepath.Join(dir, "without.yaml")}}
			none, err := PartsAbsent(filepath.Join(dir, "every.yaml"), lines, nil)
			if err != nil {
				t.Fatal(err)
			}
			if want := map[bool]string{false: "without"}[c.whole]; strings.Join(none[c.key], " ") != want {
				t.Errorf("the page names %v, want %q", none, want)
			}
		})
	}
}

// A rate of dividends says once where the product has no dividends.
func TestAllLinesSectionWithoutIt(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, product, records, layout, file, over, said string }{
		{"a rate of dividends", "whole_life", "modelpoints_wl", "actuarigo_standard", "liability_assumptions_wl", "dividends:\n  accumulation_rate: {rate: 0.06, floor: 0.02}\n", "every: without's " + InputLabel("dividends.accumulation_rate") + " is not used (the product has no dividends)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			writeText(t, filepath.Join(dir, "projection.yaml"), "valuation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\nscenarios: {interest: "+td+"/interest_scenarios_3.yaml, index: "+td+"/index_scenarios.yaml, run: 1}\nlines_of_business:\n"+
				"  - {name: without, product: "+c.product+", inforce: "+td+"/"+c.records+".csv, inforce_layout: "+td+"/inforce/"+c.layout+".yaml, assumptions: "+td+"/"+c.file+".yaml, reserve_method: pv_cash_flows}\n")
			writeText(t, filepath.Join(dir, "every.yaml"), "format_version: 2\n"+c.over)
			writeText(t, filepath.Join(dir, "sensitivities.yaml"), "sensitivities:\n  - {name: every, all_lines: every.yaml}\n")
			var log strings.Builder
			o := Options{Projection: filepath.Join(dir, "projection.yaml"), Sensitivities: filepath.Join(dir, "sensitivities.yaml"), Out: filepath.Join(dir, "out"), Nonforfeiture: "none", Financials: "none", Log: &log}
			if err := Run(context.Background(), o); err != nil {
				t.Fatal(err)
			}
			read := func(at ...string) string {
				return mustReadFile(t, filepath.Join(append(append([]string{o.Out}, at...), "without", "aggregate_cashflows.csv")...))
			}
			if moved := read("sensitivities", "every") != read(); moved {
				t.Errorf("the product moved: %v", moved)
			}
			if !strings.Contains(log.String(), c.said) || strings.Contains(log.String(), "not given") {
				t.Errorf("want %q in\n%s", c.said, log.String())
			}
		})
	}
}

// A whole group typed on every product runs, on a product without it, as the
// same group written in the product's own file: with an MVA
// inside it, and for a list (riders, expense items), which is no block.
func TestAllLinesGroupWithoutIt(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	const mva = "market_value_adjustment: {market_rate: {tenor: 5y, spread: 0.02}, renews: true, floor: -0.05, cap: 0.05"
	const charges = "surrender_charge_by_policy_year: [0.08, 0.07, 0.06, 0.05, 0.04, 0.03, 0.02]"
	const riders = "riders:\n  - {name: TERM_SPOUSE, kind: term, life: secondary, premium_per_1000: {table: TD/riders/term_prem_per_1000.csv}, term_years: 15}\n" +
		"  - {name: TERM_INS, kind: term, premium_per_1000: {table: TD/riders/term_prem_per_1000.csv}, term_years: 5}\n" +
		"  - {name: ADB, kind: accidental_death, claim_rate: {table: TD/riders/adb_q.csv}, premium_per_1000: {table: TD/riders/adb_prem_per_1000.csv}, expense_pct_of_premium: 0.1, to_age: 60}\n"
	for _, c := range []struct{ name, product, records, layout, file, without, typed string }{
		{"expenses", "fda", "modelpoints_fda", "actuarigo_fda", "liability_assumptions_fda", "expenses: ~\n", "expenses:\n  items: [{name: Extra, charged_on: per_policy, rate: 100}]\n  premium_tax: 0.02\n"},
		{"an fda contract with an mva", "fda", "modelpoints_fda", "actuarigo_fda", "liability_assumptions_fda", "account_value:\n  contract: ~\n", "account_value:\n  contract: {" + charges + ", " + mva + "}}\n"},
		{"an fia contract with an mva", "fia", "modelpoints_fia", "actuarigo_fia", "liability_assumptions_fia", "fixed_indexed_annuity:\n  contract: ~\n", "fixed_indexed_annuity:\n  contract: {" + charges + ", " + mva + ", period_months: 12, reference_rate: 0.03}}\n"},
		{"an iswl mva", "iswl", "modelpoints_iswl", "actuarigo_iswl", "liability_assumptions_iswl", "interest_sensitive_whole_life:\n  market_value_adjustment: ~\n", "interest_sensitive_whole_life:\n  " + mva + "}\n"},
		{"riders and their costs", "term", "modelpoints_riders_term", "actuarigo_riders", "riders_term", "", riders},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.typed = strings.ReplaceAll(c.typed, "TD/", td+"/")
			dir := t.TempDir()
			writeText(t, filepath.Join(dir, "without.yaml"), "format_version: 2\nextends: "+td+"/"+c.file+".yaml\n"+c.without)
			writeText(t, filepath.Join(dir, "hand.yaml"), "format_version: 2\nextends: without.yaml\n"+c.typed)
			writeText(t, filepath.Join(dir, "every.yaml"), "format_version: 2\n"+c.typed)
			writeText(t, filepath.Join(dir, "projection.yaml"), "valuation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\nscenarios: {interest: "+td+"/interest_scenarios_3.yaml, index: "+td+"/index_scenarios.yaml, run: 1}\nlines_of_business:\n"+
				"  - {name: without, product: "+c.product+", inforce: "+td+"/"+c.records+".csv, inforce_layout: "+td+"/inforce/"+c.layout+".yaml, assumptions: without.yaml, reserve_method: pv_cash_flows}\n")
			writeText(t, filepath.Join(dir, "sensitivities.yaml"), "sensitivities:\n  - {name: every, all_lines: every.yaml}\n  - {name: hand, lines: {without: hand.yaml}}\n")
			var log strings.Builder
			o := Options{Projection: filepath.Join(dir, "projection.yaml"), Sensitivities: filepath.Join(dir, "sensitivities.yaml"), Out: filepath.Join(dir, "out"), Nonforfeiture: "none", Financials: "none", Log: &log}
			if err := Run(context.Background(), o); err != nil {
				t.Fatal(err)
			}
			read := func(at ...string) string {
				return mustReadFile(t, filepath.Join(append(append([]string{o.Out}, at...), "without", "aggregate_cashflows.csv")...))
			}
			got := read("sensitivities", "every")
			if got != read("sensitivities", "hand") {
				t.Error("not the run with the group in the product's own file")
			}
			if got == read() {
				t.Error("the sensitivity changes nothing")
			}
			if strings.Contains(log.String(), "is not changed") {
				t.Errorf("the log names the product:\n%s", log.String())
			}
		})
	}
}
