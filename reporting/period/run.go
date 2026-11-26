package period

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/regimes"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// graphBudget is the budget a period's graph runs in: its nodes run
// projections, so its bytes are the engine's in-flight limit, a test's
// override included (projection.InFlightLimit; VB01_13a), one limit for
// the run's memory.
func graphBudget(workers int) rungraph.Budget {
	return rungraph.Budget{Bytes: projection.InFlightLimit(), Workers: workers}
}

// commonRoot is the deepest folder holding every file.
func commonRoot(files []string) (string, error) {
	if len(files) == 0 {
		return "", errors.New("a period has no inputs")
	}
	root := filepath.Dir(files[0])
	for _, f := range files[1:] {
		for {
			rel, err := filepath.Rel(root, f)
			if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				break
			}
			up := filepath.Dir(root)
			if up == root {
				return "", fmt.Errorf("%s and %s share no folder (another volume): a period's inputs must", files[0], f)
			}
			root = up
		}
	}
	return root, nil
}

// work is a period's inputs materialised from the store: each file at its
// snapshot path relative to the inputs' common folder, under dir. Relative
// paths between the model's files hold, so the model loads from there.
type work struct {
	dir, root string
}

// at is where a snapshot file is in the work folder; "none" stays.
func (w work) at(file string) string {
	if none(file) {
		return "none"
	}
	rel, err := filepath.Rel(w.root, file)
	if err != nil {
		return file
	}
	return filepath.Join(w.dir, rel)
}

// inside reports whether a path is in the work folder, both compared
// absolute and cleaned (VB01_11e): a periods folder named relative to the
// working folder (period new -model rel/projection.yaml) holds a relative
// work folder, while the model's loader reports absolute paths.
func (w work) inside(path string) bool {
	dir, errD := filepath.Abs(w.dir)
	p, errP := filepath.Abs(path)
	if errD != nil || errP != nil {
		return false
	}
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// materialise writes the inputs from the store into dir, each a copy read
// through the store (store.Open), which checks the bytes against the hash:
// a corrupted blob fails here, naming it. Never a hard link: a work file
// is the store's blob itself, and anything that wrote to it would corrupt
// the store.
func (f *Folder) materialise(dir string, inputs []Input) (work, error) {
	files := make([]string, len(inputs))
	for i, in := range inputs {
		files[i] = in.File
	}
	root, err := commonRoot(files)
	if err != nil {
		return work{}, err
	}
	w := work{dir: dir, root: root}
	if err := os.RemoveAll(dir); err != nil {
		return w, err
	}
	for _, in := range inputs {
		if !f.st.Has(in.Hash) {
			return w, fmt.Errorf("input %s (%s) is not in the store %s: its blob %s is missing", in.File, in.Role, f.StoreDir, in.Hash)
		}
		dst := w.at(in.File)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return w, err
		}
		if err := f.copyBlob(in.Hash, filepath.Join(dir, ".tmp"), dst); err != nil {
			return w, fmt.Errorf("input %s (%s): %w", in.File, in.Role, err)
		}
	}
	if err := os.RemoveAll(filepath.Join(dir, ".tmp")); err != nil {
		return w, err
	}
	return w, nil
}

func (f *Folder) copyBlob(h store.Hash, tmp, dst string) error {
	r, err := f.st.Open(h)
	if err != nil {
		return err
	}
	defer r.Close()
	wr, commit, abort, err := yamlx.CreateAtomic(tmp)
	if err != nil {
		return err
	}
	defer abort()
	if _, err := io.Copy(wr, r); err != nil {
		return err
	}
	return commit(dst)
}

// requirementsFile is requirements.yaml: what sign-off waits for.
type requirementsFile struct {
	Entries       []RequirementEntry `yaml:"entries,omitempty"`
	FormatVersion int                `yaml:"format_version" blank:"0" blankclass:"feature"`
	// Open are the requirements, as sentences: the compile's (functions,
	// capabilities, inputs missing, records not valued), then the run's
	// (records rejected by the LCF nodes, nodes left not computed).
	Open []string `yaml:"open"`
	// Failed are the nodes that failed, or were skipped for a failure or a
	// stopped run: "<node>: <why>".
	Failed []string `yaml:"failed"`
	// NotNeeded are the nodes a closed gate turned off; sign-off does not
	// wait for them.
	NotNeeded []string `yaml:"not_needed,omitempty"`
	// Information are said beside the requirements and do not block
	// sign-off: a sum_no_offset member's deficit (VB01_11d); records a
	// reserve method refuses, left out and counted (UC1a).
	Information []string `yaml:"information,omitempty"`
	// Records are, per basis, block and reserve method, the records valued
	// and those not valued by reason (UC1a §3).
	Records []compile.RecordCount `yaml:"records,omitempty"`
}

func inputSentence(in compile.MissingInput) string { return in.Basis + ": " + in.What }

func requirementsOf(req compile.Requirements, rep *rungraph.Report) *requirementsFile {
	req = compile.WithInputConsequences(req, rep)
	rf := &requirementsFile{FormatVersion: FormatVersion, Open: req.Sentences(), Failed: []string{}}
	for _, missing := range req.Missing {
		text := compile.Requirements{Missing: []compile.Missing{missing}}.Sentences()[0]
		rf.Entries = append(rf.Entries, RequirementEntry{Category: "open", Text: text, Consequence: text, Basis: missing.Basis, Kind: missing.Kind, Ref: missing.Name, Nodes: missing.Nodes})
	}
	var leftOut []string
	for _, in := range req.Inputs {
		e := inputEntry(in, inputSentence(in))
		if in.LeftOut {
			// Records left out and counted (UC1a): said, never waited for.
			e.Category, e.Text = "information", in.What
			leftOut = append(leftOut, in.What)
		}
		rf.Entries = append(rf.Entries, e)
	}
	for _, in := range compile.RunRequirements(rep) {
		rf.Open = append(rf.Open, inputSentence(in))
		rf.Entries = append(rf.Entries, inputEntry(in, inputSentence(in)))
	}
	for _, in := range compile.RunNotComputed(rep, req) {
		text := fmt.Sprintf("%s (%s)", inputSentence(in), strings.Join(in.Nodes, ", "))
		rf.Open = append(rf.Open, text)
		rf.Entries = append(rf.Entries, inputEntry(in, text))
	}
	if rf.Open == nil {
		rf.Open = []string{}
	}
	rf.Information = append(leftOut, compile.RunInformation(rep)...)
	rf.Records = req.Records
	for _, n := range rep.Nodes {
		switch n.State {
		case rungraph.Failed, rungraph.Skipped:
			rf.Failed = append(rf.Failed, n.ID+": "+n.Error)
		case rungraph.NotNeeded:
			rf.NotNeeded = append(rf.NotNeeded, n.ID+": "+n.Error)
		}
	}
	return rf
}

// RunResult is what a run did.
type RunResult struct {
	Report *rungraph.Report
	// Open are the requirements sign-off waits for, Failed the nodes that
	// failed or were skipped for a failure (both as in requirements.yaml).
	Open, Failed []string
}

// execution is one run of a period's graph from its inputs.
type execution struct {
	rep *rungraph.Report
	req *requirementsFile
	log []byte
	// balances are the run's closing rows (VB01_7b), balances.csv at
	// sign-off.
	balances []compile.BalanceRow
	// movements is movements.csv (the ladder hook's, VB01_11b), nil when
	// no basis has a ladder.
	movements []byte
}

// prepared is a period's model loaded from its materialised snapshot.
type prepared struct {
	w     work
	model *runner.Model
	setup reporting.Setup
	plans []*plan.Plan
	files map[string][]string
	// information are the close's own lines (EB2a): its date against the
	// model's, the values carried from an earlier close, the entities
	// another valuation holds.
	information []string
}

// outside is the refusal for a model file read from outside the snapshot.
func outside(path, role string) error {
	return fmt.Errorf("the model reads %s (%s) from outside the period's snapshot: it is named by an absolute path; name it relative to the file that names it, then refresh the period's inputs", path, role)
}

// prepare materialises the inputs into workDir and loads the model, its
// reporting setup and the bases' plans from there, refusing any file they
// read from outside the snapshot (a file named by an absolute path would be
// read from the model folder, not the period's blobs): the model's input
// files, the setup, the regime packages and every file a plan's path keys
// name. The caller removes workDir.
func (f *Folder) prepare(workDir string, meta *File, inputs []Input, storeDir string) (*prepared, error) {
	// The opening balances import is read from the store by the balances
	// runtime (opening), not materialised with the model.
	var modelInputs []Input
	for _, in := range inputs {
		if in.Role != RoleOpening {
			modelInputs = append(modelInputs, in)
		}
	}
	w, err := f.materialise(workDir, modelInputs)
	if err != nil {
		return nil, err
	}
	mf := meta.Model
	cl, err := f.openClose(w, meta)
	if err != nil {
		return nil, err
	}
	setup := cl.setup
	model, err := loadModel(Model{Projection: cl.projection, Reserves: w.at(mf.Reserves), Nonforfeiture: w.at(mf.Nonforfeiture), Financials: w.at(mf.Financials)}, storeDir, f.o, setup.Regime, OwnLines(cl.own, setup))
	if err != nil {
		return nil, err
	}
	read, err := model.InputFiles()
	if err != nil {
		return nil, err
	}
	for _, in := range read {
		if !w.inside(in.Path) {
			return nil, outside(in.Path, in.Role)
		}
	}
	for _, s := range append(slices.Clone(setup.Sources), setup.Others...) {
		if !w.inside(s) {
			return nil, outside(s, RoleSetup)
		}
	}
	for _, b := range setup.Bases {
		if !regimes.Bare(b) && !w.inside(b) {
			return nil, fmt.Errorf("the regime package %s is outside the period's snapshot: name it relative to the reporting setup", b)
		}
	}
	// A built-in basis is read from the snapshot's own copy of its files
	// (P1): a signed close keeps the steps it was signed on.
	held := make([]string, 0, len(modelInputs))
	for _, in := range modelInputs {
		held = append(held, w.at(in.File))
	}
	plans, err := compile.LoadPlans(setup, compile.SnapshotBuiltins(held))
	if err != nil {
		return nil, err
	}
	for _, p := range plans {
		for _, file := range append(planFiles(p), compile.SettingFiles(setup.AtDate(meta.ValuationDate), p)...) {
			if !w.inside(file) {
				return nil, outside(file, RolePlan)
			}
		}
	}
	setup, carried, err := compile.ForClose(setup, plans, meta.ValuationDate)
	if err != nil {
		return nil, err
	}
	files := map[string][]string{}
	for _, in := range inputs {
		if role, ok := strings.CutPrefix(in.Role, RoleInput); ok {
			files[role] = append(files[role], w.at(in.File))
		}
	}
	return &prepared{w: w, model: model, setup: setup, plans: plans, files: files, information: cl.information(plans, carried, files)}, nil
}

// checkSnapshot is New's and Refresh's refusal of a model that reads
// outside its snapshot: the snapshot materialised into a scratch folder and
// loaded as a run would (prepare), so the message is Run's.
func (f *Folder) checkSnapshot(meta *File, inputs []Input) error {
	scratch, err := os.MkdirTemp("", "actuarigo-period-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	_, err = f.prepare(filepath.Join(scratch, WorkFolder), meta, inputs, "")
	return err
}

// execute materialises the inputs into dir/work, compiles the model there
// and executes the graph, writing the node outputs into dir/results.
// storeDir is the LCF store the runs read and write ("" for none: every
// line projects, as Verify wants); op the period's opening, the balances
// steps' runtime. work/ is removed on every exit.
func (f *Folder) execute(ctx context.Context, p *Period, dir string, meta *File, inputs []Input, storeDir string, op *opening) (*execution, error) {
	workDir := filepath.Join(dir, WorkFolder)
	defer os.RemoveAll(workDir)
	pr, err := f.prepare(workDir, meta, inputs, storeDir)
	if err != nil {
		return nil, err
	}
	// With a store, a re-run finds the nodes an earlier run computed by
	// key (VB01_7a): only what changed, such as the nodes keyed on the
	// prior's close, runs again.
	var cache compile.Cache
	var nc nodeCache
	if storeDir != "" {
		nc = nodeCache{dir: filepath.Join(storeDir, "nodes"), engine: nodeCacheIdentity(Engine(f.o.Version))}
		cache = nc
	}
compileClose:
	refusalCount := pr.model.ProjectedRefusals()
	blockFailureCount := len(pr.model.FailedBlocks())
	g, req, err := compile.Compile(pr.setup, pr.plans, pr.model, compile.Inputs{Files: pr.files, Balances: op, Cache: cache,
		ScenarioSets: filepath.Join(workDir, ScenarioSetsFolder), Blobs: f.st, Work: workDir})
	if err != nil {
		return nil, err
	}
	// Compiling the holdings snapshot can identify a failed block
	// without projecting any of the close's records.
	if len(pr.model.FailedBlocks()) > blockFailureCount {
		goto compileClose
	}
	// The base's own nodes: the carried groups are the base's assignment,
	// never a rung's (a rung values another in-force).
	own := map[string]bool{}
	for _, n := range g.Nodes() {
		own[n.ID] = true
	}
	// The analysis of change (VB01_11b): the rungs join the one graph.
	var lp *LadderPlan
	var noLadder string
	var noLadderDisplay string
	if f.o.Ladder != nil {
		prior, why, err := f.signedPrior(meta)
		if err != nil {
			return nil, err
		}
		noLadder = why
		if why != "" {
			if meta.PriorSigned == "" {
				noLadderDisplay = "No analysis of change: the prior period was not signed on the close this run used."
			} else {
				noLadderDisplay = "No analysis of change: the prior period has been reopened or restated. Run this period on its current signed close."
			}
		}
		lp, err = f.o.Ladder.Ladder(&LadderBase{Period: p, Prior: prior, Inputs: inputs, Graph: g, Requirements: req,
			Model: pr.model, Setup: pr.setup, Plans: pr.plans, Files: pr.files, Dir: pr.w.dir, Work: filepath.Join(workDir, "aoc"),
			StoreDir: f.StoreDir, LCFStore: storeDir, Workers: f.o.Workers, Version: f.o.Version, Balances: op})
		if err != nil {
			return nil, err
		}
		if lp != nil {
			req.Missing = append(req.Missing, lp.Requirements.Missing...)
			req.Inputs = append(req.Inputs, lp.Requirements.Inputs...)
			req.Capabilities = append(req.Capabilities, lp.Requirements.Capabilities...)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, ResultsFolder), 0o755); err != nil {
		return nil, err
	}
	plannedGraph := makeDisplayGraph(g, nil, inputs, req.Inactive, planNotices(pr.plans))
	plannedGraph.LadderUnavailable = noLadderDisplay
	if lp != nil {
		plannedGraph.Ladders = lp.Readback
	}
	if err := writeDisplayGraph(dir, plannedGraph); err != nil {
		return nil, err
	}
	// Stream the graph's existing events to the caller's progress sink. The
	// live events are not copied into deterministic display evidence or the
	// stored final report format, which still records actual timings.
	var progress rungraph.Logger
	if f.o.Log != nil {
		progress = log.New(f.o.Log, "", 0)
	}
	if f.o.Progress != nil {
		progress = rungraph.ObservingLogger{Logger: progress, Observe: f.o.Progress}
	}
	rep, err := g.Execute(ctx, graphBudget(f.o.Workers), progress)
	if err != nil {
		return nil, err
	}
	// A refusal discovered by a projection changes the scopes used by the
	// entire close, including grouping, exclusion, and reserve allocation.
	// Discard the provisional graph and publish only the rebuilt close.
	if pr.model.ProjectedRefusals() > refusalCount || len(pr.model.FailedBlocks()) > blockFailureCount {
		goto compileClose
	}
	notices := planNotices(pr.plans)
	if err := writeResults(filepath.Join(dir, ResultsFolder), rep, meta.Engine, notices...); err != nil {
		return nil, err
	}
	if err := writeStored(dir, rep); err != nil {
		return nil, err
	}
	if err := writeRuntime(dir, rep, DisplaySnapshotKey(inputs)); err != nil {
		return nil, err
	}
	displayGraph := makeDisplayGraph(g, rep, inputs, req.Inactive, notices)
	displayGraph.LadderUnavailable = noLadderDisplay
	if cache != nil {
		if err := nc.put(rep); err != nil {
			// A cache: the run stands; the next run computes the node again.
			fmt.Fprintf(f.o.log(), "warning     %v\n", err)
		}
	}
	carried := ""
	if c := pr.files[compile.GroupsRole]; len(c) > 0 {
		carried = c[0]
	}
	groups, err := groupsAfter(carried, rep, own)
	if err != nil {
		return nil, err
	}
	if groups != nil {
		if err := writeGroups(filepath.Join(dir, GroupsFile), groups); err != nil {
			return nil, err
		}
	}
	var lb bytes.Buffer
	// A build that saves no results says so first (PF1e).
	if off := pr.model.StoreOff(); off != "" {
		lb.WriteString(off + "\n")
	}
	if err := rep.Text(&lb); err != nil {
		return nil, err
	}
	// Group partition notices belong in the saved log as well as the
	// valuation's information. Read the single groups node per basis,
	// rather than repeating the note for each stochastic strategy or basis.
	var groupNotices []string
	for _, n := range rep.Nodes {
		if !strings.HasSuffix(n.ID, "/groups") {
			continue
		}
		if out, ok := rep.Output(n.ID); ok {
			if r, ok := out.(*compile.Result); ok {
				for _, line := range r.Information {
					if !slices.Contains(groupNotices, line) {
						groupNotices = append(groupNotices, line)
						lb.WriteString(line + "\n")
					}
				}
			}
		}
	}
	if noLadder != "" {
		lb.WriteString(noLadder + "\n")
	}
	var movements []byte
	if lp != nil && lp.Finish != nil {
		res, err := lp.Finish(rep)
		if err != nil {
			return nil, err
		}
		movements = res.Movements
		displayGraph.Ladders = res.Readback
		// A table that does not reconcile blocks sign-off only.
		req.Inputs = append(req.Inputs, res.Defects...)
		lb.WriteString(res.Log)
	}
	if movements != nil {
		if err := yamlx.WriteFileAtomic(filepath.Join(dir, MovementsFile), movements, 0o644); err != nil {
			return nil, err
		}
	}
	if err := writeDisplayGraph(dir, displayGraph); err != nil {
		return nil, err
	}
	if err := writeVM20Reserves(dir, rep, notices); err != nil {
		return nil, err
	}
	if err := writeCloseResults(dir, pr, req, rep); err != nil {
		return nil, err
	}
	if err := os.RemoveAll(workDir); err != nil {
		return nil, err
	}
	ex := &execution{rep: rep, req: requirementsOf(req, rep), log: lb.Bytes(), movements: movements}
	restoreRequirementPaths(ex.req.Entries, pr.w)
	ex.req.Information = append(ex.req.Information, pr.information...)
	ex.req.Information = append(ex.req.Information, notices...)
	var twice []string
	ex.balances, twice = closing(rep)
	ex.req.Open = append(ex.req.Open, twice...)
	return ex, nil
}

// writeVM20Reserves writes the close's vm20_reserves.csv (US4): every
// policy's VM-20 reserve from the run's VM-20 allocations, after and before
// reinsurance, the notices first; none when no node allocated one.
func writeVM20Reserves(dir string, rep *rungraph.Report, notices []string) error {
	var recs []compile.VM20Record
	for _, n := range rep.Nodes {
		if out, ok := rep.Output(n.ID); ok {
			if r, ok := out.(*compile.Result); ok && r.NotComputed == "" {
				recs = append(recs, r.VM20Records...)
			}
		}
	}
	if len(recs) == 0 {
		return nil
	}
	return runner.WriteCSVFile(filepath.Join(dir, compile.VM20ReservesFile), append([]string{"VM-20 reserves by policy (VM-20 2.C), after and before reinsurance ceded (8.D)"}, notices...),
		compile.VM20ReservesHeader, compile.VM20Rows(recs))
}

// scalarsOf is a compiled node's scalars as a node output writes them.
func scalarsOf(in []runner.Scalar) []rungraph.Scalar {
	out := make([]rungraph.Scalar, len(in))
	for i, s := range in {
		out[i] = rungraph.Scalar{Name: s.Name, Level: s.Level.String(), Owner: s.Owner, Value: s.Value, Scenario: s.Scenario, Provenance: s.Provenance}
	}
	return out
}

// prunedNote starts a pruned node's one note in its results file.
const prunedNote = "pruned: "

// prunedNodes are the results files (scalars and scenarios) of the nodes
// in dir a run pruned whose key the re-run rep gives them too: a run with
// the store skips what only cached nodes read, Verify's re-run computes
// it, and the pruned node's file holds no values to compare (VB01_13a).
func prunedNodes(dir string, rep *rungraph.Report) map[string]bool {
	out := map[string]bool{}
	for _, n := range rep.Nodes {
		o, err := rungraph.ReadScalars(dir, n.ID)
		if err != nil || o.Key != n.Key || len(o.Notes) < 1 || len(o.Scalars) != 0 || !strings.HasPrefix(o.Notes[0], prunedNote) {
			continue
		}
		base := rungraph.FileName(n.ID)
		out[base+".scalars.yaml"] = true
		out[base+".scenarios.csv"] = true
	}
	return out
}

// verifyPruned is the filter Verify applies to the files that differ:
// withoutPruned (a test replaces it to show Verify needs it).
var verifyPruned = withoutPruned

// withoutPruned is differ (sameFiles' list) less the files of the nodes in
// dir that the run pruned and the re-run rep reproduces (prunedNodes).
func withoutPruned(differ []string, dir string, rep *rungraph.Report) []string {
	pruned := prunedNodes(dir, rep)
	return slices.DeleteFunc(differ, func(d string) bool {
		name, _, _ := strings.Cut(d, " ")
		return pruned[name]
	})
}

// writeResults writes each node's output that ran (done or cached), each
// node a gate turned off and each node pruned, then removes the files of nodes not written
// this run (a node that failed now has no stale result) and the results
// folder's empty temp folder.
func writeResults(dir string, rep *rungraph.Report, engine string, notices ...string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	written := map[string]bool{}
	for _, n := range rep.Nodes {
		var o *rungraph.NodeOutput
		switch n.State {
		case rungraph.Done, rungraph.Cached:
			o = &rungraph.NodeOutput{Key: n.Key, Engine: engine}
			if out, ok := rep.Output(n.ID); ok {
				if r, ok := out.(*compile.Result); ok {
					o.Scalars = scalarsOf(r.Scalars)
					o.Path = r.Path
					o.PathMonths = r.PathMonths
					o.MonthlyPath = r.MonthlyPath
					o.PathNotComputed = r.PathNotComputed
					o.RunOffTerminals = r.RunOffTerminals
					o.NotComputed = r.NotComputed
					o.SolverReadback = r.SolverReadback
					o.CostOfCapitalReadback = r.CostOfCapitalReadback
					o.Scenarios = solveScenarios(r)
					o.Notes = append(o.Notes, r.Notes...)
					// A solve's read-back ("binding scenario k"), so the
					// next period's opening shows its binding (VB01_11b).
					if r.Solve != nil && r.Solve.ReadBack != "" {
						o.Notes = append(o.Notes, r.Solve.ReadBack)
					}
					if r.NotComputed != "" {
						o.Notes = append(o.Notes, r.NotComputed)
					}
					// An LCF or run node: its lines' scalars and result
					// digests, so Verify compares the projected numbers.
					sc, notes := lineOutput(r)
					o.Scalars = append(o.Scalars, sc...)
					o.Notes = append(o.Notes, notes...)
					// A scenario set node: its files' blobs (VB01_11c).
					for _, h := range r.Files {
						o.Notes = append(o.Notes, "blob "+string(h))
					}
					// This is signed output evidence from the actual result, after
					// collecting line scalars too. Runtime completion alone is no proof.
					o.SuccessfulNoScalar = r.NotComputed == "" && len(o.Scalars) == 0
				}
			}
		case rungraph.NotNeeded:
			o = &rungraph.NodeOutput{Key: n.Key, Engine: engine, Notes: []string{"not needed: " + n.Error}}
		case rungraph.Pruned:
			// Only cached nodes read it (VB01_13a): its key, no values;
			// Verify takes a re-run's values for it as reproduced
			// (prunedNodes).
			o = &rungraph.NodeOutput{Key: n.Key, Engine: engine, Notes: []string{prunedNote + n.Error}}
		default:
			continue
		}
		o.Notes = append(o.Notes, notices...)
		if o.Scenarios != nil {
			o.Scenarios.Note = strings.Join(notices, "; ")
		}
		if err := rungraph.WriteOutput(dir, n.ID, o); err != nil {
			return err
		}
		written[rungraph.FileName(n.ID)] = true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			if name == ".tmp" || !written[name] {
				if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
					return err
				}
			}
			continue
		}
		base := name
		for _, suf := range []string{".scalars.yaml", ".scenarios.csv", ".monthly.csv.gz", ".monthly.removed"} {
			if b, ok := strings.CutSuffix(name, suf); ok {
				base = b
				break
			}
		}
		if !written[base] {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *requirementsFile) bytes() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("# What sign-off waits for (actuarigo period): open requirements and failed nodes. Nodes not needed do not wait.\n")
	body, err := yamlMarshal(r)
	if err != nil {
		return nil, err
	}
	b.Write(body)
	return b.Bytes(), nil
}

// Run runs an open period from its snapshot: the inputs materialised from
// the store into work/ (deleted after), the bases' plans compiled on that
// model, the graph executed writing results/, then requirements.yaml and
// run_log.txt. A re-run is incremental: the LCF store serves every line
// projection whose key is unchanged. The run never reads the model folder.
//
// There is no lock against a concurrent Run and Sign (or two Runs) on one
// period: the command line runs one at a time. The GUI (VB02), which can
// start both from two pages, needs one.
func (p *Period) Run(ctx context.Context) (*RunResult, error) {
	if !p.Open() {
		return nil, fmt.Errorf("period %s is signed: a signed period is never run in place (Verify re-runs it in a scratch folder)", p.Date)
	}
	if err := p.reopenInterrupted(); err != nil {
		return nil, err
	}
	// The run puts results in the store: the store lists this model
	// (retention's shared-store check, sharedstore.go).
	if err := p.f.claimStore(); err != nil {
		return nil, err
	}
	inputs, err := p.Inputs()
	if err != nil {
		return nil, err
	}
	// The opening is the prior's current close (VB01_7a): prior_signed and
	// the carried groups.csv, taken again at every run.
	inputs, prior, err := p.takeOpening(inputs)
	if err != nil {
		return nil, err
	}
	// An open close takes the program's built-in files (EB1a, P1).
	inputs, updated, err := p.takeBuiltins(inputs)
	if err != nil {
		return nil, err
	}
	// Sign-off waits until this run finishes.
	for _, name := range []string{RequirementsFile, RunLogFile, RuntimeFile, balancesRun, MovementsFile, compile.VM20ReservesFile, CloseResultsFile} {
		if err := os.Remove(filepath.Join(p.Dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	p.Meta.Engine = Engine(p.f.o.Version)
	// A sign-off that crashed after writing period.yaml's signed but before
	// the rename leaves an open period saying signed: a run clears it (the
	// period is signed again from the start).
	p.Meta.Signed = nil
	// The opening: the close takeOpening took (the prior's as signed now,
	// a restated prior read restated; or, while the prior is open, its last
	// signed close; or none, the opening a requirement: VB01_11e).
	// prior_signed is set once, by takeOpening; the balances read that
	// same close.
	op, err := p.f.opening(p.Meta, inputs, prior)
	if err != nil {
		return nil, err
	}
	if op.priorSigned != "" && op.priorSigned != p.Meta.PriorSigned {
		return nil, fmt.Errorf("the prior period %s changed during this run's opening (SIGNED %s, then %s): run again", p.Meta.Prior, p.Meta.PriorSigned, op.priorSigned)
	}
	if err := p.writeMeta(); err != nil {
		return nil, err
	}
	ex, err := p.f.execute(ctx, p, p.Dir, p.Meta, inputs, p.f.StoreDir, op)
	if err != nil {
		return nil, err
	}
	ex.req.Information = append(ex.req.Information, updated...)
	// A prior with no signed close: the opening is a requirement, whether
	// or not a balances step reads it (VB01_11e).
	if prior != nil && prior.signed == "" && !slices.ContainsFunc(ex.req.Open, func(s string) bool { return strings.Contains(s, prior.why) }) {
		ex.req.Open = append(ex.req.Open, "opening: "+prior.why)
	}
	body, err := ex.req.bytes()
	if err != nil {
		return nil, err
	}
	if err := yamlx.WriteFileAtomic(filepath.Join(p.Dir, RunLogFile), ex.log, 0o644); err != nil {
		return nil, err
	}
	if err := yamlx.WriteFileAtomic(filepath.Join(p.Dir, balancesRun), balancesBytes(ex.balances), 0o644); err != nil {
		return nil, err
	}
	if err := yamlx.WriteFileAtomic(filepath.Join(p.Dir, RequirementsFile), body, 0o644); err != nil {
		return nil, err
	}
	return &RunResult{Report: ex.rep, Open: ex.req.Open, Failed: ex.req.Failed}, nil
}

// Waiting are what sign-off waits for, from requirements.yaml: an error
// when the period has not been run since its inputs last changed.
func (p *Period) Waiting() (open, failed []string, err error) {
	path := filepath.Join(p.Dir, RequirementsFile)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil, fmt.Errorf("period %s has not been run on its current inputs: run it first", p.Date)
	}
	var rf requirementsFile
	if _, err := yamlx.Load(path, &rf); err != nil {
		return nil, nil, err
	}
	return rf.Open, rf.Failed, nil
}

// sameFiles compares two results folders file by file, to the byte (the
// monthly tier aside: a cache): the files that differ or are in one only,
// sorted.
func sameFiles(a, b string) ([]string, int, error) {
	list := func(dir string) (map[string]bool, error) {
		out := map[string]bool{}
		err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if entry.Name() == ".tmp" {
					return filepath.SkipDir
				}
				return nil
			}
			if !monthlyTier(entry.Name()) {
				rel, err := filepath.Rel(dir, path)
				if err != nil {
					return err
				}
				out[rel] = true
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		return out, nil
	}
	la, err := list(a)
	if err != nil {
		return nil, 0, err
	}
	lb, err := list(b)
	if err != nil {
		return nil, 0, err
	}
	var differ []string
	for name := range la {
		if !lb[name] {
			differ = append(differ, name+" (not reproduced)")
			continue
		}
		ra, err := yamlx.ReadFile(filepath.Join(a, name))
		if err != nil {
			return nil, 0, err
		}
		rb, err := yamlx.ReadFile(filepath.Join(b, name))
		if err != nil {
			return nil, 0, err
		}
		if !bytes.Equal(ra, rb) {
			differ = append(differ, name)
		}
	}
	for name := range lb {
		if !la[name] {
			differ = append(differ, name+" (not in the signed period)")
		}
	}
	sort.Strings(differ)
	return slices.Compact(differ), len(la), nil
}
