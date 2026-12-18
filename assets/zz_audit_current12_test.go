//go:build audit

package assets

import (
	"fmt"
	"github.com/actuarigo/actuarigo/scenarios"
	"math"
	"strings"
	"testing"
)

func auditCurrent12Floater(t *testing.T, coupon, rate float64) *Config {
	t.Helper()
	d := newPoolDir(t)
	h := "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread\n" + fmt.Sprintf("F,float,1000000,1000000,1000000,%g,4,2028-01-31,3m,0\n", coupon)
	d.write("rates.csv", fmt.Sprintf("scenario,time,3m\n1,0,0.02\n1,3,%g\n1,36,%g\n", rate, rate))
	rates, err := scenarios.LoadInterestRates(d.write("rates.yaml", "file: {path: rates.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors: [{tenor: 3m, column: 3m}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	p := oldSpec(oldPortfolio{Name: "negative_reset", Assumptions: d.write("assets.yaml", "investment_expense: 0\ndefaults: {rate: 0, method: par_decrement}\n"), Holdings: []FileRef{d.holdings("b", RecordBondHoldings, h)}})
	c, err := LoadPool(d.spec(p), LoadOptions{InterestRates: &rates})
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func auditCurrent12RolledBond(t *testing.T, c *Config) (string, *Result) {
	t.Helper()
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 9, OpeningCash: 1000, MarketValues: true, SnapshotMonths: []int{3}})
	if err != nil {
		t.Fatal(err)
	}
	files, err := RolledHoldings(r, 3)
	if err != nil {
		t.Fatal(err)
	}
	name, _, _ := RolledHoldingsFiles(3)
	for _, f := range files {
		if f.Name == name {
			return string(f.Body), r
		}
	}
	t.Fatal("no rolled bond file")
	return "", nil
}
func auditCurrent12Read(body string) error {
	l, err := ParseLayout([]byte(rolledHoldingsLayout), "auditCurrent12 rolled layout")
	if err != nil {
		return err
	}
	_, _, err = ReadBondHoldings(strings.NewReader(body), l, nil)
	return err
}
func TestAuditCurrent12ZeroCurrentCouponRoll(t *testing.T) {
	body, r := auditCurrent12RolledBond(t, auditCurrent12Floater(t, 0, .02))
	h := r.Snapshots[0].Holdings[0]
	t.Logf("accepted initial coupon=0, month3 next coupon=%g, quarterly expected coupon at month6=%g; rolled row=%s", h.PeriodCoupon, r.Coupons[5], strings.TrimSpace(body))
	err := auditCurrent12Read(body)
	t.Logf("reading own rolled holdings: %v", err)
	if err != nil {
		t.Errorf("valid floater's rolled frequency must remain4 despite initial coupon0")
	}
}
func TestAuditCurrent12NegativeResetRoll(t *testing.T) {
	body, r := auditCurrent12RolledBond(t, auditCurrent12Floater(t, .02, -.01))
	h := r.Snapshots[0].Holdings[0]
	t.Logf("accepted rates reset to%g; month6 actual contractual coupon=%g expected=-2500; rolled row=%s", h.PeriodCoupon, r.Coupons[5], strings.TrimSpace(body))
	err := auditCurrent12Read(body)
	t.Logf("reading own rolled holdings: %v", err)
	if err != nil {
		t.Errorf("projectable negative-reset floater cannot reload its own rolled state")
	}
}
func TestAuditCurrent12PositiveResetRollControl(t *testing.T) {
	body, r := auditCurrent12RolledBond(t, auditCurrent12Floater(t, .02, .03))
	err := auditCurrent12Read(body)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("positive reset roll loads; month6coupon=%g expected7500", r.Coupons[5])
	if !near(r.Coupons[5], 7500, 1e-12) {
		t.Fatal("positive reset coupon incorrect")
	}
}

func TestAuditCurrent12MonthlyYieldConvention(t *testing.T) {
	b := Bond{ID: "P", Par: 1000000, BookValue: 1000000, MarketValue: 1000000, CouponRate: .06, Frequency: 2, Maturity: date("2031-01-31")}
	if err := b.calibrate(date("2026-01-31"), zeroCurve{}); err != nil {
		t.Fatal(err)
	}
	model := b.BookYield()
	couponDate := math.Pow(1+.06/2, 2) - 1
	t.Logf("monthly-accrual annual yield=%.12f; coupon-date annual yield=%.12f; difference_bp=%.9f", model, couponDate, (model-couponDate)*10000)
	if !near(model, math.Pow(1+.06/12, 12)-1, 1e-10) {
		t.Fatal("monthly convention changed")
	}
}
