package assumptions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeGuaranteedBasis is writeULBasis with keys added to the coi and
// charges blocks (each given indented as in the block), and the guaranteed
// COI tables beside it: max.csv (the COI table's ages, half its rates),
// max36.csv (from issue age 36) and short.csv (to age 38).
func writeGuaranteedBasis(t *testing.T, coi, charges, more string) string {
	t.Helper()
	ul := strings.Replace(universalLifeYAML, "    table: coi.csv\n", "    table: coi.csv\n"+coi, 1)
	ul = strings.Replace(ul, "    pct_of_av_annual: 0.0025\n", "    pct_of_av_annual: 0.0025\n"+charges, 1)
	ul = strings.Replace(ul, "  corridor: gpt\n", "  corridor: gpt\n"+more, 1)
	p := writeULBasis(t, ul)
	for name, body := range map[string]string{
		"max.csv":   "# actuarigo table: 1\n# past last column: continue_by_attained_age\nissue_age,policy_year,rate\n35,1,0.75\n35,2,1.0\n35,3,1.5\n36,1,0.8\n36,2,1.05\n36,3,2.0\n37,1,0.85\n37,2,1.1\n37,3,6.25\n",
		"max36.csv": "# actuarigo table: 1\n# past last column: continue_by_attained_age\nissue_age,policy_year,rate\n36,1,0.8\n36,2,1.05\n36,3,2.0\n37,1,0.85\n37,2,1.1\n37,3,6.25\n",
		"short.csv": "# actuarigo table: 1\n# past last column: continue_by_attained_age\nissue_age,policy_year,rate\n35,1,0.75\n35,2,1.0\n35,3,1.5\n36,1,0.8\n36,2,1.05\n36,3,2.0\n",
	} {
		if err := os.WriteFile(filepath.Join(filepath.Dir(p), name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

// RepeatingVector.Min is the lesser year by year, out to the longer
// vector, each repeating its last value; an empty vector is 0.
func TestRepeatingVectorMin(t *testing.T) {
	for _, c := range []struct{ a, b, want RepeatingVector }{
		{RepeatingVector{0.08, 0.07, 0.06}, RepeatingVector{0.05}, RepeatingVector{0.05, 0.05, 0.05}},
		{RepeatingVector{0.04}, RepeatingVector{0.10, 0.05, 0.03}, RepeatingVector{0.04, 0.04, 0.03}},
		{RepeatingVector{0.08, 0.07}, RepeatingVector{}, RepeatingVector{0, 0}},
		{RepeatingVector{}, RepeatingVector{}, RepeatingVector{}},
	} {
		got := c.a.Min(c.b)
		if !slices.Equal(got, c.want) {
			t.Errorf("%v.Min(%v) = %v, want %v", c.a, c.b, got, c.want)
		}
		for y := 1; y <= 6; y++ {
			if want := min(c.a.At(y), c.b.At(y)); got.At(y) != want {
				t.Errorf("%v.Min(%v) at year %d = %v, want %v", c.a, c.b, y, got.At(y), want)
			}
		}
	}
}

// The guaranteed keys load and resolve per policy: the maximum COI table
// at its own rate basis, and each maximum charge, the set of charges with
// one in Set. Left out, there is none.
func TestLoadGuaranteedCharges(t *testing.T) {
	b, err := LoadBasis(writeGuaranteedBasis(t, "    guaranteed_table: max.csv\n    guaranteed_rate_basis: monthly_per_1000\n",
		"    guaranteed:\n      premium_load_by_policy_year: [0.10]\n      per_premium_charge: 2\n      policy_fee_monthly: 15\n"+
			"      per_1000_face_monthly_by_policy_year: [0.1, 0.05]\n      pct_of_av_annual: 0.005\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	if u := b.UniversalLife; u.GuaranteedCOIRateBasis != COIMonthlyPer1000 || u.COIRateBasis != COIAnnualDividedBy12 {
		t.Fatalf("rate bases %q, %q", u.GuaranteedCOIRateBasis, u.COIRateBasis)
	}
	pb, err := b.For(Policy{Sex: Female, IssueAge: 36})
	if err != nil {
		t.Fatal(err)
	}
	p, g := pb.UniversalLife, &pb.UniversalLife.Guaranteed
	if p.GuaranteedCOITable == nil || p.GuaranteedCOITable.Qx(36, 1) != 0.8 {
		t.Fatalf("guaranteed COI table %v", p.GuaranteedCOITable)
	}
	if g.Set != MaxCOI|MaxPremiumLoad|MaxPerPremiumCharge|MaxPolicyFee|MaxPer1000|MaxPctOfAV || g.Split || !slices.Equal(g.PremiumLoad, []float64{0.1}) ||
		g.PerPremiumCharge != 2 || g.PolicyFeeMonthly != 15 || !slices.Equal(g.Per1000FaceMonthly, []float64{0.1, 0.05}) || g.PctOfAVAnnual != 0.005 {
		t.Fatalf("guaranteed charges %+v", g)
	}
	// The rate basis defaults to the COI table's; [] is no maximum, for
	// every policy or in a rule, and [0] a maximum of 0.
	b, err = LoadBasis(writeGuaranteedBasis(t, "    guaranteed_table: max.csv\n", "    guaranteed:\n      per_1000_face_monthly_by_policy_year: []\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	pb, _ = b.For(Policy{IssueAge: 35})
	if g := pb.UniversalLife.Guaranteed; b.UniversalLife.GuaranteedCOIRateBasis != COIAnnualDividedBy12 || g.Set != MaxCOI {
		t.Fatalf("rate basis %q, guaranteed %+v", b.UniversalLife.GuaranteedCOIRateBasis, g)
	}
	b, err = LoadBasis(writeGuaranteedBasis(t, "", "    guaranteed:\n      per_1000_face_monthly_by_policy_year: [{sex: male, value: [0]}, {value: []}]\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	for sex, want := range map[Sex]ChargeMaximum{Male: MaxPer1000, Female: 0} {
		if pb, _ := b.For(Policy{Sex: sex, IssueAge: 35}); pb.UniversalLife.Guaranteed.Set != want {
			t.Errorf("%v: maximums %v, want %v", sex, pb.UniversalLife.Guaranteed.Set, want)
		}
	}
	// Beside the split, [] is none too.
	if _, err = LoadBasis(writeGuaranteedBasis(t, "", "    guaranteed:\n      premium_load_by_policy_year: []\n      premium_load_up_to_target_by_policy_year: [0.1]\n      premium_load_excess_by_policy_year: [0.05]\n", "")); err != nil {
		t.Errorf("an empty single maximum beside the split: %v", err)
	}
	// None.
	b, err = LoadBasis(writeULBasis(t, universalLifeYAML))
	if err != nil {
		t.Fatal(err)
	}
	if pb, _ := b.For(Policy{IssueAge: 35}); pb.UniversalLife.GuaranteedCOITable != nil || pb.UniversalLife.Guaranteed.Set != 0 {
		t.Fatalf("no maximums: %+v", pb.UniversalLife.Guaranteed)
	}
	// A split maximum, on a split current load.
	split := "    premium_load_up_to_target_by_policy_year: [0.1]\n    premium_load_excess_by_policy_year: [0.05]\n"
	ul := strings.Replace(universalLifeYAML, "    premium_load_by_policy_year: [0.06, 0.04]\n", split+
		"    guaranteed:\n      premium_load_up_to_target_by_policy_year: [0.12]\n      premium_load_excess_by_policy_year: [0.04]\n", 1)
	if b, err = LoadBasis(writeULBasis(t, ul)); err != nil {
		t.Fatal(err)
	}
	if pb, _ := b.For(Policy{IssueAge: 35}); !pb.UniversalLife.Guaranteed.Split || pb.UniversalLife.Guaranteed.Set != MaxPremiumLoad ||
		!slices.Equal(pb.UniversalLife.Guaranteed.PremiumLoadUpToTarget, []float64{0.12}) {
		t.Fatalf("split maximum %+v", pb.UniversalLife.Guaranteed)
	}
}

// Each load error of the guaranteed keys names its key.
func TestGuaranteedChargeErrors(t *testing.T) {
	split := "    premium_load_up_to_target_by_policy_year: [0.1]\n    premium_load_excess_by_policy_year: [0.05]\n"
	for name, c := range map[string]struct{ coi, charges, want string }{
		"rate basis alone": {"    guaranteed_rate_basis: monthly_per_1000\n", "", "universal_life.coi.guaranteed_rate_basis is the guaranteed COI table's rate basis: give coi.guaranteed_table"},
		"bad rate basis":   {"    guaranteed_table: max.csv\n    guaranteed_rate_basis: weekly\n", "", "universal_life.coi.guaranteed_rate_basis"},
		"no table file":    {"    guaranteed_table: nope.csv\n", "", "nope.csv cannot be found"},
		"negative fee":     {"", "    guaranteed:\n      policy_fee_monthly: -1\n", "universal_life.charges.guaranteed.policy_fee_monthly = -1 must not be negative"},
		"negative charge":  {"", "    guaranteed:\n      per_premium_charge: -2\n", "universal_life.charges.guaranteed.per_premium_charge = -2 must not be negative"},
		"negative load":    {"", "    guaranteed:\n      premium_load_by_policy_year: [-0.1]\n", "universal_life.charges.guaranteed.premium_load_by_policy_year[0] = -0.1"},
		"negative per 1,000": {"", "    guaranteed:\n      per_1000_face_monthly_by_policy_year: [-0.1]\n",
			"universal_life.charges.guaranteed.per_1000_face_monthly_by_policy_year[0] = -0.1"},
		"pct of av": {"", "    guaranteed:\n      pct_of_av_annual: 1.5\n", "universal_life.charges.guaranteed.pct_of_av_annual = 1.5 is outside [0, 1]"},
		"split and single": {"", "    guaranteed:\n      premium_load_by_policy_year: [0.1]\n" + strings.ReplaceAll(split, "    ", "      "),
			"universal_life.charges.guaranteed: give premium_load_by_policy_year or the load split at target (premium_load_up_to_target_by_policy_year and premium_load_excess_by_policy_year), not both"},
		"unknown key": {"", "    guaranteed:\n      coi_scalar: 2\n", "coi_scalar"},
	} {
		if _, err := LoadBasis(writeGuaranteedBasis(t, c.coi, c.charges, "")); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
	// Per policy: no row for the issue age, and a table ending before the
	// maturity age (the current table's end, 40, by default).
	for name, c := range map[string]struct{ table, more, want string }{
		"issue age": {"max36.csv", "", "universal_life.coi.guaranteed_table: "},
		"short":     {"short.csv", "", "universal_life.coi.guaranteed_table: "},
		"to 121":    {"max.csv", "  maturity_age: 121\n", "ends at age 39, before the maturity age 121"},
	} {
		b, err := LoadBasis(writeGuaranteedBasis(t, "    guaranteed_table: "+c.table+"\n", "", c.more))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := b.For(Policy{IssueAge: 35}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
	// A table to the maturity age passes.
	b, err := LoadBasis(writeGuaranteedBasis(t, "    guaranteed_table: short.csv\n", "", "  maturity_age: 39\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.For(Policy{IssueAge: 35}); err != nil {
		t.Fatalf("a table to age 38 for maturity at 39: %v", err)
	}
}

// A part of the load split at target left blank (left out, or ~ in a file
// over a base) runs as its field's blank meaning, beside the other part
// given: a current part as a load of 0, a maximum's part as no maximum
// (capped at its own current load, never cut). A blank never stops a run.
// The single load and the split both carrying values are still refused.
func TestLoadSplitBlankPart(t *testing.T) {
	const whole = "    premium_load_by_policy_year: [0.06, 0.04]\n"
	if !strings.Contains(universalLifeYAML, whole) {
		t.Fatal("the UL fixture's single load moved")
	}
	load := func(body string) *PolicyUniversalLife {
		t.Helper()
		b, err := LoadBasis(writeULBasis(t, body))
		if err != nil {
			t.Fatal(err)
		}
		pb, err := b.For(Policy{IssueAge: 35})
		if err != nil {
			t.Fatal(err)
		}
		return pb.UniversalLife
	}
	// A current part alone: the other part is a load of 0.
	for name, c := range map[string]struct {
		part   string
		up, ex float64
	}{
		"up to target alone":         {"    premium_load_up_to_target_by_policy_year: [0.1]\n", 0.1, 0},
		"above target alone":         {"    premium_load_excess_by_policy_year: [0.05]\n", 0, 0.05},
		"above target, single blank": {"    premium_load_by_policy_year: ~\n    premium_load_excess_by_policy_year: [0.05]\n", 0, 0.05},
	} {
		u := load(strings.Replace(universalLifeYAML, whole, c.part, 1))
		if !u.HasLoadSplit || u.PremiumLoadUpToTarget.At(1) != c.up || u.PremiumLoadExcess.At(1) != c.ex || u.PremiumLoad.At(1) != 0 {
			t.Errorf("%s: split %v, up to target %v, above %v, single %v", name, u.HasLoadSplit, u.PremiumLoadUpToTarget, u.PremiumLoadExcess, u.PremiumLoad)
		}
	}
	// A maximum's part alone, on a split current load: the other part has
	// no maximum (its own current load).
	split := "    premium_load_up_to_target_by_policy_year: [0.1]\n    premium_load_excess_by_policy_year: [0.05]\n"
	for name, c := range map[string]struct {
		max    string
		up, ex RepeatingVector
	}{
		"maximum above target alone": {"      premium_load_excess_by_policy_year: [0.04]\n", RepeatingVector{0.1}, RepeatingVector{0.04}},
		"maximum up to target alone": {"      premium_load_up_to_target_by_policy_year: [0.12]\n", RepeatingVector{0.12}, RepeatingVector{0.05}},
		"maximum part blank":         {"      premium_load_up_to_target_by_policy_year: ~\n      premium_load_excess_by_policy_year: [0.04]\n", RepeatingVector{0.1}, RepeatingVector{0.04}},
	} {
		u := load(strings.Replace(universalLifeYAML, whole, split+"    guaranteed:\n"+c.max, 1))
		g := u.Guaranteed
		if !g.Split || g.Set != MaxPremiumLoad || !slices.Equal(g.PremiumLoadUpToTarget, c.up) || !slices.Equal(g.PremiumLoadExcess, c.ex) {
			t.Errorf("%s: %+v", name, g)
		}
	}
	// A maximum split at target over a single current load: the load is read
	// as split, both parts the single load, each part capped by its own
	// maximum (a part left blank: no maximum, the load itself).
	for name, c := range map[string]struct {
		max    string
		up, ex RepeatingVector
	}{
		"both parts":         {"      premium_load_up_to_target_by_policy_year: [0.05]\n      premium_load_excess_by_policy_year: [0.03]\n", RepeatingVector{0.05}, RepeatingVector{0.03}},
		"above target alone": {"      premium_load_excess_by_policy_year: [0.091]\n", RepeatingVector{0.06, 0.04}, RepeatingVector{0.091}},
		"single max blank":   {"      premium_load_by_policy_year: ~\n      premium_load_up_to_target_by_policy_year: [0.061]\n", RepeatingVector{0.061}, RepeatingVector{0.06, 0.04}},
	} {
		u := load(strings.Replace(universalLifeYAML, whole, whole+"    guaranteed:\n"+c.max, 1))
		g := u.Guaranteed
		if !u.HasLoadSplit || !slices.Equal(u.PremiumLoadUpToTarget, RepeatingVector{0.06, 0.04}) || !slices.Equal(u.PremiumLoadExcess, RepeatingVector{0.06, 0.04}) || len(u.PremiumLoad) != 0 {
			t.Errorf("%s: the single load read as split: split %v, %v, %v, single %v", name, u.HasLoadSplit, u.PremiumLoadUpToTarget, u.PremiumLoadExcess, u.PremiumLoad)
		}
		if !g.Split || g.Set != MaxPremiumLoad || !slices.Equal(g.PremiumLoadUpToTarget, c.up) || !slices.Equal(g.PremiumLoadExcess, c.ex) {
			t.Errorf("%s: %+v", name, g)
		}
	}
	// Rules that give some policies none (no rule matches, or a rule with no
	// value): for those policies a current part is a load of 0, a maximum no
	// maximum (a blank never stops a run).
	b, err := LoadBasis(writeULBasis(t, strings.Replace(universalLifeYAML, whole,
		"    premium_load_excess_by_policy_year:\n      - {sex: female, value: [0.05]}\n    guaranteed:\n"+
			"      premium_load_up_to_target_by_policy_year:\n        - {sex: female, value: [0.02]}\n"+
			"      policy_fee_monthly:\n        - {sex: female, value: 3}\n        - {}\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	female, err := b.For(Policy{IssueAge: 35, Sex: Female})
	if err != nil {
		t.Fatal(err)
	}
	male, err := b.For(Policy{IssueAge: 35, Sex: Male})
	if err != nil {
		t.Fatalf("a policy the rules give none: %v", err)
	}
	if f, m := female.UniversalLife, male.UniversalLife; f.PremiumLoadExcess.At(1) != 0.05 || m.PremiumLoadExcess.At(1) != 0 ||
		f.Guaranteed.Set != MaxPremiumLoad|MaxPolicyFee || f.Guaranteed.PolicyFeeMonthly != 3 || f.Guaranteed.PremiumLoadUpToTarget.At(1) != 0.02 ||
		m.Guaranteed.Set != 0 {
		t.Errorf("female %+v %v; male %+v %v", f.Guaranteed, f.PremiumLoadExcess, m.Guaranteed, m.PremiumLoadExcess)
	}
	// Both forms carrying values: refused, current and maximum.
	for name, body := range map[string]string{
		"current": strings.Replace(universalLifeYAML, whole, whole+"    premium_load_excess_by_policy_year: [0.05]\n", 1),
		"maximum": strings.Replace(universalLifeYAML, whole, split+"    guaranteed:\n      premium_load_by_policy_year: [0.1]\n      premium_load_excess_by_policy_year: [0.04]\n", 1),
	} {
		if _, err := LoadBasis(writeULBasis(t, body)); err == nil || !strings.Contains(err.Error(), "give premium_load_by_policy_year or the load split at target") {
			t.Errorf("%s: both forms: %v", name, err)
		}
	}
}
