package projection

import (
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// TestRolledAnnuityOrigins: a payout record's roll states lead back to the
// record they were split from, nearest first, while each suffix is a state
// the roll gives (the last the record's status, a joint annuity's living
// states only on a joint record, each earlier one able to give the next);
// any other id has none, and the first impossible link ends the list.
func TestRolledAnnuityOrigins(t *testing.T) {
	for _, c := range []struct {
		id     string
		joint  bool
		status AnnuitantStatus
		want   []string
	}{
		{"P01", false, StatusAllAlive, nil},
		{"P01.c", false, StatusDeceased, []string{"P01"}},
		{"P01.r", false, StatusDeceased, []string{"P01"}},
		{"P01.c", false, StatusAllAlive, nil},
		{"P01.b", true, StatusAllAlive, []string{"P01"}},
		{"P01.b", false, StatusAllAlive, nil}, // a single life is never given .b
		{"P01.p", false, StatusPrimaryOnly, nil},
		{"P01.b.p", true, StatusPrimaryOnly, []string{"P01.b", "P01"}},
		{"P01.p.b", true, StatusAllAlive, []string{"P01.p"}}, // a survivor never rolls to both alive
		{"P01.p.s", true, StatusSecondaryOnly, []string{"P01.p"}},
		{"P01.b.c", true, StatusDeceased, []string{"P01.b", "P01"}},
		{"A.b.c", false, StatusDeceased, []string{"A.b"}}, // .b is no state of a single life, so A is not reached
		{"P01.c.c", false, StatusDeceased, []string{"P01.c", "P01"}},
		{"A.1.c", false, StatusDeceased, []string{"A.1"}},
		{".c", false, StatusDeceased, nil},
	} {
		mp := &ModelPoint{ID: c.id, Annuity: AnnuityTerms{Joint: c.joint, Status: c.status}}
		if got := RolledAnnuityOrigins(mp); !slices.Equal(got, c.want) {
			t.Errorf("%s (joint %v, %q): origins %q, want %q", c.id, c.joint, c.status, got, c.want)
		}
	}
}

// rolledRefusedSteps are the steps whose month-t state the rolled snapshot
// refuses rather than exports, each with the spec that owns it.
var rolledRefusedSteps = map[string]string{
	"ci": "VB01_4d", // accelerated CI's residual group, which survives apart from the base
}

// TestRolledFieldsCoverSteps: every step of the traditional month loop
// (every tradSteps field) has a row in the rolled snapshot's field table,
// exported or listed as holding no state across months with the reason, so
// a new step cannot be missed on records the identity's fixtures do not
// exercise. Only the steps named in rolledRefusedSteps may be refused.
func TestRolledFieldsCoverSteps(t *testing.T) {
	var rows []string
	for _, f := range rolledFields {
		if f.how == "" {
			t.Errorf("%s: no reason given", f.step)
		}
		owner, refused := rolledRefusedSteps[f.step]
		switch {
		case refused && (len(f.fields) > 0 || !strings.Contains(f.how, "refused") || !strings.Contains(f.how, owner)):
			t.Errorf("%s: a refused step exports no field and says it is refused, naming %s", f.step, owner)
		case !refused && len(f.fields) == 0 && !strings.Contains(f.how, "no state"):
			t.Errorf("%s: exports no field and does not say it holds no state across months (only %v may be refused)", f.step, rolledRefusedSteps)
		}
		rows = append(rows, f.step)
	}
	for _, s := range rolledSteps() {
		if !slices.Contains(rows, s) {
			t.Errorf("tradSteps.%s has no row in rolledFields (rolled.go): say what of its month-t state the rolled snapshot exports, or why it holds none", s)
		}
	}
}

// TestRolledAVFieldsCoverSteps: every step of the account value month loop
// (every avSteps field) has a row in rolledAVFields, exported, holding no
// state across months, or refused with the reason, so a new step cannot be
// missed (VB01_4d).
func TestRolledAVFieldsCoverSteps(t *testing.T) {
	b, err := os.ReadFile("rolled_av.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	var rows []string
	for _, f := range rolledAVFields {
		if f.how == "" {
			t.Errorf("%s: no reason given", f.step)
		}
		if len(f.fields) == 0 && !strings.Contains(f.how, "no state") && !strings.Contains(f.how, "refused") {
			t.Errorf("%s: exports no field and says neither that it holds no state across months nor that it is refused", f.step)
		}
		// "refused" only for a refusal the code has: each named, and each
		// found as the string literal it is (a prefix of one only when it
		// ends where the code joins on a name: a space or "(strategy ").
		if strings.Contains(f.how, "refused") != (len(f.refusals) > 0) {
			t.Errorf("%s: says refused %v but names %d refusals", f.step, strings.Contains(f.how, "refused"), len(f.refusals))
		}
		for _, r := range f.refusals {
			if !strings.Contains(src, `"`+r+`"`) && !(strings.HasSuffix(r, " ") && strings.Contains(src, `"`+r)) {
				t.Errorf("%s: refusal %q is not in rolled_av.go", f.step, r)
			}
		}
		rows = append(rows, f.step)
	}
	for _, s := range rolledAVSteps() {
		if !slices.Contains(rows, s) {
			t.Errorf("avSteps.%s has no row in rolledAVFields (rolled_av.go): say what of its month-t state the rolled snapshot exports, or why it holds none", s)
		}
	}
}

// TestRolledSupport: every product rolls (VB01_4d brought the account
// value products); an unknown product is refused.
func TestRolledSupport(t *testing.T) {
	for _, p := range ProductTypes {
		if err := RolledSupport(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	if err := RolledSupport("nope"); err == nil {
		t.Error("an unknown product rolls")
	}
}

// TestPremiumCreditHeldPaidAtAnniversary: a record's premium_credit_held
// (the credit of policies gone, held to the next anniversary under
// premium_credit_on_exit: next_anniversary, per policy in force) is paid in
// cash at the next anniversary, all of it, and nowhere else: the record
// projected with it pays held × policy_count more cash dividends in that
// month than without, and the same in every other month.
func TestPremiumCreditHeldPaidAtAnniversary(t *testing.T) {
	b := parBasis(t)
	b.Dividends.CreditOnExit = "next_anniversary"
	e := parEngine(t, b)
	mp := cell(t, "PAR_PREM_BIG_M60_M")
	held := mp
	held.Participating.PremiumCreditHeld = 125
	without, with := project(t, e, mp), project(t, e, held)
	first := anniversaries(without)[0]
	if first == 0 {
		t.Fatal("the fixture's first anniversary is in month 1: pick a record whose is later")
	}
	for m := range without.Flows.InForce {
		got := with.Flows.Par.DividendsCash[m] - without.Flows.Par.DividendsCash[m]
		want := 0.0
		if m == first {
			want = 125 * mp.PolicyCount
		}
		if math.Abs(got-want) > 1e-9*math.Max(1, want) {
			t.Errorf("month %d: the held credit adds %v cash, want %v", m+1, got, want)
		}
	}
}

// TestRolledAverageFixedGrowth: a monthly average term on a fixed index,
// rolled part-way through (rolledToDate's average so far), resumes to the
// whole term's return, with and without an average carried from before.
func TestRolledAverageFixedGrowth(t *testing.T) {
	s := &assumptions.PolicyFIAStrategy{FIAStrategy: &assumptions.FIAStrategy{Name: "AVG"}}
	for _, prior := range []*AverageToDate{nil, {Sum: 3.1, Months: 3, Start: 0.98}} {
		base := FixedGrowthReturns{Growth: 0.06, Method: MonthlyAverage, Average: prior}
		whole, err := base.TermReturn(CreditingContext{}, 0, 12, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range []int{1, 5, 11} {
			_, a, refusal := rolledToDate(base, CreditingContext{}, 0, m, 0, nil, s, "")
			if a == nil || refusal != "" {
				t.Fatalf("t=%d: no average so far (%s)", m, refusal)
			}
			rolled := FixedGrowthReturns{Growth: 0.06, Method: MonthlyAverage, Average: a}
			got, err := rolled.TermReturn(CreditingContext{}, 0, 12-m, 1)
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(got-whole) > 1e-12 {
				t.Errorf("prior %v t=%d: resumed %v, whole term %v", prior != nil, m, got, whole)
			}
		}
	}
}
