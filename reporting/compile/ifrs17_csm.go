package compile

// IFRS 17's contractual service margin and loss component per group (IF3a):
// measured at initial recognition (38, 47), then rolled forward at each
// later close from the prior close (44, 48–52, B96–B100, B119): accreted at
// the locked-in curve, adjusted for the changes in fulfillment cash flows
// that relate to future service as the analysis of change's rungs give
// them (each rung changes one input), and released by coverage units. The
// economic rung never adjusts it (B97(a)). Paragraph numbers are IFRS 17's.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/scenarios"
)

// IFRS17CSMFn is the compose function of the CSM step.
const IFRS17CSMFn = "ifrs17_csm"

// The CSM step's parts (<step>.<part>): its two balances and the items of
// its roll-forward, each in the sign of a change to the balance it moves.
// The CSM at the close is the opening CSM plus new, accretion,
// model_setup, experience, non_economic, premium_experience and
// investment_component_experience, less lc_reversal, plus
// loss_on_onerous, less release; the loss component is the opening one
// less lc_reversal, plus loss_on_onerous, less lc_allocation. At initial
// recognition new is minus the fulfillment cash flows net of the cash
// before the close (a CSM when positive; when negative the loss is
// loss_on_onerous); at a later close it is the change for contracts
// joining the group.
const (
	IFRS17CSMPart          = "csm"
	IFRS17LossComponent    = "loss_component"
	IFRS17CSMNew           = "new"
	IFRS17CSMAccretion     = "accretion"
	IFRS17CSMModelSetup    = "model_setup"
	IFRS17CSMExperience    = "experience"
	IFRS17CSMNonEconomic   = "non_economic"
	IFRS17CSMPremiumExp    = "premium_experience"
	IFRS17CSMInvCompExp    = "investment_component_experience"
	IFRS17CSMLCReversal    = "lc_reversal"
	IFRS17CSMLossOnOnerous = "loss_on_onerous"
	IFRS17CSMLCAllocation  = "lc_allocation"
	IFRS17CSMRelease       = "release"
	// The statements' parts (IF4): the risk adjustment's share of
	// lc_allocation (the rest is the expected claims and expenses'), the
	// insurance acquisition cash flows not yet recovered in revenue at the
	// close and those recovered in the period (B125), and the accumulated
	// other comprehensive income of a group under the OCI option (B131).
	IFRS17CSMLCAllocRA      = "lc_allocation_ra"
	IFRS17AcqUnrecovered    = "acquisition_unrecovered"
	IFRS17OutstandingClaims = "outstanding_claims"
	// IFRS17LRCBalance is a group's liability for remaining coverage among
	// the balances a close writes (plan.yaml's close step).
	IFRS17LRCBalance     = "lrc"
	IFRS17AcqRecovery    = "acquisition_recovery"
	IFRS17OCIAccumulated = "oci_accumulated"
)

// IFRS17CSMRollParts are the CSM step's two balances and the items of its
// roll-forward, in order; IFRS17CSMParts all its parts (those the
// statements add after them).
var (
	IFRS17CSMRollParts = []string{IFRS17CSMPart, IFRS17LossComponent, IFRS17CSMNew, IFRS17CSMAccretion, IFRS17CSMModelSetup, IFRS17CSMExperience,
		IFRS17CSMNonEconomic, IFRS17CSMPremiumExp, IFRS17CSMInvCompExp, IFRS17CSMLCReversal, IFRS17CSMLossOnOnerous, IFRS17CSMLCAllocation, IFRS17CSMRelease}
	IFRS17CSMParts = append(slices.Clone(IFRS17CSMRollParts), IFRS17CSMLCAllocRA, IFRS17AcqUnrecovered, IFRS17AcqRecovery, IFRS17OCIAccumulated, IFRS17OutstandingClaims)
)

// ifrs17CSMFunction declares ifrs17_csm (it takes absent reads: a group
// with no opening is new); its node is ifrs17CSMNode, which reads each
// group's context, so Run is never called.
var ifrs17CSMFunction = ReadsFunction{
	Spec: plan.FuncSpec{Name: IFRS17CSMFn, TakesAbsent: true, Args: []plan.ArgSpec{{Name: "held", Kind: plan.ArgBool}}},
	Run: func([]Read, map[string]any) (float64, error) {
		return 0, errors.New("ifrs17_csm is valued per cohort by its own node")
	},
}

// csmPartNode is the node of a CSM member's part (id the member's node):
// the member's own node for csm (the step's value), else <id>/<part>; id
// itself for no part.
func csmPartNode(id, part string) string {
	if part == "" || part == IFRS17CSMPart {
		return id
	}
	return id + "/" + part
}

// ifrs17CSMPart reports whether t is an ifrs17_csm step and whether part
// is one of its parts.
func ifrs17CSMPart(t *fstep, part string) (isCSM, known bool) {
	if t == nil || t.s.Compose == nil || t.s.Compose.Fn != IFRS17CSMFn {
		return false, false
	}
	if held, _ := t.s.Compose.Args["held"].(bool); held && slices.Contains(IFRS17HeldParts, part) {
		return true, true
	}
	return true, slices.Contains(IFRS17CSMParts, part)
}

// IFRS17CSMValues are a group's CSM and loss component at the close and
// the items of its roll-forward (by part name), and whether the group is
// measured at initial recognition at this close; and the group's facts
// ifrs17_cohorts.csv shows beside them: the group, its lines, its
// fulfillment cash flows at the locked-in curve, risk adjustment and
// future coverage units at the close, and its locked-in curve's file hash.
type IFRS17CSMValues struct {
	Items   map[string]float64
	Initial bool
	// Months are the months from the prior close (0 at initial
	// recognition); Statement the group's statement items of the period
	// (IF4); RA what the disclosures say of its risk adjustment.
	Months    int
	Statement *IFRS17GroupStatement
	RAFacts   IFRS17RAFacts
	// Open are what sign-off waits for on the group's actual amounts
	// (IFRS17UnallocatedRepaymentText, IFRS17NegativeClaimsText,
	// IFRS17ComponentsAboveClaimsText).
	Open []string

	// Held says the group is a group of reinsurance contracts held
	// (IF6a); Underlying, for a group of contracts issued, what each of
	// its lines gives the held group of each treaty covering it, by line
	// then treaty.
	Held       bool
	Underlying map[string]map[string]IFRS17Underlying

	Unit                    string
	Lines                   []string
	FCFLocked, RA, CUFuture float64
	Curve                   string
	// SortLoads are the onerous test loads its lines' contracts were
	// sorted with at this close, by line, for a cohort sorted onerous
	// (IFRS17ShownInformation).
	SortLoads map[string]IFRS17SortLoad
}

// The rungs the roll-forward reads, in the ladder's order (the economic
// rungs are never read, B97(a)).
var csmRungs = []string{plan.RungOpening, "model_setup", "expected", "new_business", "experience_liability", "experience_asset", "non_economic"}

// IFRS17PaidBeforeText is the close's line for a line whose groups are
// recognized with the premiums their contracts paid, the actuals file
// giving no premiums for them (§3.2).
func IFRS17PaidBeforeText(line string) string {
	return fmt.Sprintf("%s: contracts initially recognized at this close are recognized with the premiums they paid before the close and no other cash flow before it (no actual premiums are given for them).", line)
}

// IFRS17ExpectedPremiumsText is a cohort's line for a line whose actual
// premiums of the period are not given: the expected premiums are taken as
// received, so premiums make no experience adjustment (§3.3.4). The close
// folds these into one note (IFRS17ExpectedNote).
func IFRS17ExpectedPremiumsText(line string) string {
	return fmt.Sprintf("%s: no actual premiums are given for the period, so the expected premiums are taken as received.", line)
}

// IFRS17JoinersCappedText is the close's line for a line whose contracts
// initially recognized in the period paid more premiums before the close
// than the actuals file's premiums row for the line: they take the whole
// row (their share is at most 1) and the contracts recognized before take
// none of it (P20).
func IFRS17JoinersCappedText(line string) string {
	return fmt.Sprintf("%s: the contracts initially recognized at this close paid more premiums before the close than the actuals file gives for the product, so they take the product's whole actual amounts and the contracts recognized before take none of them.", line)
}

// IFRS17OpeningGivenText is the close's line for groups opened from
// imported balances with no analysis of change (§3.5).
const IFRS17OpeningGivenText = "IFRS 17: cohorts opened from imported balances with no prior close: only the accretion and the release of the contractual service margin apply at this close."

// csmRecords are a group's records' facts the roll-forward reads, by
// line: the premiums paid before the close by its records issued in the
// period (P20), the same for every record of the line, whether the
// group holds a record issued before the period, and, at a first close
// with imported balances, whether the opening balances file gives such a
// record's cohort (openingGives: then the group opens from the file and
// does not start fresh).
type csmRecords struct {
	paid, linePaid    map[string]float64
	older, olderGiven bool
}

// ifrs17CSMRecords reads the group u's records' facts from the model.
func (c *compiler) ifrs17CSMRecords(fs *fstep, u *unitCtx) (csmRecords, error) {
	r := csmRecords{paid: map[string]float64{}, linePaid: map[string]float64{}}
	valuation := c.model.Settings().ValuationDate
	for _, l := range c.model.Lines() {
		set := u.set[l.Name]
		if len(set) == 0 {
			continue
		}
		start := c.periodStart(l.Name)
		line := l
		gives := c.openingGives(fs.b.name, fs.b.plan.Dir, l)
		if _, err := c.model.Records(l.Name, func(mp *projection.ModelPoint) error {
			if !fs.scope.keeps(&line, mp) {
				return nil
			}
			issued := !mp.IssueDate.Before(start)
			paid := paidBeforeClose(mp, start, valuation) // IF2a's rule (P20)
			r.linePaid[l.Name] += paid
			if set[mp.ID] {
				if issued {
					r.paid[l.Name] += paid
				} else {
					r.older = true
					if gives != nil && gives(mp) {
						r.olderGiven = true
					}
				}
			}
			return nil
		}); err != nil {
			return r, err
		}
	}
	return r, nil
}

// ifrs17CSMNode is the CSM step's node for the group u and its parts
// (IFRS17CSMParts, <id>/<part>), reading the step's of: (readParts), the
// other groups' expected premiums and investment components of the same
// lines at the prior close (the actual premiums of a line shared by
// them), and the group's records (the cash before the close).
func (c *compiler) ifrs17CSMNode(fs *fstep, m string, u *unitCtx, emit emitter) (string, error) {
	id := nodeID(fs, m)
	if u == nil {
		c.requireInput(fs, "ifrs17_csm is valued per cohort (per: \"unit:<step>\")")
		return emit(missingNode(id, fs.missing))
	}
	parts := c.readParts(fs, m, u.name)
	byRef := map[string]int{}
	for i, p := range parts {
		byRef[p.ref] = i
	}
	held, _ := fs.s.Compose.Args["held"].(bool)
	recs := csmRecords{paid: map[string]float64{}, linePaid: map[string]float64{}}
	if !held { // a held group has no cash before the close of its own records (P₀ = 0)
		var err error
		if recs, err = c.ifrs17CSMRecords(fs, u); err != nil {
			c.requireInput(fs, err.Error())
			return emit(missingNode(id, fs.missing))
		}
	}
	// The step the CSM reads the fulfillment cash flows of (its first of:).
	fcfStep := ""
	if len(fs.s.Of) > 0 {
		fcfStep, _, _ = strings.Cut(fs.s.Of[0], "@")
	}
	t, _ := c.refStep(fs, fcfStep)
	steps := c.csmSteps(fs, fcfStep)
	// The other groups of the group's lines, their opening premiums and
	// investment components (the share of a line's actual amounts).
	// A group whose records have all left keeps its lines (empty sets).
	lines := []string{}
	for _, l := range c.model.Lines() {
		if _, ok := u.set[l.Name]; ok {
			lines = append(lines, l.Name)
		}
	}
	type openingPart struct {
		unit, part string
		id         string
	}
	var others []openingPart
	deps := c.deps(fs, m, u.name)
	if src, ok := c.rungs[fs.b.name]; ok && t != nil {
		seen := map[string]bool{}
		for _, l := range lines {
			for _, v := range u.groupsOf(l) {
				if seen[v] {
					continue
				}
				seen[v] = true
				// The coverage units share a row no group expects (the statement).
				for _, part := range []string{IFRS17Premiums, IFRS17InvestmentComponent, IFRS17Claims, IFRS17Expenses, IFRS17Acquisition, IFRS17CoverageUnitsFuture} {
					if oid := c.openingNode(fs.b.name, src, nodeID(t, "unit="+v)+"/"+part); oid != "" {
						others = append(others, openingPart{unit: v, part: part, id: oid})
						deps = append(deps, oid)
					}
				}
			}
		}
	}
	unitLines := map[string][]string{}
	for _, l := range lines {
		unitLines[l] = u.groupsOf(l)
	}
	first := c.firstClose()
	given := c.setup.IFRS17.Opening == "given"
	fresh := first && !given && !hasPaid(recs.paid) && recs.older
	// With imported balances, a cohort of contracts issued before the
	// period that the file leaves out starts fresh too (IP2c §3.2): its
	// older contracts are the fresh records (freshRecords), the file giving
	// no cohort of their block, product, issue year and entity at any
	// profitability. A cohort whose year the file gives at another
	// profitability is recognized as before.
	omitted := first && given && !held && !hasPaid(recs.paid) && recs.older && !recs.olderGiven
	var omittedFrom time.Time
	if omitted && len(lines) > 0 {
		omittedFrom = c.periodStart(lines[0])
	}
	future := fs.settings["premium_experience"] != "current_service"
	date := c.model.Settings().ValuationDate
	months := c.model.Settings().HorizonYears * 12
	// The months since the prior close (0 at a first close): the period
	// the expected amounts of the groups recognized before cover.
	periodMonths, priorDate := 0, ""
	if prior, err := time.Parse(yamlx.DateLayout, c.in.Prior); err == nil {
		periodMonths = (date.Year()-prior.Year())*12 + int(date.Month()) - int(prior.Month())
		priorDate = prior.Format(yamlx.DateLayout)
	}
	blobs := c.in.Blobs
	_, ladder := c.rungs[fs.b.name]
	unit := u.name
	// The group's finance income choice (its portfolio's, P16), profit or
	// loss for a line of an account-value product (D16, said once); and
	// its risk adjustment's facts for the disclosures (117, 119).
	oci, ociInfo, raFacts, err := c.ifrs17GroupFacts(fs, lines)
	if err != nil {
		c.requireInput(fs, err.Error())
		return emit(missingNode(id, fs.missing))
	}
	level, owner := MemberOwner(m)
	sortLoads := c.sortLoads(fs, held, unit, lines)
	key := []string{"ifrs17_csm", string(c.readsKey(fs, m, parts)), fmt.Sprintf("records %v %v %v fresh %v first %v given %v future %v ladder %v date %s",
		recs.paid, recs.linePaid, recs.older, fresh, first, given, future, ladder, date.Format(time.DateOnly)), fmt.Sprintf("oci %v %v ra %v period %d", oci, ociInfo, raFacts.key(), periodMonths)}
	if omitted {
		key = append(key, "omitted from "+omittedFrom.Format(time.DateOnly))
	}
	if sortLoads != nil {
		key = append(key, fmt.Sprintf("sort loads %v", sortLoads))
	}
	for _, o := range others {
		key = append(key, o.id+" "+c.nodeKey(o.id))
	}
	mainID, err := emit(rungraph.Node{ID: id, Key: hashText(key...), Deps: dedup(deps), Keep: true, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		reads := map[string]*Result{}
		for ref, i := range byRef {
			p := parts[i]
			if p.absent != "" || len(p.ids) == 0 {
				continue
			}
			r := collect(in, p.ids)
			if r.NotComputed != "" {
				return r, nil
			}
			full := &Result{}
			for _, d := range resolveIDs(in, p.ids) {
				if x, _ := result(in[d]); x != nil {
					full.Scalars = append(full.Scalars, x.Scalars...)
					if x.IFRS17 != nil {
						full.IFRS17 = x.IFRS17
					}
					full.IFRS17Underlying = addUnderlying(full.IFRS17Underlying, x.IFRS17Underlying)
					if x.MonthlyPath != nil {
						full.MonthlyPath = x.MonthlyPath
					}
					for k, v := range x.Refs {
						if full.Refs == nil {
							full.Refs = map[string]string{}
						}
						full.Refs[k] = v
					}
				}
			}
			reads[ref] = full
		}
		opening := map[string]map[string][]float64{}
		for _, o := range others {
			r, _ := result(in[o.id])
			if r == nil {
				continue
			}
			if opening[o.unit] == nil {
				opening[o.unit] = map[string][]float64{}
			}
			opening[o.unit][o.part] = r.MonthlyPath
		}
		ins := csmInputs{reads: reads, fcf: fcfStep, fcfCurrent: steps.fcfCurrent, ra: steps.ra, self: steps.self, locked: steps.locked, openings: steps.openings, unit: unit, lines: lines, unitLines: unitLines, opening: opening,
			recs: recs, fresh: fresh, omitted: omitted, omittedFrom: omittedFrom, future: future, ladder: ladder, oci: oci, first: first, date: date, months: months, period: periodMonths, prior: priorDate, blobs: blobs, held: held}
		if held {
			// What the underlying groups of the held group's lines give it.
			ins.future = false
			if r := reads[steps.underlying]; r != nil {
				treaty := heldTreatyOf(unit)
				for _, l := range lines {
					ins.under.add(r.IFRS17Underlying[l][treaty])
				}
			}
		}
		v, info, why := rollCSM(ins)
		if why != "" {
			return &Result{NotComputed: "not computed: " + why}, nil
		}
		said := ifrs17Statement(ins, &v)
		if held {
			// A held group reads no actuals: what the statement says of
			// a line's actual amounts is the underlying groups'.
			info = nil
			if v.Initial {
				info = append(info, IFRS17HeldInformation(unit))
			}
		} else {
			info = append(info, said...)
			info = append(info, ociInfo...)
			v.Underlying = underlyingShares(reads[steps.fcfCurrent], lines, &v)
		}
		v.Held = held
		v.RAFacts = raFacts
		got := csmInputs{reads: reads, fcf: fcfStep}
		v.Unit, v.Lines, v.SortLoads = unit, lines, sortLoads
		v.FCFLocked, _ = got.scalar(fcfStep, fcfStep)
		v.RA, _ = got.scalar(steps.ra, steps.ra)
		v.CUFuture, _ = got.scalar(fcfStep+"."+IFRS17CoverageUnitsFuture, "")
		if r := reads[steps.locked]; r != nil {
			v.Curve = r.Refs["locked_in_curve"]
		}
		return &Result{Scalars: []runner.Scalar{{Name: fs.id, Level: level, Owner: owner, Value: v.Items[IFRS17CSMPart]}}, Information: info, IFRS17CSM: &v}, nil
	}})
	if err != nil {
		return "", err
	}
	allParts := IFRS17CSMParts[1:] // csm is the node's own value
	if held {
		allParts = append(slices.Clone(allParts), IFRS17HeldParts...)
	}
	for _, part := range allParts {
		item := part
		if part == IFRS17LossRecovery {
			item = IFRS17LossComponent // a held group's loss component is its loss-recovery component
		}
		if _, err := emit(rungraph.Node{ID: mainID + "/" + part, Deps: []string{mainID}, Keep: true, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
			r, why := result(in[mainID])
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
			if r == nil || r.IFRS17CSM == nil {
				return &Result{NotComputed: "not computed: the CSM has no items"}, nil
			}
			return &Result{Scalars: []runner.Scalar{{Name: part, Level: level, Owner: owner, Value: r.IFRS17CSM.Items[item]}}}, nil
		}}); err != nil {
			return "", err
		}
	}
	return mainID, nil
}

// nodeKey is a node's key in the graph (its alias's target's), or a unit's
// expansion's node's not yet added (pending); "" when it has none.
func (c *compiler) nodeKey(id string) string {
	if to, ok := c.g.Aliases()[id]; ok {
		id = to
	}
	for _, n := range c.g.Nodes() {
		if n.ID == id {
			return string(n.Key)
		}
	}
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	return string(c.pending[id]) // a unit's expansion's, not yet added
}

func hasPaid(paid map[string]float64) bool {
	for _, v := range paid {
		if v != 0 {
			return true
		}
	}
	return false
}

// csmInputs are what one group's roll-forward reads: its step's reads by
// ref as written (absent ones missing), the fulfillment cash flows' step,
// its lines and each line's groups, the other groups' opening monthly
// paths by part, its records' facts, and the close's facts.
type csmInputs struct {
	reads map[string]*Result
	// fcf, fcfCurrent, ra, self, locked and opening are the steps the
	// roll-forward reads, by their ids in the plan (csmSteps): the
	// fulfillment cash flows at the locked-in curve and at current rates,
	// the risk adjustment, the CSM step itself (its opening), the
	// locked-in curve and the imported openings.
	fcf, fcfCurrent, ra, self, locked, openings string
	unit                                        string
	lines                                       []string
	unitLines                                   map[string][]string
	opening                                     map[string]map[string][]float64
	recs                                        csmRecords
	fresh                                       bool
	future                                      bool
	ladder                                      bool
	oci                                         bool
	first                                       bool
	date                                        time.Time
	months                                      int
	period                                      int    // the months since the prior close
	prior                                       string // the prior close's date (YYYY-MM-DD), "" at a first close
	blobs                                       *store.Store
	// omitted says the cohort, at a first close with imported balances,
	// holds only contracts issued before the period (omittedFrom): it
	// starts fresh when the file gives it no balances.
	omitted     bool
	omittedFrom time.Time
	// held says the group is a group of reinsurance contracts held
	// (IF6a); under what its lines' underlying groups give it.
	held  bool
	under IFRS17Underlying
}

// scalar is the read ref's scalar of the name (any name when "") and
// whether the read has it.
func (in csmInputs) scalar(ref, name string) (float64, bool) {
	r := in.reads[ref]
	if r == nil {
		return 0, false
	}
	for _, s := range r.Scalars {
		if name == "" || s.Name == name {
			return s.Value, true
		}
	}
	return 0, false
}

// startsFresh reports whether a cohort initially recognized at this close
// starts fresh (IP1 §1, D1): at a first close that starts fresh, or, with
// imported balances, a cohort of contracts issued before the period that
// the file leaves out (it has no opening, so it is initially recognized).
func (in csmInputs) startsFresh() bool { return in.fresh || in.omitted }

// openingCSM is the group's CSM and loss component at the prior close and
// whether it has each: the CSM step's own at the prior close, else the
// imported openings.
func (in csmInputs) openingCSM() (csm, lc float64, hasCSM, hasLC bool) {
	csm, hasCSM = in.scalar(in.self+"@opening", in.self)
	lc, hasLC = in.scalar(in.self+"."+IFRS17LossComponent+"@opening", IFRS17LossComponent)
	if !hasCSM && !hasLC {
		csm, hasCSM = in.scalar(in.openings, "csm")
		lc, hasLC = in.scalar(in.openings, IFRS17LossComponent)
	}
	return csm, lc, hasCSM, hasLC
}

// csmStepNames are the steps a CSM step reads besides its fulfillment
// cash flows at the locked-in curve (csmInputs).
type csmStepNames struct {
	fcfCurrent, ra, self, locked, openings, underlying string
}

// csmSteps are the steps the CSM step fs reads, found among its of: by
// what they are: another ifrs17_fcf step than fcf (the current rates'),
// the ifrs17_ra step, the balances read of a locked-in curve and the
// balances read of the CSM (the imported openings); self is fs.
func (c *compiler) csmSteps(fs *fstep, fcf string) csmStepNames {
	out := csmStepNames{self: fs.id}
	for _, ref := range fs.s.Of {
		name, _, _ := strings.Cut(ref, "@")
		if strings.Contains(name, ".") {
			continue
		}
		t, _ := c.refStep(fs, name)
		switch {
		case t == nil:
		case t.s.Derived != nil && t.s.Derived.Fn == "ifrs17_fcf" && name != fcf && out.fcfCurrent == "":
			out.fcfCurrent = name
		case t.s.Derived != nil && t.s.Derived.Fn == "ifrs17_ra" && out.ra == "":
			out.ra = name
		case t.s.Balances != nil && slices.Contains(t.s.Balances.Read, "locked_in_curve") && out.locked == "":
			out.locked = name
		case t.s.Balances != nil && slices.Contains(t.s.Balances.Read, IFRS17CSMPart) && out.openings == "":
			out.openings = name
		case t.s.Derived != nil && t.s.Derived.Fn == IFRS17CededFn && out.underlying == "":
			out.underlying = name
		}
	}
	return out
}

// fr is F + R on a rung ("" the close): the group's fulfillment cash flows
// at the locked-in curve and its risk adjustment, both read.
func (in csmInputs) fr(rung string) (float64, bool) {
	at := ""
	if rung != "" {
		at = "@" + rung
	}
	f, okF := in.scalar(in.fcf+at, in.fcf)
	r, okR := in.scalar(in.ra+at, in.ra)
	return f + r, okF && okR
}

// pathSum is the read's monthly path (month 0 the close) summed over
// months 1 to n.
func pathSum(path []float64, n int) float64 {
	s := 0.0
	for i := 1; i <= n && i < len(path); i++ {
		s += path[i]
	}
	return s
}

// actual is an actuals item for the group (its own row) and for each of
// its lines (the line's row).
func (in csmInputs) actual(item string) (group float64, hasGroup bool, line map[string]float64) {
	group, hasGroup, line = in.actualOf("actuals", item)
	if item != "claims" || hasGroup || in.held {
		return group, hasGroup, line
	}
	// Investment components given with the claims left blank are the whole
	// of the claims: no insurance claims (owner, 2026-12-24; the close says
	// so, IFRS17ZeroClaimsText). Not where a row of the line's names a cohort
	// the close does not have: a mistyped name would take every cohort's
	// insurance claims to zero.
	own, hasOwn, rows := in.actualOf("actuals", "investment_components")
	_, _, misnamed := in.actualOf("actuals", misnamedComponents)
	if hasOwn {
		if len(line) == 0 && len(misnamed) == 0 {
			return own, true, line
		}
		return group, hasGroup, line
	}
	for l, row := range rows {
		_, given := line[l]
		if _, typo := misnamed[l]; !given && !typo {
			line[l] = row
		}
	}
	return group, hasGroup, line
}

// zeroClaims are what claims left blank are taken as the investment
// components given for (actual): the group itself, or the lines whose rows
// it takes; the group where another of the line's has claims of its own.
// Not a line whose components go to no group (unallocated): they show in
// its claims, and its open item says so. fresh, a group with no opening,
// says a line only where no group recognized before does.
func (in csmInputs) zeroClaims(n int, fresh bool) []string {
	if in.held {
		return nil
	}
	_, ownClaims, claims := in.actualOf("actuals", "claims")
	_, own, rows := in.actualOf("actuals", "investment_components")
	_, _, misnamed := in.actualOf("actuals", misnamedComponents)
	switch {
	case ownClaims:
		return nil
	case own:
		if len(claims) == 0 && len(misnamed) == 0 {
			return []string{GroupLabelWords(in.unit)}
		}
		return nil
	}
	var out []string
	for _, l := range in.lines {
		_, given := rows[l]
		_, both := claims[l]
		if _, typo := misnamed[l]; !given || both || typo {
			continue
		}
		before := in.recognizedBefore(l)
		switch {
		case fresh && len(before) > 1, !fresh && in.unallocated(l, n):
		case in.claimsByCohort(l):
			out = append(out, GroupLabelWords(in.unit))
		default:
			out = append(out, l)
		}
	}
	return out
}

// sharedByWeight are the lines whose investment components row the group
// shares with others recognized before, by one weight with its claims, and
// whether the actuals give the line those claims too.
func (in csmInputs) sharedByWeight(n int) (lines []string, claimsToo []bool) {
	_, own, rows := in.actual("investment_components")
	if own || in.held {
		return nil, nil
	}
	_, ownClaims, claims := in.actualOf("actuals", "claims")
	for _, l := range in.lines {
		if rows[l] == 0 || len(in.recognizedBefore(l)) < 2 || in.unallocated(l, n) {
			continue
		}
		_, given := claims[l]
		lines, claimsToo = append(lines, l), append(claimsToo, given && !ownClaims)
	}
	return lines, claimsToo
}

// claimsByCohort reports whether the actuals give a group of the line l
// claims of its own.
func (in csmInputs) claimsByCohort(l string) bool {
	r := in.reads["actuals"]
	return r != nil && slices.ContainsFunc(r.Scalars, func(s runner.Scalar) bool {
		return s.Name == "actuals.claims" && slices.Contains(in.unitLines[l], s.Owner)
	})
}

// actualOf is actual from the read ref (the close's actuals step; a
// close's actuals are never read on the opening rung, IF1c).
// actualGiven reports whether the close's actuals give item for any
// cohort or product, not only this cohort's.
func (in csmInputs) actualGiven(ref, item string) bool {
	if r := in.reads[ref]; r != nil {
		for _, s := range r.Scalars {
			if s.Name == "actuals."+item {
				return true
			}
		}
	}
	return false
}

func (in csmInputs) actualOf(ref, item string) (group float64, hasGroup bool, line map[string]float64) {
	line = map[string]float64{}
	r := in.reads[ref]
	if r == nil {
		return 0, false, line
	}
	for _, s := range r.Scalars {
		if s.Name != "actuals."+item {
			continue
		}
		switch {
		case s.Owner == in.unit:
			group, hasGroup = s.Value, true
		case slices.Contains(in.lines, s.Owner) && s.Level == runner.LevelLine:
			line[s.Owner] = s.Value
		}
	}
	return group, hasGroup, line
}

// cashBefore is P₀ (§3.2, P20): the group's cash flows before the close
// from its records issued in the period: its own rows in the actuals file,
// else its share of each line's rows by those records' premiums paid
// (premiums less acquisition, claims and expenses; the line's records
// together take at most the whole row), else, the row blank, the premiums
// the records paid less their share of the line's acquisition row
// (noPremiumRowShare; IFRS 17 105(a)(ii)); a premiums row of zero entered,
// no premium and only that share of the acquisition row. shareOnly skips the group's own rows (a group recognized
// before, whose rows are its in-force's). paidLines are the lines whose
// premiums come from the records (said once per line).
func (in csmInputs) cashBefore(shareOnly bool) (p0 float64, paidLines []string) {
	terms, paidLines := in.cashBeforeTerms(shareOnly)
	for _, t := range terms {
		p0 += t.value
	}
	return p0, paidLines
}

// cashTerm is one signed term of P₀: an actuals item's amount (premiums
// positive, acquisition, claims and expenses negative); of a claims term,
// principal is the part that is an investment component, as given (the
// claims include it), positive.
type cashTerm struct {
	item      string
	value     float64
	principal float64
}

// cashBeforeTerms are P₀'s signed terms in the order cashBefore adds them
// (cashBefore's rules), and the lines whose premiums come from the records.
func (in csmInputs) cashBeforeTerms(shareOnly bool) (terms []cashTerm, paidLines []string) {
	items := []string{"premiums", "acquisition", "claims", "expenses"}
	sign := map[string]float64{"premiums": 1, "acquisition": -1, "claims": -1, "expenses": -1}
	group := map[string]float64{}
	lineRows := map[string]map[string]float64{}
	hasGroupPremium := false
	for _, it := range items {
		g, ok, l := in.actual(it)
		if ok {
			group[it] = g
			if it == "premiums" {
				hasGroupPremium = true
			}
		}
		lineRows[it] = l
	}
	if hasGroupPremium && !shareOnly {
		principal, _, _ := in.actual("investment_components")
		if _, given := group["claims"]; !given {
			principal = 0
		}
		for _, it := range items {
			terms = append(terms, cashTerm{item: it, value: sign[it] * group[it]})
			if it == "claims" {
				terms[len(terms)-1].principal = principal
			}
		}
		return terms, nil
	}
	_, _, principal := in.actual("investment_components")
	for _, l := range in.lines {
		paid := in.recs.paid[l]
		if paid == 0 {
			continue
		}
		prem, ok := lineRows["premiums"][l]
		if !ok {
			terms = append(terms, cashTerm{item: "premiums", value: paid})
			paidLines = append(paidLines, l)
			if acq, ok := lineRows["acquisition"][l]; ok {
				terms = append(terms, cashTerm{item: "acquisition", value: -in.noPremiumRowShare(l, paid) * acq})
			}
			continue
		}
		if prem == 0 {
			// A zero entered is zero, not blank: no premium received and no
			// share of the claims and expenses rows (the statement's
			// newShare), but the acquisition row is still read, shared as
			// with no premiums row (noPremiumRowShare, the statement's
			// acqShare).
			if acq, ok := lineRows["acquisition"][l]; ok {
				terms = append(terms, cashTerm{item: "acquisition", value: -in.noPremiumRowShare(l, paid) * acq})
			}
			continue
		}
		share := paid / prem
		if all := in.recs.linePaid[l]; prem > 0 && all > prem {
			share = paid / all // the records take at most the line's row
		}
		for _, it := range items {
			terms = append(terms, cashTerm{item: it, value: sign[it] * share * lineRows[it][l]})
			if _, given := lineRows["claims"][l]; given && it == "claims" {
				terms[len(terms)-1].principal = share * principal[l]
			}
		}
	}
	return terms, paidLines
}

// noPremiumRowShare is the part of the line l's acquisition row taken by
// records issued in the period that paid paid before the close, where the
// actuals give the line no premiums row, or premiums entered as zero
// (the premiums are then only weights): their premiums paid over
// the line's premiums as taken, its records' premiums paid (linePaid) plus
// the expected premiums of the period of the line's groups recognized
// before (taken as received, experience), at most 1. At a first close the
// records issued in the period together take the whole row.
func (in csmInputs) noPremiumRowShare(l string, paid float64) float64 {
	all := in.recs.linePaid[l]
	for _, u := range in.unitLines[l] {
		all += pathSum(in.openingPath(u, IFRS17Premiums), in.period)
	}
	if paid <= 0 || all <= 0 {
		return 0
	}
	return math.Min(1, paid/all)
}

// openingPath is a group's (in.unit or another of its lines') monthly path
// of an ifrs17_fcf part at the prior close (month 0 the prior close), nil
// when it has none.
func (in csmInputs) openingPath(unit, part string) []float64 {
	if unit == in.unit {
		if r := in.reads[in.fcf+"."+part+"@"+plan.RungOpening]; r != nil {
			return r.MonthlyPath
		}
		return nil
	}
	return in.opening[unit][part]
}

// experience is the group's expected and actual amounts of an item over
// the n months of the period (§3.3.4): expected, its opening path's part;
// actual, its own actuals row, else its share of each of its lines' rows
// by the expected amounts of the line's groups, else the expected
// (expectedLines the lines said once). joinersPaid takes the premiums the
// records issued in the period paid before the close out of the actual.
func (in csmInputs) experience(part, item string, joinersPaid bool, n int) (expected, actual float64, expectedLines []string) {
	var group func(float64) float64
	var lineRow func(string, float64) float64
	if joinersPaid {
		group = func(a float64) float64 {
			for _, l := range in.lines {
				a -= in.recs.paid[l]
			}
			return a
		}
		lineRow = in.lessJoinersPaid
	}
	expectedOf := func(unit string) float64 { return pathSum(in.openingPath(unit, part), n) }
	return in.experienceBy(expectedOf, item, group, lineRow)
}

// investmentExperience is experience of the investment components. B96(c)
// compares those that became payable in the period with those expected to.
// The actuals' rows are taken as the ones that became payable, whenever they
// are paid. A limitation: nothing carries one payable at the close and paid
// later. Given in the period it becomes payable, the margin takes it then,
// and the liability for incurred claims does not show it as owed. Given when
// paid, the margin takes it a period late, and an outstanding claim given
// for it until then counts in the service expenses
// (TestIFRS17RepaymentPayableThenPaid).
//
// The claims rows include them, so the records issued in the period take
// the same share of a line's investment components as of its claims
// (joinerShares, P₀'s), and none where the claims are the group's own row
// or blank: the principal stays with the gross benefit it is part of
// (IFRS 17 24, 44, 84, 85). For the same reason a line's groups share its
// row by the weight they share its claims by, the claims each expected with
// the components in them, not by the components each expected (owner,
// 2026-12-24). So a group's difference from expected is not zero where the
// line's is, unless the actuals give it by cohort. A line's repayment none of
// its groups expected goes to its sole group recognized before; with several
// nothing says whose it is, and it goes to none (unallocatedRepayments).
func (in csmInputs) investmentExperience(n int) (expected, actual float64, expectedLines []string) {
	components := func(unit string) float64 { return pathSum(in.openingPath(unit, IFRS17InvestmentComponent), n) }
	return in.shareBy(components, func(l, unit string) float64 { return in.componentsWeight(l, unit, n) }, "investment_components", nil, in.lessJoinersPrincipal)
}

// componentsWeight is a group's weight in the line l's investment components
// row: the claims it expected with the components in them, 0 where none of
// the line's groups expected any components.
func (in csmInputs) componentsWeight(l, unit string, n int) float64 {
	components := func(o string) float64 { return pathSum(in.openingPath(o, IFRS17InvestmentComponent), n) }
	if !slices.ContainsFunc(in.unitLines[l], func(o string) bool { return components(o) != 0 }) {
		return 0
	}
	return components(unit) + pathSum(in.openingPath(unit, IFRS17Claims), n)
}

// unallocated reports whether the line l's investment components row, more
// than the joining contracts' share, goes to none of its groups: several
// recognized before, whose weights come to nothing (shareBy).
func (in csmInputs) unallocated(l string, n int) bool {
	_, own, rows := in.actual("investment_components")
	before := in.recognizedBefore(l)
	if own || in.held || len(before) < 2 || in.lessJoinersPrincipal(l, rows[l]) == 0 {
		return false
	}
	total := 0.0
	for _, o := range in.unitLines[l] {
		total += in.componentsWeight(l, o, n)
	}
	return total == 0
}

// lessJoinersPrincipal is the line l's investment components row less the
// part in the claims its records issued in the period take.
func (in csmInputs) lessJoinersPrincipal(l string, row float64) float64 {
	_, own, claims := in.actual("claims")
	if _, given := claims[l]; own || !given {
		return row
	}
	newShare, _ := in.joinerShares()
	return row - newShare[l]*row
}

// lessJoinersPaid is the line l's premiums row less the premiums the
// line's records issued in the period paid before the close; 0 where they
// paid more than a row that is not negative (they take at most the line's
// row, so a zero entered leaves zero).
func (in csmInputs) lessJoinersPaid(l string, row float64) float64 {
	if row >= 0 && in.recs.linePaid[l] > row {
		return 0
	}
	return row - in.recs.linePaid[l]
}

// experienceBy is experience with the expected amount of a group by
// expectedOf, the group's own row adjusted by group and each line's row by
// lineRow (nil: as given).
func (in csmInputs) experienceBy(expectedOf func(unit string) float64, item string, group func(float64) float64, lineRow func(string, float64) float64) (expected, actual float64, expectedLines []string) {
	return in.shareBy(expectedOf, func(_, unit string) float64 { return expectedOf(unit) }, item, group, lineRow)
}

// shareBy is experienceBy with the groups' shares of a line's row by
// weight, not by the expected amounts.
func (in csmInputs) shareBy(expectedOf func(unit string) float64, weight func(line, unit string) float64, item string, group func(float64) float64, lineRow func(string, float64) float64) (expected, actual float64, expectedLines []string) {
	expected = expectedOf(in.unit)
	g, hasG, line := in.actual(item)
	if hasG {
		actual = g
		if group != nil {
			actual = group(actual)
		}
		return expected, actual, nil
	}
	given := false
	for _, l := range in.lines {
		row, ok := line[l]
		if !ok {
			continue
		}
		given = true
		if lineRow != nil {
			row = lineRow(l, row)
		}
		total := 0.0
		for _, other := range in.unitLines[l] {
			total += weight(l, other)
		}
		if total != 0 {
			actual += row * weight(l, in.unit) / total
		} else if item == "investment_components" && !in.held && len(in.recognizedBefore(l)) == 1 {
			// A sole cohort owns the repayment even when it forecast none.
			actual += row
		}
	}
	if !given {
		actual = expected
		expectedLines = slices.Clone(in.lines)
	}
	return expected, actual, expectedLines
}

// onRungs are a value on each rung of csmRungs, a rung the group has no
// value on taking the one before it (so its change is 0), and whether any
// rung has one.
func onRungs(get func(rung string) (float64, bool)) (map[string]float64, bool) {
	out := map[string]float64{}
	prev, have := 0.0, false
	for _, r := range csmRungs {
		if x, ok := get(r); ok {
			prev, have = x, true
		}
		if have {
			out[r] = prev
		}
	}
	return out, have
}

// periodUnits are the coverage units of the period (§3.3.7): the prior
// close's coverage-units path over the n months; with no analysis of
// change, the imported total less the future units.
func (in csmInputs) periodUnits(n int, uFuture float64) float64 {
	units := 0.0
	if in.ladder {
		units = pathSum(in.openingPath(in.unit, IFRS17CoverageUnitsFuture), n)
	} else if total, ok := in.scalar(in.openings, "coverage_units_total"); ok {
		units = math.Max(0, total-uFuture)
	}
	return units
}

// rollCSM is one group's CSM and loss component at the close and the items
// of its roll-forward (§3), the close's information lines, or why it
// cannot be calculated (a requirement naming the group).
func rollCSM(in csmInputs) (IFRS17CSMValues, []string, string) {
	v := IFRS17CSMValues{Items: map[string]float64{}}
	var info []string
	it := v.Items
	F, ok := in.fr("")
	if !ok {
		return v, nil, fmt.Sprintf("the %s has no fulfillment cash flows or risk adjustment at the close", GroupLabelWords(in.unit))
	}
	csmOpen, lcOpen, hasCSM, hasLC := in.openingCSM()
	_, _, premRows := in.actual("premiums")
	for _, l := range in.lines {
		if p := premRows[l]; p > 0 && in.recs.linePaid[l] > p {
			info = append(info, IFRS17JoinersCappedText(l))
		}
	}
	if !hasCSM && !hasLC {
		// Initial recognition (38, 47; D12, D15): no accretion, no release.
		fresh := in.startsFresh()
		if in.omitted {
			// Left out of the opening balances file: a fresh start.
			info = append(info, IFRS17OpeningOmittedText(in.omittedFrom))
		}
		p0 := 0.0
		if !fresh {
			var paidLines []string
			p0, paidLines = in.cashBefore(false)
			for _, l := range paidLines {
				info = append(info, IFRS17PaidBeforeText(l))
			}
		}
		x := F - p0
		v.Initial = true
		if in.held {
			// A held group (65, 66A): −(F + R), a net cost positive and a
			// net gain negative, plus the recovery of the losses its
			// underlying groups recognize on onerous contracts at their
			// initial recognition or as contracts join them; that
			// recovery is its loss-recovery component.
			it[IFRS17CSMNew] = 0 - x
			it[IFRS17CSMLossOnOnerous] = in.under.NewLoss
			it[IFRS17CSMPart] = -x + in.under.NewLoss
			it[IFRS17LossComponent] = in.under.NewLoss
			return v, info, ""
		}
		if fresh {
			// A fresh start is not onerous (IP1 §1.2, D1): no loss
			// component; a margin only where F + R is an asset, which
			// it offsets. The whole measurement is the opening.
			it[IFRS17CSMNew] = math.Max(0, -x)
			it[IFRS17CSMPart] = math.Max(0, -x)
			return v, info, ""
		}
		it[IFRS17CSMNew] = 0 - x
		it[IFRS17CSMLossOnOnerous] = math.Max(0, x)
		it[IFRS17CSMPart] = math.Max(0, -x)
		it[IFRS17LossComponent] = math.Max(0, x)
		return v, info, ""
	}
	// Subsequent measurement (44, 48–52).
	openRef := ""
	if r := in.reads[in.locked]; r != nil {
		openRef = r.Refs["locked_in_curve@"+plan.RungOpening]
	}
	n := 0
	accretion := 0.0
	if openRef != "" && in.blobs != nil {
		snap, err := scenarios.LoadSnapshotAsRun(in.blobs.Path(store.Hash(openRef)))
		if err != nil || len(snap.Curves) != 1 {
			return v, nil, fmt.Sprintf("the opening locked-in curve of the %s cannot be read", GroupLabelWords(in.unit))
		}
		from := snap.ValuationDate
		n = (in.date.Year()-from.Year())*12 + int(in.date.Month()) - int(from.Month())
		if n > 0 {
			spots, err := snap.Curves[0].SpotsTo(n)
			if err != nil {
				return v, nil, fmt.Sprintf("the opening locked-in curve of the %s: %v", GroupLabelWords(in.unit), err)
			}
			d := math.Pow(1+spots[n], -float64(n)/12)
			accretion = csmOpen * (1/d - 1)
		}
	}
	v.Months = n
	// The rungs' F + R, a rung the group has no value on taking the one
	// before it (so its change is 0).
	fr, have := onRungs(in.fr)
	change := func(to, from string) float64 { return fr[from] - fr[to] } // a fall in F + R raises the CSM
	if in.ladder && have {
		joiners, _ := in.cashBefore(true)
		it[IFRS17CSMNew] = change("new_business", "expected") + joiners
		it[IFRS17CSMModelSetup] = change("model_setup", plan.RungOpening)
		it[IFRS17CSMExperience] = change("experience_liability", "new_business")
		it[IFRS17CSMNonEconomic] = change("non_economic", "experience_asset")
	}
	// The prior close keeps every month of the expected amounts the period
	// reads (keptPathMonths); one signed by an earlier version kept 12.
	if r := in.reads[in.fcf+".premiums@opening"]; in.ladder && r != nil && len(r.MonthlyPath) > 0 && n > len(r.MonthlyPath)-1 {
		return v, nil, fmt.Sprintf("the prior close of the %s is %d months before this one, and it keeps the expected amounts of %d months only (a close signed by an earlier version keeps 12: re-open the prior close and sign it again)", GroupLabelWords(in.unit), n, len(r.MonthlyPath)-1)
	}
	// Experience adjustments relating to future service (B96(a), (c)); a
	// held group reads no actuals.
	if in.ladder && in.reads[in.fcf+".premiums@opening"] != nil && !in.held {
		if in.future {
			e, a, said := in.experience(IFRS17Premiums, "premiums", true, n)
			it[IFRS17CSMPremiumExp] = a - e
			for _, l := range said {
				info = append(info, IFRS17ExpectedPremiumsText(l))
			}
		}
		e, a, _ := in.investmentExperience(n)
		it[IFRS17CSMInvCompExp] = e - a
	}
	S := it[IFRS17CSMNew] + it[IFRS17CSMModelSetup] + it[IFRS17CSMExperience] + it[IFRS17CSMNonEconomic] + it[IFRS17CSMPremiumExp] + it[IFRS17CSMInvCompExp]
	it[IFRS17CSMAccretion] = accretion
	csm, lc := csmOpen+accretion, lcOpen
	switch {
	case in.held:
		// A held group (66(c)(ii), 66B, B119F): the changes from its
		// underlying groups' losses on onerous contracts and their
		// reversals that do not adjust those groups' CSM are not its CSM
		// changes (added back, and recognized in profit or loss), so its
		// CSM moves by S plus the recovery less the reversal; its
		// loss-recovery component follows the underlying loss components
		// in the same shares, never above their recoverable part.
		loss, rev := in.under.Loss, in.under.Reversal
		it[IFRS17CSMLossOnOnerous], it[IFRS17CSMLCReversal] = loss, rev
		csm += S + loss - rev
		lc += loss - rev
		closing := math.Min(math.Max(0, lc-in.under.Allocation), math.Max(0, in.under.LC))
		it[IFRS17CSMLCAllocation] = lc - closing
		lc = closing
	case S >= 0:
		rev := math.Min(lc, S)
		it[IFRS17CSMLCReversal] = rev
		lc -= rev
		csm += S - rev
	default:
		drop := math.Min(csm, -S)
		csm -= drop
		it[IFRS17CSMLossOnOnerous] = -S - drop
		lc += -S - drop
	}
	uFuture, _ := in.scalar(in.fcf+".cu_future", "")
	// The loss component's share of the release (50(a), 51, 52).
	if lc > 0 && (lcOpen > 0 || uFuture == 0) && !in.held {
		alloc := 0.0
		// The period's expected claims and expenses and the risk
		// adjustment's release, which the allocation is taken from in
		// proportion (its risk adjustment part: lc_allocation_ra).
		rOpen, _ := in.scalar(in.ra+"@opening", in.ra)
		rExpected, okE := in.scalar(in.ra+"@expected", in.ra)
		if !okE {
			rExpected = rOpen
		}
		claimsExpenses := pathSum(in.openingPath(in.unit, IFRS17Claims), n) + pathSum(in.openingPath(in.unit, IFRS17Expenses), n)
		switch {
		case uFuture == 0:
			alloc = lc // coverage ends: the rest in full (52)
		case lcOpen > 0 && in.ladder && in.reads[in.fcf+".claims@opening"] != nil:
			pvOpen, _ := in.scalar(in.fcf+".claims@opening", "")
			pvExp, _ := in.scalar(in.fcf+".expenses@opening", "")
			den := pvOpen + pvExp + rOpen
			period := claimsExpenses + rOpen - rExpected
			if den != 0 {
				alloc = math.Min(lc, math.Max(0, lcOpen/den*period))
			}
		}
		it[IFRS17CSMLCAllocation] = alloc
		if total := claimsExpenses + rOpen - rExpected; total != 0 && in.ladder {
			it[IFRS17CSMLCAllocRA] = alloc * (rOpen - rExpected) / total
		}
		lc -= alloc
	}
	// The release by coverage units (B119).
	units := in.periodUnits(n, uFuture)
	release := csm // coverage ends: the rest in full, exactly (a group
	// whose contracts have all left closes at 0 and is not valued again)
	if uFuture != 0 && units+uFuture != 0 {
		release = csm * units / (units + uFuture)
	}
	it[IFRS17CSMRelease] = release
	it[IFRS17CSMPart] = math.Max(0, csm-release)
	if in.held {
		it[IFRS17CSMPart] = csm - release // a held group's CSM has no floor (65)
	}
	it[IFRS17LossComponent] = math.Max(0, lc)
	if !in.ladder {
		info = append(info, IFRS17OpeningGivenText)
	}
	return v, info, ""
}

// place is the cohort's place (IP1 §4.8): its entity (from its lines;
// several joined by a space), then its label's block, product (blank in a
// block by whole block), issue year and profitability. A cohort of
// reinsurance held has its treaty in the block's place and no product or
// profitability. A label that is no cohort's (ParseIFRS17Cohort) stands
// whole in the block's place.
func (v *IFRS17CSMValues) place(place func(line string) (block, entity string)) (entity, block, product, issueYear, profitability string) {
	var entities []string
	for _, l := range v.Lines {
		if _, e := place(l); !slices.Contains(entities, e) {
			entities = append(entities, e)
		}
	}
	entity = strings.Join(entities, " ")
	c, ok := parseIFRS17CohortAs(strings.Split(v.Unit, "/"), v.Held)
	if !ok {
		return entity, v.Unit, "", "", ""
	}
	if entity == "" {
		entity = c.Entity
	}
	return entity, c.Block, c.Product, c.IssueYear, c.Profitability
}

// IFRS17GroupsFile is the close's one row per cohort (IF3a §5, IP1 §4.8),
// written as vm20_reserves.csv is, and IFRS17GroupsHeader its columns: the
// cohort's label in words (IFRS17CohortWords, as the actuals and opening
// balances files name it within its block), its place (the product and
// profitability in words), its measurement at the close, each item of its
// roll-forward and its locked-in curve's file hash.
const IFRS17GroupsFile = "ifrs17_cohorts.csv"

// IFRS17GroupsHeader are ifrs17_cohorts.csv's columns.
var IFRS17GroupsHeader = append([]string{"cohort", "entity", "block", "product", "issue_year", "profitability", "fcf_current", "fcf_locked", "ra", "csm", "loss_component", "lrc", "cu_future"},
	append(slices.Clone(IFRS17CSMParts[2:]), "locked_in_curve", "insurance_revenue", "insurance_service_expenses", "insurance_finance_expenses_profit_or_loss", "insurance_finance_expenses_oci",
		"held", IFRS17LossRecovery)...)

// IFRS17GroupRows are ifrs17_cohorts.csv's rows from a close's report: one
// per cohort the CSM step valued (its node, not a rung's), in group order.
// fcf_current and lrc are the same group's nodes of the steps fcf_current
// and lrc beside the CSM step's (the shipped plan's names), blank when the
// plan has none; place gives a line's block and entity.
func IFRS17GroupRows(rep *rungraph.Report, place func(line string) (block, entity string)) [][]string {
	type row struct {
		id string
		v  *IFRS17CSMValues
	}
	var rows []row
	for _, n := range rep.Nodes {
		if strings.HasPrefix(n.ID, "aoc/") {
			continue
		}
		if out, ok := rep.Output(n.ID); ok {
			if r, ok := out.(*Result); ok && r.NotComputed == "" && r.IFRS17CSM != nil {
				rows = append(rows, row{n.ID, r.IFRS17CSM})
			}
		}
	}
	slices.SortFunc(rows, func(a, b row) int { return strings.Compare(a.v.Unit, b.v.Unit) })
	f := vm20CSVText
	value := func(csmID, step string) string {
		i := strings.LastIndex(csmID, "/unit=")
		j := strings.LastIndex(csmID[:i], "/")
		out, ok := rep.Output(csmID[:j+1] + step + csmID[i:])
		if r, isResult := out.(*Result); ok && isResult && r.NotComputed == "" && len(r.Scalars) > 0 {
			return f(r.Scalars[0].Value)
		}
		return ""
	}
	var out [][]string
	for _, r := range rows {
		v := r.v
		entity, block, product, issueYear, profitability := v.place(place)
		fcfStep, lrcStep, lc, recovery, held := "fcf_current", "lrc", f(v.Items[IFRS17LossComponent]), "", "no"
		if v.Held {
			// A held group (IF6a): its loss-recovery component, the shipped
			// plan's held steps.
			fcfStep, lrcStep, lc, recovery, held = "held_fcf_current", "held_lrc", "", f(v.Items[IFRS17LossComponent]), "yes"
		}
		line := []string{v.shownCohortWords(profitability), entity, block, IFRS17ProductWords(product), issueYear, v.shownProfitability(profitability), value(r.id, fcfStep), f(v.FCFLocked), f(v.RA),
			f(v.Items[IFRS17CSMPart]), lc, value(r.id, lrcStep), f(v.CUFuture)}
		for _, p := range IFRS17CSMParts[2:] {
			line = append(line, f(v.Items[p]))
		}
		line = append(line, v.Curve)
		switch st := v.Statement; {
		case st != nil && v.Held:
			// A held group's revenue and expenses are one net amount (the
			// statement's); its finance income an expense's sign.
			line = append(line, "", "", f(0-st.FinancePL), f(0-st.FinanceOCI))
		case st != nil:
			line = append(line, f(st.Revenue()), f(st.ServiceExpenses()), f(st.FinancePL), f(st.FinanceOCI))
		default:
			line = append(line, "", "", "", "")
		}
		out = append(out, append(line, held, recovery))
	}
	return out
}

// underlyingShares are what each ceding line of a group of contracts
// issued gives the held group of each treaty covering it
// (IFRS17Underlying, by line then treaty): the group's losses on onerous
// contracts, their reversals, the loss component's allocation and the loss
// component at the close, each times the line's recovery share under the
// treaty, its PV of expected recoveries before non-performance over the
// group's PV of claims and investment components at the current curve
// (fcf, the read of the current rates' fulfillment cash flows). None for a
// group under no treaty.
func underlyingShares(fcf *Result, lines []string, v *IFRS17CSMValues) map[string]map[string]IFRS17Underlying {
	if fcf == nil || fcf.IFRS17 == nil || len(fcf.IFRS17.Recovered) == 0 {
		return nil
	}
	den := fcf.IFRS17.Claims + fcf.IFRS17.InvestmentComponent
	if den == 0 {
		return nil
	}
	it := v.Items
	loss := it[IFRS17CSMLossOnOnerous]
	newLoss := loss
	if !v.Initial {
		newLoss = math.Min(loss, math.Max(0, -it[IFRS17CSMNew])) // the part from contracts joining the group
	}
	out := map[string]map[string]IFRS17Underlying{}
	for _, l := range lines {
		for k, x := range fcf.IFRS17.Recovered[l] {
			share := x / den
			if out[l] == nil {
				out[l] = map[string]IFRS17Underlying{}
			}
			out[l][k] = IFRS17Underlying{Loss: share * loss, NewLoss: share * newLoss, Reversal: share * it[IFRS17CSMLCReversal],
				Allocation: share * it[IFRS17CSMLCAllocation], LC: share * it[IFRS17LossComponent]}
		}
	}
	return out
}
