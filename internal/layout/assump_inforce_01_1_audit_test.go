package layout

import "testing"

// Fixed width: start/length are characters (FieldSpec: "1-based first
// character"); a UTF-8 file with a non-ASCII character in a column before a
// mapped field must still read the field at its characters.
func TestAuditFixedWidthCharacters(t *testing.T) {
	l := parse(t, `name: t
file: {type: fixed_width}
fields:
  code: {start: 1, length: 6}
  amount: {start: 7, length: 7}
`)
	// "Jose  " and "José  " are each 6 characters; amount is 0010000.
	rows, err := readAll(t, l, "Jose  0010000\nJosé  0010000\n")
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range rows {
		t.Logf("row %d: code %q amount %q", i+1, r[0], r[1])
	}
	if rows[1][1] != rows[0][1] {
		t.Errorf("row 2 amount %q, want %q (the same characters as row 1)", rows[1][1], rows[0][1])
	}
}
