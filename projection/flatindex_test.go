package projection

import (
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// TestFlatIndexCredits: a valuation naming no index scenario set credits
// from a flat index (owner, 2026-12-13; scenarios.FlatIndexLevels): every
// level constant, so every term's index return is 0%. Worked by hand, for
// a year's term:
//   - a spread strategy with a 2% spread and a 0.25% floor (the fixture's
//     indexed universal life SP500_SPREAD): max(0.25%, 0% − 2%) = 0.25%;
//   - a trigger strategy paying 6.5% when the index return is at least 0%
//     (SP500_TRIGGER): 0% ≥ 0%, so 6.5%, the trigger's rate;
//   - a cap strategy with an 8% cap and no floor (the indexed annuity's
//     SP500_CAP): max(0%, min(8%, 0%)) = 0%.
//
// The flat index has no index of its own: SP500 is the column past the
// last, which reads a constant level.
func TestFlatIndexCredits(t *testing.T) {
	flat := scenarios.FlatIndexLevels(1)
	k, err := flat.IndexColumn("SP500")
	if err != nil || !flat.Constant(k) {
		t.Fatalf("SP500 on the flat index: column %d, %v", k, err)
	}
	index := ScenarioIndexReturns{Levels: flat, Column: k}
	annual := IndexTerms{Months: 12}
	ctx := CreditingContext{Months: 24, Scenario: 1}
	for _, c := range []struct {
		name string
		c    Crediting
		want float64
	}{
		{"spread with a floor", SpreadCredit{IndexFormula: IndexFormula{Terms: annual, Index: index, Spread: []float64{0.02}, Floor: 0.0025}}, 0.0025},
		{"trigger at its level", TriggerCredit{Terms: annual, Index: index, Rate: []float64{0.065}, Level: 0}, 0.065},
		{"cap", CapCredit{IndexFormula: IndexFormula{Terms: annual, Index: index, Cap: []float64{0.08}}}, 0},
	} {
		x, err := c.c.Rates(ctx)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if x[11] != c.want || x[23] != c.want {
			t.Errorf("%s: credits %v and %v, want %v", c.name, x[11], x[23], c.want)
		}
	}
}

// TestProjectionConstantIndexDividend: a projection's own index set with a
// column of constant levels reads it as the file gives it: a strategy's
// dividend yield deflates it as any column (a total-return index that did
// not move returns less than 0%). Only a valuation's flat index (an index
// its set does not have, scenarios.IndexLevels.Flat) returns exactly 0%.
func TestProjectionConstantIndexDividend(t *testing.T) {
	const yield = 0.02
	s := &assumptions.PolicyFIAStrategy{FIAStrategy: &assumptions.FIAStrategy{Name: "NDX_CAP", Method: assumptions.FIACap, TermMonths: 12, IndexName: "NDX", IndexDividendYield: yield},
		Cap: assumptions.RepeatingVector{0.09}, Participation: assumptions.RepeatingVector{1}}
	constant := &scenarios.IndexLevels{Indices: []string{"NDX"}, Scenarios: []scenarios.IndexScenario{{Number: 1, Levels: [][]float64{{1000}}}}}
	_, src, err := fiaMethodCrediting(s, IndexTerms{Months: 12}, nil, nil, nil, constant, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := src.(ScenarioIndexReturns).DividendYield; got != yield {
		t.Errorf("a projection's constant column: dividend yield %v, want %v", got, yield)
	}
	_, src, err = fiaMethodCrediting(s, IndexTerms{Months: 12}, nil, nil, nil, scenarios.FlatIndexLevels(1), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := src.(ScenarioIndexReturns).DividendYield; got != 0 {
		t.Errorf("a valuation's flat index: dividend yield %v, want 0", got)
	}
}
