package aoc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
)

func TestAuditIFRS17ZeroActualPremiumsWithNewContracts(t *testing.T) {
	// April has positive fallback premiums on the newly issued payout
	// records, but the explicit April ledger amount is zero. The share
	// allocated to any cohort is max(0,min(proportional amount,0)) = 0.
	// In particular, older single-premium payout cohorts received zero,
	// not a negative premium canceling new contracts' fallback amounts.
	c := newCSMChain(t, true, nil)
	c.close(t, csmClose{date: csmD1})
	p := c.close(t, csmClose{date: csmD2, edit: func(t *testing.T, dir string) {
		inforce := filepath.Join(dir, "inforce", "spia.csv")
		body, err := os.ReadFile(inforce)
		if err != nil {
			t.Fatal(err)
		}
		raw := string(body)
		first := strings.Split(raw, "\n")[1]
		first = strings.Replace(first, "P01,", "P37,", 1)
		first = strings.Replace(first, "2026-01-02", "2026-04-02", 1)
		write(t, inforce, strings.TrimRight(raw, "\n")+"\n"+first+"\n")
		write(t, filepath.Join(dir, "actuals", "2026-04-30.csv"),
			"line,cohort,item,amount\nspia,,premiums,0.00\nspia,,claims,53350.00\nspia,,expenses,540.00\n")
	}})
	rows := csvRows(t, filepath.Join(p.Dir, compile.IFRS17ReconciliationFile))
	n := 0
	for _, r := range rows {
		if r["level"] != compile.IFRS17LevelCohort || !strings.HasPrefix(r["product"], "Payout annuity") || r["coverage"] != compile.IFRS17CoverageIssue || r["table"] != compile.IFRS17Reconcile100 || r["row"] != compile.RowPremiums {
			continue
		}
		n++
		if got := num(t, r["lrc_excluding_loss_component"]); !zeroItem(got) {
			t.Errorf("signed payout cohort %s %s premiums %.2f, want 0.00", r["issue_year"], r["profitability"], got)
		}
	}
	if n == 0 {
		t.Fatal("no payout premium rows in the signed reconciliation")
	}
}
