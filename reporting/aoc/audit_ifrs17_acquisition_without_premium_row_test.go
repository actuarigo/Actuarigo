package aoc

import (
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
)

func TestAuditIFRS17FirstCloseAcquisitionWithoutPremiumRow(t *testing.T) {
	// All payout contracts are recognized at the first close. The file
	// supplies 76,550.40 of acquisition cash; the premiums can independently
	// be taken from the in-force records (3,107,520.00). Applying the stated
	// premium-share allocation across all cohorts: sum_i 76,550.40 *
	// paid_i / 3,107,520.00 = 76,550.40. A blank premium row should not erase
	// this known acquisition cost or add it back to pre-close cash inflow.
	c := newCSMChain(t, true, nil)
	p := c.close(t, csmClose{date: csmD1, edit: func(t *testing.T, dir string) {
		write(t, filepath.Join(dir, "actuals", "2026-01-31.csv"),
			"line,cohort,item,amount\nspia,,acquisition,76550.40\n")
	}})
	rows := csvRows(t, filepath.Join(p.Dir, compile.IFRS17ReconciliationFile))
	for _, r := range rows {
		if r["level"] == compile.IFRS17LevelBlock && r["coverage"] == compile.IFRS17CoverageIssue && r["table"] == compile.IFRS17Reconcile100 && r["row"] == compile.RowAcqPaid {
			got := -num(t, r["lrc_excluding_loss_component"])
			if !csmNear(got, 76550.40) {
				t.Errorf("signed acquisition paid: %.2f, want 76550.40", got)
			}
			return
		}
	}
	t.Fatal("missing block acquisition cash row")
}
