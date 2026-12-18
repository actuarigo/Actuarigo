//go:build audit

package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// The av_strategies named check against the engine's own check
// (FIATerms.fillAccountValue): the engine takes an account_value of 0 as
// "take the strategy values' sum" and allows 0.01 of difference; the page
// flags anything over 0.005, a 0 included.
func TestAuditAVStrategiesCheck(t *testing.T) {
	dir := t.TempDir()
	hdr := "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,strategies,strategy_values"
	csv := hdr + "\n" +
		"ZERO,FIA7,F,58,2024-03-15,1,single,1,100000.00,0,SP500_CAP|FIXED,60000.00|44500.00\n" +
		"NEAR,FIA7,F,58,2024-03-15,1,single,1,100000.00,104500.000,SP500_CAP|FIXED,60000.004|44500.004\n"
	p := filepath.Join(dir, "mp.csv")
	os.WriteFile(p, []byte(csv), 0o644)
	fields := []string{}
	for _, c := range strings.Split(hdr, ",") {
		fields = append(fields, "  "+c+": {column: "+c+"}")
	}
	lp := filepath.Join(dir, "x.yaml")
	os.WriteFile(lp, []byte("name: x\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n"+strings.Join(fields, "\n")+"\n"), 0o644)
	l, err := projection.LoadInforceLayout(lp)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(p)
	defer f.Close()
	mps, err := projection.ReadInforce(f, l, "fia")
	if err != nil {
		t.Fatal(err)
	}
	for _, mp := range mps {
		t.Logf("engine accepts %s, account value %.3f", mp.ID, mp.AccountValue.Value)
	}
	s := summarize(disk, p, lp, "fia")
	t.Logf("summary records %d rejected %d err %q", s.Records, s.Rejected, s.Error)
	for _, k := range s.Checks {
		t.Logf("check %s ok=%v count=%d %q", k.ID, k.OK, k.Count, k.Text)
		if k.ID == "av_strategies" && len(mps) == 2 && !k.OK {
			t.Errorf("the engine accepts both rows; the page says %q", k.Text)
		}
	}
}
