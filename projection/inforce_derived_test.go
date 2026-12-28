package projection

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// UI03 balances: a file format gives a field one value for every record
// (value:), rules by other in-force fields (a rule list) or a table keyed
// by them (from_table), in place of a column; each record reads its own.
func TestInforceDerivedFields(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("loans.csv", "plan_code,SEG,value\nA,east,100\nA,west,200\nB,east,300\nB,west,400\n")
	write("options.csv", "sex,value\nmale,B\nfemale,A\n")
	path := write("format.yaml", `name: derived
file: {type: delimited, header: true}
fields:
  id: {column: ID}
  plan_code: {column: PLAN}
  sex: {column: SEX}
  issue_age: {column: AGE}
  issue_date: {column: ISSUED}
  policy_count: {value: 1}
  premium_mode: {value: annual}
  face: [{plan: A, value: 1000}, {issue_age: [60, 120], value: 2500}, {value: 500}]
  loan_balance: {from_table: loans.csv, columns: {SEG: region}}
  db_option: {from_table: options.csv}
  pay_years: {value: 20}
attributes:
  region: {column: REGION}
`)
	l, err := LoadInforceLayout(path)
	if err != nil {
		t.Fatal(err)
	}
	csv := "ID,PLAN,SEX,AGE,ISSUED,REGION\n1,A,M,40,2020-01-01,west\n2,B,F,65,2020-01-01,east\n3,B,M,30,2020-01-01,west\n"
	mps, err := readAll(csv, l)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		face, loan float64
		db         string
	}{{1000, 200, "increasing"}, {2500, 300, "level"}, {500, 400, "increasing"}}
	if len(mps) != len(want) {
		t.Fatalf("%d records, want %d", len(mps), len(want))
	}
	for i, w := range want {
		mp := mps[i]
		if mp.Face != w.face || mp.Loans.Balance != w.loan || string(mp.UniversalLife.DBOption) != w.db || mp.PayYears != 20 {
			t.Errorf("record %s: face %v loan %v option %q pay years %v, want %v %v %q 20", mp.ID, mp.Face, mp.Loans.Balance, mp.UniversalLife.DBOption, mp.PayYears, w.face, w.loan, w.db)
		}
	}
	// The summary's view of the mapping: no constant, the rules or table.
	for _, m := range l.Mappings() {
		switch m.Field {
		case "face":
			if m.Constant != nil || len(m.Rules) != 3 {
				t.Errorf("face mapping %+v", m)
			}
		case "loan_balance":
			if m.Constant != nil || m.FromTable != "loans.csv" || m.TableColumns["SEG"] != "region" {
				t.Errorf("loan_balance mapping %+v", m)
			}
		}
	}

	// (db_option's A and B read as level and increasing.)

	// A record no rule matches, or a table has no row for, reads blank:
	// the field's blank meaning, as a blank cell.
	write("partial.yaml", strings.Replace(mustRead(t, path), "{value: 500}]", "{plan: C, value: 7}]", 1))
	write("loans.csv", "plan_code,SEG,value\nA,east,100\nB,east,300\nB,west,400\n")
	pl, err := LoadInforceLayout(filepath.Join(dir, "partial.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	mps, err = readAll(csv, pl)
	if err != nil {
		t.Fatal(err)
	}
	if mps[0].Loans.Balance != 0 || mps[2].Face != 0 {
		t.Errorf("no row, no rule: loan %v face %v, want 0 0", mps[0].Loans.Balance, mps[2].Face)
	}
	// A rule reading an attribute that is blank, with no default, is the
	// record's error.
	write("reads.yaml", strings.Replace(mustRead(t, path), "{value: 500}]", "{from_inforce: region}]", 1))
	rl, err := LoadInforceLayout(filepath.Join(dir, "reads.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readAll(csv, rl); err == nil || !strings.Contains(err.Error(), "fields.face") {
		t.Errorf("a rule's read that fails: %v", err)
	}

	// Rules on an attribute the format does not declare, a table that is
	// not there, and a list field given by rules are errors.
	for _, c := range []struct{ field, want string }{
		{`initial_face: [{tier: x, value: 1}, {value: 2}]`, "not an in-force field or an attribute"},
		{`initial_face: {from_table: nowhere.csv}`, "nowhere.csv"},
		{`initial_face: {from_table: loans.csv, column: FACE}`, "from_table takes only columns"},
		{`strategies: [{value: x}]`, "rules and from_table apply to"},
	} {
		text := strings.Replace(mustRead(t, path), "  pay_years: {value: 20}", "  "+c.field, 1)
		p := write("bad.yaml", text)
		bl, err := LoadInforceLayout(p)
		if err == nil {
			_, err = NewInforceReader(strings.NewReader(csv), bl)
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.field, err, c.want)
		}
	}
}

// readAll reads every record, with no product's checks.
func readAll(csv string, l *InforceLayout) ([]ModelPoint, error) {
	ir, err := NewInforceReader(strings.NewReader(csv), l)
	if err != nil {
		return nil, err
	}
	var mps []ModelPoint
	for {
		mp, err := ir.Next()
		if err == io.EOF {
			return mps, nil
		}
		if err != nil {
			return nil, err
		}
		mps = append(mps, mp)
	}
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A date the format gives by rules or a table (ACT-170) is read for each
// policy as a column's is; one that is not a date is the format's error.
func TestInforceDatesDerived(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "first.csv"), []byte("plan_code,value\nA,2026-07-01\nB,2027/01/01\n"), 0o644)
	const csv = "ID,PLAN,SEX,AGE,FACE\n1,A,F,60,0\n2,B,M,70,0\n"
	read := func(issue string) ([]ModelPoint, error) {
		l, err := ParseInforceLayout([]byte("name: dates\nfile: {type: delimited, header: true}\nfields:\n  id: {column: ID}\n  plan_code: {column: PLAN}\n  sex: {column: SEX}\n  issue_age: {column: AGE}\n  face: {column: FACE}\n  policy_count: {value: 1}\n  premium_mode: {value: annual}\n  pay_years: {value: 20}\n  issue_date: "+issue+"\n"), filepath.Join(dir, "f.yaml"))
		if err != nil {
			return nil, err
		}
		return readAll(csv, l)
	}
	for _, spec := range []string{"[{plan: A, value: 2026-07-01}, {value: 2027-01-01}]", "{from_table: first.csv}"} {
		mps, err := read(spec)
		if err != nil {
			t.Fatalf("%s: %v", spec, err)
		}
		if a, b := mps[0].IssueDate.Format("2006-01-02"), mps[1].IssueDate.Format("2006-01-02"); a != "2026-07-01" || b != "2027-01-01" {
			t.Errorf("%s: issue dates %s, %s", spec, a, b)
		}
	}
	if _, err := read("[{value: 7/1/2026}]"); err == nil || !strings.Contains(err.Error(), `fields.issue_date: date "7/1/2026" must be YYYY-MM-DD`) {
		t.Errorf("not a date: %v", err)
	}
}
