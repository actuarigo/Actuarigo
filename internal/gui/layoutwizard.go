package gui

// The layout endpoints: Assets › File formats' wizard (New file format…,
// and Edit on a layout), and the in-force file formats a product's
// Policies › In-force file page maps (UI01_6a), which open, sniff, preview
// and save through the same routes:
//
//	GET  /api/layouts/catalogs  the records a layout can read, with their fields
//	POST /api/layouts/sniff       guesses how a sample file is written
//	GET  /api/layouts/open        an existing layout as the wizard's state
//	POST /api/layouts/preview     reads the sample through the layout being built
//	POST /api/layouts/save        writes the layout file
//
// The wizard's state is the layout file's own structure (layoutState, JSON
// with the YAML keys); its record says the catalog (layoutCatalogs,
// layoutwizard_assets.go). Every read goes through the YAML it renders and
// the engine's own loader and reader (the projection package's for in-force
// files, the assets package's for asset files), so the preview reads a file
// exactly as a run will: there is no second parser.

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// ---- the wizard's state ----------------------------------------------------

// layoutState is a layout as the wizard holds it: the layout file's keys.
type layoutState struct {
	Name string `json:"name"`
	// Record is the layout's record: key ("" or in_force for in-force
	// files, which leave it out).
	Record     string                `json:"record,omitempty"`
	File       fileState             `json:"file"`
	Fields     map[string]*specState `json:"fields"`
	Attributes map[string]*specState `json:"attributes"`
	// DefaultsConfirmed are the fields the user accepted taken as their
	// defaults (defaults_confirmed:).
	DefaultsConfirmed []string `json:"defaults_confirmed,omitempty"`
}

// fileState is the layout's file block.
type fileState struct {
	Type      string `json:"type"`                // delimited or fixed_width
	Delimiter string `json:"delimiter,omitempty"` // one character, or tab
	Header    *bool  `json:"header,omitempty"`
	SkipRows  int    `json:"skip_rows,omitempty"`
}

// specState is one field's or attribute's spec. Codes, constants and
// blanks are held as the loader reads them: text.
type specState struct {
	Column     *string           `json:"column,omitempty"`
	Position   *int              `json:"position,omitempty"`
	Start      *int              `json:"start,omitempty"`
	Length     *int              `json:"length,omitempty"`
	Value      *string           `json:"value,omitempty"`
	Values     map[string]string `json:"values,omitempty"`
	Scale      *float64          `json:"scale,omitempty"`
	Blank      *string           `json:"blank,omitempty"`
	DateFormat *string           `json:"date_format,omitempty"`
	Separator  *string           `json:"separator,omitempty"`
	Default    *string           `json:"default,omitempty"` // attributes only
	// A list field read from several columns (columns: header names, or
	// {start, length}; positions:), given a constant list (value: as a
	// list, held as value_list) or with leave_out or ignore: the wizard
	// keeps them as read and shows the field read-only (set on the product
	// page).
	Columns   []any    `json:"columns,omitempty"`
	Positions []int    `json:"positions,omitempty"`
	ValueList []string `json:"value_list,omitempty"`
	LeaveOut  []string `json:"leave_out,omitempty"`
	Ignore    []string `json:"ignore,omitempty"`
	Kind      *string  `json:"kind,omitempty"` // attributes only: text or number
	// AllowedValues are an attribute's allowed values (its values: list; a
	// field's values: is the code table, Values). Kept as read.
	AllowedValues []string `json:"allowed_values,omitempty"`
	// A field given by rules or a table in place of a column (UI03): the
	// table (from_table) and its headers mapped to in-force fields (the
	// file's columns: under from_table), or the rule list (the field's
	// whole spec in the file), each rule as the file writes it.
	FromTable    *string           `json:"from_table,omitempty"`
	TableColumns map[string]string `json:"table_columns,omitempty"`
	Rules        []any             `json:"rules,omitempty"`
}

// wizardKeys are the layout file's keys the wizard's state holds, by
// block ("file", a field's spec, an attribute's spec).
// TestLayoutWizardCoversLoader checks every key of the loader's layout file
// is in it, so a new loader key fails it until someone decides.
var wizardKeys = map[string][]string{
	"":          {"name", "record", "file", "fields", "attributes", "defaults_confirmed"},
	"file":      {"type", "delimiter", "header", "skip_rows"},
	"field":     {"column", "position", "start", "length", "value", "values", "scale", "blank", "date_format", "separator", "columns", "positions", "leave_out", "ignore", "from_table"},
	"attribute": {"column", "position", "start", "length", "value", "default", "kind", "values"},
}

// fromYAML reads a layout file into the wizard's state.
func fromYAML(raw []byte, source string) (*layoutState, error) {
	type rawSpec struct {
		Column     *string  `yaml:"column"`
		Position   *int     `yaml:"position" blank:"0" blankclass:"feature"`
		Start      *int     `yaml:"start" blank:"0" blankclass:"feature"`
		Length     *int     `yaml:"length" blank:"0" blankclass:"feature"`
		Value      any      `yaml:"value"`
		Values     any      `yaml:"values"` // a field's code table (a mapping), an attribute's allowed values (a list)
		Scale      *float64 `yaml:"scale" blank:"0" blankclass:"feature"`
		Blank      any      `yaml:"blank"`
		DateFormat *string  `yaml:"date_format"`
		Separator  *string  `yaml:"separator"`
		Default    any      `yaml:"default"`
		Columns    any      `yaml:"columns"`
		Positions  []int    `yaml:"positions" blank:"0" blankclass:"feature"`
		LeaveOut   []any    `yaml:"leave_out"`
		Ignore     []any    `yaml:"ignore"`
		Kind       *string  `yaml:"kind"`
		FromTable  *string  `yaml:"from_table"`
	}
	var f struct {
		Name   *string `yaml:"name"`
		Record *string `yaml:"record"`
		File   *struct {
			Type      *string `yaml:"type"`
			Delimiter *string `yaml:"delimiter"`
			Header    *bool   `yaml:"header"`
			SkipRows  *int    `yaml:"skip_rows" blank:"0" blankclass:"feature"`
		} `yaml:"file"`
		Fields            map[string]rulesOr[rawSpec] `yaml:"fields"`
		Attributes        map[string]rawSpec          `yaml:"attributes"`
		DefaultsConfirmed []string                    `yaml:"defaults_confirmed"`
	}
	if _, err := yamlx.Parse(raw, source, &f); err != nil {
		return nil, err
	}
	st := &layoutState{Fields: map[string]*specState{}, Attributes: map[string]*specState{}, DefaultsConfirmed: f.DefaultsConfirmed}
	if f.Name != nil {
		st.Name = *f.Name
	}
	if f.Record != nil {
		st.Record = *f.Record
	}
	if f.File != nil {
		if f.File.Type != nil {
			st.File.Type = *f.File.Type
		}
		if f.File.Delimiter != nil {
			st.File.Delimiter = *f.File.Delimiter
		}
		st.File.Header = f.File.Header
		if f.File.SkipRows != nil {
			st.File.SkipRows = *f.File.SkipRows
		}
	}
	text := func(v any) *string {
		if v == nil {
			return nil
		}
		s := codeText(v)
		return &s
	}
	texts := func(vs []any) []string {
		var out []string
		for _, v := range vs {
			out = append(out, codeText(v))
		}
		return out
	}
	conv := func(r rawSpec) *specState {
		sp := &specState{Column: r.Column, Position: r.Position, Start: r.Start, Length: r.Length, Scale: r.Scale,
			Blank: text(r.Blank), DateFormat: r.DateFormat, Separator: r.Separator, Default: text(r.Default),
			Positions: r.Positions, LeaveOut: texts(r.LeaveOut), Ignore: texts(r.Ignore), Kind: r.Kind, FromTable: r.FromTable}
		switch c := r.Columns.(type) {
		case []any:
			sp.Columns = c
		case map[string]any:
			sp.TableColumns = map[string]string{}
			for h, v := range c {
				sp.TableColumns[h] = codeText(v)
			}
		}
		if list, ok := r.Value.([]any); ok {
			sp.ValueList = texts(list)
		} else {
			sp.Value = text(r.Value)
		}
		switch v := r.Values.(type) {
		case map[string]any:
			if len(v) > 0 {
				sp.Values = map[string]string{}
				for k, x := range v {
					sp.Values[k] = codeText(x)
				}
			}
		case []any:
			sp.AllowedValues = texts(v)
		}
		return sp
	}
	for k, r := range f.Fields {
		if r.Rules != nil {
			st.Fields[k] = &specState{Rules: r.Rules}
			continue
		}
		st.Fields[k] = conv(r.Spec)
	}
	for k, r := range f.Attributes {
		st.Attributes[k] = conv(r)
	}
	return st, nil
}

// rulesOr is a field's spec as the file gives it: a mapping (Spec), or a
// rule list (Rules: the field given by rules, UI03).
type rulesOr[T any] struct {
	Spec  T
	Rules []any
}

func (r *rulesOr[T]) UnmarshalYAML(unmarshal func(any) error) error {
	var raw any
	if err := unmarshal(&raw); err != nil {
		return err
	}
	if list, ok := raw.([]any); ok {
		r.Rules = list
		return nil
	}
	return unmarshal(&r.Spec)
}

// flowValue writes a rule's value or condition in flow YAML: a mapping's
// keys sorted with value last, a list in brackets.
func flowValue(v any) string {
	switch x := v.(type) {
	case map[string]any:
		keys := slices.Sorted(maps.Keys(x))
		slices.SortStableFunc(keys, func(a, b string) int {
			if (a == "value") == (b == "value") {
				return 0
			}
			if a == "value" {
				return 1
			}
			return -1
		})
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = flowText(k) + ": " + flowValue(x[k])
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = flowValue(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case float64:
		return fmtNum(x)
	case int:
		return strconv.Itoa(x)
	case uint64:
		return strconv.FormatUint(x, 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case bool:
		return strconv.FormatBool(x)
	case nil:
		return "null"
	}
	return flowText(fmt.Sprint(v))
}

// codeText is a YAML value as the loader reads it (true is Y).
func codeText(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "Y"
		}
		return "N"
	case float64:
		return fmtNum(x)
	}
	return fmt.Sprint(v)
}

// ---- writing the file --------------------------------------------------------

// specKeyOrder is the order a spec's keys are written in.
var specKeyOrder = []string{"from_table", "column", "position", "start", "length", "columns", "positions", "value", "values", "scale", "blank", "date_format", "separator", "leave_out", "ignore", "default", "kind"}

// flowText writes a text scalar for a flow map or list.
func flowText(s string) string { return yamlx.TextScalar(s) }

// renderSpec is a spec on one line: {column: FACE, scale: 0.01}; a field
// given by rules its rule list, [{plan: A, value: 1000}, {value: 500}].
func renderSpec(sp *specState) string {
	if sp.Rules != nil {
		return flowValue(sp.Rules)
	}
	parts := map[string]string{}
	if sp.FromTable != nil {
		parts["from_table"] = flowText(*sp.FromTable)
		if len(sp.TableColumns) > 0 {
			hs := slices.Sorted(maps.Keys(sp.TableColumns))
			items := make([]string, len(hs))
			for i, k := range hs {
				items[i] = flowText(k) + ": " + flowText(sp.TableColumns[k])
			}
			parts["columns"] = "{" + strings.Join(items, ", ") + "}"
		}
	}
	if sp.Column != nil {
		parts["column"] = flowText(*sp.Column)
	}
	if sp.Position != nil {
		parts["position"] = strconv.Itoa(*sp.Position)
	}
	if sp.Start != nil {
		parts["start"] = strconv.Itoa(*sp.Start)
	}
	if sp.Length != nil {
		parts["length"] = strconv.Itoa(*sp.Length)
	}
	if sp.Value != nil {
		parts["value"] = flowText(*sp.Value)
	}
	flowList := func(xs []string) string {
		items := make([]string, len(xs))
		for i, x := range xs {
			items[i] = flowText(x)
		}
		return "[" + strings.Join(items, ", ") + "]"
	}
	if sp.Columns != nil {
		items := make([]string, len(sp.Columns))
		for i, c := range sp.Columns {
			if m, ok := c.(map[string]any); ok {
				items[i] = fmt.Sprintf("{start: %s, length: %s}", codeText(m["start"]), codeText(m["length"]))
			} else {
				items[i] = flowText(codeText(c))
			}
		}
		parts["columns"] = "[" + strings.Join(items, ", ") + "]"
	}
	if sp.Positions != nil {
		items := make([]string, len(sp.Positions))
		for i, p := range sp.Positions {
			items[i] = strconv.Itoa(p)
		}
		parts["positions"] = "[" + strings.Join(items, ", ") + "]"
	}
	if sp.ValueList != nil {
		parts["value"] = flowList(sp.ValueList)
	}
	if sp.LeaveOut != nil {
		parts["leave_out"] = flowList(sp.LeaveOut)
	}
	if sp.Ignore != nil {
		parts["ignore"] = flowList(sp.Ignore)
	}
	if sp.AllowedValues != nil {
		parts["values"] = flowList(sp.AllowedValues)
	}
	if len(sp.Values) > 0 {
		codes := make([]string, 0, len(sp.Values))
		for k := range sp.Values {
			codes = append(codes, k)
		}
		sortCodes(codes)
		items := make([]string, len(codes))
		for i, k := range codes {
			items[i] = yamlx.QuoteTextScalar(k) + ": " + flowText(sp.Values[k])
		}
		parts["values"] = "{" + strings.Join(items, ", ") + "}"
	}
	if sp.Scale != nil {
		parts["scale"] = fmtNum(*sp.Scale)
	}
	if sp.Blank != nil {
		parts["blank"] = flowText(*sp.Blank)
	}
	if sp.DateFormat != nil {
		parts["date_format"] = flowText(*sp.DateFormat)
	}
	if sp.Separator != nil {
		parts["separator"] = flowText(*sp.Separator)
	}
	if sp.Default != nil {
		parts["default"] = flowText(*sp.Default)
	}
	if sp.Kind != nil {
		parts["kind"] = flowText(*sp.Kind)
	}
	var out []string
	for _, k := range specKeyOrder {
		if v, ok := parts[k]; ok {
			out = append(out, k+": "+v)
		}
	}
	return "{" + strings.Join(out, ", ") + "}"
}

// sortCodes sorts codes as numbers when they all are, else as text.
func sortCodes(codes []string) {
	sort.Slice(codes, func(i, j int) bool {
		a, ea := yamlx.ParseFinite(codes[i])
		b, eb := yamlx.ParseFinite(codes[j])
		if ea == nil && eb == nil && a != b {
			return a < b
		}
		return codes[i] < codes[j]
	})
}

// renderNameList is a list of names as a flow list, after its key's colon:
// " [a, b]".
func renderNameList(names []string) string {
	items := make([]string, len(names))
	for i, n := range names {
		items[i] = flowText(n)
	}
	return " [" + strings.Join(items, ", ") + "]"
}

// renderFileBlock is the file block's lines.
func renderFileBlock(f fileState) []string {
	out := []string{"  type: " + yamlString(f.Type)}
	if f.Delimiter != "" {
		d := yamlx.QuoteTextScalar(f.Delimiter)
		if f.Delimiter == "\t" || strings.EqualFold(f.Delimiter, "tab") {
			d = "tab"
		}
		out = append(out, "  delimiter: "+d)
	}
	if f.Header != nil {
		out = append(out, "  header: "+strconv.FormatBool(*f.Header))
	}
	if f.SkipRows > 0 {
		out = append(out, "  skip_rows: "+strconv.Itoa(f.SkipRows))
	}
	return out
}

// catalogOrder is the catalog's fields in order, for writing them.
func catalogOrder(cat *layout.Catalog) []string {
	return cat.FieldNames()
}

// renderLayout writes a new layout file: a header comment, the name, the
// record (an asset file's), the file block, the fields in catalog order
// and the attributes sorted, each on one line as the shipped layouts are,
// and a closing comment naming the columns not used.
func renderLayout(st *layoutState, sample string, unused []string, today time.Time) []byte {
	var b strings.Builder
	wc := wizardCatalogOf(st.Record)
	what := "In-force"
	if wc != nil && wc.Asset {
		what = wc.Name
	}
	if sample != "" {
		fmt.Fprintf(&b, "# %s layout for %s, set up in the GUI on %s.\n\n", what, filepath.Base(sample), today.Format(yamlx.DateLayout))
	} else {
		fmt.Fprintf(&b, "# %s layout, set up in the GUI on %s.\n\n", what, today.Format(yamlx.DateLayout))
	}
	fmt.Fprintf(&b, "name: %s\n", yamlx.QuoteTextScalar(st.Name))
	if st.Record != "" && st.Record != layout.InForce {
		fmt.Fprintf(&b, "record: %s\n", yamlString(st.Record))
	}
	fmt.Fprintf(&b, "\nfile:\n%s\n", strings.Join(renderFileBlock(st.File), "\n"))
	if len(st.DefaultsConfirmed) > 0 {
		fmt.Fprintf(&b, "\ndefaults_confirmed:%s\n", renderNameList(st.DefaultsConfirmed))
	}
	writeBlock := func(key string, names []string, specs map[string]*specState) {
		if len(names) == 0 {
			return
		}
		width := 0
		for _, n := range names {
			width = max(width, len(flowText(n))+1)
		}
		fmt.Fprintf(&b, "\n%s:\n", key)
		for _, n := range names {
			fmt.Fprintf(&b, "  %-*s %s\n", width, flowText(n)+":", renderSpec(specs[n]))
		}
	}
	var fields []string
	for _, n := range recordOrder(st.Record) {
		if st.Fields[n] != nil {
			fields = append(fields, n)
		}
	}
	for n := range st.Fields {
		if !slices.Contains(fields, n) {
			fields = append(fields, n) // not a catalog field: the loader says so
		}
	}
	writeBlock("fields", fields, st.Fields)
	attrs := make([]string, 0, len(st.Attributes))
	for n := range st.Attributes {
		attrs = append(attrs, n)
	}
	sort.Strings(attrs)
	writeBlock("attributes", attrs, st.Attributes)
	if len(unused) > 0 {
		fmt.Fprintf(&b, "  # not used: %s\n", strings.Join(unused, ", "))
	}
	return []byte(b.String())
}

// patchLayout writes the state into an existing layout's text key by key
// (yamlx.Patch): a key whose value did not change keeps its lines, so the
// file's comments and order survive and a layout saved unchanged is the
// same bytes.
func patchLayout(raw []byte, source string, st *layoutState, keep ...*columnMarks) ([]byte, error) {
	// The original column mappings kept in the file (columnmemory.go): an
	// asset class page's save says which it keeps and puts back; any
	// other save carries over those it finds.
	old, err := fromYAML(raw, source)
	if err != nil {
		return nil, err
	}
	marks := carriedMarks(raw, old, st)
	if len(keep) > 0 && keep[0] != nil {
		marks = keep[0]
	}
	if marks != nil {
		raw = withoutKept(raw, old) // the app's own kept lines only; any other comment stays as it is
	}
	var keys []string
	changed := map[string]bool{}
	values := map[string]func(ind string) string{}
	del := map[string]bool{}
	set := func(key string, same bool, gone bool, render func(ind string) string) {
		keys = append(keys, key)
		changed[key] = !same
		del[key] = gone
		values[key] = render
	}
	set("name", old.Name == st.Name, st.Name == "", func(string) string { return " " + yamlx.QuoteTextScalar(st.Name) })
	set("record", old.Record == st.Record, st.Record == "", func(string) string { return " " + yamlString(st.Record) })
	set("file.type", old.File.Type == st.File.Type, st.File.Type == "", func(string) string { return " " + yamlString(st.File.Type) })
	set("file.delimiter", old.File.Delimiter == st.File.Delimiter, st.File.Delimiter == "", func(string) string {
		return strings.TrimPrefix(renderFileBlock(fileState{Delimiter: st.File.Delimiter})[1], "  delimiter:")
	})
	set("file.header", reflect.DeepEqual(old.File.Header, st.File.Header), st.File.Header == nil, func(string) string {
		return " " + strconv.FormatBool(*st.File.Header)
	})
	set("file.skip_rows", old.File.SkipRows == st.File.SkipRows, st.File.SkipRows == 0, func(string) string { return " " + strconv.Itoa(st.File.SkipRows) })
	set("defaults_confirmed", slices.Equal(old.DefaultsConfirmed, st.DefaultsConfirmed), len(st.DefaultsConfirmed) == 0, func(string) string { return renderNameList(st.DefaultsConfirmed) })
	cols := valueColumns(raw)
	block := func(name string, order []string, olds, news map[string]*specState) {
		for _, n := range order {
			o, nw := olds[n], news[n]
			if o == nil && nw == nil {
				continue
			}
			spec := nw
			set(name+"."+n, reflect.DeepEqual(o, nw), nw == nil, func(ind string) string {
				// Lined up with the block's other values.
				pad := max(1, cols[name]-len(ind)-len(flowText(n))-1)
				return strings.Repeat(" ", pad) + renderSpec(spec)
			})
		}
	}
	order := recordOrder(st.Record)
	for n := range old.Fields {
		if !slices.Contains(order, n) {
			order = append(order, n)
		}
	}
	block("fields", order, old.Fields, st.Fields)
	var attrs []string
	for n := range old.Attributes {
		attrs = append(attrs, n)
	}
	for n := range st.Attributes {
		if old.Attributes[n] == nil {
			attrs = append(attrs, n)
		}
	}
	sort.Strings(attrs)
	block("attributes", attrs, old.Attributes, st.Attributes)
	out, err := patchFields(raw, keys, changed, func(key, ind string) (string, error) { return values[key](ind), nil }, func(key string) bool { return del[key] })
	if err != nil {
		return nil, err
	}
	out = yamlx.KeepSource(raw, out, nil)
	if marks == nil {
		return out, nil
	}
	return marks.apply(out), nil
}

// valueColumns is the column most of each top-level block's values start
// at, in a layout's text (the shipped layouts line their specs up).
func valueColumns(raw []byte) map[string]int {
	counts := map[string]map[int]int{}
	block := ""
	entry := regexp.MustCompile(`^(\s+)[A-Za-z0-9_]+:(\s+)\{`)
	for _, l := range strings.Split(string(raw), "\n") {
		if l != "" && l != "\r" && l[0] != ' ' && l[0] != '#' {
			block, _, _ = strings.Cut(l, ":")
			continue
		}
		if m := entry.FindStringSubmatchIndex(l); m != nil {
			if counts[block] == nil {
				counts[block] = map[int]int{}
			}
			counts[block][m[5]]++
		}
	}
	out := map[string]int{}
	for b, cs := range counts {
		best := 0
		for c, n := range cs {
			if n > cs[best] || n == cs[best] && c < best {
				best = c
			}
		}
		out[b] = best
	}
	return out
}

// ---- sniffing a sample -------------------------------------------------------

// sniffMaxLines is how many lines the guesses read.
const sniffMaxLines = 1000

// sniffDelimiters are the delimiters tried, in order of preference.
var sniffDelimiters = []string{",", "|", "\t", ";"}

// wizardDateFormats are the date formats the wizard offers.
var wizardDateFormats = []string{"YYYY-MM-DD", "MM/DD/YYYY", "DD/MM/YYYY", "YYYYMMDD", "DD.MM.YYYY", "MM-DD-YYYY", "DD-MM-YYYY"}

// goLayout is a date format's Go layout (as the loader's date_format).
func goLayout(f string) string {
	return strings.NewReplacer("YYYY", "2006", "YY", "06", "MM", "01", "DD", "02").Replace(f)
}

type sniffReq struct {
	Path      string   `json:"path" path:"file"`
	Type      string   `json:"type"`      // "" guesses
	Delimiter string   `json:"delimiter"` // with type delimited; "" guesses
	SkipRows  *int     `json:"skip_rows"` // nil guesses
	Header    *bool    `json:"header"`    // nil guesses
	Breaks    []int    `json:"breaks"`    // fixed width: the 0-based characters where columns after the first start
	Names     []string `json:"names"`     // fixed width: the columns' names, in order ("" for Column n)
	Record    string   `json:"record"`    // the record the layout is for ("": in_force), for the suggestions
}

// sniffColumn is what a column of the sample holds.
type sniffColumn struct {
	Index   int      `json:"index"`            // 0-based
	Name    string   `json:"name"`             // its header, or Column n
	Start   int      `json:"start,omitempty"`  // fixed width: 1-based first character
	Length  int      `json:"length,omitempty"` // fixed width
	Samples []string `json:"samples"`          // up to 8 values
	Values  []string `json:"values"`           // distinct values (none when Many)
	// Counts are the rows holding each of Values (none when Many): the
	// asset wizard's "Floating loans · 6 in the file" (AM5a).
	Counts  map[string]int `json:"counts,omitempty"`
	Many    bool           `json:"many"`
	Number  bool           `json:"number"`  // every non-blank value is a number
	Integer bool           `json:"integer"` // ... a whole number
	Dates   []string       `json:"dates"`   // the date formats every non-blank value parses under
	Blank   float64        `json:"blank"`   // share of values blank
	Filled  int            `json:"filled"`  // values not blank
	Blanks  int            `json:"blanks"`  // values blank
	// Min and Max are the lowest and highest value of a number column.
	Min *float64 `json:"min,omitempty"`
	Max *float64 `json:"max,omitempty"`
}

type sniffResp struct {
	Path      string         `json:"path"`
	FileType  string         `json:"file_type"`
	Delimiter string         `json:"delimiter,omitempty"`
	SkipRows  int            `json:"skip_rows"`
	Header    bool           `json:"header"`
	Lines     []string       `json:"lines"` // the first lines as written (the skipped ones, the header, 20 more)
	Width     int            `json:"width"` // fixed width: the longest line
	Columns   []sniffColumn  `json:"columns"`
	Rows      [][]string     `json:"rows"` // the first 20 data rows, split
	Records   int            `json:"records"`
	Truncated bool           `json:"truncated"`
	Suggest   map[string]int `json:"suggest"` // catalog field → the column (index) whose header names it
	Guess     map[string]any `json:"guess"`   // what the sniff guessed, whatever the request set
	// Wide: an external cash flow sample whose header looks wide (a column
	// per date or period after the IDs), which the wizard refuses.
	Wide  bool   `json:"wide,omitempty"`
	Error string `json:"error,omitempty"`
}

// readSampleLines reads up to n lines of a file (without line ends).
func readSampleLines(files Files, path string, n int) ([]string, bool, error) {
	f, err := files.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 1<<20)
	var out []string
	for len(out) < n {
		s, err := br.ReadString('\n')
		if s != "" {
			out = append(out, strings.TrimRight(s, "\r\n"))
		}
		if err == io.EOF {
			return out, false, nil
		}
		if err != nil {
			return nil, false, err
		}
	}
	_, err = br.Peek(1)
	return out, err == nil, nil
}

// splitRow splits a delimited line as the reader does (quotes allowed).
func splitRow(line string, delim rune) []string {
	r := yamlx.NewCSVLineReader(line)
	r.Comma, r.FieldsPerRecord, r.LazyQuotes = delim, -1, true
	row, err := r.Read()
	if err != nil {
		return strings.Split(line, string(delim))
	}
	return row
}

// guessDelimiter is the delimiter that splits most lines into the same
// number of fields (2 or more), with that count; "" when none splits most.
func guessDelimiter(lines []string) (string, int) {
	best, bestCount, bestScore := "", 0, 0
	for _, d := range sniffDelimiters {
		counts := map[int]int{}
		for _, l := range lines {
			if strings.TrimSpace(l) != "" {
				counts[len(splitRow(l, []rune(d)[0]))]++
			}
		}
		mode, score := 0, 0
		for n, c := range counts {
			if n >= 2 && (c > score || c == score && n > mode) {
				mode, score = n, c
			}
		}
		if score > bestScore {
			best, bestCount, bestScore = d, mode, score
		}
	}
	nonblank := 0
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			nonblank++
		}
	}
	if bestScore*2 <= nonblank {
		return "", 0
	}
	return best, bestCount
}

func isNumber(s string) bool {
	_, err := yamlx.ParseFinite(strings.TrimSpace(s))
	return err == nil
}

// guessFixedSkip is the rows before the data of a fixed-width file: the
// leading lines much shorter than the usual line or with few digits (a
// title, a column ruler).
func guessFixedSkip(lines []string) int {
	share := func(l string) float64 {
		if len(l) == 0 {
			return 0
		}
		n := 0
		for _, c := range l {
			if c >= '0' && c <= '9' {
				n++
			}
		}
		return float64(n) / float64(utf8.RuneCountInString(l))
	}
	var shares []float64
	lengths := map[int]int{}
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			shares = append(shares, share(l))
			lengths[utf8.RuneCountInString(strings.TrimRight(l, " "))]++
		}
	}
	if len(shares) == 0 {
		return 0
	}
	sorted := slices.Clone(shares)
	sort.Float64s(sorted)
	median := sorted[len(sorted)/2]
	longest := 0
	for n := range lengths {
		longest = max(longest, n)
	}
	skip := 0
	for _, l := range lines {
		if len(l) > 0 && share(l) >= median/2 && utf8.RuneCountInString(strings.TrimRight(l, " ")) >= longest*3/4 {
			break
		}
		skip++
	}
	if skip >= len(lines) {
		return 0
	}
	return skip
}

// sniff reads a sample file and says how it is written: the request's
// settings where it gives them, guesses elsewhere.
func sniff(files Files, req sniffReq) *sniffResp {
	out := &sniffResp{Path: req.Path, Columns: []sniffColumn{}, Rows: [][]string{}, Lines: []string{}, Suggest: map[string]int{}, Guess: map[string]any{}}
	lines, _, err := readSampleLines(files, req.Path, sniffMaxLines)
	if err != nil {
		out.Error = uiErr(err)
		return out
	}
	csvLines := slices.Clone(lines)
	if len(csvLines) > 0 {
		csvLines[0] = yamlx.TrimBOM(csvLines[0])
	}
	delim, _ := guessDelimiter(csvLines)
	guessType := "fixed_width"
	if delim != "" {
		guessType = "delimited"
	}
	out.Guess["file_type"], out.Guess["delimiter"] = guessType, delim
	out.FileType = guessType
	if req.Type != "" {
		out.FileType = req.Type
	}
	if out.FileType == "delimited" {
		if req.Delimiter != "" {
			delim = req.Delimiter
		}
		if delim == "" {
			delim = ","
		}
		if strings.EqualFold(delim, "tab") {
			delim = "\t"
		}
		out.Delimiter = delim
	}
	d := ','
	if out.Delimiter != "" {
		d = []rune(out.Delimiter)[0]
	}
	// Rows to skip: before the first row with the usual field count.
	skip := 0
	if out.FileType == "delimited" {
		// The CSV reader never counts empty lines as records. A line with
		// spaces, however, still counts when skip_rows passes over it.
		lines = slices.DeleteFunc(csvLines, func(line string) bool { return line == "" })
		counts := map[int]int{}
		for _, l := range lines {
			counts[len(splitRow(l, d))]++
		}
		mode, best := 0, 0
		for n, c := range counts {
			if c > best || c == best && n > mode {
				mode, best = n, c
			}
		}
		for skip < len(lines) && len(splitRow(lines[skip], d)) != mode {
			skip++
		}
		if skip == len(lines) {
			skip = 0
		}
	} else {
		if len(lines) > 0 {
			lines[0] = yamlx.TrimBOM(lines[0])
		}
		skip = guessFixedSkip(lines)
	}
	out.Guess["skip_rows"] = skip
	if req.SkipRows != nil && *req.SkipRows >= 0 {
		skip = *req.SkipRows
	}
	out.SkipRows = skip
	// A header: the first kept row all text, and some column under it
	// numbers throughout.
	header := false
	if out.FileType == "delimited" && skip < len(lines) {
		first := splitRow(lines[skip], d)
		allText := true
		for _, c := range first {
			if strings.TrimSpace(c) == "" || isNumber(c) {
				allText = false
			}
		}
		if allText && skip+1 < len(lines) {
			for i := range first {
				numeric, any := true, false
				for _, l := range lines[skip+1:] {
					row := splitRow(l, d)
					if i < len(row) && strings.TrimSpace(row[i]) != "" {
						any = true
						numeric = numeric && isNumber(row[i])
					}
				}
				if numeric && any {
					header = true
					break
				}
			}
		}
	}
	out.Guess["header"] = header
	if out.FileType == "delimited" && req.Header != nil {
		header = *req.Header
	}
	out.Header = header && out.FileType == "delimited"
	for i, l := range lines {
		if i >= skip+21 {
			break
		}
		out.Lines = append(out.Lines, l)
		if out.FileType == "fixed_width" {
			out.Width = max(out.Width, utf8.RuneCountInString(l))
		} else {
			out.Width = max(out.Width, len(l))
		}
	}
	if out.FileType == "fixed_width" {
		for _, l := range lines[min(skip, len(lines)):] {
			out.Width = max(out.Width, utf8.RuneCountInString(l))
		}
	}
	// The columns.
	var names []string
	var cut func(line string) []string
	if out.FileType == "delimited" {
		cut = func(line string) []string { return splitRow(line, d) }
		if out.Header && skip < len(lines) {
			names = splitRow(lines[skip], d)
		}
	} else {
		breaks := slices.Clone(req.Breaks)
		sort.Ints(breaks)
		breaks = slices.Compact(breaks)
		starts := []int{0}
		for _, b := range breaks {
			if b > 0 && b < out.Width {
				starts = append(starts, b)
			}
		}
		if len(req.Breaks) == 0 {
			starts = nil // no columns until breaks are placed
		}
		var fixedLine layout.FixedWidthLine
		cut = func(line string) []string {
			fixedLine.Reset(line)
			row := make([]string, len(starts))
			for i, s := range starts {
				end := out.Width
				if i+1 < len(starts) {
					end = starts[i+1]
				}
				row[i] = fixedLine.Field(s, end-s)
			}
			return row
		}
		for i, s := range starts {
			end := out.Width
			if i+1 < len(starts) {
				end = starts[i+1]
			}
			name := ""
			if i < len(req.Names) {
				name = strings.TrimSpace(req.Names[i])
			}
			names = append(names, name)
			out.Columns = append(out.Columns, sniffColumn{Index: i, Start: s + 1, Length: end - s})
		}
	}
	if err := sniffColumns(files, req.Path, out, cut, names); err != nil {
		out.Error = uiErr(err)
	}
	wc := wizardCatalogOf(req.Record)
	if wc == nil {
		out.Error = fmt.Sprintf("no record %q", req.Record)
		return out
	}
	out.Suggest = suggestColumns(wc.cat, out.Columns)
	if wc.Asset {
		suggestLoosely(wc.cat, out.Columns, out.Suggest)
	}
	out.Wide = wc.Record == assets.RecordExternalCashflows && looksWide(out)
	return out
}

// sniffColumns reads the whole sample (up to summaryMaxRecords rows) for
// each column's samples, distinct values and kinds.
func sniffColumns(files Files, path string, out *sniffResp, cut func(string) []string, names []string) error {
	f, err := files.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 1<<20)
	yamlx.SkipBOM(br)
	type acc struct {
		distinct            map[string]int // value -> rows
		number, integer     bool
		dates               map[string]bool
		blank, filled, seen int
		lo, hi              float64
	}
	var accs []*acc
	grow := func(n int) {
		for len(accs) < n {
			ds := map[string]bool{}
			for _, df := range wizardDateFormats {
				ds[df] = true
			}
			accs = append(accs, &acc{distinct: map[string]int{}, number: true, integer: true, dates: ds})
		}
	}
	grow(len(out.Columns))
	grow(len(names))
	line := 0
	dataStart := out.SkipRows
	if out.Header {
		dataStart++
	}
	for {
		s, rerr := br.ReadString('\n')
		if s == "" && rerr != nil {
			break
		}
		s = strings.TrimRight(s, "\r\n")
		if s == "" && out.FileType == "delimited" {
			if rerr != nil {
				break
			}
			continue
		}
		line++
		if line <= dataStart || strings.TrimSpace(s) == "" && out.FileType == "fixed_width" {
			if rerr != nil {
				break
			}
			continue
		}
		row := cut(s)
		// Once skip_rows and the header have been consumed, the CSV
		// reader also passes over records made of a single blank field.
		if out.FileType == "delimited" && len(row) == 1 && strings.TrimSpace(row[0]) == "" {
			if rerr != nil {
				break
			}
			continue
		}
		if out.Records >= summaryMaxRecords {
			out.Truncated = true
			break
		}
		out.Records++
		if len(out.Rows) < 20 {
			out.Rows = append(out.Rows, row)
		}
		grow(len(row))
		for i, v := range row {
			a := accs[i]
			a.seen++
			v = strings.TrimSpace(v)
			if v == "" {
				a.blank++
				continue
			}
			a.filled++
			if len(a.distinct) <= summaryCap {
				a.distinct[v]++
			}
			if a.number && !isNumber(v) {
				a.number = false
			}
			if a.number {
				x, _ := yamlx.ParseFinite(v)
				if a.filled == 1 || x < a.lo {
					a.lo = x
				}
				if a.filled == 1 || x > a.hi {
					a.hi = x
				}
			}
			if a.integer {
				if _, err := strconv.Atoi(v); err != nil {
					a.integer = false
				}
			}
			for df, ok := range a.dates {
				if ok {
					if _, err := time.Parse(goLayout(df), v); err != nil {
						a.dates[df] = false
					}
				}
			}
		}
		if rerr != nil {
			break
		}
	}
	if out.FileType == "delimited" {
		out.Columns = make([]sniffColumn, len(accs))
		for i := range accs {
			out.Columns[i].Index = i
		}
	}
	for i := range out.Columns {
		c := &out.Columns[i]
		if i < len(names) && strings.TrimSpace(names[i]) != "" {
			c.Name = strings.TrimSpace(names[i])
		} else {
			c.Name = fmt.Sprintf("Column %d", i+1)
		}
		a := accs[i]
		c.Samples, c.Values, c.Dates = []string{}, []string{}, []string{}
		for _, r := range out.Rows {
			if i < len(r) && strings.TrimSpace(r[i]) != "" && len(c.Samples) < 8 {
				c.Samples = append(c.Samples, strings.TrimSpace(r[i]))
			}
		}
		if len(a.distinct) > summaryCap {
			c.Many = true
		} else {
			c.Counts = map[string]int{}
			for v, n := range a.distinct {
				c.Values = append(c.Values, v)
				c.Counts[v] = n
			}
			sortCodes(c.Values)
		}
		c.Filled = a.filled
		c.Number, c.Integer = a.filled > 0 && a.number, a.filled > 0 && a.integer
		c.Blanks = a.blank
		if c.Number {
			lo, hi := a.lo, a.hi
			c.Min, c.Max = &lo, &hi
		}
		if a.filled > 0 {
			for _, df := range wizardDateFormats {
				if a.dates[df] {
					c.Dates = append(c.Dates, df)
				}
			}
		}
		if a.seen > 0 {
			c.Blank = float64(a.blank) / float64(a.seen)
		}
	}
	return nil
}

// ---- suggestions -------------------------------------------------------------

var nonAlnum = regexp.MustCompile(`[^A-Z0-9]`)

// normHeader is a header as the suggestions compare it.
func normHeader(s string) string { return nonAlnum.ReplaceAllString(strings.ToUpper(s), "") }

// headerColumn is the column of cols, by position in cols, that suggests
// field c: the first not taken whose header is the field's name or one of
// its aliases, else the first not taken whose header is one of its
// fallbacks; -1 for none. Both the suggestions and the product page's
// attach (headerMatch) match by it.
func headerColumn(c layout.Field, cols []sniffColumn, taken map[int]bool) int {
	for _, want := range [][]string{append([]string{normHeader(c.Name)}, c.Aliases...), c.Fallbacks} {
		for i, col := range cols {
			if !taken[col.Index] && slices.Contains(want, normHeader(col.Name)) {
				return i
			}
		}
	}
	return -1
}

// suggestColumns names, for each catalog field, the column headerColumn
// finds for it.
func suggestColumns(cat *layout.Catalog, cols []sniffColumn) map[string]int {
	out := map[string]int{}
	for _, c := range cat.Fields {
		if i := headerColumn(c, cols, nil); i >= 0 {
			out[c.Name] = cols[i].Index
		}
	}
	return out
}

// ---- the preview --------------------------------------------------------------

// wizardField is a catalog field as the wizard shows it.
type wizardField struct {
	Name     string   `json:"name"`
	Label    string   `json:"label"`
	Help     string   `json:"help"`
	Required bool     `json:"required"`
	Kind     string   `json:"kind"`
	Choices  []string `json:"choices,omitempty"`
	Default  string   `json:"default"`  // what an optional field left out is, in words
	Products []string `json:"products"` // in-force fields: the product types the wizard offers it for (projection.OffersField)
	// Needed: in-force fields, the product types the wizard asks for it
	// (projection.NeedsField).
	Needed []string `json:"needed"`
	// Defaults: in-force fields, what the field left out is for a product
	// that declares its own default (projection.FieldDefault), in words.
	Defaults map[string]string `json:"defaults,omitempty"`
	// BlankBy: in-force fields, what a record leaving the field blank (or
	// a layout not mapping it) means for a product that runs at a blank
	// meaning (projection.NeedBlankWords), in words: the muted text of an
	// unmapped source field (UI02_2d).
	BlankBy map[string]string `json:"blank_by,omitempty"`
	// Hidden: in-force fields, the product types that read it from a file
	// but the wizard does not offer it for (pay_years on an FDA): shown
	// only when a layout maps it.
	Hidden []string `json:"hidden,omitempty"`
	// Reserved: an asset field that may be mapped, but whose values are row
	// errors until its feature is built (sinking funds, calls).
	Reserved bool `json:"reserved,omitempty"`
	// Features: in-force fields, the registry names of the features the
	// field is read under (feature.Fields); none for a field read whatever
	// the basis sets.
	Features []string `json:"features,omitempty"`
	// Other: in-force fields, a characteristic the assumptions may vary by
	// (assumptions.BuiltinRuleFields) that no product needs and every
	// product takes (uw_class, smoker, plan_code, cohort): step 3 lists it
	// under "Other fields" unless a line varies by it or a column was
	// suggested for it.
	Other bool `json:"other,omitempty"`
	// Asked: in-force fields marked Other, the product types that list it
	// in the main list all the same (underwrittenFields on a product
	// projection.Underwritten says is underwritten: smoker and class on a
	// life product), whether or not a line varies by it.
	Asked []string `json:"asked,omitempty"`
	// Section: in-force fields, the product page's section for it,
	// details or values (projection.FieldSection).
	Section string `json:"section,omitempty"`
	// Fixed: in-force fields, by product type, the assumption value that
	// fixes the field at the product's default (projection.FieldsFixedBy):
	// the product page does not ask for it then.
	Fixed map[string]fixedBy `json:"fixed,omitempty"`
	// Aliases: the headers, beyond its name, that suggest a column holds
	// it (normalized as normHeader writes them).
	Aliases []string `json:"aliases,omitempty"`
	// Fallbacks: headers, normalized as Aliases, that suggest it only when
	// no column is headed with its name or an alias (headerColumn).
	Fallbacks []string `json:"fallbacks,omitempty"`
	// ChoiceWords: a coded field's choices in plain words, by choice
	// (codedfields.go).
	ChoiceWords map[string]string `json:"choice_words,omitempty"`
	// Group: an asset holdings record's optional field, the mapping
	// page's group it is drawn in (assetFieldGroups, AM5a); When, what in
	// the file makes the group apply ("float": a floating row; "clo",
	// "abs", "cmbs": a row of that structure), "" for always.
	Group string `json:"group,omitempty"`
	When  string `json:"when,omitempty"`
	// Identity: in-force fields, the field's place among a record's
	// identity fields (projection.IdentityField), from 1; 0 for a field
	// mapped on the input page that reads it (UI01_6a).
	Identity int `json:"identity,omitempty"`
	// Entries: an in-force list field, what its entries are (listEntries).
	Entries string `json:"entries,omitempty"`
}

// listEntries is what each in-force list field's entries are, as the
// reader takes them: names, numbers, or numbers an entry of which may be
// blank (TestListEntriesMatchReader).
var listEntries = map[string]string{
	"strategies":                    "names",
	"riders":                        "names",
	"rider_amounts":                 "names", // an amount, or Y or N
	"sg_lost_guarantees":            "names",
	"sg_failed_last_test":           "names",
	"graded_pcts":                   "numbers",
	"strategy_values":               "numbers",
	"strategy_premium_allocation":   "numbers",
	"modal_premium_by_policy_year":  "numbers",
	"glwb_withdrawing_values":       "numbers",
	"strategy_current_rates":        "numbers_or_blank",
	"strategy_term_returns_to_date": "numbers_or_blank",
	"strategy_average_sum":          "numbers_or_blank",
	"strategy_average_months":       "numbers_or_blank",
	"strategy_average_start":        "numbers_or_blank",
	"shadow_account_value":          "numbers_or_blank",
	"sg_premiums_paid":              "numbers_or_blank",
	"sg_minimum_due":                "numbers_or_blank",
}

// fixedBy is projection.FixedBy for one field, as the page reads it.
type fixedBy struct {
	Key    string `json:"key"`
	Unless string `json:"unless"`
	Why    string `json:"why"`
}

// underwrittenFields are the in-force fields an underwritten product
// always lists (projection.Underwritten): its smoker status and class.
var underwrittenFields = []string{"smoker", "uw_class"}

// wizardFields is the catalog, with the products that take each
// in-force field.
func wizardFields(cat *layout.Catalog) []wizardField {
	var out []wizardField
	inforce := cat.RecordName() == layout.InForce
	for _, c := range cat.Fields {
		f := wizardField{Name: c.Name, Label: c.Label, Help: c.Help, Required: c.Required, Kind: c.Kind.String(), Choices: c.Choices, Default: missingDefault(c.Name, c.Default, c.Help), Products: []string{}, Needed: []string{}}
		if inforce {
			for _, p := range projection.ProductTypes {
				switch {
				case projection.OffersField(p, c.Name):
					f.Products = append(f.Products, p)
				case projection.TakesLayoutField(p, c.Name):
					f.Hidden = append(f.Hidden, p)
				}
				if projection.NeedsField(p, c.Name) && !projection.HasBlankMeaning(p, c.Name) { // a field with a blank meaning runs at it (UI02_2a)
					f.Needed = append(f.Needed, p)
				}
				if projection.HasBlankMeaning(p, c.Name) {
					if f.BlankBy == nil {
						f.BlankBy = map[string]string{}
					}
					f.BlankBy[p] = projection.NeedBlankWords(p, c.Name)
				}
				if v, ok := projection.FieldDefault(p, c.Name); ok {
					if f.Defaults == nil {
						f.Defaults = map[string]string{}
					}
					f.Defaults[p] = defaultWords(c.Name, v)
				}
			}
			for _, ft := range features {
				if slices.Contains(ft.Fields, c.Name) {
					f.Features = append(f.Features, ft.Name)
				}
			}
			// Not one every product needs (sex, issue age: asked, though a
			// blank runs at its blank meaning).
			f.Other = slices.Contains(assumptions.BuiltinRuleFields(), c.Name) && len(f.Needed) == 0 && len(f.Products) == len(projection.ProductTypes) &&
				!slices.ContainsFunc(projection.ProductTypes, func(p string) bool { return projection.NeedsField(p, c.Name) })
			if f.Other && slices.Contains(underwrittenFields, c.Name) {
				for _, p := range projection.ProductTypes {
					if projection.Underwritten(p) {
						f.Asked = append(f.Asked, p)
					}
				}
			}
			f.Section, f.Aliases, f.Fallbacks, f.ChoiceWords = projection.FieldSection(c.Name), c.Aliases, c.Fallbacks, choiceWords(c)
			f.Identity = projection.IdentityField(c.Name) + 1
			f.Entries = listEntries[c.Name]
			for _, p := range projection.ProductTypes {
				for _, fx := range projection.FieldsFixedBy(p) {
					if slices.Contains(fx.Fields, c.Name) {
						if f.Fixed == nil {
							f.Fixed = map[string]fixedBy{}
						}
						f.Fixed[p] = fixedBy{Key: fx.Key, Unless: fx.Unless, Why: fx.Why}
					}
				}
			}
		} else {
			f.Reserved = assets.IsReservedIn(cat.RecordName(), c.Name)
			if !c.Required {
				f.Group, f.When = assetFieldGroup(cat.RecordName(), c.Name)
			}
		}
		out = append(out, f)
	}
	return out
}

// neededErrors are the errors for the fields a product needs (in
// catalog order) that a layout does not map, placed at their fields with
// the text of the loader's required fields (neededMessage), and for each
// group of fields it needs one of (projection.NeededOneOf: term's cover
// end) that the layout maps none of, placed at the group's first.
func neededErrors(product string, maps func(field string) bool) []wizardError {
	var out []wizardError
	cat := projection.InforceCatalog()
	for _, n := range projection.NeededFields(product) {
		if !maps(n) {
			out = append(out, wizardError{Step: 3, Field: n, Message: neededMessage(cat, n)})
		}
	}
	for _, g := range projection.NeededOneOf(product) {
		if !slices.ContainsFunc(g, maps) {
			labels := make([]string, len(g))
			for i, n := range g {
				labels[i] = n
				if j := cat.Field(n); j >= 0 {
					labels[i] = cat.Fields[j].Label
				}
			}
			out = append(out, wizardError{Step: 3, Field: g[0], Message: strings.Join(labels, " or ") +
				": one is needed for this product (a record with neither would run as whole life): choose its column, or Same for every record"})
		}
	}
	return out
}

// neededMessage is the error for a needed field a layout does not map, by
// its label: an in-force field is needed for the product, an asset field
// for every row. The step's field row leaves it out ("is needed"): its
// — choose — already says so.
func neededMessage(cat *layout.Catalog, name string) string {
	label := name
	if i := cat.Field(name); i >= 0 {
		label = cat.Fields[i].Label
	}
	if cat.RecordName() == layout.InForce {
		return label + " is needed for this product: choose its column, or Same for every record"
	}
	return label + " is needed: choose its column, or Same for every record"
}

// defaultWords is a product's default for an in-force field (the engine's
// text, projection.FieldDefault), in plain words where the wizard has them.
func defaultWords(field, v string) string {
	switch {
	case field == "policy_count" && v == "1":
		return "1 policy per record"
	case field == "premium_mode" && v == "single":
		return "single premium"
	case field == "pay_years" && v == "1":
		return "paid in 1 year"
	case field == "sex" && v == "M":
		return "male"
	}
	return v
}

type previewReq struct {
	Path    string       `json:"path" path:"file"`
	Product string       `json:"product"`
	Layout  *layoutState `json:"layout"`
	// Holdings and HoldingsLayout name, for an external cash flow layout,
	// an external holdings file and the layout it is read through
	// (assets.BuiltinLegacyHoldings for the legacy holdings CSV): the
	// preview checks the two files against each other (crossCheck).
	Holdings       string `json:"holdings" path:"file"`
	HoldingsLayout string `json:"holdings_layout" path:"file"`
	// LayoutPath is the asset format being edited ("" for a new one): a
	// table its fields read is placed against it (previewAssetsAt).
	LayoutPath string `json:"layout_path" path:"file"`
}

// wizardError is a loader error, placed at the step and field it names.
type wizardError struct {
	Step    int    `json:"step"` // 1 file, 3 match, 4 how written, 5 attributes, 6 name
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

// rejection is a rejected row: the fields its reason names, each one's raw
// value in the row and where the layout reads it, in words (columnOf).
type rejection struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
	// Words is Reason in the pages' labels (uiText), as step 6 shows it.
	Words   string            `json:"words"`
	Fields  []string          `json:"fields,omitempty"`
	Values  map[string]string `json:"values,omitempty"`
	Columns map[string]string `json:"columns,omitempty"`
}

type previewResp struct {
	Errors    []wizardError       `json:"errors"`
	YAML      string              `json:"yaml"`
	Read      int                 `json:"read"`
	Accepted  int                 `json:"accepted"`
	Rejected  int                 `json:"rejected"`
	Rejects   []rejection         `json:"rejects"`  // the first 20
	ByField   map[string]int      `json:"by_field"` // rejections under each field they name ("" for those naming none)
	Rows      []map[string]string `json:"rows"`     // the first 20 records as read, by catalog field and attribute
	Totals    map[string]float64  `json:"totals"`
	IssueAge  *[2]int             `json:"issue_age,omitempty"`
	Truncated bool                `json:"truncated"`
	// ByValue counts rejections under each field they name and its raw
	// value (a code); Reasons and ValueReasons are the first reason of
	// each, without the record's id.
	ByValue      map[string]map[string]int    `json:"by_value"`
	Reasons      map[string]string            `json:"reasons"`
	ValueReasons map[string]map[string]string `json:"value_reasons"`
	Needs        []lineNeeds                  `json:"needs"` // always empty here: what lines' bases need is on In-force files (inforce.go)
	// Absent are the columns the format names that the sample lacks, and
	// what each input reads instead (wizardAbsent).
	Absent []wizardAbsent `json:"absent"`
	// Asset files: the load summary, the cash flows against their holdings
	// and the first asset's balances (layoutwizard_assets.go).
	Assets *assetPreview `json:"assets,omitempty"`
}

// wizardAbsent is a column the format names that the sample lacks, as the
// reader reads it (layout.Reader.Absent): the input (Attribute: an
// attribute's name; Entry: a list's entry), the heading as the format
// writes it, and what is read in its place: ReadFrom, the column headed
// with its own name; Blank, the format's value for a blank; neither,
// blank. Never an error: the run reads the format (the page's one quiet
// note names those reading blank).
type wizardAbsent struct {
	Name      string `json:"name"`
	Attribute bool   `json:"attribute,omitempty"`
	Entry     bool   `json:"entry,omitempty"`
	Heading   string `json:"heading"`
	ReadFrom  string `json:"read_from,omitempty"`
	Blank     string `json:"blank,omitempty"`
}

// wizardAbsentOf are the reader's absent columns as the wizard shows them;
// multi reports whether a field is a list read from several columns.
func wizardAbsentOf(absent []layout.AbsentColumn, multi func(string) bool) []wizardAbsent {
	out := []wizardAbsent{}
	for _, a := range absent {
		out = append(out, wizardAbsent{Name: a.Name, Attribute: a.Attribute, Entry: !a.Attribute && multi(a.Name), Heading: a.Heading, ReadFrom: a.ReadFrom, Blank: a.Blank})
	}
	return out
}

// multiIn reports, for a layout, whether a field is a list read from
// several columns.
func multiIn(l *layout.Layout) func(string) bool {
	return func(name string) bool {
		for _, m := range l.Mappings() {
			if m.Field == name {
				return len(m.Columns) > 0 || len(m.Positions) > 0
			}
		}
		return false
	}
}

// layoutErrors places the loader's errors on cat at the wizard's steps; a
// required field the layout does not map reads as neededMessage.
func layoutErrors(err error, source string, cat *layout.Catalog) []wizardError {
	var out []wizardError
	fieldRe := regexp.MustCompile(`^(fields|attributes)\.([A-Za-z0-9_]+): (.*)$`)
	reqRe := regexp.MustCompile(`required field "([a-z_]+)" is not mapped`)
	unkRe := regexp.MustCompile(`unknown field "([^"]+)"`)
	colRe := regexp.MustCompile(`"([^"]*)" \(for (attribute )?([A-Za-z0-9_]+)\)`)
	var msgs []string
	for _, msg := range splitErr(err) {
		// The loader's errors, joined: one per line (a YAML error's quoted
		// lines stay with it).
		for i, l := range strings.Split(strings.TrimPrefix(msg, source+": "), "\n") {
			if i > 0 && (l == "" || l[0] == ' ' || l[0] == '>' || l[0] == '\t' || l[0] >= '0' && l[0] <= '9') {
				msgs[len(msgs)-1] += "\n" + l
				continue
			}
			msgs = append(msgs, l)
		}
	}
	for _, msg := range msgs {
		if strings.Contains(msg, "header has no column") {
			for _, m := range colRe.FindAllStringSubmatch(msg, -1) {
				e := wizardError{Step: 3, Field: m[3], Message: fmt.Sprintf("the file has no column %q", m[1])}
				if m[2] != "" {
					e.Step = 5
				}
				out = append(out, e)
			}
			continue
		}
		e := wizardError{Step: 1, Message: msg}
		if m := fieldRe.FindStringSubmatch(msg); m != nil {
			e.Field, e.Message = m[2], m[3]
			if m[1] == "fields" && slices.Contains(holdingsRecords, cat.RecordName()) {
				e.Message = holdingsRuleWords(cat.RecordName(), m[3]) // the keys its rules read, by their labels
			}
			switch {
			case m[1] == "attributes":
				e.Step = 5
			case regexp.MustCompile(`scale|date_format|separator|values|blank`).MatchString(m[3]):
				e.Step = 4
			default:
				e.Step = 3
			}
		} else if m := reqRe.FindStringSubmatch(msg); m != nil {
			e.Step, e.Field, e.Message = 3, m[1], neededMessage(cat, m[1])
		} else if m := unkRe.FindStringSubmatch(msg); m != nil {
			e.Step, e.Field = 3, m[1]
		} else if strings.Contains(msg, `"name"`) {
			e.Step = 6
		}
		e.Message = uiText(e.Message).Text // the field it is at keeps its key (Field)
		out = append(out, e)
	}
	return out
}

// columnOf is where a spec reads, in words, for a rejection.
func columnOf(sp *specState) string {
	switch {
	case sp == nil:
		return ""
	case sp.Column != nil:
		return *sp.Column
	case sp.Position != nil:
		return fmt.Sprintf("column %d", *sp.Position)
	case sp.Start != nil && sp.Length != nil:
		return fmt.Sprintf("characters %d–%d", *sp.Start, *sp.Start+*sp.Length-1)
	}
	return ""
}

// previewLayout reads the sample through a layout's YAML on a catalog:
// the loader's errors, or what the reader makes of the file.
func previewLayout(files Files, cat *layout.Catalog, raw []byte, sample, product string, st *layoutState) *previewResp {
	return previewLayoutAt(files, cat, raw, sample, product, st, "")
}

// previewLayoutAt is previewLayout on a layout to be saved at path: a
// table a field reads (from_table, UI03) is found beside it ("": beside
// nothing, as a layout not yet named).
func previewLayoutAt(files Files, cat *layout.Catalog, raw []byte, sample, product string, st *layoutState, path string) *previewResp {
	out := &previewResp{Errors: []wizardError{}, YAML: string(raw), Rejects: []rejection{}, ByField: map[string]int{}, ByValue: map[string]map[string]int{},
		Reasons: map[string]string{}, ValueReasons: map[string]map[string]string{}, Rows: []map[string]string{}, Totals: map[string]float64{}}
	const source = "layout"
	parsed, err := layout.Parse(raw, source, cat)
	if err != nil {
		out.Errors = layoutErrors(err, source, cat)
		if product != "" && st != nil {
			// The loader already said so for a required field.
			for _, e := range neededErrors(product, func(n string) bool { return st.Fields[n] != nil }) {
				if !slices.Contains(out.Errors, e) {
					out.Errors = append(out.Errors, e)
				}
			}
		}
		return out
	}
	if path != "" {
		parsed.SourceFile = path
	}
	il := &projection.InforceLayout{Layout: parsed}
	var checkErr error
	if product != "" {
		// The fields the product needs that the layout does not map, each
		// at its field as the loader's required fields are; the rest of
		// the check (the fields it does not take) at the step.
		if checkErr = il.CheckProduct(product); checkErr != nil {
			for _, msg := range strings.Split(checkErr.Error(), "\n") {
				if !strings.Contains(msg, "(not mapped)") {
					out.Errors = append(out.Errors, wizardError{Step: 3, Message: uiText(msg).Text})
				}
			}
			out.Errors = append(out.Errors, neededErrors(product, il.Maps)...)
		}
	}
	if sample == "" {
		return out
	}
	f, err := files.Open(sample)
	if err != nil {
		out.Errors = append(out.Errors, wizardError{Step: 1, Message: uiErr(err)})
		return out
	}
	defer f.Close()
	rd, err := projection.NewInforceReader(bufio.NewReaderSize(f, 1<<20), il)
	if err != nil {
		out.Errors = append(out.Errors, layoutErrors(err, source, cat)...)
		return out
	}
	// A column the format names that the sample lacks: what each input
	// reads instead, never an error (the run reads the format).
	out.Absent = wizardAbsentOf(rd.Absent(), multiIn(il.Layout))
	if product != "" {
		if err := rd.SetProduct(product); err != nil {
			// A field the product needs is not mapped: CheckProduct said so
			// at step 3, and no row is read.
			if checkErr == nil {
				out.Errors = append(out.Errors, wizardError{Step: 2, Message: uiErr(err)})
			}
			return out
		}
	}
	// id is the id of the row being read, once converted (OnRecord): a
	// reason after conversion starts with it.
	var id string
	rd.Reject = func(rj projection.Rejection) {
		reason := rj.Reason
		if id != "" {
			reason = strings.TrimPrefix(reason, id+": ")
		}
		id = ""
		rejectInto(out, st, rj, reason)
	}
	names := il.FieldNames()
	var last map[string]string
	rd.OnRecord(func(get func(string) string) {
		id = get("id")
		if len(out.Rows) >= 20 {
			return
		}
		last = map[string]string{}
		for _, n := range names {
			last[n] = get(n)
		}
	})
	totals := newRecordTotals()
	for {
		if rd.Stats().Read >= summaryMaxRecords {
			out.Truncated = true
			break
		}
		last, id = nil, ""
		mp, err := rd.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			out.Errors = append(out.Errors, wizardError{Step: 1, Message: uiErr(err)})
			break
		}
		out.Accepted++
		totals.add(&mp)
		if last != nil {
			for k, v := range mp.Attrs {
				last[k] = v
			}
			out.Rows = append(out.Rows, last)
		}
	}
	st2 := rd.Stats()
	out.Read, out.Rejected = st2.Read, st2.Rejected
	out.Totals, out.IssueAge = totals.result(il), totals.issueAge
	return out
}

// ---- handlers -----------------------------------------------------------------

func (s *Server) layoutSniff(r *http.Request) (any, error) {
	req, err := decode[sniffReq](r)
	if err != nil {
		return nil, err
	}
	return sniff(s.files(), req), nil
}

// layoutOpen is an existing layout as the wizard's state, with its
// record's catalog; with no path, the catalog of the record asked for.
func (s *Server) layoutOpen(r *http.Request) (any, error) {
	path, record := r.URL.Query().Get("path"), r.URL.Query().Get("record")
	resp := map[string]any{"date_formats": wizardDateFormats}
	if path != "" {
		raw, err := s.files().Read(path)
		if err != nil {
			return nil, err
		}
		st, err := fromYAML(raw, path)
		if err != nil {
			return nil, err
		}
		resp["layout"], resp["path"], record = st, path, st.Record
	}
	wc := wizardCatalogOf(record)
	if wc == nil {
		return nil, fmt.Errorf("no record %q (records are %s)", record, strings.Join(recordNames(), ", "))
	}
	var mapped map[string]*specState
	if st, ok := resp["layout"].(*layoutState); ok && st != nil {
		mapped = st.Fields
	}
	resp["record"], resp["fields"] = wc.Record, s.reportingFields(wizardFields(wc.cat), mapped)
	return resp, nil
}

// reportingOnlyFields are the asset fields only a reporting basis reads
// (the SBA category): the File formats wizard offers them only when the
// model has reporting: on, like the other SBA controls, or when the format
// being edited already maps one.
var reportingOnlyFields = append([]string{"sba_category"}, vm20CreditFields...)

func (s *Server) reportingFields(fields []wizardField, mapped map[string]*specState) []wizardField {
	if s.reportingOn() {
		return fields
	}
	return slices.DeleteFunc(fields, func(f wizardField) bool {
		return slices.Contains(reportingOnlyFields, f.Name) && mapped[f.Name] == nil
	})
}

func (s *Server) layoutPreview(r *http.Request) (any, error) {
	req, err := decode[previewReq](r)
	if err != nil || req.Layout == nil {
		return nil, errors.Join(err, errors.New("no layout"))
	}
	// The name is asked for last: the preview reads the file without one.
	st := *req.Layout
	if strings.TrimSpace(st.Name) == "" {
		st.Name = "New file format"
	}
	raw := renderLayout(&st, req.Path, nil, time.Now())
	wc := wizardCatalogOf(st.Record)
	if wc == nil {
		return nil, fmt.Errorf("no record %q", st.Record)
	}
	if wc.Asset {
		out := s.previewAssetsAt(wc, raw, &req, &st, req.LayoutPath)
		out.Needs = []lineNeeds{}
		return out, nil
	}
	out := previewLayout(s.files(), projection.InforceCatalog(), raw, req.Path, req.Product, &st)
	out.Needs = []lineNeeds{}
	return out, nil
}

type saveLayoutReq struct {
	Path    string `json:"path" path:"file"`   // the layout file (absolute)
	Edit    bool   `json:"edit"`               // patch the existing file rather than write a new one
	Sample  string `json:"sample" path:"file"` // the sample file the preview read
	Product string `json:"product"`
	// Columns are the sample's columns as sniffed, for the closing "not
	// used" comment (worked out here, from the file written).
	Columns []layoutColumn `json:"columns"`
	Layout  *layoutState   `json:"layout"`
	// RestoreColumns: the save of an asset class page's source field. A
	// column mapping it moves off is kept in the format, under its new
	// entry, and put back when the field is mapped plainly to that column
	// again (columnmemory.go); Assets › File formats saves without it.
	RestoreColumns bool `json:"restore_columns,omitempty"`
	// marks are the kept column mappings the save writes (columnMarksOf).
	marks *columnMarks
}

// layoutColumn is a sniffed column of the sample: its name (its header, or
// Column n), and in a fixed-width file its characters.
type layoutColumn struct {
	Name   string `json:"name"`
	Start  int    `json:"start,omitempty"`
	Length int    `json:"length,omitempty"`
}

// layoutBytes is the file a save writes: a new layout rendered whole, or
// the existing one patched. Its "not used" comment names the sample's
// columns the written file does not read: a new layout ends with it, an
// edit rewrites (or drops) the one the file has.
func layoutBytes(files Files, req saveLayoutReq, today time.Time) ([]byte, error) {
	if !req.Edit {
		if files.Exists(req.Path) {
			return nil, fmt.Errorf("%s already exists: choose another file name", filepath.Base(req.Path))
		}
		raw := renderLayout(req.Layout, req.Sample, nil, today)
		unused, err := unusedIn(raw, req.Path, req.Columns)
		if err != nil || len(unused) == 0 {
			return raw, nil // a layout that does not parse is the save's error
		}
		return renderLayout(req.Layout, req.Sample, unused, today), nil
	}
	raw, err := files.Read(req.Path)
	if err != nil {
		return nil, err
	}
	out, err := patchLayout(raw, req.Path, req.Layout, req.marks)
	if err != nil || len(req.Columns) == 0 {
		return out, err
	}
	unused, err := unusedIn(out, req.Path, req.Columns)
	if err != nil {
		return out, nil
	}
	return setNotUsed(out, unused), nil
}

// unusedIn is unusedColumns on a layout file's text.
func unusedIn(raw []byte, source string, cols []layoutColumn) ([]string, error) {
	st, err := fromYAML(raw, source)
	if err != nil {
		return nil, err
	}
	return unusedColumns(st, cols), nil
}

// unusedColumns names, in the sample's order, the columns no field (with
// its code table, scale or format) or attribute reads: by header name
// (trimmed, any case, as the loader matches it), by position, or, fixed
// width, by any character of the column.
func unusedColumns(st *layoutState, cols []layoutColumn) []string {
	var reads func(sp *specState, i int, c layoutColumn) bool
	reads = func(sp *specState, i int, c layoutColumn) bool {
		switch {
		case sp.Columns != nil:
			// A list read from several columns: header names, or
			// {start, length} (fixed width).
			for _, col := range sp.Columns {
				one := &specState{}
				if m, ok := col.(map[string]any); ok {
					start, okS := layout.WholeNumber(m["start"])
					length, okL := layout.WholeNumber(m["length"])
					if okS && okL {
						one.Start, one.Length = &start, &length
					}
				} else {
					name := codeText(col)
					one.Column = &name
				}
				if reads(one, i, c) {
					return true
				}
			}
			return false
		case sp.Positions != nil:
			return slices.Contains(sp.Positions, i+1)
		case sp.Value != nil:
			return false
		case sp.Column != nil:
			return strings.EqualFold(strings.TrimSpace(*sp.Column), strings.TrimSpace(c.Name))
		case sp.Position != nil:
			return *sp.Position == i+1
		case sp.Start != nil && sp.Length != nil && c.Length > 0:
			return *sp.Start < c.Start+c.Length && c.Start < *sp.Start+*sp.Length
		}
		return false
	}
	var out []string
	for i, c := range cols {
		used := false
		for _, specs := range []map[string]*specState{st.Fields, st.Attributes} {
			for _, sp := range specs {
				used = used || (sp != nil && reads(sp, i, c))
			}
		}
		switch {
		case used:
		case c.Length > 0:
			l := fmt.Sprintf("characters %d-%d", c.Start, c.Start+c.Length-1)
			if !strings.HasPrefix(c.Name, "Column ") {
				l += " (" + c.Name + ")"
			}
			out = append(out, l)
		default:
			out = append(out, c.Name)
		}
	}
	return out
}

// notUsedLine is the closing comment's line, as renderLayout writes it.
var notUsedLine = regexp.MustCompile(`(?m)^[ \t]*# not used: .*\n?`)

// setNotUsed rewrites a layout's "not used" comment to name unused, or
// drops it when none is; a file without one is left as it is.
func setNotUsed(raw []byte, unused []string) []byte {
	loc := notUsedLine.FindIndex(raw)
	if loc == nil {
		return raw
	}
	repl := ""
	if len(unused) > 0 {
		line := string(raw[loc[0]:loc[1]])
		repl = "  # not used: " + strings.Join(unused, ", ") + line[len(strings.TrimRight(line, "\r\n")):]
	}
	return slices.Concat(raw[:loc[0]], []byte(repl), raw[loc[1]:])
}

// sameRead is "" when two previews read a file the same (the same records,
// the same rejections), else the difference in words.
func sameRead(a, b *previewResp) string {
	switch {
	case a.Read != b.Read || a.Accepted != b.Accepted || a.Rejected != b.Rejected:
		return fmt.Sprintf("the preview read %d records (%d rejected), the saved file %d (%d rejected)", a.Read, a.Rejected, b.Read, b.Rejected)
	case !reflect.DeepEqual(a.Rejects, b.Rejects):
		return "the saved file rejects other rows than the preview"
	case !reflect.DeepEqual(a.Rows, b.Rows) || !reflect.DeepEqual(a.Totals, b.Totals):
		return "the saved file reads the records differently from the preview"
	}
	return ""
}

func (s *Server) layoutSave(r *http.Request) (any, error) {
	req, err := decode[saveLayoutReq](r)
	if err != nil || req.Layout == nil {
		return nil, errors.Join(err, errors.New("no layout"))
	}
	if !filepath.IsAbs(req.Path) || filepath.Ext(req.Path) != ".yaml" {
		return nil, errors.New("the layout's file must be an absolute path ending .yaml")
	}
	wc := wizardCatalogOf(req.Layout.Record)
	if wc == nil {
		return nil, fmt.Errorf("no record %q", req.Layout.Record)
	}
	files := s.files()
	if req.Edit && slices.Contains(holdingsRecords, wc.Record) && req.RestoreColumns {
		// The column mappings kept in the format: one moved off is kept,
		// one put back is written as it was (columnmemory.go).
		if was, err := files.Read(req.Path); err == nil {
			if before, err := fromYAML(was, req.Path); err == nil {
				req.marks = columnMarksOf(before, was, req.Layout, req.Path)
			}
		}
	}
	raw, err := layoutBytes(files, req, time.Now())
	if err != nil {
		return nil, err
	}
	read := func(raw []byte) *previewResp {
		if wc.Asset {
			return s.previewAssetsAt(wc, raw, &previewReq{Path: req.Sample}, req.Layout, req.Path)
		}
		return previewLayoutAt(files, projection.InforceCatalog(), raw, req.Sample, req.Product, req.Layout, req.Path)
	}
	saved := read(raw)
	if len(saved.Errors) > 0 {
		msgs := make([]string, len(saved.Errors))
		for i, e := range saved.Errors {
			msgs[i] = e.Message
		}
		return nil, fmt.Errorf("the layout does not load: %s", strings.Join(msgs, "; "))
	}
	if req.Sample != "" {
		preview := read(renderLayout(req.Layout, req.Sample, nil, time.Now()))
		if d := sameRead(preview, saved); d != "" {
			return nil, conflict(fmt.Errorf("not saved: %s", d))
		}
	}
	if err := files.Write(req.Path, raw); err != nil {
		return nil, err
	}
	// The run reads the file from disk: check it loads there too.
	check := func() error { _, err := projection.ParseInforceLayout(raw, req.Path); return err }
	if wc.Asset {
		check = func() error { _, err := assets.ParseLayout(raw, req.Path); return err }
	}
	if err := check(); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "path": req.Path}, nil
}
