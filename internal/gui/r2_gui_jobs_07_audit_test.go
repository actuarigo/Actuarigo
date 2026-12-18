//go:build audit

package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// The in-force summary's GLWB named checks read glwb_withdrawals_started
// as started only when the cell is exactly "Y"; the engine's reader
// (fieldReader.yesNo) takes Y, YES, TRUE and 1, any case. A file writing
// "Yes" for a policy that has started withdrawing, with no
// minimum_cash_value, is projected as withdrawing; the page says the start
// age is "given where they have not" and the minimum cash value "Present
// for every withdrawing policy".
func TestAuditGLWBChecksSwitchSpelling(t *testing.T) {
	dir := t.TempDir()
	csv := "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,cohort,glwb_benefit_base,glwb_withdrawals_started,glwb_start_age\n" +
		"STARTED_F70,SPDA5,F,65,2019-09-01,20,single,1,75000.00,92600.00,,test,105000.00,Yes,68\n"
	p := filepath.Join(dir, "mp.csv")
	os.WriteFile(p, []byte(csv), 0o644)
	fields := []string{}
	for _, c := range strings.Split(strings.SplitN(csv, "\n", 2)[0], ",") {
		fields = append(fields, "  "+c+": {column: "+c+"}")
	}
	lay := "name: x\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n" + strings.Join(fields, "\n") + "\n"
	lp := filepath.Join(dir, "x.yaml")
	os.WriteFile(lp, []byte(lay), 0o644)
	l, err := projection.LoadInforceLayout(lp)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(p)
	defer f.Close()
	mps, err := projection.ReadInforce(f, l, "fda")
	if err != nil {
		t.Fatal(err)
	}
	started := mps[0].AccountValue.GLWB.WithdrawalsStarted
	s := summarize(disk, p, lp, "fda")
	if s.Error != "" {
		t.Fatal(s.Error)
	}
	for _, k := range s.Checks {
		t.Logf("engine started=%v; check %s ok=%v count=%d %q", started, k.ID, k.OK, k.Count, k.Text)
		if started && k.ID == "glwb_mcv" && k.OK {
			t.Errorf("the engine projects the policy as withdrawing with no minimum_cash_value; the page says %q", k.Text)
		}
		if started && k.ID == "glwb_start_age" && !k.OK {
			t.Errorf("the start age is given on a started policy; the page says %q", k.Text)
		}
	}
}
