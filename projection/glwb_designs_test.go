package projection

// SPEC_V10's engine changes, each against a hand calculation: several
// designs (a record holds the one its glwb_rider names), the fee on the
// account value, the fee stopping after fee_years, and the withdrawal share
// read from withdrawal_pct_table by age at the first withdrawal and years
// waited.

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// designRider is a rider with no roll-up, ratchet or utilisation: its base
// is the premium, × (1 + bonus) in the first year, and its fee the rate on
// the base.
func designRider(name string, bonus, fee float64) *assumptions.GLWB {
	return &assumptions.GLWB{Name: name, Ratchet: assumptions.RatchetNone, Efficiency: 1, ExcessTreatment: assumptions.ExcessProRata,
		ByPolicyYear: true, UtilisationByPolicyYear: assumptions.Flat([]float64{0}), WithdrawalPct: assumptions.Flat([]assumptions.Step{{At: 0, Value: 0.05}}),
		BaseBonus: bonus, BaseBonusMonths: 12, IncomeIncrease: assumptions.IncomeIncreaseNone, FeePct: fee}
}

// designFIA projects one FIA contract issued on the valuation date at age
// age (one policy, no mortality or lapse, τ = 0), a single premium of
// 100,000 in one fixed strategy at 0%, on the basis edited by edit.
func designFIA(t *testing.T, age, months int, rider string, edit func(c *assumptions.ContractTerms)) (Result, error) {
	t.Helper()
	b := fiaTestBasis(t, 0, 0, fixedStrategy("FIX", 0))
	edit(&b.FixedIndexedAnnuity.ContractTerms)
	mp := fiaPoint("X", 0, []string{"FIX"}, []float64{0})
	mp.IssueAge, mp.PolicyCount, mp.ModalPremium = age, 1, 100000
	mp.AccountValue.GLWB.Rider = rider
	tau := 0.0
	return Project(mp, b, Config{Product: ProductFIA, HorizonMonths: months, CashFlowTiming: &tau})
}

func nearV10(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9*math.Max(1, math.Abs(want)) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// A policy holding design B of two takes B's terms: its 20% bonus (a base
// of 120,000) and its 2% fee (200 a month), not A's; its results are B's
// in the aggregate. A blank glwb_rider holds none; a name no design has is
// an error naming the designs.
func TestGLWBDesignB(t *testing.T) {
	two := func(c *assumptions.ContractTerms) {
		c.GLWBDesigns = []*assumptions.GLWB{designRider("A", 0, 0.01), designRider("B", 0.20, 0.02)}
	}
	r, err := designFIA(t, 60, 24, "B", two)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows.GLWB
	if f == nil || f.Design != "B" || f.DesignOrder != 1 {
		t.Fatalf("flows %+v", f)
	}
	nearV10(t, "B's base at issue", f.BenefitBase[0], 120000)
	nearV10(t, "B's fee in month 1", f.Fees[0], 0.02*120000/12)
	nearV10(t, "B's fee in month 13", f.Fees[12], 0.02*120000/12)
	agg := NewAggregate(24)
	agg.addGLWB(f)
	if g := agg.GLWB; len(g.ByDesign) != 1 || g.ByDesign[0].Design != "B" || g.ByDesign[0].Fees[0] != f.Fees[0] || g.Fees[0] != f.Fees[0] {
		t.Fatalf("aggregate %+v", g)
	}
	// A second policy holding A joins it, before B in the list's order.
	ra, err := designFIA(t, 60, 24, "A", two)
	if err != nil {
		t.Fatal(err)
	}
	agg.addGLWB(ra.Flows.GLWB)
	nearV10(t, "A's base", ra.Flows.GLWB.BenefitBase[0], 100000)
	if g := agg.GLWB; len(g.ByDesign) != 2 || g.ByDesign[0].Design != "A" || g.ByDesign[1].Design != "B" || g.Fees[0] != f.Fees[0]+ra.Flows.GLWB.Fees[0] {
		t.Fatalf("aggregate %+v", g)
	}
	// Another line's design of the same name merges into it, by name.
	other := NewAggregate(24)
	f2 := *f
	f2.DesignOrder = 0
	other.addGLWB(&f2)
	agg.mergeGLWB(other.GLWB)
	if g := agg.GLWB; len(g.ByDesign) != 2 || g.ByDesign[1].Design != "B" || g.ByDesign[1].Fees[0] != 2*f.Fees[0] {
		t.Fatalf("merged %+v", g.ByDesign)
	}
	for _, none := range []string{"", "none", "NONE"} {
		r, err := designFIA(t, 60, 24, none, two)
		if err != nil || r.Flows.GLWB != nil {
			t.Errorf("glwb_rider %q: %v, %+v", none, err, r.Flows.GLWB)
		}
	}
	_, err = designFIA(t, 60, 24, "C", two)
	if err == nil || !strings.Contains(err.Error(), `glwb_rider "C" is not a design of fixed_indexed_annuity.contract.glwb (A, B)`) {
		t.Errorf("unknown design: %v", err)
	}
	// One block: every policy holds it, and glwb_rider is not read.
	r, err = designFIA(t, 60, 24, "C", func(c *assumptions.ContractTerms) { c.GLWB = designRider("", 0.20, 0.02) })
	if err != nil || r.Flows.GLWB == nil || r.Flows.GLWB.Design != "" {
		t.Fatalf("one block: %v", err)
	}
	nearV10(t, "one block's base", r.Flows.GLWB.BenefitBase[0], 120000)
}

// fee_base account_value: the fee is the rate on the account value after
// the month's premium, not on the base (135,000 with a 35% bonus): 1% of
// 100,000 ÷ 12 in month 1, then 1% of what is left.
func TestGLWBFeeOnAccountValue(t *testing.T) {
	r, err := designFIA(t, 60, 3, "", func(c *assumptions.ContractTerms) {
		c.GLWB = designRider("", 0.35, 0.01)
		c.GLWB.FeeOnAV = true
	})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows.GLWB
	nearV10(t, "base at issue", f.BenefitBase[0], 135000)
	fee1 := 0.01 * 100000 / 12
	nearV10(t, "fee in month 1", f.Fees[0], fee1)
	nearV10(t, "fee in month 2", f.Fees[1], 0.01*(100000-fee1)/12)
	nearV10(t, "account value after month 2", r.Flows.AccountValue[1], (100000-fee1)*(1-0.01/12))
}

// fee_years 10: 1% of the 100,000 base, 83.33 a month in the first 120
// months, none from month 121; blank, for life.
func TestGLWBFeeYears(t *testing.T) {
	for _, years := range []int{10, 0} {
		r, err := designFIA(t, 60, 132, "", func(c *assumptions.ContractTerms) {
			c.GLWB = designRider("", 0, 0.01)
			c.GLWB.FeeYears = years
		})
		if err != nil {
			t.Fatal(err)
		}
		f := r.Flows.GLWB
		nearV10(t, "fee in month 120", f.Fees[119], 0.01*100000/12)
		want := 0.0
		if years == 0 {
			want = 0.01 * 100000 / 12
		}
		nearV10(t, "fee in month 121", f.Fees[120], want)
		nearV10(t, "fee in month 132", f.Fees[131], want)
	}
}

// withdrawalTable writes a withdrawal_pct_table: ages 60 to 75, years
// waited 0 to 10, the share 0.04 + 0.001 × (age − 60) + 0.0001 × years.
func withdrawalTable(t *testing.T) *assumptions.GLWBWithdrawalTable {
	t.Helper()
	var b strings.Builder
	b.WriteString("attained_age,years_waited,rate\n")
	for age := 60; age <= 75; age++ {
		for w := 0; w <= 10; w++ {
			b.WriteString(itoa(age) + "," + itoa(w) + "," + strconv.FormatFloat(0.04+0.001*float64(age-60)+0.0001*float64(w), 'f', -1, 64) + "\n")
		}
	}
	path := filepath.Join(t.TempDir(), "withdrawal.csv")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := assumptions.LoadGLWBWithdrawalTable(path)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// A contract issued at 62 that starts withdrawing in policy year 9, at age
// 70 after 8 years waited, locks the table's 0.0508: a guaranteed amount of
// 5,080 on its 100,000 base. A record already withdrawing at the valuation
// date, from age 70 on a policy issued at 62, waited 8 years too.
func TestGLWBWithdrawalTable(t *testing.T) {
	table := withdrawalTable(t)
	r, err := designFIA(t, 62, 120, "", func(c *assumptions.ContractTerms) {
		c.GLWB = designRider("", 0, 0)
		c.GLWB.WithdrawalTable = table
		c.GLWB.UtilisationByPolicyYear = assumptions.Flat([]float64{0, 0, 0, 0, 0, 0, 0, 0, 1})
	})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows.GLWB
	nearV10(t, "utilisation in month 96", f.Utilisation[95], 0)
	nearV10(t, "utilisation in month 97", f.Utilisation[96], 1)
	nearV10(t, "guaranteed amount at 70 after 8 years", f.GuaranteedAmount[96], 0.0508*100000)
	nearV10(t, "locked a year on", f.GuaranteedAmount[108], 0.0508*100000)

	b := fiaTestBasis(t, 0, 0, fixedStrategy("FIX", 0))
	b.FixedIndexedAnnuity.GLWB = designRider("", 0, 0)
	b.FixedIndexedAnnuity.GLWB.WithdrawalTable = table
	pg, err := b.FixedIndexedAnnuity.GLWB.For(assumptions.Policy{IssueAge: 62})
	if err != nil {
		t.Fatal(err)
	}
	mp := fiaPoint("S", 9*12, []string{"FIX"}, []float64{100000})
	mp.IssueAge, mp.PolicyCount, mp.AccountValue.Value = 62, 1, 100000
	age := 70
	mp.AccountValue.GLWB.WithdrawalsStarted, mp.AccountValue.GLWB.StartAge = true, &age
	lb, err := newGLWB(&mp, pg, &assumptions.ContractTerms{}, "fixed_indexed_annuity", &AccountValueBasis{}, 12)
	if err != nil {
		t.Fatal(err)
	}
	g := lb.(*GLWB)
	g.Observe(mp.DurationMonths, 100000, 0, 0)
	nearV10(t, "started record's guaranteed amount", g.flows.GuaranteedAmount[0], 0.0508*100000)
	// Outside the table: held at its nearest age and years waited.
	nearV10(t, "age 80 after 20 years", pg.Withdrawal(80, 20), 0.04+0.015+0.001)
	nearV10(t, "age 50 at issue", pg.Withdrawal(50, 0), 0.04)
}

// glwb_rider through a layout's code table: a code matched to a design
// reads as it, a code matched to none as none, a blank as none; a code the
// table does not have stops the read, naming it.
func TestGLWBRiderCodes(t *testing.T) {
	raw, err := os.ReadFile("../testdata/inforce/actuarigo_fia_glwb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw) + "  glwb_rider:               {column: rider, values: {INC7: B, INC5: A, OLD: none}}\n"
	path := filepath.Join(t.TempDir(), "layout.yaml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := LoadInforceLayout(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../testdata/modelpoints_fia_glwb.csv")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	codes := []string{"INC7", "OLD", "", "INC5"}
	var b strings.Builder
	b.WriteString(lines[0] + ",rider\n")
	for i, c := range codes {
		b.WriteString(lines[1+i%(len(lines)-1)] + "," + c + "\n")
	}
	mps, err := ReadInforce(strings.NewReader(b.String()), l, ProductFIA)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"B", "none", "", "A"} {
		if got := mps[i].AccountValue.GLWB.Rider; got != want {
			t.Errorf("record %d (%q): glwb_rider %q, want %q", i, codes[i], got, want)
		}
	}
	b.WriteString(lines[1] + ",INC9\n")
	if _, err := ReadInforce(strings.NewReader(b.String()), l, ProductFIA); err == nil || !strings.Contains(err.Error(), "INC9") {
		t.Errorf("unknown code: %v", err)
	}
}
