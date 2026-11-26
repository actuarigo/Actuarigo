package layout

import "testing"

// blank is the engine value for a blank cell (not looked up in values), so
// the field's scale must not be applied to it a second time.
func TestAuditBlankIsNotScaled(t *testing.T) {
	l := parse(t, `name: t
file: {type: delimited, header: true}
fields:
  code: {column: code}
  amount: {column: amt, scale: 1000, blank: 5000}
`)
	rows, err := readAll(t, l, "code,amt\nA,2\nB,\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := rows[0][1]; got != "2000" {
		t.Fatalf("row 1 amount %q, want 2000", got)
	}
	if got := rows[1][1]; got != "5000" {
		t.Fatalf("row 2 (blank) amount %q, want the engine value 5000", got)
	}
}

// The same for a list field read from several columns: a filled entry is
// scaled, a blank one is its blank value as written.
func TestAuditBlankListEntryIsNotScaled(t *testing.T) {
	l := parseList(t, `name: t
file: {type: delimited, header: true}
fields:
  code: {column: code}
  amount: {column: amount}
  items: {columns: [D1, D2]}
  shares: {columns: [A1, A2], scale: 0.01, blank: 0.5}
`)
	rows, err := readAll(t, l, "code,D1,A1,D2,A2,amount\nX,F,40,G,,1\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := rows[0][sharesF]; got != "0.4|0.5" {
		t.Fatalf("shares %q, want 0.4|0.5 (the blank entry not scaled)", got)
	}
}
