package stress

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// overLimit fails unless err is the limit's error for input.
func overLimit(t *testing.T, what string, err error, input string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), input) || !strings.Contains(err.Error(), "is over the limit of") {
		t.Errorf("%s: error %v, want %s over its limit", what, err, input)
	}
}

// E1: a horizon of a million years is an error at load, before any month
// array is made.
func TestE1Horizon(t *testing.T) {
	_, proj, _ := preneedRun(t, nil, 0, 1)
	raw, _ := os.ReadFile(proj)
	write(t, proj, strings.Replace(string(raw), "horizon_years: 50", "horizon_years: 1000000", 1))
	within(t, 2*time.Second, func() {
		_, err := projection.LoadSettings(proj)
		overLimit(t, "projection", err, "horizon_years = 1000000")
	})
}

// E2: a scenario time or an external asset month of a billion is an error
// before anything grows to it.
func TestE2MonthIndexes(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "rates.csv"), "scenario,time,3m,5y\n1,0,0.01,0.02\n1,1000000000,0.01,0.02\n")
	write(t, filepath.Join(dir, "rates.yaml"), "name: t\nfile:\n  path: rates.csv\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 3m, column: 3m}\n  - {tenor: 5y, column: 5y}\n")
	within(t, 2*time.Second, func() {
		_, err := scenarios.LoadInterestRates(filepath.Join(dir, "rates.yaml"))
		overLimit(t, "scenario time", err, "time = 1000000000")
		_, err = assets.ReadExternalCashFlows(strings.NewReader("cashflow_id,month,principal,interest\nR1,1000000000,1,1\n"), time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC))
		overLimit(t, "external month", err, "month = 1000000000")
		_, err = assets.ReadExternalCashFlows(strings.NewReader("cashflow_id,date,principal,interest\nR1,9999-12-31,1,1\n"), time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC))
		overLimit(t, "external date", err, "month = ")
	})
}

// E3: a scenario list of a billion scenarios is an error before it is
// expanded.
func TestE3ScenarioList(t *testing.T) {
	within(t, 2*time.Second, func() {
		_, _, err := scenarios.ParseList("1-1000000000")
		overLimit(t, "range", err, `scenario list "1-1000000000"`)
		_, _, err = scenarios.ParseList("1-6000,6001-12000")
		overLimit(t, "total", err, "scenario list")
		if _, nums, err := scenarios.ParseList("1-10000"); err != nil || len(nums) != 10000 {
			t.Errorf("1-10000: %d, %v", len(nums), err)
		}
	})
}

// E7, E11: workers and batch over their limits are errors before the
// engine allocates for them, from the runner and the engine.
func TestE7Workers(t *testing.T) {
	_, proj, _ := preneedRun(t, nil, 0, 1)
	within(t, 2*time.Second, func() {
		err := runner.Run(context.Background(), runner.Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Workers: 1 << 30})
		overLimit(t, "runner", err, "workers = 1073741824")
		var e projection.Engine
		_, err = e.Run(context.Background(), projection.NewSliceSource(nil), projection.RunOptions{Workers: 1 << 30})
		overLimit(t, "engine", err, "workers")
	})
}

func TestE11Batch(t *testing.T) {
	_, proj, _ := preneedRun(t, nil, 0, 1)
	within(t, 2*time.Second, func() {
		err := runner.Run(context.Background(), runner.Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Batch: 1 << 40})
		overLimit(t, "runner", err, "batch = 1099511627776")
	})
}

// E8: a YAML file 50,000 levels deep (flow brackets; and 1,000 by
// indentation), or larger than the limit, errors before it is parsed and
// before anything grows to its size. The check is the bytes allocated up to
// the refusal, which load does not change as it does the time: about 2.3 times
// what may be read (the file, up to the limit), and 4.5 under the race
// detector.
func TestE8YAMLDepth(t *testing.T) {
	dir := t.TempDir()
	deep := filepath.Join(dir, "deep.yaml")
	write(t, deep, "basis_name: x\nmortality: "+strings.Repeat("[", 50000)+strings.Repeat("]", 50000)+"\n")
	var block strings.Builder
	for i := range 1000 {
		block.WriteString(strings.Repeat(" ", i) + "k:\n")
	}
	deepBlock := filepath.Join(dir, "deep_block.yaml")
	write(t, deepBlock, block.String())
	big := filepath.Join(dir, "big.yaml")
	write(t, big, "basis_name: "+strings.Repeat("x", 17<<20)+"\n")
	huge := filepath.Join(dir, "huge.yaml") // four times the limit, most of it never read
	write(t, huge, "basis_name: x\n")
	if err := os.Truncate(huge, 4*yamlx.MaxYAMLBytes); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{deep, deepBlock, big, huge} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		within(t, 5*time.Second, func() { // only so that a hang fails here
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_, err := assumptions.LoadBasis(p)
			runtime.ReadMemStats(&after)
			overLimit(t, filepath.Base(p), err, filepath.Base(p))
			used, most := after.TotalAlloc-before.TotalAlloc, 6*uint64(min(st.Size(), yamlx.MaxYAMLBytes))
			if used > most {
				t.Errorf("%s: %d bytes allocated to refuse %d, want at most %d", filepath.Base(p), used, st.Size(), most)
			}
		})
	}
}

// W5: an issue age outside 0–120, or an issue date outside 1900–2200, is
// a record error: the run stops at it, or rejects the row with reject_rows.
func TestW5InforceRanges(t *testing.T) {
	_, proj, _ := preneedRun(t, nil, 0, 1)
	inforce := filepath.Join(filepath.Dir(proj), "inforce.csv")
	raw, _ := os.ReadFile(inforce)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	set := func(row, col int, v string) {
		c := strings.Split(lines[row], ",")
		c[col] = v
		lines[row] = strings.Join(c, ",")
	}
	set(1, 3, "200")        // issue_age
	set(2, 4, "1850-06-30") // issue_date
	set(3, 4, "2300-01-01")
	write(t, inforce, strings.Join(lines, "\n")+"\n")
	o := runner.Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Seriatim: true, Workers: 1}
	within(t, 5*time.Second, func() {
		err := runner.Run(context.Background(), o)
		if err == nil || !strings.Contains(err.Error(), "issue_age: 200 is outside 0 to 120") {
			t.Errorf("error %v, want the issue age out of range", err)
		}
		out := filepath.Join(t.TempDir(), "out")
		o.Out, o.RejectRows = out, true
		if err := runner.Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		rej, _ := os.ReadFile(filepath.Join(out, "preneed", "rejected_records.csv"))
		for _, want := range []string{"issue_age: 200 is outside 0 to 120", "issue_date: 1850-06-30 is outside 1900-01-01 to 2200-12-31", "issue_date: 2300-01-01 is outside"} {
			if !strings.Contains(string(rej), want) {
				t.Errorf("rejected_records.csv has no %q:\n%s", want, rej)
			}
		}
	})
}
