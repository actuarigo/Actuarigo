package runner

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func checkReportHeader(t *testing.T, h []string, preserved ...string) {
	t.Helper()
	seen := map[string]int{}
	for _, c := range h {
		seen[c]++
		if seen[c] == 2 {
			t.Errorf("report header contains duplicate %q", c)
		}
	}
	for _, c := range preserved {
		if seen[c] == 0 {
			t.Errorf("report header is missing %q", c)
		}
	}
}

func TestAuditRiderNameDuplicatesDetailColumn(t *testing.T) {
	for _, name := range []string{"ci", "rider", "residual", "certain"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "policy_cashflows.csv")
			r := projection.Result{Flows: projection.CashFlows{Riders: &projection.RiderFlows{
				ByRider: []projection.RiderColumns{{Name: name}, {Name: "control"}},
			}}}
			if err := writeCashFlows(path, r); err != nil {
				t.Fatal(err)
			}
			checkReportHeader(t, header(t, path), "ci_claims", "rider_premiums", "rider_claims",
				"residual_inforce_bom", "certain_inforce_bom", "control_premiums", "control_claims", "control_inforce_bom")
		})
	}
}

func TestRiderCollisionKeepsExistingFallbackName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy_cashflows.csv")
	r := projection.Result{Flows: projection.CashFlows{Riders: &projection.RiderFlows{
		ByRider: []projection.RiderColumns{{Name: "ci"}, {Name: "rider_ci"}},
	}}}
	if err := writeCashFlows(path, r); err != nil {
		t.Fatal(err)
	}
	h := header(t, path)
	checkReportHeader(t, h, "ci_claims", "rider_ci_claims", "rider_ci_claims__2", "ci_premiums")
	if slices.Index(h, "rider_ci_claims__2") > slices.Index(h, "rider_ci_claims") {
		t.Error("the ci rider's claim heading should change, not the rider_ci rider's")
	}
}

func TestAuditStrategyNameDuplicatesReportColumn(t *testing.T) {
	t.Run("line aggregate", func(t *testing.T) {
		o := &outCtx{res: projection.RunResult{Groups: map[string]*projection.Aggregate{
			projection.TotalGroup: {AV: &projection.AVAggregate{}, Bonus: &projection.BonusFlows{}, FIA: &projection.FIAAggregate{
				Strategies: map[string]*projection.FIAStrategyTotals{"premiums": {}, "control": {}, "bonus": {}},
			}},
		}}}
		var buf bytes.Buffer
		if err := writeAggregateCashFlows(&buf, o, projection.Settings{}); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "aggregate_cashflows.csv")
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		checkStrategyHeader(t, header(t, path))
	})
	t.Run("policy detail", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy_cashflows.csv")
		r := projection.Result{Flows: projection.CashFlows{Product: projection.ProductIUL, Bonus: &projection.BonusFlows{}, FIA: &projection.FIAFlows{
			Strategies: []projection.FIAStrategyFlows{{Name: "premiums"}, {Name: "control"}, {Name: "bonus"}},
		}}}
		if err := writeCashFlows(path, r); err != nil {
			t.Fatal(err)
		}
		checkStrategyHeader(t, header(t, path))
	})
}

// Check that the standard heading stays on the standard column, whether
// that column precedes or follows the strategy in the report.
func checkStrategyHeader(t *testing.T, h []string) {
	t.Helper()
	checkReportHeader(t, h, "av_premiums", "strategy_av_premiums", "av_control", "index_credit_premiums", "option_budget_premiums",
		"av_bonus", "strategy_av_bonus", "index_credit_bonus")
	if slices.Index(h, "av_premiums") > slices.Index(h, "strategy_av_premiums") {
		t.Error("the strategy balance should be renamed, not account value premiums")
	}
	if slices.Index(h, "av_bonus") < slices.Index(h, "strategy_av_bonus") {
		t.Error("the strategy balance should be renamed, not the account value bonus")
	}
}
