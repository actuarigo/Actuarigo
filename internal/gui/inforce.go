package gui

// GET /api/inforce/summary: what a line's in-force file holds, for the
// page's varies-by dimensions (the fields with more than one value), the
// lists' cross-references (how many records hold each strategy, guarantee
// or rider) and the In-force files page's totals. A pure function of the
// files, cached by their modification times.
//
// GET /api/layouts: the in-force layouts in the projection's inforce/
// folder and those its lines name, each described in plain words for the
// File formats page, as the projection package's loader reads them.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// summaryCap is the most distinct values listed per field; a field with
// more is "many".
const summaryCap = 50

// summaryMaxRecords is the most records read.
const summaryMaxRecords = 200000

// fieldSummary is one field's distinct values.
type fieldSummary struct {
	Values []string `json:"values"` // sorted; empty when Many
	Many   bool     `json:"many"`
	Count  int      `json:"count"` // distinct values (up to the cap + 1)
	// Blanks counts the records whose field is blank (a field's only).
	Blanks int `json:"blanks"`
	// Counts are how many rows hold each value, over every row read,
	// rejected ones too (Values and Blanks see only the rows that convert): the
	// value as the layout reads it (after its code tables), blank as "",
	// for up to summaryCap values (and blank, always); CountsMany when the
	// rows hold more (the values counted keep counting). Catalog fields
	// and attributes only.
	Counts     map[string]int `json:"counts,omitempty"`
	CountsMany bool           `json:"counts_many,omitempty"`
	// Min and Max are the lowest and highest value over every row read, of
	// a number field or an attribute whose every non-blank value is a
	// number; nil otherwise.
	Min *float64 `json:"min,omitempty"`
	Max *float64 `json:"max,omitempty"`
}

// inforceSummary is an in-force file's summary.
type inforceSummary struct {
	Line     string `json:"line,omitempty"`
	Inforce  string `json:"inforce"`
	Layout   string `json:"layout"`
	Records  int    `json:"records"`
	Rejected int    `json:"rejected"`
	// Truncated is set when the read stopped at summaryMaxRecords rows (or
	// records): everything here is of the first ones.
	Truncated bool                     `json:"truncated"`
	Fields    map[string]*fieldSummary `json:"fields"`
	// Sources are where the layout reads each catalog field it maps
	// (`column "CUR_RATE"`, "column 7", ...), by field.
	Sources map[string]string `json:"sources"`
	// HeldBy counts the records holding each name of a list field
	// (strategies, riders), by field then name.
	HeldBy map[string]map[string]int `json:"held_by"`
	// HeldRecords counts the records holding at least one name of a list
	// field (riders), by field.
	HeldRecords map[string]int `json:"held_records,omitempty"`
	// Ignored counts the list entries the layout's ignore lists dropped
	// from the records read, by field then code as the file writes it.
	Ignored map[string]map[string]int `json:"ignored,omitempty"`
	// PUAHeld counts the records holding paid-up additions (pua_face above
	// 0), by their dividend_option as read ("" for blank). Only while the
	// layout maps pua_face. No page reads it since the SPEC_V13 Dividends
	// widget went (UI01_5).
	PUAHeld map[string]int `json:"pua_held,omitempty"`
	// Dims are the varies-by conditions' values in the file, as a rule
	// writes them (male, female; preferred; smoker), by condition, and the
	// declared attributes' values (trimmed, a blank one its default), by
	// attribute.
	Dims map[string]*fieldSummary `json:"dims"`
	// AttrNames are the attributes the layout declares, in its order.
	AttrNames []string `json:"attr_names"`
	// NoColumn are the inputs the format reads from a column this file
	// lacks, with no column headed with the input's own name to read in
	// its place: each reads blank (the reader's Absent), by field name,
	// the format's order; NoColumnAttrs the attributes, by name. The page
	// names them in its one quiet note.
	NoColumn      []string `json:"no_column,omitempty"`
	NoColumnAttrs []string `json:"no_column_attrs,omitempty"`
	// NoColumnEntries are, by list field, the columns of a list read from
	// several that the file lacks, with no value for a blank: those
	// entries read blank, the list's other entries are read.
	NoColumnEntries map[string][]string `json:"no_column_entries,omitempty"`
	// AttrBlank are, by attribute, the format's default that an attribute
	// whose column the file lacks reads in every record (its column, in
	// AttrColumns, is the one the format names).
	AttrBlank map[string]string `json:"attr_blank,omitempty"`
	// Unused are the file's columns no field or attribute reads, in file
	// order: header names, or Column n in a file without a header row;
	// none for a fixed-width file (the layout wizard's unusedColumns).
	Unused []string `json:"unused"`
	// UnusedDims are what each column of Unused holds, over every row
	// read (blank rows and rows the format rejects too): its distinct
	// non-blank values (Count, Values, Many), its blank cells, and Min and
	// Max when every non-blank cell is a number; the Varies by list offers
	// them as the other columns in the file, a column of numbers to be
	// declared kind: number.
	UnusedDims map[string]*fieldSummary `json:"unused_dims"`
	// ColumnFacts are what every column of the file holds, by its name in
	// Columns, over every row read (blank rows and rows the format rejects
	// too): the in-force pickers' list (UI01_6c, widgets.js
	// inforceColumns) and its warnings.
	ColumnFacts map[string]*columnFact `json:"column_facts"`
	// AttrNumbers are the attributes the layout declares kind: number, in
	// its order: rules on them may give ranges.
	AttrNumbers []string `json:"attr_numbers"`
	// AttrColumns are the columns the layout reads each attribute from
	// (fieldSource's words), by attribute; none for a constant.
	AttrColumns map[string]string `json:"attr_columns"`
	// UsedBy are the lines whose in-force layout is this one (the
	// projection's, with the model only).
	UsedBy []string `json:"used_by,omitempty"`
	// Unmapped are the built-in rule conditions whose in-force field the
	// layout does not map, in rule order: rules on them never match.
	Unmapped []string `json:"unmapped"`
	// Totals are sums over the records read, as read (after the layout's
	// scales and code tables): policies, face, account_value,
	// annual_premium and premiums_paid (the records giving it; a blank is
	// rebuilt in the run), each times the policy count. A total whose
	// field the layout does not map is left out.
	Totals map[string]float64 `json:"totals"`
	// IssueAge is the lowest and highest issue age read.
	IssueAge *[2]int `json:"issue_age,omitempty"`
	// FirstReject is the first rejected record's line and reason.
	FirstReject string `json:"first_reject,omitempty"`
	// Missing are the characteristics the line's basis varies by that the
	// layout lacks (with a line only).
	Missing []missingChar `json:"missing,omitempty"`
	Error   string        `json:"error,omitempty"`
	// NoFile is set beside Error on an in-force line with no in-force file
	// yet (not a new-sales line), so the page tells "no file yet" from "a
	// file that cannot be read": its per-policy inputs say they can be read
	// once one is chosen.
	NoFile bool `json:"no_file,omitempty"`
	// First are the first rows' values of each field the layout maps, as
	// the engine reads them (after code tables and scales; lists joined by
	// |), up to firstRows, by field.
	First map[string][]string `json:"first"`
	// Mapped are where the layout reads each field it maps, by field.
	Mapped map[string]*fieldSource `json:"mapped"`
	// Columns are the file's columns, in file order (fileColumns' names);
	// none for a fixed-width file.
	Columns []string `json:"columns"`
	// Checks are the named checks on the fields the layout maps
	// (fileChecks).
	Checks []namedCheck `json:"checks"`
	// MidTerm is, with a line whose product holds index strategies, the
	// records the file gives as part-way through an index term
	// (termHistory.midTerm); nil when it cannot be told.
	MidTerm *int `json:"mid_term,omitempty"`
	// NeedsMissing are the fields the product needs that the layout does
	// not map (InforceLayout.MissingNeeds; with a line, on its basis when
	// it loads): the run cannot start. The file is then read with no
	// product's checks or defaults.
	NeedsMissing []string `json:"needs_missing"`
	// DefaultsConfirmed are the fields the layout's defaults_confirmed
	// names: taken as their defaults, accepted.
	DefaultsConfirmed []string `json:"defaults_confirmed"`
	// Varies are, with a line, the built-in characteristics its basis
	// varies by (uw_class, smoker, cohort ...), whether or not the layout
	// maps them.
	Varies []string `json:"varies,omitempty"`
	// Tables are, with a line, the keyed tables its basis loads
	// (assumptions.KeyedTablesOf): each one's file, key columns and the
	// key columns it has a composite block for.
	Tables []assumptions.KeyedTable `json:"tables,omitempty"`
	// ClassNote is, with a line, the product page's one note on the
	// file's (sex, smoker, class) combinations a keyed table its basis
	// reads has no block for (classnote.go, EM_2b): the run is refused at
	// load. Nil when every combination finds its rates.
	ClassNote *classNote `json:"class_note,omitempty"`
	// Strategies is the Index strategies row (strategiesrow.go), for a
	// layout reading strategies or a product taking them; with a line, on
	// its basis.
	Strategies *strategiesRow `json:"strategies,omitempty"`
	// Lists are the other list groups' rows (listrow.go), by the group's
	// codes' field, for a layout reading one or a product taking it; with
	// a line, on its basis.
	Lists map[string]*listRow `json:"lists,omitempty"`
	// Codes are the coded fields the layout reads from one column, by
	// field (codedfields.go): each code the column holds, its policies and
	// the value it reads as, the codes not matched (a run is refused).
	Codes map[string]*codedField `json:"codes,omitempty"`
	// Loans counts the records holding a policy loan at the valuation date
	// (loan_balance above 0), and of them those giving their own loan_rate,
	// while the layout maps loan_balance (the Policy loans block, loans.go).
	Loans *loanCounts `json:"loans,omitempty"`
	// Choices are the values of the coded fields whose values are the
	// line's (glwb_rider: its income rider designs, then none), by field;
	// with a line whose basis lists them.
	Choices map[string][]string `json:"choices,omitempty"`
	// terms counts the records for MidTerm, read in the same pass.
	terms termHistory
	// classes counts the records by their key into a keyed table (sex,
	// smoker, uw_class as the layout reads them), read in the same pass,
	// for ClassNote; nil when the layout gives a key field by rules or a
	// table (readsClasses).
	classes map[assumptions.TableKey]int
	// issued are the records read, for their issue dates and the values
	// new sales copy (GET /api/newsales/recent), read in the same pass and
	// cached with the summary.
	issued *issuedRecords
}

// appendNew appends v to list unless list holds it.
func appendNew(list []string, v string) []string {
	if slices.Contains(list, v) {
		return list
	}
	return append(list, v)
}

// loanCounts are the records with a loan, and of them those with a rate.
type loanCounts struct {
	Policies int `json:"policies"`
	WithRate int `json:"with_rate"`
}

// heldByFields are the list fields whose names the summary counts.
var heldByFields = []string{"strategies", "riders"}

type summaryKey struct {
	inforce, layout, product string
	allowDuplicateIDs        bool
}

// summaryCached is a summary and the stamps of the in-force file and the
// layout it was read from.
type summaryCached struct {
	stamps  [2]fileStamp
	summary *inforceSummary
}

// summaryCache holds the in-force summaries, one for each file, layout,
// product and duplicate IDs switch, each with the stamps of the two files
// it was read from (filestamp.go): a lookup stats the files, never reads
// them, and gives the summary only while both stamps are unchanged. A
// summary is kept only once confirmed (cacheSummary): the files' stamps
// the same before and after the read, and settled. Shared by the process's
// servers and bounded (summaryCacheEntries, the least recently used
// dropped): a summary of a large file is large.
var summaryCache = newLRU[summaryKey, summaryCached](summaryCacheEntries)

// summaryCacheEntries bounds summaryCache.
const summaryCacheEntries = 64

// cacheSummary keeps out, read from files whose stamps were before, when
// it is confirmed: both files' stamps are the same again now (nothing
// wrote them while they were read) and settled (stampSettled: a write
// later in the same tick of the clock changes the stamp).
func cacheSummary(files Files, key summaryKey, before [2]fileStamp, out *inforceSummary) {
	now := time.Now()
	fa, err1 := files.Stat(key.inforce)
	fb, err2 := files.Stat(key.layout)
	if err1 != nil || err2 != nil {
		return
	}
	after := [2]fileStamp{stampOf(fa), stampOf(fb)}
	if after != before || !after[0].settled(now) || !after[1].settled(now) {
		return
	}
	summaryCache.put(key, summaryCached{after, out})
}

// summarize reads an in-force file in a layout, for a product when one is
// known (its defaults and checks, InforceReader.SetProduct; "" reads with
// neither).
func summarize(files Files, inforce, layoutPath, product string, repeated ...bool) *inforceSummary {
	allowDuplicateIDs := len(repeated) > 0 && repeated[0]
	out := &inforceSummary{Inforce: inforce, Layout: layoutPath, Fields: map[string]*fieldSummary{}, HeldBy: map[string]map[string]int{}}
	fa, err1 := files.Stat(inforce)
	fb, err2 := files.Stat(layoutPath)
	if err1 != nil || err2 != nil {
		out.Error = "the in-force file or its layout cannot be read"
		return out
	}
	key := summaryKey{inforce, layoutPath, product, allowDuplicateIDs}
	before := [2]fileStamp{stampOf(fa), stampOf(fb)}
	if c, ok := summaryCache.get(key); ok && c.stamps == before {
		return c.summary
	}
	layout, err := projection.LoadInforceLayout(layoutPath)
	if err != nil {
		out.Error = uiErr(err)
		return out
	}
	f, err := files.Open(inforce)
	if err != nil {
		out.Error = uiErr(err)
		return out
	}
	defer f.Close()
	rd, err := projection.NewInforceReader(bufio.NewReaderSize(f, 1<<20), layout)
	// A layout that does not map a field the product needs is read with
	// no product's checks, so the page can show what it holds and what it
	// lacks.
	if product != "" {
		out.NeedsMissing = layout.MissingNeeds(product, nil)
	}
	if err == nil && product != "" && len(out.NeedsMissing) == 0 {
		err = rd.SetProduct(product)
		if err == nil {
			err = rd.SetAllowDuplicateIDs(allowDuplicateIDs)
		}
	}
	if err != nil {
		out.Error = uiErr(err)
		return out
	}
	counts, attrCounts := observeCounts(rd, layout)
	cols := fileColumns(files, inforce, layout)
	out.Unused = unusedInFile(files, inforce, layoutPath, layout)
	// A column the format names that this file lacks (a format kept when
	// another file was chosen): read from the column headed with the
	// input's name, which is then used, or blank (noColumn).
	// One whose column falls to the format's value for a blank reads that
	// value: its mapping stays, said absent (the page says what it reads).
	readFrom, valued := map[string]string{}, map[string][]string{}
	for _, a := range rd.Absent() {
		multi := false
		if m, ok := mappingOf(layout, a.Name); ok && !a.Attribute {
			multi = len(m.Columns) > 0 || len(m.Positions) > 0
		}
		switch {
		case a.ReadFrom != "":
			readFrom[a.Name] = a.ReadFrom
			out.Unused = slices.DeleteFunc(out.Unused, func(c string) bool { return c == a.ReadFrom })
		case a.Attribute && a.Blank != "":
			if out.AttrBlank == nil {
				out.AttrBlank = map[string]string{}
			}
			out.AttrBlank[a.Name] = a.Blank
		case a.Blank != "":
			valued[a.Name] = append(valued[a.Name], a.Heading) // a list's entries: each absent one
		case a.Attribute:
			out.NoColumnAttrs = appendNew(out.NoColumnAttrs, a.Name)
		case multi:
			if out.NoColumnEntries == nil {
				out.NoColumnEntries = map[string][]string{}
			}
			out.NoColumnEntries[a.Name] = append(out.NoColumnEntries[a.Name], a.Heading)
		default:
			out.NoColumn = appendNew(out.NoColumn, a.Name)
		}
	}
	// Every later pass over the file by heading (codes, strategies, lists)
	// reads the column the reader reads in place of an absent one.
	if len(readFrom) > 0 {
		layout = &projection.InforceLayout{Layout: layout.ReadingFrom(readFrom)}
	}
	unusedCounts, tallies := observeColumns(rd, cols, out.Unused)
	// The rows holding a description the strategies' code table lacks are
	// left out, so the rest reads: the strategies row resolves them.
	row := strategiesRowOf(files, inforce, layout, product)
	if row != nil && len(row.unknown()) > 0 {
		layout.AddLeaveOut("strategies", row.unknown()...)
	}
	out.Strategies = row
	out.Lists = listRowsOf(files, inforce, layout, product)
	for name, lr := range out.Lists {
		if len(lr.unknown) > 0 {
			layout.AddLeaveOut(name, lr.unknown...)
		}
	}
	out.Codes = codedFieldsOf(files, inforce, layout)
	rd.Reject = func(r projection.Rejection) {
		if row != nil {
			row.addRejection(r)
		}
		for _, lr := range out.Lists {
			lr.addRejection(r)
		}
		if out.Rejected == 0 {
			out.FirstReject = fmt.Sprintf("line %d: %s", r.Line, plainMessage(r.Reason))
		}
		out.Rejected++
	}
	names := layout.FieldNames()
	seen := map[string]map[string]bool{}
	blanks := map[string]int{}
	for _, n := range names {
		seen[n] = map[string]bool{}
	}
	out.Sources, out.Mapped, out.First = map[string]string{}, map[string]*fieldSource{}, map[string][]string{}
	for _, m := range layout.Mappings() {
		if c, ok := readFrom[m.Field]; ok {
			m.Column, m.Position = c, 0
		} else if slices.Contains(out.NoColumn, m.Field) && len(m.Columns) == 0 && len(m.Positions) == 0 {
			continue // read blank, as an input the format does not map
		}
		out.Sources[m.Field] = mappingSource(m)
		out.Mapped[m.Field] = sourceOf(m)
		out.Mapped[m.Field].Absent, out.Mapped[m.Field].AbsentColumns = valued[m.Field] != nil, valued[m.Field]
	}
	checks, terms := newFileChecks(layout), termHistory{}
	out.DefaultsConfirmed = layout.DefaultsConfirmed()
	out.terms = terms
	issued := newIssuedRecords(layout)
	out.issued = issued
	ridersMap, _ := mappingOf(layout, "riders")
	_, amountsMapped := mappingOf(layout, "rider_amounts")
	ridersPerItem := ridersMap.List != nil && amountsMapped // projection's rule (pairRiders)
	puaMapped := out.Mapped["pua_face"] != nil
	if puaMapped {
		out.PUAHeld = map[string]int{}
	}
	if readsClasses(layout) {
		out.classes = map[assumptions.TableKey]int{}
	}
	rd.OnRecord(func(get func(string) string) {
		issued.observe(get)
		if out.classes != nil {
			if k, ok := projection.ClassKey(get("sex"), get("smoker"), get("uw_class")); ok {
				out.classes[k]++
			}
		}
		checks.observe(get)
		for f := range out.Mapped {
			if len(out.First[f]) < firstRows {
				out.First[f] = append(out.First[f], get(f))
			}
		}
		for _, n := range names {
			if strings.TrimSpace(get(n)) == "" {
				blanks[n]++
			}
			s := seen[n]
			if len(s) > summaryCap {
				continue
			}
			s[get(n)] = true
		}
		if puaMapped {
			if x, err := yamlx.ParseFinite(strings.TrimSpace(get("pua_face"))); err == nil && x > 0 {
				out.PUAHeld[strings.TrimSpace(get("dividend_option"))]++
			}
		}
		for _, n := range heldByFields {
			v := get(n)
			if v == "" {
				continue
			}
			if out.HeldBy[n] == nil {
				out.HeldBy[n] = map[string]int{}
			}
			if n == "riders" {
				held := projection.HeldRiderNames(v, get("rider_amounts"), ridersPerItem)
				for _, name := range held {
					out.HeldBy[n][name]++
				}
				if len(held) > 0 {
					if out.HeldRecords == nil {
						out.HeldRecords = map[string]int{}
					}
					out.HeldRecords[n]++
				}
				continue
			}
			for _, item := range strings.Split(v, "|") {
				name, _, _ := strings.Cut(strings.TrimSpace(item), "=")
				if name != "" {
					out.HeldBy[n][name]++
				}
			}
		}
	})
	attrNames := layout.Attributes()
	attrSeen := map[string]map[string]bool{}
	for _, a := range attrNames {
		attrSeen[a] = map[string]bool{}
	}
	totals := newRecordTotals()
	if layout.Maps("loan_balance") {
		out.Loans = &loanCounts{}
	}
	for {
		if out.Records >= summaryMaxRecords || rd.Stats().Read >= summaryMaxRecords {
			out.Truncated = true
			break
		}
		mp, err := rd.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			out.Error = uiErr(err)
			break
		}
		out.Records++
		if out.Loans != nil && mp.Loans.Balance > 0 {
			out.Loans.Policies++
			if mp.Loans.Rate != nil {
				out.Loans.WithRate++
			}
		}
		totals.add(&mp)
		issued.add(&mp)
		terms.add(&mp)
		for _, a := range attrNames {
			if s := attrSeen[a]; len(s) <= summaryCap {
				s[strings.TrimSpace(mp.Attrs[a])] = true
			}
		}
	}
	out.Totals, out.IssueAge = totals.result(layout), totals.issueAge
	for _, e := range rd.Ignored() {
		if out.Ignored == nil {
			out.Ignored = map[string]map[string]int{}
		}
		if out.Ignored[e.Field] == nil {
			out.Ignored[e.Field] = map[string]int{}
		}
		out.Ignored[e.Field][e.Value] += e.Entries
	}
	for _, n := range names {
		fs := &fieldSummary{Count: len(seen[n]), Blanks: blanks[n]}
		if fs.Count > summaryCap {
			fs.Many = true
			fs.Values = []string{}
		} else {
			for v := range seen[n] {
				fs.Values = append(fs.Values, v)
			}
			sort.Strings(fs.Values)
		}
		out.Fields[n] = fs
	}
	out.Dims = map[string]*fieldSummary{}
	for dim, m := range ruleDimFields {
		fs := out.Fields[m["field"]]
		if fs == nil {
			continue
		}
		d := &fieldSummary{Many: fs.Many, Values: []string{}, Count: fs.Count}
		seenV := map[string]bool{}
		for _, v := range fs.Values {
			v = dimValue(dim, v)
			if v != "" && !seenV[v] {
				seenV[v] = true
				d.Values = append(d.Values, v)
			}
		}
		sort.Strings(d.Values)
		if dim == "issue_age" {
			sort.Slice(d.Values, func(i, j int) bool { return atoiOr(d.Values[i]) < atoiOr(d.Values[j]) })
		}
		d.Count = len(d.Values)
		if fs.Many {
			d.Count = fs.Count
		}
		out.Dims[dim] = d
	}
	out.AttrNames, out.Unmapped = attrNames, unmappedDims(layout)
	for _, a := range attrNames {
		out.Dims[a] = valueSummary(attrSeen[a])
		attrCounts[a].into(out.Dims[a])
	}
	for n, c := range counts {
		c.into(out.Fields[n])
	}
	// The rule conditions' records by value, as a rule writes the value
	// (TB2a: Varies by's rows say how many records each holds).
	for dim, m := range ruleDimFields {
		d, fs := out.Dims[dim], out.Fields[m["field"]]
		if d == nil || fs == nil || fs.Counts == nil {
			continue
		}
		d.Counts, d.CountsMany = map[string]int{}, fs.CountsMany
		for v, n := range fs.Counts {
			d.Counts[dimValue(dim, strings.TrimSpace(v))] += n
		}
	}
	out.UnusedDims = map[string]*fieldSummary{}
	for c, vc := range unusedCounts {
		out.UnusedDims[c] = vc.dim()
	}
	out.AttrNumbers, out.AttrColumns = layout.NumberAttributes(), map[string]string{}
	if out.AttrNumbers == nil {
		out.AttrNumbers = []string{}
	}
	for _, m := range layout.AttributeMappings() {
		if src := sourceOf(m); len(src.Columns) > 0 && !slices.Contains(out.NoColumnAttrs, m.Field) {
			out.AttrColumns[m.Field] = src.Columns[0] // one reading blank reads no column
		}
	}
	out.Checks, out.Columns = checks.result(), []string{}
	for _, c := range cols {
		out.Columns = append(out.Columns, c.Name)
	}
	out.ColumnFacts = columnFactsOf(layout, cols, tallies)
	if out.Error == "" {
		cacheSummary(files, key, before, out)
	}
	return out
}

// valueCounts counts a column's values over every row read (fieldSummary's
// Counts, Min and Max).
type valueCounts struct {
	counts   map[string]int
	many     bool
	number   bool // every non-blank value so far is a number
	min, max float64
	numbers  int // the non-blank values read
}

func newValueCounts(number bool) *valueCounts {
	return &valueCounts{counts: map[string]int{}, number: number}
}

func (c *valueCounts) add(v string) {
	// Blanks are counted past the cap too: a value read per record says
	// how many cells are blank.
	if _, ok := c.counts[v]; ok || len(c.counts) < summaryCap || strings.TrimSpace(v) == "" {
		c.counts[v]++
	} else {
		c.many = true
	}
	if !c.number || strings.TrimSpace(v) == "" {
		return
	}
	x, err := yamlx.ParseFinite(strings.TrimSpace(v))
	if err != nil {
		c.number = false
		return
	}
	if c.numbers == 0 || x < c.min {
		c.min = x
	}
	if c.numbers == 0 || x > c.max {
		c.max = x
	}
	c.numbers++
}

// into sets fs's Counts, CountsMany, Min and Max.
func (c *valueCounts) into(fs *fieldSummary) {
	if fs == nil || c == nil {
		return
	}
	fs.Counts, fs.CountsMany = c.counts, c.many
	if c.number && c.numbers > 0 {
		lo, hi := c.min, c.max
		fs.Min, fs.Max = &lo, &hi
	}
}

// observeColumns sets rd to count every row's cells in every column of
// cols (the file's): the columns of unused for the Varies by list (their
// values, by column name), and every column's tally (columnTally, by
// place).
func observeColumns(rd *projection.InforceReader, cols []layoutColumn, unused []string) (map[string]*valueCounts, []*columnTally) {
	out := map[string]*valueCounts{}
	at := map[int]*valueCounts{}
	tallies := make([]*columnTally, len(cols))
	for i, c := range cols {
		tallies[i] = &columnTally{}
		if slices.Contains(unused, c.Name) {
			at[i] = newValueCounts(true)
			out[c.Name] = at[i]
		}
	}
	if len(cols) == 0 {
		return out, tallies
	}
	rows := 0
	rd.OnRow(func(row []string) {
		if rows >= summaryMaxRecords {
			return
		}
		rows++
		for i, t := range tallies {
			v := ""
			if i < len(row) {
				v = strings.TrimSpace(row[i])
			}
			t.add(v)
			if c := at[i]; c != nil {
				c.add(v)
			}
		}
	})
	return out, tallies
}

// dimValue is a field's value as a rule on the condition dim writes it
// (male, preferred, smoker).
func dimValue(dim, v string) string {
	switch dim {
	case "sex":
		return normSex(v)
	case "uw_class":
		if c, err := assumptions.ParseUWClass(v); err == nil {
			return string(c)
		}
	case "smoker":
		if c, err := assumptions.ParseSmokerStatus(v); err == nil {
			return string(c)
		}
	}
	return v
}

// columnTally counts one column's cells: blank, filled, and of the filled
// those that do not read as a number (up to three of them named); the
// first number as the file writes it.
type columnTally struct {
	filled, blanks, bad int
	badValues           []string
	example             string
	dates               int // the filled cells that read as a date (dateLike)
}

// dateLike reports whether a cell reads as a date as in-force files write
// them (2026-01-31, 2026/01/31, 01/31/2026).
func dateLike(v string) bool {
	for _, f := range []string{"2006-01-02", "2006/01/02", "01/02/2006", "1/2/2006"} {
		if _, err := time.Parse(f, v); err == nil {
			return true
		}
	}
	return false
}

func (t *columnTally) add(v string) {
	if v == "" {
		t.blanks++
		return
	}
	t.filled++
	if _, err := yamlx.ParseFinite(v); err != nil {
		t.bad++
		if len(t.badValues) < 3 && !slices.Contains(t.badValues, v) {
			t.badValues = append(t.badValues, v)
		}
		if dateLike(v) {
			t.dates++
		}
		return
	}
	if t.example == "" {
		t.example = v
	}
}

// columnFact is what one column of the in-force file holds (the summary's
// ColumnFacts): its filled and blank cells, the filled ones that are not
// numbers (up to three named), and, for a column a catalog field reads,
// that field and, when its spec converts the cell (a scale or a code
// table), one number of the file as written and as the field reads it.
type columnFact struct {
	Filled          int      `json:"filled"`
	Blanks          int      `json:"blanks"`
	NotNumbers      int      `json:"not_numbers"`
	NotNumberValues []string `json:"not_number_values,omitempty"`
	// Dates counts the filled cells that read as a date (TB2a: the column
	// picker's type, a date column when every filled cell is one).
	Dates     int    `json:"dates,omitempty"`
	Field     string `json:"field,omitempty"`
	Converted bool   `json:"converted,omitempty"`
	Example   string `json:"example,omitempty"`
	ReadAs    string `json:"read_as,omitempty"`
}

// columnFactsOf are the facts of every column of cols, by name, from
// their tallies, with the catalog field reading each (the first in
// catalog order).
func columnFactsOf(l *projection.InforceLayout, cols []layoutColumn, tallies []*columnTally) map[string]*columnFact {
	out := map[string]*columnFact{}
	at := func(m projection.FieldMapping) []int {
		var idx []int
		find := func(name string) {
			if i := slices.IndexFunc(cols, func(c layoutColumn) bool { return strings.EqualFold(c.Name, name) }); i >= 0 {
				idx = append(idx, i)
			}
		}
		switch {
		case m.Column != "":
			find(m.Column)
		case m.Position > 0 && m.Position <= len(cols):
			idx = append(idx, m.Position-1)
		}
		for _, c := range m.Columns {
			find(c)
		}
		for _, p := range m.Positions {
			if p > 0 && p <= len(cols) {
				idx = append(idx, p-1)
			}
		}
		return idx
	}
	readBy := map[int]projection.FieldMapping{}
	for _, m := range l.Mappings() {
		for _, i := range at(m) {
			if _, ok := readBy[i]; !ok {
				readBy[i] = m
			}
		}
	}
	for i, c := range cols {
		t := tallies[i]
		f := &columnFact{Filled: t.filled, Blanks: t.blanks, NotNumbers: t.bad, NotNumberValues: t.badValues, Dates: t.dates}
		if m, ok := readBy[i]; ok {
			f.Field = m.Field
			if t.example != "" {
				if v, ok := m.Values[t.example]; ok && len(m.Values) > 0 {
					f.Converted, f.Example, f.ReadAs = true, t.example, v
				} else if m.Scale != 1 && m.Scale != 0 {
					if x, err := yamlx.ParseFinite(t.example); err == nil {
						f.Converted, f.Example, f.ReadAs = true, t.example, strconv.FormatFloat(x*m.Scale, 'g', 12, 64)
					}
				}
			}
			if len(m.Values) > 0 && !f.Converted {
				f.Converted = true
			}
		}
		out[c.Name] = f
	}
	return out
}

// dim is a column's counts as a varies-by condition's: its distinct
// non-blank values (Many past the cap), its blank cells, and its range
// when every non-blank cell is a number.
func (c *valueCounts) dim() *fieldSummary {
	fs := &fieldSummary{Values: []string{}, Many: c.many}
	c.into(fs)
	for v, n := range fs.Counts {
		if v == "" {
			fs.Blanks += n
			continue
		}
		fs.Values = append(fs.Values, v)
	}
	sort.Strings(fs.Values)
	fs.Count = len(fs.Values)
	if c.many {
		fs.Count, fs.Values = summaryCap+1, []string{}
	}
	return fs
}

// observeCounts sets rd to count every row's values (rejected rows too, up
// to summaryMaxRecords rows): of each catalog field the layout maps, by
// field (Min and Max for number fields only), and of each declared
// attribute, by name.
func observeCounts(rd *projection.InforceReader, l *projection.InforceLayout) (fields, attrs map[string]*valueCounts) {
	cat := l.Catalog()
	type mapped struct {
		num int
		c   *valueCounts
	}
	var ms []mapped
	fields, attrs = map[string]*valueCounts{}, map[string]*valueCounts{}
	for _, n := range l.FieldNames() {
		num := cat.Field(n)
		k := cat.Fields[num].Kind
		c := newValueCounts(k == layout.Number || k == layout.Integer)
		fields[n] = c
		ms = append(ms, mapped{num, c})
	}
	names := l.Attributes()
	for _, a := range names {
		attrs[a] = newValueCounts(true)
	}
	rows := 0
	rd.Observe = func(row *layout.Row) {
		if rows >= summaryMaxRecords {
			return
		}
		rows++
		for _, m := range ms {
			m.c.add(row.Fields[m.num])
		}
		if len(names) == 0 {
			return
		}
		for a, v := range row.Attributes() {
			attrs[a].add(v)
		}
	}
	return fields, attrs
}

// unusedInFile is the in-force file's columns the layout reads with no
// field or attribute (unusedColumns, as the wizard names them): nil for a
// fixed-width file or one whose first lines cannot be read.
func unusedInFile(files Files, inforce, layoutPath string, l *projection.InforceLayout) []string {
	out := []string{}
	cols := fileColumns(files, inforce, l)
	if len(cols) == 0 {
		return out
	}
	raw, err := files.Read(layoutPath)
	if err != nil {
		return out
	}
	st, err := fromYAML(raw, layoutPath)
	if err != nil {
		return out
	}
	if u := unusedColumns(st, cols); u != nil {
		out = u
	}
	return out
}

// fileColumns are a delimited in-force file's columns as the wizard names
// them: its header's, or Column 1, Column 2 ... as wide as its first data
// row without one; nil for a fixed-width file.
func fileColumns(files Files, inforce string, l *projection.InforceLayout) []layoutColumn {
	if l.FixedWidth {
		return nil
	}
	f, err := files.Open(inforce)
	if err != nil {
		return nil
	}
	defer f.Close()
	// Leave the first record unread so the GUI can retain its column order.
	csv, err := layout.OpenCSV(f, layout.CSVSpec{Delimiter: l.Delimiter, SkipRows: l.SkipRows})
	if err != nil {
		return nil
	}
	row, err := csv.Next()
	if err != nil {
		return nil
	}
	cols := make([]layoutColumn, len(row))
	for i, name := range row {
		cols[i].Name = fmt.Sprintf("Column %d", i+1)
		if l.Header {
			cols[i].Name = strings.TrimSpace(name)
		}
	}
	return cols
}

// valueSummary is the distinct non-blank values seen (more than the cap is
// "many"), sorted.
func valueSummary(seen map[string]bool) *fieldSummary {
	d := &fieldSummary{Values: []string{}}
	if len(seen) > summaryCap {
		d.Many, d.Count = true, len(seen)
		return d
	}
	for v := range seen {
		if v != "" {
			d.Values = append(d.Values, v)
		}
	}
	sort.Strings(d.Values)
	d.Count = len(d.Values)
	return d
}

// unmappedDims are the built-in rule conditions whose in-force field the
// layout does not map, in rule order.
func unmappedDims(layout *projection.InforceLayout) []string {
	out := []string{}
	for _, d := range ruleDims {
		if !layout.Maps(ruleDimFields[d]["field"]) {
			out = append(out, d)
		}
	}
	return out
}

// recordTotals sums the records read for a summary's totals (as read:
// after the layout's scales and code tables, each times the policy count)
// and keeps the lowest and highest issue age.
type recordTotals struct {
	sums     map[string]float64
	issueAge *[2]int
}

// totalFields are the totals and the field each needs the layout to map.
var totalFields = map[string]string{"policies": "policy_count", "face": "face", "account_value": "account_value", "annual_premium": "modal_premium", "premiums_paid": "premiums_paid"}

func newRecordTotals() *recordTotals { return &recordTotals{sums: map[string]float64{}} }

func (t *recordTotals) add(mp *projection.ModelPoint) {
	n := mp.PolicyCount
	t.sums["policies"] += n
	t.sums["face"] += mp.Face * n
	t.sums["account_value"] += mp.AccountValue.Value * n
	t.sums["annual_premium"] += mp.ModalPremium * float64(mp.PremiumMode.PaymentsPerYear()) * n
	if mp.PremiumsPaid != nil { // blank: rebuilt in the run, not read
		t.sums["premiums_paid"] += *mp.PremiumsPaid * n
	}
	if t.issueAge == nil {
		t.issueAge = &[2]int{mp.IssueAge, mp.IssueAge}
	}
	t.issueAge[0], t.issueAge[1] = min(t.issueAge[0], mp.IssueAge), max(t.issueAge[1], mp.IssueAge)
}

// result is the totals whose field the layout maps.
func (t *recordTotals) result(layout *projection.InforceLayout) map[string]float64 {
	out := map[string]float64{}
	for k, f := range totalFields {
		if layout.Maps(f) {
			out[k] = t.sums[k]
		}
	}
	return out
}

func atoiOr(s string) int {
	n := 0
	fmt.Sscan(s, &n)
	return n
}

func (s *Server) inforceSummary(r *http.Request) (any, error) {
	q := r.URL.Query()
	return s.summaryFor(q.Get("inforce"), q.Get("layout"), q.Get("line"))
}

// summaryFor is GET /api/inforce/summary's answer: the line's in-force file
// in its layout, or, with no line, the file in the layout given.
func (s *Server) summaryFor(inforce, layout, line string) (*inforceSummary, error) {
	var lineList []lineForm
	product := ""
	allowDuplicateIDs := false
	if line != "" {
		proj := s.modelPath()
		lines, err := s.parsed.projectionLines(proj)
		if err != nil {
			return nil, err
		}
		dir := filepath.Dir(proj)
		lineList = lines
		noFile := false
		for _, l := range lines {
			if l.Name == line {
				inforce, layout, product = resolve(dir, l.Inforce), resolve(dir, l.InforceLayout), l.Product
				noFile = l.NewBusiness == ""
				allowDuplicateIDs = l.AllowDuplicateIDs
			}
		}
		if inforce == "" {
			return &inforceSummary{Line: line, Fields: map[string]*fieldSummary{}, HeldBy: map[string]map[string]int{}, Error: "the line has no in-force file", NoFile: noFile}, nil
		}
	} else {
		product = layoutProduct(&s.parsed, s.modelPath(), layout)
	}
	out := *summarize(s.files(), inforce, layout, product, allowDuplicateIDs)
	out.Line = line
	out.UsedBy = layoutUsers(&s.parsed, s.modelPath(), layout)
	if line != "" && out.Error == "" {
		lay, _ := s.parsed.layout(layout)
		for _, l := range lineList {
			if l.Name == line {
				lineSummary(&s.parsed, s.modelPath(), l, lay, &out)
			}
		}
		if lay != nil {
			for _, n := range needsOf(&s.parsed, s.modelPath(), lineList, []string{line}, lay) {
				out.Missing = n.Missing
			}
		}
	}
	return &out, nil
}

// layoutUsers are the lines of the projection at proj whose in-force layout
// is the file at layoutPath, in line order. c is the cache the projection
// is read through (nil: none).
func layoutUsers(c *parseCache, proj, layoutPath string) []string {
	lines, err := c.projectionLines(proj)
	if err != nil || layoutPath == "" {
		return nil
	}
	var out []string
	for _, l := range lines {
		if l.InforceLayout != "" && filepath.Clean(resolve(filepath.Dir(proj), l.InforceLayout)) == filepath.Clean(layoutPath) {
			out = append(out, l.Name)
		}
	}
	return out
}

// layoutProduct is the product of the first line of the projection at proj
// that reads its in-force file through the layout at layoutPath, as the
// layout wizard's Edit takes it; "" when none does (the file is then read
// with no product's defaults or checks). c is the cache the projection is
// read through (nil: none).
func layoutProduct(c *parseCache, proj, layoutPath string) string {
	lines, err := c.projectionLines(proj)
	if err != nil {
		return ""
	}
	dir := filepath.Dir(proj)
	for _, l := range lines {
		if l.InforceLayout != "" && filepath.Clean(resolve(dir, l.InforceLayout)) == filepath.Clean(layoutPath) {
			return l.Product
		}
	}
	return ""
}

// layoutField is one row of a layout's table: a catalog field, where the
// layout reads it and how, in plain words.
type layoutField struct {
	Field  string   `json:"field"`
	Label  string   `json:"label"` // the field's name on the page (an attribute's: its own)
	Help   string   `json:"help"`
	Source string   `json:"source"` // `column "FACE_AMT"`, "column 7", "characters 12–20", "always 1"
	Extras []string `json:"extras"` // "codes: 1 = male, 2 = female", "× 1000", "blank = 0", "dates DDMMYYYY"
}

// layoutDefault is an optional field a layout leaves out, and what it then is.
type layoutDefault struct {
	Field   string `json:"field"`
	Label   string `json:"label"`
	Help    string `json:"help"`
	Default string `json:"default"`
}

// layoutInfo is one layout as the File formats page shows it.
type layoutInfo struct {
	Path      string          `json:"path"` // absolute
	Name      string          `json:"name"`
	FileType  string          `json:"file_type"` // delimited or fixed_width
	Delimiter string          `json:"delimiter,omitempty"`
	Header    bool            `json:"header"`
	Fields    []layoutField   `json:"fields"`
	Missing   []layoutDefault `json:"missing"` // optional catalog fields not mapped
	Lines     []string        `json:"lines"`   // the lines whose inforce_layout is this file
	// Needs are, per line using it, the characteristics its basis varies
	// by that the layout lacks (/api/layouts only).
	Needs []lineNeeds `json:"needs"`
	Error string      `json:"error,omitempty"`
}

func (s *Server) layouts(r *http.Request) (any, error) {
	proj := s.modelPath()
	if proj == "" {
		return map[string]any{"layouts": []layoutInfo{}}, nil
	}
	lines, err := s.parsed.projectionLines(proj)
	if err != nil {
		return nil, err
	}
	infos := describeLayouts(&s.parsed, filepath.Dir(proj), lines)
	for i := range infos {
		infos[i].Needs = []lineNeeds{}
		if l, err := s.parsed.layout(infos[i].Path); err == nil {
			infos[i].Needs = needsOf(&s.parsed, proj, lines, infos[i].Lines, l)
		}
	}
	return map[string]any{"layouts": infos}, nil
}

// describeLayouts lists the layouts in dir's inforce/ folder, then those
// the lines name elsewhere, in line order. c is the cache the layouts are
// read through (nil: none).
func describeLayouts(c *parseCache, dir string, lines []lineForm) []layoutInfo {
	paths := layoutsIn(dir)
	users := map[string][]string{}
	for _, l := range lines {
		p := resolve(dir, l.InforceLayout)
		if p == "" {
			continue
		}
		if users[p] == nil && !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
		users[p] = append(users[p], l.Name)
	}
	out := make([]layoutInfo, 0, len(paths))
	for _, p := range paths {
		info := describeLayout(c, p)
		info.Lines = users[p]
		if info.Lines == nil {
			info.Lines = []string{}
		}
		out = append(out, info)
	}
	return out
}

// describeLayout loads a layout with the projection package's loader and
// says in plain words where each field is read, through the cache c (nil:
// none).
func describeLayout(c *parseCache, path string) layoutInfo {
	info := layoutInfo{Path: path, Fields: []layoutField{}, Missing: []layoutDefault{}}
	l, err := c.layout(path)
	if err != nil {
		info.Error = uiErr(err)
		return info
	}
	info.Name, info.FileType, info.Header = l.Name, "delimited", l.Header
	if l.FixedWidth {
		info.FileType = "fixed_width"
	} else {
		info.Delimiter = map[rune]string{',': "comma", '\t': "tab", '|': "pipe", ';': "semicolon"}[l.Delimiter]
		if info.Delimiter == "" {
			info.Delimiter = string(l.Delimiter)
		}
	}
	mapped := map[string]projection.FieldMapping{}
	for _, m := range l.Mappings() {
		mapped[m.Field] = m
	}
	for _, c := range projection.Catalog() {
		m, ok := mapped[c.Name]
		if !ok {
			info.Missing = append(info.Missing, layoutDefault{Field: c.Name, Label: c.Label, Help: c.Help, Default: missingDefault(c.Name, c.Default, c.Help)})
			continue
		}
		info.Fields = append(info.Fields, layoutField{Field: c.Name, Label: c.Label, Help: c.Help, Source: mappingSource(m), Extras: mappingExtras(m)})
	}
	for _, a := range l.Attributes() {
		info.Fields = append(info.Fields, layoutField{Field: a, Label: a, Help: "attribute: a value assumptions can vary by", Source: l.AttributeSource(a), Extras: []string{}})
	}
	return info
}

func mappingSource(m projection.FieldMapping) string {
	switch {
	case len(m.Columns) > 0:
		cols := make([]string, len(m.Columns))
		for i, c := range m.Columns {
			cols[i] = strconv.Quote(c)
		}
		return "columns " + strings.Join(cols, ", ")
	case len(m.Positions) > 0:
		cols := make([]string, len(m.Positions))
		for i, p := range m.Positions {
			cols[i] = strconv.Itoa(p)
		}
		return "columns " + strings.Join(cols, ", ")
	case len(m.Spans) > 0:
		cols := make([]string, len(m.Spans))
		for i, sp := range m.Spans {
			cols[i] = fmt.Sprintf("%d–%d", sp[0], sp[0]+sp[1]-1)
		}
		return "characters " + strings.Join(cols, ", ")
	case m.Rules != nil:
		return "rules by policy"
	case m.FromTable != "":
		return "table " + m.FromTable
	case m.List != nil:
		return "always " + strings.Join(m.List, " | ")
	case m.Constant != nil:
		return "always " + *m.Constant
	case m.Column != "":
		return fmt.Sprintf("column %q", m.Column)
	case m.Start > 0:
		return fmt.Sprintf("characters %d–%d", m.Start, m.Start+m.Length-1)
	default:
		return fmt.Sprintf("column %d", m.Position)
	}
}

func mappingExtras(m projection.FieldMapping) []string {
	out := []string{}
	if len(m.Values) > 0 {
		codes := make([]string, 0, len(m.Values))
		for k := range m.Values {
			codes = append(codes, k)
		}
		sort.Strings(codes)
		for i, k := range codes {
			v := m.Values[k]
			if m.Field == "sex" || m.Field == "joint_sex" || m.Field == "rider_life_sex" {
				v = normSex(v)
			}
			codes[i] = k + " = " + v
		}
		out = append(out, "codes: "+strings.Join(codes, ", "))
	}
	if m.Scale != 1 && m.Scale != 0 {
		out = append(out, "× "+strconv.FormatFloat(m.Scale, 'g', -1, 64))
	}
	if m.Blank != nil {
		out = append(out, "blank = "+*m.Blank)
	}
	if m.DateFormat != "" && m.DateFormat != "YYYY-MM-DD" {
		out = append(out, "dates "+m.DateFormat)
	}
	if m.Separator != "" && m.Separator != "|" {
		out = append(out, fmt.Sprintf("list separator %q", m.Separator))
	}
	if len(m.LeaveOut) > 0 {
		out = append(out, "left out: "+strings.Join(m.LeaveOut, ", "))
	}
	if len(m.Ignore) > 0 {
		out = append(out, "entries ignored: "+strings.Join(m.Ignore, ", "))
	}
	return out
}

// missingDefault is what an optional field the layout leaves out is: the
// catalog's default, the "Blank: …" its help ends with, or blank.
func missingDefault(name, dflt, help string) string {
	switch {
	case dflt != "":
		return dflt
	case name == "uw_class" || name == "smoker" || name == "cohort":
		return "matches rules that do not name it"
	}
	// "… Blank: no rating (the portfolio's default rate)."
	if _, rest, ok := strings.Cut(help, "Blank: "); ok {
		if i := strings.Index(rest, ". "); i >= 0 {
			return rest[:i]
		}
		return strings.TrimSuffix(rest, ".")
	}
	return "blank"
}

// POST /api/inforce/keep-preview {line, keep_records[, inforce, layout]}:
// what rules on the rows a line uses (keep_records, as the projection file
// would hold them) do with its in-force file, for the rule editor
// (keeprows.js): rows read, left out by each rule, kept and undecided, and
// the numeric fields' totals over the file and over the rows kept, as the
// load report counts them (projection.KeepPreview). The first
// summaryMaxRecords rows only. The layout wizard, whose format is not saved
// yet, gives its sample and the layout it is building instead of the
// line's: the answer then also counts each field's and attribute's values
// (fields, as the summary's Counts, Min and Max), which the editor lists.

// keepPreviewReq is POST /api/inforce/keep-preview's body.
type keepPreviewReq struct {
	Line        string           `json:"line"`
	KeepRecords []map[string]any `json:"keep_records"`
	Inforce     string           `json:"inforce,omitempty" path:"file"` // with layout: the wizard's sample (absolute)
	Layout      *layoutState     `json:"layout,omitempty"`              // the wizard's layout, in place of the line's
}

// keepTotal is one numeric field's total, over the file and the rows kept.
type keepTotal struct {
	Field string  `json:"field"`
	Label string  `json:"label"`
	File  float64 `json:"file"`
	Kept  float64 `json:"kept"`
}

type keepPreviewResp struct {
	Read      int         `json:"read"`
	LeftOut   []int       `json:"left_out"` // by rule
	Kept      int         `json:"kept"`
	Undecided int         `json:"undecided"` // rows a rule cannot decide: they would stop the run
	Rules     []string    `json:"rules"`     // the rules in words
	Totals    []keepTotal `json:"totals"`
	Truncated bool        `json:"truncated"` // the first summaryMaxRecords rows only
	// Fields are the values of each field the layout maps and each
	// attribute it declares (with a layout given only), and AttrNames the
	// attributes.
	Fields    map[string]*fieldSummary `json:"fields,omitempty"`
	AttrNames []string                 `json:"attr_names,omitempty"`
	Error     string                   `json:"error,omitempty"`
}

func (s *Server) keepPreview(r *http.Request) (any, error) {
	req, err := decode[keepPreviewReq](r)
	if err != nil {
		return nil, err
	}
	proj := s.modelPath()
	lines, err := projectionLines(proj)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(lines, func(l lineForm) bool { return l.Name == req.Line })
	if i < 0 {
		return nil, fmt.Errorf("the model has no product %s", req.Line)
	}
	l, dir := lines[i], filepath.Dir(proj)
	out := &keepPreviewResp{LeftOut: []int{}, Rules: []string{}, Totals: []keepTotal{}}
	raw, err := json.Marshal(req.KeepRecords)
	if err != nil {
		return nil, err
	}
	rules, err := projection.ParseKeepRecords(raw)
	if err != nil {
		out.Error = uiErr(err)
		return out, nil
	}
	inforce := resolve(dir, l.Inforce)
	var lay *projection.InforceLayout
	if req.Layout != nil {
		st := *req.Layout
		if strings.TrimSpace(st.Name) == "" {
			st.Name = "New file format"
		}
		inforce = req.Inforce
		lay, err = projection.ParseInforceLayout(renderLayout(&st, inforce, nil, time.Now()), "layout")
	} else if l.Inforce == "" || l.InforceLayout == "" {
		out.Error = "the product has no in-force file and file format"
		return out, nil
	} else {
		lay, err = projection.LoadInforceLayout(resolve(dir, l.InforceLayout))
	}
	if err != nil {
		out.Error = uiErr(err)
		return out, nil
	}
	open := func() (io.ReadCloser, error) { return s.files().Open(inforce) }
	f, err := open()
	if err != nil {
		out.Error = uiErr(err)
		return out, nil
	}
	defer f.Close()
	t, truncated, err := projection.KeepPreview(bufio.NewReaderSize(f, 1<<20), lay, l.Name, rules, summaryMaxRecords)
	if err != nil {
		out.Error = uiErr(err)
		return out, nil
	}
	out.Read, out.LeftOut, out.Kept, out.Undecided, out.Truncated = t.Read, t.LeftOut, t.Kept, t.Undecided, truncated
	for _, k := range rules {
		out.Rules = append(out.Rules, k.String())
	}
	labels := map[string]string{}
	for _, c := range projection.Catalog() {
		labels[c.Name] = c.Label
	}
	for k, name := range t.Fields {
		out.Totals = append(out.Totals, keepTotal{Field: name, Label: labels[name], File: t.File[k], Kept: t.KeptTotals[k]})
	}
	if req.Layout != nil {
		out.Fields, out.AttrNames = keepValueCounts(open, lay), lay.Attributes()
	}
	return out, nil
}

// keepValueCounts counts each field's and attribute's values over the
// first summaryMaxRecords rows of a file, as the summary does
// (observeCounts); nil when the file cannot be read.
func keepValueCounts(open func() (io.ReadCloser, error), lay *projection.InforceLayout) map[string]*fieldSummary {
	f, err := open()
	if err != nil {
		return nil
	}
	defer f.Close()
	rd, err := projection.NewInforceReader(bufio.NewReaderSize(f, 1<<20), lay)
	if err != nil {
		return nil
	}
	fields, attrs := observeCounts(rd, lay)
	rd.Reject = func(projection.Rejection) {}
	for rd.Stats().Read < summaryMaxRecords {
		if _, err := rd.Next(); err != nil {
			break
		}
	}
	out := map[string]*fieldSummary{}
	for n, c := range fields {
		out[n] = &fieldSummary{}
		c.into(out[n])
	}
	for n, c := range attrs {
		out[n] = &fieldSummary{}
		c.into(out[n])
	}
	return out
}

// issuedRecords are an in-force file's records as new sales copy them
// (GET /api/newsales/recent): each one's issue date, issue age, count, face
// and premiums, and its value of each field the layout maps that a cell
// can hold, as an index into the field's values (issuedMany past
// issuedCap of them).
type issuedRecords struct {
	fields  []string            // the fields kept, in catalog order
	values  [][]string          // by field: its values, in the order seen
	index   []map[string]uint16 // by field: value -> its index
	pending []uint16            // the row last observed
	recs    []issuedRecord
}

type issuedRecord struct {
	issue             time.Time
	age               int
	count, face, prem float64
	vals              []uint16
}

const (
	issuedCap  = 1000
	issuedMany = uint16(0xFFFF)
)

// issuedSkip are the fields a cell does not copy from a record's values:
// those the plan sets, those copied as averages, and lists.
func issuedSkip(f string) bool {
	switch f {
	case "id", "issue_date", "policy_count", "issue_age", "face", "modal_premium", "strategies", "riders":
		return true
	}
	return slices.Contains(projection.CellStateFields, f)
}

func newIssuedRecords(l *projection.InforceLayout) *issuedRecords {
	r := &issuedRecords{}
	for _, f := range projection.FieldNames() {
		if issuedSkip(f) || !slices.Contains(l.FieldNames(), f) {
			continue
		}
		r.fields = append(r.fields, f)
		r.values = append(r.values, nil)
		r.index = append(r.index, map[string]uint16{})
	}
	r.pending = make([]uint16, len(r.fields))
	return r
}

// observe keeps a row's values, for the record add then takes.
func (r *issuedRecords) observe(get func(string) string) {
	for i, f := range r.fields {
		v := strings.TrimSpace(get(f))
		k, ok := r.index[i][v]
		if !ok {
			if len(r.values[i]) >= issuedCap {
				r.pending[i] = issuedMany
				continue
			}
			k = uint16(len(r.values[i]))
			r.index[i][v] = k
			r.values[i] = append(r.values[i], v)
		}
		r.pending[i] = k
	}
}

func (r *issuedRecords) add(mp *projection.ModelPoint) {
	prem := mp.ModalPremium * float64(mp.PremiumMode.PaymentsPerYear())
	if mp.PremiumMode == projection.Single {
		prem = mp.ModalPremium
	}
	r.recs = append(r.recs, issuedRecord{issue: mp.IssueDate, age: mp.IssueAge, count: mp.PolicyCount, face: mp.Face, prem: prem,
		vals: slices.Clone(r.pending)})
}

// recentGroupMax is the most values a field may hold in the window to be
// offered as a group.
const recentGroupMax = 50

// recentMonths is the window that makes a parent "have recent issues":
// the recent sales a linked line's cells inherit from first.
const recentMonths = runner.RecentSalesMonths

// recentField is a field the copy panel offers to group by.
type recentField struct {
	Field  string `json:"field"`
	Label  string `json:"label"`
	Values int    `json:"values"` // distinct values in the window
}

// recentGroup is one group of the window's policies.
type recentGroup struct {
	Values   map[string]string `json:"values"` // grouped field -> value (issue_age: its band, "60-64")
	Policies float64           `json:"policies"`
	Premium  float64           `json:"premium"`
	Face     float64           `json:"face"`
	Share    float64           `json:"share"` // of the window's amount, in the plan's unit
}

// recentResp is GET /api/newsales/recent's answer.
type recentResp struct {
	Line string `json:"line"` // the in-force line read
	// Newest is the most recent issue date in the in-force file, the
	// windows are counted back from ("" when none reads).
	Newest string `json:"newest"`
	// HasRecent: a policy's effective issue date is within the 24 months
	// before the newest.
	HasRecent  bool    `json:"has_recent"`
	From       string  `json:"from"` // the window, YYYY-MM ("" for any time)
	To         string  `json:"to"`
	First      string  `json:"first,omitempty"` // the earliest and latest issue month in the window
	Last       string  `json:"last,omitempty"`
	Records    int     `json:"records"`
	Policies   float64 `json:"policies"`
	Premium    float64 `json:"premium"`
	Face       float64 `json:"face"`
	Truncated  bool    `json:"truncated"`
	MaxRecords int     `json:"max_records"`
	Size       string  `json:"size"`
	// Fields are the fields offered to group by (issue_age always, when
	// the window has policies).
	Fields []recentField  `json:"fields"`
	Groups []*recentGroup `json:"groups"`
	// ByMonth is the window's amount in the plan's unit by calendar month
	// (January first), as shares adding to 1: Like recent sales.
	ByMonth []float64 `json:"by_month"`
	// Cells are the groups as the cells file Use this mix writes, in
	// builtin:standard's columns, weight last.
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
	// Common is each field's most common value by policies over the whole
	// file: what Build from parts' Every policy starts from.
	Common map[string]string `json:"common"`
	Error  string            `json:"error,omitempty"`
}

// recentIssues is GET /api/newsales/recent: the policies a linked line's
// parent (line: the parent, or the linked line) issued in a window counted
// back from the most recent issue date in its in-force file on their
// effective issue date (months: 12, 24 or 0 for any time; or from and to,
// YYYY-MM); no projection is read (a page outside a projection uses no
// valuation date),
// grouped by the fields in group (issue_age:5 bands issue ages by 5), with
// shares in the plan's unit (size), and the groups as cells.
func (s *Server) recentIssues(r *http.Request) (any, error) {
	q := r.URL.Query()
	proj := s.modelPath()
	lines, err := projectionLines(proj)
	if err != nil {
		return nil, err
	}
	name := q.Get("line")
	i := slices.IndexFunc(lines, func(l lineForm) bool { return l.Name == name })
	if i < 0 {
		return nil, fmt.Errorf("the model has no product %s", name)
	}
	if p := lines[i].NewSalesOf; p != "" {
		name = p
		if i = slices.IndexFunc(lines, func(l lineForm) bool { return l.Name == p }); i < 0 {
			return nil, fmt.Errorf("the model has no product %s", p)
		}
	}
	line := lines[i]
	months := atoiOr(q.Get("months"))
	var from, to time.Time
	if f, t := q.Get("from"), q.Get("to"); f != "" || t != "" {
		if from, err = time.Parse("2006-01", f); err != nil {
			return nil, fmt.Errorf("from %q is not a month, YYYY-MM", f)
		}
		if to, err = time.Parse("2006-01", t); err != nil {
			return nil, fmt.Errorf("to %q is not a month, YYYY-MM", t)
		}
		months = -1
	}
	sum, err := s.summaryFor("", "", name)
	if err != nil {
		return nil, err
	}
	out := recentResp{Line: name, Truncated: sum.Truncated, MaxRecords: summaryMaxRecords,
		Size: q.Get("size"), Fields: []recentField{}, Groups: []*recentGroup{}, Columns: []string{}, Rows: [][]string{}, Common: map[string]string{}}
	if out.Size == "" {
		out.Size = "policies"
	}
	if sum.Error != "" || sum.issued == nil {
		out.Error = sum.Error
		return out, nil
	}
	var basis *assumptions.Basis
	if line.Assumptions != "" {
		basis, _ = assumptions.LoadBasis(resolve(filepath.Dir(proj), line.Assumptions))
	}
	recentIssuesOf(&out, sum.issued, line.Product, basis, months, from, to, strings.Split(q.Get("group"), ","))
	return out, nil
}

// newestIssue is the most recent issue date of a file's records (zero
// when none has one).
func newestIssue(ir *issuedRecords) time.Time {
	var val time.Time
	for i := range ir.recs {
		if d := ir.recs[i].issue; d.After(val) {
			val = d
		}
	}
	return val
}

// recentIssuesOf fills a recent issues answer from a file's records (the
// endpoint's arithmetic, for its test), counted back from the newest issue
// date among them.
func recentIssuesOf(out *recentResp, ir *issuedRecords, product string, basis *assumptions.Basis, months int, from, to time.Time, group []string) {
	val := newestIssue(ir)
	out.Newest = modelDate(val)
	valMonth := time.Date(val.Year(), val.Month(), 1, 0, 0, 0, 0, time.UTC)
	window := func(months int) (time.Time, time.Time) {
		if months <= 0 {
			return time.Time{}, val
		}
		return valMonth.AddDate(0, -(months - 1), 0), val
	}
	in := func(rec *issuedRecord, lo, hi time.Time) bool {
		if rec.issue.IsZero() || rec.issue.After(val) {
			return false
		}
		eff := projection.EffectiveIssueDate(rec.issue, val)
		return !eff.Before(lo) && !eff.After(hi)
	}
	lo24, hi24 := window(recentMonths)
	for i := range ir.recs {
		if in(&ir.recs[i], lo24, hi24) {
			out.HasRecent = true
			break
		}
	}
	lo, hi := window(months)
	if months < 0 {
		lo, hi = from, to.AddDate(0, 1, -1)
		if hi.After(val) {
			hi = val
		}
	}
	if !lo.IsZero() {
		out.From = lo.Format("2006-01")
	}
	out.To = hi.Format("2006-01")
	amount := func(rec *issuedRecord) float64 {
		switch out.Size {
		case "annual_premium":
			return rec.prem * rec.count
		case "face":
			return rec.face * rec.count
		}
		return rec.count
	}
	// The whole file's most common values (Every policy's start).
	for fi, f := range ir.fields {
		by := map[uint16]float64{}
		for _, rec := range ir.recs {
			if v := rec.vals[fi]; v != issuedMany {
				by[v] += rec.count
			}
		}
		if v, ok := commonest(by); ok && ir.values[fi][v] != "" {
			out.Common[f] = ir.values[fi][v]
		}
	}
	var recs []*issuedRecord
	var first, last time.Time
	for i := range ir.recs {
		rec := &ir.recs[i]
		if !in(rec, lo, hi) {
			continue
		}
		recs = append(recs, rec)
		eff := projection.EffectiveIssueDate(rec.issue, val)
		if first.IsZero() || eff.Before(first) {
			first = eff
		}
		if eff.After(last) {
			last = eff
		}
		out.Records++
		out.Policies += rec.count
		out.Premium += rec.prem * rec.count
		out.Face += rec.face * rec.count
	}
	if len(recs) == 0 {
		return
	}
	out.ByMonth = make([]float64, 12)
	all := 0.0
	for _, rec := range recs {
		a := amount(rec)
		out.ByMonth[projection.EffectiveIssueDate(rec.issue, val).Month()-1] += a
		all += a
	}
	for i := range out.ByMonth {
		if all > 0 {
			out.ByMonth[i] /= all
		}
	}
	out.First, out.Last = first.Format("2006-01"), last.Format("2006-01")
	// The fields offered: plan code, sex and the varies-by rules' fields,
	// mapped, with at most recentGroupMax values in the window.
	offer := []string{"plan_code", "sex"}
	for _, k := range assumptions.BuiltinRuleFields() {
		if k != "issue_age" && !slices.Contains(offer, k) {
			offer = append(offer, k)
		}
	}
	fieldIdx := map[string]int{}
	for i, f := range ir.fields {
		fieldIdx[f] = i
	}
	labels := map[string]string{}
	for _, c := range projection.Catalog() {
		labels[c.Name] = c.Label
	}
	offered := map[string]bool{}
	for _, f := range offer {
		fi, ok := fieldIdx[f]
		if !ok {
			continue
		}
		seen := map[uint16]bool{}
		for _, rec := range recs {
			seen[rec.vals[fi]] = true
		}
		if len(seen) <= recentGroupMax && !seen[issuedMany] {
			out.Fields = append(out.Fields, recentField{Field: f, Label: labels[f], Values: len(seen)})
			offered[f] = true
		}
	}
	ages := map[int]bool{}
	for _, rec := range recs {
		ages[rec.age] = true
	}
	out.Fields = append(out.Fields, recentField{Field: "issue_age", Label: labels["issue_age"], Values: len(ages)})
	// The groups.
	var by []string
	band := 0
	for _, g := range group {
		g = strings.TrimSpace(g)
		if f, w, ok := strings.Cut(g, ":"); ok && f == "issue_age" {
			band = max(atoiOr(w), 1)
			continue
		}
		if g == "issue_age" {
			band = 1
		} else if offered[g] && !slices.Contains(by, g) {
			by = append(by, g)
		}
	}
	type acc struct {
		g          *recentGroup
		ages, face float64
		recs       []*issuedRecord
		key        []string
		age        int
	}
	groups := map[string]*acc{}
	var order []*acc
	total := 0.0
	for _, rec := range recs {
		key := make([]string, 0, len(by)+1)
		for _, f := range by {
			key = append(key, ir.values[fieldIdx[f]][rec.vals[fieldIdx[f]]])
		}
		lowAge := 0
		if band > 0 {
			lowAge = rec.age / band * band
			key = append(key, strconv.Itoa(lowAge))
		}
		k := strings.Join(key, "\x00")
		a := groups[k]
		if a == nil {
			a = &acc{g: &recentGroup{Values: map[string]string{}}, key: key, age: lowAge}
			for i, f := range by {
				a.g.Values[f] = key[i]
			}
			if band > 0 {
				a.g.Values["issue_age"] = ageBandText(lowAge, band)
			}
			groups[k] = a
			order = append(order, a)
		}
		a.g.Policies += rec.count
		a.g.Premium += rec.prem * rec.count
		a.g.Face += rec.face * rec.count
		a.g.Share += amount(rec)
		a.ages += float64(rec.age) * rec.count
		a.face += rec.face * rec.count
		a.recs = append(a.recs, rec)
		total += amount(rec)
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		for x := range by {
			if a.key[x] != b.key[x] {
				return a.key[x] < b.key[x]
			}
		}
		return a.age < b.age
	})
	// The cells: the grouped fields, issue age, face, modal premium (left
	// out under a rate_per_1000 premium), each other field the product
	// needs at the group's most common value among policies that have the
	// values already taken (commonValues), and the weight.
	rated := basis != nil && basis.Premium != nil && basis.Premium.Type == assumptions.RatePer1000
	cols := slices.Clone(by)
	cols = append(cols, "issue_age", "face")
	if !rated {
		cols = append(cols, "modal_premium")
	}
	need := projection.NeededFields(product)
	for _, g := range projection.NeededOneOf(product) {
		need = append(need, g...)
	}
	for _, f := range ir.fields {
		if slices.Contains(need, f) && !slices.Contains(cols, f) {
			cols = append(cols, f)
		}
	}
	out.Columns = append(cols, "weight")
	modeCol, modalCol := slices.Index(cols, "premium_mode"), slices.Index(cols, "modal_premium")
	defaultMode, _ := projection.FieldDefault(product, "premium_mode")
	for _, a := range order {
		if total > 0 {
			a.g.Share /= total
		}
		out.Groups = append(out.Groups, a.g)
		n := a.g.Policies
		common := commonValues(ir.fields, a.recs)
		row := make([]string, 0, len(out.Columns))
		for _, c := range cols {
			switch {
			case slices.Contains(by, c):
				row = append(row, a.g.Values[c])
			case c == "issue_age":
				row = append(row, strconv.Itoa(int(math.Round(a.ages/n))))
			case c == "face":
				row = append(row, fmtNum(round2(a.face/n)))
			case c == "modal_premium":
				row = append(row, "") // filled below using the mode the cell actually takes
			default:
				fi := fieldIdx[c]
				row = append(row, ir.values[fi][common[fi]])
			}
		}
		if modalCol >= 0 {
			mode := projection.PremiumMode(defaultMode)
			if modeCol >= 0 && row[modeCol] != "" {
				mode, _ = projection.ParsePremiumMode(row[modeCol])
			}
			// Convert the weighted annual premium per policy to the
			// copied mode, rather than averaging unlike installments.
			// Keep the full precision for a plan sized in annual premium.
			payments := mode.PaymentsPerYear()
			row[modalCol] = fmtNum(a.g.Premium / n / float64(payments))
		}
		out.Rows = append(out.Rows, append(row, strconv.FormatFloat(a.g.Share, 'g', -1, 64)))
	}
}

// commonValues is a group's value of each field, as indexes into the
// field's values. Where some policy holds the commonest value of every field
// at once, those are the values. Otherwise the fields are taken in turn, the
// premium mode first, each the commonest among the policies that hold the
// values already taken: the values are then some policy's own, never two
// that no policy combines (a single premium paid for three years).
func commonValues(fields []string, recs []*issuedRecord) []uint16 {
	pick := func(fi int, recs []*issuedRecord) (uint16, bool) {
		by := map[uint16]float64{}
		for _, rec := range recs {
			if v := rec.vals[fi]; v != issuedMany {
				by[v] += rec.count
			}
		}
		return commonest(by)
	}
	out := make([]uint16, len(fields))
	for fi := range fields {
		out[fi], _ = pick(fi, recs)
	}
	if slices.ContainsFunc(recs, func(rec *issuedRecord) bool { return slices.Equal(rec.vals, out) }) {
		return out
	}
	order := make([]int, 0, len(fields))
	if i := slices.Index(fields, "premium_mode"); i >= 0 {
		order = append(order, i)
	}
	for fi := range fields {
		if fields[fi] != "premium_mode" {
			order = append(order, fi)
		}
	}
	for _, fi := range order {
		v, ok := pick(fi, recs)
		if !ok {
			continue // past issuedCap values: none is kept
		}
		out[fi] = v
		recs = slices.DeleteFunc(slices.Clone(recs), func(rec *issuedRecord) bool { return rec.vals[fi] != v })
	}
	return out
}

// commonest is the value with the most policies (the first seen on a tie).
func commonest(by map[uint16]float64) (uint16, bool) {
	best, n, ok := uint16(0), -1.0, false
	keys := make([]uint16, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if by[k] > n {
			best, n, ok = k, by[k], true
		}
	}
	return best, ok
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }

// ageBandText is an issue age band as a mix writes it: 60-64, or 62 for a
// band of one.
func ageBandText(lo, width int) string {
	if width <= 1 {
		return strconv.Itoa(lo)
	}
	return fmt.Sprintf("%d-%d", lo, lo+width-1)
}
