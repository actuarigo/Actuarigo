package assumptions

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// withAttrs is a policy with in-force attributes.
func withAttrs(sex Sex, age int, plan string, attrs map[string]string) Policy {
	return Policy{Sex: sex, IssueAge: age, PlanCode: plan, Attrs: attrs}
}

// Rules on in-force attributes: any key but the built-in ones and the
// value keys is an attribute, one value or a list, matched exactly as text,
// alone or with built-in keys.
func TestVaryingAttributeRules(t *testing.T) {
	body := strings.Replace(validYAML, "  scalar: 1.00\n", `  scalar:
    - {mort_table: GI, sex: male, issue_age: [0, 59], value: 0.5}
    - {mort_table: [SI, FU], channel: bank, value: 0.7}
    - {mort_table: [SI, FU], value: 0.8}
    - {value: 1.0}
`, 1)
	b, err := LoadBasis(writeBasis(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if got := b.MortalityScalar.Attributes(); !slices.Equal(got, []string{"sex", "issue_age", "channel", "mort_table"}) {
		t.Errorf("Attributes() = %v, want the built-ins first, then the attributes sorted", got)
	}
	if got := b.Attributes(); !slices.Equal(got, []string{"channel", "mort_table"}) {
		t.Errorf("Basis.Attributes() = %v", got)
	}
	for _, c := range []struct {
		p    Policy
		want float64
	}{
		{withAttrs(Male, 40, "A", map[string]string{"mort_table": "GI"}), 0.5},
		{withAttrs(Female, 40, "A", map[string]string{"mort_table": "GI"}), 1.0},
		{withAttrs(Male, 60, "A", map[string]string{"mort_table": "GI"}), 1.0},
		{withAttrs(Male, 40, "A", map[string]string{"mort_table": "SI", "channel": "bank"}), 0.7},
		{withAttrs(Male, 40, "A", map[string]string{"mort_table": "FU", "channel": "Bank"}), 0.8}, // exact, case-sensitive
		{withAttrs(Male, 40, "A", map[string]string{"mort_table": "FU"}), 0.8},
		{withAttrs(Male, 40, "A", map[string]string{"mort_table": ""}), 1.0}, // blank matches only rules that do not name it
		{withAttrs(Male, 40, "A", nil), 1.0},
	} {
		pb, err := b.For(c.p)
		if err != nil {
			t.Fatal(err)
		}
		if pb.Mortality.Scalar != c.want {
			t.Errorf("%v: scalar %v, want %v", c.p, pb.Mortality.Scalar, c.want)
		}
	}
	// A typo in a built-in key reads as an attribute (the run checks the
	// layout declares it).
	typo := strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar:\n    - {smokr: smoker, value: 0.5}\n    - {value: 1.0}\n", 1)
	if b, err = LoadBasis(writeBasis(t, typo)); err != nil {
		t.Fatal(err)
	}
	if got := b.Attributes(); !slices.Equal(got, []string{"smokr"}) {
		t.Errorf("a typo of smoker: Attributes() = %v, want [smokr]", got)
	}
	uses := AttributeUsesOf(b).Uses
	if len(uses) != 1 || uses[0] != (AttributeUse{Key: "mortality.scalar", Attribute: "smokr"}) {
		t.Errorf("uses = %+v", uses)
	}
}

// The walk finds an attribute in a nested block (a list item's field
// behind a pointer), and in a top-level block of a loaded basis.
func TestAttributeUsesNested(t *testing.T) {
	type item struct{ V Varying[float64] }
	type block struct{ Items []item }
	v := Varying[float64]{name: "block.items.v", rules: []rule[float64]{{when: match{ageMax: -1, attrs: map[string][]string{"channel": {"bank"}}}, value: 1}, {when: matchAll, value: 2}}}
	x := struct {
		Name  string
		Block *block
	}{"x", &block{Items: []item{{Flat(1.0)}, {v}}}}
	if got := AttributeUsesOf(x).Uses; len(got) != 1 || got[0] != (AttributeUse{Key: "block.items.v", Attribute: "channel"}) {
		t.Errorf("nested walk: %+v", got)
	}
	b, err := LoadBasis(writeEndowmentBasis(t, "endowment:\n  maturity_pct_of_face:\n    - {channel: bank, value: 0.5}\n    - {value: 1}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := AttributeUsesOf(b).Uses; len(got) != 1 || got[0] != (AttributeUse{Key: "endowment.maturity_pct_of_face", Attribute: "channel"}) {
		t.Errorf("endowment block: %+v", got)
	}
	// Check resolves it: a record that matches no rule is its error.
	b, err = LoadBasis(writeEndowmentBasis(t, "endowment:\n  maturity_pct_of_face:\n    - {channel: bank, value: 0.5}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := AttributeUsesOf(b).Check(withAttrs(Male, 40, "A", map[string]string{"channel": "agency"})); err == nil || !strings.Contains(err.Error(), "endowment.maturity_pct_of_face: no rule matches") {
		t.Errorf("Check: %v", err)
	}
}

// A number from an in-force attribute: the whole assumption, or a rule's
// value; a blank cell takes the default; the loader's checks apply to each
// record's value.
func TestFromInforce(t *testing.T) {
	body := strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar: {from_inforce: mort_adj, default: 1.0}\n", 1)
	body = strings.Replace(body, "rpu_election: 0.0\n", "eti_election:\n  - {plan: A1, from_inforce: eti}\n  - {value: 1}\n", 1)
	b, err := LoadBasis(writeBasis(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if !b.MortalityScalar.ReadsInforce() || b.MortalityScalar.IsFlat() {
		t.Error("mortality.scalar reads the in-force file and is not flat")
	}
	if got := AttributeUsesOf(b).FromInforce(); len(got) != 2 {
		t.Errorf("FromInforce = %+v", got)
	}
	for _, c := range []struct {
		attrs        map[string]string
		plan         string
		scalar, rpu  float64
		wantErrParts []string
	}{
		{map[string]string{"mort_adj": "0.9"}, "B", 0.9, 1, nil},
		{map[string]string{"mort_adj": ""}, "B", 1.0, 1, nil},
		{map[string]string{"mort_adj": "1.15", "eti": "0"}, "A1", 1.15, 0, nil},
		{map[string]string{"mort_adj": "x"}, "B", 0, 0, []string{"mortality.scalar", "mort_adj", `"x" is not a number`}},
		{map[string]string{"mort_adj": "-0.5"}, "B", 0, 0, []string{"mortality.scalar", "must not be negative"}},
		{map[string]string{"mort_adj": "1", "eti": ""}, "A1", 1, 0, nil}, // blank uses the field's declared default
		{map[string]string{"mort_adj": "1", "eti": "0.5"}, "A1", 0, 0, []string{"eti_election", "must be 0 or 1"}},
	} {
		p := withAttrs(Male, 40, c.plan, c.attrs)
		pb, err := b.For(p)
		checkErr := AttributeUsesOf(b).Check(p)
		if c.wantErrParts != nil {
			if err == nil || checkErr == nil {
				t.Errorf("%v: no error (Check: %v)", c.attrs, checkErr)
				continue
			}
			for _, part := range c.wantErrParts {
				if !strings.Contains(err.Error(), part) || !strings.Contains(checkErr.Error(), part) {
					t.Errorf("%v: error %q (Check %q), want mention of %q", c.attrs, err, checkErr, part)
				}
			}
			continue
		}
		if err != nil || checkErr != nil {
			t.Errorf("%v: %v (Check: %v)", c.attrs, err, checkErr)
			continue
		}
		if pb.Mortality.Scalar != c.scalar || pb.ETIElection != c.rpu {
			t.Errorf("%v: scalar %v eti %v, want %v %v", c.attrs, pb.Mortality.Scalar, pb.ETIElection, c.scalar, c.rpu)
		}
	}
	// The default is a value the file gives: checked at load.
	if _, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar: {from_inforce: mort_adj, default: -1}\n", 1))); err == nil || !strings.Contains(err.Error(), "mortality.scalar = -1 must not be negative") {
		t.Errorf("a negative default: %v", err)
	}
}

// Text codes mapped to values are rules on the attribute: the same basis as
// the rules written out, a default as a code or a value, and an unknown
// code without a default an error naming the attribute and the code.
func TestFromInforceCodes(t *testing.T) {
	male, _ := filepath.Abs("../testdata/tables/2015_preneed_basic_male_alb.csv")
	other, _ := filepath.Abs("../testdata/tables/ssa_2015_period_male_alb.csv")
	table := func(form string) *Basis {
		t.Helper()
		b, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "  table: TABLE\n", "  table: "+form+"\n", 1)))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	codes := table("{from_inforce: mort_table, codes: {GI: " + male + ", SI: " + other + "}}")
	rules := table("\n    - {mort_table: GI, value: " + male + "}\n    - {mort_table: SI, value: " + other + "}")
	for _, code := range []string{"GI", "SI"} {
		p := withAttrs(Male, 40, "A", map[string]string{"mort_table": code})
		a, errA := codes.For(p)
		b, errB := rules.For(p)
		if errA != nil || errB != nil || !reflect.DeepEqual(a, b) {
			t.Errorf("%s: codes and rules differ: %v %v", code, errA, errB)
		}
	}
	_, err := codes.For(withAttrs(Male, 40, "A", map[string]string{"mort_table": "FU"}))
	if err == nil || !strings.Contains(err.Error(), `mortality.table: in-force attribute mort_table = "FU" is not in codes`) {
		t.Errorf("unknown code: %v", err)
	}
	byCode := table("{from_inforce: mort_table, codes: {GI: " + male + ", SI: " + other + "}, default: SI}")
	byValue := table("{from_inforce: mort_table, codes: {GI: " + male + "}, default: " + other + "}")
	want, _ := codes.For(withAttrs(Male, 40, "A", map[string]string{"mort_table": "SI"}))
	for _, b := range []*Basis{byCode, byValue} {
		got, err := b.For(withAttrs(Male, 40, "A", map[string]string{"mort_table": "FU"}))
		if err != nil || got.Mortality.Table == nil || got.Mortality.Table.Name != want.Mortality.Table.Name {
			t.Errorf("default: %+v %v", got.Mortality.Table, err)
		}
	}
	// Numbers take codes too.
	num, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar: {from_inforce: uw, codes: {P: 0.8, S: 1.0, X: 1.5}}\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if pb, err := num.For(withAttrs(Male, 40, "A", map[string]string{"uw": "X"})); err != nil || pb.Mortality.Scalar != 1.5 {
		t.Errorf("number codes: %v %v", pb.Mortality.Scalar, err)
	}
	// A code's value is checked at load.
	if _, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar: {from_inforce: uw, codes: {P: -0.8}}\n", 1))); err == nil || !strings.Contains(err.Error(), "must not be negative") {
		t.Errorf("a negative code value: %v", err)
	}
}

// The forms the loader refuses.
func TestFromInforceRejected(t *testing.T) {
	for name, c := range map[string]struct{ old, new, want string }{
		"text": {"  table: TABLE\n", "  table: {from_inforce: mort_table}\n", "mortality.table takes from_inforce only for a number or a list by policy year; for text use codes"},
		"vector codes": {"lapse_by_policy_year: []\n", "lapse_by_policy_year: {from_inforce: lapse_curve, codes: {A: [0.1]}}\n",
			"takes codes only for a value that is one number or text"},
		"both":            {"  scalar: 1.00\n", "  scalar:\n    - {from_inforce: a, value: 1}\n", "give value or from_inforce, not both"},
		"lone default":    {"  scalar: 1.00\n", "  scalar:\n    - {plan: A, value: 1, default: 2}\n    - {value: 1}\n", "default goes with from_inforce"},
		"codes in a rule": {"  scalar: 1.00\n", "  scalar:\n    - {from_inforce: a, codes: {X: 1}}\n", "codes goes in the mapping form"},
		"reserved name":   {"  scalar: 1.00\n", "  scalar: {from_inforce: plan}\n", "reserved rule key"},
		"bad name":        {"  scalar: 1.00\n", "  scalar: {from_inforce: MortAdj}\n", "lower snake case"},
		"extra key":       {"  scalar: 1.00\n", "  scalar: {from_inforce: a, plan: A}\n", `unknown key "plan" with from_inforce`},
		"empty codes":     {"  scalar: 1.00\n", "  scalar: {from_inforce: a, codes: {}}\n", "codes is empty"},
	} {
		body := strings.Replace(validYAML, c.old, c.new, 1)
		if body == validYAML {
			t.Fatalf("%s: test setup", name)
		}
		_, err := LoadBasis(writeBasis(t, body))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want mention of %q", name, err, c.want)
		}
	}
}

// A list by policy year read from the in-force file (UI03): the record's
// number for every policy year.
func TestFromInforceVector(t *testing.T) {
	b, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "lapse_by_policy_year: []\n", "lapse_by_policy_year: {from_inforce: lapse_flat}\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := b.LapseByPolicyYear.For(withAttrs(Male, 40, "A", map[string]string{"lapse_flat": "0.07"})); err != nil || len(got) != 1 || got[0] != 0.07 {
		t.Errorf("lapse rates %v %v, want [0.07]", got, err)
	}
}
