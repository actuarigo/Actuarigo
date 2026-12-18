package yamlx

import (
	"strings"
	"testing"
)

const patchText = `# Header.

basis_name: x

fees:
  policy_fee_amount: 75.00     # maintenance
  # The inflation.
  inflation: 0.02
  issue_costs:
    per_policy: 150

lapse_by_policy_year:
  - {plan: A, value: [0.1]}
  - {value: [0.2]}
`

func inl(v string) func(string) string { return func(string) string { return " " + v } }

func TestPatch(t *testing.T) {
	p, err := NewPatch([]byte(patchText))
	if err != nil {
		t.Fatal(err)
	}
	if string(p.Bytes()) != patchText {
		t.Fatal("a patch with no edit changes the text")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(p.Set("fees.policy_fee_amount", inl("80"), nil))
	must(p.Set("fees.issue_costs.per_1000_face", inl("0"), []string{"fees.issue_costs.per_policy"}))
	must(p.Set("fees.share_of_premium", inl("0.01"), []string{"fees.policy_fee_amount"}))
	must(p.Set("mortality.scalar", inl("1.1"), nil))
	must(p.Set("lapse_by_policy_year", inl("[0.05]"), nil))
	must(p.Delete("fees.inflation"))
	must(p.Set("discount_rate", inl("0.05"), []string{"basis_name"}))
	got := string(p.Bytes())
	want := `# Header.

basis_name: x
discount_rate: 0.05

fees:
  policy_fee_amount: 80        # maintenance
  share_of_premium: 0.01
  issue_costs:
    per_policy: 150
    per_1000_face: 0

lapse_by_policy_year: [0.05]

mortality:
  scalar: 1.1
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	must(p.Delete("fees.issue_costs.per_policy"))
	must(p.Delete("fees.issue_costs.per_1000_face"))
	if strings.Contains(string(p.Bytes()), "issue_costs") {
		t.Errorf("the emptied block stays:\n%s", p.Bytes())
	}
}

func TestPatchKeepsPlainDateKeysAndProtectsAmbiguousKeys(t *testing.T) {
	const before = "at_close:\n  2026-04-30: 'old # value' # owner's \"note\"\n"
	p, err := NewPatch([]byte(before))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"2026-04-30", "2026-05-31", "true", "010", "a: b"} {
		if err := p.Set("at_close."+key, func(string) string { return " new" }, nil); err != nil {
			t.Fatal(err)
		}
	}
	want := "at_close:\n  2026-04-30: new           # owner's \"note\"\n  2026-05-31: new\n  \"true\": new\n  \"010\": new\n  \"a: b\": new\n"
	if got := string(p.Bytes()); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A key inside a block written on one line ({...}) is written in that
// line, every other line kept; a block value writes the block one key a
// line; a removal keeps the rest of the line.
func TestPatchInsideFlow(t *testing.T) {
	const text = `# Header.
contract:
  # The purchase basis.
  purchase: {mortality: ../a.csv, rate: 0.015, if_better: true}   # made up
  budget: {rate: {tenor: 1y, spread: -0.0025}}
defaults: {rate: 0}
`
	set := func(src, key, v string) string {
		t.Helper()
		p, err := NewPatch([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Set(key, inl(v), nil); err != nil {
			t.Fatal(err)
		}
		return string(p.Bytes())
	}
	if got, want := set(text, "contract.purchase.rate", "0.02"), strings.Replace(text, "rate: 0.015,", "rate: 0.02,", 1); got != want {
		t.Errorf("an inline value in a one-line block:\n%s", got)
	}
	if got, want := set(text, "defaults.rate", "0.002"), strings.Replace(text, "{rate: 0}", "{rate: 0.002}", 1); got != want {
		t.Errorf("a one-line top-level block:\n%s", got)
	}
	if got, want := set(text, "contract.budget.rate.spread", "-0.003"), strings.Replace(text, "-0.0025", "-0.003", 1); got != want {
		t.Errorf("a nested one-line block:\n%s", got)
	}
	if got, want := set(text, "defaults.scalar", "1.1"), strings.Replace(text, "{rate: 0}", "{rate: 0, scalar: 1.1}", 1); got != want {
		t.Errorf("a new key in a one-line block:\n%s", got)
	}
	p, _ := NewPatch([]byte(text))
	if err := p.Set("defaults.scalar_by_year", func(ind string) string { return "\n" + ind + "- 1" }, nil); err != nil {
		t.Fatal(err)
	}
	if got, want := string(p.Bytes()), strings.Replace(text, "defaults: {rate: 0}\n", "defaults:\n  rate: 0\n  scalar_by_year:\n  - 1\n", 1); got != want {
		t.Errorf("a block value in a one-line block:\n%s", got)
	}
	p, _ = NewPatch([]byte(text))
	if err := p.Delete("contract.purchase.if_better"); err != nil {
		t.Fatal(err)
	}
	if got, want := string(p.Bytes()), strings.Replace(text, ", if_better: true}", "}", 1); got != want {
		t.Errorf("a removal in a one-line block:\n%s", got)
	}
	p, _ = NewPatch([]byte(text))
	if err := p.Delete("defaults.rate"); err != nil {
		t.Fatal(err)
	}
	if got, want := string(p.Bytes()), strings.Replace(text, "defaults: {rate: 0}\n", "", 1); got != want {
		t.Errorf("removing a one-line block's last key:\n%s", got)
	}
}
