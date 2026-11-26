package assumptions

import (
	"strings"
	"testing"
)

// SPEC_L2: limited_death_benefit and accidental_death_share.

const limitYAML = `
limited_death_benefit:
  - plan: GI10
    value:
      face: current
      accidental_deaths: full_face
      periods:
        - {to_month: 6,  face_share: 1.00, premiums_multiple: 1.10, pays: lesser}
        - {to_month: 12, face_share: 0.35, premiums_multiple: 1.00}
        - {to_month: 24, face_share: 0.75, premiums_multiple: 1.00}
  - db_sched: [A, B]
    value:
      face: initial
      periods:
        - {to_month: 1, face_share: 0.033}
        - {face_share: 0.5}
  - plan: NONE
    value: none
  - value: {periods: [{to_month: 12, face_share: 0}]}
accidental_death_share:
  - value:
      - {to_age: 64, share: 0.10}
      - {share: 0.04}
`

func TestLoadLimitedDeathBenefit(t *testing.T) {
	b, err := LoadBasis(writeBasis(t, validYAML+limitYAML))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "GI10"})
	if err != nil {
		t.Fatal(err)
	}
	l := pb.LimitedDeathBenefit
	if l == nil || l.InitialFace || !l.AccidentalFullFace || len(l.Periods) != 3 || !l.Periods[0].Lesser || l.Periods[1].Lesser || l.Periods[0].PremiumsMultiple != 1.10 || l.End() != 24 {
		t.Fatalf("GI10 %+v", l)
	}
	if p := l.Period(7); p != &l.Periods[1] || l.Period(25) != nil {
		t.Fatalf("periods for months 7 and 25: %v, %v", l.Period(7), l.Period(25))
	}
	if s := pb.AccidentalDeathShare; s.At(64) != 0.10 || s.At(65) != 0.04 || s.At(99) != 0.04 {
		t.Fatalf("accidental shares %+v", s)
	}
	// Varied by any in-force attribute; an open last period.
	pb, err = b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "X", Attrs: map[string]string{"db_sched": "B"}})
	if err != nil {
		t.Fatal(err)
	}
	if l := pb.LimitedDeathBenefit; !l.InitialFace || l.End() != -1 || l.Period(500).FaceShare != 0.5 || pb.AccidentalDeathShare != nil {
		t.Fatalf("B %+v (accidental %v)", l, pb.AccidentalDeathShare)
	}
	// none: no limit.
	if pb, err := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "NONE"}); err != nil || pb.LimitedDeathBenefit != nil {
		t.Fatalf("none: %+v, %v", pb.LimitedDeathBenefit, err)
	}
	// No block: no limit.
	b, err = LoadBasis(writeBasis(t, validYAML))
	if err != nil {
		t.Fatal(err)
	}
	if pb, _ := b.For(Policy{Sex: Male, IssueAge: 40}); pb.LimitedDeathBenefit != nil {
		t.Fatalf("no block: %+v", pb.LimitedDeathBenefit)
	}
}

func TestLimitedDeathBenefitChecks(t *testing.T) {
	for _, c := range []struct{ yaml, want string }{
		{"limited_death_benefit: {periods: []}\n", "give at least one period"},
		{"limited_death_benefit: {periods: [{face_share: 0.5}, {to_month: 12, face_share: 1}]}\n", "only the last period may leave to_month out"},
		{"limited_death_benefit: {periods: [{to_month: 12, face_share: 0.5}, {to_month: 12, face_share: 1}]}\n", "periods[1].to_month = 12 must be after"},
		{"limited_death_benefit: {periods: [{to_month: 0, face_share: 0.5}]}\n", "periods[0].to_month = 0 must be after"},
		{"limited_death_benefit: {periods: [{to_month: 6.5, face_share: 0.5}]}\n", "to_month = 6.5 must be a whole number"},
		{"limited_death_benefit: {periods: [{to_month: 99999, face_share: 0.5}]}\n", "beyond the longest projection"},
		{"limited_death_benefit: {periods: [{to_month: 6, face_share: 1.2}]}\n", "face_share = 1.2 is outside [0, 1]"},
		{"limited_death_benefit: {periods: [{to_month: 6}]}\n", "face_share: give the share"},
		{"limited_death_benefit: {periods: [{to_month: 6, face_share: 1, premiums_multiple: -1}]}\n", "premiums_multiple = -1 must not be negative"},
		{"limited_death_benefit: {periods: [{to_month: 6, face_share: 0.5, pays: lesser}]}\n", "pays lesser needs a premiums_multiple above 0"},
		{"limited_death_benefit: {periods: [{to_month: 6, face_share: 0.5, pays: most}]}\n", `pays "most" must be greater or lesser`},
		{"limited_death_benefit: {face: issue, periods: [{to_month: 6, face_share: 0.5}]}\n", `face "issue" must be current or initial`},
		{"accidental_death_share: [{to_age: 64, share: 0.1}, {to_age: 80, share: 0.05}]\n", "the last band is open"},
		{"accidental_death_share: [{share: 0.1}, {to_age: 80, share: 0.05}]\n", "only the last band may leave to_age out"},
		{"accidental_death_share: [{to_age: 64, share: 1.5}, {share: 0.05}]\n", "share = 1.5 is outside [0, 1]"},
		{"limited_death_benefit: {periods: [{to_month: 6, face_share: 0.5, share: 1}]}\n", "share"},
		{"limited_death_benefit: {periods: [{to_month: 6, face_share: 0.5}], extra: 1}\n", "extra"},
		{"limited_death_benefit: nothing\n", "give the periods, or none"},
	} {
		_, err := LoadBasis(writeBasis(t, validYAML+c.yaml))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", strings.TrimSpace(c.yaml), err, c.want)
		}
	}
}

func TestReadLimitedDeathBenefit(t *testing.T) {
	l, err := ReadLimitedDeathBenefit([]byte("{periods: [{to_month: 24, face_share: 0.25, premiums_multiple: 1}]}"))
	if err != nil || len(l.Periods) != 1 || !l.PremiumSide() {
		t.Fatalf("%+v, %v", l, err)
	}
}
