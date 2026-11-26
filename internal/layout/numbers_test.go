package layout

import (
	"io"
	"slices"
	"strings"
	"testing"
)

// A number attribute's cells are finite numbers or blank (its default when
// it gives one); any other cell rejects the row, naming the attribute and
// the cell. A text attribute takes any cell.
func TestNumberAttribute(t *testing.T) {
	l := parse(t, `name: t
file: {type: delimited, header: true}
fields:
  code: {column: code}
  amount: {column: amount}
attributes:
  qnq: {column: qnq, kind: number}
  band: {column: band, kind: number, default: 4}
  region: {column: region, kind: text}
`)
	if got := l.NumberAttributes(); !slices.Equal(got, []string{"band", "qnq"}) {
		t.Errorf("NumberAttributes() = %v", got)
	}
	r, err := NewReader(strings.NewReader("code,amount,qnq,band,region\nA,1,3.0,,x\nB,2,abc,1,y\nC,3,,NaN,z\nD,4, 7 ,2,w\n"), l)
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]string
	var rejected []Rejection
	r.Accept = func(row *Row) error { got = append(got, row.Attributes()); return nil }
	r.Reject = func(rj Rejection) { rejected = append(rejected, rj) }
	for {
		if err := r.Next(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if len(got) != 2 || got[0]["qnq"] != "3.0" || got[0]["band"] != "4" || got[1]["qnq"] != "7" {
		t.Errorf("accepted %v", got)
	}
	if len(rejected) != 2 {
		t.Fatalf("rejected %+v, want 2", rejected)
	}
	if rj := rejected[0]; rj.Line != 3 || !strings.Contains(rj.Reason, `attribute qnq: "abc" is not a number`) || !slices.Equal(rj.Fields, []string{"qnq"}) || rj.Values["qnq"] != "abc" {
		t.Errorf("first rejection %+v", rj)
	}
	if rj := rejected[1]; !strings.Contains(rj.Reason, `attribute band: "NaN" is not a finite number`) || !slices.Equal(rj.Fields, []string{"band"}) {
		t.Errorf("second rejection %+v", rj)
	}
}

func TestNumberAttributeErrors(t *testing.T) {
	head := "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: code}\n  amount: {column: amount}\n"
	for name, c := range map[string]struct{ body, want string }{
		"bad kind":     {head + "attributes:\n  qnq: {column: q, kind: integer}\n", `attributes.qnq: kind`},
		"bad default":  {head + "attributes:\n  qnq: {column: q, kind: number, default: x}\n", `attributes.qnq: default "x" is not a number`},
		"bad constant": {head + "attributes:\n  qnq: {value: x, kind: number}\n", `attributes.qnq: value "x" is not a number`},
	} {
		if _, err := Parse([]byte(c.body), "l.yaml", testCatalogue()); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
}

// defaults_confirmed names catalogue fields, kept in the file's order; any
// other name, or one twice, is a load error. It changes nothing the reader
// reads.
func TestDefaultsConfirmed(t *testing.T) {
	body := "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: code}\n  amount: {column: amount}\n"
	l := parse(t, body+"defaults_confirmed: [flag, count]\n")
	if got := l.DefaultsConfirmed(); !slices.Equal(got, []string{"flag", "count"}) {
		t.Errorf("DefaultsConfirmed() = %v", got)
	}
	plain := parse(t, body)
	data := "code,amount\nA,1\n"
	a, err := readAll(t, l, data)
	if err != nil {
		t.Fatal(err)
	}
	b, err := readAll(t, plain, data)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(a[0], b[0]) {
		t.Errorf("rows %v and %v differ", a, b)
	}
	for _, c := range []struct{ list, want string }{
		{"[colour]", `defaults_confirmed: "colour" is not a test field`},
		{"[flag, flag]", `defaults_confirmed: "flag" is listed twice`},
	} {
		if _, err := Parse([]byte(body+"defaults_confirmed: "+c.list+"\n"), "l.yaml", testCatalogue()); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", c.list, err, c.want)
		}
	}
}

// NameRows names each row by its data row number when the layout does not
// map the field (after the header and the rows to skip, delimited or fixed
// width), and leaves a mapped field as read.
func TestNameRows(t *testing.T) {
	cat := testCatalogue()
	cat.Fields[codeF].Required = false
	for _, c := range []struct{ layout, data string }{
		{"name: t\nfile: {type: delimited, header: true, skip_rows: 1}\nfields:\n  amount: {column: amount}\n", "junk\namount\n1\n2\n3\n"},
		{"name: t\nfile: {type: fixed_width, skip_rows: 2}\nfields:\n  amount: {start: 1, length: 1}\n", "x\ny\n1\n2\n3\n"},
	} {
		l, err := Parse([]byte(c.layout), "l.yaml", cat)
		if err != nil {
			t.Fatal(err)
		}
		r, err := NewReader(strings.NewReader(c.data), l)
		if err != nil {
			t.Fatal(err)
		}
		r.NameRows(codeF, "R")
		var names []string
		r.Accept = func(row *Row) error { names = append(names, row.Fields[codeF]); return nil }
		for {
			if err := r.Next(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatal(err)
			}
		}
		if !slices.Equal(names, []string{"R1", "R2", "R3"}) {
			t.Errorf("%s: names %v", c.layout, names)
		}
	}
	l := parse(t, "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: code}\n  amount: {column: amount}\n")
	r, err := NewReader(strings.NewReader("code,amount\nA,1\n"), l)
	if err != nil {
		t.Fatal(err)
	}
	r.NameRows(codeF, "R")
	r.Accept = func(row *Row) error {
		if row.Fields[codeF] != "A" {
			t.Errorf("a mapped field reads %q", row.Fields[codeF])
		}
		return nil
	}
	if err := r.Next(); err != nil {
		t.Fatal(err)
	}
}
