//go:build audit

package gui

import (
	"os"
	"path/filepath"
	"testing"
)

func auditFW05() *layoutState {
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

// gui-layout-01 (BOM): the engine drops a BOM at the start of a fixed-width
// file; the sniff does not, so its first row is cut three bytes off.
func TestAuditWizardFixedWidthBOM(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "fw.txt")
	data := "\ufeffP001M652020-01-15Sunset    0010000TX\n" +
		"P002M652020-01-15Dawn      0020000TX\n"
	if err := os.WriteFile(sample, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	s := sniff(disk, sniffReq{Path: sample, Type: "fixed_width", Breaks: []int{4, 5, 7, 17, 27, 34}})
	for i, r := range s.Rows {
		t.Logf("sniff row %d: id %q date %q", i+1, r[0], r[3])
	}
	t.Logf("date column formats: %v", s.Columns[3].Dates)
	if len(s.Columns[3].Dates) == 0 {
		t.Errorf("sniff: no date format reads the issue date column (row 1 cut 3 bytes off: %q)", s.Rows[0][3])
	}
}
