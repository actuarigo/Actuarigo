package projection

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The exits each account value wrapper left out of its stay before
// AccountValueFlows.staying are +0 in every month of every record: UL and
// IUL have no annuitization decrement, FDA and FIA no maturity age, ISWL
// neither. staying subtracts them anyway, which is exact only because
// x − (+0) == x.
func TestStayingLeftOutExits(t *testing.T) {
	type exit struct {
		name string
		col  func(cf *CashFlows) []float64
	}
	annuitizations := exit{"annuitizations", func(cf *CashFlows) []float64 { return cf.Annuitizations }}
	maturities := exit{"maturities", func(cf *CashFlows) []float64 { return cf.Maturities }}
	leftOut := map[string][]exit{
		ProductUL:   {annuitizations},
		ProductIUL:  {annuitizations},
		ProductFDA:  {maturities},
		ProductFIA:  {maturities},
		ProductISWL: {annuitizations, maturities},
	}
	seen := map[string]bool{}
	for _, l := range reuseLines {
		xs, ok := leftOut[l.product]
		if !ok {
			continue
		}
		seen[l.product] = true
		t.Run(l.product+"/"+l.basis, func(t *testing.T) {
			e, mps := reuseEngine(t, l)
			projected := 0
			for _, mp := range mps {
				r, err := e.Project(mp)
				if err != nil {
					continue // a record the line's tests reject on purpose
				}
				projected++
				for _, x := range xs {
					for m, v := range x.col(&r.Flows) {
						if v != 0 || math.Signbit(v) {
							t.Fatalf("%s month %d: %s %v, want +0", mp.ID, m, x.name, v)
						}
					}
				}
			}
			if projected == 0 {
				t.Fatal("no record projected")
			}
		})
	}
	for p := range leftOut {
		if !seen[p] {
			t.Errorf("product %s has no line in reuseLines", p)
		}
	}
}

// ulChecks' error texts are UL's and IUL's as they were before the checks
// were shared, word for word.
func TestULChecksErrorTexts(t *testing.T) {
	noSG := &assumptions.PolicyUniversalLife{}
	sgFields := ModelPoint{ID: "R1", PremiumMode: Annual, PayYears: 20}
	sgFields.UniversalLife.PremiumPattern = PayMinimum
	single := ModelPoint{ID: "R2", PremiumMode: Single, PayYears: 1}
	for _, c := range []struct {
		mp             ModelPoint
		product, block string
		want           string
	}{
		{sgFields, ProductUL, "universal_life", "R1: sg_status, shadow_account_value, sg_premiums_paid, sg_minimum_due, sg_specified_premium, sg_deficit, premium_pattern, sg_lost_guarantees and sg_failed_last_test are for a line whose basis has universal_life.secondary_guarantees; this one has none"},
		{sgFields, ProductIUL, "indexed_universal_life", "R1: sg_status, shadow_account_value, sg_premiums_paid, sg_minimum_due, sg_specified_premium, sg_deficit, premium_pattern, sg_lost_guarantees and sg_failed_last_test are for a line whose basis has indexed_universal_life.secondary_guarantees; this one has none"},
		{single, ProductUL, "universal_life", "R2: product ul takes a planned premium by a mode over more than one year: premium_mode annual, semiannual, quarterly or monthly, and pay_years above 1 (premium_stop_age can stop it earlier)"},
		{single, ProductIUL, "indexed_universal_life", "R2: product iul takes a planned premium by a mode over more than one year: premium_mode annual, semiannual, quarterly or monthly, and pay_years above 1 (premium_stop_age can stop it earlier)"},
	} {
		err := ulChecks(&c.mp, noSG, c.product, c.block)
		if err == nil || err.Error() != c.want {
			t.Errorf("%s %s: got %v\nwant %s", c.product, c.mp.ID, err, c.want)
		}
	}
}

// unknownStrategy's text, by the block holding the strategies, is FIA's and
// IUL's as they were before IUL's was FIA's with the block name replaced.
func TestUnknownStrategyText(t *testing.T) {
	have := []assumptions.FIAStrategy{{Name: "SP500_CAP"}, {Name: "FIXED"}}
	for key, want := range map[string]string{
		"fixed_indexed_annuity":  "R1: strategy NDX is not in the basis' fixed_indexed_annuity.strategies (SP500_CAP, FIXED)",
		"indexed_universal_life": "R1: strategy NDX is not in the basis' indexed_universal_life.strategies (SP500_CAP, FIXED)",
	} {
		if got := unknownStrategy("R1", "NDX", key, strategyNames(have)).Error(); got != want {
			t.Errorf("%s: got %s\nwant %s", key, got, want)
		}
	}
}

// A record of product fia with no strategies gets validateFIA's text as
// before the product name was passed in; the in-force reader gives it its
// blank meaning instead (blankStrategies): with no basis, the blank fixed
// account.
func TestNeedsStrategiesText(t *testing.T) {
	const want = "R1: product fia needs strategies (and strategy_values)"
	if err := (&ModelPoint{ID: "R1"}).validateFIA(ProductFIA); err == nil || !strings.HasSuffix(err.Error(), want) {
		t.Errorf("validateFIA: got %v\nwant %s", err, want)
	}
	l := parseLayout(t, "name: t\nfile: {type: delimited, header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: age}\n"+
		"  issue_date: {column: date, date_format: YYYY-MM-DD}\n  account_value: {column: av}\n  strategies: {column: s}\n")
	mps, err := ReadInforce(strings.NewReader("id,sex,age,date,av,s\nR1,M,60,2020-01-01,1000,\n"), l, ProductFIA)
	if err != nil || len(mps) != 1 || len(mps[0].FIA.Strategies) != 1 || mps[0].FIA.Strategies[0] != assumptions.BlankFixedName {
		t.Errorf("reader: %v, %v; want the record in %s", mps, err, assumptions.BlankFixedName)
	}
}
