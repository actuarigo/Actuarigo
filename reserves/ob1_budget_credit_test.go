package reserves

import (
	"errors"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// OB1: a specified strategy crediting its option budget reads no
// credit_by_policy_year, so the methods that value a specified strategy
// from it refuse the strategy by name rather than value it at a credit of
// 0: AG 35 CARVM (carvmIndexedHeld, read before projecting and by the
// indexed fund) and AG 36 IUL (iulPriced, through iulRefusal). A specified
// strategy without renewal is valued as before.
func TestBudgetCreditRefused(t *testing.T) {
	strategy := func(budget bool) assumptions.PolicyFIAStrategy {
		s := &assumptions.FIAStrategy{Name: "BUDGET", Method: assumptions.FIASpecified, TermMonths: 12, Credit: assumptions.Flat([]float64{0.03})}
		if budget {
			s.Credit = assumptions.Varying[[]float64]{}
			s.Renewal = &assumptions.FIARenewal{Budget: assumptions.Flat(assumptions.RenewalBudget{Source: assumptions.BudgetSpecified})}
		}
		return assumptions.PolicyFIAStrategy{FIAStrategy: s}
	}
	contract := func(budget bool) *assumptions.PolicyFIA {
		return &assumptions.PolicyFIA{FixedIndexedAnnuity: &assumptions.FixedIndexedAnnuity{}, Strategies: []assumptions.PolicyFIAStrategy{strategy(budget)}}
	}
	mp := &projection.ModelPoint{ID: "p", FIA: projection.FIATerms{Strategies: []string{"BUDGET"}}}
	for _, c := range []struct {
		name string
		err  func(budget bool) error
		want string
	}{
		{"AG 35 CARVM", func(budget bool) error { _, err := carvmIndexedHeld(mp, contract(budget)); return err },
			"strategy BUDGET credits its option budget, and a strategy crediting its option budget is not valued on the AG 35 CARVM basis"},
		{"AG 36 IUL", func(budget bool) error { s := strategy(budget); return iulPriced(&s) },
			"strategy BUDGET credits its option budget, and a strategy crediting its option budget is not valued on the AG 36 basis"},
	} {
		err := c.err(true)
		var r *Refusal
		if err == nil || !strings.Contains(err.Error(), c.want) || !errors.As(err, &r) || r.Feature != "a strategy crediting its option budget" {
			t.Errorf("%s: want the refusal %q, got %v", c.name, c.want, err)
		}
		if c.name == "AG 35 CARVM" {
			if err := c.err(false); err != nil {
				t.Errorf("%s: a specified strategy without renewal is refused: %v", c.name, err)
			}
		}
	}
}
