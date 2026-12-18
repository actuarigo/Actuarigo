//go:build starter

package projection

import (
	"io"
	"strings"
	"testing"
)

// IV1c, source A1, on the shipped starter's life layout: a preneed record
// whose rop is "maybe" or whose graded_pcts is "0.999|invalid" is rejected
// with the reason naming the attribute, the value and the allowed values;
// the starter's own values are read.
func TestStarterLifeLayoutRejectsUnknownAttributeValues(t *testing.T) {
	l, err := LoadInforceLayout("../examples/starter/model/config/inforce/life_layout.yaml")
	if err != nil {
		t.Fatal(err)
	}
	head := "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort\n"
	csv := head +
		"P1,SP,M,85,2009-01-01,10500,0.02,1,single,1,10815.00,Y,2,0.03,Y,0.30|0.70,,,standard,nonsmoker,2009\n" +
		"P2,SP,M,85,2009-01-01,10500,0.02,1,single,1,10815.00,maybe,2,0.03,Y,0.30|0.70,,,standard,nonsmoker,2009\n" +
		"P3,SP,M,85,2009-01-01,10500,0.02,1,single,1,10815.00,N,2,0.03,Y,0.999|invalid,,,standard,nonsmoker,2009\n" +
		"P4,SP,M,85,2009-01-01,10500,0.02,1,single,1,10815.00,N,,,N,,,,standard,nonsmoker,2009\n"
	ir, err := NewInforceReader(strings.NewReader(csv), l)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.SetProduct(ProductPreneed); err != nil {
		t.Fatal(err)
	}
	var ids, reasons []string
	ir.Reject = func(r Rejection) { reasons = append(reasons, r.Reason) }
	for {
		mp, err := ir.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, mp.ID)
	}
	if strings.Join(ids, ",") != "P1,P4" || len(reasons) != 2 {
		t.Fatalf("records %v rejected %v", ids, reasons)
	}
	for i, w := range []string{
		`rop_flag "maybe" must be Y or N`,
		`graded_schedule "0.999|invalid" must be 0.10|0.30, 0.10/0.30, 0.30|0.70, 0.25|0.50|0.75, 0.25/0.50/0.75, 0.35|0.75 or 0.50`,
	} {
		if !strings.Contains(reasons[i], w) {
			t.Errorf("rejection %d: %q, want it to say %q", i, reasons[i], w)
		}
	}
}
