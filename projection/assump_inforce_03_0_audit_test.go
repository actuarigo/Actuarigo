package projection

import (
	"reflect"
	"strings"
	"testing"
)

func checkOptionalBlank(t *testing.T, layoutYAML, header, blank, explicit, invalid string, product string) {
	t.Helper()
	layout := parseLayout(t, layoutYAML)
	withBlank, err := ReadInforce(strings.NewReader(header+blank), layout, product)
	if err != nil {
		t.Fatal(err)
	}
	withDefault, err := ReadInforce(strings.NewReader(header+explicit), layout, product)
	if err != nil {
		t.Fatal(err)
	}
	if len(withBlank) != 1 || !reflect.DeepEqual(withBlank, withDefault) {
		t.Fatalf("blank cell differs from the explicit default: blank %+v, explicit %+v", withBlank, withDefault)
	}
	if _, err := ReadInforce(strings.NewReader(header+invalid), layout, product); err == nil {
		t.Fatal("a nonblank cell with an invalid value must still be refused")
	}
}

// rop and graded are switches whose help says "Blank: N": a mapped column
// with a blank cell.
func TestAuditBlankSwitch(t *testing.T) {
	const lay = `name: d
file: {type: delimited, header: true}
fields:
  id: {column: id}
  sex: {column: sex}
  issue_age: {column: age}
  issue_date: {column: date}
  face: {column: face}
  rop: {column: rop}
  graded: {column: graded}
  policy_count: {value: 1}
  premium_mode: {value: single}
  pay_years: {value: 1}
  modal_premium: {value: 5000}
`
	checkOptionalBlank(t, lay, "id,sex,age,date,face,rop,graded\n",
		"A,M,65,2020-01-15,1000,,\n", "A,M,65,2020-01-15,1000,N,N\n", "A,M,65,2020-01-15,1000,NA,N\n", ProductWholeLife)
}

// face_growth's help says "Blank: 0": a mapped column with a blank cell.
func TestAuditBlankFaceGrowth(t *testing.T) {
	const lay = `name: d
file: {type: delimited, header: true}
fields:
  id: {column: id}
  sex: {column: sex}
  issue_age: {column: age}
  issue_date: {column: date}
  face: {column: face}
  face_growth: {column: g}
  policy_count: {value: 1}
  premium_mode: {value: single}
  pay_years: {value: 1}
  modal_premium: {value: 5000}
`
	checkOptionalBlank(t, lay, "id,sex,age,date,face,g\n",
		"A,M,65,2020-01-15,1000,\n", "A,M,65,2020-01-15,1000,0\n", "A,M,65,2020-01-15,1000,NaN\n", ProductPreneed)
}

// A three-year term refund with blank interest is the same as zero interest.
func TestAuditBlankROPInterest(t *testing.T) {
	const lay = `name: d
file: {type: delimited, header: true}
fields:
  id: {column: id}
  sex: {column: sex}
  issue_age: {column: age}
  issue_date: {column: date}
  face: {column: face}
  rop: {column: rop}
  rop_years: {column: ry}
  rop_interest: {column: ri}
  coverage_years: {value: 3}
  policy_count: {value: 1}
  premium_mode: {value: single}
  pay_years: {value: 1}
  modal_premium: {value: 5000}
`
	checkOptionalBlank(t, lay, "id,sex,age,date,face,rop,ry,ri\n",
		"A,M,65,2020-01-15,1000,Y,3,\n", "A,M,65,2020-01-15,1000,Y,3,0\n", "A,M,65,2020-01-15,1000,Y,3,NaN\n", ProductTerm)
}
