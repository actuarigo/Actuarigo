package runner

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var assetFiles = []string{"asset_cashflows.csv", "asset_trades.csv", "asset_holdings_eoy.csv", "alm_metrics.csv"}

// TestRunAssetTrading runs both strategies on a whole life and an FDA line
// in three scenarios: each scenario's folder has the asset files, its
// portfolio is projected on that scenario's curve, and scenario 1 is the
// single run on the asset file's own scenario (1).
func TestRunAssetTrading(t *testing.T) {
	proj := writeScenarioProjection(t, "fda_trading_scenarios.yaml")
	for _, kind := range []string{"trading", "mix"} {
		base := Options{Projection: proj, Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none",
			Financials: "../../testdata/financials_assets_" + kind + ".yaml"}
		single := base
		single.Out = t.TempDir()
		if err := Run(context.Background(), single); err != nil {
			t.Fatal(err)
		}
		multi := base
		multi.Out, multi.Scenarios = t.TempDir(), "1-3"
		if err := Run(context.Background(), multi); err != nil {
			t.Fatal(err)
		}
		for _, f := range assetFiles {
			for _, dir := range []string{single.Out, filepath.Join(multi.Out, "scenario_1"), filepath.Join(multi.Out, "scenario_3")} {
				if rows := readCSV(t, filepath.Join(dir, f)); len(rows) < 2 {
					t.Fatalf("%s: %s has %d rows", kind, filepath.Join(dir, f), len(rows))
				}
			}
			x, _ := os.ReadFile(filepath.Join(single.Out, f))
			y, _ := os.ReadFile(filepath.Join(multi.Out, "scenario_1", f))
			if !bytes.Equal(x, y) {
				t.Errorf("%s: %s differs between the single run and scenario 1", kind, f)
			}
		}
		one, _ := os.ReadFile(filepath.Join(multi.Out, "scenario_1", "asset_cashflows.csv"))
		two, _ := os.ReadFile(filepath.Join(multi.Out, "scenario_2", "asset_cashflows.csv"))
		if bytes.Equal(one, two) {
			t.Errorf("%s: scenario 2's portfolio is scenario 1's", kind)
		}
		trades := readCSV(t, filepath.Join(single.Out, "asset_trades.csv"))
		reasons := map[string]bool{}
		for _, r := range trades[1:] {
			reasons[r[len(r)-1]] = true
		}
		if !reasons["reinvest"] || (kind == "mix" && !reasons["rebalance"]) {
			t.Errorf("%s: trade reasons %v", kind, reasons)
		}

		rows := readCSV(t, filepath.Join(multi.Out, "scenario_summary.csv"))
		head := rows[0]
		if strings.Join(head[len(head)-4:], ",") != "end_market_value,end_cash,realised_gains_total,duration_gap_t0" {
			t.Fatalf("%s: summary header %v", kind, head)
		}
		for _, r := range rows[1:] {
			blank := r[len(r)-1] == "" && r[len(r)-4] == ""
			if (r[1] == "ALL") == blank {
				t.Errorf("%s: summary row %v", kind, r)
			}
		}
	}
}

// TestStrategyNoneForms: strategy: {kind: none} is the old strategy: none.
func TestStrategyNoneForms(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	body, err := os.ReadFile(filepath.Join(td, "assets/assets.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// This projection's liabilities are below the bonds: opening cash is
	// negative, so it must cost something (a borrowing rate).
	old := strings.Replace(string(body), "inforce: asset_inforce.csv", "inforce: "+filepath.Join(td, "assets/asset_inforce.csv"), 1)
	old = strings.Replace(old, "interest_scenarios: interest_scenarios.yaml", "interest_scenarios: "+filepath.Join(td, "assets/interest_scenarios.yaml"), 1)
	old = strings.Replace(old, "opening_assets: {scale_to: liabilities_plus_surplus}", "", 1)
	old += "cash: {borrowing_rate: 0.06}\n"
	s := strings.Replace(old, "strategy: none", "strategy: {kind: none}", 1)
	// The same file name in its own folder: the name of the portfolio it holds.
	os.Mkdir(filepath.Join(dir, "old"), 0o755)
	os.WriteFile(filepath.Join(dir, "old", "assets.yaml"), []byte(old), 0o644)
	os.WriteFile(filepath.Join(dir, "assets.yaml"), []byte(s), 0o644)
	os.WriteFile(filepath.Join(dir, "financials_old.yaml"), []byte("investment_income: asset_portfolio\nassets: old/assets.yaml\ninitial_surplus: 100000\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "financials.yaml"), []byte("investment_income: asset_portfolio\nassets: assets.yaml\ninitial_surplus: 100000\n"), 0o644)
	proj := writeScenarioProjection(t)
	var outs []string
	for _, fin := range []string{filepath.Join(dir, "financials_old.yaml"), filepath.Join(dir, "financials.yaml")} {
		o := Options{Projection: proj, Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none", Financials: fin, Out: t.TempDir()}
		if err := Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		outs = append(outs, o.Out)
	}
	for _, f := range append([]string{"income_statement_monthly.csv", "balance_sheet_monthly.csv"}, assetFiles...) {
		x, _ := os.ReadFile(filepath.Join(outs[0], f))
		y, _ := os.ReadFile(filepath.Join(outs[1], f))
		if len(x) == 0 || !bytes.Equal(x, y) {
			t.Errorf("%s differs", f)
		}
	}
}

// TestAssetScenariosMustMatchTheLines: a multi-scenario run whose asset
// portfolio reads a different scenario file from a line's is an error, as
// scenario n would be a different rate path on each side.
func TestAssetScenariosMustMatchTheLines(t *testing.T) {
	o := Options{Projection: writeScenarioProjection(t, "fda_three_scenarios.yaml"), Reserves: "../../testdata/reserves/reserves.yaml",
		Nonforfeiture: "none", Financials: "../../testdata/financials_assets_trading.yaml", Scenarios: "1-3", Out: t.TempDir()}
	err := Run(context.Background(), o)
	if err == nil || !strings.Contains(err.Error(), "line fda1 reads the interest rate scenarios") || !strings.Contains(err.Error(), "same scenario file") {
		t.Fatalf("got %v", err)
	}
}

// TestRunExternalAssets runs the trading portfolio with two external assets
// (RMBS1 with a path per scenario, PP1 with one) in three scenarios: the log
// says PP1's path is used in every scenario, the holdings and ALM files
// carry the external columns, RMBS1 follows each scenario's path, and no
// external asset is traded. With require_scenario_cashflows the run stops.
func TestRunExternalAssets(t *testing.T) {
	proj := writeScenarioProjection(t, "fda_trading_scenarios.yaml")
	var log bytes.Buffer
	o := Options{Projection: proj, Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none",
		Financials: "../../testdata/financials_assets_external.yaml", Scenarios: "1-3", Out: t.TempDir(), Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"assets      external cash flows ", "(2 assets, sha256 ", "assets      external cash flows: one path used for 3 scenarios (PP1)"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, log.String())
		}
	}
	trading := t.TempDir()
	if err := Run(context.Background(), Options{Projection: proj, Reserves: o.Reserves, Nonforfeiture: "none",
		Financials: "../../testdata/financials_assets_trading.yaml", Out: trading}); err != nil {
		t.Fatal(err)
	}
	par := map[int]map[string]string{}
	for sc := 1; sc <= 3; sc++ {
		dir := filepath.Join(o.Out, fmt.Sprintf("scenario_%d", sc))
		cf := readCSV(t, filepath.Join(dir, "asset_cashflows.csv"))
		if want := readCSV(t, filepath.Join(trading, "asset_cashflows.csv"))[0]; strings.Join(cf[0], ",") != strings.Join(want, ",") {
			t.Fatalf("asset_cashflows.csv header %v", cf[0])
		}
		for _, r := range readCSV(t, filepath.Join(dir, "asset_trades.csv"))[1:] {
			if r[3] == "RMBS1" || r[3] == "PP1" {
				t.Fatalf("scenario %d traded %v", sc, r)
			}
		}
		hold := readCSV(t, filepath.Join(dir, "asset_holdings_eoy.csv"))
		if h := hold[0]; h[len(h)-2] != "source" || h[len(h)-1] != "portfolio" {
			t.Fatalf("holdings header %v", h)
		}
		par[sc] = map[string]string{}
		for _, r := range hold[1:] {
			if (r[2] == "RMBS1" || r[2] == "PP1") != (r[len(r)-2] == "external") {
				t.Fatalf("holding row %v", r)
			}
			if r[0] == "11" {
				par[sc][r[2]] = r[5]
			}
		}
		alm := readCSV(t, filepath.Join(dir, "alm_metrics.csv"))
		h := alm[0]
		if strings.Join(h[len(h)-3:], ",") != "external_pv,external_duration,external_vendor_duration" {
			t.Fatalf("alm header %v", h)
		}
		if v := alm[1][len(h)-1]; alm[1][0] != "0" || v == "" || alm[2][len(h)-1] != "" || alm[2][len(h)-2] == "" {
			t.Fatalf("alm rows %v / %v", alm[1][len(h)-3:], alm[2][len(h)-3:])
		}
	}
	if par[1]["RMBS1"] == par[2]["RMBS1"] || par[2]["RMBS1"] == par[3]["RMBS1"] || par[1]["PP1"] != par[3]["PP1"] || par[1]["PP1"] == "" {
		t.Fatalf("year-end par by scenario %v", par)
	}

	// require_scenario_cashflows: true stops a multi-scenario run; a single
	// run is fine.
	td, _ := filepath.Abs("../../testdata/assets")
	dir := t.TempDir()
	body, _ := os.ReadFile(filepath.Join(td, "assets_external.yaml"))
	s := strings.Replace(string(body), "{file: external_cashflows.csv}", "{file: external_cashflows.csv, require_scenario_cashflows: true}", 1)
	for _, f := range []string{"asset_inforce_external.csv", "external_cashflows.csv", "interest_scenarios_trading.yaml", "spreads_by_rating_term.csv"} {
		s = strings.Replace(s, " "+f, " "+filepath.Join(td, f), 1)
	}
	os.WriteFile(filepath.Join(dir, "assets.yaml"), []byte(s), 0o644)
	os.WriteFile(filepath.Join(dir, "financials.yaml"), []byte("investment_income: asset_portfolio\nassets: assets.yaml\ninitial_surplus: 500000\n"), 0o644)
	req := o
	req.Financials, req.Out, req.Log = filepath.Join(dir, "financials.yaml"), t.TempDir(), nil
	if err := Run(context.Background(), req); err == nil || !strings.Contains(err.Error(), "require_scenario_cashflows is true, but external assets PP1 have one path") {
		t.Fatalf("require_scenario_cashflows: %v", err)
	}
	req.Scenarios = ""
	if err := Run(context.Background(), req); err != nil {
		t.Fatalf("a single run with require_scenario_cashflows: %v", err)
	}
}
