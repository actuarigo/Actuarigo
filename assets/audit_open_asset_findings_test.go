//go:build audit

package assets

import (
	"fmt"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func TestAuditOpenFinding82MortgageLockoutBounds(t *testing.T) {
	for _, tc := range []struct {
		name    string
		month   int
		invalid bool
	}{
		{"valid lockout", 12, false},
		{"before origination", -12, true},
		{"after maturity without extension", 72, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lock := addMonths(poolVal, tc.month).Format("2006-01-02")
			b, err := parseMortgage(ioRow(map[string]string{"lockout_end_date": lock}), func(string) {})
			if err == nil {
				b.HasDefault = true
				b.Mortgage.CPR = assumptions.YearList{0.06}
				err = b.calibrate(poolVal, flatCurve{r: 0.06, tenors: []int{12, 60}})
			}
			if tc.invalid && err != nil && strings.Contains(strings.ToLower(err.Error()), "lockout") {
				t.Logf("invalid lockout rejected: %v", err)
				return
			}
			if err != nil {
				t.Fatalf("unexpected load error: %v", err)
			}
			r := projectOn(t, &b, 0.06)
			prepay := func(month int) float64 {
				if r.Prepayment == nil {
					return 0
				}
				return r.Prepayment[month-1]
			}
			t.Logf("lockout %s, month 1 prepaid %.2f, month 13 prepaid %.2f", lock, prepay(1), prepay(13))
			if tc.invalid {
				t.Errorf("accepted lockout outside loan term: %s", lock)
			} else if prepay(1) != 0 || prepay(13) == 0 {
				t.Fatal("valid lockout did not defer prepayment until month 13")
			}
		})
	}
}

func TestAuditOpenFinding85CMBSLegalFinalCapsProjection(t *testing.T) {
	row := strings.Split(strings.TrimSpace(cmbsTranche("S1", "cmbs", "fixed")), ",")
	row[12] = addMonths(poolVal, 12).Format("2006-01-02")
	c, err := loadCMBS(t, "extension: {trigger: 0, share: 1, months: 6}\n", stepRates(0.05), strings.Join(row, ",")+"\n")
	if err != nil {
		t.Fatal(err)
	}
	r := projectExt(t, c, 24, nil)
	total, after := 0., 0.
	for k, p := range r.Principal {
		total += p
		if k >= 12 {
			after += p
		}
	}
	t.Logf("legal final %s, principal paid %.2f, of which %.2f after legal final (months 15 and 18: %.2f and %.2f)", row[12], total, after, r.Principal[14], r.Principal[17])
	if !near(total, c.Bonds[0].Par, 1e-10) || after != 0 {
		t.Error("the projection should repay the holding and stop principal by its legal final date")
	}
}

func TestAuditOpenFinding89RollExternalPrincipalSplit(t *testing.T) {
	bond := b1(t).Bonds[0]
	ext := fmt.Sprintf("asset_id,par,book_value,market_value,accrued_interest\nX1,1000000,980000,990000,%v\n", bond.AccruedInterest())
	c, err := (filesFixture{external: ext, flows: splitFlows(&bond), flowFields: splitFields}).load(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 12, Strategy: NoTrades{}, MarketValues: true, SnapshotMonths: []int{12}})
	if err != nil {
		t.Fatal(err)
	}
	files, err := RolledHoldings(r, 12)
	if err != nil {
		t.Fatalf("could not export external holding with a principal split: %v", err)
	}
	_, _, cashflows, _ := RolledExternalFiles(12)
	for _, f := range files {
		if f.Name == cashflows {
			rows, err := yamlx.NewCSVReader(strings.NewReader(string(f.Body))).ReadAll()
			if err != nil || len(rows) < 2 {
				t.Fatalf("could not read remaining external cash-flow rows: %v", err)
			}
			target := rows[len(rows)-1]
			want := map[string]float64{
				"scheduled_principal": 600000,
				"prepayment":          300000,
				"month":               float64(bond.MaturityMonth() - 12),
			}
			for j, col := range rows[0] {
				if expected, ok := want[col]; ok {
					got, err := yamlx.ParseFinite(target[j])
					if err != nil || got != expected {
						t.Errorf("rolled column %s = %q, want %g", col, target[j], expected)
					}
					delete(want, col)
				}
			}
			if len(want) != 0 {
				t.Fatalf("roll dropped required cash-flow columns: %v", want)
			}
			return
		}
	}
	t.Fatalf("no rolled external cash-flow file %s", cashflows)
}
