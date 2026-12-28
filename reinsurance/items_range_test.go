package reinsurance

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// treatyRanges are a treaty's numbers a policy can read its own value of, by
// key: the treaty that holds one (NUM its place) and a value it takes.
var treatyRanges = map[string]struct {
	treaty string
	good   float64
	inRun  bool // rates by rules is an assumption of its own, checked as each policy is read
	one    bool // takes one value for every policy
}{
	"quota_share":                                    {treaty: "form: coinsurance, allowance_pct_of_premium_by_policy_year: [], quota_share: NUM", good: 0.5},
	"excess_of_retention":                            {treaty: "form: coinsurance, allowance_pct_of_premium_by_policy_year: [], excess_of_retention: NUM", good: 200},
	"layer_limit":                                    {treaty: "form: coinsurance, allowance_pct_of_premium_by_policy_year: [], layer_limit: NUM", good: 200},
	"recapture_after_policy_year":                    {treaty: "form: coinsurance, allowance_pct_of_premium_by_policy_year: [], quota_share: 0.5, recapture_after_policy_year: NUM", good: 7},
	"per_policy_annual":                              {treaty: "form: yrt, quota_share: 0.5, rates: 1.5, per_policy_annual: NUM", good: 1},
	"recapture_fee":                                  {treaty: "form: coinsurance, allowance_pct_of_premium_by_policy_year: [], quota_share: 0.5, recapture_after_policy_year: 3, recapture_fee: NUM", good: 1},
	"recapture_fee_pct_of_ceded_reserve":             {treaty: "form: coinsurance, allowance_pct_of_premium_by_policy_year: [], quota_share: 0.5, recapture_after_policy_year: 3, recapture_fee_pct_of_ceded_reserve: NUM", good: 0.5},
	"initial_ceding_commission":                      {treaty: "form: coinsurance, allowance_pct_of_premium_by_policy_year: [], quota_share: 0.5, effective: 2024-12-31, initial_ceding_commission: NUM", good: 1},
	"initial_ceding_commission_pct_of_ceded_reserve": {treaty: "form: coinsurance, allowance_pct_of_premium_by_policy_year: [], quota_share: 0.5, effective: 2024-12-31, initial_ceding_commission_pct_of_ceded_reserve: NUM", good: 0.5},
	"rates.rate":                                     {treaty: "form: yrt, quota_share: 0.5, rates: {rate: NUM}", good: 1, inRun: true},
	"rates.scalar":                                   {treaty: "form: yrt, quota_share: 0.5, rates: {table: yrt_rates_made_up.csv, scalar: NUM}", good: 1, inRun: true},
	"modco_rate.rate":                                {treaty: "form: modco, allowance_pct_of_premium_by_policy_year: [], quota_share: 0.5, modco_rate: {rate: NUM}", good: 0.03, one: true},
	"modco_rate.scalar":                              {treaty: "form: modco, allowance_pct_of_premium_by_policy_year: [], quota_share: 0.5, modco_rate: {tenor: 5y, scalar: NUM}", good: 1, one: true},
	"modco_rate.spread":                              {treaty: "form: modco, allowance_pct_of_premium_by_policy_year: [], quota_share: 0.5, modco_rate: {tenor: 5y, spread: NUM}", good: 0.01, one: true},
}

// A treaty's number refused typed is refused when the file loads however it
// is given (ACT-425: TestValueRefusedHoweverGiven, for a treaty file), the
// message naming the treaty, its rule or line and the value; those of inRun
// as the policy is read. And its range has no gap, which the load check of a
// table's values relies on (assumptions, checkLeaves).
func TestTreatyValueRefusedHoweverGiven(t *testing.T) {
	var numbers []string
	var walk func(at string, s reflect.Type)
	walk = func(at string, s reflect.Type) {
		for i := range s.NumField() {
			f := s.Field(i)
			key := at + f.Tag.Get("yaml")
			switch f.Type {
			case reflect.TypeFor[*float64](), reflect.TypeFor[*int](), reflect.TypeFor[*assumptions.Varying[float64]]():
				numbers = append(numbers, key)
			case reflect.TypeFor[*modcoRateFile]():
				walk(key+".", reflect.TypeFor[modcoRateFile]())
			case reflect.TypeFor[*assumptions.Varying[yrtRates]]():
				walk(key+".", reflect.TypeFor[yrtRates]())
			}
		}
	}
	walk("", reflect.TypeFor[treatyFile]())
	for _, k := range numbers {
		if _, ok := treatyRanges[k]; !ok {
			t.Errorf("%s: a number of a treaty with no case here", k)
		}
	}
	if len(numbers) != len(treatyRanges) {
		t.Errorf("%d numbers, %d cases", len(numbers), len(treatyRanges))
	}
	female, male := assumptions.Policy{Sex: assumptions.Female, IssueAge: 50, PlanCode: "MP10"}, assumptions.Policy{Sex: assumptions.Male, IssueAge: 50, PlanCode: "MP10"}
	grid := []float64{-25, -13, -12, -5, -1, -0.5, 0, 0.3, 0.5, 0.95, 1, 1.5, 2, 2.5, 3, 5, 6, 7, 12, 13, 18, 24, 36, 120, 121, 1000, 20000.5}
	for key, c := range treatyRanges {
		t.Run(key, func(t *testing.T) {
			const name = "  - name: coins_mp5_50\n"
			load := func(num, table string) (*Treaties, error) {
				return loadTreatiesWith(t, []string{name, "  - {name: tried, " + strings.Replace(c.treaty, "NUM", num, 1) + "}\n" + name}, map[string]string{"by_sex.csv": table})
			}
			forms := func(x float64) map[string][2]string {
				table := fmt.Sprintf("sex,value\nM,%v\nF,%v\n", c.good, x)
				return map[string][2]string{
					"a rule":              {fmt.Sprintf("[{sex: female, value: %v}, {value: %v}]", x, c.good)},
					"a table":             {"{from_table: by_sex.csv}", table},
					"a rule's table":      {fmt.Sprintf("[{sex: female, from_table: by_sex.csv}, {value: %v}]", c.good), table},
					"a column's fallback": {fmt.Sprintf("{from_inforce: cells, default: %v}", x)},
				}
			}
			if c.one {
				if _, err := load(forms(c.good)["a rule"][0], ""); err == nil || !strings.Contains(err.Error(), "takes one value") {
					t.Errorf("by a rule: %v, want refused: it takes one value", err)
				}
				forms = func(float64) map[string][2]string { return nil }
			}
			for form, y := range forms(c.good) {
				ts, err := load(y[0], y[1])
				if err != nil {
					t.Fatalf("%v from %s: %v, want loaded", c.good, form, err)
				}
				if _, err := ts.For(female, 1000, true, ""); err != nil {
					t.Fatalf("%v from %s: %v, want a treaty", c.good, form, err)
				}
			}
			var taken, refused []float64
			listed := false
			for _, x := range grid {
				_, err := load(fmt.Sprint(x), "")
				if err == nil {
					taken = append(taken, x)
					continue
				}
				own := strings.Contains(err.Error(), fmt.Sprintf("takes a whole number, not %v", x))
				for _, ve := range yamlx.ValueErrors(err) {
					own = own || fmt.Sprint(ve.Value) == fmt.Sprint(x)
				}
				if !own {
					t.Errorf("%v typed: %v, not a refusal of the value", x, err)
				}
				refused = append(refused, x)
				for form, y := range forms(x) {
					ts, err := load(y[0], y[1])
					if err == nil {
						listed = true
						if _, err := ts.For(male, 1000, true, ""); err != nil && form != "a column's fallback" {
							t.Errorf("%v from %s for women: a man: %v", x, form, err)
						}
						_, err = ts.For(female, 1000, true, "")
						if !c.inRun {
							t.Errorf("%v from %s: the file loads (the policy: %v)", x, form, err)
						}
						if err == nil {
							t.Errorf("%v from %s: the file loads and the policy has a treaty", x, form)
							continue
						}
					}
					leaf := key[strings.LastIndex(key, ".")+1:]
					if m := err.Error(); !regexp.MustCompile(`(?:= |\(|default |not )`+regexp.QuoteMeta(fmt.Sprint(x))+`(?:[ ),:]|$)`).MatchString(m) || !strings.Contains(m, leaf) || !strings.Contains(m, "tried") && !strings.Contains(m, "default ") { // a fallback's fraction is refused as the treaty is read, before its name
						t.Errorf("%v from %s: %q does not name the treaty, the number and the value", x, form, m)
					}
				}
			}
			if c.inRun && !listed {
				t.Error("refused in every form when the file loads: not inRun")
			}
			for _, x := range refused {
				whole := x == float64(int(x))
				if len(taken) > 0 && x > slices.Min(taken) && x < slices.Max(taken) && (whole || !strings.Contains(key, "policy_year")) {
					t.Errorf("takes %v and %v and refuses %v", slices.Min(taken), slices.Max(taken), x)
				}
			}
			t.Logf("takes %v, refuses %v", taken, refused)
		})
	}
}
