package plan

// The loaded plan: what plan.yaml says, checked. Nested plans are loaded
// but not flattened (the compiler's job, VB01_5a).

import (
	"regexp"
	"strings"
)

// FormatVersion is the format version of plan.yaml.
const FormatVersion = 1

// Step kinds: the closed list, plus plan for nesting. A new kind is an
// engine change, decided deliberately.
const (
	KindSnapshot = "snapshot"
	KindRun      = "run"
	KindDerived  = "derived"
	KindCompose  = "compose"
	KindBalances = "balances"
	KindPack     = "pack"
	KindPlan     = "plan"
)

// Kinds lists the step kinds.
var Kinds = []string{KindSnapshot, KindRun, KindDerived, KindCompose, KindBalances, KindPack, KindPlan}

// Output shapes.
const (
	OutputWaterfall = "waterfall"
	OutputMatrix    = "matrix"
)

// PathKeys are the plan keys whose values are paths relative to the plan
// file (extends rewrites them in a base). "none" is not a path.
var PathKeys = []string{
	"steps[].plan", "steps[].matrix", "steps[].rules", "steps[].template",
	"steps[].overlay", "steps[].asset_overlay:none", "steps[].liability_overlay:none",
	"settings[].values_from:market.curves", "stresses[].file", "methods.table",
}

var (
	stepID      = regexp.MustCompile(`^[a-z0-9_]+$`)
	settingName = regexp.MustCompile(`^[a-z0-9_]+$`)
)

// Plan is a loaded plan.yaml.
type Plan struct {
	File string // the plan file
	Dir  string // the regime package folder
	// Builtin is the built-in basis's name (regimes) when the plan is the
	// program's, read from the run store; "" for a plan folder.
	Builtin string
	Regime  string
	Label   string
	// Extends is the resolved path of the base plan, "" when none.
	Extends      string
	Capabilities []string
	Settings     []SettingDecl
	Stresses     []StressDecl
	// Registered are the settings the registry declares (RegisterSetting),
	// which every plan takes beside its own, each with its default.
	Registered []SettingDecl
	// Scope is the top-level scope rule: which in-force this plan applies to.
	Scope     map[string]any
	Steps     []Step
	Movements []Movement
	Output    string
	// Vetting is the plan's declared vetting status (vetting: {status, note});
	// absent is unvetted. Notice reads it.
	Vetting Vetting
	// Methods is the plan's rule table choosing the chapter (a nested plan
	// step scoped by scope: {chapter: <name>}) each record is valued in
	// (US2b: the US stat basis's methods.csv), nil for none.
	Methods *MethodsDecl
	// Missing are the names the plan uses that are not registered.
	Missing []Missing
	// Ladder is the plan's ladder: key: LadderInClose (the analysis of
	// change is part of the valuation: a close compiles its rungs before
	// the steps that read them, <step>@<rung>), or "" (the ladder is a
	// report after the valuation, written to movements.csv only).
	Ladder string
	// CurveBalances are the balance names some balances write of the plan
	// declares with kind curve, set at load: a read's absent_is_new name
	// in it takes the close's curve (OpeningAbsentIsNew), also where the
	// writing step is left out (a rung of the analysis of change).
	CurveBalances []string
}

// LadderInClose is the plan's ladder: value that makes the analysis of
// change part of the close's valuation (IF1b).
const LadderInClose = "in_close"

// RungOpening is the rung a step reads the prior close's value on
// (<step>@opening).
const RungOpening = "opening"

// RungReadNames are the rungs a step may read another step's value on
// (<step>@<rung>): the analysis of change's canonical rungs but closing
// (the step unmarked is the closing value), the economic rung's two halves
// among them. reporting/aoc declares the rungs (Canonical, EconomicSplit);
// TestRungReadNames there keeps this list in step with them.
var RungReadNames = []string{RungOpening, "model_setup", "expected", "new_business", "experience_liability", "experience_asset", "non_economic", "economic", "economic_risk_free", "economic_spreads"}

// SplitRungRef splits a read <step>@<rung> (the step may be id.part) into
// the step read and the rung; ok is false for a read with no @.
func SplitRungRef(ref string) (step, rung string, ok bool) {
	return strings.Cut(ref, "@")
}

// StressDecl pairs a required sensitivity file with its optional relative
// shock setting. Neither a file name nor a regime implies a divisor.
//
// A stress may instead be declared by what it changes (EB1a): Name, a
// shock setting and Change, with no file. The engine writes its
// sensitivity file itself from the shock each member reads: the
// multiplier 1 + shock (up) or 1 − shock (down) for times, the shock or
// minus the shock for plus.
//
// A stress file is never compared with its shock setting: the comparison a
// filled package copy needed (the file's multiplier and the shock typed
// twice) went with the copies (EB3).
type StressDecl struct {
	Name         string                `yaml:"name,omitempty"`
	File         string                `yaml:"file"`
	ShockSetting string                `yaml:"shock_setting,omitempty"`
	Change       *StressComparisonDecl `yaml:"change,omitempty"`
}

// StressChange is the plan's stress declared by its change of the name,
// nil when none is.
func (p *Plan) StressChange(name string) *StressDecl {
	for i := range p.Stresses {
		if d := &p.Stresses[i]; d.Change != nil && d.Name == name {
			return d
		}
	}
	return nil
}

// StressComparisonDecl is a stress's declared change: the assumption key it
// changes (target:, or several keys changed together, targets:), its
// operator and the shock's direction.
type StressComparisonDecl struct {
	Target    string   `yaml:"target,omitempty"`
	Targets   []string `yaml:"targets,omitempty"`
	Operator  string   `yaml:"operator"`
	Direction string   `yaml:"direction"`
}

// Keys are the assumption keys the change applies to: target:, or each of
// targets:, in order.
func (c *StressComparisonDecl) Keys() []string {
	if c.Target != "" {
		return []string{c.Target}
	}
	return c.Targets
}

// SettingDecl is a declared setting; the setup page's cards come from them.
type SettingDecl struct {
	Name  string
	Kind  string // list, choice, rate, number, integer, bool, text, date, file
	Per   string // block or entity; empty is one value for the basis
	Label string
	// Values are a choice's allowed values; ValuesFrom a folder or file
	// (relative to the plan, resolved) listing them instead.
	Values     []string
	ValuesFrom string
	// Default is a registered setting's default (Registry.RegisterSetting),
	// or a plan's own default: (EB1a); nil for none.
	Default any
	// PerClose: the setting is given per close date in the valuation
	// file's at_close: and carried forward (EB2a §3, P3), never under its
	// standing settings:.
	PerClose bool
	// Blank is the setting's blank meaning in words (blank:), for the
	// setup page; "" when the plan declares none.
	Blank string
	// Min and Max are a rate, number or integer setting's inclusive range
	// (min: and max: in a plan's settings: list); nil for no bound.
	Min, Max *float64
}

// MethodsDecl is a plan's methods: key (US2b). Table is the rule table, a
// CSV of product, issued_from, issued_before, chapter, election (resolved
// against the plan's folder); Elections names the per-entity list setting
// holding each entity's elections; Transition is the chapter a row with an
// election reads when its entity has not made the election; NotBuilt are
// plain lines for chapters the table names that this version does not
// value, by chapter; Labels are the chapters' and elections' plain names
// for messages.
type MethodsDecl struct {
	Table      string            `yaml:"table"`
	Elections  string            `yaml:"elections"`
	Transition string            `yaml:"transition"`
	Labels     map[string]string `yaml:"labels"`
	NotBuilt   map[string]string `yaml:"not_built"`
}

// Label is a chapter's or election's plain name, the name itself when the
// declaration gives none.
func (d *MethodsDecl) Label(name string) string {
	if l := d.Labels[name]; l != "" {
		return l
	}
	return name
}

// RegisteredSetting is the registered setting name of p, if any.
func (p *Plan) RegisteredSetting(name string) (SettingDecl, bool) {
	for _, d := range p.Registered {
		if d.Name == name {
			return d, true
		}
	}
	return SettingDecl{}, false
}

// Movement maps a regime's name for a movement to a canonical row, or to
// several (LDTI's retrospective unlock: experience and non-economic; the
// movements table shows the name's total and its split, VB01_9a).
type Movement struct {
	Name string
	Rows []string
	// Curves are the settings naming the market snapshot's risk-free
	// curves (curves: [setting.<name>, ...], the names without the
	// setting. prefix), on the risk-free rate update's movement (CL1c):
	// the analysis of change moves those curves, and the scenarios built
	// from or read with them, on that row, and the rest of the market on
	// the spread update's.
	Curves []string
}

// Step is one step: the common keys and the sub-struct of its Kind.
type Step struct {
	ID    string
	Kind  string
	Label string
	// Of are the step ids it reads (an id or id.part).
	Of   []string
	Per  string
	When string
	// WhenExpr is the parsed When, nil when absent.
	WhenExpr *Expr
	Scope    map[string]any
	// Where it was written, for messages.
	File string
	Line int

	Snapshot *SnapshotStep
	Run      *RunStep
	Derived  *DerivedStep
	Compose  *ComposeStep
	Balances *BalancesStep
	Pack     *PackStep
	Nested   *NestedStep
}

// SnapshotStep: a frozen input.
type SnapshotStep struct {
	Source  string // inforce, holdings, assumptions, market, actuals, tables, rolled
	Filter  *HoldingsFilter
	Overlay string // resolved path
	Curves  []string
	Shocks  string
	Set     string
	// From and Month are a rolled snapshot's run (a step id) and month.
	From  string
	Month string
	// ShockSets are a market step's own named shock sets (EB1a), by name:
	// read before the snapshot file's, so a curves file holding only curves
	// runs them.
	ShockSets map[string]StepShockSet
}

// StepShockSet is a deterministic shock set a market step declares: the
// curve it starts from (a curve's name, or setting.<name>) and the
// generators' definition (an alias, such as bma_sba).
type StepShockSet struct {
	Curve         string `yaml:"curve"`
	Deterministic string `yaml:"deterministic"`
}

// HoldingsFilter selects a snapshot's holdings by a field: Keep holds only
// the holdings with these values (literal values or a setting), Drop holds
// all but the holdings with these values (literal values). One is given.
type HoldingsFilter struct {
	Field string
	Keep  any
	Drop  []string
}

// RunStep: a projection run.
type RunStep struct {
	Scenarios        string
	Flavor           string // real_world, risk_neutral
	LiabilityOverlay string // resolved path, "none" or ""
	Assumptions      string
	Assets           string
	// AssetOverlay are the asset overlays applied in order (EB2b §1.1):
	// resolved paths and setting.<name> references; nil for none (written
	// "none" or omitted).
	AssetOverlay []string
	Solve        *Solve
	Reinsurance  string // gross, net
	// Stresses is "regime_required" or a list of stress names.
	Stresses []string
	// AssumptionCells are the exclusion test's assumption set (US3b, P7):
	// each (scenario, cell) is one projection, a cell other than base the
	// plan's stress of that name (its sensitivity file, LineRun.Sensitivity)
	// and base the step's own assumptions; with a solve, each scenario is
	// solved on its own. Empty: no cells (the step as before).
	AssumptionCells []string
	// Discount is the curve the step's per-record values are discounted at
	// after the projection (a unit rule's result part reading a record
	// measure, IF2a); nil for none. It never reaches the projection: the
	// run's cash flows, and its key, are the same with any discount.
	Discount *RunDiscount
}

// RunDiscount is a run step's discount: a curve (setting.<name>, or
// <market step>.<curve>) plus a spread (a number, a setting.<name>, or
// line.illiquidity_premium: each line's own).
type RunDiscount struct {
	Curve  string
	Spread any
}

// CellBase is the assumption cell of the step's own assumptions (US3b).
const CellBase = "base"

// Solve is a run's asset-side solve target.
type Solve struct {
	Target string
	// Statistic is the statistic over scenarios the target takes as its
	// quantity ("cte" 0.70), "" when none.
	Statistic      string
	StatisticValue float64
	Args           map[string]any
}

// DerivedStep: a function over steps.
type DerivedStep struct {
	Fn     string
	Args   map[string]any
	Uses   []string
	Sticky bool
	// Rules is the step's rules: (a grouping step's rule set), resolved and
	// checked to exist like any path key (VB01_13b); "" when absent (an
	// args: rules: is then read at compile time, as before). RulesGiven is
	// the value as written (extends rewrites a base's).
	Rules, RulesGiven string
}

// ComposeStep: steps combined over a scope at a level.
type ComposeStep struct {
	Fn         string
	Level      string // product, block, entity, consolidation
	Matrix     string // resolved path
	Rules      string // resolved path
	Reads      []string
	AllocateTo string
	By         string
	// Args are the function's arguments (US3a: cte's level, weighted's
	// weight), checked against its registered ones. Left out of a step's
	// semantic JSON when absent (semanticMemberStep), so a compose step
	// without them keys as before.
	Args map[string]any `json:",omitempty"`
}

// BalancesStep reads or writes ledger balances (VB01_7b): a read is the
// prior period's closing balances of those names (the period's opening); a
// write names scalars of earlier steps (of:, else the steps the names
// are), written to balances.csv at sign-off.
type BalancesStep struct {
	Read, Write []string
	// Kinds are the written balances' kinds by name (write: [{name, kind}],
	// VB01_13b): one of BalanceKinds; a name written bare is an amount.
	Kinds map[string]string
	// Opening is what a read does when the prior has no such balance, by
	// name: OpeningZeroIfAbsent, or absent (a requirement: import opening
	// balances; never a silent zero).
	Opening map[string]string
}

// BalanceKinds are the kinds a written balance may have; amount is the
// default.
var BalanceKinds = []string{"amount", "rate", "curve", "count"}

// OpeningZeroIfAbsent is a read's opening: zero when the prior has none
// (a group recognized at this close has no CSM before it).
const OpeningZeroIfAbsent = "zero_if_absent"

// OpeningAbsentIsNew is a read's opening for a unit that may be new (IF2a,
// IF3a): a unit with no such balance at the prior is initially recognized
// at this close. A name the plan writes as a curve then takes the close's
// curve (one with it keeps it; the close writes it again, so the next
// close reads it); any other name is left out of the read (absent).
const OpeningAbsentIsNew = "absent_is_new"

// Openings are a read's openings.
var Openings = []string{OpeningZeroIfAbsent, OpeningAbsentIsNew}

// PackStep: a report template over the rest.
type PackStep struct {
	Template string // resolved path
}

// NestedStep: a nested plan applied to the step's scope.
type NestedStep struct {
	Plan      string // resolved path
	Overrides map[string]any
	Loaded    *Plan
}

// The kinds of a step's reads of other steps (Step.Reads).
const (
	ReadArg    = "argument" // tracked step references in function arguments
	ReadOf     = "of"       // of: [ids]
	ReadUses   = "uses"     // a derived step's uses
	ReadReads  = "reads"    // a compose step's reads
	ReadBy     = "by"       // a compose step's allocation driver
	ReadWhen   = "when"     // a dynamic when's step refs
	ReadFrom   = "from"     // a rolled snapshot's run
	ReadAssets = "assets"   // a run's named holdings snapshot
	ReadWrite  = "write"    // a balances write's names, when it has no of (the steps the names are)
	// ReadRung is a read of another step's value on a rung of the analysis
	// of change (<step>@<rung>, IF1b), written in an of:, a when or a
	// function argument (StepRead.In): never an edge of the close's own
	// steps, the value of a rung's node (or of the prior close's, @opening).
	ReadRung = "rung"
)

// StepRead is one read of another step: its kind and the name read (an id
// or id.part; a nested plan step's id reads its result, id.part one of its
// steps). In is the kind a rung read (ReadRung) was written as (ReadOf,
// ReadWhen, ReadArg); "" for the other kinds.
type StepRead struct{ Kind, Ref, In string }

// Reads are every read of another step the step makes, in the order of
// the kinds above: the one list the loader's crossCheck, the compiler's
// dependencies and the analysis of change's endpoint closure (VB01_11b)
// each take the kinds they need from, so a read kind cannot be added to
// one and missed by the others.
func (s *Step) Reads() []StepRead {
	var out []StepRead
	add := func(kind string, refs ...string) {
		for _, r := range refs {
			if _, _, rung := SplitRungRef(r); rung && (kind == ReadOf || kind == ReadWhen || kind == ReadArg) {
				out = append(out, StepRead{Kind: ReadRung, Ref: r, In: kind})
				continue
			}
			out = append(out, StepRead{Kind: kind, Ref: r})
		}
	}
	add(ReadOf, s.Of...)
	if s.Run != nil && s.Run.Assets != "" {
		add(ReadAssets, s.Run.Assets)
	}
	if s.Run != nil && s.Run.Solve != nil {
		// A solve's floor, stated starting assets (US3a) or collar's upper
		// end amount (OT1a) read from a step.
		for _, k := range []string{SolveStartingAssets, SolveFloor} {
			if ref := SolveStepRef(s.Run.Solve.Args[k]); ref != "" {
				add(ReadArg, ref)
			}
		}
	}
	if s.Derived != nil {
		add(ReadUses, s.Derived.Uses...)
		if s.Derived.Fn == "select_max" {
			if refs, ok := s.Derived.Args["take"].([]any); ok {
				for _, ref := range refs {
					if id, ok := ref.(string); ok {
						add(ReadArg, id)
					}
				}
			}
		}
		if s.Derived.Fn == "cost_of_capital" {
			if ref, ok := s.Derived.Args["capital"].(string); ok && !strings.HasPrefix(ref, "setting.") {
				add(ReadArg, ref)
			}
		}
	}
	if s.Compose != nil {
		add(ReadReads, s.Compose.Reads...)
		if s.Compose.By != "" {
			add(ReadBy, strings.TrimPrefix(s.Compose.By, "step:")) // a step's per-record values (US4)
		}
	}
	if s.WhenExpr != nil {
		_, steps := s.WhenExpr.Refs()
		add(ReadWhen, steps...)
	}
	if s.Snapshot != nil && s.Snapshot.From != "" {
		add(ReadFrom, s.Snapshot.From)
	}
	if s.Balances != nil && len(s.Of) == 0 {
		add(ReadWrite, s.Balances.Write...)
	}
	return out
}

// RungReads are the step's reads on a rung (<step>@<rung>), in Reads'
// order.
func (s *Step) RungReads() []string { return s.ReadsOf(ReadRung) }

// ReadsOf are the names the step reads by the given kinds, in Reads' order.
func (s *Step) ReadsOf(kinds ...string) []string {
	var out []string
	for _, r := range s.Reads() {
		for _, k := range kinds {
			if r.Kind == k {
				out = append(out, r.Ref)
			}
		}
	}
	return out
}

// AllMissing is the plan's Missing and, recursively, its nested plans',
// each nested step id prefixed by the nesting step ("vm20.npr"), in order.
func (p *Plan) AllMissing() []Missing {
	out := append([]Missing(nil), p.Missing...)
	for _, s := range p.Steps {
		if s.Nested == nil || s.Nested.Loaded == nil {
			continue
		}
		for _, m := range s.Nested.Loaded.AllMissing() {
			if m.Step != "" {
				m.Step = s.ID + "." + m.Step
			} else {
				m.Step = s.ID
			}
			out = append(out, m)
		}
	}
	return out
}

// Step returns the step with the id.
func (p *Plan) Step(id string) (*Step, bool) {
	for i := range p.Steps {
		if p.Steps[i].ID == id {
			return &p.Steps[i], true
		}
	}
	return nil, false
}
