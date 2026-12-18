package projection

import (
	"fmt"
	"slices"

	"github.com/actuarigo/actuarigo/assumptions"
)

// costRole is one expense or commission item as tools/ecconvert writes it
// for a key the lists replaced: the tests set a basis' items by role.
type costRole struct {
	commission  bool
	name        string
	acquisition bool
	on          assumptions.CostBase
	from, to    int
}

var (
	acqPerPolicy     = costRole{false, "Acquisition per policy", true, assumptions.OnPerPolicy, 1, 0}
	acqPer1000Face   = costRole{false, "Acquisition per 1,000 of face", true, assumptions.OnPer1000Face, 1, 0}
	acqPremium       = costRole{false, "Acquisition share of first-year premium", true, assumptions.OnPremium, 1, 0}
	maintPerPolicy   = costRole{false, "Maintenance per policy", false, assumptions.OnPerPolicy, 1, 0}
	maintPremium     = costRole{false, "Maintenance share of premium", false, assumptions.OnPremium, 1, 0}
	maintAV          = costRole{false, "Maintenance share of account value", false, assumptions.OnAccountValue, 1, 0}
	commFirstYear    = costRole{true, "First-year commission", false, assumptions.OnPremium, 1, 1}
	commRenewal      = costRole{true, "Renewal commission", false, assumptions.OnPremium, 2, 0}
	commFirstYearAV  = costRole{true, "First-year commission on account value", false, assumptions.OnAccountValue, 1, 1}
	commRenewalAV    = costRole{true, "Renewal commission on account value", false, assumptions.OnAccountValue, 2, 0}
	commUpToTarget   = costRole{true, "Commission up to target", false, assumptions.OnPremiumUpToTarget, 1, 0}
	commExcessTarget = costRole{true, "Commission in excess of target", false, assumptions.OnPremiumExcessOfTarget, 1, 0}
	// costRoles is the order the converter writes them in.
	costRoles = []costRole{acqPerPolicy, acqPer1000Face, acqPremium, maintPerPolicy, maintPremium, maintAV,
		commFirstYear, commRenewal, commFirstYearAV, commRenewalAV, commUpToTarget, commExcessTarget}
)

// setCost sets the basis' item for role to rate: a float64 or
// Varying[float64] (rate), a []float64 or Varying[[]float64] (rate by
// policy year); 0 or an empty list removes it, as the converter drops a
// none value.
func setCost(b *assumptions.Basis, role costRole, rate any) {
	it := assumptions.CostItem{Name: role.name, Acquisition: role.acquisition, On: role.on, From: role.from, To: role.to}
	none := false
	switch v := rate.(type) {
	case float64:
		it.Rate, none = assumptions.Flat(v), v == 0
	case assumptions.Varying[float64]:
		it.Rate, none = v, !v.IsSet()
	case []float64:
		it.ByYear, it.HasByYear, none = assumptions.Flat(v), true, len(v) == 0
	case assumptions.Varying[[]float64]:
		it.ByYear, it.HasByYear, none = v, true, !v.IsSet()
	default:
		panic(fmt.Sprintf("setCost: %T", rate))
	}
	list := b.ExpenseItems
	if role.commission {
		list = b.CommissionItems
	}
	i := slices.IndexFunc(list, func(c assumptions.CostItem) bool { return c.Name == role.name })
	if i >= 0 {
		it.Inflation = list[i].Inflation
		list = slices.Delete(slices.Clone(list), i, i+1)
	} else {
		list = slices.Clone(list)
	}
	if !none {
		list = append(list, it)
	}
	slices.SortStableFunc(list, func(a, c assumptions.CostItem) int { return roleIndex(a.Name) - roleIndex(c.Name) })
	for k := range list {
		list[k].Key = fmt.Sprintf("expenses.items[%d]", k)
		if role.commission {
			list[k].Key = fmt.Sprintf("commissions.items[%d]", k)
		}
	}
	if role.commission {
		b.SetCostItems(b.ExpenseItems, list)
	} else {
		b.SetCostItems(list, b.CommissionItems)
	}
}

// setInflation sets the inflation of the per policy items (where the
// converter puts a basis's one inflation rate).
func setInflation(b *assumptions.Basis, inflation assumptions.Varying[float64]) {
	list := slices.Clone(b.ExpenseItems)
	for k := range list {
		if list[k].On == assumptions.OnPerPolicy {
			list[k].Inflation = inflation
		}
	}
	b.SetCostItems(list, b.CommissionItems)
}

// roleIndex is a name's place in costRoles (after them for any other).
func roleIndex(name string) int {
	if i := slices.IndexFunc(costRoles, func(r costRole) bool { return r.name == name }); i >= 0 {
		return i
	}
	return len(costRoles)
}

// maintenanceAt is the maintenance items' rates on base in a policy year.
func maintenanceAt(items []assumptions.PolicyCostItem, base assumptions.CostBase, policyYear int) float64 {
	s := 0.0
	for i := range items {
		if !items[i].Acquisition && items[i].On == base {
			s += items[i].At(policyYear)
		}
	}
	return s
}
