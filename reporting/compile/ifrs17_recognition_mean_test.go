package compile

import "testing"

// TestRecognitionRatioOfMeans: on a close with several scenarios a
// record's recognition ratio is taken once, on its present values' means
// over the paths, not as the mean of each path's ratio. By hand, a record
// paying nothing before the close, with no load:
//
//	path 1: premiums 100, claims 80: ratio (80 − 100) ÷ 100 = −0.2 (other)
//	path 2: premiums 300, claims 330: ratio (330 − 300) ÷ 300 = +0.1 (onerous)
//	means: premiums (100 + 300) ÷ 2 = 200, claims (80 + 330) ÷ 2 = 205
//	ratio of the means: (205 − 200) ÷ 200 = +0.025: onerous
//
// where the mean of the ratios, (−0.2 + 0.1) ÷ 2 = −0.05, and path 1's
// own ratio, −0.2, would both be other. A path with no value leaves the
// record none.
func TestRecognitionRatioOfMeans(t *testing.T) {
	paths := [][]float64{
		recognitionComponents(IFRS17Values{Premiums: 100, Claims: 80}, 0),
		recognitionComponents(IFRS17Values{Premiums: 300, Claims: 330}, 0),
	}
	mean, ok := componentsMean(paths)
	if !ok {
		t.Fatal("two paths with values gave none")
	}
	v, paid := recognitionValues(mean)
	if v.Premiums != 200 || v.Claims != 205 || paid != 0 {
		t.Errorf("the means: premiums %v, claims %v, paid %v; by hand 200, 205, 0", v.Premiums, v.Claims, paid)
	}
	if got := RecognitionRatio(v, paid, 0); got != 0.025 {
		t.Errorf("the ratio of the means is %v, by hand 0.025", got)
	}
	meanOfRatios := (RecognitionRatio(IFRS17Values{Premiums: 100, Claims: 80}, 0, 0) + RecognitionRatio(IFRS17Values{Premiums: 300, Claims: 330}, 0, 0)) / 2
	if meanOfRatios >= 0 {
		t.Errorf("the mean of the ratios %v: the case needs it below 0 (other) to show the ratio of the means is used", meanOfRatios)
	}
	if _, ok := componentsMean(append(paths, nil)); ok {
		t.Error("a path with no value gave the record a mean")
	}
	// Three identical paths: the one path's components, bit for bit.
	one := recognitionComponents(IFRS17Values{Premiums: 1.0 / 3, Claims: 0.1 + 0.2, Expenses: 1e5 / 7, Loans: -2.0 / 3}, 1234.567)
	same, _ := componentsMean([][]float64{one, one, one})
	for i := range one {
		if same[i] != one[i] {
			t.Errorf("component %d of three identical paths: %v, want %v", i, same[i], one[i])
		}
	}
}
