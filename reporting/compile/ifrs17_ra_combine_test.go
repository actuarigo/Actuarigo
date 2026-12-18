package compile

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const raMatrixHeader = ",mortality_up,longevity,lapse_up,lapse_down,expense_up\n"

// raMatrix writes a correlation matrix file (rows in the order given).
func raMatrix(t *testing.T, rows ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "corr.csv")
	if err := os.WriteFile(p, []byte(raMatrixHeader+strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// The risk adjustment's matrix and its combination (IF2c §2.3, D17): the
// blank takes the larger of each pair and adds the expense loss; a matrix
// is sqrt(lᵀ C l); an asymmetric, out-of-range or off-diagonal matrix is an
// error naming the cell; one that is not positive semi-definite is read
// and said (test 4's functions).
func TestIFRS17RACombination(t *testing.T) {
	losses := []float64{100, 40, 30, 70, 20}
	got, _, err := CombineRALosses(losses, nil)
	if err != nil || got != 100+70+20 {
		t.Errorf("blank combination %v (%v), want 190", got, err)
	}
	identity := raMatrix(t,
		"mortality_up,1,0,0,0,0", "longevity,0,1,0,0,0", "lapse_up,0,0,1,0,0", "lapse_down,0,0,0,1,0", "expense_up,0,0,0,0,1")
	mx, notPSD, err := ReadRACorrelation(identity)
	if err != nil || notPSD {
		t.Fatalf("identity: %v %v", notPSD, err)
	}
	got, _, err = CombineRALosses(losses, mx)
	if want := math.Sqrt(100*100 + 40*40 + 30*30 + 70*70 + 20*20); err != nil || math.Abs(got-want) > 1e-9 {
		t.Errorf("identity combination %v (%v), want %v", got, err, want)
	}
	// Rows in another order, a correlation between the two lapses.
	reordered := raMatrix(t,
		"expense_up,0,0,0,0,1", "lapse_down,0,0,-0.5,1,0", "lapse_up,0,0,1,-0.5,0", "longevity,0,1,0,0,0", "mortality_up,1,0,0,0,0")
	mx, _, err = ReadRACorrelation(reordered)
	if err != nil {
		t.Fatal(err)
	}
	got, _, _ = CombineRALosses(losses, mx)
	if want := math.Sqrt(100*100 + 40*40 + 30*30 + 70*70 + 20*20 - 2*0.5*30*70); math.Abs(got-want) > 1e-9 {
		t.Errorf("correlated combination %v, want %v", got, want)
	}
	for _, tc := range []struct {
		rows []string
		want string
	}{
		{[]string{"mortality_up,1,0.2,0,0,0", "longevity,0,1,0,0,0", "lapse_up,0,0,1,0,0", "lapse_down,0,0,0,1,0", "expense_up,0,0,0,0,1"}, "row mortality_up, column longevity: 0.2, but row longevity, column mortality_up is 0"},
		{[]string{"mortality_up,1,0,0,0,0", "longevity,0,1,0,0,0", "lapse_up,0,0,1,1.5,0", "lapse_down,0,0,1.5,1,0", "expense_up,0,0,0,0,1"}, "row lapse_up, column lapse_down: 1.5 is outside -1 to 1"},
		{[]string{"mortality_up,1,0,0,0,0", "longevity,0,0.9,0,0,0", "lapse_up,0,0,1,0,0", "lapse_down,0,0,0,1,0", "expense_up,0,0,0,0,1"}, "row longevity, column longevity: 0.9 on the diagonal"},
		{[]string{"mortality_up,1,0,0,0,0", "longevity,0,1,0,0,0", "lapse_up,0,0,1,x,0", "lapse_down,0,0,0,1,0", "expense_up,0,0,0,0,1"}, `row 4 column 5: "x" is not a finite number`},
		{[]string{"mortality_up,1,0,0,0,0", "longevity,0,1,0,0,0", "lapse_up,0,0,1,0,0", "lapse_up,0,0,0,1,0", "expense_up,0,0,0,0,1"}, `row 5 "lapse_up" is named twice`},
	} {
		if _, _, err := ReadRACorrelation(raMatrix(t, tc.rows...)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("error %v, want it to say %q", err, tc.want)
		}
	}
	// Semi-definite, not definite (a perfect negative correlation): not
	// said.
	singular := raMatrix(t,
		"mortality_up,1,-1,0,0,0", "longevity,-1,1,0,0,0", "lapse_up,0,0,1,0,0", "lapse_down,0,0,0,1,0", "expense_up,0,0,0,0,1")
	if _, notPSD, err := ReadRACorrelation(singular); err != nil || notPSD {
		t.Errorf("a semi-definite matrix: notPSD %v (%v), want false", notPSD, err)
	}
	// Not positive semi-definite: three strongly negative correlations.
	bad := raMatrix(t,
		"mortality_up,1,-0.9,-0.9,0,0", "longevity,-0.9,1,-0.9,0,0", "lapse_up,-0.9,-0.9,1,0,0", "lapse_down,0,0,0,1,0", "expense_up,0,0,0,0,1")
	mx, notPSD, err = ReadRACorrelation(bad)
	if err != nil || !notPSD {
		t.Fatalf("not PSD: %v %v", notPSD, err)
	}
	if got, negative, err := CombineRALosses([]float64{10, 10, 10, 0, 0}, mx); err != nil || !negative || got != 0 {
		t.Errorf("a negative sum under the root: %v %v %v, want 0 and said", got, negative, err)
	}
}
