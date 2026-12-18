package reporting

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// IV1b: the VM-20 NPR starting rates are checked where the valuation file
// is read, before any basis is generated, naming the entered band. The
// bounds are 0 and 0.20 (the US statutory basis's own bound on a rate).
func TestNPRSeedRatesRange(t *testing.T) {
	dir := t.TempDir()
	load := func(le10 string) error {
		t.Helper()
		path := filepath.Join(dir, "valuation.yaml")
		body := "format_version: 1\nbasis: us_stat\nus_stat:\n  vm20:\n    npr_rates:\n      series: moodys.csv\n      seed: {year: 2020, le10: " + le10 + ", 10to20: 0.035, gt20: 0.0325}\n"
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := LoadSetup(path, "v")
		return err
	}
	for _, ok := range []string{"0.035", "0", "0.2", "0.0001"} {
		if err := load(ok); err != nil {
			t.Errorf("le10 %s: %v", ok, err)
		}
	}
	for _, tc := range []struct{ value, want string }{
		{"-1.2", "us_stat.vm20.npr_rates.seed.le10 = -1.2 is outside [0, 0.2]"},
		{"-0.25", "us_stat.vm20.npr_rates.seed.le10 = -0.25 is outside [0, 0.2]"},
		{"0.25", "us_stat.vm20.npr_rates.seed.le10 = 0.25 is outside [0, 0.2]"},
		{"-0.0001", "us_stat.vm20.npr_rates.seed.le10 = -0.0001 is outside [0, 0.2]"},
		{"0.2001", "us_stat.vm20.npr_rates.seed.le10 = 0.2001 is outside [0, 0.2]"},
	} {
		err := load(tc.value)
		if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "valuation.yaml") {
			t.Errorf("le10 %s: %v, want the file and %q", tc.value, err, tc.want)
		}
	}
	// The other two bands name themselves.
	path := filepath.Join(dir, "valuation.yaml")
	body := "format_version: 1\nbasis: us_stat\nus_stat:\n  vm20:\n    npr_rates:\n      series: moodys.csv\n      seed: {year: 2020, le10: 0.035, 10to20: -0.25, gt20: 0.5}\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadSetup(path, "v")
	for _, want := range []string{"seed.10to20 = -0.25 is outside [0, 0.2]", "seed.gt20 = 0.5 is outside [0, 0.2]"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %q", err, want)
		}
	}
}
