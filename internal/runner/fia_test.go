package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// writeFIAProjection writes a projection YAML with the two FIA test lines
// (single premium and flexible premium), and the reserve basis given for
// both ("" for none).
func writeFIAProjection(t *testing.T, reserves string) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	line := func(name, inforce, basis string) string {
		s := "  - name: " + name + "\n    product: fia\n    inforce: " + filepath.Join(td, inforce) +
			"\n    inforce_layout: " + filepath.Join(td, "inforce/actuarigo_fia.yaml") + "\n    assumptions: " + filepath.Join(td, basis) + "\n"
		if reserves != "" {
			s += "    reserves: " + reserves + "\n"
		}
		return s
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n" +
		line("fia", "modelpoints_fia.csv", "liability_assumptions_fia.yaml") + line("fia_flex", "modelpoints_fia_flex.csv", "fia_flex.yaml")
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func colOf(t *testing.T, head []string, name string) int {
	t.Helper()
	i := slices.Index(head, name)
	if i < 0 {
		t.Fatalf("no column %s in %v", name, head)
	}
	return i
}

func fnum(t *testing.T, s string) float64 {
	t.Helper()
	x, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// The FIA lines (cells of 1, 3, 7 and 9 strategies) run end to end with
// account value reserves and statements, and write their columns after
// every other: the strategy totals add up to the account value.
func TestRunFIALines(t *testing.T) {
	dir := t.TempDir()
	res := filepath.Join(dir, "av.yaml")
	os.WriteFile(res, []byte("method: account_value\n"), 0o644)
	out := filepath.Join(dir, "out")
	o := Options{Projection: writeFIAProjection(t, res), Nonforfeiture: "none", Financials: "../../testdata/financials.yaml", Out: out,
		Detail: "NINE_M65,FLEX_BONUS_M50", PolicySummary: true}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	agg := readCSV(t, filepath.Join(out, "fia", "aggregate_cashflows.csv"))
	head := agg[0]
	strategies := []string{"FIXED", "FIXED_MKT", "NDX_CAP", "NDX_PAR_2Y", "SP500_AVG", "SP500_CAP", "SP500_PAR", "SP500_PAR_SPREAD", "SP500_SPREAD", "SP500_SUM", "SP500_TRIGGER", "SPEC_3Y", "STATIC_CAP"}
	if colOf(t, head, "index_credits") != len(head)-2-3*len(strategies) {
		t.Fatalf("FIA columns should follow every other: %v", head)
	}
	for _, row := range agg[1:] {
		sum := 0.0
		for _, s := range strategies {
			sum += fnum(t, row[colOf(t, head, "av_"+s)])
		}
		if av := fnum(t, row[colOf(t, head, "account_value_eom")]); abs(sum-av) > 1e-4*max(1, av) {
			t.Fatalf("%s month %s: strategies sum to %v, account value %v", row[0], row[1], sum, av)
		}
	}
	sum := readCSV(t, filepath.Join(out, "fia", "aggregate_summary.csv"))
	if pv := fnum(t, sum[1][colOf(t, sum[0], "pv_option_budget")]); pv <= 0 {
		t.Fatalf("PV option budget %v", pv)
	}
	ps := readCSV(t, filepath.Join(out, "fia", "policy_summary.csv"))
	for _, r := range ps[1:] {
		if r[0] == "NINE_M65" && (strings.Count(r[colOf(t, ps[0], "strategies")], "|") != 8 || r[colOf(t, ps[0], "strategy_shares")] == "") {
			t.Fatalf("policy summary %v", r)
		}
	}
	detail := readCSV(t, filepath.Join(out, "fia", "NINE_M65_cashflows.csv"))
	for _, c := range []string{"term_return_NDX_PAR_2Y", "credited_rate_FIXED", "option_budget_SPEC_3Y", "index_credit_SP500_TRIGGER", "av_STATIC_CAP"} {
		colOf(t, detail[0], c)
	}
	// The company file has the FIA columns too.
	company := readCSV(t, filepath.Join(out, "aggregate_cashflows.csv"))
	colOf(t, company[0], "av_SP500_CAP")
	if _, err := os.Stat(filepath.Join(out, "fia_flex", "FLEX_BONUS_M50_cashflows.csv")); err != nil {
		t.Fatal(err)
	}
}

// Both scenario files have three scenarios: -scenarios all runs them, and
// the FIA lines read them.
func TestRunFIAScenarios(t *testing.T) {
	out := t.TempDir()
	o := Options{Projection: writeFIAProjection(t, ""), Reserves: "none", Nonforfeiture: "none", Financials: "none", Out: out, Scenarios: "all"}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, filepath.Join(out, "scenario_summary.csv"))
	n := 0
	for _, r := range rows[1:] {
		if r[1] == "fia" {
			n++
			if r[2] != "Y" {
				t.Fatalf("line fia should read the scenarios: %v", r)
			}
		}
	}
	if n != 3 {
		t.Fatalf("%d scenario rows for fia, want 3", n)
	}
	o.Scenarios = "4"
	if err := Check(o); err == nil || !strings.Contains(err.Error(), "scenario 4 is not in") {
		t.Fatalf("scenario 4: %v", err)
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// A sensitivity re-projects the FIA line on its override (lower caps):
// less is credited, so less is paid on surrender, and the option budget
// falls with the specified strategy's.
func TestRunFIASensitivity(t *testing.T) {
	out := t.TempDir()
	o := Options{Projection: writeFIAProjection(t, ""), Reserves: "none", Nonforfeiture: "none", Financials: "../../testdata/financials.yaml",
		Out: out, Sensitivities: "../../testdata/sensitivities_fia.yaml"}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, filepath.Join(out, "sensitivity_summary.csv"))
	head := rows[0]
	if colOf(t, head, "pv_option_budget") != colOf(t, head, "pv_commissions")+1 {
		t.Fatalf("pv_option_budget should follow pv_commissions: %v", head)
	}
	var base, sens []string
	for _, r := range rows[1:] {
		if r[2] == "fia" && r[0] == "base" {
			base = r
		}
		if r[2] == "fia" && r[0] == "fia_cap_down_1pct" {
			sens = r
		}
	}
	if base == nil || sens == nil {
		t.Fatalf("rows %v", rows)
	}
	for _, c := range []string{"pv_surrenders", "pv_option_budget"} {
		if b, s := fnum(t, base[colOf(t, head, c)]), fnum(t, sens[colOf(t, head, c)]); !(s < b) {
			t.Errorf("%s: %v in the sensitivity, %v in the base", c, s, b)
		}
	}
}

// With reject_rows, a record naming a strategy the basis does not have, or
// holding no fixed strategy under dynamic lapse, is rejected as it is read
// and the rest of the line runs; without it, the run stops at that row. (A
// record issued on the valuation date with its strategy values loaded is
// in force since SPEC_42, no longer rejected.)
func TestFIARejectRows(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	for _, c := range []struct{ inforce, basis, row, want string }{
		{"modelpoints_fia.csv", "liability_assumptions_fia.yaml",
			"GOLD_M60,FIA7,M,60,2024-03-15,10,single,1,1000,,,GOLD,1000,,,test,\n", "strategy GOLD is not in the basis' fixed_indexed_annuity.strategies"},
		{"modelpoints_fia_flex.csv", "fia_flex.yaml",
			"NOFIX_M60,FIA7F,M,60,2024-03-15,10,annual,10,1000,,,SP500_CAP,1000,,,test,\n", "holds no fixed strategy: add one"},
	} {
		raw, err := os.ReadFile(filepath.Join(td, c.inforce))
		if err != nil {
			t.Fatal(err)
		}
		inforce := filepath.Join(dir, c.inforce)
		os.WriteFile(inforce, append(raw, c.row...), 0o644)
		proj := filepath.Join(dir, "projection.yaml")
		os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"+
			"  - {name: fia, product: fia, inforce: "+inforce+", inforce_layout: "+filepath.Join(td, "inforce/actuarigo_fia.yaml")+
			", assumptions: "+filepath.Join(td, c.basis)+"}\n"), 0o644)
		out := filepath.Join(dir, "out_"+c.inforce)
		o := Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Out: out, PolicySummary: true}
		if err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s without reject_rows: %v", c.inforce, err)
		}
		o.RejectRows = true
		if err := Run(context.Background(), o); err != nil {
			t.Fatalf("%s with reject_rows: %v", c.inforce, err)
		}
		rej := readCSV(t, filepath.Join(out, "fia", "rejected_records.csv"))
		if len(rej) != 2 || !strings.Contains(strings.Join(rej[1], ","), c.want) {
			t.Fatalf("%s: rejected %v", c.inforce, rej)
		}
		ps := readCSV(t, filepath.Join(out, "fia", "policy_summary.csv"))
		if want := strings.Count(string(raw), "\n") - 1; len(ps)-1 != want {
			t.Fatalf("%s: %d policies projected, want %d", c.inforce, len(ps)-1, want)
		}
	}
}

// An FIA line anchors its pv_cash_flows reserves to its ledger like any
// other line: the group's opening reserve becomes the ledger's, and its
// aggregate summary has the anchor's columns, then the FIA columns last.
func TestFIAAnchoredToLedger(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	ledger := filepath.Join(dir, "ledger.csv")
	os.WriteFile(ledger, []byte("group,reserve\nFIA7,30000000\n"), 0o644)
	res := filepath.Join(dir, "pv_anchored.yaml")
	os.WriteFile(res, []byte("method: pv_cash_flows\nanchor: ledger\n"), 0o644)
	proj := filepath.Join(dir, "projection.yaml")
	os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: fia, product: fia, inforce: "+filepath.Join(td, "modelpoints_fia.csv")+", inforce_layout: "+filepath.Join(td, "inforce/actuarigo_fia.yaml")+
		", assumptions: "+filepath.Join(td, "liability_assumptions_fia.yaml")+", ledger: "+ledger+", reserves: "+res+"}\n"), 0o644)
	out := filepath.Join(dir, "out")
	o := Options{Projection: proj, Nonforfeiture: "none", Financials: "../../testdata/financials.yaml", Out: out}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	sum := readCSV(t, filepath.Join(out, "fia", "aggregate_summary.csv"))
	head := sum[0]
	if head[len(head)-4] != "pv_option_budget" || head[len(head)-3] != "scenario_interest_file" || head[len(head)-2] != "scenario_index_file" || head[len(head)-1] != "basis_format_version" {
		t.Fatalf("the FIA column should be last but for the scenario files' and the format version: %v", head)
	}
	anchorCol := slices.Index(head, "reserve_anchor")
	if anchorCol < 0 || anchorCol > colOf(t, head, "pv_option_budget") {
		t.Fatalf("anchor columns should come before the FIA columns: %v", head)
	}
	for _, r := range sum[1:] {
		if r[0] == "FIA7" {
			if got := fnum(t, r[colOf(t, head, "opening_reserve")]); abs(got-30000000) > 1e-3 {
				t.Fatalf("anchored opening reserve %v, want the ledger's 30,000,000", got)
			}
			if fnum(t, r[colOf(t, head, "pv_option_budget")]) <= 0 {
				t.Fatal("the option budget is not anchored away")
			}
		}
	}
}

// An FIA line can be coinsured and modco'd (not YRT: its death benefit is
// its account value): the treaties cede their shares of its surrenders and
// reserves, and the FIA columns still come last. (Its records are single
// premium contracts in force at the valuation date: no premium is
// projected, so the share of premiums ceded is not tested here.)
func TestFIAReinsured(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	treaties := filepath.Join(dir, "treaties.yaml")
	os.WriteFile(treaties, []byte(`treaties:
  - {name: coins_50, form: coinsurance, quota_share: 0.50, allowance_pct_of_premium_by_policy_year: [0.03]}
  - {name: modco_30, form: modco, quota_share: 0.30, allowance_pct_of_premium_by_policy_year: [0.02], modco_rate: {tenor: 10y, scalar: 1.0, spread: -0.005}}
`), 0o644)
	res := filepath.Join(dir, "av.yaml")
	os.WriteFile(res, []byte("method: account_value\n"), 0o644)
	proj := filepath.Join(dir, "projection.yaml")
	os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: fia, product: fia, inforce: "+filepath.Join(td, "modelpoints_fia.csv")+", inforce_layout: "+filepath.Join(td, "inforce/actuarigo_fia.yaml")+
		", assumptions: "+filepath.Join(td, "liability_assumptions_fia.yaml")+", reserves: "+res+", reinsurance: "+treaties+"}\n"), 0o644)
	out := filepath.Join(dir, "out")
	o := Options{Projection: proj, Nonforfeiture: "none", Financials: "../../testdata/financials.yaml", Out: out}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	agg := readCSV(t, filepath.Join(out, "fia", "aggregate_cashflows.csv"))
	head := agg[0]
	if head[len(head)-1] != "option_budget_STATIC_CAP" {
		t.Fatalf("FIA columns should be last: %v", head)
	}
	surr, cededSurr, reserve, cededRes := 0.0, 0.0, 0.0, 0.0
	for _, r := range agg[1:] {
		if r[0] != "ALL" {
			continue
		}
		surr += fnum(t, r[colOf(t, head, "surrenders")])
		cededSurr += fnum(t, r[colOf(t, head, "ceded_surrenders")])
		reserve += fnum(t, r[colOf(t, head, "reserve_eom")])
		cededRes += fnum(t, r[colOf(t, head, "ceded_reserves")])
	}
	for _, c := range []struct {
		name         string
		ceded, gross float64
	}{{"surrenders", cededSurr, surr}, {"reserves", cededRes, reserve}} {
		if c.gross <= 0 || abs(c.ceded/c.gross-0.80) > 1e-9 {
			t.Errorf("ceded %s %v of %v, want 80%%", c.name, c.ceded, c.gross)
		}
	}
	// YRT is refused for an FIA.
	os.WriteFile(treaties, []byte("treaties:\n  - {name: yrt, form: yrt, rates: {table: "+filepath.Join(td, "yrt_rates_made_up.csv")+", scalar: 1.0}, excess_of_retention: 0, nar_basis: death_benefit_less_cash_value, per_policy_annual: 0}\n"), 0o644)
	if err := Check(o); err == nil || !strings.Contains(err.Error(), "does not take yrt") {
		t.Fatalf("yrt on an FIA: %v", err)
	}
}
