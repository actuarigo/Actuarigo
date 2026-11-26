package gui

import (
	"testing"

	"github.com/actuarigo/actuarigo/reporting/plan"
)

// The reporting pages show the engine's sentences with the plans' labels
// in place of setting, step, regime and node ids (UI02).
func TestReportingWordsPlain(t *testing.T) {
	w := newReportingWords([]*plan.Plan{{Regime: "ebs", Label: "EBS",
		Settings: []plan.SettingDecl{{Name: "bel_method", Label: "BEL method", Per: "block"}, {Name: "coc_rate", Label: "Cost of capital rate"}, {Name: "lapse_sigma"}},
		Steps:    []plan.Step{{ID: "bel", Label: "Best estimate liability"}, {ID: "rm", Label: "Risk margin"}}}})
	for in, want := range map[string]string{
		"setting bel_method of ebs is not set: bel for block=deal_7 not computed":      "the BEL method setting of EBS is not set: bel for block deal_7 not computed",
		"cost_of_capital: coc_rate is not set: risk margin not computed":               "Cost of capital rate is blank, so the risk margin is not calculated",
		"Not applicable: when setting.bel_method == \"sba\" is false for block=deal_7": "Not needed for block deal_7 with its current settings.",
		"ebs/rm/entity=company reads ebs/bel/block=deal_7":                             "Risk margin for entity company reads Best estimate liability for block deal_7",
		"lapse_sigma is not set for block deal_7":                                      "lapse sigma is not set for block deal_7",
		"reads data/deal_7.csv": "reads deal_7.csv", // the file's name; its path on hover (EM_1)
		// The valuation's own rules file is never named (D14, VP2c QA 1).
		"deal_7 · SBA asset rules: the solves used the segment's own default costs: the SBA asset rules file ebs_sba_asset_rules.yaml leaves them blank": "Assets and Reinvestment: the solves used each portfolio's own default costs, as left blank",
	} {
		if got := w.plain(in); got != want {
			t.Errorf("plain(%q)\n got %q\nwant %q", in, got, want)
		}
	}
	var nilWords *reportingWords
	if got := nilWords.plain("a run is in progress"); got != "a run is in progress" {
		t.Errorf("nil words changed a message: %q", got)
	}
	got, err := w.response(map[string]any{"id": "ebs/bel/block=deal_7", "notes": []string{"ebs/bel/block=deal_7 waits"}, "history": []any{map[string]any{"reason": "coc_rate"}}})
	if err != nil {
		t.Fatal(err)
	}
	m := got.(map[string]any)
	if m["id"] != "ebs/bel/block=deal_7" || m["notes"].([]any)[0] != "Best estimate liability for block deal_7 waits" || m["history"].([]any)[0].(map[string]any)["reason"] != "coc_rate" {
		t.Errorf("response: %v", m)
	}
}

// A line projection on a named scenario set (PF1c: one a passed exclusion
// test leaves not needed) is said by the set's label on the valuation's
// page, never the set's name in the market file.
func TestReportingWordsScenarioSet(t *testing.T) {
	w := newReportingWords(nil)
	in := "lcf/a_ulsg/scenario=1/set=market.vm20_stochastic/unit=a_ulsg/ulsg"
	if got, want := w.node(in), "Liability projection for scenario 1, stochastic scenarios, block a_ulsg, ulsg"; got != want {
		t.Errorf("node(%q)\n got %q\nwant %q", in, got, want)
	}
	if got, want := w.node("lcf/a/scenario=2/set=market.shocks"), "Liability projection for scenario 2, set market.shocks"; got != want {
		t.Errorf("a set no valuation row places: %q, want %q", got, want)
	}
}
