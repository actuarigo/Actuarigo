package assumptions

import (
	"io"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// TableMetadata describes a CSV independently of its input.
type TableMetadata = yamlx.TableMetadata

// ReadTableMetadata reads the metadata comments above a table's CSV header.
func ReadTableMetadata(r io.Reader) (TableMetadata, error) {
	return yamlx.ReadTableMetadata(r)
}

// readRows reads a generic table and uses the file's rules when the pick
// has no explicit override for the rule.
func (t *rateTable) readRows(r io.Reader) ([][]string, []int, error) {
	m, body, skipped, err := yamlx.TableMetadataReader(r)
	if err != nil {
		return nil, nil, err
	}
	if err := m.CheckUnits(t.units); err != nil {
		return nil, nil, err
	}
	t.applyMetadata(m)
	return readTableBody(body, skipped)
}

func (t *rateTable) applyMetadata(m TableMetadata) {
	if t.between == "" {
		t.between = m.Between
	}
	if t.pastColumn == "" {
		t.pastColumn = m.PastLastColumn
	}
	if t.pastRow == "" {
		t.pastRow = m.PastLastRow
	}
}

func (v *Varying[T]) declareTableUnits(units string) {
	if v.fromTable != nil {
		v.fromTable.units = units
	}
	for i := range v.rules {
		if p := v.rules[i].row.table(); p != nil {
			p.units = units
		}
	}
}

func (h *HoldingRules[T]) declareTableUnits(units string) { h.v.declareTableUnits(units) }
