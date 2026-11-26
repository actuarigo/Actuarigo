package projection

import (
	"io"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

// SPEC_42 (replacing SPEC_8 A3 as SPEC_28 revised it): the valuation date
// is its last moment, so an account value record issued on it is in force:
// snapped to the 1st of its month, its first premium paid, it loads with
// its values and projects no premium, as one issued earlier in the month.
// A reported case (a 100k single premium FIA over three strategies,
// valued 2026-01-31) loads and projects to a 100k account value in month
// 1 whatever its issue day in January. The new sale check (an opening
// account value with a premium due in the first month) applies to a new
// issue only.
func TestNewSaleWithAccountValue(t *testing.T) {
	valuation := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	const want = "a new sale (a new issue, or an undated record at duration 0), so its first premium is paid in its first month and its opening account value must be 0"
	read := func(issue, values string) (ModelPoint, error) {
		t.Helper()
		data := fiaHeader + "CASE,FIA7,M,60," + issue + ",1,single,1,100000,,,,FIX|CAP|TRIG," + values + ",,,x,\n"
		ir, err := NewInforceReader(strings.NewReader(data), fiaLayout(t))
		if err != nil {
			t.Fatal(err)
		}
		if err := ir.SetProduct(ProductFIA); err != nil {
			t.Fatal(err)
		}
		ir.SetValuationDate(valuation)
		mp, err := ir.Next()
		if err == nil {
			if _, eof := ir.Next(); eof != io.EOF {
				t.Fatalf("second record: %v", eof)
			}
		}
		return mp, err
	}
	b := fiaTestBasis(t, 0, 0, fixedStrategy("FIX", 0), specifiedStrategy("CAP", 12, 0.08), specifiedStrategy("TRIG", 12, 0.05))
	e, err := NewEngine(b, Config{Product: ProductFIA, HorizonMonths: 24, ValuationDate: valuation})
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range []string{"2026-01-31", "2026-01-02", "2026-01-15", "2025-12-31"} {
		mp, err := read(issue, "10000|40000|50000")
		if err != nil {
			t.Errorf("issued %s, values loaded: %v", issue, err)
			continue
		}
		r, err := e.Project(mp)
		if err != nil {
			t.Errorf("issued %s: %v", issue, err)
			continue
		}
		if prem := sum(r.Flows.Premiums); prem != 0 || math.Abs(r.Flows.AccountValue[0]-100000) >= 0.005 {
			t.Errorf("issued %s, funded: premiums %v, month 1 account value %v; want 0 and 100000", issue, prem, r.Flows.AccountValue[0])
		}
	}

	// A new issue (new business) opening with values is refused; with
	// values of 0 its premium is credited in its issue month.
	mp, err := read("2026-01-31", "10000|40000|50000")
	if err != nil {
		t.Fatal(err)
	}
	e.SetAllowFutureIssue(true)
	mp.IssueDate = time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	if _, err := e.Project(mp); err == nil || !strings.Contains(err.Error(), "CASE: "+want) {
		t.Errorf("new issue, values loaded: %v", err)
	}
	mp.AccountValue.Value = 0
	mp.FIA.Values = []float64{0, 0, 0}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	if !r.ModelPoint.NewIssue || math.Abs(r.Flows.Premiums[0]-100000) >= 0.005 || math.Abs(r.Flows.AccountValue[0]-100000) >= 0.005 {
		t.Errorf("new issue: month 1 premium %v, account value %v; want 100000 and 100000", r.Flows.Premiums[0], r.Flows.AccountValue[0])
	}

	// The spec's UL case: issued and valued 2026-01-31, account value
	// 1,000, annual premium 4,000: in force, one month paid, no premium in
	// month 1, the next at the 2027-01-01 anniversary (month 12), as the
	// same record issued 2026-01-01.
	ul := ulPoint(0, 1000)
	ul.ModalPremium = 4000
	ul.DurationMonths = 0
	ul.IssueDate = valuation
	eu, err := NewEngine(ulTestBasis(t, 0.002, 0.03), Config{Product: ProductUL, HorizonMonths: 24, ValuationDate: valuation})
	if err != nil {
		t.Fatal(err)
	}
	got, err := eu.Project(ul)
	if err != nil {
		t.Fatal(err)
	}
	first := ul
	first.IssueDate = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ref, err := eu.Project(first)
	if err != nil {
		t.Fatal(err)
	}
	if got.ModelPoint.PaidMonths != 1 || got.ModelPoint.DurationMonths != 1 || got.Flows.Premiums[0] != 0 || got.Flows.Premiums[11] <= 0 ||
		sum(got.Flows.Premiums[:11]) != 0 {
		t.Errorf("UL issued on the valuation date: paid %d, duration %d, premiums %v; want 1, 1, the first in month 12",
			got.ModelPoint.PaidMonths, got.ModelPoint.DurationMonths, got.Flows.Premiums[:13])
	}
	if d := bitDiff(reflect.ValueOf(got.Flows), reflect.ValueOf(ref.Flows), "CashFlows"); d != "" {
		t.Errorf("UL issued 2026-01-31 and 2026-01-01 differ: %s", d)
	}
}
