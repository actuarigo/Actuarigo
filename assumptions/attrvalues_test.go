package assumptions

import "testing"

// IV1c, source A1: the starter's closed-set attributes with rules written for
// the known values and a last rule for everything else. A value no rule names
// (rop_flag "maybe", a schedule "0.999|invalid") silently takes a later rule;
// a layout's `values:` is what refuses it before the rules see it. This keeps
// today's matching: a layout that lists no values reaches the rules as is.
func TestAttributeValueNoRuleNamesIt(t *testing.T) {
	b, err := LoadBasis(writeBasis(t, validYAML+`
limited_death_benefit:
  - graded_schedule: "0.10|0.30"
    rop_flag: N
    value: {periods: [{to_month: 12, face_share: 0.10}, {to_month: 24, face_share: 0.30}]}
  - graded_schedule: "0.10|0.30"
    value: {periods: [{to_month: 12, face_share: 0.10, premiums_multiple: 1}, {to_month: 24, face_share: 0.30, premiums_multiple: 1}]}
  - rop_flag: Y
    value: {periods: [{to_month: 24, face_share: 0, premiums_multiple: 1}]}
  - value: none
`))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		attrs map[string]string
		rop   bool // the limit has a return of premium
		none  bool // no limit: full face
	}{
		"named N":        {map[string]string{"rop_flag": "N", "graded_schedule": "0.10|0.30"}, false, false},
		"rop maybe":      {map[string]string{"rop_flag": "maybe", "graded_schedule": "0.10|0.30"}, true, false},
		"schedule other": {map[string]string{"rop_flag": "N", "graded_schedule": "0.999|invalid"}, false, true},
	} {
		pb, err := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "X", Attrs: c.attrs})
		if err != nil {
			t.Fatal(err)
		}
		l := pb.LimitedDeathBenefit
		if (l == nil) != c.none {
			t.Errorf("%s: limit %+v, want none = %v", name, l, c.none)
			continue
		}
		if l != nil && (l.Periods[0].PremiumsMultiple > 0) != c.rop {
			t.Errorf("%s: return of premium %v, want %v", name, l.Periods[0].PremiumsMultiple > 0, c.rop)
		}
	}
}
