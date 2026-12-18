// Package scenarios reads economic scenarios: interest rate paths by scenario,
// projection month and tenor.
package scenarios

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// InterestRates is a set of interest rate scenarios on a common list of
// tenors.
type InterestRates struct {
	Tenors       []Tenor // in increasing order
	Rates        RateDefinition
	Scenarios    []Scenario // Scenarios[i] is scenario number i+1
	LayoutFile   string
	LayoutSHA256 string
	DataFile     string
	DataSHA256   string

	// index is each tenor's index by its labels (both spellings, 60m and
	// 5y), built once when the rates load (readRates) and only read after,
	// so the projection's workers share it. A nil index (rates made as a
	// struct literal) reads through TenorIndex.
	index map[string]int
}

// Rate types and compoundings (the layout's rates block).
const (
	RateSpot = "spot" // zero-coupon rates (the default)
	RatePar  = "par"  // par yields of semiannual-coupon bonds

	CompoundAnnual     = "annual" // the default
	CompoundSemiannual = "semiannual"
	CompoundContinuous = "continuous"
)

// RateDefinition is what the file's rates are: their type (RateSpot or
// RatePar) and compounding. The asset curve converts them to annual
// effective spot rates (assets/curve.go); liability rate sources read the
// values as given.
type RateDefinition struct {
	Type, Compounding string
	stepTenors        bool
}

// IsAnnualSpot reports whether the rates are annual effective spot rates,
// as read before the rates block (the zero value is too).
func (d RateDefinition) IsAnnualSpot() bool {
	return (d.Type == "" || d.Type == RateSpot) && (d.Compounding == "" || d.Compounding == CompoundAnnual)
}

// Tenor is a point on the yield curve, such as 3m or 10y.
type Tenor struct {
	Label  string // as written in the layout
	Months int
}

// Scenario is one path of yield curves. Rates[t][k] is the rate at projection
// month t for Tenors[k], an annual effective decimal (0.05 = 5%), for t from 0
// to the last month the file gives. Months the file skips repeat the month
// before, and months after the last repeat the last.
type Scenario struct {
	Number int
	Rates  [][]float64
}

// Rate returns the rate at a projection month for a tenor index. Months past
// the end of the scenario use its last rates.
func (s Scenario) Rate(month, tenor int) float64 {
	return s.Rates[min(month, len(s.Rates)-1)][tenor]
}

// Rate returns the rate for a scenario number (from 1), projection month and
// tenor index.
func (r InterestRates) Rate(scenario, month, tenor int) float64 {
	return r.Scenarios[scenario-1].Rate(month, tenor)
}

var tenorLabel = regexp.MustCompile(`^([1-9][0-9]*)([my])$`)

// ParseTenor reads a tenor label: a whole number of months (3m) or years (10y).
func ParseTenor(s string) (Tenor, error) {
	m := tenorLabel.FindStringSubmatch(s)
	if m == nil {
		return Tenor{}, fmt.Errorf("tenor %q must be a whole number of months or years, such as 3m or 10y", s)
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return Tenor{}, fmt.Errorf("tenor %q: %w", s, err)
	}
	if m[2] == "y" {
		if n > math.MaxInt/12 {
			return Tenor{}, fmt.Errorf("tenor %q is too large in months", s)
		}
		n *= 12
	}
	return Tenor{Label: s, Months: n}, nil
}

// TenorIndex finds a tenor in a scenario's tenors by its length, so 60m
// matches 5y. Liability rate sources need an exact tenor: there is no
// interpolation between tenors.
func TenorIndex(tenors []Tenor, label string) (int, error) {
	want, err := ParseTenor(label)
	if err != nil {
		return 0, err
	}
	for k, t := range tenors {
		if t.Months == want.Months {
			return k, nil
		}
	}
	return 0, fmt.Errorf("tenor %s is not in the interest rate scenarios", label)
}

// TenorIndex is the package TenorIndex on the rates' tenors, the same index
// and error for every label: a label the file holds is looked up, without
// parsing it, since the engine asks for every policy.
func (r *InterestRates) TenorIndex(label string) (int, error) {
	if k, ok := r.index[label]; ok {
		return k, nil
	}
	return TenorIndex(r.Tenors, label)
}

// tenorIndex maps both spellings of each tenor's length to its index: <n>m
// and, for whole years, <n/12>y, the only labels ParseTenor reads as that
// length. The tenors' lengths are distinct (buildLayout), so each label has
// the one index TenorIndex finds for it.
func tenorIndex(tenors []Tenor) map[string]int {
	index := make(map[string]int, 2*len(tenors))
	for k, t := range tenors {
		if t.Months < 1 { // no label reads as it (a year count past int wraps)
			continue
		}
		index[strconv.Itoa(t.Months)+"m"] = k
		if t.Months%12 == 0 {
			index[strconv.Itoa(t.Months/12)+"y"] = k
		}
	}
	return index
}

// columnSpec says where a value is in the CSV: a header name or a 1-based
// column number.
type columnSpec struct {
	Column   *string `yaml:"column"`
	Position *int    `yaml:"position" blank:"1" blankclass:"feature"`
}

// TableFile is the part of a scenario layout every scenario file shares: the
// data CSV, and where its scenario number and time index are.
type TableFile struct {
	Name *string `yaml:"name"`
	File *struct {
		Path      *string `yaml:"path"`
		Delimiter *string `yaml:"delimiter"`
		Header    *bool   `yaml:"header"`
		SkipRows  *int    `yaml:"skip_rows" blank:"0" blankclass:"feature"`
	} `yaml:"file"`
	Scenario *columnSpec `yaml:"scenario"`
	Time     *columnSpec `yaml:"time"`
}

type layoutFile struct {
	TableFile `yaml:",inline"`
	Tenors    []struct {
		Tenor    *string  `yaml:"tenor"`
		Column   *string  `yaml:"column"`
		Position *int     `yaml:"position" blank:"1" blankclass:"feature"`
		Scale    *float64 `yaml:"scale" blank:"1" blankclass:"multiplicative"`
	} `yaml:"tenors"`
	Rates *RatesBlock `yaml:"rates"` // optional; default {type: spot, compounding: annual}
}

// RatesBlock is the rates: block of a scenario layout and of a generator's
// starting curve: what the rates are.
type RatesBlock struct {
	Type        *string `yaml:"type"`
	Compounding *string `yaml:"compounding"`
}

// Definition checks the block; an absent block or key is spot, annual.
func (b *RatesBlock) Definition() (RateDefinition, error) {
	d := RateDefinition{Type: RateSpot, Compounding: CompoundAnnual}
	if b == nil {
		return d, nil
	}
	var errs []error
	if b.Type != nil {
		v, err := yamlx.Choice("rates.type", *b.Type, RateSpot, RatePar)
		errs = append(errs, err)
		d.Type = v
	}
	if b.Compounding != nil {
		v, err := yamlx.Choice("rates.compounding", *b.Compounding, CompoundAnnual, CompoundSemiannual, CompoundContinuous)
		errs = append(errs, err)
		d.Compounding = v
	}
	return d, errors.Join(errs...)
}

// SameTerm is the error for two tenors of the same length (60m and 5y),
// in a scenario layout or a generator's curve.
func SameTerm(a, b Tenor) error {
	return fmt.Errorf("tenors %s and %s are the same term", a.Label, b.Label)
}

// tableLayout is a checked layoutFile (or index layout file).
type tableLayout struct {
	path     string
	csv      layout.CSVSpec
	scenario layout.Column
	time     layout.Column
	tenors   []Tenor // interest rate scenarios only
	rates    RateDefinition
	labels   []string        // one per value column: the tenor or index
	columns  []layout.Column // one per value column
	scales   []float64       // one per value column
}

// LoadInterestRates reads interest rate scenarios: a layout YAML that says
// how to read a CSV of rates, and the CSV it names. See
// config/interest_scenarios.yaml. Unknown keys are errors.
func LoadInterestRates(path string) (InterestRates, error) {
	raw, err := readLayout(path, interestExample)
	if err != nil {
		return InterestRates{}, err
	}
	return ParseInterestRates(path, raw)
}

// ParseInterestRates is LoadInterestRates on the layout's bytes, read as
// the file at path (which names it in errors and places its CSV): a
// layout can be checked before it is written.
func ParseInterestRates(path string, raw []byte) (InterestRates, error) {
	l, layoutSHA, err := parseInterestLayout(path, raw)
	if err != nil {
		return InterestRates{}, err
	}
	data := yamlx.Rel(path, l.path)
	body, err := yamlx.ReadFile(data)
	if err != nil {
		return InterestRates{}, err
	}
	r, err := readRates(bytes.NewReader(body), l)
	if err != nil {
		return InterestRates{}, fmt.Errorf("%s: %w", data, err)
	}
	ds := sha256.Sum256(body)
	r.LayoutFile, r.LayoutSHA256 = path, layoutSHA
	r.DataFile, r.DataSHA256 = data, hex.EncodeToString(ds[:])
	return r, nil
}

// InterestDataFile is the data file (the CSV) the interest scenario
// description at path names, through the description's own check; the data
// file itself is not read.
func InterestDataFile(path string) (string, error) {
	raw, err := readLayout(path, interestExample)
	if err != nil {
		return "", err
	}
	l, _, err := parseInterestLayout(path, raw)
	if err != nil {
		return "", err
	}
	return yamlx.Rel(path, l.path), nil
}

// parseInterestLayout checks an interest layout's bytes, read as the file
// at path: the layout and the file's hash.
func parseInterestLayout(path string, raw []byte) (tableLayout, string, error) {
	if err := checkLayoutBytes(path, raw, interestExample); err != nil {
		return tableLayout{}, "", err
	}
	var f layoutFile
	yf, err := yamlx.Parse(raw, path, &f)
	if err != nil {
		// The decoder's reason, never the file printed back.
		return tableLayout{}, "", yamlx.Brief(err)
	}
	l, err := buildLayout(f)
	if err != nil {
		return tableLayout{}, "", fmt.Errorf("%s: %w", path, err)
	}
	return l, yf.SHA256, nil
}

func buildLayout(f layoutFile) (tableLayout, error) {
	l, errs, check := buildTable(f.TableFile, "the rates CSV, relative to this file")
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if len(f.Tenors) == 0 {
		errs = append(errs, yamlx.Missing("tenors", "at least one"))
	}
	var err error
	if l.rates, err = f.Rates.Definition(); err != nil {
		errs = append(errs, err)
	}
	for i, t := range f.Tenors {
		key := fmt.Sprintf("tenors[%d]", i)
		if t.Tenor == nil {
			add("%s: missing tenor (such as 3m or 10y)", key)
			continue
		}
		tn, err := ParseTenor(*t.Tenor)
		if err != nil {
			add("%s: %w", key, err)
			continue
		}
		switch n := len(l.tenors); {
		case n > 0 && tn.Months == l.tenors[n-1].Months:
			add("%s: %w", key, SameTerm(l.tenors[n-1], tn))
		case n > 0 && tn.Months < l.tenors[n-1].Months:
			add("%s: tenor %s must be longer than %s", key, tn.Label, l.tenors[n-1].Label)
		}
		scale := 1.0
		if t.Scale != nil {
			scale = *t.Scale
			if err := yamlx.Positive("scale", scale); err != nil {
				add("%s: %w", key, err)
			}
		}
		l.tenors = append(l.tenors, tn)
		l.labels = append(l.labels, tn.Label)
		l.columns = append(l.columns, check(key, &columnSpec{Column: t.Column, Position: t.Position}))
		l.scales = append(l.scales, scale)
	}
	return l, errors.Join(errs...)
}

// buildTable checks the part of a layout every scenario file shares, its
// file block and columns by the layout package's rules. check checks a
// column source, at key; dataHint describes file.path.
func buildTable(f TableFile, dataHint string) (l tableLayout, errs []error, check func(key string, c *columnSpec) layout.Column) {
	l = tableLayout{csv: layout.CSVSpec{Delimiter: ',', Header: true, TrimLeadingSpace: true}}
	if f.File == nil || f.File.Path == nil || *f.File.Path == "" {
		errs = append(errs, yamlx.Missing("file.path", dataHint))
	} else {
		l.path = *f.File.Path
		if d := f.File.Delimiter; d != nil {
			if r, err := layout.Delimiter(*d); err != nil {
				errs = append(errs, err)
			} else {
				l.csv.Delimiter = r
			}
		}
		if f.File.Header != nil {
			l.csv.Header = *f.File.Header
		}
		if f.File.SkipRows != nil {
			l.csv.SkipRows = *f.File.SkipRows
			if err := layout.SkipRows(l.csv.SkipRows); err != nil {
				errs = append(errs, err)
			}
		}
	}
	check = func(key string, c *columnSpec) layout.Column {
		if c == nil {
			c = &columnSpec{}
		}
		col, err := layout.ColumnAt(c.Column, c.Position, l.csv.Header)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", key, err))
		}
		return col
	}
	l.scenario = check("scenario", f.Scenario)
	l.time = check("time", f.Time)
	return l, errs, check
}

func readRates(body io.Reader, l tableLayout) (InterestRates, error) {
	r := InterestRates{Tenors: l.tenors, Rates: l.rates, index: tenorIndex(l.tenors)}
	rows, err := readTable(body, l, "rate", yamlx.AboveMinusOne)
	for i, v := range rows {
		r.Scenarios = append(r.Scenarios, Scenario{Number: i + 1, Rates: v})
	}
	return r, err
}

// readTable reads a scenario file's CSV: for each scenario, numbered from 1,
// the values of the layout's columns at each time index from 0, a skipped
// time repeating the one before. what names a value in errors ("rate"), and
// check checks a value (after its scale) at its key ("10y rate").
func readTable(body io.Reader, l tableLayout, what string, check func(string, float64) error) ([][][]float64, error) {
	var out [][][]float64
	cr, err := layout.OpenCSV(body, l.csv)
	if err != nil {
		return out, fmt.Errorf("scenario file: %w", err)
	}
	line := cr.Line

	// The columns, found in the header when given by name.
	scCol, tCol := l.scenario, l.time
	valCols := slices.Clone(l.columns)
	var missing, twice []string
	find := func(c *layout.Column, use string) {
		if c.Heading != "" && cr.Twice(c.Heading) {
			twice = append(twice, fmt.Sprintf("%q (for %s)", c.Heading, use))
		}
		if !cr.Find(c) {
			missing = append(missing, fmt.Sprintf("%q (for %s)", c.Heading, use))
		}
	}
	find(&scCol, "scenario")
	find(&tCol, "time")
	for k := range valCols {
		find(&valCols[k], l.labels[k]+" "+what)
	}
	if len(missing) > 0 {
		return out, layout.MissingColumns("scenario", missing)
	}
	if len(twice) > 0 {
		return out, layout.TwiceColumns("scenario", twice)
	}

	whole := func(s, what string) (int, error) {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("%s %q must be a whole number", what, s)
		}
		return n, nil
	}
	for {
		row, err := cr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, err
		}
		get := func(c layout.Column) (string, error) {
			v, err := layout.Cell(row, c.Index)
			if err != nil {
				return "", fmt.Errorf("line %d: %w", line(), err)
			}
			return strings.TrimSpace(v), nil
		}
		s, err := get(scCol)
		if err != nil {
			return out, err
		}
		sc, err := whole(s, "scenario")
		if err != nil {
			return out, fmt.Errorf("line %d: %w", line(), err)
		}
		if s, err = get(tCol); err != nil {
			return out, err
		}
		t, err := whole(s, "time")
		if err != nil {
			return out, fmt.Errorf("line %d: %w", line(), err)
		}
		if t > yamlx.MaxMonths { // before a scenario's months grow to it
			return out, fmt.Errorf("line %d: %w", line(), yamlx.OverLimit("time", t, yamlx.MaxMonths, fmt.Sprintf("a projection runs at most %d months; check the time column", yamlx.MaxMonths)))
		}
		vals := make([]float64, len(valCols))
		for k, c := range valCols {
			if s, err = get(c); err != nil {
				return out, err
			}
			x, err := yamlx.ParseFinite(s)
			if err != nil {
				return out, fmt.Errorf("line %d: %s %s %q is not a %s", line(), l.labels[k], what, s, yamlx.Number(err))
			}
			vals[k] = x * l.scales[k]
			if err := check(l.labels[k]+" "+what, vals[k]); err != nil {
				return out, fmt.Errorf("line %d: %w", line(), err)
			}
		}

		n := len(out)
		switch {
		case n > 0 && sc == n:
			last := &out[n-1]
			if t < len(*last) {
				return out, fmt.Errorf("line %d: scenario %d time %d comes after time %d; times must increase", line(), sc, t, len(*last)-1)
			}
			for len(*last) < t { // a skipped month repeats the month before
				*last = append(*last, (*last)[len(*last)-1])
			}
			*last = append(*last, vals)
		case sc == n+1:
			if t != 0 {
				return out, fmt.Errorf("line %d: scenario %d starts at time %d; each scenario must start at time 0", line(), sc, t)
			}
			out = append(out, [][]float64{vals})
		default:
			want := "1"
			if n > 0 {
				want = fmt.Sprintf("%d or %d", n, n+1)
			}
			return out, fmt.Errorf("line %d: scenario %d; expected scenario %s (scenarios are numbered 1, 2, ... with each one's rows together)", line(), sc, want)
		}
	}
	if len(out) == 0 {
		return out, fmt.Errorf("no %ss (at least one row)", what)
	}
	return out, nil
}
