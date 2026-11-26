package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/reinsurance"
)

// The audit's cases marked "unchanged" in SPEC_R0's acceptance table that no
// test pinned: A6a and A14a (refused), A14b (a proportional pool on UL) and
// A14c (option B timing), on the same auditULPoint fixture as
// reinsurance_audit_test.go.

// refusedAtRun sets the treaties on a UL line, which must pass SetTreaties
// (the audit calls these sets refused; today the refusal is at run time, not
// at load, as of 47a54ac), and returns the error of projecting the audit's
// policy.
func refusedAtRun(t *testing.T, ts ...*reinsurance.Treaty) error {
	t.Helper()
	e, err := NewEngine(ulTestBasis(t, 0.01, 0.05), Config{Product: ProductUL, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(testReserves{})
	if err := e.SetTreaties(&reinsurance.Treaties{Treaties: ts, SourceFile: "test.yaml"}); err != nil {
		t.Fatalf("SetTreaties: %v; the pinned behaviour is that the load accepts the set", err)
	}
	_, err = e.Project(auditULPoint(2.5e6, 3e5, DBLevel))
	if err == nil {
		t.Fatal("the run was not refused")
	}
	return err
}

// A6a: a pool of 60% on a constant retention and 40% on a proportional one,
// both above 1,000,000. The audit calls it refused. SetTreaties accepts it;
// the run is refused in month 1 by layerBasis (reinsurance.go).
func TestAuditMixedRetentionBasis(t *testing.T) {
	a, b := poolMember(t, "a", 0.6, 1e6, 1), poolMember(t, "b", 0.4, 1e6, 1)
	b.RetentionBasis, b.RetentionBasisSet = reinsurance.RetentionProportional, true
	const want = "ul: reinsurance: month 1: YRT treaties a (constant) and b (proportional) hold their retentions on different bases: " +
		"a band of the face at the projection start (proportional) and one of the monthly net amount at risk (constant) can't be compared; " +
		"give them one retention_basis"
	if err := refusedAtRun(t, a, b); err.Error() != want {
		t.Errorf("got\n%s\nwant\n%s", err, want)
	}
}

// A14a: one pool member on the whole NAR and one on the retained share
// (applies_to_retained), without coinsurance. The audit calls it refused.
// SetTreaties accepts it; the run is refused in month 1.
func TestAuditMixedAppliesToRetained(t *testing.T) {
	a, b := poolMember(t, "a", 0.6, 1e6, 1), poolMember(t, "b", 0.4, 1e6, 1)
	b.AppliesToRetained = true
	const want = "ul: reinsurance: month 1: YRT treaties on one policy must all apply to the retained share, or none: " +
		"a on the whole net amount at risk, b on the retained (applies_to_retained)"
	if err := refusedAtRun(t, a, b); err.Error() != want {
		t.Errorf("got\n%s\nwant\n%s", err, want)
	}
}

// A14b: a pool of 60% and 40% on proportional retentions of 500,000 on face
// 2,500,000, account value 100,000 a policy, option A, 240 months. Two
// warnings (one per treaty: the retention is a share of the face fixed at the
// start while the death benefit can differ). The pool cedes the share
// (face − R) / face = 0.8 of the NAR and the company keeps, per policy, 0.2
// of the NAR: 480,000 in month 1, then 0.2 × (the death benefit less the
// account value) rolled by hand (auditRoll). On the audit's mid-month
// contract convention the roll keeps 386,022 in month 121 and 242,855 in
// month 240 (the audit's 386k and 243k); with the contract's steps at the
// monthiversary (USL02_1 Phase 2) the account value is higher and the
// company keeps 386,022 − 143 and 242,855 − 379.
func TestAuditProportionalPoolUL(t *testing.T) {
	a, b := poolMember(t, "a", 0.6, 5e5, 1), poolMember(t, "b", 0.4, 5e5, 1)
	for _, y := range []*reinsurance.Treaty{a, b} {
		y.RetentionBasis, y.RetentionBasisSet = reinsurance.RetentionProportional, true
	}
	e := treatyEngine(t, ulTestBasis(t, 0.01, 0.05), ProductUL, 240, a, b)
	if w := e.TreatyWarnings(false); len(w) != 2 {
		t.Errorf("%d warnings, the audit's 2: %q", len(w), w)
	}
	r := project(t, e, auditULPoint(2.5e6, 1e5, DBLevel))
	f := &r.Flows
	audit, now := auditRoll(t, 2.5e6, 1e5, DBLevel, 240, 0.5), auditRoll(t, 2.5e6, 1e5, DBLevel, 240, 0)
	keptBy := func(h auditRollResult, m int) float64 { return 0.2 * (h.dbStart[m] - h.start[m]) }
	for _, c := range []struct {
		month int
		audit float64
	}{{1, 480000}, {121, 386022}, {240, 242855}} {
		m := c.month - 1
		if got := math.Round(keptBy(audit, m)); got != c.audit {
			t.Errorf("month %d: the hand roll on the audit's convention keeps %v, the audit's %v", c.month, got, c.audit)
		}
		nar := ulNAR(f, m)
		ceded := (f.Ceded[0].NAR[m] + f.Ceded[1].NAR[m]) / f.InForce[m]
		if share := ceded / nar; !near(share, 0.8, 1e-12) {
			t.Errorf("month %d: share ceded %v, want 0.800", c.month, share)
		}
		if kept, want := nar-ceded, keptBy(now, m); !nearRel(kept, want, 1e-9) {
			t.Errorf("month %d: kept %v a policy, the hand roll %v", c.month, kept, want)
		}
	}
}

// A14c: option B (increasing) with a 100% YRT above 0, month 13 (index 12).
// The death benefit is face plus the account value when the death is paid,
// at τ: on the audit's convention (the contract's steps at mid-month, the
// value after them) 2,684,152 per death, with 184,453 per policy at
// month-end (AccountValue[12] over the policies in force at the end of month
// 13), so the risk at death is 2,499,699; the treaty cedes the NAR the death
// benefit carried at the start of the month, 2,500,000 per death (the face).
// With the contract's steps at the monthiversary (USL02_1 Phase 2) the value
// after them is grown half a month to τ and a whole month to the month-end
// (auditRoll): 2,684,283.09 and 184,584.49 (+131 each), the risk at death and
// the ceded death benefit unchanged.
func TestAuditOptionBTiming(t *testing.T) {
	r := project(t, treatyEngine(t, ulTestBasis(t, 0.01, 0.05), ProductUL, 240, poolMember(t, "y", 1, 0, 1)), auditULPoint(2.5e6, 1e5, DBIncreasing))
	f := &r.Flows
	const m = 12
	db := f.DeathBenefits[m] / f.Deaths[m]
	av := f.AccountValue[m] / f.InForce[m+1]
	ceded := f.Ceded[0].DeathBenefits[m] / f.Deaths[m]
	g := math.Pow(1.04, 1.0/12)
	audit, now := auditRoll(t, 2.5e6, 1e5, DBIncreasing, 13, 0.5).at[m], auditRoll(t, 2.5e6, 1e5, DBIncreasing, 13, 0).at[m]
	if math.Round(2.5e6+audit) != 2684152 || math.Round(audit*math.Sqrt(g)) != 184453 {
		t.Errorf("the hand roll on the audit's convention: death benefit %.2f, month-end %.2f; the audit's 2,684,152 and 184,453", 2.5e6+audit, audit*math.Sqrt(g))
	}
	for _, c := range []struct {
		what      string
		got, want float64
	}{
		{"death benefit per death", db, 2.5e6 + now*math.Sqrt(g)},
		{"account value per policy at month-end", av, now * g},
	} {
		if !nearRel(c.got, c.want, 1e-12) {
			t.Errorf("month 13, %s: %.6f, the hand roll %.6f", c.what, c.got, c.want)
		}
	}
	for _, c := range []struct {
		what      string
		got, want float64
	}{
		{"risk at death", db - av, 2499699},
		{"ceded per death", ceded, 2500000},
	} {
		if math.Round(c.got) != c.want {
			t.Errorf("month 13, %s: %.2f, the audit's %.0f", c.what, c.got, c.want)
		}
	}
}
