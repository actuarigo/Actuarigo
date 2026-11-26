// Package parquetcache prepares disposable, typed Parquet copies of input files.
// It has no loader or GUI hooks: callers schedule work and keep using their
// original input until the returned job succeeds. Never treat a previous job's
// result as the cache for a newly selected input or layout.
package parquetcache

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/goccy/go-yaml"
)

// Version changes whenever conversion semantics or the on-disk schema change.
const Version = 2

type column struct {
	Name      string
	Kind      layout.Kind
	Index     int
	Attribute bool
}

// Request is an immutable conversion recipe. Construction does no source-file
// I/O. Reconstruct it when the layout or selected fields change.
type Request struct {
	source        string
	layout        *layout.Layout
	columns       []column // Parquet's alphabetical leaf order
	recipe        []byte
	readerOptions layout.ReaderOptions
}

// FromLayout supports in-force, holdings, external/fixed asset cash flows and
// user tables using the common record layout. nil fields selects all mapped
// fields and declared attributes. Explicit fields may also select catalogue
// defaults. Layout conversion precedes typing; product-specific validation,
// filtering and row rejection remain the original loader's responsibility.
func FromLayout(source string, l *layout.Layout, fields []string) (Request, error) {
	return fromLayout(source, l, fields, layout.ReaderOptions{FailFast: true})
}

func fromLayout(source string, l *layout.Layout, fields []string, options layout.ReaderOptions) (Request, error) {
	if source == "" || l == nil || l.Catalogue() == nil {
		return Request{}, errors.New("parquetcache: source and layout are required")
	}
	path, err := filepath.Abs(source)
	if err != nil {
		return Request{}, err
	}
	l = l.Snapshot()
	if fields == nil {
		fields = append(l.FieldNames(), l.Attributes()...)
	} else {
		fields = slices.Clone(fields)
	}
	if len(fields) == 0 {
		return Request{}, errors.New("parquetcache: select at least one field")
	}
	slices.Sort(fields)
	cols := make([]column, 0, len(fields))
	for i, name := range fields {
		if name == "" || (i > 0 && fields[i-1] == name) {
			return Request{}, fmt.Errorf("parquetcache: empty or duplicate field %q", name)
		}
		c := column{Name: name, Index: l.Catalogue().Field(name)}
		if c.Index >= 0 {
			c.Kind = l.Catalogue().Fields[c.Index].Kind
		} else if slices.Contains(l.Attributes(), name) {
			c.Attribute = true
			c.Kind = layout.Text
			if slices.Contains(l.NumberAttributes(), name) {
				c.Kind = layout.Number
			}
		} else {
			return Request{}, fmt.Errorf("parquetcache: unknown field %q", name)
		}
		if c.Kind < layout.Text || c.Kind > layout.List {
			return Request{}, fmt.Errorf("parquetcache: unsupported kind for %s", name)
		}
		cols = append(cols, c)
	}
	// Include the effective mappings, not only SourceSHA256: built-in layouts
	// and in-memory changes (SetBlank, SetConstant, Without) also affect data.
	// Catalogue defaults and alignment affect fields even when not mapped.
	cat := l.Catalogue()
	var flexibleDates []string
	for _, name := range l.FieldNames() {
		if l.UsesDefaultDateFormat(name) {
			flexibleDates = append(flexibleDates, name)
		}
	}
	recipe, err := json.Marshal(struct {
		Version              int
		LayoutSHA256         string
		Record               string
		FixedWidth           bool
		Delimiter            rune
		Header               bool
		SkipRows             int
		TrimLeadingSpace     bool
		FlexibleDates        []string
		Mappings, Attributes []layout.FieldMapping
		NumberAttributes     []string
		Fields               []layout.Field
		Aligned              [][]string
		Columns              []column
	}{Version, l.SourceSHA256, cat.RecordName(), l.FixedWidth, l.Delimiter, l.Header, l.SkipRows, options.TrimLeadingSpace, flexibleDates,
		l.Mappings(), l.AttributeMappings(), l.NumberAttributes(), cat.Fields, cat.Aligned, cols})
	if err != nil {
		return Request{}, fmt.Errorf("parquetcache: recipe: %w", err)
	}
	return Request{source: path, layout: l, columns: cols, recipe: recipe, readerOptions: options}, nil
}

// CSVColumn maps a source header or 1-based position to a typed output field.
// Use Name's header when Header is true and neither source selector is set.
// Scale is optional (nil means 1), and applies to Number fields.
type CSVColumn struct {
	Name     string
	Kind     layout.Kind
	Column   string
	Position int
	Scale    *float64
}

// FromCSV adapts tabular inputs whose layouts use a separate catalogue, such as
// interest/index scenarios (scenario, month, tenor/index columns) and user tables.
// It preserves rows and applies the given column mappings and scales; it does
// not interpolate scenarios or perform their domain validation.
func FromCSV(source string, spec layout.CSVSpec, columns []CSVColumn) (Request, error) {
	if len(columns) == 0 {
		return Request{}, errors.New("parquetcache: select at least one column")
	}
	cat := &layout.Catalogue{Record: "parquet_table", Records: "table", Name: "table field"}
	fields := make(map[string]map[string]any, len(columns))
	for _, c := range columns {
		if _, exists := fields[c.Name]; exists || c.Name == "" {
			return Request{}, fmt.Errorf("parquetcache: empty or duplicate column %q", c.Name)
		}
		cat.Fields = append(cat.Fields, layout.Field{Name: c.Name, Kind: c.Kind})
		f := make(map[string]any)
		if c.Column != "" {
			f["column"] = c.Column
		}
		if c.Position != 0 {
			f["position"] = c.Position
		}
		if c.Column == "" && c.Position == 0 && spec.Header {
			f["column"] = c.Name
		}
		if c.Scale != nil {
			f["scale"] = *c.Scale
		}
		fields[c.Name] = f
	}
	delim := spec.Delimiter
	if delim == 0 {
		delim = ','
	}
	raw, err := yaml.Marshal(map[string]any{
		"name": "Parquet table", "record": cat.Record,
		"file":   map[string]any{"type": "delimited", "header": spec.Header, "delimiter": string(delim), "skip_rows": spec.SkipRows},
		"fields": fields,
	})
	if err != nil {
		return Request{}, err
	}
	l, err := layout.Parse(raw, "parquet table", cat)
	if err != nil {
		return Request{}, err
	}
	return fromLayout(source, l, nil, layout.ReaderOptions{TrimLeadingSpace: spec.TrimLeadingSpace, FailFast: true})
}
