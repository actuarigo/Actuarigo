package gui

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The commonest mode is annual (11 versus 10). Annualizing before
// averaging gives (11×1,200 + 10×100×12)/21 = 1,200 per year, not the
// modal average (11×1,200 + 10×100)/21 = 676.19.
func TestAuditRecentCellsMixedModes(t *testing.T) {
	dir := t.TempDir()
	hdr := "id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium"
	csv := hdr + "\n" +
		"A,WL,M,45,2026-03-01,100000,11,annual,20,1200\n" +
		"M,WL,M,46,2026-04-01,100000,10,monthly,20,100\n"
	p := filepath.Join(dir, "mp.csv")
	os.WriteFile(p, []byte(csv), 0o644)
	var fields []string
	for _, c := range strings.Split(hdr, ",") {
		fields = append(fields, "  "+c+": {column: "+c+"}")
	}
	lp := filepath.Join(dir, "x.yaml")
	os.WriteFile(lp, []byte("name: x\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n"+strings.Join(fields, "\n")+"\n"), 0o644)
	s := summarize(disk, p, lp, "whole_life")
	if s.Error != "" || s.issued == nil {
		t.Fatal(s.Error)
	}
	out := recentResp{Size: "annual_premium", Common: map[string]string{}}
	recentIssuesOf(&out, s.issued, "whole_life", nil, 24, time.Time{}, time.Time{}, []string{"plan_code", "issue_age:10"})
	if len(out.Rows) != 1 || len(out.Groups) != 1 || out.Groups[0].Policies != 21 || out.Groups[0].Premium != 25200 {
		t.Fatalf("want one cell for 21 policies and 25,200 annual premium, got %+v", out)
	}
	t.Logf("columns %v", out.Columns)
	for i, r := range out.Rows {
		g := out.Groups[i]
		t.Logf("row %v; group policies %v annualized premium %v", r, g.Policies, g.Premium)
		col := func(n string) string {
			for j, c := range out.Columns {
				if c == n {
					return r[j]
				}
			}
			return ""
		}
		modal, _ := strconv.ParseFloat(col("modal_premium"), 64)
		ppy := map[string]float64{"annual": 1, "semiannual": 2, "quarterly": 4, "monthly": 12, "single": 1}[col("premium_mode")]
		cell, want := modal*ppy, g.Premium/g.Policies
		if d := cell - want; d > 0.01 || d < -0.01 {
			t.Errorf("the cell pays %.2f a year per policy (%s %s); the group's policies pay %.2f", cell, col("premium_mode"), col("modal_premium"), want)
		}
	}
}
