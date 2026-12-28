package assumptions

import (
	"errors"
	"strings"
	"testing"
)

// ACT-159 (K30): a rider's table rate varies by an in-force attribute's
// codes as a rule list (a rule per code, then any other code's), the form
// the GUI writes; the codes form is refused for a table block with a typed
// error (CodesFormError, CodesFormRule), and CodesFormErrors finds it in a file's text
// before anything is loaded.

func TestRiderRateRulesByCode(t *testing.T) {
	b, err := LoadBasis(writeRiderBasis(t, `riders:
  - name: ADB
    kind: accidental_death
    claim_rate:
      - {rop_flag: "N", value: {table: 0.0004}}
      - {rop_flag: "Y", value: {table: 0.0006}}
      - {value: {table: 0.0005}}
    premium_per_1000:
      - {rop_flag: "N", value: {table: 1.5}}
      - {rop_flag: "Y", value: {table: RIDERS/adb_prem_per_1000.csv}}
      - {value: {table: 1}}
    to_age: 70
`))
	if err != nil {
		t.Fatal(err)
	}
	at := func(code string) *PolicyRider {
		t.Helper()
		attrs := map[string]string{}
		if code != "" {
			attrs["rop_flag"] = code
		}
		r, err := b.Rider("ADB").For(Policy{IssueAge: 40, Attrs: attrs})
		if err != nil {
			t.Fatalf("rop %q: %v", code, err)
		}
		return r
	}
	n, y, other := at("N"), at("Y"), at("Z")
	if got := n.Premium.Rate(40, 1) / other.Premium.Rate(40, 1); got < 1.4999999 || got > 1.5000001 {
		t.Errorf("premium N over any other: %v, want 1.5", got)
	}
	if !strings.HasSuffix(y.Premium.Path, "adb_prem_per_1000.csv") || y.Premium.Rate(40, 6) == y.Premium.Rate(40, 1) {
		t.Errorf("premium Y: the table by attained age, %+v", y.Premium)
	}
	for code, want := range map[string]float64{"N": 0.0004, "Y": 0.0006, "Z": 0.0005, "": 0.0005} {
		if got := at(code).ClaimRate.Rate(40, 1); got < want*0.9999999 || got > want*1.0000001 {
			t.Errorf("claim rate for rop %q: %v, want %v", code, got, want)
		}
	}
}

func TestRiderRateCodesRefused(t *testing.T) {
	for name, rate := range map[string]string{
		"premium to tables":  `premium_per_1000: {from_inforce: rop_flag, codes: {"N": {table: 1.5}, "Y": {table: 2}}, default: {table: 1}}`,
		"premium to numbers": `premium_per_1000: {from_inforce: rop_flag, codes: {"N": 1.5}, default: 1}`,
		"claim to tables":    `claim_rate: {from_inforce: rop_flag, codes: {"N": {table: 0.0004}}}`,
	} {
		body := "riders:\n  - name: ADB\n    kind: accidental_death\n    " + rate + "\n    to_age: 70\n"
		_, err := LoadBasis(writeRiderBasis(t, body))
		var cf *CodesFormError
		key := "riders[0]." + strings.Split(rate, ":")[0]
		// (Through a file's layers the decode keeps an error's words, not
		// its type: CodesFormRule is how the GUI finds it.)
		if err == nil || !strings.Contains(err.Error(), key+" "+CodesFormRule) {
			t.Errorf("%s: %v, want %s %s", name, err, key, CodesFormRule)
		}
		// The text alone shows codes mapped to a mapping (a block), and
		// leaves one number per code to the loader.
		found := CodesFormErrors([]byte(body))
		if strings.Contains(name, "tables") {
			if !errors.As(found, &cf) || cf.Key != key {
				t.Errorf("%s: CodesFormErrors %v, want %s", name, found, key)
			}
		} else if found != nil {
			t.Errorf("%s: CodesFormErrors %v, want none", name, found)
		}
	}
}

func TestCodesFormErrors(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"numbers":        {"mortality: {scalar: {from_inforce: uw, codes: {P: 0.8, S: 1.2}, default: 1}}\n", nil},
		"tables by path": {"mortality: {table: {from_inforce: mort_table, codes: {GI: gi.csv}, default: si.csv}}\n", nil},
		"a block per code": {"riders:\n  - {name: A, premium_per_1000: {from_inforce: rop_flag, codes: {N: {table: 1}}}}\n  - {name: B, claim_rate: {from_inforce: rop_flag, codes: {N: 0.1}, default: {table: x.csv}}}\n",
			[]string{"riders[0].premium_per_1000", "riders[1].claim_rate"}},
		"a list per code": {"lapse_by_policy_year: {from_inforce: lapse_curve, codes: {A: [0.1]}}\n", []string{"lapse_by_policy_year"}},
		"rules":           {"riders:\n  - {name: A, premium_per_1000: [{rop_flag: N, value: {table: 1}}, {value: {table: 2}}]}\n", nil},
		"not YAML":        {"a: [\n", nil},
	} {
		var got []string
		err := CodesFormErrors([]byte(c.text))
		if j, ok := err.(interface{ Unwrap() []error }); ok {
			for _, e := range j.Unwrap() {
				got = append(got, e.(*CodesFormError).Key)
			}
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
