package plan

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Load reads the plan.yaml at path strictly, with an empty registry: every
// function, capability and solve target it names is then Missing.
func Load(path string) (*Plan, error) { return LoadWith(path, nil) }

// LoadWith reads the plan at path and checks the names it uses against reg
// (nil is an empty registry). Unknown keys, bad kinds, duplicate ids, an of
// that names no step, a cycle (in of, uses and when, or in nested plans or
// extends) and a bad when expression are errors; an unregistered name is
// listed in Plan.Missing.
func LoadWith(path string, reg *Registry) (*Plan, error) {
	if reg == nil {
		reg = NewRegistry()
	}
	l := &loader{reg: reg, cache: map[string]*Plan{}}
	return l.load(path)
}

type loader struct {
	reg   *Registry
	cache map[string]*Plan
	stack []string // the plans being loaded (absolute paths), for nesting cycles
}

func (l *loader) load(path string) (*Plan, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if slices.Contains(l.stack, abs) {
		return nil, fmt.Errorf("%s: nested plan cycle: %s", path, strings.Join(append(slices.Clone(l.stack), abs), " -> "))
	}
	if p, ok := l.cache[abs]; ok {
		return p, nil
	}
	l.stack = append(l.stack, abs)
	defer func() { l.stack = l.stack[:len(l.stack)-1] }()
	doc, base, err := l.chain(path, nil)
	if err != nil {
		return nil, err
	}
	p, err := l.build(doc, path)
	if err != nil {
		return nil, err
	}
	p.Extends = base
	l.cache[abs] = p
	return p, nil
}

// chain reads path and the plans it extends, merged: maps key by key
// (the child winning), steps and settings by id and name (a child entry
// replaces the base's of the same id, adds a new one; remove: [id] drops a
// base step). It returns the merged tree, without format_version, extends
// and remove, and the path of the direct base.
func (l *loader) chain(path string, seen []string) (*yamlx.Node, string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, "", err
	}
	if slices.Contains(seen, abs) {
		return nil, "", fmt.Errorf("%s: extends cycle: %s", path, strings.Join(append(slices.Clone(seen), abs), " -> "))
	}
	seen = append(slices.Clone(seen), abs)
	if len(seen) > yamlx.MaxExtendsDepth {
		return nil, "", fmt.Errorf("%s: extends chain longer than %d files: %s", path, yamlx.MaxExtendsDepth, strings.Join(seen, " -> "))
	}
	doc, raw, err := yamlx.ParseFile(path)
	if err != nil {
		return nil, "", err
	}
	if err := yamlx.CheckFinite(raw, path); err != nil {
		return nil, "", err
	}
	ver, err := yamlx.Version(raw)
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", path, err)
	}
	if ver > FormatVersion {
		return nil, "", fmt.Errorf("%s: %s %d is newer than this version of actuarigo reads for a regime plan (%d): upgrade actuarigo", path, yamlx.FormatVersionKey, ver, FormatVersion)
	}
	doc.Delete(yamlx.FormatVersionKey)
	if doc.Kind != yamlx.MapNode {
		return nil, "", fmt.Errorf("%s: a plan is a mapping of keys (regime, steps, ...)", path)
	}
	if err := checkIDs(doc, "steps", "id", path); err != nil {
		return nil, "", err
	}
	if err := checkIDs(doc, "settings", "name", path); err != nil {
		return nil, "", err
	}
	baseRel, err := yamlx.Extends(doc)
	if err != nil {
		return nil, "", err
	}
	rm := doc.Get("remove")
	if baseRel == "" {
		if rm != nil {
			return nil, "", fmt.Errorf("%s:%d: remove: only a plan that extends another can remove its steps", rm.File, rm.Line)
		}
		return doc, "", nil
	}
	doc.Delete(yamlx.ExtendsKey)
	removed := map[string]bool{}
	var removeOrder []string
	if rm != nil {
		doc.Delete("remove")
		if rm.Kind != yamlx.SeqNode {
			return nil, "", fmt.Errorf("%s:%d: remove: a list of step ids", rm.File, rm.Line)
		}
		for _, it := range rm.Items {
			id := scalar(it)
			if it.Kind != yamlx.ScalarNode || id == "" {
				return nil, "", fmt.Errorf("%s:%d: remove: a list of step ids", it.File, it.Line)
			}
			removed[id] = true
			removeOrder = append(removeOrder, id)
		}
	}
	full := yamlx.Rel(path, baseRel)
	base, _, err := l.chain(full, seen)
	if err != nil {
		return nil, "", err
	}
	// A setting reference in a path key (asset_overlay: setting.<name>,
	// EB1a) is a name, not a path: kept as written.
	// A list of them (EB2b §1.1) has its files rewritten here, item by
	// item, as RewritePaths rewrites one.
	refs := map[*yamlx.Node]string{}
	if steps := base.Get("steps"); steps != nil {
		for _, it := range steps.Items {
			// A snapshot's liability overlay (overlay: setting.<name>, US4).
			if n := it.Get("overlay"); n != nil && n.Kind == yamlx.ScalarNode && strings.HasPrefix(n.Str, "setting.") {
				refs[n] = n.Str
			}
			n := it.Get("asset_overlay")
			switch {
			case n == nil:
			case n.Kind == yamlx.ScalarNode && strings.HasPrefix(n.Str, "setting."):
				refs[n] = n.Str
			case n.Kind == yamlx.SeqNode:
				for _, item := range n.Items {
					if item.Kind != yamlx.ScalarNode || !item.IsStr || strings.HasPrefix(item.Str, "setting.") || item.Str == "" || item.Str == "none" || filepath.IsAbs(item.Str) {
						continue
					}
					if rel, err := filepath.Rel(filepath.Dir(path), filepath.Join(filepath.Dir(full), item.Str)); err == nil {
						item.Str = filepath.ToSlash(rel)
					}
				}
			}
		}
	}
	yamlx.RewritePaths(base, PathKeys, filepath.Dir(full), filepath.Dir(path))
	for n, s := range refs {
		n.Str = s
	}
	for _, id := range removeOrder {
		if !hasItem(base.Get("steps"), "id", id) {
			return nil, "", fmt.Errorf("%s: remove: %q is not a step of %s", path, id, full)
		}
	}
	steps := mergeSeq(base.Get("steps"), doc.Get("steps"), "id", removed)
	settings := mergeSeq(base.Get("settings"), doc.Get("settings"), "name", nil)
	base.Delete("steps")
	base.Delete("settings")
	doc.Delete("steps")
	doc.Delete("settings")
	merged := yamlx.Merge(base, doc)
	for _, kv := range []struct {
		key string
		n   *yamlx.Node
	}{{"settings", settings}, {"steps", steps}} {
		if kv.n != nil {
			merged.Keys = append(merged.Keys, kv.key)
			merged.Values = append(merged.Values, kv.n)
			merged.KeyPos = append(merged.KeyPos, yamlx.Pos{File: kv.n.File, Line: kv.n.Line})
		}
	}
	return merged, full, nil
}

func scalar(n *yamlx.Node) string {
	if n == nil || n.Kind != yamlx.ScalarNode {
		return ""
	}
	if n.IsStr {
		return n.Str
	}
	return n.Raw
}

func hasItem(seq *yamlx.Node, key, id string) bool {
	if seq == nil {
		return false
	}
	for _, it := range seq.Items {
		if scalar(it.Get(key)) == id {
			return true
		}
	}
	return false
}

// checkIDs checks one file's list of maps at key: each a mapping with a
// string key idKey, no two the same.
func checkIDs(doc *yamlx.Node, key, idKey, path string) error {
	seq := doc.Get(key)
	if seq == nil {
		return nil
	}
	if seq.Kind != yamlx.SeqNode {
		return fmt.Errorf("%s:%d: %s: a list", seq.File, seq.Line, key)
	}
	seen := map[string]int{}
	for _, it := range seq.Items {
		if it.Kind != yamlx.MapNode {
			return fmt.Errorf("%s:%d: %s: each item is a mapping with %s:", it.File, it.Line, key, idKey)
		}
		id := scalar(it.Get(idKey))
		if id == "" {
			return fmt.Errorf("%s:%d: %s: an item without %s", it.File, it.Line, key, idKey)
		}
		if first, dup := seen[id]; dup {
			return fmt.Errorf("%s:%d: duplicate %s %q in %s (first at line %d)", it.File, it.Line, idKey, id, key, first)
		}
		seen[id] = it.Line
	}
	return nil
}

// mergeSeq merges two lists of maps by the key idKey: the base's order, a
// child item replacing the base item with its id, new child items after,
// removed ids dropped.
func mergeSeq(base, child *yamlx.Node, idKey string, removed map[string]bool) *yamlx.Node {
	switch {
	case base == nil && child == nil:
		return nil
	case base == nil:
		return child
	}
	out := &yamlx.Node{Kind: yamlx.SeqNode, File: base.File, Line: base.Line}
	byID := map[string]*yamlx.Node{}
	if child != nil {
		out.File, out.Line = child.File, child.Line
		for _, it := range child.Items {
			byID[scalar(it.Get(idKey))] = it
		}
	}
	inBase := map[string]bool{}
	for _, it := range base.Items {
		id := scalar(it.Get(idKey))
		inBase[id] = true
		switch {
		case removed[id]:
		case byID[id] != nil:
			out.Items = append(out.Items, byID[id])
		default:
			out.Items = append(out.Items, it)
		}
	}
	if child != nil {
		for _, it := range child.Items {
			if !inBase[scalar(it.Get(idKey))] {
				out.Items = append(out.Items, it)
			}
		}
	}
	return out
}

// KindShareOrAmount is a setting whose value is {share: <rate>} or
// {amount: <number>} (IF1a: a supplied risk adjustment, per line).
const KindShareOrAmount = "share_or_amount"

var (
	settingKinds = []string{"choice", "list", "rate", "number", "integer", "bool", "text", "date", "file", KindShareOrAmount}
	flavors      = []string{"real_world", "risk_neutral"}
	levels       = []string{"product", "block", "entity", "consolidation"}
	sources      = []string{"inforce", "holdings", "assumptions", "market", "actuals", "tables", "rolled"}
	// ReservedStepID is no step's id (VB01_13b): a compose's reads:
	// balances.<name> always names the ledger's balance.
	ReservedStepID = "balances"
	// SolveStatistics are the statistics a solve may take over its
	// scenarios: a closed list (VB01_13b, Q33).
	SolveStatistics = []string{"max", "mean", "cte", "tail_average"}
	perPattern      = regexp.MustCompile(`^(block|entity|line|stress|unit:[a-z0-9_]+)$`)
)

// Keys of a setting and of a movement.
var (
	settingKeys  = []string{"name", "kind", "label", "values", "values_from", "per", "default", "per_close", "blank", "min", "max"}
	movementKeys = []string{"name", "row", "curves"}
)

// Keys of a step, by kind (the common keys are in commonKeys).
var commonKeys = []string{"id", "kind", "of", "per", "when", "scope", "label"}
var kindKeys = map[string][]string{
	KindSnapshot: {"source", "filter", "overlay", "curves", "shocks", "shock_sets", "set", "from", "month"},
	KindRun:      {"scenarios", "flavor", "liability_overlay", "assumptions", "assets", "asset_overlay", "solve", "reinsurance", "stresses", "assumption_cells", "discount"},
	KindDerived:  {"fn", "args", "uses", "sticky", "rules"},
	KindCompose:  {"fn", "level", "matrix", "rules", "reads", "allocate_to", "by", "args"},
	KindBalances: {"read", "write", "opening"},
	KindPack:     {"template"},
	KindPlan:     {"plan", "overrides"},
}

type rawStep struct {
	ID    string         `yaml:"id"`
	Kind  string         `yaml:"kind"`
	Of    any            `yaml:"of"`
	Per   string         `yaml:"per"`
	When  string         `yaml:"when"`
	Scope map[string]any `yaml:"scope"`
	Label string         `yaml:"label"`

	Source  string `yaml:"source"`
	Filter  any    `yaml:"filter"`
	Overlay string `yaml:"overlay"`
	Curves  any    `yaml:"curves"`
	Shocks  string `yaml:"shocks"`
	// ShockSets: a market step's own deterministic sets (EB1a).
	ShockSets map[string]StepShockSet `yaml:"shock_sets"`
	Set       string                  `yaml:"set"`
	From      string                  `yaml:"from"`
	Month     any                     `yaml:"month"`

	Scenarios        string    `yaml:"scenarios"`
	Flavor           string    `yaml:"flavor"`
	LiabilityOverlay string    `yaml:"liability_overlay"`
	Assumptions      string    `yaml:"assumptions"`
	Assets           string    `yaml:"assets"`
	AssetOverlay     any       `yaml:"asset_overlay"`
	Solve            *rawSolve `yaml:"solve"`
	Reinsurance      string    `yaml:"reinsurance"`
	Stresses         any       `yaml:"stresses"`
	// AssumptionCells: an exclusion test's assumption set (US3b, P7).
	AssumptionCells any `yaml:"assumption_cells"`
	// Discount: the curve a run's per-record values are discounted at
	// after the projection (IF2a).
	Discount map[string]any `yaml:"discount"`

	Fn     string         `yaml:"fn"`
	Args   map[string]any `yaml:"args"`
	Uses   any            `yaml:"uses"`
	Sticky bool           `yaml:"sticky"`

	Level      string `yaml:"level"`
	Matrix     string `yaml:"matrix"`
	Rules      string `yaml:"rules"`
	Reads      any    `yaml:"reads"`
	AllocateTo string `yaml:"allocate_to"`
	By         string `yaml:"by"`

	Read    any            `yaml:"read"`
	Write   any            `yaml:"write"`
	Opening map[string]any `yaml:"opening"`

	Template string `yaml:"template"`

	Plan      string         `yaml:"plan"`
	Overrides map[string]any `yaml:"overrides"`
}

type rawSolve struct {
	Target    string         `yaml:"target"`
	Statistic map[string]any `yaml:"statistic"`
	Args      map[string]any `yaml:"args"`
	// The modeled reserve's choices (US3a, P5), each also accepted in
	// args: and taken into Solve.Args under its own name (SolveArgKeys).
	StartingAssets any `yaml:"starting_assets"`
	Discount       any `yaml:"discount"`
	Observation    any `yaml:"observation"`
	NoEarnedBase   any `yaml:"no_earned_base"`
	Floor          any `yaml:"floor"`
	Value          any `yaml:"value"`
	Keep           any `yaml:"keep"`
	Aggregate      any `yaml:"aggregate"`
	Strategy       any `yaml:"strategy"`
}

// The solve's choices given on solve: (US3a, P5), each the name of its
// Solve.Args entry. Blank meanings: starting_assets, the collar's width
// from args (a collar with neither is a requirement, as before); discount,
// the earned rate; observation, every month; no_earned_base, no substitute
// when the earned-rate base is insufficient; floor, none; value, book; keep, the scenarios are not
// kept as scalars; aggregate, each block alone; a collar's upper_at_least
// (SolveUpperAtLeast), the collar's own upper end alone; strategy (a rules file,
// relative to the plan, whose reinvest_as: mix replaces the reinvestment:
// VM-20 7.E.1.g's alternative), the company's (the asset rules as given).
const (
	SolveStartingAssets = "starting_assets"
	SolveDiscount       = "discount"
	SolveObservation    = "observation"
	SolveNoEarnedBase   = "no_earned_base"
	SolveFloor          = "floor"
	SolveValue          = "value"
	SolveKeep           = "keep"
	SolveAggregate      = "aggregate"
	SolveStrategy       = "strategy"
)

// SolveUpperAtLeast is the key, inside starting_assets: {collar: {low,
// high, upper_at_least}}, of an amount the collar's upper end is never
// below (OT1a; VM-20 7.D.3: the upper end is the largest of high × the
// reserve, this amount and zero): a number, a setting or a step. A net
// premium reserve step (formula_reserve) is read as its reserve net of its
// deferred premium asset; any other step as its scalars summed.
const SolveUpperAtLeast = "upper_at_least"

// SolveKeepScenarios and SolveAggregateSubgroups are keep:'s and
// aggregate:'s one value each.
const (
	SolveKeepScenarios      = "scenarios"
	SolveAggregateSubgroups = "subgroups"
)

// solveChoices folds the solve's choices given on solve: into args, each
// once (given both there and in args: is an error).
func solveChoices(r *rawSolve) (map[string]any, error) {
	args, cloned := r.Args, false
	for _, kv := range []struct {
		key string
		v   any
	}{{SolveStartingAssets, r.StartingAssets}, {SolveDiscount, r.Discount}, {SolveObservation, r.Observation}, {SolveNoEarnedBase, r.NoEarnedBase}, {SolveFloor, r.Floor}, {SolveValue, r.Value}, {SolveKeep, r.Keep}, {SolveAggregate, r.Aggregate}, {SolveStrategy, r.Strategy}} {
		if kv.v == nil {
			continue
		}
		if _, twice := args[kv.key]; twice {
			return nil, fmt.Errorf("solve: %s is given twice, on solve: and in args:", kv.key)
		}
		if !cloned {
			if args = maps.Clone(args); args == nil {
				args = map[string]any{}
			}
			cloned = true
		}
		args[kv.key] = kv.v
	}
	for _, kv := range []struct{ key, only string }{{SolveKeep, SolveKeepScenarios}, {SolveAggregate, SolveAggregateSubgroups}} {
		if v, given := args[kv.key]; given {
			if x, _ := v.(string); x != kv.only {
				return nil, fmt.Errorf("solve: %s: %v: the one value is %s (blank: %s)", kv.key, v, kv.only, map[string]string{SolveKeep: "the scenarios are not kept", SolveAggregate: "each block alone"}[kv.key])
			}
		}
	}
	// Canonicalize explicit blanks to the same choices and keys as omissions.
	for _, key := range []string{SolveObservation, SolveNoEarnedBase} {
		if v, given := args[key]; given && (v == nil || v == "") {
			if !cloned {
				args = maps.Clone(args)
				cloned = true
			}
			delete(args, key)
		}
	}
	if v, given := args[SolveStrategy]; given {
		if x, _ := v.(string); strings.TrimSpace(x) == "" {
			return nil, fmt.Errorf("solve: strategy: %v: a rules file declaring a reinvestment mix (reinvest_as:), relative to the plan (blank: the company's)", v)
		}
	}
	if len(args) == 0 && cloned {
		args = nil
	}
	return args, nil
}

// SolveStepRef is a solve choice's step read (floor: <step>,
// starting_assets: {amount: <step>} or {collar: {upper_at_least: <step>}}),
// "" when it names none (a number, a setting, none).
func SolveStepRef(v any) string {
	if m, ok := v.(map[string]any); ok {
		if col, ok := m["collar"].(map[string]any); ok {
			v = col[SolveUpperAtLeast]
		} else {
			v = m["amount"]
		}
	}
	ref, ok := v.(string)
	if !ok || ref == "" || ref == "none" || strings.HasPrefix(ref, "setting.") {
		return ""
	}
	return ref
}

type rawTop struct {
	Regime       string         `yaml:"regime"`
	Label        string         `yaml:"label"`
	Capabilities []string       `yaml:"capabilities"`
	Scope        map[string]any `yaml:"scope"`
	Output       string         `yaml:"output"`
	Vetting      *Vetting       `yaml:"vetting"`
	Methods      *MethodsDecl   `yaml:"methods"`
	Ladder       string         `yaml:"ladder"`
}

type rawSetting struct {
	Per        string `yaml:"per"`
	Name       string `yaml:"name"`
	Kind       string `yaml:"kind"`
	Label      string `yaml:"label"`
	Values     []any  `yaml:"values"`
	ValuesFrom string `yaml:"values_from"`
	// Default is the plan's own default for the setting (EB1a): a basis or
	// member the setup gives no value reads it.
	Default any `yaml:"default"`
	// PerClose: the value is given per close date (EB2a §3), in the
	// valuation file's at_close:, not under settings:.
	PerClose bool `yaml:"per_close"`
	// Blank is what the setting left blank means, in words (US2b): the
	// setup page shows it.
	Blank string `yaml:"blank"`
	// Min and Max bound a rate, number or integer setting (IV1b).
	// They are read as given and turned into numbers in setting.
	Min any `yaml:"min"`
	Max any `yaml:"max"`
}

type rawMovement struct {
	Name   string   `yaml:"name"`
	Row    any      `yaml:"row"`    // a row, or a list of rows (one name split over several, VB01_9a)
	Curves []string `yaml:"curves"` // setting.<name> of each risk-free curve (CL1c)
}

// rows is a movement's row: one name, or a list of names (each once).
func (m rawMovement) rows() ([]string, bool) {
	switch r := m.Row.(type) {
	case string:
		return []string{r}, r != ""
	case []any:
		var out []string
		for _, x := range r {
			s, ok := x.(string)
			if !ok || s == "" || slices.Contains(out, s) {
				return nil, false
			}
			out = append(out, s)
		}
		return out, len(out) > 0
	}
	return nil, false
}

// movementCurves are a movement's curves: (CL1c) as setting names, each
// setting.<name> of a declared setting whose values are the market
// snapshot's curves, once; bad says each that is not.
func movementCurves(curves []string, declared map[string]*SettingDecl) (names, bad []string) {
	for _, c := range curves {
		name, ok := strings.CutPrefix(c, "setting.")
		switch d := declared[name]; {
		case !ok || name == "":
			bad = append(bad, fmt.Sprintf("%q is not setting.<name>", c))
		case d == nil:
			bad = append(bad, fmt.Sprintf("%q names no setting of the plan", c))
		case d.ValuesFrom != "market.curves":
			bad = append(bad, fmt.Sprintf("%q is not a setting naming a market curve (values_from: market.curves)", c))
		case slices.Contains(names, name):
			bad = append(bad, fmt.Sprintf("%q is named twice", c))
		default:
			names = append(names, name)
		}
	}
	return names, bad
}

func where(n *yamlx.Node) string { return fmt.Sprintf("%s:%d", n.File, n.Line) }

// strList reads a value that is a string or a list of strings.
func strList(v any) ([]string, bool) {
	switch x := v.(type) {
	case nil:
		return nil, true
	case string:
		return []string{x}, true
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}
	return nil, false
}

// build checks the merged tree and makes the Plan.
func (l *loader) build(doc *yamlx.Node, path string) (*Plan, error) {
	p := &Plan{File: path, Dir: filepath.Dir(path), Registered: l.reg.RegisteredSettings()}
	var errs []error
	fail := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	stepsNode, settingsNode, movesNode, stressesNode := doc.Get("steps"), doc.Get("settings"), doc.Get("movements"), doc.Get("stresses")
	doc.Delete("steps")
	doc.Delete("settings")
	doc.Delete("movements")
	doc.Delete("stresses")
	var top rawTop
	if err := doc.Decode(&top); err != nil {
		return nil, err
	}
	if top.Regime == "" {
		return nil, fmt.Errorf("%s: %w", path, yamlx.Missing("regime", "the regime's short name, e.g. ebs"))
	}
	p.Regime, p.Label, p.Capabilities, p.Scope, p.Output = top.Regime, top.Label, top.Capabilities, top.Scope, top.Output
	if m := top.Methods; m != nil {
		if strings.TrimSpace(m.Table) == "" {
			fail("%s: methods.table names the rule table (a CSV beside the plan)", path)
		} else {
			d := *m
			d.Table = yamlx.Resolve(p.Dir, strings.TrimSpace(m.Table))
			p.Methods = &d
		}
	}
	if v := top.Vetting; v != nil {
		if v.Status != "" && v.Status != VettingUnvetted && v.Status != VettingVetted {
			fail("%s: vetting.status %q is not %s or %s", path, v.Status, VettingUnvetted, VettingVetted)
		}
		p.Vetting = *v
	}
	if p.Output != "" && p.Output != OutputWaterfall && p.Output != OutputMatrix {
		fail("%s: output %q is not one of %s, %s", path, p.Output, OutputWaterfall, OutputMatrix)
	}
	if p.Ladder = top.Ladder; p.Ladder != "" && p.Ladder != LadderInClose {
		fail("%s: ladder %q: the only value is %s (the analysis of change is part of the close's valuation); leave it out for a ladder reported after the valuation", path, p.Ladder, LadderInClose)
	}
	for _, c := range p.Capabilities {
		if c == "" {
			fail("%s: capabilities: a capability name is empty", path)
		} else if !l.reg.HasCapability(c) {
			p.Missing = append(p.Missing, Missing{Name: c, Kind: MissingCapability})
		}
	}

	declared := map[string]*SettingDecl{}
	if settingsNode != nil {
		for _, n := range settingsNode.Items {
			s, err := l.setting(n, p.Dir)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if _, ok := l.reg.Setting(s.Name); ok {
				errs = append(errs, fmt.Errorf("%s: setting %q is the engine's (registered, with its default): remove it from the plan, and give its value in the reporting setup's settings", where(n), s.Name))
				continue
			}
			p.Settings = append(p.Settings, s)
		}
		for i := range p.Settings {
			declared[p.Settings[i].Name] = &p.Settings[i]
		}
	}
	errs = append(errs, l.stressDeclarations(stressesNode, p, declared)...)
	if movesNode != nil {
		if movesNode.Kind != yamlx.SeqNode {
			fail("%s: movements: a list of {name:, row:}", where(movesNode))
		} else {
			seen := map[string]bool{}
			for _, n := range movesNode.Items {
				var m rawMovement
				if err := checkKeys(n, "a movement", movementKeys); err != nil {
					errs = append(errs, err)
				} else if err := n.Decode(&m); err != nil {
					errs = append(errs, err)
				} else if rows, ok := m.rows(); m.Name == "" || m.Row == nil {
					fail("%s: a movement needs name: and row:", where(n))
				} else if !ok {
					fail("%s: movement %q: row is a row's name or a list of rows, each named once", where(n), m.Name)
				} else if seen[m.Name] {
					fail("%s: movement %q is mapped twice", where(n), m.Name)
				} else if curves, bad := movementCurves(m.Curves, declared); len(bad) > 0 {
					fail("%s: movement %q: curves: %s", where(n), m.Name, strings.Join(bad, "; "))
				} else {
					seen[m.Name] = true
					p.Movements = append(p.Movements, Movement{Name: m.Name, Rows: rows, Curves: curves})
				}
			}
		}
	}

	if stepsNode == nil || len(stepsNode.Items) == 0 {
		fail("%s: %w", path, yamlx.Missing("steps", "at least one step"))
	} else {
		for _, n := range stepsNode.Items {
			s, err := l.step(n, p, declared)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			p.Steps = append(p.Steps, s)
			if s.Balances != nil {
				for _, n := range s.Balances.Write {
					if s.Balances.Kinds[n] == "curve" && !slices.Contains(p.CurveBalances, n) {
						p.CurveBalances = append(p.CurveBalances, n)
					}
				}
			}
		}
	}
	if len(errs) == 0 {
		errs = append(errs, l.crossCheck(p, declared)...)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return p, nil
}

func checkKeys(n *yamlx.Node, what string, allowed []string) error {
	var errs []error
	for i, k := range n.Keys {
		if !slices.Contains(allowed, k) {
			errs = append(errs, fmt.Errorf("%s:%d: %q is not a key of %s (keys: %s)", n.KeyPos[i].File, n.KeyPos[i].Line, k, what, strings.Join(allowed, ", ")))
		}
	}
	return errors.Join(errs...)
}

func (l *loader) setting(n *yamlx.Node, dir string) (SettingDecl, error) {
	if err := checkKeys(n, "a setting", settingKeys); err != nil {
		return SettingDecl{}, err
	}
	var r rawSetting
	if err := n.Decode(&r); err != nil {
		return SettingDecl{}, err
	}
	pos := where(n)
	switch {
	case r.Per != "" && r.Per != "block" && r.Per != "entity" && r.Per != "line":
		return SettingDecl{}, fmt.Errorf("%s: setting %q: per %q is not block, entity or line", pos, r.Name, r.Per)
	case !settingName.MatchString(r.Name):
		return SettingDecl{}, fmt.Errorf("%s: setting name %q must be lower case letters, digits and _", pos, r.Name)
	case !slices.Contains(settingKinds, r.Kind):
		return SettingDecl{}, fmt.Errorf("%s: setting %q: kind %q is not one of %s", pos, r.Name, r.Kind, strings.Join(settingKinds, ", "))
	case (r.Kind == "choice" || r.Kind == "list") && (len(r.Values) == 0) == (r.ValuesFrom == ""):
		return SettingDecl{}, fmt.Errorf("%s: setting %q: a choice has values: or values_from:, one of them", pos, r.Name)
	case r.Kind != "choice" && r.Kind != "list" && !(r.Kind == "text" && r.ValuesFrom == "market.curves" && len(r.Values) == 0) && (len(r.Values) > 0 || r.ValuesFrom != ""):
		return SettingDecl{}, fmt.Errorf("%s: setting %q: values and values_from belong to a choice or list", pos, r.Name)
	}
	var min, max *float64
	if r.Min != nil || r.Max != nil {
		if r.Kind != "rate" && r.Kind != "number" && r.Kind != "integer" {
			return SettingDecl{}, fmt.Errorf("%s: setting %q: min and max belong to a rate, number or integer setting, not %s", pos, r.Name, r.Kind)
		}
		for _, b := range []struct {
			key string
			in  any
			out **float64
		}{{"min", r.Min, &min}, {"max", r.Max, &max}} {
			if b.in == nil {
				continue
			}
			f, ok := yamlx.YAMLNumber(b.in)
			if !ok {
				return SettingDecl{}, fmt.Errorf("%s: setting %q: %s %v is not a number", pos, r.Name, b.key, b.in)
			}
			*b.out = &f
		}
		if min != nil && max != nil && *min > *max {
			return SettingDecl{}, fmt.Errorf("%s: setting %q: min %v is above max %v", pos, r.Name, *min, *max)
		}
	}
	switch r.Default.(type) {
	case map[string]any:
		return SettingDecl{}, fmt.Errorf("%s: setting %q: default is one value, not a member map", pos, r.Name)
	case []any:
		if r.Kind != "list" {
			return SettingDecl{}, fmt.Errorf("%s: setting %q: a list default belongs to a list setting", pos, r.Name)
		}
	}
	if r.Default != nil && r.Kind == "file" {
		// A file setting's default is a file beside the plan that declares
		// it (EB1a: the program's blank template), read when the setup
		// leaves the setting blank.
		rel, ok := r.Default.(string)
		if !ok || rel == "" {
			return SettingDecl{}, fmt.Errorf("%s: setting %q: a file setting's default is a path, relative to its plan", pos, r.Name)
		}
		full := yamlx.Resolve(filepath.Dir(n.File), rel)
		if !exists(full) {
			return SettingDecl{}, fmt.Errorf("%s: setting %q: default %q does not exist (looked for %s)", pos, r.Name, rel, full)
		}
		r.Default = full
	}
	s := SettingDecl{Name: r.Name, Kind: r.Kind, Label: r.Label, Per: r.Per, Default: r.Default, PerClose: r.PerClose, Blank: r.Blank, Min: min, Max: max}
	for _, v := range r.Values {
		if r.Kind == "list" {
			if _, ok := v.(string); !ok {
				return SettingDecl{}, fmt.Errorf("%s: setting %q: list values are text", pos, r.Name)
			}
		}
		switch v.(type) {
		case map[string]any, []any:
			return SettingDecl{}, fmt.Errorf("%s: setting %q: values are words or numbers", pos, r.Name)
		}
		s.Values = append(s.Values, fmt.Sprint(v))
	}
	if r.ValuesFrom == "market.curves" {
		s.ValuesFrom = r.ValuesFrom
		return s, nil
	}
	if r.ValuesFrom != "" {
		s.ValuesFrom = yamlx.Resolve(dir, r.ValuesFrom)
		if !exists(s.ValuesFrom) && !exists(s.ValuesFrom+".csv") && !exists(s.ValuesFrom+".yaml") {
			return SettingDecl{}, fmt.Errorf("%s: setting %q: values_from %q does not exist (looked for %s)", pos, r.Name, r.ValuesFrom, s.ValuesFrom)
		}
	}
	return s, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// step checks one step node and makes the Step.
func (l *loader) step(n *yamlx.Node, p *Plan, declared map[string]*SettingDecl) (Step, error) {
	pos := where(n)
	kn := n.Get("kind")
	kind := scalar(kn)
	id := scalar(n.Get("id"))
	if !stepID.MatchString(id) {
		return Step{}, fmt.Errorf("%s: step id %q must be lower case letters, digits and _", pos, id)
	}
	if id == ReservedStepID {
		return Step{}, fmt.Errorf("%s: step id %q is reserved: a compose's reads: %s.<name> is the ledger's balance; give the step another id", pos, id, ReservedStepID)
	}
	if kind == "" {
		return Step{}, fmt.Errorf("%s: step %q: %w", pos, id, yamlx.Missing("kind", "one of "+strings.Join(Kinds, ", ")))
	}
	if _, ok := kindKeys[kind]; !ok {
		return Step{}, fmt.Errorf("%s: step %q: step kind '%s' is not one of %s: a new step kind is an engine change", where(kn), id, kind, strings.Join(Kinds, ", "))
	}
	allowed := append(slices.Clone(commonKeys), kindKeys[kind]...)
	if err := checkKeys(n, fmt.Sprintf("a %s step", kind), allowed); err != nil {
		return Step{}, err
	}
	var r rawStep
	if err := n.Decode(&r); err != nil {
		return Step{}, err
	}
	s := Step{ID: id, Kind: kind, Label: r.Label, Per: r.Per, When: r.When, Scope: r.Scope, File: n.File, Line: n.Line}
	bad := func(format string, a ...any) (Step, error) {
		return Step{}, fmt.Errorf("%s: step %q: %s", pos, id, fmt.Sprintf(format, a...))
	}
	var ok bool
	if s.Of, ok = strList(r.Of); !ok {
		return bad("of: a step id or a list of step ids")
	}
	if r.Per != "" && !perPattern.MatchString(r.Per) {
		return bad("per: %q is not one of block, entity, line, stress, unit:<rule set>", r.Per)
	}
	if r.When != "" {
		e, err := ParseWhen(r.When)
		if err != nil {
			return Step{}, fmt.Errorf("%s: step %q: when %q: %w", where(whenNode(n)), id, r.When, err)
		}
		s.WhenExpr = e
		sets, _ := e.Refs()
		for _, name := range sets {
			d, ok := declared[name]
			if !ok {
				return bad("when: setting.%s is not a declared setting", name)
			}
			if d.Kind == "choice" && len(d.Values) > 0 {
				for _, c := range cmpValues(e, name) {
					if !slices.Contains(d.Values, c) {
						return bad("when: %q is not one of setting.%s's values (%s)", c, name, strings.Join(d.Values, ", "))
					}
				}
			}
		}
	}
	var refErrs []error
	for key, m := range map[string]map[string]any{"scope": r.Scope, "args": r.Args, "overrides": r.Overrides} {
		checkSettingRefs(m, declared, fmt.Sprintf("%s: step %q: %s", pos, id, key), &refErrs)
	}
	if err := errors.Join(refErrs...); err != nil {
		return Step{}, err
	}
	file := func(key, rel string) (string, error) {
		if rel == "" || rel == "none" {
			return rel, nil
		}
		full := yamlx.Resolve(p.Dir, rel)
		if !exists(full) {
			return "", fmt.Errorf("%s: step %q: %s %q does not exist (looked for %s)", pos, id, key, rel, full)
		}
		return full, nil
	}
	var err error
	switch kind {
	case KindSnapshot:
		sn := &SnapshotStep{Source: r.Source, Shocks: r.Shocks, Set: r.Set, From: r.From}
		if r.ShockSets != nil {
			if r.Source != "market" {
				return bad("shock_sets: a market snapshot's own shock sets")
			}
			if sets := n.Get("shock_sets"); sets != nil {
				for _, v := range sets.Values {
					if err := checkKeys(v, "a step's shock set", []string{"curve", "deterministic"}); err != nil {
						return Step{}, err
					}
				}
			}
			for _, name := range slices.Sorted(maps.Keys(r.ShockSets)) {
				set := r.ShockSets[name]
				if !stepID.MatchString(name) || name == "shocks" {
					return bad("shock_sets: %q: a set's name is lower case letters, digits and _, and not shocks", name)
				}
				if set.Curve == "" || set.Deterministic == "" {
					return bad("shock_sets: %s: needs curve: (a curve or setting.<name>) and deterministic: (the generators' definition, e.g. bma_sba)", name)
				}
				if ref, ok := strings.CutPrefix(set.Curve, "setting."); ok && declared[ref] == nil {
					return bad("shock_sets: %s: curve: setting.%s is not a declared setting", name, ref)
				}
			}
			sn.ShockSets = r.ShockSets
		}
		if r.Filter != nil {
			m, ok := r.Filter.(map[string]any)
			if !ok {
				return bad("filter: use {field: <holdings field>, keep: [values] | setting.<name>} or {field: <holdings field>, drop: [values]}")
			}
			if len(m) != 2 || m["field"] == nil || (m["keep"] == nil) == (m["drop"] == nil) {
				return bad("filter: needs only field and keep, or only field and drop")
			}
			field, ok := m["field"].(string)
			if !ok || field == "" || r.Source != "holdings" {
				return bad("filter: field must name a holdings field on source: holdings")
			}
			blank := func(values []string) bool { return slices.Contains(values, "") }
			sn.Filter = &HoldingsFilter{Field: field}
			if drop := m["drop"]; drop != nil {
				// All but these: literal values only, at least one.
				values, ok := strList(drop)
				if _, list := drop.([]any); !list || !ok || len(values) == 0 {
					return bad("filter: drop must be a list of text values")
				}
				if blank(values) {
					return bad("filter: drop values must be nonempty text")
				}
				sn.Filter.Drop = values
			} else {
				keep := m["keep"]
				if ref, ok := keep.(string); ok {
					name, setting := strings.CutPrefix(ref, "setting.")
					if !setting || declared[name] == nil || declared[name].Kind != "list" {
						return bad("filter: keep %q must name a declared list setting", ref)
					}
				} else if values, ok := strList(keep); !ok {
					return bad("filter: keep must be a list of text values or setting.<name>")
				} else if blank(values) {
					return bad("filter: keep values must be nonempty text")
				}
				sn.Filter.Keep = keep
			}
		}
		if !slices.Contains(sources, r.Source) {
			return bad("source %q is not one of %s", r.Source, strings.Join(sources, ", "))
		}
		if sn.Curves, ok = strList(r.Curves); !ok {
			return bad("curves: a list of curve names")
		}
		if r.Month != nil {
			switch r.Month.(type) {
			case map[string]any, []any:
				return bad("month: one month")
			}
			sn.Month = fmt.Sprint(r.Month)
		}
		if r.Source == "rolled" && (sn.From == "" || sn.Month == "") {
			return bad("a rolled snapshot needs from: (a run step) and month:")
		}
		if r.Source != "rolled" && (sn.From != "" || sn.Month != "") {
			return bad("from and month belong to source: rolled")
		}
		if name, ok := strings.CutPrefix(r.Overlay, "setting."); ok {
			// The liability overlay a file setting names (US4: VM-20's
			// prudent estimate); blank, none.
			if d := declared[name]; d == nil || d.Kind != "file" {
				return bad("overlay: setting.%s is not a declared file setting", name)
			}
			sn.Overlay = r.Overlay
		} else if sn.Overlay, err = file("overlay", r.Overlay); err != nil {
			return Step{}, err
		}
		s.Snapshot = sn
	case KindRun:
		ru := &RunStep{Scenarios: r.Scenarios, Flavor: r.Flavor, Assumptions: r.Assumptions, Assets: r.Assets, Reinsurance: r.Reinsurance}
		if r.Flavor != "" && !slices.Contains(flavors, r.Flavor) {
			return bad("flavor %q is not one of %s", r.Flavor, strings.Join(flavors, ", "))
		}
		if r.Reinsurance != "" && r.Reinsurance != "gross" && r.Reinsurance != "net" {
			return bad("reinsurance %q is not gross or net", r.Reinsurance)
		}
		if ru.Stresses, ok = strList(r.Stresses); !ok {
			return bad("stresses: regime_required or a list of stress names")
		}
		if ru.AssumptionCells, ok = strList(r.AssumptionCells); !ok {
			return bad("assumption_cells: a list of cells (base, or a stress of the plan)")
		}
		for i, cell := range ru.AssumptionCells {
			if !stepID.MatchString(cell) {
				return bad("assumption_cells: %q is not a cell name (lower case letters, digits and _)", cell)
			}
			if slices.Contains(ru.AssumptionCells[:i], cell) {
				return bad("assumption_cells: %s is listed twice", cell)
			}
		}
		if len(ru.AssumptionCells) > 0 && (r.Per == "stress" || len(ru.Stresses) > 0) {
			return bad("assumption_cells and per: stress are two fan-outs over the same stresses: give one")
		}
		if r.Discount != nil {
			d := &RunDiscount{}
			for k, v := range r.Discount {
				switch k {
				case "curve":
					c, ok := v.(string)
					if !ok || strings.TrimSpace(c) == "" {
						return bad("discount: curve: a curve's name (setting.<name>, or <market step>.<curve>)")
					}
					d.Curve = strings.TrimSpace(c)
				case "spread":
					d.Spread = v
				default:
					return bad("discount: %q is not curve or spread", k)
				}
			}
			if d.Curve == "" {
				return bad("discount: needs curve:")
			}
			ru.Discount = d
		}
		if ru.LiabilityOverlay, err = file("liability_overlay", r.LiabilityOverlay); err != nil {
			return Step{}, err
		}
		// asset_overlay: one file or setting, or a list applied in order
		// (EB2b §1.1).
		overlays, ok := strList(r.AssetOverlay)
		if !ok {
			return bad("asset_overlay: a file, a setting.<name>, none, or a list of files and settings")
		}
		for _, o := range overlays {
			if name, ok := strings.CutPrefix(o, "setting."); ok {
				// The asset rules a setting names (EB1a): a file of the
				// model's, its kind file; the compiler reads it.
				if d := declared[name]; d == nil || d.Kind != "file" {
					return bad("asset_overlay: setting.%s is not a declared file setting", name)
				}
				ru.AssetOverlay = append(ru.AssetOverlay, o)
				continue
			}
			if o == "none" && len(overlays) > 1 {
				return bad("asset_overlay: none in a list")
			}
			f, err := file("asset_overlay", o)
			if err != nil {
				return Step{}, err
			}
			if f != "" && f != "none" {
				ru.AssetOverlay = append(ru.AssetOverlay, f)
			}
		}
		if r.Solve != nil {
			if r.Solve.Target == "" {
				return bad("solve: needs target:")
			}
			args, err := solveChoices(r.Solve)
			if err != nil {
				return bad("%v", err)
			}
			sv := &Solve{Target: r.Solve.Target, Args: args}
			switch len(r.Solve.Statistic) {
			case 0:
			case 1:
				for name, v := range r.Solve.Statistic {
					if !slices.Contains(SolveStatistics, name) {
						return bad("solve: statistic %q is not one of %s", name, strings.Join(SolveStatistics, ", "))
					}
					f, isNum := yamlx.YAMLNumber(v)
					if !isNum {
						return bad("solve: statistic %s: a number", name)
					}
					sv.Statistic, sv.StatisticValue = name, f
				}
			default:
				return bad("solve: statistic: one statistic, e.g. cte: 0.70")
			}
			checkSettingRefs(sv.Args, declared, fmt.Sprintf("%s: step %q: solve args", pos, id), &refErrs)
			if err := errors.Join(refErrs...); err != nil {
				return Step{}, err
			}
			if !l.reg.HasSolveTarget(sv.Target) {
				p.Missing = append(p.Missing, Missing{Step: id, Name: sv.Target, Kind: MissingSolve})
			}
			ru.Solve = sv
		}
		s.Run = ru
	case KindDerived:
		if r.Fn == "" {
			return bad("%v", yamlx.Missing("fn", "a registered function name"))
		}
		de := &DerivedStep{Fn: r.Fn, Args: r.Args, Sticky: r.Sticky}
		if de.Uses, ok = strList(r.Uses); !ok {
			return bad("uses: a step id or a list of step ids")
		}
		// rules: is a path key (VB01_13b): it is checked to exist, and the
		// function takes it as its rules argument. args: rules: is read as
		// before (at compile time: a missing file is a requirement); both
		// is an error.
		args := r.Args
		if r.Rules != "" {
			if _, both := r.Args["rules"]; both {
				return bad("rules is given twice, as rules: and as args: rules: (give rules:)")
			}
			if de.Rules, err = file("rules", r.Rules); err != nil {
				return Step{}, err
			}
			de.RulesGiven = r.Rules
			args = maps.Clone(r.Args)
			if args == nil {
				args = map[string]any{}
			}
			args["rules"] = r.Rules
		}
		if err := l.useFunction(p, id, r.Fn, UseDerived, args); err != nil {
			return bad("%v", err)
		}
		s.Derived = de
	case KindCompose:
		if r.Fn == "" {
			return bad("%v", yamlx.Missing("fn", "a registered function name"))
		}
		co := &ComposeStep{Fn: r.Fn, Level: r.Level, AllocateTo: r.AllocateTo, By: r.By, Args: r.Args}
		for _, lv := range []struct{ key, v string }{{"level", r.Level}, {"allocate_to", r.AllocateTo}} {
			if lv.v != "" && !slices.Contains(levels, lv.v) {
				return bad("%s %q is not one of %s", lv.key, lv.v, strings.Join(levels, ", "))
			}
		}
		if co.Reads, ok = strList(r.Reads); !ok {
			return bad("reads: a list of names")
		}
		if co.Matrix, err = file("matrix", r.Matrix); err != nil {
			return Step{}, err
		}
		if co.Rules, err = file("rules", r.Rules); err != nil {
			return Step{}, err
		}
		checkSettingRefs(r.Args, declared, fmt.Sprintf("%s: step %q: compose args", pos, id), &refErrs)
		if err := errors.Join(refErrs...); err != nil {
			return Step{}, err
		}
		if err := l.useFunction(p, id, r.Fn, UseCompose, r.Args); err != nil {
			return bad("%v", err)
		}
		s.Compose = co
	case KindBalances:
		ba := &BalancesStep{}
		var okR, okW bool
		if ba.Read, okR = strList(r.Read); !okR {
			return bad("read: a list of balance names")
		}
		if ba.Write, ba.Kinds, okW = balanceWrites(r.Write); !okW {
			return bad("write: a list of balance names, each a name or {name, kind} with kind one of %s (amount when absent)", strings.Join(BalanceKinds, ", "))
		}
		if (len(ba.Read) == 0) == (len(ba.Write) == 0) {
			return bad("a balances step has read: or write:, one of them, with names")
		}
		if len(r.Opening) > 0 {
			if len(ba.Read) == 0 {
				return bad("opening: is for a balances read (what to do when the prior has no such balance)")
			}
			ba.Opening = map[string]string{}
			for name, v := range r.Opening {
				if !slices.Contains(ba.Read, name) {
					return bad("opening: %s is not a balance this step reads", name)
				}
				o, _ := v.(string)
				if !slices.Contains(Openings, o) {
					return bad("opening: %s: %v: one of %s (what a new group's read is before initial recognition)", name, v, strings.Join(Openings, ", "))
				}
				ba.Opening[name] = o
			}
		}
		s.Balances = ba
	case KindPack:
		if r.Template == "" {
			return bad("%v", yamlx.Missing("template", "the pack template file"))
		}
		pk := &PackStep{}
		if pk.Template, err = file("template", r.Template); err != nil {
			return Step{}, err
		}
		s.Pack = pk
	case KindPlan:
		if r.Plan == "" {
			return bad("%v", yamlx.Missing("plan", "the nested plan.yaml, relative to this plan"))
		}
		ne := &NestedStep{Plan: yamlx.Resolve(p.Dir, r.Plan), Overrides: r.Overrides}
		nested, err := l.load(ne.Plan)
		if err != nil {
			return bad("nested plan %s: %v", r.Plan, err)
		}
		ne.Loaded = nested
		for name, v := range r.Overrides {
			var d *SettingDecl
			for i := range nested.Settings {
				if nested.Settings[i].Name == name {
					d = &nested.Settings[i]
				}
			}
			if d == nil {
				return bad("overrides: %q is not a setting of %s", name, r.Plan)
			}
			if str, isStr := v.(string); isStr && d.Kind == "choice" && len(d.Values) > 0 && !strings.HasPrefix(str, "setting.") && !slices.Contains(d.Values, str) {
				return bad("overrides: %s: %q is not one of %s", name, str, strings.Join(d.Values, ", "))
			}
		}
		s.Nested = ne
	}
	return s, nil
}

// balanceWrites reads a balances step's write: a name, or a list of names
// and {name, kind} maps (VB01_13b), each name once; kinds by name, nil
// when none is given.
func balanceWrites(v any) ([]string, map[string]string, bool) {
	if names, ok := strList(v); ok {
		return names, nil, true
	}
	list, ok := v.([]any)
	if !ok {
		return nil, nil, false
	}
	var names []string
	var kinds map[string]string
	for _, e := range list {
		name, kind := "", ""
		switch x := e.(type) {
		case string:
			name = x
		case map[string]any:
			for k := range x {
				if k != "name" && k != "kind" {
					return nil, nil, false
				}
			}
			name, _ = x["name"].(string)
			if kind, ok = x["kind"].(string); x["kind"] != nil && (!ok || !slices.Contains(BalanceKinds, kind)) {
				return nil, nil, false
			}
		default:
			return nil, nil, false
		}
		if name == "" || slices.Contains(names, name) {
			return nil, nil, false
		}
		names = append(names, name)
		if kind != "" {
			if kinds == nil {
				kinds = map[string]string{}
			}
			kinds[name] = kind
		}
	}
	return names, kinds, true
}

// whenNode is the node to report a when error at: the step's.
func whenNode(n *yamlx.Node) *yamlx.Node {
	for i, k := range n.Keys {
		if k == "when" {
			return &yamlx.Node{File: n.KeyPos[i].File, Line: n.KeyPos[i].Line}
		}
	}
	return n
}

func cmpValues(e *Expr, setting string) []string {
	if e == nil {
		return nil
	}
	out := append(cmpValues(e.L, setting), cmpValues(e.R, setting)...)
	if e.Op == "cmp" && e.Setting == setting {
		out = append(out, e.Value)
	}
	return out
}

// useFunction checks a function name against the registry: registered, it
// must be used where it belongs and with its arguments; not registered, it
// is Missing.
func (l *loader) useFunction(p *Plan, step, name string, use FuncUse, args map[string]any) error {
	f, ok := l.reg.Function(name)
	if !ok {
		p.Missing = append(p.Missing, Missing{Step: step, Name: name, Kind: MissingFunction})
		return nil
	}
	if f.Use != use {
		return fmt.Errorf("fn %q is a %s function, not a %s one", name, f.Use, use)
	}
	if use != UseDerived && len(f.Args) == 0 && len(args) == 0 {
		return nil // a compose function without arguments (US3a gives some)
	}
	spec := map[string]ArgSpec{}
	var names []string
	for _, a := range f.Args {
		spec[a.Name] = a
		names = append(names, a.Name)
	}
	for k, v := range args {
		a, known := spec[k]
		if !known {
			return fmt.Errorf("fn %q has no argument %q (arguments: %s)", name, k, strings.Join(names, ", "))
		}
		if !argFits(a.Kind, v) {
			return fmt.Errorf("fn %q: argument %q takes a %s", name, k, a.Kind)
		}
	}
	for _, a := range f.Args {
		if _, given := args[a.Name]; a.Required && !given {
			return fmt.Errorf("fn %q needs argument %q", name, a.Name)
		}
	}
	return nil
}

func argFits(k ArgKind, v any) bool {
	if s, ok := v.(string); ok && strings.HasPrefix(s, "setting.") {
		return true // a setting, resolved when the plan compiles
	}
	switch k {
	case ArgNumber, ArgRate:
		_, ok := yamlx.YAMLNumber(v)
		return ok
	case ArgString:
		_, ok := v.(string)
		return ok
	case ArgBool:
		_, ok := v.(bool)
		return ok
	case ArgList:
		_, ok := v.([]any)
		return ok
	case ArgMap:
		_, ok := v.(map[string]any)
		return ok
	}
	return true
}

// checkSettingRefs finds every "setting.<name>" string in v and checks the
// setting is declared.
func checkSettingRefs(v any, declared map[string]*SettingDecl, at string, errs *[]error) {
	switch x := v.(type) {
	case string:
		if name, ok := strings.CutPrefix(x, "setting."); ok && settingName.MatchString(name) {
			if _, known := declared[name]; !known {
				*errs = append(*errs, fmt.Errorf("%s: %q is not a declared setting", at, x))
			}
		}
	case map[string]any:
		for _, e := range x {
			checkSettingRefs(e, declared, at, errs)
		}
	case []any:
		for _, e := range x {
			checkSettingRefs(e, declared, at, errs)
		}
	}
}

// readsARung is id, or the first step it reads (deps: the plan's reads
// but rung reads) that reads a rung, "" when none does.
func readsARung(id string, byID map[string]*Step, deps map[string][]string, seen map[string]bool) string {
	if seen[id] || byID[id] == nil {
		return ""
	}
	seen[id] = true
	if len(byID[id].RungReads()) > 0 {
		return id
	}
	for _, d := range deps[id] {
		if via := readsARung(d, byID, deps, seen); via != "" {
			return via
		}
	}
	return ""
}

// crossCheck checks the steps against each other: of, uses, when, a
// compose's reads (but balances.<name>, the ledger's: no step has the id
// balances, ReservedStepID) and by, a balances write's names (with no of) and a rolled
// snapshot's run name steps of this plan, and the steps they read do
// not form a cycle.
func (l *loader) crossCheck(p *Plan, declared map[string]*SettingDecl) []error {
	var errs []error
	byID := map[string]*Step{}
	for i := range p.Steps {
		byID[p.Steps[i].ID] = &p.Steps[i]
	}
	deps := map[string][]string{}
	for i := range p.Steps {
		s := &p.Steps[i]
		at := fmt.Sprintf("%s:%d: step %q", s.File, s.Line, s.ID)
		// The reads of, uses, when, a compose's reads and by and a
		// balances write's names name steps of this plan (Step.Reads,
		// VB01_13b; a rolled snapshot's from is checked below).
		for _, r := range s.Reads() {
			if r.Kind == ReadFrom {
				continue
			}
			if r.Kind == ReadRung {
				// <step>@<rung>: a step of this plan on a rung of the
				// analysis of change; not an edge of the close's own steps.
				step, rung, _ := SplitRungRef(r.Ref)
				id, _, _ := strings.Cut(step, ".")
				switch {
				case byID[id] == nil:
					errs = append(errs, fmt.Errorf("%s: %s names %q, which is not a step of this plan", at, r.In, r.Ref))
				case !slices.Contains(RungReadNames, rung):
					errs = append(errs, fmt.Errorf("%s: %s names %q: %q is not a rung of the analysis of change (%s; the step unmarked is its closing value)", at, r.In, r.Ref, rung, strings.Join(RungReadNames, ", ")))
				}
				continue
			}
			id, _, _ := strings.Cut(r.Ref, ".")
			if r.Kind == ReadReads && id == ReservedStepID {
				continue // balances.<name>: the ledger's balance, not a step
			}
			if r.Kind == ReadAssets && byID[id] == nil {
				continue
			} // requirement at compile time
			if byID[id] == nil {
				errs = append(errs, fmt.Errorf("%s: %s names %q, which is not a step of this plan", at, r.Kind, r.Ref))
				continue
			}
			deps[s.ID] = append(deps[s.ID], id)
		}
		if s.Snapshot != nil && s.Snapshot.From != "" {
			id, _, _ := strings.Cut(s.Snapshot.From, ".")
			if t := byID[id]; t == nil || t.Kind != KindRun {
				errs = append(errs, fmt.Errorf("%s: from %q must be a run step of this plan", at, s.Snapshot.From))
			} else {
				deps[s.ID] = append(deps[s.ID], id)
			}
		}
	}
	if len(errs) > 0 {
		return errs
	}
	// A step read on a rung the ladder compiles (every rung but opening) is
	// valued on that rung with what it reads, so neither it nor anything it
	// reads may itself read a rung: a rung values its plan without the steps
	// that read the ladder (IF1b).
	for i := range p.Steps {
		s := &p.Steps[i]
		for _, ref := range s.RungReads() {
			step, rung, _ := SplitRungRef(ref)
			if rung == RungOpening {
				continue
			}
			id, _, _ := strings.Cut(step, ".")
			if via := readsARung(id, byID, deps, map[string]bool{}); via != "" {
				errs = append(errs, fmt.Errorf("%s:%d: step %q reads %q, but %s reads the analysis of change itself: a step valued on a rung reads no rung (only @opening, the prior close's value, may name such a step)", s.File, s.Line, s.ID, ref, via))
			}
		}
	}
	if len(errs) > 0 {
		return errs
	}
	const (
		unseen = iota
		open
		done
	)
	state := map[string]int{}
	var path []string
	var visit func(id string) []string
	visit = func(id string) []string {
		switch state[id] {
		case done:
			return nil
		case open:
			i := slices.Index(path, id)
			return append(slices.Clone(path[i:]), id)
		}
		state[id] = open
		path = append(path, id)
		for _, d := range deps[id] {
			if c := visit(d); c != nil {
				return c
			}
		}
		path = path[:len(path)-1]
		state[id] = done
		return nil
	}
	for i := range p.Steps {
		if c := visit(p.Steps[i].ID); c != nil {
			s := byID[c[0]]
			return []error{fmt.Errorf("%s:%d: cycle in of/uses/when: %s", s.File, s.Line, strings.Join(c, " -> "))}
		}
	}
	return nil
}
