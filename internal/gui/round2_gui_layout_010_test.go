package gui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

func auditFW01() *layoutState {
	st := &layoutState{Name: "fw", File: fileState{Type: "fixed_width"}, Fields: map[string]*specState{}, Attributes: map[string]*specState{}}
	sp := func(s, l int) *specState { return &specState{Start: ptr(s), Length: ptr(l)} }
	st.Fields["id"] = sp(1, 4)
	st.Fields["sex"] = sp(5, 1)
	st.Fields["issue_age"] = sp(6, 2)
	st.Fields["issue_date"] = sp(8, 10)
	st.Fields["face"] = sp(28, 7)
	for k, v := range map[string]string{"policy_count": "1", "premium_mode": "single", "pay_years": "1", "modal_premium": "5000"} {
		v := v
		st.Fields[k] = &specState{Value: &v}
	}
	st.Attributes["state"] = sp(35, 2)
	return st
}

// The wizard's character breaks cut the same fields in the sample and
// in the preview that uses the engine reader.
func TestAuditWizardFixedWidthUTF8(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "fw.txt")
	// id 1-4, sex 5, age 6-7, date 8-17, funeral home 18-27, face 28-34, state 35-36
	data := "P001M652020-01-15Sunset    0010000TX\n" +
		"P002M652020-01-15Peñasco   0010000TX\n"
	if err := os.WriteFile(sample, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	// The breaks the page sends when the user clicks between the characters
	// it shows (0-based characters where columns after the first start).
	s := sniff(disk, sniffReq{Path: sample, Type: "fixed_width", Breaks: []int{4, 5, 7, 17, 27, 34}})
	if s.Width != 36 || len(s.Rows) != 2 {
		t.Fatalf("sniff: width %d, %d rows, want 36 characters and 2 rows", s.Width, len(s.Rows))
	}
	for i, r := range s.Rows {
		t.Logf("sniff row %d: face column %q, state column %q", i+1, r[5], r[6])
	}
	raw := renderLayout(auditFW01(), sample, nil, time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC))
	t.Logf("layout written:\n%s", raw)
	out := previewLayout(disk, projection.InforceCatalog(), raw, sample, "", auditFW01())
	for i, r := range out.Rows {
		t.Logf("preview row %d: face %s state %s", i+1, r["face"], r["state"])
	}
	if s.Rows[1][5] != "0010000" || s.Rows[1][6] != "TX" {
		t.Errorf("sniff: row 2 face %q and state %q, want 0010000 and TX", s.Rows[1][5], s.Rows[1][6])
	}
	if len(out.Rows) != 2 || out.Rows[1]["face"] != "0010000" || out.Rows[1]["state"] != "TX" {
		t.Errorf("preview: want two rows and row 2 face 0010000 and state TX, got %v", out.Rows)
	}
}

func TestFixedWidthWizardDropsOnlyOneBOM(t *testing.T) {
	sample := filepath.Join(t.TempDir(), "fw.txt")
	// After the byte-order mark, the next U+FEFF is field data, not a
	// second byte-order mark. The ID still occupies four characters.
	data := "\ufeff\ufeff001M652020-01-15Pe𐐀asco   0010000TX\r\n"
	if err := os.WriteFile(sample, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	s := sniff(disk, sniffReq{Path: sample, Type: "fixed_width", Breaks: []int{4, 5, 7, 17, 27, 34}})
	if s.Width != 36 || len(s.Rows) != 1 || s.Rows[0][0] != "\ufeff001" || s.Rows[0][5] != "0010000" {
		t.Fatalf("fixed-width sniff width %d and rows %q", s.Width, s.Rows)
	}
	st := auditFW01()
	out := previewLayout(disk, projection.InforceCatalog(), renderLayout(st, sample, nil, time.Now()), sample, "", st)
	if len(out.Errors) != 0 || len(out.Rows) != 1 || out.Rows[0]["id"] != "\ufeff001" || out.Totals["face"] != 10000 {
		t.Fatalf("fixed-width preview: errors %v, rows %v and totals %v", out.Errors, out.Rows, out.Totals)
	}
}
