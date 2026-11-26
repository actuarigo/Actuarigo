package assets

import (
	"math"
	"testing"
)

func TestRunOffTerminalActualSolve(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\ncash: {rate: 0.02}\n")
	positive, negative := false, false
	for _, payout := range []float64{500, 501.13, 1001.17, 333.33, 731.19, 990.01} {
		out := runOffSolve(t, c, flowAt(24, map[int]float64{24: -payout}), 0)
		month, value, tolerance, ok := RunOffTerminal(out)
		if !ok || month != 24 || tolerance != runOffTolerance || value != out.Result.MarketValue[23]+out.Result.AccruedInterest[23]+out.Result.Cash[23] {
			t.Fatalf("actual solve %g: %d %g %g %v", payout, month, value, tolerance, ok)
		}
		positive = positive || value > 0
		negative = negative || value < 0
		t.Logf("payout%g actual terminal%.17g", payout, value)
	}
	if !positive || !negative {
		t.Fatalf("root fixture needs both residual signs: positive%v negative%v", positive, negative)
	}
}

func TestRunOffTerminalEvidenceRefusals(t *testing.T) {
	makeOut := func() SolveResult {
		return SolveResult{Settled: true, Result: &Result{Par: []float64{1, 0, 0}, MarketValue: []float64{1, 0, 0}, AccruedInterest: []float64{0, 0, 0}, Cash: []float64{0, 0, 0}, LiabilityCashFlow: []float64{0, -1, 0}}}
	}
	for _, v := range []float64{-runOffTolerance, runOffTolerance} {
		out := makeOut()
		out.Result.Cash[1] = v
		m, raw, tol, ok := RunOffTerminal(out)
		if !ok || m != 2 || raw != v || tol != runOffTolerance {
			t.Fatalf("existing tolerance boundary %g rejected", v)
		}
	}
	for _, tc := range []struct {
		name   string
		change func(*SolveResult)
	}{
		{"unsettled", func(o *SolveResult) { o.Settled = false }},
		{"missing", func(o *SolveResult) { o.Result = nil }},
		{"truncated", func(o *SolveResult) { o.Result.Par = o.Result.Par[:2] }},
		{"missing cash", func(o *SolveResult) { o.Result.Cash = nil }},
		{"missing market", func(o *SolveResult) { o.Result.MarketValue = nil }},
		{"missing accrued", func(o *SolveResult) { o.Result.AccruedInterest = nil }},
		{"no flow", func(o *SolveResult) { o.Result.LiabilityCashFlow = []float64{0, 0, 0} }},
		{"positive surplus", func(o *SolveResult) { o.Result.Cash[1] = runOffTolerance * 2 }},
		{"negative deficit", func(o *SolveResult) { o.Result.Cash[1] = -runOffTolerance * 2 }},
		{"earlier unfunded", func(o *SolveResult) { o.Result.Cash[0] = -runOffTolerance * 2 }},
		{"later flow", func(o *SolveResult) { o.Result.LiabilityCashFlow[2] = -1; o.Result.Cash[2] = 1 }},
		{"hidden held assets", func(o *SolveResult) { o.Result.Cash[1] = -runOffTolerance / 2; o.Result.MarketValue[1] = 1 }},
		{"nonfinite flow", func(o *SolveResult) { o.Result.LiabilityCashFlow[2] = math.NaN() }},
		{"nonfinite assets", func(o *SolveResult) { o.Result.MarketValue[2] = math.Inf(1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := makeOut()
			tc.change(&out)
			if _, _, _, ok := RunOffTerminal(out); ok {
				t.Fatal("incomplete/nonterminal evidence certified")
			}
		})
	}
}
