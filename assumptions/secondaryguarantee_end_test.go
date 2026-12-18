package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// readEndGuarantee reads one guarantee (YAML text) with a table ends.csv
// holding table, as the GUI's read-back does.
func readEndGuarantee(t *testing.T, y, table string) (*SecondaryGuarantee, error) {
	t.Helper()
	dir := t.TempDir()
	if table != "" {
		if err := os.WriteFile(filepath.Join(dir, "ends.csv"), []byte(table), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return ReadSecondaryGuarantee([]byte(y), "universal_life.secondary_guarantees[0]", dir)
}

// A guarantee's end read per policy keeps the guarantee (it was dropped,
// walk finding 111); a policy whose read gives none or 0 has no guarantee
// (HasEnd false, EndMonth 0); a value that is not a whole number is an
// error naming the field and the source, never cut down.
func TestSecondaryGuaranteeEndPerPolicy(t *testing.T) {
	const kind = `{name: s, kind: specified_premium, specified_premium_annual: 1200, `
	male := func(age int, attrs map[string]string) Policy {
		return Policy{Sex: Male, IssueAge: age, PlanCode: "UL1", Attrs: attrs}
	}
	for _, c := range []struct {
		name, end, table string
		p                Policy
		want             int // the end month; 0 none
		hasEnd           bool
	}{
		{"column", `to_age: {from_inforce: sg_end}`, "", male(40, map[string]string{"sg_end": "92"}), 12 * 52, true},
		{"column blank", `to_age: {from_inforce: sg_end}`, "", male(40, map[string]string{"sg_end": ""}), 0, false},
		{"column zero", `to_age: {from_inforce: sg_end}`, "", male(40, map[string]string{"sg_end": "0"}), 0, false},
		{"column blank, default", `to_age: {from_inforce: sg_end, default: 90}`, "", male(40, map[string]string{"sg_end": ""}), 12 * 50, true},
		{"column, default 0", `to_age: {from_inforce: sg_end, default: 0}`, "", male(40, map[string]string{"sg_end": ""}), 0, false},
		{"table", `to_policy_year: {from_table: ends.csv}`, "sex,value\nM,25\n", male(40, nil), 12 * 25, true},
		{"table no row", `to_policy_year: {from_table: ends.csv}`, "sex,value\nF,25\n", male(40, nil), 0, false},
		{"table zero", `to_policy_year: {from_table: ends.csv}`, "sex,value\nM,0\n", male(40, nil), 0, false},
		{"rules", `to_age: [{sex: female, value: 90}, {sex: male, value: 85}]`, "", male(40, nil), 12 * 45, true},
		{"rules no match", `to_age: [{sex: female, value: 90}]`, "", male(40, nil), 0, false},
		{"rules zero", `to_age: [{sex: male, value: 0}, {value: 90}]`, "", male(40, nil), 0, false},
		{"rules blank value", `to_age: [{sex: male}, {value: 90}]`, "", male(40, nil), 0, false},
		{"typed", `to_age: 92`, "", male(40, nil), 12 * 52, true},
	} {
		g, err := readEndGuarantee(t, kind+c.end+`}`, c.table)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if g.Kind != SGSpecifiedPremium {
			t.Fatalf("%s: the guarantee was dropped (kind %q)", c.name, g.Kind)
		}
		pg, err := g.For(c.p)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if pg.HasEnd() != c.hasEnd || pg.EndMonth(c.p.IssueAge) != c.want {
			t.Errorf("%s: has end %v, end month %d; want %v, %d", c.name, pg.HasEnd(), pg.EndMonth(c.p.IssueAge), c.hasEnd, c.want)
		}
	}
}

// A To age or Policy years that is not a whole number is refused, whatever
// gives it, in the pages' words naming the field and the source, never an
// engine key: typed, a column's fallback, a rule or a table (at the load),
// an in-force cell (for its policy).
func TestSecondaryGuaranteeEndNotWhole(t *testing.T) {
	const kind = `{name: s, kind: specified_premium, specified_premium_annual: 1200, `
	noKeys := func(name, msg string) {
		for _, k := range []string{"to_age", "to_policy_year", "secondary_guarantees", "default", "from_inforce"} {
			if strings.Contains(msg, k) {
				t.Errorf("%s: the message names the key %s: %s", name, k, msg)
			}
		}
	}
	for _, c := range []struct{ name, end, table, want string }{
		{"typed", `to_age: 92.5`, "", "To age of secondary guarantee s: the value typed, 92.5, is not a whole number"},
		{"fallback", `to_age: {from_inforce: sg_end, default: 92.5}`, "", "To age of secondary guarantee s: the fallback, 92.5, is not a whole number"},
		{"fallback years", `to_policy_year: {from_inforce: sg_end, default: 25.5}`, "", "Policy years of secondary guarantee s: the fallback, 25.5, is not a whole number"},
		{"rule", `to_age: [{sex: male, value: 1.5}, {value: 90}]`, "", "To age of secondary guarantee s: a Varies by… rule gives 1.5, not a whole number"},
		{"table", `to_policy_year: {from_table: ends.csv}`, "sex,value\nM,25.5\n", "Policy years of secondary guarantee s: the table ends.csv gives 25.5, not a whole number"},
	} {
		_, err := readEndGuarantee(t, kind+c.end+`}`, c.table)
		if err == nil || err.Error() != c.want {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
			continue
		}
		noKeys(c.name, err.Error())
	}
	for key, words := range map[string]string{"to_age": "To age", "to_policy_year": "Policy years"} {
		g, err := readEndGuarantee(t, kind+key+`: {from_inforce: sg_end}}`, "")
		if err != nil {
			t.Fatal(err)
		}
		_, err = g.For(Policy{Sex: Male, IssueAge: 40, Attrs: map[string]string{"sg_end": "92.5"}})
		if want := words + " of secondary guarantee s: the in-force column sg_end gives 92.5, not a whole number"; err == nil || err.Error() != want {
			t.Errorf("a column's 92.5: %v, want %q", err, want)
			continue
		}
		noKeys("column "+key, err.Error())
	}
	// Another item's fallback that is not whole is refused as before.
	var f strategyFile
	if err := yaml.Unmarshal([]byte(`{name: S, method: cap, term_months: {from_inforce: t, default: 12.5}}`), &f); err == nil || !strings.Contains(err.Error(), "term_months: default 12.5 is not a whole number") {
		t.Errorf("a strategy's fallback 12.5: %v", err)
	}
}

// The run log's count of the records a guarantee's end read gives none:
// one note for the guarantee, counting blank cells, unmatched rules,
// missing rows and zeros, and no table note beside it.
func TestSecondaryGuaranteeEndLeftOutNote(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ends.csv"), []byte("sex,value\nF,25\n"), 0o644)
	u, err := ReadGuarantees([]byte(`secondary_guarantees:
  - {name: spec, kind: specified_premium, specified_premium_annual: 1200, to_age: {from_inforce: sg_end}}
  - {name: other, kind: specified_premium, specified_premium_annual: 1200, to_policy_year: {from_table: ends.csv}}
`), dir)
	if err != nil {
		t.Fatal(err)
	}
	m := AttributeUsesOf(u).TableMisses()
	for i, cell := range []string{"90", "", "0", "85"} {
		m.Add(Policy{Sex: Male, IssueAge: 40 + i, Attrs: map[string]string{"sg_end": cell}}, "P")
	}
	notes := m.Notes()
	want := []string{
		"To age of secondary guarantee spec: 2 records give none (a blank cell, no rule that matches, no table row, or 0): the guarantee does not cover them",
		"Policy years of secondary guarantee other: 4 records give none (a blank cell, no rule that matches, no table row, or 0): the guarantee does not cover them",
	}
	if strings.Join(notes, "\n") != strings.Join(want, "\n") {
		t.Errorf("notes:\n%s\nwant:\n%s", strings.Join(notes, "\n"), strings.Join(want, "\n"))
	}
}
