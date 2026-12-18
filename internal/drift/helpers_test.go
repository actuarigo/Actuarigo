// Package drift holds the drift checks that need the whole engine: the
// golden subset (golden_test.go) and the metamorphic identities
// (metamorphic_test.go). It is test-only: projection must not import the
// runner or the GUI, so these checks live here, beside internal/archtest.
package drift

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

const (
	// inputsDir holds the golden inputs: copies of the fixtures in testdata/,
	// trimmed (testdata/golden/README.md).
	inputsDir = "../../testdata/golden/inputs"
	// expectedDir holds every CSV the golden runs write, by run.
	expectedDir = "../../testdata/golden/expected"
	tablesDir   = "../../tables"
	// goldenBatch is the batch size of every run: fixed, so that the order
	// policies are merged in does not depend on the default.
	goldenBatch = 100
)

// goldenRun is one run of the golden subset. Three runs, not one: a par
// line takes no statements yet, and policy loans take no asset portfolio. A
// fourth, wl, holds the whole life review's keys, so that they moved no
// other run; plt the post-level term keys; av the account value features
// the others leave out (IUL fixed_first and loans, ISWL loans and monthly
// conversion, plain UL, FDA flexible premium with an MVA);
// iul_loans IUL standard loans with their collateral pro rata under
// fixed_first charges (policy_loans.collateral_from); rates term premiums
// from a rate table (premium.type: rate_per_1000); us_stat the US statutory
// reserve method on a line of each product it values (USL01_5a); items the
// expense and commission items' bases and options (EC2a).
type goldenRun struct {
	name          string
	projection    string
	financials    string // "none" for no statements
	sensitivities string // "" for none
	strategy      string // the asset pool's strategy, a name in the projection's asset_strategies; "" for none
}

var goldenRuns = []goldenRun{
	{name: "main", projection: "projection.yaml", financials: "financials.yaml"},
	{name: "par", projection: "projection_par.yaml", financials: "none", sensitivities: "sensitivities.yaml"},
	{name: "alm", projection: "projection_alm.yaml", financials: "financials_alm.yaml", strategy: "assets_external"},
	{name: "wl", projection: "projection_wl.yaml", financials: "financials.yaml"},
	{name: "plt", projection: "projection_plt.yaml", financials: "financials.yaml"},
	{name: "av", projection: "projection_av.yaml", financials: "financials.yaml"},
	{name: "iul_loans", projection: "projection_iul_loans.yaml", financials: "financials.yaml"},
	{name: "rates", projection: "projection_rates.yaml", financials: "financials.yaml"},
	{name: "us_stat", projection: "projection_us_stat.yaml", financials: "financials.yaml"},
	{name: "items", projection: "projection_items.yaml", financials: "financials.yaml"},
}

// options are a golden run's options on the inputs in dir, written to out.
func (r goldenRun) options(dir, out string) runner.Options {
	in := func(f string) string {
		if f == "" || f == "none" {
			return f
		}
		return filepath.Join(dir, f)
	}
	return runner.Options{
		Projection:    in(r.projection),
		Nonforfeiture: in("nonforfeiture/preneed_us_snfl.yaml"),
		Financials:    in(r.financials),
		Sensitivities: in(r.sensitivities),
		Strategy:      r.strategy,
		Out:           out,
		PolicySummary: true,
		LoadReport:    true,
		Workers:       1,
		Batch:         goldenBatch,
		Log:           io.Discard,
	}
}

// run runs o, checking it first as the command line does.
func run(o runner.Options) error {
	if err := runner.Check(o); err != nil {
		return err
	}
	return runner.Run(context.Background(), o)
}

// The golden runs on the inputs as they are, run once for every test that
// reads them (the golden comparison, and the relations' base runs).
var (
	goldenOnce sync.Once
	goldenDir  string
	goldenErr  error
	scratch    string // removed by TestMain
)

// goldenOutputs is the directory holding each golden run's outputs, by run
// name.
func goldenOutputs(t *testing.T) string {
	t.Helper()
	goldenOnce.Do(func() {
		goldenDir = filepath.Join(scratch, "golden")
		for _, r := range goldenRuns {
			if err := run(r.options(inputsDir, filepath.Join(goldenDir, r.name))); err != nil {
				goldenErr = fmt.Errorf("golden run %s: %w", r.name, err)
				return
			}
		}
	})
	if goldenErr != nil {
		t.Fatal(goldenErr)
	}
	return goldenDir
}

func TestMain(m *testing.M) {
	if code, ok := withoutFMA(); ok {
		os.Exit(code)
	}
	// Every run here also checks the written-set flags: every column of a
	// group a projection did not mark written is exactly +0.
	projection.SetVerifyWrittenSets(true)
	var err error
	scratch, err = os.MkdirTemp("", "actuarigo-drift-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(scratch)
	os.Exit(code)
}

// withoutFMA runs this test binary again with GODEBUG=cpu.fma=off on amd64
// and reports the run's exit code, and false when there is nothing to do
// (not amd64, or this is that run). On amd64 math.Exp takes an FMA path
// when the CPU has FMA (most x86 machines) and not when it does not (Rosetta
// on Apple silicon), which moves last digits; this package's byte-exact
// pins (SPEC_G1) are recorded without it, so they hold on every amd64 CPU.
// Native arm64 is untouched: it is compared at a tolerance.
func withoutFMA() (int, bool) {
	const off = "cpu.fma=off"
	godebug := os.Getenv("GODEBUG")
	if runtime.GOARCH != "amd64" || strings.Contains(godebug, off) {
		return 0, false
	}
	if godebug != "" {
		godebug += ","
	}
	cmd := exec.Command(os.Args[0], os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), "GODEBUG="+godebug+off)
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode(), true
		}
		fmt.Fprintln(os.Stderr, err)
		return 1, true
	}
	return 0, true
}

// exact reports whether outputs are compared byte for byte: under amd64,
// which fuses no multiply-add. Elsewhere (arm64) Go may fuse a*b + c where
// the compiler chooses, so numbers are compared at a relative 1e-12 (or
// one unit of their last decimal, cellEqual).
var exact = runtime.GOARCH == "amd64"

const relTol = 1e-12

// csvFiles lists the CSV files under dir, relative to it, sorted.
func csvFiles(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// run_inputs.csv records the run's input files: their paths and
		// times differ between runs of the same inputs.
		if !d.IsDir() && strings.HasSuffix(p, ".csv") && d.Name() != "run_inputs.csv" {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	slices.Sort(out)
	return out, err
}

// cellEqual compares two cells: equal text, or (when tol > 0) two numbers
// within a relative tol or one unit of the last decimal they are written
// with. The unit matters for a cell written to fixed decimals whose value
// is small beside what it is computed from (a surplus, assets less
// liabilities): a last-bit change in either can flip its last decimal.
func cellEqual(a, b string, tol float64) bool {
	if a == b {
		return true
	}
	if tol == 0 {
		return false
	}
	x, err1 := strconv.ParseFloat(a, 64)
	y, err2 := strconv.ParseFloat(b, 64)
	if err1 != nil || err2 != nil {
		return false
	}
	return math.Abs(x-y) <= tol*math.Max(math.Abs(x), math.Abs(y))+math.Max(lastUnit(a), lastUnit(b))
}

// lastUnit is one unit of the last decimal a number is written with (0 for
// a number written without decimals).
func lastUnit(s string) float64 {
	_, dec, ok := strings.Cut(s, ".")
	if !ok {
		return 0
	}
	if i := strings.IndexAny(dec, "eE"); i >= 0 {
		return 0 // exponent form: written in full
	}
	return math.Pow(10, -float64(len(dec)))
}

// comparison says how two output trees are compared.
type comparison struct {
	// tol is the relative tolerance on numbers; 0 compares text.
	tol float64
	// skip leaves a file out (nil: none), by its path relative to the tree.
	skip func(file string) bool
	// ignore leaves a column of a file out (nil: none): provenance that
	// differs by construction, such as a basis file's SHA-256.
	ignore func(file, column string) bool
	// paths compares input paths from the inputs folder on: two copies of
	// the inputs are in different folders.
	paths bool
	// scaled also accepts a number within tol of the largest absolute
	// number in its column of the expected file (TestGolden off amd64,
	// SPEC_G1): a column that is a difference of large amounts (a duration
	// gap) carries their rounding at their size, not at its own.
	scaled bool
}

// fromInputs cuts the input paths in a cell to their part from the inputs
// folder (or tables/) on.
func fromInputs(s string) string {
	if !strings.Contains(s, "/") {
		return s
	}
	return inputPath.ReplaceAllString(filepath.ToSlash(s), "$1")
}

var inputPath = regexp.MustCompile(`[^\s,|;"]*?/(testdata/golden/inputs/|tables/)`)

// treeDiff compares every CSV of two trees and reports the first
// difference: a file only one has, or the first differing file's header,
// its first differing cell and its first three differing rows. "" when they
// are the same.
func treeDiff(want, got string, c comparison) (string, error) {
	wf, err := csvFiles(want)
	if err != nil {
		return "", err
	}
	gf, err := csvFiles(got)
	if err != nil {
		return "", err
	}
	if c.skip != nil {
		wf = slices.DeleteFunc(wf, c.skip)
		gf = slices.DeleteFunc(gf, c.skip)
	}
	for _, f := range wf {
		if !slices.Contains(gf, f) {
			return fmt.Sprintf("%s: expected, not written", f), nil
		}
	}
	for _, f := range gf {
		if !slices.Contains(wf, f) {
			return fmt.Sprintf("%s: written, not expected", f), nil
		}
	}
	for _, f := range wf {
		a, err := os.ReadFile(filepath.Join(want, f))
		if err != nil {
			return "", err
		}
		b, err := os.ReadFile(filepath.Join(got, f))
		if err != nil {
			return "", err
		}
		if bytes.Equal(a, b) {
			continue
		}
		if d := fileDiff(f, a, b, c); d != "" {
			return d, nil
		}
	}
	return "", nil
}

// fileDiff compares two CSV files cell by cell, as treeDiff does.
func fileDiff(name string, a, b []byte, c comparison) string {
	ra, erra := readCSV(a)
	rb, errb := readCSV(b)
	if erra != nil || errb != nil {
		return fmt.Sprintf("%s: differs, and does not parse as CSV (%v, %v)", name, erra, errb)
	}
	if len(ra) == 0 || len(rb) == 0 {
		return fmt.Sprintf("%s: %d rows expected, %d written", name, len(ra), len(rb))
	}
	header := ra[0]
	// Columns are matched by name: one the comparison ignores may be
	// written by one side only (an asset column in a run without
	// statements).
	gotCol := make([]int, len(header))
	for j, h := range header {
		gotCol[j] = slices.Index(rb[0], h)
	}
	ignored := func(h string) bool { return c.ignore != nil && c.ignore(name, h) }
	scale := map[string]float64{} // the largest absolute number in each expected column
	if c.scaled {
		for _, row := range ra[1:] {
			for j := 0; j < len(row) && j < len(header); j++ {
				if v, err := strconv.ParseFloat(row[j], 64); err == nil && !math.IsInf(v, 0) {
					scale[header[j]] = max(scale[header[j]], math.Abs(v))
				}
			}
		}
	}
	for j, h := range header {
		if gotCol[j] < 0 && !ignored(h) {
			return fmt.Sprintf("%s: header differs\n  expected: %s\n  written:  %s", name, strings.Join(header, ","), strings.Join(rb[0], ","))
		}
	}
	for _, h := range rb[0] {
		if !slices.Contains(header, h) && !ignored(h) {
			return fmt.Sprintf("%s: header differs\n  expected: %s\n  written:  %s", name, strings.Join(header, ","), strings.Join(rb[0], ","))
		}
	}
	eq := func(col, x, y string, extra float64) bool {
		if x == y || ignored(col) {
			return true
		}
		if c.paths {
			x, y = fromInputs(x), fromInputs(y)
		}
		if cellEqual(x, y, c.tol) {
			return true
		}
		if !c.scaled || c.tol == 0 {
			return false
		}
		a, err1 := strconv.ParseFloat(x, 64)
		b, err2 := strconv.ParseFloat(y, 64)
		return err1 == nil && err2 == nil && math.Abs(a-b) <= c.tol*scale[col]+extra
	}
	var first string
	var rows []string
	cols := make([]bool, len(header))
	for i := 1; i < max(len(ra), len(rb)); i++ {
		if i >= len(ra) || i >= len(rb) {
			if first == "" {
				first = fmt.Sprintf("row %d: %d rows expected, %d written", i, len(ra)-1, len(rb)-1)
			}
			break
		}
		x, y := ra[i], rb[i]
		differs := len(x) != len(header) || len(y) != len(rb[0])
		for j := 0; j < len(x) && j < len(header); j++ {
			k := gotCol[j]
			if k < 0 || k >= len(y) {
				continue
			}
			extra := 0.0
			if c.scaled && filepath.Base(name) == "alm_metrics.csv" {
				extra = almAllowance(header, x, header[j], c.tol)
			}
			if !eq(header[j], x[j], y[k], extra) {
				cols[j] = true
				if first == "" {
					first = fmt.Sprintf("row %d (%s), column %s: expected %s, written %s", i, x[0], header[j], x[j], y[k])
				}
				differs = true
			}
		}
		if differs && len(rows) < 3 {
			rows = append(rows, fmt.Sprintf("  row %d expected: %s\n  row %d written:  %s", i, strings.Join(x, ","), i, strings.Join(y, ",")))
		}
	}
	if first == "" {
		return ""
	}
	var differing []string
	for j, d := range cols {
		if d {
			differing = append(differing, header[j])
		}
	}
	return fmt.Sprintf("%s: first difference at %s\n  columns that differ: %s\n  header: %s\n%s", name, first, strings.Join(differing, ", "), strings.Join(header, ","), strings.Join(rows, "\n"))
}

// almAllowance is the extra difference a scaled comparison accepts in
// column col of an alm_metrics.csv row (want, the expected row): the
// metrics are finite differences of present values at curves bumped by
// assets.DefaultBump, so a relative tol in the PVs is tol*PV/bump in a
// dollar duration or KRD (and their gaps), tol/bump in a duration or KRD
// and tol/bump² in a convexity (SPEC_G1).
func almAllowance(header, want []string, col string, tol float64) float64 {
	pv := 0.0
	for j, h := range header {
		if (h == "asset_pv" || h == "liability_pv") && j < len(want) {
			if v, err := strconv.ParseFloat(want[j], 64); err == nil {
				pv = max(pv, math.Abs(v))
			}
		}
	}
	b := assets.DefaultBump
	switch {
	case strings.Contains(col, "dollar"):
		return tol * pv / b
	case strings.Contains(col, "convexity"):
		return tol / (b * b)
	case strings.Contains(col, "duration") || strings.Contains(col, "krd"):
		return tol / b
	}
	return 0
}

func readCSV(b []byte) ([][]string, error) {
	r := csv.NewReader(bytes.NewReader(b))
	r.FieldsPerRecord = -1
	return r.ReadAll()
}

// copyTree copies the CSV files of src under dst.
func copyTree(src, dst string) error {
	files, err := csvFiles(src)
	if err != nil {
		return err
	}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(src, f))
		if err != nil {
			return err
		}
		p := filepath.Join(dst, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}
