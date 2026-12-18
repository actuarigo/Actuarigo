package scenarios

// Index scenarios: monthly levels of equity (or other) indices by scenario,
// which fixed indexed annuity strategies credit on. The file is laid out as
// an interest rate scenario file (interest.go), with one column per index in
// place of one per tenor, and is numbered the same way: scenario n of the
// index file and of the interest rate file are the same world.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// PairedIndexLayout is the index layout written beside a generated
// interest rate layout when both files describe the same scenarios.
func PairedIndexLayout(interest string) string {
	ext := filepath.Ext(interest)
	return strings.TrimSuffix(interest, ext) + ".index" + ext
}

// SetName is a scenario set's name as the pages show it: its layout file's
// name without ".yaml" and a trailing "_interest" or "_index".
func SetName(path string) string {
	if path == "" {
		return ""
	}
	n := strings.TrimSuffix(filepath.Base(filepath.FromSlash(path)), ".yaml")
	for _, suf := range []string{"_interest", "_index"} {
		if t := strings.TrimSuffix(n, suf); t != n && t != "" {
			return t
		}
	}
	return n
}

// IndexLevels is a set of index scenarios on a common list of indices.
type IndexLevels struct {
	// PriceReturns is set by a valuation reading published price-only paths.
	PriceReturns bool
	Indices      []string        // the index names, in the layout's order
	Scenarios    []IndexScenario // Scenarios[i] is scenario number i+1
	LayoutFile   string
	LayoutSHA256 string
	DataFile     string
	DataSHA256   string
	// Flat is a valuation's index (owner, 2026-12-13): an index the set
	// does not have reads a constant level, a 0% return, on every path
	// (IndexColumn gives it the column past the last; Constant). A
	// valuation that names no set has no indices at all (FlatIndexLevels).
	// A projection's index file is never flat.
	Flat bool
}

// FlatIndexLevels is the flat index of a valuation that names no index
// scenarios (owner, 2026-12-13): no index of its own, so every index reads
// a constant level and a 0% return, on each of n paths. The paths share
// one level row.
func FlatIndexLevels(n int) *IndexLevels {
	row := [][]float64{{}}
	out := &IndexLevels{Flat: true, Scenarios: make([]IndexScenario, n)}
	for i := range out.Scenarios {
		out.Scenarios[i] = IndexScenario{Number: i + 1, Levels: row}
	}
	return out
}

// Constant reports whether index column k reads a constant level: the
// column a flat set gives an index it does not have (IndexColumn).
func (l *IndexLevels) Constant(k int) bool { return l.Flat && k == len(l.Indices) }

// IndexScenario is one path of index levels. Levels[t][k] is the level of
// index k at projection month t (0 = the valuation date), for t from 0 to
// the last month the file gives. Months the file skips repeat the month
// before, and months after the last repeat the last.
type IndexScenario struct {
	Number int
	Levels [][]float64
}

// Level returns the level of index k at a projection month.
func (s IndexScenario) Level(month, k int) float64 {
	row := s.Levels[min(month, len(s.Levels)-1)]
	if k >= len(row) {
		return 1 // a flat set's constant column (IndexLevels.Flat)
	}
	return row[k]
}

var indexName = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// IndexColumn finds an index by its name, as TenorIndex finds a tenor.
func (l *IndexLevels) IndexColumn(name string) (int, error) {
	if k := slices.Index(l.Indices, name); k >= 0 {
		return k, nil
	}
	if l.Flat {
		return len(l.Indices), nil // constant: a 0% return (Constant)
	}
	return 0, fmt.Errorf("index %s is not in %s (it has %v)", name, l.LayoutFile, l.Indices)
}

// TermReturn is the index return over termMonths from startMonth, in
// scenario (numbered from 1): level(start + term) / level(start) − 1, with
// month 0 the valuation date. Months past the end of the file repeat its
// last level.
func (l *IndexLevels) TermReturn(scenario, startMonth, termMonths, k int) (float64, error) {
	switch {
	case scenario < 1 || scenario > len(l.Scenarios):
		return 0, fmt.Errorf("scenario %d is not in %s (it has %d)", scenario, l.LayoutFile, len(l.Scenarios))
	case k < 0 || k > len(l.Indices) || k == len(l.Indices) && !l.Flat:
		return 0, fmt.Errorf("index column %d is not in %s", k, l.LayoutFile)
	case startMonth < 0 || termMonths < 0:
		return 0, fmt.Errorf("term from month %d for %d months: neither may be negative", startMonth, termMonths)
	}
	s := l.Scenarios[scenario-1]
	return s.Level(startMonth+termMonths, k)/s.Level(startMonth, k) - 1, nil
}

// TermLevels are index k's monthly levels over termMonths from startMonth,
// in scenario: level(start), level(start + 1), ..., level(start + term),
// termMonths + 1 of them, months past the end of the file repeating its
// last, as TermReturn reads them.
func (l *IndexLevels) TermLevels(scenario, startMonth, termMonths, k int) ([]float64, error) {
	if _, err := l.TermReturn(scenario, startMonth, termMonths, k); err != nil {
		return nil, err
	}
	s := l.Scenarios[scenario-1]
	out := make([]float64, termMonths+1)
	for i := range out {
		out[i] = s.Level(startMonth+i, k)
	}
	return out, nil
}

type indexLayoutFile struct {
	TableFile `yaml:",inline"`
	Indices   []struct {
		Index    *string  `yaml:"index"`
		Column   *string  `yaml:"column"`
		Position *int     `yaml:"position" blank:"1" blankclass:"feature"`
		Scale    *float64 `yaml:"scale" blank:"1" blankclass:"multiplicative"`
	} `yaml:"indices"`
}

// indexWatch, when set, is told the path of each index scenario file
// read or parsed (WatchIndexReads).
var indexWatch atomic.Pointer[func(path string)]

// WatchIndexReads has f told the path of every index scenario file
// LoadIndexLevels reads or ParseIndexLevels parses until stop is called:
// a test's guard that a page reads no index file it must not (a
// valuation's page never reads the model's own,
// internal/gui/valuation_model_test.go). One watcher at a time.
func WatchIndexReads(f func(path string)) (stop func()) {
	p := &f
	indexWatch.Store(p)
	return func() { indexWatch.CompareAndSwap(p, nil) }
}

// watchIndexRead tells the watcher, if any, of path read.
func watchIndexRead(path string) {
	if f := indexWatch.Load(); f != nil {
		(*f)(path)
	}
}

// LoadIndexLevels reads index scenarios: a layout YAML that says how to
// read a CSV of index levels, and the CSV it names. See
// testdata/index_scenarios.yaml. Unknown keys are errors.
func LoadIndexLevels(path string) (IndexLevels, error) {
	watchIndexRead(path)
	raw, err := readLayout(path, indexExample)
	if err != nil {
		return IndexLevels{}, err
	}
	return ParseIndexLevels(path, raw)
}

// ParseIndexLevels is LoadIndexLevels on the layout's bytes, read as the
// file at path, as ParseInterestRates.
func ParseIndexLevels(path string, raw []byte) (IndexLevels, error) {
	watchIndexRead(path)
	if err := checkLayoutBytes(path, raw, indexExample); err != nil {
		return IndexLevels{}, err
	}
	var f indexLayoutFile
	yf, err := yamlx.Parse(raw, path, &f)
	if err != nil {
		// The decoder's reason, never the file printed back.
		return IndexLevels{}, yamlx.Brief(err)
	}
	l, errs, check := buildTable(f.TableFile, "the index levels CSV, relative to this file")
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if len(f.Indices) == 0 {
		errs = append(errs, yamlx.Missing("indices", "at least one"))
	}
	for i, x := range f.Indices {
		key := fmt.Sprintf("indices[%d]", i)
		switch {
		case x.Index == nil:
			add("%s: missing index (its name, such as SP500)", key)
			continue
		case !indexName.MatchString(*x.Index):
			add("%s: index %q must be letters, digits and _ only", key, *x.Index)
			continue
		case slices.Contains(l.labels, *x.Index):
			add("%s: index %s is listed twice", key, *x.Index)
			continue
		}
		scale := 1.0
		if x.Scale != nil {
			scale = *x.Scale
			if err := yamlx.Positive("scale", scale); err != nil {
				add("%s: %w", key, err)
			}
		}
		l.labels = append(l.labels, *x.Index)
		l.columns = append(l.columns, check(key, &columnSpec{Column: x.Column, Position: x.Position}))
		l.scales = append(l.scales, scale)
	}
	if err := errors.Join(errs...); err != nil {
		return IndexLevels{}, fmt.Errorf("%s: %w", path, err)
	}
	data := yamlx.Rel(path, l.path)
	body, err := yamlx.ReadFile(data)
	if err != nil {
		return IndexLevels{}, err
	}
	rows, err := readTable(bytes.NewReader(body), l, "level", yamlx.Positive)
	if err != nil {
		return IndexLevels{}, fmt.Errorf("%s: %w", data, err)
	}
	out := IndexLevels{Indices: l.labels}
	for i, v := range rows {
		out.Scenarios = append(out.Scenarios, IndexScenario{Number: i + 1, Levels: v})
	}
	ds := sha256.Sum256(body)
	out.LayoutFile, out.LayoutSHA256 = path, yf.SHA256
	out.DataFile, out.DataSHA256 = data, hex.EncodeToString(ds[:])
	return out, nil
}
