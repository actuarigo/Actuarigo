package assumptions

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func lapseScalar(t *testing.T, dir, name, text string) (Varying[float64], error) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBasis(p)
	if err != nil {
		return Varying[float64]{}, err
	}
	return b.LapseScalar, nil
}

// A rule left to the base (from_base) gives a policy what the base file
// gives that policy, whatever conditions the two lists have: plan and
// cohort codes as text (01 is not 1), issue-age bands and ranges that
// partly overlap. The oracle is the engine's own matching of each list.
func TestRuleLinksMatchTheEngine(t *testing.T) {
	dir, rng := t.TempDir(), rand.New(rand.NewSource(1643))
	var policies []Policy
	for _, sex := range []Sex{Male, Female} {
		for _, plan := range []string{"1", "01", "A"} {
			for age := 20; age < 80; age += 5 {
				for _, cell := range []string{"1", "2", "2.0", "4.5", "6", "9"} {
					policies = append(policies, Policy{Sex: sex, PlanCode: plan, Cohort: plan, IssueAge: age, Attrs: map[string]string{"qnq": cell}, Numbers: []string{"qnq"}})
				}
			}
		}
	}
	pick := func(xs ...string) string { return xs[rng.Intn(len(xs))] }
	conds := func() string {
		var c []string
		if rng.Intn(3) == 0 {
			c = append(c, "sex: "+pick("male", "F"))
		}
		if rng.Intn(3) == 0 {
			c = append(c, "plan: "+pick("'01'", "'1'", "A", "['1', A]"))
		}
		if rng.Intn(5) == 0 {
			c = append(c, "cohort: "+pick("'01'", "'1'"))
		}
		if rng.Intn(2) == 0 {
			lo := 20 + rng.Intn(50)
			c = append(c, fmt.Sprintf("issue_age: [%d, %d]", lo, lo+rng.Intn(30)))
		}
		if rng.Intn(3) == 0 {
			lo := rng.Intn(7)
			c = append(c, "qnq: "+pick(fmt.Sprintf("{between: [%d, %d]}", lo, lo+rng.Intn(5)), fmt.Sprintf("{at_least: %d}", lo), fmt.Sprintf("{at_most: %d}", lo), "2", "'2.0'", "[6, 9]"))
		}
		return strings.Join(c, ", ")
	}
	rule := func(c, value string) string {
		if c != "" {
			c += ", "
		}
		return "    - {" + c + value + "}\n"
	}
	overlaps, linked, unsure, stops := 0, 0, 0, 0
	for range 600 {
		base := "lapse:\n  scalar:\n"
		for i := range 1 + rng.Intn(4) {
			base += rule(conds(), fmt.Sprintf("value: %d", i+1))
		}
		switch rng.Intn(6) {
		case 0: // no rule for some policies: they stop
		case 1:
			base = []string{"lapse: {}\n", "lapse:\n  scalar: ~\n"}[rng.Intn(2)]
		default:
			base += rule("", "value: 9")
		}
		child, marked := "extends: base.yaml\nlapse:\n  scalar:\n", "lapse:\n  scalar:\n"
		for i := range 1 + rng.Intn(3) {
			c := conds()
			if rng.Intn(2) == 0 {
				child, marked = child+rule(c, "from_base: true"), marked+rule(c, fmt.Sprintf("value: %d", 1000+i))
			} else {
				typed := rule(c, fmt.Sprintf("value: %d", 100+i))
				child, marked = child+typed, marked+typed
			}
		}
		child, marked = child+rule("", "from_base: true"), marked+rule("", "value: 1000")
		theirs, err1 := lapseScalar(t, dir, "base.yaml", base)
		first, err2 := lapseScalar(t, dir, "marked.yaml", marked)
		if err1 != nil || err2 != nil {
			t.Fatal(err1, err2)
		}
		got, err := lapseScalar(t, dir, "child.yaml", child)
		if err != nil {
			if !strings.Contains(err.Error(), "write it as the base does") {
				t.Fatalf("%v\n%s%s", err, base, child)
			}
			unsure++
			continue
		}
		linked++
		for _, p := range policies {
			want, err := first.For(p)
			if err != nil {
				t.Fatal(err)
			}
			if want >= 1000 {
				if want, err = theirs.For(p); err != nil {
					// No rule of the base's for it: the same stop.
					if _, stop := got.For(p); stop == nil || stop.Error() != err.Error() {
						t.Fatalf("%+v: %v, the base's %v\n%s%s", p, stop, err, base, child)
					}
					stops++
					continue
				} else if want < 9 {
					overlaps++
				}
			}
			if v, err := got.For(p); err != nil || v != want {
				t.Fatalf("%+v gets %v (%v), want %v\n%s%s", p, v, err, want, base, child)
			}
		}
	}
	t.Logf("%d files, %d refused, %d policies given a base rule of their own", linked, unsure, overlaps)
	if linked < 300 || unsure == 0 || overlaps < 1000 || stops < 100 {
		t.Error("too little compared")
	}
}

// The reviewed case: plan 01 left to a base whose rule is plan 1's.
func TestRuleLinksPlanCodeIsText(t *testing.T) {
	dir := t.TempDir()
	if _, err := lapseScalar(t, dir, "base.yaml", "lapse:\n  scalar:\n    - {plan: '1', value: 0.05}\n    - {value: 0.03}\n"); err != nil {
		t.Fatal(err)
	}
	v, err := lapseScalar(t, dir, "child.yaml", "extends: base.yaml\nlapse:\n  scalar:\n    - {plan: '01', from_base: true}\n    - {value: 7}\n")
	if err != nil {
		t.Fatal(err)
	}
	for plan, want := range map[string]float64{"01": 0.03, "1": 7} {
		if got, err := v.For(Policy{PlanCode: plan}); err != nil || got != want {
			t.Errorf("plan %s gets %v (%v), want %v", plan, got, err, want)
		}
	}
}

// Rows left on a base that only scales a key: the key's default, scaled as
// the base's own load scales it; a key with no default is refused in the
// base's words. A hand-written file cannot ask for it.
func TestRuleLinksOverAScaledBlank(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	base, err := filepath.Abs("../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const linked = "[{sex: female, value: 1.6}, {sex: male, from_base: true}, {from_base: true}]"
	write("mid.yaml", "format_version: 2\nextends: "+base+"\nlapse:\n  scalar: ~\n")
	write("mid1.yaml", "extends: mid.yaml\nlapse:\n  scalar: {times: 1.5}\n")
	write("mid2.yaml", "extends: mid1.yaml\nlapse:\n  scalar: {plus: 0.25}\n")
	for name, want := range map[string]float64{"mid1.yaml": 1.5, "mid2.yaml": 1.75} {
		v, err := lapseScalar(t, dir, "line.yaml", "extends: "+name+"\nlapse:\n  scalar: "+linked+"\n")
		if err != nil {
			t.Fatal(err)
		}
		for sex, want := range map[Sex]float64{Male: want, Female: 1.6} {
			if got, err := v.For(Policy{Sex: sex, IssueAge: 40}); err != nil || got != want {
				t.Errorf("over %s: %v at %v, want %v (%v)", name, sex, got, want, err)
			}
		}
		v, err = lapseScalar(t, dir, "over.yaml", "extends: line.yaml\nlapse:\n  scalar: {times: 2}\n")
		if err != nil {
			t.Fatal(err)
		}
		for sex, want := range map[Sex]float64{Male: 2 * want, Female: 3.2} {
			if got, err := v.For(Policy{Sex: sex, IssueAge: 40}); err != nil || got != want {
				t.Errorf("× 2 over the rows over %s: %v at %v, want %v (%v)", name, sex, got, want, err)
			}
		}
	}

	// The scaling above the rows, over a base that leaves the key out, and
	// through a further file's rows: as with no rows. A rule written blank
	// is the number its blank stands for, scaled.
	write("rows.yaml", "extends: mid.yaml\nlapse:\n  scalar: "+linked+"\n")
	write("more.yaml", "extends: rows.yaml\nlapse:\n  scalar: [{sex: female, issue_age: [0, 30], value: 5}, {from_base: true}]\n")
	write("blank.yaml", "extends: mid.yaml\nlapse:\n  scalar: [{sex: female, value: 1.6}, {value: ~}]\n")
	write("blank_rows.yaml", "extends: blank.yaml\nlapse:\n  scalar: [{sex: female, value: 1.6}, {from_base: true}]\n")
	for name, want := range map[string]float64{"rows.yaml": 2, "more.yaml": 2, "blank.yaml": 2, "blank_rows.yaml": 2} {
		v, err := lapseScalar(t, dir, "over.yaml", "extends: "+name+"\nlapse:\n  scalar: {times: 2}\n")
		if err != nil {
			t.Fatal(err)
		}
		for sex, want := range map[Sex]float64{Male: want, Female: 3.2} {
			if got, err := v.For(Policy{Sex: sex, IssueAge: 40}); err != nil || got != want {
				t.Errorf("× 2 over %s: %v at %v, want %v (%v)", name, sex, got, want, err)
			}
		}
	}

	p := write("fee.yaml", "format_version: 2\nextends: "+base+"\npremium:\n  policy_fee_annual: {times: 1.5}\n")
	_, alone := LoadBasis(p)
	_, over := LoadBasis(write("fee_rows.yaml", "extends: fee.yaml\npremium:\n  policy_fee_annual: [{sex: female, value: 60}, {from_base: true}]\n"))
	const words = "policy_fee_annual: {times: 1.5} has nothing to apply to (the base does not set it)"
	write("fee_below.yaml", "format_version: 2\nextends: "+base+"\npremium:\n  policy_fee_annual: [{sex: female, value: 60}, {from_base: true}]\n")
	_, above := LoadBasis(write("fee_above.yaml", "extends: fee_below.yaml\npremium:\n  policy_fee_annual: {times: 1.5}\n"))
	for name, err := range map[string]error{"alone": alone, "with rows": over, "above rows": above} {
		if err == nil || !strings.Contains(err.Error(), words) {
			t.Errorf("a key with no default, %s: %v, want %q", name, err, words)
		}
	}
	if _, err := lapseScalar(t, dir, "hand.yaml", "format_version: 2\nextends: "+base+"\nlapse:\n  scalar: [{sex: male, apply: [{times: 2}]}, {value: 1}]\n"); err == nil || !strings.Contains(err.Error(), "apply goes with from_inforce") {
		t.Errorf("apply written by hand: %v", err)
	}
}

// Two operators in a chain over a blank, each applied once: the number the
// key's blank stands for, scaled, for a rule with no value, a blank cell, a
// record with no table row and one of a rule's own table; where a blank cell stops the
// run it still does; a blank in words is left alone.
func TestOperatorReachesUnreadBlanks(t *testing.T) {
	dir := t.TempDir()
	base, err := filepath.Abs("../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "adj.csv"), []byte("sex,value\nM,0.5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	female := Policy{Sex: Female, IssueAge: 40, Attrs: map[string]string{"adj": ""}, Numbers: []string{"adj"}}
	male := Policy{Sex: Male, IssueAge: 40, Attrs: map[string]string{"adj": "0.5"}, Numbers: []string{"adj"}}
	for _, value := range []string{"{from_inforce: adj}", "{from_inforce: adj, default: ~}", "{from_table: adj.csv}",
		"[{sex: male, value: 0.5}, {value: ~}]", "[{sex: male, value: 0.5}, {sex: female}]", "[{sex: male, value: 0.5}, {sex: female, from_table: adj.csv}]", "[{sex: male, value: 0.5}, {sex: female, from_inforce: adj}]"} {
		if err := os.WriteFile(filepath.Join(dir, "below.yaml"), []byte("format_version: 2\nextends: "+base+"\nlapse:\n  scalar: "+value+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "first.yaml"), []byte("extends: below.yaml\nlapse:\n  scalar: {times: 1.5}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		v, err := lapseScalar(t, dir, "then.yaml", "extends: first.yaml\nlapse:\n  scalar: {plus: 0.25}\n")
		if err != nil {
			t.Errorf("%s: %v", value, err)
			continue
		}
		for p, want := range map[*Policy]float64{&male: 1, &female: 1.75} {
			for how, got := range map[string]func() (float64, error){"For": func() (float64, error) { return v.For(*p) }, "scalarFor": func() (float64, error) { return scalarFor(&v, p) }} {
				if x, err := got(); err != nil || x != want {
					t.Errorf("%s × 1.5 + 0.25: %v runs at %v (%s), want %v (%v)", value, p.Sex, x, how, want, err)
				}
			}
		}
	}
	// A fee is 0 for a blank cell; the renewable term's stops the run, alone
	// or changed.
	td := filepath.Dir(base)
	for _, c := range []struct {
		block, key, on string
		fee            func(*Basis) *Varying[float64]
		want           string
	}{
		{"premium", "policy_fee_annual", "liability_assumptions_term_rates.yaml", func(b *Basis) *Varying[float64] { return &b.Premium.PolicyFee }, "0 5"},
		{"post_level_term", "art_policy_fee_annual", "liability_assumptions_term_plt.yaml", func(b *Basis) *Varying[float64] { return &b.PostLevelTerm.ARTPolicyFee }, "stops stops"},
	} {
		key := c.block + ":\n  " + c.key + ": "
		var got []string
		if err := os.WriteFile(filepath.Join(dir, "fee.yaml"), []byte("format_version: 2\nextends: "+filepath.Join(td, c.on)+"\n"+key+"{from_inforce: adj}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "fee_more.yaml"), []byte("extends: fee.yaml\n"+key+"{plus: 5}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"fee.yaml", "fee_more.yaml"} {
			b, err := LoadBasis(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if x, err := c.fee(b).For(female); err != nil {
				got = append(got, "stops")
			} else {
				got = append(got, fmt.Sprint(x))
			}
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s with a blank cell, then + 5: %s, want %s", c.key, s, c.want)
		}
	}
}
