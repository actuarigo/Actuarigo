package gui

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// rulesDoc is a rules file decoded.
func rulesDoc(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yamlx.Decode(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// baseOverlay is the built-in basis's own rules (sba.base.yaml) as the
// valuation reads them.
func baseOverlay(t *testing.T, setupFile, model string) (*assets.Overlay, string) {
	t.Helper()
	setup, err := reporting.LoadSetup(setupFile, "")
	if err != nil {
		t.Fatal(err)
	}
	ps, err := compile.LoadPlans(setup, compile.StoreBuiltins(setup.StoreFolder(model)))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(ps[0].Dir, "overlays", "sba.base.yaml")
	o, err := assets.LoadOverlay(path)
	if err != nil {
		t.Fatal(err)
	}
	return o, path
}

// A save of each input on Assets and Reinvestment lands where P2 says:
// the asset rules in the valuation's rules file, the phase-in in its own
// file, by block; the rules still load; each input sent again unchanged
// writes nothing (both files byte-identical).
func TestValuationAssetsEachInputSaved(t *testing.T) {
	s, dir := valuationServer(t, false)
	rulesPath := filepath.Join(dir, "reporting", "sba_asset_rules.yaml")
	setupPath := filepath.Join(dir, "reporting", "setup.yaml")
	page := reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{
		"values": map[string]any{
			"rules:replace.transaction_costs_bps": 5, "rules:replace.investment_expense": "0.0015",
			"rules:cash.rate": 0.03, "rules:cash.minimum_pct": 0.02, "rules:cash.maximum_pct": 0.5, "rules:cash.minimum": 10,
			"rules:replace.spreads.grade_months": 36, "rules:replace.defaults.by_rating": map[string]any{"AA": "0.0004", "A": 0.001},
		},
		"members": map[string]any{"setting:dd_downgrade_share": map[string]any{"deal_7": 0.6}},
	})
	doc := rulesDoc(t, rulesPath)
	for k, want := range map[string]any{"replace.transaction_costs_bps": 5.0, "replace.investment_expense": 0.0015, "cash.rate": 0.03, "cash.minimum_pct": 0.02,
		"cash.maximum_pct": 0.5, "cash.minimum": 10.0, "replace.spreads.grade_months": 36.0, "replace.defaults.by_rating.AA": 0.0004,
		"replace.spreads.table": "../assets/spreads.csv", "replace.defaults.method": methodRatings, "replace.defaults.rate": 0.001} {
		if got := lookupPath(doc, k); !sameRule(got, want) {
			t.Errorf("%s saved as %v, want %v", k, got, want)
		}
	}
	if _, err := assets.LoadOverlay(rulesPath); err != nil {
		t.Fatalf("the saved rules do not load: %v", err)
	}
	setup, err := reporting.LoadSetup(setupPath, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	share, _ := setup.Settings[setup.Regime]["dd_downgrade_share"].(map[string]any)
	if blocks, _ := share["blocks"].(map[string]any); !sameRule(blocks["deal_7"], 0.6) {
		t.Fatalf("the phase-in saved as %#v", setup.Settings[setup.Regime]["dd_downgrade_share"])
	}
	// The phase-in lists the scenario-based blocks only.
	row := valuationRowOf(page, "setting:dd_downgrade_share")
	if ms := row["members"].([]any); len(ms) != 1 || ms[0].(map[string]any)["name"] != "deal_7" {
		t.Fatalf("the phase-in's blocks: %v", ms)
	}
	// Every input sent again as it stands: nothing written.
	before := reportingFiles(t, dir)
	values := map[string]any{}
	for _, sec := range page["sections"].([]any) {
		for _, g := range sec.(map[string]any)["groups"].([]any) {
			for _, r := range g.(map[string]any)["rows"].([]any) {
				row := r.(map[string]any)
				in, _ := row["input"].(string)
				if strings.HasPrefix(in, "rules:") && row["read_only"] != true {
					values[in] = row["value"]
				}
			}
		}
	}
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": values, "members": map[string]any{"setting:dd_downgrade_share": map[string]any{"deal_7": 0.6}}})
	if after := reportingFiles(t, dir); !reflect.DeepEqual(before, after) {
		for p := range after {
			if !bytes.Equal(before[p], after[p]) {
				t.Errorf("an unchanged save rewrote %s:\n%s", filepath.Base(p), after[p])
			}
		}
	}
}

// The spreads are saved as one block (VP1's open defect 1): a grade-in
// period alone, with no current spread table, writes nothing (each
// portfolio's own spreads stay); a long-term table without a grade-in
// period reads it as 1 month; blanking the current table blanks the whole
// block, and the row's blank still reads each portfolio's own.
func TestValuationSpreadsSavedTogether(t *testing.T) {
	s, dir := valuationServer(t, true)
	before := reportingFiles(t, dir)
	page := reportingOK(t, s, "POST", "/api/valuation?name=life", map[string]any{"values": map[string]any{"rules:replace.spreads.grade_months": 36}})
	if after := reportingFiles(t, dir); !reflect.DeepEqual(before, after) {
		t.Fatal("a grade-in period with no current spread table was written")
	}
	if b := valuationRowOf(page, "rules:replace.spreads.table")["blank"]; b != textPortfolioOwn {
		t.Fatalf("the current spreads' blank: %v", b)
	}
	spreads := filepath.Join(dir, "assets", "spreads.csv")
	reportingOK(t, s, "POST", "/api/valuation?name=life", map[string]any{"values": map[string]any{"rules:replace.spreads.table": spreads, "rules:replace.spreads.long_term_table": spreads}})
	rulesPath := filepath.Join(dir, "reporting", "life_sba_asset_rules.yaml")
	doc := rulesDoc(t, rulesPath)
	if g := lookupPath(doc, "replace.spreads.grade_months"); !sameRule(g, 1) || lookupPath(doc, "replace.spreads.table") != "../assets/spreads.csv" {
		t.Fatalf("the spreads saved as %v", lookupPath(doc, "replace.spreads"))
	}
	if _, err := assets.LoadOverlay(rulesPath); err != nil {
		t.Fatal(err)
	}
	reportingOK(t, s, "POST", "/api/valuation?name=life", map[string]any{"values": map[string]any{"rules:replace.spreads.long_term_table": nil}})
	doc = rulesDoc(t, rulesPath)
	if sp, _ := lookupPath(doc, "replace.spreads").(map[string]any); len(sp) != 1 {
		t.Fatalf("no long-term table: the spreads read %v", sp)
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=life", map[string]any{"values": map[string]any{"rules:replace.spreads.table": nil}})
	o, err := assets.LoadOverlay(rulesPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(o.BlankText(), "reinvestment spreads") {
		t.Fatalf("blank spreads are not left to each portfolio: %q", o.BlankText())
	}
	if v := valuationRowOf(page, "rules:replace.spreads.table")["value"]; v != nil {
		t.Fatalf("the current spreads read %v", v)
	}
}

// The default and downgrade costs (P7; VP1's open defects 2 and 3): a
// user's expected loss table beside the shipped cost of downgrade table
// names a copy of the shipped one beside the rules file, never the
// program's own folder, and the row still reads Default; Default again
// leaves the rules giving no default costs, so the basis's shipped tables
// apply and the close still says so; one rate for each rating with the
// rate blank saves 0 and loads; a blank method is the tables.
func TestValuationCostTablesDefault(t *testing.T) {
	s, dir := valuationServer(t, true)
	rulesPath := filepath.Join(dir, "reporting", "life_sba_asset_rules.yaml")
	base, basePath := baseOverlay(t, filepath.Join(dir, "reporting", "life.yaml"), filepath.Join(dir, "projection.yaml"))
	shippedEL := filepath.Join(filepath.Dir(basePath), "..", "tables", "dd_sr_unsecured_expected_loss.csv")
	raw, err := os.ReadFile(shippedEL)
	if err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(dir, "reporting", "my_expected_loss.csv")
	if err := os.WriteFile(mine, bytes.Replace(raw, []byte("rating,projection_year,rate"), []byte("rating,projection_year,rate"), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, append(raw, []byte("ZZ,1,0.5\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	page := reportingOK(t, s, "POST", "/api/valuation?name=life", map[string]any{"values": map[string]any{"rules:replace.defaults.expected_loss_table": mine}})
	text, _ := os.ReadFile(rulesPath)
	if strings.Contains(string(text), "builtin") || strings.Contains(string(text), "store") {
		t.Fatalf("the rules name the program's folder:\n%s", text)
	}
	d, _ := lookupPath(rulesDoc(t, rulesPath), ruleDefaults).(map[string]any)
	if d["method"] != methodTables || d["expected_loss_table"] != "my_expected_loss.csv" || d["replaces_holding_rates"] != true {
		t.Fatalf("the default costs saved as %v", d)
	}
	for _, k := range []string{"downgrade_table", "rating_columns"} {
		p := rulesPathOf(filepath.Dir(rulesPath), d[k])
		if !strings.Contains(p, "life_sba_asset_rules_tables") || !s.sameFile(p, shippedTable(s.baseRules(mustCtx(t, s, "life")), k)) {
			t.Errorf("%s names %s, not a copy of the shipped table beside the rules", k, d[k])
		}
	}
	if v := valuationRowOf(page, "rules:replace.defaults.downgrade_table")["value"]; v != nil {
		t.Fatalf("the shipped cost of downgrade table reads %v, not Default", v)
	}
	if w := valuationRowOf(page, "sub:costs")["value"]; w != "Your own expected loss table, method 1.B" {
		t.Fatalf("the row says %v", w)
	}
	own, err := assets.LoadOverlay(rulesPath)
	if err != nil {
		t.Fatal(err)
	}
	if !assets.MergeOverlays(base, own).DefaultCostTables() {
		t.Fatal("the merged rules do not read cost tables")
	}
	// Default again: no default costs in the rules; the basis's apply.
	page = reportingOK(t, s, "POST", "/api/valuation?name=life", map[string]any{"values": map[string]any{"rules:replace.defaults.expected_loss_table": nil}})
	if d := lookupPath(rulesDoc(t, rulesPath), ruleDefaults); !ruleBlank(d) {
		t.Fatalf("Default left the default costs %v", d)
	}
	if rules := rulesDoc(t, rulesPath); hasKey(rules, ruleDefaults) {
		t.Fatalf("Default left a blank default costs key: %v", rules)
	}
	own, _ = assets.LoadOverlay(rulesPath)
	if m := assets.MergeOverlays(base, own); m.DefaultsFrom != basePath || !m.DefaultCostTables() {
		t.Fatalf("the shipped tables no longer apply from the basis's own rules (from %s)", m.DefaultsFrom)
	}
	if w := valuationRowOf(page, "sub:costs")["value"]; w != "BMA Sr. Unsecured Bonds, method 1.B" {
		t.Fatalf("the row says %v", w)
	}
	// One rate for each rating, the rate for any other rating blank.
	reportingOK(t, s, "POST", "/api/valuation?name=life", map[string]any{"values": map[string]any{"rules:replace.defaults.method": methodRatings, "rules:replace.defaults.by_rating": map[string]any{"A": "0.002"}}})
	d, _ = lookupPath(rulesDoc(t, rulesPath), ruleDefaults).(map[string]any)
	if d["method"] != methodRatings || !sameRule(d["rate"], 0) || !sameRule(lookupPath(d, "by_rating.A"), 0.002) {
		t.Fatalf("one rate for each rating saved as %v", d)
	}
	if _, err := assets.LoadOverlay(rulesPath); err != nil {
		t.Fatal(err)
	}
	// The method blank again: the tables, so no default costs.
	reportingOK(t, s, "POST", "/api/valuation?name=life", map[string]any{"values": map[string]any{"rules:replace.defaults.method": nil}})
	if d := lookupPath(rulesDoc(t, rulesPath), ruleDefaults); !ruleBlank(d) {
		t.Fatalf("a blank method left %v", d)
	}
}

// A first asset rule saved writes the basis's blank rules with it, so the
// close still says which rules the solves keep each portfolio's own for
// (VP1's open defect 4).
func TestValuationNewRulesKeepTheBlanks(t *testing.T) {
	s, dir := valuationServer(t, true)
	reportingOK(t, s, "POST", "/api/valuation?name=life", map[string]any{"values": map[string]any{"rules:replace.investment_expense": 0.001}})
	o, err := assets.LoadOverlay(filepath.Join(dir, "reporting", "life_sba_asset_rules.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"default costs", "reinvestment strategy", "reinvestment spreads", "transaction costs", "borrowing limit"} {
		if !strings.Contains(o.BlankText(), w) {
			t.Errorf("the new rules no longer leave %s blank: %q", w, o.BlankText())
		}
	}
}

// The reinvestment strategy (P8): each block's own, or one of the model's
// strategies copied in; the rules' own strategy matching none is kept.
func TestValuationStrategyChoice(t *testing.T) {
	s, dir := valuationServer(t, false)
	rulesPath := filepath.Join(dir, "reporting", "sba_asset_rules.yaml")
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if v := valuationRowOf(page, "rules:replace.strategy")["value"]; v != strategyKept {
		t.Fatalf("the fixture's strategy reads %v", v)
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"rules:replace.strategy": "synthetic_strategy"}})
	if v := valuationRowOf(page, "rules:replace.strategy")["value"]; v != "synthetic_strategy" {
		t.Fatalf("the strategy reads %v", v)
	}
	if ts, _ := lookupPath(rulesDoc(t, rulesPath), "replace.templates").([]any); len(ts) != 3 {
		t.Fatalf("the strategy's templates: %v", ts)
	}
	if _, err := assets.LoadOverlay(rulesPath); err != nil {
		t.Fatal(err)
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"rules:replace.strategy": ""}})
	if v := valuationRowOf(page, "rules:replace.strategy")["value"]; v != "" || valuationRowOf(page, "sub:strategy")["value"] != "Each block's own" {
		t.Fatalf("each block's own reads %v", v)
	}
}

// Copy from another valuation… (D23): this valuation's own rules file, a
// copy of the other's with its tables copied beside it, never a file
// another valuation names; afterwards the two are independent.
func TestValuationCopyFromAnother(t *testing.T) {
	s, dir := valuationServer(t, true)
	life := reportingOK(t, s, "GET", "/api/valuation?name=life", nil)
	if from, _ := life["copy_from"].([]any); len(from) != 1 || from[0].(map[string]any)["value"] != "re" || life["copy_note"] == "" {
		t.Fatalf("copy from: %v", life["copy_from"])
	}
	reRules := filepath.Join(dir, "reporting", "sba_asset_rules.yaml")
	page := reportingOK(t, s, "POST", "/api/valuation/copy?name=life", map[string]any{"from": "re"})
	lifeRules := filepath.Join(dir, "reporting", "life_sba_asset_rules.yaml")
	doc := rulesDoc(t, lifeRules)
	for _, k := range []string{"replace.spreads.table", "replace.spreads.long_term_table"} {
		p, _ := lookupPath(doc, k).(string)
		if !strings.HasPrefix(p, "life_sba_asset_rules_tables/") {
			t.Errorf("%s names %q, not a copy beside life's rules", k, p)
		}
	}
	if v := valuationRowOf(page, "rules:replace.transaction_costs_bps")["value"]; !sameRule(v, 1) {
		t.Fatalf("life's transaction costs after the copy: %v", v)
	}
	if _, err := assets.LoadOverlay(lifeRules); err != nil {
		t.Fatal(err)
	}
	before := reportingFiles(t, dir)
	beforeTables, _ := os.ReadFile(filepath.Join(dir, "assets", "spreads.csv"))
	reportingOK(t, s, "POST", "/api/valuation?name=life", map[string]any{"values": map[string]any{"rules:replace.transaction_costs_bps": 9}})
	after := reportingFiles(t, dir)
	if !bytes.Equal(before[reRules], after[reRules]) || !bytes.Equal(before[filepath.Join(dir, "reporting", "re.yaml")], after[filepath.Join(dir, "reporting", "re.yaml")]) {
		t.Fatal("changing life's copy changed re's files")
	}
	if now, _ := os.ReadFile(filepath.Join(dir, "assets", "spreads.csv")); !bytes.Equal(now, beforeTables) {
		t.Fatal("changing life's copy changed re's table")
	}
	// re's file is named by another valuation too (the fixture's both):
	// a copy into re writes a file of re's own.
	if r := s.call("POST", "/api/valuation/copy?name=re", map[string]any{"from": "nope"}); r.Code < 400 {
		t.Fatalf("a copy from no valuation: %d", r.Code)
	}
}

// The phase-in is copied for the blocks of the same name only.
func TestValuationCopiedShares(t *testing.T) {
	s, _ := valuationServer(t, false)
	vc := mustCtx(t, s, "ebs")
	other := *vc
	other.setup.Settings = map[string]map[string]any{vc.regime: {"dd_downgrade_share": map[string]any{"blocks": map[string]any{"deal_7": 0.5, "elsewhere": 0.2}}}}
	other.members.Blocks = []string{"deal_7", "elsewhere"}
	got, ok := s.copiedShares(vc, &other)
	w, _ := got.(wholeValue)
	blocks, _ := w.v.(map[string]any)["blocks"].(map[string]any)
	if !ok || len(blocks) != 1 || !sameRule(blocks["deal_7"], 0.5) {
		t.Fatalf("copied shares %#v", got)
	}
}

// A value the engine would refuse is refused at Save, as a close would
// apply the rules (over the basis's own, to the scenario-based block's
// starting assets), in plain words naming the row and what it needs;
// nothing is written (VP2c QA 1).
func TestValuationRulesRefusedAsACloseWould(t *testing.T) {
	s, dir := valuationServer(t, false)
	before := reportingFiles(t, dir)
	for _, c := range []struct {
		name   string
		values map[string]any
		want   string
	}{
		{"a percent by rating", map[string]any{"rules:replace.defaults.by_rating": map[string]any{"A": 5}}, "Annual default rate by rating A: 5 looks like a percent; enter 0.05"},
		{"a percent for the cash rate", map[string]any{"rules:cash.rate": 5}, "Rate cash earns: 5 looks like a percent; enter 0.05"},
		{"an unknown rating", map[string]any{"rules:replace.defaults.by_rating": map[string]any{"ZZZ": 0.001}}, "Annual default rate by rating: rating ZZZ is in neither"},
		{"a negative grade-in period", map[string]any{"rules:replace.spreads.grade_months": -3}, "Grade-in period: -3 must be at least 1"},
		{"a negative minimum cash share", map[string]any{"rules:cash.minimum_pct": -1}, "Minimum cash share: -1 is outside [0, 1]"},
		{"a spread table as the expected loss table", map[string]any{"rules:replace.defaults.method": "nominal_by_year", "rules:replace.defaults.expected_loss_table": filepath.Join(dir, "assets", "spreads.csv")},
			"Expected loss: spreads.csv is not a table of rates by rating and year"},
		{"a YAML file as the current spreads", map[string]any{"rules:replace.spreads.table": filepath.Join(dir, "reporting", "setup.yaml")},
			"Current spreads: setup.yaml is not a table of spreads by rating and years to maturity"},
		{"the read-only borrowing row", map[string]any{"rules:cash.borrowing_limit_pct": 0.5}, "Borrowing is not entered here"},
	} {
		r := s.call("POST", "/api/valuation?name=ebs", map[string]any{"values": c.values})
		body := r.Body.String()
		if r.Code < 400 || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s, want %q", c.name, r.Code, body, c.want)
		}
		for _, bad := range []string{"replace.", "cash.", "by_rating", "sba_asset_rules", "/tmp", "testdata"} {
			if strings.Contains(body, bad) {
				t.Errorf("%s: the refusal says %q: %s", c.name, bad, body)
			}
		}
	}
	if after := reportingFiles(t, dir); !reflect.DeepEqual(before, after) {
		t.Fatal("a refused save wrote files")
	}
}

// Each section's subtitle and each method's own line are the server's; the
// phase-in is read only, saying why, while the method reads no cost of
// downgrade table; a grade-in period of 1 month (a blank, written) reads
// blank (VP2c QA 1).
func TestValuationAssetsWords(t *testing.T) {
	s, _ := valuationServer(t, false)
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	subs := map[string]string{}
	for _, sec := range page["sections"].([]any) {
		m := sec.(map[string]any)
		subs[m["id"].(string)], _ = m["subtitle"].(string)
	}
	if !strings.HasPrefix(subs["assets"], "Rules for the assets a block holds") || !strings.HasPrefix(subs["reinvestment"], "What a scenario-based solve buys") {
		t.Fatalf("subtitles %v", subs)
	}
	notes, _ := valuationRowOf(page, "rules:replace.defaults.method")["notes"].(map[string]any)
	if !strings.Contains(notes[methodRatings].(string), "keeps it") || !strings.HasPrefix(notes[methodTables].(string), "Method 1.B") {
		t.Fatalf("the methods' lines %v", notes)
	}
	needs, _ := valuationRowOf(page, "setting:dd_downgrade_share")["needs"].([]any)
	if len(needs) != 1 || !strings.HasPrefix(needs[0].(map[string]any)["blank"].(string), "Not read") {
		t.Fatalf("the phase-in's needs %v", needs)
	}
	spreads := filepath.Join("..", "assets", "spreads.csv")
	page = reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"rules:replace.spreads.long_term_table": spreads, "rules:replace.spreads.grade_months": nil}})
	if g := valuationRowOf(page, "rules:replace.spreads.grade_months"); g["value"] != nil || !strings.HasPrefix(g["blank"].(string), "1 month") {
		t.Fatalf("the grade-in period: %v (%v)", g["value"], g["blank"])
	}
	if page["words"].(map[string]any)["copy_button"] != "Copy from another valuation…" {
		t.Fatalf("words %v", page["words"])
	}
}

// A valuation always saves (VP2c QA 2): a segment's holdings file that
// cannot be found is the close's to name, never a refusal of the rules.
func TestValuationRulesSaveWithMissingHoldings(t *testing.T) {
	s, dir := valuationServer(t, false)
	if err := os.Remove(filepath.Join(dir, "assets", "holdings.csv")); err != nil {
		t.Fatal(err)
	}
	r := s.call("POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"rules:replace.transaction_costs_bps": 2}})
	if r.Code != 200 {
		t.Fatalf("a save with the holdings file missing: %d %s", r.Code, r.Body)
	}
	if got := lookupPath(rulesDoc(t, filepath.Join(dir, "reporting", "sba_asset_rules.yaml")), "replace.transaction_costs_bps"); !sameRule(got, 2) {
		t.Fatalf("transaction costs saved as %v", got)
	}
}

// The downgrade cost phase-in is checked as a close puts it on the rules
// (WithDowngradeShare over the BMA tables): a share the engine refuses is
// refused in the row's words, nothing written; a share for a block not on
// the scenario-based approach is refused (VP2c QA 2).
func TestValuationPhaseInRefusedAsACloseWould(t *testing.T) {
	s, dir := valuationServer(t, false)
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"rules:replace.defaults.method": nil}})
	before := reportingFiles(t, dir)
	for _, c := range []struct {
		block string
		value any
		want  string
	}{
		{"deal_7", -0.5, "Downgrade cost phase-in for deal_7: -0.5 must be from 0 to 1"},
		{"deal_7", 50, "Downgrade cost phase-in for deal_7: 50 must be from 0 to 1"},
		{"deal_7", "2", "Downgrade cost phase-in for deal_7: 2 must be from 0 to 1"},
		{"general", 0.5, "Downgrade cost phase-in: general is not on the scenario-based approach"},
	} {
		r := s.call("POST", "/api/valuation?name=ebs", map[string]any{"members": map[string]any{"setting:dd_downgrade_share": map[string]any{c.block: c.value}}})
		if body := r.Body.String(); r.Code < 400 || !strings.Contains(body, c.want) || strings.Contains(body, "downgrade_share") {
			t.Errorf("%s = %v: %d %s, want %q", c.block, c.value, r.Code, body, c.want)
		}
	}
	if after := reportingFiles(t, dir); !reflect.DeepEqual(before, after) {
		t.Fatal("a refused phase-in wrote files")
	}
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"members": map[string]any{"setting:dd_downgrade_share": map[string]any{"deal_7": 0.5}}})
}

// The rest of the refusals in the rows' words (VP2c QA 2): a value out of
// its range with the engine's hint, a table that cannot be found by its
// row (not its group), a cost table typed in percents said so.
func TestValuationRefusalsInRowWords(t *testing.T) {
	s, dir := valuationServer(t, false)
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"rules:replace.defaults.method": nil}})
	raw, err := os.ReadFile(shippedTable(s.baseRules(mustCtx(t, s, "ebs")), "expected_loss_table"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(raw), "\n") {
		if c := strings.Split(line, ","); len(c) == 3 && !strings.HasPrefix(line, "#") && c[2] != "rate" {
			c[2] = "5"
			line = strings.Join(c, ",")
		}
		lines = append(lines, line)
	}
	pct := filepath.Join(dir, "reporting", "percents.csv")
	if err := os.WriteFile(pct, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		values map[string]any
		want   string
	}{
		{map[string]any{"rules:replace.transaction_costs_bps": -3}, "Transaction costs: -3 is not a value it takes (basis points on par traded, e.g. 10)"},
		{map[string]any{"rules:replace.transaction_costs_bps": 5000}, "Transaction costs: 5000 is not a value it takes"},
		{map[string]any{"rules:replace.spreads.long_term_table": filepath.Join(dir, "nope.csv")}, "Long-term spreads: the file nope.csv cannot be found"},
		{map[string]any{"rules:replace.defaults.expected_loss_table": filepath.Join(dir, "nope2.csv")}, "Expected loss: the file nope2.csv cannot be found"},
		{map[string]any{"rules:replace.defaults.expected_loss_table": pct}, "Expected loss: percents.csv holds 5, which looks like a percent; enter rates as decimals (5 is 0.05)"},
	} {
		r := s.call("POST", "/api/valuation?name=ebs", map[string]any{"values": c.values})
		if body := r.Body.String(); r.Code < 400 || !strings.Contains(body, c.want) || strings.Contains(body, " = ") {
			t.Errorf("%v: %d %s, want %q", c.values, r.Code, body, c.want)
		}
	}
}

// A cost table's rows are "Year", with D33's line under them; a shipped
// table is named in words, never by the program's file (VP2c QA 2).
func TestValuationCostTableWords(t *testing.T) {
	s, _ := valuationServer(t, false)
	el := shippedTable(s.baseRules(mustCtx(t, s, "ebs")), "expected_loss_table")
	g := reportingOK(t, s, "GET", "/api/table/grid?path="+url.QueryEscape(el)+"&key=replace.defaults.expected_loss_table", nil)
	if g["label"] != "BMA Sr. Unsecured Bonds, expected loss" || g["used_words"] != "Shipped with the program, read only" {
		t.Fatalf("the shipped table's name: %v / %v", g["label"], g["used_words"])
	}
	if sh, _ := g["shape"].(string); !strings.HasPrefix(sh, "Rows: year 1–") || strings.Contains(sh, "projection year") {
		t.Fatalf("the shape line: %q", sh)
	}
	in, _ := g["input"].(map[string]any)
	words, _ := in["index_words"].(map[string]any)
	if words["projection_year"] != "Year" || !strings.Contains(fmt.Sprint(in["rows_note"]), "year since its purchase") {
		t.Fatalf("the cost shape's words: %v / %v", words, in["rows_note"])
	}
}

func mustCtx(t *testing.T, s *Server, name string) *valuationCtx {
	t.Helper()
	vc, err := s.valuationContext(name)
	if err != nil {
		t.Fatal(err)
	}
	return vc
}

// Saving an unchanged blank can leave the period absent in the rules.
// Reopen the page and run the saved valuation through the close.
func TestValuationBlankGradeIn(t *testing.T) {
	s, dir := valuationServer(t, false)
	path := filepath.Join(dir, "reporting", "sba_asset_rules.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Replace(raw, []byte(", grade_months: 120"), nil, 1), 0o644); err != nil {
		t.Fatal(err)
	}
	ebsCloseMade(t, dir, "ebs")
	const key = "rules:replace.spreads.grade_months"
	const url = "/api/valuation?name=ebs"
	reportingOK(t, s, "POST", url, map[string]any{"values": map[string]any{key: nil}})
	page := reportingOK(t, s, "GET", url, nil)
	if row := valuationRowOf(page, key); row["value"] != nil || !strings.HasPrefix(row["blank"].(string), "1 month") {
		t.Fatalf("reopened grade-in: %v", row)
	}
	if end := runValuationOf(t, s, "ebs"); end.Error != "" || end.Stopped != "" || end.DoneNote != "" || end.Out == "" {
		t.Fatalf("blank grade-in: %+v", end)
	}
}
