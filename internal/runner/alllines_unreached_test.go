package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// unreachedModel is a model of two UL lines and two term lines (termplt with
// a post-level term period, term with none) in a folder of its own, each on
// its fixture with edits made: by line, pairs of what the file holds and
// what replaces it.
func unreachedModel(t *testing.T, edits map[string][]string) (dir string, o Options) {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	// The assumptions are written beside the tables and record files they name.
	for _, sub := range []string{"plt_tables", "inforce"} {
		if err := os.CopyFS(filepath.Join(dir, sub), os.DirFS(filepath.Join(td, sub))); err != nil {
			t.Fatal(err)
		}
	}
	tables, _ := filepath.Glob(td + "/*.csv")
	for _, p := range tables {
		writeText(t, filepath.Join(dir, filepath.Base(p)), mustReadFile(t, p))
	}
	files := map[string]string{"ul": "ul", "ulsg": "ulsg", "term": "term", "termplt": "term_plt"}
	for line, f := range files {
		text := strings.ReplaceAll(mustReadFile(t, td+"/liability_assumptions_"+f+".yaml"), "../tables/", filepath.Dir(td)+"/tables/")
		text = strings.Replace(text, "extends: liability", "extends: "+td+"/liability", 1)
		for i := 0; i < len(edits[line]); i += 2 {
			if !strings.Contains(text, edits[line][i]) {
				t.Fatalf("%s does not hold %q", line, edits[line][i])
			}
			text = strings.Replace(text, edits[line][i], edits[line][i+1], 1)
		}
		writeText(t, filepath.Join(dir, line+".yaml"), text)
	}
	row := func(name, product, records, layout string) string {
		return "  - {name: " + name + ", product: " + product + ", inforce: " + records + ".csv, inforce_layout: inforce/" + layout + ".yaml, assumptions: " + name + ".yaml, reserve_method: pv_cash_flows}\n"
	}
	writeText(t, filepath.Join(dir, "projection.yaml"), "valuation_date: 2026-01-31\nhorizon_years: 12\ntime_step: monthly\nlines_of_business:\n"+
		row("ul", "ul", "modelpoints_ul", "actuarigo_ul")+row("ulsg", "ul", "modelpoints_ulsg", "actuarigo_ulsg")+
		row("termplt", "term", "modelpoints_term_plt", "actuarigo_term_plt")+row("term", "term", "modelpoints_term", "actuarigo_standard"))
	writeText(t, filepath.Join(dir, "stop.csv"), "sex,value\nM,95\nF,94\n")
	layout := filepath.Join(dir, "inforce", "actuarigo_ul.yaml")
	writeText(t, layout, mustReadFile(t, layout)+"\nattributes:\n  sex_code: {column: sex}\n  stop_age: {column: stop_age}\n")
	// A table with no row for the women, and a column blank for them.
	writeText(t, filepath.Join(dir, "stop_m.csv"), "sex,value\nM,80\n")
	records := strings.Split(strings.TrimSpace(mustReadFile(t, filepath.Join(dir, "modelpoints_ul.csv"))), "\n")
	for i, r := range records {
		switch {
		case i == 0:
			records[i] = r + ",stop_age"
		case strings.Split(r, ",")[2] == "M":
			records[i] = r + ",80"
		default:
			records[i] = r + ","
		}
	}
	writeText(t, filepath.Join(dir, "modelpoints_ul.csv"), strings.Join(records, "\n")+"\n")
	return dir, Options{Projection: withFixtureScenarios(t, filepath.Join(dir, "projection.yaml")), Out: filepath.Join(dir, "out"), Nonforfeiture: "none", Financials: "none", LoadReport: true}
}

func writeText(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Scale or Add on every product changes the products that give the input a
// value, and a blank that stands for a number; a product that gives nothing
// there runs as it does without the sensitivity, and never stops it (owner,
// 2026-12-23). Each run: the lines changed are, file for file, a run of
// their assumptions with the numbers typed; the others are the base's. The
// save's check (AllLinesStops) and the page's words (AllLinesEffects) agree.
// An operator no line gives anything to still stops the run.
func TestAllLinesOperatorUnreached(t *testing.T) {
	const ulBlock, bonus = "\nuniversal_life:\n", "account_value_bonus_pct_by_policy_year"
	const discount = "\ndiscount_rate: 0.05"
	fee := func(x string) []string {
		return []string{"\n  charges:\n", "\n  charges:\n    guaranteed: {policy_fee_monthly: " + x + "}\n"}
	}
	give := func(key, value string) []string { return []string{ulBlock, ulBlock + "  " + key + ": " + value + "\n"} }
	const crediting = "  crediting:\n    guarantee_months: 12\n    stub:    {rate: 0.0400}\n    issue:   {rate: 0.0400}\n    renewal: {tenor: 5y, scalar: 1.0, spread: -0.0125}\n    floor: 0.02\n    ceiling: 0.20\n"
	byRules := []string{crediting, "  crediting:\n    - {sex: male, value: {stub: {rate: 0.04}, renewal: {rate: 0.03}, floor: 0.02, ceiling: 0.2}}\n    - {value: {stub: {rate: 0.04}, renewal: {rate: 0.03}, floor: 0.01, ceiling: 0.2}}\n"}
	type lines map[string][]string
	for _, c := range []struct {
		name, over string
		edits      lines    // the lines' assumptions
		typed      lines    // the edits that give the changed lines' own numbers
		same       []string // the lines that take the input and are not changed
		rules      []string // those of them that give it by rules
		stops      string
	}{
		{name: "a schedule each", over: "universal_life:\n  " + bonus + ": {times: 2}\n",
			edits: lines{"ul": give(bonus, "[0, 0.01]"), "ulsg": give(bonus, "[0.01]")},
			typed: lines{"ul": give(bonus, "[0, 0.02]"), "ulsg": give(bonus, "[0.02]")}},
		{name: "a schedule left out", over: "universal_life:\n  " + bonus + ": {times: 2}\n",
			edits: lines{"ul": give(bonus, "[0, 0.01]")}, typed: lines{"ul": give(bonus, "[0, 0.02]")}, same: []string{"ulsg"}},
		{name: "a schedule left out, add", over: "universal_life:\n  " + bonus + ": {plus: 0.01}\n",
			edits: lines{"ul": give(bonus, "[0, 0.01]")}, typed: lines{"ul": give(bonus, "[0.01, 0.02]")}, same: []string{"ulsg"}},
		{name: "a schedule ~", over: "universal_life:\n  " + bonus + ": {times: 2}\n",
			edits: lines{"ul": give(bonus, "[0, 0.01]"), "ulsg": give(bonus, "~")}, typed: lines{"ul": give(bonus, "[0, 0.02]")}, same: []string{"ulsg"}},
		{name: "a schedule []", over: "universal_life:\n  " + bonus + ": {times: 2}\n",
			edits: lines{"ul": give(bonus, "[0, 0.01]"), "ulsg": give(bonus, "[]")}, typed: lines{"ul": give(bonus, "[0, 0.02]")}, same: []string{"ulsg"}},
		{name: "a schedule of blank rules", over: "universal_life:\n  " + bonus + ": {times: 2}\n",
			edits: lines{"ul": give(bonus, "[0, 0.01]"), "ulsg": give(bonus, "[{sex: male, value: []}, {value: ~}]")}, typed: lines{"ul": give(bonus, "[0, 0.02]")}, same: []string{"ulsg"}},
		{name: "a schedule by rules, some blank", over: "universal_life:\n  " + bonus + ": {times: 2}\n",
			edits: lines{"ul": give(bonus, "[{sex: male, value: [0.01]}, {value: []}]")}, typed: lines{"ul": give(bonus, "[{sex: male, value: [0.02]}, {value: []}]")}, same: []string{"ulsg"}},
		{name: "a schedule of no line", over: "universal_life:\n  " + bonus + ": {times: 2}\n", stops: "has nothing to apply to"},
		{name: "a post-level schedule", over: "post_level_term:\n  excess_lapse_reference: {times: 2}\n",
			typed: lines{"termplt": {"excess_lapse_reference: [0.03]", "excess_lapse_reference: [0.06]"}}, same: []string{"term"}},
		{name: "a post-level number with no default", over: "post_level_term:\n  art_policy_fee_annual: {times: 2}\n",
			typed: lines{"termplt": {"art_policy_fee_annual: 65", "art_policy_fee_annual: 130"}}, same: []string{"term"}},
		{name: "a number with no default", over: "discount_rate: {times: 0.8}\n",
			edits: lines{"ulsg": {discount, ""}},
			typed: lines{"ul": {discount, "\ndiscount_rate: 0.04"}, "term": {discount, "\ndiscount_rate: 0.04"}, "termplt": {"\nbasis_name:", "\ndiscount_rate: 0.04\nbasis_name:"}}, same: []string{"ulsg"}},
		{name: "a number with a default", over: "lapse:\n  additive: {plus: 0.01}\n",
			typed: lines{"ul": {"\nlapse:\n", "\nlapse:\n  additive: 0.01\n"}, "ulsg": {"\nlapse:\n", "\nlapse:\n  additive: 0.01\n"}, "term": {"\nlapse:\n", "\nlapse:\n  additive: 0.01\n"},
				"termplt": {"\npost_level_term:\n", "\nlapse:\n  additive: 0.01\npost_level_term:\n"}}},
		{name: "a blank in words with no default", over: "universal_life:\n  charges:\n    guaranteed:\n      policy_fee_monthly: {times: 0.5}\n",
			edits: lines{"ul": fee("12"), "ulsg": fee("~")}, typed: lines{"ul": fee("6")}, same: []string{"ulsg"}},
		{name: "a blank in words", over: "universal_life:\n  premium_stop_age: {plus: -5}\n",
			edits: lines{"ulsg": {"  premium_stop_age: 95\n", ""}}, typed: lines{"ul": {"premium_stop_age: 95", "premium_stop_age: 90"}}, same: []string{"ulsg"}},
		{name: "a table", over: "universal_life:\n  premium_stop_age: {plus: -5}\n",
			edits: lines{"ul": {"premium_stop_age: 95", "premium_stop_age: {from_table: stop.csv}"}, "ulsg": {"  premium_stop_age: 95\n", ""}},
			typed: lines{"ul": {"premium_stop_age: 95", "premium_stop_age: [{sex: male, value: 90}, {value: 89}]"}}, same: []string{"ulsg"}},
		{name: "the in-force file", over: "universal_life:\n  premium_stop_age: {plus: -5}\n",
			edits: lines{"ul": {"premium_stop_age: 95", "premium_stop_age: {from_inforce: sex_code, codes: {M: 95, F: 94}}"}, "ulsg": {"  premium_stop_age: 95\n", ""}},
			typed: lines{"ul": {"premium_stop_age: 95", "premium_stop_age: [{sex: male, value: 90}, {value: 89}]"}}, same: []string{"ulsg"}},
		{name: "a table with no row for some, add", over: "universal_life:\n  premium_stop_age: {plus: -5}\n",
			edits: lines{"ul": {"premium_stop_age: 95", "premium_stop_age: {from_table: stop_m.csv}"}, "ulsg": {"  premium_stop_age: 95\n", ""}},
			typed: lines{"ul": {"premium_stop_age: 95", "premium_stop_age: [{sex: male, value: 75}, {value: ~}]"}}, same: []string{"ulsg"}},
		{name: "a column with blank cells, add", over: "universal_life:\n  premium_stop_age: {plus: -5}\n",
			edits: lines{"ul": {"premium_stop_age: 95", "premium_stop_age: {from_inforce: stop_age}"}, "ulsg": {"  premium_stop_age: 95\n", ""}},
			typed: lines{"ul": {"premium_stop_age: 95", "premium_stop_age: [{sex: male, value: 75}, {value: ~}]"}}, same: []string{"ulsg"}},
		{name: "a floor in a block by rules, times", over: "universal_life:\n  crediting:\n    floor: {times: 3}\n",
			edits: lines{"ul": byRules}, typed: lines{"ulsg": {"floor: 0.02", "floor: 0.06"}}, same: []string{"ul"}, rules: []string{"ul"}},
		{name: "a floor in a block by rules, plus", over: "universal_life:\n  crediting:\n    floor: {plus: 0.04}\n",
			edits: lines{"ul": byRules}, typed: lines{"ulsg": {"floor: 0.02", "floor: 0.06"}}, same: []string{"ul"}, rules: []string{"ul"}},
		{name: "a ceiling in a block by rules, times", over: "universal_life:\n  crediting:\n    ceiling: {times: 0.1}\n",
			edits: lines{"ul": byRules}, typed: lines{"ulsg": {"ceiling: 0.20", "ceiling: 0.02"}}, same: []string{"ul"}, rules: []string{"ul"}},
		{name: "a ceiling in a block by rules, plus", over: "universal_life:\n  crediting:\n    ceiling: {plus: -0.18}\n",
			edits: lines{"ul": byRules}, typed: lines{"ulsg": {"ceiling: 0.20", "ceiling: 0.02"}}, same: []string{"ul"}, rules: []string{"ul"}},
		{name: "maturity age left out, add", over: "universal_life:\n  maturity_age: {plus: -25}\n",
			edits: lines{"ul": give("maturity_age", "120")}, typed: lines{"ul": give("maturity_age", "95")}, same: []string{"ulsg"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, o := unreachedModel(t, c.edits)
			every := filepath.Join(dir, "every.yaml")
			writeText(t, every, c.over)
			o.Sensitivities = filepath.Join(dir, "sensitivities.yaml")
			writeText(t, o.Sensitivities, "sensitivities:\n  - {name: every, all_lines: every.yaml}\n")
			var log strings.Builder
			o.Log = &log
			err := Run(context.Background(), o)
			stops, unchecked := AllLinesStops(o, every, every, nil)
			if unchecked != nil {
				t.Fatal(unchecked)
			}
			if (err != nil) != (len(stops) > 0) {
				t.Errorf("the run: %v; the save's check: %v", err, stops)
			}
			if c.stops != "" {
				if err == nil || !strings.Contains(err.Error(), c.stops) {
					t.Errorf("the run: %v, want %q", err, c.stops)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			both := lines{}
			for _, l := range []string{"ul", "ulsg", "term", "termplt"} {
				if both[l] = c.edits[l]; c.typed[l] != nil {
					both[l] = c.typed[l]
				}
			}
			_, control := unreachedModel(t, both)
			if err := Run(context.Background(), control); err != nil {
				t.Fatal(err)
			}
			_, _, ls, err := selectedLines(o)
			if err != nil {
				t.Fatal(err)
			}
			effects, err := AllLinesEffects(every, ls, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range effects {
				l := e.Line
				read := func(out string) string { return mustReadFile(t, filepath.Join(out, l, "aggregate_cashflows.csv")) }
				base, got := read(o.Out), read(filepath.Join(o.Out, "sensitivities", "every"))
				if got != read(control.Out) {
					t.Errorf("%s does not run as its numbers typed", l)
				}
				if (got != base) != (c.typed[l] != nil) {
					t.Errorf("%s: changed %v, want %v", l, got != base, c.typed[l] != nil)
				}
				same := slices.Contains(c.same, l)
				if (len(e.NotReached) > 0) != same {
					t.Errorf("%s: the page says not reached %v, want %v", l, e.NotReached, same)
				}
				why := "is not changed (its assumptions give none"
				if slices.Contains(c.rules, l) {
					why = "is not changed (its assumptions give it by rules"
				}
				if len(e.ByRules) > 0 != slices.Contains(c.rules, l) {
					t.Errorf("%s: the page says given by rules %v, want %v", l, e.ByRules, c.rules)
				}
				said := false
				for _, row := range strings.Split(log.String(), "\n") {
					said = said || strings.Contains(row, "every: "+l+"'s ") && strings.Contains(row, why)
				}
				if said != same {
					t.Errorf("%s: the run log's note, want %v:\n%s", l, same, log.String())
				}
				if strings.Contains(mustReadFile(t, filepath.Join(o.Out, "sensitivities", "every", l, "load_report.csv")), why) != same {
					t.Errorf("%s: the load report's row, want %v", l, same)
				}
			}
		})
	}
}
