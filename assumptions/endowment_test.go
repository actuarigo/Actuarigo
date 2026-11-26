package assumptions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeEndowmentBasis writes validYAML plus an endowment block.
func writeEndowmentBasis(t *testing.T, block string) string {
	t.Helper()
	table, err := filepath.Abs("../testdata/tables/2015_preneed_basic_male_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "basis.yaml")
	if err := os.WriteFile(p, []byte(strings.Replace(validYAML, "TABLE", table, 1)+block), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadEndowment(t *testing.T) {
	// Defaults: a maturity benefit of the face, no survival benefits.
	b, err := LoadBasis(writeEndowmentBasis(t, "endowment: {}\n"))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{IssueAge: 35})
	if err != nil {
		t.Fatal(err)
	}
	if e := pb.Endowment; e == nil || e.MaturityPct != 1 || len(e.SurvivalBenefits) != 0 || e.Reduced || e.NoDeathBenefit {
		t.Fatalf("defaults %+v", pb.Endowment)
	}

	// A schedule for every policy, and the switches.
	b, err = LoadBasis(writeEndowmentBasis(t, `endowment:
  maturity_pct_of_face: 0.4
  survival_benefits:
    - {policy_year: 5, pct_of_face: 0.2}
    - {policy_year: 10, pct_of_face: 0.2}
  face_after_survival_benefit: Reduced
  death_benefit: none
`))
	if err != nil {
		t.Fatal(err)
	}
	pb, err = b.For(Policy{IssueAge: 35})
	if err != nil {
		t.Fatal(err)
	}
	want := []SurvivalBenefit{{5, 0.2}, {10, 0.2}}
	if e := pb.Endowment; e.MaturityPct != 0.4 || !slices.Equal(e.SurvivalBenefits, want) || !e.Reduced || !e.NoDeathBenefit {
		t.Fatalf("got %+v", e)
	}

	// Survival benefits varying by plan: a rule list of schedules.
	b, err = LoadBasis(writeEndowmentBasis(t, `endowment:
  maturity_pct_of_face:
    - {plan: MB, value: 0.4}
    - {value: 1}
  survival_benefits:
    - {plan: MB, value: [{policy_year: 5, pct_of_face: 0.2}, {policy_year: 10, pct_of_face: 0.2}]}
    - {value: []}
`))
	if err != nil {
		t.Fatal(err)
	}
	for plan, w := range map[string][]SurvivalBenefit{"MB": want, "E": {}} {
		pb, err := b.For(Policy{IssueAge: 35, PlanCode: plan})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(pb.Endowment.SurvivalBenefits, w) {
			t.Errorf("%s: survival benefits %v, want %v", plan, pb.Endowment.SurvivalBenefits, w)
		}
	}
	if b.Endowment.FaceAfterSurvival != "unchanged" || b.Endowment.DeathBenefit != "face" {
		t.Fatalf("switch defaults %+v", b.Endowment)
	}
}

func TestLoadEndowmentRejected(t *testing.T) {
	for name, c := range map[string]struct{ block, want string }{
		"negative maturity": {"endowment: {maturity_pct_of_face: -0.1}\n", "maturity_pct_of_face = -0.1 must not be negative"},
		"not increasing": {"endowment:\n  survival_benefits: [{policy_year: 10, pct_of_face: 0.2}, {policy_year: 5, pct_of_face: 0.2}]\n",
			"policy_year 5 must be after the one before (10)"},
		"same year":     {"endowment:\n  survival_benefits: [{policy_year: 5, pct_of_face: 0.2}, {policy_year: 5, pct_of_face: 0.2}]\n", "must be after the one before"},
		"year 0":        {"endowment:\n  survival_benefits: [{policy_year: 0, pct_of_face: 0.2}]\n", "policy_year = 0 must be at least 1"},
		"negative pct":  {"endowment:\n  survival_benefits: [{policy_year: 5, pct_of_face: -0.2}]\n", "pct_of_face = -0.2 must not be negative"},
		"missing pct":   {"endowment:\n  survival_benefits: [{policy_year: 5}]\n", "give policy_year and pct_of_face"},
		"unknown key":   {"endowment:\n  survival_benefits: [{policy_year: 5, pct: 0.2}]\n", "pct"},
		"block unknown": {"endowment: {maturity_benefit: 1}\n", "maturity_benefit"},
		"reduced over 1": {"endowment:\n  face_after_survival_benefit: reduced\n  survival_benefits:\n    - {plan: X, value: [{policy_year: 5, pct_of_face: 0.6}, {policy_year: 10, pct_of_face: 0.6}]}\n    - {value: []}\n",
			"rule 1: the survival benefits add up to 1.2 of the face"},
		"bad switch":   {"endowment: {face_after_survival_benefit: halved}\n", `face_after_survival_benefit "halved" must be unchanged or reduced`},
		"bad db":       {"endowment: {death_benefit: rop}\n", `death_benefit "rop" must be face or none`},
		"rule unknown": {"endowment:\n  survival_benefits:\n    - {plan: X, value: [{policy_year: 5, pct_of_face: 0.2}], Extra: 1}\n", "Extra"},
	} {
		_, err := LoadBasis(writeEndowmentBasis(t, c.block))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want mention of %q", name, err, c.want)
		}
	}
	// Up to 1 in total is fine with reduced.
	if _, err := LoadBasis(writeEndowmentBasis(t, "endowment:\n  face_after_survival_benefit: reduced\n  survival_benefits: [{policy_year: 5, pct_of_face: 0.5}, {policy_year: 10, pct_of_face: 0.5}]\n")); err != nil {
		t.Error(err)
	}
}

// The shipped endowment fixtures load, through extends for the reduced, pure
// and participating variants.
func TestLoadEndowmentFixtures(t *testing.T) {
	for file, check := range map[string]func(*Basis) bool{
		"liability_assumptions_endowment.yaml": func(b *Basis) bool { return b.Endowment.FaceAfterSurvival == "unchanged" && b.Dividends == nil },
		"endowment_reduced.yaml":               func(b *Basis) bool { return b.Endowment.FaceAfterSurvival == "reduced" },
		"endowment_pure.yaml": func(b *Basis) bool {
			return b.Endowment.DeathBenefit == "none" && len(b.CashValues.Values()) == 0 && len(b.Endowment.SurvivalBenefits.Values()) == 2
		},
		"endowment_par.yaml": func(b *Basis) bool { return b.Dividends != nil && b.Dividends.TerminalOnMaturity && b.Endowment != nil },
	} {
		b, err := LoadBasis(filepath.Join("../testdata", file))
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if !check(b) {
			t.Errorf("%s: %+v", file, b.Endowment)
		}
	}
}

// A survival benefit above 1 of the face loads with a warning (5 for 5%)
// when the face is unchanged by it; with reduced, the total over 1 is the
// error.
func TestSurvivalBenefitAboveOneWarns(t *testing.T) {
	b, err := LoadBasis(writeEndowmentBasis(t, "endowment:\n  survival_benefits: [{policy_year: 5, pct_of_face: 0.05}, {policy_year: 10, pct_of_face: 5}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := "endowment.survival_benefits[1]: pct_of_face 5 is above 1 of the face (a 5% benefit is 0.05)"
	if !slices.Contains(b.Warnings, want) {
		t.Errorf("warnings %q, want %q", b.Warnings, want)
	}
	_, err = LoadBasis(writeEndowmentBasis(t, "endowment:\n  face_after_survival_benefit: reduced\n  survival_benefits: [{policy_year: 10, pct_of_face: 5}]\n"))
	if err == nil || !strings.Contains(err.Error(), "the survival benefits add up to 5 of the face") {
		t.Errorf("reduced: error %v", err)
	}
	b, err = LoadBasis(writeEndowmentBasis(t, "endowment:\n  survival_benefits: [{policy_year: 10, pct_of_face: 1}]\n"))
	if err != nil || slices.ContainsFunc(b.Warnings, func(w string) bool { return strings.Contains(w, "survival_benefits") }) {
		t.Errorf("a benefit of the whole face: %v, warnings %q", err, b.Warnings)
	}
}
