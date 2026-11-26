package reserves

import (
	"math"
	"testing"
)

// OT2b: 6.B.5.d's interim measure reads the projection's mortality as its
// deaths over its lives month by month, so lapses in the projection do not
// move it: a projection dying at the CSO's rates, lapsing besides, has the
// CSO's present value of death claims; one dying faster has more. The
// CSO's annual rates are spread over the months uniformly (UDD), so twelve
// months' survival is the year's.
func TestVM20DeathsPV(t *testing.T) {
	annual := []float64{0.01, 0.02, 0.03}
	q := monthlyUDD(annual)
	surv := 1.0
	for j := range 12 {
		surv *= 1 - q[12+j]
	}
	if math.Abs(surv-(1-annual[1])) > 1e-12 {
		t.Fatalf("UDD: a year's survival %v, want %v", surv, 1-annual[1])
	}
	const start, v = 5, 0.997
	months := len(q) - start
	lives, deaths := make([]float64, months), make([]float64, months)
	l := 1000.0
	for k := range months {
		lives[k] = l
		deaths[k] = l * q[start+k]
		l -= deaths[k] + 0.02*(l-deaths[k]) // 2% of the survivors lapse each month
	}
	pe, cso := vm20DeathsPV(lives, deaths, q, start, v)
	if cso <= 0 || math.Abs(pe-cso) > 1e-12 {
		t.Errorf("deaths at the CSO's rates: %v against %v", pe, cso)
	}
	want, lc, disc := 0.0, 1.0, 1.0
	for k := start; k < len(q); k++ {
		disc *= v
		want += lc * q[k] * disc
		lc *= 1 - q[k]
	}
	if math.Abs(cso-want) > 1e-12 {
		t.Errorf("the CSO's present value %v, want %v", cso, want)
	}
	for k := range deaths {
		deaths[k] *= 1.5
	}
	if pe, _ := vm20DeathsPV(lives, deaths, q, start, v); !(pe > cso) {
		t.Errorf("deaths at 1.5 times the CSO's: %v against %v", pe, cso)
	}
}
