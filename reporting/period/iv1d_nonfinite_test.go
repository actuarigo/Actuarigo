package period

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// IV1d with IV1a: a close whose projection produces a value that is not a
// finite number (a term record's policy_count of 1e308, as rows 15 and 17
// of IV_source_minus_one.md in a us_stat close) fails, with the record's message as a failed
// calculation, not an open requirement.
func TestIV1dNonFiniteCloseFails(t *testing.T) {
	m, dir := twoEntities(t)
	shortened(t, dir)
	inforce := filepath.Join(dir, "inforce", "a_term.csv")
	rows := strings.Split(readText(t, inforce), "\n")
	cols := strings.Split(rows[0], ",")
	cells := strings.Split(rows[1], ",")
	for i, c := range cols {
		if c == "policy_count" {
			cells[i] = "1e308"
		}
	}
	rows[1] = strings.Join(cells, ",")
	write(t, inforce, strings.Join(rows, "\n"))
	p, err := folderOf(t, m, "a_stat").New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if _, ok := run.Failure("2026-01-31").(*CloseFailed); !ok {
		t.Fatalf("the close did not fail: failed %v, open %v", run.Failed, run.Open)
	}
	const want = "lcf/a_term/scenario=0/scope=7e6bd1c58764: record L20_M40_2015, month 1 (2026-02): death_benefits = +Inf is not a finite number; the record's in-force values include policy_count = 1e+308"
	if !strings.Contains(strings.Join(run.Failed, "\n"), want) {
		t.Errorf("failed:\n%s\nwant one holding\n%s", strings.Join(run.Failed, "\n"), want)
	}
	for _, s := range run.Open {
		if strings.Contains(s, "not a finite number") {
			t.Errorf("open on a non-finite result: %s", s)
		}
	}
}
