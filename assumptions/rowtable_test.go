package assumptions

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// A rule's own table (TB2a, D13): {plan: X, from_table: f.csv} reads the
// table for the records the rule matches; a miss runs at the key's blank;
// the pending guard and the declared indexes apply; a rule list without
// from_table loads as before.

// decodeVarying decodes YAML text into a Varying.
func decodeVarying[T any](t *testing.T, text string) Varying[T] {
	t.Helper()
	var v Varying[T]
	if err := yaml.Unmarshal([]byte(text), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func writeTable(t *testing.T, name, csv string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "basis.yaml")
}

func TestRuleTableNumber(t *testing.T) {
	base := writeTable(t, "ul20.csv", "sex,value\nmale,1.2\n")
	v := decodeVarying[float64](t, "- {plan: UL10, value: 0.9}\n- {plan: UL20, from_table: ul20.csv}\n- {value: 1.0}\n")
	if errs := PendingTables(&v); len(errs) != 1 || !strings.Contains(errs[0].Error(), "rule 2: the table ul20.csv was not read") {
		t.Fatalf("pending before the read: %v", errs)
	}
	if err := v.loadTable(base); err != nil {
		t.Fatal(err)
	}
	if errs := PendingTables(&v); len(errs) != 0 {
		t.Fatal(errs)
	}
	for _, c := range []struct {
		p    Policy
		want float64
	}{
		{Policy{PlanCode: "UL10", Sex: Male}, 0.9},
		{Policy{PlanCode: "UL20", Sex: Male}, 1.2},   // the table's row
		{Policy{PlanCode: "UL20", Sex: Female}, 0},   // no row: the key's blank (none given: 0), not the next rule
		{Policy{PlanCode: "UL30", Sex: Female}, 1.0}, // any other plan
	} {
		if got, err := v.For(c.p); err != nil || got != c.want {
			t.Errorf("%+v: %v %v, want %v", c.p, got, err, c.want)
		}
	}
	v.setBlank(1.5)
	if got, _ := v.For(Policy{PlanCode: "UL20", Sex: Female}); got != 1.5 {
		t.Errorf("no row with a blank meaning: %v, want 1.5", got)
	}
	// The miss is tallied, by the rule's table only.
	m := &TableMisses{tables: v.readTables()}
	m.tally = make([]*tableMiss, len(m.tables))
	for i := range m.tally {
		m.tally[i] = &tableMiss{counts: map[string]int{}, ids: map[string][]string{}}
	}
	m.Add(Policy{PlanCode: "UL20", Sex: Female}, "a")
	m.Add(Policy{PlanCode: "UL30", Sex: Female}, "b")
	m.Add(Policy{PlanCode: "UL20", Sex: Male}, "c")
	if notes := m.Notes(); len(notes) != 1 || !strings.Contains(notes[0], "ul20.csv") || !strings.Contains(notes[0], "1 record") {
		t.Errorf("notes %v", notes)
	}
}

// A rule reading a table gives the same values as the rules it stands for.
func TestRuleTableSameAsValues(t *testing.T) {
	base := writeTable(t, "ul20.csv", "sex,policy_year,rate\nmale,1,0.06\nmale,2,0.04\nfemale,1,0.05\nfemale,2,0.03\n")
	tabled := decodeVarying[[]float64](t, "- {plan: UL10, value: [0.1]}\n- {plan: UL20, from_table: ul20.csv}\n- {value: [0.02]}\n")
	if err := tabled.loadTable(base); err != nil {
		t.Fatal(err)
	}
	typed := decodeVarying[[]float64](t, "- {plan: UL10, value: [0.1]}\n- {plan: UL20, sex: male, value: [0.06, 0.04]}\n- {plan: UL20, sex: female, value: [0.05, 0.03]}\n- {value: [0.02]}\n")
	for _, p := range []Policy{{PlanCode: "UL10", Sex: Male}, {PlanCode: "UL20", Sex: Male}, {PlanCode: "UL20", Sex: Female}, {PlanCode: "UL99", Sex: Female}} {
		a, err1 := tabled.For(p)
		b, err2 := typed.For(p)
		if err1 != nil || err2 != nil || !slices.Equal(a, b) {
			t.Errorf("%+v: table %v (%v), values %v (%v)", p, a, err1, b, err2)
		}
	}
}

// between and the declared indexes reach a rule's table; holdings take no
// rule table; a rule's table with a value is an error.
func TestRuleTableOptions(t *testing.T) {
	base := writeTable(t, "age.csv", "attained_age,rate\n40,0.07\n48,0.05\n")
	v := decodeVarying[[]float64](t, "- {plan: A, from_table: age.csv, between: interpolate}\n- {value: [0]}\n")
	v.declareIndexes(yearIndexes)
	if err := v.loadTable(base); err != nil {
		t.Fatal(err)
	}
	if got := listAt(t, v, Policy{PlanCode: "A", IssueAge: 44}, 1); got < 0.0599 || got > 0.0601 {
		t.Errorf("interpolated %v, want 0.06", got)
	}
	cal := decodeVarying[[]float64](t, "- {plan: A, from_table: cal.csv}\n")
	base2 := writeTable(t, "cal.csv", "calendar_year,rate\n2026,0.1\n")
	cal.declareIndexes(yearIndexes)
	if err := cal.loadTable(base2); err == nil {
		t.Error("a calendar-year table on a key declaring policy year and attained age only loaded")
	}
	var bad Varying[float64]
	if err := yaml.Unmarshal([]byte("- {plan: A, from_table: t.csv, value: 1}\n"), &bad); err == nil || !strings.Contains(err.Error(), "from_table alone") {
		t.Errorf("value beside from_table: %v", err)
	}
	h := Varying[float64]{holdings: true}
	if err := yaml.Unmarshal([]byte("- {rating: A, from_table: t.csv}\n"), &h); err == nil || !strings.Contains(err.Error(), "for the whole key") {
		t.Errorf("a holding rule's table: %v", err)
	}
}

// A rule list without from_table decodes exactly as before, between still
// an attribute condition without one (D6).
func TestRuleListWithoutTableUnchanged(t *testing.T) {
	v := decodeVarying[float64](t, "- {plan: A, value: 1}\n- {between: x, value: 2}\n- {value: 3}\n")
	if v.hasRowTable() || len(v.rules) != 3 || !reflect.DeepEqual(v.rules[1].when.attrs, map[string][]string{"between": {"x"}}) {
		t.Errorf("rules %+v", v.rules)
	}
}

// In a basis: a rule's table is read through the loader's own walk.
func TestRuleTableInBasis(t *testing.T) {
	p := writeBasis(t, strings.Replace(validYAML, "scalar: 1.00", "scalar:\n    - {sex: male, from_table: scal.csv}\n    - {value: 0.8}", 1))
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "scal.csv"), []byte("smoker,value\nnon_smoker,1.1\nsmoker,1.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		p    Policy
		want float64
	}{{Policy{Sex: Male, Smoker: Nonsmoker}, 1.1}, {Policy{Sex: Male, Smoker: Smoker}, 1.3}, {Policy{Sex: Female, IssueAge: 40}, 0.8}} {
		if got, err := b.MortalityScalar.For(c.p); err != nil || got != c.want {
			t.Errorf("%+v: %v %v, want %v", c.p, got, err, c.want)
		}
	}
}
