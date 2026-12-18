package assumptions

// SPEC_V10's loader changes: a list of designs, the fee's base and years,
// fee_pct's old name, and withdrawal_pct_table.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// glwbFile writes a basis over liability_assumptions_fia.yaml whose
// fixed_indexed_annuity.contract.glwb is glwb (indented under it), and
// extra files beside it; it returns the basis' path.
func glwbBasis(t *testing.T, glwb string, extra map[string]string) string {
	t.Helper()
	td, _ := filepath.Abs("../testdata")
	dir := t.TempDir()
	text := "extends: " + filepath.Join(td, "liability_assumptions_fia.yaml") + "\nfixed_indexed_annuity:\n  contract:\n    glwb:\n"
	for _, line := range strings.Split(strings.TrimRight(glwb, "\n"), "\n") {
		text += "      " + line + "\n"
	}
	for name, body := range extra {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "fia.yaml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

const glwbTerms = "withdrawal_pct_by_age: [{age: 65, value: 0.05}]\nutilization_by_age: [{age: 65, value: 1}]\n"

// A list of designs loads each by its name, none of them the one block;
// one block, as before, has no name and every policy holds it.
func TestLoadGLWBDesigns(t *testing.T) {
	b, err := loadFixture(t, glwbBasis(t, "- name: INC5\n  fee_pct: 0.01\n  "+strings.ReplaceAll(glwbTerms, "\n", "\n  ")+
		"\n- name: INC7\n  fee_pct: 0.015\n  fee_base: account_value\n  fee_years: 10\n  "+strings.ReplaceAll(glwbTerms, "\n", "\n  "), nil))
	if err != nil {
		t.Fatal(err)
	}
	c := &b.FixedIndexedAnnuity.ContractTerms
	if c.GLWB != nil || len(c.GLWBDesigns) != 2 || !c.HasGLWB() {
		t.Fatalf("designs %+v", c.GLWBDesigns)
	}
	five, seven := c.GLWBDesign("INC5"), c.GLWBDesign("INC7")
	if five == nil || seven == nil || c.GLWBDesign("INC9") != nil {
		t.Fatal("design by name")
	}
	if five.FeePct != 0.01 || five.FeeOnAV || five.FeeYears != 0 || seven.FeePct != 0.015 || !seven.FeeOnAV || seven.FeeYears != 10 {
		t.Fatalf("fees %+v %+v", five, seven)
	}
	b, err = loadFixture(t, glwbBasis(t, glwbTerms, nil))
	if err != nil {
		t.Fatal(err)
	}
	if g := b.FixedIndexedAnnuity.GLWB; g == nil || g.Name != "" || len(b.FixedIndexedAnnuity.GLWBDesigns) != 0 || g.FeeOnAV || g.FeeYears != 0 {
		t.Fatalf("one block %+v", g)
	}
}

// fee_pct_of_benefit_base is read as fee_pct, with a warning; both is an
// error. The loader reads it itself (a deprecated field), so the document,
// and the basis hash, are as written; actuarigo upgrade renames it.
func TestGLWBOldFeeName(t *testing.T) {
	b, err := loadFixture(t, glwbBasis(t, glwbTerms+"fee_pct_of_benefit_base: 0.0095\n", nil))
	if err != nil {
		t.Fatal(err)
	}
	if b.FixedIndexedAnnuity.GLWB.FeePct != 0.0095 {
		t.Fatalf("fee %v", b.FixedIndexedAnnuity.GLWB.FeePct)
	}
	if !slices.ContainsFunc(b.Warnings, func(w string) bool {
		return strings.Contains(w, "fixed_indexed_annuity.contract.glwb.fee_pct_of_benefit_base is deprecated: it is now fee_pct")
	}) {
		t.Errorf("warnings %q", b.Warnings)
	}
	_, err = loadFixture(t, glwbBasis(t, glwbTerms+"fee_pct_of_benefit_base: 0.0095\nfee_pct: 0.01\n", nil))
	if err == nil || !strings.Contains(err.Error(), "fee_pct_of_benefit_base is the deprecated name of fee_pct: give one of them") {
		t.Errorf("both: %v", err)
	}
	b, err = loadFixture(t, glwbBasis(t, "- name: A\n  fee_pct_of_benefit_base: 0.02\n  "+strings.ReplaceAll(glwbTerms, "\n", "\n  "), nil))
	if err != nil || b.FixedIndexedAnnuity.GLWBDesigns[0].FeePct != 0.02 ||
		!slices.ContainsFunc(b.Warnings, func(w string) bool { return strings.Contains(w, "glwb[0].fee_pct_of_benefit_base is deprecated") }) {
		t.Errorf("a design's: %v %q", err, b.Warnings)
	}
}

// The designs' and the new keys' errors.
func TestLoadGLWBDesignsRejected(t *testing.T) {
	const key = "fixed_indexed_annuity.contract.glwb"
	item := func(name string) string {
		return "- " + name + strings.ReplaceAll(glwbTerms, "\n", "\n  ") + "\n"
	}
	table := map[string]string{"wd.csv": "attained_age,years_waited,rate\n65,0,0.05\n65,1,0.06\n"}
	for _, c := range []struct {
		glwb  string
		extra map[string]string
		want  string
	}{
		{"name: A\n" + glwbTerms, nil, key + ".name: one glwb block is held by every policy and has no name"},
		{item("name: A\n  ") + item("name: A\n  "), nil, key + "[1]: name A is used twice"},
		{item("name: None\n  "), nil, key + `[0].name: "None" means no rider in glwb_rider`},
		{"[]", nil, key + ": give one block, or a list of at least one design"},
		{glwbTerms + "withdrawal_pct_table: wd.csv\n", table, key + ": give withdrawal_pct_by_age or withdrawal_pct_table, not both"},
		{glwbTerms + "fee_base: premium\n", nil, key + `.fee_base "premium" must be benefit_base or account_value`},
		{glwbTerms + "fee_years: 0\n", nil, key + ".fee_years = 0 must be at least 1"},
		{"withdrawal_pct_table: wd.csv\nutilization_by_age: [{age: 65, value: 1}]\n", map[string]string{"wd.csv": "age,0,2\n65,0.05,0.06\n"},
			"uses the old layout: give its rows as attained_age, years_waited and rate columns"},
		{"withdrawal_pct_table: wd.csv\nutilization_by_age: [{age: 65, value: 1}]\n", map[string]string{"wd.csv": "attained_age,years_waited,rate\n65,y0,0.05\n"},
			`years_waited "y0" is not a whole number`},
		{"withdrawal_pct_table: wd.csv\nutilization_by_age: [{age: 65, value: 1}]\n", map[string]string{"wd.csv": "attained_age,years_waited,rate\n65,0,1.5\n"}, `rate 1.5 is outside the table's bounds (from 0 to 1)`},
		{"withdrawal_pct_table: wd.csv\nutilization_by_age: [{age: 65, value: 1}]\n", map[string]string{"wd.csv": "attained_age,years_waited,rate\n65,0,0.05\n65,1,0.05\n67,0,0.05\n"}, "no row for attained_age 67, years_waited 1: the index columns must form a full grid"},
		{"withdrawal_pct_table: none.csv\nutilization_by_age: [{age: 65, value: 1}]\n", nil, "none.csv"},
	} {
		_, err := LoadBasis(glwbBasis(t, c.glwb, c.extra))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: err %v\nwant mention of %q", c.glwb, err, c.want)
		}
	}
}

// withdrawal_pct_table: by age at the first withdrawal (rows) and years
// waited (columns from the header's first), held flat outside both; keyed
// by sex, each policy reads its own block.
func TestGLWBWithdrawalTableRead(t *testing.T) {
	b, err := loadFixture(t, glwbBasis(t, "withdrawal_pct_table: wd.csv\nutilization_by_age: [{age: 65, value: 1}]\n",
		map[string]string{"wd.csv": "sex,attained_age,years_waited,rate\nF,65,2,0.040\nF,65,3,0.045\nF,65,4,0.050\nF,66,2,0.041\nF,66,3,0.046\nF,66,4,0.051\nM,65,2,0.050\nM,65,3,0.055\nM,65,4,0.060\nM,66,2,0.051\nM,66,3,0.056\nM,66,4,0.061\n"}))
	if err != nil {
		t.Fatal(err)
	}
	g := b.FixedIndexedAnnuity.GLWB
	if g.WithdrawalTable == nil || g.WithdrawalTable.Path != "wd.csv" {
		t.Fatalf("table %+v", g.WithdrawalTable)
	}
	pb, err := b.For(Policy{Sex: Female, IssueAge: 60})
	if err != nil {
		t.Fatal(err)
	}
	pg := pb.FixedIndexedAnnuity.GLWB
	for _, c := range []struct {
		age, waited int
		want        float64
	}{{65, 2, 0.040}, {65, 3, 0.045}, {66, 4, 0.051}, {66, 0, 0.041}, {70, 9, 0.051}, {60, 3, 0.045}} {
		if got := pg.Withdrawal(c.age, c.waited); got != c.want {
			t.Errorf("female at %d after %d years: %v, want %v", c.age, c.waited, got, c.want)
		}
	}
	pb, err = b.For(Policy{Sex: Male, IssueAge: 60})
	if err != nil || pb.FixedIndexedAnnuity.GLWB.Withdrawal(66, 3) != 0.056 {
		t.Fatalf("male: %v", err)
	}
	// Without the table, withdrawal_pct_by_age at the age, whatever the wait.
	b, err = loadFixture(t, glwbBasis(t, glwbTerms, nil))
	if err != nil {
		t.Fatal(err)
	}
	pb, _ = b.For(Policy{Sex: Male, IssueAge: 60})
	if w := pb.FixedIndexedAnnuity.GLWB.Withdrawal(66, 8); w != 0.05 {
		t.Fatalf("by age: %v", w)
	}
}
