package runner

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/numeric"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// Aggregation levels (VB01_3c): every result carries its level (line,
// block, entity, consolidation) and is built from the level below by a
// declared function, with allocation back down by a driver. Two kinds of
// aggregate: monthly streams (projection.Aggregate, summed by structure on
// clones: BlockStreams, EntityStreams; only sum applies to a stream) and
// scalars (Scalar, built by Compose, allocated by Allocate). The reporting
// tree's compose steps and allocate_to call these; nothing sums by hand.
// Aggregation never projects: it reads the lines' results as projected.

// Level is the level a result is at.
type Level int

// The levels, lowest first.
const (
	LevelLine Level = iota
	LevelBlock
	LevelEntity
	LevelConsolidation
)

// LevelRecord is a record's (a policy's), below every level: only an
// allocation by a step's per-record values gives one (Allocate, driver
// step:<id>; VM-20 2.C, US4).
const LevelRecord Level = -1

// String is the level's word in the plan format (a plan's product is
// LevelLine).
func (l Level) String() string {
	switch l {
	case LevelRecord:
		return "record"
	case LevelLine:
		return "line"
	case LevelBlock:
		return "block"
	case LevelEntity:
		return "entity"
	case LevelConsolidation:
		return "consolidation"
	}
	return "level(" + strconv.Itoa(int(l)) + ")"
}

// Scalar is one number at a level: a BEL, a reserve, a charge. Owner is the
// line, block, entity or consolidation it belongs to; Scenario the scenario
// it is on (0 for the run's one, or for a statistic over scenarios);
// Provenance the ids (ID) of the scalars it was built from.
type Scalar struct {
	Name       string
	Level      Level
	Owner      string
	Value      float64
	Scenario   int
	Provenance []string
}

// ID is the scalar's id, as Provenance lists it:
// <level>:<owner>:<name>, with #<scenario> for a scenario other than 0.
func (s Scalar) ID() string {
	id := s.Level.String() + ":" + s.Owner + ":" + s.Name
	if s.Scenario != 0 {
		id += "#" + strconv.Itoa(s.Scenario)
	}
	return id
}

// ComposeFunctions are the functions Compose knows, in the plan format's
// words.
var ComposeFunctions = []string{"sum", "sum_no_offset", "max", "mean", "cte", "tail_average", "correlation"}

// AllocationDrivers are the drivers Allocate knows; beside them, a step's
// per-record values (StepDriver).
var AllocationDrivers = []string{"bel", "nar", "account_value", "specified"}

// StepDriverPrefix starts a driver read from a step's per-record values,
// step:<id> (VM-20 2.C's minimum NPR, US4): Allocate's members are then
// records, at LevelRecord, whatever the total's level.
const StepDriverPrefix = "step:"

// StepDriver reports whether driver is a step's per-record values
// (step:<id>, an id given).
func StepDriver(driver string) bool {
	id, ok := strings.CutPrefix(driver, StepDriverPrefix)
	return ok && strings.TrimSpace(id) != ""
}

// ComposeArgs are a compose step's own arguments: the result's name, level,
// owner and scenario, and the function's parameter where it takes one.
type ComposeArgs struct {
	Name     string
	Level    Level
	Owner    string
	Scenario int
	// CTELevel is cte's level, in [0, 1) (0.70 for CTE70).
	CTELevel float64
	// Tail is tail_average's count of largest values.
	Tail int
	// Correlation is correlation's matrix, in the members' order, as the
	// plan's matrix file gives it (the package's, never shipped here).
	Correlation [][]float64
	// Eliminate are the ids (Scalar.ID) of members sum subtracts instead
	// of adding: a consolidation's intercompany members (VB01_4c), such as
	// an assumed line's reserve, or a ceding line's reserve credit given as
	// a negative scalar to add it back. Only sum takes it, and each id must
	// be a member's.
	Eliminate []string
}

// Compose builds one scalar from in by the function fn: sum (less the
// members args.Eliminate names: a consolidation's intercompany members), sum_no_offset,
// max (the binding member alone in the provenance), mean, cte, tail_average
// or correlation (numeric's statistics). Every other function is an error
// naming the known ones.
//
// sum_no_offset is for requirements, positive by convention (a standalone
// block's BEL is the assets it requires): it is the sum of the members'
// values each floored at zero, so the floor bites only on a member whose
// value is negative (a surplus), and such a member contributes zero, never
// a credit to another member. A member's deficit against what its own
// account holds is its own scalar (Deficits).
func Compose(fn string, args ComposeArgs, in []Scalar) (Scalar, error) {
	out := Scalar{Name: args.Name, Level: args.Level, Owner: args.Owner, Scenario: args.Scenario}
	if !slices.Contains(ComposeFunctions, fn) {
		return out, fmt.Errorf("compose: unknown function %q: the functions are %s", fn, strings.Join(ComposeFunctions, ", "))
	}
	if len(in) == 0 {
		return out, fmt.Errorf("compose %s: %s has no members", fn, out.ID())
	}
	values := make([]float64, len(in))
	for i, s := range in {
		if math.IsNaN(s.Value) || math.IsInf(s.Value, 0) {
			return out, fmt.Errorf("compose %s: member %s is %g, not a finite number", fn, s.ID(), s.Value)
		}
		values[i] = s.Value
	}
	ids := func() []string {
		p := make([]string, len(in))
		for i, s := range in {
			p[i] = s.ID()
		}
		return p
	}
	if len(args.Eliminate) > 0 {
		if fn != "sum" {
			return out, fmt.Errorf("compose %s: %s: only sum eliminates members", fn, out.ID())
		}
		for _, e := range args.Eliminate {
			if !slices.ContainsFunc(in, func(s Scalar) bool { return s.ID() == e }) {
				return out, fmt.Errorf("compose sum: %s: eliminates %s, which is not a member", out.ID(), e)
			}
		}
	}
	var err error
	switch fn {
	case "sum":
		for i, v := range values {
			if slices.Contains(args.Eliminate, in[i].ID()) {
				out.Value -= v
			} else {
				out.Value += v
			}
		}
		out.Provenance = ids()
	case "sum_no_offset":
		for _, v := range values {
			out.Value += max(v, 0)
		}
		out.Provenance = ids()
	case "max":
		v, i := numeric.Max(values)
		out.Value, out.Provenance = v, []string{in[i].ID()}
	case "mean":
		out.Value, out.Provenance = numeric.Mean(values), ids()
	case "cte":
		out.Value, err = numeric.CTE(values, args.CTELevel)
		out.Provenance = ids()
	case "tail_average":
		out.Value, err = numeric.TailAverage(values, args.Tail)
		out.Provenance = ids()
	case "correlation":
		out.Value, err = numeric.CorrelationAggregate(values, args.Correlation)
		out.Provenance = ids()
	}
	if err != nil {
		return out, fmt.Errorf("compose %s: %s: %w", fn, out.ID(), err)
	}
	return out, nil
}

// Deficits are sum_no_offset's members' deficits, each its own scalar
// (<name>_deficit, at the member's level and owner): what a member requires
// beyond what its own account holds (held, by owner; a member not in held
// holds nothing it is measured against and has no deficit). A member whose
// requirement its account covers, or whose value is a surplus, has none:
// a standalone block's shortfall is never covered from elsewhere.
func Deficits(in []Scalar, held map[string]float64) []Scalar {
	var out []Scalar
	for _, s := range in {
		h, ok := held[s.Owner]
		if !ok || s.Value <= h {
			continue
		}
		out = append(out, Scalar{Name: s.Name + "_deficit", Level: s.Level, Owner: s.Owner, Value: s.Value - h,
			Scenario: s.Scenario, Provenance: []string{s.ID()}})
	}
	return out
}

// Allocate splits total down to members pro rata to driver: bel, nar and
// account_value are the members' own month-0 values, specified a table the
// plan gives; values holds them by member, whichever the driver. The
// members' scalars are a level below total's, named as total, with total
// in their provenance. An unknown driver, a member with no value, a total
// at line level, and, with two or more members, a driver summing to zero
// or less (numeric's AllocateByDriver) are errors. One member takes the
// whole total. With a step's per-record values (step:<id>) the members are
// records and their scalars at LevelRecord, from a total at any level.
func Allocate(total Scalar, members []string, driver string, values map[string]float64) ([]Scalar, error) {
	records := StepDriver(driver)
	if !records && !slices.Contains(AllocationDrivers, driver) {
		return nil, fmt.Errorf("allocate: unknown driver %q: the drivers are %s, or step:<id>", driver, strings.Join(AllocationDrivers, ", "))
	}
	if total.Level == LevelLine && !records {
		return nil, fmt.Errorf("allocate %s: a line-level result has no level below to allocate to", total.ID())
	}
	if len(members) == 0 {
		return nil, fmt.Errorf("allocate %s: no members", total.ID())
	}
	drivers := make([]float64, len(members))
	for i, m := range members {
		v, ok := values[m]
		if !ok {
			return nil, fmt.Errorf("allocate %s by %s: member %s has no %s value", total.ID(), driver, m, driver)
		}
		drivers[i] = v
	}
	parts, err := numeric.AllocateByDriver(total.Value, drivers)
	if len(members) == 1 && !math.IsNaN(total.Value) && !math.IsInf(total.Value, 0) {
		// One member takes the whole total, whatever its driver's sign: a
		// single block's share of its entity is all of it, exactly
		// (VB01_12e; a negative BEL allocates).
		parts, err = []float64{total.Value}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("allocate %s by %s: %w", total.ID(), driver, err)
	}
	level := total.Level - 1
	if records {
		level = LevelRecord
	}
	out := make([]Scalar, len(members))
	for i, m := range members {
		out[i] = Scalar{Name: total.Name, Level: level, Owner: m, Value: parts[i], Scenario: total.Scenario,
			Provenance: []string{total.ID()}}
	}
	return out, nil
}

// errNoLines is the error of a stream sum over no lines.
var errNoLines = errors.New("no lines")

// sumStreams merges the named lines' aggregates, in order, on a new
// aggregate (the inputs are never changed): the company total's rule
// (addAggregate). Lines missing from lines are skipped.
func sumStreams(lines map[string]*projection.Aggregate, names []string) (*projection.Aggregate, error) {
	var out *projection.Aggregate
	for _, n := range names {
		a := lines[n]
		if a == nil {
			continue
		}
		if out == nil {
			out = projection.NewAggregate(a.Len())
		}
		out.Merge(a)
	}
	if out == nil {
		return nil, errNoLines
	}
	return out, nil
}

// BlockStreams are each block's monthly streams, by block name: the sum of
// its lines' aggregates (lines, by line name, as the company holds them),
// merged in the run's line order (order) on a new aggregate. A block none
// of whose lines is in lines has none.
func BlockStreams(lines map[string]*projection.Aggregate, st *projection.Structure, order []string) map[string]*projection.Aggregate {
	out := map[string]*projection.Aggregate{}
	if st == nil {
		return out
	}
	for _, b := range st.Blocks {
		if a, err := sumStreams(lines, inOrder(order, b.Lines)); err == nil {
			out[b.Name] = a
		}
	}
	return out
}

// EntityStreams are each entity's monthly streams, by entity name: the sum
// of the aggregates of the lines in its blocks. The lines merge in the
// run's line order (order), not block by block, because the company total
// merges in that order: an entity holding every line equals the company
// total to the bit.
func EntityStreams(lines map[string]*projection.Aggregate, st *projection.Structure, order []string) map[string]*projection.Aggregate {
	out := map[string]*projection.Aggregate{}
	if st == nil {
		return out
	}
	for _, e := range st.Entities {
		if a, err := sumStreams(lines, inOrder(order, entityLines(st, e.Name))); err == nil {
			out[e.Name] = a
		}
	}
	return out
}

// ConsolidationStreams are the consolidation's monthly streams: the sum of
// the entity streams (EntityStreams) less the intercompany deals (VB01_4c,
// decision D12): each deal's assumed lines are removed and its ceding
// lines' ceded flows under its treaties (ByTreaty) are added back, so the
// consolidated result holds the ceding lines' gross business once and the
// assumed lines' own figures nowhere (they are reconciled, never used to
// adjust: intercompany_reconciliation.csv).
//
// It is computed as that sum taken directly, not by subtracting from it:
// the lines of every entity merge in the run's line order (order), the
// assumed lines left out and each ceding line merged as a copy without its
// intercompany treaties (withoutTreaties), so a removed amount leaves no
// rounding behind and a ceding line ceding only intercompany equals its
// gross line to the bit. A ceding line that also cedes under a treaty
// outside the intercompany deals keeps that treaty's PVs, kept per treaty
// (TreatyAggregate.PV, VB01_13a). Nil when no line of an entity is in
// lines.
func ConsolidationStreams(lines map[string]*projection.Aggregate, st *projection.Structure, order []string, deals []*IntercompanyDeal) (out *projection.Aggregate) {
	if st == nil {
		return nil
	}
	assumed := map[string]bool{}
	ceded := map[string][]string{} // ceding line → its intercompany treaties
	for _, d := range deals {
		for _, a := range d.Assumed {
			assumed[a] = true
		}
		for _, c := range d.Ceding {
			for _, t := range d.Treaties {
				if !slices.Contains(ceded[c], t) {
					ceded[c] = append(ceded[c], t)
				}
			}
		}
	}
	var all []string
	for _, e := range st.Entities {
		all = append(all, entityLines(st, e.Name)...)
	}
	for _, n := range inOrder(order, all) {
		a := lines[n]
		if a == nil || assumed[n] {
			continue
		}
		if ts := ceded[n]; len(ts) > 0 {
			a = withoutTreaties(a, ts)
		}
		if out == nil {
			out = projection.NewAggregate(a.Len())
		}
		out.Merge(a)
	}
	return out
}

// withoutTreaties is a copy of a without the named treaties: their ceded
// flows taken out of the totals over every treaty (the reserve credit too
// for a coinsurance treaty) and their ByTreaty entries dropped. With no
// treaty left the reinsurance totals are set to zero, PVs included, so
// they hold no rounding; with one left the PVs of reinsurance are the
// sum of the treaties left (TreatyAggregate.PV, VB01_13a), added, not
// subtracted.
func withoutTreaties(a *projection.Aggregate, names []string) (c *projection.Aggregate) {
	c = a.Clone()
	var keep []*projection.TreatyAggregate
	for _, ta := range c.ByTreaty {
		if !slices.Contains(names, ta.Name) {
			keep = append(keep, ta)
			continue
		}
		pairs := [][2][]float64{
			{c.CededPremiums, ta.Premiums}, {c.Allowances, ta.Allowances}, {c.CededDeathBenefits, ta.DeathBenefits},
			{c.CededSurrenders, ta.Surrenders}, {c.CededAnnuityPayments, ta.AnnuityPayments}, {c.CededAnnuitizations, ta.Annuitizations},
			{c.CededRiderClaims, ta.RiderClaims}, {c.YRTPremiums, ta.YRTPremiums}, {c.ModcoAdjustment, ta.ModcoAdjustment},
			{c.CededReserves, ta.ReserveEOM}, {c.RecapturePayments, ta.RecapturePayment}, {c.InitialPremiums, ta.InitialPremium},
			{c.CedingCommissions, ta.CedingCommission},
		}
		if ta.Form == reinsurance.Coinsurance {
			pairs = append(pairs, [2][]float64{c.ReserveCredit, ta.ReserveEOM})
			c.OpeningReserveCredit -= ta.OpeningCededReserve
		}
		for _, p := range pairs {
			for m := range min(len(p[0]), len(p[1])) {
				p[0][m] -= p[1][m]
			}
		}
		c.OpeningCededReserve -= ta.OpeningCededReserve
		c.OpeningYRTCredit -= ta.OpeningYRTCredit
	}
	c.ByTreaty = keep
	if len(keep) > 0 {
		// A treaty outside the intercompany deals remains: there is no
		// per-treaty opening recapture field, so OpeningRecapturePayments
		// and the Recaptures and Inception flags are left as they are.
		// structure_summary's measures do not read them.
		var pv projection.TreatyPVs
		for _, ta := range keep {
			pv.Add(ta.PV)
		}
		c.PV.Ceded, c.PV.YRTPremiums, c.PV.ModcoAdjustment, c.PV.ReinsuranceSettlements = pv.Ceded, pv.YRTPremiums, pv.ModcoAdjustment, pv.ReinsuranceSettlements
		return c
	}
	for _, col := range [][]float64{c.CededPremiums, c.Allowances, c.CededDeathBenefits, c.CededSurrenders, c.CededAnnuityPayments,
		c.CededAnnuitizations, c.CededRiderClaims, c.YRTPremiums, c.ModcoAdjustment, c.CededReserves, c.ReserveCredit,
		c.RecapturePayments, c.InitialPremiums, c.CedingCommissions} {
		clear(col)
	}
	c.OpeningCededReserve, c.OpeningReserveCredit, c.OpeningRecapturePayments, c.OpeningYRTCredit = 0, 0, 0, 0
	c.Recaptures, c.Inception = false, false
	c.PV.Ceded = projection.FlowPVs{}
	c.PV.YRTPremiums, c.PV.ModcoAdjustment, c.PV.ReinsuranceSettlements = 0, 0, 0
	return c
}

// eliminatedAmounts are, per money measure ms, the amount the consolidation
// cons removes from the entities' sum (VB01_12e, Q61): the entities' values
// added in the structure's order, less the consolidation's. With no line in
// any entity they are blank.
func eliminatedAmounts(ms []summaryMeasure, st *projection.Structure, entities map[string]*projection.Aggregate, cons *projection.Aggregate) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		sum, any := 0.0, false
		for _, e := range st.Entities {
			if a := entities[e.Name]; a != nil {
				sum += m.num(a)
				any = true
			}
		}
		if !any {
			continue
		}
		if cons != nil {
			sum -= m.num(cons)
		}
		out[i] = ff6(sum)
	}
	return out
}

// entityLines are the lines of an entity's blocks, in block order.
func entityLines(st *projection.Structure, entity string) []string {
	var out []string
	for _, b := range st.Blocks {
		if b.Entity == entity {
			out = append(out, b.Lines...)
		}
	}
	return out
}

// inOrder is the names in set, in order's order (a name not in order is
// left out).
func inOrder(order, set []string) []string {
	var out []string
	for _, n := range order {
		if slices.Contains(set, n) {
			out = append(out, n)
		}
	}
	return out
}

// structureSummaryMeasures are structure_summary.csv's money columns: the
// opening values and present values of aggregate_summary.csv, at month 0.
var structureSummaryMeasures = []string{"opening_reserve", "opening_cash_value", "opening_reserve_net_of_all_reinsurance",
	"opening_reserve_net_of_coinsurance", "pv_premiums", "pv_death_benefits", "pv_surrenders", "pv_annuity_payments",
	"pv_annuitizations", "pv_expenses", "pv_commissions", "pv_total_outgo", "pv_outgo_less_premiums", "pv_net_after_reinsurance"}

// writeStructureSummary writes structure_summary.csv in the company folder
// dir: one row per block, then one per entity, with its level, name,
// entity, fungibility, lines and segment, and the money columns of its
// streams (BlockStreams, EntityStreams over the company's lines); with two
// or more entities, then a consolidation row (ConsolidationStreams over the
// intercompany deals), per money measure an eliminated_<measure> column
// holding the amount the consolidation removes (the entities' sum less the
// consolidation, on the consolidation row only; VB01_12e) and an eliminated
// column naming what it eliminates. A block
// or entity with no line in the company has its money columns blank.
//
// With asset segments (statements, the company's; VB01_4e) the money
// columns are followed by segment_short_by: how far a standalone block's
// account falls short of its opening liabilities at the valuation date (0
// when it does not; blank for a pooled block, an entity and the
// consolidation). The eliminated column, when there is one, stays last.
func writeStructureSummary(dir string, company projection.RunResult, st *projection.Structure, lines []projection.Line, deals []*IntercompanyDeal, statements []*financials.Statement, log io.Writer) error {
	order := make([]string, len(lines))
	for i, l := range lines {
		order[i] = l.Name
	}
	blocks := BlockStreams(company.Groups, st, order)
	entities := EntityStreams(company.Groups, st, order)
	ms := measures(structureSummaryMeasures...)
	money := func(a *projection.Aggregate) []string {
		if a == nil {
			return make([]string, len(ms))
		}
		return measureValues(ms, a)
	}
	header := append([]string{"level", "name", "entity", "fungibility", "lines", "segment"}, measureNames(ms)...)
	segmented := slices.ContainsFunc(statements, func(s *financials.Statement) bool { return s.Group == projection.TotalGroup && len(s.Segments) > 0 })
	if segmented {
		header = append(header, "segment_short_by")
	}
	// With two or more entities, a consolidation row closes the file, and
	// an eliminated column says what it eliminates (VB01_4c).
	consolidated := len(st.Entities) >= 2
	if consolidated {
		for _, m := range ms {
			header = append(header, "eliminated_"+m.name)
		}
		header = append(header, "eliminated")
	}
	extra := func(row []string) []string {
		if consolidated {
			return append(row, make([]string, len(ms)+1)...)
		}
		return row
	}
	return writeCSV(filepath.Join(dir, "structure_summary.csv"), header, func(w *csv.Writer) error {
		for _, b := range st.Blocks {
			row := append([]string{LevelBlock.String(), b.Name, b.Entity, b.Fungibility, strings.Join(inOrder(order, b.Lines), ";"), b.Segment},
				money(blocks[b.Name])...)
			if segmented {
				short := ""
				if g := segmentResult(statements, b.Segment); g != nil && g.Standalone {
					short = ff6(g.Short)
				}
				row = append(row, short)
			}
			w.Write(extra(row))
		}
		for _, e := range st.Entities {
			row := append([]string{LevelEntity.String(), e.Name, e.Name, "", strings.Join(inOrder(order, entityLines(st, e.Name)), ";"), ""},
				money(entities[e.Name])...)
			if segmented {
				row = append(row, "")
			}
			w.Write(extra(row))
		}
		if !consolidated {
			return nil
		}
		cons := ConsolidationStreams(company.Groups, st, order, deals)
		values := money(cons)
		removed := eliminatedAmounts(ms, st, entities, cons)
		var in []string
		for _, e := range st.Entities {
			in = append(in, entityLines(st, e.Name)...)
		}
		var elim []string
		for _, d := range deals {
			in = slices.DeleteFunc(in, func(l string) bool { return slices.Contains(d.Assumed, l) })
			elim = append(elim, fmt.Sprintf("%s: assumed lines %s removed; treaties %s of %s added back", d.Name,
				strings.Join(d.Assumed, ";"), strings.Join(d.Treaties, ";"), strings.Join(inOrder(order, d.Ceding), ";")))
		}
		row := append([]string{LevelConsolidation.String(), LevelConsolidation.String(), "", "", strings.Join(inOrder(order, in), ";"), ""},
			values...)
		if segmented {
			row = append(row, "")
		}
		row = append(row, removed...)
		w.Write(append(row, strings.Join(elim, " / ")))
		return nil
	})
}
