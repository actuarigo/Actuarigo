package layout

import "testing"

func TestCodeMappingKeepsSpelling(t *testing.T) {
	l := parse(t, `name: code mapping
file: {type: delimited, header: true}
fields:
  code: {column: code, values: {010: padded, 10: plain, 8: octal-lookalike, " 011 ": quoted, 2026-01-31: date}}
  amount: {value: 1}
`)
	rows, err := readAll(t, l, "code\n010\n10\n8\n011\n2026-01-31\n")
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"padded", "plain", "octal-lookalike", "quoted", "date"} {
		if got := rows[i][0]; got != want {
			t.Errorf("row %d gives %q, want %q", i+1, got, want)
		}
	}
}
