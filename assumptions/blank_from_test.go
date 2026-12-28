package assumptions

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A blank ISWL guaranteed rate is the accumulation rate's floor, a number
// the loader takes from another input: × and + over it act on the floor for
// every kind of blank and for the key left out, as in 0.3.0 for the key left
// out (owner, 2026-12-23). Floors that differ by policy leave it at 0.
func TestOperatorOverBlankFromAnotherInput(t *testing.T) {
	dir := t.TempDir()
	base, err := filepath.Abs("../testdata/liability_assumptions_iswl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("rate.csv", "sex,value\nM,0.03\n")
	const credit = "guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.04}, renewal: {rate: 0.04}"
	const block = "interest_sensitive_whole_life:\n"
	attrs := func(cell string) map[string]string { return map[string]string{"gr": cell} }
	male := Policy{Sex: Male, IssueAge: 40, Attrs: attrs("0.03"), Numbers: []string{"gr"}}
	female := Policy{Sex: Female, IssueAge: 40, Attrs: attrs(""), Numbers: []string{"gr"}}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-12 }
	for floors, floor := range map[string]float64{
		"": 0.015,
		"  accumulation_rate: [{sex: male, value: {" + credit + ", floor: 0.02}}, {value: {" + credit + ", floor: 0.01}}]\n": 0,
		"  accumulation_rate: {" + credit + "}\n": 0,
	} {
		for _, c := range []struct {
			rate string
			men  bool // the men have 0.03 of their own
		}{
			{"~", false},
			{"[{sex: male, value: 0.03}, {value: ~}]", true},
			{"[{sex: male, value: 0.03}, {sex: female}]", true},
			{"[{sex: male, value: ~}, {value: ~}]", false},
			{"{from_inforce: gr}", true},
			{"{from_inforce: gr, default: ~}", true},
			{"{from_table: rate.csv}", true},
			{"[{sex: male, value: 0.03}, {sex: female, from_table: rate.csv}]", true},
		} {
			write("blank.yaml", "format_version: 2\nextends: "+base+"\n"+block+"  increase: credited_to_fund\n"+floors+"  guaranteed_rate: "+c.rate+"\n")
			write("once.yaml", "extends: blank.yaml\n"+block+"  guaranteed_rate: {times: 2}\n")
			write("twice.yaml", "extends: once.yaml\n"+block+"  guaranteed_rate: {plus: 0.01}\n")
			write("rows.yaml", "extends: once.yaml\n"+block+"  guaranteed_rate: [{plan: NONE, value: 0.05}, {from_base: true}]\n")
			for name, want := range map[string]func(x float64) float64{
				"blank.yaml": func(x float64) float64 { return x },
				"once.yaml":  func(x float64) float64 { return 2 * x },
				"twice.yaml": func(x float64) float64 { return 2*x + 0.01 },
				"rows.yaml":  func(x float64) float64 { return 2 * x },
			} {
				b, err := loadFixture(t, filepath.Join(dir, name))
				if err != nil {
					t.Errorf("%s, floors %q, %s: %v", c.rate, floors, name, err)
					continue
				}
				for _, p := range []Policy{male, female} {
					x := floor
					if c.men && p.Sex == Male {
						x = 0.03
					}
					if got, err := b.ISWL.GuaranteedRate.For(p); err != nil || !near(got, want(x)) {
						t.Errorf("%s, floors %q, %s: %v at %v, want %v (%v)", c.rate, floors, name, p.Sex, got, want(x), err)
					}
				}
			}
		}
	}
}

// The input blankfrom names is the one the blank follows, and floors that
// differ by policy, or none, leave it at 0 for every policy: operators act on
// that 0, as in 0.3.0, not on each policy's floor (run on v0.3.0, 2026-12-23).
func TestBlankFromNamesItsInput(t *testing.T) {
	dir := t.TempDir()
	base, err := filepath.Abs("../testdata/liability_assumptions_iswl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const key = "interest_sensitive_whole_life.guaranteed_rate"
	b, _ := NumericBlank(key)
	block := strings.Split(key, ".")[0]
	at, leaf, ok := strings.Cut(strings.TrimPrefix(b.From, block+"."), ".")
	if !ok {
		t.Fatalf("%s: blankfrom %q", key, b.From)
	}
	const credit = "guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.04}, renewal: {rate: 0.04}"
	for _, c := range []struct {
		from  string
		blank float64
	}{
		{"{" + credit + ", " + leaf + ": 0.017}", 0.017},
		{"[{sex: male, value: {" + credit + ", " + leaf + ": 0.02}}, {value: {" + credit + ", " + leaf + ": 0.02}}]", 0.02},
		{"[{sex: male, value: {" + credit + ", " + leaf + ": 0.02}}, {value: {" + credit + ", " + leaf + ": 0.01}}]", 0},
		{"[{sex: male, value: {" + credit + ", " + leaf + ": 0.02}}, {value: {" + credit + "}}]", 0},
		{"{" + credit + ", " + leaf + ": [{sex: male, value: 0.02}, {value: 0.01}]}", 0},
		{"{" + credit + ", " + leaf + ": {from_inforce: fl}}", 0},
		{"{" + credit + "}", 0},
	} {
		for op, want := range map[string]float64{"~": c.blank, "{plus: 0.01}": c.blank + 0.01, "{times: 2}": 2 * c.blank} {
			for name, text := range map[string]string{
				"base.yaml": "format_version: 2\nextends: " + base + "\n" + block + ":\n  increase: credited_to_fund\n  " + at + ": " + c.from + "\n  guaranteed_rate: ~\n",
				"op.yaml":   "extends: base.yaml\n" + block + ":\n  guaranteed_rate: " + op + "\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			basis, err := loadFixture(t, filepath.Join(dir, "op.yaml"))
			if err != nil {
				t.Errorf("%s under %s: %v", c.from, op, err)
				continue
			}
			for sex, fl := range map[Sex]string{Male: "0.02", Female: "0.01"} {
				p, err := basis.ISWL.For(Policy{Sex: sex, IssueAge: 40, Attrs: map[string]string{"fl": fl}, Numbers: []string{"fl"}})
				if err != nil || math.Abs(p.GuaranteedRate-want) > 1e-12 {
					t.Errorf("%s under %s: %v at %+v, want %v (%v)", c.from, op, sex, p, want, err)
				}
			}
		}
	}
}
