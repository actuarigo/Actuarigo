package assumptions

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Rate tables (SPEC_E1c): lapse rates and partial withdrawal shares from a
// CSV in long format.

// writeTableBasis writes validYAML with its lapse block replaced by lapse
// (the YAML under lapse:) and the files beside it.
func writeTableBasis(t *testing.T, lapse string, files map[string]string, extra string) string {
	t.Helper()
	body := strings.Replace(validYAML, "lapse_by_policy_year: []\n", "lapse:\n"+lapse, 1) + extra
	p := writeBasis(t, body)
	for name, s := range files {
		if err := os.WriteFile(filepath.Join(filepath.Dir(p), name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

// tableFrom builds a rule list from a table's text, at lapse.rates_table.
func tableFrom(t *testing.T, csv string, columns map[string]string) (Varying[[]float64], error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "t.csv")
	if err := os.WriteFile(p, []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	return loadRateTable(p, &rateTableFile{File: "t.csv", Columns: columns}, "lapse.rates_table")
}

func rates(t *testing.T, v Varying[[]float64], p Policy) []float64 {
	t.Helper()
	got, err := v.For(p)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

const planTable = "plan_code,SEG,policy_year,rate\n" +
	"UL1,east,2,0.05\nUL1,east,1,0.06\n" +
	"UL1,west,1,0.07\nUL1,west,2,0.04\nUL1,west,3,0.03\n" +
	"UL2,east,1,0.01\n"

// The string and mapping forms load, the mapping's header resolved to its
// in-force name; the rates sort by policy year whatever the row order.
func TestRateTableForms(t *testing.T) {
	files := map[string]string{"lapse.csv": planTable}
	for name, lapse := range map[string]string{
		"string":  "  rates_table: lapse.csv\n",
		"mapping": "  rates_table:\n    file: lapse.csv\n    columns: {SEG: region}\n",
	} {
		b, err := LoadBasis(writeTableBasis(t, lapse, files, ""))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		attr := "seg"
		if name == "mapping" {
			attr = "region"
		}
		p := Policy{Sex: Male, IssueAge: 40, PlanCode: "UL1", Attrs: map[string]string{attr: "west"}}
		if got := rates(t, b.LapseByPolicyYear, p); !slices.Equal(got, []float64{0.07, 0.04, 0.03}) {
			t.Errorf("%s: west %v", name, got)
		}
		p.Attrs[attr] = "east"
		if got := rates(t, b.LapseByPolicyYear, p); !slices.Equal(got, []float64{0.06, 0.05}) {
			t.Errorf("%s: east %v", name, got)
		}
		uses := AttributeUsesOf(b).Uses
		if len(uses) != 1 || uses[0].Attribute != attr || uses[0].Column != "SEG" || uses[0].Table != "lapse.csv" || uses[0].Range {
			t.Errorf("%s: uses %+v", name, uses)
		}
		if got := AttributeUsesOf(b).BuiltinNames(); !slices.Equal(got, []string{"plan_code"}) {
			t.Errorf("%s: builtins %v", name, got)
		}
	}
}

// The table key's errors: both keys, a rule list under it, a mapping key
// it does not take, and a file that is not there.
func TestRateTableKeyErrors(t *testing.T) {
	files := map[string]string{"lapse.csv": planTable}
	for lapse, want := range map[string]string{
		"  rates_table: lapse.csv\n  rates_by_policy_year: [0.1]\n":  "give lapse.rates_by_policy_year or lapse.rates_table, not both",
		"  rates_table:\n    - {plan: A, value: lapse.csv}\n":        "no varies-by rules of its own",
		"  rates_table: {file: lapse.csv, scalar: 2}\n":              `unknown key "scalar"`,
		"  rates_table: {columns: {SEG: region}}\n":                  "give the table's CSV file",
		"  rates_table: missing.csv\n":                               "missing.csv",
		"  rates_table: {file: lapse.csv, columns: {NOPE: x}}\n":     "columns maps NOPE, which the table has no column for",
		"  rates_table: {file: lapse.csv, columns: {SEG: Region}}\n": `columns maps it to "Region"`,
	} {
		_, err := LoadBasis(writeTableBasis(t, lapse, files, ""))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", lapse, err, want)
		}
	}
}

func TestRateTableWithoutAxes(t *testing.T) {
	const csv = "plan_code,rate\nA,0.03\nB,0.07\n"
	direct, err := tableFrom(t, csv, nil)
	if err != nil {
		t.Fatal(err)
	}
	pick, base := pendingOf[[]float64](t, csv)
	if err := pick.loadTable(base); err != nil {
		t.Fatal(err)
	}
	for _, v := range []Varying[[]float64]{direct, *pick} {
		for plan, want := range map[string]float64{"A": 0.03, "B": 0.07} {
			got := rates(t, v, Policy{PlanCode: plan})
			if len(got) != 1 || got[0] != want {
				t.Errorf("plan %s has rates %v, want [%v] held through time", plan, got, want)
			}
		}
	}
	const constant = "# actuarigo table: 1\n# between rows: step\nplan_code,value\nA,0.03\n"
	num, base := pendingOf[float64](t, constant)
	if err := num.loadTable(base); err != nil {
		t.Fatal(err)
	}
	if got, err := num.For(Policy{PlanCode: "A"}); err != nil || got != 0.03 {
		t.Errorf("constant without any axes: got %v, %v", got, err)
	}
}

// The table file's errors each name the file, the line and the
// combination.
func TestRateTableFileErrors(t *testing.T) {
	for _, c := range []struct{ csv, want string }{
		{"plan_code,rate\nA,0.1\nA,0.2\n", "lapse.rates_table t.csv (plan_code A): given twice"},
		{"plan_code,policy_year\nA,1\n", "lapse.rates_table t.csv: no rate column"},
		{"plan_code,policy_year,rate\nA,1,0.1\nA,3,0.1\n", "lapse.rates_table t.csv (plan_code A): policy_year 2 is missing"},
		{"plan_code,policy_year,rate\nA,1,0.1\nA,1,0.2\n", "lapse.rates_table t.csv (plan_code A): policy_year 1 is given twice (lines 2 and 3)"},
		{"plan_code,policy_year,rate\nA,1,0.1\n,1,0.2\n", "lapse.rates_table t.csv line 3: column plan_code is blank"},
		{"plan_code,policy_year,rate\nA,1,1.2\n", "lapse.rates_table t.csv line 2 (plan_code A): rate 1.2 is outside [0, 1]"},
		{"plan_code,policy_year,rate\nA,1,NaN\n", "line 2 (plan_code A): rate \"NaN\" is not a finite number"},
		{"plan_code,policy_year,rate\nA,0,0.1\n", "policy_year \"0\" is not a policy year"},
		{"plan_code,policy_year,rate\nA,1\n", "line 2: want 3 cells"},
		{"Bad Header,policy_year,rate\nA,1,0.1\n", "column Bad Header is not a field of this product's in-force file. Map it under columns, or declare the column in the file format"},
		{"plan_code,PLAN,policy_year,rate\nA,A,1,0.1\n", "two columns name plan_code"},
		{"issue_age,policy_year,rate\nyoung,1,0.1\n", "column issue_age (issue_age) must hold whole numbers"},
		{"issue_age,policy_year,rate\n40.5,1,0.1\n", "is not a whole number of years"},
		{"sex,policy_year,rate\nX,1,0.1\n", "line 2: column sex:"},
		{"policy_year,rate\n", "need a header and at least one row"},
		// Within each text combination the number keys form a full grid.
		{"plan_code,issue_age,qnq,policy_year,rate\nA,0,0,1,0.1\nA,0,5,1,0.1\nA,40,0,1,0.1\n",
			"no rows for plan_code A, issue_age 40, qnq 5: the number columns must form a full grid"},
	} {
		_, err := tableFrom(t, c.csv, nil)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: got %v, want %q", c.csv, err, c.want)
		}
	}
	// A grid per text combination: B's bands need not be A's.
	if _, err := tableFrom(t, "plan_code,issue_age,qnq,policy_year,rate\nA,0,0,1,0.1\nA,0,5,1,0.1\nA,40,0,1,0.1\nA,40,5,1,0.1\nB,10,1,1,0.2\n", nil); err != nil {
		t.Errorf("full grid: %v", err)
	}
}

// Number keys apply "and up": a record at a band's lower edge, inside a
// band, above the last value; below the first there is no row.
func TestRateTableAndUp(t *testing.T) {
	v, err := tableFrom(t, "issue_age,qnq,policy_year,rate\n"+
		"46,0,1,0.20\n0,0,1,0.10\n66,0,1,0.30\n"+
		"46,2.5,1,0.21\n0,2.5,1,0.11\n66,2.5,1,0.31\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		age  int
		qnq  string
		want float64
	}{
		{0, "0", 0.10}, {45, "1", 0.10}, {46, "0", 0.20}, {65, "2.4", 0.20}, {66, "0", 0.30}, {99, "100", 0.31}, {46, "2.5", 0.21}, {10, "3", 0.11},
	} {
		got := rates(t, v, Policy{IssueAge: c.age, Attrs: map[string]string{"qnq": c.qnq}, Numbers: []string{"qnq"}})
		if !slices.Equal(got, []float64{c.want}) {
			t.Errorf("age %d qnq %s: got %v, want %v", c.age, c.qnq, got, c.want)
		}
	}
	// Below the first: no row, so the key's blank meaning (TB D10).
	if got, err := v.For(Policy{IssueAge: 30, Attrs: map[string]string{"qnq": "-1"}, Numbers: []string{"qnq"}}); err != nil || got != nil {
		t.Errorf("below the first: %v %v, want no rates", got, err)
	}
	if uses := v.attributeUses(); len(uses) != 1 || !uses[0].Range || uses[0].Attribute != "qnq" {
		t.Errorf("uses %+v", uses)
	}
}

// A table with no key columns is one value for every policy, the same
// rule list as the vector.
func TestRateTableOneCombination(t *testing.T) {
	v, err := tableFrom(t, "policy_year,rate\n2,0.05\n1,0.08\n3,0.02\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !v.IsFlat() || !slices.Equal(rates(t, v, Policy{}), []float64{0.08, 0.05, 0.02}) || len(v.Attributes()) != 0 {
		t.Errorf("one combination: %+v", v)
	}
}

// Partial withdrawals read a table on every product with the key.
func TestPartialWithdrawalTables(t *testing.T) {
	files := map[string]string{"pw.csv": "plan_code,policy_year,rate\nSP5,1,0\nSP5,2,0.1\n"}
	b, err := LoadBasis(writeTableBasis(t, "  rates_by_policy_year: []\n", files, accountValueYAML+"  contract:\n    partial_withdrawal_table: pw.csv\n"))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "SP5"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(pb.AccountValue.PartialWithdrawal, []float64{0, 0.1}) {
		t.Errorf("FDA %v", pb.AccountValue.PartialWithdrawal)
	}
	// No row: no withdrawals, the key left out (TB D10).
	if pb, err = b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "SP7"}); err != nil || len(pb.AccountValue.PartialWithdrawal) != 0 {
		t.Errorf("no row: %v %v", pb.AccountValue.PartialWithdrawal, err)
	}

	p := writeULBasis(t, strings.Replace(universalLifeYAML, "partial_withdrawal_by_policy_year: []", "partial_withdrawal_table: pw.csv", 1))
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "pw.csv"), []byte(files["pw.csv"]), 0o644); err != nil {
		t.Fatal(err)
	}
	ul, err := LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := rates(t, ul.UniversalLife.PartialWithdrawal, Policy{PlanCode: "SP5"}); !slices.Equal(got, []float64{0, 0.1}) {
		t.Errorf("UL %v", got)
	}
	both := writeULBasis(t, strings.Replace(universalLifeYAML, "partial_withdrawal_by_policy_year: []", "partial_withdrawal_by_policy_year: []\n  partial_withdrawal_table: pw.csv", 1))
	if err := os.WriteFile(filepath.Join(filepath.Dir(both), "pw.csv"), []byte(files["pw.csv"]), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadBasis(both); err == nil || !strings.Contains(err.Error(), "give universal_life.partial_withdrawal_by_policy_year or universal_life.partial_withdrawal_table, not both") {
		t.Errorf("both: %v", err)
	}
}

// A table keyed by plan code gives the rules the equivalent rule list
// does, in an order with the same first match.
func TestRateTableIsRuleList(t *testing.T) {
	v, err := tableFrom(t, "plan_code,policy_year,rate\nA,1,0.1\nA,2,0.2\nB,1,0.3\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.rules) != 2 || !slices.Equal(v.rules[0].when.plans, []string{"A"}) || !slices.Equal(v.rules[1].value, []float64{0.3}) {
		t.Errorf("rules %+v", v.rules)
	}
}

// One note per table for the records with no row (TB D10: information,
// they ran at the default): counts, up to five combinations.
func TestTableMisses(t *testing.T) {
	v, err := tableFrom(t, "plan_code,SEG,policy_year,rate\nUL1,east,1,0.1\n", map[string]string{"SEG": "issue_state"})
	if err != nil {
		t.Fatal(err)
	}
	b := &Basis{LapseByPolicyYear: v.Named("lapse.rates_by_policy_year")}
	m := AttributeUsesOf(b).TableMisses()
	if m == nil || m.Notes() != nil {
		t.Fatalf("misses %v", m)
	}
	rec := func(plan, state string) Policy {
		return Policy{PlanCode: plan, Attrs: map[string]string{"issue_state": state}}
	}
	if m.Add(rec("UL1", "east"), "1") {
		t.Error("a record with a row missed")
	}
	for i, id := range []string{"10023", "10087", "10102"} {
		if !m.Add(rec("UL99", "NV"), id) {
			t.Errorf("record %d not missed", i)
		}
	}
	want := "t.csv: 3 records have no row (plan_code UL99, issue_state NV); they ran at the default."
	if got := m.Notes(); len(got) != 1 || got[0] != want {
		t.Errorf("got  %q\nwant %s", got, want)
	}
	m.Add(rec("UL99", "NV"), "10200")
	for i := range 6 {
		m.Add(rec(fmt.Sprint("P", i), "CA"), fmt.Sprint(i))
	}
	got := strings.Join(m.Notes(), "\n")
	for _, s := range []string{"t.csv: 10 records have no row (", "plan_code UL99, issue_state NV: 4", "plan_code P0, issue_state CA: 1",
		"plan_code P3, issue_state CA: 1", "and 2 more combinations); they ran at the default."} {
		if !strings.Contains(got, s) {
			t.Errorf("got %v, want %q", got, s)
		}
	}
	if strings.Contains(got, "P4") {
		t.Errorf("more than five combinations listed: %v", got)
	}
	// One record: the singular.
	m = AttributeUsesOf(b).TableMisses()
	m.Add(rec("UL7", "NV"), "1")
	if got := m.Notes(); len(got) != 1 || got[0] != "t.csv: 1 record has no row (plan_code UL7, issue_state NV); it ran at the default." {
		t.Errorf("one record: %q", got)
	}
}

// The row limit is checked as the file is read.
func TestRateTableRowLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("policy_year,rate\n")
	for i := range yamlx.MaxRateTableRows + 2 {
		fmt.Fprintf(&b, "%d,0\n", i+1)
	}
	_, err := tableFrom(t, b.String(), nil)
	if err == nil || !strings.Contains(err.Error(), "is over the limit") {
		t.Errorf("got %v", err)
	}
}
