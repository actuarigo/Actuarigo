package gui

// GET /api/table/input describes the input and its side's choices.
// POST /api/table/write saves the long-format grid and its metadata.
// Inline lists keep their existing representation while their shape fits it.

import (
	"bytes"
	"crypto/rand"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// listIndexOf is the index of a list key whose positions are years from 1
// (its value written inline: TB2b §3's first row), "" for none.
func listIndexOf(key string) string {
	switch {
	case strings.HasSuffix(key, "_by_policy_year"):
		return assumptions.IndexPolicyYear
	case strings.HasSuffix(key, "_by_projection_year"):
		return assumptions.IndexProjectionYear
	}
	return ""
}

// tableInput is what an input's table may be (GET /api/table/input).
type tableInput struct {
	Key string `json:"key"`
	// Format is list, generic or a dedicated format's id; Label the
	// dedicated format's name.
	Format string `json:"format"`
	Label  string `json:"label,omitempty"`
	// Writable says the page may save it; ReadOnly, when not, why in one
	// line.
	Writable bool   `json:"writable"`
	ReadOnly string `json:"read_only,omitempty"`
	// Indexes are the common choices for the policy or holdings side.
	// Interpolate names the axes this input can interpolate. Default
	// describes legacy storage where needed to identify its shape.
	Indexes     []string `json:"indexes"`
	Interpolate []string `json:"interpolate"`
	Default     string   `json:"default"`
	// ListIndex is a list key's own index (policy_year): a 1-D table on it
	// with no varies-by is written inline in the key.
	ListIndex string `json:"list_index,omitempty"`
	// Value is a generic table's value column (rate over time, value for
	// one per record and on every holdings table).
	Value string `json:"value"`
	Units string `json:"units,omitempty"`
	// Rows and Columns are a dedicated format's fixed axes in words.
	Rows    string `json:"rows,omitempty"`
	Columns string `json:"columns,omitempty"`
	// Holdings: the input is an asset class key (its Varies by fields are
	// the holdings').
	Holdings bool `json:"holdings,omitempty"`
	// ListForm is how a list key writes its rows inline (TB2b §3's first
	// row, each in the key's own form): years (a list, position 1 at
	// ListStart: policy year 1, loan age 0), art ({start_age, rates}: by
	// attained age from start_age), map ({year: value}: calendar years,
	// each held until the next), steps ([{age, value}]: by attained age,
	// each held until the next).
	ListForm  string `json:"list_form,omitempty"`
	ListStart int    `json:"list_start"`
	// Generic: the input also reads a generic table (a from_table pick),
	// so its index can change and it can vary by a field; else its shape
	// is its list form's.
	Generic bool `json:"generic"`
	// OwnOnly: the input reads no table file at all, only its own list
	// (an asset class's default multiplier, a list by post-level year):
	// the drawer offers it a New table only.
	OwnOnly bool `json:"own_only,omitempty"`
	// Ending: a list whose value is 0 after its last year (a surrender
	// charge), not its last year's held.
	Ending bool `json:"ending,omitempty"`
	// A standard table's input (TB5): Columns0 the legacy second index
	// ("" for none); Outside the rule past each index's rows its field
	// declares (stop, zero; an index not named holds); KeyColumns the only
	// key columns it may vary by (nil for any field); OneIndex: it steps
	// along exactly one of its indexes.
	Columns0   string            `json:"default_columns,omitempty"`
	Outside    map[string]string `json:"outside,omitempty"`
	KeyColumns []string          `json:"key_columns,omitempty"`
	// NamesFile: the key's value is the table's file itself (a scale, a
	// rider's table), not a number read from one ({from_table: file}): how
	// the page writes a part of a block or of a list's item.
	NamesFile bool `json:"names_file,omitempty"`
	OneIndex  bool `json:"one_index,omitempty"`
	// IndexesOnly: the table is its field's declared indexes and nothing
	// else (a document number's table, its schema row's Indexes): no
	// second index as columns, varied by no other field.
	IndexesOnly bool `json:"indexes_only,omitempty"`
	// A table of a declared shape (assumptionField.TableShape, a spread
	// table: spreadtable.go): Shape the shape; Between how it is always
	// read between rows (no choice on the page, nothing written in the
	// key: the saved value stays the file's name), BetweenLabel that on
	// the Shape group's row and BetweenWords in the read-back; ValueLabel
	// the value column's heading.
	Shape        string `json:"shape,omitempty"`
	Between      string `json:"between,omitempty"`
	BetweenLabel string `json:"between_label,omitempty"`
	BetweenWords string `json:"between_words,omitempty"`
	ValueLabel   string `json:"value_label,omitempty"`
	// IndexWords are a declared shape's own names for its indexes
	// (projection_year: "Year"); RowsNote a line under its Rows row.
	IndexWords map[string]string `json:"index_words,omitempty"`
	RowsNote   string            `json:"rows_note,omitempty"`
	// A shape whose row index is a label, not a number (a curve's tenor,
	// 3m or 10y: VP2d): IndexPattern the labels it takes (a regular
	// expression; the rows saved are those matching, each once by its
	// text), IndexFirst a new table's first row.
	IndexPattern string `json:"index_pattern,omitempty"`
	IndexFirst   string `json:"index_first,omitempty"`
	// A shape whose file holds its values in columns of their own (UP1c's
	// yearly averages, shown as the file holds it): ColumnWords each
	// column's heading (any UP1c shape's, the drawer's preview), NewHeader a new table's columns (its rows none),
	// AddRows its rows added and removed on the page, NoPast no "Past the
	// last row" line. Checked: a table of the shape is read through its
	// reader before it is written (POST /api/table/check), and refused in
	// words (a percent typed for a decimal).
	ColumnWords map[string]string `json:"column_words,omitempty"`
	NewHeader   []string          `json:"new_header,omitempty"`
	AddRows     bool              `json:"add_rows,omitempty"`
	NoPast      bool              `json:"no_past,omitempty"`
	Checked     bool              `json:"checked,omitempty"`
	// TableKind is the kind of table the input declares it takes (its
	// schema row's, CL4a: the table browser orders by it, never hides by
	// it); TagKinds the kinds any table may be tagged with, in words (the
	// table page's Kind row).
	TableKind string        `json:"table_kind,omitempty"`
	TagKinds  []libraryKind `json:"tag_kinds"`
	// NewFor is what a new table of the input is for, filled in as it
	// opens (a valuation's curve: its basis as the pages name it, "IFRS
	// 17"); "" for none.
	NewFor string `json:"new_for,omitempty"`
}

// tableInputAt answers GET /api/table/input?key=&class=.
func (s *Server) tableInputAt(r *http.Request) (any, error) {
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" {
		return nil, errors.New("key: give an input")
	}
	class := strings.TrimSpace(r.URL.Query().Get("class"))
	typ := ""
	if class != "" {
		if model := s.modelPath(); model != "" {
			if ps, _, err := modelAssets(s.files(), model); err == nil {
				for _, p := range ps {
					for _, c := range p.Classes {
						if c.Name == class {
							typ = c.Type
						}
					}
				}
			}
		}
	}
	return inputOf(key, class != "" || r.URL.Query().Get("side") == "holdings", typ), nil
}

// inputOf combines the storage description with the common side choices.
func inputOf(key string, holdings bool, typ string) tableInput {
	in := storedTableInput(key, holdings, typ)
	_, standard := assumptions.StandardInputOf(key)
	in.NamesFile = standard || assumptions.TablePickHasFile(itemIndex.ReplaceAllString(key, "[]"))
	if f, ok := fieldByKey(key); ok {
		in.TableKind = f.TableKind
	}
	in.TagKinds = tableKindChoices()
	if holdings || in.Holdings || in.Shape == tableCurve || in.Shape == tableAverages || tableValuationKey(key) {
		in.Holdings = true
		in.Indexes = slices.Clone(assumptions.HoldingIndexes)
		in.IndexPattern, in.IndexFirst = assumptions.TenorIndexPattern, assumptions.TenorIndexFirst
	} else {
		in.Indexes = assumptions.PolicyTableIndexes()
	}
	// A document's number that reads a table along its own index (the
	// statements' earned rate, by projection year): that index alone.
	if ix := numberTableIndexes(key); len(ix) > 0 {
		in.Indexes = slices.Clone(ix)
	}
	return in
}

func tableValuationKey(key string) bool {
	return strings.HasPrefix(key, "us_stat.")
}

func storedTableInput(key string, holdings bool, typ string) tableInput {
	if shape := tableShapeOf(key); shape != "" {
		return inputOfShape(key, shape)
	}
	in := tableInput{Key: key, Indexes: []string{}, Interpolate: []string{}, Holdings: holdings, Writable: true}
	if holdings {
		in.Value = "value"
		for _, f := range documentSchemas[docAssetClass].Fields {
			if f.Key == key && f.BlankDefault != nil {
				in.Units = f.BlankDefault.TableUnits()
				break
			}
		}
		if f, ok := classFieldIndexes()[key]; ok {
			in.Indexes = f
		}
		if typ != "" {
			in.Indexes = assets.KeyIndexes(key, typ)
		}
		if in.Indexes == nil {
			in.Indexes = []string{}
		}
		if slices.Contains(in.Indexes, assumptions.IndexYearsToMaturity) {
			in.Interpolate = append(in.Interpolate, assumptions.IndexYearsToMaturity)
			in.Default = assumptions.IndexYearsToMaturity
		} else if len(in.Indexes) > 0 {
			in.Default = in.Indexes[0]
		}
		if slices.Contains(in.Indexes, assumptions.IndexTenor) {
			in.Interpolate = append(in.Interpolate, assumptions.IndexTenor)
		}
		in.Format, in.Generic = "generic", true
		switch {
		case key == "defaults.scalar_by_projection_year":
			// A list by projection year that takes no table (TB1b).
			in.Format, in.ListIndex, in.ListForm, in.ListStart, in.Generic, in.OwnOnly = "list", assumptions.IndexProjectionYear, "years", 1, false, true
			in.Indexes, in.Interpolate, in.Default = []string{assumptions.IndexProjectionYear}, []string{}, assumptions.IndexProjectionYear
		case key == "prepayment.cpr" || strings.HasSuffix(key, "_by_loan_year"):
			// A list by loan year: loan year 1 is loan age 0.
			in.Format, in.ListIndex, in.ListForm, in.ListStart = "list", assumptions.IndexLoanAge, "years", 0
			if !slices.Contains(in.Indexes, assumptions.IndexLoanAge) {
				in.Indexes = append([]string{assumptions.IndexLoanAge}, in.Indexes...)
			}
			// A new table starts on the key's own index, so it stays the
			// key's list until its shape changes (TB3).
			in.Default = assumptions.IndexLoanAge
		}
		return in
	}
	// A treaty file's list key (TB4: treaty.<key>, the treaty page's table
	// page): its list by policy year, written inline in the treaty, its
	// shape its own (a treaty reads no table file for it).
	if k, ok := strings.CutPrefix(key, "treaty."); ok && strings.HasSuffix(k, "_by_policy_year") {
		in.Format, in.ListIndex, in.ListForm, in.ListStart, in.Default, in.Value, in.OwnOnly = "list", assumptions.IndexPolicyYear, "years", 1, assumptions.IndexPolicyYear, "rate", true
		in.Indexes = []string{assumptions.IndexPolicyYear}
		return in
	}
	// A document's number that reads a table along its own index (the
	// statements' earned rate, PJ1c: a rate by projection year, the rows
	// stepping and the last held, varied by nothing else): one value per
	// row of that index.
	if ix := numberTableIndexes(key); len(ix) > 0 {
		in.Format, in.Generic, in.Value, in.Units = "generic", true, "value", yamlx.TableUnitRate
		in.Indexes, in.Default, in.OneIndex, in.IndexesOnly = slices.Clone(ix), ix[0], len(ix) == 1, true
		return in
	}
	f, isField := fieldByKey(key)
	if f.BlankDefault != nil {
		in.Units = f.BlankDefault.TableUnits()
	}
	// The dedicated list forms (TB1a: each reader declares its own index):
	// written inline in their own form, their shape fixed (no generic table
	// form to turn into).
	if li, form := dedicatedListOf(key, f.Kind); form != "" {
		in.Format, in.ListIndex, in.ListForm, in.Default, in.Value = "list", li, form, li, "rate"
		in.Indexes = []string{li}
		return in
	}
	// A list a widget draws inside a block or a list's item (TB3: a
	// guarantee's credited rate, an index strategy's cap by policy year:
	// account_value.contract.glwb[1].utilization_by_policy_year), or one
	// whose rows are years of their own (post_level_term.flat_multiple, by
	// post-level year): written inline, its shape its own.
	if li := nestedListOf(key, f, isField); li != "" {
		// Indexed items have no top-level field. Use the same declaration
		// the loader checks, including participation and credit multipliers.
		if blank, ok := assumptions.NumericBlank(key); ok {
			in.Units = blank.TableUnits()
		}
		in.Format, in.ListIndex, in.ListForm, in.ListStart, in.Default, in.Value, in.OwnOnly = "list", li, "years", 1, li, "rate", li == postLevelYear
		in.Indexes = []string{li}
		// One rule's list of a list key (lapse.rates_by_policy_year[2]):
		// the key's own first year and ending.
		if rf, ok := fieldByKey(trailingIndex.ReplaceAllString(key, "")); ok && !isField {
			if rf.VecStart > 0 {
				in.ListStart = rf.VecStart
			}
			in.Ending = rf.Kind == kindVVectorEnding
		}
		return in
	}
	if key == "treaty.rates" {
		in.Format, in.Generic, in.Value = "generic", true, "rate"
		in.Units = yamlx.TableUnitPerThousand
		return in
	}
	if si, ok := assumptions.StandardInputOf(key); ok {
		// A standard table (TB5): long, its field's indexes as rows and
		// columns, its key columns as Varies by; read stepping between
		// rows, or interpolating along an attained or issue age it
		// declares (the key {file, between: interpolate}).
		in.Format, in.Label, in.Generic, in.Value = "generic", si.Label, true, "rate"
		in.Units = si.Units
		in.Indexes, in.Outside, in.OneIndex = slices.Clone(si.Indexes), si.Outside, si.OneIndex
		for _, ix := range si.Indexes {
			if ix == assumptions.IndexAttainedAge || ix == assumptions.IndexIssueAge {
				in.Interpolate = append(in.Interpolate, ix)
			}
		}
		in.Default = si.Indexes[0]
		if len(si.Indexes) > 1 && !si.OneIndex {
			in.Columns0 = si.Indexes[1]
		}
		if si.SexOnly {
			in.KeyColumns = []string{"sex"}
		}
		return in
	}
	if assumptions.TablePickHasFile(itemIndex.ReplaceAllString(key, "[]")) {
		in.Format, in.Generic, in.Value = "generic", true, "rate"
		in.Interpolate = []string{assumptions.IndexAttainedAge, assumptions.IndexIssueAge}
		in.Units = yamlx.TableUnitRate
		if strings.Contains(key, ".coi.") || strings.Contains(key, "_per_1000.") {
			in.Units = yamlx.TableUnitPerThousand
		}
		return in
	}
	if ix := assumptions.OverTimeKeys()[key]; len(ix) > 0 {
		in.Indexes = slices.Clone(ix)
	} else if f, ok := fieldByKey(key); ok && len(f.Indexes) > 0 {
		in.Indexes = slices.Clone(f.Indexes)
	}
	if t, ok := rateTableKeys[key]; ok && len(in.Indexes) == 0 {
		in.Indexes = slices.Clone(assumptions.OverTimeKeys()[t])
	}
	if _, ok := rateTableKeys[key]; ok {
		in.Units = yamlx.TableUnitRate
	}
	in.Value = "value"
	if len(in.Indexes) > 0 {
		in.Value = "rate"
		in.Default = in.Indexes[0]
		if slices.Contains(in.Indexes, assumptions.IndexPolicyYear) {
			in.Default = assumptions.IndexPolicyYear
		}
	}
	for _, axis := range []string{assumptions.IndexAttainedAge, assumptions.IndexIssueAge} {
		if slices.Contains(in.Indexes, axis) {
			in.Interpolate = append(in.Interpolate, axis)
		}
	}
	in.Format = "generic"
	in.Generic = true
	if li := listIndexOf(key); li != "" {
		if f, ok := fieldByKey(key); ok && (f.Kind == kindVector || f.Kind == kindVVector || f.Kind == kindVVectorEnding) {
			in.Format, in.ListIndex, in.ListForm, in.ListStart, in.Ending = "list", li, "years", 1, f.Kind == kindVVectorEnding
			if f.VecStart > 0 {
				in.ListStart = f.VecStart // a trail commission's list starts at year 2
			}
			if !slices.Contains(in.Indexes, li) {
				in.Indexes = append([]string{li}, in.Indexes...)
			}
			if in.Default == "" {
				in.Default = li
			}
		}
	}
	return in
}

// dedicatedListOf is a dedicated list key's index and inline form ("" for
// none): an ART scale ({start_age, rates}: the post-level-term ART
// premiums, a secondary guarantee's shadow COI by attained age), the
// dividend scale's changes by calendar year ({year: value}), a GLWB's
// steps by attained age ([{age, value}]).
func dedicatedListOf(key, kind string) (index, form string) {
	switch {
	case kind == kindVART || strings.HasSuffix(key, "coi_by_attained_age"):
		return assumptions.IndexAttainedAge, "art"
	case strings.HasSuffix(key, "_by_calendar_year"):
		return assumptions.IndexCalendarYear, "map"
	case strings.HasSuffix(key, "withdrawal_pct_by_age"), strings.HasSuffix(key, "utilization_by_age"):
		return assumptions.IndexAttainedAge, "steps"
	}
	return "", ""
}

// itemIndex is an item's place in its list, inside a key (riders[0].…).
var itemIndex = regexp.MustCompile(`\[\d+\]`)

// trailingIndex is a key's places in lists at its end ([2]: one rule of a
// list key, or one item).
var trailingIndex = regexp.MustCompile(`(\[\d+\])+$`)

// postLevelYear is the index of a list by post-level year (the years
// after a level term ends): a page's word only, no table file reads it.
const postLevelYear = "post_level_year"

// nestedListOf is the index of a list key that is no field of its own (a
// key inside a block or an item, by its place) or whose rows step along a
// year no table reads (by post-level year), "" for any other.
func nestedListOf(key string, f assumptionField, isField bool) string {
	if isField {
		if (f.Kind == kindVVector || f.Kind == kindVector) && strings.HasPrefix(key, "post_level_term.") && listIndexOf(key) == "" {
			return postLevelYear
		}
		return ""
	}
	// A rule's list (a list key's rule by its place: key[2]) is named by
	// its key.
	k := trailingIndex.ReplaceAllString(key, "")
	last := k[strings.LastIndexAny(k, ".]")+1:]
	switch {
	case last == "by_policy_year" || strings.HasSuffix(last, "_by_policy_year"):
		return assumptions.IndexPolicyYear
	case strings.HasSuffix(last, "_by_projection_year"):
		return assumptions.IndexProjectionYear
	}
	return ""
}

// classFieldIndexes are the indexes each class key declares (the class
// file's fields' indexes tag), by dotted key.
func classFieldIndexes() map[string][]string {
	out := map[string][]string{}
	for k, ix := range assets.ClassKeyIndexes() {
		out[k] = ix
	}
	return out
}

// indexColumn reports whether a header cell names an index a table's rows
// can step along (a policy's or a holding's, or one of extra: a standard
// table's own indexes, TB5).
func indexColumn(c string, extra ...string) bool {
	return assumptions.IsTableIndex(c, extra...)
}

// tableWriteReq is a table as the page holds it, to be written in key's
// format at path.
type tableWriteReq struct {
	Path   string     `json:"path" path:"file"`
	Key    string     `json:"key"`
	Header []string   `json:"header"`
	Rows   [][]string `json:"rows"`
	// ForSensitivity is the sensitivity file (one product's override or
	// an every-product file) the table is changed in (SN1a §5, P9): the
	// table is then written as the sensitivity's own copy
	// (sensitivityCopy), never over Path, and the answer's path and rel
	// name the copy for the page to set on the key.
	ForSensitivity string               `json:"for_sensitivity,omitempty" path:"file"`
	Metadata       *yamlx.TableMetadata `json:"metadata,omitempty"`
}

// madeTable is a table file a page's save wrote, before the document that
// names it: the text it wrote, and the file as it was (existed).
type madeTable struct {
	path    string
	text    []byte
	existed bool
	was     []byte
	from    []byte // the table a sensitivity's first copy was made of, nil for none
	broke   bool   // the refused save found that the document's loader refuses it (judgeTables)
	// What the check of it alone found (checkTable), once judged: why it is
	// refused, or what stopped the check.
	judged     bool
	why, stops error
}

// before is the table before the write, ok when there was one: the file as
// it was, or the one it is a copy of.
func (m madeTable) before() (text []byte, ok bool) {
	if m.existed {
		return m.was, true
	}
	return m.from, m.from != nil
}

// asWritten reports whether the file still holds the text the write gave it.
func (m madeTable) asWritten() bool {
	now, err := disk.Read(m.path)
	return err == nil && bytes.Equal(now, m.text)
}

// tableSaves is what the server keeps of the pages' saves of tables, each by
// a receipt the page holds until its save ends. mu holds one table's write or
// take-back at a time, so that neither lands on the other.
type tableSaves struct {
	mu   sync.Mutex
	once sync.Once
	kept struct {
		made    *lru[string, madeTable]  // the files written (tableWrite)
		checked *lru[string, checkedDoc] // the documents checked before (checkFirst)
		left    *lru[string, []byte]     // by path: a file a save created that could not be removed
	}
}

// checkedDoc is a document's check before its save wrote any table.
type checkedDoc struct{ err error }

// keptReceipts is how many receipts are kept: a save writes a table or two,
// and a page left before its save ended never gives its own back.
const keptReceipts = 32

func (t *tableSaves) made() *lru[string, madeTable] { t.start(); return t.kept.made }

func (t *tableSaves) checked() *lru[string, checkedDoc] { t.start(); return t.kept.checked }

func (t *tableSaves) left() *lru[string, []byte] { t.start(); return t.kept.left }

func (t *tableSaves) start() {
	t.once.Do(func() {
		t.kept.made, t.kept.checked, t.kept.left = newLRU[string, madeTable](keptReceipts), newLRU[string, checkedDoc](keptReceipts), newLRU[string, []byte](keptReceipts)
	})
}

// checkFirst checks a document whose save is about to write a table, the
// table still as it was, and gives the receipt of that check: the save is
// then held against it (checkBeforeTables). No file is put back to ask.
func (s *Server) checkFirst(req docReq) string {
	receipt := rand.Text()
	s.tableSaves.checked().put(receipt, checkedDoc{s.saveCheck(req)})
	return receipt
}

// judgeTables records, for a save that wrote tables and ended without its
// document written, whether they keep the document from loading
// (checkBeforeTables, checkTable): what tableTakeBack then does with them.
func (s *Server) judgeTables(req docReq) {
	if len(req.Tables) == 0 {
		return
	}
	now, broke := s.checkBeforeTables(req)
	found := false // one refused on its own account
	for _, receipt := range req.Tables {
		m, ok := s.tableSaves.made().get(receipt)
		if !ok || !m.asWritten() {
			continue
		}
		if !m.judged && !m.broke {
			v := s.checkTable(req, m, nil)
			if !v.named { // one the save would have named
				if text := s.textNaming(req, m); text != nil {
					v = s.checkTable(req, m, text)
				}
			}
			s.judge(receipt, &m, v)
		}
		found = found || m.why != nil
	}
	for _, receipt := range req.Tables {
		if m, ok := s.tableSaves.made().get(receipt); ok {
			// Refused for no table's own error: which it is cannot be told.
			m.broke = m.broke || broke && !found || !m.existed && s.refusesTable(req, receipt, m, nil, now)
			if broke && !found && m.why == nil {
				was, _ := s.tableSaves.checked().get(req.Before)
				added, _ := errorsMoved(was.err, s.saveCheck(req))
				m.why = linesError(added)
			}
			s.tableSaves.made().put(receipt, m)
		}
	}
}

// tableWords are what a save that did not end with its document written says
// of its tables: why each refused one is, and what stopped the check of the
// ones that stay.
func (s *Server) tableWords(req docReq) (refused, stops error) {
	var errs []error
	for _, receipt := range req.Tables {
		m, ok := s.tableSaves.made().get(receipt)
		switch {
		case !ok:
		case m.broke:
			errs = append(errs, m.why)
		case stops == nil && m.existed:
			stops = m.stops
		}
	}
	return errors.Join(errs...), stops
}

// textNaming is the document as the save would have written it, when that
// names the table m and the file on disk does not: the whole save's text, or
// (a value of it cannot be written) the file with only the values that name
// the table; nil for neither.
func (s *Server) textNaming(req docReq, m madeTable) []byte {
	if req.New || len(req.Values) == 0 {
		return nil
	}
	names := func(v any) bool {
		return anyText(v, func(t string) bool {
			return tableDocFile.MatchString(t) && strings.EqualFold(filepath.Clean(resolve(filepath.Dir(req.Path), t)), filepath.Clean(m.path))
		})
	}
	naming := map[string]any{}
	for k, v := range req.Values {
		if names(v) {
			naming[k] = v
		}
	}
	if len(naming) == 0 {
		return nil
	}
	left, _ := s.leaveOut(req)
	if text, _, err := s.emitDoc(left); err == nil {
		return text
	}
	doc, err := s.loadDoc(req.Kind, req.Path, req.Product)
	if err != nil {
		return nil
	}
	maps.Copy(doc.Values, naming)
	req.Values = doc.Values
	left, _ = s.leaveOut(req)
	text, _, err := s.emitDoc(left)
	if err != nil {
		return nil
	}
	return text
}

// anyText reports whether is holds for a text in a page's value.
func anyText(v any, is func(string) bool) bool {
	switch x := v.(type) {
	case string:
		return is(x)
	case []any:
		return slices.ContainsFunc(x, func(e any) bool { return anyText(e, is) })
	case map[string]any:
		for _, e := range x {
			if anyText(e, is) {
				return true
			}
		}
	}
	return false
}

// tablesSaved forgets a save's receipts, its document written.
func (s *Server) tablesSaved(req docReq) {
	s.tableSaves.made().drop(func(k string) bool { return slices.Contains(req.Tables, k) })
	s.tableSaves.checked().drop(func(k string) bool { return k == req.Before })
}

// tableTakeBack answers POST /api/table/take-back ({made}, the receipts),
// which the page calls however its save ended without its document written:
// each table file is as it was before. One the save created is removed, while
// no file of the model names it or when the document that names it refuses
// it (it named a file that was not there, and does again); those it wrote over get their earlier
// text again when the save found that they keep the document from loading
// (judgeTables), and stay saved when they do not. Only the file of the write
// that gave the receipt (once), only while it holds the text that write gave
// it. undone are the receipts of the files put back; one that could not be is
// in errors, and stays. It checks no document, so it reads none of the
// model's settings.
func (s *Server) tableTakeBack(r *http.Request) (any, error) {
	req, err := decode[struct {
		Made []string `json:"made"`
	}](r)
	if err != nil {
		return nil, err
	}
	t := &s.tableSaves
	t.mu.Lock()
	defer t.mu.Unlock()
	undone := []string{}
	var errs []error
	for _, receipt := range req.Made {
		made, ok := t.made().get(receipt)
		if !ok {
			continue
		}
		t.made().drop(func(k string) bool { return k == receipt })
		if !made.asWritten() || made.existed && !made.broke {
			continue
		}
		if made.existed {
			err = disk.Write(made.path, made.was)
		} else if !made.broke && len(s.tableUses(func(p string) bool { return strings.EqualFold(p, filepath.Clean(made.path)) })) > 0 {
			continue
		} else if err = disk.Remove(made.path); err != nil {
			t.left().put(made.path, made.text) // the next save's to remove
		}
		if err != nil {
			errs = append(errs, err)
			if made.existed {
				t.made().put(receipt, made) // to be asked again
			}
			continue
		}
		undone = append(undone, receipt)
	}
	return map[string]any{"ok": len(errs) == 0, "undone": undone, "errors": uiTexts(errors.Join(errs...))}, nil
}

// checkBeforeTables checks the document as it was before this save (its file
// not written) over the tables the save has written over (req.Tables, their
// receipts), and holds it against the check made before they were written
// (req.Before, checkFirst). broke is whether the tables keep it from loading:
// they add an error and put none right (a loader may say only its first, so
// one put right can show the next). base is what the document's own changes
// are then held against: its check over the tables that will be on disk, the
// earlier ones when broke. A save with no check before it is held against
// one that found nothing.
func (s *Server) checkBeforeTables(req docReq) (base error, broke bool) {
	now := s.saveCheck(req)
	if now == nil || !slices.ContainsFunc(req.Tables, func(receipt string) bool {
		m, ok := s.tableSaves.made().get(receipt)
		return ok && m.existed && m.asWritten()
	}) {
		return now, false
	}
	was, _ := s.tableSaves.checked().get(req.Before)
	if added, gone := errorsMoved(was.err, now); len(added) > 0 && !gone {
		return was.err, true
	}
	return now, false
}

// newTableRefused reports whether the document's check after a save (now;
// was, before it) has an error more that names a table file the save wrote:
// the loader refuses the table the save would name (a policy year of 0, or
// one missing). Each such table is marked as one to take back.
func (s *Server) newTableRefused(req docReq, was, now error) bool {
	refused := false
	for _, receipt := range req.Tables {
		if m, ok := s.tableSaves.made().get(receipt); ok && s.refusesTable(req, receipt, m, was, now) {
			m, _ = s.tableSaves.made().get(receipt) // as judged
			refused, m.broke = true, true
			s.tableSaves.made().put(receipt, m)
		}
	}
	return refused
}

// refusesTable is newTableRefused for one table. One the save created is
// held against the check made before it was written (req.Before): a document
// that named the file already had it missing, and has its errors since.
func (s *Server) refusesTable(req docReq, receipt string, m madeTable, was, now error) bool {
	if !m.existed {
		first, _ := s.tableSaves.checked().get(req.Before)
		was = first.err
	}
	added, _ := errorsMoved(was, now)
	if !slices.ContainsFunc(added, func(l string) bool { return errorNamesFile(l, m.path) }) {
		return false
	}
	if _, ok := m.before(); !ok {
		return true
	}
	// One picked with the save, or a copy: refused for what this edit did to
	// it, not for what it held already, and never when that is not told.
	if !m.judged {
		s.judge(receipt, &m, s.checkTable(req, m, nil))
	}
	return m.why != nil
}

// errorNamesFile reports whether an error's text names the file at path: by
// its name, or with as much of its folder as the text gives, whole names
// only (never lapse_rates.csv, b/rates.csv or rates.csv.bak for a/rates.csv).
func errorNamesFile(text, path string) bool {
	slash := func(p string) string { return strings.ToLower(strings.ReplaceAll(p, "\\", "/")) }
	text, path = slash(text), slash(path)
	n := strings.LastIndex(path, "/") + 1
	dir, name := path[:n], path[n:]
	for at := 0; ; {
		i := strings.Index(text[at:], name)
		if i < 0 {
			return false
		}
		start, end := at+i, at+i+len(name)
		if fileNameEnds.MatchString(text[end:]) && endsInFolder(text[:start], dir) {
			return true
		}
		at = end
	}
}

// endsInFolder reports whether text, what an error says before a file's
// name, ends in no folder or in the last folders of dir.
func endsInFolder(text, dir string) bool {
	for strings.HasSuffix(text, "/") {
		text, dir = strings.TrimSuffix(text, "/"), strings.TrimSuffix(dir, "/")
		if strings.HasSuffix(text, "..") { // up from the document's folder: no more to compare
			return true
		}
		folder := dir[strings.LastIndex(dir, "/")+1:]
		if !strings.HasSuffix(text, folder) {
			return false
		}
		text, dir = strings.TrimSuffix(text, folder), strings.TrimSuffix(dir, folder)
	}
	return text == "" || strings.ContainsAny(text[len(text)-1:], " \t\n\"'(:=")
}

// fileNameEnds is what follows a file's name in an error's text.
var fileNameEnds = regexp.MustCompile(`^($|[\s:,;)"'\]]|\.(\s|$))`)

// errorPlace is a place in a file or a list, as a loader's error says it: a
// row put in or taken out above moves it.
var errorPlace = regexp.MustCompile(`\bline \d+|\brow \d+|\[\d+\]|:\d+:`)

// errorsMoved gives the errors after has and before has not, and whether
// before has some after has not, wherever in their files each is. By line: a
// loader gives several errors as one text, in no fixed order.
func errorsMoved(before, after error) (added []string, gone bool) {
	n, said := map[string]int{}, map[string]string{}
	count := func(err error, d int) {
		for _, m := range splitErr(err) {
			for _, l := range strings.Split(m, "\n") {
				if l = strings.TrimSpace(l); l != "" && !errorCount.MatchString(l) {
					k := errorPlace.ReplaceAllString(l, "#")
					n[k], said[k] = n[k]+d, l
				}
			}
		}
	}
	count(before, -1)
	count(after, 1)
	for k, d := range n {
		if d > 0 {
			added = append(added, said[k])
		}
		gone = gone || d < 0
	}
	return added, gone
}

// errorCount is a loader's heading over several errors ("3 errors").
var errorCount = regexp.MustCompile(`\b\d+ errors?$`)

// tableWrite answers POST /api/table/write through the shared CSV writer.
func (s *Server) tableWrite(r *http.Request) (any, error) {
	req, err := decode[tableWriteReq](r)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(req.Path) {
		return nil, errors.New("internal error: path must be absolute")
	}
	if !strings.EqualFold(filepath.Ext(req.Path), ".csv") {
		return nil, errors.New("a table is a .csv file")
	}
	if len(req.Header) == 0 {
		return nil, errors.New("the table has no columns")
	}
	if req.Metadata != nil {
		if err := req.Metadata.CheckUnits(storedTableInput(req.Key, false, "").Units); err != nil {
			return nil, err
		}
	}
	if err := tableKeyRefusal(req.Key, disk.Exists(req.Path)); err != nil {
		return nil, err
	}
	// A table of a checked shape is written only as its reader takes it
	// (UP1c; the page asks first, POST /api/table/check).
	if c, err := s.checkShaped(tableCheckReq{Path: req.Path, Key: req.Key, Header: req.Header, Rows: req.Rows}); err != nil {
		return nil, err
	} else if c.Problem != "" {
		return nil, errors.New(c.Problem)
	}
	orig, _ := disk.Read(req.Path) // a new file has none
	out, err := writeTableCSV(orig, req.Header, req.Rows, req.Metadata)
	if err != nil {
		return nil, err
	}
	target := req.Path
	if req.ForSensitivity != "" {
		if !filepath.IsAbs(req.ForSensitivity) {
			return nil, errors.New("internal error: path must be absolute")
		}
		target = sensitivityCopy(req.ForSensitivity, req.Path)
	}
	if err := disk.MkdirAll(filepath.Dir(target)); err != nil {
		return nil, err
	}
	t := &s.tableSaves
	t.mu.Lock()
	defer t.mu.Unlock()
	was, wasErr := disk.Read(target)
	existed := wasErr == nil || disk.Exists(target)
	// A file a refused save created and could not remove is still that
	// save's, not one that was there before.
	if left, ok := t.left().get(target); ok && wasErr == nil {
		existed = !bytes.Equal(was, left)
		t.left().drop(func(p string) bool { return p == target })
	}
	if err := disk.Write(target, out); err != nil {
		return nil, err
	}
	resp := map[string]any{"ok": true, "path": target}
	if !existed || wasErr == nil {
		receipt := rand.Text()
		var from []byte
		if target != req.Path {
			from = orig
		}
		t.made().put(receipt, madeTable{path: target, text: out, existed: existed, was: was, from: from})
		resp["made"] = receipt
	}
	if req.ForSensitivity != "" {
		resp["rel"] = filepath.ToSlash(relTo(filepath.Dir(req.ForSensitivity), target))
	}
	return resp, nil
}

// sensitivityCopy is where a table a sensitivity changes is written (P9:
// a sensitivity never writes to a file the base reads): table, when it is
// already the sensitivity's own (in its folder's tables/ and named by the
// file), else <sensitivity's folder>/tables/<table>_<sensitivity>.csv, a
// number added when that name is taken by a file the sensitivity does not
// name.
func sensitivityCopy(sens, table string) string {
	dir := filepath.Join(filepath.Dir(sens), "tables")
	stem := strings.TrimSuffix(filepath.Base(sens), filepath.Ext(sens))
	if filepath.Dir(table) == dir && strings.HasSuffix(strings.TrimSuffix(filepath.Base(table), filepath.Ext(table)), "_"+stem) {
		return table // a second edit: the sensitivity's own copy again
	}
	name := strings.TrimSuffix(filepath.Base(table), filepath.Ext(table))
	if i := strings.LastIndex(name, "_"+stem); i > 0 { // a copy of a copy: its first name
		name = name[:i]
	}
	raw, _ := disk.Read(sens)
	for n := 1; ; n++ {
		base := name + "_" + stem
		if n > 1 {
			base = fmt.Sprintf("%s_%d_%s", name, n, stem)
		}
		p := filepath.Join(dir, base+".csv")
		if !disk.Exists(p) || strings.Contains(string(raw), "tables/"+base+".csv") {
			return p
		}
	}
}

// writeTableCSV is the table writer: header and rows as CSV, written as
// orig (the file as it is, nil for a new one) writes its own: its UTF-8
// byte-order mark, its line ending (\r\n or \n), a final line ending or
// none, and the exact text of each record (the header first) whose cells
// are unchanged at the same place. An optional metadata update goes above the header.
func writeTableCSV(orig []byte, header []string, rows [][]string, metadata ...*yamlx.TableMetadata) ([]byte, error) {
	if len(header) == 0 && len(rows) == 0 {
		return slices.Clone(orig), nil
	}
	bom := []byte{0xEF, 0xBB, 0xBF}
	var out bytes.Buffer
	eol, final := "\n", true
	var raws []string
	var recs [][]string
	var update *yamlx.TableMetadata
	if len(metadata) > 0 {
		update = metadata[0]
	}
	if len(orig) > 0 {
		body := orig
		if bytes.HasPrefix(body, bom) {
			out.Write(bom)
			body = body[len(bom):]
		}
		if i := bytes.IndexByte(body, '\n'); i > 0 && body[i-1] == '\r' {
			eol = "\r\n"
		}
		final = bytes.HasSuffix(body, []byte("\n"))
		old, _, skipped, err := yamlx.TableMetadataReader(bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		if update != nil && old == *update {
			update = nil
		}
		declared := false
		for range skipped {
			end := bytes.IndexByte(body, '\n') + 1
			line := body[:end]
			key := tableCommentKey(line)
			if key == "actuarigo table" {
				declared = true
			}
			if update == nil || !declared || key == "" {
				out.Write(line)
			}
			body = body[end:]
		}
		raws, recs = rawRecords(body)
	}
	if update != nil {
		var block bytes.Buffer
		if _, err := update.WriteTo(&block); err != nil {
			return nil, err
		}
		out.WriteString(strings.ReplaceAll(block.String(), "\n", eol))
	}
	all := append([][]string{header}, rows...)
	for i, rec := range all {
		if i > 0 {
			out.WriteString(eol)
		}
		if i < len(recs) && slices.Equal(recs[i], rec) {
			out.WriteString(raws[i])
			continue
		}
		var b bytes.Buffer
		w := csv.NewWriter(&b)
		if err := w.Write(rec); err != nil {
			return nil, err
		}
		w.Flush()
		out.WriteString(strings.TrimRight(b.String(), "\r\n"))
	}
	if final {
		out.WriteString(eol)
	}
	return out.Bytes(), nil
}

func commentLead(recs [][]string) int {
	n := 0
	for n < len(recs) && yamlx.CommentRecord(recs[n]) {
		n++
	}
	return n
}

// tableCommentKey identifies a line belonging to the metadata declaration.
func tableCommentKey(line []byte) string {
	key, _, _ := strings.Cut(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(line)), "#")), ":")
	key = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(key), "_", " "))
	switch key {
	case "actuarigo table", "name", "kind", "for", "source", "table date", "prescribed", "units", "between", "between rows", "past last row", "past last column", "index across columns", "workbook", "imported", "imported values":
		return key
	}
	return ""
}

// rawRecords splits a CSV body into its records' own text (line endings
// dropped) and their cells, skipping blank lines as the grid does; a
// body that does not read as CSV gives none (every record written anew).
func rawRecords(body []byte) (raws []string, recs [][]string) {
	cr := yamlx.NewCSVReader(bytes.NewReader(body))
	cr.FieldsPerRecord = -1
	var start int64
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil
		}
		end := cr.InputOffset()
		raw := strings.TrimRight(string(body[start:end]), "\r\n")
		// A blank line before the record belongs to no record: the record's
		// text starts after it.
		raw = strings.TrimLeft(raw, "\r\n")
		start = end
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" {
			continue
		}
		raws, recs = append(raws, raw), append(recs, rec)
	}
	return raws, recs
}

// shapeWords are a table's shape in words for the drawer's preview and
// the page's read-back: "Rows: attained age 0–120 · Columns: duration
// 1–25, then ultimate · Varies by sex".
func shapeWords(g tableGrid, colWord string, extra ...string) string {
	words := func(c string) string { return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(c)), "_", " ") }
	span := func(col int) string { return indexSpan(g.Rows, col) }
	var parts, keys []string
	// A long table: its index columns as rows and columns.
	var ix []int
	for i, c := range g.Header {
		if indexColumn(c, extra...) && (g.Select == 0 || g.Age != i) {
			ix = append(ix, i)
		}
	}
	if len(ix) > 0 && !(g.Age >= 0 && !indexColumn(g.Header[g.Age], extra...)) {
		parts = append(parts, "Rows: "+words(g.Header[ix[0]])+span(ix[0]))
		if len(ix) > 1 {
			tail := span(ix[1])
			if g.Metadata.PastLastColumn == yamlx.PastColumnContinueByAge {
				selectRows := g
				selectRows.Rows = nil
				var ultimate float64
				for _, row := range g.Rows {
					if ix[1] < len(row) {
						year, err := yamlx.ParseFinite(row[ix[1]])
						if err == nil {
							ultimate = max(ultimate, year)
						}
					}
				}
				for _, row := range g.Rows {
					if ix[1] < len(row) {
						year, err := yamlx.ParseFinite(row[ix[1]])
						if err == nil && year < ultimate {
							selectRows.Rows = append(selectRows.Rows, row)
						}
					}
				}
				tail = indexSpan(selectRows.Rows, ix[1]) + ", then ultimate by attained age"
			}
			parts = append(parts, "Columns: "+words(g.Header[ix[1]])+tail)
		}
		values := []string{"rate", "value"}
		if g.Input != nil && g.Input.Value != "" {
			values = append(values, g.Input.Value) // a declared shape's own (a spread by WAL's spread, UP1c)
		}
		for i, c := range g.Header {
			if !slices.Contains(ix, i) && !slices.Contains(values, strings.ToLower(strings.TrimSpace(c))) {
				keys = append(keys, words(c))
			}
		}
	} else if g.Age >= 0 {
		parts = append(parts, "Rows: "+words(g.Header[g.Age])+span(g.Age))
		var vals []string
		for i := g.Age + 1; i < len(g.Header); i++ {
			vals = append(vals, strings.TrimSpace(g.Header[i]))
		}
		switch {
		case g.Select > 0:
			parts = append(parts, fmt.Sprintf("Columns: %s 1–%d, then ultimate", map[bool]string{true: colWord, false: "duration"}[colWord != ""], g.Select))
		case len(vals) > 1 && allNumbers(vals):
			w := colWord
			if w == "" {
				w = "column"
			}
			parts = append(parts, "Columns: "+w+" "+vals[0]+"–"+vals[len(vals)-1])
		case len(vals) > 1:
			parts = append(parts, "Columns: "+strings.Join(vals, ", "))
		default:
			parts = append(parts, "one value column")
		}
		for _, k := range g.Keys {
			keys = append(keys, words(k.Name))
		}
	} else if v := slices.IndexFunc(g.Header, func(c string) bool {
		return slices.Contains([]string{"rate", "value"}, strings.ToLower(strings.TrimSpace(c)))
	}); v >= 0 {
		// One value per record, split by its key columns.
		parts = append(parts, "One value")
		for i, c := range g.Header {
			if i != v {
				keys = append(keys, words(c))
			}
		}
	} else {
		var cols []string
		for _, c := range g.Header {
			cols = append(cols, words(c))
		}
		parts = append(parts, fmt.Sprintf("%d rows", len(g.Rows)), "Columns: "+strings.Join(cols, ", "))
	}
	if len(keys) > 0 {
		parts = append(parts, "Varies by "+strings.Join(keys, ", "))
	}
	return strings.Join(parts, " · ")
}

func indexSpan(rows [][]string, col int) string {
	lo, hi, n := 0.0, 0.0, 0
	for _, r := range rows {
		if col >= len(r) {
			continue
		}
		x, err := yamlx.ParseFinite(strings.TrimSpace(r[col]))
		if err != nil {
			continue
		}
		if n == 0 || x < lo {
			lo = x
		}
		if n == 0 || x > hi {
			hi = x
		}
		n++
	}
	if n == 0 {
		return ""
	}
	return " " + strconv.FormatFloat(lo, 'f', -1, 64) + "–" + strconv.FormatFloat(hi, 'f', -1, 64)
}

// allNumbers reports whether every text reads as a number.
func allNumbers(xs []string) bool {
	for _, x := range xs {
		if _, err := yamlx.ParseFinite(x); err != nil {
			return false
		}
	}
	return true
}
