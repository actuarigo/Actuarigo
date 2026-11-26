package generate

// GOES scenario files imported (US1a): the NAIC's prescribed economic
// scenarios (the GOES generator, VM-20 App1.A–C; published as files, VM-20
// 7.G and App1, VM-22 8.B–8.C) read from the provider's published CSV and
// written as the engine's own interest rate and index scenario files, so
// every reader downstream is unchanged. Nothing of GOES is generated: the
// settled RNG decision rules that out.
//
// Three kinds of published file, each with its own small reader (a check of
// the scenarios it holds) over one row scanner:
//
//	stochastic      the stochastic set (VM-20 7.G.2): scenarios numbered from 1
//	exclusion_test  the 16 scenarios of VM-20 App1.F, numbered 1 to 16 as App1.F numbers them
//	scenario_12     scenario 12 alone (VM-20 7.G.1); from an exclusion-test file, its scenario 12
//
// The layout is the published one (OT1e; a sample of the
// exclusion-test file, 2026-11-13, described in the spec: the file itself
// is not in the repository). The stochastic file is assumed to have the
// same columns (GOESUnchecked; OT open question 3). Columns:
//
//	Scen   the scenario number; each scenario's rows together, numbers rising by 1
//	TIME   the projection month, 0 (the start) to the last, rising by 1, the same last month in every scenario
//	US Treasury <tenor> Yield - Spot    not read
//	US Treasury <tenor> Yield - Coupon  the Treasury curve at a tenor ("1 Month", "3 Month", "6 Month", "1 Year" … "30 Year"),
//	                                    read as the par curve, semiannual, decimals (provisional: OT open question 1)
//	<fund> Price, <fund> Income         a fund's two parts of the month's return, decimals; the month's total return is
//	                                    Price + Income (provisional: OT open question 2); month 0's cells are not read
//
// Any other heading is a mistake naming the file and the column. There is
// no date column: the scenarios start on the eight-digit date in the
// file's name (SERT_Scenarios_Set_20261031), a typed start date overriding
// it (the config's valuation_date; a snapshot set's goes.start_date); with
// neither, nothing is imported (GOESNoDate).
//
// Headings match without regard to case or surrounding space. The file is
// streamed row by row twice: once when the generator is built (every cell
// read is checked, the scenario count, months and Treasury columns checked
// against the limits before anything grows to them, its content hash
// taken), once while the scenarios are written, in the file's order.

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The kinds of published GOES file (goes_import's set:).
const (
	GOESStochastic    = "stochastic"
	GOESExclusionTest = "exclusion_test"
	GOESScenario12    = "scenario_12"
)

// GOESSets are the kinds of published file, declared once with the market
// snapshot's goes: sets (scenarios.GOESSets).
var GOESSets = scenarios.GOESSets

// GOESUnchecked is the limitation an imported stochastic set carries: only
// a sample of the exclusion-test file has been seen (OT open question 3).
const GOESUnchecked = "the GOES exclusion-test file's layout is checked against a published sample; the stochastic file is assumed to have the same columns"

// goesExclusionCount is the exclusion-test set's size (VM-20 App1.F) and
// goesDeterministic its scenario for the DR (VM-20 7.G.1).
const (
	goesExclusionCount = 16
	goesDeterministic  = 12
)

// GOESNoFile is what a goes_import config with a blank file does: nothing
// is imported or written (Describe's plan has no scenarios; Run writes
// nothing).
const GOESNoFile = "No GOES file is named, so nothing is imported or written."

// GOESNoDate is what a goes_import config does when the file's name holds
// no date and no start date is typed: nothing is imported or written.
func GOESNoDate(file string) string {
	return fmt.Sprintf("The GOES file %s has no date in its name (such as 20261031) and no start date is typed, so nothing is imported or written.", filepath.Base(file))
}

var goesNameDigits = regexp.MustCompile(`[0-9]+`)

// GOESFileDate is the date in a GOES file's name: its first run of exactly
// eight digits that is a date (SERT_Scenarios_Set_20261031 → 2026-10-31).
func GOESFileDate(file string) (time.Time, bool) {
	for _, run := range goesNameDigits.FindAllString(filepath.Base(file), -1) {
		if len(run) != 8 {
			continue
		}
		if d, err := time.Parse("20060102", run); err == nil {
			return d, true
		}
	}
	return time.Time{}, false
}

// goesNothing is the one line a goes_import config that imports nothing
// says ("" when it imports): no file named, or no start date.
func goesNothing(c *Config) string {
	if c.GOES.File == "" {
		return GOESNoFile
	}
	if _, ok := GOESFileDate(c.GOES.File); !ok && c.ValuationDate.IsZero() {
		return GOESNoDate(c.GOES.File)
	}
	return ""
}

// GOESSettings are goes_import's keys. The typed start date is the
// config's ValuationDate (zero: the date in the file's name).
type GOESSettings struct {
	File      string            // the published file; "": nothing is imported (GOESNoFile)
	Set       string            // GOESSets; blank in the file: stochastic
	Scenarios string            // a scenario list (scenarios.ParseList); "": every scenario
	Funds     map[string]string // index column ← published fund (blank: the fund of the same name); nil: every fund under its published name
	PriceOnly bool              // internal VM-20 import: compound Price returns without Income
}

// The published headings: a Treasury column, and a fund's two columns.
var (
	goesTreasuryHeading = regexp.MustCompile(`(?i)^US Treasury ([1-9][0-9]*) (Month|Year)s? Yield - (Spot|Coupon)$`)
	goesTreasuryLead    = regexp.MustCompile(`(?i)^US Treasury\b`)
	goesFundHeading     = regexp.MustCompile(`(?i)^(.+) (Price|Income)$`)
)

// goesColumns says what a GOES file's columns are, for a mistake's message.
const goesColumns = "a GOES file has Scen, TIME, US Treasury <tenor> Yield - Spot, US Treasury <tenor> Yield - Coupon, and each fund's Price and Income"

// goesHeader is a GOES file's header: the columns found.
type goesHeader struct {
	path            string
	scenario, month int
	tenors          []scenarios.Tenor // the Coupon set's
	tenorCols       []int
	tenorHeads      []string
	funds           []string // published names, in column order
	fundCols        [][2]int // each fund's Price and Income columns
	headings        []string
}

// goesFail is a mistake in the file: the file, the row (the file's line,
// the header row 1) and the column.
func goesFail(path string, row int, column, format string, a ...any) error {
	return fmt.Errorf("%s: row %d, column %s: %s", path, row, column, fmt.Sprintf(format, a...))
}

// openGOES opens the file's CSV and reads its header. The returned reader
// reuses its records.
func openGOES(r io.Reader, path string, priceOnly bool) (*csv.Reader, *goesHeader, error) {
	cr := yamlx.NewCSVReader(r)
	cr.FieldsPerRecord = -1
	cr.ReuseRecord = true
	head, err := cr.Read()
	if err == io.EOF {
		return nil, nil, fmt.Errorf("%s: row 1: the file is empty; a GOES file starts with its header row", path)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	h := &goesHeader{path: path, scenario: -1, month: -1, headings: make([]string, len(head))}
	seen := map[string]bool{}
	byMonths := map[[2]int]string{} // by set (0 Spot, 1 Coupon) and tenor
	spots := 0
	fundAt := map[string]int{}
	for i, raw := range head {
		name := strings.Join(strings.Fields(raw), " ")
		h.headings[i] = name
		low := strings.ToLower(name)
		if name == "" {
			return nil, nil, goesFail(path, 1, strconv.Itoa(i+1), "the heading is blank")
		}
		if seen[low] {
			return nil, nil, goesFail(path, 1, name, "the heading is used twice")
		}
		seen[low] = true
		switch {
		case low == "scen":
			h.scenario = i
		case low == "time":
			h.month = i
		case goesTreasuryLead.MatchString(name):
			m := goesTreasuryHeading.FindStringSubmatch(name)
			if m == nil {
				return nil, nil, goesFail(path, 1, name, "not a Treasury column: one reads US Treasury <tenor> Yield - Spot or US Treasury <tenor> Yield - Coupon, the tenor such as 3 Month or 10 Year")
			}
			t, err := scenarios.ParseTenor(m[1] + strings.ToLower(m[2][:1]))
			if err != nil {
				return nil, nil, goesFail(path, 1, name, "%v", err)
			}
			coupon := strings.EqualFold(m[3], "Coupon")
			set, count := 0, spots
			if coupon {
				set, count = 1, len(h.tenors)
			}
			if count >= yamlx.MaxTenors { // before the tenors grow past it
				return nil, nil, goesFail(path, 1, name, "%v", yamlx.OverLimit("Treasury columns", count+1, yamlx.MaxTenors, "a scenario file's curve is read at most that many tenors"))
			}
			if other, ok := byMonths[[2]int{set, t.Months}]; ok {
				return nil, nil, goesFail(path, 1, name, "the same tenor as column %s", other)
			}
			byMonths[[2]int{set, t.Months}] = name
			if !coupon { // the Spot set is not read
				spots++
				continue
			}
			h.tenors = append(h.tenors, t)
			h.tenorCols = append(h.tenorCols, i)
			h.tenorHeads = append(h.tenorHeads, name)
		default:
			m := goesFundHeading.FindStringSubmatch(name)
			if m == nil {
				return nil, nil, goesFail(path, 1, name, "not a column of a GOES file (%s)", goesColumns)
			}
			income := strings.EqualFold(m[2], "Income")
			if priceOnly && income {
				continue
			}
			j, ok := fundAt[strings.ToLower(m[1])]
			if !ok {
				j = len(h.funds)
				fundAt[strings.ToLower(m[1])] = j
				h.funds = append(h.funds, m[1])
				h.fundCols = append(h.fundCols, [2]int{-1, -1})
			}
			part := 0
			if income {
				part = 1
			}
			h.fundCols[j][part] = i
		}
	}
	for _, c := range []struct {
		name string
		at   int
	}{{"Scen", h.scenario}, {"TIME", h.month}} {
		if c.at < 0 {
			return nil, nil, goesFail(path, 1, c.name, "the column is missing (%s)", goesColumns)
		}
	}
	if len(h.tenors) == 0 {
		return nil, nil, goesFail(path, 1, "US Treasury <tenor> Yield - Coupon", "no Treasury Coupon column (US Treasury 1 Month Yield - Coupon … US Treasury 30 Year Yield - Coupon)")
	}
	for j, f := range h.funds {
		switch {
		case !priceOnly && h.fundCols[j][1] < 0:
			return nil, nil, goesFail(path, 1, f+" Income", "the column is missing: fund %q has a Price column and no Income column", f)
		case h.fundCols[j][0] < 0:
			return nil, nil, goesFail(path, 1, f+" Price", "the column is missing: fund %q has an Income column and no Price column", f)
		}
	}
	// Tenors in increasing order, as the interest reader keeps them.
	order := make([]int, len(h.tenors))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return h.tenors[a].Months - h.tenors[b].Months })
	cols, tenors, heads := make([]int, len(order)), make([]scenarios.Tenor, len(order)), make([]string, len(order))
	for i, o := range order {
		cols[i], tenors[i], heads[i] = h.tenorCols[o], h.tenors[o], h.tenorHeads[o]
	}
	h.tenorCols, h.tenors, h.tenorHeads = cols, tenors, heads
	return cr, h, nil
}

// GOESFundNames reads the published names of the equity funds in a GOES file.
func GOESFundNames(path string) ([]string, error) {
	f, err := yamlx.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	_, h, err := openGOES(f, path, true)
	if err != nil {
		return nil, err
	}
	return h.funds, nil
}

// goesRow is a row's keys.
type goesRow struct {
	line, scenario, month int
}

// read checks a row and reads its keys; rates (one per Coupon tenor) and
// the returns of the funds at fundCols (rets, one per fund: its Price plus
// its Income) when not nil. Month 0's fund cells are not read.
func (h *goesHeader) read(cr *csv.Reader, rec []string, rates []float64, fundCols [][2]int, rets []float64, priceOnly bool) (goesRow, error) {
	line, _ := cr.FieldPos(0)
	row := goesRow{line: line}
	if len(rec) != len(h.headings) {
		return row, fmt.Errorf("%s: row %d: %d cells, but the header has %d columns", h.path, line, len(rec), len(h.headings))
	}
	whole := func(col int, what string) (int, error) {
		s := strings.TrimSpace(rec[col])
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return 0, goesFail(h.path, line, h.headings[col], "%q must be a whole number (the %s)", s, what)
		}
		return n, nil
	}
	var err error
	if row.scenario, err = whole(h.scenario, "scenario number"); err != nil {
		return row, err
	}
	if row.month, err = whole(h.month, "projection month"); err != nil {
		return row, err
	}
	if row.month > yamlx.MaxMonths { // before a scenario's months grow to it
		return row, goesFail(h.path, line, h.headings[h.month], "%v", yamlx.OverLimit("month", row.month, yamlx.MaxMonths, "a projection runs at most that many months"))
	}
	num := func(col int) (float64, error) {
		s := strings.TrimSpace(rec[col])
		x, err := yamlx.ParseFinite(s)
		if err != nil {
			return 0, goesFail(h.path, line, h.headings[col], "%q is not a %s", s, yamlx.Number(err))
		}
		return x, nil
	}
	if rates != nil {
		for k, col := range h.tenorCols {
			if rates[k], err = num(col); err != nil {
				return row, err
			}
			if rates[k] <= -1 {
				return row, goesFail(h.path, line, h.headings[col], "the rate %s is -100%% or below", strings.TrimSpace(rec[col]))
			}
		}
	}
	if rets != nil && row.month > 0 {
		for j, cols := range fundCols {
			price, err := num(cols[0])
			if err != nil {
				return row, err
			}
			if priceOnly {
				if price <= -1 {
					return row, goesFail(h.path, line, h.headings[cols[0]], "the month's price return is -100%% or below")
				}
				rets[j] = price
				continue
			}
			income, err := num(cols[1])
			if err != nil {
				return row, err
			}
			if rets[j] = price + income; rets[j] <= -1 {
				return row, goesFail(h.path, line, h.headings[cols[0]], "the month's return, Price %s plus Income %s, is -100%% or below", strings.TrimSpace(rec[cols[0]]), strings.TrimSpace(rec[cols[1]]))
			}
		}
	}
	return row, nil
}

// goesScan is what the checking pass found.
type goesScan struct {
	h          *goesHeader
	first      int       // the first scenario's number
	firstLine  int       // its first row
	count      int       // scenarios
	months     int       // the last month, the same in every scenario
	startRates []float64 // the first scenario's month 0, on h.tenors
	sha256     string
}

// scanGOES reads the whole file once, checking every row: its layout, its
// numbers, the scenarios' order and months; the scenario count and months
// are checked against the limits before anything grows.
func scanGOES(path string, priceOnly bool) (*goesScan, error) {
	f, err := yamlx.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	hash := sha256.New()
	cr, h, err := openGOES(io.TeeReader(f, hash), path, priceOnly)
	if err != nil {
		return nil, err
	}
	s := &goesScan{h: h, months: -1}
	rates := make([]float64, len(h.tenors))
	rets := make([]float64, len(h.funds))
	prev := goesRow{scenario: -1, month: -1}
	scCol, mCol := h.headings[h.scenario], h.headings[h.month]
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		r, err := h.read(cr, rec, rates, h.fundCols, rets, priceOnly)
		if err != nil {
			return nil, err
		}
		switch {
		case s.count == 0 || r.scenario != prev.scenario:
			if s.count > 0 {
				if r.scenario != prev.scenario+1 {
					return nil, goesFail(path, r.line, scCol, "scenario %d follows scenario %d; the scenarios must rise by 1, each scenario's rows together", r.scenario, prev.scenario)
				}
				if prev.month != s.months {
					return nil, goesFail(path, r.line, mCol, "scenario %d ends at month %d, scenario %d at month %d; every scenario has the same months", prev.scenario, prev.month, s.first, s.months)
				}
			} else {
				s.first, s.firstLine = r.scenario, r.line
				if r.scenario < 1 {
					return nil, goesFail(path, r.line, scCol, "scenario %d: scenarios are numbered from 1", r.scenario)
				}
			}
			s.count++
			if s.count > yamlx.MaxScenarios { // before the selection grows to it
				return nil, goesFail(path, r.line, scCol, "%v", yamlx.OverLimit("scenarios", s.count, yamlx.MaxScenarios, "the engine reads at most that many scenarios; split the file"))
			}
			if r.month != 0 {
				return nil, goesFail(path, r.line, mCol, "scenario %d starts at month %d; each scenario starts at month 0", r.scenario, r.month)
			}
			if s.count == 1 {
				s.startRates = slices.Clone(rates)
			}
		case r.month != prev.month+1:
			return nil, goesFail(path, r.line, mCol, "month %d follows month %d in scenario %d; the months rise by 1", r.month, prev.month, r.scenario)
		}
		if s.count == 1 {
			s.months = r.month
		} else if r.month > s.months {
			return nil, goesFail(path, r.line, mCol, "scenario %d runs past month %d, the last month of scenario %d; every scenario has the same months", r.scenario, s.months, s.first)
		}
		prev = r
	}
	if s.count == 0 {
		return nil, fmt.Errorf("%s: row 2: the file has no scenarios, only its header", path)
	}
	if prev.month != s.months {
		return nil, goesFail(path, prev.line, mCol, "scenario %d ends at month %d, scenario %d at month %d; every scenario has the same months", prev.scenario, prev.month, s.first, s.months)
	}
	s.sha256 = hex.EncodeToString(hash.Sum(nil))
	return s, nil
}

// goesKinds are the three readers: each checks the scenarios a kind of
// file holds and returns the file's scenario numbers the set is, given the
// list asked for ("" all).
var goesKinds = map[string]func(s *goesScan, list string) ([]int, error){
	GOESStochastic:    readStochastic,
	GOESExclusionTest: readExclusionTest,
	GOESScenario12:    readScenario12,
}

// readStochastic: scenarios numbered from 1; the list any of them.
func readStochastic(s *goesScan, list string) ([]int, error) {
	if s.first != 1 {
		return nil, fmt.Errorf("%s: a stochastic set's scenarios are numbered from 1, not %d", s.h.path, s.first)
	}
	return goesList(s, list)
}

// readExclusionTest: the 16 scenarios of VM-20 App1.F, numbered 1 to 16.
func readExclusionTest(s *goesScan, list string) ([]int, error) {
	if s.first != 1 || s.count != goesExclusionCount {
		return nil, fmt.Errorf("%s: an exclusion-test set is scenarios 1 to %d (VM-20 App1.F); the file has scenarios %d to %d", s.h.path, goesExclusionCount, s.first, s.first+s.count-1)
	}
	return goesList(s, list)
}

// readScenario12: a file of one scenario (scenario 12, as published on its
// own), or an exclusion-test file's scenario 12.
func readScenario12(s *goesScan, list string) ([]int, error) {
	if list != "" { // a list may name scenario 12 only
		all, nums, err := scenarios.ParseList(list)
		if err != nil {
			return nil, fmt.Errorf("scenarios: %w", err)
		}
		if !all && slices.ContainsFunc(nums, func(n int) bool { return n != goesDeterministic }) {
			return nil, fmt.Errorf("scenarios %s: set scenario_12 is scenario %d alone; give %d or leave scenarios blank", list, goesDeterministic, goesDeterministic)
		}
	}
	switch {
	case s.count == 1 && s.first == goesDeterministic:
		return []int{s.first}, nil
	case s.count == 1:
		return nil, goesFail(s.h.path, s.firstLine, s.h.headings[s.h.scenario], "the file's one scenario is scenario %d; set scenario_12 reads scenario %d (VM-20 7.G.1)", s.first, goesDeterministic)
	case s.first == 1 && s.count == goesExclusionCount:
		return []int{goesDeterministic}, nil
	}
	return nil, fmt.Errorf("%s: set scenario_12 reads a file of scenario 12 alone, or the %d exclusion-test scenarios; the file has scenarios %d to %d", s.h.path, goesExclusionCount, s.first, s.first+s.count-1)
}

// goesList is the list's scenarios of the file (numbered from 1), in the
// file's order.
func goesList(s *goesScan, list string) ([]int, error) {
	if list == "" {
		list = "all"
	}
	nums, err := scenarios.ResolveList(list, s.count, filepath.Base(s.h.path))
	if err != nil {
		return nil, fmt.Errorf("scenarios: %w", err)
	}
	nums = slices.Clone(nums)
	slices.Sort(nums)
	return nums, nil
}

// goesGen writes a GOES file's scenarios: built by the checking pass, it
// streams the file again while the scenarios are written, in order.
type goesGen struct {
	c        *Config
	scan     *goesScan
	picked   []int    // the file's scenario numbers written, in order
	indices  []string // the index columns written
	fundCols [][2]int // their published funds' Price and Income columns
	months   int
	start    time.Time // the typed start date, else the date in the file's name
	typed    bool
	note     string

	f    *os.File
	cr   *csv.Reader
	next int // the file position (0-based scenario) of the next unread row
	rets []float64
}

func newGOES(c *Config) (Generator, error) {
	g := &goesGen{c: c}
	s, err := scanGOES(c.GOES.File, c.GOES.PriceOnly)
	if err != nil {
		return nil, err
	}
	g.scan = s
	if g.picked, err = goesKinds[c.GOES.Set](s, c.GOES.Scenarios); err != nil {
		return nil, err
	}
	g.months = s.months
	if c.Months > 0 {
		if c.Months > s.months {
			return nil, fmt.Errorf("months %d: %s has months 0 to %d; give at most %d, or leave months blank", c.Months, filepath.Base(c.GOES.File), s.months, s.months)
		}
		g.months = c.Months
	}
	if g.months < 1 {
		return nil, fmt.Errorf("%s: the scenarios hold month 0 only; a GOES file runs at least one month", c.GOES.File)
	}
	// The start: the typed date, else the date in the file's name
	// (Describe has said so and stopped when there is neither).
	g.start, g.typed = c.ValuationDate, !c.ValuationDate.IsZero()
	if !g.typed {
		g.start, _ = GOESFileDate(c.GOES.File)
	}
	h := s.h
	// A published fund by its name, or by its name as an index column.
	fund := func(published string) (int, bool) {
		for j, f := range h.funds {
			if strings.EqualFold(f, published) || strings.EqualFold(goesIndexName(f), published) {
				return j, true
			}
		}
		return 0, false
	}
	var errs []error
	if c.GOES.Funds == nil {
		if c.Output.Index != "" {
			for j, f := range h.funds {
				name := goesIndexName(f)
				if !validIndex(name) || slices.Contains(g.indices, name) {
					errs = append(errs, fmt.Errorf("%s: fund %q cannot be written as the index %q (letters, digits and _, each once): name it under funds", c.GOES.File, f, name))
					continue
				}
				g.indices, g.fundCols = append(g.indices, name), append(g.fundCols, h.fundCols[j])
			}
		}
	} else if c.Output.Index != "" {
		type pick struct {
			name string
			at   int
		}
		var picks []pick
		for name, published := range c.GOES.Funds {
			at, ok := fund(published)
			if !ok {
				errs = append(errs, fmt.Errorf("funds: %s ← %q: %s has no such fund (its funds: %s)", name, published, filepath.Base(c.GOES.File), orNone(h.funds)))
				continue
			}
			picks = append(picks, pick{name, at})
		}
		slices.SortFunc(picks, func(a, b pick) int {
			if a.at != b.at {
				return a.at - b.at
			}
			return strings.Compare(a.name, b.name)
		})
		for _, p := range picks {
			g.indices, g.fundCols = append(g.indices, p.name), append(g.fundCols, h.fundCols[p.at])
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	if c.Output.Index != "" && len(g.indices) == 0 {
		return nil, fmt.Errorf("output.index: %s has no fund columns, so no index levels are written; remove output.index", filepath.Base(c.GOES.File))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "GOES %s set imported from %s (sha256 %s), starting %s (%s)", c.GOES.Set, filepath.Base(c.GOES.File), s.sha256, g.start.Format(yamlx.DateLayout), g.startFrom())
	if a := goesAssumed(c.GOES.Set); a != "" {
		fmt.Fprintf(&b, "; %s", a)
	}
	if c.Output.Index == "" && len(h.funds) > 0 {
		fmt.Fprintf(&b, ". No index file is named, so the file's funds (%s) are not written", strings.Join(h.funds, ", "))
	}
	g.note = b.String()
	g.rets = make([]float64, len(g.fundCols))
	return g, nil
}

// startFrom says where the start date came from.
func (g *goesGen) startFrom() string {
	if g.typed {
		return "the start date typed"
	}
	return "the date in the file's name"
}

// goesAssumed is the limitation a set of the kind carries: the stochastic
// file's layout is assumed (GOESUnchecked); "" for the others.
func goesAssumed(set string) string {
	if set == GOESStochastic {
		return GOESUnchecked
	}
	return ""
}

// goesIndexName is a published fund's name as an index column (letters,
// digits and _): every run of other characters an underscore, so "Large
// Cap" is written as Large_Cap when funds does not name it.
func goesIndexName(fund string) string {
	var b strings.Builder
	gap := false
	for _, r := range fund {
		if r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			if gap && b.Len() > 0 {
				b.WriteByte('_')
			}
			gap = false
			b.WriteRune(r)
		} else {
			gap = true
		}
	}
	return b.String()
}

func orNone(xs []string) string {
	if len(xs) == 0 {
		return "none"
	}
	return strings.Join(xs, ", ")
}

func (g *goesGen) Name() string { return "goes_import" }
func (g *goesGen) sequential()  {}

func (g *goesGen) Plan() Plan {
	p := Plan{Generator: "goes_import", Scenarios: len(g.picked), Months: g.months, Tenors: g.scan.h.tenors,
		Rates:   scenarios.RateDefinition{Type: scenarios.RatePar, Compounding: scenarios.CompoundSemiannual},
		Indices: g.indices, Note: g.note, StartDate: g.start, StartRates: g.scan.startRates,
		StartNote: fmt.Sprintf("The scenarios start on %s, %s.", g.start.Format("2 Jan 2006"), g.startFrom())}
	if a := goesAssumed(g.c.GOES.Set); a != "" {
		p.Assumed = strings.ToUpper(a[:1]) + a[1:] + "."
	}
	for _, n := range g.picked {
		p.ScenarioNames = append(p.ScenarioNames, scenarios.GOESScenarioName(g.c.GOES.Set, n))
	}
	p.Published = slices.Clone(g.picked)
	return p
}

// Generate reads the k-th picked scenario: the rows before it skipped, its
// months 0 to the plan's read, the rest of it skipped. The checking pass
// fixed the file's shape; a row out of it means the file changed since.
func (g *goesGen) Generate(k int, out *ScenarioBuf) error {
	s, h := g.scan, g.scan.h
	if g.f == nil {
		f, err := yamlx.Open(g.c.GOES.File)
		if err != nil {
			return err
		}
		cr, _, err := openGOES(f, g.c.GOES.File, g.c.GOES.PriceOnly)
		if err != nil {
			f.Close()
			return err
		}
		g.f, g.cr = f, cr
	}
	want := g.picked[k-1] - s.first // its position in the file
	if want < g.next {
		return fmt.Errorf("internal error: scenario %d read out of order", g.picked[k-1])
	}
	changed := func(line int) error {
		return fmt.Errorf("%s: row %d: the file changed while it was read; import it again", h.path, line)
	}
	perScenario := s.months + 1
	for skip := (want - g.next) * perScenario; skip > 0; skip-- {
		if _, err := g.cr.Read(); err != nil {
			line, _ := g.cr.FieldPos(0)
			return changed(line)
		}
	}
	for t := 0; t < perScenario; t++ {
		rec, err := g.cr.Read()
		if err != nil {
			line, _ := g.cr.FieldPos(0)
			return changed(line)
		}
		if t > g.months {
			continue
		}
		r, err := h.read(g.cr, rec, out.Rates[t], g.fundCols, g.rets, g.c.GOES.PriceOnly)
		if err != nil {
			return err
		}
		if r.scenario != g.picked[k-1] || r.month != t {
			return changed(r.line)
		}
		if out.Levels == nil {
			continue
		}
		for j := range g.fundCols {
			if t == 0 {
				out.Levels[0][j] = 1
			} else {
				out.Levels[t][j] = out.Levels[t-1][j] * (1 + g.rets[j])
			}
		}
	}
	g.next = want + 1
	return nil
}

// Close closes the file the writing pass reads.
func (g *goesGen) Close() error {
	if g.f == nil {
		return nil
	}
	err := g.f.Close()
	g.f, g.cr = nil, nil
	return err
}
