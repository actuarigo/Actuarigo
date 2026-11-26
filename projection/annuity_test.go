package projection

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

func spia(form AnnuityForm, certain, temporary int) ModelPoint {
	return ModelPoint{ID: "a", IssueAge: 65, PolicyCount: 10, PremiumMode: Single, PayYears: 1, ModalPremium: 100000, Annuity: AnnuityTerms{Form: form, Payment: 1000, Frequency: Monthly, CertainYears: certain, TemporaryYears: temporary}}
}

func annuityBasis(t *testing.T, q float64) *assumptions.Basis {
	b := basisWith(flatTable(t, q))
	b.DiscountRate = 0.05
	return b
}

// A certain annuity pays every contract for the certain period, with no
// mortality at all, then expires. An annuity immediate's payments fall due on
// the 1st of policy months 1..120 and are paid at τ = 0.5 of their month:
// PV = n × P × Σ v^((j−0.5)/12), j = 1..N.
func TestCertainAnnuity(t *testing.T) {
	mp := spia(AnnuityCertain, 10, 0)
	mp.DurationMonths = 24 // 97 payments left, in policy months 24..120
	r, err := Project(mp, annuityBasis(t, 0.05), Config{Product: ProductSPIA, HorizonMonths: 200})
	if err != nil {
		t.Fatal(err)
	}
	v := math.Pow(1.05, -1.0/12)
	want := 10 * 1000 * math.Sqrt(v) * (1 - math.Pow(v, 97)) / (1 - v)
	if !near(r.PV.AnnuityPayments, want, 1e-6) {
		t.Fatalf("PV %v, want %v", r.PV.AnnuityPayments, want)
	}
	f := r.Flows
	for m := 0; m < 200; m++ {
		if f.Deaths[m] != 0 || f.QxAnnual[m] != 0 || f.QxMonthly[m] != 0 {
			t.Fatalf("month %d: mortality applied to a certain annuity (q %v, deaths %v)", m, f.QxAnnual[m], f.Deaths[m])
		}
		if m < 97 && f.AnnuityPayments[m] != 10000 {
			t.Fatalf("month %d: paid %v, want 10000", m, f.AnnuityPayments[m])
		}
		if m >= 97 && (f.AnnuityPayments[m] != 0 || f.InForce[m] != 0) {
			t.Fatalf("month %d: still paying after the certain period", m)
		}
	}
	if f.Expiries[96] != 10 || r.EndInForce != 0 {
		t.Fatalf("expiries %v at the end of the certain period, end in force %v", f.Expiries[96], r.EndInForce)
	}
	if r.PV.Premiums != 0 || r.PV.DeathBenefits != 0 || r.PV.Surrenders != 0 {
		t.Fatalf("unexpected PVs %+v", r.PV)
	}
}

// Certain then temporary: every contract is paid through the certain period,
// whether or not the annuitant lives, and survivors only after it. The
// payments of an annuity immediate fall in policy months 1..120, each paid to
// the contracts in force at its month's start. Mortality runs through the
// certain period (it sets who survives it) and stops at the last payment.
func TestCertainThenTemporaryAnnuity(t *testing.T) {
	const q = 0.05
	mp := spia(AnnuityCertainTemporary, 5, 5)
	r, err := Project(mp, annuityBasis(t, q), Config{Product: ProductSPIA, HorizonMonths: 150})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	qm := 1 - math.Pow(1-q, 1.0/12)
	v := math.Pow(1.05, -1.0/12)
	pv := 0.0
	for m := 0; m < 150; m++ {
		alive := 10 * math.Pow(1-qm, float64(m)) // at the start of month m
		var want float64
		switch {
		case m == 0:
		case m <= 60:
			want = 10 * 1000
		case m <= 120:
			want = alive * 1000
		}
		if !near(f.AnnuityPayments[m], want, 1e-9) {
			t.Fatalf("month %d: paid %v, want %v", m, f.AnnuityPayments[m], want)
		}
		pv += want * math.Pow(v, float64(m)+0.5) // paid at τ = 0.5
		if (m < 120) != (f.QxMonthly[m] > 0) {
			t.Fatalf("month %d: monthly q %v; mortality should apply only before the last payment", m, f.QxMonthly[m])
		}
		// Contracts whose annuitant died in the certain period stay in force to its end.
		if m <= 60 && !near(f.InForce[m]+f.CertainInForce[m], 10, 1e-9) {
			t.Fatalf("month %d: %v alive + %v certain-only, want 10 contracts", m, f.InForce[m], f.CertainInForce[m])
		}
	}
	if !near(r.PV.AnnuityPayments, pv, 1e-6) {
		t.Fatalf("PV %v, want %v", r.PV.AnnuityPayments, pv)
	}
	dead := 10 * (1 - math.Pow(1-qm, 60)) // died in months 0..59: one dying in month 60 had its last certain payment at its start
	if !near(f.Expiries[60], dead, 1e-9) || !near(f.Expiries[120], 10*math.Pow(1-qm, 120), 1e-9) {
		t.Fatalf("expiries %v at the end of the certain period (want %v) and %v at the end of payments", f.Expiries[60], dead, f.Expiries[120])
	}
	if f.InForce[121] != 0 || f.CertainInForce[61] != 0 || r.EndInForce != 0 {
		t.Fatalf("contracts left after payments ended")
	}
	// The single premium is received at issue.
	if f.Premiums[0] != 10*100000 || !f.PremiumDue[0] {
		t.Fatalf("premium at issue %v", f.Premiums[0])
	}
}

// A life annuity pays survivors only, from the first payment, and runs off
// by deaths. An annuity immediate's quarterly payments fall due on the 1st of
// policy months 3, 6, ..., paid to the contracts in force then.
func TestLifeAnnuity(t *testing.T) {
	const q = 0.05
	mp := spia(AnnuityLife, 0, 0)
	mp.Annuity.Frequency = Quarterly
	r, err := Project(mp, annuityBasis(t, q), Config{Product: ProductSPIA, HorizonMonths: 36})
	if err != nil {
		t.Fatal(err)
	}
	qm := 1 - math.Pow(1-q, 1.0/12)
	for m := 0; m < 36; m++ {
		want := 0.0
		if m > 0 && m%3 == 0 {
			want = 10 * math.Pow(1-qm, float64(m)) * 1000
		}
		if !near(r.Flows.AnnuityPayments[m], want, 1e-9) || r.Flows.AnnuityDue[m] != (want > 0) {
			t.Fatalf("month %d: paid %v, want %v", m, r.Flows.AnnuityPayments[m], want)
		}
		if r.Flows.CertainInForce[m] != 0 || r.Flows.Expiries[m] != 0 {
			t.Fatalf("month %d: a life annuity has no certain-only contracts or expiries", m)
		}
	}
	if !near(r.EndInForce, 10*math.Pow(1-q, 3), 1e-9) {
		t.Fatalf("end in force %v", r.EndInForce)
	}
}

// The shipped basis: 2012 IAM Period × G2 from 2012, scalar 1, additive 0.
func TestIAR2012Basis(t *testing.T) {
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_spia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if b.DiscountRate != 0.05 {
		t.Fatalf("discount rate %v", b.DiscountRate)
	}
	mp := spia(AnnuityLife, 0, 0)
	mp.IssueDate = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r, err := Project(mp, b, Config{Product: ProductSPIA, HorizonMonths: 24, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	// Male 65 in 2026: 0.008106 (2012 IAM Period) × (1 − 0.015)^14 (G2).
	if want := 0.008106 * math.Pow(1-0.015, 14); !near(r.Flows.QxAnnual[0], want, 1e-12) {
		t.Fatalf("q at 65 in 2026 = %v, want %v", r.Flows.QxAnnual[0], want)
	}
	// January 2027 is both a new calendar year and policy year 2 (age 66).
	if want := 0.008548 * math.Pow(1-0.015, 15); !near(r.Flows.QxAnnual[11], want, 1e-12) {
		t.Fatalf("q at 66 in 2027 = %v, want %v", r.Flows.QxAnnual[11], want)
	}
}

func TestAnnuityValidation(t *testing.T) {
	cases := map[string]struct {
		mp      ModelPoint
		wantErr string
	}{
		"certain without years": {spia(AnnuityCertain, 0, 0), "certain_years"},
		"certain with temp":     {spia(AnnuityCertain, 10, 5), "temporary_years"},
		"temporary without":     {spia(AnnuityCertainTemporary, 10, 0), "temporary_years"},
		"life with temp":        {spia(AnnuityLife, 10, 5), "a life annuity takes no temporary_years"},
		"life, negative":        {spia(AnnuityLife, -1, 0), "a life annuity takes no temporary_years, and its certain_years (a period certain) cannot be negative"},
		"death benefit":         {func() ModelPoint { m := spia(AnnuityLife, 0, 0); m.Face = 1000; return m }(), "product spia does not take face"},
		"no frequency":          {func() ModelPoint { m := spia(AnnuityLife, 0, 0); m.Annuity.Frequency = ""; return m }(), "annuity_frequency"},
		"no payment":            {func() ModelPoint { m := spia(AnnuityLife, 0, 0); m.Annuity.Payment = 0; return m }(), "annuity_payment"},
		"coverage":              {func() ModelPoint { m := spia(AnnuityLife, 0, 0); m.Traditional.CoverageYears = 10; return m }(), "product spia does not take coverage_years"},
		"no form":               {func() ModelPoint { m := spia(AnnuityLife, 0, 0); m.Annuity.Form = ""; return m }(), "product spia needs annuity_form"},
		"periodic premium": {func() ModelPoint {
			m := spia(AnnuityLife, 0, 0)
			m.PremiumMode, m.PayYears = Annual, 5
			return m
		}(), "single premium"},
	}
	for name, c := range cases {
		if err := checkRecord(c.mp, ProductSPIA); err == nil || !strings.Contains(err.Error(), c.wantErr) {
			t.Errorf("%s: err = %v, want mention of %q", name, err, c.wantErr)
		}
	}
	life := ModelPoint{ID: "a", IssueAge: 50, Face: 1000, PolicyCount: 1, Annuity: AnnuityTerms{CertainYears: 10}}
	if err := checkRecord(life, ProductWholeLife); err == nil || !strings.Contains(err.Error(), "product whole_life does not take certain_years") {
		t.Errorf("annuity fields on life insurance: err = %v", err)
	}
	for _, mp := range []ModelPoint{spia(AnnuityCertain, 10, 0), spia(AnnuityCertainTemporary, 10, 10), spia(AnnuityLife, 0, 0), spia(AnnuityLife, 10, 0)} {
		if err := checkRecord(mp, ProductSPIA); err != nil {
			t.Errorf("%s rejected: %v", mp.Annuity.Form, err)
		}
	}
	mp := spia(AnnuityCertain, 5, 0)
	mp.DurationMonths = 61 // the last payment was in policy month 60
	if _, err := Project(mp, annuityBasis(t, 0.01), Config{Product: ProductSPIA, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), "payments ended") {
		t.Fatalf("err = %v, want payments ended", err)
	}
}

func TestSPIAFileRead(t *testing.T) {
	mps := readFile(t, ProductSPIA, "../testdata/inforce/actuarigo_spia.yaml", "../testdata/modelpoints_spia.csv")
	if len(mps) != 26 {
		t.Fatalf("%d model points", len(mps))
	}
	ct := mps[2]
	if ct.Annuity.Form != AnnuityCertainTemporary || ct.Annuity.CertainYears != 10 || ct.Annuity.TemporaryYears != 10 || ct.Annuity.Frequency != Monthly ||
		ct.Annuity.Payment != 800 || ct.Face != 0 || ct.PremiumMode != Single || ct.ModalPremium != 111000 {
		t.Fatalf("certain_temporary record %+v", ct)
	}
	if l := mps[4]; l.Annuity.Form != AnnuityLife || l.Annuity.CertainYears != 0 {
		t.Fatalf("life record %+v", l)
	}
	// The options: blank fields take their defaults, rop_interest goes with
	// the annuity's terms.
	byID := map[string]ModelPoint{}
	for _, mp := range mps {
		byID[mp.ID] = mp
	}
	if a := byID["SPJ100_M65_F62_M"].Annuity; !a.Joint || a.JointSex != assumptions.Female || a.JointIssueAge != 62 || a.SurvivorPct != 1 ||
		a.ReduceOn != ReduceOnAnyDeath || a.Status != StatusAllAlive {
		t.Fatalf("joint record %+v", a)
	}
	if a := byID["SPCON_M66_F60_M"].Annuity; a.ReduceOn != ReduceOnPrimaryDeath || a.SurvivorPct != 0.5 {
		t.Fatalf("contingent record %+v", a)
	}
	if mp := byID["SPDIA_M55_M"]; !mp.Annuity.FirstPaymentDate.Equal(date(2036, 1, 1)) || // 2036-01-15, snapped mp.Annuity.DeferralDeathBenefit != DeferralReturnOfPremium ||
		mp.Annuity.ROPInterest != 0.03 || mp.Traditional.ROPInterest != 0 {
		t.Fatalf("deferred income annuity %+v", mp)
	}
	if a := byID["SPCOLAS_M68_A"].Annuity; a.COLARate != 0.025 || a.COLAType != COLASimple || byID["SPCOLAC_F65_M"].Annuity.COLAType != COLACompound {
		t.Fatalf("COLA record %+v", a)
	}
	if a, b := byID["SPDEC_M70_M"].Annuity, byID["SPADV_F65_Q"].Annuity; a.Status != StatusDeceased || b.Timing != PaymentDue ||
		byID["SPIR_M72_M"].Annuity.Refund != RefundInstallment || byID["SPTMP_F75_M"].Annuity.Form != AnnuityTemporary {
		t.Fatalf("status, timing, refund or form %+v %+v", a, b)
	}
	// Life insurance files are unaffected: no annuity fields.
	for _, mp := range readFile(t, ProductTerm, "../testdata/inforce/actuarigo_standard.yaml", "../testdata/modelpoints_term.csv") {
		if mp.Annuity.Form != "" {
			t.Fatalf("%s read as an annuity", mp.ID)
		}
	}
}
