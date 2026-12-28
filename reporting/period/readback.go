package period

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func (o ReadbackOptions) defaults() ReadbackOptions {
	if o.ReadFile == nil {
		o.ReadFile = os.ReadFile
	}
	if o.Open == nil {
		o.Open = func(p string) (io.ReadCloser, error) { return os.Open(p) }
	}
	if o.Glob == nil {
		o.Glob = filepath.Glob
	}
	return o
}

// ReadNodes reads retained engine evidence without compiling or projecting.
// With a Cache, a close already read (and unchanged since) is not read
// again.
func (p *Period) ReadNodes(options ReadbackOptions) ([]NodeReadback, error) {
	o := options.defaults()
	if o.Cache == nil || len(o.Nodes) > 0 {
		return p.readNodes(o)
	}
	dir := filepath.Join(p.Dir, ResultsFolder)
	info, err := os.Stat(dir)
	if err != nil {
		return p.readNodes(o)
	}
	if nodes, ok := o.Cache.get(dir, info.ModTime()); ok {
		if o.keep != nil {
			nodes = slices.DeleteFunc(nodes, func(n NodeReadback) bool { return !o.keep(rungraph.FileName(n.ID) + scalarsFile) })
		}
		return nodes, nil
	}
	nodes, err := p.readNodes(o)
	if err == nil && o.keep == nil {
		o.Cache.put(dir, info.ModTime(), nodes)
	}
	return nodes, err
}

// readNodes is ReadNodes without its cache.
func (p *Period) readNodes(o ReadbackOptions) ([]NodeReadback, error) {
	files, err := o.Glob(filepath.Join(p.Dir, ResultsFolder, "*"+scalarsFile))
	if err != nil {
		return nil, err
	}
	if o.keep != nil {
		files = slices.DeleteFunc(files, func(f string) bool { return !o.keep(filepath.Base(f)) })
	}
	if len(o.Nodes) > 0 {
		want := map[string]bool{}
		for _, id := range o.Nodes {
			want[filepath.Join(p.Dir, ResultsFolder, rungraph.FileName(id)+scalarsFile)] = true
		}
		files = slices.DeleteFunc(files, func(f string) bool { return !want[f] })
	}
	// A node's path files (rungraph.FileName(node)+"*.path.csv") are found
	// in one listing of the folder, not a listing for each node: a close
	// keeps thousands of nodes.
	var pathFiles []string
	if len(files) > 0 {
		if pathFiles, err = o.Glob(filepath.Join(p.Dir, ResultsFolder, "*"+pathSuffix)); err != nil {
			return nil, err
		}
		slices.Sort(pathFiles) // nodePathFiles searches it
	}
	nodes := []NodeReadback{}
	for _, file := range files {
		raw, err := o.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var header struct {
			Node string `yaml:"node"`
		}
		if err = yamlx.Unmarshal(raw, &header); err != nil {
			return nil, err
		}
		v, err := rungraph.ReadScalarsWith(filepath.Dir(file), header.Node, o.ReadFile)
		if err != nil {
			return nil, err
		}
		scenarios, err := rungraph.ReadScenariosWith(filepath.Dir(file), header.Node, o.Open)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		evidence, err := rungraph.ReadPathEvidenceWith(filepath.Dir(file), header.Node, o.Open)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		var path []float64
		if evidence != nil {
			path = evidence.Values
			if (v.PathMonths == nil) != (evidence.Months == nil) || len(v.PathMonths) != len(evidence.Months) {
				return nil, fmt.Errorf("node %s: native and metadata path month grids differ", header.Node)
			}
			for i, month := range evidence.Months {
				if v.PathMonths[i] != month {
					return nil, fmt.Errorf("node %s: native and metadata path month grids differ", header.Node)
				}
			}
		}
		if err := rungraph.ValidatePathEvidence(path, v.PathMonths, v.MonthlyPath, v.PathNotComputed); err != nil {
			return nil, fmt.Errorf("node %s: %w", header.Node, err)
		}
		parts := map[string][]float64{}
		for _, part := range nodePathFiles(pathFiles, filepath.Dir(file), rungraph.FileName(header.Node)) {
			values, err := rungraph.ReadPathWith(filepath.Dir(file), header.Node, func(string) (io.ReadCloser, error) { return o.Open(part) })
			if err != nil {
				return nil, err
			}
			parts[filepath.Base(part)] = values
		}
		nodes = append(nodes, NodeReadback{SuccessfulNoScalar: v.SuccessfulNoScalar, ID: header.Node, Key: v.Key, Engine: v.Engine, Scalars: v.Scalars, Notes: v.Notes, NotComputed: v.NotComputed, Scenarios: scenarios, Path: path, RunOffTerminals: v.RunOffTerminals, PathMonths: v.PathMonths, MonthlyPath: v.MonthlyPath, PathNotComputed: v.PathNotComputed, Parts: parts, SolverReadback: v.SolverReadback, CostOfCapitalReadback: v.CostOfCapitalReadback})
	}
	return nodes, nil
}

// scalarsFile and pathSuffix end a node's scalars file's name and its path
// files' names.
const (
	scalarsFile = ".scalars.yaml"
	pathSuffix  = ".path.csv"
)

// nodePathFiles are the path files of the node whose file name is base, in
// folder dir: the paths of sorted listing that begin with base and end
// with pathSuffix after it, in listing's order (the glob base+"*.path.csv";
// a node's file name holds no * or ?, rungraph.fileBase, and is read as
// plain text).
func nodePathFiles(listing []string, dir, base string) []string {
	prefix := filepath.Join(dir, base)
	i, _ := slices.BinarySearch(listing, prefix)
	var out []string
	for ; i < len(listing) && strings.HasPrefix(listing[i], prefix); i++ {
		if len(listing[i]) >= len(prefix)+len(pathSuffix) && strings.HasSuffix(listing[i], pathSuffix) {
			out = append(out, listing[i])
		}
	}
	return out
}

// ReadResults builds declared compositions from retained scalar evidence. The
// prior values are read from the actual prior artifacts, never reprojected.
func (p *Period) ReadResults(options ReadbackOptions) ([]DisplayBasisResults, error) {
	nodes, err := p.ReadNodes(options)
	if err != nil {
		return nil, err
	}
	view, err := p.InspectForDisplay()
	if err != nil {
		return nil, err
	}
	var prior []NodeReadback
	if !none(p.Meta.Prior) {
		old, _, err := p.f.signedPrior(p.Meta)
		if err != nil {
			return nil, err
		}
		if old != nil {
			prior, err = old.ReadNodes(options)
			if err != nil {
				return nil, err
			}
		}
	}
	return BuildResults(view, nodes, prior), nil
}

// stepInspection needs only the declarations and ownership of a step.
// Only an absent graph can be a legacy close. A stale or damaged graph
// must not silently select evidence from a different run.
func (p *Period) stepInspection(o ReadbackOptions) (*Inspection, map[string]bool, error) {
	o = o.defaults()
	raw, err := o.ReadFile(filepath.Join(p.Dir, ResultsFolder, DisplayGraphFile))
	if errors.Is(err, os.ErrNotExist) {
		view, err := p.InspectForDisplay()
		return view, nil, err
	}
	if err != nil {
		return nil, nil, err
	}
	graph, err := DecodeDisplayGraph(raw)
	if err != nil {
		return nil, nil, err
	}
	inputs, err := p.Inputs()
	if err != nil {
		return nil, nil, err
	}
	if !graph.Complete || graph.Snapshot != DisplaySnapshotKey(inputs) {
		return nil, nil, errors.New("incomplete display graph or different input snapshot")
	}
	// Requirements is written last, after the completed graph.
	if _, err := o.ReadFile(filepath.Join(p.Dir, RequirementsFile)); err != nil {
		return nil, nil, err
	}
	view := &Inspection{Aliases: graph.Aliases}
	ids := make(map[string]bool, len(graph.Nodes))
	for _, n := range graph.Nodes {
		ids[n.ID] = true
	}
	for alias, target := range graph.Aliases {
		if !ids[target] {
			return nil, nil, fmt.Errorf("display graph alias %q has unknown target %q", alias, target)
		}
	}
	view.Plans, err = p.stepPlans(inputs)
	if err != nil {
		return nil, nil, err
	}
	return view, ids, nil
}

// stepPlans loads the snapshot's declarations without loading policies or
// preparing scenarios. Keep YAML sources of inherited settings even when
// the runner recorded them under another role.
func (p *Period) stepPlans(inputs []Input) ([]*plan.Plan, error) {
	scratch, err := os.MkdirTemp("", "actuarigo-step-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	var sources []Input
	for _, in := range inputs {
		if in.Role == RoleOpening {
			continue
		}
		if !p.f.st.Has(in.Hash) {
			return nil, fmt.Errorf("missing snapshot input %s", in.File)
		}
		switch in.Role {
		case RoleModel, RoleSetup, RolePlan:
			sources = append(sources, in)
		default:
			switch strings.ToLower(filepath.Ext(in.File)) {
			case ".yaml", ".yml":
				sources = append(sources, in)
			}
		}
	}
	dir := filepath.Join(scratch, WorkFolder)
	plans, err := p.loadStepPlans(dir, sources)
	if errors.Is(err, os.ErrNotExist) {
		// A settings file can extend a source with any extension.
		all := slices.DeleteFunc(slices.Clone(inputs), func(in Input) bool { return in.Role == RoleOpening })
		return p.loadStepPlans(dir, all)
	}
	return plans, err
}

func (p *Period) loadStepPlans(dir string, sources []Input) ([]*plan.Plan, error) {
	w, err := p.f.materialize(dir, sources)
	if err != nil {
		return nil, err
	}
	cl, err := p.f.openClose(w, p.Meta, true)
	if err != nil {
		return nil, err
	}
	plans, err := snapshotPlans(w, cl.setup, sources)
	if err != nil {
		return nil, err
	}
	if err := checkPlanPaths(w, cl.setup, plans, p.Meta.ValuationDate); err != nil {
		return nil, err
	}
	return plans, nil
}

// ReadStepRows returns the same rows as ReadResults for one step, without
// reading prior values or changes. Resolve aliases to their stored node
// before filtering files. A graph node alone promises no scalar.
func (p *Period) ReadStepRows(options ReadbackOptions, step string) ([]DisplayScalar, error) {
	view, ids, err := p.stepInspection(options)
	if err != nil {
		return nil, err
	}
	owners := map[string]bool{}
	for _, pl := range view.Plans {
		for _, st := range pl.Steps {
			if st.ID == step {
				owners[pl.Regime+"/"+step] = true
			}
		}
	}
	owns := func(id string) bool {
		for owner := range owners {
			if id == owner || strings.HasPrefix(id, owner+"/") {
				return true
			}
		}
		return false
	}
	names := map[string]bool{}
	var prefixes []string
	if ids == nil {
		// Legacy compilations may omit nodes expanded during execution.
		for owner := range owners {
			names[rungraph.FileName(owner)+scalarsFile] = true
			prefixes = append(prefixes, rungraph.FileName(owner+"/"))
		}
	} else {
		for id := range ids {
			if owns(id) {
				names[rungraph.FileName(id)+scalarsFile] = true
			}
		}
	}
	for alias, to := range view.Aliases {
		if owns(alias) {
			names[rungraph.FileName(to)+scalarsFile] = true
		}
	}
	options.keep = func(name string) bool {
		return names[name] || slices.ContainsFunc(prefixes, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
	}
	nodes, err := p.ReadNodes(options)
	if err != nil {
		return nil, err
	}
	rows := []DisplayScalar{}
	for _, b := range BuildResults(view, nodes, nil) {
		for _, r := range b.Rows {
			if r.Step == step {
				rows = append(rows, r)
			}
		}
	}
	return rows, nil
}

// BuildResults is also the read-only injected-artifact seam for other clients.
func BuildResults(view *Inspection, nodes, prior []NodeReadback) []DisplayBasisResults {
	old := map[string]float64{}
	for _, n := range prior {
		if n.NotComputed != "" {
			continue
		}
		for _, s := range n.Scalars {
			old[n.ID+"/"+s.Name+"/"+s.Owner] = s.Value
		}
	}
	bases := []DisplayBasisResults{}
	for _, pl := range view.Plans {
		b := DisplayBasisResults{Regime: pl.Regime, Label: pl.Label, Note: view.Notices[pl.Regime], Output: pl.Output, Rows: []DisplayScalar{}, Nodes: []NodeReadback{}}
		b.Unvetted = b.Note != ""
		for _, step := range pl.Steps {
			for _, n := range nodes {
				match := func(id string) bool {
					return id == pl.Regime+"/"+step.ID || strings.HasPrefix(id, pl.Regime+"/"+step.ID+"/")
				}
				matches := match(n.ID)
				if !matches {
					for alias, to := range view.Aliases {
						if to == n.ID && match(alias) {
							matches = true
							break
						}
					}
				}
				if !matches {
					continue
				}
				numerical := numericalReadbackStep(step, n.ID)
				if numerical && !n.SuccessfulNoScalar && len(n.Scalars) == 0 && n.NotComputed == "" {
					n.NotComputed = "This saved result does not retain a numerical value/status"
				}
				b.Nodes = append(b.Nodes, n)
				if numerical && !n.SuccessfulNoScalar && len(n.Scalars) == 0 && n.NotComputed != "" {
					level, member, _ := strings.Cut(compile.MemberOf(n.ID), "=")
					b.Rows = append(b.Rows, DisplayScalar{ID: step.ID, Step: step.ID, Label: step.Label, Member: member, Level: level, Node: n.ID, Reason: n.NotComputed})
				}
				for _, v := range n.Scalars {
					r := DisplayScalar{ID: step.ID, ScalarName: v.Name, Step: step.ID, Label: step.Label, Member: v.Owner, Level: v.Level, Node: n.ID, Computed: n.NotComputed == "", Reason: n.NotComputed, Provenance: v.Provenance}
					if val, ok := old[n.ID+"/"+v.Name+"/"+v.Owner]; ok {
						r.Prior = &val
					}
					if r.Computed {
						value := v.Value
						r.Value = &value
						r.Current = &value
						if val, ok := old[n.ID+"/"+v.Name+"/"+v.Owner]; ok {
							change := value - val
							r.Prior = &val
							r.Change = &change
						}
					}
					b.Rows = append(b.Rows, r)
				}
			}
		}
		b.Waterfall = BuildWaterfall(pl, b.Rows, view.Requirements.Inactive)
		b.Details = BuildResultDetails(pl, b.Nodes, view.Aliases)
		bases = append(bases, b)
	}
	return bases
}

// BuildWaterfall follows the plan's composition and alias declarations in
// plan order. Unavailable components remain unavailable rather than zero.
func BuildWaterfall(pl *plan.Plan, rows []DisplayScalar, inactive []compile.InactiveStep) []DisplayWaterfall {
	out := []DisplayWaterfall{}
	if pl.Output != plan.OutputWaterfall {
		return out
	}
	var total *plan.Step
	for i := range pl.Steps {
		st := &pl.Steps[i]
		if st.Compose != nil && st.Compose.Level == "block" && st.Compose.Fn == "sum" {
			total = st
		}
	}
	if total == nil {
		return out
	}
	aliases := map[string]map[string]string{}
	for _, component := range append(append([]string{}, total.Of...), total.ID) {
		aliases[component] = map[string]string{"block": component}
		seen := map[string]bool{}
		var source func(string)
		source = func(id string) {
			if seen[id] {
				return
			}
			seen[id] = true
			for _, st := range pl.Steps {
				if st.ID != id {
					continue
				}
				if st.Compose == nil {
					if st.Per != "" && st.Per != "block" {
						aliases[component][st.Per] = st.ID
					}
					continue
				}
				allocation := st.Compose.AllocateTo != "" || st.Compose.Fn == "allocate" || st.Compose.Fn == "allocate_nonnegative"
				if !allocation && st.Compose.Level != "block" {
					aliases[component][st.Compose.Level] = st.ID
				}
				if len(st.Of) == 1 && (st.Compose.Fn == "sum" || allocation) {
					source(st.Of[0])
				}
			}
		}
		source(component)
		for _, st := range pl.Steps {
			if st.Compose != nil && st.Compose.Level != "block" && len(st.Of) == 1 && st.Of[0] == component && (st.Compose.Fn == "sum" || st.Compose.Fn == "sum_no_offset") {
				aliases[component][st.Compose.Level] = st.ID
			}
		}
	}
	label := func(id string) string {
		for _, st := range pl.Steps {
			if st.ID == id && st.Label != "" {
				return st.Label
			}
		}
		for _, st := range pl.Steps {
			if st.Compose != nil && len(st.Of) == 1 && st.Of[0] == id && st.Label != "" {
				return st.Label
			}
		}
		return id
	}
	for _, row := range rows {
		if row.Step != aliases[total.ID][row.Level] {
			continue
		}
		g := DisplayWaterfall{Member: row.Member, Level: row.Level, Total: row, Components: []DisplayScalar{}}
		for _, component := range total.Of {
			found := false
			for _, candidate := range rows {
				if candidate.Step == aliases[component][row.Level] && candidate.Member == row.Member && candidate.Level == row.Level {
					if candidate.Label == "" {
						candidate.Label = label(component)
					}
					g.Components = append(g.Components, candidate)
					found = true
				}
			}
			if !found && row.Level == "block" {
				for _, closed := range inactive {
					if closed.Basis == pl.Regime && closed.Step == component && (closed.Member == "block="+row.Member || closed.Member == "") {
						g.Components = append(g.Components, DisplayScalar{Step: component, Label: label(component), Level: row.Level, Member: row.Member, Node: closed.Node, Reason: closed.Reason})
						break
					}
				}
			}
		}
		out = append(out, g)
	}
	return out
}

// SignAction uses the same prerequisites as Sign, including the prior close.
// It is advisory; callers still invoke Sign for the authoritative outcome.
func (p *Period) SignAction() (DisplayAction, error) {
	if !p.Open() {
		hash, err := p.Signed()
		if err != nil {
			return DisplayAction{}, err
		}
		if hash != "" {
			return DisplayAction{Reason: "This period is signed."}, nil
		}
		// Sign completes a renamed folder whose SIGNED write was interrupted.
		return DisplayAction{Available: true}, nil
	}
	if err := p.signReady(); err != nil {
		var unavailable signUnavailable
		if errors.As(err, &unavailable) {
			return DisplayAction{Reason: unavailable.reason}, nil
		}
		return DisplayAction{Reason: err.Error()}, nil
	}
	return DisplayAction{Available: true}, nil
}

// Gate booleans, grouping membership, and snapshots legitimately retain no
// scalar. Only declared numerical steps acquire an unavailable scalar row.
func numericalReadbackStep(step plan.Step, node string) bool {
	if strings.HasSuffix(node, "/gate") {
		return false
	}
	switch step.Kind {
	case plan.KindRun:
		return step.Run != nil && step.Run.Solve != nil
	case plan.KindCompose:
		return step.Compose != nil
	case plan.KindDerived:
		return step.Derived != nil && step.Derived.Fn != "gate" && step.Derived.Fn != "group"
	}
	return false
}
