package stress

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// uniquePlans rewrites a run's in-force so that each record has its own
// plan_code, as when the policy number is mapped to plan_code.
func uniquePlans(t *testing.T, proj string) {
	t.Helper()
	inforce := filepath.Join(filepath.Dir(proj), "inforce.csv")
	raw, err := os.ReadFile(inforce)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	for i := 1; i < len(lines); i++ {
		c := strings.Split(lines[i], ",")
		c[1] = fmt.Sprintf("PLAN%06d", i)
		lines[i] = strings.Join(c, ",")
	}
	write(t, inforce, strings.Join(lines, "\n")+"\n")
}

// limitMemory runs f under a soft memory limit, so a guard that came after
// the allocation would show as a slow, collecting run.
func limitMemory(t *testing.T, f func()) {
	t.Helper()
	prev := debug.SetMemoryLimit(512 << 20)
	defer debug.SetMemoryLimit(prev)
	within(t, 5*time.Second, f)
}

// E4: a run whose groups' aggregates pass the in-flight limit stops with an
// error naming the line and plan_code; at half the limit, load_report.csv
// warns. (The limit is lowered to 40 aggregates, so a small run reaches it.)
func TestE4Groups(t *testing.T) {
	defer projection.SetInFlightLimitForTest(40 * 170 << 10)() // about 40 aggregates of 600 months
	_, proj, _ := preneedRun(t, nil, 200, 2)
	uniquePlans(t, proj)
	limitMemory(t, func() {
		err := runner.Run(context.Background(), runner.Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Seriatim: true, Workers: 2, Batch: 10})
		if err == nil || !strings.Contains(err.Error(), "line preneed: ") || !strings.Contains(err.Error(), "plan_code has") || !strings.Contains(err.Error(), "is the policy number mapped to plan_code?") {
			t.Errorf("error %v, want the line's groups over the limit, naming plan_code", err)
		}
	})

	_, proj, _ = preneedRun(t, nil, 15, 2)
	uniquePlans(t, proj)
	out := filepath.Join(t.TempDir(), "out")
	if err := runner.Run(context.Background(), runner.Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Out: out, LoadReport: true, Seriatim: true, Workers: 2}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(out, "preneed", "load_report.csv"))
	if !strings.Contains(string(raw), "warning,groups,") || !strings.Contains(string(raw), "over half the") {
		t.Errorf("load_report.csv has no groups warning:\n%s", raw)
	}
}

// E5: monthly detail for every policy with a large batch and many workers
// is an error before the run starts, with the arithmetic and the fix.
func TestE5DetailMemory(t *testing.T) {
	_, proj, _ := preneedRun(t, nil, 20000, 8)
	limitMemory(t, func() {
		err := runner.Run(context.Background(), runner.Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none",
			Out: filepath.Join(t.TempDir(), "out"), Detail: "all", Seriatim: true, Workers: 8, Batch: 1000})
		if err == nil || !strings.Contains(err.Error(), "monthly detail with batch 1000 × 8 workers × 2 needs about") || !strings.Contains(err.Error(), "-batch 100") {
			t.Errorf("error %v, want the detail estimate and its fix", err)
		}
	})
	// The same run on its 20,000 records' first two policies is fine.
	_, proj, _ = preneedRun(t, nil, 2, 8)
	if err := runner.Run(context.Background(), runner.Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none",
		Out: filepath.Join(t.TempDir(), "out"), Detail: "all", Seriatim: true, Workers: 8, Batch: 1000}); err != nil {
		t.Error(err)
	}
}

// fdaScenarioRun writes an FDA line of 50 plans on n interest rate
// scenarios, with one sensitivity re-projecting it, and returns the
// projection and the sensitivities file.
func fdaScenarioRun(t *testing.T, n int) (proj, sens string) {
	t.Helper()
	td := testdata(t)
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("scenario,time,3m,5y,10y\n")
	for s := 1; s <= n; s++ {
		r := 0.02 + float64(s%50)*0.001
		fmt.Fprintf(&b, "%d,0,%.4f,%.4f,%.4f\n", s, r, r+0.005, r+0.01)
	}
	write(t, filepath.Join(dir, "rates.csv"), b.String())
	write(t, filepath.Join(dir, "rates.yaml"), "name: t\nfile:\n  path: rates.csv\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 3m, column: 3m}\n  - {tenor: 5y, column: 5y}\n  - {tenor: 10y, column: 10y}\n")
	raw, err := os.ReadFile(filepath.Join(td, "modelpoints_fda.csv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	var inf strings.Builder
	inf.WriteString(lines[0] + "\n")
	for i := range 50 {
		c := strings.Split(lines[1+i%(len(lines)-1)], ",")
		c[0], c[1] = fmt.Sprintf("P%03d", i), fmt.Sprintf("PLAN%02d", i)
		inf.WriteString(strings.Join(c, ",") + "\n")
	}
	write(t, filepath.Join(dir, "inforce.csv"), inf.String())
	write(t, filepath.Join(dir, "assump.yaml"), "format_version: 2\nextends: "+td+"/fda_three_scenarios.yaml\naccount_value:\n  interest_scenarios: ~\n")
	write(t, filepath.Join(dir, "over.yaml"), "format_version: 2\nextends: assump.yaml\nbasis_name: s1\n")
	proj = filepath.Join(dir, "projection.yaml")
	write(t, proj, "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\nscenarios:\n  interest: rates.yaml\nlines_of_business:\n  - name: fda\n    product: fda\n    inforce: inforce.csv\n    inforce_layout: "+td+"/inforce/actuarigo_fda.yaml\n    assumptions: assump.yaml\n")
	sens = filepath.Join(dir, "sens.yaml")
	write(t, sens, "format_version: 2\nsensitivities:\n  - name: s1\n    lines:\n      fda: over.yaml\n")
	return proj, sens
}

// E6: a run with sensitivities keeps only what they reuse of each
// scenario (the lines' aggregates; the totals for the summary), and stops
// before projecting when even that would pass the in-flight limit. (The
// limit is lowered so 20 scenarios pass it; 1,000 scenarios of this line
// peaked at 2.6 GB before SPEC_12 C5 and 395 MB after.)
func TestE6ScenariosSens(t *testing.T) {
	proj, sens := fdaScenarioRun(t, 20)
	defer projection.SetInFlightLimitForTest(1 << 20)()
	limitMemory(t, func() {
		err := runner.Run(context.Background(), runner.Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Scenarios: "all", Sensitivities: sens, Workers: 2})
		if err == nil || !strings.Contains(err.Error(), "the sensitivities reuse every scenario's line results: 20 scenarios × 1 lines") || !strings.Contains(err.Error(), "run the sensitivities on fewer scenarios") {
			t.Errorf("error %v, want the kept results over the limit", err)
		}
	})
}
