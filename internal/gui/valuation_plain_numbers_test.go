package gui

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// A number saved from a valuation's page is written as a plain decimal,
// never in exponent form (3e+07, which the YAML reader takes as text when
// it has no decimal point), and reads back as the number typed: the
// modified ECR at 9,999,999, 10,000,000, 30,000,000 (the starter's) and
// 1.5e12, and a tiny cost of capital rate.
func TestValuationSavesPlainNumbers(t *testing.T) {
	for _, want := range []float64{9_999_999, 10_000_000, 30_000_000, 1.5e12} {
		t.Run(strconv.FormatFloat(want, 'f', -1, 64), func(t *testing.T) {
			s, dir := carriedBlankClose(t)
			page := reportingOK(t, s, "POST", "/api/valuation?name=both", map[string]any{
				"members": map[string]any{"setting:ecr": map[string]any{"reinsurer_a": want}}})
			file := filepath.Join(dir, "reporting", "both.yaml")
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			text := string(raw)
			plain := strconv.FormatFloat(want, 'f', -1, 64)
			if strings.Contains(text, "e+") || !strings.Contains(text, "reinsurer_a: "+plain) {
				t.Fatalf("the modified ECR %s is not written as a plain number:\n%s", plain, text)
			}
			checkECRClose(t, dir, page, map[string]any{"reinsurer_a": want, "company_b": 3000.0})
			// Read again from the page, as a reload does.
			again := reportingOK(t, s, "GET", "/api/valuation?name=both", nil)
			if m := valuationMembers(valuationRowOf(again, "setting:ecr")); valuationNum(m["reinsurer_a"]["value"]) != want {
				t.Fatalf("the page reads back %v, want %v", m["reinsurer_a"]["value"], want)
			}
		})
	}
}

// The cost of capital rate, a standing setting, is written plain too.
func TestValuationSavesPlainRate(t *testing.T) {
	s, dir := carriedBlankClose(t)
	reportingOK(t, s, "POST", "/api/valuation?name=both", map[string]any{"values": map[string]any{"setting:coc_rate": 0.0000001}})
	raw, err := os.ReadFile(filepath.Join(dir, "reporting", "both.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if text := string(raw); strings.Contains(text, "e-0") || !strings.Contains(text, "coc_rate: 0.0000001") {
		t.Fatalf("the cost of capital rate is not written as a plain number:\n%s", text)
	}
	setup, err := reporting.LoadSetup(filepath.Join(dir, "reporting", "both.yaml"), "both")
	if err != nil {
		t.Fatal(err)
	}
	if got := valuationNum(setup.Settings["ebs"]["coc_rate"]); got != 0.0000001 {
		t.Fatalf("the engine reads the cost of capital rate %v", setup.Settings["ebs"]["coc_rate"])
	}
}

// A modified ECR typed by hand in exponent form with no decimal point
// (3e+07, which the YAML reader leaves as text) is read as the number: the
// page shows 30,000,000 and the close's settings read it as a number.
func TestValuationReadsExponentTyped(t *testing.T) {
	s, dir := carriedBlankClose(t)
	file := filepath.Join(dir, "reporting", "both.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	typed := strings.Replace(string(raw), "reinsurer_a: 5000", "reinsurer_a: 3e+07", 1)
	if typed == string(raw) {
		t.Fatal("the fixture has no modified ECR of 5000 to replace")
	}
	if err := os.WriteFile(file, []byte(typed), 0o644); err != nil {
		t.Fatal(err)
	}
	page := reportingOK(t, s, "GET", "/api/valuation?name=both", nil)
	if m := valuationMembers(valuationRowOf(page, "setting:ecr")); valuationNum(m["reinsurer_a"]["value"]) != 30_000_000 {
		t.Fatalf("the page reads a typed 3e+07 as %#v", m["reinsurer_a"]["value"])
	}
	// A save of another entity's value leaves a valid file.
	reportingOK(t, s, "POST", "/api/valuation?name=both", map[string]any{"members": map[string]any{"setting:ecr": map[string]any{"company_b": 4000}}})
}

// The save's writer (patchLeaves) writes every number plain whatever holds
// it: a member map, a list, and the VM-20 option pricing entry, a struct
// behind a pointer (valuation_place_options.go).
func TestPatchLeavesPlainNumbers(t *testing.T) {
	small, vol := 0.00005, 0.0000001
	raw := []byte("format_version: 1\nsettings:\n  ebs:\n    coc_rate: 0.06\n")
	next, err := patchLeaves(raw, map[string]any{
		"settings": map[string]any{"ebs": map[string]any{
			"coc_rate": 0.00001,
			"ecr":      wholeValue{map[string]any{"entities": map[string]any{"a": 30_000_000.0, "b": 1.5e12}}},
			"list":     wholeValue{[]any{1e7, 2e-6}},
			"pricing":  wholeValue{&reporting.OptionPricing{RiskFree: &small, Indices: map[string]reporting.IndexOptionRates{"SP500": {Volatility: &vol}}}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	text := string(next)
	for _, want := range []string{"coc_rate: 0.00001", "a: 30000000", "b: 1500000000000", "10000000", "0.000002", "risk_free: 0.00005", "volatility: 0.0000001"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "e+") || strings.Contains(text, "e-") {
		t.Errorf("a number in exponent form:\n%s", text)
	}
}
