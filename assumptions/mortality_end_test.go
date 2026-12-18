package assumptions

import (
	"slices"
	"strings"
	"testing"
)

func endTable(t *testing.T, csv string) *SelectUltimateTable {
	t.Helper()
	tbl, err := ReadSelectUltimateCSV("end", strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

// A table's terminal rate of 1 survives the scalar, the additive and the
// improvement, and every age past the table's last has q = 1.
func TestMortalityEndOfTable(t *testing.T) {
	ult := endTable(t, "attained_age,rate\n118,0.4\n119,0.5\n120,1\n")
	m := ExperienceMortality{Table: ult, Scalar: 0.9, Additive: 0.0005,
		Improvement: MortalityImprovement{Type: Generational, Rate: 0.01, BaseYear: 2000}}
	for _, c := range []struct {
		issueAge, policyYear int
		want                 float64
	}{
		{118, 3, 1}, // the table's 1 at 120
		{118, 4, 1}, // past the table
		{118, 40, 1},
	} {
		if q := m.Qx(c.issueAge, c.policyYear, 2030, 2026).Q; q != c.want {
			t.Errorf("issue age %d year %d: q %v, want %v", c.issueAge, c.policyYear, q, c.want)
		}
	}
	if q := m.Qx(118, 2, 2030, 2026).Q; q >= 1 || q <= 0 {
		t.Errorf("age 119: q %v, want the adjusted 0.5", q)
	}
	// A last rate below 1: lives leave at the age after the table ends.
	short := endTable(t, "attained_age,rate\n124,0.8\n125,0.875\n")
	m = ExperienceMortality{Table: short, Scalar: 1}
	if q := m.Qx(124, 2, 2030, 2026).Q; q != 0.875 {
		t.Errorf("age 125: q %v, want the table's 0.875", q)
	}
	if q := m.Qx(124, 3, 2030, 2026).Q; q != 1 {
		t.Errorf("age 126: q %v, want 1 past the table", q)
	}
	// A select table ends at its last ultimate age.
	sel := endTable(t, "# actuarigo table: 1\n# past last column: continue_by_attained_age\nissue_age,policy_year,rate\n100,1,0.3\n100,2,0.4\n101,1,0.35\n101,2,0.6\n")
	if sel.LastAge() != 102 || !sel.Ended(100, 4) || sel.Ended(100, 3) {
		t.Errorf("select table: last age %d, ended at 103 %v, at 102 %v", sel.LastAge(), sel.Ended(100, 4), sel.Ended(100, 3))
	}
}

func TestLastAttainableAge(t *testing.T) {
	early := endTable(t, "attained_age,rate\n110,0.5\n111,1\n112,1\n113,1\n")
	if got := early.LastAttainableAge(110); got != 111 {
		t.Errorf("a rate of 1 at 111: last attainable age %d, want 111", got)
	}
	if got := early.LastAttainableAge(112); got != 112 {
		t.Errorf("issued at 112: last attainable age %d, want 112", got)
	}
	short := endTable(t, "attained_age,rate\n124,0.8\n125,0.875\n")
	if got := short.LastAttainableAge(124); got != 125 {
		t.Errorf("last attainable age %d, want the table's last age 125", got)
	}
	m := ExperienceMortality{Table: short, Scalar: 1.25}
	if got := m.LastAttainableAge(124); got != 124 {
		t.Errorf("a scalar taking q to 1 at 124: last attainable age %d, want 124", got)
	}
	if got := (ExperienceMortality{Table: short, Scalar: 0.9}).LastAttainableAge(124); got != 125 {
		t.Errorf("scalar 0.9: last attainable age %d, want 125", got)
	}
}

func TestScaledQ(t *testing.T) {
	if ScaledQ(1, 0.5) != 1 || ScaledQ(0.4, 0.5) != 0.2 || ScaledQ(0.8, 2) != 1 {
		t.Error("ScaledQ: want 1 kept, q × scalar within [0, 1]")
	}
}

// A secondary life's mortality on a rider ends with its table too.
func TestRiderDecrementEndsWithTable(t *testing.T) {
	r := &RiderRate{Table: endTable(t, "attained_age,rate\n119,0.5\n120,1\n"), Scalar: 0.9}
	if q := r.DecrementQ(119, 1); q != 0.45 {
		t.Errorf("age 119: q %v, want 0.45", q)
	}
	if r.DecrementQ(119, 2) != 1 || r.DecrementQ(119, 3) != 1 {
		t.Errorf("ages 120, 121: q %v, %v, want 1", r.DecrementQ(119, 2), r.DecrementQ(119, 3))
	}
	if (*RiderRate)(nil).DecrementQ(119, 1) != 0 {
		t.Error("no rate: want 0")
	}
}

// An issue age past an ultimate-only table's last age is an error in
// QxStrict (Qx keeps the last rate for an attained age past the end).
func TestQxStrictPastTableEnd(t *testing.T) {
	ult := endTable(t, "attained_age,rate\n118,0.4\n119,0.5\n120,1\n")
	if _, err := ult.QxStrict(ult.LastAge(), 1); err != nil {
		t.Errorf("last age: %v", err)
	}
	_, err := ult.QxStrict(ult.LastAge()+1, 1)
	if want := "issue age 121 is outside the table (issue ages 118 to 120)"; err == nil || err.Error() != want {
		t.Errorf("past the end: %v, want %q", err, want)
	}
	if q := ult.Qx(120, 3); q != 1 {
		t.Errorf("attained 122 in Qx: %v, want the last rate 1", q)
	}
}

// IssueAgeTablesFor resolves the same tables as IssueAgeTables on the
// policy's whole basis (For), for each product family's fixture: mortality,
// UL, ISWL and IUL COI tables, and the guarantees' with a COI table of
// their own.
func TestIssueAgeTablesFor(t *testing.T) {
	for _, c := range []struct {
		file string
		n    int
	}{{"liability_assumptions.yaml", 1}, {"liability_assumptions_ul.yaml", 2}, {"ulsg_shadow.yaml", 4},
		{"liability_assumptions_iswl.yaml", 2}, {"liability_assumptions_iul.yaml", 3}} {
		b, err := loadFixture(t, "../testdata/"+c.file)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []Policy{{Sex: Male, IssueAge: 40}, {Sex: Female, IssueAge: 55, Smoker: Smoker}} {
			pb, err := b.For(p)
			if err != nil {
				t.Fatal(err)
			}
			full, light := pb.IssueAgeTables(nil), b.IssueAgeTablesFor(p, nil)
			if len(full) != c.n || !slices.Equal(full, light) {
				t.Errorf("%s %v: %d tables from For, %d resolved alone, want %d and the same", c.file, p, len(full), len(light), c.n)
			}
		}
	}
}
