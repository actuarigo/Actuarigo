package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

// A class key reading a table for every holding is said as reading it in
// the class page's read-backs, not as left blank (TB4: TB D10, D14), with
// the values as the page holds them.
func TestClassTableWords(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "cml_assumptions.yaml")
	os.WriteFile(p, []byte("format_version: 3\ninvestment_expense: {from_table: tables/exp.csv}\ndefaults:\n  rate: {from_table: tables/cml_default.csv}\nprepayment:\n  cpr: {from_table: cpr.csv}\n"), 0o644)
	d := apiGetDoc(t, &Server{}, docAssetClass, p, "")
	c := &classContext{typ: assets.ClassCML}
	for _, x := range []struct{ got, want string }{
		{describeClassCredit(c, d.Values).Text, "lose principal at the net default rate in cml_default.csv a year; one with no row there loses none to defaults."},
		{describeClassExpenses(c, d.Values).Text, "Investment expenses are the rates in exp.csv a year of book value"},
		{describeClassPrepayments(c, d.Values).Text, "Loans prepay at the CPR in cpr.csv (a loan with no row there is held to maturity)"},
	} {
		if !strings.Contains(x.got, x.want) {
			t.Errorf("%q, want it to hold %q", x.got, x.want)
		}
	}
	if got := describeClassCredit(c, map[string]any{}).Text; !strings.Contains(got, "the net default rate is blank") {
		t.Errorf("blank: %q", got)
	}
}

// A rate table's read-back says what its rows step along, from its header
// (TB4: rateTableWords said "by policy year" for every table).
func TestRateTableIndexWords(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "a.yaml")
	os.WriteFile(filepath.Join(dir, "age_py.csv"), []byte("attained_age,policy_year,rate\n35,1,0.1\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "py.csv"), []byte("plan_code,policy_year,rate\nA,1,0.1\n"), 0o644)
	for file, want := range map[string]string{"age_py.csv": "by attained age and policy year", "py.csv": "by policy year", "gone.csv": "by policy year"} {
		if got := tableIndexWords(base, file); got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
}

// A treaty's YRT rate table is used by that treaty (TB4: its table page
// said "Not used by any product yet").
func TestTreatyTableUsers(t *testing.T) {
	td := copyTree(t)
	l := lineForm{Name: "preneed_re", Reinsurance: "reinsurance_preneed.yaml"}
	got := treatyTableUsers(l, td, filepath.Join(td, "yrt_rates_made_up.csv"), nil)
	if len(got) != 1 || got[0].Label != "YRT rates of yrt_xs_600" || got[0].Line != "preneed_re" {
		t.Errorf("users %+v", got)
	}
}
