package layout

import (
	"fmt"
	"strings"
	"testing"
)

// listCatalog is testCatalog with a second list field, aligned with
// items.
func listCatalog() *Catalog {
	c := testCatalog()
	c.Fields = append(c.Fields, Field{Name: "shares", Kind: List})
	c.Aligned = [][]string{{"items", "shares"}}
	return c
}

const sharesF = countF + 1

func parseList(t *testing.T, body string) *Layout {
	t.Helper()
	l, err := Parse([]byte(body), "l.yaml", listCatalog())
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// A list field from several columns: its entries are the cells in order,
// blanks kept; the code table, blank and scale apply to each entry; a
// constant list is the same in every row.
func TestListFromColumns(t *testing.T) {
	l := parseList(t, `name: t
file: {type: delimited, header: true}
fields:
  code: {column: code}
  amount: {column: amount}
  items:
    columns: [D1, D2, D3]
    values: {FIXED ACCOUNT: FIXED, "S&P CAP": SP_CAP}
  shares: {columns: [A1, A2, A3], scale: 0.01}
`)
	rows, err := readAll(t, l, "code,D1,A1,D2,A2,D3,A3,amount\nX,fixed account,10,,,S&P CAP,90.5,1\nY,FIXED ACCOUNT,100,,,,,2\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := rows[0][itemsF] + " / " + rows[0][sharesF]; got != "FIXED||SP_CAP / 0.1||0.905" {
		t.Errorf("row 1: %s", got)
	}
	if got := rows[1][itemsF] + " / " + rows[1][sharesF]; got != "FIXED|| / 1||" {
		t.Errorf("row 2: %s", got)
	}
	m := l.Mappings()
	for _, f := range m {
		if f.Field == "items" && (strings.Join(f.Columns, ",") != "D1,D2,D3" || !f.Multi()) {
			t.Errorf("mapping %+v", f)
		}
	}

	l = parseList(t, `name: t
file: {type: delimited, header: true}
fields:
  code: {column: code}
  amount: {column: amount}
  items: {value: [a, B, c], values: {A: x, B: y, C: z}}
  shares: {positions: [3, 4, 5], blank: 0}
`)
	rows, err = readAll(t, l, "code,amount,s1,s2,s3\nX,1,5,,7\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := rows[0][itemsF] + " / " + rows[0][sharesF]; got != "x|y|z / 5|0|7" {
		t.Errorf("constant list and positions: %s", got)
	}

	l = parseList(t, `name: t
file: {type: fixed_width}
fields:
  code: {start: 1, length: 1}
  amount: {start: 2, length: 1}
  items: {columns: [{start: 3, length: 2}, {start: 5, length: 2}]}
`)
	rows, err = readAll(t, l, "界1ab  \nY2cdef\nZ3𐐀xq\n")
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"ab|", "cd|ef", "𐐀x|q"} {
		if got := rows[i][itemsF]; got != want {
			t.Errorf("fixed-width row %d: %q, want %q", i+1, got, want)
		}
	}
}

// leave_out rejects the rows holding one of its values (before the code
// table), in a list from several columns or from one column; an entry
// holding | once converted is the row's error.
func TestListLeaveOut(t *testing.T) {
	l := parseList(t, `name: t
file: {type: delimited, header: true}
fields:
  code: {column: code}
  amount: {column: amount}
  items: {columns: [D1, D2], values: {A: x, B: y, C: "p|q"}, leave_out: [old plan]}
`)
	var reasons []string
	r, err := NewReader(strings.NewReader("code,amount,D1,D2\nX,1,A,OLD PLAN\nY,1,A,B\nZ,1,C,\n"), l)
	if err != nil {
		t.Fatal(err)
	}
	r.Reject = func(j Rejection) { reasons = append(reasons, j.Reason) }
	n := 0
	for r.Next() == nil {
		n++
	}
	if n != 1 || len(reasons) != 2 || reasons[0] != `items: "OLD PLAN" is set to be left out` || !strings.Contains(reasons[1], `items entry 1: "p|q" holds |`) {
		t.Errorf("accepted %d, rejected %q", n, reasons)
	}

	l = parse(t, `name: t
file: {type: delimited, header: true}
fields:
  code: {column: code}
  amount: {column: amount}
  items: {column: items, leave_out: [B]}
`)
	_, err = readAll(t, l, "code,amount,items\nX,1,a|b\n")
	if err == nil || !strings.Contains(err.Error(), `items: "b" is set to be left out`) {
		t.Errorf("one column: %v", err)
	}
}

// A value not in the code table of a list from several columns stops the
// read with one error listing every such value and the cells holding it,
// with or without Reject; a leave_out value is not listed.
func TestListUnknownCodes(t *testing.T) {
	l := parseList(t, `name: t
file: {type: delimited, header: true}
fields:
  code: {column: code}
  amount: {column: amount}
  items: {columns: [D1, D2], values: {A: x}, leave_out: [GONE]}
`)
	data := "code,amount,D1,D2\nX,1,A,NEW\nY,1,NEW,OTHER\nZ,1,A,GONE\nW,bad,NEW,\n"
	for _, reject := range []bool{false, true} {
		r, err := NewReader(strings.NewReader(data), l)
		if err != nil {
			t.Fatal(err)
		}
		if reject {
			r.Reject = func(Rejection) {}
		}
		for err == nil {
			err = r.Next()
		}
		want := "  items: \"NEW\" (3 cells), \"OTHER\" (1 cell)"
		if err == nil || !strings.Contains(err.Error(), "values not in their field's values table") || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("reject %v: %v", reject, err)
		}
	}
}

func TestListLoadErrors(t *testing.T) {
	head := "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: code}\n  amount: {column: amount}\n"
	fixed := "name: t\nfile: {type: fixed_width}\nfields:\n  code: {start: 1, length: 1}\n  amount: {start: 2, length: 1}\n"
	cases := map[string]struct{ body, want string }{
		"columns and column":   {head + "  items: {column: x, columns: [a, b]}\n", "give exactly one of column, position, start/length, columns, positions, or value"},
		"columns and position": {head + "  items: {position: 3, columns: [a, b]}\n", "give exactly one of"},
		"columns not a list":   {head + "  when: {columns: [a, b]}\n", "fields.when: columns and positions apply only to list fields"},
		"leave_out not a list": {head + "  flag: {column: f, leave_out: [X]}\n", "fields.flag: leave_out applies only to list fields"},
		"list value not list":  {head + "  flag: {value: [Y, N]}\n", "fields.flag: a list value applies only to list fields"},
		"different lengths":    {head + "  items: {columns: [a, b, c]}\n  shares: {columns: [d, e]}\n", "fields.items has 3 entries and fields.shares 2"},
		"constant length":      {head + "  items: {value: [a, b]}\n  shares: {positions: [1, 2, 3]}\n", "fields.items has 2 entries and fields.shares 3"},
		"empty columns":        {head + "  items: {columns: []}\n", "at least one column"},
		"empty list value":     {head + "  items: {value: []}\n", "must not be empty"},
		"separator":            {head + "  items: {columns: [a, b], separator: ;}\n", "separator is for a list in one column"},
		"scale one column":     {head + "  items: {column: a, scale: 2}\n", "list fields read from columns"},
		"position 0":           {head + "  items: {positions: [1, 0]}\n", "positions entry 2"},
		"fixed header names":   {fixed + "  items: {columns: [a, b]}\n", "{start, length}"},
		"fixed positions":      {fixed + "  items: {positions: [1, 2]}\n", "positions are for delimited files"},
		"delimited spans":      {head + "  items: {columns: [{start: 1, length: 2}]}\n", "is for fixed_width files"},
		"ignore not a list":    {head + "  flag: {column: f, ignore: [X]}\n", "fields.flag: ignore applies only to list fields"},
		"ignore and leave_out": {head + "  items: {columns: [a, b], leave_out: [X], ignore: [x]}\n", `"x" is in both leave_out and ignore`},
		"ignore and values":    {head + "  items: {columns: [a, b], values: {X: y}, ignore: [x]}\n", `"x" is in both values and ignore`},
		"no header":            {"name: t\nfile: {type: delimited, header: false}\nfields:\n  code: {position: 1}\n  amount: {position: 2}\n  items: {columns: [a]}\n", "use positions"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(c.body), "l.yaml", listCatalog())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err %v, want mention of %q", err, c.want)
			}
		})
	}
	// A missing column is the header's error, as for one column.
	l := parseList(t, head+"  items: {columns: [D1, D9]}\n")
	if _, err := readAll(t, l, "code,amount,D1\nX,1,a\n"); err == nil || !strings.Contains(err.Error(), `"d9" (for items)`) {
		t.Errorf("missing column: %v", err)
	}
}

// ignore drops an entry and keeps the row: the entry an ignore list names
// (before the code table, without regard to case), with the entry at its
// position in the aligned fields; a list in one cell too. The reader
// counts the entries dropped from the rows accepted. leave_out still
// rejects the row.
func TestListIgnore(t *testing.T) {
	l := parseList(t, `name: t
file: {type: delimited, header: true}
fields:
  code: {column: code}
  amount: {column: amount}
  items: {columns: [R1, R2, R3], values: {ADB: ADB, WP: WP}, ignore: [CHILD], leave_out: [OLD]}
  shares: {columns: [A1, A2, A3]}
`)
	data := "code,amount,R1,A1,R2,A2,R3,A3\nX,1,ADB,10,child,20,,\nY,1,CHILD,5,WP,1,ADB,7\nZ,1,ADB,10,OLD,3,CHILD,1\n"
	r, err := NewReader(strings.NewReader(data), l)
	if err != nil {
		t.Fatal(err)
	}
	var reasons []string
	r.Reject = func(j Rejection) { reasons = append(reasons, j.Reason) }
	var got []string
	r.Accept = func(row *Row) error {
		got = append(got, row.Fields[codeF]+" "+row.Fields[itemsF]+" / "+row.Fields[sharesF])
		return nil
	}
	for r.Next() == nil {
	}
	if strings.Join(got, "; ") != "X ADB| / 10|; Y WP|ADB / 1|7" {
		t.Errorf("read %q", got)
	}
	if len(reasons) != 1 || reasons[0] != `items: "OLD" is set to be left out` {
		t.Errorf("rejected %q", reasons)
	}
	// Counted from the rows accepted only: Z's CHILD is in a rejected row.
	if ig := r.Ignored(); len(ig) != 2 || ig[0] != (IgnoredEntry{"items", "CHILD", 1}) || ig[1] != (IgnoredEntry{"items", "child", 1}) {
		t.Errorf("ignored %+v", ig)
	}
	if m := l.Mappings(); !strings.Contains(fmt.Sprint(m), "[CHILD]") {
		t.Errorf("mapping %+v", m)
	}

	// One cell, | between entries, and its aligned list in one cell.
	l = parseList(t, `name: t
file: {type: delimited, header: true}
fields:
  code: {column: code}
  amount: {column: amount}
  items: {column: items, ignore: [CHILD]}
  shares: {column: shares}
`)
	rows, err := readAll(t, l, "code,amount,items,shares\nX,1,ADB|CHILD|WP,1|2|3\nY,1,CHILD,4\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := rows[0][itemsF] + " / " + rows[0][sharesF] + " ; " + rows[1][itemsF] + " / " + rows[1][sharesF]; got != "ADB|WP / 1|3 ;  / " {
		t.Errorf("one cell: %q", got)
	}
}
