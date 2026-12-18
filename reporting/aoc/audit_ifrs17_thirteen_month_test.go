package aoc

import (
	"context"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/period"
)

func TestAuditIFRS17ThirteenMonthClose(t *testing.T) {
	// A gap in reporting dates does not add a new valuation dependency.
	// For a payout cohort with no premium after issue, expected period premium
	// is 0 for each of the 13 months, so actual 0 minus expected 0 must give
	// no premium experience. The projections supply the other expected flows.
	c := newCSMChain(t, true, nil)
	prior := c.close(t, csmClose{date: csmD1})
	// The prior close keeps month 13's expected amounts: $17,859.81 of
	// claims and $178.65 of maintenance expenses over the cohorts (audit
	// row 13's independent projections; no premium, so the expenses are
	// the maintenance).
	results := filepath.Join(prior.Dir, period.ResultsFolder)
	for part, want := range map[string]float64{"claims": 17859.81, "expenses": 178.65} {
		files, err := filepath.Glob(filepath.Join(results, rungraph.FileName("ifrs17/fcf_locked/unit=")+"*"+rungraph.FileName("/"+part)+".scalars.yaml"))
		if err != nil || len(files) == 0 {
			t.Fatalf("the prior close's %s paths: %v %v", part, files, err)
		}
		got := 0.0
		for _, f := range files {
			name := strings.TrimSuffix(filepath.Base(f), ".scalars.yaml")
			id := strings.NewReplacer("__", "/", "-", "=").Replace(name)
			o, err := rungraph.ReadScalars(results, id)
			if err != nil {
				t.Fatal(err)
			}
			if len(o.MonthlyPath) <= 13 {
				t.Fatalf("%s keeps %d months, want at least 13", id, len(o.MonthlyPath)-1)
			}
			got += o.MonthlyPath[13]
		}
		if math.Round(got*100) != math.Round(want*100) {
			t.Errorf("the prior close's month 13 expected %s: %.2f, want %.2f", part, got, want)
		}
	}
	const next = "2027-02-28"
	setValuationDate(t, c.dir, next)
	p, err := c.f.New(c.model, next, csmD1)
	if err != nil {
		t.Fatal(err)
	}
	r, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Open) != 0 || len(r.Failed) != 0 {
		t.Fatalf("13-month payout close should be signable: open=%v, failed=%v", r.Open, r.Failed)
	}
	if err := p.Sign("Audit"); err != nil {
		t.Fatal(err)
	}
	for _, row := range csvRows(t, filepath.Join(p.Dir, "ifrs17_cohorts.csv")) {
		if x := num(t, row["premium_experience"]); !csmNear(x, 0) {
			t.Errorf("premium experience: %.2f, want 0.00", x)
		}
	}
}
