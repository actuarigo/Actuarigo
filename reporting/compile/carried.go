package compile

// Carried groups and the node cache (VB01_7a; handoff 01 §4).
//
// A period's grouping nodes assign units stickily (projection.UnitRules.Assign)
// over the carried table, groups.csv, given as the period's input
// Files["groups"]: the prior signed period's groups.csv, or, for a first
// period, an opening groups import (formed: initial allowed). The carried
// table's hash is part of a grouping node's key, so a successor re-run
// after its prior is restated recomputes the nodes that read the prior and
// finds the rest by key (Inputs.Cache, the graph's Lookup).

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// GroupsRole is the Inputs.Files role of the carried groups.csv.
const GroupsRole = "groups"

// Cache serves a node's output stored by an earlier run, by the node's key:
// only a portable output (Portable) is ever stored there.
type Cache interface {
	Get(key store.Hash) (*Result, bool)
}

// Portable reports whether a result is all in its exported values, so a
// cache can store it and give it back: no line values (their results are
// the LCF store's, read by key through the runner), and not a "not
// computed" result (its cause may be fixed by the next run without the key
// changing: it is computed again). A solve is portable when its coupled
// lines' values are each in the LCF store on disk (linesStored: the cache
// carries their keys, storedLines reads them back); its held amounts, kept
// scenarios and an exclusion test's scenario reserves travel with it, its projections at the answer
// (SolveResult.Result, SetResult.Results and Segments) do not: no reader of
// a node's output reads them (SolveCarried). The lookup serves a solve only
// when its key holds everything it reads (unservedSolves). A result with
// balances rows or contextual notes (VB01_7b) is not portable either. Only
// explicitly marked deterministic computation notes (NotesPortable) are
// cached with their path; nor a grouping result with records left with no
// unit (NoUnit, VB01_12c: a run requirement, so it is computed again).
func Portable(r *Result) bool {
	solve := r != nil && r.Solve != nil
	return r != nil && r.Line == nil && r.Lines == nil && (!solve || linesStored(r.Solve)) && (solve || r.ScenarioScalars == nil) && r.NotComputed == "" &&
		r.Files == nil && (solve || r.Held == nil) && r.Balances == nil && (r.Notes == nil || r.NotesPortable) && r.Information == nil && r.Rolled == nil && r.NoUnit == nil && (solve || r.ScenarioReserves == nil) && r.IFRS17 == nil && r.IFRS17CSM == nil && r.Refs == nil && r.IFRS17RA == nil
}

// linesStored reports whether every coupled line's value of a solve is in
// the LCF store on disk (its Key), so the node cache can carry its key.
func linesStored(o *runner.SolveOutcome) bool {
	for _, byLine := range o.Lines {
		for _, v := range byLine {
			if v == nil || v.Key == "" {
				return false
			}
		}
	}
	return true
}

// SolveCarried are the fields of runner.SolveOutcome (and its embedded
// assets.SetResult and SolveResult) the node cache carries: every one but
// SolveDropped. TestSolveCarriedCoversOutcome holds the two lists to the
// type.
var SolveCarried = []string{"Scale", "StartMarketValue", "Iterations", "Settled", "Reason", "Notes", "Tolerance",
	"PerScenario", "ScenarioReserves", "SegmentReserves", "Binding", "Reserve", "StartValue", "Required", "Additional", "Sufficient",
	"Recovery", "Scenarios", "ReadBack", "Passes", "Reprojected", "PVBenefits", "PVGrossBenefits", "OverlayNotes", "Stored", "Lines", "LinesRun"}

// SolveDropped are the fields of runner.SolveOutcome the node cache does
// not carry: the projections at the answer, which no reader of a node's
// output reads.
var SolveDropped = []string{"Result", "Results", "Segments"}

// CachedSolve is a solve's outcome as the node cache holds it: the fields
// SolveCarried names, nothing else (TestSolveCarriedCoversOutcome).
type CachedSolve struct {
	Scale, StartMarketValue float64
	Iterations              int
	Settled                 bool
	Reason                  string
	Notes                   []string
	Tolerance               float64
	PerScenario             []float64
	ScenarioReserves        []assets.ScenarioReserve
	SegmentReserves         [][]assets.ScenarioReserve
	Binding                 assets.Binding
	Reserve, StartValue     float64
	Required, Additional    float64
	Sufficient              bool
	Recovery                *runner.EarnedRecoveryReadback
	Scenarios               []int
	ReadBack                string
	Passes, Reprojected     int
	PVBenefits              []float64
	PVGrossBenefits         []float64
	OverlayNotes            []string
	Stored                  []store.Hash
	Lines                   []map[string]store.Hash // each coupled value's key in the LCF store
	LinesRun                CachedRun
}

// CarrySolve is o as the node cache holds it; nil for none.
func CarrySolve(o *runner.SolveOutcome) *CachedSolve {
	if o == nil {
		return nil
	}
	var lines []map[string]store.Hash
	for _, byLine := range o.Lines {
		keys := map[string]store.Hash{}
		for name, v := range byLine {
			keys[name] = v.Key
		}
		lines = append(lines, keys)
	}
	r := o.LinesRun
	return &CachedSolve{Lines: lines, LinesRun: CachedRun{Sensitivity: r.Sensitivity, Interest: r.Interest, Index: r.Index, Gross: r.Gross}, Scale: o.Scale, StartMarketValue: o.StartMarketValue, Iterations: o.Iterations, Settled: o.Settled, Reason: o.Reason,
		Notes: o.Notes, Tolerance: o.Tolerance, PerScenario: o.PerScenario, ScenarioReserves: o.ScenarioReserves, SegmentReserves: o.SegmentReserves,
		Binding: o.Binding, Reserve: o.Reserve, StartValue: o.StartValue, Required: o.Required, Additional: o.Additional, Sufficient: o.Sufficient,
		Recovery: o.Recovery, Scenarios: o.Scenarios, ReadBack: o.ReadBack, Passes: o.Passes, Reprojected: o.Reprojected, PVBenefits: o.PVBenefits, PVGrossBenefits: o.PVGrossBenefits,
		OverlayNotes: o.OverlayNotes, Stored: o.Stored}
}

// Outcome is the solve the node cache held. Its coupled lines' values are
// their keys alone, to be read back from the LCF store (storedLines).
func (s *CachedSolve) Outcome() *runner.SolveOutcome {
	if s == nil {
		return nil
	}
	o := &runner.SolveOutcome{Recovery: s.Recovery, Scenarios: s.Scenarios, ReadBack: s.ReadBack, Passes: s.Passes, Reprojected: s.Reprojected,
		PVBenefits: s.PVBenefits, PVGrossBenefits: s.PVGrossBenefits, OverlayNotes: s.OverlayNotes, Stored: s.Stored}
	o.Scale, o.StartMarketValue, o.Iterations, o.Settled, o.Reason = s.Scale, s.StartMarketValue, s.Iterations, s.Settled, s.Reason
	o.Notes, o.Tolerance = s.Notes, s.Tolerance
	o.PerScenario, o.ScenarioReserves, o.SegmentReserves, o.Binding = s.PerScenario, s.ScenarioReserves, s.SegmentReserves, s.Binding
	o.Reserve, o.StartValue, o.Required, o.Additional, o.Sufficient = s.Reserve, s.StartValue, s.Required, s.Additional, s.Sufficient
	r := s.LinesRun
	o.LinesRun = runner.LineRun{Sensitivity: r.Sensitivity, Interest: r.Interest, Index: r.Index, Gross: r.Gross}
	for i, keys := range s.Lines {
		sc := 0
		if i < len(s.Scenarios) {
			sc = s.Scenarios[i]
		}
		byLine := map[string]*runner.LineValue{}
		for name, k := range keys {
			byLine[name] = &runner.LineValue{Key: k, Line: name, Scenario: sc}
		}
		o.Lines = append(o.Lines, byLine)
	}
	return o
}

// CachedRun is SolveOutcome.LinesRun as the node cache holds it.
type CachedRun struct {
	Sensitivity, Interest string
	Index                 runner.ScenarioIndex
	Gross                 bool
}

// storedLines reads r's solve's coupled lines' values back from the LCF
// store by their keys (runner.Model.StoredLineAt); false when the store no
// longer holds one: the solve then runs again.
func (c *compiler) storedLines(r *Result) bool {
	if r.Solve == nil {
		return true
	}
	for _, byLine := range r.Solve.Lines {
		for name, v := range byLine {
			run := r.Solve.LinesRun
			run.Line, run.Scenario = name, v.Scenario
			got, ok := c.model.StoredLineAt(run, v.Key)
			if !ok {
				return false
			}
			byLine[name] = got
		}
	}
	return true
}

// loadCarried reads the carried table named by Inputs.Files["groups"] (at
// most one file); none is an empty table (every unit formed in this
// period). Its hash, "none" without one, is in each grouping node's key.
func (c *compiler) loadCarried() error {
	c.carried, c.carriedHash = projection.NewUnitTable(), "none"
	files := c.in.Files[GroupsRole]
	switch len(files) {
	case 0:
		return nil
	case 1:
	default:
		return fmt.Errorf("a period carries one groups.csv, not %d", len(files))
	}
	h, err := fileHash(files[0])
	if err != nil {
		return fmt.Errorf("carried groups %s: %w", files[0], err)
	}
	fh, err := yamlx.Open(files[0])
	if err != nil {
		return err
	}
	defer fh.Close()
	t, err := projection.ReadUnits(fh)
	if err != nil {
		return fmt.Errorf("carried groups %s: %w", filepath.Base(files[0]), err)
	}
	c.carried, c.carriedHash = t, h
	return nil
}

// ifrs17RuleSets are the rule sets the IFRS 17 plans group by (their
// group steps' rules, nested plans' included), each true when it groups
// reinsurance held.
func ifrs17RuleSets(plans []*plan.Plan) map[string]bool {
	out := map[string]bool{}
	var walk func(p *plan.Plan)
	walk = func(p *plan.Plan) {
		for i := range p.Steps {
			s := &p.Steps[i]
			if s.Nested != nil && s.Nested.Loaded != nil {
				walk(s.Nested.Loaded)
			}
			d := s.Derived
			if d == nil || d.Fn != "group" {
				continue
			}
			path := d.Rules
			if path == "" {
				r, _ := d.Args["rules"].(string)
				path = yamlx.Resolve(p.Dir, r)
			}
			// Only the name and the line parts are read: every edge
			// setting is taken as blank.
			blank := func(string) (float64, bool, error) { return 0, true, nil }
			if u, err := projection.LoadUnitRulesWith(path, blank); err == nil {
				out[u.Name] = heldRules(u)
			}
		}
	}
	for _, p := range plans {
		if p.Regime == reporting.IFRS17Regime {
			walk(p)
		}
	}
	return out
}

// carryRolledStates gives each payout annuity record the roll split off a
// carried contract (projection.RolledAnnuityOrigins: a guarantee still
// paying after a death, a joint annuity's survivor) the IFRS 17 carried
// rows (rules, ifrs17RuleSets) of the contract it came from, under its own
// id: the same cohort and formed date, so it is not recognized again
// (bindNew) nor grouped anew. The contract's issued cohorts must name the
// record's issue year (the fiscal year groups.yaml labels by), so a new
// contract whose id only looks like a roll state is recognized as new. A
// record already carried, or whose origin is not, is left as it is. Rows
// added change the carried table's hash. A line whose records cannot be
// read is skipped: its own nodes say so.
func (c *compiler) carryRolledStates(rules map[string]bool) {
	if c.carried.Len() == 0 || len(rules) == 0 {
		return
	}
	type lineID struct{ line, id string }
	byOrigin := map[lineID][]projection.UnitRow{}
	for _, r := range c.carried.Rows() {
		if _, ok := rules[r.Rules]; !ok {
			continue
		}
		id, _, _ := strings.Cut(r.ID, "@") // a held membership: <id>@<treaty>
		byOrigin[lineID{r.Line, id}] = append(byOrigin[lineID{r.Line, id}], r)
	}
	if len(byOrigin) == 0 {
		return
	}
	known := c.ifrs17Known()
	// sameYear reports whether every issued cohort of rows names mp's
	// issue year, and there is one.
	sameYear := func(mp *projection.ModelPoint, ye projection.MonthDay, rows []projection.UnitRow) bool {
		if mp.IssueDate.IsZero() {
			return false
		}
		year, issued := strconv.Itoa(projection.FiscalYear(mp.IssueDate, ye)), 0
		for _, r := range rows {
			if rules[r.Rules] {
				continue
			}
			k, ok := known.Parse(r.Unit)
			if !ok || k.Held || k.IssueYear != year {
				return false
			}
			issued++
		}
		return issued > 0
	}
	var added []string
	for _, l := range c.model.Lines() {
		if l.Product != projection.ProductSPIA || l.Inforce == "" {
			continue
		}
		ye, _ := c.yearEnd(l.Name) // none: the calendar year
		_, _ = c.model.Records(l.Name, func(mp *projection.ModelPoint) error {
			for _, origin := range projection.RolledAnnuityOrigins(mp) {
				rows := byOrigin[lineID{l.Name, origin}]
				if len(rows) == 0 {
					continue
				}
				if !sameYear(mp, ye, rows) {
					return nil
				}
				for _, r := range rows {
					r.ID = mp.ID + r.ID[len(origin):]
					if _, ok := c.carried.Get(r.Rules, r.Line, r.ID); ok {
						continue
					}
					// Put refuses only an id carried in another line,
					// which the grouping then reports (AssignAs).
					if c.carried.Put(r) == nil {
						added = append(added, strings.Join([]string{r.Rules, r.Line, r.ID, r.Unit, r.Formed, r.Basis}, ","))
					}
				}
				return nil
			}
			return nil
		})
	}
	if len(added) > 0 {
		c.carriedHash = string(hashText(append([]string{c.carriedHash, "rolled states"}, added...)...))
	}
}

// period is the formed value of a unit assigned in this period: the
// valuation date, which names the period (D13).
func (c *compiler) period() string {
	return c.model.Settings().ValuationDate.Format(yamlx.DateLayout)
}

// groupKey is a grouping node's key: what its units read (the rule set,
// the scope, the period, the carried table, and per line kept everything
// Model.Records reads for it: runner.Model.RecordsKey, the line's base LCF
// key listing and the structure files). The carried table is the prior's:
// a node keyed on the prior.
func (c *compiler) groupKey(fs *fstep, rules *projection.UnitRules) (store.Hash, error) {
	parts := []string{"group", rules.Name, rules.SHA256, "scope " + fs.scope.hash(), "period " + c.period(), "carried " + c.carriedHash}
	for _, l := range c.model.Lines() {
		if !fs.scope.keepsLine(l) || l.Inforce == "" {
			continue
		}
		k, err := c.model.RecordsKey(l.Name)
		if err != nil {
			return "", err
		}
		parts = append(parts, "line "+l.Name+" "+string(k))
	}
	return hashText(parts...), nil
}

// lookup is the graph's Lookup with a cache: an LCF node's key read from
// the LCF store (runner.Model.StoredLine, never a projection), a run
// node's from its lines' stored values, any other key from the cache.
func (c *compiler) lookup(key store.Hash) (rungraph.Output, bool) {
	c.cacheMu.Lock()
	unserved := c.unservedSolves[key]
	c.cacheMu.Unlock()
	if c.gatedKeys[key] || unserved {
		return nil, false
	}
	if lr, ok := c.lcfByKey[key]; ok {
		v, ok := c.model.StoredLine(lr)
		if !ok {
			return nil, false
		}
		return &Result{Line: v, Scenarios: []int{lr.Scenario}}, true
	}
	if runs, ok := c.runByKey[key]; ok {
		out := &Result{Lines: map[string][]*runner.LineValue{}}
		for _, lr := range runs {
			v, ok := c.model.StoredLine(lr)
			if !ok {
				return nil, false
			}
			out.Lines[v.Line] = append(out.Lines[v.Line], v)
		}
		return out, true
	}
	if c.in.Cache == nil {
		return nil, false
	}
	r, ok := c.in.Cache.Get(key)
	if !ok || !c.storedLines(r) || !Portable(r) {
		return nil, false
	}
	return r, true
}

// lateLookup is the graph's LateLookup: a node a unit's expansion added,
// looked up when it is ready (its gate decided), served from the cache only
// when its key is servable (servable).
func (c *compiler) lateLookup(key store.Hash) (rungraph.Output, bool) {
	c.cacheMu.Lock()
	ok := c.servableKeys[key]
	c.cacheMu.Unlock()
	if !ok || c.in.Cache == nil {
		return nil, false
	}
	r, ok := c.in.Cache.Get(key)
	if !ok || !c.storedLines(r) || !Portable(r) {
		return nil, false
	}
	return r, true
}

// servable lets the LateLookup serve key, a unit's node's whose key holds
// everything it reads.
func (c *compiler) servable(key store.Hash) {
	if key == "" {
		return
	}
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	if c.servableKeys == nil {
		c.servableKeys = map[store.Hash]bool{}
	}
	c.servableKeys[key] = true
}

// ungated marks the keys of the nodes behind a dynamic gate, which the
// Lookup never serves: a node reading a gate node (fs.gate), and every node
// reading one of those, whatever its kind (a run collector, a grouping
// node). The executor serves a stored output whatever its dependencies do,
// so a cached node behind a closed gate would come back cached, not "not
// needed", and its readers would read it.
func (c *compiler) ungated() {
	behind := map[string]bool{}
	for _, gate := range c.memberGates {
		behind[gate] = true
	}
	for _, fs := range c.steps {
		if fs.gate != "" {
			behind[fs.gate] = true
		}
	}
	nodes := c.g.Nodes()
	alias := c.g.Aliases()
	for _, n := range nodes {
		for i, d := range n.Deps {
			if to, ok := alias[d]; ok {
				n.Deps[i] = to
			}
		}
	}
	for grew := len(behind) > 0; grew; {
		grew = false
		for _, n := range nodes {
			if behind[n.ID] {
				continue
			}
			for _, d := range n.Deps {
				if behind[d] {
					behind[n.ID], grew = true, true
					break
				}
			}
		}
	}
	c.gatedKeys = map[store.Hash]bool{}
	for _, n := range nodes {
		if n.Key != "" && behind[n.ID] {
			c.gatedKeys[n.Key] = true
		}
	}
}

// readKeys are the parts of a node's key (a solve's, a per-record
// reserve's) for the nodes it reads that its key does not already hold, as
// the derived nodes' (their sources' keys in theirs): a solve's stated
// amount's step, its floor's, the NPR the collar's upper end reads. Deps already held are those in free (its lines' LCF nodes,
// whose runs' keys are in its key, and which a unit's expansion has not
// added to the graph yet; its holes; its scenario set's nodes; its gates,
// in its key by name or never served: gatedKeys) and those whose key is
// one of keyed (its held holdings'). complete is false when a dependency
// has no key: the solve is then never served from the cache (unserved).
func (c *compiler) readKeys(deps, keyed []string, free ...[]string) (parts []string, complete bool) {
	in := map[string]bool{}
	for _, k := range keyed {
		if k != "" {
			in[k] = true
		}
	}
	complete = true
	for _, d := range deps {
		if slices.ContainsFunc(free, func(ids []string) bool { return slices.Contains(ids, d) }) {
			continue
		}
		k := c.nodeKey(d)
		switch {
		case k == "":
			complete = false
		case !in[k]:
			in[k] = true
			parts = append(parts, "read "+k)
		}
	}
	return parts, complete
}

// unserved leaves a static solve's key out of the lookup (unservedSolves).
func (c *compiler) unserved(key store.Hash) {
	if key == "" {
		return
	}
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	if c.unservedSolves == nil {
		c.unservedSolves = map[store.Hash]bool{}
	}
	c.unservedSolves[key] = true
}

// keyedSolve records what the cache may do with a solve node's key: a
// static node's is looked up unless it is incomplete (unserved), a unit's
// (an expansion's, built) only when it is complete (servable).
func (c *compiler) keyedSolve(key store.Hash, complete bool) {
	switch {
	case c.built && complete:
		c.servable(key)
	case !c.built && !complete:
		c.unserved(key)
	}
}

// heldKeys are the held holdings' node keys among a solve key's parts
// (assetsHead's "assets <key>").
func heldKeys(parts []string) []string {
	var out []string
	for _, p := range parts {
		if k, ok := strings.CutPrefix(p, "assets "); ok {
			out = append(out, k)
		}
	}
	return out
}
