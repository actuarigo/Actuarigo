package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// poolModel writes a model over the upgrade fixtures' shared inputs
// (testdata/upgrade_assets/shared): the FDA line, two portfolios on the
// rated bonds split in two, an incomplete third, and two strategies. It
// returns the folder.
func poolModel(t *testing.T) string {
	t.Helper()
	shared, _ := filepath.Abs("../../testdata/upgrade_assets/shared")
	dir := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rated, err := os.ReadFile(filepath.Join(shared, "asset_inforce_rated.csv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(rated)), "\n")
	write("a.csv", strings.Join(lines[:5], "\n")+"\n")
	write("b.csv", lines[0]+"\n"+strings.Join(lines[5:], "\n")+"\n")
	write("assumptions.yaml", "ratings: {scheme: letters}\ndefaults:\n  method: par_decrement\n")
	write("bonds_class.yaml", "investment_expense: 0.0010\n"+
		"defaults:\n  rate: [{rating: [AAA], value: 0.0001}, {rating: AA, value: 0.0002}, {rating: A, value: 0.0005}, {rating: BBB, value: 0.0015}, {rating: BB, value: 0.0060}, {value: 0.0020}]\n")
	strategy := "kind: invest_new_money\nweights: {corp_a_10y: 0.5, corp_bbb_5y: 0.4, cash: 0.1}\nshortfall: sell_pro_rata\nmin_trade: 1000\n" +
		"templates:\n  - {name: corp_a_10y, term_years: 10, frequency: 2, rating: A}\n  - {name: corp_bbb_5y, term_years: 5, frequency: 2, rating: BBB}\n" +
		"spreads: {table: " + filepath.Join(shared, "spreads_by_rating_term.csv") + "}\ncash: {rate: {tenor: 3m, spread: -0.0025}, minimum: 50000}\n" +
		"transaction_costs_bps: 10\nbought_assets: {investment_expense: 0.001, defaults: {rate: 0.002}}\n"
	write("core.yaml", strategy)
	write("short.yaml", "extends: core.yaml\nweights: {corp_a_10y: 0, corp_bbb_5y: 0.9}\n") // maps merge key by key
	write("projection.yaml", `valuation_date: 2026-01-31
horizon_years: 5
time_step: monthly
scenarios: {interest: `+filepath.Join(shared, "interest_scenarios_trading.yaml")+`, run: 1}
lines_of_business:
  - name: fda
    product: fda
    tags: [treaty_a]
    inforce: `+filepath.Join(shared, "modelpoints_fda.csv")+`
    inforce_layout: `+filepath.Join(shared, "inforce/actuarigo_fda.yaml")+`
    assumptions: `+filepath.Join(shared, "liability_assumptions_fda.yaml")+`
asset_portfolios:
  - name: treaty_a_fw
    tags: [treaty_a, reinsurer_a]
    classes: [{name: a, file: a.csv, layout: builtin:legacy_holdings, assumptions: bonds_class.yaml}]
    assumptions: assumptions.yaml
  - name: treaty_b_fw
    classes: [{name: b, file: b.csv, layout: builtin:legacy_holdings, assumptions: bonds_class.yaml}]
    assumptions: assumptions.yaml
  - name: treaty_c_fw
    classes: [{name: missing, file: missing.csv, layout: builtin:legacy_holdings, assumptions: bonds_class.yaml}]
    assumptions: assumptions.yaml
asset_strategies:
  - {name: core, file: core.yaml}
  - {name: short, file: short.yaml}
`)
	write("financials.yaml", "format_version: 3\ninvestment_income: asset_portfolio\ninitial_surplus: 500000\nopening_assets: {scale_to: liabilities}\n")
	return dir
}

func poolOptions(dir string) Options {
	return Options{Projection: filepath.Join(dir, "projection.yaml"), Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none",
		Financials: filepath.Join(dir, "financials.yaml"), Strategy: "core", Workers: 1}
}

// A projection pools every complete portfolio (the incomplete one left
// out, with a log line), runs its strategy, and writes the portfolio
// columns and the asset load report; the log names each portfolio with its
// tags and files, the strategy and the pooled count.
func TestPoolRun(t *testing.T) {
	dir := poolModel(t)
	o := poolOptions(dir)
	o.Out = t.TempDir()
	var log bytes.Buffer
	o.Log = &log
	if err := Run(context.Background(), o); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	for _, want := range []string{"portfolio   portfolio treaty_c_fw is left out: its file", "portfolio   treaty_a_fw  [treaty_a, reinsurer_a]: 4 bonds, 0 external",
		"strategy    core: ", "assets      pooled holdings: 8 bonds, 0 external (2 portfolios)", "tags        treaty_a"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, log.String())
		}
	}
	cf := readCSV(t, filepath.Join(o.Out, "asset_cashflows.csv"))
	head := strings.Join(cf[0], ",")
	if !strings.HasSuffix(head, "book_value_treaty_a_fw,market_value_treaty_a_fw,book_value_treaty_b_fw,market_value_treaty_b_fw,book_value_reinvestment,market_value_reinvestment") {
		t.Errorf("asset_cashflows.csv header %s", head)
	}
	hold := readCSV(t, filepath.Join(o.Out, "asset_holdings_eoy.csv"))
	seen := map[string]bool{}
	for _, r := range hold[1:] {
		seen[r[len(r)-1]] = true
	}
	if !seen["treaty_a_fw"] || !seen["treaty_b_fw"] || !seen["reinvestment"] || hold[0][len(hold[0])-1] != "portfolio" {
		t.Errorf("holdings portfolios %v", seen)
	}
	report := readCSV(t, filepath.Join(o.Out, "asset_load_report.csv"))
	if len(report) != 3 || report[1][0] != "treaty_a_fw" || report[1][6] != "4" || report[2][7] != "4" {
		t.Errorf("asset_load_report.csv %v", report)
	}

	// Named: in model order whatever the order given; one portfolio has
	// no portfolio columns.
	one := poolOptions(dir)
	one.Portfolios, one.Out = "treaty_b_fw", t.TempDir()
	if err := Run(context.Background(), one); err != nil {
		t.Fatal(err)
	}
	if h := readCSV(t, filepath.Join(one.Out, "asset_cashflows.csv"))[0]; strings.Contains(strings.Join(h, ","), "treaty_b_fw") {
		t.Errorf("one portfolio's header %v", h)
	}
}

// With sale_priority the asset load report gains a row per portfolio
// summarising its tiers (AM0c).
func TestPoolLoadReportSaleTiers(t *testing.T) {
	dir := poolModel(t)
	edit := func(name, old, new string) {
		p := filepath.Join(dir, name)
		body, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(strings.Replace(string(body), old, new, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	edit("assumptions.yaml", "defaults:", "sale_priority: [{rating: [BB, B], value: never}, {rating: BBB, value: 2}, {value: 1}]\ndefaults:")
	edit("core.yaml", "bought_assets: {", "bought_assets: {sale_priority: 1, ")
	o := poolOptions(dir)
	o.Out = t.TempDir()
	var log bytes.Buffer
	o.Log = &log
	if err := Run(context.Background(), o); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	var rows []string
	for _, r := range readCSV(t, filepath.Join(o.Out, "asset_load_report.csv"))[1:] {
		if r[1] == "sale_priority" {
			rows = append(rows, r[0]+": "+r[9])
		}
	}
	if want := []string{"treaty_a_fw: tiers 1, 2; never 0", "treaty_b_fw: tier 1; never 1"}; !slices.Equal(rows, want) {
		t.Errorf("sale_priority rows %q", rows)
	}
}

// The selection's errors: an incomplete portfolio named, a portfolio or
// strategy the model lacks, a portfolio named after an asset class, and
// statements on a pool with no portfolio selected.
func TestPoolSelectionErrors(t *testing.T) {
	dir := poolModel(t)
	cases := map[string]struct {
		edit func(o *Options)
		want string
	}{
		"incomplete": {func(o *Options) { o.Portfolios = "treaty_a_fw,treaty_c_fw" }, "portfolio treaty_c_fw is incomplete: its file"},
		"unknown":    {func(o *Options) { o.Portfolios = "nope" }, `no asset portfolio "nope" in the model`},
		"strategy":   {func(o *Options) { o.Strategy = "barbell" }, `no asset strategy "barbell" in the model`},
		"class": {func(o *Options) {
			raw, _ := os.ReadFile(o.Projection)
			p := filepath.Join(filepath.Dir(o.Projection), "class.yaml")
			os.WriteFile(p, bytes.Replace(raw, []byte("name: treaty_b_fw"), []byte("name: corporate"), 1), 0o644)
			o.Projection = p
		}, `asset portfolio name "corporate" is an asset class`},
		"none selected": {func(o *Options) {
			raw, _ := os.ReadFile(o.Projection)
			p := filepath.Join(filepath.Dir(o.Projection), "none.yaml")
			os.WriteFile(p, raw[:bytes.Index(raw, []byte("asset_portfolios:"))], 0o644)
			o.Projection, o.Strategy = p, ""
		}, "investment income is asset_portfolio but this projection selects no portfolios"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			o := poolOptions(dir)
			c.edit(&o)
			if err := Check(o); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

// Asset sensitivities: a portfolio override scaling its default rates
// ({times}), an all-portfolios file, and a strategy swap, each reprojecting
// the pool; the summary keeps its shape.
func TestAssetSensitivities(t *testing.T) {
	dir := poolModel(t)
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a_defaults_up.yaml", "extends: assumptions.yaml\ndefaults: {rate: {times: 1.5}}\n")
	write("all_expense_up.yaml", "investment_expense: {times: 2}\n")
	write("sens.yaml", `sensitivities:
  - name: defaults_up
    portfolios:
      treaty_a_fw: a_defaults_up.yaml
  - name: expense_up
    all_portfolios: all_expense_up.yaml
  - name: short
    strategy: short
  - name: none
    strategy: none
`)
	o := poolOptions(dir)
	o.Sensitivities, o.Out = filepath.Join(dir, "sens.yaml"), t.TempDir()
	var log bytes.Buffer
	o.Log = &log
	if err := Run(context.Background(), o); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	for _, want := range []string{"note        portfolio treaty_a_fw on " + filepath.Join(dir, "a_defaults_up.yaml"), "operators   treaty_a_fw  defaults.rate",
		"note        portfolio treaty_b_fw on " + filepath.Join(dir, "all_expense_up.yaml") + " over", "note        strategy short (", "note        strategy none"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, log.String())
		}
	}
	rows := readCSV(t, filepath.Join(o.Out, "sensitivity_summary.csv"))
	surplus := map[string]string{}
	for _, r := range rows[1:] {
		if r[2] == "ALL" {
			surplus[r[0]] = r[18]
		}
	}
	for _, s := range []string{"defaults_up", "expense_up", "short", "none"} {
		if surplus[s] == "" || surplus[s] == surplus["base"] {
			t.Errorf("sensitivity %s: end surplus %q, base %q", s, surplus[s], surplus["base"])
		}
	}
	// A sensitivity on a portfolio the pool lacks, or a file that does not
	// extend the portfolio's assumptions: errors before anything runs.
	write("bad.yaml", "sensitivities:\n  - name: x\n    portfolios: {treaty_c_fw: a_defaults_up.yaml}\n")
	o.Sensitivities = filepath.Join(dir, "bad.yaml")
	if err := Check(o); err == nil || !strings.Contains(err.Error(), "portfolio treaty_c_fw is not in this projection's pool") {
		t.Errorf("got %v", err)
	}
	write("plain.yaml", "ratings: {scheme: letters}\ninvestment_expense: 0.002\ndefaults: {method: par_decrement, rate: 0.002}\n")
	write("bad2.yaml", "sensitivities:\n  - name: x\n    portfolios: {treaty_a_fw: plain.yaml}\n")
	o.Sensitivities = filepath.Join(dir, "bad2.yaml")
	if err := Check(o); err == nil || !strings.Contains(err.Error(), "does not extend the portfolio's assumptions") {
		t.Errorf("got %v", err)
	}
}
