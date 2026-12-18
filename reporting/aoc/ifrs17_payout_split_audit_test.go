package aoc

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// rolledPayoutChain closes the payout fixture with one ten-year certain
// life annuity (P01, issued 2022) on 2026-01-31, rolls the in-force three
// months with the program's own roll, appends more (in-force rows in the
// rolled file's columns) and closes 2026-04-30. It gives P01's cohort at
// the first close, the second close and the cohort of a record on a close.
func rolledPayoutChain(t *testing.T, more string) (orig string, second *period.Period, cohortOf func(*period.Period, string) string) {
	t.Helper()
	c := newCSMChain(t, true, func(t *testing.T, dir string) {
		t.Helper()
		path := filepath.Join(dir, "inforce", "spia.csv")
		rows, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		header, _, _ := strings.Cut(string(rows), "\n")
		const policy = "P01,SPIA_L,M,60,2022-01-02,1,61200.00,life,300.00,monthly,payout,10"
		if err := os.WriteFile(path, []byte(header+",certain_years\n"+policy+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		layout := filepath.Join(dir, "..", "inforce", "spia_layout.yaml")
		raw, err := os.ReadFile(layout)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(layout, append(raw, []byte("  certain_years: {column: certain_years}\n")...), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	first := c.close(t, csmClose{date: "2026-01-31"})
	cohortOf = func(p *period.Period, id string) string {
		t.Helper()
		for unit, block := range units(t, p) {
			if slices.Contains(block["spia"], id) {
				return unit
			}
		}
		t.Fatalf("no assignment for %s on %s", id, p.Date)
		return ""
	}
	orig = cohortOf(first, "P01")
	out := t.TempDir()
	if err := runner.RollSnapshot(runner.Options{
		Projection: c.model.Projection, Financials: "none", Nonforfeiture: "none", Workers: 1,
	}, 3, out); err != nil {
		t.Fatal(err)
	}
	rolled := filepath.Join(out, "rolled", "spia")
	second = c.close(t, csmClose{date: "2026-04-30", edit: func(t *testing.T, dir string) {
		t.Helper()
		for from, to := range map[string]string{
			"inforce_t3.csv":         filepath.Join(dir, "inforce", "spia.csv"),
			"inforce_t3_layout.yaml": filepath.Join(dir, "..", "inforce", "spia_layout.yaml"),
		} {
			body, err := os.ReadFile(filepath.Join(rolled, from))
			if err != nil {
				t.Fatal(err)
			}
			if from == "inforce_t3.csv" {
				body = append(body, more...)
			}
			if err := os.WriteFile(to, body, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}})
	return orig, second, cohortOf
}

func TestAuditIFRS17RolledPayoutStateKeepsCohort(t *testing.T) {
	orig, second, cohortOf := rolledPayoutChain(t, "")

	// The issued contract started in 2022. The ten-year guarantee still
	// pays after death, so part of the model point rolls into a deceased
	// state. That state does not represent another issued contract. It has
	// the same assigned cohort and zero newly recognized cash flows or loss.
	// IFRS 17 paragraphs 24 and 28 prohibit reassessing group composition.
	if live, certain := cohortOf(second, "P01"), cohortOf(second, "P01.c"); live != orig || certain != orig {
		t.Fatalf("rolled states assigned to %s and %s; both must remain in %s", live, certain, orig)
	}
}

// TestIFRS17RolledPayoutLookalikeIsNew: contracts issued in the period whose
// ids only look like roll states of a carried contract are recognized as
// new, not put in that contract's cohort: a single life named like a joint
// annuity's state (P01.b), and a deceased state's look-alike issued in
// another year than the contract (P01.c.c).
func TestIFRS17RolledPayoutLookalikeIsNew(t *testing.T) {
	const more = "P01.b,SPIA_L,M,62,2026-03-01,1,50000,life,250.00,monthly,payout,10,\n" +
		"P01.c.c,SPIA_L,F,64,2026-03-01,1,48000,life,240.00,monthly,payout,10,deceased\n"
	orig, second, cohortOf := rolledPayoutChain(t, more)
	if live, certain := cohortOf(second, "P01"), cohortOf(second, "P01.c"); live != orig || certain != orig {
		t.Fatalf("rolled states assigned to %s and %s; both must remain in %s", live, certain, orig)
	}
	for _, id := range []string{"P01.b", "P01.c.c"} {
		if got := cohortOf(second, id); got == orig || !strings.Contains(got, "/2026/") {
			t.Errorf("new contract %s assigned to %s; want a 2026 cohort of its own, not %s", id, got, orig)
		}
	}
}
