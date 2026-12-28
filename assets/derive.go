package assets

// A field an asset record's format gives by rules or a table in place of a
// column (the layout's derived fields, layout.Layout.Derived): the shared
// step the in-force reader uses too (assumptions.DerivedFields), its rules
// and table matched per holding as an asset class key's are (HoldingRules:
// rating, sector, statement_schedule, kind and the format's attributes).
// Every asset record reader opens its layout reader through NewRecordReader,
// so each record arrives with those fields filled.

import (
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// NewRecordReader opens a record file in an asset layout: a layout reader
// reading a column the file lacks as the in-force reader does
// (ReaderOptions.AbsentColumns), with the layout's derived fields filled in each row (layout.Reader.Derive)
// for the holding the row's own fields and attributes make. A holding no
// rule matches (no row of the table) reads the field blank, as a blank cell.
//
// at, when given, is the valuation date: a field read from a table along a
// holding index (years to maturity, tenor, loan age, time held, projection
// or calendar year) takes the holding's row on it, as a class key's
// indexed table is read (holdingClock.scheduleValue). With none, and for a
// holding with no maturity on an index read from it (an external asset),
// the table's first row.
func NewRecordReader(r io.Reader, l *layout.Layout, at ...time.Time) (*layout.Reader, error) {
	var val time.Time
	if len(at) > 0 {
		val = at[0]
	}
	d, err := newHoldingDerive(l, val)
	if err != nil {
		return nil, err
	}
	// A column the format names that the file lacks reads the column
	// headed with the field's name, else blank (layout.Reader.Absent), as
	// an in-force file's does: a file chosen for a class keeps the class's
	// format.
	rd, err := layout.NewReaderWithOptions(r, l, layout.ReaderOptions{AbsentColumns: true})
	if err != nil {
		return nil, err
	}
	rd.Derive = d
	return rd, nil
}

// maturityField is each holding kind's maturity field (a structured
// tranche's window end, as its Bond.Maturity); none for an external asset.
var maturityField = map[string]string{"bonds": "maturity_date", KindMortgages: "maturity_date", KindStructured: "window_end_date"}

// holdingKinds are the holding kind (assumptions.HoldingKinds) of each
// holdings record's catalog: the one list of the holdings records
// (HoldingsRecords; TestHoldingKindsCoverCatalogs).
var holdingKinds = map[*layout.Catalog]string{
	bondHoldingsCatalog:       "bonds",
	externalHoldingsCatalog:   "external",
	mortgageHoldingsCatalog:   KindMortgages,
	structuredHoldingsCatalog: KindStructured,
}

// HoldingsRecords are the holdings records (one row per holding: bonds,
// mortgage loans, structured tranches, external assets), sorted.
func HoldingsRecords() []string {
	var out []string
	for c := range holdingKinds {
		out = append(out, c.RecordName())
	}
	slices.Sort(out)
	return out
}

// HoldingKeyFields are the holding keys a holdings record's own fields
// give (a class key's rules match them, assumptions.Holding), each with
// the field it is read from, in the order the pages list them: the one
// list (the derived fields' order, setKey; the class pages' Varies by…
// choices and their messages).
var HoldingKeyFields = [][2]string{{"rating", "rating"}, {"sector", "asset_class"}, {"statement_schedule", "statement_schedule"}}

// HoldingKeyField is the field a holding key is read from (HoldingKeyFields);
// ok false for a key no field gives.
func HoldingKeyField(key string) (field string, ok bool) {
	for _, kf := range HoldingKeyFields {
		if kf[0] == key {
			return kf[1], true
		}
	}
	return "", false
}

// derivedReads is the field each name a derived field's rules or table
// read comes from, for the order they are filled in
// (assumptions.NewHoldingDerivedFields): a holding key's (HoldingKeyFields),
// and the date a holding index is measured from (holdingClock) on a
// holdings record of kind.
func derivedReads(kind string) map[string]string {
	m := map[string]string{assumptions.IndexLoanAge: "origination_date", assumptions.IndexTimeHeld: "purchase_date"}
	for _, kf := range HoldingKeyFields {
		m[kf[0]] = kf[1]
	}
	if f := maturityField[kind]; f != "" {
		m[assumptions.IndexYearsToMaturity], m[assumptions.IndexTenor] = f, f
	}
	return m
}

// setKey gives h the value of field where the field is one of its keys
// (HoldingKeyFields): a derived field filled before the next is read, so
// a rule on it reads the value the page shows. A blank sector is other, as
// a class key's rule sees it (Bond.Class).
func setKey(h *assumptions.Holding, field, value string) {
	value = strings.TrimSpace(value)
	for _, kf := range HoldingKeyFields {
		if kf[1] != field {
			continue
		}
		if kf[0] == "sector" {
			value = classOrOther(value)
		}
		h.SetKey(kf[0], value)
	}
}

// newHoldingDerive reads l's derived fields' rules and tables (a table
// relative to l's file) and returns the reader's Derive filling them; nil
// when l gives none.
func newHoldingDerive(l *layout.Layout, val time.Time) (func(*layout.Row) error, error) {
	ds := l.Derived()
	if len(ds) == 0 {
		return nil, nil
	}
	cat := l.Catalog()
	specs := make([]assumptions.DerivedSpec, len(ds))
	for i, d := range ds {
		num := cat.Field(d.Field)
		k := cat.Fields[num].Kind
		specs[i] = assumptions.DerivedSpec{Num: num, Field: d.Field, Spec: d.Spec, Text: k == layout.Text || k == layout.Switch, Date: k == layout.Date}
	}
	attrs := l.Attributes()
	// The holding keys the reader knows (not portfolio: a file is read
	// before a portfolio holds it, so a rule on it would match nothing).
	keys := slices.DeleteFunc(assumptions.HoldingRuleKeys(), func(k string) bool { return k == "portfolio" })
	known := func(a string) bool { return slices.Contains(keys, a) || slices.Contains(attrs, a) }
	kind := holdingKinds[cat]
	fields, err := assumptions.NewHoldingDerivedFields(specs, l.SourceFile, known,
		"a holding's rating, sector, statement schedule or an attribute the format declares", derivedReads(kind))
	if err != nil {
		return nil, err
	}
	get := func(row *layout.Row, name string) string {
		if i := cat.Field(name); i >= 0 {
			return strings.TrimSpace(row.Fields[i])
		}
		return ""
	}
	// The date fields a holding's clock reads, by field number (below 0:
	// not a field of the record).
	clock := [3]int{cat.Field(maturityField[kind]), cat.Field("origination_date"), cat.Field("purchase_date")}
	return func(row *layout.Row) error {
		h := assumptions.Holding{ID: get(row, "asset_id"), Kind: kind, Attrs: row.Attributes()}
		for _, kf := range HoldingKeyFields {
			setKey(&h, kf[1], get(row, kf[1]))
		}
		var at func(*assumptions.IndexSchedule) (float64, bool)
		if !val.IsZero() {
			// The row's clock on the valuation date, as a bond's (Bond.clock):
			// parsed once, and again only when a date changed since, given by
			// rules or a table filled before the fields read along it
			// (derivedReads).
			var k holdingClock
			var read [3]string
			at = func(s *assumptions.IndexSchedule) (float64, bool) {
				var dates [3]string
				for i, f := range clock {
					if f >= 0 {
						dates[i] = row.Fields[f]
					}
				}
				if k.val.IsZero() || dates != read {
					k, read = holdingClock{val: val, bought: val}, dates
					k.maturity, _ = yamlx.ParseDate(dates[0])
					k.origin, _ = yamlx.ParseDate(dates[1])
					if d, err := yamlx.ParseDate(dates[2]); err == nil {
						k.bought = d
					}
				}
				if k.maturity.IsZero() && (byMaturity(s.Index) || byMaturity(s.SecondIndex)) {
					return 0, false // no maturity (an external asset): the first row
				}
				return k.scheduleValue(s, val), true
			}
		}
		name, err := fields.FillHolding(row.Fields, h, setKey, at)
		if err != nil {
			id := h.ID
			if id == "" {
				id = "record"
			}
			return layout.FieldErr(fmt.Errorf("asset %s: %w", id, err), name)
		}
		return nil
	}, nil
}

// DerivedFiles are the files l's derived fields read (each from_table,
// the field's own or a rule's), relative paths read against l's file: the
// inputs a page that caches what l reads must watch besides l and its
// records.
func DerivedFiles(l *layout.Layout) []string {
	var out []string
	for _, d := range l.Derived() {
		for _, f := range tablesOf(d.Spec) {
			if p := yamlx.Rel(l.SourceFile, f); !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	slices.Sort(out)
	return out
}

// DerivedTableFields are l's derived fields that read a table by a path
// relative to l's file: a format not saved yet has no place to read them
// from (the layout wizard's preview of a new format reads them blank).
func DerivedTableFields(l *layout.Layout) []string {
	var out []string
	for _, d := range l.Derived() {
		if slices.ContainsFunc(tablesOf(d.Spec), func(f string) bool { return !filepath.IsAbs(f) }) {
			out = append(out, d.Field)
		}
	}
	return out
}

// tablesOf are the tables a derived field's spec reads (each from_table,
// the field's own or a rule's), as written.
func tablesOf(spec any) []string {
	var out []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if s, ok := e.(string); ok && k == "from_table" && strings.TrimSpace(s) != "" {
					out = append(out, strings.TrimSpace(s))
					continue
				}
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(spec)
	return out
}

// dateOf is an optional valuation date (the public readers' at): zero for
// none.
func dateOf(at []time.Time) time.Time {
	if len(at) == 0 {
		return time.Time{}
	}
	return at[0]
}

// byMaturity reports whether a holding index is read from the maturity
// (years to maturity, tenor).
func byMaturity(index string) bool {
	return index == assumptions.IndexYearsToMaturity || index == assumptions.IndexTenor
}

// absentIn are the columns the layout l names that the file body lacks,
// as a reader of the file reads them (layout.Reader.Absent): the header
// alone is read. Nil when it has them all, or the reader does not open
// (the file's own read says why).
func absentIn(body []byte, l *layout.Layout) []layout.AbsentColumn {
	rd, err := NewRecordReader(bytes.NewReader(body), l)
	if err != nil {
		return nil
	}
	return rd.Absent()
}

// AbsentColumns are, for each file of the pool's classes (holdings, then
// companions, then cash flows) whose format names a column the file lacks,
// the file and those columns as a load reads them (FileInfo: Portfolio,
// Class, Role, File, Layout, Absent): the header alone is read, so a
// caller that does not load the pool (a close re-run served from its
// caches) can still record them. A file that cannot be read, or read
// through a built-in layout, is passed over: its load says why.
func (s PoolSpec) AbsentColumns() []FileInfo {
	var out []FileInfo
	for _, p := range s.Portfolios {
		for _, c := range p.Classes {
			// The roles a load gives them (FileInfo.Role): a companion is
			// read as holdings.
			refs := []FileRef{c.Holdings}
			roles := []string{"holdings"}
			for _, f := range c.Companions {
				refs, roles = append(refs, f), append(roles, "holdings")
			}
			for _, f := range c.Cashflows {
				refs, roles = append(refs, f), append(roles, "cashflows")
			}
			for i, ref := range refs {
				if ref.File == "" || layout.Builtin(ref.Layout) {
					continue
				}
				body, err := yamlx.ReadFile(ref.File)
				if err != nil {
					continue
				}
				l, err := LoadLayout(ref.Layout)
				if err != nil {
					continue
				}
				if a := absentIn(body, l); len(a) > 0 {
					out = append(out, FileInfo{Portfolio: p.Name, Class: c.name(), Role: roles[i], File: ref.File, Layout: ref.Layout, Record: l.Catalog().RecordName(), Absent: a})
				}
			}
		}
	}
	return out
}

// UniverseAbsent is the strategy's purchase universe file and the columns
// its format names that it lacks, as the strategy's load reads them
// (FileInfo: Role universe, File, Layout, Absent); nil when the pool has
// no strategy, the strategy no universe, a universe with every column, or
// a strategy or universe that does not read (its load says why). For a
// caller that does not load the pool (a close re-run served from its
// caches).
func (s PoolSpec) UniverseAbsent() *FileInfo {
	if s.Strategy == nil || s.Strategy.File == "" {
		return nil
	}
	path := s.Strategy.File
	var d strategyDoc
	if _, err := yamlx.LoadWith(path, FileOptions(StrategyPathKeys, nil), &d); err != nil {
		return nil
	}
	u := d.Universe
	if u == nil || u.File == nil || u.Layout == nil || strings.TrimSpace(*u.File) == "" || strings.TrimSpace(*u.Layout) == "" {
		return nil
	}
	file, lay := yamlx.Rel(path, strings.TrimSpace(*u.File)), strings.TrimSpace(*u.Layout)
	if lay != BuiltinPurchaseUniverse {
		lay = yamlx.Rel(path, lay)
	}
	uv, err := readUniverse(file, lay, func(layout.Rejection) {}, func(string) {})
	if err != nil || len(uv.absent) == 0 {
		return nil
	}
	return &FileInfo{Role: "universe", File: file, Layout: lay, Record: RecordPurchaseUniverse, Absent: uv.absent}
}
