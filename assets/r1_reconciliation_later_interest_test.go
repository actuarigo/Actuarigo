//go:build audit

package assets

import (
	"strings"
	"testing"
)

// A later interest payment that is negative (a net interest adjustment) is
// refused with a message blaming accrued_interest, which is 0 here and has
// nothing to do with the month that fails.
func TestR1AuditNegativeInterestMessage(t *testing.T) {
	flows := "cashflow_id,month,principal,interest\nX1,6,0,3\nX1,12,0,-0.5\nX1,18,0,3\nX1,24,100,3\n"
	_, err := loadExternalFixture(holdingsHead+"X1,external,,100,98,97,,,,,,,,,,\n", flows, "")
	t.Logf("err = %v", err)
	if err != nil && (!strings.Contains(err.Error(), "interest") || !strings.Contains(err.Error(), "month 12") || strings.Contains(err.Error(), "accrued_interest")) {
		t.Fatalf("load refused a negative interest payment with: %v", err)
	}
}
