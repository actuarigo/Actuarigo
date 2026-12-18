package projection

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// IV1c, source A1: a record whose attribute value is not in the layout's
// values: list is rejected as a bad in-force field is, with the reason naming
// the attribute, the value and the allowed values; a layout with no values:
// reads the same records as before (rop "maybe" and a schedule of
// "0.999|invalid" included).
func TestInforceAttributeValues(t *testing.T) {
	dir := t.TempDir()
	layoutText := func(rop, sched string) string {
		return `name: life
file: {type: delimited, header: true}
fields:
  id: {column: id}
  plan_code: {column: plan_code}
  sex: {column: sex}
  issue_age: {column: issue_age}
  issue_date: {column: issue_date}
  face: {column: face}
  policy_count: {value: 1}
  premium_mode: {value: annual}
  pay_years: {value: 20}
attributes:
  rop_flag: {column: rop` + rop + `}
  graded_schedule: {column: graded_pcts` + sched + `}
`
	}
	load := func(name, text string) *InforceLayout {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		l, err := LoadInforceLayout(p)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	csv := "id,plan_code,sex,issue_age,issue_date,face,rop,graded_pcts\n" +
		"1,P,M,60,2025-01-01,1000,N,0.30|0.70\n" +
		"2,P,M,60,2025-01-01,1000,maybe,0.30|0.70\n" +
		"3,P,M,60,2025-01-01,1000,N,0.999|invalid\n" +
		"4,P,M,60,2025-01-01,1000,,\n"
	read := func(l *InforceLayout) (ids []string, reasons []string) {
		ir, err := NewInforceReader(strings.NewReader(csv), l)
		if err != nil {
			t.Fatal(err)
		}
		ir.Reject = func(r Rejection) { reasons = append(reasons, r.Reason) }
		for {
			mp, err := ir.Next()
			if err == io.EOF {
				return ids, reasons
			}
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, mp.ID)
		}
	}

	ids, reasons := read(load("plain.yaml", layoutText("", "")))
	if strings.Join(ids, ",") != "1,2,3,4" || len(reasons) != 0 {
		t.Errorf("no values: records %v rejected %v", ids, reasons)
	}
	ids, reasons = read(load("closed.yaml", layoutText(", values: [Y, N]", `, values: ["0.30|0.70", "0.50"]`)))
	want := []string{`rop_flag "maybe" must be Y or N`, `graded_schedule "0.999|invalid" must be 0.30|0.70 or 0.50`}
	if strings.Join(ids, ",") != "1,4" || len(reasons) != 2 {
		t.Fatalf("with values: records %v rejected %v", ids, reasons)
	}
	for i, w := range want {
		if !strings.Contains(reasons[i], w) {
			t.Errorf("rejection %d: %q, want it to say %q", i, reasons[i], w)
		}
	}
}
