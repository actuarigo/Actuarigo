package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A curve's table edited in place on its table page is checked by the
// server as a picked table is, before the page writes it: a rate typed as
// a percent is refused in the row's words, naming the table, and nothing
// is written; a table that can be the curve is not refused.
func TestValuationCurveCheck(t *testing.T) {
	s, dir := valuationServer(t, false)
	rf := filepath.Join(dir, "reporting", "ebs", "curves", "2026-01-31", "risk_free.csv")
	writeCurve(t, rf, "1y,0.03", "5y,0.035", "10y,0.04")
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:sba_curve": rf}})
	text, _ := os.ReadFile(rf)
	check := func(path string, rows ...[]string) string {
		t.Helper()
		r := reportingOK(t, s, "POST", "/api/valuation/curve-check?name=ebs", map[string]any{"input": "setting:sba_curve", "path": path, "header": []string{"tenor", "rate"}, "rows": rows})
		return r["problem"].(string)
	}
	want := "Risk-free curve: a rate of 3 in this table looks like a percent; rates are decimals, 0.03 for 3% (risk_free.csv)."
	if got := check(rf, []string{"1y", "3"}, []string{"5y", "0.035"}, []string{"10y", "0.04"}); got != want {
		t.Fatalf("a percent typed: %q\nwant %q", got, want)
	}
	if got := check(rf, []string{"1y", "0.031"}, []string{"5y", "0.035"}, []string{"10y", "0.04"}); got != "" {
		t.Fatalf("a curve's rates: %q", got)
	}
	if raw, _ := os.ReadFile(rf); !bytes.Equal(raw, text) {
		t.Fatalf("the check wrote the table:\n%s", raw)
	}
	// A new table (no file yet) is checked the same way, under its name.
	fresh := filepath.Join(filepath.Dir(rf), "risk_free_2.csv")
	if got := check(fresh, []string{"1y", "4"}); !strings.HasSuffix(got, "(risk_free_2.csv).") {
		t.Fatalf("a new table: %q", got)
	}
	if _, err := os.Stat(fresh); err == nil {
		t.Fatal("the check wrote a new table")
	}
}
