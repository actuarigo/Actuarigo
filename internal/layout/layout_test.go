package layout

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
)

// testCatalog is a small catalog of every kind: the package's tests
// read files through it, independent of any engine catalog.
func testCatalog() *Catalog {
	return &Catalog{
		Name:    "test field",
		Records: "test",
		Fields: []Field{
			{Name: "code", Kind: Text, Required: true},
			{Name: "amount", Kind: Number, Required: true},
			{Name: "when", Kind: Date},
			{Name: "flag", Kind: Switch, Default: "N"},
			{Name: "items", Kind: List},
			{Name: "count", Kind: Integer, Default: "1"},
		},
		CheckAttribute: func(name string) error {
			if strings.ToLower(name) != name {
				return errors.New("must be lower case")
			}
			return nil
		},
		KindExamples: map[Kind]string{Date: "when"},
	}
}

const (
	codeF = iota
	amountF
	whenF
	flagF
	itemsF
	countF
)

func parse(t *testing.T, body string) *Layout {
	t.Helper()
	l, err := Parse([]byte(body), "l.yaml", testCatalog())
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// readAll reads every row, returning each accepted row's fields.
func readAll(t *testing.T, l *Layout, data string) ([][]string, error) {
	t.Helper()
	r, err := NewReader(strings.NewReader(data), l)
	if err != nil {
		return nil, err
	}
	var rows [][]string
	r.Accept = func(row *Row) error {
		rows = append(rows, append([]string(nil), row.Fields...))
		return nil
	}
	for {
		if err := r.Next(); err == io.EOF {
			return rows, nil
		} else if err != nil {
			return rows, err
		}
	}
}

func TestParseErrors(t *testing.T) {
	head := "name: t\nfile: {type: delimited, header: true}\n"
	fields := "fields:\n  code: {column: code}\n  amount: {column: amount}\n"
	cases := map[string]struct{ body, want string }{
		"unknown field":       {head + fields + "  color: {column: c}\n", `unknown field "color" (fields are code, amount, when, flag, items, count)`},
		"missing required":    {head + "fields:\n  code: {column: code}\n", `required field "amount" is not mapped`},
		"two sources":         {head + fields + "  when: {column: w, position: 3}\n", "fields.when: give exactly one of"},
		"column no header":    {"name: t\nfile: {type: delimited, header: false}\n" + fields, "header: true"},
		"start in delimited":  {head + fields + "  when: {start: 1, length: 4}\n", "fixed_width"},
		"scale on text":       {head + "fields:\n  code: {column: code, scale: 2}\n  amount: {column: amount}\n", "scale applies only to numeric fields"},
		"date format on text": {head + "fields:\n  code: {column: code, date_format: YYYYMMDD}\n  amount: {column: amount}\n", "date_format applies only to dates (when)"},
		"separator on text":   {head + "fields:\n  code: {column: code, separator: ;}\n  amount: {column: amount}\n", "separator applies only to list fields and must not be empty"},
		"separator delimiter": {head + fields + "  items: {column: items, separator: \",\"}\n", "must differ from the file delimiter"},
		"bad date format":     {head + fields + "  when: {column: when, date_format: YYYY-QQ-DD}\n", "date_format"},
		"bad type":            {"name: t\nfile: {type: excel}\n" + fields, "delimited or fixed_width"},
		"fixed no length":     {"name: t\nfile: {type: fixed_width}\nfields:\n  code: {start: 1}\n  amount: {start: 2, length: 3}\n", "start and length"},
		"fixed with header":   {"name: t\nfile: {type: fixed_width, header: true}\nfields:\n  code: {start: 1, length: 1}\n  amount: {start: 2, length: 3}\n", "do not use file.header"},
		"bad delimiter":       {"name: t\nfile: {type: delimited, header: true, delimiter: ab}\n" + fields, "single character"},
		"position 0":          {"name: t\nfile: {type: delimited, header: false}\nfields:\n  code: {position: 0}\n  amount: {position: 2}\n", "1-based"},
		"typo key":            {head + "fields:\n  code: {colum: code}\n  amount: {column: amount}\n", "colum"},
		"no name":             {"file: {type: delimited, header: true}\n" + fields, `"name"`},
		"attribute a field":   {head + fields + "attributes:\n  count: {column: n}\n", `attributes.count: "count" is a test field's name`},
		"attribute check":     {head + fields + "attributes:\n  Region: {column: r}\n", "attributes.Region: must be lower case"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(c.body), "l.yaml", testCatalog())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err %v, want mention of %q", err, c.want)
			}
		})
	}
	// An attribute check is the catalog's: none checks only the layout's
	// own rules.
	cat := testCatalog()
	cat.CheckAttribute = nil
	if _, err := Parse([]byte(head+fields+"attributes:\n  Region: {column: r}\n"), "l.yaml", cat); err != nil {
		t.Fatal(err)
	}
}

// Code tables, blanks, scales, dates, lists, constants and defaults give
// the engine's text form.
func TestConversion(t *testing.T) {
	l := parse(t, `name: t
file: {type: delimited, header: true, delimiter: pipe}
fields:
  code: {column: CODE, values: {A: alpha, B: beta}, blank: none}
  amount: {column: amt, scale: 1000}
  when: {column: dt, date_format: YYYYMMDD}
  flag: {value: true}
  items: {column: items, separator: ;}
attributes:
  region: {column: reg, default: north}
`)
	rows, err := readAll(t, l, "code|AMT|dt|items|reg\nA|2.5|20200315|x;y|south\nb||20211231||\n|1||z|\n")
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"alpha", "2500", "2020-03-15", "Y", "x|y", "1"},
		{"beta", "", "2021-12-31", "Y", "", "1"}, // a code looked up in upper case too
		{"none", "1000", "", "Y", "z", "1"},      // a blank is not looked up
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows %q, want %q", rows, want)
	}
	if got := applyScale(300, 0.0001); got != 0.03 {
		t.Errorf("300 × 0.0001 = %v, want exactly 0.03", got)
	}
	if got := l.GoDateLayout("when"); got != "20060102" {
		t.Errorf("date layout %q", got)
	}
	m := l.Mappings()
	if len(m) != 5 || m[0].Column != "CODE" || m[1].Scale != 1000 || m[2].DateFormat != "YYYYMMDD" || *m[3].Constant != "Y" || m[4].Separator != ";" {
		t.Errorf("mappings %+v", m)
	}
	if !l.Maps("flag") || l.Maps("count") || !reflect.DeepEqual(l.FieldNames(), []string{"code", "amount", "when", "flag", "items"}) {
		t.Errorf("maps %v", l.FieldNames())
	}
	if got := l.AttributeSource("region"); got != "column reg" {
		t.Errorf("attribute source %q", got)
	}
}

// A fixed-width file: rows to skip, blank lines skipped, characters past a
// short line blank, attributes by characters with their defaults.
func TestFixedWidth(t *testing.T) {
	l := parse(t, `name: t
file: {type: fixed_width, skip_rows: 1}
fields:
  code: {start: 1, length: 2}
  amount: {start: 3, length: 5}
  count: {start: 8, length: 2}
attributes:
  region: {start: 10, length: 3, default: nth}
`)
	r, err := NewReader(strings.NewReader("HEADER LINE\nAA  100 3sth\n\nBB   20\n"), l)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	r.Accept = func(row *Row) error {
		got = append(got, fmt.Sprint(row.Fields, row.Attributes(), r.Line()))
		return nil
	}
	for r.Next() == nil {
	}
	want := []string{"[AA 100  N  3] map[region:sth] 2", "[BB 20  N  ] map[region:nth] 4"} // a mapped field left blank is blank, not its default
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	if st := r.Stats(); st != (ReadStats{Read: 2, Accepted: 2}) {
		t.Fatalf("stats %+v", st)
	}
	if got := l.AttributeSource("region"); got != "characters 10-12" {
		t.Errorf("attribute source %q", got)
	}
}

func TestMissingHeaderColumn(t *testing.T) {
	l := parse(t, "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: code}\n  amount: {column: amount}\nattributes:\n  region: {column: reg}\n")
	_, err := NewReader(strings.NewReader("code,x\n"), l)
	if err == nil || err.Error() != `test file header has no column "amount" (for amount), "reg" (for attribute region)` {
		t.Fatalf("err %v", err)
	}
}

// With AbsentColumns, a column the format names that the header lacks does
// not refuse the file: a field reads the column headed with its own name
// when there is one and nothing else the format reads takes it, else blank;
// an attribute reads blank. Absent says which, fields first.
func TestAbsentColumns(t *testing.T) {
	l := parse(t, "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: code}\n  amount: {column: amt}\n  when: {column: dt}\n  flag: {column: flag_q4}\nattributes:\n  region: {column: reg}\n")
	// amount's column amt is gone and a column headed Amount is there:
	// read. when's dt is gone and no column is headed when: blank. flag's
	// flag_q4 is gone and a free column headed flag is there: read. The
	// attribute region's reg is gone: blank.
	data := "code,Amount,flag,other\nA,12,Y,x\n"
	r, err := NewReaderWithOptions(strings.NewReader(data), l, ReaderOptions{AbsentColumns: true})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	r.Accept = func(row *Row) error {
		got = append(got, fmt.Sprint(row.Fields, row.Attributes()))
		return nil
	}
	for r.Next() == nil {
	}
	if want := []string{"[A 12  Y  1] map[region:]"}; !reflect.DeepEqual(got, want) {
		t.Errorf("rows %q, want %q", got, want)
	}
	want := []AbsentColumn{{Name: "amount", Heading: "amt", ReadFrom: "Amount"}, {Name: "when", Heading: "dt"},
		{Name: "flag", Heading: "flag_q4", ReadFrom: "flag"}, {Name: "region", Attribute: true, Heading: "reg"}}
	if !reflect.DeepEqual(r.Absent(), want) {
		t.Errorf("absent %+v, want %+v", r.Absent(), want)
	}
	// A column headed with the field's name that another field reads is
	// not taken: amount reads blank.
	l2 := parse(t, "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: amount}\n  amount: {column: amt}\n")
	r, err = NewReaderWithOptions(strings.NewReader("amount\nA\n"), l2, ReaderOptions{AbsentColumns: true})
	if err != nil {
		t.Fatal(err)
	}
	got = nil
	r.Accept = func(row *Row) error { got = append(got, fmt.Sprint(row.Fields)); return nil }
	for r.Next() == nil {
	}
	if want := []string{"[A   N  1]"}; !reflect.DeepEqual(got, want) {
		t.Errorf("rows %q, want %q", got, want)
	}
	if want := []AbsentColumn{{Name: "amount", Heading: "amt"}}; !reflect.DeepEqual(r.Absent(), want) {
		t.Errorf("absent %+v, want %+v", r.Absent(), want)
	}
	// Without the option the header's lack still refuses the file.
	if _, err := NewReader(strings.NewReader(data), l); err == nil || !strings.Contains(err.Error(), `no column "amt" (for amount)`) {
		t.Errorf("without AbsentColumns: %v", err)
	}
}

// A layout restricted from the whole format (Only) judges which column an
// absent field reads on the whole format: a column another field of the
// format reads is never taken, though the restricted layout leaves that
// field out. A field whose column is absent with nothing read in its place
// reads the format's value for a blank, which Absent gives.
func TestAbsentColumnsWholeLayout(t *testing.T) {
	l := parse(t, "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: amount}\n  amount: {column: amt}\n  count: {column: n, blank: 7}\n")
	data := "amount\nA\n"
	r, err := NewReaderWithOptions(strings.NewReader(data), l.Only("amount", "count"), ReaderOptions{AbsentColumns: true})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	r.Accept = func(row *Row) error { got = append(got, fmt.Sprint(row.Fields)); return nil }
	for r.Next() == nil {
	}
	if want := []string{"[   N  7]"}; !reflect.DeepEqual(got, want) {
		t.Errorf("rows %q, want %q", got, want)
	}
	want := []AbsentColumn{{Name: "amount", Heading: "amt"}, {Name: "count", Heading: "n", Blank: "7"}}
	if !reflect.DeepEqual(r.Absent(), want) {
		t.Errorf("absent %+v, want %+v", r.Absent(), want)
	}
	// ReadingFrom: the copy reads the column given, by heading, and its
	// mapping says so; the layout itself is unchanged.
	rf := l.ReadingFrom(map[string]string{"amount": "Amount"})
	if m := rf.Mappings(); m[1].Field != "amount" || m[1].Column != "Amount" || l.Mappings()[1].Column != "amt" {
		t.Errorf("reading from: %+v, the layout's %+v", m[1], l.Mappings()[1])
	}
	// An attribute too.
	la := parse(t, "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: code}\n  amount: {value: 1}\nattributes:\n  region: {column: REG_Q4}\n")
	if a := la.ReadingFrom(map[string]string{"region": "region"}).AttributeMappings(); len(a) != 1 || a[0].Column != "region" {
		t.Errorf("an attribute reading from: %+v", a)
	}
}

// An attribute whose column is absent reads the column headed with its own
// name, as a field does, when nothing the whole format reads takes it;
// else blank. A list field's entries have no own name: an absent entry
// reads blank.
func TestAbsentAttributeOwnName(t *testing.T) {
	l := parse(t, "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: code}\n  amount: {value: 1}\n  items: {columns: [i1, i2]}\nattributes:\n  region: {column: REG_Q4}\n  zone: {column: ZONE_Q4}\n")
	data := "code,region,zone,i1,items\nA,north,z,x,y\n"
	// zone's own-name column is free too; i2 is absent and items is the
	// list's name, not the entry's.
	l2 := parse(t, "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: zone}\n  amount: {value: 1}\n  items: {columns: [i1, i2]}\nattributes:\n  region: {column: REG_Q4}\n  zone: {column: ZONE_Q4}\n")
	for _, c := range []struct {
		l      *Layout
		attrs  string
		absent []AbsentColumn
	}{
		{l, "map[region:north zone:z]", []AbsentColumn{{Name: "items", Heading: "i2"},
			{Name: "region", Attribute: true, Heading: "REG_Q4", ReadFrom: "region"}, {Name: "zone", Attribute: true, Heading: "ZONE_Q4", ReadFrom: "zone"}}},
		// The field code reads the zone column: the attribute zone reads blank.
		{l2, "map[region:north zone:]", []AbsentColumn{{Name: "items", Heading: "i2"},
			{Name: "region", Attribute: true, Heading: "REG_Q4", ReadFrom: "region"}, {Name: "zone", Attribute: true, Heading: "ZONE_Q4"}}},
	} {
		r, err := NewReaderWithOptions(strings.NewReader(data), c.l, ReaderOptions{AbsentColumns: true})
		if err != nil {
			t.Fatal(err)
		}
		var got string
		r.Accept = func(row *Row) error { got = fmt.Sprint(row.Attributes()); return nil }
		for r.Next() == nil {
		}
		if got != c.attrs {
			t.Errorf("attributes %s, want %s", got, c.attrs)
		}
		if !reflect.DeepEqual(r.Absent(), c.absent) {
			t.Errorf("absent %+v, want %+v", r.Absent(), c.absent)
		}
	}
}

// A list field's entry whose column the file lacks reads the list's
// blank: value, and Absent says so.
func TestAbsentListEntryBlank(t *testing.T) {
	l := parse(t, "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: code}\n  amount: {value: 1}\n  items: {columns: [i1, i2], blank: \"7\"}\n")
	r, err := NewReaderWithOptions(strings.NewReader("code,i1\nA,5\n"), l, ReaderOptions{AbsentColumns: true})
	if err != nil {
		t.Fatal(err)
	}
	var got string
	r.Accept = func(row *Row) error { got = row.Fields[itemsF]; return nil }
	for r.Next() == nil {
	}
	if got != "5|7" {
		t.Errorf("items %q, want 5|7", got)
	}
	if want := []AbsentColumn{{Name: "items", Heading: "i2", Blank: "7"}}; !reflect.DeepEqual(r.Absent(), want) {
		t.Errorf("absent %+v, want %+v", r.Absent(), want)
	}
}

const badRows = `code,amount,when
A,1,2020-01-01
B,x,2020-01-01
C,1
D,1,2020-01-01
E"x,1,2020-01-01
`

// Rejections: a row that does not convert, a short row, one Accept refuses
// and a duplicate key are rejected with their line, row, reason, fields and
// raw values, and reading goes on; without Reject, one error lists every
// bad row.
func TestRejections(t *testing.T) {
	l := parse(t, "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: code, values: {A: a, B: b, C: c, D: d}}\n  amount: {column: amount}\n  when: {column: when}\n")
	open := func() *Reader {
		r, err := NewReader(strings.NewReader(badRows+"A,2,2020-01-01\n"), l)
		if err != nil {
			t.Fatal(err)
		}
		r.SetKey(codeF)
		r.Accept = func(row *Row) error {
			if row.Fields[codeF] == "d" {
				return FieldErr(errors.New("d: refused"), "code", "when")
			}
			if _, err := fmt.Sscan(row.Fields[amountF], new(float64)); err != nil {
				return FieldErr(fmt.Errorf("amount %q is not a number", row.Fields[amountF]), "amount")
			}
			return r.Unique()
		}
		return r
	}

	err := func() error {
		r := open()
		for {
			if err := r.Next(); err != nil {
				return err
			}
		}
	}()
	for _, want := range []string{"5 bad test rows (run with -reject-rows to skip them):\n", "test line 3: amount", "\ntest line 4: when: the row has 2 columns, expected column 3", "\ntest line 5: d: refused", "\ntest line 6: ", "\ntest line 7: duplicate code \"a\""} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("error %v, want %q", err, want)
		}
	}

	r := open()
	var got []Rejection
	r.Reject = func(rj Rejection) { got = append(got, rj) }
	n := 0
	for r.Next() == nil {
		n++
	}
	if n != 1 || len(got) != 5 {
		t.Fatalf("%d accepted, rejected %+v", n, got)
	}
	want := []Rejection{
		{Line: 3, Raw: []string{"B", "x", "2020-01-01"}, Reason: `amount "x" is not a number`, Fields: []string{"amount"}, Values: map[string]string{"amount": "x"}},
		{Line: 4, Raw: []string{"C", "1"}, Reason: "when: the row has 2 columns, expected column 3", Fields: []string{"when"}, Values: map[string]string{"when": ""}},
		{Line: 5, Raw: []string{"D", "1", "2020-01-01"}, Reason: "d: refused", Fields: []string{"code", "when"}, Values: map[string]string{"code": "D", "when": "2020-01-01"}},
		{Line: 7, Raw: []string{"A", "2", "2020-01-01"}, Reason: `duplicate code "a"`, Fields: []string{"code"}, Values: map[string]string{"code": "A"}},
	}
	// Line 6's bad quoting is a CSV error: the reason names no field.
	if got[3].Line != 6 || got[3].Fields != nil || got[3].Values != nil || !strings.Contains(got[3].Reason, "quote") {
		t.Errorf("bad quoting: %+v", got[3])
	}
	got = append(got[:3], got[4:]...)
	for i := range got {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("rejection %d: %+v, want %+v", i, got[i], want[i])
		}
	}
	if st := r.Stats(); st != (ReadStats{Read: 6, Accepted: 1, Rejected: 5}) {
		t.Errorf("stats %+v", st)
	}
}

// A copy's mappings change without changing the layout copied.
func TestCopy(t *testing.T) {
	l := parse(t, "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: code, values: {A: a}}\n  amount: {column: amount}\n")
	c := l.Copy()
	c.SetConstant("code", "fixed")
	c.SetBlank("amount", "0")
	if m := l.Mappings(); m[0].Constant != nil || m[0].Values == nil || m[1].Blank != nil {
		t.Fatalf("original changed: %+v", m)
	}
	rows, err := readAll(t, c, "code,amount\nA,\n")
	if err != nil || !reflect.DeepEqual(rows, [][]string{{"fixed", "0", "", "N", "", "1"}}) {
		t.Fatalf("rows %q, err %v", rows, err)
	}
}

func TestKindNames(t *testing.T) {
	for k, want := range map[Kind]string{Text: "text", Integer: "integer", Number: "number", Date: "date", Switch: "switch", List: "list"} {
		if k.String() != want {
			t.Errorf("%d is %q, want %q", k, k.String(), want)
		}
	}
}

// A layout file names its record; absent is in_force. ParseFor reads it
// against the catalog of that record.
func TestLayoutRecord(t *testing.T) {
	body := "name: x\nfile: {type: delimited, header: true}\nfields: {code: {column: c}, amount: {column: a}}\n"
	for _, rec := range []string{"", "record: in_force\n"} {
		if _, err := Parse([]byte(rec+body), "l.yaml", testCatalog()); err != nil {
			t.Errorf("%q: %v", rec, err)
		}
	}
	other := testCatalog()
	other.Record = "holdings"
	if _, err := Parse([]byte(body), "l.yaml", other); err == nil || !strings.Contains(err.Error(), "record is in_force, but the layout is read here for holdings records") {
		t.Errorf("an in-force layout read as holdings: %v", err)
	}
	l, err := ParseFor([]byte("record: holdings\n"+body), "l.yaml", testCatalog(), other)
	if err != nil || l.Catalog() != other {
		t.Fatalf("ParseFor: %v", err)
	}
	if _, err := ParseFor([]byte("record: flows\n"+body), "l.yaml", testCatalog(), other); err == nil || !strings.Contains(err.Error(), `record "flows" must be in_force or holdings`) {
		t.Errorf("an unknown record: %v", err)
	}
}

// Skip passes over rows, keeping their lines; Without leaves fields out as
// if the layout did not map them.
func TestSkipAndWithout(t *testing.T) {
	l := parse(t, "name: x\nfile: {type: delimited, header: true}\nfields: {code: {column: c}, amount: {column: a}, count: {column: n}}\n")
	r, err := NewReader(strings.NewReader("c,a,n\nA,1,5\nB,2,6\nC,3,7\n"), l.Without("count"))
	if err != nil {
		t.Fatal(err)
	}
	r.Skip = func(row []string) bool { return row[0] == "B" }
	var got []string
	r.Accept = func(row *Row) error {
		got = append(got, fmt.Sprintf("%d %s %s", r.Line(), row.Fields[codeF], row.Fields[countF]))
		return nil
	}
	var bad []Rejection
	r.Reject = func(rj Rejection) { bad = append(bad, rj) }
	for r.Next() != io.EOF {
	}
	if !reflect.DeepEqual(got, []string{"2 A 1", "4 C 1"}) || len(bad) != 0 || r.Stats().Read != 2 {
		t.Fatalf("read %q, rejected %+v, stats %+v", got, bad, r.Stats())
	}
	if !l.Maps("count") || l.Without("count").Maps("count") {
		t.Fatal("Without changed the layout, or kept the field")
	}
}

// Observe sees every row with fields, before Accept and whatever becomes of
// it: a field that fails to convert holds its value as read. It changes
// nothing Next returns.
func TestObserve(t *testing.T) {
	l := parse(t, "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: code, values: {A: a, B: b}}\n  amount: {column: amount, scale: 10}\n  when: {column: when}\nattributes:\n  region: {column: region, default: north}\n")
	data := "code,amount,when,region\nA,1,2020-01-01,south\n Z ,2,2020-01-01,\nB,x,2020-01-01,east\nB,3,2020-13-01,west\n\"B,4\n"
	r, err := NewReader(strings.NewReader(data), l)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	r.Observe = func(row *Row) {
		seen = append(seen, strings.Join(row.Fields[:whenF+1], " ")+" "+row.Attributes()["region"])
	}
	r.Reject = func(Rejection) {}
	accepted := 0
	for {
		if err := r.Next(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		accepted++
	}
	want := []string{"a 10 2020-01-01 south", "Z 20 2020-01-01 north", "b x 2020-01-01 east", "b 30 2020-13-01 west"}
	if !reflect.DeepEqual(seen, want) || accepted != 1 || r.Stats().Rejected != 4 {
		t.Errorf("seen %q, %d accepted, %+v", seen, accepted, r.Stats())
	}
}

// A whitespace-only line in a delimited file is skipped, as a blank
// fixed-width line is, and still counts as a line (SPEC_D1b).
func TestWhitespaceLine(t *testing.T) {
	l := parse(t, "name: t\nfile: {type: delimited, header: true}\nfields:\n  code: {column: code}\n  amount: {column: amount}\n  when: {column: when}\n")
	r, err := NewReader(strings.NewReader("code,amount,when\nA,1,2020-01-31\n   \nB,2,bad\n"), l)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	r.Accept = func(row *Row) error { codes = append(codes, row.Fields[codeF]); return nil }
	var rejected []int
	r.Reject = func(rj Rejection) { rejected = append(rejected, rj.Line) }
	for {
		if err := r.Next(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(codes, []string{"A"}) || !reflect.DeepEqual(rejected, []int{4}) {
		t.Errorf("accepted %q, rejected lines %v; want [A], [4]", codes, rejected)
	}
	if s := r.Stats(); s.Read != 2 {
		t.Errorf("read %d rows, want 2 (the whitespace-only line is not a row)", s.Read)
	}
}

// The file rules every delimited file shares: a delimiter as a word, a
// column by name or position.
func TestFileRules(t *testing.T) {
	for in, want := range map[string]rune{"tab": '\t', `\t`: '\t', "TAB": '\t', "comma": ',', "pipe": '|', ";": ';'} {
		if got, err := Delimiter(in); err != nil || got != want {
			t.Errorf("Delimiter(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "ab", `"`, "\n", "\r"} {
		if _, err := Delimiter(in); err == nil {
			t.Errorf("Delimiter(%q) passed", in)
		}
	}
	name, pos := " Rate ", 2
	if c, err := ColumnAt(&name, nil, true); err != nil || c.Heading != "Rate" {
		t.Errorf("by name: %+v, %v", c, err)
	}
	if c, err := ColumnAt(nil, &pos, false); err != nil || c.Index != 1 {
		t.Errorf("by position: %+v, %v", c, err)
	}
	for _, c := range []struct {
		column *string
		pos    *int
		header bool
		want   string
	}{{nil, nil, true, "exactly one"}, {&name, &pos, true, "exactly one"}, {&name, nil, false, "file.header: true"}} {
		if _, err := ColumnAt(c.column, c.pos, c.header); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("ColumnAt: %v, want %q", err, c.want)
		}
	}
}

// One column read by a field and by an attribute (UI01_6c): the layout
// loads, and each record gives both the same cell, the field's after its
// scale, the attribute's as the file writes it.
func TestColumnReadByFieldAndAttribute(t *testing.T) {
	l := parse(t, `name: t
file: {type: delimited, header: true}
fields:
  code: {column: code}
  amount: {column: amt, scale: 0.01}
attributes:
  amt_col: {column: amt, kind: number}
`)
	r, err := NewReader(strings.NewReader("code,amt\nA,4.5\nB,12\n"), l)
	if err != nil {
		t.Fatal(err)
	}
	var got [][2]string
	r.Accept = func(row *Row) error {
		a, _ := row.Attribute("amt_col")
		got = append(got, [2]string{row.Fields[1], a})
		return nil
	}
	for {
		if err := r.Next(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	want := [][2]string{{"0.045", "4.5"}, {"0.12", "12"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("field and attribute %q, want %q", got, want)
	}
}
