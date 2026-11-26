package gui

// A class's holdings file as its Holdings, Current balances and
// Classification pages read it (AC2b), beyond the format's mappings
// (summarizeClass): the first record's value of each field and every
// field's values and blanks (the identity grid, the classification
// counts), the balances' totals, the companion files (each with its
// record count), the rating scale the class rates in, the declared
// attributes and the values a class type fixes. The read-backs' words are
// classWordsOf (describe_holdings.go).

import (
	"bufio"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// companionInfo names each companion record on a class's Holdings: its
// row's label, the line under it, and its sub-page's id
// (#/asset/<class>/holdings/<id>).
var companionInfo = map[string]struct{ Label, About, ID string }{
	assets.RecordPrincipalSchedule: {"Principal schedule", "Par repaid by date", "principal_schedule"},
	assets.RecordBondCallSchedule:  {"Call schedule", "Call prices by date", "call_schedule"},
	assets.RecordMortgagePenalties: {"Prepayment penalties", "Step-down rates by date", "penalties"},
	assets.RecordExternalCashflows: {"Cash flows", "Each holding's projected flows by month", "cashflows"},
}

// classCompanionRecords are the companion records a class type takes, in
// order: its companions (assets.ClassCompanions), then an external class's
// cash flows.
func classCompanionRecords(typ string) []string {
	out := append([]string{}, assets.ClassCompanions(typ)...)
	if typ == assets.ClassExternal {
		out = append(out, assets.RecordExternalCashflows)
	}
	return out
}

// classCompanion is one companion file of a class: one row of its
// Holdings' Companion files (a record the class has no file for is one
// row with no File).
type classCompanion struct {
	Record  string `json:"record"`
	Label   string `json:"label"`
	About   string `json:"about"`
	Sub     string `json:"sub"`     // its page's id ("" for none)
	File    string `json:"file"`    // absolute; "" for none
	Rel     string `json:"rel"`     // as the model writes it
	Layout  string `json:"layout"`  // absolute
	Exists  bool   `json:"exists"`  // the file is there
	Records int    `json:"records"` // records read
	Error   string `json:"error,omitempty"`
	// ids are the assets the file gives rows for, for the bond pages'
	// read-backs.
	ids []string
	// A cash flows file's (AC3d): the holdings it has flows for, the
	// scenarios it holds paths for (0: none numbered, one set for every
	// scenario) and the holdings with one set only.
	Holdings  int `json:"holdings"`
	Scenarios int `json:"scenarios"`
	OneSet    int `json:"one_set"`
}

// flowStats is what an external class's cash flows files hold between
// them: the holdings with flows, the scenarios numbered (distinct), the
// holdings with one set only.
type flowStats struct {
	Holdings, Scenarios, OneSet int
	scenarios                   map[int]bool
}

// add counts one file's flows into the stats and returns that file's own.
func (f *flowStats) add(flows map[string]*assets.ExternalAsset) (holdings, scenarios, oneSet int) {
	if f.scenarios == nil {
		f.scenarios = map[int]bool{}
	}
	mine := map[int]bool{}
	for _, x := range flows {
		holdings++
		if len(x.Paths) == 1 {
			oneSet++
		}
		for sc := range x.Paths {
			if sc > 0 {
				mine[sc], f.scenarios[sc] = true, true
			}
		}
	}
	f.Holdings += holdings
	f.OneSet += oneSet
	f.Scenarios = len(f.scenarios)
	return holdings, len(mine), oneSet
}

// classCompanions are class c's companion rows: for each record its type
// takes, each file of that record (companions, or an external class's
// cash flows), else one row with no file.
func classCompanions(files Files, dir, typ string, c classForm, val time.Time) ([]classCompanion, flowStats) {
	out := []classCompanion{}
	var stats flowStats
	for _, rec := range classCompanionRecords(typ) {
		info := companionInfo[rec]
		list, role := c.Companions, "holdings"
		if rec == assets.RecordExternalCashflows {
			list, role = c.Cashflows, "cashflows"
		}
		n := 0
		for _, f := range list {
			if rec != assets.RecordExternalCashflows {
				if r, _ := layoutRecord(layoutRef(dir, f.Layout)); r != rec {
					continue
				}
			}
			n++
			sub := info.ID
			if n > 1 {
				sub += "_" + strconv.Itoa(n)
			}
			fr := readAssetFile(files, dir, role, f, val)
			cp := classCompanion{Record: rec, Label: info.Label, About: info.About, Sub: sub, File: fr.File, Rel: f.File, Layout: fr.Layout,
				Exists: fr.Exists, Records: fr.Accepted, Error: plainMessage(fr.Error), ids: fr.ids}
			if rec == assets.RecordExternalCashflows && fr.flows != nil {
				cp.Holdings, cp.Scenarios, cp.OneSet = stats.add(fr.flows)
			}
			out = append(out, cp)
		}
		if n == 0 {
			out = append(out, classCompanion{Record: rec, Label: info.Label, About: info.About})
		}
	}
	return out, stats
}

// schemeGrades are the grades of each rating scale, in order, as the
// engine's (assets ratingScales; TestSchemeGrades checks a portfolio
// keying a rule on each loads, and the cm scale is the mortgage record's
// rating choices).
var schemeGrades = map[string][]string{
	assets.RatingsLetters: {"AAA", "AA", "A", "BBB", "BB", "B", "CCC", "NR"},
	assets.RatingsNAIC:    {"1", "2", "3", "4", "5", "6"},
	assets.RatingsCM:      {"CM1", "CM2", "CM3", "CM4", "CM5"},
}

// classScale is the rating scale a class's holdings rate in: CM1 to CM5
// for loans, else the portfolio's ratings.scheme ("" when it has none).
type classScale struct {
	Scale   string   `json:"scale"`
	Ratings []string `json:"ratings"`
	// Words: "CM1 to CM5", "letters".
	Words string `json:"words"`
	// Portfolio: the scale is the portfolio's scheme, set on its page.
	Portfolio string `json:"portfolio,omitempty"`
}

// classScaleOf is the scale class type typ rates in, in portfolio p.
func classScaleOf(dir, typ string, p portfolioForm) *classScale {
	if typ == assets.ClassCML {
		g := schemeGrades[assets.RatingsCM]
		return &classScale{Scale: assets.RatingsCM, Ratings: g, Words: g[0] + " to " + g[len(g)-1]}
	}
	out := &classScale{Ratings: []string{}, Portfolio: p.Name}
	if p.Assumptions == "" {
		return out
	}
	if a, err := assets.LoadPortfolioAssumptions(resolve(dir, p.Assumptions), nil); err == nil && a.RatingScheme != "" {
		out.Scale, out.Ratings = a.RatingScheme, schemeGrades[a.RatingScheme]
		out.Words = map[string]string{assets.RatingsLetters: "letters", assets.RatingsNAIC: "NAIC designations"}[a.RatingScheme]
	}
	return out
}

// classBalanceKeys are the Current balances fields totalled.
var classBalanceKeys = []string{"par", "book_value", "market_value", "accrued_interest", "vendor_duration"}

// classObserved is what a pass over a holdings file through its format
// finds: each mapped field's first value, its values and blanks, and the
// balances' sums over the records accepted.
type classObserved struct {
	first  map[string][]string
	fields map[string]*fieldSummary
	counts map[string]map[string]int
	sums   map[string]float64
	// attrs are the declared attributes' values and blanks, by name.
	attrs map[string]*fieldSummary
	// tallies count each column's cells, by place (TB2a: the column
	// picker's types, classSummary.ColumnFacts).
	tallies []*columnTally
}

// observeClassFile reads the holdings file at path through layout l (up
// to summaryMaxRecords records).
func observeClassFile(files Files, path string, l *layout.Layout) *classObserved {
	out := &classObserved{first: map[string][]string{}, fields: map[string]*fieldSummary{}, counts: map[string]map[string]int{}, sums: map[string]float64{}, attrs: map[string]*fieldSummary{}}
	f, err := files.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	rd, err := layout.NewReader(bufio.NewReaderSize(f, 1<<20), l)
	if err != nil {
		return out
	}
	cat := l.Catalogue()
	type mapped struct {
		name string
		num  int
		c    *valueCounts
	}
	var ms []mapped
	for _, m := range l.Mappings() {
		i := cat.Field(m.Field)
		if i < 0 {
			continue
		}
		k := cat.Fields[i].Kind
		ms = append(ms, mapped{m.Field, i, newValueCounts(k == layout.Number || k == layout.Integer)})
	}
	attrs := map[string]*valueCounts{}
	numbers := l.NumberAttributes()
	for _, m := range l.AttributeMappings() {
		attrs[m.Field] = newValueCounts(slices.Contains(numbers, m.Field))
	}
	rd.OnRow(func(row []string) {
		for len(out.tallies) < len(row) {
			out.tallies = append(out.tallies, &columnTally{})
		}
		for i, v := range row {
			out.tallies[i].add(strings.TrimSpace(v))
		}
	})
	rows := 0
	rd.Reject = func(layout.Rejection) {}
	rd.Accept = func(row *layout.Row) error {
		rows++
		for _, m := range ms {
			v := row.Fields[m.num]
			if rows == 1 {
				out.first[m.name] = []string{v}
			}
			m.c.add(v)
			if x := strings.TrimSpace(v); x != "" && slices.Contains(classBalanceKeys, m.name) {
				if n, err := yamlx.ParseFinite(x); err == nil {
					out.sums[m.name] += n
				}
			}
		}
		for name, c := range attrs {
			v, _ := row.Attribute(name)
			c.add(v)
		}
		return nil
	}
	for rows < summaryMaxRecords && rd.Next() == nil {
	}
	for _, m := range ms {
		out.fields[m.name] = m.c.dim()
		out.counts[m.name] = m.c.counts
	}
	for name, c := range attrs {
		out.attrs[name] = c.dim()
	}
	return out
}

// classRuleDims are the holding rule keys a class's rules vary by (AC3a),
// each with the field its file reads it from: rating, sector and statement
// schedule (kind and portfolio are one value in a class).
var classRuleDims = [][2]string{{"rating", "rating"}, {"sector", "asset_class"}, {"statement_schedule", "statement_schedule"}}

// classHoldingsInfo fills a class summary's attributes from its format l
// and, when the file is there, what a pass over it finds.
func classHoldingsInfo(files Files, out *classSummary, l *layout.Layout) {
	out.AttrNumbers = append([]string{}, l.NumberAttributes()...)
	for _, m := range l.AttributeMappings() {
		out.AttrNames = append(out.AttrNames, m.Field)
		out.AttrMapped[m.Field] = sourceOf(m)
		if m.Column != "" {
			out.AttrColumns[m.Field] = m.Column
		}
	}
	if !out.Exists {
		return
	}
	ob := observeClassFile(files, out.Inforce, l)
	out.First, out.Fields = ob.first, ob.fields
	// The rules' fields with the file's values (Varies by…, with their
	// counts), a field the format does not read left out.
	for _, d := range classRuleDims {
		if fs, ok := ob.fields[d[1]]; ok && slices.Contains(l.FieldNames(), d[1]) {
			out.Dims[d[0]] = fs
		}
	}
	for name, fs := range ob.attrs {
		out.Dims[name] = fs
	}
	for _, k := range classBalanceKeys {
		if _, ok := out.Mapped[k]; ok {
			out.Totals[k] = ob.sums[k]
		}
	}
	out.counts = ob.counts
	out.tallies = ob.tallies
}
