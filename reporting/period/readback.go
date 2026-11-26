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
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/goccy/go-yaml"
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
func (p *Period) ReadNodes(options ReadbackOptions) ([]NodeReadback, error) {
	o := options.defaults()
	files, err := o.Glob(filepath.Join(p.Dir, ResultsFolder, "*.scalars.yaml"))
	if err != nil {
		return nil, err
	}
	if len(o.Nodes) > 0 {
		want := map[string]bool{}
		for _, id := range o.Nodes {
			want[filepath.Join(p.Dir, ResultsFolder, rungraph.FileName(id)+".scalars.yaml")] = true
		}
		files = slices.DeleteFunc(files, func(f string) bool { return !want[f] })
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
		if err = yaml.Unmarshal(raw, &header); err != nil {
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
		paths, err := o.Glob(filepath.Join(filepath.Dir(file), rungraph.FileName(header.Node)+"*.path.csv"))
		if err != nil {
			return nil, err
		}
		for _, part := range paths {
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
