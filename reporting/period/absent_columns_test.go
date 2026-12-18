package period

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A close that reads an in-force file lacking columns its format names
// records each in its own run_log.txt, once, in the projection run's
// words: read from the column headed with the input's own name, or blank.
// A re-run (its lines served from the store) records them again.
func TestCloseRunLogAbsentColumns(t *testing.T) {
	m, setup := fixture(t, testPlan)
	dir := filepath.Dir(m.Projection)
	lay := filepath.Join(dir, "inforce", "layout.yaml")
	raw, err := os.ReadFile(lay)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(raw), "smoker:          {column: smoker}", "smoker:          {column: SMK_Q4}", 1)
	if edited == string(raw) {
		t.Fatal("not the format the test knows")
	}
	os.WriteFile(lay, []byte(edited), 0o644)
	csv := filepath.Join(dir, "inforce", "term.csv")
	body, _ := os.ReadFile(csv)
	head, rest, _ := strings.Cut(string(body), "\n")
	os.WriteFile(csv, []byte(strings.Replace(head, ",uw_class,", ",UWC,", 1)+"\n"+rest), 0o644)
	f := open(t, setup, m)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	for run := 1; run <= 2; run++ {
		if _, err := p.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		log, err := os.ReadFile(filepath.Join(p.Dir, RunLogFile))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"note        term: the in-force file has no column \"SMK_Q4\" (Smoker status): read from its column \"smoker\"\n",
			"warning     term: the in-force file has no column \"uw_class\" (Underwriting class): read blank\n",
		} {
			if n := strings.Count(string(log), want); n != 1 {
				t.Errorf("run %d: %q in run_log.txt %d times, want once:\n%s", run, want, n, log)
			}
		}
	}
}
