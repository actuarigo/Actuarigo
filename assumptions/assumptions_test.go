package assumptions

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

func TestLoadFixtureBasis(t *testing.T) {
	b, err := LoadBasis("../testdata/liability_assumptions.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if mi := b.Improvement.Values(); len(mi) != 1 || mi[0] != (MortalityImprovement{Rate: 0, Type: Generational, BaseYear: 2000}) {
		t.Fatalf("unexpected mortality improvement: %+v", mi)
	}
	tables := map[Sex]*SelectUltimateTable{}
	for _, sex := range []Sex{Male, Female} {
		pb, err := b.For(Policy{Sex: sex, IssueAge: 50, PlanCode: "A1", UWClass: Standard, Smoker: Nonsmoker, Cohort: "test"})
		if err != nil {
			t.Fatal(err)
		}
		if pb.Mortality.Scalar != 1 {
			t.Fatalf("sex %v: mortality scalar %v, want 1", sex, pb.Mortality.Scalar)
		}
		if SumAt(pb.ExpenseItems, OnPerPolicy, 2) != 10 || len(pb.Lapse.ByPolicyYear) != 0 || len(pb.PaidUpLapse.ByPolicyYear) != 0 || pb.Lapse.Scalar != 1 || pb.PaidUpLapse.Additive != 0 || pb.ETIElection != 0 {
			t.Fatalf("unexpected policy basis: %+v", pb)
		}
		tables[sex] = pb.Mortality.Table
	}
	if b.DiscountRate != 0.05 || b.ExpenseInflationRate() != 0 {
		t.Fatalf("unexpected basis: %+v", b)
	}
	if m := tables[Male]; m == nil || m.Qx(50, 1) != 0.0819 {
		t.Fatal("male table not loaded from path relative to the YAML file")
	}
	if f := tables[Female]; f == nil || f.Qx(50, 1) != 0.05515 || f.Qx(60, 11) != 0.02361 {
		t.Fatal("female table not loaded correctly")
	}
}

const validYAML = `
basis_name: t
discount_rate: 0.05
lapse_by_policy_year: []
paid_up_lapse_by_policy_year: []
rpu_election: 0.0
expenses:
  items:
    - name: Acquisition per policy
      counts_as: acquisition
      charged_on: per_policy
      rate: 100
    - name: Acquisition per 1,000 of face
      counts_as: acquisition
      charged_on: per_1000_face
      rate: 1
    - name: Acquisition share of first-year premium
      counts_as: acquisition
      charged_on: premium
      rate: 0.1
    - name: Maintenance per policy
      charged_on: per_policy
      rate: 10
    - name: Maintenance share of premium
      charged_on: premium
      rate: 0.02
commissions:
  items:
    - name: First-year commission
      rate: 0.9
      to_policy_year: 1
    - name: Renewal commission
      rate_by_policy_year: [0.05, 0.02]
      from_policy_year: 2
mortality:
  table: TABLE
  scalar: 1.00
  improvement:
    rate: 0.00
    type: generational
    base_year: 2000
`

func writeBasis(t *testing.T, body string) string {
	t.Helper()
	table, err := filepath.Abs("../testdata/tables/2015_preneed_basic_male_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "basis.yaml")
	if err := os.WriteFile(p, []byte(strings.Replace(body, "TABLE", table, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadBasisRejectsBadFiles(t *testing.T) {
	cases := map[string]struct{ body, wantErr string }{
		"typo key":          {strings.Replace(validYAML, "discount_rate", "discount_rte", 1), "discount_rte"},
		"old growth key":    {strings.Replace(validYAML, "discount_rate: 0.05\n", "discount_rate: 0.05\nface_growth_rate: 0.02\n", 1), "face_growth_rate"},
		"percent string":    {strings.Replace(validYAML, "0.05", "5%", 1), "discount_rate"},
		"lapse over 100%":   {strings.Replace(validYAML, "[]", "[0.1, 1.5]", 1), "lapse.rates_by_policy_year[1]"},
		"bad table path":    {strings.Replace(validYAML, "TABLE", "nope.csv", 1), "nope.csv"},
		"old sex key":       {strings.Replace(validYAML, "  table:", "  male:", 1), "male"},
		"bad table rule":    {strings.Replace(validYAML, "  table: TABLE\n", "  table:\n    - {sex: male, value: TABLE}\n    - {sex: female, value: nope.csv}\n", 1), "nope.csv cannot be found"}, // a file that cannot be found is said alone, in plain words (UI02_2a)
		"negative scalar":   {strings.Replace(validYAML, "scalar: 1.00", "scalar: -0.5", 1), "mortality.scalar"},
		"bad monthly":       {strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar: 1.00\n  monthly_conversion: linear\n", 1), "mortality.monthly_conversion"},
		"additive of 1":     {strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar: 1.00\n  additive: 1\n", 1), "mortality.additive"},
		"MI rate and scale": {strings.Replace(validYAML, "    rate: 0.00\n", "    rate: 0.00\n    scale: x.csv\n", 1), "not both"},
		"bad MI scale path": {strings.Replace(validYAML, "    rate: 0.00\n", "    scale: nope.csv\n", 1), "nope.csv"},
		"unknown MI key":    {strings.Replace(validYAML, "    rate: 0.00\n", "    rate: 0.00\n    rates: 0.01\n", 1), "rates"},
		"bad MI type":       {strings.Replace(validYAML, "type: generational", "type: dynamic", 1), "generational or static"},
		"MI rate 100%":      {strings.Replace(validYAML, "rate: 0.00", "rate: 1.0", 1), "between -1 and 1"},
		"base year 20":      {strings.Replace(validYAML, "base_year: 2000", "base_year: 20", 1), "1900-2200"},
		"RPU above 0":       {strings.Replace(validYAML, "rpu_election: 0.0", "rpu_election: 0.5", 1), "rpu_election: reduced paid-up is not supported"},
		"negative acq":      {strings.Replace(validYAML, "rate: 100", "rate: -1", 1), "expenses.items[0].rate"},
		"percent upfront":   {strings.Replace(validYAML, "rate: 0.9", "rate: 90", 1), "use a decimal"},
		"trail over 200%":   {strings.Replace(validYAML, "[0.05, 0.02]", "[0.05, 2.5]", 1), "commissions.items[1].rate_by_policy_year[1]"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := LoadBasis(writeBasis(t, c.body))
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("err = %v, want mention of %q", err, c.wantErr)
			}
		})
	}
	if _, err := LoadBasis(writeBasis(t, validYAML)); err != nil {
		t.Fatalf("valid file rejected: %v", err)
	}
}

// Experience assumptions left out load as none (SPEC_E1b): no mortality
// table (or no mortality block) is no deaths, a scalar left out is 1, no
// lapse rates (or no lapse block) no lapses. An explicit no_mortality.csv
// still loads.
func TestExperienceLeftOutIsNone(t *testing.T) {
	p := Policy{Sex: Male, IssueAge: 50}
	load := func(t *testing.T, body string) *PolicyBasis {
		t.Helper()
		b, err := LoadBasis(writeBasis(t, body))
		if err != nil {
			t.Fatal(err)
		}
		pb, err := b.For(p)
		if err != nil {
			t.Fatal(err)
		}
		return &pb
	}
	noDeaths := func(t *testing.T, pb *PolicyBasis) {
		t.Helper()
		m := pb.Mortality.Table
		if m == nil || m.Keyed() || m.LastAge() != 120 {
			t.Fatalf("table %+v, want an unkeyed table to age 120", m)
		}
		for _, y := range []int{1, 10, 60, 71, 100} {
			if q := m.Qx(50, y); q != 0 {
				t.Fatalf("q(50, year %d) = %v, want 0", y, q)
			}
		}
		if m.Ended(50, 71) || !m.Ended(50, 72) {
			t.Fatal("the table ends past age 120, as no_mortality.csv does")
		}
	}
	t.Run("mortality.table", func(t *testing.T) {
		pb := load(t, strings.Replace(validYAML, "  table: TABLE\n", "", 1))
		noDeaths(t, pb)
		if pb.Mortality.Scalar != 1 || pb.Mortality.Qx(50, 1, 2026, 2026).Q != 0 {
			t.Fatalf("mortality %+v", pb.Mortality)
		}
	})
	t.Run("mortality block", func(t *testing.T) {
		body := strings.Replace(validYAML, "mortality:\n  table: TABLE\n  scalar: 1.00\n  improvement:\n    rate: 0.00\n    type: generational\n    base_year: 2000\n", "", 1)
		if body == validYAML {
			t.Fatal("block not removed")
		}
		pb := load(t, body)
		noDeaths(t, pb)
		if pb.Mortality.Scalar != 1 || pb.Mortality.Qx(50, 1, 2026, 2026).Q != 0 {
			t.Fatalf("mortality %+v", pb.Mortality)
		}
	})
	t.Run("mortality.scalar", func(t *testing.T) {
		pb := load(t, strings.Replace(validYAML, "  scalar: 1.00\n", "", 1))
		if pb.Mortality.Scalar != 1 || pb.Mortality.Table.Qx(50, 1) != 0.0819 {
			t.Fatalf("scalar %v, q %v; want 1 and the table's", pb.Mortality.Scalar, pb.Mortality.Table.Qx(50, 1))
		}
	})
	t.Run("lapse.rates_by_policy_year", func(t *testing.T) {
		pb := load(t, strings.Replace(validYAML, "lapse_by_policy_year: []\n", "", 1))
		if pb.Lapse.ByPolicyYear == nil || len(pb.Lapse.ByPolicyYear) != 0 || pb.Lapse.Scalar != 1 {
			t.Fatalf("lapse %+v, want [] (no lapses)", pb.Lapse)
		}
		pb = load(t, strings.Replace(validYAML, "lapse_by_policy_year: []\n", "lapse:\n  scalar: 1.2\n", 1))
		if len(pb.Lapse.ByPolicyYear) != 0 || pb.Lapse.Scalar != 1.2 {
			t.Fatalf("lapse %+v, want no rates, scalar 1.2", pb.Lapse)
		}
	})
	t.Run("explicit no_mortality.csv", func(t *testing.T) {
		table, err := filepath.Abs("../tables/no_mortality.csv")
		if err != nil {
			t.Fatal(err)
		}
		b, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "TABLE", table, 1)))
		if err != nil {
			t.Fatal(err)
		}
		pb, err := b.For(p)
		if err != nil {
			t.Fatal(err)
		}
		noDeaths(t, &pb)
		if pb.Mortality.Table.Name != table {
			t.Fatalf("table %q, want the file %q", pb.Mortality.Table.Name, table)
		}
	})
}

// TestReducedPaidUpRefused: reduced paid-up is not supported (SPEC_V2).
// rpu_election 0 loads and is ignored; an election above 0, rpu_basis,
// rpu_min_premium_years, dividends_on_paid_up or bonuses_on_paid_up true,
// and an eti_election other than 0 or 1 are refused, naming the key.
// paid_up_lapse is not refused: extended term policies surrender at it.
func TestReducedPaidUpRefused(t *testing.T) {
	const why = "reduced paid-up is not supported; a lapse takes the cash value or extended term (eti_election 0 or 1)"
	if _, err := LoadBasis(writeBasis(t, validYAML)); err != nil {
		t.Fatalf("rpu_election 0 and paid_up_lapse_by_policy_year []: %v", err)
	}
	none := strings.NewReplacer("rpu_election: 0.0\n", "", "paid_up_lapse_by_policy_year: []\n", "").Replace(validYAML)
	if _, err := LoadBasis(writeBasis(t, none)); err != nil {
		t.Fatalf("left out: %v", err)
	}
	b, err := LoadBasis(writeBasis(t, none+"paid_up_lapse:\n  rates_by_policy_year: [0.02]\n  scalar: 1.5\n  additive: 0.01\n"))
	if err != nil {
		t.Fatalf("paid_up_lapse: %v", err)
	}
	if pb, err := b.For(Policy{Sex: Male, IssueAge: 50}); err != nil || !slices.Equal(pb.PaidUpLapse.ByPolicyYear, []float64{0.02}) ||
		pb.PaidUpLapse.Scalar != 1.5 || pb.PaidUpLapse.Additive != 0.01 {
		t.Fatalf("paid_up_lapse read as %+v, err %v", pb.PaidUpLapse, err)
	}
	for _, c := range []struct{ add, key string }{
		{"rpu_election: 0.25\n", "rpu_election"},
		{"rpu_election:\n  - {plan: A1, value: 0}\n  - {value: 0.1}\n", "rpu_election"},
		{"rpu_basis: nonforfeiture\n", "rpu_basis"},
		{"rpu_basis: premiums_paid\n", "rpu_basis"},
		{"rpu_min_premium_years: 0\n", "rpu_min_premium_years"},
	} {
		_, err := LoadBasis(writeBasis(t, none+c.add))
		if err == nil || !strings.Contains(err.Error(), c.key+": "+why) {
			t.Errorf("%q: err %v, want %s: %s", c.add, err, c.key, why)
		}
	}
	for _, c := range []struct{ add, want string }{
		{"eti_election: 0.3\n", "eti_election = 0.3 must be 0 or 1"},
		{"eti_election:\n  - {plan: A1, value: 1}\n  - {value: 0.5}\n", "eti_election = 0.5 must be 0 or 1"},
	} {
		_, err := LoadBasis(writeBasis(t, none+c.add))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: err %v, want %q", c.add, err, c.want)
		}
	}
	for _, x := range []string{"0", "1"} {
		b, err := LoadBasis(writeBasis(t, none+"eti_election: "+x+"\n"))
		if err != nil {
			t.Fatalf("eti_election %s: %v", x, err)
		}
		if pb, err := b.For(Policy{Sex: Male, IssueAge: 50}); err != nil || strconv.FormatFloat(pb.ETIElection, 'g', -1, 64) != x {
			t.Errorf("eti_election %s: %v, err %v", x, pb.ETIElection, err)
		}
	}
}

func TestGenerationAliasAccepted(t *testing.T) {
	b, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "type: generational", "type: Generation", 1)))
	if err != nil || b.Improvement.Values()[0].Type != Generational {
		t.Fatalf("err %v, improvement %+v", err, b.Improvement.Values())
	}
}

func TestVaryingRules(t *testing.T) {
	female, err := filepath.Abs("../testdata/tables/2015_preneed_basic_female_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	body := strings.NewReplacer(
		"  table: TABLE\n", "  table:\n    - {sex: M, value: TABLE}\n    - {sex: F, value: "+female+"}\n",
		"  scalar: 1.00\n", "  scalar:\n    - {sex: male, value: 1.01}\n    - {sex: F, value: 0.99}\n",
		"rpu_election: 0.0\n", "eti_mortality_scalar:\n    - {plan: [A1, A2], issue_age: [0, 59], value: 0.5}\n    - {plan: B1, value: 0.4}\n    - {value: 0.3}\n",
		"paid_up_lapse_by_policy_year: []\n", "",
		"lapse_by_policy_year: []\n", "lapse_by_policy_year:\n    - {issue_age: [0, 59], value: [0.1, 0.05]}\n    - {value: []}\n",
	).Replace(validYAML)
	b, err := LoadBasis(writeBasis(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(b.ETIMortalityScalar.Attributes(), ","); got != "issue_age,plan_code" {
		t.Errorf("eti_mortality_scalar varies by %s", got)
	}
	if got := b.MortalityScalar.Attributes(); len(got) != 1 || got[0] != "sex" {
		t.Errorf("mortality.scalar varies by %v", got)
	}
	if got := Flat(1.0).Attributes(); got != nil {
		t.Errorf("a flat value varies by %v", got)
	}
	cases := []struct {
		p           Policy
		scalar, rpu float64
		lapse       []float64
	}{
		{Policy{Sex: Male, IssueAge: 50, PlanCode: "A1"}, 1.01, 0.5, []float64{0.1, 0.05}},
		{Policy{Sex: Female, IssueAge: 59, PlanCode: "A2"}, 0.99, 0.5, []float64{0.1, 0.05}},
		{Policy{Sex: Male, IssueAge: 60, PlanCode: "A1"}, 1.01, 0.3, []float64{}},
		{Policy{Sex: Female, IssueAge: 70, PlanCode: "B1"}, 0.99, 0.4, []float64{}},
		{Policy{Sex: Male, IssueAge: 40, PlanCode: "C9"}, 1.01, 0.3, []float64{0.1, 0.05}},
	}
	for _, c := range cases {
		pb, err := b.For(c.p)
		if err != nil {
			t.Fatal(err)
		}
		if pb.Mortality.Scalar != c.scalar || pb.ETIMortalityScalar != c.rpu || !slices.Equal(pb.Lapse.ByPolicyYear, c.lapse) {
			t.Errorf("%v: scalar %v eti scalar %v lapse %v, want %v %v %v",
				c.p, pb.Mortality.Scalar, pb.ETIMortalityScalar, pb.Lapse.ByPolicyYear, c.scalar, c.rpu, c.lapse)
		}
	}
	if !b.ExpenseItems[3].Rate.IsFlat() || b.MortalityScalar.IsFlat() {
		t.Error("IsFlat wrong")
	}

	// A policy no rule covers is an error, not a silent zero.
	partial := strings.Replace(validYAML, "rpu_election: 0.0\n", "eti_mortality_scalar:\n    - {plan: A1, value: 0.5}\n", 1)
	if b, err = LoadBasis(writeBasis(t, partial)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.For(Policy{Sex: Male, IssueAge: 50, PlanCode: "B1"}); err == nil || !strings.Contains(err.Error(), "eti_mortality_scalar: no rule matches") {
		t.Fatalf("err = %v, want no-match error naming eti_mortality_scalar", err)
	}

	bad := map[string]struct{ rules, wantErr string }{
		"unknown key":    {"    - {Gender: male, value: 1}\n", "Gender"},
		"bad sex":        {"    - {sex: X, value: 1}\n", "unknown sex"},
		"bad age range":  {"    - {issue_age: [60, 50], value: 1}\n", "issue_age"},
		"negative value": {"    - {sex: male, value: -1}\n", "mortality.scalar"},
		"bad uw class":   {"    - {uw_class: preferred_plus, value: 1}\n", `uw_class "preferred_plus" must be substandard, standard, standard_plus, preferred or super_preferred (residual standard is read as standard)`},
		"bad smoker":     {"    - {smoker: Y, value: 1}\n", `smoker "Y" must be smoker or nonsmoker`},
		"smoker list":    {"    - {smoker: [smoker, nonsmoker], value: 1}\n", "smoker"},
	}
	for name, c := range bad {
		t.Run(name, func(t *testing.T) {
			_, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar:\n"+c.rules, 1)))
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("err = %v, want mention of %q", err, c.wantErr)
			}
		})
	}
}

func TestQxScalarAndImprovement(t *testing.T) {
	b, err := LoadBasis(writeBasis(t, validYAML))
	if err != nil {
		t.Fatal(err)
	}
	const table = 0.0819 // male, issue age 50, duration 1
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-15 }

	b.MortalityScalar = Flat(1.25)
	mi := MortalityImprovement{Rate: 0.01, Type: Generational, BaseYear: 2000}
	b.Improvement = Flat(mi)
	qx := func(calendarYear int) MortalityRate {
		pb, err := b.For(Policy{Sex: Male, IssueAge: 50})
		if err != nil {
			t.Fatal(err)
		}
		return pb.Mortality.Qx(50, 1, calendarYear, 2026)
	}
	r := qx(2026)
	if want := table * 1.25 * math.Pow(0.99, 26); r.Table != table || !near(r.Q, want) {
		t.Fatalf("generational 2026: %+v, want q %v", r, want)
	}
	r = qx(2030)
	if want := table * 1.25 * math.Pow(0.99, 30); !near(r.Q, want) {
		t.Fatalf("generational 2030: q %v, want %v", r.Q, want)
	}

	mi.Type = Static
	b.Improvement = Flat(mi)
	r = qx(2030)
	if want := table * 1.25 * math.Pow(0.99, 26); !near(r.Q, want) {
		t.Fatalf("static uses valuation year: q %v, want %v", r.Q, want)
	}

	b.MortalityScalar, b.Improvement = Flat(20.0), Flat(MortalityImprovement{Type: Generational, BaseYear: 2000})
	if r = qx(2026); r.Q != 1 {
		t.Fatalf("q should cap at 1, got %v", r.Q)
	}

	// The additive goes on after the scalar and improvement, and is not improved.
	b.MortalityScalar, b.Improvement = Flat(1.25), Flat(MortalityImprovement{Rate: 0.01, Type: Generational, BaseYear: 2000})
	b.MortalityAdditive = Flat(0.0005)
	r = qx(2030)
	if want := table*1.25*math.Pow(0.99, 30) + 0.0005; r.Additive != 0.0005 || !near(r.Q, want) {
		t.Fatalf("additive: %+v, want q %v", r, want)
	}
	b.MortalityAdditive = Flat(-1.0 + 1e-9)
	if r = qx(2030); r.Q != 0 {
		t.Fatalf("q should floor at 0, got %v", r.Q)
	}
}

func TestMonthlyConversion(t *testing.T) {
	for _, q := range []float64{0, 0.03, 0.5, 1} {
		for j := 0; j < 12; j++ {
			if got := (ExperienceMortality{Monthly: Exponential}).MonthlyQ(q, j); got != Monthly(q) {
				t.Fatalf("exponential q %v month %d: %v, want %v", q, j, got, Monthly(q))
			}
		}
		// UDD: a twelfth of q dies each month, so the year's survivors are 1 − q.
		if got := (ExperienceMortality{Monthly: UDD}).MonthlyQ(q, 0); got != q/12 {
			t.Fatalf("udd q %v month 0: %v, want %v", q, got, q/12)
		}
		surv := 1.0
		for j := 0; j < 12; j++ {
			qm := (ExperienceMortality{Monthly: UDD}).MonthlyQ(q, j)
			if want := q / 12; math.Abs(surv*qm-want) > 1e-12 {
				t.Fatalf("udd q %v month %d: deaths %v, want %v", q, j, surv*qm, want)
			}
			surv *= 1 - qm
		}
		if math.Abs(surv-(1-q)) > 1e-12 {
			t.Fatalf("udd q %v: survivors %v, want %v", q, surv, 1-q)
		}
		if q == 1 && surv != 0 {
			t.Fatalf("udd q = 1 leaves %v survivors", surv)
		}
	}

	b, err := LoadBasis(writeBasis(t, validYAML))
	if err != nil || b.MortalityMonthly != Exponential {
		t.Fatalf("default: %q, err %v, want exponential", b.MortalityMonthly, err)
	}
	b, err = LoadBasis(writeBasis(t, strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar: 1.00\n  monthly_conversion: UDD\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if pb, err := b.For(Policy{Sex: Male, IssueAge: 50}); err != nil || pb.Mortality.Monthly != UDD {
		t.Fatalf("policy monthly %q, err %v, want udd", pb.Mortality.Monthly, err)
	}
}

func TestLoadBasisMortalityAdditive(t *testing.T) {
	b, err := LoadBasis(writeBasis(t, validYAML))
	if err != nil {
		t.Fatal(err)
	}
	if pb, err := b.For(Policy{Sex: Male, IssueAge: 50}); err != nil || pb.Mortality.Additive != 0 {
		t.Fatalf("omitted additive: %v, err %v, want 0", pb.Mortality.Additive, err)
	}
	b, err = LoadBasis(writeBasis(t, strings.Replace(validYAML, "  scalar: 1.00\n",
		"  scalar: 1.00\n  additive:\n    - {sex: male, value: 0.0005}\n    - {value: 0.0002}\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	for sex, want := range map[Sex]float64{Male: 0.0005, Female: 0.0002} {
		pb, err := b.For(Policy{Sex: sex, IssueAge: 50})
		if err != nil || pb.Mortality.Additive != want {
			t.Fatalf("%v: additive %v, err %v, want %v", sex, pb.Mortality.Additive, err, want)
		}
	}
}

func TestRulesMatchClassSmokerCohort(t *testing.T) {
	body := strings.Replace(validYAML, "rpu_election: 0.0\n", `eti_mortality_scalar:
    - {uw_class: [preferred, Super Preferred], smoker: nonsmoker, value: 0.5}
    - {uw_class: standard_plus, value: 0.45}
    - {smoker: S, value: 0.4}
    - {cohort: [2020Q1, test], value: 0.35}
    - {uw_class: substandard, value: 0.3}
`, 1)
	b, err := LoadBasis(writeBasis(t, body))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		p    Policy
		want float64
	}{
		{Policy{UWClass: Preferred, Smoker: Nonsmoker}, 0.5},
		{Policy{UWClass: SuperPreferred, Smoker: Nonsmoker}, 0.5},
		{Policy{UWClass: Preferred, Smoker: Smoker}, 0.4},
		{Policy{UWClass: StandardPlus, Smoker: Smoker}, 0.45},
		{Policy{UWClass: Standard, Smoker: Smoker}, 0.4},
		{Policy{UWClass: Standard, Smoker: Nonsmoker, Cohort: "test"}, 0.35},
		{Policy{UWClass: Substandard, Smoker: Nonsmoker, Cohort: "2021"}, 0.3},
	}
	for _, c := range cases {
		pb, err := b.For(c.p)
		if err != nil {
			t.Fatal(err)
		}
		if pb.ETIMortalityScalar != c.want {
			t.Errorf("%v: eti scalar %v, want %v", c.p, pb.ETIMortalityScalar, c.want)
		}
	}
	// A policy with no class or status matches only rules that do not name one.
	if _, err := b.For(Policy{Cohort: "2021"}); err == nil || !strings.Contains(err.Error(), "no rule matches") {
		t.Fatalf("err = %v, want no-match error", err)
	}
}

func TestParseUWClassAndSmoker(t *testing.T) {
	for in, want := range map[string]UWClass{"substandard": Substandard, "Standard": Standard, "standard plus": StandardPlus,
		"STANDARD-PLUS": StandardPlus, "standard+": StandardPlus, "preferred": Preferred, "super_preferred": SuperPreferred} {
		if got, err := ParseUWClass(in); err != nil || got != want {
			t.Errorf("ParseUWClass(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for in, want := range map[string]SmokerStatus{"smoker": Smoker, "S": Smoker, "Nonsmoker": Nonsmoker, "non-smoker": Nonsmoker, "NS": Nonsmoker} {
		if got, err := ParseSmokerStatus(in); err != nil || got != want {
			t.Errorf("ParseSmokerStatus(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "pref", "preferred plus"} {
		if _, err := ParseUWClass(bad); err == nil {
			t.Errorf("ParseUWClass(%q) accepted", bad)
		}
	}
	for _, bad := range []string{"", "Y", "tobacco"} {
		if _, err := ParseSmokerStatus(bad); err == nil {
			t.Errorf("ParseSmokerStatus(%q) accepted", bad)
		}
	}
}

func TestMortalityTableAndImprovementVaryByPolicy(t *testing.T) {
	female, err := filepath.Abs("../testdata/tables/2015_preneed_basic_female_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	body := strings.NewReplacer(
		"  table: TABLE\n", "  table:\n    - {smoker: smoker, value: TABLE}\n    - {value: "+female+"}\n",
		"  improvement:\n    rate: 0.00\n    type: generational\n    base_year: 2000\n",
		"  improvement:\n    - {smoker: smoker, value: {rate: 0.02, type: static, base_year: 2010}}\n"+
			"    - {value: {rate: 0.01, type: generational, base_year: 2000}}\n",
	).Replace(validYAML)
	b, err := LoadBasis(writeBasis(t, body))
	if err != nil {
		t.Fatal(err)
	}
	smoker, err := b.For(Policy{Sex: Male, IssueAge: 50, Smoker: Smoker})
	if err != nil {
		t.Fatal(err)
	}
	nonsmoker, err := b.For(Policy{Sex: Male, IssueAge: 50, Smoker: Nonsmoker})
	if err != nil {
		t.Fatal(err)
	}
	if smoker.Mortality.Table.Qx(50, 1) != 0.0819 || nonsmoker.Mortality.Table.Qx(50, 1) != 0.05515 {
		t.Fatalf("tables: smoker q %v, nonsmoker q %v", smoker.Mortality.Table.Qx(50, 1), nonsmoker.Mortality.Table.Qx(50, 1))
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-15 }
	if r := smoker.Mortality.Qx(50, 1, 2030, 2026); !near(r.Improvement, math.Pow(0.98, 16)) {
		t.Fatalf("smoker improvement %v, want static 0.98^16", r.Improvement)
	}
	if r := nonsmoker.Mortality.Qx(50, 1, 2030, 2026); !near(r.Improvement, math.Pow(0.99, 30)) {
		t.Fatalf("nonsmoker improvement %v, want generational 0.99^30", r.Improvement)
	}
	if !b.HasImprovement() {
		t.Fatal("HasImprovement = false")
	}
}

const scaleCSV = `attained_age,calendar_year,rate
60,2020,0.010
60,2021,0.020
60,2022,0.030
61,2020,0.015
61,2021,0.025
61,2022,0.035
`

func TestImprovementScale(t *testing.T) {
	s, err := ReadImprovementScaleCSV("s", strings.NewReader(scaleCSV))
	if err != nil {
		t.Fatal(err)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-12*math.Max(1, math.Abs(b)) }
	mi := MortalityImprovement{Scale: s, Type: Generational, BaseYear: 2020}
	cases := []struct {
		age, year int
		want      float64
	}{
		{60, 2020, 1},
		{60, 2022, 0.98 * 0.97},
		{61, 2024, 0.975 * 0.965 * 0.965 * 0.965}, // years after 2022 use the 2022 column
		{70, 2021, 0.975},                         // ages beyond the table use the nearest age
		{60, 2018, 1 / (0.99 * 0.99)},             // before the base year, years before 2020 use the 2020 column
	}
	for _, c := range cases {
		if got := mi.Factor(c.age, c.year, 0); !near(got, c.want) {
			t.Errorf("factor(age %d, %d) = %v, want %v", c.age, c.year, got, c.want)
		}
	}
	mi.Type = Static
	if got := mi.Factor(60, 2040, 2022); !near(got, 0.98*0.97) {
		t.Errorf("static factor = %v, want improvement to the valuation year", got)
	}
	mi.BaseYear = 2021
	if got := mi.Factor(60, 2040, 2022); !near(got, 0.97) {
		t.Errorf("static factor from 2021 = %v, want 0.97", got)
	}

	for name, bad := range map[string]string{
		"an old layout":        "age,2020,2022\n60,0.01,0.01\n",
		"a year given twice":   "attained_age,calendar_year,rate\n60,2020,0.01\n60,2020,0.01\n",
		"rate of 100%":         "attained_age,calendar_year,rate\n60,2020,1.0\n",
		"year not a number":    "attained_age,calendar_year,rate\n60,ult,0.01\n",
		"no rows":              "attained_age,calendar_year,rate\n",
		"a key other than sex": "plan_code,attained_age,rate\nA,60,0.01\n",
	} {
		if _, err := ReadImprovementScaleCSV(name, strings.NewReader(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestLoadBasisWithImprovementScale(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "scale.csv"), []byte(scaleCSV), 0o644); err != nil {
		t.Fatal(err)
	}
	p := writeBasis(t, strings.Replace(validYAML, "    rate: 0.00\n", "    scale: "+filepath.Join(dir, "scale.csv")+"\n", 1))
	b, err := LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Male, IssueAge: 60})
	if err != nil {
		t.Fatal(err)
	}
	// Base year 2000; the 2020 column applies to 2001-2020. Attained age 61 in policy year 2.
	want := math.Pow(0.985, 20) * 0.975
	if r := pb.Mortality.Qx(60, 2, 2021, 2021); math.Abs(r.Improvement-want) > 1e-12 {
		t.Fatalf("improvement %v, want %v", r.Improvement, want)
	}
}

// Scale G2 rates (SOA tables 2583 male and 2584 female, ANB) at the ages the
// tests reach, entered by hand so the tests do not depend on the CSV parser.
var g2Rates = map[Sex]map[int]float64{
	Male: {50: 0.010, 51: 0.011, 52: 0.011, 53: 0.012, 54: 0.012, 55: 0.013,
		56: 0.013, 57: 0.014, 58: 0.014, 59: 0.015, 60: 0.015},
	Female: {50: 0.010, 51: 0.010, 52: 0.011, 53: 0.011, 54: 0.011, 55: 0.012,
		56: 0.012, 57: 0.012, 58: 0.012, 59: 0.013, 60: 0.013},
}

// g2Basis is the fixture basis with the preneed tables and Scale G2 by sex,
// improving from a 2025 base year.
func g2Basis(t *testing.T, improvementType string) *Basis {
	t.Helper()
	abs := func(p string) string {
		a, err := filepath.Abs(p)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	body := strings.NewReplacer(
		"  table: TABLE\n", "  table: "+abs("../tables/USA_Mortality/2015_preneed_basic_alb.csv")+"\n",
		"  improvement:\n    rate: 0.00\n    type: generational\n    base_year: 2000\n",
		"  improvement: {scale: "+abs("../tables/USA_Improvements/scale_g2_anb.csv")+", type: "+improvementType+", base_year: 2025}\n",
	).Replace(validYAML)
	b, err := LoadBasis(writeBasis(t, body))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Scale G2 has one rate per age, so improving from 2025 to year Y at
// attained age x gives (1 − G2(x))^(Y − 2025).
func TestScaleG2M50F50(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-14 }
	gen := g2Basis(t, "generational")
	static := g2Basis(t, "static")
	for _, sex := range []Sex{Male, Female} {
		p := Policy{Sex: sex, IssueAge: 50, PlanCode: "A1", UWClass: Standard, Smoker: Nonsmoker, Cohort: "test"}
		pb, err := gen.For(p)
		if err != nil {
			t.Fatal(err)
		}
		g2 := g2Rates[sex]
		// Issued in 2026, so policy year y runs through calendar year 2025 + y.
		for py := 1; py <= 11; py++ {
			age, year := 50+py-1, 2025+py
			r := pb.Mortality.Qx(50, py, year, 2026)
			want := math.Pow(1-g2[age], float64(year-2025))
			if !near(r.Improvement, want) || !near(r.Q, r.Table*want) {
				t.Errorf("%v50 policy year %d (age %d, %d): factor %.15f q %.15f, want %.15f q %.15f",
					sex, py, age, year, r.Improvement, r.Q, want, r.Table*want)
			}
		}
		if r := pb.Mortality.Qx(50, 1, 2025, 2026); r.Improvement != 1 {
			t.Errorf("%v50 in the base year: factor %v, want 1", sex, r.Improvement)
		}
		if r := pb.Mortality.Qx(50, 1, 2023, 2026); !near(r.Improvement, 1/((1-g2[50])*(1-g2[50]))) {
			t.Errorf("%v50 two years before the base year: factor %v", sex, r.Improvement)
		}

		// Static: improved to the 2026 valuation year and held there.
		spb, err := static.For(p)
		if err != nil {
			t.Fatal(err)
		}
		for py := 1; py <= 11; py++ {
			age := 50 + py - 1
			if r := spb.Mortality.Qx(50, py, 2025+py, 2026); !near(r.Improvement, 1-g2[age]) {
				t.Errorf("%v50 static policy year %d: factor %v, want %v", sex, py, r.Improvement, 1-g2[age])
			}
		}
	}
}

func TestPolicyYearLookups(t *testing.T) {
	pb := PolicyBasis{
		Lapse:       ExperienceLapse{ByPolicyYear: []float64{0.10, 0.08, 0.05}, Scalar: 1},
		PaidUpLapse: ExperienceLapse{ByPolicyYear: []float64{0.02}, Scalar: 1},
		CommissionItems: []PolicyCostItem{
			{On: OnPremium, Rate: 0.9, From: 1, To: 1},
			{On: OnPremium, ByYear: RepeatingVector{0.05, 0.02}, HasByYear: true, From: 2}, // policy years 2, 3, ...
		},
	}
	// The last rate holds for every later year.
	for _, c := range []struct {
		py                        int
		lapse, paidUp, commission float64
	}{
		{1, 0.10, 0.02, 0.9},
		{2, 0.08, 0.02, 0.05},
		{3, 0.05, 0.02, 0.02},
		{4, 0.05, 0.02, 0.02},
		{50, 0.05, 0.02, 0.02},
	} {
		if got := pb.Lapse.Wx(c.py).W; got != c.lapse {
			t.Errorf("Lapse(%d) = %v, want %v", c.py, got, c.lapse)
		}
		if got := pb.PaidUpLapse.Wx(c.py).W; got != c.paidUp {
			t.Errorf("PaidUpLapse(%d) = %v, want %v", c.py, got, c.paidUp)
		}
		if got := pb.CommissionRate(c.py); got != c.commission {
			t.Errorf("CommissionRate(%d) = %v, want %v", c.py, got, c.commission)
		}
	}

	var empty PolicyBasis
	if empty.Lapse.Wx(5).W != 0 || empty.PaidUpLapse.Wx(5).W != 0 || empty.CommissionRate(5) != 0 {
		t.Error("empty rate lists should give 0")
	}
}

func TestWxScalarAndAdditive(t *testing.T) {
	l := ExperienceLapse{ByPolicyYear: []float64{0.10, 0.05}, Scalar: 1.5, Additive: 0.01}
	if r := l.Wx(1); r.Base != 0.10 || math.Abs(r.W-0.16) > 1e-15 {
		t.Fatalf("year 1: %+v, want w 0.16", r)
	}
	if r := l.Wx(9); math.Abs(r.W-0.085) > 1e-15 {
		t.Fatalf("year 9 (last rate repeats): %+v, want w 0.085", r)
	}
	if r := (ExperienceLapse{Scalar: 1, Additive: 0.02}).Wx(1); r.W != 0.02 {
		t.Fatalf("additive with no rates: %+v, want 0.02", r)
	}
	if r := (ExperienceLapse{ByPolicyYear: []float64{0.9}, Scalar: 2}).Wx(1); r.W != 1 {
		t.Fatalf("cap: %v, want 1", r.W)
	}
	if r := (ExperienceLapse{ByPolicyYear: []float64{0.01}, Scalar: 1, Additive: -0.05}).Wx(1); r.W != 0 {
		t.Fatalf("floor: %v, want 0", r.W)
	}
	if got := (&ExperienceLapse{Monthly: UDD}).MonthlyW(0.12, 0); got != 0.01 {
		t.Fatalf("udd monthly %v, want 0.01", got)
	}
	if got, want := (&ExperienceLapse{Monthly: UDD}).MonthlyW(0.12, 11), 0.01/(1-11*0.01); math.Abs(got-want) > 1e-15 {
		t.Fatalf("udd monthly, month 11: %v, want %v", got, want)
	}
	if got := (&ExperienceLapse{}).MonthlyW(0.12, 5); got != Monthly(0.12) {
		t.Fatalf("exponential monthly %v, want %v", got, Monthly(0.12))
	}
	// UDD lapses through a schedule: an unskewed year leaves exactly 1 − w;
	// a skewed one keeps its own formula (also exact on the year).
	for _, skew := range []float64{0, 0.4} {
		s := (ExperienceLapse{ByPolicyYear: []float64{0.12}, Scalar: 1, Monthly: UDD, Skew: []float64{skew}}).Schedule()
		surv := 1.0
		for m := 0; m < 12; m++ {
			_, wm := s.Month(m)
			surv *= 1 - wm
		}
		if math.Abs(surv-0.88) > 1e-12 {
			t.Fatalf("udd lapses, skew %v: persisting %v, want 0.88", skew, surv)
		}
	}
}

func TestLoadBasisLapseScalarsByGroup(t *testing.T) {
	body := strings.Replace(validYAML, "rpu_election:", `lapse_scalar:
  - {sex: male, value: 1.2}
  - {value: 1.0}
lapse_additive: 0.01
paid_up_lapse_scalar: 0.5
paid_up_lapse_additive: 0.002
lapse_monthly_conversion: udd
rpu_election:`, 1)
	b, err := LoadBasis(writeBasis(t, body))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Male, IssueAge: 50})
	if err != nil {
		t.Fatal(err)
	}
	want := ExperienceLapse{ByPolicyYear: pb.Lapse.ByPolicyYear, Scalar: 1.2, Additive: 0.01, Monthly: UDD, Skew: []float64{}}
	wantPU := ExperienceLapse{ByPolicyYear: pb.PaidUpLapse.ByPolicyYear, Scalar: 0.5, Additive: 0.002, Monthly: UDD}
	if !reflect.DeepEqual(pb.Lapse, want) || !reflect.DeepEqual(pb.PaidUpLapse, wantPU) {
		t.Fatalf("lapse %+v paid-up %+v", pb.Lapse, pb.PaidUpLapse)
	}
	if pb, _ := b.For(Policy{Sex: Female, IssueAge: 50}); pb.Lapse.Scalar != 1 {
		t.Fatalf("female lapse scalar %v, want 1", pb.Lapse.Scalar)
	}
	for name, c := range map[string]struct{ from, to, key string }{
		"negative scalar": {"{sex: male, value: 1.2}", "{sex: male, value: -1.2}", "lapse.scalar"},
		"additive of 1":   {"paid_up_lapse_additive: 0.002", "paid_up_lapse_additive: 1", "paid_up_lapse.additive"},
		"bad monthly":     {"lapse_monthly_conversion: udd", "lapse_monthly_conversion: x", "lapse.monthly_conversion"},
	} {
		if _, err := LoadBasis(writeBasis(t, strings.Replace(body, c.from, c.to, 1))); err == nil || !strings.Contains(err.Error(), c.key) {
			t.Errorf("%s: err %v, want mention of %s", name, err, c.key)
		}
	}
}

func TestMonthly(t *testing.T) {
	for _, annual := range []float64{0, 0.05, 0.5, 1} {
		m := Monthly(annual)
		if survived := math.Pow(1-m, 12); math.Abs(survived-(1-annual)) > 1e-15 {
			t.Errorf("Monthly(%v) = %v: 12 months survive %v, want %v", annual, m, survived, 1-annual)
		}
	}
}

const pltYAML = `post_level_term:
  art_premium_per_1000:
    - {sex: male,   value: {start_age: 40, rates: [5, 6, 7]}}
    - {sex: female, value: {start_age: 41, rates: [4, 5]}}
  shock_lapse_per_jump_ratio: 0.03
  shock_lapse_max: 0.9
  deterioration_effectiveness: 1.0
`

func TestLoadPostLevelTerm(t *testing.T) {
	b, err := LoadBasis(writeBasis(t, validYAML+pltYAML))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Female, IssueAge: 30})
	if err != nil {
		t.Fatal(err)
	}
	p := pb.PLT
	if p == nil || p.ART.StartAge != 41 || p.ART.EndAge() != 42 || p.DeteriorationEffectiveness != 1 {
		t.Fatalf("resolved %+v", p)
	}
	// The shock lapse resolves into the lapse module.
	if s := pb.Lapse.Shock; s == nil || s.Max != 0.9 || s.Mode != FirstJump || pb.PaidUpLapse.Shock != nil {
		t.Fatalf("shock lapse %+v", s)
	}
	if r, ok := p.ART.Rate(42); !ok || r != 5 {
		t.Fatalf("rate at 42: %v %v", r, ok)
	}
	if _, ok := p.ART.Rate(40); ok {
		t.Fatal("rate below the scale")
	}

	// No block: no post-level term.
	b, err = LoadBasis(writeBasis(t, validYAML))
	if err != nil {
		t.Fatal(err)
	}
	if pb, _ := b.For(Policy{Sex: Male, IssueAge: 30}); b.PostLevelTerm != nil || pb.PLT != nil {
		t.Fatal("post-level term without a block")
	}

	for name, c := range map[string]struct{ body, want string }{
		"typo key":      {strings.Replace(pltYAML, "shock_lapse_max", "shock_lapse_cap", 1), "shock_lapse_cap"},
		"max of 1":      {strings.Replace(pltYAML, "0.9", "1.0", 1), "shock_lapse_max = 1"},
		"effectiveness": {strings.Replace(pltYAML, "effectiveness: 1.0", "effectiveness: 1.5", 1), "deterioration_effectiveness = 1.5"},
		"negative rate": {strings.Replace(pltYAML, "[5, 6, 7]", "[5, -6, 7]", 1), "rates[1] (age 41)"},
	} {
		if _, err := LoadBasis(writeBasis(t, validYAML+c.body)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}

func TestShockLapseAndDeterioration(t *testing.T) {
	p := &ShockLapse{PerJumpRatio: 0.03, Max: 0.9}
	for _, c := range []struct{ jump, want float64 }{{0, 0}, {1, 0}, {5, 0.12}, {10, 0.27}, {30, 0.87}, {50, 0.9}, {math.Inf(1), 0.9}} {
		if got := p.Rate(c.jump); math.Abs(got-c.want) > 1e-15 {
			t.Errorf("Rate(%v) = %v, want %v", c.jump, got, c.want)
		}
	}
	// Which jumps shock-lapse, by mode; none without a shock lapse.
	for _, c := range []struct {
		mode               JumpLapseMode
		wantFirst, wantNot float64
	}{{"", 0.12, 0}, {FirstJump, 0.12, 0}, {EveryJump, 0.12, 0.12}, {NoJumpLapse, 0, 0}} {
		p.Mode = c.mode
		s := ExperienceLapse{Shock: p}.Schedule()
		if f, n := s.Shock(5, true), s.Shock(5, false); math.Abs(f-c.wantFirst) > 1e-15 || math.Abs(n-c.wantNot) > 1e-15 {
			t.Errorf("mode %q: first jump %v, later %v; want %v and %v", c.mode, f, n, c.wantFirst, c.wantNot)
		}
	}
	if s := (ExperienceLapse{}).Schedule(); s.Shock(5, true) != 0 {
		t.Error("shock lapse with no ShockLapse")
	}

	// Deaths are conserved: lapsers at their mix of rates plus persisters at
	// the deteriorated rate equal the whole group at the base rate.
	for _, c := range []struct{ qBase, qSel, s, e float64 }{
		{0.01, 0.002, 0.3, 1}, {0.02, 0.005, 0.6, 0.5}, {0.05, 0.03, 0.15, 0.8},
	} {
		q := DeterioratedQ(c.qBase, c.qSel, c.s, c.e)
		lapsers := c.s * (c.e*c.qSel + (1-c.e)*c.qBase)
		if total := lapsers + (1-c.s)*q; math.Abs(total-c.qBase) > 1e-15 || q <= c.qBase {
			t.Errorf("%+v: q %v, total deaths %v, want %v", c, q, total, c.qBase)
		}
	}
	if DeterioratedQ(0.01, 0.002, 0, 1) != 0.01 || DeterioratedQ(0.01, 0.002, 0.3, 0) != 0.01 {
		t.Error("no shock or no effectiveness should leave q unchanged")
	}
	if DeterioratedQ(0.01, 0.02, 0.3, 1) != 0.01 {
		t.Error("select above base should add nothing")
	}
	if DeterioratedQ(0.5, 0, 0.8, 1) != 1 {
		t.Error("q should cap at 1")
	}
}

// An ultimate-only table (age,ultimate) gives the rate at the attained age.
func TestUltimateOnlyTable(t *testing.T) {
	tbl, err := ReadSelectUltimateCSV("ult", strings.NewReader("attained_age,rate\n60,0.01\n61,0.02\n62,0.03\n"))
	if err != nil {
		t.Fatal(err)
	}
	if tbl.SelectPeriod != 0 || tbl.Qx(60, 1) != 0.01 || tbl.Qx(60, 3) != 0.03 || tbl.Qx(61, 1) != 0.02 || tbl.Qx(60, 9) != 0.03 {
		t.Fatalf("select period %d, rates %v %v %v", tbl.SelectPeriod, tbl.Qx(60, 1), tbl.Qx(60, 3), tbl.Qx(61, 1))
	}
}

const cashValuesYAML = `cash_values:
  - {plan: WL, value: {greatest_of: [{nonforfeiture_minimum: {}}, {pct_of_face: {label: table, by_policy_year: [0, 0.02, 0.05], interpolate: true}}]}}
  - {value: {nonforfeiture_minimum: {}}}
`

func TestLoadCashValues(t *testing.T) {
	b, err := LoadBasis(writeBasis(t, validYAML+cashValuesYAML))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Male, IssueAge: 40, PlanCode: "WL"})
	if err != nil {
		t.Fatal(err)
	}
	cv := pb.CashValues
	if cv == nil || cv.Kind != CVGreatestOf || len(cv.Of) != 2 || cv.Of[0].Kind != CVNonforfeitureMinimum {
		t.Fatalf("WL cash values %+v", cv)
	}
	if tbl := cv.Of[1]; tbl.Kind != CVPctOfFace || tbl.Label != "table" || !tbl.Interpolate || len(tbl.ByPolicyYear) != 3 || tbl.ByPolicyYear[2] != 0.05 {
		t.Fatalf("WL table %+v", tbl)
	}
	if pb, _ := b.For(Policy{Sex: Male, IssueAge: 40, PlanCode: "T10"}); pb.CashValues == nil || pb.CashValues.Kind != CVNonforfeitureMinimum {
		t.Fatalf("other plans %+v", pb.CashValues)
	}

	// No block: no cash values.
	b, err = LoadBasis(writeBasis(t, validYAML))
	if err != nil {
		t.Fatal(err)
	}
	if pb, _ := b.For(Policy{Sex: Male, IssueAge: 40}); pb.CashValues != nil {
		t.Fatal("cash values without a block")
	}

	for name, c := range map[string]struct{ body, want string }{
		"no kind":     {"cash_values: {}\n", "give one of nonforfeiture_minimum"},
		"two kinds":   {"cash_values: {nonforfeiture_minimum: {}, pct_of_face: {by_policy_year: [0.1]}}\n", "one kind of cash value"},
		"empty group": {"cash_values: {greatest_of: []}\n", "at least one cash value"},
		"no shares":   {"cash_values: {pct_of_face: {interpolate: true}}\n", "give by_policy_year"},
		"negative":    {"cash_values: {least_of: [{pct_of_face: {by_policy_year: [0.1, -0.2]}}]}\n", "least_of: 1: pct_of_face: by_policy_year[1] = -0.2"},
		"typo kind":   {"cash_values: {pct_of_fac: {by_policy_year: [0.1]}}\n", "pct_of_fac"},
		"typo key":    {"cash_values: {pct_of_face: {by_year: [0.1]}}\n", "by_year"},
		"rule":        {"cash_values:\n  - {plan: WL, value: {greatest_of: []}}\n  - {value: {nonforfeiture_minimum: {}}}\n", "rule 1"},
	} {
		if _, err := LoadBasis(writeBasis(t, validYAML+c.body)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}

const deathBenefitYAML = `death_benefit:
  - {plan: DT, value: {face_by_policy_year: [1, 0.8, 0.6]}}
  - {value: {face_growth: {basis: simple, step: annual, to_policy_year: 10, max_multiple: 1.5}}}
`

func TestLoadDeathBenefit(t *testing.T) {
	b, err := LoadBasis(writeBasis(t, validYAML+deathBenefitYAML))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Male, IssueAge: 40, PlanCode: "DT"})
	if err != nil {
		t.Fatal(err)
	}
	if db := pb.DeathBenefit; db == nil || len(db.FaceByPolicyYear) != 3 || db.FaceByPolicyYear[1] != 0.8 || db.Simple {
		t.Fatalf("DT death benefit %+v", db)
	}
	pb, _ = b.For(Policy{Sex: Male, IssueAge: 40, PlanCode: "WL"})
	if db := pb.DeathBenefit; db == nil || !db.Simple || !db.Annual || db.ToPolicyYear != 10 || db.MaxMultiple != 1.5 || db.FaceByPolicyYear != nil {
		t.Fatalf("WL death benefit %+v", db)
	}

	// Defaults: compound, monthly.
	b, err = LoadBasis(writeBasis(t, validYAML+"death_benefit: {face_growth: {}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if pb, _ := b.For(Policy{Sex: Male, IssueAge: 40}); pb.DeathBenefit == nil || pb.DeathBenefit.Simple || pb.DeathBenefit.Annual {
		t.Fatalf("defaults %+v", pb.DeathBenefit)
	}
	// No block: no death benefit spec.
	b, err = LoadBasis(writeBasis(t, validYAML))
	if err != nil {
		t.Fatal(err)
	}
	if pb, _ := b.For(Policy{Sex: Male, IssueAge: 40}); pb.DeathBenefit != nil {
		t.Fatal("death benefit without a block")
	}

	for name, c := range map[string]struct{ body, want string }{
		"empty":     {"death_benefit: {}\n", "give one of face_growth or face_by_policy_year"},
		"both":      {"death_benefit: {face_growth: {}, face_by_policy_year: [1]}\n", "not both"},
		"no years":  {"death_benefit: {face_by_policy_year: []}\n", "multiple for each policy year"},
		"negative":  {"death_benefit: {face_by_policy_year: [1, -0.5]}\n", "face_by_policy_year[1] = -0.5"},
		"basis":     {"death_benefit: {face_growth: {basis: linear}}\n", "compound or simple"},
		"step":      {"death_benefit: {face_growth: {step: weekly}}\n", "monthly or annual"},
		"to year":   {"death_benefit: {face_growth: {to_policy_year: -1}}\n", "to_policy_year"},
		"typo key":  {"death_benefit: {face_growth: {cap: 2}}\n", "cap"},
		"typo kind": {"death_benefit: {face_grwth: {}}\n", "face_grwth"},
		"rule":      {"death_benefit:\n  - {plan: DT, value: {}}\n  - {value: {face_growth: {}}}\n", "rule 1"},
	} {
		if _, err := LoadBasis(writeBasis(t, validYAML+c.body)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}

// Premium tax and the % of AV commission and maintenance rates are optional,
// default to 0, and can vary by policy.
func TestLoadExpensesPremiumTaxAndAV(t *testing.T) {
	b, err := LoadBasis(writeBasis(t, validYAML))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Male, IssueAge: 40})
	if err != nil {
		t.Fatal(err)
	}
	if pb.PremiumTax != 0 || SumAt(pb.ExpenseItems, OnAccountValue, 1) != 0 || pb.CommissionRateAV(1) != 0 || pb.CommissionRateAV(5) != 0 {
		t.Fatalf("defaults: %+v", pb)
	}

	body := strings.Replace(validYAML, "commissions:\n", "    - name: Maintenance share of account value\n      charged_on: account_value\n      rate:\n        - {plan: UL, value: 0.002}\n        - {value: 0}\n  premium_tax: 0.0235\ncommissions:\n", 1)
	body = strings.Replace(body, "      from_policy_year: 2\n",
		"      from_policy_year: 2\n    - {charged_on: account_value, rate: 0.01, to_policy_year: 1}\n    - {charged_on: account_value, rate_by_policy_year: [0.0025, 0.005], from_policy_year: 2}\n", 1)
	if b, err = LoadBasis(writeBasis(t, body)); err != nil {
		t.Fatal(err)
	}
	ul, _ := b.For(Policy{Sex: Male, IssueAge: 40, PlanCode: "UL"})
	wl, _ := b.For(Policy{Sex: Male, IssueAge: 40, PlanCode: "WL"})
	if ul.PremiumTax != 0.0235 || SumAt(ul.ExpenseItems, OnAccountValue, 1) != 0.002 || SumAt(wl.ExpenseItems, OnAccountValue, 1) != 0 {
		t.Fatalf("premium tax %v, %% of AV %v (UL) %v (WL)", ul.PremiumTax, SumAt(ul.ExpenseItems, OnAccountValue, 1), SumAt(wl.ExpenseItems, OnAccountValue, 1))
	}
	for py, want := range map[int]float64{1: 0.01, 2: 0.0025, 3: 0.005, 10: 0.005} {
		if got := ul.CommissionRateAV(py); got != want {
			t.Errorf("AV commission in policy year %d: %v, want %v", py, got, want)
		}
	}
	if ul.CommissionRate(1) != 0.9 || ul.CommissionRate(3) != 0.02 {
		t.Error("premium commission rates changed")
	}

	for name, c := range map[string]struct{ from, to, want string }{
		"premium tax":   {"commissions:\n", "  premium_tax: 1.5\ncommissions:\n", "expenses.premium_tax"},
		"maint % AV":    {"commissions:\n", "    - {charged_on: account_value, rate: -0.01}\ncommissions:\n", "expenses.items[5].rate"},
		"upfront % AV":  {"      to_policy_year: 1\n", "      to_policy_year: 1\n    - {charged_on: account_value, rate: 2}\n", "commissions.items[1].rate"},
		"trail % AV":    {"      to_policy_year: 1\n", "      to_policy_year: 1\n    - {charged_on: account_value, rate_by_policy_year: [0.01, -1]}\n", "commissions.items[1].rate_by_policy_year[1]"},
		"typo prem tax": {"commissions:\n", "  premium_taxes: 0.02\ncommissions:\n", "premium_taxes"},
		"both rates":    {"      rate: 0.9\n", "      rate: 0.9\n      rate_by_policy_year: [0.1]\n", "give one"},
		"bad base":      {"      rate: 0.9\n", "      rate: 0.9\n      charged_on: per_unit\n", "charged_on"},
	} {
		if _, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, c.from, c.to, 1))); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}

const accountValueYAML = `account_value:
  crediting:
    guarantee_months: 12
    stub: {rate: 0.04}
    issue: {rate: 0.045}
    renewal: {rate: 0.035}
    floor: 0.01
  surrender_charge_by_policy_year:
    - {plan: SP5, value: [0.06, 0.05]}
    - {value: [0.07]}
`

func TestLoadAccountValue(t *testing.T) {
	b, err := loadFixture(t, writeBasis(t, validYAML+accountValueYAML))
	if err != nil {
		t.Fatal(err)
	}
	av := b.AccountValue
	pb, err := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "SP5"})
	if err != nil {
		t.Fatal(err)
	}
	if av == nil || av.PremiumType != SinglePremium || av.Scenario != 1 || av.InterestRates != nil || pb.AccountValue.Crediting.Issue.Rate != 0.045 ||
		pb.AccountValue.Crediting.Renewal.Scalar != 1 || pb.AccountValue.Crediting.Ceiling != nil || pb.AccountValue.Terms.MinimumCashValue != (AVMinimumCashValue{}) ||
		pb.AccountValue.MVA != nil || pb.Lapse.Dynamic != nil || b.ReadsScenario() {
		t.Fatalf("account value %+v", av)
	}
	if !slices.Equal(pb.AccountValue.SurrenderCharge, []float64{0.06, 0.05}) || len(pb.AccountValue.PartialWithdrawal) != 0 {
		t.Fatalf("SP5 account value %+v", pb.AccountValue)
	}

	// The shipped fixture reads its renewal rate from the scenario file.
	b, err = loadFixture(t, "../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if pb, _ := b.For(Policy{Sex: Male, IssueAge: 60}); pb.AccountValue.Crediting.Renewal.Tenor != "5y" || pb.AccountValue.Crediting.Renewal.Spread != -0.01 ||
		b.AccountValue.InterestRates == nil || !b.ReadsScenario() {
		t.Fatalf("fixture renewal %+v", pb.AccountValue.Crediting.Renewal)
	}
	if b, err := loadFixture(t, writeBasis(t, validYAML+strings.Replace(accountValueYAML, "account_value:\n", "account_value:\n  premium_type: Flexible\n", 1))); err != nil || b.AccountValue.PremiumType != FlexiblePremium {
		t.Fatalf("flexible premium: %v", err)
	}

	for name, c := range map[string]struct{ base, body, want string }{
		"no charges":     {validYAML, strings.Replace(accountValueYAML, "surrender_charge_by_policy_year", "x_surrender", 1), "x_surrender"},
		"rate and tenor": {validYAML, strings.Replace(accountValueYAML, "{rate: 0.035}", "{rate: 0.035, tenor: 5y}", 1), "renewal: give a rate or a tenor, not both"},
		"spread":         {validYAML, strings.Replace(accountValueYAML, "{rate: 0.035}", "{rate: 0.035, spread: 0.01}", 1), "scalar and spread apply to a scenario tenor"},
		"no scenarios":   {validYAML, strings.Replace(accountValueYAML, "{rate: 0.035}", "{tenor: 5y}", 1), "so give projection.scenarios.interest"},
		"unknown tenor":  {validYAML, strings.Replace(accountValueYAML, "{rate: 0.035}", "{tenor: 7y}", 1), "tenor 7y is not in"},
		"premium type":   {validYAML, strings.Replace(accountValueYAML, "account_value:\n", "account_value:\n  premium_type: periodic\n", 1), `premium_type "periodic" must be single or flexible`},
		"charge share":   {validYAML, strings.Replace(accountValueYAML, "[0.07]", "[1.07]", 1), "surrender_charge_by_policy_year[0] = 1.07"},
		"floor":          {validYAML, strings.Replace(accountValueYAML, "floor: 0.01", "floor: 0.05\n    ceiling: 0.03", 1), "below the floor"},
	} {
		var opts LoadOptions
		if name == "unknown tenor" { // the projection's file
			opts = scenarioOptions(t, "interest_scenarios.yaml", "")
		}
		if _, err := LoadBasisWith(writeBasis(t, c.base+c.body), opts); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}

// free_withdrawal_on_full_surrender is true unless the file says false (as
// the GUI writes it, a string too).
func TestLoadFreeWithdrawalOnFullSurrender(t *testing.T) {
	contract := func(extra string) string {
		return strings.Replace(accountValueYAML, "  surrender_charge_by_policy_year:\n    - {plan: SP5, value: [0.06, 0.05]}\n    - {value: [0.07]}\n",
			"  contract:\n    free_withdrawal: 0.05\n"+extra+"    surrender_charge_by_policy_year: [0.07]\n", 1)
	}
	for _, c := range []struct {
		extra       string
		partialOnly bool
	}{{"", false}, {"    free_withdrawal_on_full_surrender: true\n", false}, {"    free_withdrawal_on_full_surrender: false\n", true},
		{"    free_withdrawal_on_full_surrender: \"false\"\n", true}} {
		b, err := LoadBasis(writeBasis(t, validYAML+contract(c.extra)))
		if err != nil {
			t.Fatalf("%q: %v", c.extra, err)
		}
		if av := b.AccountValue; !slices.Equal(av.FreeWithdrawal.Values(), []float64{0.05}) || av.FreeWithdrawalPartialOnly != c.partialOnly {
			t.Errorf("%q: free withdrawal %v, partial only %v", c.extra, av.FreeWithdrawal.Values(), av.FreeWithdrawalPartialOnly)
		}
	}
	if _, err := LoadBasis(writeBasis(t, validYAML+contract("    free_withdrawal_on_full_surrender: sometimes\n"))); err == nil ||
		!strings.Contains(err.Error(), `"sometimes" must be true or false`) {
		t.Errorf("a bad value: %v", err)
	}
}

// The free withdrawal can vary by policy, for an FDA and an FIA; left out,
// it is 10% for every policy.
func TestLoadFreeWithdrawalByPlan(t *testing.T) {
	byPlan := "    free_withdrawal:\n      - {plan: SP5, value: 0.15}\n      - {value: 0.05}\n"
	contract := func(free string) string {
		return strings.Replace(accountValueYAML, "  surrender_charge_by_policy_year:\n    - {plan: SP5, value: [0.06, 0.05]}\n    - {value: [0.07]}\n",
			"  contract:\n"+free+"    surrender_charge_by_policy_year: [0.07]\n", 1)
	}
	for _, c := range []struct {
		free         string
		sp5, another float64
	}{{byPlan, 0.15, 0.05}, {"", DefaultFreeWithdrawal, DefaultFreeWithdrawal}, {"    free_withdrawal: 0\n", 0, 0}} {
		b, err := LoadBasis(writeBasis(t, validYAML+contract(c.free)))
		if err != nil {
			t.Fatalf("%q: %v", c.free, err)
		}
		for plan, want := range map[string]float64{"SP5": c.sp5, "SP7": c.another} {
			pb, err := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: plan})
			if err != nil {
				t.Fatal(err)
			}
			if pb.AccountValue.FreeWithdrawal != want {
				t.Errorf("%q, plan %s: free withdrawal %v, want %v", c.free, plan, pb.AccountValue.FreeWithdrawal, want)
			}
		}
	}
	for name, c := range map[string]struct{ free, want string }{
		"outside [0, 1]": {"    free_withdrawal:\n      - {plan: SP5, value: 1.5}\n      - {value: 0.05}\n", "account_value.contract.free_withdrawal = 1.5 is outside [0, 1]"},
		"no rule":        {"    free_withdrawal:\n      - {plan: SP5, value: 0.15}\n", "account_value.contract.free_withdrawal: no rule matches"},
	} {
		b, err := LoadBasis(writeBasis(t, validYAML+contract(c.free)))
		if err == nil {
			_, err = b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "SP7"})
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}

	// An FIA's resolves the same way (the contract terms are shared).
	free := Varying[float64]{rules: []rule[float64]{{when: match{plans: []string{"SP5"}, ageMax: -1}, value: 0.15}, {when: matchAll, value: 0.05}}}
	fia := &FixedIndexedAnnuity{ContractTerms: ContractTerms{FreeWithdrawal: free}}
	for plan, want := range map[string]float64{"SP5": 0.15, "SP7": 0.05} {
		if pf, err := fia.For(Policy{Sex: Male, IssueAge: 60, PlanCode: plan}); err != nil || pf.FreeWithdrawal != want {
			t.Errorf("FIA plan %s: free withdrawal %v (%v), want %v", plan, pf, err, want)
		}
	}
}

// Crediting rules, the MVA and dynamic lapse can vary by policy, and their
// errors name their keys.
func TestLoadFDAVaryingCreditingMVADynamicLapse(t *testing.T) {
	file := scenarioOptions(t, "interest_scenarios.yaml", "")
	crediting := `  crediting:
    - {plan: MYGA5, value: {guarantee_months: 60, stub: {rate: 0.05}, issue: {rate: 0.055}, renewal: {tenor: 5y, spread: -0.01}, floor: 0.01}}
    - {value: {guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.045}, renewal: {rate: 0.035}, floor: 0.01}}
`
	mva := `  market_value_adjustment:
    - {plan: MYGA5, value: {formula: Linear, limit_to_surrender_charge: true, period_months: 60, renews: true, current_rate: {tenor: 5y}, floor: -0.1, cap: 0.1}}
    - {value: {period_months: 12, current_rate: {rate: 0.04}}}
`
	dyn := `dynamic_lapse:
  - {plan: MYGA5, value: {market_rate: {tenor: 5y, spread: -0.005}, sensitivity: 10, floor: 0.5, cap: 3}}
  - {value: {market_rate: {rate: 0.04}, sensitivity: 5, floor: 1, cap: 2}}
`
	av := "account_value:\n" + crediting + mva +
		"  surrender_charge_by_policy_year: [0.07]\n"
	b, err := LoadBasisWith(writeBasis(t, validYAML+av+dyn), file)
	if err != nil {
		t.Fatal(err)
	}
	myga, err := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "MYGA5"})
	if err != nil {
		t.Fatal(err)
	}
	other, _ := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "SP7"})
	if c := myga.AccountValue.Crediting; c.GuaranteeMonths != 60 || c.Renewal.Tenor != "5y" || c.Renewal.Scalar != 1 || c.Renewal.Spread != -0.01 {
		t.Errorf("MYGA5 crediting %+v", c)
	}
	if c := other.AccountValue.Crediting; c.GuaranteeMonths != 12 || c.Renewal.Rate != 0.035 {
		t.Errorf("other crediting %+v", c)
	}
	if m := myga.AccountValue.MVA; m == nil || m.PeriodMonths != 60 || !m.Renews || m.Market.Tenor != "5y" || *m.Floor != -0.1 || *m.Cap != 0.1 ||
		m.Formula != MVALinear || !m.LimitToSurrenderCharge {
		t.Errorf("MYGA5 MVA %+v", m)
	}
	if m := other.AccountValue.MVA; m == nil || m.PeriodMonths != 12 || m.Renews || m.Market.Rate != 0.04 || m.Floor != nil || m.Cap != nil ||
		m.Formula != MVAStandard || m.LimitToSurrenderCharge {
		t.Errorf("other MVA %+v", m)
	}
	if d := myga.Lapse.Dynamic; d == nil || d.Market.Tenor != "5y" || d.Market.Spread != -0.005 || d.Sensitivity != 10 || d.Floor != 0.5 || d.Cap != 3 {
		t.Errorf("MYGA5 dynamic lapse %+v", d)
	}
	if d := other.Lapse.Dynamic; d == nil || d.Market.Rate != 0.04 || other.PaidUpLapse.Dynamic != nil {
		t.Errorf("other dynamic lapse %+v", d)
	}
	if !b.ReadsScenario() {
		t.Error("reads no scenario")
	}

	flat := accountValueYAML
	dynFlat := "dynamic_lapse: {market_rate: {tenor: 5y}, sensitivity: 10, floor: 0.5, cap: 3}\n"
	mvaFlat := "  market_value_adjustment: {period_months: 12, market_rate: {tenor: 5y}}\n"
	for name, c := range map[string]struct{ body, want string }{
		"crediting typo":   {strings.Replace(av, "floor: 0.01}}\n    - {value", "floor: 0.01, flor: 0}}\n    - {value", 1) + dyn, "flor"},
		"crediting tenor":  {strings.Replace(av, "renewal: {tenor: 5y,", "renewal: {tenor: 7y,", 1), "account_value.crediting.renewal: tenor 7y is not in"},
		"mva zero period":  {flat + "  market_value_adjustment: {period_months: 0, market_rate: {rate: 0.04}}\n", "period_months = 0 must be at least 1"},
		"mva bounds":       {flat + "  market_value_adjustment: {period_months: 12, market_rate: {rate: 0.04}, floor: 0.1, cap: 0}\n", "floor = 0.1 is above the cap 0"},
		"mva tenor":        {flat + strings.Replace(mvaFlat, "5y", "7y", 1), "market_value_adjustment.market_rate: tenor 7y is not in"},
		"mva no scenarios": {accountValueYAML + mvaFlat, "market_value_adjustment.market_rate reads a tenor, so give projection.scenarios.interest"},
		"mva not the guarantee period": {flat + "  market_value_adjustment: {period_months: 60, market_rate: {rate: 0.04}}\n",
			"account_value.contract.market_value_adjustment.period_months is 60 but account_value.crediting.guarantee_months is 12"},
		"mva both rate keys": {flat + "  market_value_adjustment: {period_months: 12, market_rate: {rate: 0.04}, current_rate: {rate: 0.04}}\n", "current_rate is the deprecated name of market_rate"},
		"mva typo":           {flat + "  market_value_adjustment: {period_months: 12, market_rate: {rate: 0.04}, renew: true}\n", "renew"},
		"mva formula":        {flat + "  market_value_adjustment: {formula: ratio, period_months: 12, market_rate: {rate: 0.04}}\n", `account_value.contract.market_value_adjustment.formula "ratio" must be standard`},
		"mva limit":          {flat + "  market_value_adjustment: {limit_to_surrender_charge: maybe, period_months: 12, market_rate: {rate: 0.04}}\n", "limit_to_surrender_charge"},
		"dyn no scenarios":   {accountValueYAML + dynFlat, "lapse.dynamic.market_rate reads a tenor, so give projection.scenarios.interest"},
		"dyn tenor":          {flat + strings.Replace(dynFlat, "5y", "7y", 1), "lapse.dynamic.market_rate: tenor 7y is not in"},
		"dyn cap":            {flat + "dynamic_lapse: {market_rate: {rate: 0.04}, sensitivity: 1, floor: 0.5, cap: 0.4}\n", "cap 0.4 must not be below the floor 0.5"},
		"dyn floor":          {flat + "dynamic_lapse: {market_rate: {rate: 0.04}, sensitivity: 1, floor: -1, cap: 2}\n", "floor = -1 must not be negative"},
		"dyn typo":           {flat + "dynamic_lapse: {market_rate: {rate: 0.04}, sensitivty: 1, floor: 0.5, cap: 2}\n", "sensitivty"},
	} {
		opts := file // the projection's file, but where the case has none
		if strings.HasSuffix(name, "no scenarios") {
			opts = LoadOptions{}
		}
		if _, err := LoadBasisWith(writeBasis(t, validYAML+c.body), opts); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}

// Dynamic lapse multiplies the annual rate by 1 + sensitivity × (market −
// credited), held between the floor and cap, before the monthly conversion
// and skew; with no dynamic lapse, or a factor of 1, it is Month.
func TestDynamicLapse(t *testing.T) {
	d := &DynamicLapse{Market: scenarios.RateSource{Rate: 0.05}, Sensitivity: 10, Floor: 0.5, Cap: 3}
	for _, c := range []struct{ credited, market, want float64 }{
		{0.04, 0.05, 1.1}, {0.05, 0.05, 1}, {0.06, 0.05, 0.9}, {0.10, 0.05, 0.5}, {0, 0.5, 3},
	} {
		if f := d.Factor(c.credited, c.market); math.Abs(f-c.want) > 1e-12 {
			t.Errorf("credited %v, market %v: factor %v, want %v", c.credited, c.market, f, c.want)
		}
	}
	l := ExperienceLapse{ByPolicyYear: []float64{0.05, 0.4}, Scalar: 1, Skew: []float64{0, 0.5}, Dynamic: d}
	base := ExperienceLapse{ByPolicyYear: l.ByPolicyYear, Scalar: 1, Skew: l.Skew}
	s, sb := l.Schedule(), base.Schedule()
	for m := 0; m < 24; m++ {
		rb, wb := sb.Month(m)
		if r, w := s.Dynamic(m, 0.05, 0.05); r != rb || w != wb {
			t.Fatalf("month %d, no gap: %+v %v, want %+v %v", m, r, w, rb, wb)
		}
		r, w := s.Dynamic(m, 0.03, 0.05) // factor 1.2
		wantW := rb.W * 1.2
		first, rest := base.monthlyRates(wantW, m/12+1)
		want := rest
		if m%12 == 0 {
			want = first
		}
		if math.Abs(r.Factor-1.2) > 1e-12 || math.Abs(r.W-wantW) > 1e-12 || math.Abs(w-want) > 1e-15 || r.Base != rb.Base {
			t.Fatalf("month %d: %+v %v, want W %v monthly %v", m, r, w, wantW, want)
		}
	}
	// Year 2 is skewed: half of w in its first month, the year's total kept.
	survive := 1.0
	for m := 12; m < 24; m++ {
		_, w := s.Dynamic(m, 0.03, 0.05)
		survive *= 1 - w
	}
	if want := 0.4 * 1.2; math.Abs(1-survive-want) > 1e-12 {
		t.Fatalf("year 2 total %v, want %v", 1-survive, want)
	}
	// w is kept at most 1.
	if r, w := s.Dynamic(12, 0, 0.5); r.W != 1 || w != 0.5 {
		t.Fatalf("capped at 1: %+v %v", r, w)
	}
	// No dynamic lapse: the rates are Month's.
	sb2, sb3 := base.Schedule(), base.Schedule()
	for m := 0; m < 24; m++ {
		r, w := sb2.Dynamic(m, 0, 0.5)
		rb, wb := sb3.Month(m)
		if r != rb || w != wb || r.Factor != 1 {
			t.Fatalf("no dynamic lapse, month %d: %+v %v", m, r, w)
		}
	}
}

// The market rate is specified, or read from a scenario tenor with its
// scalar and spread.
func TestDynamicLapseMarketRates(t *testing.T) {
	rates := &scenarios.InterestRates{Tenors: []scenarios.Tenor{{Label: "1y", Months: 12}, {Label: "5y", Months: 60}},
		Scenarios: []scenarios.Scenario{{Number: 1, Rates: [][]float64{{0.01, 0.04}, {0.01, 0.05}}}}}
	d := &DynamicLapse{Market: scenarios.RateSource{Tenor: "60m", Scalar: 2, Spread: -0.01}}
	got, err := d.MarketRates(rates, 1, 3)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []float64{0.07, 0.09, 0.09} {
		if math.Abs(got[i]-want) > 1e-15 {
			t.Errorf("month %d: %v, want %v", i, got[i], want)
		}
	}
	if got, _ := (&DynamicLapse{Market: scenarios.RateSource{Rate: 0.03}}).MarketRates(nil, 0, 2); !slices.Equal(got, []float64{0.03, 0.03}) {
		t.Errorf("specified: %v", got)
	}
	for _, c := range []struct {
		rates    *scenarios.InterestRates
		scenario int
		tenor    string
		want     string
	}{{nil, 1, "5y", "the projection has none"}, {rates, 2, "5y", "scenario 2 is not in"}, {rates, 1, "10y", "tenor 10y is not in"}} {
		d := &DynamicLapse{Market: scenarios.RateSource{Tenor: c.tenor, Scalar: 1}}
		if _, err := d.MarketRates(c.rates, c.scenario, 1); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", c.want, err, c.want)
		}
	}
}

// The lapse schedule: no skew is the even monthly spread; a skew puts its
// share of the year's rate in the first month and keeps the year's total.
func TestLapseSchedule(t *testing.T) {
	even := ExperienceLapse{ByPolicyYear: []float64{0.02}, Scalar: 1}
	sched := even.Schedule()
	for m := 0; m < 30; m++ {
		if r, w := sched.Month(m); w != Monthly(0.02) || r.W != 0.02 {
			t.Fatalf("no skew, month %d: %v", m, w)
		}
	}
	// 70% in the first month of year 8 and 2% a year otherwise: year 8's
	// rate is 1 − 0.3 × 0.98^(11/12), with skew 0.70 / that rate.
	w8 := 1 - 0.3*math.Pow(0.98, 11.0/12)
	l := ExperienceLapse{ByPolicyYear: []float64{0.02, 0.02, 0.02, 0.02, 0.02, 0.02, 0.02, w8, 0.02}, Scalar: 1,
		Skew: []float64{0, 0, 0, 0, 0, 0, 0, 0.70 / w8}}
	sched = l.Schedule()
	survive := 1.0
	for m := 0; m < 120; m++ {
		_, w := sched.Month(m)
		want := Monthly(0.02)
		if m == 84 {
			want = 0.70
		}
		if math.Abs(w-want) > 1e-15 {
			t.Fatalf("month %d: %v, want %v", m, w, want)
		}
		if m >= 84 && m < 96 {
			survive *= 1 - w
		}
	}
	if math.Abs(1-survive-w8) > 1e-15 {
		t.Fatalf("year 8 total %v, want %v", 1-survive, w8)
	}
	// A schedule that starts part-way through a skewed year takes only the
	// other months' rate; a skew of 1 puts the whole year in its first month.
	sched = l.Schedule()
	if _, w := sched.Month(90); math.Abs(w-Monthly(0.02)) > 1e-15 {
		t.Fatalf("mid-year start: %v", w)
	}
	all := ExperienceLapse{ByPolicyYear: []float64{0.3}, Scalar: 1, Skew: []float64{1}}
	sched = all.Schedule()
	if _, w := sched.Month(0); w != 0.3 {
		t.Fatalf("skew 1, first month: %v", w)
	}
	if _, w := sched.Month(5); w != 0 {
		t.Fatalf("skew 1, later month: %v", w)
	}
	if _, w := sched.Month(12); w != Monthly(0.3) {
		t.Fatalf("year 2, past the skew list: %v", w)
	}
	// A first read in the tail must still initialize the schedule, and UDD
	// continues using the current month of the year after the held rates.
	all.Monthly = UDD
	sched = all.Schedule()
	for _, m := range []int{50, 59, 60, 65, 72} {
		if annual, w := sched.Month(m); annual.W != 0.3 || w != UDDMonthly(0.3, m%12) {
			t.Fatalf("held UDD rate in month %d: annual %v, monthly %v", m, annual.W, w)
		}
	}
}

func TestLoadLapseSkew(t *testing.T) {
	body := strings.Replace(validYAML, "rpu_election:", "lapse_skew_by_policy_year:\n  - {sex: male, value: [0, 0.9]}\n  - {value: []}\nrpu_election:", 1)
	b, err := LoadBasis(writeBasis(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if pb, _ := b.For(Policy{Sex: Male, IssueAge: 50}); !slices.Equal(pb.Lapse.Skew, []float64{0, 0.9}) || pb.PaidUpLapse.Skew != nil {
		t.Fatalf("male skew %v, paid-up %v", pb.Lapse.Skew, pb.PaidUpLapse.Skew)
	}
	if pb, _ := b.For(Policy{Sex: Female, IssueAge: 50}); len(pb.Lapse.Skew) != 0 {
		t.Fatalf("female skew %v", pb.Lapse.Skew)
	}
	bad := strings.Replace(body, "[0, 0.9]", "[0, 1.2]", 1)
	if _, err := LoadBasis(writeBasis(t, bad)); err == nil || !strings.Contains(err.Error(), "lapse.skew_by_policy_year[1] = 1.2") {
		t.Fatalf("skew above 1: %v", err)
	}
}

// The mortality schedule gives, month by month, exactly the rate Qx and
// MonthlyQ give for that month's policy year and calendar year, under
// generational and static improvement, with the calendar year changing
// part-way through policy years.
func TestMortalitySchedule(t *testing.T) {
	b, err := LoadBasis(writeBasis(t, validYAML))
	if err != nil {
		t.Fatal(err)
	}
	for _, typ := range []ImprovementType{Generational, Static} {
		b.Improvement = Flat(MortalityImprovement{Rate: 0.01, Type: typ, BaseYear: 2000})
		b.MortalityAdditive = Flat(0.0005)
		pb, err := b.For(Policy{Sex: Male, IssueAge: 50})
		if err != nil {
			t.Fatal(err)
		}
		m := pb.Mortality
		sched := m.Schedule(50, 2026)
		const startDur = 7 // the projection starts in policy month 7, in February 2026
		for t0 := 0; t0 < 400; t0++ {
			dur := startDur + t0
			cal := 2026 + (1+t0)/12
			rate, q := sched.Month(dur, cal)
			want := m.Qx(50, dur/12+1, cal, 2026)
			if rate != want || q != m.MonthlyQ(want.Q, dur%12) {
				t.Fatalf("%s, policy month %d, %d: %+v / %v, want %+v / %v", typ, dur, cal, rate, q, want, m.MonthlyQ(want.Q, dur%12))
			}
		}
	}
}

// A file that extends a basis changes only what it names; the base's table
// paths keep pointing at the base's tables.
func TestLoadBasisExtends(t *testing.T) {
	base, err := filepath.Abs("../testdata/liability_assumptions.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "sens")
	os.MkdirAll(dir, 0o755)
	child := filepath.Join(dir, "mort_up.yaml")
	os.WriteFile(child, []byte("extends: "+base+"\nbasis_name: preneed mort_up\nmortality:\n  scalar: 1.10\n"), 0o644)
	want, err := LoadBasis(base)
	if err != nil {
		t.Fatal(err)
	}
	got, err := LoadBasis(child)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "preneed mort_up" || len(got.SourceFiles) != 2 || got.SourceFiles[0] != child || got.SourceFiles[1] != base ||
		got.SourceSHA256 == want.SourceSHA256 || len(want.SourceFiles) != 1 {
		t.Fatalf("got %q %v %s (base %s)", got.Name, got.SourceFiles, got.SourceSHA256, want.SourceSHA256)
	}
	p := Policy{Sex: Male, IssueAge: 60, PlanCode: "A"}
	w, err1 := want.For(p)
	g, err2 := got.For(p)
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if g.Mortality.Scalar != 1.10 || !reflect.DeepEqual(g.Mortality.Table, w.Mortality.Table) {
		t.Errorf("scalar %v, table %p (base %p)", g.Mortality.Scalar, g.Mortality.Table, w.Mortality.Table)
	}
	g.Mortality.Scalar = w.Mortality.Scalar
	if !reflect.DeepEqual(g, w) {
		t.Errorf("only the scalar should change:\n got  %+v\n want %+v", g, w)
	}
	// A typo in the child is an error naming the child's line.
	os.WriteFile(child, []byte("extends: "+base+"\nbasis_name: x\nmortallity:\n  scalar: 1.10\n"), 0o644)
	if _, err := LoadBasis(child); err == nil || !strings.Contains(err.Error(), child+":3:") {
		t.Errorf("typo: %v", err)
	}
}

// extends merges by text, and enums are read in any case: a child that
// writes a base's enum in another case (eti_amount: FACE over face) is the
// same value, and a base enum in another case overridden by the canonical
// text loads too.
func TestLoadBasisExtendsEnumCase(t *testing.T) {
	dir := t.TempDir()
	baseRaw, err := os.ReadFile("../testdata/liability_assumptions.yaml")
	if err != nil {
		t.Fatal(err)
	}
	tables, _ := filepath.Abs("../tables")
	baseRaw = []byte(strings.ReplaceAll(string(baseRaw), "../tables", tables))
	p := Policy{Sex: Male, IssueAge: 60, PlanCode: "A"}
	load := func(name, text string) PolicyBasis {
		t.Helper()
		path := filepath.Join(dir, name)
		os.WriteFile(path, []byte(text), 0o644)
		b, err := LoadBasis(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		pb, err := b.For(p)
		if err != nil {
			t.Fatal(err)
		}
		return pb
	}
	base := load("base.yaml", string(baseRaw)+"\neti_amount: face\n")
	upper := load("upper.yaml", "extends: base.yaml\neti_amount: FACE\n")
	if upper.ETIAmount != ETIFace || !reflect.DeepEqual(upper, base) {
		t.Errorf("a case-only override changed the basis: eti_amount %q", upper.ETIAmount)
	}
	mixedBase := load("mixed_base.yaml", string(baseRaw)+"\neti_amount: Face_Less_Debt\n")
	if mixedBase.ETIAmount != ETIFaceLessDebt {
		t.Errorf("eti_amount: Face_Less_Debt = %q", mixedBase.ETIAmount)
	}
	if child := load("child.yaml", "extends: mixed_base.yaml\neti_amount: face\n"); child.ETIAmount != ETIFace {
		t.Errorf("override of a mixed-case base: %q", child.ETIAmount)
	}
}

// The post-level term keys from the term illustration review: each is
// optional and defaults to the behavior without it.
func TestLoadPostLevelTermReviewKeys(t *testing.T) {
	b, err := LoadBasis(writeBasis(t, validYAML+pltYAML))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Male, IssueAge: 30})
	if err != nil {
		t.Fatal(err)
	}
	if p := pb.PLT; p.ARTFee != 0 || p.LevelFee != 0 || p.ModalFactors != (ModalFactors{}) || p.JumpBasis != GrossAnnual ||
		p.Method != StaticDeterioration || p.FlatMultiple != nil || p.ExcessLapseReference != nil {
		t.Fatalf("defaults %+v", p)
	}
	if s := pb.Lapse.Shock; s.Table != nil || s.Basis != ShockExcess {
		t.Fatalf("shock defaults %+v", s)
	}

	const extra = `  art_policy_fee_annual: 65
  art_modal_factors: {annual: 1, semiannual: 0.52, quarterly: 0.27, monthly: 0.0875}
  jump_ratio_basis: per_1000_excluding_fee
  shock_lapse_basis: total_year
  deterioration_method: cohort
  excess_lapse_reference: [0.09]
`
	table := strings.Replace(pltYAML, "  shock_lapse_per_jump_ratio: 0.03\n  shock_lapse_max: 0.9\n",
		"  shock_lapse_by_jump_ratio: [[1.5, 0.166], [2.5, 0.306]]\n", 1)
	b, err = LoadBasis(writeBasis(t, validYAML+table+extra))
	if err != nil {
		t.Fatal(err)
	}
	pb, err = b.For(Policy{Sex: Male, IssueAge: 30})
	if err != nil {
		t.Fatal(err)
	}
	p := pb.PLT
	if p.ARTFee != 65 || p.LevelFee != 65 || p.JumpBasis != PerThousandExFee || p.Method != CohortDeterioration ||
		p.ModalFactors != (ModalFactors{1, 0.52, 0.27, 0.0875}) || len(p.ExcessLapseReference) != 1 {
		t.Fatalf("resolved %+v", p)
	}
	if f, ok := p.ModalFactors.Factor(12); !ok || f != 0.0875 {
		t.Errorf("monthly factor %v %v", f, ok)
	}
	s := pb.Lapse.Shock
	if len(s.Table) != 2 || s.Basis != ShockTotalYear || math.Abs(s.Rate(2)-0.236) > 1e-15 {
		t.Fatalf("shock %+v", s)
	}
	// total_year: the shock on top of a base of 0.10 for a total of 0.85.
	if got := (&ShockLapse{Table: JumpTable{{1, 0.85}}, Basis: ShockTotalYear}).At(3, true, 0.10); math.Abs(got-5.0/6) > 1e-15 {
		t.Errorf("total_year shock %v, want 5/6", got)
	}
	// level_policy_fee_annual replaces the ART fee for the study ratio.
	b, err = LoadBasis(writeBasis(t, validYAML+table+extra+"  level_policy_fee_annual: 40\n"))
	if err != nil {
		t.Fatal(err)
	}
	if pb, _ = b.For(Policy{Sex: Male, IssueAge: 30}); pb.PLT.LevelFee != 40 || pb.PLT.ARTFee != 65 {
		t.Fatalf("level fee %+v", pb.PLT)
	}
	// flat_multiple.
	fm := strings.Replace(extra, "deterioration_method: cohort\n  excess_lapse_reference: [0.09]", "deterioration_method: flat_multiple\n  flat_multiple: [2.5, 2.0, 1]", 1)
	b, err = LoadBasis(writeBasis(t, validYAML+table+fm))
	if err != nil {
		t.Fatal(err)
	}
	if pb, _ = b.For(Policy{Sex: Male, IssueAge: 30}); len(pb.PLT.FlatMultiple) != 3 {
		t.Fatalf("flat multiple %+v", pb.PLT)
	}

	for name, c := range map[string]struct{ body, want string }{
		"table and formula":   {strings.Replace(pltYAML, "  shock_lapse_max: 0.9\n", "  shock_lapse_max: 0.9\n  shock_lapse_by_jump_ratio: [[1, 0.2]]\n", 1), "one or the other"},
		"table not rising":    {strings.Replace(table, "[2.5, 0.306]", "[1.5, 0.306]", 1), "must be above"},
		"table rate of 1":     {strings.Replace(table, "0.306", "1", 1), "outside [0, 1)"},
		"table pair":          {strings.Replace(table, "[2.5, 0.306]", "[2.5]", 1), "point 2 has 1 numbers"},
		"factor zero":         {pltYAML + "  art_modal_factors: {monthly: 0}\n", "monthly = 0 must be positive"},
		"factor typo":         {pltYAML + "  art_modal_factors: {month: 0.09}\n", "month"},
		"negative fee":        {pltYAML + "  art_policy_fee_annual: -1\n", "art_policy_fee_annual = -1"},
		"basis":               {pltYAML + "  jump_ratio_basis: per_1000\n", "jump_ratio_basis"},
		"shock basis":         {pltYAML + "  shock_lapse_basis: total\n", "shock_lapse_basis"},
		"method":              {pltYAML + "  deterioration_method: dynamic\n", "deterioration_method"},
		"multiple missing":    {pltYAML + "  deterioration_method: flat_multiple\n", "needs post_level_term.flat_multiple"},
		"multiple off method": {pltYAML + "  flat_multiple: [2]\n", "flat_multiple goes with"},
		"multiple zero":       {pltYAML + "  deterioration_method: flat_multiple\n  flat_multiple: [2, 0]\n", "flat_multiple[1] = 0"},
		"reference off":       {pltYAML + "  excess_lapse_reference: [0.1]\n", "excess_lapse_reference goes with"},
		"reference of 1":      {pltYAML + "  deterioration_method: cohort\n  excess_lapse_reference: [1]\n", "excess_lapse_reference[0] = 1"},
	} {
		if _, err := LoadBasis(writeBasis(t, validYAML+c.body)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}

// TestBasisErrorsTogether: every layer that can still run reports its
// errors in one load, grouped by layer: the required keys with the blocks
// (which build whatever is missing), then the checks across blocks with
// the caller's (A7 item 4).
func TestBasisErrorsTogether(t *testing.T) {
	keysAndBlocks := strings.NewReplacer(
		"      rate: 0.02\n", "      rate: 0.02\n      not_a_key: 1\n",
		"    base_year: 2000\n", "    base_year: 1700\n",
	).Replace(validYAML) + "premium: {type: level}\n"
	_, err := LoadBasis(writeBasis(t, keysAndBlocks))
	for _, want := range []string{"errors\n  keys:", `not_a_key`, "  assumption blocks:", `premium.type "level"`, `mortality.improvement`, "base_year"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("keys and blocks: error = %v, want %q", err, want)
		}
	}
	checks := strings.Replace(validYAML, "rpu_election: 0.0", "eti_election: 1.5", 1)
	_, err = LoadBasisWith(writeBasis(t, checks), LoadOptions{Check: func(*Basis) error { return errors.New("product x does not take y") }})
	for _, want := range []string{"2 errors\n  checks:", "eti_election", "  product:\n    product x does not take y"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("checks: error = %v, want %q", err, want)
		}
	}
	// One error alone reads as before: "path: error".
	_, err = LoadBasis(writeBasis(t, checks))
	if err == nil || strings.Contains(err.Error(), "errors\n") || !strings.Contains(err.Error(), "basis.yaml: eti_election") {
		t.Errorf("one error: %v", err)
	}
}

// The crediting ceiling left out is nil (the engine's 20% default); given,
// 0 included, it is as given.
func TestCreditingCeilingGiven(t *testing.T) {
	for body, want := range map[string]*float64{"": nil, "    ceiling: 0\n": new(float64), "    ceiling: 0.08\n": func() *float64 { x := 0.08; return &x }()} {
		yaml := strings.Replace(accountValueYAML, "    floor: 0.01\n", "    floor: 0\n"+body, 1)
		b, err := LoadBasis(writeBasis(t, validYAML+yaml))
		if err != nil {
			t.Fatalf("%q: %v", body, err)
		}
		pb, err := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "SP7"})
		if err != nil {
			t.Fatal(err)
		}
		got := pb.AccountValue.Crediting.Ceiling
		if (got == nil) != (want == nil) || got != nil && *got != *want {
			t.Errorf("%q: ceiling %v, want %v", body, got, want)
		}
	}
}

// current_rate, the market rate's name before, loads with a warning to the
// same basis as market_rate.
func TestMVACurrentRateRenamed(t *testing.T) {
	mva := func(key string) string {
		return accountValueYAML +
			"  contract:\n    market_value_adjustment:\n      - {plan: SP5, value: {period_months: 12, " + key + ": {tenor: 5y, spread: 0.005}}}\n" +
			"      - {value: {period_months: 12, renews: true, " + key + ": {rate: 0.04}}}\n"
	}
	load := func(key string) (*Basis, *PolicyBasis, *PolicyBasis) {
		b, err := LoadBasisWith(writeBasis(t, validYAML+mva(key)), scenarioOptions(t, "interest_scenarios.yaml", ""))
		if err != nil {
			t.Fatal(err)
		}
		sp5, err1 := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "SP5"})
		sp7, err2 := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "SP7"})
		if err := errors.Join(err1, err2); err != nil {
			t.Fatal(err)
		}
		return b, &sp5, &sp7
	}
	oldB, oldSP5, oldSP7 := load("current_rate")
	newB, newSP5, newSP7 := load("market_rate")
	if !slices.ContainsFunc(oldB.Warnings, func(w string) bool {
		return strings.Contains(w, "account_value.contract.market_value_adjustment[].value.current_rate is deprecated: it is now account_value.contract.market_value_adjustment[].value.market_rate")
	}) || len(newB.Warnings) != len(oldB.Warnings)-1 {
		t.Errorf("warnings %q, and with market_rate %q", oldB.Warnings, newB.Warnings)
	}
	for _, c := range []struct{ old, new *PolicyBasis }{{oldSP5, newSP5}, {oldSP7, newSP7}} {
		if !reflect.DeepEqual(*c.old.AccountValue.MVA, *c.new.AccountValue.MVA) || c.new.AccountValue.MVA.Market.Rate == 0 && c.new.AccountValue.MVA.Market.Tenor == "" {
			t.Errorf("current_rate %+v, market_rate %+v", *c.old.AccountValue.MVA, *c.new.AccountValue.MVA)
		}
	}
}

// maintenanceAt is the maintenance items' rates on base in a policy year.
func maintenanceAt(items []PolicyCostItem, base CostBase, policyYear int) float64 {
	s := 0.0
	for i := range items {
		if !items[i].Acquisition && items[i].On == base {
			s += items[i].At(policyYear)
		}
	}
	return s
}
