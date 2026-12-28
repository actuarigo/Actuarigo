// Package compile compiles every active basis's plan into one run graph
// (VB01_5a; handoff 01 §3, §12): nested plans flattened, settings resolved,
// static whens decided, every per expanded, each step a node (or nodes) of
// one rungraph.Graph whose shared nodes (the base LCF run, a stress two
// bases need, the in-force snapshot) are one node each by key. What the
// compiler cannot build is a requirement with the nodes it affects, compiled
// as missing nodes whose output says "not computed: <reason>"; the rest
// still runs. Nothing here is reached with the model's valuations: list absent.
package compile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Inputs are the period's inputs the model itself does not name.
type Inputs struct {
	Adequacy []Adequacy
	// Files are a snapshot source's files (holdings, assumptions, market,
	// actuals, tables), hashed into its node's key. The in-force snapshot
	// defaults to the model's lines' in-force files.
	Files map[string][]string
	// Stresses are a regime's stress files by name (regime → name →
	// sensitivity file); a regime absent here reads its package's
	// stresses/*.yaml.
	Stresses map[string]map[string]string
	// Curves are curves given by name, ahead of the market snapshot: annual
	// effective spot rates by term in months (index m: m months), as
	// scenarios.NamedCurve.SpotsTo gives them, for pv_at_curve. A curve not
	// here, named "<snapshot step>.<curve>", is read from the market
	// snapshot (Files["market"], scenarios.LoadSnapshot).
	Curves map[string][]float64
	// Balances is the balances step kind's runtime (VB01_7b: a period's
	// opening and closing, reporting/period/balances.go); nil leaves
	// balances steps missing (a compile outside a period).
	Balances BalancesRuntime
	// Cache, when set, is where the graph finds the outputs of nodes an
	// earlier run computed, by key (the graph's Lookup): an LCF node's line
	// from the LCF store, a run node's lines likewise, a portable output
	// from the cache. Nil: every node runs (Verify).
	Cache Cache
	// ScenarioSets is the folder the compile writes the named scenario
	// sets of run steps' scenarios: into (VB01_11c; a period's work
	// folder); "" leaves such a step a requirement (a compile outside a
	// period).
	ScenarioSets string
	// Blobs is the period's blob store: where each scenario set's node
	// stores its files (VB01_11c) and a rolled snapshot (source: rolled)
	// puts its files (VB01_11d). Work is a folder under the period's work/
	// folder (removed after the run) the rolled snapshot is written into.
	// Nil or "": a rolled snapshot is a requirement (a compile outside a
	// period).
	Blobs *store.Store
	Work  string
	// Deferred, when set, takes the steps of a plan with ladder: in_close
	// that read the analysis of change, and every step reading them: they
	// are left out of this compile and built by Deferred.Finish once the
	// rungs are in the graph (a close's run, IF1b). Nil: they are built at
	// once, every rung read absent.
	Deferred *Deferred
	// Prior is the prior close's date (YYYY-MM-DD), "" or "none" for a
	// first close or a compile outside a period: where IFRS 17's period
	// of contracts initially recognized starts (IF2a).
	Prior string
	// PriorResults is the prior close's results folder (its node outputs,
	// as signed), "" for none: IFRS 17's onerous test reads each line's
	// ratio of risk adjustment to outflows there before the close starts
	// (IP1 §2), so no step of the graph reads the prior close for it.
	PriorResults string
	// Rung is the step of the analysis of change this compile is for, ""
	// for a close's own; RungsThrough are the ladder's rungs up to and
	// including it (an IFRS 17 supplied risk adjustment reads whether the
	// non-financial assumptions step is among them).
	Rung         string
	RungsThrough []string
}

// RunFunc is a node's run.
type RunFunc = func(context.Context, rungraph.Inputs) (rungraph.Output, error)

// BalancesRuntime builds the nodes of balances steps (VB01_7b). The
// compiler names the nodes and their dependencies; the runtime keys them
// and runs them.
type BalancesRuntime interface {
	// Read is a read member's key (the opening's identity: the prior's
	// SIGNED hash or the opening import's, with the names, so a
	// restatement of the prior changes it) and run; why is the
	// requirement when the opening cannot be read at all.
	Read(r BalancesRead) (key store.Hash, run RunFunc, why string)
	// Write is a write member's run: its Result's Balances are the rows
	// the period writes to balances.csv at sign-off.
	Write(w BalancesWrite) RunFunc
}

// OpeningRows is a balances runtime that also lists its opening's rows
// (a period's: at a first close, its opening balances import), read when
// the graph is compiled: IFRS 17 starts fresh the contracts issued before
// the period whose cohorts an imported opening leaves out (freshRecords).
type OpeningRows interface {
	OpeningRows() []BalanceRow
}

// BalancesRead is one member of a balances read.
type BalancesRead struct {
	Basis, Step string
	// Member is the step's member: "" (every owner), "block=<b>",
	// "entity=<e>" or "unit=<u>".
	Member  string
	Names   []string
	Opening map[string]string // plan.BalancesStep.Opening
}

// BalancesWrite is one member of a balances write.
type BalancesWrite struct {
	Basis, Step, Member string
	Names               []string
	// Kinds are the names' kinds (the plan's write: [{name, kind}],
	// VB01_13b); a name absent is an amount.
	Kinds map[string]string
	// Sources are the scalars of the steps it writes, each with the node
	// it came from; why is set when one was not computed.
	Sources func(rungraph.Inputs) (scalars []Sourced, why string)
	// Entities are the structure's blocks' entities (block → entity);
	// Entity the model's one entity, "" when it has none or several.
	Entities map[string]string
	Entity   string
	// Notice is the basis's unvetted notice its balances file carries (the
	// US stat basis's, US4; P10), "" for none.
	Notice string
	// NoneOK says the write may have no source at all: every step it
	// writes is per unit of a rule set over ceding lines only (IF6a), and
	// a model with no reinsurance has no such unit, so nothing is written.
	NoneOK bool
	// NoUnits is the reason the write gives when a name is missing and no
	// source is any unit's (an IFRS 17 close that formed no cohorts:
	// IFRS17NoCohortsText), "" to say the name is missing.
	NoUnits string
}

// Sourced is a scalar with the node it came from.
type Sourced struct {
	Node   string
	Scalar runner.Scalar
	// Ref is the scalar's curve file (its hash) when its step gives one
	// under the scalar's name (Result.Refs): a balance of kind curve
	// keeps it as its ref.
	Ref string
}

// BalanceRow is one row of balances.csv (VB01_7b).
type BalanceRow struct {
	Basis               string
	Entity, Block, Unit string
	Name, Kind          string
	Value               float64
	Ref, Node           string
	// Notice is the basis's notice (BalancesWrite.Notice), said once per
	// basis in balances.csv; never read back as a value.
	Notice string
}

// Requirements are what the compile could not build: never errors that
// block the rest. Any entry means sign-off waits (invariant 4).
type Requirements struct {
	// Inactive is inspection metadata only; it never contributes a requirement or key.
	Inactive []InactiveStep `yaml:"-" json:"-"`
	// heldFrom is the compile's record of the holdings each asset solve
	// starts from. It is absent if no asset solve was built at compile time.
	heldFrom     *heldSources
	Missing      []Missing
	Inputs       []MissingInput
	Capabilities []string // capabilities a plan requests that the registry lacks
	// Records are, per basis, block and reserve method, the records valued
	// and those not valued by reason (UC1a §3; records.go). Not a
	// requirement.
	Records         []RecordCount      `yaml:"-" json:"-"`
	EntityNotValued []EntityNotValued  `yaml:"-" json:"-"`
	CloseInputs     []CloseInputSource `yaml:"-" json:"-"`
	// Refused are the present inputs the compile refused, as the user
	// meets them (refused_input.go): their readers fail. Not a requirement.
	Refused []Refused `yaml:"-" json:"-"`
	// RefusedInputs are the requirements those refusals caused, set
	// aside until the run shows whether they failed a calculation
	// (KeepRefusedInputs).
	RefusedInputs []RefusedInput `yaml:"-" json:"-"`
	// IFRS17Groupings are the IFRS 17 bases' groupings of the contracts
	// issued (ifrs17_no_cohorts.go): a close whose grouping forms no
	// cohorts, for any cause, ends in one line (FormsNoCohorts).
	IFRS17Groupings []IFRS17Grouping `yaml:"-" json:"-"`
}

// Missing is a function, capability, solve target or engine entry point a
// step needs that is not there, with the nodes it affects.
type Missing struct {
	Basis, Step, Name, Kind string
	Nodes                   []string
}

// MissingInput is an input the model lacks, or records not valued, with the
// nodes it affects; Count is the records' count for records not valued.
// LeftOut marks records a valuation's reserve method refuses (UC1a): they
// are left out of that reserve and counted, the steps that would have read
// them (Nodes) are valued on the other records, and sign-off does not wait
// for them (the close says the sentence in its information).
type MissingInput struct {
	Kind, Ref, Member, Source, File string // optional structured readback, never part of the sentence
	Basis, What                     string
	Count                           int
	Nodes                           []string
	LeftOut                         bool
	// Plain: What is already in the pages' words (an IFRS 17 close's one
	// line when it formed no cohorts), said as written.
	Plain bool
}

// Empty reports whether nothing is required (records left out are not a
// requirement).
func (r Requirements) Empty() bool {
	return len(r.Missing) == 0 && len(r.Capabilities) == 0 && !slices.ContainsFunc(r.Inputs, func(in MissingInput) bool { return !in.LeftOut })
}

// Open are the inputs sign-off waits for: every input but the records left
// out (MissingInput.LeftOut).
func (r Requirements) Open() []MissingInput {
	out := make([]MissingInput, 0, len(r.Inputs))
	for _, in := range r.Inputs {
		if !in.LeftOut {
			out = append(out, in)
		}
	}
	return out
}

// Sentences are the requirements in words, one a line, in order.
func (r Requirements) Sentences() []string {
	var out []string
	for _, c := range r.Capabilities {
		out = append(out, fmt.Sprintf("capability %s is not in this build", c))
	}
	for _, m := range r.Missing {
		out = append(out, fmt.Sprintf("%s · %s: %s %s is not available: not computed (%s)", m.Basis, m.Step, m.Kind, m.Name, strings.Join(m.Nodes, ", ")))
	}
	for _, in := range r.Open() {
		out = append(out, fmt.Sprintf("%s: %s", in.Basis, in.What))
	}
	return out
}

// Result is a compiled node's output: what its dependants read.
type Result struct {
	SolverReadback        *SolverReadback
	CostOfCapitalReadback *CostOfCapitalReadback
	Scalars               []runner.Scalar
	// ScenarioScalars are a solve's kept scenario values (keep: scenarios,
	// US3a P6), each with Scenario set: never read as the step's value
	// (Scalars), only by the scenario statistics (cte, max_over_scenarios)
	// and written to the node's scenario tier.
	ScenarioScalars []runner.Scalar
	// Path is a portable year-end series, index 0 the valuation date.
	Path []float64
	// PathMonths gives actual months for a timed public path. MonthlyPath
	// supplies authoritative values at every integer month from zero.
	PathMonths  []int
	MonthlyPath []float64
	// PathNotComputed explains temporal unavailability without hiding scalars.
	PathNotComputed string
	// RunOffTerminals retains actual settled solve evidence, never a plan flag.
	RunOffTerminals []RunOffTerminal
	// NotesPortable marks deterministic computation notes keyed with their inputs.
	NotesPortable bool
	// Line is an LCF node's line value; Lines a run step's values, by line
	// then by scenario (in Scenarios' order).
	Line          *runner.LineValue
	Lines         map[string][]*runner.LineValue
	Scenarios     []int
	ScenarioNames []string // optional names in scenario-number order
	Solve         *runner.SolveOutcome
	Bool          *bool
	Exclusion     ExclusionOutcome
	CloseInput    CloseInput
	Snapshot      store.Hash
	// Units are a grouping step's units: unit → line → record ids.
	Units map[string]map[string][]string
	// Balances are a balances write's rows (VB01_7b).
	Balances []BalanceRow
	// Refs are a balances read's curve balances' blob hashes, by name
	// (opening: absent_is_new, IF2a): the curve file each unit keeps.
	Refs map[string]string
	// Notes are said beside the result (an opening read as zero).
	Notes []string
	// Groups are a grouping step's rows for groups.csv: its rule set's
	// carried rows and the rows of the records it assigned (VB01_7a).
	Groups []projection.UnitRow
	// Files are a scenario set node's files by hash: its layout, then its
	// data (VB01_11c).
	Files []store.Hash
	// Held is what solve members hold of their own, by owner (heldOf),
	// carried through collectors to a sum_no_offset's deficits.
	Held map[string]float64
	// Information are lines for the requirements note that do not block
	// sign-off (a sum_no_offset member's deficit).
	Information []string
	// Rolled are a rolled snapshot's files, stored as blobs.
	Rolled []RolledFile
	// NoUnit are the records a grouping step reading run results left with
	// no unit, per line (VB01_12c): known only when it runs, so a run
	// requirement (RunRequirements), and its readers' hole (noUnitHole).
	NoUnit []NoUnitCount
	// LeftOutRejected are an LCF node's line's rejection reasons the close
	// already says as records left out (compiler.rejectedLeftOut): its
	// counts of them are no run requirement (RunRequirements).
	LeftOutRejected []string
	// NotComputed is a missing node's reason ("not computed: …"), or a node
	// whose inputs were not computed.
	NotComputed string
	// Awaited is, on an exclusion test not computed for a cause of its
	// group's own, the test in plain words ("the stochastic exclusion test
	// of block wl, All Other, whose benefits are ceded in full"): what the
	// steps its gates leave undecided say they wait for (whenGate).
	Awaited string
	// ScenarioReserves are an exclusion test run's solves (US3b): one per
	// assumption cell, block (or group of blocks) and scenario, carried
	// through its collectors to exclusion_ratio.
	ScenarioReserves []ScenarioReserve
	// VM20 are a VM-20 minimum reserve's parts (vm20_minimum_reserve: one
	// per category of its group), VM20Records an allocation's policies
	// (vm20_allocation: the close's vm20_reserves.csv); US4.
	VM20        []VM20Part
	VM20Records []VM20Record
	// A missing scenario fund prevents a complete minimum for its group
	// and any block containing that group's business.
	VM20UnavailableGroups map[string]string
	VM20UnavailableBlocks map[string]string
	// Records are a step's per-record values (formula_reserve with
	// records: true, US4): an allocation's step:<id> driver reads them.
	Records []RecordValue
	// IFRS17 are an ifrs17_fcf step's components, read by its parts.
	IFRS17 *IFRS17Values
	// IFRS17CSM are an ifrs17_csm step's balances and items, read by its
	// parts.
	IFRS17CSM *IFRS17CSMValues
	// IFRS17RA is an ifrs17_ra step's risk adjustment and its pieces, read
	// by its parts and by ifrs17_ra_ratio.
	IFRS17RA *IFRS17RAValues
	// Collected are a collector's (ifrs17_ceded) runs, one map per unit
	// read, by line then scenario; IFRS17Underlying what each line's
	// underlying groups give the group of reinsurance contracts held of
	// each of its treaties (IF6a), by line then treaty, summed over the
	// groups read.
	Collected        []map[string][]*runner.LineValue
	IFRS17Underlying map[string]map[string]IFRS17Underlying
}

// RecordValue is one record's values in a step's result: its line and id,
// Value the step's value of it (formula_reserve: the opening reserve less
// the credit for reinsurance ceded, the VM-20 policy minimum NPR), Gross
// the opening reserve, DPA the deferred premium asset at the valuation
// date, DETNet and DETGross the deterministic exclusion test's sums of its
// future valuation net and guaranteed gross premiums (VM-20 6.B), and
// DETDeathsPE and DETDeathsCSO 6.B.5.d's interim measure (OT2b; 0 for a
// line without prudent-estimate mortality).
type RecordValue struct {
	Line, ID                  string
	Value, Gross, DPA         float64
	DETNet, DETGross          float64
	DETDeathsPE, DETDeathsCSO float64
	HasDET                    bool
}

// NoUnitCount is Count records of Line that rule set Rules of basis Basis
// gave no unit when it ran. Hole is the grouping step's run-time hole node
// (noUnitHole); Prefix the compile's node ID prefix: "" for the period's
// own graph, a rung's prefix in the analysis of change's ladder (a rung's
// count is never a period requirement: the rung's defects say it).
type NoUnitCount struct {
	Basis, Rules, Line string
	Count              int
	Hole, Prefix       string
}

// What is the requirement's sentence (without the basis).
func (n NoUnitCount) What() string {
	return fmt.Sprintf("%d records of %s have no %s unit (no run result, or a part with no value): not valued", n.Count, n.Line, n.Rules)
}

// basis is one active basis: its plan and resolved settings.
type basis struct {
	name     string // the top plan's regime
	prefix   string // its node IDs' prefix (CompileInto), "" for a period's own
	plan     *plan.Plan
	settings map[string]any
	methods  *methodTable // the plan's rule table (methods:), loaded on first use
}

// fstep is a flattened step.
type fstep struct {
	b             *basis
	id            string // "vm20.dr"
	ns            string // the namespace its refs resolve in: "vm20."
	s             *plan.Step
	p             *plan.Plan // the plan it belongs to
	scope         scope
	settings      map[string]any
	settingRef    string   // exact unavailable setting of a member, for typed requirement readback
	unset         []string // settings it reads that are not set
	missing       string   // why it is compiled as missing nodes, "" when not
	dropped       bool
	memberWhen    bool
	memberContext string
	// members are its static nodes by member ("" alone when no per); unit
	// steps have none until their expander runs.
	members []member
	unit    string // the rule set of a per: unit:<rules> step
	gate    string // its gate node, "" when no dynamic when
	// outer are the plan steps it is nested in, outermost first; gates
	// are their dynamic gates' nodes then its own, set when it is built
	// (a nested plan's gate gates every step in it, VB01_13b).
	outer []*fstep
	gates []string
	// hole is why a run step's own nodes are not computed though its LCF
	// nodes are (a named scenario set the snapshot cannot build, a bad
	// asset overlay), "" when they are.
	hole string
	// set is the named scenario set a run step projects on (VB01_11c),
	// nil for the model's scenarios.
	set *scenarioSet
	// built: its nodes are in the graph (a grouping step reading its run
	// result needs it built first, VB01_12c).
	built bool
	// modeled are a solve's choices (US3a, solveChoices), nil without a
	// solve or when they cannot be used.
	modeled *modeled
	// cell is the assumption cell (US3b, plan.RunStep.AssumptionCells) a
	// run step's nodes are built for, "" for a step without cells (and
	// for a cells step's own member node over its cells, cellNodes);
	// scenario is the one scenario a cell's per-scenario solve solves, 0
	// for every scenario of the step.
	cell     string
	scenario int
	// shockMember is the member a cell's declared stress reads its shock
	// at when the step has no member context of its own (cellNodes: the
	// block, or a unit's entity), "" otherwise.
	shockMember string
	// solveLines are the lines of a block an exclusion test group's solve
	// is over (groupLines), nil for the block whole.
	solveLines []string
}

type member struct{ name, id string }

type memberInputSource struct{ basis, ref, member string }

type compiler struct {
	// assetKeys are the blocks' asset input key parts by block and stress,
	// "" for a segment that does not load (assetInputs).
	assetKeys             map[[2]string]string
	bodyInputRequirements map[memberInputSource]int // body readers only; gate decisions remain independent
	stressWritten         map[string]bool           // the stress files stressChangeFile wrote
	prefix                string                    // every node ID's prefix (CompileInto)
	unusedSettings        []string                  // checkSettingsRegimes' lines: settings of a regime no active plan uses
	setup                 reporting.Setup
	model                 *runner.Model
	in                    Inputs
	g                     *rungraph.Graph
	req                   Requirements
	heldFrom              heldSources
	scenarios             []int
	failedBlocks          map[string]string
	withheld              map[string]withheldBlock // excludeEarnedRateBlocks
	steps                 []*fstep
	byID                  map[string]*fstep // basis name + "/" + flattened id
	// expanders by basis/ns/rules: the expander node's ID and the static
	// nodes fed with each unit's nodes of a step.
	expanders map[string]*expander
	// horizonLines are the lines given a horizon node at compile time
	// (horizonNodes); an expansion adds none for them (horizonUnitNodes).
	horizonLines map[string]bool
	// Records not valued, as missing nodes (holes) the steps that would
	// value them read: rejected records by line, records with no unit by
	// grouping step, uncovered records by basis (records.go).
	rejectHoles map[string][]*hole
	unitHoles   map[*fstep][]*hole
	coverHoles  map[*basis][]*hole
	built       bool // the static graph is built: an expansion reads holes, records no reader
	snapshots   map[string]*scenarios.Snapshot
	sets        map[store.Hash]*scenarioSet // the named scenario sets written, by key
	// rejectedLeftOut are, by line, the reasons of the rejected records a
	// basis leaves out and values the rest without (IFRS 17,
	// rejectsLeftOut in records.go): the line's runs pass those rows over
	// (runner.LineRun.RejectRows) and its LCF results' counts of them are
	// said once, in the close's information, never a run requirement.
	rejectedLeftOut map[string][]string

	// refused are the lines a chapter's reserve method refuses, left out
	// of it (refused.go); leftOut their records not valued, by basis,
	// product and method (one requirement each, marked LeftOut), in the
	// order met; counts the records each basis values and leaves out, by
	// block and method (Requirements.Records).
	refused       []*refusal
	emptied       []emptiedLine // lines every record of which is left out one by one (refused.go)
	leftOut       map[leftOutKey]*leftOut
	leftOutOrder  []leftOutKey
	entityLeftOut map[entityLeftOutKey]*gap
	counts        recordCounts

	// subgroupRead are, by a solve step's member node, the nodes its
	// <step>.subgroup part reads (US3a): a subgrouped block's own node →
	// its subgroup's solve; a step's collector → every subgroup's solve and
	// every other block's. A member not listed reads itself.
	subgroupRead map[string][]string
	shadowed     map[string]bool // snapshot shock sets a market step's own set replaced, said once
	goesDated    map[string]bool // GOES sets' start dates other than the close's, said once (US1a §3)
	// The carried groups.csv (Inputs.Files["groups"]) and its hash
	// ("none" without one), in the grouping nodes' keys (carried.go).
	carried     *projection.UnitTable
	carriedHash string
	// The runs behind LCF and run nodes' keys, for the graph's Lookup.
	lcfByKey map[store.Hash]runner.LineRun
	runByKey map[store.Hash][]runner.LineRun
	// gatedKeys are the keys of nodes behind a dynamic gate: never looked
	// up (a stored output would stand whatever the gate says).
	gatedKeys   map[store.Hash]bool
	memberGates []string
	// unservedSolves are the keys of static solve nodes that read a node
	// with no key: never looked up (readKeys, unserved). servable are
	// the keys of nodes a unit's expansion adds that the LateLookup may
	// serve (a solve or a per-record reserve whose key holds all it reads,
	// servable); pending each expansion node's key by ID until the graph
	// holds it (nodeKey). cacheMu guards the three: expansions run on the
	// executor's goroutines.
	unservedSolves map[store.Hash]bool
	servableKeys   map[store.Hash]bool
	pending        map[string]store.Hash
	cacheMu        sync.Mutex
	// refusedIn are the present inputs refused (refused_input.go): their
	// readers fail, never open requirements (IV1a).
	refusedIn refusedInputs
	// deferred are the steps Inputs.Deferred holds; rungs the analysis of
	// change their rung reads read, by basis (rung_reads.go), set by
	// Deferred.Finish (nil: every rung read absent).
	deferred map[*fstep]bool
	rungs    map[string]RungSource
}

// Compile compiles the bases' plans (one per active basis, loaded with a
// registry Register has filled) over the model into one graph. Its error is
// for a plan or setup the compiler cannot read (a setting the plan does not
// declare, a bad scope); everything else is a requirement.
func Compile(setup reporting.Setup, plans []*plan.Plan, model *runner.Model, in Inputs) (*rungraph.Graph, Requirements, error) {
	g := &rungraph.Graph{}
	req, err := CompileInto(g, "", setup, plans, model, in)
	if err != nil {
		return nil, req, err
	}
	return g, req, nil
}

// CompileInto is Compile adding the nodes to g, every node ID prefixed
// with prefix (an analysis of change rung's, VB01_8a: "aoc/expected/"), so
// a second compile on other inputs shares every node whose key it shares
// with the nodes already in g (an alias of the first) and adds the rest
// under its own IDs. Compile is CompileInto on a new graph with no prefix.
func CompileInto(g *rungraph.Graph, prefix string, setup reporting.Setup, plans []*plan.Plan, model *runner.Model, in Inputs) (Requirements, error) {
	c := &compiler{prefix: prefix, setup: setup, model: model, in: in, g: g, byID: map[string]*fstep{}, expanders: map[string]*expander{},
		rejectHoles: map[string][]*hole{}, unitHoles: map[*fstep][]*hole{}, coverHoles: map[*basis][]*hole{},
		lcfByKey: map[store.Hash]runner.LineRun{}, runByKey: map[store.Hash][]runner.LineRun{}, sets: map[store.Hash]*scenarioSet{}, subgroupRead: map[string][]string{}, unservedSolves: map[store.Hash]bool{}}
	var err error
	if err := c.loadCarried(); err != nil {
		return c.req, err
	}
	c.carryRolledStates(ifrs17RuleSets(plans))
	if c.scenarios, err = model.Scenarios(); err != nil {
		return c.req, err
	}
	for _, p := range plans {
		settings, err := resolveSettings(p, setup.Settings[p.Regime], nil, nil)
		if err != nil {
			return c.req, err
		}
		if err := c.checkSettingMembers(p, settings); err != nil {
			return c.req, err
		}
		b := &basis{name: p.Regime, prefix: prefix, plan: p, settings: settings}
		c.ifrs17Basis(b)
		if err := c.checkIFRS17(b); err != nil {
			return c.req, err
		}
		for _, cp := range p.Capabilities {
			for _, m := range p.AllMissing() {
				if m.Kind == plan.MissingCapability && m.Name == cp && !slices.Contains(c.req.Capabilities, cp) {
					c.req.Capabilities = append(c.req.Capabilities, cp)
				}
			}
		}
		top, unset, err := parseScope(p.Scope, withoutMemberSettings(p, settings))
		if err != nil {
			return c.req, fmt.Errorf("%s: %w", p.File, err)
		}
		if err := c.bindChapter(b, &top); err != nil {
			return c.req, err
		}
		if err := c.noEntityHoles(b, top); err != nil {
			return c.req, err
		}
		top, err = c.setupScope(p.Regime, top)
		if err != nil {
			return c.req, err
		}
		if top.empty {
			continue
		}
		if err := c.flatten(b, p, "", top, settings, unset, nil); err != nil {
			return c.req, err
		}
		if err := c.groupsNode(b); err != nil {
			return c.req, err
		}
		if err := c.indexNoteNode(b); err != nil {
			return c.req, err
		}
	}
	if err := c.checkScopeRegimes(plans); err != nil {
		return c.req, err
	}
	if err := c.checkSettingsRegimes(plans); err != nil {
		return c.req, err
	}
	c.omitUnusedVM20OptionIndices()
	if err := c.unusedSettingsNode(); err != nil {
		return c.req, err
	}
	c.excludeFailedBlocks()
	// Lines a chapter's reserve method refuses are left out of it (UC1a).
	if err := c.refusals(); err != nil {
		return c.req, err
	}
	c.excludeEarnedRateBlocks()
	for _, fs := range c.steps {
		c.decide(fs)
	}
	// Records not valued, counted before the steps are built: each count
	// is a missing node the steps valuing those records read (holes).
	if err := c.records(); err != nil {
		return c.req, err
	}
	if in.Deferred != nil {
		c.markDeferred()
	}
	for _, fs := range c.steps {
		if c.deferred[fs] {
			continue // built by Deferred.Finish, after the rungs
		}
		if err := c.build(fs); err != nil {
			return c.req, err
		}
	}
	if prefix == "" && setup.Regime == "us_stat" && len(in.Adequacy) > 0 {
		if err := c.addAdequacy(); err != nil {
			return c.req, err
		}
	}
	if err := c.horizonNodes(); err != nil {
		return c.req, err
	}
	c.built = true
	if in.Cache != nil {
		// The Lookup is one compile's (its LCF and run keys, its gates): a
		// second compile into the graph with a cache would replace it and
		// lose the first's gated keys, so it is refused (the ladder's rungs,
		// VB01_8a, compile without a cache).
		if c.g.Lookup != nil {
			return c.req, fmt.Errorf("compile: a cache is given to one compile per graph, and this graph already has a Lookup")
		}
		c.ungated()
		c.g.Lookup = c.lookup
		c.g.LateLookup = c.lateLookup
	}
	c.dropRefused()
	for i := range c.req.Inputs {
		c.req.Inputs[i].Nodes = dedup(c.req.Inputs[i].Nodes)
	}
	for i := range c.req.Missing {
		c.req.Missing[i].Nodes = dedup(c.req.Missing[i].Nodes)
	}
	if c.heldFrom.byBasis != nil {
		c.req.heldFrom = &c.heldFrom
	}
	return c.req, nil
}

// checkSettingsRegimes: a settings: entry of the reporting setup for a
// regime no active plan (nor a plan one nests) names is kept but not used:
// a basis turned off keeps its settings in the file for when it is turned
// back on. Each such regime is one information line, so a misspelled regime
// name is still seen.
func (c *compiler) checkSettingsRegimes(plans []*plan.Plan) error {
	c.unusedSettings = nil
	for _, r := range StrayRegimes(c.setup.Settings, plans) {
		c.unusedSettings = append(c.unusedSettings, fmt.Sprintf("The settings for %s are kept but not used: no basis that is on is %s.", r, r))
	}
	return nil
}

// StrayRegimes are the regimes of settings (regime → setting → value) that
// no plan of plans, nor a plan one nests, names, sorted: the settings
// checkSettingsRegimes keeps but does not use. The setup page's save reads
// it too (a basis changed to one of another regime).
func StrayRegimes(settings map[string]map[string]any, plans []*plan.Plan) []string {
	named := map[string]bool{}
	var walk func(p *plan.Plan)
	walk = func(p *plan.Plan) {
		if named[p.Regime] {
			return
		}
		named[p.Regime] = true
		for i := range p.Steps {
			if n := p.Steps[i].Nested; n != nil && n.Loaded != nil {
				walk(n.Loaded)
			}
		}
	}
	for _, p := range plans {
		walk(p)
	}
	var stray []string
	for r := range settings {
		if !named[r] {
			stray = append(stray, r)
		}
	}
	sort.Strings(stray)
	return stray
}

// unusedSettingsNode says checkSettingsRegimes' lines once in the period's
// information (an unkeyed node: never cached, never a requirement).
func (c *compiler) unusedSettingsNode() error {
	if len(c.unusedSettings) == 0 || c.prefix != "" {
		return nil
	}
	lines := slices.Clone(c.unusedSettings)
	_, err := c.g.Add(rungraph.Node{ID: "setup/unused_settings", Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		return &Result{Information: lines}, nil
	}})
	return err
}

// flatten adds p's steps under prefix: a plan step's nested plan in its
// place, ids prefixed, scopes intersected, overrides applied; outer are the
// plan steps p is nested in, outermost first (their dynamic gates gate
// every nested step, VB01_13b).
func (c *compiler) flatten(b *basis, p *plan.Plan, prefix string, sc scope, settings map[string]any, unset []string, outer []*fstep) error {
	for i := range p.Steps {
		s := &p.Steps[i]
		own, u, err := parseScope(s.Scope, withoutMemberSettings(p, settings))
		if err != nil {
			return fmt.Errorf("%s:%d: step %s: %w", s.File, s.Line, s.ID, err)
		}
		if err := c.bindChapter(b, &own); err != nil {
			return fmt.Errorf("%s:%d: step %s: %w", s.File, s.Line, s.ID, err)
		}
		c.bindNew(b, s, &own)
		decls := settingDecls(p)
		if own.lineSettings != nil {
			out, err := c.lineSettingOut(p, settings, own.lineSettings)
			if err != nil {
				return fmt.Errorf("%s:%d: step %s: %w", s.File, s.Line, s.ID, err)
			}
			own = own.intersect(scope{outLines: out})
		}
		if own.ceded {
			own = own.intersect(scope{outLines: c.cededOut()})
		}
		u = slices.DeleteFunc(u, func(name string) bool { return decls[name].Per != "" })
		u = append(slices.Clone(unset), u...)
		in := sc.intersect(own)
		if s.Kind == plan.KindPlan {
			n := s.Nested.Loaded
			chapter, _ := s.Scope["chapter"].(string)
			ns, err := resolveSettings(n, givenSettings(c.setup, n, chapter), s.Nested.Overrides, settings)
			if err != nil {
				return fmt.Errorf("%s:%d: step %s: %w", s.File, s.Line, s.ID, err)
			}
			if err := c.checkSettingMembers(n, ns); err != nil {
				return err
			}
			ntop, nu, err := parseScope(n.Scope, withoutMemberSettings(n, ns))
			if err != nil {
				return fmt.Errorf("%s: %w", n.File, err)
			}
			if err := c.bindChapter(b, &ntop); err != nil {
				return fmt.Errorf("%s: %w", n.File, err)
			}
			in = in.intersect(ntop)
			u = append(u, nu...)
			if !c.keepsAnyLine(in) && in.chapter != "" {
				continue // a chapter of the rule table no record falls in: nothing to value (US2b)
			}
			if !c.keepsAnyLine(in) {
				c.req.Inputs = append(c.req.Inputs, MissingInput{Basis: b.name, What: fmt.Sprintf("scope of %s is empty for this model", prefix+s.ID)})
				continue
			}
			// The plan step itself stays, as the nested plan's result.
			fs := &fstep{b: b, id: prefix + s.ID, ns: prefix, s: s, p: p, scope: in, settings: settings, unset: u, outer: outer}
			if err := c.flatten(b, n, prefix+s.ID+".", in, ns, u, append(slices.Clone(outer), fs)); err != nil {
				return err
			}
			c.add(fs)
			continue
		}
		c.add(&fstep{b: b, id: prefix + s.ID, ns: prefix, s: s, p: p, scope: in, settings: settings, unset: u, outer: outer})
	}
	return nil
}

// keepsAnyLine reports whether the scope keeps a line of the model.
func (c *compiler) keepsAnyLine(sc scope) bool {
	for _, l := range c.model.Lines() {
		if sc.keepsLine(l) {
			return true
		}
	}
	return false
}

func (c *compiler) add(fs *fstep) {
	c.steps = append(c.steps, fs)
	c.byID[fs.b.name+"/"+fs.id] = fs
}

// LadderSettings are the settings of a basis the analysis of change's ladder
// reads (reporting/aoc: aoc_order, aoc_full_components), which a plan does
// not declare: the compiler passes over them.
var LadderSettings = []string{"aoc_order", "aoc_full_components"}

// resolveSettings is a plan's settings: the setup's values for its regime,
// strict against its declared settings, then overrides (a value
// "setting.<name>" reads the parent's).
func resolveSettings(p *plan.Plan, given map[string]any, overrides map[string]any, parent map[string]any) (map[string]any, error) {
	decl := map[string]plan.SettingDecl{}
	for _, d := range p.Registered {
		decl[d.Name] = d
	}
	for _, d := range p.Settings {
		decl[d.Name] = d
	}
	out := map[string]any{}
	names := make([]string, 0, len(given))
	for k := range given {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		if slices.Contains(LadderSettings, k) {
			continue // the analysis of change's (reporting/aoc), not the plan's
		}
		d, ok := decl[k]
		if !ok {
			return nil, fmt.Errorf("reporting setup: settings: %s: %q is not a setting of %s", p.Regime, k, p.File)
		}
		v, present := withoutBlanks(d, given[k])
		if !present {
			continue // a blank runs at its declared meaning: the default (EB1a)
		}
		if err := checkSetting(d, v); err != nil {
			return nil, prefixed("reporting setup: settings: "+p.Regime, k, err)
		}
		out[k] = numericSetting(d, v)
	}
	// A plan's own default (EB1a) stands for a setting the setup leaves out;
	// a registered setting's default, and a file setting's (the plan's own
	// file, settingFile), stay with their readers.
	for _, d := range p.Settings {
		if _, set := out[d.Name]; !set && d.Default != nil && d.Kind != "file" {
			if err := checkSetting(d, d.Default); err != nil {
				return nil, fmt.Errorf("%s: setting %s: default: %w", p.File, d.Name, err)
			}
			out[d.Name] = d.Default
		}
	}
	for k, v := range overrides {
		if s, ok := v.(string); ok && strings.HasPrefix(s, "setting.") {
			pv, ok := parent[strings.TrimPrefix(s, "setting.")]
			if !ok {
				delete(out, k)
				continue
			}
			v = pv
		}
		if d, ok := decl[k]; ok {
			// The loader checks an override against values:, not values_from.
			if err := checkSetting(d, v); err != nil {
				return nil, fmt.Errorf("%s: overrides: %s: %w", p.File, k, err)
			}
			v = numericSetting(d, v)
		}
		out[k] = v
	}
	return out, nil
}

// numericSetting is a checked number, rate or integer setting with each
// value the YAML reader left as text (3e+07: exponent form with no decimal
// point, which yamlx.YAMLNumber reads) given as the number, in a member
// map too, so every reader of the setting sees a number. A value with no
// such text is returned as it is (the same map, not a copy).
func numericSetting(d plan.SettingDecl, v any) any {
	switch d.Kind {
	case "rate", "number", "integer":
	default:
		return v
	}
	if !hasNumberText(v) {
		return v
	}
	switch x := v.(type) {
	case string:
		f, _ := yamlx.YAMLNumber(x)
		return f
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, y := range x {
			out[k] = numericSetting(d, y)
		}
		return out
	}
	return v
}

// hasNumberText is whether v, or a value of a map in it, is text that
// yamlx.YAMLNumber reads as a number.
func hasNumberText(v any) bool {
	switch x := v.(type) {
	case string:
		_, ok := yamlx.YAMLNumber(x)
		return ok
	case map[string]any:
		for _, y := range x {
			if hasNumberText(y) {
				return true
			}
		}
	}
	return false
}

func checkSetting(d plan.SettingDecl, v any) error { return checkSettingAt(d, v, d.Name) }

// checkSettingAt is checkSetting with key naming where the value was given
// in a range refusal: the setting's name, with the block or entity after it
// for a member's value (ecr.entities.bermuda).
func checkSettingAt(d plan.SettingDecl, v any, key string) error {
	if memberMap, ok := v.(map[string]any); ok && !shareOrAmountValue(d, v) {
		return checkMemberSetting(d, memberMap)
	}
	switch d.Kind {
	case plan.KindShareOrAmount:
		return checkShareOrAmount(v, key)
	case "list":
		values, ok := textList(v)
		if !ok {
			return fmt.Errorf("%v is not a list of text values", v)
		}
		choice := d
		choice.Kind = "choice"
		for _, value := range values {
			if err := checkSetting(choice, value); err != nil {
				return err
			}
		}
	case "choice":
		s := fmt.Sprint(v)
		if len(d.Values) > 0 && !slices.Contains(d.Values, s) {
			return fmt.Errorf("%q is not one of %s", s, strings.Join(d.Values, ", "))
		}
		if d.ValuesFrom != "" {
			values, err := valuesFrom(d.ValuesFrom)
			if err != nil {
				return err
			}
			if !slices.Contains(values, s) {
				return fmt.Errorf("%q is not one of %s (values_from %s)", s, strings.Join(values, ", "), filepath.Base(d.ValuesFrom))
			}
		}
	case "rate", "number":
		f, ok := yamlx.YAMLNumber(v)
		if !ok {
			return fmt.Errorf("%v is not a number", v)
		}
		return checkRange(d, f, key)
	case "integer":
		f, ok := yamlx.YAMLNumber(v)
		if !ok || f != math.Trunc(f) {
			return fmt.Errorf("%v is not a whole number", v)
		}
		return checkRange(d, f, key)
	case "bool":
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("%v is not true or false", v)
		}
	case "date":
		if _, err := date(v); err != nil {
			return err
		}
	case "file":
		if s, ok := v.(string); !ok || strings.TrimSpace(s) == "" {
			return fmt.Errorf("%v is not a file's path", v)
		}
	}
	return nil
}

// checkRange is the setting's declared range (min: and max:, inclusive)
// through yamlx's shared checks: "<key> = <value> is outside [lo, hi]" or
// "... must be at least <min>". No range declared is no check.
func checkRange(d plan.SettingDecl, f float64, key string) error {
	var err error
	switch {
	case d.Min != nil && d.Max != nil:
		err = yamlx.Within(key, f, *d.Min, *d.Max)
	case d.Min != nil:
		err = yamlx.AtLeast(key, f, *d.Min)
	case d.Max != nil:
		err = yamlx.Within(key, f, math.Inf(-1), *d.Max)
	}
	if err != nil {
		return rangeError{err}
	}
	return nil
}

// rangeError is a range refusal: it already names the setting and the block
// or entity, so the callers that prefix a setting's errors with them leave
// it as it is.
type rangeError struct{ error }

func (e rangeError) Unwrap() error { return e.error }

// prefixed is err with where before it; a rangeError names its own place
// (the setting and member), so only outer is put before it.
func prefixed(outer, where string, err error) error {
	if errors.As(err, &rangeError{}) {
		return fmt.Errorf("%s: %w", outer, err)
	}
	if where != "" {
		outer += ": " + where
	}
	return fmt.Errorf("%s: %w", outer, err)
}

// evalStatic decides a when with no step refs: ok false when a setting it
// reads is not set.
func evalWhen(e *plan.Expr, settings map[string]any, refs func(string) (bool, bool)) (v, ok bool) {
	switch e.Op {
	case "cmp":
		s, set := settings[e.Setting]
		if !set {
			return false, false
		}
		if t, isT := s.(time.Time); isT {
			return t.Format(yamlx.DateLayout) == e.Value, true
		}
		return fmt.Sprint(s) == e.Value, true
	case "ref":
		return refs(e.Step)
	case "not":
		v, ok := evalWhen(e.L, settings, refs)
		return !v, ok
	case "and", "or":
		l, lok := evalWhen(e.L, settings, refs)
		r, rok := evalWhen(e.R, settings, refs)
		if e.Op == "and" {
			return l && r, lok && rok
		}
		return l || r, lok && rok
	}
	return false, false
}

func hashText(parts ...string) store.Hash {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%s\n", p)
	}
	return store.Hash(hex.EncodeToString(h.Sum(nil)))
}

// fileHash is the SHA-256 of the file at path; for one sensitivity of a
// sensitivities file by its name (runner.SensitivityIn, UP2b), of the
// file's bytes and the name.
func fileHash(path string) (string, error) {
	path, sens := runner.SplitSensitivity(path)
	f, err := yamlx.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	if sens != "" {
		fmt.Fprintf(h, "\nsensitivity %s", sens)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// nodeID is "<basis>/<flattened id>[/<member>]".
func nodeID(fs *fstep, m string) string {
	id := fs.b.prefix + fs.b.name + "/" + fs.id
	if fs.cell != "" {
		id += "/stress=" + fs.cell // an assumption cell's nodes (US3b)
	}
	if m != "" {
		id += "/" + m
		if strings.HasPrefix(m, "stress=") && fs.memberContext != "" {
			id += "/" + fs.memberContext
		}
	}
	return id
}

// refStep resolves a ref (an id or id.part) read by fs: the step, and the
// member part names ("" for all).
func (c *compiler) refStep(fs *fstep, ref string) (*fstep, string) {
	id, part, _ := strings.Cut(ref, ".")
	t := c.byID[fs.b.name+"/"+fs.ns+id]
	if t == nil {
		return nil, ""
	}
	if t.s.Kind == plan.KindPlan {
		inner := t.id + "."
		if part != "" {
			if u := c.byID[fs.b.name+"/"+inner+part]; u != nil {
				return u, ""
			}
			return nil, ""
		}
		// The nested plan's result: its last step that is not a balances
		// or pack step.
		n := t.s.Nested.Loaded
		for i := len(n.Steps) - 1; i >= 0; i-- {
			if k := n.Steps[i].Kind; k != plan.KindBalances && k != plan.KindPack && k != plan.KindPlan {
				return c.byID[fs.b.name+"/"+inner+n.Steps[i].ID], ""
			}
		}
		return nil, ""
	}
	return t, part
}

// reads are the steps fs reads for its nodes' data: of, uses and by
// (plan.Step.Reads; its when's refs are its gate's, gateNode).
func (fs *fstep) reads() []string {
	out := fs.s.ReadsOf(plan.ReadOf, plan.ReadUses, plan.ReadBy, plan.ReadAssets, plan.ReadArg)
	for _, r := range fs.s.Reads() {
		if r.Kind == plan.ReadRung && r.In != plan.ReadWhen {
			out = append(out, r.Ref) // a when's rung reads are its gate's
		}
	}
	return out
}

// ensureGate compiles fs's dynamic when into its gate node, once (a plan
// step's is compiled when its first nested step is built).
func (c *compiler) ensureGate(fs *fstep) error {
	if fs.gate != "" || fs.dropped || fs.s.WhenExpr == nil || c.unitGate(fs) {
		return nil // a gate per unit is built in its unit's expansion (US3b)
	}
	if _, steps := fs.s.WhenExpr.Refs(); len(steps) == 0 {
		return nil
	}
	return c.gateNode(fs)
}

// gateText is fs's gates as a key part: its own gate's node alone when it
// is the only one, "" when none.
func (fs *fstep) gateText() string {
	gates := fs.gates
	if fs.memberContext != "" {
		gates = slices.Clone(gates)
		for i := range gates {
			gates[i] = strings.TrimPrefix(gates[i], fs.b.prefix)
		}
	}
	return strings.Join(gates, " ")
}

// missingNode is a node whose output says not computed, with the reason.
// gated is a keyed node's key with its step's dynamic gate in it: a gated
// node is never an ungated one's alias, nor an ungated one its (the gate
// is a dependency the alias would drop). The key is unchanged without a
// gate, and "" (a node that is not keyed) stays "".
func gated(fs *fstep, key store.Hash) store.Hash {
	if len(fs.gates) == 0 || key == "" {
		return key
	}
	return hashText(string(key), "gate "+fs.gateText())
}

func missingNode(id, reason string) rungraph.Node {
	return rungraph.Node{ID: id, Run: notComputed(id, reason)}
}

// notComputed is a missing node's run: a scalar marked "not computed:
// <reason>", so a build-up shows the hole.
func notComputed(id, reason string) func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
	return func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		return &Result{Scalars: []runner.Scalar{{Name: id}}, NotComputed: "not computed: " + reason}, nil
	}
}

// requireMissing records that fs is compiled as missing nodes for reason.
func (c *compiler) markMissing(fs *fstep, kind, name string) {
	fs.missing = fmt.Sprintf("%s %s is not available", kind, name)
	if c.built {
		return
	}
	c.req.Missing = append(c.req.Missing, Missing{Basis: fs.b.name, Step: fs.id, Name: name, Kind: kind})
}

// affects adds node ids to the last requirement naming fs.
func (c *compiler) affects(fs *fstep, ids []string) {
	if c.built {
		return
	}
	for i := range c.req.Missing {
		if m := &c.req.Missing[i]; m.Basis == fs.b.name && m.Step == fs.id {
			m.Nodes = append(m.Nodes, ids...)
		}
	}
	for i := range c.req.Inputs {
		if m := &c.req.Inputs[i]; m.Basis == fs.b.name && strings.Contains(m.What, "("+fs.id+")") {
			m.Nodes = append(m.Nodes, ids...)
		}
	}
}

// requireInput records that fs is not computed for what, and returns the
// requirement for the caller to add to before the next one is made. Once the
// graph is built (c.built) it lists nothing: steps are then built while the
// graph runs, several at a time, and the close already has its requirements.
// fs is still marked, and its nodes say what (RunNotComputed lists it). Every
// function here that writes c.req and that a running step can reach does the
// same (TestRequirementWritesGuarded).
func (c *compiler) requireInput(fs *fstep, what string) *MissingInput {
	fs.missing = what
	in := MissingInput{Basis: fs.b.name, What: what + " (" + fs.id + ")"}
	if c.built {
		return &in
	}
	c.req.Inputs = append(c.req.Inputs, in)
	return &c.req.Inputs[len(c.req.Inputs)-1]
}

// planMissing is the registry's Missing entry for the step, if any.
func planMissing(fs *fstep) (plan.Missing, bool) {
	for _, m := range fs.p.Missing {
		if m.Step == fs.s.ID && m.Kind != plan.MissingCapability {
			return m, true
		}
	}
	return plan.Missing{}, false
}

// decide makes the step's static decisions before anything is built: a
// setting it reads that is not set, its static when (false drops it).
func (c *compiler) decide(fs *fstep) {
	s := fs.s
	if len(fs.unset) > 0 {
		c.requireInputRef(fs, "setting", fs.unset[0], "", fmt.Sprintf("setting %s of %s is not set", fs.unset[0], fs.p.Regime))
	}
	// Static when: decided here.
	if s.WhenExpr != nil && fs.missing == "" {
		_, steps := s.WhenExpr.Refs()
		if fs.memberWhen = hasMemberWhen(fs); fs.memberWhen {
			fs.dropped = c.noMemberUsesStep(fs)
			return
		}
		if len(steps) == 0 {
			v, ok := evalWhen(s.WhenExpr, fs.settings, nil)
			if !ok {
				sets, _ := s.WhenExpr.Refs()
				c.requireInputRef(fs, "setting", sets[0], "", fmt.Sprintf("setting %s of %s is not set", sets[0], fs.p.Regime))
			} else if !v {
				c.recordInactive(fs, "")
				fs.dropped = true
			}
		}
	}
}

// build compiles one flattened step into nodes.
func (c *compiler) build(fs *fstep) error {
	s := fs.s
	if fs.dropped {
		return nil
	}
	if s.Kind == plan.KindPlan {
		return nil // its result is its nested plan's last step (refStep)
	}
	if m, ok := planMissing(fs); ok && fs.missing == "" {
		c.markMissing(fs, m.Kind, m.Name)
	}
	if fs.missing == "" {
		switch s.Kind {
		case plan.KindRun:
			if s.Run.Scenarios != "" {
				set, why, err := c.scenarioSet(fs, s.Run.Scenarios)
				if err != nil {
					return err
				}
				if why != "" {
					// The set cannot be built: the step's own nodes are not
					// computed, listed in the requirement naming the set.
					fs.hole = c.setRequirement(fs, why)
				}
				fs.set = set
			}
			// Its runs read the set's scenarios, else (none named, or the set
			// not built) the projection's.
			if err := c.checkIndexPaths(fs, fs.set); err != nil {
				return err
			}
			if sv := s.Run.Solve; fs.hole == "" && sv != nil && sv.Target == "collar" {
				if why := collarArgs(sv); why != "" {
					c.markMissing(fs, "solve args", "collar ("+why+")")
				}
			}
			if sv := s.Run.Solve; fs.hole == "" && fs.missing == "" && sv != nil {
				if why := statisticFits(sv); why != "" {
					c.markMissing(fs, "solve statistic", why)
				}
			}
			if sv := s.Run.Solve; fs.hole == "" && fs.missing == "" && sv != nil {
				// The modeled reserve's choices (US3a, P5).
				mc, why := c.solveChoices(fs)
				if why != "" {
					c.markMissing(fs, "solve args", sv.Target+" ("+why+")")
				}
				fs.modeled = mc
				if mc != nil && mc.keep {
					// The kept scenarios fit in memory before anything grows (P6).
					n, blocks := len(c.scenariosOf(fs)), 0
					if st := c.model.Structure(); st != nil {
						blocks = len(st.Blocks)
					}
					values := keptPerScenario
					if mc.aggregate {
						values *= 2 // a subgroup's and each block's own
					}
					if _, err := runner.CheckKeptScenarios(n, blocks, values); err != nil {
						c.requireInput(fs, err.Error())
					}
				}
			}
		case plan.KindDerived:
			// A per-unit net premium reserve on a chapter's template basis
			// (US4) that cannot be written: one requirement for the step, its
			// units' nodes each not computed with it.
			if de := s.Derived; de.Fn == "formula_reserve" && strings.HasPrefix(s.Per, "unit:") {
				if method, _ := de.Args["method"].(string); method != FormulaReserveLine && nprTemplate(fs, method) != "" {
					if why := c.nprWhy(fs); why != "" {
						c.requireInput(fs, why)
						c.noteCloseInput(fs, why, c.nprCloseInput(fs))
					}
				}
			}
		case plan.KindBalances:
			if c.in.Balances == nil {
				c.markMissing(fs, "step kind", "balances (outside a period)")
			}
		case plan.KindPack:
			c.markMissing(fs, "step kind", "pack (roadmap 1.10)")
		}
		if fs.missing == "" {
			c.keyChecks(fs)
		}
	}
	// Members.
	var members []string
	switch {
	case s.Per == "":
		members = []string{""}
	case s.Per == "block" || s.Per == "entity":
		st := c.model.Structure()
		if st == nil {
			c.requireInput(fs, "the model has no structure, so per "+s.Per+" has no members")
			members = []string{""}
			break
		}
		if s.Per == "block" {
			for _, b := range st.Blocks {
				// An asset split values a block of two chapters' records
				// only (US2b §5.4).
				if c.blockInScope(fs, b) && (s.Derived == nil || s.Derived.Fn != "asset_split" || c.splitMember(fs, b)) {
					members = append(members, "block="+b.Name)
				}
			}
		} else {
			for _, e := range st.Entities {
				// An entity with no blocks has nothing to value: no member
				// (VB01_12e).
				if slices.ContainsFunc(st.Blocks, func(b projection.Block) bool { return b.Entity == e.Name && c.blockInScope(fs, b) }) {
					members = append(members, "entity="+e.Name)
				}
			}
		}
	case s.Per == "line":
		// The lines of the step's scope (an IFRS 17 line out of scope has
		// no member).
		for _, l := range c.model.Lines() {
			if fs.scope.keepsLine(l) {
				members = append(members, "line="+l.Name)
			}
		}
	case s.Per == "stress":
		names, err := c.stressNames(fs)
		if err != nil {
			return err
		}
		for _, n := range names {
			members = append(members, "stress="+n)
		}
	case strings.HasPrefix(s.Per, "unit:"):
		fs.unit = strings.TrimPrefix(s.Per, "unit:")
	}
	// Dynamic gates: the enclosing plan steps', then its own.
	for _, o := range fs.outer {
		if err := c.ensureGate(o); err != nil {
			return err
		}
		if o.gate != "" {
			fs.gates = append(fs.gates, o.gate)
		}
	}
	if !fs.memberWhen {
		if err := c.ensureGate(fs); err != nil {
			return err
		}
	}
	if fs.gate != "" {
		fs.gates = append(fs.gates, fs.gate)
	}
	if fs.unit != "" {
		if fs.hole != "" {
			for i := range c.req.Inputs {
				if x := &c.req.Inputs[i]; x.Basis == fs.b.name && x.What == fs.hole {
					x.Nodes = append(x.Nodes, nodeID(fs, "unit=*"))
				}
			}
			c.markHoleNode(fs, nodeID(fs, "unit=*"))
		}
		return c.unitStep(fs)
	}
	for _, m := range members {
		if id, err := c.checkRungReads(fs, m); err != nil || id != "" {
			if err != nil {
				return err
			}
			fs.members = append(fs.members, member{name: m, id: id})
			continue
		}
		mfs, dropped, err := fs, false, error(nil)
		if !blockStressRun(fs) {
			mfs, dropped, err = c.prepareMember(fs, m)
		}
		if err != nil {
			return err
		}
		if dropped {
			continue
		}
		id, err := c.memberNodes(mfs, m, nil, c.rungKeyed(mfs, m, "", c.memberEmitter(mfs, m)))
		if err != nil {
			return err
		}
		fs.members = append(fs.members, member{name: m, id: id})
	}
	fs.built = true
	if fs.missing != "" {
		ids := make([]string, 0, len(fs.members))
		for _, m := range fs.members {
			ids = append(ids, m.id)
		}
		c.affects(fs, ids)
	}
	return nil
}

// blockInScope reports whether a block has a line the step's scope keeps.
func (c *compiler) blockInScope(fs *fstep, b projection.Block) bool {
	for _, l := range c.model.Lines() {
		if slices.Contains(b.Lines, l.Name) && fs.scope.keepsLine(l) {
			return true
		}
	}
	return false
}

// stressNames are a stress step's stresses: regime_required (the regime's
// files) or the names listed, each of which must have a file.
func (c *compiler) stressNames(fs *fstep) ([]string, error) {
	files := c.stressFiles(fs)
	var want []string
	if fs.s.Run == nil || len(fs.s.Run.Stresses) == 0 || slices.Equal(fs.s.Run.Stresses, []string{"regime_required"}) {
		for n := range files {
			want = append(want, n)
		}
		for _, d := range fs.b.plan.Stresses {
			if d.Change != nil && !slices.Contains(want, d.Name) {
				want = append(want, d.Name)
			}
		}
		sort.Strings(want)
		if len(want) == 0 {
			c.requireInputRef(fs, "stress", "", "", fmt.Sprintf("the regime-required stresses of %s are not in the package (stresses/)", fs.p.Regime))
		}
		return want, nil
	}
	for _, n := range fs.s.Run.Stresses {
		if stressChange(fs, n) != nil {
			want = append(want, n) // declared by its change: the engine writes its file (EB1a)
			continue
		}
		if _, ok := files[n]; !ok {
			if blockStressRun(fs) {
				// Keep the explicitly requested member: its block gates precede file
				// opening, and an active absence must remain an uncomputed input.
				want = append(want, n)
				continue
			}
			c.requireInputRef(fs, "stress", n, "", fmt.Sprintf("stress file %s is absent", n))
			continue
		}
		want = append(want, n)
	}
	return want, nil
}

func (c *compiler) stressFiles(fs *fstep) map[string]string {
	regime := fs.b.name
	if m, ok := c.in.Stresses[regime]; ok {
		return m
	}
	out := map[string]string{}
	matches, _ := filepath.Glob(filepath.Join(fs.b.plan.Dir, "stresses", "*.yaml"))
	for _, f := range matches {
		out[strings.TrimSuffix(filepath.Base(f), ".yaml")] = f
	}
	return out
}

// depsOne are the node ids one read (an id or id.part) of fs's member m
// resolves to: the step's nodes (the same member where both are per the
// same thing; the named stress for id.part). A read of a unit step is a
// read of its expander (fed later); in a unit context (unit != "") a read
// of a unit step of the same rule set is that unit's node. ok is false for
// a read of a dropped step or of no step.
func (c *compiler) depsOne(fs *fstep, m, ref, unit string) (ids []string, ok bool) {
	if _, _, rung := plan.SplitRungRef(ref); rung {
		ids, _, _ = c.rungRead(fs, m, ref, unit) // an absent read has no node (checkRungReads)
		return ids, true
	}
	t, part := c.refStep(fs, ref)
	if t == nil || t.dropped {
		return nil, false
	}
	// A read of a nested plan's result from the basis's own steps reads
	// the basis's uncovered records too (records in no nested plan's scope).
	if raw, _, _ := strings.Cut(ref, "."); fs.ns == "" && unit == "" {
		if rt := c.byID[fs.b.name+"/"+raw]; rt != nil && rt.s.Kind == plan.KindPlan {
			// Records left out of a chapter are read by a read of that
			// chapter's result only (UC1a).
			hs := slices.DeleteFunc(c.memberHoles(c.coverHoles[fs.b], m), func(h *hole) bool { return h.leftOut && h.plan != nil && h.plan != rt })
			ids = append(ids, c.readHoles(hs, nodeID(fs, m))...)
		}
	}
	if t.unit != "" {
		if unit != "" && t.unit == fs.unit && t.b == fs.b && t.ns == fs.ns {
			if cellPart(t, part) {
				cell := *t
				cell.cell = part
				return []string{nodeID(&cell, "unit="+unit)}, true // <step>.<cell>
			}
			if fcf, known := ifrs17FCFPart(t, part); fcf && known {
				return []string{nodeID(t, "unit="+unit) + "/" + part}, true // <step>.<component>
			}
			if ra, known := ifrs17RAPart(t, part); ra && known {
				return []string{nodeID(t, "unit="+unit) + "/" + part}, true // <step>.<part>
			}
			if csm, known := ifrs17CSMPart(t, part); csm && known {
				return []string{csmPartNode(nodeID(t, "unit="+unit), part)}, true // <step>.<part>
			}
			return []string{nodeID(t, "unit="+unit)}, true
		}
		if e := c.expanders[expanderKey(t)]; e != nil {
			// The records with no unit are valued by no unit's nodes.
			ids = append(ids, c.readHoles(c.unitHoles[e.groupStep], nodeID(fs, m))...)
			if part == IFRS17CSMPart && unitCSMPart(t, part) {
				e.feed(t, nodeID(fs, m), m) // <csm step>.csm: each unit's own node
				return append(ids, unitToken(e.id, nodeID(t, "unit="))), true
			}
			if ra, known := ifrs17RAPart(t, part); known && ra || unitCSMPart(t, part) {
				// <step>.<part> from outside the units: each unit's part node.
				e.feedPart(t, nodeID(fs, m), m, part)
				return append(ids, unitToken(e.id, nodeID(t, "unit="))+partSuffix+part), true
			}
			e.feed(t, nodeID(fs, m), m)
			return append(ids, unitToken(e.id, nodeID(t, "unit="))), true
		}
		return nil, false
	}
	return append(ids, c.memberIDs(t, m, part)...), true
}

// memberIDs are the nodes of the static step t a member m reads (the read's
// part, "" for all): t's members the same member's where both are per the
// same thing, an entity's own blocks, the named stress for id.part.
func (c *compiler) memberIDs(t *fstep, m, part string) []string {
	var ids []string
	kind := func(x string) string { k, _, _ := strings.Cut(x, "="); return k }
	for _, tm := range t.members {
		if part != "" && strings.HasPrefix(tm.name, "stress=") && tm.name != "stress="+part {
			continue
		}
		if m != "" && tm.name != "" && kind(m) == kind(tm.name) && m != tm.name {
			continue // per the same thing: the same member
		}
		if !c.sameEntity(m, tm.name) {
			continue // per entity and per block: the entity's own blocks (VB01_12e)
		}
		if blockStressRun(t) && strings.HasPrefix(m, "block=") && strings.HasPrefix(tm.name, "stress=") {
			child := tm.id + "/" + m
			exists := false
			for _, node := range c.g.Nodes() {
				if node.ID == child {
					exists = true
					break
				}
			}
			if _, ok := c.g.Aliases()[child]; ok {
				exists = true
			}
			if exists {
				ids = append(ids, child)
			}
			continue
		}
		if part == "excluded_assets" && t.s.Run != nil && t.s.Run.Assets != "" {
			ids = append(ids, tm.id+"/excluded_assets")
		} else if cellPart(t, part) {
			cell := *t
			cell.cell = part
			ids = append(ids, nodeID(&cell, tm.name)) // <step>.<cell>: that cell's node in the member
		} else if fcf, known := ifrs17FCFPart(t, part); fcf && known {
			ids = append(ids, tm.id+"/"+part) // <step>.<component>
		} else if ra, known := ifrs17RAPart(t, part); ra && known {
			ids = append(ids, tm.id+"/"+part) // <step>.<part>
		} else if part == SubgroupPart && t.s.Run != nil && t.s.Run.Solve != nil {
			// <step>.subgroup: each subgroup's solve once, each other
			// block's own (US3a; a blank subgroup is each block alone).
			read := []string{tm.id}
			if sg, ok := c.subgroupRead[tm.id]; ok {
				read = sg
			}
			for _, x := range read {
				if !slices.Contains(ids, x) {
					ids = append(ids, x)
				}
			}
		} else {
			ids = append(ids, tm.id)
		}
	}
	return ids
}

// sameEntity reports whether members a and b, one per entity and the other
// per block, are the same entity's: an entity's member reads its own
// blocks' members, a block's member its own entity's (VB01_12e). Any other
// pair of members, or a block the structure does not name, is true.
func (c *compiler) sameEntity(a, b string) bool {
	if strings.HasPrefix(a, "block=") {
		a, b = b, a
	}
	e, okE := strings.CutPrefix(a, "entity=")
	blk, okB := strings.CutPrefix(b, "block=")
	if !okE || !okB {
		return true
	}
	st := c.model.Structure()
	if st == nil {
		return true
	}
	for _, x := range st.Blocks {
		if x.Name == blk {
			return x.Entity == e
		}
	}
	return true
}

// deps are every node fs's member m depends on: each read's, and its gate.
func (c *compiler) deps(fs *fstep, m, unit string) []string {
	var out []string
	for _, r := range fs.reads() {
		ids, _ := c.depsOne(fs, m, r, unit)
		for _, id := range ids {
			if e, _, ok := cutToken(id); ok {
				id = e
			}
			out = append(out, id)
		}
	}
	out = append(out, fs.gates...)
	return dedup(out)
}

// A read of a unit step from outside its units is a token naming the
// expander (the node's dependency) and the unit nodes' ID prefix (what the
// run reads: the nodes the expansion fed).
func unitToken(expander, prefix string) string { return "@" + expander + "@" + prefix }

// partSuffix follows a unit token's prefix with the part it reads: the
// nodes fed under the prefix that end in /<part>.
const partSuffix = "|/"

func cutToken(id string) (expander, prefix string, ok bool) {
	rest, ok := strings.CutPrefix(id, "@")
	if !ok {
		return "", "", false
	}
	expander, prefix, ok = strings.Cut(rest, "@")
	return expander, prefix, ok
}

// resolveIDs are the inputs ids name: a unit token is every input fed under
// its prefix, in ID order.
func resolveIDs(in rungraph.Inputs, ids []string) []string {
	var out []string
	for _, id := range ids {
		_, prefix, ok := cutToken(id)
		if !ok {
			out = append(out, id)
			continue
		}
		prefix, part, hasPart := strings.Cut(prefix, partSuffix)
		var fed []string
		for k := range in {
			if strings.HasPrefix(k, prefix) && (!hasPart || strings.HasSuffix(k, "/"+part)) {
				fed = append(fed, k)
			}
		}
		sort.Strings(fed)
		out = append(out, fed...)
	}
	return out
}

func dedup(xs []string) []string {
	seen := map[string]bool{}
	out := xs[:0]
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// GraphHash is the hash of the graph's sorted node list (ID, key, sorted
// deps): two compiles of the same inputs give the same hash.
func GraphHash(g *rungraph.Graph) store.Hash {
	var parts []string
	for _, n := range g.Nodes() {
		deps := slices.Clone(n.Deps)
		sort.Strings(deps)
		parts = append(parts, fmt.Sprintf("%s %s %s", n.ID, n.Key, strings.Join(deps, ",")))
	}
	return hashText(parts...)
}
