package assumptions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadPremium(t *testing.T) {
	// No block: no premium module assumptions.
	b, err := LoadBasis(writeBasis(t, validYAML))
	if err != nil || b.Premium != nil {
		t.Fatalf("no block: %v, %+v", err, b.Premium)
	}
	pb, _ := b.For(Policy{Sex: Male, IssueAge: 50})
	if pb.Premium != nil {
		t.Fatalf("no block resolves to %+v", pb.Premium)
	}

	// A % of face premium, by policy year and varying by plan.
	b, err = LoadBasis(writeBasis(t, validYAML+`
premium:
  type: Fixed_Pct
  pct_of: face
  pct_by_policy_year:
    - {plan: A, value: [0.02, 0.01]}
    - {value: [0.03]}
`))
	if err != nil {
		t.Fatal(err)
	}
	pb, err = b.For(Policy{Sex: Male, IssueAge: 50, PlanCode: "A"})
	if err != nil {
		t.Fatal(err)
	}
	if p := pb.Premium; p == nil || p.Type != FixedPct || p.PctOf != PctOfFace || !slices.Equal(p.PctByPolicyYear, []float64{0.02, 0.01}) ||
		len(p.FrontEndLoad) != 0 || len(p.Bonus) != 0 {
		t.Fatalf("plan A premium %+v", p)
	}
	if pb, _ := b.For(Policy{Sex: Male, IssueAge: 50, PlanCode: "B"}); !slices.Equal(pb.Premium.PctByPolicyYear, []float64{0.03}) {
		t.Fatalf("plan B premium %+v", pb.Premium)
	}

	// An FDA takes a % of account value premium, a front-end load and a bonus.
	flex := strings.Replace(accountValueYAML, "account_value:\n", "account_value:\n  premium_type: flexible\n", 1)
	b, err = LoadBasis(writeBasis(t, validYAML+flex+`
premium:
  type: fixed_pct
  pct_of: account_value
  pct_by_policy_year: [0.05]
  front_end_load_by_policy_year: [0.02, 0]
  bonus_by_policy_year: [0.04, 0]
`))
	if err != nil {
		t.Fatal(err)
	}
	pb, _ = b.For(Policy{Sex: Male, IssueAge: 60})
	if p := pb.Premium; p.PctOf != PctOfAccountValue || !slices.Equal(p.FrontEndLoad, []float64{0.02, 0}) || !slices.Equal(p.Bonus, []float64{0.04, 0}) {
		t.Fatalf("FDA premium %+v", p)
	}

	// A scale by policy year, varying by plan; absent is level.
	b, err = LoadBasis(writeBasis(t, validYAML+`
premium:
  scale_by_policy_year:
    - {plan: FE_MOD5, value: [1, 1, 1, 1, 1, 1.6]}
    - {value: [1.0]}
`))
	if err != nil {
		t.Fatal(err)
	}
	if !b.Premium.Modified() {
		t.Fatal("a 1.6 step is not level")
	}
	if pb, _ := b.For(Policy{Sex: Male, IssueAge: 50, PlanCode: "FE_MOD5"}); !slices.Equal(pb.Premium.ScaleByPolicyYear, []float64{1, 1, 1, 1, 1, 1.6}) {
		t.Fatalf("FE_MOD5 scale %v", pb.Premium.ScaleByPolicyYear)
	}
	if pb, _ := b.For(Policy{Sex: Male, IssueAge: 50, PlanCode: "WL"}); !LevelScale(pb.Premium.ScaleByPolicyYear) {
		t.Fatalf("WL scale %v", pb.Premium.ScaleByPolicyYear)
	}
	if b, err := LoadBasis(writeBasis(t, validYAML+"premium: {scale_by_policy_year: [1, 0, 1]}\n")); err != nil || !b.Premium.Modified() {
		t.Fatalf("holiday: %v", err)
	}
	if b, err := LoadBasis(writeBasis(t, validYAML+"premium: {type: fixed_pct, pct_of: face, pct_by_policy_year: [0.01], scale_by_policy_year: [1]}\n")); err != nil || b.Premium.Modified() {
		t.Fatalf("level scale with fixed_pct: %v", err)
	}

	for name, c := range map[string]struct{ body, want string }{
		"scale < 0":     {"premium: {scale_by_policy_year: [1, -0.5]}\n", "premium.scale_by_policy_year[1] = -0.5 must not be negative"},
		"scale pct":     {"premium: {type: fixed_pct, pct_of: face, pct_by_policy_year: [0.01], scale_by_policy_year: [1, 2]}\n", "a fixed_pct premium is already a pattern"},
		"scale on ART":  {pltYAML + "premium: {scale_by_policy_year: [1, 2]}\n", "post-level term premiums (ART) are already a pattern"},
		"type":          {"premium: {type: level}\n", `premium.type "level" must be fixed_amount, fixed_pct or rate_per_1000`},
		"solved":        {"premium: {type: solved}\n", "premium.type: solved is not supported yet (see the product backlog); use fixed_amount, fixed_pct or rate_per_1000"},
		"base":          {"premium: {type: fixed_pct, pct_of: premium, pct_by_policy_year: [0.01]}\n", `premium.pct_of "premium" must be face or account_value`},
		"no base":       {"premium: {type: fixed_pct, pct_by_policy_year: [0.01]}\n", "needs premium.pct_of"},
		"no pct":        {"premium: {type: fixed_pct, pct_of: face}\n", "needs premium.pct_by_policy_year"},
		"pct not pct":   {"premium: {pct_by_policy_year: [0.01]}\n", "applies to type fixed_pct only"},
		"pct range":     {"premium: {type: fixed_pct, pct_of: face, pct_by_policy_year: [1.5]}\n", "premium.pct_by_policy_year[0] = 1.5 is outside [0, 1]"},
		"load range":    {flex + "premium: {front_end_load_by_policy_year: [-0.1]}\n", "front_end_load_by_policy_year[0] = -0.1"},
		"typo":          {"premium: {bonus: [0.01]}\n", "bonus"},
		"face on FDA":   {flex + "premium: {type: fixed_pct, pct_of: face, pct_by_policy_year: [0.01]}\n", "an FDA has no face"},
		"AV on life":    {"premium: {type: fixed_pct, pct_of: account_value, pct_by_policy_year: [0.01]}\n", "needs an account value"},
		"load on life":  {"premium: {front_end_load_by_policy_year: [0.02]}\n", "apply to account value contracts (FDA, FIA, UL and IUL) only"},
		"bonus on life": {"premium: {bonus_by_policy_year: [0.02]}\n", "apply to account value contracts (FDA, FIA, UL and IUL) only"},
		"single FDA":    {accountValueYAML + "premium: {bonus_by_policy_year: [0.02], scale_by_policy_year: [1, 2]}\n", "a single premium annuity takes only front_end_load_by_policy_year and bonus_by_policy_year"},
	} {
		if _, err := LoadBasis(writeBasis(t, validYAML+c.body)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}

// ACT-429: a fixed_pct premium's share read from an in-force column loads
// with or without a default. A record whose cell is blank, and one its table
// has no row for, pay the key's blank, 0 (they were refused: "needs
// premium.pct_by_policy_year"); a share not given at all is refused still.
func TestPremiumShareReadPerPolicy(t *testing.T) {
	share := func(pct string, plan string, attrs map[string]string, files ...string) []float64 {
		t.Helper()
		path := writeBasis(t, validYAML+"premium: {type: fixed_pct, pct_of: face, pct_by_policy_year: "+pct+"}\n")
		for _, body := range files {
			if err := os.WriteFile(filepath.Join(filepath.Dir(path), "share.csv"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		b, err := LoadBasis(path)
		if err != nil {
			t.Fatalf("%s: %v", pct, err)
		}
		pb, err := b.For(Policy{Sex: Male, IssueAge: 50, PlanCode: plan, Attrs: attrs})
		if err != nil {
			t.Fatalf("%s: %v", pct, err)
		}
		return pb.Premium.PctByPolicyYear
	}
	const table = "plan,rate\nA,0.03\n"
	for _, c := range []struct {
		name string
		got  []float64
		want float64
	}{
		{"a cell", share("{from_inforce: share}", "A", map[string]string{"share": "0.02"}), 0.02},
		{"a blank cell", share("{from_inforce: share}", "A", map[string]string{"share": ""}), 0},
		{"a blank cell, a default", share("{from_inforce: share, default: [0.01]}", "A", map[string]string{"share": ""}), 0.01},
		{"a rule's blank cell", share("[{plan: A, from_inforce: share}, {value: [0.04]}]", "A", map[string]string{"share": ""}), 0},
		{"a table's row", share("{from_table: share.csv}", "A", nil, table), 0.03},
		{"no table row", share("{from_table: share.csv}", "B", nil, table), 0},
	} {
		if !slices.Equal(c.got, []float64{c.want}) {
			t.Errorf("%s: %v, want [%v]", c.name, c.got, c.want)
		}
	}
	for _, pct := range []string{"[]", "[{plan: A, value: [0.01]}, {value: []}]"} {
		if _, err := LoadBasis(writeBasis(t, validYAML+"premium: {type: fixed_pct, pct_of: face, pct_by_policy_year: "+pct+"}\n")); err == nil || !strings.Contains(err.Error(), "needs premium.pct_by_policy_year") {
			t.Errorf("%s: %v, want the share asked for", pct, err)
		}
	}
}

// A rate_per_1000 premium: a table per 1,000 of face by issue age and policy
// year (key columns allowed), a fee and modal factors, each varying by
// policy; each key's errors.
func TestLoadPremiumRates(t *testing.T) {
	load := func(body string, tables map[string]string) (*Basis, error) {
		t.Helper()
		p := writeBasis(t, validYAML+body)
		for name, csv := range tables {
			if err := os.WriteFile(filepath.Join(filepath.Dir(p), name), []byte(csv), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return LoadBasis(p)
	}
	keyed := "sex,smoker,issue_age,policy_year,rate\nM,nonsmoker,40,1,1.2\nM,nonsmoker,40,2,2.4\nM,nonsmoker,41,1,1.3\nM,nonsmoker,41,2,2.6\nF,nonsmoker,40,1,1.0\nF,nonsmoker,40,2,1.0\n"
	b, err := load(`
premium:
  type: rate_per_1000
  rate_table:
    - {plan: X, value: other.csv}
    - {value: rates.csv}
  policy_fee_annual: 60
  modal_factors: {monthly: 0.0875}
  scale_by_policy_year: [1, 1.1]
`, map[string]string{"rates.csv": keyed, "other.csv": "issue_age,rate\n40,9\n"})
	if err != nil {
		t.Fatal(err)
	}
	if !b.Premium.SteppedRates() || !b.Premium.Modified() {
		t.Error("a 1.2, 2.4 row and a 1, 1.1 scale are modified premiums")
	}
	for _, c := range []struct {
		pol  Policy
		want []float64
	}{
		{Policy{Sex: Male, Smoker: Nonsmoker, IssueAge: 41}, []float64{1.3, 2.6}},
		{Policy{Sex: Female, Smoker: Nonsmoker, IssueAge: 40}, []float64{1.0, 1.0}},
		{Policy{Sex: Female, IssueAge: 40, PlanCode: "X"}, []float64{9}},
		{Policy{Sex: Male, IssueAge: 40}, []float64{0}}, // no row for its key columns: the blank meaning, a premium of 0 (TB D10)
	} {
		pb, err := b.For(c.pol)
		if err != nil {
			t.Fatalf("%v: %v", c.pol, err)
		}
		if p := pb.Premium; p.Type != RatePer1000 || !slices.Equal(p.RatePer1000, c.want) || p.PolicyFee != 60 || p.ModalFactors.Monthly != 0.0875 {
			t.Errorf("%v: premium %+v", c.pol, p)
		}
	}
	for name, c := range []struct {
		pol  Policy
		want string
	}{
		{Policy{Sex: Male, Smoker: Nonsmoker, IssueAge: 39}, "has no row for issue age 39 (its issue ages are 40 to 41)"},
	} {
		if _, err := b.For(c.pol); err == nil || !strings.Contains(err.Error(), "rate_table") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%d: error %v, want %q", name, err, c.want)
		}
	}

	level := map[string]string{"rates.csv": "issue_age,rate\n40,1.2\n"}
	if b, err := load("premium: {type: rate_per_1000, rate_table: rates.csv}\n", level); err != nil || b.Premium.SteppedRates() {
		t.Fatalf("level table: %v", err)
	}
	for name, c := range map[string]struct {
		body   string
		tables map[string]string
		want   string
	}{
		"negative rate":  {"premium: {type: rate_per_1000, rate_table: rates.csv}\n", map[string]string{"rates.csv": "issue_age,rate\n40,-1\n"}, "line 2: rate -1 is outside the table's bounds (at least 0)"},
		"keyed negative": {"premium: {type: rate_per_1000, rate_table: rates.csv}\n", map[string]string{"rates.csv": "sex,issue_age,rate\nM,40,1\nF,40,-1\n"}, "line 3: rate -1 is outside"},
		"given twice":    {"premium: {type: rate_per_1000, rate_table: rates.csv}\n", map[string]string{"rates.csv": "sex,issue_age,rate\nM,40,1\nF,40,1\nM,40,1\n"}, "issue_age 40 is given twice (lines 2 and 4)"},
		"old layout":     {"premium: {type: rate_per_1000, rate_table: rates.csv}\n", map[string]string{"rates.csv": "issue_age,py1,py2\n40,1,2\n"}, "uses the old layout: give its rows as issue_age, policy_year and rate columns"},
		"negative fee":   {"premium: {type: rate_per_1000, rate_table: rates.csv, policy_fee_annual: -5}\n", level, "premium.policy_fee_annual = -5 must not be negative"},
		"zero factor":    {"premium: {type: rate_per_1000, rate_table: rates.csv, modal_factors: {monthly: 0}}\n", level, "premium.modal_factors: monthly"},
		"pct_of":         {"premium: {type: rate_per_1000, rate_table: rates.csv, pct_of: face}\n", level, "premium.pct_of applies to type fixed_pct only"},
		"pct":            {"premium: {type: rate_per_1000, rate_table: rates.csv, pct_by_policy_year: [0.01]}\n", level, "pct_by_policy_year applies to type fixed_pct only"},
		"table on fixed": {"premium: {rate_table: rates.csv}\n", level, "premium.rate_table applies to type: rate_per_1000 only; this one is type: fixed_amount"},
		"fee on pct":     {"premium: {type: fixed_pct, pct_of: face, pct_by_policy_year: [0.01], policy_fee_annual: 5}\n", nil, "premium.policy_fee_annual applies to type: rate_per_1000 only; this one is type: fixed_pct"},
	} {
		if _, err := load(c.body, c.tables); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}
