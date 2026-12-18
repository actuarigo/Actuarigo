package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// threeScenarios is the earned rate fixture's interest scenarios with a
// falling scenario 2 and a rising scenario 3 added.
func threeScenarios(t *testing.T) string {
	return readFile(t, "../../testdata/earned_portfolio/assets/interest_scenarios.csv") +
		"2,0,0.0300,0.0320,0.0350,0.0380,0.0400\n2,60,0.0200,0.0220,0.0250,0.0280,0.0300\n" +
		"3,0,0.0450,0.0470,0.0500,0.0530,0.0550\n3,36,0.0650,0.0670,0.0700,0.0730,0.0750\n"
}

// A scenario still moving after the pass limit keeps its last pass's
// results and is flagged, and the run goes on: with the tolerance below
// any move, every scenario of a 3-scenario run is not_settled, the run
// completes and writes its results, and the run log, run_inputs.csv,
// earned_rate_solve.csv and the final warning all say so.
func TestEarnedNotSettled(t *testing.T) {
	defer func(tol float64) { earnedTolerance = tol }(earnedTolerance)
	earnedTolerance = -1
	dir := earnedModel(t, map[string]string{"assets/interest_scenarios.csv": threeScenarios(t)})
	o := earnedOptions(dir, t.TempDir())
	o.Scenarios = "1-3"
	log := runLogged(t, o)
	for _, sc := range []string{"1", "2", "3"} {
		want := "earned rate scenario " + sc + ": did not settle in 20 passes; largest move "
		if !strings.Contains(log, want) || !strings.Contains(log, "results are the last pass's") {
			t.Errorf("log has no %q:\n%s", want, log)
		}
		if _, err := os.Stat(filepath.Join(o.Out, "scenario_"+sc, "fia", "aggregate_cashflows.csv")); err != nil {
			t.Errorf("scenario %s's results are not written: %v", sc, err)
		}
		inputs := readFile(t, filepath.Join(o.Out, "run_inputs.csv"))
		if want := "\nearned_rate,\"scenario " + sc + ", did not settle in 20 passes; largest move "; !strings.Contains(inputs, want) {
			t.Errorf("run_inputs.csv has no %q:\n%s", want, inputs)
		}
	}
	if n := strings.Count(log, "earned rate scenario 1: pass "); n != 20 {
		t.Errorf("scenario 1: %d passes logged, want 20", n)
	}
	rows := readCSV(t, filepath.Join(o.Out, earnedSolveFile))
	if got := strings.Join(rows[0], ","); got != "sensitivity,scenario,passes,largest_move,month,status" {
		t.Errorf("earned_rate_solve.csv header %s", got)
	}
	if len(rows) != 4 {
		t.Fatalf("earned_rate_solve.csv has %d rows, want 3", len(rows)-1)
	}
	for i, r := range rows[1:] {
		if r[0] != "" || r[1] != []string{"1", "2", "3"}[i] || r[2] != "20" || r[3] == "" || r[4] == "" || r[5] != "not_settled" {
			t.Errorf("earned_rate_solve.csv row %v", r)
		}
	}
	if want := "warning     earned rate: 3 scenarios did not settle; see " + filepath.Join(o.Out, earnedSolveFile); !strings.Contains(log, want) {
		t.Errorf("log has no final warning %q:\n%s", want, log[max(0, len(log)-2000):])
	}
}

// A single-scenario run is kept and flagged the same way.
func TestEarnedNotSettledSingle(t *testing.T) {
	defer func(tol float64) { earnedTolerance = tol }(earnedTolerance)
	earnedTolerance = -1
	o := earnedOptions(earnedModel(t, nil), t.TempDir())
	var log bytes.Buffer
	o.Log = &log
	if err := Run(context.Background(), o); err != nil {
		t.Fatalf("the run stops: %v", err)
	}
	if !strings.Contains(log.String(), "earned rate did not settle in 20 passes; largest move ") {
		t.Errorf("no not-settled line:\n%s", log.String())
	}
	rows := readCSV(t, filepath.Join(o.Out, earnedSolveFile))
	if len(rows) != 2 || rows[1][1] != "" || rows[1][5] != "not_settled" {
		t.Errorf("earned_rate_solve.csv: %v", rows)
	}
	if !strings.Contains(log.String(), "warning     earned rate: 1 scenario did not settle; see ") {
		t.Errorf("no final warning")
	}
}

// A settled run writes its solve row too: passes, the largest move and
// its month, settled.
func TestEarnedSolveSettled(t *testing.T) {
	o := earnedOptions(earnedModel(t, nil), t.TempDir())
	log := runLogged(t, o)
	rows := readCSV(t, filepath.Join(o.Out, earnedSolveFile))
	if len(rows) != 2 || rows[1][5] != "settled" || rows[1][2] == "" || rows[1][4] == "" {
		t.Errorf("earned_rate_solve.csv: %v", rows)
	}
	if strings.Contains(log, "did not settle") {
		t.Errorf("a settled run warns:\n%s", log)
	}
}

// poolRunsOut is the audit's E4 set-up (no strategy, a 30-year horizon,
// cash earning nothing) with a borrowing rate, so the negative cash check
// passes, on a pool mostly of one floating rate note maturing in 2045: at
// a 1% rate (scenario 1) the pool runs out with the lines in force, at 15%
// and 10% (scenarios 2 and 3) its coupons hold enough cash to the horizon.
func poolRunsOut(t *testing.T) map[string]string {
	return map[string]string{
		"projection.yaml": fileText(t, "projection.yaml", "horizon_years: 10", "horizon_years: 30",
			"    file: strategies/starter_fixed.yaml\n", "    file: strategies/starter_fixed.yaml\n  - name: hold\n    file: strategies/hold.yaml\n"),
		"strategies/hold.yaml": "format_version: 3\nkind: none\ncash: {rate: 0, borrowing_rate: 0.04}\n",
		"assets/interest_scenarios.csv": "scenario,time,3m,1y,5y,10y,30y\n1,0,0.01,0.01,0.01,0.01,0.01\n" +
			"2,0,0.15,0.15,0.15,0.15,0.15\n3,0,0.10,0.10,0.10,0.10,0.10\n",
		"assets/holdings.csv": "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate\n" +
			"C1,fixed,1000000,1000000,1000000,0.0500,2,2031-08-31,,,A,\n" +
			"F1,float,4000000,4000000,4000000,0.0300,4,2045-04-30,3m,0.0050,A,\n",
	}
}

// A scenario whose pool runs out fails alone in a multi-scenario run: it
// is failed in earned_rate_solve.csv, with the line and month in the run
// log, and has no results; scenario_summary.csv and the totals by
// scenario leave it out, and the run log and run_inputs.csv count it. In
// a single-scenario run it stays a run error.
func TestEarnedScenarioFails(t *testing.T) {
	dir := earnedModel(t, poolRunsOut(t))
	o := earnedOptions(dir, t.TempDir())
	o.Strategy = "hold"
	o.Scenarios = "1-3"
	log := runLogged(t, o)
	if want := "earned rate scenario 1: failed in pass 1: line fia reads the asset pool's earned rate, and in scenario 1 the pool's base"; !strings.Contains(log, want) ||
		!strings.Contains(log, "at the start of projection month ") {
		t.Errorf("log has no %q:\n%s", want, log)
	}
	if _, err := os.Stat(filepath.Join(o.Out, "scenario_1")); !os.IsNotExist(err) {
		t.Errorf("the failed scenario has results: %v", err)
	}
	for _, sc := range []string{"2", "3"} {
		if _, err := os.Stat(filepath.Join(o.Out, "scenario_"+sc, "fia", "aggregate_cashflows.csv")); err != nil {
			t.Errorf("scenario %s has no results: %v", sc, err)
		}
	}
	rows := readCSV(t, filepath.Join(o.Out, earnedSolveFile))
	want := [][2]string{{"1", "failed"}, {"2", "settled"}, {"3", "settled"}}
	if len(rows) != 4 {
		t.Fatalf("earned_rate_solve.csv: %v", rows)
	}
	for i, r := range rows[1:] {
		if r[1] != want[i][0] || r[5] != want[i][1] {
			t.Errorf("earned_rate_solve.csv row %v, want scenario %s %s", r, want[i][0], want[i][1])
		}
	}
	summary := readCSV(t, filepath.Join(o.Out, "scenario_summary.csv"))
	c := column(t, summary, "scenario")
	var scs []string
	for _, r := range summary[1:] {
		if !slices.Contains(scs, r[c]) {
			scs = append(scs, r[c])
		}
	}
	if strings.Join(scs, ",") != "2,3" {
		t.Errorf("scenario_summary.csv has scenarios %v, want 2,3", scs)
	}
	const note = "1 of 3 scenarios failed (the asset pool's base ran out: scenarios 1) and are left out of the files across scenarios"
	if !strings.Contains(log, "warning     earned rate: "+note) || !strings.Contains(log, "(1 failed scenario left out)") {
		t.Errorf("log does not count the failed scenario:\n%s", log)
	}
	if inputs := readFile(t, filepath.Join(o.Out, "run_inputs.csv")); !strings.Contains(inputs, "\nearned_rate,"+note) {
		t.Errorf("run_inputs.csv does not count the failed scenario:\n%s", inputs)
	}
	if !strings.Contains(log, "warning     earned rate: 1 scenario failed (the asset pool ran out); see ") {
		t.Errorf("no final warning")
	}

	o1 := earnedOptions(dir, t.TempDir())
	o1.Strategy = "hold"
	o1.Log = &bytes.Buffer{}
	if err := Run(context.Background(), o1); err == nil || !strings.Contains(err.Error(), "line fia reads the asset pool's earned rate, and the pool's base") {
		t.Errorf("single run: want the run error, got %v", err)
	}
}

// beforeSPEC2 are the SHA-256 hashes of a reading line's outputs on the
// FDA earned fixture (fdaEarnedModel, fdaEarnedCrediting, ×1), recorded by
// a run at this branch's base (f696db1, on amd64), when every pass wrote
// the line's outputs, then re-recorded when main was merged in (main removed
// the rpu_* columns from aggregate_cashflows.csv and end_rpu_inforce from
// policy_summary.csv; every value in the columns both keep is unchanged), with the tables folder's absolute path (in the
// policy summaries' table columns) written TABLES and load_report.csv's
// about,inforce row (the in-force file's temporary path) left out. The two-scenario run is
// TestEarnedMethodEachScenario's. Re-recorded (SPEC_V15) when the
// fixture's stub became a declared rate (0.04; a stub no longer reads the
// earned rate): the FDA's first-period credits moved, and with them the
// pool's earned rate and the FIA's; load_report.csv is unchanged.
// Re-recorded (SPEC_G1) on go1.27.2 (go.mod's toolchain), amd64, with
// math.Exp's FMA path off (TestMain's withoutFMA), as on an amd64 CPU
// without FMA: the FDA's aggregate_cashflows.csv moved in its last digits.
// Re-recorded (USL02_1 Phase 2): the fixture's IUL line now takes its
// premium and deductions at the monthiversary, which moves its cash flows,
// the pool's earned rate and so the FDA's and FIA's credits;
// load_report.csv is unchanged.
var beforeSPEC2 = map[string]string{
	"fda/aggregate_cashflows.csv":            "10ab7103cc82c5cf98475ba7577e16688d2cb8bdfd189ecf5b4f58b1774c43b3",
	"fda/policy_summary.csv":                 "8c9688a1b3aeac88f08fa9f7a7b21b9f18d6e9b80a17293db1c7e7c0e7f0f412",
	"fia/aggregate_cashflows.csv":            "bb5fb8d248bb56742c985d82cf190fca099ef5d63017a4996a0ade1cf9596603",
	"fia/policy_summary.csv":                 "de5c9b033c6a4f8a797faf31c2a0bcedcea8befdc0912ba592e3e64fdd6f6920",
	"scenario_2/fda/aggregate_cashflows.csv": "1787c86cc6ef8b464485c9c482242694663f6d34ee18ffd3722ef3f94030a96d",
	"scenario_2/fda/policy_summary.csv":      "c29999a832ca6f1548ae13535ef260208884e9f63962f51bd99e4920cb1fc666",
	"scenario_2/fia/aggregate_cashflows.csv": "853c16b662815af24989cb48c0dd514ce6a42ba5cc4b162a563895fd4ab1c1c2",
	"scenario_2/fia/policy_summary.csv":      "1dbd7d31587a99aeb692957fe1bf3cd806040ec94262a01bccf35c729129a713",
	// -seriatim -load_report: no streamed file, so written from the kept results.
	"seriatim/fda/aggregate_cashflows.csv": "10ab7103cc82c5cf98475ba7577e16688d2cb8bdfd189ecf5b4f58b1774c43b3",
	"seriatim/fda/load_report.csv":         "398072ef372d9e0b5c0a44b9c9cdfb4c5828db3efcc3b5a3bc3b4aff0ed04db9",
	"seriatim/fia/aggregate_cashflows.csv": "bb5fb8d248bb56742c985d82cf190fca099ef5d63017a4996a0ade1cf9596603",
}

// countOutputs counts each output file started (createOutput) while run
// runs, by path relative to out.
func countOutputs(t *testing.T, out string, run func()) map[string]int {
	t.Helper()
	n := map[string]int{}
	outputCreated = func(path string) {
		if rel, err := filepath.Rel(out, path); err == nil {
			n[rel]++
		}
	}
	defer func() { outputCreated = nil }()
	run()
	return n
}

// A reading line's outputs come from the pass the solve ends on, written
// once: its aggregate_cashflows.csv and policy_summary.csv are
// byte-identical to the same run before this spec (written on every
// pass), and no output file is started more than once, though the solve
// takes several passes.
func TestEarnedOutputsOnce(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("the hashes were recorded on amd64, go1.27.2, without FMA (arm64 FMA fusion can move last digits)")
	}
	tables, _ := filepath.Abs("../../tables")
	hash := func(path string) string {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		raw = withoutItemColumns(raw) // the file before the items had columns
		raw = regexp.MustCompile(`(?m)^about,inforce,.*\n`).ReplaceAll(bytes.ReplaceAll(raw, []byte(tables), []byte("TABLES")), nil)
		return fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	once := func(counts map[string]int) {
		t.Helper()
		if counts["fda/aggregate_cashflows.csv"]+counts["scenario_1/fda/aggregate_cashflows.csv"] == 0 {
			t.Fatalf("no writes counted: %v", counts)
		}
		for f, n := range counts {
			if n != 1 {
				t.Errorf("%s started %d times", f, n)
			}
		}
	}
	check := func(out, prefix string, files ...string) {
		t.Helper()
		for _, f := range files {
			if got := hash(filepath.Join(out, f)); got != beforeSPEC2[prefix+f] {
				t.Errorf("%s%s differs from the run before this spec (sha256 %s)", prefix, f, got)
			}
		}
	}
	reading := []string{"fda/aggregate_cashflows.csv", "fia/aggregate_cashflows.csv"}
	streamed := []string{"fda/policy_summary.csv", "fia/policy_summary.csv"}

	o := earnedOptions(fdaEarnedModel(t, fdaEarnedCrediting, 1, nil), t.TempDir())
	o.PolicySummary = true
	var log string
	counts := countOutputs(t, o.Out, func() { log = runLogged(t, o) })
	if !regexp.MustCompile(`earned rate settled in [3-9] passes`).MatchString(log) {
		t.Fatalf("want a solve of 3 passes or more:\n%s", log)
	}
	check(o.Out, "", append(reading, streamed...)...)
	once(counts)

	o = earnedOptions(fdaEarnedModel(t, fdaEarnedCrediting, 1, map[string]string{
		"assets/interest_scenarios.csv": readFile(t, "../../testdata/earned_portfolio/assets/interest_scenarios.csv") +
			"2,0,0.0300,0.0320,0.0350,0.0380,0.0400\n2,60,0.0100,0.0120,0.0150,0.0180,0.0200\n",
	}), t.TempDir())
	o.PolicySummary, o.Scenarios = true, "1,2"
	counts = countOutputs(t, o.Out, func() { runLogged(t, o) })
	check(filepath.Join(o.Out, "scenario_1"), "", append(reading, streamed...)...) // scenario 1 is the single run's
	check(filepath.Join(o.Out, "scenario_2"), "scenario_2/", append(reading, streamed...)...)
	once(counts)

	o = earnedOptions(fdaEarnedModel(t, fdaEarnedCrediting, 1, nil), t.TempDir())
	o.Seriatim, o.LoadReport = true, true
	counts = countOutputs(t, o.Out, func() { runLogged(t, o) })
	check(o.Out, "seriatim/", append(reading, "fda/load_report.csv")...)
	once(counts)
}

// A sensitivity whose override financials a line crediting the earned
// rate cannot be prepared on is an error, not a silent reuse of the base
// results: an FDA on an earned renewal with income gross, which NIER
// financials refuse (F5). (The fixture's FIA and IUL, on earned_rate:
// portfolio, are refused too.)
func TestEarnedSensitivityFinancialsError(t *testing.T) {
	crediting := strings.Replace(fdaEarnedCrediting, "earned_rate: portfolio,", "earned_rate: {portfolio: ALL, income: gross},", 1)
	dir := fdaEarnedModel(t, crediting, 1, map[string]string{
		"sens_financials.yaml": "format_version: 3\ninvestment_income: nier\nnier: 0.05\ninitial_surplus: 25000\n",
		"sensitivities.yaml":   "format_version: 2\nsensitivities:\n  - name: on_nier\n    financials: sens_financials.yaml\n",
	})
	o := earnedOptions(dir, t.TempDir())
	o.Sensitivities = filepath.Join(dir, "sensitivities.yaml")
	var log bytes.Buffer
	o.Log = &log
	err := Run(context.Background(), o)
	if err == nil || !strings.Contains(err.Error(), "sensitivity on_nier, line fda: ") || !strings.Contains(err.Error(), "crediting earned_rate income gross: the financials' investment_income is nier") {
		t.Errorf("want the sensitivity's error, got %v\n%s", err, log.String())
	}
}

// In a multi-scenario run a sensitivity solves the earned rate in each
// scenario on its own financials: its result in scenario k credits
// scenario k's pool path under the sensitivity's financials (its own
// asset_cashflows.csv), not the base run's (F5).
func TestEarnedSensitivityEachScenario(t *testing.T) {
	dir := fdaEarnedModel(t, fdaEarnedCrediting, 1, map[string]string{
		"assets/interest_scenarios.csv": readFile(t, "../../testdata/earned_portfolio/assets/interest_scenarios.csv") +
			"2,0,0.0300,0.0320,0.0350,0.0380,0.0400\n2,60,0.0100,0.0120,0.0150,0.0180,0.0200\n",
		// The holdings as given, not scaled to the liabilities: another pool.
		"sens_financials.yaml": "extends: financials.yaml\nopening_assets: {scale_to: none}\n",
		"sensitivities.yaml":   "format_version: 2\nsensitivities:\n  - name: unscaled\n    financials: sens_financials.yaml\n",
	})
	o := earnedOptions(dir, t.TempDir())
	o.Scenarios = "1,2"
	o.Detail = "SP7_M60_A"
	o.Sensitivities = filepath.Join(dir, "sensitivities.yaml")
	log := runLogged(t, o)
	for _, want := range []string{"earned rate scenario 1: settled in ", "earned rate scenario 2: settled in "} {
		if strings.Count(log, want) != 2 {
			t.Errorf("want %q in the base run and the sensitivity:\n%s", want, log)
		}
	}
	var last [2][2]float64 // [base, sensitivity][scenario]: the last reset's credited rate
	for i, root := range []string{o.Out, filepath.Join(o.Out, "sensitivities", "unscaled")} {
		for k, sc := range []string{"1", "2"} {
			scDir := filepath.Join(root, "scenario_"+sc)
			rates := creditedAtResets(t, filepath.Join(scDir, "fda"), filepath.Join(scDir, "asset_cashflows.csv"), "SP7_M60_A", sp7Dur, -0.01, 0, 0.20)
			last[i][k] = rates[len(rates)-1]
		}
	}
	if last[1][0] == last[1][1] {
		t.Errorf("the sensitivity credits the same rate in both scenarios: %v", last[1])
	}
	if last[0][1] == last[1][1] {
		t.Errorf("the sensitivity credits the base run's rate in scenario 2: %v", last[0][1])
	}
	rows := readCSV(t, filepath.Join(o.Out, earnedSolveFile))
	var got []string
	for _, r := range rows[1:] {
		got = append(got, r[0]+"/"+r[1]+"/"+r[5])
	}
	if want := "/1/settled,/2/settled,unscaled/1/settled,unscaled/2/settled"; strings.Join(got, ",") != want {
		t.Errorf("earned_rate_solve.csv rows %v, want %s", got, want)
	}
}

// The strong feedback fixture (testdata/earned_strong_feedback: an FDA
// crediting the pool's earned rate with dynamic lapse at sensitivity 75
// and cap 5, the pool scaled to it, rates rising 1.5% a year for three
// years; the audit's F7) settles within the 20-pass limit in scenarios
// that need more than the old limit of 5.
func TestEarnedStrongFeedbackSettles(t *testing.T) {
	dir, _ := filepath.Abs("../../testdata/earned_strong_feedback")
	o := Options{Projection: filepath.Join(dir, "projection.yaml"), Financials: filepath.Join(dir, "financials.yaml"), Strategy: "starter_fixed",
		Nonforfeiture: "none", Workers: 1, Scenarios: "1,25", Out: t.TempDir()}
	log := runLogged(t, o)
	passes := regexp.MustCompile(`earned rate scenario (\d+): settled in (\d+) passes`).FindAllStringSubmatch(log, -1)
	if len(passes) != 2 {
		t.Fatalf("want scenarios 1 and 25 settled:\n%s", log)
	}
	for _, p := range passes {
		if n, _ := strconv.Atoi(p[2]); n <= 5 {
			t.Errorf("scenario %s settles in %d passes: the fixture's feedback is not strong enough to test the limit", p[1], n)
		}
	}
	for _, r := range readCSV(t, filepath.Join(o.Out, earnedSolveFile))[1:] {
		if r[5] != earnedSettled {
			t.Errorf("earned_rate_solve.csv: %v", r)
		}
	}
}

// A failed scenario's folder loses only what this run wrote into it: the
// outputs of a line reading the scenario but not the pool (an FDA on a
// renewal rate), projected in pass 1, are removed, and the folder this
// run created for that line with them; a file the user left there and an
// earlier run's folder of another line stay.
func TestEarnedScenarioFailsKeepsOthers(t *testing.T) {
	const renewal = "  crediting:\n    guarantee_months: 12\n    stub: {rate: 0.0425}\n    issue: {rate: 0.0450}\n" +
		"    renewal: {tenor: 5y, scalar: 1.0, spread: -0.0100}\n    floor: 0.01\n    ceiling: 0.20\n"
	edits := poolRunsOut(t)
	dir := fdaEarnedModel(t, renewal, 1, edits)
	o := earnedOptions(dir, t.TempDir())
	o.Strategy = "hold"
	o.Scenarios = "1-3"
	sc1 := filepath.Join(o.Out, "scenario_1")
	for _, f := range []string{"user_notes.txt", "term/aggregate_cashflows.csv"} {
		os.MkdirAll(filepath.Dir(filepath.Join(sc1, f)), 0o755)
		if err := os.WriteFile(filepath.Join(sc1, f), []byte("kept\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var wrote []string
	outputCreated = func(path string) {
		if strings.HasPrefix(path, filepath.Join(sc1, "fda")+string(filepath.Separator)) {
			wrote = append(wrote, path)
		}
	}
	defer func() { outputCreated = nil }()
	log := runLogged(t, o)
	if !strings.Contains(log, "earned rate scenario 1: failed in pass ") {
		t.Fatalf("scenario 1 does not fail:\n%s", log)
	}
	if len(wrote) == 0 {
		t.Fatalf("the FDA wrote nothing into scenario 1: the test checks no removal")
	}
	for _, f := range wrote {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s, written for the failed scenario, is still there (%v)", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(sc1, "fda")); !os.IsNotExist(err) {
		t.Errorf("the folder this run made for the FDA in the failed scenario is still there (%v)", err)
	}
	for _, f := range []string{"user_notes.txt", "term/aggregate_cashflows.csv"} {
		if got := readFile(t, filepath.Join(sc1, f)); got != "kept\n" {
			t.Errorf("%s: %q", f, got)
		}
	}
	// With the FDA's liabilities in the pool, scenario 3 (10%) is the one
	// that holds to the horizon.
	if _, err := os.Stat(filepath.Join(o.Out, "scenario_3", "fda", "aggregate_cashflows.csv")); err != nil {
		t.Errorf("scenario 3 has no FDA results: %v", err)
	}
}
