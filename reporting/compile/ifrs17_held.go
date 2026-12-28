package compile

// IFRS 17's reinsurance contracts held (IF6a; IFRS 17 60 to 70A, B119C to
// B119F). Paragraph numbers are IFRS 17's. A treaty is one group of
// contracts held per cohort and entity (held_groups.yaml), measured from
// its ceded columns of the same projections the underlying groups
// read (ifrs17_ceded collects them; nothing is projected again):
// ifrs17_fcf with side: ceded values the reinsurer's cash flows,
// ifrs17_ra with held: true sums the risk each underlying group transfers,
// and ifrs17_csm with held: true rolls the group's CSM with no floor and
// no loss component of its own, its loss-recovery component following the
// underlying groups' loss components.
//
// The held side's sign is an asset's: a held group's fulfillment cash
// flows are the PV of what the reinsurer pays (recoveries, allowances,
// the modco adjustment and the settlements) less the PV of the premiums
// paid to it, so the CSM at initial recognition, −(F + R), is positive
// for a net cost and negative for a net gain.

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// IFRS17SideCeded is ifrs17_fcf's side argument for the reinsurer's cash
// flows; IFRS17CededFn the collector held steps read the underlying
// groups' results through; IFRS17HeldPrefix the first part of every
// held group's label; IFRS17LossRecovery the held CSM step's part and
// balance holding the loss-recovery component.
const (
	IFRS17SideCeded    = "ceded"
	IFRS17CededFn      = "ifrs17_ceded"
	IFRS17HeldPrefix   = "held"
	IFRS17LossRecovery = "loss_recovery"
	IFRS17CoverageHeld = "held"
	// IFRS17HeldCSMBalance is the balance a held group's CSM is kept
	// under (the held CSM step's own value, the shipped plan's held_csm).
	IFRS17HeldCSMBalance = "held_csm"
)

// IFRS17HeldParts are the parts a held CSM step has beside IFRS17CSMParts.
var IFRS17HeldParts = []string{IFRS17LossRecovery}

// IFRS17Underlying is what one line of an underlying group gives the held
// group covering it, each the underlying group's item times the line's
// recovery share (the PV of its expected recoveries over the group's PV of
// claims and investment components, at the current curve): the losses on
// onerous contracts (Loss; NewLoss the part from initial recognition or
// contracts joining the group, 66A), the reversals and the allocations of
// the loss component, and the loss component at the close (B119F's cap).
type IFRS17Underlying struct {
	Loss, NewLoss, Reversal, Allocation, LC float64
}

func (u *IFRS17Underlying) add(o IFRS17Underlying) {
	u.Loss += o.Loss
	u.NewLoss += o.NewLoss
	u.Reversal += o.Reversal
	u.Allocation += o.Allocation
	u.LC += o.LC
}

// addUnderlying adds o (by line, then treaty) into m, made when nil.
func addUnderlying(m, o map[string]map[string]IFRS17Underlying) map[string]map[string]IFRS17Underlying {
	for l, byTreaty := range o {
		for k, x := range byTreaty {
			if m == nil {
				m = map[string]map[string]IFRS17Underlying{}
			}
			if m[l] == nil {
				m[l] = map[string]IFRS17Underlying{}
			}
			s := m[l][k]
			s.add(x)
			m[l][k] = s
		}
	}
	return m
}

// heldRowID is the row a record ceded to treaty is carried under in the
// held rule set (groups.csv): one per record and treaty, so a record ceded
// to two treaties is a member of a held group of each ("" for a record
// with no id).
func heldRowID(id, treaty string) string {
	if strings.TrimSpace(id) == "" {
		return ""
	}
	return id + "@" + treaty
}

// heldView is one treaty of a ceding line for the held rule set: the
// rules' view giving the line that treaty and its cohort, whether the
// treaty cedes an in-force record at the close (the projection's own rule,
// projection.CedesInforce) and the facts the grouping node's key holds.
type heldView struct {
	treaty string
	rules  *projection.UnitRules
	covers func(mp *projection.ModelPoint) bool
	key    string
}

// unitViews are a rule set's views by line (nil: the rule set itself, one
// membership per record).
type unitViews map[string][]heldView

// unitMember is one membership of a record: the rules it is assigned by
// and the row id it is carried under.
type unitMember struct {
	rules *projection.UnitRules
	id    string
}

// members are a record's memberships under rules: the record itself, or
// for the held rule set one per treaty of its line that cedes it.
func (v unitViews) members(rules *projection.UnitRules, line string, mp *projection.ModelPoint) []unitMember {
	if v == nil {
		return []unitMember{{rules: rules, id: mp.ID}}
	}
	var out []unitMember
	for _, h := range v[line] {
		if h.covers(mp) {
			out = append(out, unitMember{rules: h.rules, id: heldRowID(mp.ID, h.treaty)})
		}
	}
	return out
}

// keyText is the views' facts for the grouping node's key ("" for none).
func (v unitViews) keyText() string {
	var b strings.Builder
	for _, l := range slices.Sorted(maps.Keys(v)) {
		for _, h := range v[l] {
			b.WriteString(l + " " + h.key + "\n")
		}
	}
	return b.String()
}

// heldViews are the held rule set's views: for each ceding line, one per
// treaty, in the treaty file's order, giving the line the treaty's name
// and cohort. The cohort is the fiscal year of the treaty's effective
// date; with none, the cohort of the treaty's carried held group, else the
// fiscal year of the close.
func (c *compiler) heldViews(rules *projection.UnitRules) unitViews {
	carried := map[string]string{} // treaty, line -> cohort
	if c.carried != nil {
		for _, r := range c.carried.Rows() {
			if r.Rules != rules.Name {
				continue
			}
			if parts := strings.Split(r.Unit, "/"); len(parts) >= 3 && carried[parts[1]+"\x00"+r.Line] == "" {
				carried[parts[1]+"\x00"+r.Line] = parts[2]
			}
		}
	}
	valuation := c.model.Settings().ValuationDate
	out := unitViews{}
	for _, l := range c.model.Lines() {
		ts := c.model.Treaties(l.Name)
		if ts == nil {
			continue
		}
		ye, _ := c.yearEnd(l.Name)
		for _, t := range ts.Treaties {
			var cohort string
			switch e := t.Effective; {
			case e != nil && !e.ValuationDate:
				cohort = strconv.Itoa(projection.FiscalYear(e.Date, ye))
			case carried[t.Name+"\x00"+l.Name] != "":
				cohort = carried[t.Name+"\x00"+l.Name]
			default:
				cohort = strconv.Itoa(projection.FiscalYear(valuation, ye))
			}
			key := fmt.Sprintf("%s %s %s %v", t.Name, cohort, t.AppliesTo, t.AppliesToTreatyField)
			if e := t.Effective; e != nil && !e.ValuationDate {
				key += " from " + e.String() // where its scope is judged
			}
			out[l.Name] = append(out[l.Name], heldView{treaty: t.Name, covers: projection.CedesInforce(t, valuation),
				rules: rules.WithLineValues(l.Name, map[string]string{"treaty": t.Name, "treaty_cohort": cohort}),
				key:   key})
		}
	}
	return out
}

// heldTreatyOf is the treaty a held group's label names: its second part,
// held/<treaty>/<cohort>/<entity>. Its callers know the group is held
// (the held rule set's groups); "" for a text with no such part.
func heldTreatyOf(unit string) string {
	parts := strings.Split(unit, "/")
	if len(parts) < 3 || parts[0] != IFRS17HeldPrefix {
		return ""
	}
	return parts[1]
}

// ifrs17Known are the model's treaty names, which tell a cohort of
// reinsurance held's label from an issued cohort's of a block named held
// (IFRS17Known).
func (c *compiler) ifrs17Known() IFRS17Known {
	var k IFRS17Known
	for _, l := range c.model.Lines() {
		for _, t := range c.treatyNames(l.Name) {
			if !slices.Contains(k.Treaties, t) {
				k.Treaties = append(k.Treaties, t)
			}
		}
	}
	return k
}

// treatyNames are a line's treaties' names in its treaty file's order (none
// for a line under no treaty).
func (c *compiler) treatyNames(line string) []string {
	ts := c.model.Treaties(line)
	if ts == nil {
		return nil
	}
	return ts.Names()
}

// heldRules reports whether a rule set groups reinsurance held (it reads
// a line's treaty).
func heldRules(r *projection.UnitRules) bool { return r != nil && r.ReadsLine("treaty") }

// value is xs[t], 0 past its end.
func valueAt(xs []float64, t int) float64 {
	if t < len(xs) {
		return xs[t]
	}
	return 0
}

// IFRS17HeldFCF are the components of one treaty's cash flows with the
// reinsurer in an aggregate (its ceded columns, projection.TreatyAggregate)
// at the discount d, each column at the τ of its gross column as the ceded
// PVs take them (cededPresentValues): premiums, the premiums paid to the
// reinsurer (ceded and YRT premiums, at the premiums' τ, and the initial
// premium at the start of its month); claims, the recoveries of death
// benefits and rider claims, surrenders, annuity payments and
// annuitizations (the treaty's part of the ceded lapse at the horizon at
// the end of the last month), less the share nonPerformance gives the
// treaty (63); expenses, the allowances (at the premiums' τ), the modco
// adjustment and the recapture payment (at the end of the month) and the
// ceding commission (at the start). Coverage units, the underlying units
// ceded (b is the line's basis, the underlying units): a YRT treaty's,
// each month's underlying units times its ceded amount at risk over the
// amount at risk (AmountAtRisk); dated coinsurance, each policy's units
// times its share in that month; any other treaty's, the underlying units
// times the PV of its recoveries before non-performance over the PV of the
// aggregate's claims and investment components (its quota share when one
// rate). An aggregate without the treaty gives zeros.
func IFRS17HeldFCF(a *projection.Aggregate, d func(t int, tau float64) float64, b IFRS17Basis, nonPerformance func(treaty string) float64, treaty string) (IFRS17Values, error) {
	return ifrs17HeldFCFFor(a, d, b, nonPerformance, treaty, IFRS17PathMonths)
}

// ifrs17HeldFCFFor is IFRS17HeldFCF with paths of the first months months
// (all of the projection's when it has fewer).
func ifrs17HeldFCFFor(a *projection.Aggregate, d func(t int, tau float64) float64, b IFRS17Basis, nonPerformance func(treaty string) float64, treaty string, months int) (IFRS17Values, error) {
	tm, err := a.ColumnTiming()
	if err != nil {
		return IFRS17Values{}, err
	}
	gross, err := ifrs17FCFFor(a, d, b, months)
	if err != nil {
		return IFRS17Values{}, err
	}
	n := a.Len()
	months = min(n, months)
	v := IFRS17Values{}
	newIFRS17Paths(&v, months)
	grossClaims := gross.Claims + gross.InvestmentComponent
	// The horizon's ceded lapse is shared by the coinsurance treaties'
	// ceded surrenders in the last month (equally when none).
	lastSurr, nonYRT := 0.0, 0
	for _, ta := range a.ByTreaty {
		if !ta.IsYRT() {
			nonYRT++
			if n > 0 {
				lastSurr += valueAt(ta.Surrenders, n-1)
			}
		}
	}
	grossUnits := gross.Paths[IFRS17CoverageUnitsFuture]
	for _, ta := range a.ByTreaty {
		if ta.Name != treaty {
			continue
		}
		keep := 1 - nonPerformance(ta.Name)
		recovered := 0.0
		for t := range n {
			dt := func(tau float64) float64 { return d(t, tau) }
			claims := []projection.TimedFlow{{Amount: valueAt(ta.DeathBenefits, t) + valueAt(ta.RiderClaims, t), Tau: tm.DeathBenefits},
				{Amount: valueAt(ta.Surrenders, t), Tau: tm.Surrenders}, {Amount: valueAt(ta.AnnuityPayments, t), Tau: tm.AnnuityPayments},
				{Amount: valueAt(ta.Annuitizations, t), Tau: tm.Annuitizations}}
			premiums := (valueAt(ta.Premiums, t)+valueAt(ta.YRTPremiums, t))*dt(tm.Premiums) + valueAt(ta.InitialPremium, t)*dt(0)
			expenses := valueAt(ta.Allowances, t)*dt(tm.Premiums) + (valueAt(ta.ModcoAdjustment, t)+valueAt(ta.RecapturePayment, t))*dt(1) +
				valueAt(ta.CedingCommission, t)*dt(0)
			pv := projection.AtTiming(claims, dt)
			recovered += pv
			v.Premiums += premiums
			v.Claims += keep * pv
			v.Expenses += expenses
			if t < months {
				c := 0.0
				for _, f := range claims {
					c += f.Amount
				}
				v.Paths[IFRS17Premiums][t] += valueAt(ta.Premiums, t) + valueAt(ta.YRTPremiums, t) + valueAt(ta.InitialPremium, t)
				v.Paths[IFRS17Claims][t] += keep * c
				v.Paths[IFRS17Expenses][t] += valueAt(ta.Allowances, t) + valueAt(ta.ModcoAdjustment, t) + valueAt(ta.RecapturePayment, t) + valueAt(ta.CedingCommission, t)
			}
		}
		if !ta.IsYRT() && n > 0 && a.Horizon.CededPaid != 0 {
			share := 1 / float64(nonYRT)
			if lastSurr != 0 {
				share = valueAt(ta.Surrenders, n-1) / lastSurr
			}
			x := a.Horizon.CededPaid * share * (d(n-1, 1) - d(n-1, tm.Surrenders))
			recovered += x
			v.Claims += keep * x
		}
		// Coverage units.
		if ta.IsYRT() || ta.DatedCoverage != nil {
			for t := range n {
				u, err := coverageUnitsAt(a, b, t)
				if err != nil {
					return IFRS17Values{}, err
				}
				if cover := ta.DatedCoverage; cover != nil {
					switch b.CoverageUnits {
					case "death_benefit":
						u = cover.DeathBenefit[t]
					case "policies":
						u = cover.Policies[t]
					case "account_value":
						u = cover.AccountValue[t]
					case "annuity_payment":
						u = ta.AnnuityPayments[t]
					case "premium":
						u = ta.Premiums[t]
					}
				} else if aar := valueAt(ta.AmountAtRisk, t); aar > 0 {
					u *= valueAt(ta.NAR, t) / aar
				} else {
					u = 0
				}
				du := u
				if !b.UndiscountedUnits {
					du = u * d(t, 0)
				}
				v.CoverageUnits += du
				v.CUBands[cuBand(t)] += du
				if t < months {
					v.Paths[IFRS17CoverageUnitsFuture][t] += u
				}
			}
			continue
		}
		share := 0.0
		if grossClaims != 0 {
			share = recovered / grossClaims
		}
		v.CoverageUnits += share * gross.CoverageUnits
		for i := range v.CUBands {
			v.CUBands[i] += share * gross.CUBands[i]
		}
		for t := range grossUnits {
			v.Paths[IFRS17CoverageUnitsFuture][t] += share * grossUnits[t]
		}
	}
	return v, nil
}

// nonPerformance is the share of a treaty's expected recoveries lost
// (the valuation file's ifrs17: treaties: <treaty>: non_performance).
func (c *compiler) nonPerformance(treaty string) float64 {
	return c.setup.IFRS17.Treaty(treaty).NonPerformance
}

// ifrs17HeldLineMean is a line's components of one treaty
// (IFRS17HeldFCF) at the curve plus spread, the mean over its scenarios'
// projections.
func ifrs17HeldLineMean(vs []*runner.LineValue, spots []float64, spread float64, b IFRS17Basis, np func(string) float64, treaty string, months int) (IFRS17Values, error) {
	return ifrs17LineMeanBy(vs, spots, spread, func(a *projection.Aggregate, d func(int, float64) float64) (IFRS17Values, error) {
		return ifrs17HeldFCFFor(a, d, b, np, treaty, months)
	})
}

// noNonPerformance is a non-performance of 0 for every treaty: the
// recoveries before it, what a treaty's share of the claims is measured
// on (the coverage units, the loss recovered).
func noNonPerformance(string) float64 { return 0 }

// ifrs17CededNode is the collector the held steps read the underlying
// groups' results through (a step per unit of one rule set reads no step
// per unit of another): of: the steps per unit it collects (a run, an
// ifrs17_ra step, an ifrs17_csm step), each unit's results kept apart for
// a run (Collected), the risk adjustment's held parts by line
// (IFRS17RA.Lines' Held) and the CSM's IFRS17Underlying summed by line.
func (c *compiler) ifrs17CededNode(fs *fstep, id string, groups [][]string, deps []string, emit emitter) (string, error) {
	if len(groups) == 0 {
		c.requireInput(fs, IFRS17CededFn+" reads the steps per cohort it collects (of: [base, ra] or [csm])")
		return emit(missingNode(id, fs.missing))
	}
	return emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		out := &Result{}
		for _, g := range groups {
			for _, d := range resolveIDs(in, g) {
				r, why := result(in[d])
				if why != "" {
					return &Result{NotComputed: why}, nil
				}
				if r == nil {
					continue
				}
				if len(r.Lines) > 0 {
					out.Collected = append(out.Collected, r.Lines)
				}
				if r.IFRS17RA != nil {
					if out.IFRS17RA == nil {
						out.IFRS17RA = &IFRS17RAValues{Lines: map[string]IFRS17RALine{}}
					}
					for l, x := range r.IFRS17RA.Lines {
						s := out.IFRS17RA.Lines[l]
						for k, h := range x.Held {
							if s.Held == nil {
								s.Held = map[string]float64{}
							}
							s.Held[k] += h
						}
						out.IFRS17RA.Lines[l] = s
					}
				}
				if r.IFRS17CSM != nil {
					out.IFRS17Underlying = addUnderlying(out.IFRS17Underlying, r.IFRS17CSM.Underlying)
				}
			}
		}
		return out, nil
	}})
}

// heldLines are the treaty of the held group u and the lines whose
// records are in it, sorted, and why it cannot be valued: a line's records
// in more than one held group of the same treaty (a treaty's ceded flows
// are the line's, not a record's).
func heldLines(u *unitCtx) (string, []string, string) {
	if u == nil {
		return "", nil, "a cohort of reinsurance held is valued per cohort (per: \"unit:<step>\")"
	}
	treaty := heldTreatyOf(u.name)
	var out []string
	for _, l := range slices.Sorted(maps.Keys(u.set)) {
		if len(u.set[l]) == 0 {
			continue
		}
		same := 0
		for _, o := range u.lineUnits[l] {
			if heldTreatyOf(o) == treaty {
				same++
			}
		}
		if same > 1 {
			return "", nil, fmt.Sprintf("the records of %s are in more than one cohort of reinsurance held under %s", l, treaty)
		}
		out = append(out, l)
	}
	return treaty, out, ""
}

// ifrs17HeldRANode is ifrs17_ra with held: true for the held group u:
// of: [the collector of the underlying groups' risk adjustments]; the
// group's risk adjustment is the risk its lines' underlying groups
// transfer (IFRS17RALine.Held summed over its lines), never below 0. The
// underlying groups are each one diversification unit (no diversification
// across groups), so the held amounts add up.
func (c *compiler) ifrs17HeldRANode(fs *fstep, m string, u *unitCtx, id string, deps []string, emit emitter) (string, error) {
	treaty, lines, why := heldLines(u)
	if len(fs.s.Of) != 1 {
		c.requireInput(fs, "ifrs17_ra with held: true reads the collector of the underlying cohorts' risk adjustments (of: [ceded])")
		return emit(missingNode(id, fs.missing))
	}
	ids, _ := c.depsOne(fs, m, fs.s.Of[0], unitName(u))
	level, owner := MemberOwner(m)
	name := fs.id
	return emit(rungraph.Node{ID: id, Deps: deps, Keep: true, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		if why != "" {
			return &Result{NotComputed: "not computed: " + why}, nil
		}
		v := &IFRS17RAValues{Losses: map[string]float64{}, Lines: map[string]IFRS17RALine{}}
		for _, d := range resolveIDs(in, ids) {
			r, why := result(in[d])
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
			if r == nil || r.IFRS17RA == nil {
				continue
			}
			for _, l := range lines {
				x := r.IFRS17RA.Lines[l].Held[treaty]
				s := v.Lines[l]
				s.RA += x
				v.Lines[l] = s
				v.RA += x
			}
		}
		v.RA = math.Max(0, v.RA)
		return &Result{Scalars: []runner.Scalar{{Name: name, Level: level, Owner: owner, Value: v.RA}}, IFRS17RA: v}, nil
	}})
}

// IFRS17HeldInformation is the close's line for a held group's CSM at
// initial recognition: the premiums paid to the reinsurer before the
// close are not separated from the cash flows after it (P₀ = 0).
func IFRS17HeldInformation(unit string) string {
	return fmt.Sprintf("IFRS 17: the %s is initially recognized with no cash flows before the close: premiums paid to the reinsurer before the close are not taken out.", GroupLabelWords(unit))
}
