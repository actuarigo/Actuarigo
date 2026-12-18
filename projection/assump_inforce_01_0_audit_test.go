package projection

import (
	"io"
	"strings"
	"testing"
)

func auditReadUTF8R2(t *testing.T, layoutYAML, data string) ([]ModelPoint, error) {
	t.Helper()
	l, err := ParseInforceLayout([]byte(layoutYAML), "audit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ir, err := NewInforceReader(strings.NewReader(data), l)
	if err != nil {
		t.Fatal(err)
	}
	var out []ModelPoint
	for {
		mp, err := ir.Next()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		out = append(out, mp)
	}
}

// A multibyte character in an unmapped column does not shift the face.
func TestAuditFixedWidthFaceUTF8(t *testing.T) {
	const lay = `name: fw
file: {type: fixed_width}
fields:
  id: {start: 1, length: 4}
  sex: {start: 5, length: 1}
  issue_age: {start: 6, length: 2}
  issue_date: {start: 8, length: 10}
  face: {start: 28, length: 7}
  policy_count: {value: 1}
  premium_mode: {value: single}
  pay_years: {value: 1}
  modal_premium: {value: 5000}
`
	// columns: id 1-4, sex 5, age 6-7, issue date 8-17, funeral home
	// 18-27 (not read), face 28-34
	data := "P001M652020-01-15Sunset    0010000\n" +
		"P002M652020-01-15Peñasco   0010000\n"
	mps, err := auditReadUTF8R2(t, lay, data)
	if err != nil {
		t.Fatal(err)
	}
	if len(mps) != 2 {
		t.Fatalf("read %d policies, want 2", len(mps))
	}
	for _, mp := range mps {
		if mp.Face != 10000 {
			t.Errorf("%s face %v, want 10000 (characters 28-34 hold 0010000)", mp.ID, mp.Face)
		}
	}
	// Each policy has a count of one and 0010000 = 10,000 of face, so
	// the block face is 1 × 10,000 + 1 × 10,000 = 20,000.
	if got := mps[0].Face*mps[0].PolicyCount + mps[1].Face*mps[1].PolicyCount; got != 20000 {
		t.Errorf("block face = %v, want 20000", got)
	}
}
