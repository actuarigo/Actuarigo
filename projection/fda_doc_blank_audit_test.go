package projection

import (
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Blank premium inputs must not stop the projection of an existing flexible
// premium contract. An explicitly incompatible premium mode is a separate case.
func TestAuditFDAFlexiblePremiumBlankMode(t *testing.T) {
	layout := parseLayout(t, `name: FDA blank premium mode
file: {type: delimited, delimiter: ",", header: true}
fields:
  id: {column: id}
  issue_age: {column: age}
  issue_date: {column: date, date_format: YYYY-MM-DD}
  policy_count: {column: count}
  premium_mode: {column: mode}
  pay_years: {column: years}
  modal_premium: {column: premium}
  account_value: {column: value}
`)
	const header = "id,age,date,count,mode,years,premium,value\n"
	for _, tc := range []struct {
		name, premiumInputs string
		flexible            bool
		readError, runError string
		years               int
		want                float64
	}{
		{"blank-on-single-control", ",", false, "", "", 1, 0},
		{"monthly-on-flexible-control", "monthly,5", true, "", "", 5, 1200},
		{"blank-on-flexible", ",", true, "", "", 1, 0},
		{"blank-mode-with-two-years", ",2", true, "", "", 1, 0},
		{"blank-years-on-flexible", "monthly,", true, "", "", 1, 0},
		{"explicit-single-on-flexible", "single,1", true, "", "the product is flexible premium", 1, 0},
		{"explicit-single-with-two-years", "single,2", true, "single premium requires pay_years = 1", "", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			basis := fdaTestBasis(t, 0, 0, 0.03, nil, assumptions.AVMinimumCashValue{})
			if tc.flexible {
				basis.AccountValue.PremiumType = assumptions.FlexiblePremium
			}
			data := header + "contract,60,2025-01-01,1," + tc.premiumInputs + ",100,1000\n"
			reader, err := NewInforceReader(strings.NewReader(data), layout)
			if err != nil {
				t.Fatal(err)
			}
			if err := reader.SetProduct(ProductFDA); err != nil {
				t.Fatal(err)
			}
			reader.SetBasis(basis)
			valuation := time.Date(2026, time.January, 31, 0, 0, 0, 0, time.UTC)
			reader.SetValuationDate(valuation)
			record, err := reader.Next()
			if tc.readError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.readError) {
					t.Fatalf("reader error = %v, want %q", err, tc.readError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if record.PayYears != tc.years {
				t.Fatalf("paying years = %d, want %d", record.PayYears, tc.years)
			}
			if strings.HasPrefix(tc.premiumInputs, ",") && record.PremiumMode != Single {
				t.Fatalf("blank mode = %q, want single", record.PremiumMode)
			}
			result, err := Project(record, basis, Config{Product: ProductFDA, HorizonMonths: 12, ValuationDate: valuation})
			if tc.runError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.runError) {
					t.Fatalf("projection error = %v, want %q", err, tc.runError)
				}
				return
			}
			if err != nil {
				t.Fatalf("existing fixed deferred annuity with valid or blank premium inputs was refused: %v", err)
			}
			// The declared monthly five-year pattern pays 12 × 100 in year two.
			// Blank mode pays only at issue. Blank paying years ends after year one.
			var premiums float64
			for _, premium := range result.Flows.Premiums {
				premiums += premium
			}
			if premiums != tc.want {
				t.Fatalf("total premiums = %g, want %g (%v)", premiums, tc.want, result.Flows.Premiums)
			}
		})
	}
}
