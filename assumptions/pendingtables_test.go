package assumptions

import (
	"errors"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The pending-table guard (TB1a §1): a from_table nothing read is an error
// naming the key and the file, never a key silently loaded as absent.

func TestPendingTablesNamesKeyAndFile(t *testing.T) {
	type file struct {
		Expense  *Varying[float64]
		ByName   map[string]Varying[float64]
		Unread   Varying[[]float64]
		Resolved Varying[float64]
	}
	f := file{
		Expense:  &Varying[float64]{fromTable: &pendingTable{key: "investment_expense", file: rateTableFile{File: "inv_exp.csv"}}},
		ByName:   map[string]Varying[float64]{"fixed": {fromTable: &pendingTable{key: "allocation: fixed", file: rateTableFile{File: "alloc.csv"}}}},
		Resolved: Flat(0.01),
	}
	f.Unread.rules = []rule[[]float64]{{when: matchAll, leaves: []leafRead{{key: "floor", pending: &pendingTable{key: "k.floor", file: rateTableFile{File: "floors.csv"}}}}}}
	var got []string
	for _, err := range PendingTables(&f) {
		got = append(got, err.Error())
	}
	want := []string{"investment_expense: the table inv_exp.csv was not read", "allocation: fixed: the table alloc.csv was not read", "k.floor: the table floors.csv was not read"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if errs := resolveTables(&struct{ X Varying[float64] }{Flat(1.0)}, "b.yaml"); len(errs) != 0 {
		t.Error(errs)
	}
}

// A loaded basis holds no pending table, and a table file that does not
// exist stops the load with the plain "cannot be found" message, as any
// missing file does (UI02_2a).
func TestPendingTablesMissingFileStops(t *testing.T) {
	p := writeBasis(t, strings.Replace(validYAML, "scalar: 1.00", "scalar: {from_table: nowhere.csv}", 1))
	_, err := LoadBasis(p)
	var fe *yamlx.FileError
	if err == nil || !errors.As(err, &fe) || !strings.Contains(err.Error(), "nowhere.csv cannot be found") {
		t.Fatalf("got %v, want the file cannot be found", err)
	}
}
