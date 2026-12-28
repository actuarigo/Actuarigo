package gui

// Rate tables on the product page (SPEC_E2b): the lapse block and the
// withdrawals read their rates from a table file (SPEC_E1c's
// lapse.rates_table and <prefix>partial_withdrawal_table) in place of the
// typed rates, drawn inside their widgets (web/ratetable.js).
//
//	POST /api/rate-table/check {line, key, file, columns}
//	POST /api/rate-table/check {portfolio, class, key, file}   an asset class key's table (classtable.go)
//
// answers what the table's columns read (matched by header, mapped under
// columns, or unknown), the table's load errors as a run gives them, and
// how many of the line's in-force records find no row, by combination,
// with the input's blank meaning they run at instead (TB D10). It
// reads the table with the loader (assumptions.LoadRateTable) and the
// records through the in-force reader the summary uses; it never runs a
// projection. A pure function of the files, cached by their modification
// times. The block's read-back (rateTableWords) adds "All N records find
// their rows." from the same check.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// rateTableKeys are the rate table keys, each beside the vector key it
// replaces.
var rateTableKeys = map[string]string{
	"lapse.rates_table":                      lapseRatesKey,
	fdaContract + "partial_withdrawal_table": fdaContract + "partial_withdrawal_by_policy_year",
	fiaContract + "partial_withdrawal_table": fiaContract + "partial_withdrawal_by_policy_year",
	ulPrefix + "partial_withdrawal_table":    ulPrefix + "partial_withdrawal_by_policy_year",
	iulPrefix + "partial_withdrawal_table":   iulPrefix + "partial_withdrawal_by_policy_year",
}

// lapseTableKey is the lapse block's table key.
const lapseTableKey = "lapse.rates_table"

// widgetWithdrawals draws a product's partial withdrawals on its page
// (UI01_4d): the grid by policy year with Import CSV in its toolbar, or,
// once a table is imported, the table file's row with its columns and
// warnings (web/ratetable.js).
const widgetWithdrawals = "withdrawals"

// How a table column is read.
const (
	readMatched = "matched" // its header names an in-force field or attribute
	readMapped  = "mapped"  // columns maps it to one
	readUnknown = "unknown" // neither: pick one
	readPending = "pending" // no in-force file yet: matched once one is chosen
	readYear    = "year"    // policy_year: the rate's year
	readRate    = "rate"    // rate: the rate itself
)

type rateTableCheckReq struct {
	Line    string            `json:"line"`
	Key     string            `json:"key"`
	File    string            `json:"file" path:"file"`
	Columns map[string]string `json:"columns"`
	// Portfolio and Class name an asset class whose key's table is
	// checked against its holdings instead of a line's records
	// (classtable.go).
	Portfolio string `json:"portfolio,omitempty"`
	Class     string `json:"class,omitempty"`
	// Shape and Between are a from_table pick's (TB2a: any key's table,
	// checkFromTable): list, number or text (blank: a list when the key
	// is read over time, text when its field is a choice, else a number),
	// and how a list reads between its rows.
	Shape   string `json:"shape,omitempty"`
	Between string `json:"between,omitempty"`
	// Rule is, for a rule's own table (a Varies by row on Table), the
	// rule's conditions as the file writes them ({plan: UL20}): only the
	// records it matches are counted.
	Rule map[string]any `json:"rule,omitempty"`
}

// rateTableColumnRead is one column of the table and how it is read: How
// (readMatched, ...), the in-force field or attribute (Field) and the
// in-force file's column it is read from (Source, "" for none).
type rateTableColumnRead struct {
	Header string `json:"header"`
	How    string `json:"how"`
	Field  string `json:"field,omitempty"`
	Source string `json:"source,omitempty"`
}

// rateTableCheck is the check's answer. Columns are the table's, in file
// order (none when its header cannot be read); Options the in-force
// fields and attributes a column can be mapped to; Errors the table's
// load errors; NoFile the line has no in-force file. Checked says the
// records were read against the table: Records of them, Missing without a
// row, by combination (Combos, the run's message's).
type rateTableCheck struct {
	File      string                `json:"file"`
	Columns   []rateTableColumnRead `json:"columns"`
	Options   []string              `json:"options"`
	Errors    []string              `json:"errors"`
	NoFile    bool                  `json:"no_file"`
	Checked   bool                  `json:"checked"`
	Records   int                   `json:"records"`
	Missing   int                   `json:"missing"`
	Combos    []tableMissCombo      `json:"combos"`
	Truncated bool                  `json:"truncated,omitempty"`
	// Blank is what a record with no row runs at (TB D10): the input's
	// blank meaning in words, as its schema field declares it ("no
	// lapses").
	Blank          string                        `json:"blank"`
	FirstValueOnly []assumptions.TableFirstIndex `json:"first_value_only,omitempty"`
}

// rateTableCheck answers POST /api/rate-table/check.
func (s *Server) rateTableCheck(r *http.Request) (any, error) {
	req, err := decode[rateTableCheckReq](r)
	if err != nil {
		return nil, err
	}
	return s.checkRateTable(req)
}

// checkRateTable is the check of a line's table (see the file comment).
func (s *Server) checkRateTable(req rateTableCheckReq) (*rateTableCheck, error) {
	if req.Portfolio != "" {
		return s.checkClassTable(req) // an asset class key's table (TB1b)
	}
	_, rateKey := rateTableKeys[req.Key]
	if !rateKey && strings.TrimSpace(req.Key) == "" {
		return nil, errors.New("name the key whose table is checked")
	}
	model := s.modelPath()
	if model == "" {
		return nil, errNoModel
	}
	lines, err := projectionLines(model)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(lines, func(l lineForm) bool { return l.Name == req.Line })
	if i < 0 {
		return nil, fmt.Errorf("the model has no product %q", req.Line)
	}
	line, dir := lines[i], filepath.Dir(model)
	base := resolve(dir, line.Assumptions)
	file := strings.TrimSpace(req.File)
	if file == "" {
		return nil, errors.New("choose the table's CSV file")
	}
	blankKey := req.Key
	if rateKey {
		blankKey = rateTableKeys[req.Key]
	}
	out := &rateTableCheck{File: file, Columns: []rateTableColumnRead{}, Options: assumptions.RateTableBuiltins(), Errors: []string{}, Combos: []tableMissCombo{}, Blank: blankWords(blankKey)}
	var sum *inforceSummary
	if line.Inforce == "" {
		out.NoFile = true
	} else if sum, err = s.summaryFor("", "", line.Name); err != nil || sum.Error != "" {
		sum = nil
	}
	if sum != nil {
		out.Options = append(out.Options, sum.AttrNames...)
	}
	if _, ok := assumptions.StandardInputOf(req.Key); ok {
		// A standard table (TB5): read as its input reads it, then the
		// line's records against its key columns (D10, D12: the amber
		// field), as a from_table pick's.
		t, err := assumptions.LoadStandardTable(req.Key, assumptions.TablePath(base, file), req.Between)
		if err != nil {
			out.Errors = append(out.Errors, splitErr(err)...)
			return out, nil
		}
		if out.NoFile || sum == nil {
			return out, nil
		}
		cov, err := s.tableCoverage(t, rateTableCheckReq{Line: req.Line, Key: req.Key + "\x00standard\x00" + req.Between, File: file, Columns: req.Columns}, line, dir, base)
		if err != nil {
			out.Errors = append(out.Errors, uiErr(err))
			return out, nil
		}
		out.covered(cov)
		return out, nil
	}
	if !rateKey {
		return s.checkFromTable(out, req, sum, line, dir, base)
	}
	header, err := tableHeader(s.files(), resolve(filepath.Dir(base), file))
	if err != nil {
		out.Errors = append(out.Errors, fmt.Sprintf("%s %s: %v", req.Key, file, err))
		return out, nil
	}
	unknown := false
	for _, h := range header {
		c := readColumn(strings.TrimSpace(h), req.Columns, sum, out.NoFile)
		unknown = unknown || c.How == readUnknown
		out.Columns = append(out.Columns, c)
	}
	t, err := assumptions.LoadRateTable(base, file, req.Key, req.Columns)
	if err != nil {
		for _, m := range splitErr(err) {
			// An unknown header is the column table's to show (a picker).
			if !strings.Contains(m, "is not a field of this product's in-force file") {
				out.Errors = append(out.Errors, m)
			}
		}
		return out, nil
	}
	if out.NoFile || unknown || sum == nil {
		return out, nil
	}
	cov, err := s.tableCoverage(t, req, line, dir, base)
	if err != nil {
		out.Errors = append(out.Errors, uiErr(err))
		return out, nil
	}
	out.covered(cov)
	return out, nil
}

// covered fills the check's answer from a coverage.
func (out *rateTableCheck) covered(cov coverage) {
	out.Checked, out.Records, out.Missing, out.Truncated = true, cov.records, cov.missing, cov.truncated
	out.Combos = comboWords(cov.combos)
}

// tableMissCombo is a combination of key values records found no row for,
// with Words, its key values in the page's words ("plan UL30": labels,
// never engine key names; TB2a's tooltip).
type tableMissCombo struct {
	assumptions.TableMissCombo
	Words string `json:"words"`
}

// comboWords are the combinations with their words.
func comboWords(cs []assumptions.TableMissCombo) []tableMissCombo {
	out := []tableMissCombo{}
	for _, c := range cs {
		out = append(out, tableMissCombo{TableMissCombo: c, Words: labelInSentence(plainMessage(c.Combo), false)})
	}
	return out
}

// checkFromTable is the check of a from_table pick on any key (TB2a, D12:
// the amber field): the table read as the run reads that key's
// (assumptions.LoadFromTable; a list with the indexes the key declares
// when it is read over time), then the line's records against it.
func (s *Server) checkFromTable(out *rateTableCheck, req rateTableCheckReq, sum *inforceSummary, line lineForm, dir, base string) (*rateTableCheck, error) {
	ix, overTime := assumptions.OverTimeKeys()[req.Key]
	field, _ := fieldByKey(req.Key)
	words := field.Kind == kindVChoice // the field holds one of its options, not a number
	shape := req.Shape
	if shape == "" {
		shape = assumptions.FromTableNumber
		if overTime {
			shape = assumptions.FromTableList
		} else if words {
			shape = assumptions.FromTableText
		}
	}
	var t *assumptions.RateTable
	var err error
	if len(req.Rule) > 0 {
		t, err = assumptions.LoadRuleTable(base, out.File, req.Key, shape, ix, req.Rule, req.Between)
	} else {
		t, err = assumptions.LoadFromTable(base, out.File, req.Key, shape, ix, req.Columns, req.Between)
	}
	if err == nil && words {
		err = t.CheckChoices(req.Key, field.Options)
	}
	if err != nil {
		out.Errors = append(out.Errors, uiTexts(err)...)
		return out, nil
	}
	// A file picked by a native table input is read on its own axes.
	// The inferred scalar check can still describe its keys, but its
	// truncation is not how the run reads the table.
	native := assumptions.TablePickHasFile(req.Key) || req.Key == "treaty.rates"
	if !native || req.Shape == assumptions.FromTableText {
		out.FirstValueOnly = t.FirstValueOnly()
	}
	if out.NoFile || sum == nil {
		return out, nil
	}
	rule, _ := json.Marshal(req.Rule)
	cov, err := s.tableCoverage(t, rateTableCheckReq{Line: req.Line, Key: req.Key + "\x00" + shape + "\x00" + req.Between + "\x00" + string(rule), File: req.File, Columns: req.Columns}, line, dir, base)
	if err != nil {
		out.Errors = append(out.Errors, uiErr(err))
		return out, nil
	}
	out.covered(cov)
	return out, nil
}

// blankWords is a key's blank meaning in words, as its schema field
// declares it: Blank, else its default for a defaulted key, else none.
func blankWords(key string) string {
	f, _ := fieldByKey(key)
	switch {
	case f.Blank != "":
		return f.Blank
	case f.Defaulted && f.Default != nil:
		if xs, ok := f.Default.([]any); !ok || len(xs) > 0 {
			return fmt.Sprint(f.Default)
		}
	}
	return "none"
}

// tableHeader is a CSV's first row.
func tableHeader(files Files, path string) ([]string, error) {
	f, err := files.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cr := yamlx.NewCSVReader(f)
	cr.FieldsPerRecord = -1
	rec, err := cr.Read()
	if err == io.EOF {
		return nil, errors.New("the file is empty: it needs a header and at least one row")
	}
	return rec, err
}

// readColumn is how a table column is read: policy_year and rate by name,
// a header columns maps, a header naming an in-force field or a declared
// attribute (matched), else unknown; with no in-force file, every key
// column is pending.
func readColumn(h string, columns map[string]string, sum *inforceSummary, noFile bool) rateTableColumnRead {
	c := rateTableColumnRead{Header: h}
	switch l := strings.ToLower(h); {
	case slices.Contains(assumptions.PolicyTableIndexes(), l) && (l != assumptions.IndexIssueAge || !slices.ContainsFunc(slices.Collect(maps.Keys(columns)), func(k string) bool { return strings.EqualFold(k, h) })):
		// An index column (policy_year, attained_age, calendar_year,
		// projection_year: TB1a), what the rows step along.
		c.How = readYear
		return c
	case l == "rate":
		c.How = readRate
		return c
	}
	for k, to := range columns {
		if strings.EqualFold(k, h) {
			c.How, c.Field, c.Source = readMapped, to, sourceColumn(sum, to)
			return c
		}
	}
	field, builtin, ok := assumptions.RateTableField(h)
	switch {
	case noFile:
		c.How = readPending
		if ok {
			c.Field = field
		}
	case ok && (builtin || sum != nil && slices.Contains(sum.AttrNames, field)):
		c.How, c.Field, c.Source = readMatched, field, sourceColumn(sum, field)
	default:
		c.How = readUnknown
	}
	return c
}

// sourceColumn is the in-force file's column a field or attribute is read
// from ("" when none, or a constant).
func sourceColumn(sum *inforceSummary, field string) string {
	if sum == nil {
		return ""
	}
	if mp := sum.Mapped[field]; mp != nil && len(mp.Columns) > 0 {
		return strings.Join(mp.Columns, ", ")
	}
	return sum.AttrColumns[field]
}

// coverage is how many of a line's records find no row in a table.
type coverage struct {
	records, missing int
	combos           []assumptions.TableMissCombo
	truncated        bool
}

// coverageKey identifies a check's inputs: the files and their
// modification times, the key and the columns map.
type coverageKey struct {
	table, inforce, layout, product, key, columns string
	keep                                          string // the line's keep_records, as JSON
	tt, it, lt                                    time.Time
	allowDuplicateIDs                             bool
}

// coverageCache keeps the checks read, by their inputs; emptied when it
// holds coverageCacheMax.
var coverageCache = struct {
	sync.Mutex
	m map[coverageKey]coverage
}{m: map[coverageKey]coverage{}}

const coverageCacheMax = 64

// tableCoverage reads the line's in-force records against the table, up
// to summaryMaxRecords, as the run's in-force reader holds back the ones
// without a row (assumptions.TableMisses).
func (s *Server) tableCoverage(t *assumptions.RateTable, req rateTableCheckReq, line lineForm, dir, base string) (coverage, error) {
	inforce, layoutPath := resolve(dir, line.Inforce), resolve(dir, line.InforceLayout)
	tablePath := resolve(filepath.Dir(base), req.File)
	files := s.files()
	ts, err1 := files.Stat(tablePath)
	is, err2 := files.Stat(inforce)
	ls, err3 := files.Stat(layoutPath)
	if err := errors.Join(err1, err2, err3); err != nil {
		return coverage{}, err
	}
	var cols []string
	for _, k := range slices.Sorted(maps.Keys(req.Columns)) {
		cols = append(cols, k+"\x00"+req.Columns[k])
	}
	// The rows the line uses: the run reads only the records its
	// keep_records keep, so the check counts only those.
	keepRaw, err := json.Marshal(line.KeepRecords)
	if err != nil {
		return coverage{}, err
	}
	var keep []projection.KeepRule
	if len(line.KeepRecords) > 0 {
		if keep, err = projection.ParseKeepRecords(keepRaw); err != nil {
			return coverage{}, err
		}
	}
	key := coverageKey{tablePath, inforce, layoutPath, line.Product, req.Key, strings.Join(cols, "\x01"), string(keepRaw), ts.ModTime(), is.ModTime(), ls.ModTime(), line.AllowDuplicateIDs}
	coverageCache.Lock()
	c, ok := coverageCache.m[key]
	coverageCache.Unlock()
	if ok {
		return c, nil
	}
	misses := t.Misses()
	truncated, err := eachRecord(files, line, inforce, layoutPath, keep, func(mp *projection.ModelPoint) bool {
		p := mp.Policy()
		if !t.Applies(p) {
			return false // a rule's table: a record the rule does not match
		}
		c.records++
		misses.Add(p, mp.ID)
		return c.records >= summaryMaxRecords
	})
	if err != nil {
		return coverage{}, err
	}
	c.truncated = truncated
	c.missing, c.combos = misses.Summary()
	coverageCache.Lock()
	if len(coverageCache.m) >= coverageCacheMax {
		clear(coverageCache.m)
	}
	coverageCache.m[key] = c
	coverageCache.Unlock()
	return c, nil
}

// eachRecord reads a line's in-force records (the file inforce, read
// with the layout at layoutPath) as the run's reader does, its product's
// checks and the keep_records rules keep given, and hands each to each,
// until each says stop or summaryMaxRecords have been read: truncated
// then.
func eachRecord(files Files, line lineForm, inforce, layoutPath string, keep []projection.KeepRule, each func(*projection.ModelPoint) (stop bool)) (truncated bool, err error) {
	lay, err := projection.LoadInforceLayout(layoutPath)
	if err != nil {
		return false, err
	}
	f, err := files.Open(inforce)
	if err != nil {
		return false, err
	}
	defer f.Close()
	rd, err := projection.NewInforceReader(bufio.NewReaderSize(f, 1<<20), lay)
	if err == nil && line.Product != "" && len(lay.MissingNeeds(line.Product, nil)) == 0 {
		err = rd.SetProduct(line.Product)
		if err == nil {
			err = rd.SetAllowDuplicateIDs(line.AllowDuplicateIDs)
		}
	}
	if err == nil {
		err = rd.SetKeep(line.Name, keep)
	}
	if err != nil {
		return false, err
	}
	rd.Reject = func(projection.Rejection) {} // the summary says what the file rejects
	for {
		if rd.Stats().Read >= summaryMaxRecords {
			return true, nil
		}
		mp, err := rd.Next()
		if err == io.EOF {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if each(&mp) {
			return true, nil
		}
	}
}

// tableValue reads a rate table key's value as the page holds it: the
// file, and the columns map (nil for none); file "" for none.
func tableValue(v any) (file string, columns map[string]string) {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x), nil
	case map[string]any:
		file, _ = x["file"].(string)
		if m, ok := x["columns"].(map[string]any); ok && len(m) > 0 {
			columns = map[string]string{}
			for h, to := range m {
				columns[h] = strings.TrimSpace(fmt.Sprint(to))
			}
		}
		return strings.TrimSpace(file), columns
	}
	return "", nil
}

// rateTableWords are a table's words, the start of its block's read-back:
// "Lapse rates come from lapse_ul.csv by plan code and issue state, by
// policy year; after its last year a policy keeps its last year's rate."
// what names the rates ("Lapse rates", "Withdrawals"), tail the last-year
// rule's words. The key columns are read through the loader (path: the
// document's, "" for none); a table that does not load is named alone
// (its errors are the check's).
func rateTableWords(what, tail string, value any, key, path string) string {
	file, columns := tableValue(value)
	by := ""
	if path != "" {
		if t, err := assumptions.LoadRateTable(path, file, key, columns); err == nil {
			var names []string
			for _, c := range t.Columns() {
				names = append(names, strings.ReplaceAll(c.Field, "_", " "))
			}
			if len(names) > 0 {
				by = " by " + joinAnd(names) + ","
			}
		}
	}
	return what + " come from " + filepath.Base(filepath.FromSlash(file)) + by + " " + tableIndexWords(path, file) + "; " + tail + "."
}

// tableIndexWords say what a rate table's rows step along, from its header
// (TB1a's index columns, in the header's order): "by attained age and
// policy year"; "by policy year" for a table with none of them, or one
// that cannot be read.
func tableIndexWords(path, file string) string {
	words := map[string]string{"policy_year": "policy year", "attained_age": "attained age", "calendar_year": "calendar year", "projection_year": "projection year"}
	if path == "" || file == "" {
		return "by policy year"
	}
	header, err := tableHeader(disk, yamlx.Rel(path, filepath.FromSlash(file)))
	if err != nil {
		return "by policy year"
	}
	var by []string
	for _, h := range header {
		if w, ok := words[strings.ToLower(strings.TrimSpace(h))]; ok {
			by = append(by, w)
		}
	}
	if len(by) == 0 {
		return "by policy year"
	}
	return "by " + joinAnd(by)
}

// describeWithdrawals is a product's partial withdrawals' read-back: value
// holds the vector key and its table key (rateTableKeys) as the page holds
// them, by full key; a value that is not such a map is the vector's own.
// From a table, the table's words; typed, the shares by policy year.
func describeWithdrawals(_ assumptionField, _ string, value any, key, path string) described {
	out := described{Errors: []describeError{}}
	tableKey := strings.TrimSuffix(key, "_by_policy_year") + "_table"
	vals, _ := value.(map[string]any)
	if _, ok := vals[key]; !ok {
		if _, ok := vals[tableKey]; !ok {
			vals = map[string]any{key: value}
		}
	}
	if file, _ := tableValue(vals[tableKey]); file != "" {
		out.Text = rateTableWords("Withdrawals", "after its last year, its last year's share", vals[tableKey], tableKey, path)
		return out
	}
	var xs []float64
	if vals[key] != nil {
		rules, err := decodeRules(vals[key])
		switch {
		case err != nil:
			return out
		case len(rules) > 1 || len(rules) == 1 && (len(rules[0].When) > 0 || rules[0].Raw != nil):
			out.Text = "Withdrawals vary by policy, on rules of their own."
			return out
		case len(rules) == 1:
			list, _ := rules[0].Value.([]any)
			for _, x := range list {
				f, ok := x.(float64)
				if !ok {
					return out
				}
				xs = append(xs, f)
			}
		}
	}
	if allZeros(xs) {
		out.Text = "No partial withdrawals."
		return out
	}
	out.Text = "Withdrawals take a share of the account value: " + yearRuns(xs) + "."
	return out
}

// coverageWords is the read-back's coverage sentence: "All 315 records find
// their rows." while every record of the line does; "" otherwise (the
// widget's warning box says which do not), or when it cannot tell.
func (s *Server) coverageWords(req describeRequest) string {
	if req.Line == "" {
		return ""
	}
	key, value := "", any(nil)
	m, _ := req.Value.(map[string]any)
	for k := range rateTableKeys {
		if v, ok := m[k]; ok && v != nil {
			key, value = k, v
		}
	}
	file, columns := tableValue(value)
	if key == "" || file == "" {
		return ""
	}
	c, err := s.checkRateTable(rateTableCheckReq{Line: req.Line, Key: key, File: file, Columns: columns})
	if err != nil || !c.Checked || c.Missing > 0 || c.Records == 0 || c.Truncated {
		return ""
	}
	if c.Records == 1 {
		return "The 1 record finds its row."
	}
	return fmt.Sprintf("All %d records find their rows.", c.Records)
}
