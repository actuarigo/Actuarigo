package compile

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// CostOfCapital applies the generic capital run-off formula to an annual
// driver. It supplies methods only: rate, capital and curve are inputs.
func CostOfCapital(driver []float64, rate, capital float64, spots []float64) (float64, []float64, []string, error) {
	return costOfCapital(driver, rate, capital, spots, nil, false)
}

func costOfCapital(driver []float64, rate, capital float64, spots []float64, floor *float64, positiveDriver bool) (float64, []float64, []string, error) {
	if len(driver) == 0 {
		return 0, nil, nil, fmt.Errorf("cost_of_capital: the driver has no complete annual path")
	}
	if len(driver) > yamlx.MaxHorizonYears+1 {
		return 0, nil, nil, fmt.Errorf("cost_of_capital: driver exceeds maximum horizon")
	}
	if len(spots) == 0 {
		return 0, nil, nil, fmt.Errorf("cost_of_capital: the curve has no spots")
	}
	for _, v := range append(append([]float64{rate, capital}, driver...), spots...) {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, nil, nil, fmt.Errorf("cost_of_capital: a non-finite input")
		}
	}
	if positiveDriver && driver[0] <= 0 {
		return 0, nil, nil, fmt.Errorf("cost_of_capital: the BEL at valuation must be positive for capital run-off: risk margin not computed")
	}
	last := len(driver) - 1
	for last > 0 && driver[last] == 0 {
		last--
	}
	path := make([]float64, len(driver))
	notes := []string{fmt.Sprintf("CoC rate: %g", rate), fmt.Sprintf("ECR at valuation: %g", capital), fmt.Sprintf("Run-off years: %d", last+1)}
	if driver[0] == 0 {
		return 0, path, append(notes, "ModECR0: 0", "Sum of discount factors: 0", "The driver at valuation is zero: risk margin is zero"), nil
	}
	value, sumDiscount := 0.0, 0.0
	for year := 0; year <= last; year++ {
		path[year] = capital * (driver[year] / driver[0])
		if floor != nil {
			path[year] = math.Max(path[year], *floor)
		}
		spot := spots[min((year+1)*12, len(spots)-1)]
		if spot <= -1 {
			return 0, nil, nil, fmt.Errorf("cost_of_capital: spot at year %d is -100%% or less", year+1)
		}
		discount := math.Pow(1+spot, -float64(year+1))
		sumDiscount += discount
		value += path[year] * discount
	}
	value *= rate
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, nil, nil, fmt.Errorf("cost_of_capital: result is not finite")
	}
	notes = append(notes, fmt.Sprintf("ModECR0: %.17g", path[0]), fmt.Sprintf("Sum of discount factors: %.17g", sumDiscount))
	return value, path, notes, nil
}

func (c *compiler) costOfCapitalNode(fs *fstep, member string, unit *unitCtx, emit emitter) (string, error) {
	id := nodeID(fs, member)
	args := fs.s.Derived.Args
	actualTiming, timingWhy := actualPathTiming(args)
	timing := ""
	if actualTiming {
		timing = "actual"
	}
	var floor *float64
	positiveDriver, _ := args["positive_driver"].(bool)
	missing := func(kind, ref, what string) (string, error) {
		c.requireInputRef(fs, kind, ref, member, what)
		c.affects(fs, []string{id})
		return emit(unavailableCapitalNode(id, what))
	}
	if timingWhy != "" {
		return missing("argument", "path_timing", "cost_of_capital: "+timingWhy)
	}
	if arg, specified := args["floor"]; specified {
		value, ok := c.number(fs, arg)
		if !ok {
			return missing("setting", strings.TrimPrefix(fmt.Sprint(arg), "setting."), "cost_of_capital: the capital floor is not set: risk margin not computed")
		}
		floor = &value
	}
	rate, ok := c.number(fs, args["rate"])
	if !ok {
		return missing("setting", strings.TrimPrefix(fmt.Sprint(args["rate"]), "setting."), "cost_of_capital: coc_rate is not set: risk margin not computed")
	}
	capital, capitalSet := c.number(fs, args["capital"])
	var capitalIDs []string
	if !capitalSet {
		ref, text := args["capital"].(string)
		if !text || strings.HasPrefix(ref, "setting.") {
			return missing("setting", strings.TrimPrefix(ref, "setting."), "cost_of_capital: capital is not set: risk margin not computed")
		}
		capitalIDs, ok = c.depsOne(fs, member, ref, unitName(unit))
		if !ok || len(capitalIDs) == 0 {
			return missing("step", ref, "cost_of_capital: capital step "+ref+" has no scalar: risk margin not computed")
		}
	}
	curve, _ := args["curve"].(string)
	spots, why := c.curve(fs, curve)
	if why != "" {
		c.requireCurveInput(fs, curve, why)
		c.affects(fs, []string{id})
		return emit(unavailableCapitalNode(id, why))
	}
	var driverIDs []string
	for _, ref := range fs.s.Of {
		ids, _ := c.depsOne(fs, member, ref, unitName(unit))
		driverIDs = append(driverIDs, ids...)
	}
	deps := dedup(append(c.deps(fs, member, unitName(unit)), capitalIDs...))
	curveKey, _ := json.Marshal(struct {
		Spots  []float64
		Timing string
	}{spots, timing})
	n := rungraph.Node{ID: id, Key: hashText("cost_of_capital curve", string(curveKey)), Deps: deps, Keep: true, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		driver, why := completePath(in, driverIDs)
		var timedDriver *Result
		// A driver with monthly coverage (a timed BEL path) and no
		// path_timing on the capital step is charged on the annual grid.
		grid := timing == "" && why == "" && monthlyDriver(in, driverIDs)
		if timing == "" && why == "" && !grid {
			why = legacyCapitalTiming(in, driverIDs)
		}
		if grid {
			timedDriver = &Result{}
			composePaths(timedDriver, in, driverIDs)
			why = validMonthlyPath(timedDriver)
		}
		if timing != "" {
			timedDriver = &Result{}
			composePaths(timedDriver, in, driverIDs)
			why = validMonthlyPath(timedDriver)
			if timing != "actual" {
				why = "path_timing must be actual"
			}
		}
		if why != "" {
			return &Result{NotComputed: "cost_of_capital: " + why + ": risk margin not computed"}, nil
		}
		resolvedCapital := capital
		if !capitalSet {
			var reason string
			resolvedCapital, reason = sumOf(in, capitalIDs)
			if reason != "" {
				return &Result{NotComputed: "cost_of_capital: capital " + reason}, nil
			}
		}
		if timing == "actual" || grid {
			cost := timedCostOfCapital
			if grid {
				cost = annualGridCostOfCapital
			}
			out, err := cost(timedDriver, rate, resolvedCapital, spots, floor, positiveDriver)
			if err != nil {
				return &Result{NotComputed: err.Error()}, nil
			}
			level, owner := MemberOwner(member)
			out.Scalars[0].Name = fs.id
			out.Scalars[0].Level = level
			out.Scalars[0].Owner = owner
			return out, nil
		}
		value, path, notes, err := costOfCapital(driver, rate, resolvedCapital, spots, floor, positiveDriver)
		if err != nil {
			return &Result{NotComputed: err.Error()}, nil
		}
		level, owner := MemberOwner(member)
		return &Result{Scalars: []runner.Scalar{{Name: fs.id, Level: level, Owner: owner, Value: value}}, Path: path, Notes: notes, NotesPortable: true, CostOfCapitalReadback: &CostOfCapitalReadback{Rate: rate, Capital: resolvedCapital, RunoffYears: capitalRunoffYears(driver), ModifiedCapital: append([]float64(nil), path...)}}, nil
	}}
	if fs.memberContext == "" {
		emit = c.resultEmitter(fs, member, emit)
	}
	return emit(n)
}

// capitalRunoffYears includes valuation and ends at the last nonzero driver.
func capitalRunoffYears(driver []float64) int {
	last := len(driver) - 1
	for last > 0 && driver[last] == 0 {
		last--
	}
	return last + 1
}

// unavailableCapitalNode carries no numeric placeholder: an absent capital
// input is unavailable at both member expansion and runtime evaluation.
func unavailableCapitalNode(id, why string) rungraph.Node {
	return rungraph.Node{ID: id, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return &Result{NotComputed: why}, nil }}
}

// timedCostOfCapital uses annual capital observations and the actual end of
// the final charge period. The annual fee is unweighted, including a stub.
func timedCostOfCapital(driver *Result, rate, capital float64, spots []float64, floor *float64, positive bool) (*Result, error) {
	if why := validMonthlyPath(driver); why != "" {
		return nil, fmt.Errorf("cost_of_capital: %s", why)
	}
	if len(driver.MonthlyPath) > yamlx.MaxHorizonYears*12+1 || len(spots) == 0 {
		return nil, fmt.Errorf("cost_of_capital: missing curve or excessive monthly horizon")
	}
	for _, v := range append([]float64{rate, capital}, spots...) {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("cost_of_capital: a non-finite input")
		}
	}
	if positive && driver.Path[0] <= 0 {
		return nil, fmt.Errorf("cost_of_capital: the BEL at valuation must be positive for capital run-off: risk margin not computed")
	}
	if driver.Path[0] == 0 {
		return nil, fmt.Errorf("cost_of_capital: the driver at valuation is zero: actual-month risk margin not computed")
	}
	canonical := &Result{}
	setMonthlyPath(canonical, driver.MonthlyPath)
	if len(canonical.PathMonths) != len(driver.PathMonths) {
		return nil, fmt.Errorf("cost_of_capital: the driver is not on the annual and terminal grid")
	}
	for i, m := range canonical.PathMonths {
		if m != driver.PathMonths[i] {
			return nil, fmt.Errorf("cost_of_capital: the driver is not on the annual and terminal grid")
		}
	}
	monthly := make([]float64, len(driver.MonthlyPath))
	for i, v := range driver.MonthlyPath {
		monthly[i] = capital * (v / driver.Path[0])
		if floor != nil {
			monthly[i] = math.Max(monthly[i], *floor)
		}
	}
	if monthly[len(monthly)-1] != 0 && !certifiedRunOffTerminal(driver) {
		return nil, fmt.Errorf("cost_of_capital: nonzero terminal capital has no bounded charge maturity: risk margin not computed")
	}
	out := &Result{NotesPortable: true}
	setMonthlyPath(out, monthly)
	meta := &CostOfCapitalReadback{Rate: rate, Capital: capital, ModifiedCapital: append([]float64(nil), out.Path...)}
	value := 0.0
	for i := 0; i+1 < len(out.PathMonths); i++ {
		payment := out.PathMonths[i+1]
		spot := spots[min(payment, len(spots)-1)]
		if spot <= -1 {
			return nil, fmt.Errorf("cost_of_capital: spot at month %d is -100%% or less", payment)
		}
		discount := math.Pow(1+spot, -float64(payment)/12)
		value += out.Path[i] * discount
		meta.CapitalMonths = append(meta.CapitalMonths, out.PathMonths[i])
		meta.PaymentMonths = append(meta.PaymentMonths, payment)
		meta.DiscountFactors = append(meta.DiscountFactors, discount)
		meta.ChargeWeights = append(meta.ChargeWeights, 1)
	}
	value *= rate
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return nil, fmt.Errorf("cost_of_capital: result is not finite")
	}
	out.CostOfCapitalReadback = meta
	out.Scalars = []runner.Scalar{{Value: value}}
	if monthly[len(monthly)-1] != 0 {
		out.Notes = append(out.Notes, "The terminal asset residual is within the actual settled run-off solve's existing tolerance; no future capital charge is invented")
	}
	out.Notes = append(out.Notes, fmt.Sprintf("CoC rate: %g", rate), fmt.Sprintf("ECR at valuation: %g", capital), fmt.Sprintf("Run-off months: %d; annual capital charges: %d; unweighted fees", len(monthly)-1, len(meta.PaymentMonths)))
	return out, nil
}

// monthlyDriver reports whether a driver input carries monthly coverage.
func monthlyDriver(in rungraph.Inputs, ids []string) bool {
	for _, id := range resolveIDs(in, ids) {
		if r, why := result(in[id]); why == "" && r != nil && r.MonthlyPath != nil {
			return true
		}
	}
	return false
}

// annualGridCostOfCapital charges capital on the annual grid of Schedule
// XXVI para 36(4): ModECR_t = max(ECR0 · D_t/D_0, floor) at each whole year
// end t = 0, 1, …, T−1 of a run-off of T years rounded up (a stub final year
// counts as a full year), D_t the driver's value at month 12t, each charge
// discounted at (1+r_{t+1})^{t+1}, r_{t+1} the curve's spot for t+1 years
// (the spot at month 12(t+1), the last one beyond the curve, as pv_at_curve
// reads it). RM = rate · Σ ModECR_t · discount.
func annualGridCostOfCapital(driver *Result, rate, capital float64, spots []float64, floor *float64, positive bool) (*Result, error) {
	if why := validMonthlyPath(driver); why != "" {
		return nil, fmt.Errorf("cost_of_capital: %s", why)
	}
	if len(driver.MonthlyPath) > yamlx.MaxHorizonYears*12+1 || len(spots) == 0 {
		return nil, fmt.Errorf("cost_of_capital: missing curve or excessive monthly horizon")
	}
	for _, v := range append([]float64{rate, capital}, spots...) {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("cost_of_capital: a non-finite input")
		}
	}
	monthly := driver.MonthlyPath
	d0 := monthly[0]
	if positive && d0 <= 0 {
		return nil, fmt.Errorf("cost_of_capital: the BEL at valuation must be positive for capital run-off: risk margin not computed")
	}
	runOff := len(monthly) - 1
	if monthly[runOff] != 0 && !certifiedRunOffTerminal(driver) {
		return nil, fmt.Errorf("cost_of_capital: nonzero terminal capital has no bounded charge maturity: risk margin not computed")
	}
	years := max((runOff+11)/12, 1)
	out := &Result{NotesPortable: true}
	meta := &CostOfCapitalReadback{Rate: rate, Capital: capital, RunoffYears: years}
	notes := []string{fmt.Sprintf("CoC rate: %g", rate), fmt.Sprintf("ECR at valuation: %g", capital), fmt.Sprintf("Run-off months: %d; annual capital charges at year ends 0 to %d (a final part year counted as a full year)", runOff, years-1)}
	if d0 == 0 {
		out.Path = make([]float64, years)
		meta.ModifiedCapital = append([]float64(nil), out.Path...)
		out.CostOfCapitalReadback = meta
		out.Scalars = []runner.Scalar{{Value: 0}}
		out.Notes = append(notes, "The driver at valuation is zero: risk margin is zero")
		return out, nil
	}
	value := 0.0
	for t := 0; t < years; t++ {
		modECR := capital * (monthly[12*t] / d0)
		if floor != nil {
			modECR = math.Max(modECR, *floor)
		}
		spot := spots[min(12*(t+1), len(spots)-1)]
		if spot <= -1 {
			return nil, fmt.Errorf("cost_of_capital: spot at year %d is -100%% or less", t+1)
		}
		discount := math.Pow(1+spot, -float64(t+1))
		value += modECR * discount
		out.Path = append(out.Path, modECR) // an annual path: year t at index t
		meta.CapitalMonths = append(meta.CapitalMonths, 12*t)
		meta.PaymentMonths = append(meta.PaymentMonths, 12*(t+1))
		meta.DiscountFactors = append(meta.DiscountFactors, discount)
		meta.ChargeWeights = append(meta.ChargeWeights, 1)
	}
	value *= rate
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return nil, fmt.Errorf("cost_of_capital: result is not finite")
	}
	meta.ModifiedCapital = append([]float64(nil), out.Path...)
	out.CostOfCapitalReadback = meta
	out.Scalars = []runner.Scalar{{Value: value}}
	if monthly[runOff] != 0 {
		out.Notes = append(out.Notes, "The terminal asset residual is within the actual settled run-off solve's existing tolerance; no future capital charge is invented")
	}
	out.Notes = append(out.Notes, notes...)
	return out, nil
}

// legacyCapitalTiming preserves untagged annual inputs, but never silently
// treats an explicitly timed partial year as a full year.
func legacyCapitalTiming(in rungraph.Inputs, ids []string) string {
	for _, id := range resolveIDs(in, ids) {
		r, why := result(in[id])
		if why != "" {
			return why
		}
		if r == nil {
			return "step " + id + " has no driver"
		}
		if r.PathMonths == nil {
			continue
		}
		if len(r.PathMonths) != len(r.Path) {
			return "the driver has incomplete explicit timing: use path_timing: actual"
		}
		for i, m := range r.PathMonths {
			if m != i*12 {
				return "the driver has nonannual explicit timing: use path_timing: actual"
			}
		}
	}
	return ""
}
