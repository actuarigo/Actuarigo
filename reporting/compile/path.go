package compile

import (
	"fmt"
	"math"
	"slices"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/scenarios"
)

func addPaths(a, b []float64) []float64 {
	if len(a) < len(b) {
		a = append(a, make([]float64, len(b)-len(a))...)
	}
	for i, v := range b {
		a[i] += v
	}
	return a
}

// completePath never replaces a missing component with zero. Scalars can
// still compose, while a path consumer gets a named requirement.
func completePath(in rungraph.Inputs, ids []string) ([]float64, string) {
	var path []float64
	for _, id := range resolveIDs(in, ids) {
		r, why := result(in[id])
		if why != "" {
			return nil, why
		}
		if r == nil || len(r.Path) == 0 {
			return nil, fmt.Sprintf("step %s has no complete annual path", id)
		}
		path = addPaths(path, r.Path)
	}
	if len(path) == 0 {
		return nil, "the driver has no complete annual path"
	}
	return path, ""
}

func solveBELPath(out runner.SolveOutcome) []float64 {
	r := out.Result
	if r == nil {
		return nil
	}
	n := min(len(r.MarketValue), len(r.AccruedInterest), len(r.Cash))
	if n == 0 {
		return nil
	}
	path := []float64{out.StartMarketValue}
	for month := 12; month <= n; month += 12 {
		i := month - 1
		path = append(path, r.MarketValue[i]+r.AccruedInterest[i]+r.Cash[i])
	}
	if n%12 != 0 {
		i := n - 1
		path = append(path, r.MarketValue[i]+r.AccruedInterest[i]+r.Cash[i])
	}
	return path
}

func pvBELPath(cf, spots []float64, spread, pv float64) ([]float64, error) {
	if len(spots) == 0 {
		return nil, fmt.Errorf("pv_at_curve: the curve has no spots")
	}
	// Match the existing PV's last-spot convention before using the shared
	// forward-curve arithmetic (including a single flat spot).
	expanded := make([]float64, len(cf)+1)
	for i := range expanded {
		expanded[i] = spots[min(i, len(spots)-1)] + spread
	}
	discounts := scenarios.Discounts(expanded, len(cf))
	path := []float64{pv}
	for year := 1; year <= (len(cf)+11)/12; year++ {
		month := min(year*12, len(cf))
		forward := scenarios.ForwardCurve(discounts, month)
		value := 0.0
		for i := month; i < len(cf); i++ {
			value += cf[i] * forward(i+1-month)
		}
		path = append(path, value)
	}
	return slices.Clip(path), nil
}

// signedCashFlows changes the reporting convention of an owned cash-flow
// slice. The underlying projection and generic PV convention are unchanged.
func signedCashFlows(cf []float64, sign float64) []float64 {
	if sign == -1 {
		for i := range cf {
			cf[i] = -cf[i]
		}
	}
	return cf
}

// setMonthlyPath selects annual boundaries and the actual terminal month.
// Intermediate component maturities never add annual capital charges.
func setMonthlyPath(r *Result, monthly []float64) {
	r.MonthlyPath = monthly
	r.RunOffTerminals = nil
	r.Path, r.PathMonths = nil, nil
	if len(monthly) == 0 {
		r.PathNotComputed = "the path has no monthly coverage"
		return
	}
	r.PathNotComputed = ""
	for m := 0; m < len(monthly); m += 12 {
		r.PathMonths = append(r.PathMonths, m)
		r.Path = append(r.Path, monthly[m])
	}
	last := len(monthly) - 1
	if r.PathMonths[len(r.PathMonths)-1] != last {
		r.PathMonths = append(r.PathMonths, last)
		r.Path = append(r.Path, monthly[last])
	}
}

func unavailablePath(r *Result, why string) {
	r.Path, r.PathMonths, r.MonthlyPath = nil, nil, nil
	r.PathNotComputed = why
	r.RunOffTerminals = nil
}

func validMonthlyPath(r *Result) string {
	if r.PathNotComputed != "" {
		return r.PathNotComputed
	}
	if len(r.MonthlyPath) == 0 || len(r.Path) == 0 || len(r.Path) != len(r.PathMonths) {
		return "the path has no complete actual-month coverage"
	}
	if r.PathMonths[0] != 0 || r.PathMonths[len(r.PathMonths)-1] != len(r.MonthlyPath)-1 {
		return "the path does not cover its actual terminal month"
	}
	for i, m := range r.PathMonths {
		if m < 0 || m >= len(r.MonthlyPath) || (i > 0 && m <= r.PathMonths[i-1]) || r.Path[i] != r.MonthlyPath[m] {
			return "the public path and monthly coverage disagree"
		}
	}
	for _, v := range r.MonthlyPath {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return "the monthly path is not finite"
		}
	}
	return ""
}

// composePaths preserves legacy annual paths when every input is legacy.
// Timed inputs are combined from their actual monthly observations only.
func composePaths(out *Result, in rungraph.Inputs, ids []string) {
	var parts []*Result
	timed := false
	for _, id := range resolveIDs(in, ids) {
		r, why := result(in[id])
		if why != "" {
			unavailablePath(out, why)
			return
		}
		if r == nil {
			unavailablePath(out, "step "+id+" has no path")
			return
		}
		parts = append(parts, r)
		timed = timed || r.PathMonths != nil || r.MonthlyPath != nil || r.PathNotComputed != ""
	}
	if !timed {
		out.Path, _ = completePath(in, ids)
		return
	}
	horizon := 0
	for _, r := range parts {
		if why := validMonthlyPath(r); why != "" {
			unavailablePath(out, why)
			return
		}
		horizon = max(horizon, len(r.MonthlyPath)-1)
	}
	monthly := make([]float64, horizon+1)
	for _, r := range parts {
		if len(r.MonthlyPath) < len(monthly) && r.MonthlyPath[len(r.MonthlyPath)-1] != 0 {
			if !certifiedRunOffTerminal(r) {
				unavailablePath(out, "a nonzero terminal path has no certified coverage to the composed maturity")
				return
			}
			for _, e := range r.RunOffTerminals {
				if e.CoveredThroughMonth < horizon {
					unavailablePath(out, "a certified run-off terminal does not cover the composed maturity")
					return
				}
			}
			for _, e := range r.RunOffTerminals {
				out.Notes = append(out.Notes, fmt.Sprintf("%s: required risk is zero after certified run-off month %d through observed month %d; raw terminal asset value retained", e.Source, e.Month, e.CoveredThroughMonth))
			}
			out.NotesPortable = true
		}
		for m, v := range r.MonthlyPath {
			monthly[m] += v
		}
	}
	if len(out.Scalars) == 1 {
		monthly[0] = out.Scalars[0].Value
	}
	setMonthlyPath(out, monthly)
	for _, r := range parts {
		if len(r.MonthlyPath) == len(monthly) && certifiedRunOffTerminal(r) {
			out.RunOffTerminals = append(out.RunOffTerminals, r.RunOffTerminals...)
		}
	}
	if len(out.RunOffTerminals) > 0 && !certifiedRunOffTerminal(out) {
		out.RunOffTerminals = nil
	}
}

// certifiedRunOffTerminal checks retained actual solve evidence at this exact
// endpoint. It grants no extension beyond the observed monthly coverage.
func certifiedRunOffTerminal(r *Result) bool {
	if len(r.MonthlyPath) == 0 || len(r.RunOffTerminals) == 0 {
		return false
	}
	month := len(r.MonthlyPath) - 1
	sum := 0.0
	sources := map[string]bool{}
	for _, e := range r.RunOffTerminals {
		if e.Month != month || e.CoveredThroughMonth < month || e.Source == "" || sources[e.Source] || e.Tolerance <= 0 || math.IsNaN(e.Value) || math.IsInf(e.Value, 0) || math.IsNaN(e.Tolerance) || math.IsInf(e.Tolerance, 0) || math.Abs(e.Value) > e.Tolerance {
			return false
		}
		sum += e.Value
		sources[e.Source] = true
	}
	return sum == r.MonthlyPath[month]
}

func solveMonthlyPath(out runner.SolveOutcome) []float64 {
	r := out.Result
	if r == nil || len(r.MarketValue) == 0 || len(r.MarketValue) != len(r.AccruedInterest) || len(r.MarketValue) != len(r.Cash) || len(r.MarketValue) != len(r.LiabilityCashFlow) {
		return nil
	}
	// The solve's own final-pass liability stream establishes contractual
	// coverage. Allocated zero tail rows do not create a later charge maturity.
	n := len(r.LiabilityCashFlow)
	for n > 0 && r.LiabilityCashFlow[n-1] == 0 {
		n--
	}
	monthly := make([]float64, n+1)
	monthly[0] = out.StartMarketValue
	for i, v := range r.MarketValue[:n] {
		monthly[i+1] = v + r.AccruedInterest[i] + r.Cash[i]
	}
	return withoutUndrawnSurplus(monthly)
}

// withoutUndrawnSurplus is the run-off driver of a solved portfolio's value
// path: whatever the portfolio still holds after the last liability cash flow
// is never drawn, and a value held above the least value still to come is not
// needed by any later liability. So from month 1 each month's value less the
// least positive value still to come; index 0, the BEL itself, is kept. The
// driver then runs off to zero at the last liability month whatever residual
// the solve settled with, and a path binding at its last month moves only by
// that residual. An approximation (the surplus's own later earnings are not
// separated out), stated in the EBS README.
func withoutUndrawnSurplus(monthly []float64) []float64 {
	n := len(monthly)
	if n < 2 {
		return monthly
	}
	out := append([]float64(nil), monthly...)
	future := math.Inf(1)
	for i := n - 1; i >= 1; i-- {
		future = math.Min(future, monthly[i])
		out[i] = monthly[i] - math.Max(future, 0)
	}
	return out
}

func pvMonthlyPath(cf, spots []float64, spread, pv float64) ([]float64, error) {
	if len(spots) == 0 {
		return nil, fmt.Errorf("pv_at_curve: the curve has no spots")
	}
	// Expand with the legacy PV's last-spot convention before using shared
	// discount and forward arithmetic. Keep annual anchors in the exact
	// accumulation order of the established annual-path implementation.
	expanded := make([]float64, len(cf)+1)
	for m := range expanded {
		expanded[m] = spots[min(m, len(spots)-1)] + spread
		if expanded[m] <= -1 {
			return nil, fmt.Errorf("pv_at_curve: invalid spot at month %d", m)
		}
	}
	discounts := scenarios.Discounts(expanded, len(cf))
	annual, err := pvBELPath(cf, spots, spread, pv)
	if err != nil {
		return nil, err
	}
	n := len(cf)
	for n > 0 && cf[n-1] == 0 {
		n--
	}
	monthly := make([]float64, n+1)
	for m := n - 1; m >= 0; m-- {
		forward := scenarios.ForwardCurve(discounts, m)
		monthly[m] = (cf[m] + monthly[m+1]) * forward(1)
	}
	for m := 12; m <= n; m += 12 {
		monthly[m] = annual[m/12]
	}
	monthly[0] = pv
	return monthly, nil
}

// actualPathTiming distinguishes an absent generic opt-in from every invalid
// explicit value. An incorrect type can never select legacy behavior.
func actualPathTiming(args map[string]any) (bool, string) {
	raw, set := args["path_timing"]
	if !set {
		return false, ""
	}
	value, ok := raw.(string)
	if !ok || value != "actual" {
		return false, "path_timing must be actual"
	}
	return true, ""
}

// setSolveMonthlyPath is called only for the actual run_off target. The
// assets helper owns certification and its existing numerical tolerance.
func setSolveMonthlyPath(res *Result, out runner.SolveOutcome, source string) {
	setMonthlyPath(res, solveMonthlyPath(out))
	if month, value, tolerance, ok := assets.RunOffTerminal(out.SolveResult); ok && len(res.MonthlyPath) == month+1 && res.MonthlyPath[month] == value {
		res.RunOffTerminals = []RunOffTerminal{{Month: month, Value: value, Tolerance: tolerance, Source: source, CoveredThroughMonth: len(out.Result.LiabilityCashFlow)}}
	}
}
