package compile

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/scenarios"
)

func TestVM20TerminalExclusionRatio(t *testing.T) {
	// Supply the audit's two-month liability/benefit streams in lieu of
	// projecting policies. The plan still constructs the real collar and
	// the ratio node reads its reserves and baseline discounted benefits.
	m := excModel(t, false)
	date := time.Date(2026, time.January, 31, 0, 0, 0, 0, time.UTC)
	zero := &scenarios.RateSource{Rate: 0, Scalar: 1}
	cfg := &assets.Config{ValuationDate: date, Cash: assets.Cash{Rate: zero, BorrowingRate: zero}}
	old := solveBlockHook
	t.Cleanup(func() { solveBlockHook = old })
	solveBlockHook = func(_ context.Context, _ *runner.Model, bs runner.BlockSolve) (runner.SolveOutcome, error) {
		premium := 80.0
		if bs.Scenarios[0] == DefaultBaseline {
			premium = 90
		}
		opt := assets.Options{ValuationDate: date, Months: 2, OpeningCash: 100, LiabilityCashFlow: []float64{-100, premium}}
		set, err := assets.SolveSet([]*assets.Config{cfg}, []assets.Options{opt}, bs.Target)
		if err != nil || !set.Settled {
			return runner.SolveOutcome{SetResult: set}, err
		}
		d, err := bs.Target.(*assets.Collar).DiscountFactors(0, 0, set.Result)
		return runner.SolveOutcome{SetResult: set, Scenarios: bs.Scenarios, PVBenefits: []float64{100 * d[0]}}, err
	}
	for _, tc := range []struct {
		name, choices string
		a, b, ratio   float64
		pass          bool
	}{
		{"every month", "", 100, 100, 0, true},
		{"terminal month", ", observation: end, no_earned_base: borrowing_rate", 10, 20, 0.10, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := "format_version: 1\nregime: s\nsteps:\n  - {id: market, kind: snapshot, source: market}\n" +
				"  - {id: sert, kind: run, per: block, scope: {line: [term]}, scenarios: market.vm20_exclusion, assumption_cells: [base], " +
				"solve: {target: collar, args: {width: 0.02}" + tc.choices + "}}\n" +
				"  - {id: set_ratio, kind: derived, per: block, scope: {line: [term]}, fn: exclusion_ratio, of: [sert]}\n"
			_, req, rep := excRun(t, reporting.Setup{}, body, m, excInputs(t))
			if !req.Empty() {
				t.Fatalf("requirements %v", req.Sentences())
			}
			r := excResult(t, rep, "s/set_ratio/block=tb")
			for name, want := range map[string]float64{"set_ratio": tc.ratio, "set_ratio.a": tc.a, "set_ratio.b": tc.b, "set_ratio.c": 100, "set_ratio.threshold": .06} {
				if got, ok := scalarOf(r, name); !ok || math.Abs(got-want) > 1e-9 {
					t.Errorf("%s: got %.12g, want %.12g; %s", name, got, want, r.NotComputed)
				}
			}
			if r.Bool == nil || *r.Bool != tc.pass {
				t.Errorf("pass %v, want %t", r.Bool, tc.pass)
			}
		})
	}
}
