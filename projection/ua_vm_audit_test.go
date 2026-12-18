//go:build audit

package projection

import (
	"strings"
	"testing"
	"time"
)

func TestAuditUC07DepositYearInForceDates(t *testing.T) {
	f, err := ReadFundByDepositYear(strings.NewReader("id,deposit_year,fund_share\nA,2014,.5\nA,2027,.5\n"), "fund.csv")
	if err != nil {
		t.Fatal(err)
	}
	l := parseLayout(t, "name: fund\nfile: {type: delimited, header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: age}\n  issue_date: {column: date, date_format: YYYY-MM-DD}\n  account_value: {column: av}\n")
	ir, err := NewInforceReader(strings.NewReader("id,sex,age,date,av\nA,M,50,2015-01-01,1000\n"), l)
	if err != nil {
		t.Fatal(err)
	}
	ir.SetValuationDate(time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC))
	if err := ir.SetProduct(ProductFDA); err != nil {
		t.Fatal(err)
	}
	ir.SetFundByDepositYear(f)
	if mp, err := ir.Next(); err == nil {
		for _, s := range mp.AccountValue.FundByDepositYear.SharesOf() {
			if s.Year < 2015 || s.Year > 2025 {
				t.Errorf("positive cohort %v accepted for an issue in 2015 valued in 2025", s)
			}
		}
	}
}
