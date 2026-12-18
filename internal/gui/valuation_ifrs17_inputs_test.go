package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/goccy/go-yaml"
)

// ip2dFile is the mixed fixture's valuation file as saved, parsed.
func ip2dFile(t *testing.T, dir string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "valuations", "ifrs17.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// ip2dSave posts the page's edits and returns the page it answers.
func ip2dSave(t *testing.T, s *Server, values, members map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{}
	if values != nil {
		body["values"] = values
	}
	if members != nil {
		body["members"] = members
	}
	return reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", body)
}

// memberOfRow is a row's member by name.
func memberOfRow(row map[string]any, name string) map[string]any {
	ms, _ := row["members"].([]any)
	for _, m := range ms {
		if m.(map[string]any)["name"] == name {
			return m.(map[string]any)
		}
	}
	return nil
}

// IP2d §1-§4, §6: every row on its page and group with its label, small
// print and blank, as IP_overview's placement table gives them; the
// products' tables list the valuation's products in the model's order by
// name, with their columns; Risk adjustment is a section of its own after
// Liabilities; a row per treaty.
func TestIFRS17InputRows(t *testing.T) {
	s, _ := ifrs17Server(t, nil)
	page := ifrs17Page(t, s)
	var ids []string
	for _, sec := range page["sections"].([]any) {
		ids = append(ids, sec.(map[string]any)["id"].(string))
	}
	if j := strings.Join(ids, " "); !strings.Contains(j, "liabilities risk scenarios") {
		t.Errorf("the sections: %s", j)
	}
	for _, sec := range page["sections"].([]any) {
		if sm := sec.(map[string]any); sm["id"] == "scenarios" && sm["subtitle"] != "The scenarios and curves for the current close, 2026-01-31. A new close gets its own." {
			t.Errorf("Scenarios and rates' subtitle: %v", sm["subtitle"])
		}
	}
	for _, c := range []struct{ input, group, label, small, blank string }{
		{"setting:premium_experience", "Contractual service margin", "Premiums received that differ from those expected", "Whether the difference relates to future service or to the period", "Adjust the contractual service margin"},
		{"setting:coverage_units_discount", "Contractual service margin", "Coverage units", "How future service is weighed when the margin is released", "Discounted at the locked-in curve"},
		{"block:ifrs17.lines.*.in_scope", "Measurement, by product", "In scope", "A blank is the program's choice for the product type.", "In scope"},
		{"block:ifrs17.lines.*.coverage_units", "Measurement, by product", "Coverage units", "", "The product type's own"},
		{"block:ifrs17.lines.*.investment_component", "Measurement, by product", "Investment component", "", "The product type's own"},
		{"block:ifrs17.lines.*.illiquidity_premium", "Measurement, by product", "Illiquidity premium", "", "0"},
		{"setting:maintenance_expense_share", "Expenses, finance income and the onerous test, by product", "Maintenance expenses that count", "The two expense columns are shares from 0 to 1. Blank: all of them.", "1: all of them"},
		{"setting:acquisition_expense_share", "Expenses, finance income and the onerous test, by product", "Acquisition expenses that count", "", "1: all of them"},
		{"block:ifrs17.lines.*.finance_income", "Expenses, finance income and the onerous test, by product", "Finance income or expenses", "", "Profit or loss"},
		{"block:ifrs17.lines.*.onerous_ra_load", "Expenses, finance income and the onerous test, by product", "Onerous test load", "", "Prior close: the product's ratio of risk adjustment to outflows at the prior close"},
		{"block:ifrs17.groups.no_significant_risk_margin", "Profitability when first recognized", "Margin for no significant possibility of becoming onerous", "A share of the present value of premiums.", "No contract is put in that profitability"},
		{"block:ifrs17.treaties.coins_term_50.non_performance", "Reinsurance held", "coins_term_50 · reinsurer's non-performance", "The share of expected recoveries not expected to be paid.", "0"},
		{"setting:ra_method", "Method", "Method", textIFRS17RAMethod, ""},
		{"setting:ra_supplied", "Method", "Supplied risk adjustment", "", "None: under Supplied, a product given neither has no risk adjustment"},
		{"setting:ra_mortality_shock", "ifrs_co · stresses", "Mortality increase", textIFRS17Shock, textIFRS17ShockBlank},
		{"setting:ra_expense_shock", "ifrs_co · stresses", "Expense increase", textIFRS17Shock, textIFRS17ShockBlank},
		{"setting:ra_correlation", "ifrs_co · stresses", "Correlations between the stresses", "A table over the five stresses · Blank: The larger of the two lapse losses, plus the larger of mortality and longevity, plus expenses", ""},
		{"setting:ra_coc_rate", "Cost of capital", "Cost of capital rate", "Read under the cost of capital method only", "Under that method the risk adjustment is not calculated"},
		{"setting:ra_confidence_level", "Disclosure", "Confidence level", "Given, never calculated", "The disclosure says it is not given"},
		{"setting:current_curve", "Curves at 2026-01-31", "Current discount curve", "Spot rates · 6 tenors · each product's illiquidity premium is added to it (Liabilities)", "Nothing is measured"},
		{"close:scenario_file", "Scenarios at 2026-01-31", "Stochastic scenarios", "Used in place of the one path on the curve's own forward rates · Blank: One path on the curve's forward rates", "One path on the curve's forward rates"},
	} {
		r := valuationRowOf(page, c.input)
		if r == nil {
			t.Errorf("%s: no row", c.input)
			continue
		}
		small, _ := r["small"].(string)
		blank, _ := r["blank"].(string)
		if g := groupOf(page, c.input); g != c.group || r["label"] != c.label || small != c.small || c.blank != "" && blank != c.blank {
			t.Errorf("%s: group %q, label %q, small %q, blank %q", c.input, g, r["label"], small, blank)
		}
	}
	// The products, in the model's order, by name; each column's blank
	// what it runs as.
	cov := valuationRowOf(page, "block:ifrs17.lines.*.coverage_units")
	var names []string
	for _, m := range cov["members"].([]any) {
		names = append(names, m.(map[string]any)["label"].(string))
	}
	if strings.Join(names, " ") != "term wl spia term_coins" || cov["member_head"] != "Product" {
		t.Errorf("the products: %q, %v", names, cov["member_head"])
	}
	if m := memberOfRow(cov, "spia"); m["blank"] != "Annuity payment" || m["default"] != "annuity_payment" {
		t.Errorf("spia's coverage units blank: %v", m)
	}
	if m := memberOfRow(valuationRowOf(page, "block:ifrs17.lines.*.investment_component"), "wl"); m["blank"] != "Cash value" {
		t.Errorf("wl's investment component blank: %v", m)
	}
	if m := memberOfRow(valuationRowOf(page, "block:ifrs17.lines.*.onerous_ra_load"), "term"); m["blank"] != "Prior close" {
		t.Errorf("the onerous test load's blank: %v", m)
	}
	if m := memberOfRow(valuationRowOf(page, "setting:maintenance_expense_share"), "term"); m["blank"] != "1" {
		t.Errorf("the maintenance share's blank: %v", m)
	}
	if w, _ := valuationRowOf(page, "block:ifrs17.lines.*.coverage_units")["cell_when"].(map[string]any); w["input"] != "block:ifrs17.lines.*.in_scope" {
		t.Errorf("coverage units' cells are quiet unless: %v", w)
	}
	if note, _ := valuationRowOf(page, "block:ifrs17.lines.*.onerous_ra_load")["note"].(string); !strings.HasPrefix(note, "Heaped commissions count as acquisition cash flows and renewal commissions as expenses") {
		t.Errorf("the line beneath the expenses table: %q", note)
	}
	if note, _ := valuationRowOf(page, "setting:ra_supplied")["note"].(string); note != textIFRS17Calibrate {
		t.Errorf("the line beneath Method: %q", note)
	}
	// No engine key in what the page says (the user's names aside).
	user := strings.NewReplacer("coins_term_50", "", "term_coins", "", "ifrs_co", "", "ifrs_rf", "", "2026-01-31", "")
	for _, sec := range page["sections"].([]any) {
		sm := sec.(map[string]any)
		if id := sm["id"]; id != "methodology" && id != "liabilities" && id != "risk" && id != "scenarios" {
			continue
		}
		note, _ := sm["note"].(string)
		said := []string{note}
		for _, g := range sm["groups"].([]any) {
			for _, r := range g.(map[string]any)["rows"].([]any) {
				rm := r.(map[string]any)
				for _, k := range []string{"label", "small", "blank", "note", "foot"} {
					if x, ok := rm[k].(string); ok {
						said = append(said, x)
					}
				}
				ms, _ := rm["members"].([]any)
				for _, m := range ms {
					x, _ := m.(map[string]any)["blank"].(string)
					said = append(said, x)
				}
			}
		}
		for _, x := range said {
			if k := engineKey.FindString(user.Replace(x)); k != "" && !strings.ContainsAny(k, "0123456789") {
				t.Errorf("%s says %q: the engine key %s", sm["id"], x, k)
			}
		}
	}
}

// IP2d §5, §6: each input saved from the page to the valuation file where
// the engine reads it and read back; a blank writes no key; a product's
// own share written only where it differs from its entity's; the supplied
// share and amount one at a time; a share out of its range refused alone.
func TestIFRS17InputsRoundTrip(t *testing.T) {
	s, dir := ifrs17Server(t, nil)
	page := ip2dSave(t, s, map[string]any{
		"setting:premium_experience":                          "current_service",
		"setting:coverage_units_discount":                     "none",
		"block:ifrs17.groups.no_significant_risk_margin":      "0.02",
		"block:ifrs17.treaties.coins_term_50.non_performance": "0.01",
		"setting:ra_coc_rate":                                 "0.06",
		"setting:ra_confidence_level":                         "0.75",
	}, map[string]any{
		"block:ifrs17.lines.*.in_scope":             map[string]any{"spia": false, "term": true},
		"block:ifrs17.lines.*.coverage_units":       map[string]any{"wl": "premium", "term": "death_benefit"},
		"block:ifrs17.lines.*.investment_component": map[string]any{"term_coins": "cash_value"},
		"block:ifrs17.lines.*.illiquidity_premium":  map[string]any{"wl": "0.004"},
		"block:ifrs17.lines.*.finance_income":       map[string]any{"wl": "oci"},
		"block:ifrs17.lines.*.onerous_ra_load":      map[string]any{"term": "0.03"},
		"setting:maintenance_expense_share":         map[string]any{"term": "0.5", "wl": "1"},
		"setting:acquisition_expense_share":         map[string]any{"wl": "0.6"},
		"setting:ra_method":                         map[string]any{"wl": "supplied", "term": "stressed_pv"},
		"setting:ra_supplied":                       map[string]any{"wl": map[string]any{"share": "0.05"}},
		"setting:ra_mortality_shock":                map[string]any{"ifrs_co": "0.15"},
		"setting:ra_lapse_up_shock":                 map[string]any{"ifrs_co": "0.5"},
	})
	if r, _ := page["refused"].([]any); len(r) > 0 {
		t.Fatalf("refused: %v", r)
	}
	doc := ip2dFile(t, dir)
	look := func(path string) any { return lookupPath(doc, path) }
	for path, want := range map[string]any{
		"settings.premium_experience":                   "current_service",
		"settings.coverage_units_discount":              "none",
		"settings.ra_coc_rate":                          0.06,
		"settings.ra_confidence_level":                  0.75,
		"settings.maintenance_expense_share.lines.term": 0.5,
		"settings.acquisition_expense_share.lines.wl":   0.6,
		"settings.ra_method.lines.wl":                   "supplied",
		"settings.ra_supplied.lines.wl.share":           0.05,
		"settings.ra_mortality_shock.entities.ifrs_co":  0.15,
		"settings.ra_lapse_up_shock.entities.ifrs_co":   0.5,
		"ifrs17.lines.spia.in_scope":                    false,
		"ifrs17.lines.wl.coverage_units":                "premium",
		"ifrs17.lines.term_coins.investment_component":  "cash_value",
		"ifrs17.lines.wl.illiquidity_premium":           0.004,
		"ifrs17.lines.wl.finance_income":                "oci",
		"ifrs17.lines.term.onerous_ra_load":             0.03,
		"ifrs17.groups.no_significant_risk_margin":      0.02,
		"ifrs17.treaties.coins_term_50.non_performance": 0.01,
	} {
		if got := look(path); !sameMemberValue(got, want) {
			t.Errorf("%s: %v, want %v", path, got, want)
		}
	}
	// A value equal to what the blank runs as is no key: term in scope,
	// term's coverage units its product type's, wl's maintenance share
	// its entity's, term's method the plan's default.
	for _, path := range []string{"ifrs17.lines.term.in_scope", "ifrs17.lines.term.coverage_units", "settings.maintenance_expense_share.lines.wl", "settings.ra_method.lines.term"} {
		if got := look(path); got != nil {
			t.Errorf("%s written: %v", path, got)
		}
	}
	// Read back on the page.
	page = ifrs17Page(t, s)
	for _, c := range []struct {
		input, member string
		want          any
	}{
		{"block:ifrs17.lines.*.in_scope", "spia", false},
		{"block:ifrs17.lines.*.coverage_units", "wl", "premium"},
		{"block:ifrs17.lines.*.illiquidity_premium", "wl", 0.004},
		{"setting:maintenance_expense_share", "term", 0.5},
		{"setting:ra_method", "wl", "supplied"},
	} {
		if m := memberOfRow(valuationRowOf(page, c.input), c.member); m == nil || !sameMemberValue(m["value"], c.want) {
			t.Errorf("%s for %s read back: %v", c.input, c.member, m)
		}
	}
	if r := valuationRowOf(page, "block:ifrs17.treaties.coins_term_50.non_performance"); !sameMemberValue(r["value"], 0.01) {
		t.Errorf("the treaty read back: %v", r["value"])
	}
	if r := valuationRowOf(page, "setting:premium_experience"); r["value"] != "current_service" {
		t.Errorf("premium experience read back: %v", r["value"])
	}

	// The entity's share given in the file: a product's own share equal to
	// it is no key; one that differs is written.
	raw, _ := os.ReadFile(filepath.Join(dir, "valuations", "ifrs17.yaml"))
	text := strings.Replace(string(raw), "  maintenance_expense_share:\n    lines:\n      term: 0.5\n", "  maintenance_expense_share:\n    entities:\n      ifrs_co: 0.8\n    lines:\n      term: 0.5\n", 1)
	if text == string(raw) {
		t.Fatalf("the file's maintenance share:\n%s", raw)
	}
	os.WriteFile(filepath.Join(dir, "valuations", "ifrs17.yaml"), []byte(text), 0o644)
	page = ifrs17Page(t, s)
	if m := memberOfRow(valuationRowOf(page, "setting:maintenance_expense_share"), "wl"); m["blank"] != "0.8" || m["value"] != nil {
		t.Errorf("wl's resolved share: %v", m)
	}
	ip2dSave(t, s, nil, map[string]any{"setting:maintenance_expense_share": map[string]any{"wl": "0.8", "spia": "0.7"}})
	doc = ip2dFile(t, dir)
	if look := lookupPath(doc, "settings.maintenance_expense_share.lines.wl"); look != nil {
		t.Errorf("wl's share equal to its entity's written: %v", look)
	}
	if look := lookupPath(doc, "settings.maintenance_expense_share.lines.spia"); !sameMemberValue(look, 0.7) {
		t.Errorf("spia's own share: %v", look)
	}

	// The supplied amount given: the share goes.
	ip2dSave(t, s, nil, map[string]any{"setting:ra_supplied": map[string]any{"wl": map[string]any{"amount": "1000"}}})
	doc = ip2dFile(t, dir)
	if got := lookupPath(doc, "settings.ra_supplied.lines.wl"); !sameMemberValue(lookupPath(doc, "settings.ra_supplied.lines.wl.amount"), 1000) || lookupPath(doc, "settings.ra_supplied.lines.wl.share") != nil {
		t.Errorf("the supplied amount: %v", got)
	}

	// A share out of its range: refused for that product alone.
	page = ip2dSave(t, s, nil, map[string]any{"setting:acquisition_expense_share": map[string]any{"term": "1.5", "spia": "0.9"}})
	refused, _ := page["refused"].([]any)
	if len(refused) != 1 || !strings.Contains(refused[0].(map[string]any)["text"].(string), "Acquisition expenses that count for term: 1.5 must be from 0 to 1") {
		t.Errorf("out of range: %v", refused)
	}
	doc = ip2dFile(t, dir)
	if lookupPath(doc, "settings.acquisition_expense_share.lines.term") != nil || !sameMemberValue(lookupPath(doc, "settings.acquisition_expense_share.lines.spia"), 0.9) {
		t.Errorf("the shares after a refusal: %v", lookupPath(doc, "settings.acquisition_expense_share"))
	}

	// Blanks: every key goes.
	ip2dSave(t, s, map[string]any{
		"setting:premium_experience":                          nil,
		"setting:coverage_units_discount":                     nil,
		"block:ifrs17.groups.no_significant_risk_margin":      nil,
		"block:ifrs17.treaties.coins_term_50.non_performance": nil,
		"setting:ra_coc_rate":                                 nil,
		"setting:ra_confidence_level":                         nil,
	}, map[string]any{
		"block:ifrs17.lines.*.in_scope":             map[string]any{"spia": nil},
		"block:ifrs17.lines.*.coverage_units":       map[string]any{"wl": nil},
		"block:ifrs17.lines.*.investment_component": map[string]any{"term_coins": nil},
		"block:ifrs17.lines.*.illiquidity_premium":  map[string]any{"wl": nil},
		"block:ifrs17.lines.*.finance_income":       map[string]any{"wl": nil},
		"block:ifrs17.lines.*.onerous_ra_load":      map[string]any{"term": nil},
		"setting:acquisition_expense_share":         map[string]any{"wl": nil, "spia": nil},
		"setting:ra_method":                         map[string]any{"wl": nil},
		"setting:ra_supplied":                       map[string]any{"wl": nil},
		"setting:ra_mortality_shock":                map[string]any{"ifrs_co": nil},
		"setting:ra_lapse_up_shock":                 map[string]any{"ifrs_co": nil},
	})
	doc = ip2dFile(t, dir)
	settings, _ := doc["settings"].(map[string]any)
	for _, k := range []string{"premium_experience", "coverage_units_discount", "ra_coc_rate", "ra_confidence_level", "acquisition_expense_share", "ra_method", "ra_supplied", "ra_mortality_shock", "ra_lapse_up_shock"} {
		if v, ok := settings[k]; ok {
			t.Errorf("blank, settings.%s: %v", k, v)
		}
	}
	for _, path := range []string{"ifrs17.lines.spia.in_scope", "ifrs17.lines.wl.coverage_units", "ifrs17.lines.wl.finance_income", "ifrs17.lines.term.onerous_ra_load", "ifrs17.groups.no_significant_risk_margin", "ifrs17.treaties.coins_term_50.non_performance"} {
		if v := lookupPath(doc, path); v != nil {
			t.Errorf("blank, %s: %v", path, v)
		}
	}
}

// IP2d §2.2, §3.2, §4: the quiet lines. Products sharing a cohort and
// choosing differently for finance income save, and the line beneath the
// table says whose choice the cohort keeps; an entity with no shock and a
// product on a method that reads them is said in the page's note, gone
// once a shock is given; no current curve, the Scenarios and rates note.
func TestIFRS17InputsQuietLines(t *testing.T) {
	s, dir := ifrs17Server(t, nil)
	page := ip2dSave(t, s, nil, map[string]any{
		"block:ifrs17.blocks":                 map[string]any{"general": "whole_block"},
		"block:ifrs17.lines.*.finance_income": map[string]any{"wl": "oci"},
	})
	if foot, _ := valuationRowOf(page, "block:ifrs17.lines.*.finance_income")["foot"].(string); foot != "term and wl share a cohort, which keeps term's choice: Profit or loss." {
		t.Errorf("the shared cohort's line: %q", foot)
	}
	sectionNote := func(page map[string]any, id string) string {
		for _, sec := range page["sections"].([]any) {
			if sm := sec.(map[string]any); sm["id"] == id {
				n, _ := sm["note"].(string)
				return n
			}
		}
		return ""
	}
	if n := sectionNote(page, "risk"); n != "ifrs_co's risk adjustment is 0 until a shock is given." {
		t.Errorf("Risk adjustment's note: %q", n)
	}
	page = ip2dSave(t, s, nil, map[string]any{"setting:ra_expense_shock": map[string]any{"ifrs_co": "0.1"}})
	if n := sectionNote(page, "risk"); n != "" {
		t.Errorf("a shock given, the note: %q", n)
	}
	if n := sectionNote(page, "scenarios"); n != "" {
		t.Errorf("a curve given, the note: %q", n)
	}
	// The correlations file: the entity's own, refused when it cannot be
	// found, said beneath its row when the close cannot read it.
	csv := filepath.Join(dir, "corr.csv")
	os.WriteFile(csv, []byte(",mortality_up,longevity,lapse_up,lapse_down,expense_up\nmortality_up,1,0,0,0,0\nlongevity,0,1,0,0,0\nlapse_up,0,0,1,0,0\nlapse_down,0,0,0,1,0\nexpense_up,0,0,0,0,1\n"), 0o644)
	page = ip2dSave(t, s, nil, map[string]any{"setting:ra_correlation": map[string]any{"ifrs_co": csv}})
	if got := lookupPath(ip2dFile(t, dir), "settings.ra_correlation.entities.ifrs_co"); got != "../corr.csv" {
		t.Errorf("the correlations file: %v", got)
	}
	if r := valuationRowOf(page, "setting:ra_correlation"); r["value_name"] != "corr.csv" || r["note"] != nil {
		t.Errorf("the correlations row: %v / %v", r["value_name"], r["note"])
	}
	page = ip2dSave(t, s, nil, map[string]any{"setting:ra_correlation": map[string]any{"ifrs_co": filepath.Join(dir, "gone.csv")}})
	if refused, _ := page["refused"].([]any); len(refused) != 1 || refused[0].(map[string]any)["file"] != true {
		t.Errorf("a file not found: %v", refused)
	}
	// No curve: nothing is measured.
	raw, _ := os.ReadFile(filepath.Join(dir, "valuations", "ifrs17.yaml"))
	os.WriteFile(filepath.Join(dir, "valuations", "ifrs17.yaml"), []byte(strings.Replace(string(raw), "  current_curve: ifrs_rf\n", "", 1)), 0o644)
	if n := sectionNote(ifrs17Page(t, s), "scenarios"); n != textIFRS17NoCurve {
		t.Errorf("no curve, the note: %q", n)
	}
}

// IP2d §4, §6: the current discount curve and the stochastic scenarios
// round trip, page to file to page, and New close… carries the curve's
// table forward. With no curve named, a table saved from the curve row
// is the close's curve current_discount (the page's own name) in the
// close's curves file, the setting naming it; a scenario file is the
// close's ifrs17_stochastic set; blank, the set goes. A new close reads
// the curve carried from the close before.
func TestIFRS17CurveAndScenariosRoundTrip(t *testing.T) {
	s, dir := ifrs17Server(t, func(dir string) {
		file := filepath.Join(dir, "valuations", "ifrs17.yaml")
		replaceInFile(t, file, "settings:\n  current_curve: ifrs_rf\n", "")
		for _, d := range []string{"2026-04-30", "2026-07-31", "2026-10-31"} {
			replaceInFile(t, file, "  "+d+": {market: ../market/"+d+".yaml}\n", "")
		}
	})
	load := func() reporting.Setup {
		t.Helper()
		setup, err := reporting.LoadSetup(filepath.Join(dir, "valuations", "ifrs17.yaml"), "ifrs17")
		if err != nil {
			t.Fatal(err)
		}
		return setup
	}
	curve := filepath.Join(dir, "current.csv")
	writeCurve(t, curve, "1y,0.03", "5y,0.035", "10y,0.04")
	page := ip2dSave(t, s, map[string]any{"setting:current_curve": curve}, nil)
	if r, _ := page["refused"].([]any); len(r) > 0 {
		t.Fatalf("refused: %v", r)
	}
	setup := load()
	if setup.Settings["ifrs17"]["current_curve"] != "current_discount" {
		t.Fatalf("the curve setting: %v", setup.Settings["ifrs17"])
	}
	market, _ := setup.Market("2026-01-31")
	snap, err := scenarios.LoadSnapshot(market)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := snap.Curve("current_discount"); err != nil || len(c.Tenors) != 3 || c.Values[2] != 0.04 {
		t.Fatalf("the close's curve: %+v %v", c, err)
	}
	if r := valuationRowOf(page, "setting:current_curve"); r["value"] != curve || r["value_name"] != "#current" ||
		r["small"] != "Spot rates · 3 tenors · each product's illiquidity premium is added to it (Liabilities)" {
		t.Fatalf("the curve row: %v", r)
	}

	// The stochastic scenarios: saved as the close's set, read back, blank.
	file := filepath.Join(dir, "..", "..", "interest_scenarios.yaml")
	page = ip2dSave(t, s, map[string]any{"close:scenario_file": file}, nil)
	snap, err = scenarios.LoadSnapshot(market)
	if err != nil {
		t.Fatal(err)
	}
	if set, ok := snap.ShockSet("ifrs17_stochastic"); !ok || filepath.Clean(set.File) != filepath.Clean(file) {
		t.Fatalf("the scenario set: %+v %v", set, ok)
	}
	if r := valuationRowOf(page, "close:scenario_file"); filepath.Clean(fmt.Sprint(r["value"])) != filepath.Clean(file) || r["value_name"] != "interest_scenarios.csv" {
		t.Fatalf("the scenario file row: %v", r)
	}
	if r := valuationRowOf(ifrs17Page(t, s), "close:scenario_file"); r["value_name"] != "interest_scenarios.csv" {
		t.Fatalf("the scenario file read again: %v", r)
	}
	page = ip2dSave(t, s, map[string]any{"close:scenario_file": nil}, nil)
	snap, _ = scenarios.LoadSnapshot(market)
	if _, ok := snap.ShockSet("ifrs17_stochastic"); ok {
		t.Fatal("blank, the close still names a scenario file")
	}
	if r := valuationRowOf(page, "close:scenario_file"); r["value"] != nil {
		t.Fatalf("blank, the row: %v", r)
	}

	// New close…: the next close reads the curve carried forward.
	reportingOK(t, s, "POST", "/api/valuation/close?name=ifrs17", map[string]any{"date": "2026-04-30"})
	page = ifrs17Page(t, s)
	r := valuationRowOf(page, "setting:current_curve")
	if r == nil || r["value_name"] != "#current" || !strings.Contains(fmt.Sprint(r["small"]), "carried from 2026-01-31") {
		t.Fatalf("the curve at the new close: %v", r)
	}
	next, from := load().Market("2026-04-30")
	snap, err = scenarios.LoadSnapshot(next)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := snap.Curve("current_discount"); err != nil || c.Values[2] != 0.04 || from != "2026-01-31" {
		t.Fatalf("the new close's curve: %+v %v (from %s)", c, err, from)
	}
}
