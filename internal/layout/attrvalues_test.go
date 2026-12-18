package layout

import (
	"io"
	"slices"
	"strings"
	"testing"
)

const attrHead = "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: code}\n  amount: {column: amount}\n"

func readAttrs(t *testing.T, l *Layout, data string) (got []map[string]string, rejected []Rejection) {
	t.Helper()
	r, err := NewReader(strings.NewReader(data), l)
	if err != nil {
		t.Fatal(err)
	}
	r.Accept = func(row *Row) error { got = append(got, row.Attributes()); return nil }
	r.Reject = func(rj Rejection) { rejected = append(rejected, rj) }
	for {
		if err := r.Next(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	return got, rejected
}

// An attribute that lists its allowed values rejects a row whose cell,
// trimmed, is not one of them, as a bad field does; a blank cell is not
// checked (it takes the default, or stays blank); a layout with no values:
// reads every cell as before.
func TestAttributeValues(t *testing.T) {
	data := "code,amount,rop,sched\nA,1,Y,0.50\nB,2,maybe,0.50\nC,3, N ,0.999|invalid\nD,4,,\nE,5,N,\n"
	l := parse(t, attrHead+"attributes:\n  rop_flag: {column: rop, values: [Y, N]}\n  graded_schedule: {column: sched, values: [\"0.50\", \"0.30|0.70\", \"0.10|0.20|0.30\"]}\n")
	got, rej := readAttrs(t, l, data)
	if len(got) != 3 || got[0]["rop_flag"] != "Y" || got[1]["rop_flag"] != "" || got[1]["graded_schedule"] != "" || got[2]["rop_flag"] != "N" {
		t.Errorf("accepted %v", got)
	}
	if len(rej) != 2 {
		t.Fatalf("rejected %+v, want 2", rej)
	}
	if rj := rej[0]; rj.Line != 3 || rj.Reason != `rop_flag "maybe" must be Y or N` || !slices.Equal(rj.Fields, []string{"rop_flag"}) || rj.Values["rop_flag"] != "maybe" {
		t.Errorf("first rejection %+v", rj)
	}
	if rj := rej[1]; rj.Reason != `graded_schedule "0.999|invalid" must be 0.50, 0.30|0.70 or 0.10|0.20|0.30` {
		t.Errorf("second rejection %+v", rj)
	}

	// A blank cell takes the default, which is read as it is today.
	d := parse(t, attrHead+"attributes:\n  rop_flag: {column: rop, default: N, values: [Y, N]}\n")
	got, rej = readAttrs(t, d, data)
	if len(rej) != 1 || len(got) != 4 || got[1]["rop_flag"] != "N" {
		t.Errorf("with a default: accepted %v rejected %+v", got, rej)
	}

	// No values: every cell is read, A1's among them.
	n := parse(t, attrHead+"attributes:\n  rop_flag: {column: rop}\n")
	got, rej = readAttrs(t, n, data)
	if len(rej) != 0 || len(got) != 5 || got[1]["rop_flag"] != "maybe" || got[2]["rop_flag"] != "N" {
		t.Errorf("without values: accepted %v rejected %+v", got, rej)
	}
}

func TestAttributeValuesErrors(t *testing.T) {
	for name, c := range map[string]struct{ attr, want string }{
		"number":    {"{column: q, kind: number, values: [1, 2]}", `attributes.q: values lists a text attribute's allowed values; the attribute is kind: number`},
		"constant":  {"{value: Y, values: [Y, N]}", `attributes.q: values has no use with value:`},
		"empty":     {"{column: q, values: []}", `attributes.q: values is empty`},
		"blank":     {"{column: q, values: [Y, \"\"]}", `attributes.q: values has a blank entry`},
		"duplicate": {"{column: q, values: [Y, N, Y]}", `attributes.q: values lists "Y" twice`},
	} {
		if _, err := Parse([]byte(attrHead+"attributes:\n  q: "+c.attr+"\n"), "l.yaml", testCatalog()); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
}
