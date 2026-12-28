// Package layout reads record files through a layout: a YAML file saying
// whether the file is delimited or fixed width, which column holds which
// field, code tables, scaling, date formats, blank values, constants and
// declared attributes. The fields a layout can map are a Catalog's; each
// kind of record file (the in-force file's model points, projection) has
// its own. The package depends only on internal/yamlx, so that every
// package reading record files shares one reader.
package layout

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// builtinPrefix starts the reserved name of a built-in layout.
const builtinPrefix = "builtin:"

// Builtin reports whether ref, where a model names a layout, is a built-in
// layout's reserved name (builtin:...) and not a file: nothing opens,
// hashes or looks for one. It is the one test of the prefix
// (TestBuiltinLayoutTest, internal/archtest).
func Builtin(ref string) bool { return strings.HasPrefix(ref, builtinPrefix) }

// Kind is how the reader reads a field.
type Kind int

const (
	Text Kind = iota
	Integer
	Number
	Date
	Switch
	List
)

var kindNames = map[Kind]string{Text: "text", Integer: "integer", Number: "number", Date: "date", Switch: "switch", List: "list"}

// String is the kind's name: text, integer, number, date, switch (Y or N)
// or list.
func (k Kind) String() string { return kindNames[k] }

// Field is one field of a catalog. Its number is its position in the
// catalog's Fields.
type Field struct {
	Name     string
	Kind     Kind
	Required bool
	Default  string             // used when an optional field is not in the layout
	Blank    yamlx.BlankDefault // numeric input contract, including contextual defaults
	// Label is the field's name on the page: a noun, in sentence case.
	Label string
	Help  string
	// Choices are the values a text field with fixed choices reads, as the
	// engine writes them (a code table maps a file's codes to them); nil
	// for a free field.
	Choices []string
	// Aliases are the headers, beyond the field's own name, that suggest a
	// column holds the field (normalized: upper case, letters and digits).
	Aliases []string
	// Fallbacks are headers, normalized as Aliases, that suggest the field
	// only when no column is headed with its name or an alias.
	Fallbacks []string
}

// InForce is the record of the in-force file's layouts, and of a layout
// file with no record: key.
const InForce = "in_force"

// Catalog is the fields a kind of record file can map, in order.
type Catalog struct {
	// Record is the record a layout file names (its record: key) to be read
	// against this catalog: bond_holdings, external_cashflows ... ("" is
	// InForce).
	Record string
	// Name is what a field is called in messages ("in-force field").
	Name string
	// Records names the file in its row messages ("in-force" for "in-force
	// line 3", "bad in-force rows").
	Records string
	Fields  []Field
	// CheckAttribute checks a declared attribute's name; nil checks only the
	// layout's own rules (not a field's name).
	CheckAttribute func(name string) error
	// KindExamples names, for a kind, the fields a message that a setting
	// applies only to that kind gives as examples ("issue_date,
	// first_payment_date" for dates); none gives none.
	KindExamples map[Kind]string
	// Retired are fields no longer read, each with the message a layout
	// that maps one gets in place of "unknown field".
	Retired map[string]string
	// Aligned are groups of list fields whose entries line up by position
	// (an FIA's strategies and their values): a layout reading two of a
	// group from several columns, or as constant lists, gives each the
	// same number of entries.
	Aligned [][]string
}

// RecordName is the catalog's record: Record, or InForce when blank.
func (c *Catalog) RecordName() string {
	if c.Record == "" {
		return InForce
	}
	return c.Record
}

// FieldNames returns the names a layout can map, in order.
func (c *Catalog) FieldNames() []string {
	out := make([]string, len(c.Fields))
	for i, f := range c.Fields {
		out[i] = f.Name
	}
	return out
}

// Field returns the number of the named field, or -1.
func (c *Catalog) Field(name string) int {
	for i, f := range c.Fields {
		if f.Name == name {
			return i
		}
	}
	return -1
}

// examples is " (fields)" for the kind's examples, or "".
func (c *Catalog) examples(k Kind) string {
	if e := c.KindExamples[k]; e != "" {
		return " (" + e + ")"
	}
	return ""
}

// FieldSpec is the YAML for one field.
type FieldSpec struct {
	Column     *string            `yaml:"column"`                                  // header name (delimited files with a header)
	Position   *int               `yaml:"position" blank:"0" blankclass:"feature"` // 1-based column number (delimited files)
	Start      *int               `yaml:"start" blank:"0" blankclass:"feature"`    // 1-based first character (fixed width)
	Length     *int               `yaml:"length" blank:"0" blankclass:"feature"`   // number of characters (fixed width)
	Value      any                `yaml:"value"`                                   // constant for every record
	Values     map[yamlx.Code]any `yaml:"values"`                                  // code table: file value -> engine value
	Scale      *float64           `yaml:"scale" blank:"0" blankclass:"feature"`    // multiply numbers (e.g. 1000 for face in thousands)
	Blank      any                `yaml:"blank"`                                   // engine value to use when the file is blank (not looked up in values)
	DateFormat *string            `yaml:"date_format"`
	Separator  *string            `yaml:"separator"` // list separator (graded_pcts)
	// Columns are a list field's columns, one entry each, in order: header
	// names, or {start, length} in a fixed width file. Positions are the
	// same by 1-based column number. Value may also be a list: a constant
	// list. The code table, scale and blank of such a field apply to each
	// entry.
	//
	// With from_table, columns is instead the table's headers mapped to
	// the in-force fields or attributes they name ({SEG: issue_state}).
	Columns   any   `yaml:"columns"`
	Positions []int `yaml:"positions" blank:"0" blankclass:"feature"`
	// LeaveOut are a list field's file values (before the code table) that
	// reject the row: the policies holding them are left out.
	LeaveOut []any `yaml:"leave_out"`
	// Ignore are a list field's file values (before the code table) whose
	// entries are dropped from the list, the row kept: the entry, and the
	// entry at its position in each field aligned with it
	// (Catalog.Aligned: its amount), are not read. A value is in at most
	// one of values, leave_out and ignore.
	Ignore []any `yaml:"ignore"`
	// FromTable is a table (CSV) keyed by other in-force fields giving
	// the field's value per record (UI03), read by the package reading the
	// records (Derived): {from_table: faces.csv, columns: {...}}.
	FromTable *string `yaml:"from_table"`
	// Rules are the field's value per record by rules on other in-force
	// fields, the rule list an assumption that varies by policy takes,
	// given as the field's whole spec (UI03):
	//
	//	face: [{plan: A, value: 1000}, {value: 500}]
	Rules []any `yaml:"-"`
}

// UnmarshalYAML reads a field's spec: a mapping, or (Rules) a rule list.
func (s *FieldSpec) UnmarshalYAML(unmarshal func(any) error) error {
	var raw any
	if err := unmarshal(&raw); err != nil {
		return err
	}
	if list, ok := raw.([]any); ok {
		if len(list) == 0 {
			return errors.New("a rule list must not be empty")
		}
		*s = FieldSpec{Rules: list}
		return nil
	}
	type plain FieldSpec
	var p plain
	if err := unmarshal(&p); err != nil {
		return err
	}
	*s = FieldSpec(p)
	return nil
}

// File is a layout file's YAML.
type File struct {
	Name *string `yaml:"name"`
	// Record is the kind of record file the layout reads, which says the
	// catalog its fields are checked against (absent: in_force).
	Record *string `yaml:"record"`
	File   *struct {
		Type      *string `yaml:"type"`                                     // delimited | fixed_width
		Delimiter *string `yaml:"delimiter"`                                // delimited: "," "|" "tab" ...
		Header    *bool   `yaml:"header"`                                   // delimited: first row names the columns
		SkipRows  *int    `yaml:"skip_rows" blank:"0" blankclass:"feature"` // rows to skip before the header or data
	} `yaml:"file"`
	Fields map[string]FieldSpec `yaml:"fields"`
	// Attributes are named columns that assumptions can vary by or read
	// values from (assumptions.Varying), carried as text; a number
	// attribute's cells are checked to be numbers, and rules can match it
	// on ranges.
	Attributes map[string]AttributeSpec `yaml:"attributes"`
	// DefaultsConfirmed are the catalog fields the user saw taken as
	// their defaults and accepted: a record of that, which the projection
	// does not read.
	DefaultsConfirmed []string `yaml:"defaults_confirmed"`
}

// AttributeSpec is the YAML for one attribute: where it is, as for a field,
// and the value of a blank cell.
type AttributeSpec struct {
	Column   *string `yaml:"column"`
	Position *int    `yaml:"position" blank:"0" blankclass:"feature"`
	Start    *int    `yaml:"start" blank:"0" blankclass:"feature"`
	Length   *int    `yaml:"length" blank:"0" blankclass:"feature"`
	Value    any     `yaml:"value"`
	Default  any     `yaml:"default"` // the value of a blank cell (none: blank, which matches only rules that do not name the attribute)
	Kind     *string `yaml:"kind"`    // text (absent) or number
	// Values are the attribute's allowed values (text attributes, not with
	// value:). A record whose cell, trimmed, is not one of them is rejected;
	// a blank cell is not checked. None: any cell is read.
	Values []string `yaml:"values"`
}

// Attribute kinds (AttributeSpec.Kind).
const (
	AttributeText   = "text"
	AttributeNumber = "number"
)

// field is a resolved field mapping.
type field struct {
	name     string
	kind     Kind
	num      int    // field number; -1 for an attribute
	column   string // header name, if mapped by name (lower case)
	heading  string // the header name as the layout gives it
	index    int    // 0-based column (delimited), -1 if constant
	start    int    // 0-based (fixed width)
	length   int
	constant *string
	values   map[string]string
	scale    float64
	blank    *string
	allowed  []string // an attribute's allowed values (none: any)
	layout   string   // Go time layout for dates
	// anyDate: no date_format given, so the date reads by the engine's rule
	// (yamlx.ParseDate: YYYY-MM-DD or YYYY/MM/DD)
	anyDate   bool
	separator string
	// entries, for a list field read from several columns (columns:,
	// positions:), are its columns in entry order; consts, for one given a
	// list as its value, its entries. Either makes the field multi: its
	// code table, scale and blank apply to each entry.
	entries  []entry
	consts   []string
	leaveOut []string // file values that reject the row (list fields)
	// ignore are file values whose entries are dropped (list fields), and
	// dropWith the numbers of the fields whose entries are dropped with
	// them: the field's own and its aligned group's that the layout maps.
	ignore   []string
	dropWith []int
	// derived is a field given by rules or a table in place of a column
	// (FieldSpec.Rules, FromTable), as the layout gives it: the rule list,
	// or {from_table, columns}. The reader reads it as blank (a constant
	// ""); the package reading the records fills it in (Derived).
	derived any
}

// entry is one column of a list field read from several: by header name
// (column, heading), 0-based index, or characters (start, length).
type entry struct {
	column, heading string
	index           int
	start, length   int
}

// multi reports whether the field is a list read from several columns or
// given as a constant list.
func (f *field) multi() bool { return len(f.entries) > 0 || f.consts != nil }

// Layout describes a record file.
type Layout struct {
	Name         string
	FixedWidth   bool
	Delimiter    rune
	Header       bool
	SkipRows     int
	cat          *Catalog
	fields       []*field
	attrs        []*field // the declared attributes, by name
	numberAttrs  []string // the number attributes, by name
	hasAllowed   bool     // some attribute lists its allowed values
	confirmed    []string // defaults_confirmed, in the file's order
	SourceFile   string
	SourceSHA256 string
	// whole is the layout as parsed, for one restricted from it (Copy,
	// Only, Without): the columns its fields own (Reader's ownName).
	whole *Layout
}

// complete is the layout as parsed that l is restricted from, or l.
func (l *Layout) complete() *Layout {
	if l.whole != nil {
		return l.whole
	}
	return l
}

// Catalog is the catalog the layout was read against.
func (l *Layout) Catalog() *Catalog { return l.cat }

// FieldNames lists the catalog fields the layout maps, in catalog order.
func (l *Layout) FieldNames() []string {
	out := make([]string, 0, len(l.fields))
	for _, f := range l.fields {
		out = append(out, f.name)
	}
	return out
}

// Attributes lists the attributes the layout declares, sorted by name.
func (l *Layout) Attributes() []string {
	out := make([]string, len(l.attrs))
	for i, a := range l.attrs {
		out[i] = a.name
	}
	return out
}

// NumberAttributes lists the attributes the layout declares kind: number,
// sorted by name; nil when there are none. The slice is the layout's: do
// not change it.
func (l *Layout) NumberAttributes() []string { return l.numberAttrs }

// DefaultsConfirmed lists the fields the layout's defaults_confirmed names,
// in the file's order (a copy).
func (l *Layout) DefaultsConfirmed() []string { return slices.Clone(l.confirmed) }

// AttributeSource describes where the layout reads an attribute: its
// column (name or position), its characters, or its constant value.
func (l *Layout) AttributeSource(name string) string {
	for _, a := range l.attrs {
		if a.name != name {
			continue
		}
		switch {
		case a.constant != nil:
			return fmt.Sprintf("constant %q", *a.constant)
		case a.column != "":
			return "column " + a.heading
		case l.FixedWidth:
			return fmt.Sprintf("characters %d-%d", a.start+1, a.start+a.length)
		default:
			return fmt.Sprintf("column %d", a.index+1)
		}
	}
	return ""
}

// Maps reports whether the layout maps a catalog field, from the file or
// as a constant.
func (l *Layout) Maps(field string) bool {
	for _, f := range l.fields {
		if f.name == field {
			return true
		}
	}
	return false
}

// FieldMapping is where and how a layout reads one field, as the layout
// gives it.
type FieldMapping struct {
	Field      string
	Column     string            // header name ("" when not read by name)
	Position   int               // 1-based column (delimited, by position), else 0
	Start      int               // 1-based first character (fixed width), else 0
	Length     int               // characters (fixed width)
	Constant   *string           // the value of every record
	Values     map[string]string // code table: file value -> engine value
	Scale      float64           // 1 = none
	Blank      *string           // engine value of a blank cell
	DateFormat string            // YYYY, YY, MM and DD tokens (dates only)
	Separator  string            // list separator (list fields only)
	// Columns, Positions and Spans are a list field's columns in entry
	// order, as the layout gives them: header names, 1-based column
	// numbers, or 1-based first characters and lengths (fixed width). List
	// is a constant list's entries.
	Columns   []string
	Positions []int
	Spans     [][2]int
	List      []string
	LeaveOut  []string // file values that reject the row (list fields only)
	Ignore    []string // file values whose entries are dropped (list fields only)
	// Rules, or FromTable and TableColumns, give a field derived from
	// other in-force fields (Derived); Constant is then nil.
	Rules        []any
	FromTable    string
	TableColumns map[string]string
}

// Derived is a field the layout gives by rules or a table in place of a
// column (UI03): its name and its spec, the rule list or
// {from_table, columns} as YAML decoded it. The reader reads it as blank.
type Derived struct {
	Field string
	Spec  any
}

// Derived lists the fields the layout gives by rules or a table, in
// catalog order; nil for none.
func (l *Layout) Derived() []Derived {
	var out []Derived
	for _, f := range l.fields {
		if f.derived != nil {
			out = append(out, Derived{Field: f.name, Spec: f.derived})
		}
	}
	return out
}

// Multi reports whether the mapping is a list read from several columns or
// given as a constant list.
func (m FieldMapping) Multi() bool {
	return len(m.Columns) > 0 || len(m.Positions) > 0 || len(m.Spans) > 0 || m.List != nil
}

// Mappings lists the catalog fields the layout maps, in catalog order.
func (l *Layout) Mappings() []FieldMapping {
	out := make([]FieldMapping, 0, len(l.fields))
	for _, f := range l.fields {
		out = append(out, l.mapping(f))
	}
	return out
}

// AttributeMappings lists the attributes the layout declares, sorted by
// name; an attribute's Blank is its default.
func (l *Layout) AttributeMappings() []FieldMapping {
	out := make([]FieldMapping, 0, len(l.attrs))
	for _, a := range l.attrs {
		out = append(out, l.mapping(a))
	}
	return out
}

func (l *Layout) mapping(f *field) FieldMapping {
	m := FieldMapping{Field: f.name, Column: f.heading, Constant: f.constant, Values: f.values, Scale: f.scale, Blank: f.blank}
	switch {
	case f.constant != nil, f.column != "", f.multi():
	case l.FixedWidth:
		m.Start, m.Length = f.start+1, f.length
	default:
		m.Position = f.index + 1
	}
	if f.kind == Date {
		m.DateFormat = strings.NewReplacer("2006", "YYYY", "06", "YY", "01", "MM", "02", "DD").Replace(f.layout)
	}
	if f.kind == List {
		m.Separator = f.separator
	}
	for _, e := range f.entries {
		switch {
		case e.heading != "":
			m.Columns = append(m.Columns, e.heading)
		case l.FixedWidth:
			m.Spans = append(m.Spans, [2]int{e.start + 1, e.length})
		default:
			m.Positions = append(m.Positions, e.index+1)
		}
	}
	if f.multi() {
		m.Separator = ""
	}
	m.List, m.LeaveOut, m.Ignore = f.consts, f.leaveOut, f.ignore
	switch d := f.derived.(type) {
	case []any:
		m.Constant, m.Rules = nil, d
	case map[string]any:
		m.Constant = nil
		m.FromTable, _ = d["from_table"].(string)
		if cs, ok := d["columns"].(map[string]string); ok {
			m.TableColumns = cs
		}
	}
	return m
}

// GoDateLayout is the Go time layout a date field is read with ("" for a
// field the layout does not map, or one not a date).
func (l *Layout) GoDateLayout(name string) string {
	for _, f := range l.fields {
		if f.name == name {
			return f.layout
		}
	}
	return ""
}

// UsesDefaultDateFormat reports whether a mapped date accepts the engine's
// default date spellings (YYYY-MM-DD and YYYY/MM/DD). An explicit date_format
// may have the same GoDateLayout but accepts only that one spelling.
func (l *Layout) UsesDefaultDateFormat(name string) bool {
	f := l.mapped(name)
	return f != nil && f.kind == Date && f.anyDate
}

// Copy is a copy of the layout whose mappings can be changed (SetConstant,
// SetBlank) without changing l.
func (l *Layout) Copy() *Layout {
	c := *l
	c.whole = l.complete()
	c.fields = make([]*field, len(l.fields))
	for k, f := range l.fields {
		nf := *f
		c.fields[k] = &nf
	}
	c.attrs = make([]*field, len(l.attrs))
	for k, a := range l.attrs {
		na := *a
		c.attrs[k] = &na
	}
	return &c
}

// ReadingFrom is a copy of the layout whose named fields and attributes
// each read the column given (by heading) in place of the one the layout
// names: a page
// scanning a file's columns by heading reads, for a field whose column
// the file lacks, the column its reader takes in its place (Reader.Absent,
// ReadFrom), so every pass over the file reads what the projection reads.
func (l *Layout) ReadingFrom(columns map[string]string) *Layout {
	c := l.Copy()
	for _, f := range slices.Concat(c.fields, c.attrs) { // an attribute is never named as a field
		if h, ok := columns[f.name]; ok && f.column != "" {
			f.heading, f.column = h, HeaderKey(h)
		}
	}
	return c
}

// Without is a copy of the layout that does not map the named fields,
// as if the layout left them out (each then reads its default): a reader
// that adapts a built-in layout to the columns a file has.
func (l *Layout) Without(names ...string) *Layout {
	c := l.Copy()
	c.fields = slices.DeleteFunc(c.fields, func(f *field) bool { return slices.Contains(names, f.name) })
	return c
}

// Only is a copy of the layout that reads only the named fields and
// attributes, as if it left the others out: a pass that needs a few of a
// file's columns (the class check's, EM_2b) converts no more.
func (l *Layout) Only(names ...string) *Layout {
	c := l.Copy()
	c.fields = slices.DeleteFunc(c.fields, func(f *field) bool { return !slices.Contains(names, f.name) })
	c.attrs = slices.DeleteFunc(c.attrs, func(f *field) bool { return !slices.Contains(names, f.name) })
	return c
}

func (l *Layout) mapped(name string) *field {
	for _, f := range l.fields {
		if f.name == name {
			return f
		}
	}
	return nil
}

// SetConstant reads a mapped field as v in every record: no column, code
// table, blank or scale.
func (l *Layout) SetConstant(name, v string) {
	if f := l.mapped(name); f != nil {
		f.column, f.index, f.values, f.blank, f.scale = "", -1, nil, nil, 1
		f.entries, f.consts, f.leaveOut, f.ignore = nil, nil, nil, nil
		f.constant = &v
	}
}

// AddLeaveOut adds file values to a mapped list field's leave_out, in
// memory: the rows holding one are rejected, as the file's own leave_out
// rejects them.
func (l *Layout) AddLeaveOut(name string, values ...string) {
	if f := l.mapped(name); f != nil && f.kind == List {
		f.leaveOut = append(f.leaveOut, values...)
	}
}

// SetBlank sets a mapped field's value for a blank cell.
func (l *Layout) SetBlank(name, v string) {
	if f := l.mapped(name); f != nil {
		f.blank = &v
	}
}

// Load reads and checks a layout YAML against a catalog. Unknown keys,
// unknown fields, missing required fields and inconsistent settings are
// errors.
func Load(path string, cat *Catalog) (*Layout, error) {
	raw, err := yamlx.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(raw, path, cat)
}

// Parse is Load on a layout's bytes: source names the layout in errors and
// is its SourceFile.
func Parse(raw []byte, source string, cat *Catalog) (*Layout, error) {
	var f File
	yf, err := yamlx.Parse(raw, source, &f)
	if err != nil {
		return nil, err
	}
	l, err := build(&f, cat)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	l.SourceFile, l.SourceSHA256 = source, yf.SHA256
	return l, nil
}

// ParseFor is Parse against the catalog, among cats, whose record the
// layout file names (its record: key; absent is in_force). A record no
// catalog reads is an error naming the ones that are.
func ParseFor(raw []byte, source string, cats ...*Catalog) (*Layout, error) {
	var f File
	if _, err := yamlx.Parse(raw, source, &f); err != nil {
		return nil, err
	}
	rec := InForce
	if f.Record != nil {
		rec = strings.TrimSpace(*f.Record)
	}
	names := make([]string, len(cats))
	for i, c := range cats {
		if c.RecordName() == rec {
			return Parse(raw, source, c)
		}
		names[i] = c.RecordName()
	}
	return nil, fmt.Errorf("%s: %w", source, yamlx.ChoiceError("record", rec, names...))
}

// LoadFor is ParseFor on a layout file.
func LoadFor(path string, cats ...*Catalog) (*Layout, error) {
	raw, err := yamlx.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseFor(raw, path, cats...)
}

// FileShape is a layout file's YAML shape, as the other loaders' FileShape.
func FileShape() any { return File{} }

func build(f *File, cat *Catalog) (*Layout, error) {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	l := &Layout{Delimiter: ',', cat: cat}
	if f.Name == nil || *f.Name == "" {
		errs = append(errs, yamlx.Missing("name"))
	} else {
		l.Name = *f.Name
	}
	rec := InForce
	if f.Record != nil {
		rec = strings.TrimSpace(*f.Record)
	}
	if rec != cat.RecordName() {
		// The fields would be checked against another record's catalog.
		add("record is %s, but the layout is read here for %s records", rec, cat.RecordName())
	}
	if f.File == nil || f.File.Type == nil {
		errs = append(errs, yamlx.Missing("file.type", "delimited or fixed_width"))
	} else {
		fileType, err := yamlx.Choice("file.type", *f.File.Type, "delimited", "fixed_width")
		if err != nil {
			errs = append(errs, err)
		}
		switch fileType {
		case "delimited":
			if f.File.Header == nil {
				add(`delimited files need "file.header" (true or false)`)
			} else {
				l.Header = *f.File.Header
			}
			if f.File.Delimiter != nil {
				if d, err := Delimiter(*f.File.Delimiter); err != nil {
					errs = append(errs, err)
				} else {
					l.Delimiter = d
				}
			}
		case "fixed_width":
			l.FixedWidth = true
			if f.File.Header != nil || f.File.Delimiter != nil {
				add("fixed_width files do not use file.header or file.delimiter")
			}
		}
		if f.File.SkipRows != nil {
			l.SkipRows = *f.File.SkipRows
			if err := SkipRows(l.SkipRows); err != nil {
				errs = append(errs, err)
			}
		}
	}
	known := map[string]bool{}
	for _, d := range cat.Fields {
		known[d.Name] = true
	}
	var unknown []string
	for name := range f.Fields {
		if !known[name] {
			unknown = append(unknown, name)
		}
	}
	sort.Strings(unknown)
	for _, u := range unknown {
		if msg, ok := cat.Retired[u]; ok {
			add("%s", msg)
			continue
		}
		add("unknown field %q (fields are %s)", u, strings.Join(cat.FieldNames(), ", "))
	}

	for i, d := range cat.Fields {
		spec, ok := f.Fields[d.Name]
		if !ok {
			if d.Required {
				add("required field %q is not mapped", d.Name)
			}
			continue
		}
		fd, err := buildField(&field{name: d.Name, kind: d.Kind, num: i}, spec, l)
		if err != nil {
			add("fields.%s: %v", d.Name, err)
			continue
		}
		l.fields = append(l.fields, fd)
	}
	names := make([]string, 0, len(f.Attributes))
	for name := range f.Attributes {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if cat.CheckAttribute != nil {
			if err := cat.CheckAttribute(name); err != nil {
				add("attributes.%s: %v", name, err)
				continue
			}
		}
		if known[name] {
			add("attributes.%s: %q is %s's name; give the attribute another name", name, name, article(cat.Name))
			continue
		}
		a := f.Attributes[name]
		kind := Text
		if a.Kind != nil {
			k, err := yamlx.Choice("kind", *a.Kind, AttributeText, AttributeNumber)
			if err != nil {
				add("attributes.%s: %v", name, err)
				continue
			}
			if k == AttributeNumber {
				kind = Number
			}
		}
		fd, err := buildField(&field{name: name, kind: kind, num: -1}, FieldSpec{Column: a.Column, Position: a.Position, Start: a.Start, Length: a.Length, Value: a.Value, Blank: a.Default}, l)
		if err != nil {
			add("attributes.%s: %v", name, err)
			continue
		}
		if a.Values != nil {
			switch {
			case kind == Number:
				add("attributes.%s: values lists a text attribute's allowed values; the attribute is kind: number", name)
			case a.Value != nil:
				add("attributes.%s: values has no use with value: (the attribute is the same for every record)", name)
			case len(a.Values) == 0:
				add("attributes.%s: values is empty; list the allowed values or leave it out", name)
			default:
				for _, v := range a.Values {
					v = strings.TrimSpace(v)
					switch {
					case v == "":
						add("attributes.%s: values has a blank entry", name)
					case slices.Contains(fd.allowed, v):
						add("attributes.%s: values lists %q twice", name, v)
					default:
						fd.allowed = append(fd.allowed, v)
					}
				}
				l.hasAllowed = true
			}
		}
		if kind == Number {
			for _, v := range []*string{fd.constant, fd.blank} {
				if v == nil || strings.TrimSpace(*v) == "" {
					continue
				}
				if _, err := yamlx.ParseFinite(strings.TrimSpace(*v)); err != nil {
					what := "value"
					if v == fd.blank {
						what = "default"
					}
					add("attributes.%s: %s %q is not a %s (the attribute is kind: number)", name, what, *v, yamlx.Number(err))
				}
			}
			l.numberAttrs = append(l.numberAttrs, name)
		}
		l.attrs = append(l.attrs, fd)
	}
	for _, name := range f.DefaultsConfirmed {
		name = strings.TrimSpace(name)
		switch {
		case !known[name]:
			add("defaults_confirmed: %q is not %s (fields are %s)", name, article(cat.Name), strings.Join(cat.FieldNames(), ", "))
		case slices.Contains(l.confirmed, name):
			add("defaults_confirmed: %q is listed twice", name)
		default:
			l.confirmed = append(l.confirmed, name)
		}
	}
	errs = append(errs, l.checkAligned()...)
	l.alignIgnores()
	return l, errors.Join(errs...)
}

// alignIgnores sets each ignoring field's dropWith: its own number, and
// those of the fields of its aligned group the layout maps.
func (l *Layout) alignIgnores() {
	for _, f := range l.fields {
		if len(f.ignore) == 0 {
			continue
		}
		f.dropWith = []int{f.num}
		for _, group := range l.cat.Aligned {
			if !slices.Contains(group, f.name) {
				continue
			}
			for _, name := range group {
				if g := l.mapped(name); g != nil && g != f && !slices.Contains(f.dropWith, g.num) {
					f.dropWith = append(f.dropWith, g.num)
				}
			}
		}
	}
}

// ignores reports whether a field of the layout has an ignore list.
func (l *Layout) ignores() bool {
	return slices.ContainsFunc(l.fields, func(f *field) bool { return len(f.ignore) > 0 })
}

// checkAligned checks the catalog's aligned groups (Catalog.Aligned):
// the fields of a group read from several columns or as constant lists
// have as many entries each.
func (l *Layout) checkAligned() []error {
	var errs []error
	for _, group := range l.cat.Aligned {
		var first *field
		for _, name := range group {
			f := l.mapped(name)
			if f == nil || !f.multi() {
				continue
			}
			if first == nil {
				first = f
				continue
			}
			if n, m := first.entryCount(), f.entryCount(); n != m {
				errs = append(errs, fmt.Errorf("fields.%s has %d entries and fields.%s %d: their entries line up by position, so give each the same number", first.name, n, f.name, m))
			}
		}
	}
	return errs
}

// entryCount is the number of entries of a multi field.
func (f *field) entryCount() int {
	if f.consts != nil {
		return len(f.consts)
	}
	return len(f.entries)
}

// article is s with "a" or "an" before it.
func article(s string) string {
	if s != "" && strings.ContainsRune("aeiou", rune(s[0])) {
		return "an " + s
	}
	return "a " + s
}

func toString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case bool:
		if x {
			return "Y"
		}
		return "N"
	default:
		return fmt.Sprint(x)
	}
}

// buildField completes fd, which names the field, from its spec.
func buildField(fd *field, s FieldSpec, l *Layout) (*field, error) {
	fd.index, fd.scale, fd.separator = -1, 1, "|"
	if s.Rules != nil || s.FromTable != nil {
		return buildDerived(fd, s)
	}
	if s.Columns != nil {
		if _, ok := s.Columns.([]any); !ok {
			return nil, errors.New("columns is a list of the field's columns (a map of a table's columns goes with from_table)")
		}
	}
	_, constList := s.Value.([]any)
	if fd.kind != List {
		switch {
		case s.Columns != nil, s.Positions != nil:
			return nil, fmt.Errorf("columns and positions apply only to list fields%s", l.cat.examples(List))
		case constList:
			return nil, fmt.Errorf("a list value applies only to list fields%s", l.cat.examples(List))
		case s.LeaveOut != nil:
			return nil, fmt.Errorf("leave_out applies only to list fields%s", l.cat.examples(List))
		case s.Ignore != nil:
			return nil, fmt.Errorf("ignore applies only to list fields%s", l.cat.examples(List))
		}
	}
	sources := 0
	if s.Columns != nil {
		sources++
	}
	if s.Positions != nil {
		sources++
	}
	if s.Column != nil {
		sources++
	}
	if s.Position != nil {
		sources++
	}
	if s.Start != nil || s.Length != nil {
		sources++
	}
	if s.Value != nil {
		sources++
	}
	if sources != 1 {
		if fd.kind == List {
			return nil, errors.New("give exactly one of column, position, start/length, columns, positions, or value")
		}
		return nil, errors.New("give exactly one of column, position, start/length, or value")
	}
	switch {
	case constList:
		list := s.Value.([]any)
		if len(list) == 0 {
			return nil, errors.New("a list value must not be empty")
		}
		fd.consts = make([]string, len(list))
		for k, v := range list {
			fd.consts[k] = toString(v)
		}
	case s.Columns != nil, s.Positions != nil:
		cols, _ := s.Columns.([]any)
		es, err := buildEntries(cols, s.Positions, l)
		if err != nil {
			return nil, err
		}
		fd.entries = es
	case s.Value != nil:
		v := toString(s.Value)
		fd.constant = &v
	case l.FixedWidth:
		if s.Start == nil || s.Length == nil {
			return nil, errors.New("fixed_width fields need start and length")
		}
		if err := errors.Join(yamlx.AtLeastInt("start", *s.Start, 1), yamlx.AtLeastInt("length", *s.Length, 1)); err != nil {
			return nil, err
		}
		fd.start, fd.length = *s.Start-1, *s.Length
	case s.Column != nil, s.Position != nil:
		c, err := ColumnAt(s.Column, s.Position, l.Header)
		if err != nil {
			return nil, err
		}
		if c.Heading != "" {
			fd.heading, fd.column = c.Heading, HeaderKey(c.Heading)
		} else {
			fd.index = c.Index
		}
	default:
		return nil, errors.New("start/length are for fixed_width files; use column or position")
	}
	if len(s.Values) > 0 {
		fd.values = map[string]string{}
		for k, v := range s.Values {
			fd.values[string(k)] = toString(v)
		}
	}
	if s.Blank != nil {
		b := toString(s.Blank)
		fd.blank = &b
	}
	if s.Scale != nil {
		if fd.kind != Number && !fd.multi() {
			if fd.kind == List {
				return nil, errors.New("scale applies only to numeric fields, and to list fields read from columns (each entry)")
			}
			return nil, errors.New("scale applies only to numeric fields")
		}
		if *s.Scale == 0 {
			return nil, errors.New("scale must not be 0")
		}
		fd.scale = *s.Scale
	}
	if s.DateFormat != nil {
		if fd.kind != Date {
			return nil, fmt.Errorf("date_format applies only to dates%s", l.cat.examples(Date))
		}
		layout, err := goDateLayout(*s.DateFormat)
		if err != nil {
			return nil, err
		}
		fd.layout = layout
	} else if fd.kind == Date {
		fd.layout, fd.anyDate = yamlx.DateLayout, true
	}
	if s.Separator != nil {
		if fd.kind != List || *s.Separator == "" {
			return nil, fmt.Errorf("separator applies only to list fields%s and must not be empty", l.cat.examples(List))
		}
		if fd.multi() {
			return nil, errors.New("separator is for a list in one column: columns and a list value give one entry each")
		}
		if !l.FixedWidth && []rune(*s.Separator)[0] == l.Delimiter {
			return nil, errors.New("separator must differ from the file delimiter")
		}
		fd.separator = *s.Separator
	}
	if s.LeaveOut != nil {
		fd.leaveOut = make([]string, 0, len(s.LeaveOut))
		for _, v := range s.LeaveOut {
			if v := strings.TrimSpace(toString(v)); v != "" {
				fd.leaveOut = append(fd.leaveOut, v)
			}
		}
	}
	if s.Ignore != nil {
		fd.ignore = make([]string, 0, len(s.Ignore))
		for _, v := range s.Ignore {
			v := strings.TrimSpace(toString(v))
			if v == "" {
				continue
			}
			if slices.ContainsFunc(fd.leaveOut, func(x string) bool { return strings.EqualFold(x, v) }) {
				return nil, fmt.Errorf("%q is in both leave_out and ignore: leave_out rejects the row, ignore drops the entry; give it in one", v)
			}
			for k := range fd.values {
				if strings.EqualFold(k, v) {
					return nil, fmt.Errorf("%q is in both values and ignore: ignore drops the entry before its code is looked up; give it in one", v)
				}
			}
			fd.ignore = append(fd.ignore, v)
		}
	}
	return fd, nil
}

// buildDerived is a field given by rules or a table (Derived): a number,
// whole number, date, text or switch, with no column, constant, code table,
// scale or blank of its own (its values are the engine's).
func buildDerived(fd *field, s FieldSpec) (*field, error) {
	switch fd.kind {
	case Number, Integer, Date, Text, Switch:
	default:
		return nil, fmt.Errorf("rules and from_table apply to numbers, whole numbers, dates, texts and switches, not %s fields", fd.kind)
	}
	if s.Column != nil || s.Position != nil || s.Start != nil || s.Length != nil || s.Value != nil || s.Values != nil || s.Scale != nil ||
		s.Blank != nil || s.DateFormat != nil || s.Separator != nil || s.Positions != nil || s.LeaveOut != nil || s.Ignore != nil {
		return nil, errors.New("from_table takes only columns (the table's headers mapped to in-force fields): the table gives the value")
	}
	empty := ""
	fd.constant = &empty
	if s.Rules != nil {
		fd.derived = s.Rules
		return fd, nil
	}
	file := strings.TrimSpace(*s.FromTable)
	if file == "" {
		return nil, errors.New("from_table: give the table's CSV file")
	}
	d := map[string]any{"from_table": file}
	if s.Columns != nil {
		m, ok := s.Columns.(map[string]any)
		if !ok {
			return nil, errors.New("columns: give header: in-force name pairs, for example {SEG: issue_state}")
		}
		cs := map[string]string{}
		for h, v := range m {
			name, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("columns: %s: give an in-force field or attribute name", h)
			}
			cs[strings.TrimSpace(h)] = strings.TrimSpace(name)
		}
		d["columns"] = cs
	}
	fd.derived = d
	return fd, nil
}

// buildEntries reads a list field's columns: (columns) header names, or
// {start, length} in a fixed width file; or (positions) 1-based column
// numbers.
func buildEntries(columns []any, positions []int, l *Layout) ([]entry, error) {
	if len(columns)+len(positions) == 0 {
		return nil, errors.New("columns must list at least one column")
	}
	var out []entry
	if positions != nil {
		if l.FixedWidth {
			return nil, errors.New("positions are for delimited files; in a fixed_width file give columns as {start, length}")
		}
		for k, p := range positions {
			if err := yamlx.AtLeastInt(fmt.Sprintf("positions entry %d", k+1), p, 1); err != nil {
				return nil, yamlx.Hint(err, "positions are 1-based")
			}
			out = append(out, entry{index: p - 1})
		}
		return out, nil
	}
	for k, c := range columns {
		at := fmt.Sprintf("columns entry %d", k+1)
		if l.FixedWidth {
			m, ok := c.(map[string]any)
			start, okS := WholeNumber(m["start"])
			length, okL := WholeNumber(m["length"])
			if !ok || len(m) != 2 || !okS || !okL {
				return nil, fmt.Errorf("%s: a fixed_width file's columns are {start, length}", at)
			}
			if err := errors.Join(yamlx.AtLeastInt(at+" start", start, 1), yamlx.AtLeastInt(at+" length", length, 1)); err != nil {
				return nil, err
			}
			out = append(out, entry{index: -1, start: start - 1, length: length})
			continue
		}
		if _, isMap := c.(map[string]any); isMap {
			return nil, fmt.Errorf("%s: {start, length} is for fixed_width files; give a header name", at)
		}
		name := strings.TrimSpace(toString(c))
		if name == "" {
			return nil, fmt.Errorf("%s is blank", at)
		}
		if !l.Header {
			return nil, errors.New("column names need file.header: true; use positions instead")
		}
		out = append(out, entry{column: HeaderKey(name), heading: name, index: -1})
	}
	return out, nil
}

// WholeNumber is a YAML (or JSON) number as an int, when it is a whole
// number: a columns entry's start or length.
func WholeNumber(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case uint64:
		return int(x), x <= 1<<31
	case float64:
		return int(x), x == float64(int(x))
	}
	return 0, false
}

// goDateLayout turns YYYY/YY/MM/DD tokens into a Go time layout.
func goDateLayout(f string) (string, error) {
	r := strings.NewReplacer("YYYY", "2006", "YY", "06", "MM", "01", "DD", "02")
	out := r.Replace(f)
	if !strings.Contains(out, "01") || !strings.Contains(out, "02") || !strings.Contains(out, "06") {
		return "", fmt.Errorf("date_format %q needs YYYY (or YY), MM and DD", f)
	}
	for _, c := range out {
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
			return "", fmt.Errorf("date_format %q: only YYYY, YY, MM, DD and separators are allowed", f)
		}
	}
	return out, nil
}
