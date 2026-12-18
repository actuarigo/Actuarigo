//go:build audit

package layout

import "testing"

// A header naming the same column twice: the layout's column is ambiguous;
// the reader silently takes the last.
func TestAuditDuplicateHeader(t *testing.T) {
	l := parse(t, `name: t
file: {type: delimited, header: true}
fields:
  code: {column: code}
  amount: {column: amt}
`)
	rows, err := readAll(t, l, "code,amt,AMT\nA,100,999\n")
	t.Logf("rows %v err %v", rows, err)
	if err == nil {
		t.Errorf("header with amt twice read with no error: amount %q", rows[0][1])
	}
}
