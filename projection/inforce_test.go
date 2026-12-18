package projection

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func standardLayout(t testing.TB) *InforceLayout {
	t.Helper()
	l, err := LoadInforceLayout("../testdata/inforce/actuarigo_standard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func readFile(t *testing.T, product, layoutPath, dataPath string) []ModelPoint {
	t.Helper()
	l, err := LoadInforceLayout(layoutPath)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(dataPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	mps, err := ReadInforce(f, l, product)
	if err != nil {
		t.Fatal(err)
	}
	return mps
}

// The fixed-width admin example holds the same policies as the standard CSV,
// coded differently; both layouts must produce identical model points.
func TestTwoLayoutsSamePolicies(t *testing.T) {
	a := readFile(t, ProductPreneed, "../testdata/inforce/actuarigo_standard.yaml", "../testdata/modelpoints.csv")
	b := readFile(t, ProductPreneed, "../testdata/inforce/admin_fixed_width_example.yaml", "../testdata/admin_extract_example.txt")
	if len(a) != 29 || len(b) != 29 {
		t.Fatalf("read %d and %d records, want 29", len(a), len(b))
	}
	for _, m := range a {
		if m.UWClass != assumptions.Standard || m.Smoker != assumptions.Nonsmoker || m.Cohort != "test" {
			t.Fatalf("%s: class %q, smoker %q, cohort %q; want standard, nonsmoker, test", m.ID, m.UWClass, m.Smoker, m.Cohort)
		}
	}
	for i := range a {
		// The standard layout's attributes (the old return of premium and
		// grading columns, SPEC_L2) are not in the fixed-width extract.
		a[i].Attrs = nil
		if !reflect.DeepEqual(a[i], b[i]) {
			t.Fatalf("record %d differs:\n  csv:   %+v\n  fixed: %+v", i, a[i], b[i])
		}
	}
}

// ropLayout is the standard layout mapping the return of premium and
// grading fields by their names, for term (preneed and whole life take
// their death benefit limit from the inputs: SPEC_L2).
func ropLayout(t *testing.T) *InforceLayout {
	t.Helper()
	body, err := os.ReadFile("../testdata/inforce/actuarigo_standard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	extra := "  rop:           {column: rop}\n  rop_years:     {column: rop_years}\n  rop_interest:  {column: rop_interest}\n" +
		"  graded:        {column: graded}\n  graded_pcts:   {column: graded_pcts, separator: \"|\"}\n"
	l, err := LoadInforceLayout(writeTemp(t, "rop.yaml", string(body)+extra))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func writeTemp(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

const minimalFields = `
fields:
  id:            {position: 1}
  sex:           {position: 2, values: {"1": M, "2": F}}
  issue_age:     {position: 3}
  issue_date:    {position: 4, date_format: YYYYMMDD}
  face:          {position: 5, scale: 1000}
  policy_count:  {value: 1}
  premium_mode:  {value: single}
  pay_years:     {value: 1}
  modal_premium: {position: 6}
`

func TestPositionalPipeFileWithConstantsAndDefaults(t *testing.T) {
	layout := writeTemp(t, "l.yaml", "name: pipe test\nfile: {type: delimited, delimiter: pipe, header: false, skip_rows: 1}\n"+minimalFields)
	data := "# extract run 2026-02-01\nP1|1|55|20200315|2.5|1800\nP2|2|70|20251201|1|900\n"
	l, err := LoadInforceLayout(layout)
	if err != nil {
		t.Fatal(err)
	}
	mps, err := ReadInforce(strings.NewReader(data), l, ProductPreneed)
	if err != nil {
		t.Fatal(err)
	}
	m := mps[0]
	if m.ID != "P1" || m.Sex != 0 || m.IssueAge != 55 || m.IssueDate.Format(yamlx.DateLayout) != "2020-03-15" ||
		m.Face != 2500 || m.PolicyCount != 1 || m.PremiumMode != Single || m.ModalPremium != 1800 {
		t.Fatalf("record 1 %+v", m)
	}
	// Optional fields not in the layout take their defaults.
	if m.PlanCode != "" || m.FaceGrowth != 0 || m.Traditional.ROP || m.Traditional.Graded || m.UWClass != "" || m.Smoker != "" || m.Cohort != "" {
		t.Fatalf("defaults not applied: %+v", m)
	}
	if mps[1].Sex != 1 {
		t.Fatal("sex code 2 should map to F")
	}
}

func TestReaderErrorsNameLineAndField(t *testing.T) {
	layout := writeTemp(t, "l.yaml", "name: t\nfile: {type: delimited, header: false}\n"+minimalFields)
	l, _ := LoadInforceLayout(layout)
	cases := map[string]struct{ data, want string }{
		"bad code":     {"P1|3|55|20200315|1|900\n", "sex: \"3\" is not in its values table"},
		"bad date":     {"P1|1|55|2020-03-15|1|900\n", "issue_date"},
		"bad number":   {"P1|1|55|20200315|abc|900\n", "face"},
		"short row":    {"P1|1|55\n", "expected column"},
		"duplicate id": {"P1|1|55|20200315|1|900\nP1|1|56|20200315|1|900\n", "duplicate id"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			data := strings.ReplaceAll(c.data, "|", ",")
			_, err := ReadInforce(strings.NewReader(data), l, ProductPreneed)
			if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "line ") {
				t.Fatalf("err %v, want line number and %q", err, c.want)
			}
		})
	}
}

func TestClassSmokerCohortFields(t *testing.T) {
	fields := minimalFields + "  uw_class: {position: 7, values: {P: preferred, SP: super preferred, S: standard}}\n" +
		"  smoker:   {position: 8, values: {Y: smoker, N: nonsmoker}}\n  cohort:   {position: 9}\n"
	l, err := LoadInforceLayout(writeTemp(t, "l.yaml", "name: t\nfile: {type: delimited, header: false}\n"+fields))
	if err != nil {
		t.Fatal(err)
	}
	mps, err := ReadInforce(strings.NewReader("P1,1,55,20200315,1,900,SP,N,2020\nP2,1,55,20200315,1,900,,,\n"), l, ProductPreneed)
	if err != nil {
		t.Fatal(err)
	}
	if m := mps[0]; m.UWClass != assumptions.SuperPreferred || m.Smoker != assumptions.Nonsmoker || m.Cohort != "2020" {
		t.Fatalf("record 1: %+v", m)
	}
	if m := mps[1]; m.UWClass != "" || m.Smoker != "" || m.Cohort != "" {
		t.Fatalf("blank fields should stay blank: %+v", m)
	}
	for data, want := range map[string]string{
		"P1,1,55,20200315,1,900,X,N,\n": "uw_class",
		"P1,1,55,20200315,1,900,P,Q,\n": "smoker",
	} {
		if _, err := ReadInforce(strings.NewReader(data), l, ProductPreneed); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err %v, want mention of %q", err, want)
		}
	}
	// Without a values table the engine names are read directly.
	l, err = LoadInforceLayout(writeTemp(t, "l.yaml", "name: t\nfile: {type: delimited, header: false}\n"+minimalFields+
		"  uw_class: {position: 7}\n  smoker: {position: 8}\n"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = ReadInforce(strings.NewReader("P1,1,55,20200315,1,900,Standard Plus,smoker\nP2,1,55,20200315,1,900,bogus,smoker\n"), l, ProductPreneed)
	if err == nil || !strings.Contains(err.Error(), "line 2") || !strings.Contains(err.Error(), `uw_class "bogus" must be`) {
		t.Fatalf("err %v, want an underwriting class error on line 2", err)
	}
}

// An in-force record with uw_class residual reads as standard, and a keyed
// table's standard block (the SOA's residual standard) is read for it (a
// uw_class: standard rule matching it: assumptions TestResidualClass).
func TestResidualClassRecord(t *testing.T) {
	l, err := LoadInforceLayout(writeTemp(t, "l.yaml", "name: t\nfile: {type: delimited, header: false}\n"+minimalFields+
		"  uw_class: {position: 7}\n  smoker: {position: 8}\n"))
	if err != nil {
		t.Fatal(err)
	}
	mps, err := ReadInforce(strings.NewReader("P1,1,55,20200315,1,900,residual,NS\n"), l, ProductPreneed)
	if err != nil {
		t.Fatal(err)
	}
	if mps[0].UWClass != assumptions.Standard {
		t.Fatalf("uw_class %q, want standard", mps[0].UWClass)
	}
	tbl, err := assumptions.ReadSelectUltimateCSV("k.csv", strings.NewReader(
		"sex,smoker,uw_class,attained_age,rate\nM,NS,preferred,55,0.001\nM,NS,standard,55,0.002\n"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := tbl.For("", mps[0].TableKey())
	if err != nil || b.Qx(55, 1) != 0.002 {
		t.Fatalf("standard block: q %v, err %v", b, err)
	}
}

// A Y/N flag mapped through a values table is trimmed like a raw value: a
// table's engine value written with spaces still reads as the flag.
func TestFlagThroughValuesTable(t *testing.T) {
	fields := minimalFields + "  rop:       {position: 7, values: {\"1\": \" Y \", \"0\": \"N \"}}\n  rop_years: {position: 8}\n  rop_interest: {value: 0}\n  coverage_years: {value: 10}\n"
	l, err := LoadInforceLayout(writeTemp(t, "l.yaml", "name: t\nfile: {type: delimited, header: false}\n"+fields))
	if err != nil {
		t.Fatal(err)
	}
	mps, err := ReadInforce(strings.NewReader("P1,1,55,20200315,1,900,1,5\nP2,1,55,20200315,1,900,0,\n"), l, ProductTerm)
	if err != nil {
		t.Fatal(err)
	}
	if !mps[0].Traditional.ROP || mps[1].Traditional.ROP {
		t.Fatalf("rop = %v, %v; want true, false", mps[0].Traditional.ROP, mps[1].Traditional.ROP)
	}
}

// A column the format names that the file lacks (a format kept when
// another quarter's file is chosen) does not refuse the file. The field
// reads the column headed with its own name when nothing else the format
// reads takes it: a premium read from single_premium reads a file that
// heads it modal_premium. With no such column it reads blank, as an
// unmapped field does, and Absent lists it.
func TestAbsentHeaderColumn(t *testing.T) {
	raw, err := os.ReadFile("../testdata/inforce/actuarigo_standard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	l, err := ParseInforceLayout([]byte(strings.Replace(string(raw), "modal_premium: {column: modal_premium}", "modal_premium: {column: single_premium}", 1)), "kept.yaml")
	if err != nil {
		t.Fatal(err)
	}
	head := "id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,%s,uw_class,smoker\n"
	row := "P1,WL,M,45,2020-01-01,10000,1,annual,20,250,standard,nonsmoker\n"
	read := func(premium string) ([]ModelPoint, []AbsentColumn) {
		t.Helper()
		ir, err := NewInforceReader(strings.NewReader(fmt.Sprintf(head, premium)+row), l)
		if err != nil {
			t.Fatal(err)
		}
		if err := ir.SetProduct(ProductWholeLife); err != nil {
			t.Fatal(err)
		}
		var mps []ModelPoint
		for {
			mp, err := ir.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			mps = append(mps, mp)
		}
		return mps, ir.Absent()
	}
	// The field's own name heads a column nothing else reads: read.
	mps, absent := read("modal_premium")
	if len(mps) != 1 || mps[0].ModalPremium != 250 {
		t.Errorf("premium from the column headed modal_premium: %+v", mps)
	}
	if !slices.Contains(absent, AbsentColumn{Name: "modal_premium", Heading: "single_premium", ReadFrom: "modal_premium"}) {
		t.Errorf("absent %+v", absent)
	}
	// No column by either name: blank, and listed.
	mps, absent = read("prem_q1")
	if len(mps) != 1 || mps[0].ModalPremium != 0 {
		t.Errorf("premium with no column: %+v", mps)
	}
	if !slices.Contains(absent, AbsentColumn{Name: "modal_premium", Heading: "single_premium"}) {
		t.Errorf("absent %+v", absent)
	}
}

func TestLayoutValidation(t *testing.T) {
	head := "name: t\nfile: {type: delimited, header: true}\n"
	cases := map[string]struct{ body, want string }{
		"unknown field":      {head + "fields:\n  id: {column: id}\n  color: {column: c}\n", `unknown field "color"`},
		"two sources":        {head + strings.Replace(minimalFields, "{position: 1}", "{position: 1, column: id}", 1), "exactly one"},
		"position no header": {"name: t\nfile: {type: delimited, header: false}\n" + strings.Replace(minimalFields, "{position: 1}", "{column: id}", 1), "header: true"},
		"start in csv":       {head + strings.Replace(minimalFields, "{position: 1}", "{start: 1, length: 4}", 1), "fixed_width"},
		"scale on text":      {head + strings.Replace(minimalFields, "{position: 1}", "{position: 1, scale: 2}", 1), "numeric"},
		"bad date format":    {head + strings.Replace(minimalFields, "YYYYMMDD", "YYYY-QQ-DD", 1), "date_format"},
		"bad type":           {"name: t\nfile: {type: excel}\n" + minimalFields, "delimited or fixed_width"},
		"fixed no length":    {"name: t\nfile: {type: fixed_width}\n" + strings.Replace(minimalFields, "{position: 1}", "{start: 1}", 1), "start and length"},
		"typo key":           {head + strings.Replace(minimalFields, "{position: 1}", "{postion: 1}", 1), "postion"},
		"no name":            {"file: {type: delimited, header: false}\n" + minimalFields, `"name"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := LoadInforceLayout(writeTemp(t, "l.yaml", c.body))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err %v, want mention of %q", err, c.want)
			}
		})
	}
}

// badRowsLayout is the standard layout plus account_value, so a preneed
// record can set a field its product does not take.
func badRowsLayout(t *testing.T) *InforceLayout {
	t.Helper()
	body, err := os.ReadFile("../testdata/inforce/actuarigo_standard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	l, err := LoadInforceLayout(writeTemp(t, "layout.yaml", string(body)+"  account_value:   {column: account_value}\n"))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// Three bad rows among good ones: a short row (line 3), a bad date (line 5)
// and a field the product does not take (line 7).
const badRowsFile = `id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort,account_value
G1,A1,M,50,2026-01-01,1000,0,1,single,1,750,N,,,N,,,,,,,
SHORT,A1,M,50
G2,A1,F,50,2026-01-01,1000,0,2,single,1,690,N,,,N,,,,,,,
BADDATE,A1,F,50,2026-13-45,1000,0,1,single,1,690,N,,,N,,,,,,,
G3,B2,M,60,2025-01-01,2000,0,1,annual,10,120,N,,,N,,,,,,,
PRODUCT,B2,M,60,2025-01-01,2000,0,1,annual,10,120,N,,,N,,,,,,,500
G4,B2,F,60,2025-01-01,2000,0,3,annual,10,110,N,,,N,,,,,,,
`

func TestInforceRejectRows(t *testing.T) {
	l := badRowsLayout(t)

	// Without Reject: one error naming every bad line (A7 item 4).
	_, err := ReadInforce(strings.NewReader(badRowsFile), l, ProductPreneed)
	for _, want := range []string{"3 bad in-force rows", "\nin-force line 3: ", "the row has 4 columns", "\nin-force line 5: ", "\nin-force line 7: "} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("error %v, want %q", err, want)
		}
	}

	// With Reject: every bad row is reported and the good ones load.
	ir, err := NewInforceReader(strings.NewReader(badRowsFile), l)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.SetProduct(ProductPreneed); err != nil {
		t.Fatal(err)
	}
	type rejected struct {
		line   int
		first  string
		reason string
	}
	var got []rejected
	ir.Reject = func(r Rejection) {
		got = append(got, rejected{r.Line, r.Raw[0], r.Reason})
	}
	var ids []string
	for {
		mp, err := ir.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, mp.ID)
	}
	if want := []string{"G1", "G2", "G3", "G4"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("loaded %v, want %v", ids, want)
	}
	if len(got) != 3 {
		t.Fatalf("rejected %+v, want 3 rows", got)
	}
	for i, w := range []struct {
		line   int
		first  string
		reason string
	}{{3, "SHORT", "the row has 4 columns"}, {5, "BADDATE", "issue_date"}, {7, "PRODUCT", "account_value"}} {
		if got[i].line != w.line || got[i].first != w.first || !strings.Contains(got[i].reason, w.reason) {
			t.Errorf("rejection %d: %+v, want line %d, row %s, reason mentioning %q", i, got[i], w.line, w.first, w.reason)
		}
	}
	if st := ir.Stats(); st != (ReadStats{Read: 7, Accepted: 4, Rejected: 3}) {
		t.Fatalf("stats %+v, want 7 read, 4 accepted, 3 rejected", st)
	}
}

// A duplicate id and a row with bad quoting are rejected too, and reading
// goes on after them; a fixed-width line is passed whole.
func TestInforceRejectQuotingAndDuplicates(t *testing.T) {
	l := badRowsLayout(t)
	body := strings.Join(strings.Split(badRowsFile, "\n")[:2], "\n") + "\n" +
		`Q"X,A1,M,50,2026-01-01,1000,0,1,single,1,750,N,,,N,,,,,,,` + "\n" +
		"G1,A1,M,50,2026-01-01,1000,0,1,single,1,750,N,,,N,,,,,,,\n" +
		"G9,A1,M,50,2026-01-01,1000,0,1,single,1,750,N,,,N,,,,,,,\n"
	ir, err := NewInforceReader(strings.NewReader(body), l)
	if err != nil {
		t.Fatal(err)
	}
	var lines []int
	var reasons []string
	ir.Reject = func(r Rejection) {
		lines, reasons = append(lines, r.Line), append(reasons, r.Reason)
	}
	var ids []string
	for {
		mp, err := ir.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, mp.ID)
	}
	if !reflect.DeepEqual(ids, []string{"G1", "G9"}) || !reflect.DeepEqual(lines, []int{3, 4}) ||
		!strings.Contains(reasons[0], "quote") || !strings.Contains(reasons[1], `duplicate id "G1"`) {
		t.Fatalf("ids %v, rejected lines %v (%q)", ids, lines, reasons)
	}

	fw, err := LoadInforceLayout(writeTemp(t, "fw.yaml", "name: t\nfile: {type: fixed_width}\n"+strings.NewReplacer(
		"{position: 1}", "{start: 1, length: 4}", "{position: 2,", "{start: 5, length: 1,", "{position: 3}", "{start: 6, length: 2}",
		"{position: 4,", "{start: 8, length: 8,", "{position: 5,", "{start: 16, length: 3,", "{position: 6}", "{start: 19, length: 4}").Replace(minimalFields)))
	if err != nil {
		t.Fatal(err)
	}
	ir, err = NewInforceReader(strings.NewReader("AAAA150202501010010750\nBBBB15020251301001075X\n\nCCCC250202501010010700\n"), fw)
	if err != nil {
		t.Fatal(err)
	}
	var raws [][]string
	lines = nil
	ir.Reject = func(r Rejection) { lines, raws = append(lines, r.Line), append(raws, r.Raw) }
	ids = nil
	for {
		mp, err := ir.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, mp.ID)
	}
	if !reflect.DeepEqual(ids, []string{"AAAA", "CCCC"}) || !reflect.DeepEqual(lines, []int{2}) ||
		!reflect.DeepEqual(raws, [][]string{{"BBBB15020251301001075X"}}) || ir.Stats() != (ReadStats{Read: 3, Accepted: 2, Rejected: 1}) {
		t.Fatalf("fixed width: ids %v, rejected lines %v rows %q, stats %+v", ids, lines, raws, ir.Stats())
	}
}

// TestInforceManyBadRows: an error lists the first MaxRowErrors bad rows,
// then counts the rest.
func TestInforceManyBadRows(t *testing.T) {
	l := badRowsLayout(t)
	lines := strings.SplitN(badRowsFile, "\n", 2)
	var b strings.Builder
	b.WriteString(lines[0] + "\n")
	for i := 0; i < MaxRowErrors+7; i++ {
		fmt.Fprintf(&b, "X%d,B1,M\n", i)
	}
	_, err := ReadInforce(strings.NewReader(b.String()), l, ProductPreneed)
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%d bad in-force rows", MaxRowErrors+7)) ||
		!strings.Contains(err.Error(), fmt.Sprintf("... and 7 more bad rows (%d in all)", MaxRowErrors+7)) ||
		strings.Count(err.Error(), "\nin-force line ") != MaxRowErrors {
		t.Fatalf("error %v", err)
	}
}

// ChoiceOf: every choice of a coded field reads as itself, without regard
// to case; the engine's aliases read as their choice; anything else, a
// blank or a field with no choices reads as none.
func TestChoiceOf(t *testing.T) {
	for name, choices := range fieldChoices() {
		for _, c := range choices {
			for _, v := range []string{c, strings.ToUpper(c), " " + c + " "} {
				if got, ok := ChoiceOf(name, v); !ok || got != c {
					t.Errorf("%s %q: %q %v", name, v, got, ok)
				}
			}
		}
	}
	for _, c := range []struct{ field, v, want string }{
		{"sex", "Male", "M"}, {"rider_life_sex", "female", "F"}, {"smoker", "NS", "nonsmoker"}, {"smoker", "S", "smoker"},
		{"uw_class", "standard+", "standard_plus"}, {"db_option", "level", "A"}, {"db_option", "increasing", "B"}, {"payment_timing", "arrears", "immediate"},
	} {
		if got, ok := ChoiceOf(c.field, c.v); !ok || got != c.want {
			t.Errorf("%s %q: %q %v, want %q", c.field, c.v, got, ok, c.want)
		}
	}
	for _, c := range [][2]string{{"sex", "X"}, {"dividend_option", "PAIDUP"}, {"sex", ""}, {"face", "100"}, {"nope", "M"}} {
		if got, ok := ChoiceOf(c[0], c[1]); ok {
			t.Errorf("%s %q reads as %q", c[0], c[1], got)
		}
	}
}

// The reserved block column (VB01_2c, decision D7): a record naming another
// block than its line's stops the load, rejecting rows or not; one naming
// the line's block loads as the file without the column.
func TestInforceBlockColumn(t *testing.T) {
	body, err := os.ReadFile("../testdata/inforce/actuarigo_standard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	l, err := LoadInforceLayout(writeTemp(t, "layout.yaml", string(body)+"  block:   {column: block}\n"))
	if err != nil {
		t.Fatal(err)
	}
	file := func(block2 string) string {
		return "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort,block\n" +
			"R11,A1,M,50,2026-01-01,1000,0,1,single,1,750,N,,,N,,,,,,,deal7\n" +
			"R12,A1,F,50,2026-01-01,1000,0,2,single,1,690,N,,,N,,,,,,," + block2 + "\n"
	}
	read := func(block2 string, reject bool) (int, error) {
		ir, err := NewInforceReader(strings.NewReader(file(block2)), l)
		if err != nil {
			t.Fatal(err)
		}
		if err := ir.SetProduct(ProductPreneed); err != nil {
			t.Fatal(err)
		}
		ir.SetBlock("deal7_wl", "deal7")
		if reject {
			ir.Reject = func(Rejection) {}
		}
		n := 0
		for {
			if _, err := ir.Next(); err == io.EOF {
				return n, nil
			} else if err != nil {
				return n, err
			}
			n++
		}
	}
	if n, err := read("deal7", false); err != nil || n != 2 {
		t.Fatalf("agreeing block: %d records, %v", n, err)
	}
	for _, reject := range []bool{false, true} {
		_, err := read("deal8", reject)
		want := "record R12 says block deal8 but line deal7_wl is in block deal7: a line is in one block; split the file into two lines"
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("reject=%v: error %v, want %q", reject, err, want)
		}
	}
}

// The class check's pass (ClassCounts) reads only the key columns, yet
// which column an absent field reads in its place is judged on the whole
// format, so it reads what the projection reads. The format reads the
// plan code from a column headed smoker and the smoker from old_smoker;
// the file has smoker and no old_smoker: the smoker column stays the plan
// code's, and the smoker reads blank in both passes.
func TestClassCountsAbsentColumnAsProjected(t *testing.T) {
	raw := "name: x\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  id: {column: id}\n  plan_code: {column: smoker}\n  smoker: {column: old_smoker}\n" +
		"  sex: {column: sex}\n  issue_age: {column: issue_age}\n  issue_date: {column: issue_date}\n  face: {column: face}\n  policy_count: {value: 1}\n" +
		"  premium_mode: {value: annual}\n  pay_years: {value: 10}\n  modal_premium: {value: 100}\n"
	l, err := ParseInforceLayout([]byte(raw), "x.yaml")
	if err != nil {
		t.Fatal(err)
	}
	data := "id,sex,issue_age,issue_date,face,smoker\nP1,M,45,2020-01-01,10000,nonsmoker\n"
	counts, ok, err := ClassCounts(strings.NewReader(data), l, "wl", nil)
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	want := assumptions.TableKey{Sex: assumptions.Male}
	if len(counts) != 1 || counts[want] != 1 {
		t.Errorf("the class check's keys %v, want smoker blank: %v", counts, want)
	}
	mps, err := ReadInforce(strings.NewReader(data), l, ProductWholeLife)
	if err != nil {
		t.Fatal(err)
	}
	if len(mps) != 1 || mps[0].PlanCode != "nonsmoker" || mps[0].Smoker != "" {
		t.Errorf("the projection reads plan %q, smoker %q", mps[0].PlanCode, mps[0].Smoker)
	}
}

// A sales plan's cells file is the plan's own, never a file chosen for a
// format kept from another: a column its layout names that the cells lack
// still refuses it, as before the in-force files' absent-column rule.
func TestCellsRefuseAbsentColumn(t *testing.T) {
	l := standardLayout(t)
	_, err := ReadCells(strings.NewReader("plan_code,issue_age,face,premium_mode,pay_years,modal_premium,weight\nWL,40,10000,annual,20,250,1\n"), l, ProductWholeLife, nil)
	if err == nil || !strings.Contains(err.Error(), `no column "sex"`) {
		t.Errorf("a cells file without the sex column: %v", err)
	}
}
