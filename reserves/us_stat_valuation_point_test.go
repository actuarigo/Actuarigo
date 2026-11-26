package reserves

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func immediateAnnuitizationPolicy(t *testing.T, purchaseRate string) (string, *assumptions.Basis, projection.Result, *carvmPolicy) {
	t.Helper()
	basis := carvmBasisFile(t, "{fixed: 0}", "{fixed: 0}", "issue_year", "")
	exp := assumptionsWith(t, "rate: 0.015}", "rate: "+purchaseRate+"}",
		"stub:    {rate: 0.05}", "stub:    {rate: 0}",
		"issue:   {rate: 0.05}", "issue:   {rate: 0}",
		"renewal: {rate: 0.01}", "renewal: {rate: 0}", "floor: 0.01", "floor: 0")
	r := mustCarvmRun(t, basis, exp, d1MP(), 12)
	return basis, exp, r, carvmPolicyOf(t, basis, &r)
}

// Sum both annuity factors directly from the raw static mortality blocks.
// No production annuity factor, cached ratio, grid or reserve enters the expectation.
func valuationPointAnnuity(t *testing.T, p *carvmPolicy, year int, purchaseRate float64) float64 {
	t.Helper()
	valTable, err := p.table.table.For(p.table.tableKey, p.mp.TableKey())
	if err != nil {
		t.Fatal(err)
	}
	purchaseTable, err := p.purchase.Mortality.For(p.purchase.MortalityKey, p.mp.TableKey())
	if err != nil {
		t.Fatal(err)
	}
	age := p.mp.IssueAge + year
	valuation, survival := 0.0, 1.0
	for attained := age; attained <= valTable.LastAttainableAge(age) && survival > 0; attained++ {
		valuation += survival // zero valuation interest
		survival *= 1 - valTable.Qx(age, attained-age+1)
	}
	purchase, survival := 0.0, 1.0
	for attained := age; attained <= purchaseTable.LastAttainableAge(age) && survival > 0; attained++ {
		purchase += survival * math.Pow(1+purchaseRate, -float64(attained-age))
		survival *= 1 - purchaseTable.Qx(age, attained-age+1)
	}
	return 100000 * valuation / purchase
}

// Regression of the FDA immediate-election counterexample, also checking the
// indexed annual grid on the same deterministic account and purchase guarantee.
func TestFDAImmediateAnnuitization(t *testing.T) {
	_, _, r, p := immediateAnnuitizationPolicy(t, "0.10")
	fixed := &assumptions.PolicyFIAStrategy{FIAStrategy: &assumptions.FIAStrategy{Method: assumptions.FIAFixed, TermMonths: 12}}
	for _, year := range []int{0, 1} {
		want := valuationPointAnnuity(t, p, year, .10)
		recorded := []float64{248970.191203491384, 242941.169750875968}[year]
		rel(t, "independent static annuity", want, recorded, 1e-12)
		got := r.Summary.OpeningReserve
		if year == 1 {
			var binding projection.CARVMBinding
			var duration float64
			got, binding, duration = atAnniversary(&r, year)
			checkBinding(t, "first anniversary", binding, duration, projection.CARVMAnnuitization, 1)
		}
		rel(t, "FDA immediate guaranteed annuity", got, want, 1e-12)
		v, err := p.value(year*12, 100000, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		checkBinding(t, "FDA binding", v.binding, v.years, projection.CARVMAnnuitization, float64(year))
		indexed, err := p.indexedValue(year*12, 100000, 0, p.cashValue(100000, 0, year*12), fixed, projection.IndexTerms{Months: 12}, 0, nil, &ag35Pricing{})
		if err != nil {
			t.Fatal(err)
		}
		rel(t, "FIA immediate guaranteed annuity", indexed.reserve, want, 1e-12)
		checkBinding(t, "FIA binding", indexed.binding, indexed.years, projection.CARVMAnnuitization, float64(year))
		t.Logf("year %d reserve %.12f independent %.12f", year, got, want)
	}
	// A valuation between anniversaries must retain the original stream maximum
	// to the last digit, including with a purchase option that would bind today.
	for _, indexed := range []bool{false, true} {
		var v carvmValue
		var err error
		if indexed {
			v, err = p.indexedValue(6, 100000, 0, p.cashValue(100000, 0, 6), fixed, projection.IndexTerms{Months: 12}, 0, nil, &ag35Pricing{})
		} else {
			v, err = p.value(6, 100000, 0, 0)
		}
		if err != nil {
			t.Fatal(err)
		}
		if v.reserve != 242360.6503736258 {
			t.Fatalf("midyear indexed=%v reserve %.17g; changed from baseline %.17g", indexed, v.reserve, 242360.6503736258)
		}
	}
}

func TestCARVMMatchingPurchaseBasisEqualsFund(t *testing.T) {
	_, _, _, p := immediateAnnuitizationPolicy(t, "0")
	p.charges = nil
	for _, k := range []int{0, 12} {
		v, err := p.value(k, 100000, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		rel(t, "matching basis reserve", v.reserve, 100000, 1e-12)
		rel(t, "matching independent factors", valuationPointAnnuity(t, p, k/12, 0), 100000, 1e-12)
	}
}

// Match the shared grid's ordering: the current election wins an exact tie
// against a later stream, while a tied current cash-value floor stays first.
func TestAG35CurrentAnnuitizationTie(t *testing.T) {
	_, _, _, p := immediateAnnuitizationPolicy(t, "0")
	for _, binding := range []projection.CARVMBinding{projection.CARVMAnnuitization, projection.CARVMCashValue} {
		v, err := p.valuationAnnuitization(0, 100000, carvmValue{reserve: 100000, binding: binding, years: 1})
		if err != nil {
			t.Fatal(err)
		}
		if v.reserve != 100000 {
			t.Fatalf("reserve %.17g, want fund 100000", v.reserve)
		}
		if binding == projection.CARVMAnnuitization {
			checkBinding(t, "current election wins later tie", v.binding, v.years, projection.CARVMAnnuitization, 0)
		} else if v.binding != projection.CARVMCashValue {
			t.Fatal("current election displaced a tied cash-value floor")
		}
	}
}
