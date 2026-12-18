package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditGeneratorOutputReplacesOtherConfig(t *testing.T) {
	s, _, _ := runServer(t)
	dir := t.TempDir()
	second := filepath.Join(dir, "x_interest.yaml")
	for _, tc := range []struct{ name, output string }{
		{"x_interest.yaml", "x_interest_interest.yaml"},
		{"x.yaml", "x_interest.yaml"},
	} {
		r := apiSaveDoc(t, s, docReq{Kind: docGenerator, Path: filepath.Join(dir, tc.name), New: true, Values: map[string]any{
			"generator": "forward", "months": 24, "valuation_date": "2026-01-31",
			"starting_curve.rates.type": "par", "starting_curve.rates.compounding": "semiannual",
			"starting_curve.values": map[string]any{"1y": 0.04, "5y": 0.042, "10y": 0.045, "30y": 0.05},
			"forward.shifts":        []float64{0}, "output.interest": tc.output,
		}})
		if r["saved"] != true {
			t.Fatalf("save %s: %v", tc.name, r)
		}
	}
	before, err := os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "x.yaml")
	var dry map[string]any
	decodeJSON(t, s.call("POST", "/api/generate", map[string]any{"path": path, "dry": true}).Body.Bytes(), &dry)
	if dry["ok"] != true {
		t.Fatalf("checking the plan should not refuse an occupied output: %v", dry)
	}
	var result map[string]any
	decodeJSON(t, s.call("POST", "/api/generate", map[string]any{"path": path}).Body.Bytes(), &result)
	if result["ok"] == true {
		result = waitGenerated(t, s)
	}
	if got := strings.Join(anyStrings(result["errors"]), " "); !strings.Contains(got, "x_interest.yaml is already in use") {
		t.Errorf("generation should name the occupied output, got %v", result)
	}
	after, err := os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("x_interest.yaml was replaced with generated scenarios; first line now %q", strings.SplitN(string(after), "\n", 2)[0])
	}
	if _, err := os.Stat(filepath.Join(dir, "x_interest.csv")); !os.IsNotExist(err) {
		t.Errorf("a refused generation wrote the paired CSV: %v", err)
	}
}
