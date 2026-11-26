package assumptions

import (
	"slices"
	"strings"
	"testing"
)

// numbered is a policy whose qnq attribute the layout declares kind:
// number.
func numbered(qnq string) Policy {
	p := withAttrs(Male, 40, "A", map[string]string{"qnq": qnq})
	p.Numbers = []string{"qnq"}
	return p
}

// Rules on a number attribute: between is inclusive at both ends, at_least
// and at_most are open-ended, exact values compare as numbers (3 matches
// 3.0), and a blank cell never matches a range but falls to a later rule.
func TestVaryingAttributeRanges(t *testing.T) {
	body := strings.Replace(validYAML, "  scalar: 1.00\n", `  scalar:
    - {qnq: {between: [3, 7]}, value: 0.9}
    - {qnq: {at_least: 8}, value: 0.8}
    - {qnq: {at_most: -1}, value: 0.6}
    - {qnq: [1, 2.5], value: 1.0}
    - {value: 1.1}
`, 1)
	b, err := LoadBasis(writeBasis(t, body))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		cell string
		want float64
	}{
		{"3", 0.9}, {"7", 0.9}, {"5.5", 0.9}, {"7.0", 0.9}, {" 3 ", 0.9},
		{"7.01", 1.1}, {"8", 0.8}, {"1e6", 0.8},
		{"-1", 0.6}, {"-40", 0.6}, {"-0.5", 1.1},
		{"1", 1.0}, {"1.0", 1.0}, {"2.50", 1.0}, {"2", 1.1},
		{"", 1.1},
	} {
		pb, err := b.For(numbered(c.cell))
		if err != nil {
			t.Fatal(err)
		}
		if pb.Mortality.Scalar != c.want {
			t.Errorf("qnq %q: scalar %v, want %v", c.cell, pb.Mortality.Scalar, c.want)
		}
	}
	// On a text attribute, exact values stay text: 1.0 is not 1.
	p := withAttrs(Male, 40, "A", map[string]string{"qnq": "1.0"})
	if pb, err := b.For(p); err != nil || pb.Mortality.Scalar != 1.1 {
		t.Errorf("text qnq 1.0: scalar %v (%v), want 1.1", pb.Mortality.Scalar, err)
	}
	var ranges []string
	for _, u := range AttributeUsesOf(b).Ranges() {
		ranges = append(ranges, u.Key+" "+u.Attribute)
	}
	if !slices.Equal(ranges, []string{"mortality.scalar qnq"}) {
		t.Errorf("range uses %v", ranges)
	}
}

// A code of codes on a number attribute compares as a number too.
func TestFromInforceCodesNumber(t *testing.T) {
	body := strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar: {from_inforce: qnq, codes: {\"3\": 0.9, \"4\": 0.8}, default: 1.0}\n", 1)
	b, err := LoadBasis(writeBasis(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if pb, err := b.For(numbered("3.0")); err != nil || pb.Mortality.Scalar != 0.9 {
		t.Errorf("qnq 3.0: scalar %v (%v), want 0.9", pb.Mortality.Scalar, err)
	}
}

// A malformed range is a load error naming the attribute.
func TestVaryingAttributeRangeErrors(t *testing.T) {
	for _, c := range []struct{ rule, want string }{
		{"{qnq: {between: [7, 3]}, value: 0.9}", "qnq: between [7, 3] has its lowest above its highest"},
		{"{qnq: {between: [3]}, value: 0.9}", "qnq: between must be two numbers"},
		{"{qnq: {between: [3, x]}, value: 0.9}", "qnq: between must be two numbers"},
		{"{qnq: {between: 3}, value: 0.9}", "qnq: between must be two numbers"},
		{"{qnq: {at_least: x}, value: 0.9}", "qnq: at_least must be a number"},
		{"{qnq: {at_most: [1, 2]}, value: 0.9}", "qnq: at_most must be a number"},
		{"{qnq: {at_least: 1, at_most: 5}, value: 0.9}", "qnq: give one of between, at_least, at_most in a range, not 2"},
		{"{qnq: {above: 1}, value: 0.9}", `qnq: unknown key "above" in a range`},
	} {
		body := strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar:\n    - "+c.rule+"\n    - {value: 1.0}\n", 1)
		_, err := LoadBasis(writeBasis(t, body))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", c.rule, err, c.want)
		}
	}
}
