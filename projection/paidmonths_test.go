package projection

import (
	"slices"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// SPEC_28, SPEC_39: the policy months completed at the projection start
// (DurationMonths) and those that began on or before the valuation date
// (ModelPoint.PaidMonths), counted from the effective issue date (the 1st
// of the issue month; SPEC_42: a record issued on the valuation date is in
// force and snapped too, the valuation date being its last moment). At a month-end valuation, short months and a leap
// day included, the two are equal; at a mid-month one, PaidMonths is one
// more.
func TestValuationPaidMonths(t *testing.T) {
	for _, c := range []struct {
		val, issue string
		dur, paid  int
		projection string
	}{
		{"2026-01-31", "2025-06-15", 8, 8, "snapped to 2025-06-01: policy month 8 begins 2026-02-01"},
		{"2026-01-31", "2026-01-02", 1, 1, "snapped to 2026-01-01, before the valuation date"},
		{"2026-01-31", "2025-12-31", 2, 2, "snapped to 2025-12-01"},
		{"2026-01-31", "2026-01-01", 1, 1, "policy month 1 begins 2026-02-01"},
		{"2026-01-31", "2026-01-31", 1, 1, "issued on the valuation date: in force, snapped to 2026-01-01"},
		{"2026-01-31", "2025-07-01", 7, 7, "policy month 7 begins 2026-02-01"},
		{"2026-02-28", "2025-08-31", 7, 7, "a short month: snapped to 2025-08-01"},
		{"2026-02-28", "2026-02-28", 1, 1, "issued on a short month's last day, the valuation date: snapped to 2026-02-01"},
		{"2026-12-15", "2026-12-15", 0, 1, "issued on a mid-month valuation date: snapped to 2026-12-01"},
		{"2026-01-31", "2026-02-01", 0, 0, "issued after the valuation date: not in force"},
		{"2028-02-29", "2024-02-29", 49, 49, "a leap day: snapped to 2024-02-01"},
		{"2028-02-29", "2027-03-31", 12, 12, "a leap year's February: snapped to 2027-03-01"},
		{"2026-04-30", "2025-08-31", 9, 9, "the term audit's B1: snapped to 2025-08-01"},
		{"2026-04-30", "2026-04-15", 1, 1, "issued in the valuation month: snapped to 2026-04-01"},
		{"2026-06-30", "2026-05-31", 2, 2, "snapped to 2026-05-01"},
		{"2026-06-30", "2016-06-30", 121, 121, "snapped to 2016-06-01"},
		{"2026-12-15", "2015-03-01", 141, 142, "a mid-month valuation: policy month 141 began 2026-12-01"},
		{"2026-12-15", "2026-12-10", 0, 1, "a mid-month valuation, issued in its month"},
	} {
		val, err := yamlx.ParseDate(c.val)
		if err != nil {
			t.Fatal(err)
		}
		issue, err := yamlx.ParseDate(c.issue)
		if err != nil {
			t.Fatal(err)
		}
		if d, p := ValuationDuration(issue, val), ValuationPaidMonths(issue, val); d != c.dur || p != c.paid {
			t.Errorf("valued %s, issued %s (%s): duration %d, paid %d; want %d, %d", c.val, c.issue, c.projection, d, p, c.dur, c.paid)
		}
	}
}

// SPEC_39, the snap: on every shipped line, each record issued on
// 2025-06-15 projects exactly as the same record issued on 2025-06-01 (its
// effective issue date): the same durations and premiums, PVs and opening
// reserve. A record neither date fits is skipped; each line tests some.
func TestIssueDateSnap(t *testing.T) {
	mid, first := time.Date(2025, 6, 15, 0, 0, 0, 0, time.UTC), time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	for _, l := range nbLines {
		t.Run(l.name, func(t *testing.T) {
			b, mps := nbLoad(t, l.basis, l.layout, l.data, l.product)
			e, err := NewEngine(b, Config{Product: l.product, HorizonMonths: 120, ValuationDate: nbValuation})
			if err != nil {
				t.Fatal(err)
			}
			tested := 0
			for _, mp := range mps {
				a, b := mp, mp
				a.IssueDate, b.IssueDate = mid, first
				ra, errA := e.Project(a)
				rb, errB := e.Project(b)
				if (errA == nil) != (errB == nil) {
					t.Fatalf("%s: issued 2025-06-15: %v; issued 2025-06-01: %v", mp.ID, errA, errB)
				}
				if errA != nil {
					continue
				}
				tested++
				if ra.ModelPoint.DurationMonths != 8 || ra.ModelPoint.PaidMonths != 8 || rb.ModelPoint.DurationMonths != 8 || rb.ModelPoint.PaidMonths != 8 {
					t.Fatalf("%s: durations %d, %d, paid %d, %d; want 8 each", mp.ID, ra.ModelPoint.DurationMonths, rb.ModelPoint.DurationMonths, ra.ModelPoint.PaidMonths, rb.ModelPoint.PaidMonths)
				}
				if ra.PV != rb.PV || ra.Summary.OpeningReserve != rb.Summary.OpeningReserve || !slices.Equal(ra.Flows.Premiums, rb.Flows.Premiums) {
					t.Errorf("%s: issued 2025-06-15: PV %+v, reserve %v; issued 2025-06-01: PV %+v, reserve %v", mp.ID, ra.PV, ra.Summary.OpeningReserve, rb.PV, rb.Summary.OpeningReserve)
				}
			}
			if tested == 0 {
				t.Fatalf("no record of %s projects at both issue dates", l.data)
			}
		})
	}
}

// SPEC_28, the term audit's figures, on the term fixture basis: an annual
// 10-pay T10 issued 2025-01-15 projects 8 premiums, not 9 (2026-01-15's was
// paid); a monthly one 107, not 108; one issued 2026-01-15, 9, not 10.
func TestTermPremiumsPaidCount(t *testing.T) {
	b := loadBasisFile(t, "../testdata/liability_assumptions_term.yaml")
	e, err := NewEngine(b, Config{Product: ProductTerm, HorizonMonths: 600, ValuationDate: nbValuation})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id    string
		issue time.Time
		mode  PremiumMode
		prem  float64
		want  int
	}{
		{"D15", time.Date(2025, 1, 15, 0, 0, 0, 0, time.UTC), Annual, 640, 8},
		{"M15", time.Date(2025, 1, 15, 0, 0, 0, 0, time.UTC), Monthly, 60, 107},
		{"N15", time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC), Annual, 640, 9},
	} {
		mp := ModelPoint{ID: c.id, PlanCode: "T10", Sex: assumptions.Male, IssueAge: 55, IssueDate: c.issue, Face: 100000, PolicyCount: 1,
			PremiumMode: c.mode, PayYears: 10, ModalPremium: c.prem, UWClass: assumptions.Standard, Smoker: assumptions.Nonsmoker,
			Traditional: TraditionalTerms{CoverageYears: 10}}
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, p := range r.Flows.Premiums {
			if p > 0 {
				n++
			}
		}
		if n != c.want || r.Flows.Premiums[0] != 0 && c.mode == Annual {
			t.Errorf("%s: %d premiums projected (month 0: %v), want %d", c.id, n, r.Flows.Premiums[0], c.want)
		}
	}
}

// SPEC_28, FDA audit finding 4: a single premium deferred annuity issued
// 2026-12-05 and funded with 100,300 at a 2026-12-31 valuation is in force:
// it loads, opens with its account value and projects no premium. Snapped
// to 2026-12-01 (SPEC_39), it has a month completed at the start. Issued on
// the valuation date (SPEC_42), it is in force too and projects the same.
func TestFundedValuationMonthFDA(t *testing.T) {
	b, _ := nbLoad(t, "liability_assumptions_fda.yaml", "actuarigo_fda.yaml", "modelpoints_fda.csv", ProductFDA)
	val := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	e, err := NewEngine(b, Config{Product: ProductFDA, HorizonMonths: 24, ValuationDate: val})
	if err != nil {
		t.Fatal(err)
	}
	mp := ModelPoint{ID: "DEC5", PlanCode: "SPDA7", Sex: assumptions.Male, IssueAge: 60, IssueDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
		PolicyCount: 1, PremiumMode: Single, PayYears: 1, ModalPremium: 100000, AccountValue: AccountValueTerms{Value: 100300}}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatalf("issued 2026-12-05, funded: %v", err)
	}
	if prem := sum(r.Flows.Premiums); prem != 0 || r.ModelPoint.DurationMonths != 1 || r.ModelPoint.PaidMonths != 1 {
		t.Errorf("issued 2026-12-05: premiums %v, duration %d, paid %d; want 0, 1, 1", prem, r.ModelPoint.DurationMonths, r.ModelPoint.PaidMonths)
	}
	mp.IssueDate = val // in force (SPEC_42): loads with its account value, as issued on the 5th
	r2, err := e.Project(mp)
	if err != nil {
		t.Fatalf("issued on the valuation date with an account value: %v", err)
	}
	if prem := sum(r2.Flows.Premiums); prem != 0 || r2.Flows.AccountValue[0] != r.Flows.AccountValue[0] {
		t.Errorf("issued on the valuation date: premiums %v, month 1 account value %v; want 0, %v", prem, r2.Flows.AccountValue[0], r.Flows.AccountValue[0])
	}
}
