package compile

// Steps that read the analysis of change (IF1b). A plan with ladder:
// in_close names <step>@<rung> in an of:, a when or a function argument:
// the value of <step> on that rung, at the reading step's member, or on
// opening the prior close's. In a close (Inputs.Deferred), the compiler
// leaves those steps, and every step that reads them, out of the first
// compile (Deferred); the analysis of change compiles its rungs into the
// same graph and then finishes them (Deferred.Finish), each read the rung's
// node, keyed on its key. With no ladder, the period finishes them itself
// with every rung read absent. A function is handed an absent read only
// when it declares it takes one (plan.FuncSpec.TakesAbsent, a registered
// ReadsFunction); any other step reading one is a requirement naming it.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// RungSource is a basis's analysis of change as the deferred steps read
// it: the compiled rungs' node prefixes by rung name (a rung's node for a
// node ID of the close is the prefix and the ID), and the prior close the
// opening reads, its results folder and its SIGNED hash.
type RungSource struct {
	Prefixes     map[string]string
	PriorResults string
	PriorSigned  string
}

// Deferred holds a close's steps that read the analysis of change until its
// rungs are in the graph (Inputs.Deferred). The zero value is ready; the
// compiler fills it.
type Deferred struct {
	c     *compiler
	steps []*fstep
	done  bool
	nodes []string
}

// Steps are the deferred steps' flattened ids, in build order.
func (d *Deferred) Steps() []string {
	var out []string
	for _, fs := range d.steps {
		out = append(out, fs.id)
	}
	return out
}

// Done reports whether Finish has run.
func (d *Deferred) Done() bool { return d.done }

// Nodes are the node IDs Finish added to the graph (the close's own nodes,
// beside the ones the first compile added).
func (d *Deferred) Nodes() []string { return slices.Clone(d.nodes) }

// Finish compiles the deferred steps into the graph, their rung reads
// resolved on rungs (by basis; a basis absent, or nil, has no ladder: every
// rung read is absent). It returns the close's requirements, the first
// compile's and the deferred steps' together, which replace the ones the
// first compile returned. It runs once.
func (d *Deferred) Finish(rungs map[string]RungSource) (Requirements, error) {
	if d.done {
		return Requirements{}, errors.New("compile: the deferred steps are finished already")
	}
	d.done = true
	c := d.c
	if c == nil {
		return Requirements{}, nil
	}
	if len(d.steps) == 0 {
		return c.req, nil // nothing deferred: the first compile's, untouched
	}
	had := map[string]bool{}
	for _, n := range c.g.Nodes() {
		had[n.ID] = true
	}
	c.rungs = rungs
	c.built = false // the deferred steps are static nodes, as the first compile's
	for _, fs := range d.steps {
		if err := c.build(fs); err != nil {
			return c.req, err
		}
	}
	c.built = true
	if err := c.orderUnitReads(rungs); err != nil {
		return c.req, err
	}
	if c.in.Cache != nil {
		c.ungated()
	}
	c.dropRefused()
	for i := range c.req.Inputs {
		c.req.Inputs[i].Nodes = dedup(c.req.Inputs[i].Nodes)
	}
	for i := range c.req.Missing {
		c.req.Missing[i].Nodes = dedup(c.req.Missing[i].Nodes)
	}
	for _, n := range c.g.Nodes() {
		if !had[n.ID] {
			d.nodes = append(d.nodes, n.ID)
		}
	}
	return c.req, nil
}

// readsRungs reports whether the step reads a rung itself.
func readsRungs(fs *fstep) bool { return len(fs.s.RungReads()) > 0 }

// markDeferred chooses the steps a close defers (Inputs.Deferred): those
// of a plan with ladder: in_close that read a rung, and every step that
// reads one of them (any read kind, a nested plan's result and an
// enclosing plan step's gate among them), in build order.
func (c *compiler) markDeferred() {
	deferred := map[*fstep]bool{}
	for _, fs := range c.steps {
		if fs.b.plan.Ladder == plan.LadderInClose && readsRungs(fs) {
			deferred[fs] = true
		}
	}
	for grew := len(deferred) > 0; grew; {
		grew = false
		for _, fs := range c.steps {
			if deferred[fs] {
				continue
			}
			reads := slices.ContainsFunc(fs.outer, func(o *fstep) bool { return deferred[o] })
			for _, r := range fs.s.Reads() {
				if r.Kind == plan.ReadRung || r.Kind == plan.ReadFrom {
					continue
				}
				if t, _ := c.refStep(fs, r.Ref); t != nil && deferred[t] {
					reads = true
				}
			}
			if reads {
				deferred[fs], grew = true, true
			}
		}
	}
	c.deferred = deferred
	for _, fs := range c.steps {
		if deferred[fs] {
			c.in.Deferred.steps = append(c.in.Deferred.steps, fs)
		}
	}
	c.in.Deferred.c = c
}

// rungRead resolves fs's member m's read ref (<step>@<rung>) in the unit
// unit ("" for none): the rung's nodes it reads; absent says why it has no
// value (no ladder, no such member on the rung, nothing in the prior's
// results); missing is a requirement (the ladder has no such rung).
func (c *compiler) rungRead(fs *fstep, m, ref, unit string) (ids []string, absent, missing string) {
	step, rung, _ := plan.SplitRungRef(ref)
	src, ok := c.rungs[fs.b.name]
	if !ok {
		return nil, "there is no analysis of change in this close (a first close, or a prior not signed on its current close)", ""
	}
	prefix := ""
	if rung != plan.RungOpening {
		if prefix, ok = src.Prefixes[rung]; !ok {
			return nil, "", fmt.Sprintf("step %s reads %s, but this basis's analysis of change has no %s rung (its economic change is one step or two)", fs.id, ref, rung)
		}
	}
	t, part := c.refStep(fs, step)
	if t == nil || t.dropped {
		return nil, fmt.Sprintf("%s is not valued in this close", step), ""
	}
	if rung == plan.RungOpening && t.s.Snapshot != nil && t.s.Snapshot.Source == ActualsRole {
		// The prior close's actuals are its own period's: no rung before
		// experience_liability reads actuals, the opening rung included (IF1c).
		return nil, fmt.Sprintf("%s has no value on the opening rung (a close's actuals are read from the experience_liability rung on)", step), ""
	}
	var closing []string
	switch {
	case t.unit != "" && unit != "" && t.unit == fs.unit && t.b == fs.b && t.ns == fs.ns:
		closing = []string{nodeID(t, "unit="+unit)}
		switch {
		case unitCSMPart(t, part):
			closing[0] = csmPartNode(closing[0], part) // <csm step>.<part>
		case part != "" && unitPart(t, part):
			closing[0] += "/" + part // <step>.<part>: the unit's part node
		}
	case t.unit != "":
		return nil, "", fmt.Sprintf("step %s reads %s: a step per unit is read on a rung by a step per unit of the same rule set only", fs.id, ref)
	case rung == plan.RungOpening && !t.built:
		// A step not built yet (the reading step itself, or a deferred step
		// after it): the prior close's node of the same member.
		closing = []string{nodeID(t, m)}
	default:
		closing = c.memberIDs(t, m, part)
	}
	for _, id := range closing {
		var rid string
		if rung == plan.RungOpening {
			rid = c.openingNode(fs.b.name, src, id)
		} else if c.inGraph(prefix+id) && !c.holdsNoValue(prefix+id) {
			rid = prefix + id
		}
		if rid != "" {
			ids = append(ids, rid)
		}
	}
	if len(ids) == 0 {
		where := "on the " + rung + " rung"
		if rung == plan.RungOpening {
			where = "in the prior close's results"
		}
		member := ""
		if m != "" {
			member = " for " + m
		}
		if unit != "" {
			member = " for unit " + unit
		}
		return nil, fmt.Sprintf("%s has no value%s %s", step, member, where), ""
	}
	return ids, "", ""
}

// holdsNoValue reports whether the node id (or the node it is an alias of)
// holds no value by construction: an actuals step's with no actuals file
// (NoActualsKey, IF1c), whose read on a rung is absent.
func (c *compiler) holdsNoValue(id string) bool {
	if to, ok := c.g.Aliases()[id]; ok {
		id = to
	}
	return slices.ContainsFunc(c.g.Nodes(), func(n rungraph.Node) bool { return n.ID == id && n.Key == NoActualsKey })
}

// inGraph reports whether id is a node of the graph or an alias of one.
func (c *compiler) inGraph(id string) bool {
	if _, ok := c.g.Aliases()[id]; ok {
		return true
	}
	return slices.ContainsFunc(c.g.Nodes(), func(n rungraph.Node) bool { return n.ID == id })
}

// openingNode is the node holding the prior close's output of the close's
// node id (aoc/<basis>/opening/<id>, keyed on the prior node's key), ""
// when the prior's results have no value of it.
func (c *compiler) openingNode(basis string, src RungSource, id string) string {
	nid := c.prefix + "aoc/" + basis + "/" + plan.RungOpening + "/" + id
	if c.inGraph(nid) {
		return nid
	}
	o, err := rungraph.ReadScalars(src.PriorResults, id)
	if err != nil || o.NotComputed != "" || len(o.Scalars) == 0 && !o.SuccessfulNoScalar || o.Key == NoActualsKey {
		return "" // not in the prior's results, or no value there (not needed, pruned)
	}
	res := &Result{Path: o.Path, PathMonths: o.PathMonths, MonthlyPath: o.MonthlyPath, PathNotComputed: o.PathNotComputed}
	for _, s := range o.Scalars {
		res.Scalars = append(res.Scalars, runner.Scalar{Name: s.Name, Level: levelOf(s.Level), Owner: s.Owner, Value: s.Value, Scenario: s.Scenario, Provenance: s.Provenance})
	}
	if _, err := os.Stat(filepath.Join(src.PriorResults, rungraph.FileName(id), "path.csv")); err == nil {
		ev, err := rungraph.ReadPathEvidence(src.PriorResults, id)
		if err != nil {
			return ""
		}
		res.Path, res.PathMonths = ev.Values, ev.Months
	}
	who := string(o.Key)
	if who == "" {
		who = src.PriorSigned + " " + id
	}
	if _, err := c.g.Add(rungraph.Node{ID: nid, Key: hashText("the prior close's output", who), Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		return res, nil
	}}); err != nil {
		return ""
	}
	return nid
}

// levelOf is a scalar's level from its word (runner.Level.String).
func levelOf(word string) runner.Level {
	for _, l := range []runner.Level{runner.LevelRecord, runner.LevelLine, runner.LevelBlock, runner.LevelEntity, runner.LevelConsolidation} {
		if l.String() == word {
			return l
		}
	}
	return runner.LevelEntity
}

// checkRungReads makes fs's static decisions about its rung reads for its
// member m before its nodes are built: a rung the ladder does not have is
// a requirement for the step; an absent read is a requirement naming it
// unless fs's function takes absent reads, and the member's node is then
// not computed (its id; "" when the member is built as usual).
func (c *compiler) checkRungReads(fs *fstep, m string) (string, error) {
	if !readsRungs(fs) || fs.missing != "" {
		return "", nil
	}
	if fs.b.plan.Ladder != plan.LadderInClose {
		return "", nil // named by keyChecks
	}
	why, missing := c.absentReads(fs, m, "")
	if missing != "" {
		c.requireInput(fs, missing)
		return "", nil
	}
	if why == "" {
		return "", nil
	}
	id := nodeID(fs, m)
	c.req.Inputs = append(c.req.Inputs, MissingInput{Basis: fs.b.name, What: why + " (" + fs.id + ")", Nodes: []string{id}})
	return c.emitStatic(missingNode(id, why))
}

// absentReads is why fs's member m (in the unit unit, "" for none) is not
// computed for its rung reads: an absent read its function takes no
// absent read for (the reads named), or missing, a read the ladder cannot
// resolve. Both "" when the member is built as usual.
func (c *compiler) absentReads(fs *fstep, m, unit string) (why, missing string) {
	var absent []string
	for _, ref := range fs.s.RungReads() {
		_, a, miss := c.rungRead(fs, m, ref, unit)
		if miss != "" {
			return "", miss
		}
		if a != "" {
			absent = append(absent, ref+": "+a)
		}
	}
	if len(absent) == 0 || takesAbsent(fs) {
		return "", ""
	}
	return fmt.Sprintf("step %s reads %s, and %s takes no read without a value", fs.id, strings.Join(absent, "; "), functionOf(fs)), ""
}

// unitRungReads decides a per-unit step's rung reads for the unit u when
// its rule set expands (a unit's members exist only then): a read the
// ladder cannot resolve, or an absent read its function takes no absent
// read for, is the unit's node not computed, saying which read and why
// (the close's open items name it: RunNotComputed). done reports that the
// node was emitted so.
func (c *compiler) unitRungReads(fs *fstep, u string, emit emitter) (done bool, err error) {
	if !readsRungs(fs) || fs.missing != "" || fs.b.plan.Ladder != plan.LadderInClose {
		return false, nil
	}
	m := "unit=" + u
	why, missing := c.absentReads(fs, m, u)
	if missing != "" {
		why = missing
	}
	if why == "" {
		return false, nil
	}
	_, err = emit(missingNode(nodeID(fs, m), "not computed: "+why))
	return true, err
}

// foldUnitKeys keys each node of one unit expansion in a plan with ladder:
// in_close on the keys of the nodes of the same expansion it reads (in
// order; nodes emitted before their readers): a unit's derived node is
// then keyed on its own unit's run, so the same unit on two rungs shares
// a node only where its inputs are the same. A read of an unkeyed node of
// the expansion leaves the reader unkeyed (computed each time).
func foldUnitKeys(nodes []rungraph.Node) {
	keys := map[string]store.Hash{}
	for i := range nodes {
		n := &nodes[i]
		var in []string
		unkeyed := false
		for _, d := range n.Deps {
			k, ok := keys[d]
			if !ok {
				continue
			}
			unkeyed = unkeyed || k == ""
			in = append(in, string(k))
		}
		if n.Key != "" && len(in) > 0 {
			if unkeyed {
				n.Key = ""
			} else {
				n.Key = hashText(append([]string{"unit reads", string(n.Key)}, in...)...)
			}
		}
		keys[n.ID] = n.Key
	}
}

// orderUnitReads makes each rule set's expander whose deferred steps read
// a rung wait for that rung's expander of the same rule set, so a unit's
// rung node is in the graph (keyed) when its reader is added, and a unit
// is absent on a rung only when the rung has no such unit.
func (c *compiler) orderUnitReads(rungs map[string]RungSource) error {
	feed := map[string][]string{}
	for _, fs := range c.in.Deferred.steps {
		if fs.unit == "" || fs.missing != "" {
			continue
		}
		e := c.expanders[expanderKey(fs)]
		src, ok := rungs[fs.b.name]
		if e == nil || !ok {
			continue
		}
		for _, ref := range fs.s.RungReads() {
			step, rung, _ := plan.SplitRungRef(ref)
			t, _ := c.refStep(fs, step)
			prefix, ok := src.Prefixes[rung]
			if t == nil || t.unit != fs.unit || !ok {
				continue
			}
			if id := prefix + e.id; c.inGraph(id) && !slices.Contains(feed[e.id], id) {
				feed[e.id] = append(feed[e.id], id)
			}
		}
	}
	if len(feed) == 0 {
		return nil
	}
	_, err := c.g.Expand(rungraph.Expansion{Feed: feed})
	return err
}

// functionOf names fs's function for a message.
func functionOf(fs *fstep) string {
	switch {
	case fs.s.Compose != nil:
		return "the function " + fs.s.Compose.Fn
	case fs.s.Derived != nil:
		return "the function " + fs.s.Derived.Fn
	}
	return "a " + fs.s.Kind + " step"
}

// Read is one read a ReadsFunction is handed, in the step's of: order: the
// read as written, why it has no value ("" when it has one), and its
// results' scalars summed (Value) and together (Result).
type Read struct {
	Ref    string
	Absent string
	Value  float64
	Result *Result
}

// ReadsFunction is a compose function over its step's reads one by one,
// each of which may be a read on a rung with no value (Spec.TakesAbsent):
// Run is handed them in the step's of: order, with the step's args, and
// returns the member's value. Say, when set, is handed the same and
// returns the close's information lines for the member (none: nil).
type ReadsFunction struct {
	Spec plan.FuncSpec
	Run  func(reads []Read, args map[string]any) (float64, error)
	Say  func(reads []Read, args map[string]any) []string
}

// builtinReadsFunctions are the reads functions the engine ships, beside
// those registered (RegisterReadsFunction): IFRS 17's split of a supplied
// risk adjustment amount's change (ifrs17_ra_split.go) and its CSM
// (ifrs17_csm.go, valued by its own node).
var builtinReadsFunctions = []ReadsFunction{ifrs17RASplitFunction, ifrs17CSMFunction}

var (
	readsFunctionsMu sync.Mutex
	readsFunctions   = map[string]ReadsFunction{}
)

// RegisterReadsFunction adds a compose function over its step's reads one
// by one beside the built-ins (Register declares it in every registry it
// fills from then on). It is called explicitly, never from init(); undo
// removes it.
func RegisterReadsFunction(f ReadsFunction) (undo func(), err error) {
	if f.Spec.Name == "" || f.Run == nil {
		return nil, errors.New("compile: a reads function needs a name and a Run")
	}
	f.Spec.Use = plan.UseCompose
	readsFunctionsMu.Lock()
	defer readsFunctionsMu.Unlock()
	_, builtin := builtinReadsFunction(f.Spec.Name)
	if _, dup := readsFunctions[f.Spec.Name]; dup || builtin || slices.Contains(runner.ComposeFunctions, f.Spec.Name) {
		return nil, fmt.Errorf("compile: function %q is already registered", f.Spec.Name)
	}
	readsFunctions[f.Spec.Name] = f
	return func() {
		readsFunctionsMu.Lock()
		defer readsFunctionsMu.Unlock()
		delete(readsFunctions, f.Spec.Name)
	}, nil
}

// readsFunction is a built-in or registered reads function by name.
func readsFunction(name string) (ReadsFunction, bool) {
	if f, ok := builtinReadsFunction(name); ok {
		return f, true
	}
	readsFunctionsMu.Lock()
	defer readsFunctionsMu.Unlock()
	f, ok := readsFunctions[name]
	return f, ok
}

// builtinReadsFunction is a built-in reads function by name.
func builtinReadsFunction(name string) (ReadsFunction, bool) {
	for _, f := range builtinReadsFunctions {
		if f.Spec.Name == name {
			f.Spec.Use = plan.UseCompose
			return f, true
		}
	}
	return ReadsFunction{}, false
}

// registeredReadsFunctions are the reads functions' specs (built-in and
// registered), for Register.
func registeredReadsFunctions() []plan.FuncSpec {
	readsFunctionsMu.Lock()
	defer readsFunctionsMu.Unlock()
	var out []plan.FuncSpec
	for _, f := range builtinReadsFunctions {
		f.Spec.Use = plan.UseCompose
		out = append(out, f.Spec)
	}
	for _, f := range readsFunctions {
		out = append(out, f.Spec)
	}
	slices.SortFunc(out, func(a, b plan.FuncSpec) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// takesAbsent reports whether fs's function is handed absent reads.
func takesAbsent(fs *fstep) bool {
	if fs.s.Compose == nil {
		return false
	}
	f, ok := readsFunction(fs.s.Compose.Fn)
	return ok && f.Spec.TakesAbsent
}

// readPart is one of a reads function's reads, resolved.
type readPart struct {
	ref    string
	ids    []string
	absent string
}

// readParts are fs's member m's of: reads in order, each resolved.
func (c *compiler) readParts(fs *fstep, m, unit string) []readPart {
	var parts []readPart
	for _, ref := range fs.s.Of {
		p := readPart{ref: ref}
		if _, _, ok := plan.SplitRungRef(ref); ok {
			p.ids, p.absent, _ = c.rungRead(fs, m, ref, unit)
		} else {
			p.ids, _ = c.depsOne(fs, m, ref, unit)
		}
		parts = append(parts, p)
	}
	return parts
}

// readsFunctionNode is a compose step's node over a reads function: each
// read's results handed to it in order, an absent read marked absent.
func (c *compiler) readsFunctionNode(fs *fstep, m, unit string, f ReadsFunction, emit emitter) (string, error) {
	id := nodeID(fs, m)
	level, owner := c.composeLevelOwner(fs, m)
	parts := c.readParts(fs, m, unit)
	args := fs.s.Compose.Args
	return emit(rungraph.Node{ID: id, Key: c.readsKey(fs, m, parts), Deps: c.deps(fs, m, unit), Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		reads := make([]Read, len(parts))
		for i, p := range parts {
			reads[i] = Read{Ref: p.ref, Absent: p.absent}
			if p.absent != "" {
				continue
			}
			r := collect(in, p.ids)
			if r.NotComputed != "" {
				return r, nil
			}
			reads[i].Result = r
			for _, s := range r.Scalars {
				reads[i].Value += s.Value
			}
		}
		v, err := f.Run(reads, args)
		if err != nil {
			return &Result{NotComputed: "not computed: " + err.Error()}, nil
		}
		out := &Result{Scalars: []runner.Scalar{{Name: fs.id, Level: level, Owner: owner, Value: v}}}
		if f.Say != nil {
			out.Information = f.Say(reads, args)
		}
		return out, nil
	}})
}

// rungKeyed keys the member's node of a step that reads a rung on what it
// reads, positionally (readsKey), when the node builder gave it no key:
// a re-run with nothing changed finds it, and a change to one rung re-runs
// only what reads that rung.
func (c *compiler) rungKeyed(fs *fstep, m, unit string, emit emitter) emitter {
	if !readsRungs(fs) || fs.s.Kind != plan.KindCompose {
		return emit
	}
	if emit == nil {
		emit = c.emitStatic
	}
	return func(n rungraph.Node) (string, error) {
		if n.ID == nodeID(fs, m) && n.Key == "" && fs.missing == "" {
			n.Key = c.readsKey(fs, m, c.readParts(fs, m, unit))
		}
		return emit(n)
	}
}

// readsKey is the key of fs's member m over its reads: the step, its
// settings and each read in order, by its nodes' keys (a node with no key
// by its own reads', recursively) or as absent; never deduplicated, so two
// reads of one node and reads of two nodes differ.
func (c *compiler) readsKey(fs *fstep, m string, parts []readPart) store.Hash {
	body, err := semanticMemberStep(fs)
	if err != nil {
		return ""
	}
	used := map[string]any{}
	for _, k := range fs.s.SettingReads() {
		used[k] = fs.settings[k]
	}
	settings, _ := json.Marshal(used)
	nodes := map[string]rungraph.Node{}
	for _, n := range c.g.Nodes() {
		nodes[n.ID] = n
	}
	aliases := c.g.Aliases()
	memo := map[string]string{}
	var keyOf func(id string, depth int) string
	keyOf = func(id string, depth int) string {
		if to, ok := aliases[id]; ok {
			id = to
		}
		if k, ok := memo[id]; ok {
			return k
		}
		n, ok := nodes[id]
		switch {
		case !ok:
			memo[id] = "node " + strings.TrimPrefix(id, fs.b.prefix)
		case n.Key != "":
			memo[id] = string(n.Key)
		case depth > 64:
			memo[id] = "deep " + id
		default:
			sub := []string{"unkeyed " + strings.TrimPrefix(id, fs.b.prefix)}
			for _, d := range n.Deps {
				sub = append(sub, keyOf(d, depth+1))
			}
			memo[id] = string(hashText(sub...))
		}
		return memo[id]
	}
	key := []string{"reads", strings.TrimPrefix(nodeID(fs, m), fs.b.prefix), string(body), string(settings), fs.gateText()}
	for _, p := range parts {
		key = append(key, "read "+p.ref)
		if p.absent != "" {
			key = append(key, "absent")
			continue
		}
		for _, id := range p.ids {
			key = append(key, keyOf(id, 0))
		}
	}
	return hashText(key...)
}
