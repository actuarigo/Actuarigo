package rungraph

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Budget bounds the nodes running at once: the sum of their Bytes, the sum
// of their Workers and their count. A zero field is its default.
type Budget struct {
	// Bytes defaults to yamlx.MaxInFlightBytes; a caller whose graph runs
	// projections passes projection.InFlightLimit(), test override
	// included (this package does not import the engine; the period run's
	// graphBudget, reporting/period/run.go).
	Bytes int64
	// Workers defaults to runtime.NumCPU().
	Workers int
	// Nodes defaults to Workers (each running node takes at least one).
	Nodes int
}

// withDefaults fills the zero fields and checks the budget against the
// limits (internal/yamlx/limits.go).
func (b Budget) withDefaults() (Budget, error) {
	if b.Bytes == 0 {
		b.Bytes = yamlx.MaxInFlightBytes
	}
	if b.Workers == 0 {
		b.Workers = min(runtime.NumCPU(), yamlx.MaxWorkers)
	}
	if b.Nodes == 0 {
		b.Nodes = b.Workers
	}
	switch {
	case b.Bytes < 0 || b.Workers < 0 || b.Nodes < 0:
		return b, fmt.Errorf("budget %+v: a field must not be negative", b)
	case b.Bytes > yamlx.MaxInFlightBytes:
		return b, yamlx.OverLimit("budget bytes", b.Bytes, yamlx.MaxInFlightBytes, "the graph runs inside the in-flight memory limit")
	case b.Workers > yamlx.MaxWorkers:
		return b, yamlx.OverLimit("budget workers", b.Workers, yamlx.MaxWorkers, "the graph runs at most as many workers as a run")
	case b.Nodes > yamlx.MaxWorkers:
		return b, yamlx.OverLimit("budget nodes", b.Nodes, yamlx.MaxWorkers, "each running node takes at least one worker")
	}
	return b, nil
}

// Logger receives the graph's run log, one line per event (*log.Logger
// will do). nil logs nothing.
type Logger interface {
	Printf(format string, args ...any)
}

// State is how a node ended.
type State string

const (
	Done    State = "done"
	Failed  State = "failed"
	Skipped State = "skipped"
	Cached  State = "cached"
	// NotNeeded is a node a closed gate turned off (VB01_5a: VM-20's SR
	// when the SET passes): it does not run, and its dependants run
	// without it (their input for it is a NotNeededOutput).
	NotNeeded State = "not needed"
	// Pruned is a node only cached nodes depend on (VB01_13a): a cached
	// node's dependencies need not run, so it does not run and has no
	// output. A node an expansion later links to runs after all.
	Pruned State = "pruned"
)

// prunedReason is a pruned node's Error.
const prunedReason = "not run: only cached nodes depend on it"

// Gate is a gate node's output: a dynamic when, decided at run time. A
// closed gate (Open false) marks the gate's dependants not needed, with
// the reason ("gate: set_ok is true"). A gate that cannot decide (a value
// it reads is not computed) sets Undecided: its dependants do not run, and
// each finishes done with Undecided as its output (the caller's "not
// computed" value, carrying the gate's reason), which their own readers
// read (VB01_13b).
type Gate struct {
	Open      bool
	Reason    string
	Undecided Output
}

// NotNeededOutput is a not-needed node's output, as its dependants receive
// it.
type NotNeededOutput struct{ Reason string }

// Expansion is an expander node's output: its own Output, the nodes it adds
// to the graph when it is done (a dynamic fan-out: one node per reporting
// unit), and Feed, new dependencies of nodes already in the graph (an
// aggregate over the units), which must not have started. Only expander
// nodes return one; Graph.Expand adds it.
type Expansion struct {
	Output Output
	Nodes  []Node
	Feed   map[string][]string
}

// NodeReport is one node's line of the report.
type NodeReport struct {
	ID       string
	Key      store.Hash
	Aliases  []string // the IDs deduplicated into this node, sorted
	State    State
	Start    time.Time // zero for cached and skipped nodes
	End      time.Time
	Bytes    int64
	Workers  int
	Alone    bool   // over the budget on its own, so it ran with no other node
	Error    string // failed: the error or panic; skipped: why
	output   Output
	finished bool
	notRun   bool // done without running: an undecided gate's dependant
}

// Report is how each node ended, in ID order.
type Report struct {
	Nodes        []NodeReport
	aliases      map[string]string
	index        map[string]int
	dependencies map[string][]string // immutable final graph edges, including expansions
}

// Node is the line of the node an ID names (an alias names its node).
func (r *Report) Node(id string) (NodeReport, bool) {
	if to, ok := r.aliases[id]; ok {
		id = to
	}
	i, ok := r.index[id]
	if !ok {
		return NodeReport{}, false
	}
	return r.Nodes[i], true
}

// Dependencies returns a private copy of a node's final direct dependencies.
// Aliases resolve exactly as Node and Output do. It is report metadata only.
func (r *Report) Dependencies(id string) []string {
	if to, ok := r.aliases[id]; ok {
		id = to
	}
	return slices.Clone(r.dependencies[id])
}

// Output is the output of the node an ID names, if it was done or cached.
func (r *Report) Output(id string) (Output, bool) {
	n, ok := r.Node(id)
	if !ok || (n.State != Done && n.State != Cached) {
		return nil, false
	}
	return n.output, true
}

// result is a node's run, sent back to Execute by its goroutine.
type result struct {
	i          int
	out        Output
	err        error
	start, end time.Time
}

type execution struct {
	g        *Graph
	b        Budget
	log      Logger
	observer ProgressObserver
	now      func() time.Time
	nodes    []*Node
	deps     [][]int // resolved, distinct
	needs    [][]int // dependants, distinct
	waiting  []int   // dependencies not yet done or cached
	// late marks the nodes an expansion added under a key, not yet looked
	// up: each is looked up once, when it is ready (serveLate).
	late    []bool
	rep     *Report
	ready   []int // node indexes in ID order (indexes are in ID order)
	results chan result

	running, runWorkers int
	runBytes            int64
	aloneRunning        bool
}

// Execute runs the graph's nodes in dependency order. A node is ready when
// its dependencies are done or cached; ready nodes start in ID order while
// the running nodes stay inside the budget. A node over the budget on its
// own runs alone. A node's error or panic fails it, and its dependants are
// skipped; other branches run on. A canceled context stops ready nodes from
// starting and reaches the running ones through their Run's ctx; Execute
// then returns the report and the context's error. Its only other error is a
// budget over the limits, before anything runs.
func (g *Graph) Execute(ctx context.Context, b Budget, log Logger) (*Report, error) {
	b, err := b.withDefaults()
	if err != nil {
		return nil, err
	}
	e := g.prepare(b, log)
	report, err := e.run(ctx)
	g.mu.Lock()
	defer g.mu.Unlock()
	renames := g.canonicalize()
	report.rename(renames)
	for _, id := range renames {
		if i, ok := report.index[id]; ok {
			report.Nodes[i].Bytes, report.Nodes[i].Workers = g.nodes[id].Bytes, workers(g.nodes[id])
		}
	}
	report.dependencies = make(map[string][]string, len(g.nodes))
	for id, node := range g.nodes {
		for _, dep := range node.Deps {
			report.dependencies[id] = append(report.dependencies[id], g.resolve(dep))
		}
	}
	return report, err
}

func (g *Graph) prepare(b Budget, log Logger) *execution {
	g.mu.Lock()
	g.regated = nil // the execution reads every node's gates as they are now
	ids := make([]string, 0, len(g.nodes))
	for id := range g.nodes {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	index := make(map[string]int, len(ids))
	for i, id := range ids {
		index[id] = i
	}
	e := &execution{
		g: g, b: b, log: log, now: time.Now,
		nodes:   make([]*Node, len(ids)),
		deps:    make([][]int, len(ids)),
		needs:   make([][]int, len(ids)),
		waiting: make([]int, len(ids)),
		late:    make([]bool, len(ids)),
		rep: &Report{
			Nodes:   make([]NodeReport, len(ids)),
			aliases: make(map[string]string, len(g.aliases)),
			index:   index,
		},
		results: make(chan result, len(ids)),
	}
	e.observer, _ = log.(ProgressObserver)
	if g.clock != nil {
		e.now = g.clock
	}
	for alias, to := range g.aliases {
		e.rep.aliases[alias] = to
	}
	var missing [][]string
	for i, id := range ids {
		n := g.nodes[id]
		e.nodes[i] = n
		e.rep.Nodes[i] = NodeReport{ID: id, Key: n.Key, Bytes: n.Bytes, Workers: workers(n)}
		var miss []string
		for _, d := range n.edges() {
			j, ok := index[g.resolve(d)]
			if !ok {
				miss = append(miss, d)
				continue
			}
			if !slices.Contains(e.deps[i], j) {
				e.deps[i] = append(e.deps[i], j)
				e.needs[j] = append(e.needs[j], i)
			}
		}
		e.waiting[i] = len(e.deps[i])
		missing = append(missing, miss)
	}
	for alias, to := range g.aliases {
		i := index[to]
		e.rep.Nodes[i].Aliases = append(e.rep.Nodes[i].Aliases, alias)
	}
	g.mu.Unlock()
	for i := range e.rep.Nodes {
		slices.Sort(e.rep.Nodes[i].Aliases)
	}
	for i := range e.rep.Nodes {
		e.observe(i, "waiting", "")
	}
	// Cached nodes first: a stored output stands whatever its dependencies do.
	for i, n := range e.nodes {
		if n.Key == "" || g.Lookup == nil {
			continue
		}
		if out, ok := e.lookup(n.Key); ok {
			e.rep.Nodes[i].output = out
			e.finish(i, Cached, "")
		}
	}
	for i, miss := range missing {
		if len(miss) > 0 && !e.rep.Nodes[i].finished {
			e.finish(i, Failed, fmt.Sprintf("waits on %s, which is not in the graph", miss[0]))
		}
	}
	e.prune()
	// The ready list is made here, once every node served from the cache or
	// pruned is known: finishing the cached ones above listed their
	// dependants, some of them cached or pruned themselves since (ACT-382).
	e.ready = nil
	for i := range e.nodes {
		if !e.rep.Nodes[i].finished && e.waiting[i] == 0 {
			e.addReady(i)
		}
	}
	return e
}

// prune marks pruned every node not finished whose dependants are all
// cached or pruned: a node served from the cache does not run its
// dependencies unless another live node needs them (VB01_13a). A node no
// node depends on is the graph's result and always runs, as does a Keep
// node (its output is read after the run) and so its dependencies. A node
// already failed (a dependency not in the graph) stays failed. Only a
// graph with a cached node prunes anything.
func (e *execution) prune() {
	live := make([]int8, len(e.nodes)) // 0 unknown, 1 live, -1 not
	var isLive func(i int) bool
	isLive = func(i int) bool {
		if live[i] != 0 {
			return live[i] > 0
		}
		v := false
		switch r := &e.rep.Nodes[i]; {
		case r.finished:
		case len(e.needs[i]) == 0 || e.keep(i):
			v = true
		default:
			for _, j := range e.needs[i] {
				if isLive(j) {
					v = true
					break
				}
			}
		}
		live[i] = -1
		if v {
			live[i] = 1
		}
		return v
	}
	for i := range e.nodes {
		if !e.rep.Nodes[i].finished && !isLive(i) {
			e.finish(i, Pruned, prunedReason)
		}
	}
}

// revive makes pruned node i run after all, and its pruned dependencies
// with it: an expansion links a new or fed node to it.
func (e *execution) revive(i int) {
	r := &e.rep.Nodes[i]
	if !r.finished || r.State != Pruned {
		return
	}
	r.finished, r.State, r.Error = false, "", ""
	e.waiting[i] = 0
	for _, d := range e.deps[i] {
		e.revive(d)
		if !e.rep.Nodes[d].finished {
			e.waiting[i]++
		}
	}
	e.observe(i, "waiting", "a node added at run time depends on it")
	e.logf("revived %s: a node added at run time depends on it", r.ID)
	if e.waiting[i] == 0 {
		e.addReady(i)
	}
}

// serveLate serves from the LateLookup the ready nodes an expansion added
// under a key. Unlike a static node's (prepare), the lookup waits until the node
// is ready, every dependency finished and every gate decided: an expanded
// node's gate (a unit's) is in the same expansion, so a stored output looked
// up earlier would stand for a node its gate turns off. Its dependencies
// have run (or been served) by then; the node itself does not run. Each is
// looked up once.
func (e *execution) serveLate() {
	for again := true; again; {
		again = false
		for _, i := range slices.Clone(e.ready) {
			if !e.late[i] || e.rep.Nodes[i].finished {
				continue
			}
			e.late[i] = false
			out, ok := e.lookupWith(e.g.LateLookup, e.nodes[i].Key)
			if !ok {
				continue
			}
			if k, found := slices.BinarySearch(e.ready, i); found {
				e.ready = slices.Delete(e.ready, k, k+1)
			}
			e.rep.Nodes[i].output = out
			e.finish(i, Cached, "")
			again = true // its dependants may be ready, and expanded
		}
	}
}

// lookup is the graph's Lookup, with a panic in it a miss.
func (e *execution) lookup(key store.Hash) (Output, bool) { return e.lookupWith(e.g.Lookup, key) }

// lookupWith is the lookup f (Lookup, LateLookup), with a panic in it a
// miss.
func (e *execution) lookupWith(f func(store.Hash) (Output, bool), key store.Hash) (out Output, ok bool) {
	defer func() {
		if p := recover(); p != nil {
			out, ok = nil, false
		}
	}()
	return f(key)
}

func workers(n *Node) int { return max(n.Workers, 1) }

// keep is node i's Keep, under the graph's read lock (an Add under the
// node's key may set it).
func (e *execution) keep(i int) bool {
	e.g.mu.RLock()
	defer e.g.mu.RUnlock()
	return e.nodes[i].Keep
}

// gates are a copy of node i's gate sets, nil when it is not gated, under
// the graph's read lock (an Add under the node's key may add sets).
func (e *execution) gates(i int) [][]string {
	e.g.mu.RLock()
	defer e.g.mu.RUnlock()
	n := e.nodes[i]
	if !n.gated() {
		return nil
	}
	out := make([][]string, len(n.Gates))
	for k, set := range n.Gates {
		out[k] = slices.Clone(set)
	}
	return out
}

func (e *execution) logf(format string, args ...any) {
	if e.log != nil {
		e.log.Printf(format, args...)
	}
}

// finish records how node i ended. A done or cached node may make its
// dependants ready; a failed or skipped one skips them.
func (e *execution) finish(i int, s State, msg string) {
	r := &e.rep.Nodes[i]
	if r.finished {
		return
	}
	r.finished, r.State, r.Error = true, s, msg
	state := string(s)
	if r.notRun {
		state = "not run"
	}
	e.observe(i, state, msg)
	switch s {
	case Pruned:
		// Its dependants are cached or pruned: none waits on it.
		e.logf("pruned %s", r.ID)
	case Done, Cached, NotNeeded:
		switch s {
		case Cached:
			e.logf("cached %s", r.ID)
		case NotNeeded:
			e.logf("not needed %s: %s", r.ID, msg)
		default:
			if !r.notRun {
				e.logf("done %s (%s)", r.ID, r.End.Sub(r.Start).Round(time.Millisecond))
			}
		}
		for _, j := range e.needs[i] {
			e.waiting[j]--
			if e.gatedBy(j, i) && e.settle(j) {
				continue
			}
			if e.waiting[j] == 0 && !e.rep.Nodes[j].finished {
				e.addReady(j)
			}
		}
	default:
		e.logf("%s %s: %s", s, r.ID, msg)
		why := "failed"
		if s == Skipped {
			why = "was skipped"
		}
		for _, j := range e.needs[i] {
			if e.gatedBy(j, i) {
				// One reader's gate: the node runs while another's can open.
				e.waiting[j]--
				if !e.settle(j) && e.waiting[j] == 0 && !e.rep.Nodes[j].finished {
					e.addReady(j)
				}
				continue
			}
			e.finish(j, Skipped, fmt.Sprintf("waits on %s, which %s", r.ID, why))
		}
	}
}

// gatedBy reports whether node i is one of node j's gates (Node.Gates),
// and not also one of its Deps.
func (e *execution) gatedBy(j, i int) bool {
	e.g.mu.RLock()
	defer e.g.mu.RUnlock()
	n := e.nodes[j]
	if !n.gated() {
		return false
	}
	is := func(d string) bool { return e.rep.index[e.g.resolve(d)] == i }
	return !slices.ContainsFunc(n.Deps, is) && slices.ContainsFunc(n.gateIDs(), is)
}

// A gate set's state, as its reader sees it: in the order a reader's
// nodes take it (a closed gate turns the reader off whatever the others
// say, an undecided one leaves it not run).
const (
	setOpen = iota
	setPending
	setUndecided
	setFailed
	setClosed
)

// setState is the state of one reader's gates, and the gate that decides
// it (closed, failed or undecided).
func (e *execution) setState(set []string) (int, int) {
	state, by := setOpen, -1
	for _, id := range set {
		k, ok := e.rep.index[e.g.resolved(id)]
		if !ok {
			continue // the node failed for it already
		}
		r := &e.rep.Nodes[k]
		s := setOpen
		gate, isGate := r.output.(Gate)
		switch {
		case isGate && gate.Undecided != nil:
			s = setUndecided
		case isGate && !gate.Open:
			s = setClosed
		case isGate:
		case !r.finished:
			s = setPending
		case r.State == NotNeeded:
			s = setClosed
		case r.State == Failed || r.State == Skipped:
			s = setFailed
		case r.notRun:
			s = setUndecided
		}
		if s > state {
			state, by = s, k
		}
	}
	return state, by
}

// settle finishes gated node j once none of its readers' gate sets can
// open: not needed when each set holds a closed gate, with the first
// set's reason; when a set is undecided, done without running, as that
// gate's own dependants (its Undecided the output); skipped when a set's
// gate failed. It reports whether j is finished.
func (e *execution) settle(j int) bool {
	r := &e.rep.Nodes[j]
	if r.finished {
		return true
	}
	sets := e.gates(j)
	if sets == nil {
		return false
	}
	closed, undecided, failed := -1, -1, -1
	for _, set := range sets {
		s, by := e.setState(set)
		switch s {
		case setOpen, setPending:
			return false
		case setClosed:
			if closed < 0 {
				closed = by
			}
		case setUndecided:
			if undecided < 0 {
				undecided = by
			}
		case setFailed:
			if failed < 0 {
				failed = by
			}
		}
	}
	switch {
	case undecided >= 0:
		g := &e.rep.Nodes[undecided]
		if gate, ok := g.output.(Gate); ok {
			e.notRun(j, gate.Undecided, "gate undecided: "+gate.Reason)
		} else {
			e.notRun(j, g.output, g.Error)
		}
	case failed >= 0:
		g := &e.rep.Nodes[failed]
		why := "failed"
		if g.State == Skipped {
			why = "was skipped"
		}
		e.finish(j, Skipped, fmt.Sprintf("waits on %s, which %s", g.ID, why))
		e.unready(j)
	default:
		g := &e.rep.Nodes[closed]
		if gate, ok := g.output.(Gate); ok {
			e.notNeeded(j, "gate: "+gate.Reason)
		} else {
			e.notNeeded(j, g.Error)
		}
	}
	return true
}

// unready takes node i out of the ready list, if it is there.
func (e *execution) unready(i int) {
	if k, ok := slices.BinarySearch(e.ready, i); ok {
		e.ready = slices.Delete(e.ready, k, k+1)
	}
}

// addReady puts node i in the ready list, once, and never after it has
// started: a node listed twice would run twice (ACT-382).
func (e *execution) addReady(i int) {
	if !e.rep.Nodes[i].Start.IsZero() {
		return
	}
	if k, found := slices.BinarySearch(e.ready, i); !found {
		e.ready = slices.Insert(e.ready, k, i)
	}
}

func (e *execution) run(ctx context.Context) (*Report, error) {
	canceled := false
	for {
		if !canceled {
			if ctx.Err() != nil {
				canceled = true
				e.cancelPending()
			} else {
				e.start(ctx)
			}
		}
		if e.running == 0 {
			break
		}
		select {
		case r := <-e.results:
			e.collect(r)
		case <-ctx.Done():
			if !canceled {
				canceled = true
				e.cancelPending()
			}
			e.collect(<-e.results)
		}
	}
	if !canceled {
		// Every node finishes: no cycles (Add) and a missing dependency
		// fails its node. A node left over is a bug; say so in its line.
		for i := range e.rep.Nodes {
			e.finish(i, Skipped, "never became ready")
		}
	}
	e.rep.sort()
	if canceled {
		return e.rep, ctx.Err()
	}
	return e.rep, nil
}

// sort puts the report's nodes in ID order: an expansion appended its nodes.
func (r *Report) sort() {
	slices.SortFunc(r.Nodes, func(a, b NodeReport) int { return strings.Compare(a.ID, b.ID) })
	for i, n := range r.Nodes {
		r.index[n.ID] = i
	}
}

// rename gives the report's nodes the IDs canonicalize chose (old ID →
// new): each old ID becomes one of its node's aliases.
func (r *Report) rename(renames map[string]string) {
	if len(renames) == 0 {
		return
	}
	for i := range r.Nodes {
		n := &r.Nodes[i]
		id, ok := renames[n.ID]
		if !ok {
			continue
		}
		delete(r.index, n.ID)
		n.Aliases = append(slices.DeleteFunc(n.Aliases, func(a string) bool { return a == id }), n.ID)
		slices.Sort(n.Aliases)
		n.ID = id
	}
	for alias, to := range r.aliases {
		if id, ok := renames[to]; ok {
			r.aliases[alias] = id
		}
	}
	for old, id := range renames {
		delete(r.aliases, id)
		r.aliases[old] = id
	}
	r.sort()
}

// cancelPending skips every node not started.
func (e *execution) cancelPending() {
	e.ready = nil
	for i := range e.rep.Nodes {
		if !e.rep.Nodes[i].finished && e.rep.Nodes[i].Start.IsZero() {
			e.rep.Nodes[i].finished = true
			e.rep.Nodes[i].State = Skipped
			e.rep.Nodes[i].Error = "not started: the run was canceled"
			e.observe(i, string(Skipped), e.rep.Nodes[i].Error)
		}
	}
	e.logf("canceled: no further nodes start")
}

// start starts the ready nodes that fit the budget, in ID order. A node over
// the budget on its own waits for the running ones to finish, runs alone,
// and holds back the nodes after it so it is never starved.
func (e *execution) start(ctx context.Context) {
	if e.aloneRunning {
		return
	}
	e.serveLate()
	for k := 0; k < len(e.ready); {
		i := e.ready[k]
		n := e.nodes[i]
		w := workers(n)
		alone := n.Bytes > e.b.Bytes || w > e.b.Workers
		fits := e.runBytes+n.Bytes <= e.b.Bytes && e.runWorkers+w <= e.b.Workers && e.running < e.b.Nodes
		switch {
		case e.running == 0 || (!alone && fits):
			e.ready = slices.Delete(e.ready, k, k+1)
			e.launch(ctx, i, alone)
			if alone {
				return
			}
		case alone:
			return
		default:
			k++
		}
	}
}

func (e *execution) launch(ctx context.Context, i int, alone bool) {
	n := e.nodes[i]
	r := &e.rep.Nodes[i]
	r.Alone = alone
	r.Start = e.now()
	e.observe(i, "running", "")
	e.g.mu.RLock()
	in := make(Inputs, len(n.Deps))
	for _, d := range n.Deps {
		in[d] = e.rep.Nodes[e.rep.index[e.g.resolve(d)]].output
	}
	e.g.mu.RUnlock()
	e.running++
	e.runWorkers += workers(n)
	e.runBytes += n.Bytes
	e.aloneRunning = alone
	if alone {
		e.logf("start %s alone: it needs %d bytes and %d workers, over the budget of %d bytes and %d workers", r.ID, n.Bytes, workers(n), e.b.Bytes, e.b.Workers)
	} else {
		e.logf("start %s", r.ID)
	}
	go e.runNode(ctx, i, n.Run, in, r.Start)
}

// runNode runs one node on its own goroutine and sends its result back; a
// panic in the node is its error.
func (e *execution) runNode(ctx context.Context, i int, run func(context.Context, Inputs) (Output, error), in Inputs, start time.Time) {
	r := result{i: i, start: start}
	defer func() {
		if p := recover(); p != nil {
			r.out, r.err = nil, fmt.Errorf("panic: %v", p)
		}
		r.end = e.now()
		e.results <- r
	}()
	r.out, r.err = run(ctx, in)
}

func (e *execution) collect(r result) {
	n := e.nodes[r.i]
	e.running--
	e.runWorkers -= workers(n)
	e.runBytes -= n.Bytes
	e.aloneRunning = false
	rep := &e.rep.Nodes[r.i]
	rep.End = r.end
	if r.err != nil {
		e.finish(r.i, Failed, r.err.Error())
		return
	}
	switch out := r.out.(type) {
	case Expansion:
		if err := e.expand(out); err != nil {
			e.finish(r.i, Failed, err.Error())
			return
		}
		e.rep.Nodes[r.i].output = out.Output // expand grew the slice: rep is stale
		e.finish(r.i, Done, "")
		return
	case Gate:
		rep.output = out
		// A node shared by readers under other gates (Node.Gates) is
		// settled when the gate finishes, below.
		if out.Undecided != nil {
			for _, j := range e.needs[r.i] {
				if !e.gatedBy(j, r.i) {
					e.notRun(j, out.Undecided, "gate undecided: "+out.Reason)
				}
			}
		} else if !out.Open {
			for _, j := range e.needs[r.i] {
				if !e.gatedBy(j, r.i) {
					e.notNeeded(j, "gate: "+out.Reason)
				}
			}
		}
	default:
		rep.output = r.out
	}
	e.finish(r.i, Done, "")
}

// notNeeded marks node i not needed: finished without running, its
// dependants waiting on it one fewer.
func (e *execution) notNeeded(i int, why string) {
	r := &e.rep.Nodes[i]
	if r.finished {
		return
	}
	r.output = NotNeededOutput{Reason: why}
	e.finish(i, NotNeeded, why)
	if k, ok := slices.BinarySearch(e.ready, i); ok {
		e.ready = slices.Delete(e.ready, k, k+1)
	}
}

// notRun finishes node i done without running it, its output out (an
// undecided gate's dependants).
func (e *execution) notRun(i int, out Output, why string) {
	r := &e.rep.Nodes[i]
	if r.finished {
		return
	}
	r.output = out
	e.logf("not run %s: %s", r.ID, why)
	r.notRun = true
	e.finish(i, Done, why)
	if k, ok := slices.BinarySearch(e.ready, i); ok {
		e.ready = slices.Delete(e.ready, k, k+1)
	}
}

// expand adds an expander's nodes to the graph and to the execution: each
// new node waits on its dependencies not yet finished; a fed node gains its
// new dependencies. A fed node that has started, or a node the graph
// refuses, is the expander's error.
func (e *execution) expand(x Expansion) error {
	for id := range x.Feed {
		i, ok := e.rep.index[e.g.resolved(id)]
		if !ok {
			return fmt.Errorf("expansion feeds %s, which is not in the graph", id)
		}
		if r := &e.rep.Nodes[i]; r.State != Pruned && (r.finished || !r.Start.IsZero()) {
			// A pruned node fed stays pruned: only cached nodes read it.
			return fmt.Errorf("expansion feeds %s, which has started", id)
		}
	}
	if _, err := e.g.Expand(x); err != nil {
		return err
	}
	// What the graph holds now, under its lock: the new nodes, the new
	// aliases and the nodes regated; the execution's own work follows
	// without the lock (it reports to the Logger).
	e.g.mu.Lock()
	ids := make([]string, 0, len(e.g.nodes))
	for id := range e.g.nodes {
		if _, ok := e.rep.index[id]; !ok {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	added := make([]*Node, len(ids))
	for k, id := range ids {
		added[k] = e.g.nodes[id]
	}
	newAliases := map[string]string{}
	for alias, to := range e.g.aliases {
		if _, ok := e.rep.aliases[alias]; !ok {
			newAliases[alias] = to
		}
	}
	regated := make([]string, 0, len(e.g.regated))
	for id := range e.g.regated {
		regated = append(regated, id)
	}
	e.g.regated = nil
	e.g.mu.Unlock()
	for k, id := range ids {
		n := added[k]
		i := len(e.nodes)
		e.rep.index[id] = i
		e.nodes = append(e.nodes, n)
		e.deps = append(e.deps, nil)
		e.needs = append(e.needs, nil)
		e.waiting = append(e.waiting, 0)
		e.late = append(e.late, n.Key != "" && e.g.LateLookup != nil)
		e.rep.Nodes = append(e.rep.Nodes, NodeReport{ID: id, Key: n.Key, Bytes: n.Bytes, Workers: workers(n)})
		e.observe(i, "waiting", "")
	}
	for alias, to := range newAliases {
		e.rep.aliases[alias] = to
		i := e.rep.index[to]
		e.rep.Nodes[i].Aliases = append(e.rep.Nodes[i].Aliases, alias)
		slices.Sort(e.rep.Nodes[i].Aliases)
	}
	// A node already here that a new reader shares under other gates.
	slices.Sort(regated)
	for _, id := range regated {
		if i, ok := e.rep.index[id]; ok && !slices.Contains(ids, id) {
			e.regate(i)
		}
	}
	for _, id := range ids {
		i := e.rep.index[id]
		for _, d := range e.g.edgesOf(e.nodes[i]) {
			e.link(i, d)
		}
	}
	for id, deps := range x.Feed {
		i := e.rep.index[e.g.resolved(id)]
		for _, d := range deps {
			e.link(i, d)
		}
	}
	for _, id := range ids {
		i := e.rep.index[id]
		if !e.rep.Nodes[i].finished && !e.settle(i) && e.waiting[i] == 0 {
			e.addReady(i)
		}
	}
	return nil
}

// link makes node i wait on node d, added at run time (an expansion's new
// node, a fed dependency, a shared node's new gate). A failed or skipped
// d skips i, unless d is one of i's gates (settle decides).
func (e *execution) link(i int, d string) {
	j, ok := e.rep.index[e.g.resolved(d)]
	if !ok {
		e.finish(i, Failed, fmt.Sprintf("waits on %s, which is not in the graph", d))
		return
	}
	if slices.Contains(e.deps[i], j) {
		return
	}
	e.deps[i] = append(e.deps[i], j)
	e.needs[j] = append(e.needs[j], i)
	e.revive(j)
	dr := e.rep.Nodes[j]
	switch {
	case !dr.finished:
		e.waiting[i]++
	case (dr.State == Failed || dr.State == Skipped) && !e.gatedBy(i, j):
		why := "failed"
		if dr.State == Skipped {
			why = "was skipped"
		}
		e.finish(i, Skipped, fmt.Sprintf("waits on %s, which %s", dr.ID, why))
	}
}

// regate rewires node i, whose gates a reader added at run time changed
// (Graph.Add, a node shared by key): a node not yet started waits on its
// gates as they are now, and one a gate turned off (not needed, or not
// run for an undecided gate) waits again, since the new reader may need
// it. A node running, done, cached or failed stays as it is.
func (e *execution) regate(i int) {
	r := &e.rep.Nodes[i]
	if !r.Start.IsZero() || r.finished && r.State != NotNeeded && !r.notRun {
		return
	}
	e.unready(i)
	if r.finished {
		r.finished, r.State, r.Error, r.output, r.notRun = false, "", "", nil, false
		for _, j := range e.needs[i] {
			if dr := &e.rep.Nodes[j]; !dr.finished && dr.Start.IsZero() {
				e.waiting[j]++ // it counted i as finished
				e.unready(j)
			}
		}
		e.observe(i, "waiting", "a reader added at run time may need it")
		e.logf("waiting again %s: a reader added at run time may need it", r.ID)
	}
	for _, d := range e.deps[i] {
		e.needs[d] = slices.DeleteFunc(e.needs[d], func(x int) bool { return x == i })
	}
	e.deps[i], e.waiting[i] = nil, 0
	for _, d := range e.g.edgesOf(e.nodes[i]) {
		e.link(i, d)
	}
	if !e.rep.Nodes[i].finished && !e.settle(i) && e.waiting[i] == 0 {
		e.addReady(i)
	}
}
