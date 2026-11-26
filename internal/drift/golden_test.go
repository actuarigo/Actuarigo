package drift

import (
	"flag"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/xlsx"
)

var update = flag.Bool("update", false, "regenerate testdata/golden/expected from this build (only when numbers are meant to move)")

// The golden subset: the golden inputs (every product, every feature-table
// block on somewhere; projection.TestGoldenCoversFeatureTable asserts it)
// run in-process, every CSV compared with testdata/golden/expected. Byte
// for byte under amd64; elsewhere numbers at a relative 1e-12 (FMA fusion),
// or 1e-12 of the largest number in their CSV column or statement sheet
// (comparison.scaled, dumpDiff).
// Recorded (SPEC_G1) on go1.27.2, go.mod's toolchain, under amd64 with
// math.Exp's FMA path off (TestMain's withoutFMA), so they hold on every
// amd64 CPU, with or without FMA (Rosetta has none).
//
// Regenerate with go test ./internal/drift -run Golden -update, under amd64
// (GOARCH=amd64 on Apple silicon), only when numbers are meant to move, and
// say so in the PR.
func TestGolden(t *testing.T) {
	got := goldenOutputs(t)
	dumps, err := workbookDumps(got)
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.RemoveAll(expectedDir); err != nil {
			t.Fatal(err)
		}
		if err := copyTree(got, expectedDir); err != nil {
			t.Fatal(err)
		}
		if err := removeNotKept(expectedDir); err != nil {
			t.Fatal(err)
		}
		for f, d := range dumps {
			if err := os.WriteFile(filepath.Join(expectedDir, filepath.FromSlash(f)), []byte(d), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		t.Logf("regenerated %s", expectedDir)
		return
	}
	tol := 0.0
	if !exact {
		tol = relTol
	}
	for _, r := range goldenRuns {
		d, err := treeDiff(filepath.Join(expectedDir, r.name), filepath.Join(got, r.name), comparison{tol: tol, skip: notKept, scaled: true})
		if err != nil {
			t.Fatal(err)
		}
		if d == "" {
			continue
		}
		keep, err := os.MkdirTemp("", "actuarigo-golden-actual-")
		if err != nil {
			t.Fatal(err)
		}
		if err := copyTree(got, keep); err != nil {
			t.Fatal(err)
		}
		t.Errorf("golden run %s differs from %s (the actual outputs are in %s; if the numbers are meant to move, regenerate with go test ./internal/drift -run Golden -update):\n%s",
			r.name, filepath.Join(expectedDir, r.name), keep, d)
	}
	// The statements workbooks, as their cell dumps.
	want, err := expectedDumps()
	if err != nil {
		t.Fatal(err)
	}
	for f := range want {
		if _, ok := dumps[f]; !ok {
			t.Errorf("%s: expected, not written", f)
		}
	}
	for f, d := range dumps {
		w, ok := want[f]
		if !ok {
			t.Errorf("%s: written, not expected (regenerate with go test ./internal/drift -run Golden -update if it is meant to be)", f)
			continue
		}
		if diff := dumpDiff(w, d, tol); diff != "" {
			t.Errorf("%s differs from %s (if the numbers are meant to move, regenerate with go test ./internal/drift -run Golden -update):\n%s",
				f, filepath.Join(expectedDir, filepath.FromSlash(f)), diff)
		}
	}
}

// dumpRuns are the golden runs whose statements workbooks are kept, as
// their cell dumps (financial_statements.dump.txt beside the workbook):
// readable where the zip's bytes are not. The par run writes no statements.
var dumpRuns = []string{"main", "par", "alm"}

// dumpName is a workbook's dump's file name.
const dumpName = "financial_statements.dump.txt"

// workbookDumps are the cell dumps of the dumpRuns' workbooks under dir, by
// the dump's path relative to dir.
func workbookDumps(dir string) (map[string]string, error) {
	out := map[string]string{}
	for _, r := range dumpRuns {
		err := filepath.WalkDir(filepath.Join(dir, r), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || d.Name() != "financial_statements.xlsx" {
				return err
			}
			c, err := xlsx.ReadFile(p)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(dir, filepath.Join(filepath.Dir(p), dumpName))
			out[filepath.ToSlash(rel)] = c.Dump()
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// expectedDumps are the dumps kept in expected/, by path.
func expectedDumps() (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(expectedDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != dumpName {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(expectedDir, p)
		out[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	return out, err
}

// dumpDiff compares two dumps line by line, numbers within a relative tol
// (0: text), and reports the first three differing lines. Off amd64 a
// value may also differ by tol times the largest amount on its sheet in
// want (sheetScales): a statement's totals and balances are sums and
// differences of its lines, so a fused multiply-add's rounding in a line
// is left in a total near 0 (-1.4e-9 against -4.7e-10) or in a difference
// of large amounts at that size, not at the total's own (SPEC_G1).
func dumpDiff(want, got string, tol float64) string {
	a, b := strings.Split(want, "\n"), strings.Split(got, "\n")
	scales := sheetScales(a)
	var diffs []string
	for i := 0; i < max(len(a), len(b)) && len(diffs) < 3; i++ {
		x, y := "", ""
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x == y || dumpLineEqual(x, y, tol, scales) {
			continue
		}
		diffs = append(diffs, fmt.Sprintf("  line %d expected: %s\n  line %d written:  %s", i+1, x, i+1, y))
	}
	return strings.Join(diffs, "\n")
}

// dumpLine splits a dump line ("sheet!cell = value | formula | style")
// into its sheet, its head (sheet!cell), value and tail (formula | style).
func dumpLine(s string) (sheet, head, value, tail string) {
	h, rest, _ := strings.Cut(s, " = ")
	v, t, _ := strings.Cut(rest, " | ")
	sh, _, _ := strings.Cut(h, "!")
	return sh, h, v, t
}

// sheetScales is the largest absolute number on each sheet of a dump's
// lines.
func sheetScales(lines []string) map[string]float64 {
	scales := map[string]float64{}
	for _, l := range lines {
		sheet, _, v, _ := dumpLine(l)
		if x, err := strconv.ParseFloat(v, 64); err == nil && !math.IsInf(x, 0) {
			scales[sheet] = max(scales[sheet], math.Abs(x))
		}
	}
	return scales
}

// dumpLineEqual compares two dump lines with their values as numbers
// within a relative tol, or tol times their sheet's scale.
func dumpLineEqual(x, y string, tol float64, scales map[string]float64) bool {
	if tol == 0 {
		return false
	}
	sheet, hx, vx, tx := dumpLine(x)
	_, hy, vy, ty := dumpLine(y)
	if hx != hy || tx != ty {
		return false
	}
	if cellEqual(vx, vy, tol) {
		return true
	}
	a, err1 := strconv.ParseFloat(vx, 64)
	b, err2 := strconv.ParseFloat(vy, 64)
	return err1 == nil && err2 == nil && math.Abs(a-b) <= tol*scales[sheet]
}

// notKept are the files the runs write that expected/ leaves out, being
// exact re-statements of files it keeps: the monthly statements, whose
// annual statements (kept) are their sums by calendar year and their
// year-end balance sheets (financials.Statement.Annual). The relations
// still read them from the runs.
func notKept(file string) bool {
	return slices.Contains([]string{"income_statement_monthly.csv", "balance_sheet_monthly.csv"}, filepath.Base(file))
}

// removeNotKept removes the notKept files under dir.
func removeNotKept(dir string) error {
	files, err := csvFiles(dir)
	if err != nil {
		return err
	}
	for _, f := range files {
		if notKept(f) {
			if err := os.Remove(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
				return err
			}
		}
	}
	return nil
}
