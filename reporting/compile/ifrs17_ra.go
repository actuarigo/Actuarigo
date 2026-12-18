package compile

// IFRS 17's risk adjustment for non-financial risk per group (IF2c; IFRS
// 17 37, B86 to B92). Paragraph numbers are IFRS 17's. A group's lines are
// valued by their method (ra_method, per line), each method's lines
// together: stressed_pv, the combined loss of the stresses (the stressed
// less the base fulfillment cash flows at the current curve, each floored
// at 0); cost_of_capital, the cost of holding that combined loss as
// capital run off by the lines' PV of future outflows; supplied, a share
// of each line's PV of outflows or the line's amount. Nothing here
// projects or discounts on its own: the cash flows are the group's base
// run and its stressed assumption cells' runs (cellNodes), valued by
// IFRS17FCF at TimedCurveDiscount (ifrs17LineMean); the combination is the
// correlation compose's aggregate (CombineRALosses); the cost of capital
// is EBS's annual grid (annualGridCostOfCapital).

import (
	"context"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// RungNonEconomic is the analysis of change's non-financial assumptions
// step (the ladder's name).
const RungNonEconomic = "non_economic"

// The risk adjustment's methods (the plan's ra_method values).
const (
	RAStressedPV    = "stressed_pv"
	RACostOfCapital = "cost_of_capital"
	RASupplied      = "supplied"
)

// The parts of ifrs17_ra besides each stress's loss (loss_<stress>): the
// combined loss of the lines valued by stresses, the PV of outflows of
// every line, and the supplied amount's risk adjustment and PV of outflows
// (the balances the next close's steps of the analysis of change read as
// their opening).
const (
	IFRS17RACombined         = "combined"
	IFRS17RAOutflows         = "outflows"
	IFRS17RASupplied         = "ra_supplied"
	IFRS17RASuppliedOutflows = "ra_supplied_outflows"
)

// IFRS17RAParts are ifrs17_ra's parts, in order.
func IFRS17RAParts() []string {
	var out []string
	for _, s := range IFRS17RAStresses {
		out = append(out, "loss_"+s)
	}
	return append(out, IFRS17RACombined, IFRS17RAOutflows, IFRS17RASupplied, IFRS17RASuppliedOutflows)
}

// IFRS17RAValues are a group's risk adjustment and its pieces; Lines each
// line's share of the risk adjustment and its PV of outflows (for its
// ratio, §4).
type IFRS17RAValues struct {
	RA, Combined, Outflows                   float64
	Losses                                   map[string]float64
	SuppliedAmountRA, SuppliedAmountOutflows float64
	Lines                                    map[string]IFRS17RALine
}

// IFRS17RALine is one line's share of a group's risk adjustment and its PV
// of outflows at the current curve; Amount, the risk adjustment is the
// line's supplied amount.
type IFRS17RALine struct {
	RA, Outflows float64
	Amount       bool
	// Held is the risk each of the line's treaties takes of the group's
	// risk adjustment (IF6a), by treaty: the line's share of the gross less
	// net of that treaty risk adjustment of the group's lines under it.
	Held map[string]float64
}

// Value is a part's value by name.
func (v *IFRS17RAValues) Value(part string) float64 {
	switch part {
	case IFRS17RACombined:
		return v.Combined
	case IFRS17RAOutflows:
		return v.Outflows
	case IFRS17RASupplied:
		return v.SuppliedAmountRA
	case IFRS17RASuppliedOutflows:
		return v.SuppliedAmountOutflows
	}
	if s, ok := strings.CutPrefix(part, "loss_"); ok {
		return v.Losses[s]
	}
	return 0
}

// ifrs17RAPart reports whether t is an ifrs17_ra step and whether part is
// one of its parts.
func ifrs17RAPart(t *fstep, part string) (isRA, known bool) {
	if t == nil || t.s.Derived == nil || t.s.Derived.Fn != "ifrs17_ra" {
		return false, false
	}
	return true, slices.Contains(IFRS17RAParts(), part)
}

// unitPart reports whether part is a part node of t's members (a
// component of ifrs17_fcf, a part of ifrs17_ra): read as <step>.<part>,
// the member's node followed by /<part>.
func unitPart(t *fstep, part string) bool {
	_, fcf := ifrs17FCFPart(t, part)
	_, ra := ifrs17RAPart(t, part)
	return fcf || ra || unitCSMPart(t, part)
}

// unitCSMPart reports whether part is one of t's parts and t an ifrs17_csm
// step.
func unitCSMPart(t *fstep, part string) bool {
	csm, known := ifrs17CSMPart(t, part)
	return csm && known
}

// IFRS17NoRAText is the close's line for a supplied line given neither a
// share nor an amount (§3.3).
func IFRS17NoRAText(line string) string {
	return fmt.Sprintf("%s: no risk adjustment is given (method supplied).", line)
}

// IFRS17NegativeText is the close's line for an entity's matrix that gives
// a negative sum under the root for a group's losses: its combined loss is
// 0.
func IFRS17NegativeText(entity string) string {
	return fmt.Sprintf("%s: the risk adjustment correlation matrix gives a negative sum under the root for a cohort's losses, so its combined loss is 0.", entity)
}

// raLine is what the node knows of one line at compile time.
type raLine struct {
	basis   IFRS17Basis
	spread  float64
	method  string
	given   bool    // supplied: a share or an amount is given
	isShare bool    // supplied: the value is a share
	value   float64 // supplied: the share or the amount
}

// ifrs17RANode is ifrs17_ra's node and its parts for member m: of: [the
// base run, the stressed run (its assumption cells named as the stresses),
// optionally the opening supplied balances (a balances read of
// ra_supplied and ra_supplied_outflows)]; args: curve and spread as
// ifrs17_fcf's. The node's value is the group's risk adjustment, never
// below 0; each part a node <id>/<part>, read as <step>.<part>.
func (c *compiler) ifrs17RANode(fs *fstep, m string, u *unitCtx, id string, deps []string, emit emitter) (string, error) {
	de := fs.s.Derived
	unit := unitName(u)
	fail := func(why string) (string, error) {
		c.requireInput(fs, why)
		return emit(missingNode(id, fs.missing))
	}
	if len(fs.s.Of) < 2 {
		return fail("ifrs17_ra reads the base run and the stressed run (of: [base, stressed])")
	}
	curve, _ := de.Args["curve"].(string)
	spots, why := c.curve(fs, curve)
	if why != "" {
		c.requireCurveInput(fs, curve, why)
		return emit(missingNode(id, fs.missing))
	}
	perLine, spread := false, 0.0
	if raw, set := de.Args["spread"]; set {
		if raw == IFRS17LinePremium {
			perLine = true
		} else {
			var ok bool
			if spread, ok = c.number(fs, raw); !ok {
				return fail(fmt.Sprintf("ifrs17_ra: spread %v is not a number (a setting that is not set?)", raw))
			}
		}
	}
	products, err := LoadIFRS17Products(filepath.Join(fs.b.plan.Dir, IFRS17ProductsFile))
	if err != nil {
		return "", err
	}
	facts, _ := ifrs17Facts(c.setup.IFRS17, products, c.model.Lines(), c.cohortPlace)
	lines := map[string]raLine{}
	var info []string
	entity := ""
	for _, f := range facts {
		if !f.InScope || !c.memberHasLine(fs, m, u, f.Line) {
			continue
		}
		b, why := c.ifrs17LineBasis(fs, f)
		if why != "" {
			return fail(why)
		}
		rl := raLine{basis: b, spread: spread, method: RAStressedPV}
		if perLine {
			rl.spread = f.IlliquidityPremium
		}
		if v, ok := c.memberSetting(fs, "line="+f.Line, "ra_method"); ok {
			rl.method = fmt.Sprint(v)
		}
		if rl.method == RASupplied {
			if v, ok := c.memberSetting(fs, "line="+f.Line, "ra_supplied"); ok {
				if mv, ok := v.(map[string]any); ok && len(mv) == 1 {
					for k, x := range mv {
						rl.value, rl.given = yamlx.YAMLNumber(x)
						rl.isShare = k == "share"
					}
				}
			}
			if !rl.given {
				info = append(info, IFRS17NoRAText(f.Line))
			}
		}
		lines[f.Line] = rl
		_, entity, _ = c.cohortPlace(f.Line)
	}
	has := func(method string) bool {
		return slices.ContainsFunc(slices.Collect(maps.Values(lines)), func(l raLine) bool { return l.method == method })
	}
	computed := has(RAStressedPV) || has(RACostOfCapital)
	baseIDs, _ := c.depsOne(fs, m, fs.s.Of[0], unit)
	cellIDs := map[string][]string{}
	var mx [][]float64
	rate := 0.0
	if computed {
		stressed, _ := c.refStep(fs, fs.s.Of[1])
		if stressed == nil || stressed.s.Run == nil {
			return fail("ifrs17_ra: " + fs.s.Of[1] + " is not a run with the stresses as its assumption cells")
		}
		for _, s := range IFRS17RAStresses {
			if !slices.Contains(stressed.s.Run.AssumptionCells, s) {
				continue // not a stress of the run: no loss
			}
			cellIDs[s], _ = c.depsOne(fs, m, fs.s.Of[1]+"."+s, unit)
			deps = append(deps, cellIDs[s]...)
			// A blank shock runs as the base (by key) and adds nothing:
			// said once per stress.
			if d := stressChange(fs, s); d != nil {
				shock := *fs
				shock.shockMember = "entity=" + entity
				if _, why := c.stressShock(&shock, d); why != "" {
					info = append(info, IFRS17NoShockText(entity, s))
				}
			}
		}
		if _, declared := settingDecls(fs.p)["ra_correlation"]; declared && entity != "" {
			if v, ok := c.memberSetting(fs, "entity="+entity, "ra_correlation"); ok {
				if path := settingPath(c.setup, v); path != "" {
					var notPSD bool
					if mx, notPSD, err = ReadRACorrelation(path); err != nil {
						c.requireInputRef(fs, "setting", "ra_correlation", "entity="+entity, fmt.Sprintf("the risk adjustment correlation matrix of %s (%s): %v", entity, filepath.Base(path), err))
						return emit(missingNode(id, fs.missing))
					}
					if notPSD {
						info = append(info, IFRS17NotPSDText(entity))
					}
				}
			}
		}
		if has(RACostOfCapital) {
			var ok bool
			if rate, ok = c.number(fs, "setting.ra_coc_rate"); !ok {
				c.requireInputRef(fs, "setting", "ra_coc_rate", "", "the risk adjustment cost of capital rate is not given: the risk adjustment by cost of capital cannot be calculated")
				return emit(missingNode(id, fs.missing))
			}
		}
	} else if stressedIDs, ok := c.depsOne(fs, m, fs.s.Of[1], unit); ok {
		// No line of the group is valued by stresses: the stressed run is
		// not read.
		deps = slices.DeleteFunc(deps, func(d string) bool { return slices.Contains(stressedIDs, d) })
	}
	// A supplied amount is the line's: shared between the units holding
	// the line by their PV of outflows (§3.3), so a unit reads the other
	// units' base nodes of each such line. first: this unit is the line's
	// first, which takes the whole amount when no unit has outflows.
	others := map[string][]string{}
	first := map[string]bool{}
	baseStep, _ := c.refStep(fs, fs.s.Of[0])
	for _, line := range slices.Sorted(maps.Keys(lines)) {
		if lb := lines[line]; lb.method != RASupplied || !lb.given || lb.isShare {
			continue
		}
		first[line] = true
		if u == nil || baseStep == nil || baseStep.unit != fs.unit {
			continue
		}
		for k, v := range u.lineUnits[line] {
			if k == 0 {
				first[line] = v == u.name
			}
			if v != u.name {
				others[line] = append(others[line], nodeID(baseStep, "unit="+v))
			}
		}
		deps = append(deps, others[line]...)
	}
	var openingIDs []string
	if len(fs.s.Of) > 2 {
		openingIDs, _ = c.depsOne(fs, m, fs.s.Of[2], unit)
	}
	// On a step of the analysis of change before the non-financial
	// assumptions step, a supplied amount moves with the PV of outflows
	// from its opening (§3.3).
	beforeAssumptions := c.in.Rung != "" && !slices.Contains(c.in.RungsThrough, RungNonEconomic)
	level, owner := MemberOwner(m)
	name := fs.id
	// The lines under reinsurance and their treaties (IF6a): the risk each
	// treaty takes is valued over its lines together.
	treatiesOf := map[string][]string{}
	for line := range lines {
		if c.model.Cedes(line) {
			treatiesOf[line] = c.treatyNames(line)
		}
	}
	np := c.nonPerformance
	mainID, err := emit(rungraph.Node{ID: id, Deps: dedup(deps), Keep: true, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		base, why := linesOf(in, baseIDs)
		if why != "" {
			return &Result{NotComputed: why}, nil
		}
		v := &IFRS17RAValues{Losses: map[string]float64{}, Lines: map[string]IFRS17RALine{}}
		baseFCF := map[string]IFRS17Values{}
		baseHeld := map[string]map[string]IFRS17Values{} // by line, then treaty
		for _, line := range slices.Sorted(maps.Keys(lines)) {
			if len(base[line]) == 0 {
				continue
			}
			lb := lines[line]
			x, err := ifrs17LineMean(base[line], spots, lb.spread, lb.basis, IFRS17PathMonths)
			if err != nil {
				return nil, fmt.Errorf("ifrs17_ra: %s: %w", line, err)
			}
			baseFCF[line] = x
			v.Outflows += x.Outflows()
			for _, k := range treatiesOf[line] {
				h, err := ifrs17HeldLineMean(base[line], spots, lb.spread, lb.basis, np, k, IFRS17PathMonths)
				if err != nil {
					return nil, fmt.Errorf("ifrs17_ra: %s: %w", line, err)
				}
				if baseHeld[line] == nil {
					baseHeld[line] = map[string]IFRS17Values{}
				}
				baseHeld[line][k] = h
			}
		}
		out := slices.Clone(info)
		for _, method := range []string{RAStressedPV, RACostOfCapital} {
			var mine []string
			for _, line := range slices.Sorted(maps.Keys(baseFCF)) {
				if lines[line].method == method {
					mine = append(mine, line)
				}
			}
			if len(mine) == 0 {
				continue
			}
			losses := make([]float64, len(IFRS17RAStresses))
			// Each treaty's lines' changes, gross and net of the treaty.
			grossBy, netBy := map[string][]float64{}, map[string][]float64{}
			for _, line := range mine {
				for _, k := range treatiesOf[line] {
					if grossBy[k] == nil {
						grossBy[k], netBy[k] = make([]float64, len(IFRS17RAStresses)), make([]float64, len(IFRS17RAStresses))
					}
				}
			}
			for i, s := range IFRS17RAStresses {
				ids, ok := cellIDs[s]
				if !ok {
					continue
				}
				stressed, why := linesOf(in, ids)
				if why != "" {
					return &Result{NotComputed: why}, nil
				}
				delta := 0.0
				for _, line := range mine {
					lb := lines[line]
					if len(stressed[line]) == 0 {
						return &Result{NotComputed: fmt.Sprintf("not computed: the %s stress has no projection of %s", ifrs17StressWords[s], line)}, nil
					}
					x, err := ifrs17LineMean(stressed[line], spots, lb.spread, lb.basis, IFRS17PathMonths)
					if err != nil {
						return nil, fmt.Errorf("ifrs17_ra: %s, %s: %w", line, s, err)
					}
					delta += x.FCF() - baseFCF[line].FCF()
					for _, k := range treatiesOf[line] {
						h, err := ifrs17HeldLineMean(stressed[line], spots, lb.spread, lb.basis, np, k, IFRS17PathMonths)
						if err != nil {
							return nil, fmt.Errorf("ifrs17_ra: %s, %s: %w", line, s, err)
						}
						grossBy[k][i] += x.FCF() - baseFCF[line].FCF()
						netBy[k][i] += (x.FCF() - h.FCF()) - (baseFCF[line].FCF() - baseHeld[line][k].FCF())
					}
				}
				losses[i] = math.Max(0, delta)
				v.Losses[s] += losses[i]
			}
			combined, negative, err := CombineRALosses(losses, mx)
			if err != nil {
				return &Result{NotComputed: "not computed: the risk adjustment's combination: " + err.Error()}, nil
			}
			if negative {
				out = appendOnce(out, IFRS17NegativeText(entity))
			}
			v.Combined += combined
			ra := combined
			if method == RACostOfCapital {
				var why string
				if ra, why = ifrs17CostOfCapital(mine, lines, base, spots, rate, combined); why != "" {
					return &Result{NotComputed: "not computed: the risk adjustment by cost of capital: " + why}, nil
				}
			}
			ra = math.Max(0, ra)
			shareOut(v.Lines, mine, baseFCF, ra, outflowsOf(baseFCF))
			v.RA += ra
			for _, k := range slices.Sorted(maps.Keys(grossBy)) {
				var under []string
				for _, line := range mine {
					if slices.Contains(treatiesOf[line], k) {
						under = append(under, line)
					}
				}
				var amounts [2]float64
				for j, deltas := range [][]float64{grossBy[k], netBy[k]} {
					floored := make([]float64, len(deltas))
					for i, x := range deltas {
						floored[i] = math.Max(0, x)
					}
					comb, _, err := CombineRALosses(floored, mx)
					if err != nil {
						return &Result{NotComputed: "not computed: the risk adjustment's combination: " + err.Error()}, nil
					}
					amounts[j] = comb
					if method == RACostOfCapital {
						var why string
						if amounts[j], why = ifrs17CostOfCapital(under, lines, base, spots, rate, comb); why != "" {
							return &Result{NotComputed: "not computed: the risk adjustment by cost of capital: " + why}, nil
						}
					}
					amounts[j] = math.Max(0, amounts[j])
				}
				shareHeld(v.Lines, under, baseHeld, k, math.Max(0, amounts[0]-amounts[1]))
			}
		}
		// The supplied lines: a share of each line's PV of outflows; an
		// amount as given, or before the non-financial assumptions step
		// the opening moved with the PV of outflows.
		var amountLines []string
		amount := 0.0
		lineAmount := map[string]float64{} // this unit's share of each line's amount
		for _, line := range slices.Sorted(maps.Keys(baseFCF)) {
			lb := lines[line]
			if lb.method != RASupplied {
				continue
			}
			o := baseFCF[line].Outflows()
			switch {
			case !lb.given:
				v.Lines[line] = IFRS17RALine{Outflows: o}
			case lb.isShare:
				ra := math.Max(0, lb.value*o)
				v.Lines[line] = IFRS17RALine{RA: ra, Outflows: o}
				v.RA += ra
			default:
				// This unit's share of the line's amount: its PV of
				// outflows over the line's in all its units.
				total := o
				for _, id := range others[line] {
					vs, why := linesOf(in, []string{id})
					if why != "" {
						return &Result{NotComputed: why}, nil
					}
					if len(vs[line]) == 0 {
						continue
					}
					x, err := ifrs17LineMean(vs[line], spots, lb.spread, lb.basis, IFRS17PathMonths)
					if err != nil {
						return nil, fmt.Errorf("ifrs17_ra: %s: %w", line, err)
					}
					total += x.Outflows()
				}
				share := 0.0
				switch {
				case total != 0:
					share = o / total
				case first[line]:
					share = 1
				}
				amountLines = append(amountLines, line)
				lineAmount[line] = lb.value * share
				amount += lineAmount[line]
				v.SuppliedAmountOutflows += o
			}
		}
		if len(amountLines) > 0 {
			ra := amount
			if beforeAssumptions && len(openingIDs) > 0 {
				opening := scalarsByName(in, openingIDs)
				if o := opening[IFRS17RASuppliedOutflows]; o > 0 {
					ra = opening[IFRS17RASupplied] * v.SuppliedAmountOutflows / o
				}
			}
			ra = math.Max(0, ra)
			v.SuppliedAmountRA = ra
			// Each line keeps its own amount: the unit's risk adjustment is
			// shared by the lines' amounts (moved together before the
			// non-financial assumptions step), by their PV of outflows when
			// the amounts sum to 0.
			weight := func(l string) float64 { return lineAmount[l] }
			if amount == 0 {
				weight = outflowsOf(baseFCF)
			}
			shareOut(v.Lines, amountLines, baseFCF, ra, weight)
			for _, line := range amountLines {
				l := v.Lines[line]
				l.Amount = true
				v.Lines[line] = l
			}
			v.RA += ra
		}
		// A supplied line's treaties take its risk adjustment each in the
		// share of its claims it is expected to recover (before
		// non-performance, as the coverage units and the loss recovered).
		for _, line := range slices.Sorted(maps.Keys(baseHeld)) {
			if lines[line].method != RASupplied {
				continue
			}
			l := v.Lines[line]
			if den := baseFCF[line].Claims + baseFCF[line].InvestmentComponent; den != 0 {
				lb := lines[line]
				for _, k := range treatiesOf[line] {
					h, err := ifrs17HeldLineMean(base[line], spots, lb.spread, lb.basis, noNonPerformance, k, IFRS17PathMonths)
					if err != nil {
						return nil, fmt.Errorf("ifrs17_ra: %s: %w", line, err)
					}
					if l.Held == nil {
						l.Held = map[string]float64{}
					}
					l.Held[k] = l.RA * h.Claims / den
				}
			}
			v.Lines[line] = l
		}
		r := &Result{Scalars: []runner.Scalar{{Name: name, Level: level, Owner: owner, Value: v.RA}}, IFRS17RA: v}
		if len(out) > 0 {
			r.Information = out
		}
		return r, nil
	}})
	if err != nil {
		return "", err
	}
	for _, part := range IFRS17RAParts() {
		scalarName := name + "." + part
		if part == IFRS17RASupplied || part == IFRS17RASuppliedOutflows {
			scalarName = part // the balance's name
		}
		if _, err := emit(rungraph.Node{ID: mainID + "/" + part, Deps: []string{mainID}, Keep: true, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
			r, why := result(in[mainID])
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
			if r == nil || r.IFRS17RA == nil {
				return &Result{NotComputed: "not computed: " + name + " has no risk adjustment"}, nil
			}
			return &Result{Scalars: []runner.Scalar{{Name: scalarName, Level: level, Owner: owner, Value: r.IFRS17RA.Value(part)}}}, nil
		}}); err != nil {
			return "", err
		}
	}
	return mainID, nil
}

// linesOf are the lines' values (each scenario's) of the nodes' results.
func linesOf(in rungraph.Inputs, ids []string) (map[string][]*runner.LineValue, string) {
	out := map[string][]*runner.LineValue{}
	for _, dep := range resolveIDs(in, ids) {
		r, why := result(in[dep])
		if why != "" {
			return nil, why
		}
		if r == nil {
			continue
		}
		for line, vs := range r.Lines {
			out[line] = append(out[line], vs...)
		}
	}
	return out, ""
}

// appendOnce appends s unless it is there.
func appendOnce(xs []string, s string) []string {
	if slices.Contains(xs, s) {
		return xs
	}
	return append(xs, s)
}

// shareOut gives lines their shares of amount by weight (the first line
// all of it when the weights sum to 0), each with its PV of outflows.
func shareOut(out map[string]IFRS17RALine, lines []string, fcf map[string]IFRS17Values, amount float64, weight func(line string) float64) {
	total := 0.0
	for _, l := range lines {
		total += weight(l)
	}
	for i, l := range lines {
		share := 0.0
		switch {
		case total != 0:
			share = weight(l) / total
		case i == 0:
			share = 1
		}
		out[l] = IFRS17RALine{RA: amount * share, Outflows: fcf[l].Outflows()}
	}
}

// outflowsOf weighs a line by its PV of outflows.
func outflowsOf(fcf map[string]IFRS17Values) func(string) float64 {
	return func(l string) float64 { return fcf[l].Outflows() }
}

// shareHeld gives lines their shares of the risk the treaty takes by
// their PV of its expected recoveries (the first line all of it when they
// have none).
func shareHeld(out map[string]IFRS17RALine, lines []string, held map[string]map[string]IFRS17Values, treaty string, amount float64) {
	total := 0.0
	for _, l := range lines {
		total += held[l][treaty].Claims
	}
	for i, l := range lines {
		share := 0.0
		switch {
		case total != 0:
			share = held[l][treaty].Claims / total
		case i == 0:
			share = 1
		}
		x := out[l]
		if x.Held == nil {
			x.Held = map[string]float64{}
		}
		x.Held[treaty] = amount * share
		out[l] = x
	}
}

// scalarsByName sums the scalars of the nodes by their names.
func scalarsByName(in rungraph.Inputs, ids []string) map[string]float64 {
	out := map[string]float64{}
	for _, d := range resolveIDs(in, ids) {
		r, why := result(in[d])
		if why != "" || r == nil {
			continue
		}
		for _, s := range r.Scalars {
			out[s.Name] += s.Value
		}
	}
	return out
}

// ifrs17CostOfCapital is the risk adjustment by cost of capital (§3.2):
// capital the combined loss, run off over the future years in proportion
// to the lines' PV of future outflows at each year end, charged at rate on
// EBS's annual grid (annualGridCostOfCapital), discounted at the current
// curve plus the lines' illiquidity premium (none when they differ).
func ifrs17CostOfCapital(lines []string, bases map[string]raLine, base map[string][]*runner.LineValue, spots []float64, rate, capital float64) (float64, string) {
	spread := bases[lines[0]].spread
	if slices.ContainsFunc(lines, func(l string) bool { return bases[l].spread != spread }) {
		spread = 0
	}
	var runOff []float64
	for _, l := range lines {
		r, err := ifrs17OutflowRunOff(base[l], spots, bases[l].spread, bases[l].basis)
		if err != nil {
			return 0, err.Error()
		}
		for len(runOff) < len(r) {
			runOff = append(runOff, 0)
		}
		for i, x := range r {
			runOff[i] += x
		}
	}
	if len(runOff) == 0 {
		return 0, ""
	}
	driver := &Result{}
	setMonthlyPath(driver, runOff)
	curve := make([]float64, len(spots))
	for i, s := range spots {
		curve[i] = s + spread
	}
	out, err := annualGridCostOfCapital(driver, rate, capital, curve, nil, false)
	if err != nil {
		return 0, err.Error()
	}
	return out.Scalars[0].Value, ""
}

// ifrs17OutflowRunOff is a line's PV of future outflows by month (the mean
// over its scenarios), the cost of capital's driver: at each year end 12k
// the outflows after it discounted to it at the curve plus spread
// (IFRS17FCF at the discount relative to 12k), each month of the year
// taking its year end's value (the annual grid reads year ends only), the
// month after the last 0.
func ifrs17OutflowRunOff(vs []*runner.LineValue, spots []float64, spread float64, b IFRS17Basis) ([]float64, error) {
	paths := make([][]float64, len(vs)) // a projection with no aggregate: none
	months := 0
	for i, lv := range vs {
		agg := lv.Total()
		if agg == nil {
			continue
		}
		n := agg.Len()
		d, err := TimedCurveDiscount(spots, spread, n)
		if err != nil {
			return nil, err
		}
		months = max(months, n+1)
		out := make([]float64, n+1)
		paths[i] = out
		for at := 0; at < n; at += 12 {
			dk := d(at, 0)
			x, err := IFRS17FCF(agg, func(t int, tau float64) float64 {
				if t < at {
					return 0
				}
				return d(t, tau) / dk
			}, b)
			if err != nil {
				return nil, err
			}
			for m := at; m < min(at+12, n); m++ {
				out[m] = x.Outflows()
			}
		}
	}
	if months == 0 {
		return nil, nil
	}
	// The mean over the scenarios, month by month (pathMean; a month
	// after a projection's last is 0 there).
	mean := make([]float64, months)
	for m := range mean {
		mean[m] = pathMean(len(paths), func(k int) float64 {
			if m < len(paths[k]) {
				return paths[k][m]
			}
			return 0
		})
	}
	return mean, nil
}

// memberSetting is a per-member setting's value at member (line=, block=,
// entity=: a line's own over its entity's over the plan's default); ok is
// false when the plan does not declare it or nothing gives it.
func (c *compiler) memberSetting(fs *fstep, member, name string) (any, bool) {
	if _, declared := settingDecls(fs.p)[name]; !declared {
		return nil, false
	}
	resolved, why := structureSettingsForMemberReads(fs, member, []string{name}, c.model.Structure())
	if why != "" {
		return nil, false
	}
	v, ok := resolved.settings[name]
	return v, ok
}

// memberHasLine reports whether member m (unit u when set) values line: a
// unit's lines with records in it; else the member's lines on the step's
// scope.
func (c *compiler) memberHasLine(fs *fstep, m string, u *unitCtx, line string) bool {
	if u != nil {
		return len(u.set[line]) > 0
	}
	return slices.ContainsFunc(c.runLines(fs, m, nil), func(l projection.Line) bool { return l.Name == line })
}

// ifrs17RALineNode is a per-line node over the groups' risk adjustment
// (of: [an ifrs17_ra step]): each line's risk adjustment and PV of
// outflows summed over its groups, and a scalar per line value gives one
// for. ifrs17_ra_ratio (§4): the ratio, 0 for a line with no outflows,
// whatever the method. ifrs17_ra_amount: the risk adjustment of a line
// valued by a supplied amount (the close's split of its change reads it on
// the steps of the analysis of change, ifrs17_ra_split).
func (c *compiler) ifrs17RALineNode(fs *fstep, id string, groups [][]string, deps []string, emit emitter, value func(IFRS17RALine) (float64, bool)) (string, error) {
	if len(groups) != 1 {
		c.requireInput(fs, fs.s.Derived.Fn+" reads the risk adjustment step (of: [ra])")
		return emit(missingNode(id, fs.missing))
	}
	name := fs.id
	return emit(rungraph.Node{ID: id, Deps: deps, Keep: true, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		sum := map[string]IFRS17RALine{}
		for _, d := range resolveIDs(in, groups[0]) {
			r, why := result(in[d])
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
			if r == nil || r.IFRS17RA == nil {
				continue
			}
			for l, x := range r.IFRS17RA.Lines {
				s := sum[l]
				s.RA += x.RA
				s.Outflows += x.Outflows
				s.Amount = s.Amount || x.Amount
				sum[l] = s
			}
		}
		out := &Result{}
		for _, l := range slices.Sorted(maps.Keys(sum)) {
			if v, ok := value(sum[l]); ok {
				out.Scalars = append(out.Scalars, runner.Scalar{Name: name, Level: runner.LevelLine, Owner: l, Value: v})
			}
		}
		return out, nil
	}})
}

// raRatio is a line's ratio of its risk adjustment to its PV of outflows
// (0 with no outflows).
func raRatio(l IFRS17RALine) (float64, bool) {
	if l.Outflows == 0 {
		return 0, true
	}
	return l.RA / l.Outflows, true
}

// raAmount is a line's risk adjustment when it is a supplied amount.
func raAmount(l IFRS17RALine) (float64, bool) { return l.RA, l.Amount }
