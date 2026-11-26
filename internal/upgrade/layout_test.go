package upgrade

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// SPEC_39: an in-force layout giving payment_timing its deprecated values
// (arrears, advance) as a constant, a blank's value or the values a code
// table maps to is rewritten to immediate and due, every other line kept:
// the codes the file holds, comments, the other fields. The rewritten
// layout reads the same records as the old one, and a current layout is
// left as it is.
func TestUpgradeLayoutPaymentTiming(t *testing.T) {
	old := `# a layout
name: "SPIA admin extract"
file:
  type: delimited
  delimiter: ","
  header: true
fields:
  id: {column: id}
  sex: {column: sex}
  issue_age: {column: issue_age}
  issue_date: {column: issue_date, date_format: YYYY-MM-DD}
  policy_count: {column: policy_count}
  modal_premium: {column: single_premium}
  face: {value: 0}
  premium_mode: {value: single}
  pay_years: {value: 1}
  annuity_form: {column: annuity_form}
  annuity_payment: {column: annuity_payment}
  annuity_frequency: {column: annuity_frequency}
  payment_timing: {column: timing, values: {A: "advance", arrears: Arrears}, blank: arrears}   # the admin's codes
`
	want := strings.Replace(old, `values: {A: "advance", arrears: Arrears}, blank: arrears}`, `values: {A: "due", arrears: immediate}, blank: immediate}`, 1)
	if Kind([]byte(old)) != KindLayout {
		t.Fatalf("kind %q, want %q", Kind([]byte(old)), KindLayout)
	}
	out, made, err := Text([]byte(old), KindLayout)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != want {
		t.Fatalf("upgraded layout:\n%s\nwant:\n%s", out, want)
	}
	if !slices.Equal(made, []string{"fields.payment_timing: advance -> due", "fields.payment_timing: Arrears -> immediate", "fields.payment_timing: arrears -> immediate"}) {
		t.Fatalf("made %q", made)
	}
	if again, made, err := Text(out, KindLayout); err != nil || !bytes.Equal(again, out) || len(made) != 0 {
		t.Fatalf("a current layout changed (%q, %v)", made, err)
	}
	// A constant, written one key a line.
	block := "file:\n  type: delimited\n  header: true\nfields:\n  payment_timing:\n    value: advance\n"
	if out, _, err := Text([]byte(block), KindLayout); err != nil || string(out) != strings.Replace(block, "advance", "due", 1) {
		t.Fatalf("block layout:\n%s (%v)", out, err)
	}

	// Both layouts read the same records.
	dir := t.TempDir()
	csv := "id,sex,issue_age,issue_date,policy_count,single_premium,annuity_form,annuity_payment,annuity_frequency,timing\n" +
		"P1,M,65,2020-01-01,1,100000,life,500,monthly,A\nP2,F,70,2021-06-15,2,90000,life,400,monthly,arrears\nP3,F,70,2021-06-15,2,90000,life,400,monthly,\n"
	read := func(layout string) []projection.ModelPoint {
		lp, dp := filepath.Join(dir, "layout.yaml"), filepath.Join(dir, "inforce.csv")
		if err := os.WriteFile(lp, []byte(layout), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dp, []byte(csv), 0o644); err != nil {
			t.Fatal(err)
		}
		l, err := projection.LoadInforceLayout(lp)
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(dp)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		mps, err := projection.ReadInforce(f, l, projection.ProductSPIA)
		if err != nil {
			t.Fatal(err)
		}
		return mps
	}
	a, b := read(old), read(want)
	if len(a) != 3 || a[0].Annuity.Timing != projection.PaymentDue || a[1].Annuity.Timing != projection.PaymentImmediate || a[2].Annuity.Timing != projection.PaymentImmediate {
		t.Fatalf("old layout read %+v", a)
	}
	for i := range a {
		if a[i].Annuity != b[i].Annuity {
			t.Errorf("%s: old layout %+v, upgraded %+v", a[i].ID, a[i].Annuity, b[i].Annuity)
		}
	}
}
