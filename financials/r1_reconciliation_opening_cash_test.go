//go:build audit

package financials

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/scenarios"
)

func TestR1AuditOpeningCashNoLiabilities(t *testing.T) {
	rate := scenarios.RateSource{}
	a := &assets.Config{}
	a.Cash.BorrowingRate = &rate
	s := &Statement{}
	if err := s.checkOpeningCash(a, -100, 0); err != nil {
		t.Fatal(err)
	}
	if len(s.Notes) != 1 || strings.Contains(s.Notes[0], "Inf") || strings.Contains(s.Notes[0], "NaN") {
		t.Fatalf("need a finite opening cash note when there are no opening liabilities, got %q", s.Notes)
	}
}
