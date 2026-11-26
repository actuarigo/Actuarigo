package layout

import (
	"errors"
	"strings"
	"testing"
)

func TestFailFastDoesNotConvertLaterRows(t *testing.T) {
	l := parse(t, "name: test\nfile: {type: delimited, header: true}\nfields:\n  code: {column: id}\n  amount: {column: amount}\n")
	for _, failFast := range []bool{false, true} {
		r, err := NewReaderWithOptions(strings.NewReader("id,amount\nA,1\nB,2\nC,3\n"), l, ReaderOptions{FailFast: failFast})
		if err != nil {
			t.Fatal(err)
		}
		calls := 0
		r.Accept = func(*Row) error { calls++; return errors.New("bad row") }
		if err := r.Next(); err == nil {
			t.Fatal("bad row accepted")
		}
		want := 3
		if failFast {
			want = 1
		}
		if calls != want {
			t.Fatalf("failFast=%v: converted %d rows, want %d", failFast, calls, want)
		}
	}
}

func TestFailFastUnknownListCodeDoesNotScanLaterRows(t *testing.T) {
	l := parse(t, `name: test
file: {type: delimited, header: true}
fields:
  code: {column: id}
  amount: {column: amount}
  items: {columns: [a,b], values: {known: X}}
`)
	for _, failFast := range []bool{false, true} {
		r, err := NewReaderWithOptions(strings.NewReader("id,amount,a,b\nA,1,first,known\nB,2,second,known\n"), l, ReaderOptions{FailFast: failFast})
		if err != nil {
			t.Fatal(err)
		}
		err = r.Next()
		if err == nil || !strings.Contains(err.Error(), "first") {
			t.Fatal(err)
		}
		if strings.Contains(err.Error(), "second") == failFast {
			t.Fatalf("failFast=%v: %v", failFast, err)
		}
	}
}
