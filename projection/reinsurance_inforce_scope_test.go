package projection

import (
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/reinsurance"
)

// CedesInforce, the records a close counts as a treaty's (IFRS 17's
// reinsurance held), is the projection's own rule (ACT-269): over treaty
// dates before, on and after the valuation date, month-end and mid-month
// valuations and each applies_to, a record is one the treaty cedes exactly
// when the projection valued then gives it a share in some month. With a
// dated effective the answer is the same at every valuation date (the
// owner's rule of 2026-12-22: by issue date, nothing backdated). A record
// with no issue date is taken as the projection takes it.
func TestCedesInforceMatchesProjection(t *testing.T) {
	const n = 24
	first := map[string]bool{} // a dated treaty's answer at the first valuation
	for _, val := range []time.Time{date(2026, 4, 30), date(2026, 4, 15), date(2026, 5, 31)} {
		effectives := map[string]*reinsurance.Effective{"none": nil, "valuation_date": {ValuationDate: true}}
		for _, d := range []time.Time{date(2025, 12, 31), date(2026, 3, 1), date(2026, 3, 15), date(2026, 3, 31), date(2026, 4, 1), date(2026, 4, 15), date(2026, 4, 30), date(2026, 5, 1), date(2026, 6, 20)} {
			effectives[d.Format(time.DateOnly)] = &reinsurance.Effective{Date: d}
		}
		for name, eff := range effectives {
			for _, scope := range []reinsurance.Scope{reinsurance.ScopeAll, reinsurance.ScopeInforceOnly, reinsurance.ScopeNewBusinessOnly} {
				tr := coinsurance("c", 0.5, 0.2)
				tr.Effective, tr.AppliesTo = eff, scope
				e := scopeEngine(t, val, n, true, tr)
				cedes := CedesInforce(tr, val)
				for _, issued := range []time.Time{date(2025, 11, 1), date(2026, 2, 28), date(2026, 3, 10), date(2026, 3, 20), date(2026, 4, 1), date(2026, 4, 15)} {
					mp := wlPoint()
					mp.IssueDate, mp.DurationMonths = issued, 0
					share := false
					for _, s := range project(t, e, mp).Flows.Ceded[0].Share {
						share = share || s != 0
					}
					if got := cedes(&mp); got != share {
						t.Errorf("valued %s, effective %s, %s, issued %s: counted %v, ceded by the projection %v",
							val.Format(time.DateOnly), name, scope, issued.Format(time.DateOnly), got, share)
					}
					if eff != nil && !eff.ValuationDate {
						k := name + " " + string(scope) + " " + issued.Format(time.DateOnly)
						if was, ok := first[k]; ok && was != cedes(&mp) {
							t.Errorf("effective %s: covered %v at one valuation date and %v at %s", k, was, !was, val.Format(time.DateOnly))
						}
						first[k] = cedes(&mp)
					}
				}
				for _, dur := range []int{0, 1, 2, 6} {
					mp := wlPoint()
					mp.DurationMonths = dur
					share := false
					for _, s := range project(t, e, mp).Flows.Ceded[0].Share {
						share = share || s != 0
					}
					if got := cedes(&mp); got != share {
						t.Errorf("valued %s, effective %s, %s, no issue date, %d months: counted %v, ceded by the projection %v",
							val.Format(time.DateOnly), name, scope, dur, got, share)
					}
				}
			}
		}
	}
}

// The scope by date (ACT-269): under a treaty effective March 15, 2026, a
// policy issued earlier in March is existing business and one issued on the
// day or later is new business; applies_to_treaty_field still limits either
// scope.
func TestCedesInforceDatedScope(t *testing.T) {
	val := date(2026, 4, 30)
	for _, tc := range []struct {
		scope reinsurance.Scope
		want  [5]bool
	}{
		{reinsurance.ScopeAll, [5]bool{true, true, true, true, true}},
		{reinsurance.ScopeInforceOnly, [5]bool{true, true, false, false, false}},
		{reinsurance.ScopeNewBusinessOnly, [5]bool{false, false, true, true, true}},
	} {
		tr := withDates(coinsurance("c", 0.5), date(2026, 3, 15), time.Time{})
		tr.AppliesTo = tc.scope
		for i, issued := range []time.Time{date(2025, 11, 1), date(2026, 3, 8), date(2026, 3, 15), date(2026, 3, 25), date(2026, 4, 1)} {
			mp := wlPoint()
			mp.IssueDate = issued
			if got := CedesInforce(tr, val)(&mp); got != tc.want[i] {
				t.Errorf("%s, issued %s: %v, want %v", tc.scope, issued.Format(time.DateOnly), got, tc.want[i])
			}
			named := *tr
			named.AppliesToTreatyField = true
			if CedesInforce(&named, val)(&mp) {
				t.Errorf("%s, issued %s: a record not naming the treaty is counted", tc.scope, issued.Format(time.DateOnly))
			}
			mp.Treaty = "c"
			if got := CedesInforce(&named, val)(&mp); got != tc.want[i] {
				t.Errorf("%s, issued %s, naming the treaty: %v, want %v", tc.scope, issued.Format(time.DateOnly), got, tc.want[i])
			}
		}
	}
}
