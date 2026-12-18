package projection

import (
	"strings"
	"testing"
	"time"
)

// A valid one-year term to age 121 must not be refused just because blank
// premium inputs selected the zero-premium default for the whole term.
func TestAuditEndowmentOneYearBlankPremiumDefaults(t *testing.T) {
	layout := parseLayout(t, `name: Endowment blank defaults
file: {type: delimited, delimiter: ",", header: true}
fields:
  id: {column: id}
  sex: {column: sex}
  issue_age: {column: age}
  issue_date: {column: date, date_format: YYYY-MM-DD}
  face: {column: face}
  policy_count: {column: count}
  premium_mode: {column: mode}
  pay_years: {column: years}
  modal_premium: {column: premium}
  coverage_years: {column: cover}
`)
	const header = "id,sex,age,date,face,count,mode,years,premium,cover\n"
	for _, tc := range []struct {
		name, row string
		mode      PremiumMode
		refuse    bool
	}{
		{"two-year-blank-control", "control,M,119,2026-01-30,10000,100,,,,\n", Annual, false},
		{"one-year-single-control", "control,M,120,2026-01-30,10000,100,single,,,\n", Single, false},
		{"one-year-blank", "subject,M,120,2026-01-30,10000,100,,,,\n", Single, false},
		{"one-year-explicit-periodic", "control,M,120,2026-01-30,10000,100,annual,1,,\n", Annual, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader, err := NewInforceReader(strings.NewReader(header+tc.row), layout)
			if err != nil {
				t.Fatal(err)
			}
			if err = reader.SetProduct(ProductEndowment); err != nil {
				t.Fatal(err)
			}
			reader.SetValuationDate(time.Date(2026, time.January, 31, 0, 0, 0, 0, time.UTC))
			mp, err := reader.Next()
			if tc.refuse {
				if err == nil || !strings.Contains(err.Error(), "is one year of premiums") {
					t.Fatalf("explicit one-year periodic premium: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("endowment record with valid or blank inputs was refused: %v", err)
			}
			if mp.ModalPremium != 0 || mp.PremiumMode != tc.mode {
				t.Fatalf("want zero premium in %s mode, got %g in %s mode", tc.mode, mp.ModalPremium, mp.PremiumMode)
			}
		})
	}
}
