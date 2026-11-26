package projection

import (
	"errors"
	"testing"
)

type failingCV struct{}

func (failingCV) Name() string    { return "av with mva less surrender charge" }
func (failingCV) Validate() error { return nil }
func (failingCV) Values(*CashValueContext) ([]float64, error) {
	return nil, errors.New("no reference rate")
}

// A cash value made of others names only the part that failed, once (A7
// item 3: no "cash value cash value: cash value ...").
func TestCashValueErrorNamedOnce(t *testing.T) {
	ctx := &CashValueContext{PolicyMonths: []float64{0}}
	_, err := ctx.Value(GreatestOf{Label: "cash value", Of: []CashValue{failingCV{}}})
	if want := "cash value av with mva less surrender charge: no reference rate"; err == nil || err.Error() != want {
		t.Fatalf("error = %v, want %s", err, want)
	}
}
