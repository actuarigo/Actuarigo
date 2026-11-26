package period

// The display graph is structural evidence from the actual period run. It has
// no runtime timings or cache-hit flags: those stay in run_log.txt. Finished
// means execution completed (including a pruned node behind a cached reader),
// and never asserts that a scalar or path is available.
import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"slices"
	"sort"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

const DisplayGraphFile = "_graph.yaml"

type DisplayGraphNode struct {
	ID   string     `yaml:"id"`
	Key  store.Hash `yaml:"key,omitempty"`
	Deps []string   `yaml:"deps,omitempty"`
	// State is waiting in a planned graph, finished for done/cached/pruned,
	// otherwise the executor's actual failure or gate state.
	State string `yaml:"state"`
}

type DisplayGraph struct {
	LadderUnavailable string                 `yaml:"ladder_unavailable,omitempty" json:"ladder_unavailable,omitempty"`
	Ladders           []LadderReadback       `yaml:"ladders,omitempty"`
	FormatVersion     int                    `yaml:"format_version" blank:"0" blankclass:"feature"`
	Snapshot          string                 `yaml:"snapshot"`
	Complete          bool                   `yaml:"complete"`
	Nodes             []DisplayGraphNode     `yaml:"nodes"`
	Aliases           map[string]string      `yaml:"aliases,omitempty"`
	Inactive          []compile.InactiveStep `yaml:"inactive,omitempty"`
	Notices           []string               `yaml:"notices,omitempty"`
}

// DisplaySnapshotKey identifies the exact original input identities and blobs.
// It contains no materialisation path, wall clock, or signed-folder name.
func DisplaySnapshotKey(inputs []Input) string {
	rows := make([]string, 0, len(inputs))
	for _, in := range inputs {
		rows = append(rows, in.Role+"\t"+in.File+"\t"+string(in.Hash))
	}
	slices.Sort(rows)
	h := sha256.New()
	for _, row := range rows {
		fmt.Fprintln(h, row)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func makeDisplayGraph(g *rungraph.Graph, rep *rungraph.Report, inputs []Input, inactive []compile.InactiveStep, notices []string) *DisplayGraph {
	out := &DisplayGraph{FormatVersion: 1, Snapshot: DisplaySnapshotKey(inputs), Nodes: []DisplayGraphNode{}, Aliases: g.Aliases(), Inactive: slices.Clone(inactive), Notices: slices.Clone(notices)}
	if rep == nil {
		for _, n := range g.Nodes() {
			deps := slices.Clone(n.Deps)
			slices.Sort(deps)
			out.Nodes = append(out.Nodes, DisplayGraphNode{ID: n.ID, Key: n.Key, Deps: deps, State: "waiting"})
		}
	} else {
		out.Complete = true
		out.Aliases = map[string]string{}
		for _, n := range rep.Nodes {
			state := string(n.State)
			switch n.State {
			case rungraph.Done, rungraph.Cached, rungraph.Pruned:
				state = "finished"
			}
			deps := rep.Dependencies(n.ID)
			slices.Sort(deps)
			out.Nodes = append(out.Nodes, DisplayGraphNode{ID: n.ID, Key: n.Key, Deps: deps, State: state})
			for _, alias := range n.Aliases {
				out.Aliases[alias] = n.ID
			}
		}
	}
	sort.Slice(out.Nodes, func(i, j int) bool { return out.Nodes[i].ID < out.Nodes[j].ID })
	sort.Slice(out.Inactive, func(i, j int) bool {
		a, b := out.Inactive[i], out.Inactive[j]
		return a.Basis+"/"+a.Step+"/"+a.Member < b.Basis+"/"+b.Step+"/"+b.Member
	})
	return out
}

func writeDisplayGraph(dir string, graph *DisplayGraph) error {
	raw, err := yamlMarshal(graph)
	if err != nil {
		return err
	}
	if len(raw) > yamlx.MaxYAMLBytes {
		return yamlx.OverLimit("execution graph size", len(raw), yamlx.MaxYAMLBytes, "the retained graph must be readable back")
	}
	return yamlx.WriteFileAtomic(filepath.Join(dir, ResultsFolder, DisplayGraphFile), raw, 0o644)
}

// DecodeDisplayGraph is also the GUI's injected-Files decoding seam.
func DecodeDisplayGraph(raw []byte) (*DisplayGraph, error) {
	version, err := yamlx.Version(raw)
	if err != nil {
		return nil, err
	}
	if version != 1 {
		return nil, fmt.Errorf("display graph format_version %d is not supported", version)
	}
	var out DisplayGraph
	if _, err := yamlx.Parse(raw, DisplayGraphFile, &out); err != nil {
		return nil, err
	}
	out.FormatVersion = version
	seen := map[string]bool{}
	for _, n := range out.Nodes {
		if n.ID == "" || seen[n.ID] {
			return nil, fmt.Errorf("display graph: empty or repeated node %q", n.ID)
		}
		seen[n.ID] = true
	}
	return &out, nil
}
