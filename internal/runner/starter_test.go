package runner

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Every old starter example, frozen in testdata/examples_legacy (SM4:
// <folder>/projection.yaml), runs through its folder's run file with no
// error. It compares no numbers. The shipped starter model's own test is
// TestStarterExamplesRun (internal/gui, -tags starter).
func TestLegacyExamplesRun(t *testing.T) {
	projections, err := filepath.Glob("../../testdata/examples_legacy/*/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(projections) == 0 {
		t.Fatal("no testdata/examples_legacy/*/projection.yaml")
	}
	for _, p := range projections {
		dir := filepath.Dir(p)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			path := filepath.Join(dir, "run.yaml")
			rf, err := LoadRunFile(path)
			if err != nil {
				t.Fatal(err)
			}
			o := rf.Options(path)
			if o.Projection != p {
				t.Fatalf("%s runs %s, not the folder's projection.yaml", path, o.Projection)
			}
			var log strings.Builder
			o.Out, o.Log = t.TempDir(), &log
			if err := Run(context.Background(), o); err != nil {
				t.Fatal(err)
			}
			if filepath.Base(dir) == "preneed" {
				checkStarterLoad(t, filepath.Join(o.Out, "preneed"), 1000)
			}
			// The IUL starter's mid-term strategy gives its return to date.
			if filepath.Base(dir) == "iul" && strings.Contains(log.String(), "give no strategy_term_returns_to_date") {
				t.Errorf("the starter warns of a term in progress with no return to date:\n%s", log.String())
			}
		})
	}
}

// The starter IUL's index file gives a level every month to the end of its
// last year, and each year's return, anniversary to anniversary, is the one
// its annual file gave: +10%, -5%, +6%, 0%, +8%, repeating.
func TestStarterIULIndexMonthly(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/examples_legacy/iul/index_scenarios.csv")
	if err != nil {
		t.Fatal(err)
	}
	var levels []float64
	for i, r := range strings.Split(strings.TrimSpace(string(raw)), "\n")[1:] {
		f := strings.Split(r, ",")
		if m, err := strconv.Atoi(f[1]); err != nil || m != i {
			t.Fatalf("row %d is month %s, want %d", i+1, f[1], i)
		}
		x, err := strconv.ParseFloat(f[2], 64)
		if err != nil {
			t.Fatal(err)
		}
		levels = append(levels, x)
	}
	if len(levels)%12 != 1 {
		t.Fatalf("%d levels: want whole years, months 0 to 12n", len(levels))
	}
	cycle := []float64{0.10, -0.05, 0.06, 0, 0.08}
	for y := 0; 12*y+12 < len(levels); y++ {
		if r := levels[12*y+12]/levels[12*y] - 1; math.Abs(r-cycle[y%5]) > 1e-6 {
			t.Errorf("year %d: return %v, want %v", y+1, r, cycle[y%5])
		}
	}
}

// checkStarterLoad fails unless a line's load_report.csv in dir says read
// records were read and none rejected, and rejected_records.csv (written at
// the first rejected row) is absent or empty: a layout that drifts from its
// extract rejects rows loudly here.
func checkStarterLoad(t *testing.T, dir string, read int) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "load_report.csv"))
	if err != nil {
		t.Fatal(err)
	}
	report := string(raw)
	for _, want := range []string{"records,read," + strconv.Itoa(read) + "\n", "records,rejected,0\n"} {
		if !strings.Contains(report, want) {
			t.Errorf("load_report.csv lacks %q:\n%s", strings.TrimSpace(want), report)
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "rejected_records.csv")); err == nil && len(b) > 0 {
		t.Errorf("rejected_records.csv is not empty:\n%s", b)
	}
}
