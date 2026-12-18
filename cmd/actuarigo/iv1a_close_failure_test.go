package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/period"
)

// thinSliceMarket rewrites the thin slice's market snapshot with one value
// replaced (old by new, once), and returns the file.
func thinSliceMarket(t *testing.T, old, new string) string {
	t.Helper()
	file := filepath.Join("testdata", "reporting", "thin_slice", "reporting", "market.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), old) {
		t.Fatalf("%s has no %q", file, old)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(raw), old, new, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

// thinSliceClose makes the thin slice's 2026-01-31 close on its market
// file and runs it: the run's output, its error and the requirements file
// read back.
func thinSliceClose(t *testing.T, market string) (string, error, []period.RequirementEntry) {
	t.Helper()
	R := filepath.Join("testdata", "reporting", "thin_slice")
	flags := []string{"-model", filepath.Join(R, "projection.yaml"), "-date", "2026-01-31"}
	var out bytes.Buffer
	if err := periodCommand(append([]string{"new"}, append(flags, "-input", "market="+market)...), &out); err != nil {
		t.Fatalf("new: %v\n%s", err, out.String())
	}
	out.Reset()
	err := periodCommand(append([]string{"run"}, flags...), &out)
	raw, rerr := os.ReadFile(filepath.Join(R, "reporting", "periods", "2026-01-31.tmp", period.RequirementsFile))
	if rerr != nil {
		t.Fatal(rerr)
	}
	entries, derr := period.DecodeRequirementEntries(raw)
	if derr != nil {
		t.Fatal(derr)
	}
	return out.String(), err, entries
}

// category is the entries of one category whose text says what.
func category(entries []period.RequirementEntry, cat, what string) []string {
	var out []string
	for _, e := range entries {
		if e.Category == cat && strings.Contains(e.Text, what) {
			out = append(out, e.Text)
		}
	}
	return out
}

// Source row 7 (IV1a): a standard approach curve's 12-month spot of -1 in
// the close's market file is a present input refused: the steps reading
// it fail with the loader's message, under failed in requirements.yaml,
// and it is no open requirement.
func TestIV1aRefusedMarketFails(t *testing.T) {
	thinSliceCopy(t)
	market := thinSliceMarket(t, "      12m: 0.034999999999999996\n", "      12m: -1\n")
	out, err, entries := thinSliceClose(t, market)
	const refusal = "ebs_sa: 12m rate = -1 must be greater than -1"
	// The command fails, after its report: the last lines name the close
	// and the count, then the first failure's message.
	var failed *period.CloseFailed
	if !errors.As(err, &failed) {
		t.Fatalf("run did not fail: %v\n%s", err, out)
	}
	const want = "The close for 2026-01-31 did not complete: 13 calculations failed.\n" +
		"testdata/reporting/thin_slice/reporting/market.yaml: curves[1] ebs_sa: 12m rate = -1 must be greater than -1"
	if err.Error() != want || strings.Contains(err.Error(), ".tmp/work") || strings.Contains(err.Error(), "scenario set") {
		t.Errorf("the failure's words:\n%s\nwant\n%s", err.Error(), want)
	}
	if !strings.Contains(out, "node(s) failed or skipped") || !strings.Contains(out, "  failed: ") {
		t.Errorf("the report is not printed first:\n%s", out)
	}
	if got := category(entries, "failed", refusal); len(got) == 0 {
		t.Errorf("the refusal is not under failed: %+v\n%s", entries, out)
	}
	if got := category(entries, "open", ""); len(got) != 0 {
		t.Errorf("open requirements on a refused input: %v", got)
	}
}

// Source test 3's shape (IV1a): a blank, the cost of capital rate left
// out of the thin slice's valuation, is an open requirement: the close
// exits 0, as before, with nothing failed.
func TestIV1aBlankStaysOpen(t *testing.T) {
	thinSliceCopy(t)
	setup := filepath.Join("testdata", "reporting", "thin_slice", "reporting", "setup.yaml")
	raw, err := os.ReadFile(setup)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "  coc_rate: 0.06\n") {
		t.Fatal("the thin slice gives no coc_rate")
	}
	if err := os.WriteFile(setup, []byte(strings.Replace(string(raw), "  coc_rate: 0.06\n", "", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err, entries := thinSliceClose(t, filepath.Join("testdata", "reporting", "thin_slice", "reporting", "market.yaml"))
	if err != nil {
		t.Fatalf("a blank failed the close: %v\n%s", err, out)
	}
	if len(category(entries, "open", "coc_rate is not set")) == 0 || len(category(entries, "failed", "")) != 0 {
		t.Errorf("the blank is not an open requirement only: %+v", entries)
	}
}
