package projection

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// constantYRT is yrt with the retention held constant on the NAR.
func constantYRT(t *testing.T, name string, retention float64, nar reinsurance.NARBasis, fee float64) *reinsurance.Treaty {
	y := yrt(t, name, retention, nar, fee)
	y.RetentionBasis = reinsurance.RetentionConstant
	return y
}

// An excess of retention on universal life: under constant the reinsurer
// takes every dollar of NAR above the retention each month, max(0, NAR − R),
// with the per-policy fee charged while something is ceded; under
// proportional the share fixed at the start, (face − R) / face, of the NAR.
func TestExcessOfRetentionUL(t *testing.T) {
	const R = 60000
	mp := ulPoint(24, 8000)
	for _, basis := range []reinsurance.RetentionBasis{reinsurance.RetentionConstant, reinsurance.RetentionProportional} {
		y := yrt(t, "y", R, reinsurance.NARLessAccountValue, 12)
		y.RetentionBasis, y.RetentionBasisSet = basis, true // given: UL's default is constant (its death benefit varies)
		e := treatyEngine(t, ulTestBasis(t, 0.01, 0.05), ProductUL, 120, y)
		r := project(t, e, mp)
		f, c := r.Flows, r.Flows.Ceded[0]
		ceded := 0
		for m := 0; m < 120; m++ {
			if f.InForce[m] == 0 {
				continue
			}
			full := math.Max(0, f.DeathBenefitBOM[m]-f.AccountValueBOM[m]/f.InForce[m])
			want, share, charged := (mp.Face-R)/mp.Face*full, (mp.Face-R)/mp.Face, true
			if basis == reinsurance.RetentionConstant {
				want = math.Max(0, full-R)
				share, charged = want/full, want > 0
			}
			if want > 0 {
				ceded++
			}
			rate := 1.5 * 4 // the test table's ultimate rate × the scalar
			if f.PolicyYear[m] <= 2 {
				rate = 1.5 * float64(f.PolicyYear[m]+1)
			}
			prem := 0.0
			if charged {
				prem = f.InForce[m] * (want*rate/1000 + 12) / 12
			}
			if !near(c.NAR[m], f.InForce[m]*want, 1e-9) || !near(c.DeathBenefits[m], f.Deaths[m]*want, 1e-9) ||
				!near(c.YRTPremiums[m], prem, 1e-9) || !near(c.Share[m], share, 1e-12) {
				t.Fatalf("%s month %d: NAR %v (want %v), premium %v (want %v), share %v (want %v)", basis, m, c.NAR[m], f.InForce[m]*want,
					c.YRTPremiums[m], prem, c.Share[m], share)
			}
		}
		if ceded == 0 {
			t.Fatalf("%s: nothing ceded", basis)
		}
	}
}

// applies_to_retained: a YRT quota share of the NAR the coinsurance leaves
// the cedant. 50% coinsurance and 60% YRT on the retained cede 30% of the
// NAR on YRT, 80% of the mortality in all.
func TestYRTAppliesToRetained(t *testing.T) {
	y := yrt(t, "y", 0, reinsurance.NARDeathBenefit, 0)
	y.ExcessOfRetention, y.QuotaShare, y.AppliesToRetained = nil, assumptions.Flat(0.6), true
	r := project(t, treatyEngine(t, wlBasis(t), ProductWholeLife, 36, y, coinsurance("c", 0.5)), wlPoint())
	f, yc := r.Flows, r.Flows.Ceded[0]
	for m := 0; m < 36; m++ {
		if yc.Share[m] != 0.6*0.5 || !near(yc.NAR[m], f.InForce[m]*0.3*f.DeathBenefit[m], 1e-9) || !near(yc.DeathBenefits[m], 0.3*f.DeathBenefits[m], 1e-9) {
			t.Fatalf("month %d: YRT share %v, NAR %v", m, yc.Share[m], yc.NAR[m])
		}
	}
	if r.Summary.CededShareYRT != 0.3 || r.Summary.CededShareCoins != 0.5 {
		t.Errorf("summary shares: coinsurance %v, YRT %v", r.Summary.CededShareCoins, r.Summary.CededShareYRT)
	}
	// After a coinsurance recapture the retained NAR, and the YRT share of
	// it, is the whole.
	c := coinsurance("c", 0.5)
	c.RecaptureAfterPolicyYear = 2
	r = project(t, treatyEngine(t, wlBasis(t), ProductWholeLife, 36, y, c), wlPoint())
	if s := r.Flows.Ceded[0].Share; s[17] != 0.3 || s[18] != 0.6 {
		t.Errorf("YRT share %v before the coinsurance recapture, %v after", s[17], s[18])
	}
}

// nar_basis death_benefit_less_reserve: the NAR is the death benefit less
// the gross reserve per policy at the start of the month.
func TestNARLessReserve(t *testing.T) {
	y := yrt(t, "y", 50000, reinsurance.NARLessReserve, 0)
	r := project(t, treatyEngine(t, wlBasis(t), ProductWholeLife, 24, y), wlPoint())
	f, c := r.Flows, r.Flows.Ceded[0]
	bom := 100 * wlPoint().PolicyCount // testReserves' opening reserve
	for m := 0; m < 24; m++ {
		nar := 0.75 * (f.DeathBenefit[m] - bom/f.InForce[m]) // (200,000 − 50,000) / 200,000
		if !near(c.NAR[m], f.InForce[m]*nar, 1e-9) {
			t.Fatalf("month %d: NAR %v, want %v", m, c.NAR[m], f.InForce[m]*nar)
		}
		bom = f.Reserves[m]
	}
	// It reads the reserve, so the line needs one.
	if err := CheckTreatyReserves(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{y}}, false); err == nil {
		t.Error("nar_basis death_benefit_less_reserve with no reserves")
	}
}

// A YRT rate table that does not cover a policy's issue age is an error
// naming the treaty, the table and the age, not the nearest rate.
func TestYRTRateOutsideTable(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(selectTestHeader)
	for a := 55; a <= 70; a++ {
		addSelectTestRates(&sb, a, "2", "3", "4")
	}
	tbl, err := assumptions.ReadCOITableCSV("yrt_55_70.csv", strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	y := yrt(t, "y", 100000, reinsurance.NARDeathBenefit, 0)
	y.Rates = assumptions.Flat(reinsurance.YRTRates{Table: tbl, Scalar: 1})
	e := treatyEngine(t, wlBasis(t), ProductWholeLife, 24, y)
	_, err = e.Project(wlPoint()) // issue age 50
	if err == nil {
		t.Fatal("an issue age below the YRT table projects")
	}
	for _, want := range []string{"treaty y", "yrt_55_70.csv", "issue age 50"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
	// Past the table's last attained age (72): its last rate, as the
	// mortality tables do.
	old := wlPoint()
	old.IssueAge, old.DurationMonths = 70, 30 // policy years 3 to 5: attained ages 72 to 74
	f := project(t, e, old).Flows
	for m := 0; m < 24; m++ {
		if want := f.InForce[m] * 0.5 * f.DeathBenefit[m] * 4 / 1000 / 12; !near(f.Ceded[0].YRTPremiums[m], want, 1e-9) {
			t.Fatalf("month %d (attained age %d): YRT premium %v, want the last rate's %v", m, 70+f.PolicyYear[m]-1, f.Ceded[0].YRTPremiums[m], want)
		}
	}
}

// A sex-distinct YRT table (age,male,female) charges each sex its column,
// by attained age.
func TestYRTSexDistinctTable(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("sex,attained_age,rate\n")
	for a := 0; a <= 120; a++ {
		age := strconv.Itoa(a)
		sb.WriteString("M," + age + "," + age + ".5\n")
		sb.WriteString("F," + age + ",0.25\n")
	}
	tbl, err := assumptions.ReadCOITableCSV("yrt_mf.csv", strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	y := yrt(t, "y", 0, reinsurance.NARDeathBenefit, 0)
	y.Rates = assumptions.Flat(reinsurance.YRTRates{Table: tbl, Scalar: 2})
	e := treatyEngine(t, wlBasis(t), ProductWholeLife, 24, y)
	for _, sex := range []assumptions.Sex{assumptions.Male, assumptions.Female} {
		mp := wlPoint()
		mp.Sex = sex
		f := project(t, e, mp).Flows
		for m := 0; m < 24; m++ {
			rate := 0.25
			if sex == assumptions.Male {
				rate = float64(mp.IssueAge+f.PolicyYear[m]-1) + 0.5 // the attained age's
			}
			want := f.InForce[m] * f.DeathBenefit[m] * 2 * rate / 1000 / 12
			if !near(f.Ceded[0].YRTPremiums[m], want, 1e-9) {
				t.Fatalf("%v month %d: YRT premium %v, want %v", sex, m, f.Ceded[0].YRTPremiums[m], want)
			}
		}
	}
}

// Mortality is ceded at most once: 50% coinsurance and a 60% YRT quota share
// of the whole NAR cede 110% of it, an error naming the treaties; with
// applies_to_retained the YRT takes 60% of the retained 50% (TestYRTAppliesToRetained).
func TestMortalityCededAtMostOnce(t *testing.T) {
	y := yrt(t, "y", 0, reinsurance.NARDeathBenefit, 0)
	y.ExcessOfRetention, y.QuotaShare = nil, assumptions.Flat(0.6)
	bandRefused(t, wlBasis(t), ProductWholeLife, []string{"the net amount at risk from 0 up — 110% in total (c 50%, y 60%)", "applies_to_retained: true"}, coinsurance("c", 0.5), y)
	// Per month, behind the load-time check:
	_, err := bandUncheckedEngine(t, wlBasis(t), ProductWholeLife, 36, coinsurance("c", 0.5), y).Project(wlPoint())
	if err == nil {
		t.Fatal("50% coinsurance and 60% YRT project")
	}
	for _, want := range []string{"1.1 of the mortality", "coinsurance c 0.5", "yrt y 0.6", "applies_to_retained"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not say %q", err, want)
		}
	}
	// A constant retention cedes a share of the NAR that moves: it is checked
	// every month, here once the NAR above the retention passes the half the
	// coinsurance leaves.
	k := constantYRT(t, "k", 20000, reinsurance.NARDeathBenefit, 0)
	bandRefused(t, wlBasis(t), ProductWholeLife, []string{"from 20,000 up — 150% in total (c 50%, k 100%)"}, coinsurance("c", 0.5), k)
	if _, err := bandUncheckedEngine(t, wlBasis(t), ProductWholeLife, 36, coinsurance("c", 0.5), k).Project(wlPoint()); err == nil {
		t.Error("50% coinsurance and YRT above a constant retention of 10% of the NAR project")
	}
	k.AppliesToRetained = true
	if _, err := treatyEngine(t, wlBasis(t), ProductWholeLife, 36, coinsurance("c", 0.5), k).Project(wlPoint()); err != nil {
		t.Errorf("on the retained NAR: %v", err)
	}
}
