package assumptions

import (
	"strings"
	"testing"
)

// Rating grade-off ages left blank in a rule are both keys left out: the
// full rating, for that rule's policies. One of the two blank is refused,
// as it is for a whole file.
func TestBlankGradeOffIsFullRating(t *testing.T) {
	load := func(start, end string) (*Basis, error) {
		return LoadBasis(writeBasis(t, strings.Replace(validYAML, "  scalar: 1.00\n",
			"  scalar: 1.00\n  rated_age_grade_off:\n    start_age: "+start+"\n    end_age: "+end+"\n", 1)))
	}
	for _, blank := range []string{"~", "null"} {
		b, err := load("[{sex: male, value: 60}, {value: "+blank+"}]", "[{sex: male, value: 80}, {value: "+blank+"}]")
		if err != nil {
			t.Fatal(err)
		}
		g, err := b.MortalityRatedAgeGradeOff.For(Policy{Sex: Male})
		if err != nil || g == nil || *g != (RatedAgeGradeOff{StartAge: 60, EndAge: 80}) {
			t.Errorf("typed: %+v %v", g, err)
		}
		if g, err := b.MortalityRatedAgeGradeOff.For(Policy{Sex: Female}); err != nil || g != nil {
			t.Errorf("blank: %+v %v, want the full rating", g, err)
		}
	}
	if b, err := load("[{value: ~}]", "[{value: ~}]"); err != nil {
		t.Error(err)
	} else if g, err := b.MortalityRatedAgeGradeOff.For(Policy{}); err != nil || g != nil {
		t.Errorf("every rule blank: %+v %v", g, err)
	}
	b, err := load("[{sex: male, value: 60}, {value: ~}]", "80")
	if err == nil {
		_, err = b.MortalityRatedAgeGradeOff.For(Policy{Sex: Female})
	}
	if err == nil || !strings.Contains(err.Error(), "needs both start_age and end_age") {
		t.Errorf("one age blank: %v", err)
	}
}
