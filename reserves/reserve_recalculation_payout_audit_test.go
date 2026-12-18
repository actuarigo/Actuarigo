//go:build audit

package reserves

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditPayoutDeferredVMV(t *testing.T) {
	// VM-V §§1.A.2.b, 1.A.4 and 1.B.1.b cover a 2025 deferred income annuity.
	// The only payment is $10,000, exactly two years after premium determination.
	// Its reference period is two years (Bucket A); the Q3 2025 rate is 4.5%.
	// The issue reserve at the start of policy month zero is
	// 10,000 / (1.045 × 1.045) = $9,157.299512. There is no mortality.
	rates := filepath.Join(t.TempDir(), "vmv.csv")
	err := os.WriteFile(rates, []byte("quarter,bucket_a,bucket_b,bucket_c,bucket_d\n2025Q3,0.045,0.0475,0.05,0.0525\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	band := loadSpiaBand(t, payoutBasisFile(t, "{formula: vmv, rates: "+rates+", jumbo_threshold: 250000000}", ""))
	mp := payoutMP(assumptions.Male, 65)
	mp.IssueDate = time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	mp.Annuity.Form, mp.Annuity.CertainYears = projection.AnnuityCertain, 1
	mp.Annuity.FirstPaymentDate = time.Date(2027, 9, 1, 0, 0, 0, 0, time.UTC)
	want := 10000.0 / (1.045 * 1.045)
	control := loadSpiaBand(t, payoutBasisFile(t, "{fixed: 0.045}, deferred_valuation_rate: {fixed: 0.045}", ""))
	manual := value(t, mp, control)
	if got := manual.at(stPrimary, 0); math.Abs(got-want) > 0.01 {
		t.Fatalf("manual-rate control reserve = %.8f, want %.8f", got, want)
	}
	pv, err := valuePayout(&mp, band)
	if err != nil {
		t.Fatalf("VM-V deferred income annuity must value at the applicable quarterly rate: %v", err)
	}
	if got := pv.at(stPrimary, 0); math.Abs(got-want) > 0.01 {
		t.Errorf("opening reserve = %.8f, want %.8f", got, want)
	}
	if pv.rate != 0.045 {
		t.Errorf("rate = %.8f, want 0.045", pv.rate)
	}
}
