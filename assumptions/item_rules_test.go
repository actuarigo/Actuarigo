package assumptions

import (
	"strings"
	"testing"
)

// A commission's from and to years given per policy are read into their
// own places: a start year by rules no longer crashes the loader (it was
// written into the item's inflation), and an end year from the in-force
// file or by rules is the end year, never the start year (the expense
// item's places were used for the commission's, one field later).
func TestCommissionYearsPerPolicy(t *testing.T) {
	female, male := Policy{Sex: Female, IssueAge: 40, Attrs: map[string]string{"ty": "9"}}, Policy{Sex: Male, IssueAge: 40, Attrs: map[string]string{"ty": "9"}}
	for name, c := range map[string]struct {
		list, item   string
		wantF, wantM [2]int // from, to
	}{
		"commission from by rules": {"commissions", "{name: Agent, rate: 0.05, from_policy_year: [{sex: female, value: 2}, {value: 3}], to_policy_year: 6}", [2]int{2, 6}, [2]int{3, 6}},
		"commission to by rules":   {"commissions", "{name: Agent, rate: 0.05, from_policy_year: 1, to_policy_year: [{sex: female, value: 4}, {value: 5}]}", [2]int{1, 4}, [2]int{1, 5}},
		"commission to in-force":   {"commissions", "{name: Agent, rate: 0.05, from_policy_year: 2, to_policy_year: {from_inforce: ty, default: 7}}", [2]int{2, 9}, [2]int{2, 9}},
		"commission from in-force": {"commissions", "{name: Agent, rate: 0.05, from_policy_year: {from_inforce: ty}, to_policy_year: 12}", [2]int{9, 12}, [2]int{9, 12}},
		"expense to by rules":      {"expenses", "{name: Admin, rate: 10, from_policy_year: 2, to_policy_year: [{sex: female, value: 4}, {value: 5}]}", [2]int{2, 4}, [2]int{2, 5}},
		"expense from by rules":    {"expenses", "{name: Admin, rate: 10, from_policy_year: [{sex: female, value: 2}, {value: 3}], to_policy_year: 8}", [2]int{2, 8}, [2]int{3, 8}},
	} {
		t.Run(name, func(t *testing.T) {
			body := strings.Replace(validYAML, c.list+":\n  items:\n", c.list+":\n  items:\n    - "+c.item+"\n", 1)
			b, err := LoadBasis(writeBasis(t, body))
			if err != nil {
				t.Fatal(err)
			}
			items := b.CommissionItems
			if c.list == "expenses" {
				items = b.ExpenseItems
			}
			for _, w := range []struct {
				p    Policy
				want [2]int
			}{{female, c.wantF}, {male, c.wantM}} {
				got, err := items[0].For(w.p)
				if err != nil {
					t.Fatalf("%v: %v", w.p.Sex, err)
				}
				if got.From != w.want[0] || got.To != w.want[1] || got.Inflation != 0 {
					t.Errorf("%v: from %d to %d inflation %v, want from %d to %d, no inflation", w.p.Sex, got.From, got.To, got.Inflation, w.want[0], w.want[1])
				}
			}
		})
	}
}

// A rule with no value in a list item's number is that number's own blank
// for the policies it matches (owner, 2026-12-13): a commission's or an
// expense's end year runs for life, an income rider's fee for life; it is
// never a crash or "no rule matches". A rule giving the blank's own
// number is that number.
func TestItemBlankRule(t *testing.T) {
	female, male := Policy{Sex: Female, IssueAge: 40}, Policy{Sex: Male, IssueAge: 40}
	for name, item := range map[string]string{
		"no value":   "{name: Agent, rate: 0.05, from_policy_year: 2, to_policy_year: [{sex: female, value: 4}, {sex: male}]}",
		"null value": "{name: Agent, rate: 0.05, from_policy_year: 2, to_policy_year: [{sex: female, value: 4}, {value: null}]}",
		"catch-all":  "{name: Agent, rate: 0.05, from_policy_year: 2, to_policy_year: [{sex: female, value: 4}, {}]}",
	} {
		body := strings.Replace(validYAML, "commissions:\n  items:\n", "commissions:\n  items:\n    - "+item+"\n", 1)
		b, err := LoadBasis(writeBasis(t, body))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		f, err := b.CommissionItems[0].For(female)
		if err != nil || f.From != 2 || f.To != 4 {
			t.Errorf("%s, female: %+v %v", name, f, err)
		}
		m, err := b.CommissionItems[0].For(male)
		if err != nil || m.From != 2 || m.To != 0 {
			t.Errorf("%s, male: %+v %v, want from 2 for life (to 0)", name, m, err)
		}
	}
	// The start year's blank is from issue.
	body := strings.Replace(validYAML, "commissions:\n  items:\n", "commissions:\n  items:\n    - {name: Agent, rate: 0.05, from_policy_year: [{sex: female, value: 3}, {}], to_policy_year: 9}\n", 1)
	b, err := LoadBasis(writeBasis(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if m, err := b.CommissionItems[0].For(male); err != nil || m.From != 1 || m.To != 9 {
		t.Errorf("a blank start year: %+v %v, want from 1", m, err)
	}

	// The income rider's fee years: a blank rule is for life; a rule of
	// 7 is 7.
	g, err := loadFixture(t, glwbWith(t, []string{"      fee_pct: 0.0095\n", "      fee_pct: 0.0095\n      fee_years: [{sex: female, value: 7}, {}]\n"}, nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []struct {
		p    Policy
		want int
	}{{Policy{Sex: Female, IssueAge: 60, PlanCode: "A"}, 7}, {Policy{Sex: Male, IssueAge: 60, PlanCode: "A"}, 0}} {
		pb, err := g.For(w.p)
		if err != nil {
			t.Fatalf("%v: %v", w.p.Sex, err)
		}
		if got := pb.FixedIndexedAnnuity.GLWB.FeeYears; got != w.want {
			t.Errorf("%v: fee years %d, want %d (0: for life)", w.p.Sex, got, w.want)
		}
	}
}

// A rule whose value equals the number's blank is that number, never
// "left out" (owner, 2026-12-13): an income rider's roll-up multiplier
// given as rules of 1 is 1 for every policy, as the multiplier typed.
func TestItemRuleAtBlankIsTheNumber(t *testing.T) {
	const rollUp = "      roll_up: {rate: 0.07, type: simple, years: 10, until_first_withdrawal: true, from: issue}\n"
	typed, err := loadFixture(t, glwbWith(t, []string{rollUp, "      roll_up: {type: credited_interest_multiple, multiplier: 1, years: 10, until_first_withdrawal: true, from: issue}\n"}, nil))
	if err != nil {
		t.Fatal(err)
	}
	ruled, err := loadFixture(t, glwbWith(t, []string{rollUp, "      roll_up: {type: credited_interest_multiple, multiplier: [{sex: female, value: 1}, {value: 1}], years: 10, until_first_withdrawal: true, from: issue}\n"}, nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []Sex{Female, Male} {
		p := Policy{Sex: s, IssueAge: 60, PlanCode: "A"}
		w, err := typed.For(p)
		if err != nil {
			t.Fatal(err)
		}
		g, err := ruled.For(p)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := g.FixedIndexedAnnuity.GLWB.RollUp, w.FixedIndexedAnnuity.GLWB.RollUp; got != want || got.Multiplier != 1 {
			t.Errorf("%v: roll-up %+v, want %+v (multiplier 1)", s, got, want)
		}
	}
}

// A field's declared blank taken by a blank in-force cell or a rule with
// no value is not refused by the field's range check: a strategy's
// volatility read from a column with no default (blank: 0) loads, and each
// record's volatility is still checked; a typed 0 is still refused.
func TestBlankDefaultNotRefused(t *testing.T) {
	const old = "      cap_by_policy_year: [0.08, 0.07, 0.06]\n"
	pricing := func(v string) string {
		return old + "      renewal: {solve: cap, budget: specified, pricing: {volatility: " + v + ", risk_free: {tenor: 5y}}}\n"
	}
	for _, v := range []string{"{from_inforce: vol}", "[{sex: female, value: 0.2}, {}]"} {
		b, err := loadFixture(t, fiaWith(t, old, pricing(v), nil))
		if err != nil {
			t.Fatalf("%s: %v", v, err)
		}
		if _, err := b.For(Policy{Sex: Female, IssueAge: 60, PlanCode: "A", Attrs: map[string]string{"vol": "-0.1"}}); v[0] == '{' && (err == nil || !strings.Contains(err.Error(), "volatility")) {
			t.Errorf("%s: a record's volatility of -0.1: %v", v, err)
		}
	}
	if _, err := loadFixture(t, fiaWith(t, old, pricing("0"), nil)); err == nil || !strings.Contains(err.Error(), "volatility = 0 must be positive") {
		t.Errorf("a typed volatility of 0: %v", err)
	}
}

// A rule with no value is the key left out for its policies, wherever the
// key's blank is not the zero its type would decode to (owner, 2026-12-13,
// decision 3): a rider's commission and premium expense (the base's
// items), a claim incidence's scalar (1, the table as given), a renewal's
// limit (none).
func TestBlankRuleIsLeftOut(t *testing.T) {
	female, male := Policy{Sex: Female, IssueAge: 40}, Policy{Sex: Male, IssueAge: 40}
	b, err := LoadBasis(writeRiderBasis(t, `riders:
  - name: CI
    kind: accelerated_ci
    incidence:
      table: RIDERS/ci_incidence.csv
      scalar: [{sex: female, value: 0.8}, {sex: male}]
    commission_pct_of_premium: [{sex: female, value: 0.1}, {}]
    expense_pct_of_premium: [{sex: female, value: 0.02}, {sex: male}]
`))
	if err != nil {
		t.Fatal(err)
	}
	f, err := b.Rider("CI").For(female)
	if err != nil {
		t.Fatal(err)
	}
	if f.Commission == nil || *f.Commission != 0.1 || f.Expense == nil || *f.Expense != 0.02 || f.Incidence.Scalar != 0.8 {
		t.Errorf("female: commission %v expense %v scalar %v, want 0.1, 0.02, 0.8", f.Commission, f.Expense, f.Incidence.Scalar)
	}
	m, err := b.Rider("CI").For(male)
	if err != nil {
		t.Fatal(err)
	}
	if m.Commission != nil || m.Expense != nil || m.Incidence.Scalar != 1 {
		t.Errorf("male: commission %v expense %v scalar %v, want the base's items (nil) and 1", m.Commission, m.Expense, m.Incidence.Scalar)
	}
}
