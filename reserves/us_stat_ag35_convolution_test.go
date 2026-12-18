package reserves

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// The reference convolves a fine uniform log-return lattice in Python, never
// compressing the account distribution. OTM calls exercise nonlinear payoffs
// even though the underlying contract has neither a minimum nor a fee.
func TestAG35IndependentMultiResetConvolution(t *testing.T) {
	var cases []struct {
		Vol, Cap, RF, AV float64
		Values           []struct {
			Year         int
			Strike, Call float64
		}
	}
	raw, err := os.ReadFile("../testdata/us_stat/ag35_convolution_oracle.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		tr, err := newAG35Transition(projection.IndexCreditOption{Years: 1, Spot: 1, RiskFree: c.RF, Volatility: c.Vol, Participation: 1, Multiplier: 1, Cap: &c.Cap}, 32)
		if err != nil {
			t.Fatal(err)
		}
		for _, grid := range []int{64, 512} {
			cells := 32
			if grid == 512 {
				cells = 128
			}
			refined, err := newAG35Transition(tr.option, cells)
			if err != nil {
				t.Fatal(err)
			}
			tr := refined
			d := newAG35Distribution(c.AV, grid, cells)
			tolerance := 3e-4
			if grid == 512 {
				tolerance = 5e-5
			}
			for year := 1; year <= 30; year++ {
				for _, v := range c.Values {
					if v.Year != year {
						continue
					}
					got := d.call(&tr, 0, 0, v.Strike)
					// Absolute tolerance scaled by initial account, including near-zero calls.
					if math.Abs(got-v.Call) > tolerance*c.AV {
						t.Errorf("grid=%d vol=%v year=%d strike=%v: got %.9f, convolution %.9f (error/AV %.3g)", grid, c.Vol, year, v.Strike, got, v.Call, math.Abs(got-v.Call)/c.AV)
					}
				}
				d.step(&tr, 0, 0)
			}
		}
	}
}
