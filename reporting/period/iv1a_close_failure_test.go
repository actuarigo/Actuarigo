package period

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// iv1aNPRSeedValuation is the VM-20 fixture's valuation file with the NPR
// seed's 10 years or less band at -1.2 (source B2: one band at -1.2).
const iv1aNPRSeedValuation = `format_version: 1
basis: us_stat
horizon_years: 15
closes: closes
us_stat:
  vm20:
    npr_rates: {series: ../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: -1.2, 10to20: 0.035, gt20: 0.0325}}
    prudent_estimate: pe.yaml
    asset_rules: vm20_rules.yaml
`

// Source B2 (IV1a): the NPR seed's 10 years or less band at -1.2 is
// refused when the valuation file is read (IV1b), naming the entered
// field, before any close runs: the command fails at once, never with a
// close that looks complete.
func TestIV1aNPRSeedBandFails(t *testing.T) {
	model, _ := vm20Fixture(t, iv1aNPRSeedValuation)
	settings, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	_, err = LoadValuation(settings, "")
	if err == nil || !strings.HasSuffix(err.Error(), "valuation.yaml: us_stat.vm20.npr_rates.seed.le10 = -1.2 is outside [0, 0.2]") {
		t.Fatalf("the seed band's refusal: %v", err)
	}
}

// Source row 12 (IV1a): a GOES Treasury file's 1-year coupon of -1 in
// scenario 12 is a present input refused: the GOES import's message is a
// failed calculation and no open requirement.
// iv1aGOESClose runs a close of the VM-20 fixture whose GOES file goes
// has scenario scen's month 0 1-year coupon at -1 (source row 12); the
// market folder holding the changed file, and the run.
func iv1aGOESClose(t *testing.T, goes, scen string) (string, *RunResult) {
	t.Helper()
	model, dir := vm20Fixture(t, strings.Replace(iv1aNPRSeedValuation, "le10: -1.2", "le10: 0.035", 1))
	market := filepath.Join(dir, "market")
	if err := os.MkdirAll(market, 0o755); err != nil {
		t.Fatal(err)
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	raw := readText(t, filepath.Join(repo, "testdata/generate", goes))
	month0 := "\n" + scen + ",0,0.040500,0.040510,0.0408533333,0.041530,"
	at := strings.Index(raw, month0)
	if at < 0 {
		t.Fatalf("%s has no scenario %s month 0 row", goes, scen)
	}
	row := raw[at+1:]
	row = row[:strings.IndexByte(row, '\n')]
	cells := strings.Split(row, ",")
	cells[38] = "-1" // US Treasury 1 Year Yield - Coupon
	write(t, filepath.Join(market, goes), strings.Replace(raw, row, strings.Join(cells, ","), 1))
	sets := readText(t, filepath.Join(repo, "testdata/reporting/market/goes_sets.yaml"))
	sets = strings.ReplaceAll(sets, "../../generate/"+goes, goes)
	sets = strings.ReplaceAll(sets, "../../generate/", "../../../generate/")
	write(t, filepath.Join(market, "goes_sets.yaml"), sets)
	model.Files = map[string][]string{"market": {filepath.Join(market, "goes_sets.yaml")}}
	settings, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(settings, "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return market, run
}

func TestIV1aRefusedGOESRateFails(t *testing.T) {
	const goes = "goes_exclusion_test_20261130.csv"
	market, run := iv1aGOESClose(t, goes, "12")
	// The failure names the user's GOES file and the import's own message,
	// never the close's work copy or a generated set name.
	failed, ok := run.Failure("2026-01-31").(*CloseFailed)
	if !ok {
		t.Fatalf("the close did not fail: %v", run.Failed)
	}
	want := filepath.Join(market, goes) + ": row 46, column US Treasury 1 Year Yield - Coupon: the rate -1 is -100% or below"
	if got := failed.FirstFailure(); got != want || strings.Contains(got, ".tmp/work") || strings.Contains(got, "scenario set") {
		t.Errorf("the first failure:\n%s\nwant\n%s", got, want)
	}
	const refusal = "column US Treasury 1 Year Yield - Coupon: the rate -1 is -100% or below"
	if !strings.Contains(strings.Join(run.Failed, "\n"), refusal) {
		t.Errorf("the GOES refusal is not a failure: %v", run.Failed)
	}
	for _, s := range run.Open {
		if strings.Contains(s, refusal) || strings.Contains(s, "is not computed, so the step is not run") {
			t.Errorf("open on a refused input: %s", s)
		}
	}
}

// D-1 (IV1a): a refused GOES rate in the stochastic file, which no
// calculation that runs reads (the groups pass the stochastic exclusion
// test, so the stochastic reserve is not needed), fails nothing: the
// refusal stays an open requirement naming the file, row, column and
// rate, as before IV1a, and the close does not fail.
func TestIV1aRefusedGOESRateUnreadStaysOpen(t *testing.T) {
	_, run := iv1aGOESClose(t, "goes_stochastic_20261130.csv", "1")
	if err := run.Failure("2026-01-31"); err != nil {
		t.Fatalf("the close failed: %v", err)
	}
	const want = "goes_stochastic_20261130.csv: row 2, column US Treasury 1 Year Yield - Coupon: the rate -1 is -100% or below"
	found := false
	for _, s := range run.Open {
		if strings.HasPrefix(s, "us_stat: scenario set market.vm20_stochastic is not built: ") && strings.HasSuffix(s, want) {
			found = true
		}
	}
	if !found {
		t.Errorf("the refusal is not an open requirement: open %q, failed %q", run.Open, run.Failed)
	}
}
