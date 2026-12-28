//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

type policyOutput struct {
	monthly, summary [][]string
}

// Like lineRun, but run the actual one-line GUI projection (including UL).
func (e *env) projectSaved(line string) map[string]policyOutput {
	t := e.t
	t.Helper()
	out := t.TempDir()
	err := runner.Run(context.Background(), runner.Options{Projection: filepath.Join(e.td, "e2e_projection.yaml"), Nonforfeiture: "none", Financials: "none", Out: out, Detail: "all", PolicySummary: true, Workers: 2, Batch: 100})
	if err != nil {
		t.Fatal(err)
	}
	result := map[string]policyOutput{}
	for _, id := range []string{"A", "B"} {
		detail, summary := policyFiles(filepath.Join(out, line), id)
		rows, err := csv.NewReader(bytes.NewReader(detail)).ReadAll()
		if err != nil || len(rows) != 61 {
			t.Fatalf("%s monthly detail (%d rows): %v", id, len(rows), err)
		}
		totals, err := csv.NewReader(strings.NewReader(summary)).ReadAll()
		if err != nil || len(totals) != 2 {
			t.Fatalf("%s summary (%d rows): %v", id, len(totals), err)
		}
		// The runner records the absolute path of the frozen mortality table.
		// Retain its full model-relative path across independent copies.
		if j := slices.Index(totals[0], "mortality_table"); j >= 0 {
			totals[1][j] = strings.TrimPrefix(totals[1][j], filepath.Dir(e.td)+string(filepath.Separator))
		}
		result[id] = policyOutput{rows, totals}
	}
	return result
}

// Exact equality at the runner's CSV precision (zero additional tolerance).
// Walk months first, then columns in output order, then the policy summary.
func firstPolicyDiff(id, field, source string, got, want policyOutput) string {
	for i, pair := range [][2][][]string{{got.monthly, want.monthly}, {got.summary, want.summary}} {
		a, b := pair[0], pair[1]
		for j := 0; j < max(len(a[0]), len(b[0])); j++ {
			if j >= min(len(a[0]), len(b[0])) || a[0][j] != b[0][j] {
				return fmt.Sprintf("policy=%s field=%s source=%s month=header column=%d headers differ", id, field, source, j+1)
			}
		}
		for m := 1; m < max(len(a), len(b)); m++ {
			month := strconv.Itoa(m)
			if i == 1 {
				month = "summary"
			}
			if m >= min(len(a), len(b)) {
				return fmt.Sprintf("policy=%s field=%s source=%s month=%s column=%s row missing", id, field, source, month, b[0][0])
			}
			for j, v := range b[m] {
				if a[m][j] != v {
					return fmt.Sprintf("policy=%s field=%s source=%s month=%s column=%s got=%s want=%s", id, field, source, month, b[0][j], a[m][j], v)
				}
			}
		}
	}
	return ""
}

func checkExhaustion(t *testing.T, held, lost policyOutput) {
	t.Helper()
	rows := held.monthly
	col := func(key string) int {
		j := slices.Index(rows[0], key)
		if j < 0 {
			t.Fatalf("missing %s", key)
		}
		return j
	}
	cost, zero := col("guarantee_cost"), col("guaranteed_zero_av_inforce")
	av, holding := col("account_value_eom"), col("holding_guarantee")
	for m, row := range rows[1:] {
		n, err := strconv.ParseFloat(row[zero], 64)
		charge, err2 := strconv.ParseFloat(row[cost], 64)
		balance, err3 := strconv.ParseFloat(row[av], 64)
		other, err4 := strconv.ParseFloat(lost.monthly[m+1][zero], 64)
		if err == nil && err2 == nil && err3 == nil && err4 == nil && n > 0 && charge > 0 && balance == 0 && other == 0 && row[holding] == "spec" {
			t.Logf("month %d: %g held at zero account value, guarantee cost %g", m+1, n, charge)
			return
		}
	}
	t.Fatal("no cost of keeping exhausted policies in force under the lower specified premium")
}
