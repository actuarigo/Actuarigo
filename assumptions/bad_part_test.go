package assumptions

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A part of a read the loader refuses is refused whatever sits over it: an
// operator, two, or a sensitivity's rows with the rest left on Base. An
// operator once gave a code with no value the field's blank, scaled, so the
// file loaded and every other in-force cell ran at the default. The same
// reads with nothing wrong in them load, and each cell is scaled; a cell the
// read has no value for (a code not listed, no rule) stops in all of them.
// Once for a key whose blank is a number of its own, once for one whose blank
// is another input's (blankfrom).
func TestBadPartUnderOperator(t *testing.T) {
	dir := t.TempDir()
	product, err := filepath.Abs("../testdata/liability_assumptions_iswl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("good.csv", "sex,value\nM,0.8\n")
	write("text.csv", "sex,value\nM,abc\n")
	write("blank.csv", "sex,value\nM,\n")
	for _, k := range []struct {
		key   string // block.key
		blank float64
		get   func(b *Basis) *Varying[float64]
	}{
		{"lapse.scalar", 1, func(b *Basis) *Varying[float64] { return &b.LapseScalar }},
		{"interest_sensitive_whole_life.guaranteed_rate", 0.015, func(b *Basis) *Varying[float64] { return &b.ISWL.GuaranteedRate }},
	} {
		badParts(t, dir, product, k.key, k.blank, k.get)
	}
	for key, b := range numericBlankDefaults() { // every number, in list items and varied blocks too
		if b.From != "" && key != "interest_sensitive_whole_life.guaranteed_rate" {
			t.Errorf("%s is another input's number (blankfrom) too: add it to the keys above and to TestBlankFromNamesItsInput", key)
		}
	}
}

// badLine is where a value that is not a number is.
var badLine = regexp.MustCompile(`\w+\.yaml:\d+: \S+ takes a number, not "`)

func badParts(t *testing.T, dir, product, key string, blank float64, get func(b *Basis) *Varying[float64]) {
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	block, leaf, _ := strings.Cut(key, ".")
	more := ""
	if block == "interest_sensitive_whole_life" { // the rate is read there only
		more = "  increase: credited_to_fund\n"
	}
	scalar := func(name, base, value string) {
		write(name, "extends: "+base+"\n"+block+":\n  "+leaf+": "+value+"\n")
	}
	const read = "{from_inforce: num, default: 0.5}"
	const codes = "{from_inforce: num, codes: {A: 0.8, B: 0.4}, default: 0.5}"
	cells := []string{"0.8", "0.4", "", "A", "B", "Y"}
	policy := func(cell string) Policy {
		return Policy{Sex: Male, IssueAge: 40, Attrs: map[string]string{"num": cell}, Numbers: []string{"num"}}
	}
	var stop = math.NaN() // the policy's own error, with an operator or without
	for _, c := range []struct {
		base, child string    // the child over the base; "" is none
		want        []float64 // at each cell; nil: refused
	}{
		// Nothing wrong.
		{read, "", []float64{0.8, 0.4, 0.5, stop, stop, stop}},
		{read, "{default: 0.6}", []float64{0.8, 0.4, 0.6, stop, stop, stop}},
		{read, "{default: ~}", []float64{0.8, 0.4, blank, stop, stop, stop}},
		{read, "{codes: {Y: 0.7}}", []float64{0.5, 0.5, 0.5, 0.5, 0.5, 0.7}},
		{codes, "", []float64{0.5, 0.5, 0.5, 0.8, 0.4, 0.5}},
		{codes, "{codes: {Y: 0.7}}", []float64{0.5, 0.5, 0.5, 0.8, 0.4, 0.7}},
		{codes, "{codes: {A: ~}}", []float64{0.5, 0.5, 0.5, 0.5, 0.4, 0.5}}, // a blank over a value takes the code out
		{"{from_inforce: num, codes: {A: 0.8, B: 0.4}}", "", []float64{stop, stop, stop, 0.8, 0.4, stop}},
		{"{from_inforce: num, codes: {A: 0.8, B: 0.4}, default: ~}", "", []float64{stop, stop, stop, 0.8, 0.4, stop}},
		{"{from_inforce: num, codes: {A: 0.8, B: 0.4}, default: B}", "", []float64{0.4, 0.4, 0.4, 0.8, 0.4, 0.4}},
		{"{from_table: good.csv}", "", []float64{0.8, 0.8, 0.8, 0.8, 0.8, 0.8}},
		{"[{sex: female, value: 0.3}, {from_inforce: num, default: 0.5}]", "", []float64{0.8, 0.4, 0.5, stop, stop, stop}},
		{"[{sex: female, value: 0.3}, {value: ~}]", "", []float64{blank, blank, blank, blank, blank, blank}},
		// No value for some: rules with none for the men, or a link over them.
		{"[{sex: female, value: 0.3}]", "", []float64{stop, stop, stop, stop, stop, stop}},
		{"[{num: A, value: 0.8}]", "", []float64{stop, stop, stop, 0.8, stop, stop}},
		{"{from_inforce: num, codes: {A: 0.8, B: 0.4}}", "[{sex: female, value: 0.7}, {from_base: true}]", []float64{stop, stop, stop, 0.8, 0.4, stop}},
		{"{from_inforce: num, codes: {A: 0.8, B: 0.4}}", "[{sex: male, from_base: true}, {value: 0.7}]", []float64{stop, stop, stop, 0.8, 0.4, stop}},
		{"[{num: A, value: 0.8}]", "[{sex: female, value: 0.7}, {from_base: true}]", []float64{stop, stop, stop, 0.8, stop, stop}},
		// A bad part, in the base or in the child.
		{read, "{codes: {Y: ~}}", nil},
		{"{from_inforce: num, codes: {Y: ~}, default: 0.5}", "", nil},
		{"{from_inforce: num, codes: {A: 0.8, Y: ~}, default: 0.5}", "", nil},
		{"{from_inforce: num, codes: {A: 0.8, Y: ~}}", "", nil},
		{read, "{codes: {Y: abc}}", nil},
		{read, "{codes: {Y: .nan}}", nil},
		{read, "{codes: {}}", nil},
		{read, "{codes: 3}", nil},
		{read, "{default: abc}", nil},
		{read, "{from_inforce: ~}", nil},
		{codes, "{from_inforce: ~}", nil},
		{"{from_inforce: ~, codes: {A: 0.8}, default: 0.5}", "", nil},
		{"{from_inforce: num, codes: ~, default: 0.5}", "", nil},
		{read, "{other: 1}", nil},
		{codes, "{codes: {A: abc}}", nil},
		{codes, "{default: C}", nil},
		{"{from_table: text.csv}", "", nil},
		{"{from_table: blank.csv}", "", nil},
		{"{from_table: missing.csv}", "", nil},
		{"{from_table: good.csv}", "{default: 0.5}", nil},
		{"{from_table: good.csv}", "{codes: {Y: ~}}", nil},
		{"[{sex: female, value: abc}, {value: 0.5}]", "", nil},
		{"[{sex: female, value: {a: 1}}, {value: 0.5}]", "", nil},
		{"[{sex: female, from_table: text.csv}, {value: 0.5}]", "", nil},
		{"[{sex: female, from_table: missing.csv}, {value: 0.5}]", "", nil},
		{"[{sex: female, from_inforce: num, default: abc}, {value: 0.5}]", "", nil},
		{"[{sex: female, from_inforce: num, codes: {Y: ~}}, {value: 0.5}]", "", nil},
	} {
		write("base.yaml", "format_version: 2\nextends: "+product+"\n"+block+":\n"+more+"  "+leaf+": "+c.base+"\n")
		top := "base.yaml"
		if c.child != "" {
			top = "child.yaml"
			scalar(top, "base.yaml", c.child)
		}
		scalar("times.yaml", top, "{times: 3}")
		scalar("plus.yaml", top, "{plus: 0.1}")
		scalar("both.yaml", "times.yaml", "{plus: 0.1}")
		scalar("rows.yaml", top, "[{plan: NONE, value: 0.9}, {from_base: true}]")
		scalar("rows_over_times.yaml", "times.yaml", "[{plan: NONE, value: 0.9}, {from_base: true}]")
		scalar("times_over_rows.yaml", "rows.yaml", "{times: 3}")
		_, alone := loadFixture(t, filepath.Join(dir, top))
		if (alone != nil) != (c.want == nil) {
			t.Errorf("%s + %s alone: %v", c.base, c.child, alone)
			continue
		}
		same := func(x float64) float64 { return x }
		times := func(x float64) float64 { return 3 * x }
		for name, op := range map[string]func(float64) float64{
			top: same, "times.yaml": times, "plus.yaml": func(x float64) float64 { return x + 0.1 },
			"both.yaml": func(x float64) float64 { return 3*x + 0.1 },
			"rows.yaml": same, "rows_over_times.yaml": times, "times_over_rows.yaml": times,
		} {
			label := fmt.Sprintf("%s: %s + %s, %s", key, c.base, c.child, name)
			b, err := loadFixture(t, filepath.Join(dir, name))
			if c.want == nil {
				if err == nil {
					t.Errorf("%s loads; alone: %v", label, alone)
				} else if strings.Contains(alone.Error(), "no value") && !strings.Contains(err.Error(), "no value") {
					t.Errorf("%s: %v; alone: %v", label, err, alone)
				} else if at, _, _ := strings.Cut(badLine.FindString(alone.Error()), ": "); name == "rows.yaml" && at != "" && !strings.Contains(err.Error(), at) {
					t.Errorf("%s: %v; it is at %s", label, err, at) // the file and line the text is in
				}
				continue
			}
			if err != nil {
				t.Errorf("%s: %v", label, err)
				continue
			}
			for i, cell := range cells {
				got, err := get(b).For(policy(cell))
				if want := c.want[i]; math.IsNaN(want) != (err != nil) || err == nil && math.Abs(got-op(want)) > 1e-12 {
					t.Errorf("%s, cell %q: %v (%v), want %v", label, cell, got, err, op(want))
				}
			}
		}
	}
}
