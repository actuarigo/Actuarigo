package reinsurance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// treatyCase is a treaty that shows one of its numbers: the treaty's other
// keys, the number as the last key's text with %s for its value, and a
// value that changes what the treaty cedes.
type treatyCase struct {
	form, keys, number string
	typed              float64
	// refused is why the declared number typed is not run as the blank.
	refused string
	// blank is the number left out: "~" unless its key is required.
	blank string
	// one: every policy's treaty has the one value; rules are refused.
	one bool
}

const (
	coinsured = "allowance_pct_of_premium_by_policy_year: [0.1], quota_share: 0.4"
	modco     = coinsured + ", modco_rate: "
	yrtTreaty = "quota_share: 0.4, rates: "
)

var treatyCases = map[string]treatyCase{
	"quota_share":         {form: "coinsurance", keys: "allowance_pct_of_premium_by_policy_year: [0.1], excess_of_retention: 1000", typed: 0.4},
	"excess_of_retention": {form: "coinsurance", keys: coinsured + ", layer_limit: 50000", typed: 1000},
	"layer_limit":         {form: "coinsurance", keys: coinsured + ", excess_of_retention: 1000", typed: 50000},
	"allowance_pct_of_premium_by_policy_year":        {form: "coinsurance", keys: "quota_share: 0.4", typed: 0.3, blank: "[]"},
	"recapture_after_policy_year":                    {form: "coinsurance", keys: coinsured, typed: 7, refused: "a typed year is at least 1"},
	"recapture_fee":                                  {form: "coinsurance", keys: coinsured + ", recapture_after_policy_year: 9", typed: 7},
	"recapture_fee_pct_of_ceded_reserve":             {form: "coinsurance", keys: coinsured + ", recapture_after_policy_year: 9", typed: 0.07},
	"initial_ceding_commission":                      {form: "coinsurance", keys: coinsured + ", effective: valuation_date", typed: 7},
	"initial_ceding_commission_pct_of_ceded_reserve": {form: "coinsurance", keys: coinsured + ", effective: valuation_date", typed: 0.07},
	"per_policy_annual":                              {form: "yrt", keys: yrtTreaty + "1.2", typed: 7},
	"rates.rate":                                     {form: "yrt", keys: "quota_share: 0.4", number: "rates: {table: yrt.csv, scalar: 1, rate: %s}", typed: 3},
	"rates.scalar":                                   {form: "yrt", keys: "quota_share: 0.4", number: "rates: {rate: 1.2, scalar: %s}", typed: 3},
	"rates.scalar beside a table":                    {form: "yrt", keys: "quota_share: 0.4", number: "rates: {table: yrt.csv, scalar: %s}", typed: 3},
	"modco_rate.rate":                                {form: "modco", keys: coinsured, number: "modco_rate: {tenor: 5y, rate: %s}", typed: 0.03, one: true},
	"modco_rate.scalar":                              {form: "modco", keys: coinsured, number: "modco_rate: {tenor: 5y, scalar: %s}", typed: 3, one: true},
	"modco_rate.spread":                              {form: "modco", keys: coinsured, number: "modco_rate: {tenor: 5y, spread: %s}", typed: 0.03, one: true},
}

// Every number of a treaty given no value for a policy, by a rule or by a
// table with no row for it, runs as the treaty without it, and so does its
// declared blank typed (ACT-359). The share of a policy its table misses
// is an exception (TestQuotaShareTableMissIsNotCeded).
func TestBlankTreatyNumberRunsAsLeftOut(t *testing.T) {
	declared := map[string]yamlx.NumericField{}
	for _, n := range yamlx.NumericFields(treatiesFile{}) {
		key, ok := strings.CutPrefix(n.Key, "treaties[].")
		if !ok {
			t.Errorf("%s: a number outside the treaties, with no case here", n.Key)
			continue
		}
		declared[key] = n
		if _, ok := treatyCases[key]; !ok {
			t.Errorf("%s: no case for it", key)
		}
	}
	for key, c := range treatyCases {
		name := key
		key, _, _ := strings.Cut(name, " ")
		n, ok := declared[key]
		if !ok {
			t.Errorf("%s is no declared number of a treaty", key)
			continue
		}
		t.Run(name, func(t *testing.T) {
			number := c.number
			if number == "" {
				number = key + ": %s"
			}
			one := func(x string) string {
				if n.List {
					return "[" + x + "]"
				}
				return x
			}
			// ceded is the treaty as a policy of plan B runs it.
			ceded := func(value string) string {
				dir := t.TempDir()
				table := fmt.Sprintf("plan_code,value\nA,%v\n", c.typed)
				if n.List {
					table = fmt.Sprintf("plan_code,policy_year,rate\nA,1,%v\n", c.typed)
				}
				body := fmt.Sprintf("treaties:\n  - {name: t, form: %s, %s, %s}\n", c.form, c.keys, fmt.Sprintf(number, value))
				for f, text := range map[string]string{"yrt.csv": yrtTable, "misses.csv": table, "treaty.yaml": body} {
					if err := os.WriteFile(filepath.Join(dir, f), []byte(text), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				ts, err := Load(filepath.Join(dir, "treaty.yaml"))
				if err != nil {
					return "load: " + err.Error()
				}
				pt, err := ts.Treaties[0].For(assumptions.Policy{PlanCode: "B", IssueAge: 40}, 100000, false, "")
				if err != nil {
					return "policy: " + err.Error()
				}
				return fmt.Sprintf("share %v of the layer %v from %v to %v, allowance %v, recapture %d fee %v %v, commission %v %v, modco %+v, rates %v × %v table %v + %v",
					pt.Share, pt.LayerShare, pt.Lower(), pt.Upper(), pt.Allowance.At(1), pt.RecaptureAfterPolicyYear, pt.RecaptureFee, pt.RecaptureFeePct,
					pt.InitialCedingCommission, pt.InitialCedingCommissionPct, pt.ModcoRate, pt.Rates.Flat, pt.Rates.Scalar, pt.Rates.Table != nil, pt.PerPolicyAnnual)
			}
			if c.blank == "" {
				c.blank = "~"
			}
			without := ceded(c.blank)
			if strings.HasPrefix(without, "load: ") || strings.HasPrefix(without, "policy: ") {
				t.Fatalf("left out: %s", without)
			}
			typed := one(fmt.Sprint(c.typed))
			if got := ceded(typed); got == without {
				t.Fatalf("a typed %s shows nothing: %s", typed, got)
			}
			forms := []string{"[{plan: A, value: " + typed + "}, {value: ~}]"}
			if key != "quota_share" {
				forms = append(forms, "{from_table: misses.csv}", "[{from_table: misses.csv}]")
			}
			if x, ok := n.Number(); ok && c.refused == "" {
				forms = append(forms, one(fmt.Sprint(x)))
			}
			if c.one {
				if got := ceded(forms[0]); !strings.Contains(got, "takes one value") {
					t.Errorf("%s: %s, want it refused", forms[0], got)
				}
				forms = forms[3:]
			}
			if got := ceded("{from_inforce: cell}"); !c.one && !strings.Contains(got, "in-force attribute cell is blank, and from_inforce has no default") {
				t.Errorf("a blank in-force cell: %s, want the record named", got)
			}
			for _, f := range forms {
				if got := ceded(f); got != without {
					t.Errorf("%s: %s\nleft out: %s", f, got, without)
				}
			}
		})
	}
}
