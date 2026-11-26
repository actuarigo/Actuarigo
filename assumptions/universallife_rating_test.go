package assumptions

import (
	"strings"
	"testing"
)

// coi.rating and coi.flat_extra: 1 and 0 when the file leaves them out;
// ordinary varying assumptions, by rule or read from an in-force attribute;
// a rating not above 0 or a negative flat extra is refused, in the file or
// on a record.
func TestUniversalLifeCOIRating(t *testing.T) {
	b, err := LoadBasis(writeULBasis(t, universalLifeYAML))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Male, IssueAge: 36})
	if err != nil {
		t.Fatal(err)
	}
	if p := pb.UniversalLife; p.COIRating != 1 || p.COIFlatExtra != 0 {
		t.Fatalf("defaults: rating %v, flat extra %v; want 1 and 0", p.COIRating, p.COIFlatExtra)
	}

	rated := strings.Replace(universalLifeYAML, "      - {value: 1.0}\n",
		"      - {value: 1.0}\n    rating: {from_inforce: table_rating, default: 1}\n    flat_extra:\n      - {plan: FE, value: 5}\n      - {value: 0}\n", 1)
	if b, err = LoadBasis(writeULBasis(t, rated)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		plan, attr       string
		rating, flatXtra float64
	}{{"A", "2", 2, 0}, {"A", "", 1, 0}, {"FE", "1.5", 1.5, 5}} {
		pb, err := b.For(withAttrs(Male, 36, c.plan, map[string]string{"table_rating": c.attr}))
		if err != nil {
			t.Fatal(err)
		}
		if p := pb.UniversalLife; p.COIRating != c.rating || p.COIFlatExtra != c.flatXtra {
			t.Errorf("plan %s, table_rating %q: rating %v, flat extra %v; want %v and %v", c.plan, c.attr, p.COIRating, p.COIFlatExtra, c.rating, c.flatXtra)
		}
	}
	if _, err := b.For(withAttrs(Male, 36, "A", map[string]string{"table_rating": "0"})); err == nil || !strings.Contains(err.Error(), "coi.rating = 0 must be positive") {
		t.Errorf("a record's rating of 0: %v", err)
	}

	for body, want := range map[string]string{
		"    rating: 0\n":      "universal_life.coi.rating = 0 must be positive",
		"    flat_extra: -1\n": "universal_life.coi.flat_extra = -1 must not be negative",
	} {
		bad := strings.Replace(universalLifeYAML, "      - {value: 1.0}\n", "      - {value: 1.0}\n"+body, 1)
		if _, err := LoadBasis(writeULBasis(t, bad)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}
