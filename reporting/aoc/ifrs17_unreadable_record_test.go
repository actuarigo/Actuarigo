package aoc

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// TestIFRS17UnreadableRecordLeftOut: one in-force record the reader rejects
// (the payout case's P02 with an unknown sex) is left out of an IFRS 17
// close, counted and named in the close's information, and the close goes
// on: nothing fails, nothing is open, and the close signs. At a first
// close the
// other records are in their cohorts and P02 in none; at a later close
// (P02 read at the prior close, in a cohort) the analysis of change's new
// business rung passes the row over, and P02 keeps its carried cohort, so
// it is not recognized again once it reads. A basis other than IFRS 17
// keeps the rejected-records hole (TestRejectedRecords in
// reporting/compile).
func TestIFRS17UnreadableRecordLeftOut(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	corrupt := func(t *testing.T, dir string) {
		replaceIn(t, filepath.Join(dir, "inforce", "spia.csv"), "P02,SPIA_L,F,", "P02,SPIA_L,X,")
	}
	t.Run("first close", func(t *testing.T) {
		c := newCSMChain(t, true, corrupt)
		p := leftOutClose(t, c, csmD1, "")
		in := payoutRecords(t, filepath.Join(c.dir, "inforce", "spia.csv"))
		grouped := map[string]bool{}
		for _, ids := range units(t, p) {
			for _, id := range ids["spia"] {
				grouped[id] = true
			}
		}
		if grouped["P02"] {
			t.Error("P02 is in a cohort")
		}
		for id := range in {
			if id != "P02" && !grouped[id] {
				t.Errorf("%s is in no cohort", id)
			}
		}
	})
	t.Run("later close", func(t *testing.T) {
		c := newCSMChain(t, true, nil)
		first := c.close(t, csmClose{date: csmD1})
		was := cohortOf(units(t, first), "P02")
		if was == "" {
			t.Fatal("P02 is in no cohort at the first close")
		}
		corrupt(t, c.dir)
		p := leftOutClose(t, c, csmD2, csmD1)
		if now := cohortOf(units(t, p), "P02"); now != was {
			t.Errorf("P02's cohort at the later close is %q, at the first %q: it keeps its carried cohort", now, was)
		}
	})
}

// cohortOf is the cohort of a spia record in a close's groups, "" for none.
func cohortOf(us map[string]map[string][]string, id string) string {
	for u, lines := range us {
		if slices.Contains(lines["spia"], id) {
			return u
		}
	}
	return ""
}

// leftOutClose runs the close at date after prior ("" for none) on the
// chain's model, whose P02 the reader rejects: nothing fails or is open,
// the information says the record left out in the app's words (no
// internal name), and the close signs.
func leftOutClose(t *testing.T, c *csmChain, date, prior string) *period.Period {
	t.Helper()
	setValuationDate(t, c.dir, date)
	p, err := c.f.New(c.model, date, prior)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range res.Report.Nodes {
		if n.State == rungraph.Failed {
			t.Errorf("failed %s: %s", n.ID, n.Error)
		}
	}
	if len(res.Open) > 0 || len(res.Failed) > 0 {
		t.Fatalf("%s: the close does not go on: open %v, failed %v", date, res.Open, res.Failed)
	}
	raw, err := os.ReadFile(filepath.Join(p.Dir, period.RequirementsFile))
	if err != nil {
		t.Fatal(err)
	}
	var rf struct {
		Information []string `yaml:"information"`
	}
	if err := yaml.Unmarshal(raw, &rf); err != nil {
		t.Fatal(err)
	}
	want := compile.RejectedLeftOutText(string(projection.ProductSPIA), 1, `P02: sex: unknown sex "X"`)
	if !slices.Contains(rf.Information, want) {
		t.Errorf("%s: the close's information does not say the record left out (%q):\n%s", date, want, strings.Join(rf.Information, "\n"))
	}
	if !strings.Contains(want, "payout annuity record") {
		t.Errorf("the left-out line does not say the product in its words: %s", want)
	}
	for _, line := range rf.Information {
		for _, internal := range []string{"ifrs17/", "unit rules", "ifrs17_groups", "rejected="} {
			if strings.Contains(line, internal) {
				t.Errorf("%s: the close's information names %q: %s", date, internal, line)
			}
		}
	}
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatalf("%s: sign: %v", date, err)
	}
	return p
}
