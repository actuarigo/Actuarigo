package projection

import (
	"strings"
	"testing"
)

// A certain or temporary term too long to be a payment count is refused,
// naming the field, before it can wrap to a shorter guarantee (finding
// groups 145 and 174): 1537228672809129306 years × 12 wraps to 56 months
// on a 64-bit build. The life form with a period certain was the one no
// test covered (D12).
func TestAnnuityTermsOverLimitRefused(t *testing.T) {
	const wraps = 1537228672809129306
	cases := []struct {
		name          string
		form          AnnuityForm
		certain, temp int
		field         string
	}{
		{"life with a period certain", AnnuityLife, wraps, 0, "certain_years"},
		{"certain only", AnnuityCertain, wraps, 0, "certain_years"},
		{"certain then temporary", AnnuityCertainTemporary, 10, wraps, "temporary_years"},
		{"temporary", AnnuityTemporary, 0, wraps, "temporary_years"},
		{"certain and temporary together", AnnuityCertainTemporary, 100, 100, "certain_years + temporary_years"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mp := spia(c.form, c.certain, c.temp)
			mp.Annuity.Frequency = Monthly
			s, err := mp.PaymentSchedule(0, 12)
			if err == nil {
				t.Fatalf("accepted: certain payments %d, payments %d", s.CertainPayments, s.Payments)
			}
			if !strings.Contains(err.Error(), c.field) {
				t.Fatalf("error does not name %s: %v", c.field, err)
			}
		})
	}
	// The longest terms are still accepted.
	mp := spia(AnnuityLife, 150, 0)
	mp.Annuity.Frequency = Monthly
	if s := schedule(t, mp, 0, 12); s.CertainPayments != 1800 {
		t.Fatalf("150 years certain: %d payments, want 1800", s.CertainPayments)
	}
}
