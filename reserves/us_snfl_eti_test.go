package reserves

import (
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// Extended term insurance follows the face pattern: on a decreasing face
// the NSP of term for n months is the level face's month by month, each
// month's death weighted by the face then over the face at the projection
// start.
func TestETIFollowsFacePattern(t *testing.T) {
	r := loadNF(t)
	values := func(mp projection.ModelPoint) projection.ETIValues {
		s := projection.NonforfeitureSchedule{CashValue: make([]float64, 241), WantETI: true}
		if err := r.PolicyValues(&mp, &s); err != nil {
			t.Fatal(err)
		}
		return s.ETI
	}
	level := termPolicy(45, 20, 20)
	level.Face, level.DurationMonths = 900, 14
	dec := level
	dec.Traditional.FacePattern = &projection.FacePattern{ByPolicyYear: []float64{1, 0.9, 0.8, 0.6, 0.5}}
	lv, dv := values(level), values(dec)
	w := make([]float64, 240)
	dec.Faces(0, w)
	for _, k := range []int{14, 30, 100} {
		for _, n := range []int{1, 12, 50, 240 - k} {
			want := 0.0
			for j := 0; j < n; j++ {
				want += (lv.TermNSP(k, j+1) - lv.TermNSP(k, j)) * w[k+j] / dec.Face
			}
			if got := dv.TermNSP(k, n); !near(got, want, 1e-12) || got >= lv.TermNSP(k, n) && k >= 24 {
				t.Errorf("month %d, %d months: %v, want %v (level %v)", k, n, got, want, lv.TermNSP(k, n))
			}
		}
	}
}
