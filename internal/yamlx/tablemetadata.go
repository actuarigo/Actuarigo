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

// TableMetadata describes a CSV independently of the input that reads it.
// Blank fields leave the reader's defaults in force.
type TableMetadata struct {
	Name           string `json:"name,omitempty"`
	Source         string `json:"source,omitempty"`
	Units          string `json:"units,omitempty"`
	Between        string `json:"between,omitempty"`
	PastLastRow    string `json:"past_last_row,omitempty"`
	PastLastColumn string `json:"past_last_column,omitempty"`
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
	for _, field := range []struct{ label, value string }{
		{"name", m.Name}, {"source", m.Source}, {"units", m.Units},
		{"between rows", m.Between}, {"past last row", m.PastLastRow}, {"past last column", m.PastLastColumn},
	} {
		value := strings.TrimSpace(field.value)
		if strings.ContainsAny(value, "\r\n") {
			return 0, fmt.Errorf("table %s must fit on one line", field.label)
		}
		if err := checked.set(field.label, value); err != nil {
			return 0, err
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

func (m *TableMetadata) set(key, value string) error {
	var field *string
	var allowed []string
	switch key {
	case "name":
		field = &m.Name
	case "source":
		field = &m.Source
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
