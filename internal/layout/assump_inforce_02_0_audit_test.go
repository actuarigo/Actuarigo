package layout

import "testing"

// Closed-form check: STD maps to 0.03 engine units, already the same
// as a raw 300 multiplied by 0.0001. Scaling 0.03 again gives 0.000003.
func TestAuditValuesNotScaled(t *testing.T) {
	l := parse(t, `name: t
file: {type: delimited, header: true}
fields:
  code: {column: code}
  amount: {column: amt, scale: 0.0001, values: {STD: 0.03, "300": 0.03}}
`)
	rows, err := readAll(t, l, "code,amt\nA,STD\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := rows[0][1]; got != "0.03" {
		t.Errorf("amount from the code table %q, want the engine value 0.03", got)
	}
}
