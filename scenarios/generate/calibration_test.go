package generate

import (
	"bufio"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// TestAIRGCalibration compares the AIRG's statistics over 10,000 scenarios
// with the same statistics from the Academy's workbook
// (testdata/generate/airg_reference_stats.csv, to be produced from
// the public workbook): interest rate percentiles within 15 bp at month 12,
// widening linearly to 40 bp at month 360; wealth ratio percentiles within
// 3%. The random streams differ (rng.go), so only the distributions are
// compared.
func TestAIRGCalibration(t *testing.T) {
	ref := readReference(t, td+"airg_reference_stats.csv")
	if ref == nil {
		t.Skip("FAILING: testdata/generate/airg_reference_stats.csv is a placeholder; a 10,000-scenario run of the Academy's workbook is awaited")
	}
	if testing.Short() {
		t.Skip("10,000 scenarios: not in -short")
	}
	c := load(t, "airg.yaml")
	c.Scenarios = 10_000
	g, p, err := Describe(c, Options{})
	if err != nil {
		t.Fatal(err)
	}
	st := newStats(p)
	var mu sync.Mutex
	var wg sync.WaitGroup
	jobs := make(chan int)
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := newBuf(p)
			for k := range jobs {
				if err := g.Generate(k, b); err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				st.add(b)
				mu.Unlock()
			}
		}()
	}
	for k := 1; k <= c.Scenarios; k++ {
		jobs <- k
	}
	close(jobs)
	wg.Wait()
	path := t.TempDir() + "/stats.csv"
	if err := st.write(path); err != nil {
		t.Fatal(err)
	}
	got := readReference(t, path)
	for key, want := range ref {
		v, m, stat := key[0], key[1], key[2]
		x, ok := got[key]
		if !ok {
			t.Errorf("%s month %s %s: not in the generated statistics", v, m, stat)
			continue
		}
		month, _ := strconv.Atoi(m)
		if strings.HasPrefix(v, "ust_") {
			tol := 0.0015 + (0.0040-0.0015)*float64(month-12)/(360-12)
			if math.Abs(x-want) > tol {
				t.Errorf("%s month %d %s = %.4f, the workbook's %.4f (±%.4f)", v, month, stat, x, want, tol)
			}
		} else if math.Abs(x/want-1) > 0.03 {
			t.Errorf("%s month %d %s = %.4f, the workbook's %.4f (±3%%)", v, month, stat, x, want)
		}
	}
}

// readReference reads a statistics CSV keyed by variable, month and
// statistic; nil for the placeholder.
func readReference(t *testing.T, path string) map[[3]string]float64 {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := map[[3]string]float64{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "# PLACEHOLDER") {
			return nil
		}
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, "variable,") || line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) != 4 {
			t.Fatalf("%s: %q is not variable,month,statistic,value", path, line)
		}
		v, err := strconv.ParseFloat(parts[3], 64)
		if err != nil {
			t.Fatalf("%s: %q: %v", path, line, err)
		}
		out[[3]string{parts[0], parts[1], parts[2]}] = v
	}
	return out
}
