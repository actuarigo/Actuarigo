package projection

import (
	"math"
	"strings"
	"testing"
)

// A life annuity with a guaranteed lump sum at month 24 and a life-contingent
// one at month 36: the guaranteed one is paid to every contract (an
// annuitant who dies before it moves to the certain-only group, which ends
// with it), the life-contingent one to the living only (USL01_4a).
func TestAnnuityLumpSums(t *testing.T) {
	const q = 0.05
	mp := spia(AnnuityLife, 0, 0)
	mp.Annuity.Frequency = Annual
	ls, err := ParseLumpSums("36:5000:life; 24:20000")
	if err != nil {
		t.Fatal(err)
	}
	mp.Annuity.LumpSums = ls
	r, err := Project(mp, annuityBasis(t, q), Config{Product: ProductSPIA, HorizonMonths: 60})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	qm := 1 - math.Pow(1-q, 1.0/12)
	for m := 0; m < 60; m++ {
		alive := 10 * math.Pow(1-qm, float64(m))
		want := 0.0
		if m > 0 && m%12 == 0 {
			want = alive * 1000
		}
		switch m {
		case 24:
			want += 10 * 20000 // every contract, alive or not
		case 36:
			want += alive * 5000
		}
		if !near(f.AnnuityPayments[m], want, 1e-9) {
			t.Fatalf("month %d: paid %v, want %v", m, f.AnnuityPayments[m], want)
		}
		if m <= 24 && !near(f.InForce[m]+f.CertainInForce[m], 10, 1e-9) {
			t.Fatalf("month %d: %v alive + %v certain-only, want 10", m, f.InForce[m], f.CertainInForce[m])
		}
		if m > 24 && f.CertainInForce[m] != 0 {
			t.Fatalf("month %d: certain-only group after the last guaranteed lump sum", m)
		}
	}
	if !near(f.Expiries[24], 10*(1-math.Pow(1-qm, 24)), 1e-9) {
		t.Fatalf("expiries at month 24: %v", f.Expiries[24])
	}

	// The same record without lump sums pays only the annuity.
	mp.Annuity.LumpSums = nil
	r0, err := Project(mp, annuityBasis(t, q), Config{Product: ProductSPIA, HorizonMonths: 60})
	if err != nil {
		t.Fatal(err)
	}
	if !near(r0.Flows.AnnuityPayments[24], 10*math.Pow(1-qm, 24)*1000, 1e-9) || r0.Flows.CertainInForce[10] != 0 {
		t.Fatalf("without lump sums: month 24 paid %v", r0.Flows.AnnuityPayments[24])
	}
}

// A certain annuity whose guaranteed lump sum falls after its last payment
// stays in force to the lump sum (Appendix A P16 case B's shape).
func TestAnnuityLumpAfterLastPayment(t *testing.T) {
	mp := spia(AnnuityCertain, 5, 0)
	mp.Annuity.Frequency = Annual
	ls, err := ParseLumpSums("540:200000")
	if err != nil {
		t.Fatal(err)
	}
	mp.Annuity.LumpSums = ls
	r, err := Project(mp, annuityBasis(t, 0.05), Config{Product: ProductSPIA, HorizonMonths: 600})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	if f.AnnuityPayments[60] != 10*1000 || f.AnnuityPayments[72] != 0 || f.AnnuityPayments[540] != 10*200000 {
		t.Fatalf("paid %v at 60, %v at 72, %v at 540", f.AnnuityPayments[60], f.AnnuityPayments[72], f.AnnuityPayments[540])
	}
	if f.InForce[540] != 10 || f.Expiries[540] != 10 || f.InForce[541] != 0 {
		t.Fatalf("in force %v at 540, expiries %v, after %v", f.InForce[540], f.Expiries[540], f.InForce[541])
	}
}

func TestParseLumpSums(t *testing.T) {
	ls, err := ParseLumpSums("120:40000;60:40000:LIFE;")
	if err != nil {
		t.Fatal(err)
	}
	if got := ls.Sums; len(got) != 2 || got[0] != (LumpSum{60, 40000, true}) || got[1] != (LumpSum{120, 40000, false}) {
		t.Fatalf("parsed %+v", got)
	}
	for _, bad := range []struct{ in, want string }{
		{"60", "policy month:amount"},
		{"-1:5", "whole number"},
		{"60:abc", "not a"},
		{"60:NaN", "finite"},
		{"60:0", "above 0"},
		{"60:5:sometimes", "not life or certain"},
		{"60:5;60:6", "given twice"},
		{";", "no lump sum"},
		{"99999999:5", "over the limit"},
	} {
		if _, err := ParseLumpSums(bad.in); err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("%q: error %v, want %q", bad.in, err, bad.want)
		}
	}
	// Refused with a joint life, a refund, a deferral death benefit, and a
	// life lump sum on a certain annuity.
	for name, set := range map[string]func(*ModelPoint){
		"joint":   func(mp *ModelPoint) { mp.Annuity.Joint, mp.Annuity.JointIssueAge, mp.Annuity.SurvivorPct = true, 60, 1 },
		"refund":  func(mp *ModelPoint) { mp.Annuity.Refund = RefundCash },
		"rop":     func(mp *ModelPoint) { mp.Annuity.DeferralDeathBenefit = DeferralReturnOfPremium },
		"certain": func(mp *ModelPoint) { mp.Annuity.Form, mp.Annuity.CertainYears = AnnuityCertain, 10 },
	} {
		mp := spia(AnnuityLife, 0, 0)
		mp.Annuity.LumpSums = &LumpSchedule{Sums: []LumpSum{{60, 1000, true}}}
		set(&mp)
		if err := mp.validateAnnuity(); err == nil || !strings.Contains(err.Error(), "lump") {
			t.Errorf("%s: %v, want a lump sum refusal", name, err)
		}
	}
}
