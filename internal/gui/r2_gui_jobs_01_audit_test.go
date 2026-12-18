//go:build audit

package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The rate-table check counts records a line's keep_records leaves out.
// The run never builds or checks those rows, so a row missing only for
// left-out records is no miss in a run.
func TestAuditRateTableCheckKeepRecords(t *testing.T) {
	short := "plan_code,Channel,policy_year,rate\nT20,bank,1,0.05\nT20,direct,1,0.04\nT30,bank,1,0.03\nT2065,bank,1,0.02\n"
	s := rateTableModel(t, map[string]string{"short.csv": short})
	proj := filepath.Join(filepath.Dir(s.prefs.RunFile), "projection.yaml")
	raw, err := os.ReadFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	// The attributes line uses every row but plan T65's.
	text := strings.Replace(string(raw), "    assumptions: a.yaml\n  - name: no_file",
		"    assumptions: a.yaml\n    keep_records:\n      - {field: plan_code, not_in: [T65]}\n  - name: no_file", 1)
	if err := os.WriteFile(proj, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	c := postRateTableCheck(t, s, rateTableCheckReq{Line: "attributes", Key: "lapse.rates_table", File: "short.csv"})
	t.Logf("checked %v records %d missing %d combos %+v errors %v", c.Checked, c.Records, c.Missing, c.Combos, c.Errors)
	if c.Records != 6 || c.Missing != 0 {
		t.Errorf("the run reads 6 records (T65's 2 left out) and every one finds its row; the check says %d records, %d without a row", c.Records, c.Missing)
	}
}
