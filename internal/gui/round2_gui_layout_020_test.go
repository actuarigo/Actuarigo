package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// A blank line after a heading does not count toward skipped CSV records.
func TestAuditWizardSkipBlankLine(t *testing.T) {
	const data = "Extract as of 2026-09-30\n\n" +
		"P001,M,65,2020-01-15,10000\n" +
		"P002,F,70,2019-03-01,20000\n" +
		"P003,M,60,2021-06-30,30000\n"
	for _, tc := range []struct {
		name, data string
		skip       int
	}{
		{"heading and blank", data, 1},
		{"BOM on initial blank CRLF line", "\ufeff\r\n" + strings.ReplaceAll(data, "\n", "\r\n"), 1},
		{"only one initial BOM consumed", "\ufeff\ufeff\r\n" + strings.ReplaceAll(data, "\n", "\r\n"), 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkWizardSkipBlankLine(t, tc.data, tc.skip)
		})
	}
}

func checkWizardSkipBlankLine(t *testing.T, data string, skip int) {
	t.Helper()
	sample := filepath.Join(t.TempDir(), "x.csv")
	if err := os.WriteFile(sample, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	s := sniff(disk, sniffReq{Path: sample})
	if len(s.Rows) != 3 {
		t.Fatalf("sample rows = %v, want three from P001", s.Rows)
	}
	t.Logf("sniff: %s %q skip %d header %v, %d records, first row %v", s.FileType, s.Delimiter, s.SkipRows, s.Header, s.Records, s.Rows[0])
	no := false
	st := &layoutState{Name: "x", File: fileState{Type: "delimited", Delimiter: s.Delimiter, Header: &no, SkipRows: s.SkipRows}, Fields: map[string]*specState{}, Attributes: map[string]*specState{}}
	for k, p := range map[string]int{"id": 1, "sex": 2, "issue_age": 3, "issue_date": 4, "face": 5} {
		st.Fields[k] = &specState{Position: ptr(p)}
	}
	for k, v := range map[string]string{"policy_count": "1", "premium_mode": "single", "pay_years": "1", "modal_premium": "5000"} {
		v := v
		st.Fields[k] = &specState{Value: &v}
	}
	raw := renderLayout(st, sample, nil, time.Now())
	out := previewLayout(disk, projection.InforceCatalog(), raw, sample, "", st)
	t.Logf("preview: read %d accepted %d errors %v, face total %v", out.Read, out.Accepted, out.Errors, out.Totals["face"])
	if s.SkipRows != skip || s.Records != 3 || s.Rows[0][0] != "P001" {
		t.Fatalf("guess skipped %d records and saw %d starting with %v, want %d skipped and 3 starting with P001", s.SkipRows, s.Records, s.Rows[0], skip)
	}
	if out.Accepted != s.Records {
		t.Errorf("the sniff shows %d records from %v; the layout it guessed reads %d", s.Records, s.Rows[0], out.Accepted)
	}
	parsed, err := projection.ParseInforceLayout(raw, "layout.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if cols := fileColumns(disk, sample, parsed); len(cols) != 5 {
		t.Errorf("attached file has %d columns, want 5", len(cols))
	}
	// The fixture has three policies with unit counts. The block face is
	// 1 × 10,000 + 1 × 20,000 + 1 × 30,000 = 60,000.
	if out.Totals["face"] != 60000 {
		t.Errorf("face total = %v, want 60000", out.Totals["face"])
	}
}
