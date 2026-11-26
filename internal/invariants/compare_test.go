package invariants

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// relTol is the relations' relative tolerance where the arithmetic is not
// exact in binary (SPEC_40i).
const relTol = 1e-9

// absTol is the amount below which two numbers are not told apart: what is
// left when an account is emptied by subtraction (a balance of 1e5 leaves
// residues of order 1e-9, and ten times the policies ten times that).
const absTol = 1e-7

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

func readCSV(b []byte) ([][]string, error) {
	r := csv.NewReader(bytes.NewReader(b))
	r.FieldsPerRecord = -1
	return r.ReadAll()
}

func readCSVFile(path string) ([][]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	rows, err := readCSV(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("%s: empty", path)
	}
	return rows, nil
}

func writeCSVFile(path string, rows [][]string) error {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	if err := w.WriteAll(rows); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// A golden input in a model is linked: replace the link, never write
	// through it.
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}

// cellEqual compares two cells: equal text, or two numbers within a
// relative tol, an absolute abs, or one unit of the last decimal they are
// written with (a cell written to fixed decimals whose value is small
// beside what it is computed from).
func cellEqual(a, b string, tol, abs float64) bool {
	if a == b {
		return true
	}
	x, err1 := strconv.ParseFloat(a, 64)
	y, err2 := strconv.ParseFloat(b, 64)
	if err1 != nil || err2 != nil {
		return false
	}
	return math.Abs(x-y) <= tol*math.Max(math.Abs(x), math.Abs(y))+abs+math.Max(lastUnit(a), lastUnit(b))
}

// lastUnit is one unit of the last decimal a number is written with (0 for
// a number written without decimals, or with 10 or more: the detail files'
// numbers, whose last decimal is far below the tolerances).
func lastUnit(s string) float64 {
	_, dec, ok := strings.Cut(s, ".")
	if !ok || len(dec) >= 10 {
		return 0
	}
	if strings.ContainsAny(dec, "eE") {
		return 0
	}
	return math.Pow(10, -float64(len(dec)))
}

// comparison says how two output trees are compared.
type comparison struct {
	tol, abs float64
	// skip leaves a file out, by its path relative to the tree.
	skip func(file string) bool
	// ignore leaves a column of a file out.
	ignore func(file, column string) bool
	// extraZero lets the second tree write columns the first does not,
	// when every one of their cells is zero or blank (a treaty's columns).
	extraZero bool
}

// provenance are the columns that name or hash an input file, or echo the
// record as given: two generated runs' files differ there by construction.
func provenance(_, column string) bool {
	return strings.HasSuffix(column, "_sha256") || column == "basis_sources" || column == "basis_name" || column == "source_file" ||
		column == "mortality_table"
}

// treeDiff compares every CSV of two trees, reporting the first difference
// of each differing file (at most five files): a file only one has, a
// header that differs, or the first differing cell with its row. "" when
// they agree.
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
	var out []string
	for _, f := range wf {
		if !slices.Contains(gf, f) {
			out = append(out, fmt.Sprintf("%s: in the first run, not the second", f))
		}
	}
	for _, f := range gf {
		if !slices.Contains(wf, f) {
			out = append(out, fmt.Sprintf("%s: in the second run, not the first", f))
		}
	}
	for _, f := range wf {
		if !slices.Contains(gf, f) {
			continue
		}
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
			out = append(out, d)
		}
	}
	if len(out) > 5 {
		out = append(out[:5], fmt.Sprintf("... and %d more files", len(out)-5))
	}
	return strings.Join(out, "\n"), nil
}

// fileDiff compares two CSV files cell by cell, matching columns by name.
func fileDiff(name string, a, b []byte, c comparison) string {
	ra, erra := readCSV(a)
	rb, errb := readCSV(b)
	if erra != nil || errb != nil {
		return fmt.Sprintf("%s: does not parse as CSV (%v, %v)", name, erra, errb)
	}
	if len(ra) == 0 || len(rb) == 0 {
		return fmt.Sprintf("%s: %d rows in the first run, %d in the second", name, len(ra), len(rb))
	}
	ignored := func(h string) bool { return c.ignore != nil && c.ignore(name, h) }
	header := ra[0]
	gotCol := make([]int, len(header))
	for j, h := range header {
		gotCol[j] = slices.Index(rb[0], h)
		if gotCol[j] < 0 && !ignored(h) {
			return fmt.Sprintf("%s: column %s in the first run, not the second", name, h)
		}
	}
	var extra []int
	for k, h := range rb[0] {
		if !slices.Contains(header, h) && !ignored(h) {
			if !c.extraZero {
				return fmt.Sprintf("%s: column %s in the second run, not the first", name, h)
			}
			extra = append(extra, k)
		}
	}
	if len(ra) != len(rb) {
		return fmt.Sprintf("%s: %d rows in the first run, %d in the second", name, len(ra)-1, len(rb)-1)
	}
	var first string
	var cols []string
	for i := 1; i < len(ra); i++ {
		x, y := ra[i], rb[i]
		for j := 0; j < len(x) && j < len(header); j++ {
			k := gotCol[j]
			if k < 0 || k >= len(y) || ignored(header[j]) || x[j] == y[k] {
				continue
			}
			if !cellEqual(x[j], y[k], c.tol, c.abs) {
				if !slices.Contains(cols, header[j]) {
					cols = append(cols, header[j])
				}
				if first == "" {
					first = fmt.Sprintf("row %d (%s), column %s: first run %s, second %s", i, rowKey(header, x), header[j], x[j], y[k])
				}
			}
		}
		for _, k := range extra {
			if k < len(y) && y[k] != "" && num(y[k]) != 0 {
				if !slices.Contains(cols, rb[0][k]) {
					cols = append(cols, rb[0][k])
				}
				if first == "" {
					first = fmt.Sprintf("row %d, column %s (second run only): %s, not zero", i, rb[0][k], y[k])
				}
			}
		}
	}
	if first == "" {
		return ""
	}
	if len(cols) > 8 {
		cols = append(cols[:8], fmt.Sprintf("and %d more", len(cols)-8))
	}
	return fmt.Sprintf("%s: first difference at %s (columns that differ: %s)", name, first, strings.Join(cols, ", "))
}

// rowKey names a row by its leading key columns (a group or id, a month).
func rowKey(header, row []string) string {
	var parts []string
	for j, h := range header {
		if j >= len(row) {
			break
		}
		if h == "group" || h == "line" || h == "id" || h == "month" || h == "scenario" || h == "treaty" || h == "year" {
			parts = append(parts, h+" "+row[j])
		}
	}
	if len(parts) == 0 && len(row) > 0 {
		return row[0]
	}
	return strings.Join(parts, ", ")
}

// policyFiles are the files written per record or about the records read:
// one row per record, so they differ wherever records do.
func policyFiles(f string) bool {
	b := filepath.Base(f)
	return b == "policy_summary.csv" || b == "model_point_groups.csv" || b == "load_report.csv" || b == "rejected_records.csv" ||
		strings.HasSuffix(b, "_cashflows.csv") && b != "aggregate_cashflows.csv" && b != "reinsurance_cashflows.csv"
}
