package layout

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

// writeRecords runs WriteRecords on data (a header row and data rows) with
// changes: the file written and the added columns.
func writeRecords(t *testing.T, l *Layout, data string, changes []map[string]string) (string, []AddedColumn) {
	t.Helper()
	var rows [][]string
	lines := strings.Split(strings.TrimSpace(data), "\n")
	sep := string(l.Delimiter)
	for _, r := range lines[1:] {
		rows = append(rows, strings.Split(r, sep))
	}
	var b bytes.Buffer
	added, err := l.WriteRecords(&b, strings.Split(lines[0], sep), rows, changes)
	if err != nil {
		t.Fatal(err)
	}
	return b.String(), added
}

// WriteRecords writes a change through its field's mapping in reverse: a
// code table's code, a scaled number divided by the scale, a list joined by
// its separator; a date, a constant and an unmapped field go to an added
// column, named rolled_<field> when the header has a column of the field's
// name already. The file reads back through the layout with the added
// columns mapped as the changes.
func TestWriteRecords(t *testing.T) {
	l := parse(t, `name: t
file: {type: delimited, header: true, delimiter: pipe}
fields:
  code: {column: CODE, values: {A: alpha, B: beta}}
  amount: {column: amt, scale: 1000}
  when: {column: dt, date_format: YYYYMMDD}
  flag: {value: true}
  items: {column: items, separator: ;}
`)
	data := "code|AMT|dt|items|count\nA|2.5|20200315|x;y|zz\nB|1|20210101|z|ww\n"
	got, added := writeRecords(t, l, data, []map[string]string{
		{"code": "beta", "amount": "3000", "when": "2021-01-31", "flag": "N", "items": "p|q", "count": "7"},
		{"amount": "500"}, // a row changing one field: the others as read
	})
	want := "code|AMT|dt|items|count|when|flag|rolled_count\n" +
		"B|3|20200315|p;q|zz|2021-01-31|N|7\n" +
		"B|0.5|20210101|z|ww|||\n"
	if got != want {
		t.Errorf("wrote\n%s\nwant\n%s", got, want)
	}
	if w := []AddedColumn{{"when", "when"}, {"flag", "flag"}, {"count", "rolled_count"}}; !reflect.DeepEqual(added, w) {
		t.Errorf("added %v, want %v", added, w)
	}
	// Read back with the added columns mapped (the caller's generated
	// layout): the changed values, the unchanged ones as before.
	back := parse(t, `name: t
file: {type: delimited, header: true, delimiter: pipe}
fields:
  code: {column: CODE, values: {A: alpha, B: beta}}
  amount: {column: amt, scale: 1000}
  when: {column: when}
  flag: {column: flag}
  items: {column: items, separator: ;}
  count: {column: rolled_count}
`)
	rows, err := readAll(t, back, got)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0][codeF] != "beta" || rows[0][amountF] != "3000" || rows[0][whenF] != "2021-01-31" || rows[0][flagF] != "N" ||
		rows[0][itemsF] != "p|q" || rows[0][countF] != "7" {
		t.Errorf("row 1 read back as %q", rows[0])
	}
	if rows[1][codeF] != "beta" || rows[1][amountF] != "500" || rows[1][itemsF] != "z" {
		t.Errorf("row 2 read back as %q", rows[1])
	}
}

// A value the code table has no code for, and a field read from several
// columns, go to added columns; a code table's column is not written over.
func TestWriteRecordsFallsBack(t *testing.T) {
	l := parse(t, `name: t
file: {type: delimited, header: true}
fields:
  code: {column: code, values: {A: alpha}}
  amount: {column: amount}
  items: {columns: [I1, I2]}
`)
	got, added := writeRecords(t, l, "code,amount,I1,I2\nA,1,x,y\n", []map[string]string{{"code": "gamma", "items": "p|q|r"}})
	if want := "code,amount,I1,I2,rolled_code,items\nA,1,x,y,gamma,p|q|r\n"; got != want {
		t.Errorf("wrote\n%s\nwant\n%s", got, want)
	}
	if w := []AddedColumn{{"code", "rolled_code"}, {"items", "items"}}; !reflect.DeepEqual(added, w) {
		t.Errorf("added %v, want %v", added, w)
	}
}
