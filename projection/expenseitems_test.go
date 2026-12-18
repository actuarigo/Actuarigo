package projection

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// itemCol is the column of the flows' item named name (its output column,
// prefix and name as assumptions.CostItem.Column).
func itemCol(t *testing.T, f *ExpenseFlows, name string) []float64 {
	t.Helper()
	for _, c := range f.Items {
		if c.Name == name {
			return c.Amount
		}
	}
	t.Fatalf("no item column %s in %v", name, f.Items)
	return nil
}

// optionsBasis is a whole life basis with an item on each new base and
// option a traditional policy takes (EC2a): a maintenance expense per
// 1,000 of face in policy years 2 and 3 with inflation, one on premiums paid
// to date, one on premium with inflation, expenses.scale 1.5; a commission
// per policy with inflation, a heaped renewal commission and a first-year
// commission not heaped. The per policy maintenance, the acquisition per
// 1,000 of face and the first-year commission on premium are the items as
// they were (totaled by expenses.go's legacy rates).
func optionsBasis(t *testing.T) *assumptions.Basis {
	b := basisWith(flatTable(t, 0.01))
	b.DiscountRate = 0.05
	exp := []assumptions.CostItem{
		{Name: "Per policy", On: assumptions.OnPerPolicy, Rate: assumptions.Flat(120.0), Inflation: assumptions.Flat(0.03), From: 1},
		{Name: "Face", On: assumptions.OnPer1000Face, Rate: assumptions.Flat(0.6), Inflation: assumptions.Flat(0.02), From: 2, To: 3},
		{Name: "Paid to date", On: assumptions.OnPremiumsPaidToDate, Rate: assumptions.Flat(0.012), From: 1},
		{Name: "Premium", On: assumptions.OnPremium, Rate: assumptions.Flat(0.02), Inflation: assumptions.Flat(0.01), From: 1},
		{Name: "Acquisition face", Acquisition: true, On: assumptions.OnPer1000Face, Rate: assumptions.Flat(1.0), From: 1},
	}
	comm := []assumptions.CostItem{
		{Name: "First year", On: assumptions.OnPremium, Rate: assumptions.Flat(0.9), From: 1, To: 1},
		{Name: "Service", On: assumptions.OnPerPolicy, Rate: assumptions.Flat(12.0), Inflation: assumptions.Flat(0.03), From: 1},
		{Name: "Heaped renewal", On: assumptions.OnPremium, ByYear: assumptions.Flat([]float64{0.05}), HasByYear: true, From: 2, Heaped: assumptions.HeapedYes},
		{Name: "Not heaped", On: assumptions.OnPremium, Rate: assumptions.Flat(0.1), From: 1, To: 1, Heaped: assumptions.HeapedNo},
	}
	b.SetCostItems(exp, comm)
	b.ExpenseScale = assumptions.Flat(1.5)
	return b
}

// Each item's column is its closed form, the totals are the columns' by
// where each lands, and the expenses scale every expense item but no
// commission. N policies in force at the start of month m in policy year
// y, P the month's premiums, I(r) = (1 + r)^(m/12):
//
//	per policy      N × 120 / 12 × 1.5 × I(3%)
//	face            N × 10 × 0.6 / 12 × 1.5 × I(2%), years 2 and 3
//	paid to date    N × 100 k × 0.012 / 12 × 1.5, k the premiums paid before m
//	premium         P × 0.02 × 1.5 × I(1%)
//	acquisition     N × 10 × 1.0 × 1.5, in month 0
//	first year      P × 0.9, year 1 (heaped)
//	service         N × 12 / 12 × I(3%) (heaped in year 1, renewal after)
//	heaped renewal  P × 0.05, years 2 on (heaped)
//	not heaped      P × 0.1, year 1 (renewal)
func TestCostItemColumnsClosedForm(t *testing.T) {
	mp := ModelPoint{ID: "items", IssueAge: 40, Face: 10000, PolicyCount: 2, PremiumMode: Annual, PayYears: 5, ModalPremium: 100}
	r, err := Project(mp, optionsBasis(t), Config{Product: ProductWholeLife, HorizonMonths: 72})
	if err != nil {
		t.Fatal(err)
	}
	f := &r.Flows
	names := []string{"expense_per_policy", "expense_face", "expense_paid_to_date", "expense_premium", "expense_acquisition_face",
		"commission_first_year", "commission_service", "commission_heaped_renewal", "commission_not_heaped"}
	if len(f.Items) != len(names) {
		t.Fatalf("%d item columns, want %d", len(f.Items), len(names))
	}
	for i, n := range names {
		if f.Items[i].Name != n {
			t.Fatalf("item column %d: %s, want %s", i, f.Items[i].Name, n)
		}
	}
	idx := func(r float64, m int) float64 { return math.Pow(1+r, float64(m)/12) }
	for m := range f.Len() {
		y := m/12 + 1
		n, p := f.InForce[m], f.Premiums[m]
		paid := 0.0 // premiums per policy paid before month m
		for k := 0; k < m && k < 60; k += 12 {
			paid += 100
		}
		in := func(from, to int) float64 {
			if y >= from && (to == 0 || y <= to) {
				return 1
			}
			return 0
		}
		want := map[string]float64{
			"expense_per_policy":        n * 10 * 1.5 * idx(0.03, m),
			"expense_face":              in(2, 3) * n * 10 * 0.6 / 12 * 1.5 * idx(0.02, m),
			"expense_paid_to_date":      n * paid * 0.012 / 12 * 1.5,
			"expense_premium":           p * 0.02 * 1.5 * idx(0.01, m),
			"expense_acquisition_face":  0,
			"commission_first_year":     in(1, 1) * p * 0.9,
			"commission_service":        n * idx(0.03, m),
			"commission_heaped_renewal": in(2, 0) * p * 0.05,
			"commission_not_heaped":     in(1, 1) * p * 0.1,
		}
		if m == 0 {
			want["expense_acquisition_face"] = n * 10 * 1.5
		}
		for name, w := range want {
			if got := itemCol(t, &f.ExpenseFlows, name)[m]; !near(got, w, 1e-9) {
				t.Fatalf("month %d: %s %v, want %v", m, name, got, w)
			}
		}
		col := func(name string) float64 { return itemCol(t, &f.ExpenseFlows, name)[m] }
		upfront := col("commission_first_year") + col("commission_heaped_renewal")
		trail := col("commission_not_heaped")
		if y == 1 {
			upfront += col("commission_service")
		} else {
			trail += col("commission_service")
		}
		maint := col("expense_per_policy") + col("expense_face") + col("expense_paid_to_date")
		if !near(f.CommissionsUpfront[m], upfront, 1e-9) || !near(f.CommissionsTrail[m], trail, 1e-9) || !near(f.Commissions[m], upfront+trail, 1e-9) ||
			!near(f.MaintenanceExpenses[m], maint, 1e-9) || !near(f.PremiumExpenses[m], col("expense_premium"), 1e-9) ||
			!near(f.AcquisitionExpenses[m], col("expense_acquisition_face"), 1e-9) ||
			!near(f.Expenses[m], maint+col("expense_premium")+col("expense_acquisition_face"), 1e-9) {
			t.Fatalf("month %d: the totals are not the items' (upfront %v/%v trail %v/%v maintenance %v/%v)", m,
				f.CommissionsUpfront[m], upfront, f.CommissionsTrail[m], trail, f.MaintenanceExpenses[m], maint)
		}
	}
	if itemCol(t, &f.ExpenseFlows, "expense_face")[13] == 0 || itemCol(t, &f.ExpenseFlows, "expense_paid_to_date")[13] == 0 ||
		itemCol(t, &f.ExpenseFlows, "commission_heaped_renewal")[12] == 0 {
		t.Fatal("the test does not exercise the items")
	}
}

// expenses.scale at 1 and an option at its blank value (heaped blank,
// charged back, no inflation) project as the key left out: every column
// bit for bit.
func TestCostItemOptionsAtBlankUnchanged(t *testing.T) {
	plain := commissionBasis(t)
	setInflation(plain, assumptions.Flat(0.03))
	blank := commissionBasis(t)
	setInflation(blank, assumptions.Flat(0.03))
	blank.ExpenseScale = assumptions.Flat(1.0)
	exp, comm := append([]assumptions.CostItem(nil), blank.ExpenseItems...), append([]assumptions.CostItem(nil), blank.CommissionItems...)
	for i := range comm {
		comm[i].Heaped, comm[i].NoChargeback = assumptions.HeapedInferred, false
		comm[i].Inflation = assumptions.Flat(0.0)
	}
	blank.SetCostItems(exp, comm)
	mp := ModelPoint{ID: "blank", IssueAge: 40, Face: 10000, PolicyCount: 2, PremiumMode: Monthly, PayYears: 5, ModalPremium: 10}
	a, err := Project(mp, plain, Config{Product: ProductWholeLife, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	b, err := Project(mp, blank, Config{Product: ProductWholeLife, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	if d := bitDiff(reflect.ValueOf(a.Flows), reflect.ValueOf(b.Flows), "CashFlows"); d != "" {
		t.Fatal(d)
	}
}

// A commission item not charged back is paid but stays out of the
// chargebacks' base: TestChargebacksBaseAll's policy with an override of
// 30% of policy year 1 premiums not charged back has the same base and
// chargebacks, and its commissions are 6 a month more in year 1. A heaped
// renewal commission is in base upfront's base (the heaped amounts), a
// renewal one is not.
func TestChargedBackAndHeapedInTheBase(t *testing.T) {
	for _, base := range []assumptions.ChargebackBase{assumptions.ChargebackAll, assumptions.ChargebackUpfront} {
		b := basisWith(flatTable(t, 0.01))
		b.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
		setCost(b, commFirstYear, 0.5)
		setCost(b, commRenewal, []float64{0.10, 0.05})
		b.Chargebacks = chargebacks(base, nil, []float64{1, 1, 1})
		was, err := Project(multiPay(), b, Config{Product: ProductWholeLife, HorizonMonths: 72})
		if err != nil {
			t.Fatal(err)
		}
		over := *b
		over.SetCostItems(b.ExpenseItems, append(append([]assumptions.CostItem(nil), b.CommissionItems...),
			assumptions.CostItem{Name: "Override", On: assumptions.OnPremium, Rate: assumptions.Flat(0.3), From: 1, To: 1, NoChargeback: true}))
		r, err := Project(multiPay(), &over, Config{Product: ProductWholeLife, HorizonMonths: 72})
		if err != nil {
			t.Fatal(err)
		}
		f, w := &r.Flows, &was.Flows
		for m := range 72 {
			extra := 0.0
			if m < 12 {
				extra = 0.3 * f.Premiums[m]
			}
			if !cbNear(f.CommissionBasePerPolicy[m], w.CommissionBasePerPolicy[m]) || !cbNear(f.CommissionChargebacks[m], w.CommissionChargebacks[m]) ||
				!cbNear(f.Commissions[m], w.Commissions[m]+extra) {
				t.Fatalf("%s month %d: base %v/%v chargebacks %v/%v commissions %v/%v", base, m, f.CommissionBasePerPolicy[m], w.CommissionBasePerPolicy[m],
					f.CommissionChargebacks[m], w.CommissionChargebacks[m], f.Commissions[m], w.Commissions[m]+extra)
			}
		}

		// The renewal commission heaped: base upfront counts it too, so the
		// base is base all's.
		heaped := *b
		comm := append([]assumptions.CostItem(nil), b.CommissionItems...)
		for i := range comm {
			comm[i].Heaped = assumptions.HeapedYes
		}
		heaped.SetCostItems(b.ExpenseItems, comm)
		r, err = Project(multiPay(), &heaped, Config{Product: ProductWholeLife, HorizonMonths: 72})
		if err != nil {
			t.Fatal(err)
		}
		paid := 0.0
		for m := range 72 {
			y := m/12 + 1
			if m < 60 {
				paid += 20 * map[int]float64{1: 0.5, 2: 0.10}[y]
				if y > 2 {
					paid += 20 * 0.05
				}
			}
			if !cbNear(r.Flows.CommissionBasePerPolicy[m], paid) || r.Flows.CommissionsTrail[m] != 0 {
				t.Fatalf("%s heaped month %d: base %v, want %v; trail %v", base, m, r.Flows.CommissionBasePerPolicy[m], paid, r.Flows.CommissionsTrail[m])
			}
		}
	}
}

// A policy in force at the projection start: the commission paid before is
// rebuilt from the items charged back (commissionPaidBeforeItems), the
// same as from the totals when every item is (TestChargebacksInForceRebuild's
// 134), and without the items not charged back.
func TestChargebacksRebuiltByItem(t *testing.T) {
	wl := basisWith(flatTable(t, 0.01))
	wl.LapseByPolicyYear = assumptions.Flat([]float64{0.10})
	setCost(wl, commFirstYear, 0.5)
	setCost(wl, commRenewal, []float64{0.10})
	wl.Chargebacks = chargebacks(assumptions.ChargebackAll, nil, []float64{1, 1})
	wl.SetCostItems(wl.ExpenseItems, append(append([]assumptions.CostItem(nil), wl.CommissionItems...),
		assumptions.CostItem{Name: "Override", On: assumptions.OnPremium, Rate: assumptions.Flat(0.3), From: 1, NoChargeback: true}))
	mp := multiPay()
	mp.DurationMonths = 18
	r, err := Project(mp, wl, Config{Product: ProductWholeLife, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Flows.CommissionBasePerPolicy[0]; !cbNear(got, 134) {
		t.Fatalf("rebuilt base %v, want 134", got)
	}

	// Base upfront with the renewal heaped: 12 × 10 + 6 × 2 + 2 again.
	comm := append([]assumptions.CostItem(nil), wl.CommissionItems...)
	comm[1].Heaped = assumptions.HeapedYes
	wl.SetCostItems(wl.ExpenseItems, comm)
	wl.Chargebacks = chargebacks(assumptions.ChargebackUpfront, nil, []float64{1, 1})
	if r, err = Project(mp, wl, Config{Product: ProductWholeLife, HorizonMonths: 12}); err != nil {
		t.Fatal(err)
	}
	if got := r.Flows.CommissionBasePerPolicy[0]; !cbNear(got, 134) {
		t.Fatalf("rebuilt base, renewal heaped %v, want 134", got)
	}
}

// On the IUL test line, an item on the indexed account value and one on
// the fixed at the same rate add up to one on the whole account value (the
// accounts are the indexed and fixed strategies); items on the premium up
// to and in excess of target add up to one on premium at the same rate
// (every premium of the line is planned); and a commission per 1,000 of
// face is N × face / 1,000 × r / 12, heaped in policy year 1.
func TestCostItemsOnAccountsAndTarget(t *testing.T) {
	b, err := loadFixture(t, "../testdata/liability_assumptions_iul.yaml")
	if err != nil {
		t.Fatal(err)
	}
	exp := append([]assumptions.CostItem(nil), b.ExpenseItems...)
	for _, on := range []assumptions.CostBase{assumptions.OnIndexedAccountValue, assumptions.OnFixedAccountValue, assumptions.OnAccountValue,
		assumptions.OnPremiumUpToTarget, assumptions.OnPremiumExcessOfTarget} {
		exp = append(exp, assumptions.CostItem{Name: "x " + string(on), On: on, Rate: assumptions.Flat(0.0012), From: 1})
	}
	exp = append(exp, assumptions.CostItem{Name: "x premium", On: assumptions.OnPremium, Rate: assumptions.Flat(0.0012), From: 1, Inflation: assumptions.Flat(0.01)})
	comm := append(append([]assumptions.CostItem(nil), b.CommissionItems...),
		assumptions.CostItem{Name: "x face", On: assumptions.OnPer1000Face, Rate: assumptions.Flat(0.6), From: 1})
	b.SetCostItems(exp, comm)
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(b, s.Config(&Line{Product: ProductIUL}))
	if err != nil {
		t.Fatal(err)
	}
	mps := readFile(t, ProductIUL, "../testdata/inforce/actuarigo_iul.yaml", "../testdata/modelpoints_iul.csv")
	checked := 0
	for _, mp := range mps {
		r, err := e.Project(mp)
		if err != nil {
			continue
		}
		f := &r.Flows
		col := func(name string) []float64 { return itemCol(t, &f.ExpenseFlows, name) }
		idx, fix, av := col("expense_x_indexed_account_value"), col("expense_x_fixed_account_value"), col("expense_x_account_value")
		up, over, prem := col("expense_x_premium_up_to_target"), col("expense_x_premium_excess_of_target"), col("expense_x_premium")
		face := col("commission_x_face")
		for m := range f.Len() {
			if !near(idx[m]+fix[m], av[m], 1e-9*math.Max(1, av[m])) {
				t.Fatalf("%s month %d: indexed %v + fixed %v, account value %v", mp.ID, m, idx[m], fix[m], av[m])
			}
			p := prem[m] / math.Pow(1.01, float64(m)/12) // without its inflation
			if !near(up[m]+over[m], p, 1e-9*math.Max(1, p)) {
				t.Fatalf("%s month %d: up to %v + excess %v, premium %v", mp.ID, m, up[m], over[m], p)
			}
			if want := f.InForce[m] * mp.Face / 1000 * 0.6 / 12; !near(face[m], want, 1e-9*math.Max(1, want)) {
				t.Fatalf("%s month %d: per 1,000 of face %v, want %v", mp.ID, m, face[m], want)
			}
		}
		if av[0] > 0 && idx[0] > 0 && fix[0] > 0 && up[0]+over[0] > 0 {
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no record has indexed and fixed account value and a premium in month 0")
	}
}

// IFRS 17's commissions of policy year 1 are the heaped commissions, in
// whatever policy year they are paid, less the chargebacks of policy year
// 1 (none here): optionsBasis' heaped renewal commission counts in every
// year, its commission not heaped never.
func TestCommissionYear1IsHeaped(t *testing.T) {
	e, err := NewEngine(optionsBasis(t), Config{Product: ProductWholeLife, HorizonMonths: 72})
	if err != nil {
		t.Fatal(err)
	}
	e.SetCommissionYear1(true)
	mp := ModelPoint{ID: "items", IssueAge: 40, Face: 10000, PolicyCount: 2, PremiumMode: Annual, PayYears: 5, ModalPremium: 100}
	res, err := e.Run(context.Background(), NewSliceSource([]ModelPoint{mp}), RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	a := res.Groups[TotalGroup]
	for m := range 72 {
		if a.NetCommissionsYear1(m) != r.Flows.CommissionsUpfront[m] {
			t.Fatalf("month %d: policy year 1 commissions %v, want the heaped %v", m, a.NetCommissionsYear1(m), r.Flows.CommissionsUpfront[m])
		}
	}
	if a.NetCommissionsYear1(24) <= 0 || a.NetCommissionsYear1(0) >= a.Commissions[0] {
		t.Fatal("the test does not exercise a heaped renewal and a first-year commission not heaped")
	}
}

// A base the product lacks is a load error naming the item: a target
// split on a product with no target premium, per 1,000 of face on one with
// no face, the indexed or fixed account value on one with no index
// strategies.
func TestCostItemBaseTheProductLacks(t *testing.T) {
	for _, c := range []struct {
		product string
		comm    bool
		on      assumptions.CostBase
		want    string
	}{
		{ProductTerm, false, assumptions.OnPremiumUpToTarget, "a term product has no target premium: the expense item x cannot be charged on premium up to target"},
		{ProductWholeLife, true, assumptions.OnPremiumExcessOfTarget, "has no target premium: the commission item x"},
		{ProductFDA, false, assumptions.OnPer1000Face, "an fda product has no face: the expense item x cannot be charged per 1,000 of face"},
		{ProductSPIA, true, assumptions.OnPer1000Face, "has no face: the commission item x"},
		{ProductUL, false, assumptions.OnIndexedAccountValue, "a ul product has no index strategies: the expense item x cannot be charged on indexed account value"},
		{ProductISWL, true, assumptions.OnFixedAccountValue, "has no index strategies: the commission item x"},
		{ProductTerm, false, assumptions.OnAccountValue, "has no account value"},
	} {
		b := basisWith(nil)
		it := []assumptions.CostItem{{Name: "x", On: c.on, Rate: assumptions.Flat(0.01), From: 1}}
		if c.comm {
			b.SetCostItems(nil, it)
		} else {
			b.SetCostItems(it, nil)
		}
		if err := CheckBasis(c.product, b); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s: error %v, want %q", c.product, c.on, err, c.want)
		}
	}
	// Every product takes per policy and premiums paid to date, on both lists.
	for _, p := range []string{ProductPreneed, ProductTerm, ProductSPIA, ProductFDA, ProductUL, ProductIUL, ProductFIA, ProductISWL} {
		for _, list := range []string{"expenses", "commissions"} {
			for _, on := range []assumptions.CostBase{assumptions.OnPerPolicy, assumptions.OnPremiumsPaidToDate} {
				if !TakesBase(p, list, on) {
					t.Errorf("%s does not take %s.charged_on.%s", p, list, on)
				}
			}
		}
	}
}

// worked is an item column checked against its closed form, from month
// from to month to − 1.
type worked struct {
	name     string
	from, to int
	want     func(m int) float64
}

// Each account and target base's closed form, worked month by month on
// the IUL fixture with expenses.scale 1.25, s below: maintenance items on
// account value (one with 2% inflation), indexed and fixed account value
// and both target splits; acquisition items, charged in policy year 1
// only, on premium, account value, premiums paid to date, indexed and
// fixed account value and both target splits. AV is AccountValueBOM, P
// the month's premiums, N the policies in force, PTD the premiums per
// payer paid before the month, U and X the premium up to and in excess of
// the target (P × u ÷ G and P × (G − u) ÷ G, G each payer's premium, u
// its part up to the target T less the policy year's premiums paid
// before):
//
//	account value          AV × 0.0012 / 12 × s (× 1.02^(m/12) inflated)
//	indexed, fixed         IAV × 0.0024 / 12 × s, FAV × 0.0036 / 12 × s
//	up to, excess          U × 0.02 × s, X × 0.03 × s
//	acquisition, year 1    P × 0.5 × s; AV × 0.006 / 12 × s;
//	                       N × PTD × 0.012 / 12 × s; IAV × 0.0048 / 12 × s;
//	                       FAV × 0.0072 / 12 × s; U × 0.3 × s; X × 0.1 × s
//
// The records: new policies (issued at the valuation date, its premium
// paid: in policy year 1 from month 0, with 2,500 in its account), with
// an annual premium of a single fixed strategy (FAV = AV, IAV = 0) and of
// a single indexed one (IAV = AV, FAV = 0), and one with a monthly
// premium of 300 at the target 2,500 (the premium in policy year 1 up to
// the target, then split, then over it); the fixture's in-force record
// on a fixed strategy alone (no acquisition: past policy year 1); and its
// record on two indexed strategies and a fixed one, its accounts at the
// start (month 0) the record's strategy values.
func TestCostItemWorkedAmountsOnAccountsAndTarget(t *testing.T) {
	b, err := loadFixture(t, "../testdata/liability_assumptions_iul.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const s = 1.25
	exp := append([]assumptions.CostItem(nil), b.ExpenseItems...)
	add := func(name string, on assumptions.CostBase, rate float64, acq bool, infl float64) {
		it := assumptions.CostItem{Name: name, On: on, Rate: assumptions.Flat(rate), Acquisition: acq, From: 1}
		if infl != 0 {
			it.Inflation = assumptions.Flat(infl)
		}
		exp = append(exp, it)
	}
	add("w av", assumptions.OnAccountValue, 0.0012, false, 0)
	add("w av inflated", assumptions.OnAccountValue, 0.0012, false, 0.02)
	add("w indexed", assumptions.OnIndexedAccountValue, 0.0024, false, 0)
	add("w fixed", assumptions.OnFixedAccountValue, 0.0036, false, 0)
	add("w up to", assumptions.OnPremiumUpToTarget, 0.02, false, 0)
	add("w excess", assumptions.OnPremiumExcessOfTarget, 0.03, false, 0)
	add("w acq premium", assumptions.OnPremium, 0.5, true, 0)
	add("w acq av", assumptions.OnAccountValue, 0.006, true, 0)
	add("w acq ptd", assumptions.OnPremiumsPaidToDate, 0.012, true, 0)
	add("w acq indexed", assumptions.OnIndexedAccountValue, 0.0048, true, 0)
	add("w acq fixed", assumptions.OnFixedAccountValue, 0.0072, true, 0)
	add("w acq up to", assumptions.OnPremiumUpToTarget, 0.3, true, 0)
	add("w acq excess", assumptions.OnPremiumExcessOfTarget, 0.1, true, 0)
	b.SetCostItems(exp, b.CommissionItems)
	b.ExpenseScale = assumptions.Flat(s)
	set, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(b, set.Config(&Line{Product: ProductIUL}))
	if err != nil {
		t.Fatal(err)
	}

	// The records: two of the fixture's, and two new sales made from its
	// new-sale row, on one strategy each.
	data, err := os.ReadFile("../testdata/modelpoints_iul.csv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	head := strings.Split(lines[0], ",")
	col := func(name string) int {
		i := slices.Index(head, name)
		if i < 0 {
			t.Fatalf("no column %s", name)
		}
		return i
	}
	row := func(id string) []string {
		for _, l := range lines[1:] {
			if f := strings.Split(l, ","); f[0] == id {
				return f
			}
		}
		t.Fatalf("no record %s", id)
		return nil
	}
	newSale := func(id, strategy, mode, premium string) string {
		f := row("NEW_DEFAULT_M35")
		f[0], f[col("strategies")], f[col("strategy_values")], f[col("strategy_premium_allocation")] = id, strategy, "2500", "1"
		f[col("premium_mode")], f[col("modal_premium")] = mode, premium
		return strings.Join(f, ",")
	}
	csv := strings.Join([]string{lines[0], newSale("NEW_FIXED", "FIXED", "annual", "2800"), newSale("NEW_INDEXED", "SP500_CAP", "annual", "2800"),
		newSale("NEW_MONTHLY", "FIXED", "monthly", "300"),
		strings.Join(row("ONE_FIXED_M45"), ","), strings.Join(row("THREE_F40_B"), ",")}, "\n") + "\n"
	path := filepath.Join(t.TempDir(), "records.csv")
	if err := os.WriteFile(path, []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	mps := readFile(t, ProductIUL, "../testdata/inforce/actuarigo_iul.yaml", path)
	if len(mps) != 5 {
		t.Fatalf("%d records, want 5", len(mps))
	}

	for _, mp := range mps {
		r, err := e.Project(mp)
		if err != nil {
			t.Fatalf("%s: %v", mp.ID, err)
		}
		f := &r.Flows
		n := f.Len()
		av, prem, inForce := f.AccountValueBOM, f.Premiums, f.InForce
		newBiz := strings.HasPrefix(mp.ID, "NEW_")
		y1 := func(m int) float64 { // an acquisition item's policy year 1
			if f.PolicyYear[m] == 1 {
				return 1
			}
			return 0
		}
		// The share of month m's premium up to the target T: each payer's
		// premium G, its part up to T less the policy year's premiums paid
		// before (one, G, when the projection starts: the premium at issue
		// or at the last anniversary).
		g, target := mp.ModalPremium, mp.UniversalLife.TargetPremium
		upShare := make([]float64, n)
		paid, year := g, f.PolicyYear[0]
		for m := range n {
			if f.PolicyYear[m] != year {
				paid, year = 0, f.PolicyYear[m]
			}
			if prem[m] > 0 {
				upShare[m] = math.Min(g, math.Max(target-paid, 0)) / g
				paid += g
			}
		}
		ptd := make([]float64, n+1)                // per payer, before month m
		ptd[0] = r.ModelPoint.PremiumsPaidBefore() // as projected (its durations set)
		for m := range n {
			ptd[m+1] = ptd[m]
			if inForce[m] > 0 {
				ptd[m+1] += prem[m] / inForce[m]
			}
		}
		checks := []worked{
			{"expense_w_av", 0, n, func(m int) float64 { return av[m] * 0.0012 / 12 * s }},
			{"expense_w_av_inflated", 0, n, func(m int) float64 { return av[m] * 0.0012 / 12 * s * math.Pow(1.02, float64(m)/12) }},
			{"expense_w_acq_av", 0, n, func(m int) float64 { return y1(m) * av[m] * 0.006 / 12 * s }},
			{"expense_w_acq_premium", 0, n, func(m int) float64 { return y1(m) * prem[m] * 0.5 * s }},
			{"expense_w_acq_ptd", 0, n, func(m int) float64 { return y1(m) * inForce[m] * ptd[m] * 0.012 / 12 * s }},
		}
		if mp.ID != "THREE_F40_B" { // its premiums paid in the policy year at the start are not one premium
			checks = append(checks,
				worked{"expense_w_up_to", 0, n, func(m int) float64 { return prem[m] * upShare[m] * 0.02 * s }},
				worked{"expense_w_excess", 0, n, func(m int) float64 { return prem[m] * (1 - upShare[m]) * 0.03 * s }},
				worked{"expense_w_acq_up_to", 0, n, func(m int) float64 { return y1(m) * prem[m] * upShare[m] * 0.3 * s }},
				worked{"expense_w_acq_excess", 0, n, func(m int) float64 { return y1(m) * prem[m] * (1 - upShare[m]) * 0.1 * s }})
		}
		indexed, fixed, upTo := func(int) float64 { return 0 }, func(int) float64 { return 0 }, n
		switch mp.ID {
		case "NEW_FIXED", "NEW_MONTHLY", "ONE_FIXED_M45":
			fixed = func(m int) float64 { return av[m] }
		case "NEW_INDEXED":
			indexed = func(m int) float64 { return av[m] }
		case "THREE_F40_B": // month 0: the strategy values, SP500_CAP and SP500_TRIGGER indexed
			indexed = func(int) float64 { return inForce[0] * (6000 + 2500) }
			fixed = func(int) float64 { return inForce[0] * 3000 }
			upTo = 1
		}
		checks = append(checks,
			worked{"expense_w_indexed", 0, upTo, func(m int) float64 { return indexed(m) * 0.0024 / 12 * s }},
			worked{"expense_w_fixed", 0, upTo, func(m int) float64 { return fixed(m) * 0.0036 / 12 * s }},
			worked{"expense_w_acq_indexed", 0, upTo, func(m int) float64 { return y1(m) * indexed(m) * 0.0048 / 12 * s }},
			worked{"expense_w_acq_fixed", 0, upTo, func(m int) float64 { return y1(m) * fixed(m) * 0.0072 / 12 * s }})
		for _, c := range checks {
			got := itemCol(t, &f.ExpenseFlows, c.name)
			for m := c.from; m < c.to; m++ {
				if w := c.want(m); !near(got[m], w, 1e-9*math.Max(1, math.Abs(w))) {
					t.Fatalf("%s month %d: %s %v, want %v", mp.ID, m, c.name, got[m], w)
				}
			}
		}
		// The test exercises what it says: year 1 amounts on a new sale, a
		// premium split at the target, both account kinds.
		if newBiz && (itemCol(t, &f.ExpenseFlows, "expense_w_acq_ptd")[1] == 0 || itemCol(t, &f.ExpenseFlows, "expense_w_acq_av")[1] == 0) {
			t.Fatalf("%s: the year 1 acquisition items are 0", mp.ID)
		}
		if mp.ID == "NEW_MONTHLY" { // monthly premiums in policy year 1: up to the target, then split, then above
			acqUp, acqOver := itemCol(t, &f.ExpenseFlows, "expense_w_acq_up_to"), itemCol(t, &f.ExpenseFlows, "expense_w_acq_excess")
			if itemCol(t, &f.ExpenseFlows, "expense_w_acq_premium")[0] == 0 || acqUp[0] == 0 || acqOver[0] != 0 ||
				acqUp[7] == 0 || acqOver[7] == 0 || acqUp[9] != 0 || acqOver[9] == 0 {
				t.Fatalf("%s: the year 1 premium and target split items do not split (%v, %v)", mp.ID, acqUp[:11], acqOver[:11])
			}
		}
		if mp.ID == "NEW_INDEXED" && itemCol(t, &f.ExpenseFlows, "expense_w_acq_indexed")[1] == 0 ||
			mp.ID == "NEW_FIXED" && itemCol(t, &f.ExpenseFlows, "expense_w_acq_fixed")[1] == 0 ||
			mp.ID == "THREE_F40_B" && (itemCol(t, &f.ExpenseFlows, "expense_w_indexed")[0] == 0 || itemCol(t, &f.ExpenseFlows, "expense_w_fixed")[0] == 0) {
			t.Fatalf("%s: an account item is 0", mp.ID)
		}
	}
}

// A rider with its own commission rate (the preneed fixture's WP,
// commission_pct_of_premium) or its own premium expense adds to the
// legacy totals after the projection's last flush (applyRiders): a run's
// group, whose item columns may read months from those totals, has every
// item column a single record's projection has, bit for bit (one record:
// the group's column is the record's added to zeros).
func TestItemColumnsRunEqualProjectWithRiders(t *testing.T) {
	for _, c := range []struct {
		name    string
		expense bool // the WP rider has its own premium expense too
	}{{"own commission", false}, {"own commission and expense", true}} {
		t.Run(c.name, func(t *testing.T) {
			b := endowBasis(t, "riders_preneed.yaml")
			b.SetCostItems([]assumptions.CostItem{{Name: "Premium", On: assumptions.OnPremium, Rate: assumptions.Flat(0.03), From: 1}},
				[]assumptions.CostItem{{Name: "Base", On: assumptions.OnPremium, Rate: assumptions.Flat(0.2), From: 1}})
			if c.expense {
				x := assumptions.Flat(0.05)
				b.Rider("WP").Expense = &x
			}
			e := engineFor(t, b, ProductPreneed)
			mp := riderCells(t, ProductPreneed, "modelpoints_riders_preneed.csv")[0] // ADB=10000|WP
			r, err := e.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			res, err := e.Run(context.Background(), NewSliceSource([]ModelPoint{mp}), RunOptions{})
			if err != nil {
				t.Fatal(err)
			}
			a := res.Groups[TotalGroup]
			if len(a.Items) != len(r.Flows.Items) {
				t.Fatalf("%d group item columns, %d the record's", len(a.Items), len(r.Flows.Items))
			}
			rider := 0.0
			for _, x := range r.Flows.Riders.ByRider {
				for _, p := range x.Premiums {
					rider += p
				}
			}
			if rider == 0 {
				t.Fatal("the record pays no rider premium")
			}
			for i, col := range r.Flows.Items {
				g := a.Items[i]
				if g.Name != col.Name {
					t.Fatalf("item column %d: %s in the group, %s in the record", i, g.Name, col.Name)
				}
				for m := range col.Amount {
					if g.Amount[m] != col.Amount[m] {
						t.Fatalf("month %d: %s %v in the group, %v in the record", m, col.Name, g.Amount[m], col.Amount[m])
					}
				}
			}
		})
	}
}
