package assumptions

import (
	"os"
	"strings"
	"testing"
)

// The life keys that were one value for the line vary by policy: by rule,
// or read from the in-force file (from_inforce), each resolved per policy;
// a plain number loads as before (the other tests). A whole-number year
// read from the in-force file must be whole.
func TestLifeKeysVaryByPolicy(t *testing.T) {
	body := dividendsYAML + `  first_dividend_year: [{plan: P2, value: 3}, {value: 1}]
  terminal_dividend_from_year: {from_inforce: td_from, default: 4}
  interest_adjustment:
    dividend_rate: 0.05
    scale_rate: [{sex: female, value: 0.04}, {value: 0.06}]
`
	path := writeParBasis(t, body)
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), "      rate: 10\n") {
		t.Fatalf("the fixture has no maintenance per policy: %v", err)
	}
	os.WriteFile(path, []byte(strings.Replace(string(raw), "      rate: 10\n", "      rate: 10\n      inflation: [{sex: female, value: 0.02}, {value: 0.03}]\n", 1)), 0o644)
	b, err := LoadBasis(path)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Female, IssueAge: 35, PlanCode: "P2", Attrs: map[string]string{"td_from": "7"}})
	if err != nil {
		t.Fatal(err)
	}
	if d := pb.Dividends; d.FirstDividendYear != 3 || d.TerminalFromYear != 7 || d.ScaleRate != 0.04 || pb.ExpenseItems[3].Inflation != 0.02 {
		t.Fatalf("female P2: first %d, terminal from %d, scale rate %v, inflation %v", d.FirstDividendYear, d.TerminalFromYear, d.ScaleRate, pb.ExpenseItems[3].Inflation)
	}
	pb, err = b.For(Policy{Sex: Male, IssueAge: 35, PlanCode: "P1"})
	if err != nil {
		t.Fatal(err)
	}
	if d := pb.Dividends; d.FirstDividendYear != 1 || d.TerminalFromYear != 4 || d.ScaleRate != 0.06 || pb.ExpenseItems[3].Inflation != 0.03 {
		t.Fatalf("male P1: first %d, terminal from %d, scale rate %v, inflation %v", d.FirstDividendYear, d.TerminalFromYear, d.ScaleRate, pb.ExpenseItems[3].Inflation)
	}
	if _, err := b.For(Policy{Sex: Male, IssueAge: 35, Attrs: map[string]string{"td_from": "2.5"}}); err == nil || !strings.Contains(err.Error(), "terminal_dividend_from_year = 2.5 must be a whole number") {
		t.Fatalf("a record's 2.5: %v", err)
	}
	if _, err := b.For(Policy{Sex: Male, IssueAge: 35, Attrs: map[string]string{"td_from": "0"}}); err == nil || !strings.Contains(err.Error(), "terminal_dividend_from_year = 0 must be at least 1") {
		t.Fatalf("a record's 0: %v", err)
	}
	for _, c := range []struct{ body, want string }{
		{dividendsYAML + "  first_dividend_year: 2.5\n", "dividends.first_dividend_year = 2.5 must be a whole number"},
		{dividendsYAML + "  first_dividend_year: [{plan: P2, value: 0}, {value: 1}]\n", "dividends.first_dividend_year = 0 must be at least 1"},
		{strings.Replace(bonusYAML, "    kind: super_compound\n", "    kind: super_compound\n    first_bonus_year: 1.5\n", 1), "dividends.bonus.first_bonus_year = 1.5 must be a whole number"},
		{strings.Replace(bonusYAML, "    from_year: 2\n", "    from_year: [{plan: P2, value: 0}, {value: 2}]\n", 1), "dividends.terminal_bonus.from_year = 0 must be at least 1"},
	} {
		path := writeParBasis(t, c.body)
		if strings.Contains(c.body, "reversionary_bonus") {
			path = writeBonusBasis(t, c.body)
		}
		if _, err := LoadBasis(path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: err %v, want %q", c.want, err, c.want)
		}
	}
	// The bonus' years resolve per policy too.
	bb, err := LoadBasis(writeBonusBasis(t, strings.Replace(bonusYAML, "    from_year: 2\n", "    from_year: [{plan: P2, value: 5}, {value: 2}]\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if pb, err := bb.For(Policy{Sex: Male, IssueAge: 35, PlanCode: "P2"}); err != nil || pb.Dividends.TerminalBonusFromYear != 5 || pb.Dividends.FirstDividendYear != 1 {
		t.Fatalf("bonus P2: %+v, %v", pb.Dividends, err)
	}
}
