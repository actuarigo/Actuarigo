package assumptions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// from_table (UI03): a number or a list by policy year read per policy from
// a CSV keyed by in-force fields.

func pendingOf[T any](t *testing.T, csv string) (*Varying[T], string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "t.csv"), []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	return &Varying[T]{fromTable: &pendingTable{key: "k", file: rateTableFile{File: "t.csv"}}}, filepath.Join(dir, "basis.yaml")
}

func TestFromTableNumber(t *testing.T) {
	v, base := pendingOf[float64](t, "plan_code,sex,value\nA1,male,1.2\nA1,female,0.9\nB2,male,3\nB2,female,4\n")
	if err := v.loadTable(base); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		p    Policy
		want float64
	}{{Policy{PlanCode: "A1", Sex: Male}, 1.2}, {Policy{PlanCode: "A1", Sex: Female}, 0.9}, {Policy{PlanCode: "B2", Sex: Female}, 4}} {
		if got, err := v.For(c.p); err != nil || got != c.want {
			t.Errorf("%+v: %v %v, want %v", c.p, got, err, c.want)
		}
	}
	// No row: the key's blank meaning, T's zero for a key read without a
	// default (TB D10).
	if got, err := v.For(Policy{PlanCode: "Z9", Sex: Male}); err != nil || got != 0 {
		t.Errorf("a policy with no row: %v %v, want 0", got, err)
	}
	v.setBlank(1.5)
	if got, err := v.For(Policy{PlanCode: "Z9", Sex: Male}); err != nil || got != 1.5 {
		t.Errorf("a policy with no row: %v %v, want the blank meaning 1.5", got, err)
	}
}

func TestFromTableList(t *testing.T) {
	v, base := pendingOf[[]float64](t, "plan_code,policy_year,rate\nA1,1,1.5\nA1,2,1.25\nB2,1,2\n")
	if err := v.loadTable(base); err != nil {
		t.Fatal(err)
	}
	if got, err := v.For(Policy{PlanCode: "A1"}); err != nil || !slices.Equal(got, []float64{1.5, 1.25}) {
		t.Errorf("A1: %v %v", got, err)
	}
}

func TestFromTableErrors(t *testing.T) {
	for name, c := range map[string]struct{ csv, want string }{
		"no value column": {"plan_code,rate\nA1,1\n", "no value column"},
		"twice":           {"plan_code,value\nA1,1\nA1,2\n", "given twice"},
		"not a number":    {"plan_code,value\nA1,x\n", "value \"x\""},
	} {
		v, base := pendingOf[float64](t, c.csv)
		if err := v.loadTable(base); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	s, base := pendingOf[bool](t, "plan_code,value\nA1,1\n")
	if err := s.loadTable(base); err == nil || !strings.Contains(err.Error(), "takes a number, a text or a list") {
		t.Errorf("a yes/no key: %v", err)
	}
}

// A text key's table (UI03: a premium mode, a death benefit option): its
// value column as written, the same rows and messages as a number's.
func TestFromTableText(t *testing.T) {
	v, base := pendingOf[string](t, "plan_code,value\nA1,monthly\nB2, annual \n")
	if err := v.loadTable(base); err != nil {
		t.Fatal(err)
	}
	for plan, want := range map[string]string{"A1": "monthly", "B2": "annual"} {
		if got, err := v.For(Policy{PlanCode: plan}); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", plan, got, err, want)
		}
	}
	if got, err := v.For(Policy{PlanCode: "Z9"}); err != nil || got != "" { // no row: the blank meaning (TB D10)
		t.Errorf("no row: %q %v", got, err)
	}
	d, base := pendingOf[string](t, "plan_code,value\nA1,x\nA1,y\n")
	if err := d.loadTable(base); err == nil || !strings.Contains(err.Error(), "given twice") {
		t.Errorf("twice: %v", err)
	}
}

// Through a basis file: mortality.scalar from a table beside it.
func TestFromTableInBasis(t *testing.T) {
	p := writeBasis(t, strings.Replace(validYAML, "scalar: 1.00", "scalar: {from_table: scal.csv}", 1))
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "scal.csv"), []byte("sex,value\nmale,1.1\nfemale,0.8\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := b.MortalityScalar.For(Policy{Sex: Female, IssueAge: 40}); err != nil || got != 0.8 {
		t.Errorf("female scalar %v %v, want 0.8", got, err)
	}
}

// A block's number leaf from a table (UI03): the crediting floor by plan.
func TestFromTableBlockLeaf(t *testing.T) {
	p := fdaWithLeaves(t, fixtureFloor, "floor: {from_table: floors.csv}")
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "floors.csv"), []byte("plan_code,value\nA,0.01\nB,0.015\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	for plan, want := range map[string]float64{"A": 0.01, "B": 0.015} {
		c, err := b.AccountValue.Crediting.For(Policy{PlanCode: plan})
		if err != nil || c.Floor != want || c.Stub.Rate != 0.0425 {
			t.Errorf("%s: floor %v %v, want %v and the rest as the file gives", plan, c.Floor, err, want)
		}
	}
	// No row: the floor as left out of the block, the rest as the file
	// gives (TB D10), and the table tallied for the run log.
	if c, err := b.AccountValue.Crediting.For(Policy{PlanCode: "Z"}); err != nil || c.Floor != 0 || c.Stub.Rate != 0.0425 {
		t.Errorf("a plan with no row: floor %v %v, want 0", c.Floor, err)
	}
	m := AttributeUsesOf(b).TableMisses()
	if m == nil || !m.Add(Policy{PlanCode: "Z"}, "z1") || len(m.Notes()) != 1 || !strings.Contains(m.Notes()[0], "floors.csv: 1 record has no row (plan_code Z)") {
		t.Errorf("leaf table misses: %v", m.Notes())
	}
}

// A block's list by policy year from a table, and from a column (UI03): the
// post-level ART rates by sex.
func TestFromTableBlockVectorLeaf(t *testing.T) {
	plt := "post_level_term:\n  art_premium_per_1000: {start_age: 40, rates: {from_table: art.csv}}\n  shock_lapse_per_jump_ratio: 0.03\n  shock_lapse_max: 0.9\n  deterioration_effectiveness: 1.0\n"
	p := writeBasis(t, validYAML+plt)
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "art.csv"), []byte("sex,policy_year,rate\nmale,1,5\nmale,2,6\nfemale,1,4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	for sex, want := range map[Sex][]float64{Male: {5, 6}, Female: {4}} {
		art, err := b.PostLevelTerm.ARTPer1000.For(Policy{Sex: sex, IssueAge: 30})
		if err != nil || !slices.Equal(art.Rates, want) || art.StartAge != 40 {
			t.Errorf("%v: %+v %v, want rates %v from 40", sex, art, err, want)
		}
	}
	col := strings.Replace(plt, "{from_table: art.csv}", "{from_inforce: art_rate, default: 2}", 1)
	b, err = LoadBasis(writeBasis(t, validYAML+col))
	if err != nil {
		t.Fatal(err)
	}
	if art, err := b.PostLevelTerm.ARTPer1000.For(Policy{Sex: Male, Attrs: map[string]string{"art_rate": "7"}}); err != nil || !slices.Equal(art.Rates, []float64{7}) {
		t.Errorf("from a column: %+v %v", art, err)
	}
}

// A value type built from a list (FromList: the declared rate by policy
// year) reads a policy_year, rate table (UI03).
func TestFromTableFromList(t *testing.T) {
	v, base := pendingOf[yearRatesFile](t, "plan_code,policy_year,rate\nA1,1,0.03\nA1,2,0.025\n")
	if err := v.loadTable(base); err != nil {
		t.Fatal(err)
	}
	got, err := v.For(Policy{PlanCode: "A1"})
	if err != nil || !slices.Equal(got.byYear, []float64{0.03, 0.025}) {
		t.Errorf("A1: %+v %v", got, err)
	}
}

// A record a table has no row for runs at the key's blank meaning (TB
// D10): what the same record resolves to with the key left out of the
// file, for a key with a loader default (mortality.scalar: 1) and a list
// read without one (commissions' trail: none).
func TestFromTableMissIsKeyLeftOut(t *testing.T) {
	trail := "  trail_pct_of_premium_by_policy_year: [0.05, 0.02]\n"
	tabled := strings.Replace(strings.Replace(validYAML, "scalar: 1.00", "scalar: {from_table: scal.csv}", 1), trail, "  trail_pct_of_premium_by_policy_year: {from_table: trail.csv}\n", 1)
	p := writeBasis(t, tabled)
	dir := filepath.Dir(p)
	for name, csv := range map[string]string{"scal.csv": "sex,value\nmale,1.1\n", "trail.csv": "sex,policy_year,rate\nmale,1,0.05\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(csv), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	withTable, err := LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	leftOut, err := LoadBasis(writeBasis(t, strings.Replace(strings.Replace(validYAML, "  scalar: 1.00\n", "", 1), trail, "", 1)))
	if err != nil {
		t.Fatal(err)
	}
	female := Policy{Sex: Female, IssueAge: 40}
	a, err := withTable.For(female)
	if err != nil {
		t.Fatal(err)
	}
	b, err := leftOut.For(female)
	if err != nil {
		t.Fatal(err)
	}
	if a.Mortality.Scalar != b.Mortality.Scalar || a.Mortality.Scalar != 1 {
		t.Errorf("mortality scalar with no row %v, left out %v", a.Mortality.Scalar, b.Mortality.Scalar)
	}
	if !slices.Equal(a.CommissionTrail, b.CommissionTrail) || len(a.CommissionTrail) != 0 {
		t.Errorf("trail with no row %v, left out %v", a.CommissionTrail, b.CommissionTrail)
	}
	male, err := withTable.For(Policy{Sex: Male, IssueAge: 40})
	if err != nil || male.Mortality.Scalar != 1.1 || !slices.Equal(male.CommissionTrail, []float64{0.05}) {
		t.Errorf("a record with a row: %v %v %v", male.Mortality.Scalar, male.CommissionTrail, err)
	}
	if notes := AttributeUsesOf(withTable).TableMisses(); notes == nil {
		t.Error("the tables are not tallied")
	}
}
