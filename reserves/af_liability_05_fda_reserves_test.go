//go:build audit

package reserves

import (
	"math"
	"testing"
)

func TestAuditFDACARVMStreamTruncation(t *testing.T) {
	p := &carvmPolicy{band: &carvmBand{horizonYears: 1}, q: make([]float64, 100), maturityMonths: 240, floor: .05}
	got, err := p.value(0, 100000, 0, .05)
	if err != nil {
		t.Fatal(err)
	}
	want := 100000 * math.Pow(1.05, 20)
	t.Logf("one_year_stream_reserve=%.12f guaranteed_maturity_pv=%.12f", got.reserve, want)
	if got.reserve < want-1e-7 {
		t.Error("configured horizon omits later guaranteed maturity")
	}
}
