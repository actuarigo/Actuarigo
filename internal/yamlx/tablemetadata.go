package yamlx

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// PastColumnContinueByAge shifts the issue-age row after the last policy year.
const PastColumnContinueByAge = "continue_by_attained_age"

const (
	TableUnitRate        = "rate"
	TableUnitPerThousand = "per 1,000"
	TableUnitMultiple    = "multiple"
	TableUnitAmount      = "amount"
)

// TableUnits gives the units implied by a field's rate or multiplier declaration.
func (b BlankDefault) TableUnits() string {
	switch b.Class {
	case ExistingRate:
		return TableUnitRate
	case Multiplicative:
		return TableUnitMultiple
	default:
		return ""
	}
}

// The kinds a table may be tagged with (CL4a): its "# kind:" header line.
// A tag never changes a run: no loader reads it.
const (
	TableKindMortality   = "mortality"
	TableKindImprovement = "mortality improvement"
	TableKindLapse       = "lapse"
	TableKindAsset       = "asset"
	TableKindMargin      = "margin"
	TableKindOther       = "other"
)

// TableKinds are the kinds a table may be tagged with, in the order a
// list shows them; TableKindOther, the catch-all, last.
var TableKinds = []string{TableKindMortality, TableKindImprovement, TableKindLapse, TableKindAsset, TableKindMargin, TableKindOther}

// TableKindOf is the kind a "# kind:" line's word names: one of
// TableKinds (any case, _ for a space), else TableKindOther. Never an
// error: a blank, an absent or an unknown word is the catch-all.
func TableKindOf(word string) string {
	w := strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(word, "_", " ")), " "))
	for _, k := range TableKinds {
		if w == k {
			return k
		}
	}
	return TableKindOther
}

// TableMetadata describes a CSV independently of the input that reads it.
// Blank fields leave the reader's defaults in force. Kind and For are the
// table's tags (CL4a), TableDate the date its rates apply at, where it
// has one, and Prescribed marks a table a regulation prescribes (XL1a,
// "# prescribed: yes"). Workbook, Imported and ImportedValues are where an
// import from Excel took the table from (XL2b, P2): the workbook's file
// name ("# workbook:", no folder), the date ("# imported:", YYYY-MM-DD)
// and a fingerprint of its contents as the import wrote them ("# imported
// values:"). Older imports recorded a fingerprint of just the rows.
// AcrossColumns is how the table page lays out a table of one index: its
// index across the columns ("# index across columns: yes"), else down the
// rows.
// None changes how a table is read.
type TableMetadata struct {
	Name           string `json:"name,omitempty"`
	Kind           string `json:"kind,omitempty"`
	For            string `json:"for,omitempty"`
	Source         string `json:"source,omitempty"`
	TableDate      string `json:"table_date,omitempty"`
	Prescribed     bool   `json:"prescribed,omitempty"`
	Units          string `json:"units,omitempty"`
	Between        string `json:"between,omitempty"`
	PastLastRow    string `json:"past_last_row,omitempty"`
	PastLastColumn string `json:"past_last_column,omitempty"`
	AcrossColumns  bool   `json:"across_columns,omitempty"`
	Workbook       string `json:"workbook,omitempty"`
	Imported       string `json:"imported,omitempty"`
	ImportedValues string `json:"imported_values,omitempty"`
}

// Provenance is m with only its provenance lines (XL2b, P2): where an
// import took it from.
func (m TableMetadata) Provenance() TableMetadata {
	return TableMetadata{Workbook: m.Workbook, Imported: m.Imported, ImportedValues: m.ImportedValues}
}

// WithoutProvenance is m with its provenance lines and its page layout
// (AcrossColumns) cleared: the header lines a workbook's tab carries.
func (m TableMetadata) WithoutProvenance() TableMetadata {
	m.Workbook, m.Imported, m.ImportedValues, m.AcrossColumns = "", "", "", false
	return m
}

// KindOrOther is the table's kind, TableKindOther for none.
func (m TableMetadata) KindOrOther() string {
	if m.Kind == "" {
		return TableKindOther
	}
	return m.Kind
}

// CheckUnits rejects a declared unit that differs from the input's unit.
// A table without a unit declaration uses the input's units as before.
func (m TableMetadata) CheckUnits(want string) error {
	if want != "" && m.Units != "" && m.Units != want {
		return fmt.Errorf("the table declares units %q, but this input expects %q", m.Units, want)
	}
	return nil
}

// ReadTableMetadata reads the metadata comments above a table's CSV header.
func ReadTableMetadata(r io.Reader) (TableMetadata, error) {
	m, _, _, err := TableMetadataReader(r)
	return m, err
}

// WriteTo writes the metadata comments that precede a table's CSV header.
func (m TableMetadata) WriteTo(w io.Writer) (int64, error) {
	if m == (TableMetadata{}) {
		return 0, nil
	}
	var out strings.Builder
	out.WriteString("# actuarigo table: 1\n")
	var checked TableMetadata
	// The tags, the date, prescribed and the provenance lines (optional)
	// are written only when given: a table saved with none has none of
	// their lines.
	for _, field := range []struct {
		label, value string
		optional     bool
	}{
		{"name", m.Name, false}, {"kind", m.Kind, true}, {"for", m.For, true}, {"source", m.Source, false},
		{"table date", m.TableDate, true}, {"prescribed", yesIf(m.Prescribed), true}, {"units", m.Units, false},
		{"between rows", m.Between, false}, {"past last row", m.PastLastRow, false}, {"past last column", m.PastLastColumn, false},
		{"index across columns", yesIf(m.AcrossColumns), true},
		{"workbook", m.Workbook, true}, {"imported", m.Imported, true}, {"imported values", m.ImportedValues, true},
	} {
		value := strings.TrimSpace(field.value)
		if strings.ContainsAny(value, "\r\n") {
			return 0, fmt.Errorf("table %s must fit on one line", field.label)
		}
		if err := checked.set(field.label, value); err != nil {
			return 0, err
		}
		if field.optional && value == "" {
			continue
		}
		switch field.label { // as read back: the kind's own word, the date as YYYY-MM-DD
		case "kind":
			value = checked.Kind
		case "table date":
			value = checked.TableDate
		case "imported":
			value = checked.Imported
		}
		fmt.Fprintf(&out, "# %s:", field.label)
		if value != "" {
			fmt.Fprint(&out, " "+value)
		}
		out.WriteByte('\n')
	}
	n, err := io.WriteString(w, out.String())
	return int64(n), err
}

// TableMetadataReader separates the leading metadata and gives the CSV body and offset.
func TableMetadataReader(r io.Reader) (m TableMetadata, body io.Reader, skipped int, err error) {
	b := bufio.NewReader(r)
	declared := false
	for {
		line, err := b.ReadString('\n')
		if err != nil && err != io.EOF {
			return m, nil, skipped, err
		}
		text := strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
		if text != "" && !strings.HasPrefix(text, "#") {
			return m, io.MultiReader(strings.NewReader(line), b), skipped, nil
		}
		if text != "" {
			key, value, ok := strings.Cut(strings.TrimSpace(strings.TrimPrefix(text, "#")), ":")
			if ok {
				key = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(key), "_", " "))
				value = strings.TrimSpace(value)
				switch {
				case key == "actuarigo table":
					if value != "1" || declared {
						return m, nil, skipped, fmt.Errorf("unsupported table comment declaration %q", text)
					}
					declared = true
				case declared:
					if err := m.set(key, value); err != nil {
						return m, nil, skipped, fmt.Errorf("line %d: %w", skipped+1, err)
					}
				}
			}
		}
		if err == io.EOF {
			return m, b, skipped, nil
		}
		skipped++
	}
}

// Set sets the header line key (its label: "name", "table date", "past
// last column", ...; any case, _ for a space) to value, checked as the
// line is when a table file is read: a value outside its choices, or a
// key that is no header line, is refused. A blank value leaves the field
// as it is.
func (m *TableMetadata) Set(key, value string) error {
	return m.set(strings.ToLower(strings.ReplaceAll(strings.TrimSpace(key), "_", " ")), strings.TrimSpace(value))
}

// yesIf is "yes" when b, else blank (a yes or no line's value).
func yesIf(b bool) string {
	if b {
		return "yes"
	}
	return ""
}

func (m *TableMetadata) set(key, value string) error {
	var field *string
	var allowed []string
	switch key {
	case "name":
		field = &m.Name
	case "kind":
		if value != "" {
			m.Kind = TableKindOf(value)
		}
		return nil
	case "for":
		field = &m.For
	case "table date":
		if value == "" {
			return nil
		}
		d, err := ParseDate(value)
		if err != nil {
			return fmt.Errorf("table date: %w", err)
		}
		m.TableDate = d.Format(DateLayout)
		return nil
	case "source":
		field = &m.Source
	case "workbook":
		field = &m.Workbook
	case "imported":
		if value == "" {
			return nil
		}
		d, err := ParseDate(value)
		if err != nil {
			return fmt.Errorf("imported: %w", err)
		}
		m.Imported = d.Format(DateLayout)
		return nil
	case "imported values":
		field = &m.ImportedValues
	case "prescribed", "index across columns":
		if value == "" {
			return nil
		}
		v, err := Choice(key, value, "yes", "no")
		if err != nil {
			return err
		}
		if key == "prescribed" {
			m.Prescribed = v == "yes"
		} else {
			m.AcrossColumns = v == "yes"
		}
		return nil
	case "units":
		field, allowed = &m.Units, []string{TableUnitRate, TableUnitPerThousand, TableUnitMultiple, TableUnitAmount}
	case "between", "between rows":
		field, allowed = &m.Between, []string{"step", "interpolate"}
	case "past last row":
		field, allowed = &m.PastLastRow, []string{"hold"}
	case "past last column":
		field, allowed = &m.PastLastColumn, []string{"hold", PastColumnContinueByAge}
	default:
		return fmt.Errorf("unknown table metadata field %q", key)
	}
	if value == "" {
		return nil
	}
	if len(allowed) != 0 {
		var err error
		value, err = Choice(key, value, allowed...)
		if err != nil {
			return err
		}
	}
	*field = value
	return nil
}
