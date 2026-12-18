package runner

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// isolationModel writes the files a sensitivity names (name -> body,
// $TD for testdata) and a sensitivities file of body (a list) to a new
// folder, and returns the options of a run of whole_life and fda1
// (testdata's three-scenario FDA basis) on scenarios 1-3 with them, into
// a new folder.
func isolationModel(t *testing.T, files map[string]string, body string) Options {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.ReplaceAll(b, "$TD", td)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sens := filepath.Join(dir, "sens.yaml")
	if err := os.WriteFile(sens, []byte("sensitivities:\n"+strings.ReplaceAll(body, "$TD", td)), 0o644); err != nil {
		t.Fatal(err)
	}
	return Options{Projection: withFixtureScenarios(t, writeScenarioProjection(t, "fda_three_scenarios.yaml")), Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Out: t.TempDir(), Scenarios: "1-3", Sensitivities: sens}
}

// The sensitivity files of the isolation tests: one that runs, and two
// whose crediting renewal rate, built from the 5-year scenario rate,
// is refused while the sensitivity runs (IV1e's PathInto; the run's own
// check of built rates before it projects covers the base only): bad3 at
// -1 from month 13 of scenario 3 (3% - 1.03), so after scenarios 1 and 2
// have written their files, bad1 at -1 in scenario 1 (5% - 1.05).
var isolationFiles = map[string]string{
	"fda_lapse.yaml": "extends: $TD/fda_three_scenarios.yaml\nbasis_name: fda lapse_down\nlapse_scalar: 0.8\n",
	"bad3.yaml":      "extends: $TD/fda_three_scenarios.yaml\naccount_value:\n  crediting:\n    renewal: {tenor: 5y, scalar: 1, spread: -1.03}\n",
	"bad1.yaml":      "extends: $TD/fda_three_scenarios.yaml\naccount_value:\n  crediting:\n    renewal: {tenor: 5y, scalar: 1, spread: -1.05}\n",
}

const (
	sensLapse = "  - name: fda_lapse\n    lines: {fda1: fda_lapse.yaml}\n"
	sensBad3  = "  - name: credit_down\n    lines: {fda1: bad3.yaml}\n"
	sensBad1  = "  - name: credit_floor\n    lines: {fda1: bad1.yaml}\n"
	sensWL    = "  - name: wl_only\n    lines: {whole_life: $TD/sens/whole_life_lapse_down_20.yaml}\n"
)

// The failures' messages as the run gives them: the sensitivity, then its
// error's first line.
const (
	failBad3 = "credit_down: line fda1, scenario 3: SP7_M60_A: account fixed: renewal: scenario 3, month 13: the annual rate must be finite and greater than minus 100 percent: " +
		"the 5y scenario rate 0.03 × scalar 1 + spread -1.03 = -1; so too in 348 more months of the scenario"
	failBad1 = "credit_floor: line fda1, scenario 1: SP7_M60_A: account fixed: renewal: scenario 1, month 1: the annual rate must be finite and greater than minus 100 percent: " +
		"the 5y scenario rate 0.05 × scalar 1 + spread -1.05 = -1"
)

// filesUnder is every file under dir, by its path relative to dir.
func filesUnder(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			b, _ := os.ReadFile(p)
			out[filepath.ToSlash(rel)] = b
		}
		return nil
	})
	return out
}

// IV2 (D4), test 1: three sensitivities, the middle one failing while it
// runs (in scenario 3, after scenarios 1 and 2 wrote their files). Base
// and the other two are written exactly as a run of just those two; the
// failed one has no files and no summary rows; the run's error, its log's
// last line and the incomplete marker name it.
func TestSensitivityFailsAlone(t *testing.T) {
	o := isolationModel(t, isolationFiles, sensLapse+sensBad3+sensWL)
	var log bytes.Buffer
	o.Log = &log
	err := Run(context.Background(), o)
	want := "1 of 3 sensitivities failed: " + failBad3
	if err == nil || !strings.HasPrefix(err.Error(), want) || strings.Contains(err.Error(), "\n") {
		t.Fatalf("err = %v\nwant %q", err, want)
	}
	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	if last := lines[len(lines)-1]; last != err.Error() {
		t.Errorf("the log's last line is %q, want the run's error", last)
	}
	if !strings.Contains(log.String(), "sensitivity credit_down failed: line fda1, scenario 3") || !strings.Contains(log.String(), "sensitivity wl_only done") {
		t.Errorf("log:\n%s", log.String())
	}
	raw, _ := os.ReadFile(filepath.Join(o.Out, IncompleteFile))
	if got := IncompleteReason(raw); got != err.Error() {
		t.Errorf("marker: %q, want the run's error", got)
	}
	if _, err := os.Stat(filepath.Join(o.Out, "sensitivities", "credit_down")); !os.IsNotExist(err) {
		t.Errorf("the failed sensitivity's folder is left (%v)", err)
	}
	for _, r := range readCSV(t, filepath.Join(o.Out, "sensitivity_summary.csv"))[1:] {
		if r[0] == "credit_down" {
			t.Errorf("summary row for the failed sensitivity: %v", r)
		}
	}

	two := o
	two.Out, two.Log, two.SensitivitiesRun = t.TempDir(), nil, []string{"fda_lapse", "wl_only"}
	if err := Run(context.Background(), two); err != nil {
		t.Fatal(err)
	}
	got, ran := filesUnder(t, o.Out), filesUnder(t, two.Out)
	for name, b := range ran {
		switch name {
		case "run_inputs.csv", "run_manifest.yaml": // written when a run finishes
			continue
		}
		if g, ok := got[name]; !ok {
			t.Errorf("%s: not written", name)
		} else if !bytes.Equal(g, b) {
			t.Errorf("%s: differs from a run of just the two that pass", name)
		}
	}
	for name := range got {
		if _, ok := ran[name]; !ok && name != IncompleteFile {
			t.Errorf("%s: written, and not by a run of just the two that pass", name)
		}
	}
}

// IV2, test 2: two failing sensitivities are both named, in run order, and
// the one between them is written.
func TestSensitivitiesFailingNamedInOrder(t *testing.T) {
	o := isolationModel(t, isolationFiles, sensBad3+sensLapse+sensBad1)
	err := Run(context.Background(), o)
	if err == nil {
		t.Fatal("no error")
	}
	msg := err.Error()
	i, j := strings.Index(msg, "; "+failBad1), strings.Index(msg, failBad3)
	if !strings.HasPrefix(msg, "2 of 3 sensitivities failed: "+failBad3) || i < 0 || j > i {
		t.Errorf("err = %v", err)
	}
	for _, p := range []string{"sensitivities/credit_down", "sensitivities/credit_floor"} {
		if _, err := os.Stat(filepath.Join(o.Out, p)); !os.IsNotExist(err) {
			t.Errorf("%s is left (%v)", p, err)
		}
	}
	if _, err := os.Stat(filepath.Join(o.Out, "sensitivities/fda_lapse/scenario_3/fda1/aggregate_summary.csv")); err != nil {
		t.Errorf("the passing sensitivity: %v", err)
	}
	names := map[string]bool{}
	for _, r := range readCSV(t, filepath.Join(o.Out, "sensitivity_summary.csv"))[1:] {
		names[r[0]] = true
	}
	if len(names) != 2 || !names["base"] || !names["fda_lapse"] {
		t.Errorf("summary rows for %v", names)
	}
}

// IV2, test 2b: a failed sensitivity's files from an earlier run that
// were not rewritten stay (the run drops only what it wrote), and a
// folder that existed stays.
func TestSensitivityFailureKeepsOtherFiles(t *testing.T) {
	o := isolationModel(t, isolationFiles, sensBad3)
	mine := filepath.Join(o.Out, "sensitivities", "credit_down", "notes.txt")
	os.MkdirAll(filepath.Dir(mine), 0o755)
	os.WriteFile(mine, []byte("mine"), 0o644)
	if err := Run(context.Background(), o); err == nil || !strings.HasPrefix(err.Error(), "1 of 1 sensitivities failed: "+failBad3) {
		t.Fatalf("err = %v", err)
	}
	got := filesUnder(t, filepath.Join(o.Out, "sensitivities", "credit_down"))
	if len(got) != 1 || string(got["notes.txt"]) != "mine" {
		t.Errorf("the folder holds %d files", len(got))
	}
}

// IV2, test 3: a sensitivity file that does not load stops the run before
// base, as before: nothing is written.
func TestSensitivityNotLoadingStopsBeforeBase(t *testing.T) {
	o := isolationModel(t, isolationFiles, sensLapse+"  - name: missing\n    lines: {fda1: missing.yaml}\n"+sensWL)
	err := Run(context.Background(), o)
	if err == nil || !strings.Contains(err.Error(), "sensitivity missing, line fda1") || strings.Contains(err.Error(), "sensitivities failed") {
		t.Fatalf("err = %v", err)
	}
	if entries, _ := os.ReadDir(o.Out); len(entries) != 0 {
		t.Errorf("wrote %d entries before failing", len(entries))
	}
}

// cancelOn is a run log that cancels the run when a line holding on is
// written.
type cancelOn struct {
	mu     sync.Mutex
	on     string
	cancel context.CancelFunc
	buf    bytes.Buffer
}

func (c *cancelOn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if bytes.Contains(p, []byte(c.on)) {
		c.cancel()
	}
	return c.buf.Write(p)
}

// IV2, test 4: a run stopped by the user during a sensitivity stops at
// once, as before: the sensitivities after it do not run, and it is not a
// sensitivity failure.
func TestSensitivityCancelStopsAtOnce(t *testing.T) {
	o := isolationModel(t, isolationFiles, sensLapse+sensBad3+sensWL)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	o.Log = &cancelOn{on: "== sensitivity fda_lapse", cancel: cancel}
	err := Run(ctx, o)
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "sensitivities failed") {
		t.Fatalf("err = %v", err)
	}
	for _, p := range []string{"sensitivities/credit_down", "sensitivities/wl_only", "sensitivity_summary.csv"} {
		if _, err := os.Stat(filepath.Join(o.Out, p)); !os.IsNotExist(err) {
			t.Errorf("%s: written after the stop (%v)", p, err)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(o.Out, IncompleteFile))
	if got := IncompleteReason(raw); got != "stopped by the user" {
		t.Errorf("marker: %q", got)
	}
}

// IV2 step 0, source B7: a strategy override on a run that selects asset
// portfolios but has no financials stops before base, with a message
// naming a file "none" (IV3 rewords it). It is found before anything
// runs, so it still stops the run before base.
func TestSensitivityStrategyWithoutFinancials(t *testing.T) {
	dir := poolModel(t)
	p := filepath.Join(dir, "sens.yaml")
	os.WriteFile(p, []byte("sensitivities:\n  - name: stress\n    strategy: nonexistent_strategy\n"), 0o644)
	o := poolOptions(t, dir)
	o.Financials, o.Strategy, o.Sensitivities, o.Out = "none", "", p, t.TempDir()
	err := Run(context.Background(), o)
	// The message says why (the run has no financials to read the
	// strategy), not that a file named "none" is missing.
	if err == nil || !strings.Contains(err.Error(), "sensitivity stress") || !strings.Contains(err.Error(), "no financials") || strings.Contains(err.Error(), "cannot be found") {
		t.Fatalf("want the strategy-without-financials refusal, got %v", err)
	}
	if entries, _ := os.ReadDir(o.Out); len(entries) != 0 {
		t.Errorf("wrote %d entries before failing", len(entries))
	}
}

// IV2: so too on a run of one scenario (runSingle): the failed
// sensitivity has no folder, the other's results are written.
func TestSensitivityFailsAloneSingleRun(t *testing.T) {
	o := isolationModel(t, isolationFiles, sensBad1+sensWL)
	o.Scenarios = ""
	err := Run(context.Background(), o)
	if err == nil || !strings.HasPrefix(err.Error(), "1 of 2 sensitivities failed: credit_floor: ") {
		t.Fatalf("err = %v", err)
	}
	t.Logf("single run: %v", err)
	if _, err := os.Stat(filepath.Join(o.Out, "sensitivities", "credit_floor")); !os.IsNotExist(err) {
		t.Errorf("the failed sensitivity's folder is left (%v)", err)
	}
	if _, err := os.Stat(filepath.Join(o.Out, "sensitivities", "wl_only", "whole_life", "aggregate_summary.csv")); err != nil {
		t.Errorf("the passing sensitivity: %v", err)
	}
}
