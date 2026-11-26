package runner

import (
	"slices"
	"testing"
)

// TestSummaryFilesShareMeasures checks that the summary files name a
// measure the same way and carry every measure of the table: the
// sensitivity and scenario summaries every one (the chargebacks' with
// chargebacks), aggregate_summary.csv every one but those its features'
// columns add.
func TestSummaryFilesShareMeasures(t *testing.T) {
	byFeature := map[string]string{ // aggregate_summary.csv's, added by the feature's columns
		"pv_option_budget":               "fia_output.go",
		"pv_guarantee_cost":              "ulsg_output.go",
		"end_guaranteed_zero_av_inforce": "ulsg_output.go",
		"pv_commission_chargebacks":      "chargeback_output.go",
		"pv_commissions_net":             "chargeback_output.go",
	}
	files := map[string][]string{
		"aggregate_summary.csv":   aggregateSummaryCols,
		"scenario_summary.csv":    append(slices.Clone(scenarioSummaryCols), measureNames(chargebackMeasures)...),
		"sensitivity_summary.csv": append(slices.Clone(sensitivityCols), measureNames(chargebackMeasures)...),
	}
	for name, cols := range files {
		for _, m := range summaryMeasures {
			if name == "aggregate_summary.csv" && byFeature[m.name] != "" {
				continue
			}
			if !slices.Contains(cols, m.name) {
				t.Errorf("%s has no %s", name, m.name)
			}
		}
		for _, old := range []string{"pv_net", "end_surplus"} {
			if slices.Contains(cols, old) {
				t.Errorf("%s still names %s", name, old)
			}
		}
	}
	// The company's end capital and surplus has one name in the files that
	// have it.
	for _, cols := range [][]string{scenarioSummaryCols, sensitivityCols} {
		if !slices.Contains(cols, "end_capital_and_surplus") {
			t.Errorf("no end_capital_and_surplus in %v", cols)
		}
	}
}
