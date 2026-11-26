package period

import (
	"encoding/json"
	"fmt"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"strings"
)

type GraphNodeReadback struct {
	ID            string   `json:"id"`
	Kind          string   `json:"kind"`
	Stage         string   `json:"stage"`
	Label         string   `json:"label"`
	Title         string   `json:"title"` // the label and its member in words ("Best estimate liability · block deal_7")
	Lane          string   `json:"lane"`
	SubLane       string   `json:"sub_lane"`
	Member        string   `json:"member"`
	State         string   `json:"state"`
	Notes         []string `json:"notes"`
	Shared        bool     `json:"shared"`
	Gated         bool     `json:"gated"`
	SkippedReason string   `json:"skipped_reason"`
	Reads         []string `json:"reads"`
}
type GraphReadback struct {
	AOCLanes     []DisplayAOCLadder  `json:"aoc_lanes"`
	PreviewNote  string              `json:"preview_note"`
	ProgressText string              `json:"progress_text"`
	Nodes        []GraphNodeReadback `json:"nodes"`
	Aliases      map[string]string   `json:"aliases"`
	Requirements []string            `json:"requirements"`
}

// BuildGraph describes actual graph declarations and typed observed states.
func BuildGraph(view *Inspection, displayGraph *DisplayGraph, outputs []NodeReadback, progress []rungraph.ProgressEvent) *GraphReadback {
	written := map[string]NodeReadback{}
	for _, o := range outputs {
		written[o.ID] = o
	}
	states := map[string]string{}
	reasons := map[string]string{}
	for _, event := range progress {
		states[event.ID] = event.State
		reasons[event.ID] = event.Reason
		for _, alias := range event.Aliases {
			states[alias] = event.State
			reasons[alias] = event.Reason
		}
	}
	nodes := []GraphNodeReadback{}
	for _, n := range view.Nodes {
		parts := strings.Split(n.ID, "/")
		basis := parts[0]
		if basis == "aoc" && len(parts) > 3 {
			basis = parts[1]
		}
		kind, label, per := "", "", ""
		if st := Declaration(view.Plans, n.ID); st != nil {
			kind, label, per = st.Kind, st.Label, st.Per
		}
		display := append([]string(nil), parts...)
		member := ""
		lane := basis
		if parts[0] == "aoc" && len(parts) > 3 {
			lane = "aoc/" + basis
			per = parts[2]
		}
		for i, part := range display {
			if k, v, ok := strings.Cut(part, "="); ok {
				member = part
				if k == "scenario" {
					display[i] = "scenario " + v
				} else {
					display[i] = v
				}
			}
		}
		if kind == "" {
			if strings.HasPrefix(n.ID, "lcf/") {
				kind, lane = plan.KindRun, "shared"
			} else {
				kind = plan.KindDerived
			}
		}
		state := states[n.ID]
		if state == "" && displayGraph != nil {
			for _, record := range displayGraph.Nodes {
				if record.ID == n.ID {
					state = record.State
					break
				}
			}
		}
		if state == "" {
			state = "waiting"
		}
		if label == "" {
			label = "Result"
			if kind == plan.KindRun {
				label = "Liability projection"
			}
		}
		notes := []string{}
		if o, ok := written[n.ID]; ok && o.SolverReadback != nil {
			solve := o.SolverReadback
			summary := fmt.Sprintf("%d iterations", solve.Iterations)
			if solve.Binding != nil {
				summary += fmt.Sprintf(" · binding scenario %d", *solve.Binding)
			}
			notes = append(notes, summary)
		}
		shared := false
		for alias, to := range view.Aliases {
			if to == n.ID && !strings.HasPrefix(alias, basis+"/") {
				shared = true
				lane = "shared"
			}
		}
		nodes = append(nodes, GraphNodeReadback{ID: n.ID, Kind: kind, Stage: Stage(kind), Label: label, Title: NodeTitle(label, member), Lane: lane, SubLane: per, Member: member, State: state, Notes: notes, Shared: shared, Gated: state == "not needed" || state == "skipped", SkippedReason: reasons[n.ID], Reads: n.Deps})
	}
	done := 0
	for _, item := range nodes {
		switch item.State {
		case "done", "cached", "not needed", "pruned", "finished", "failed", "skipped", "not run":
			done++
		}
	}
	for _, closed := range view.Requirements.Inactive {
		st := Declaration(view.Plans, closed.Node)
		kind, label, per := "", "Result", ""
		if st != nil {
			kind, per = st.Kind, st.Per
			if st.Label != "" {
				label = st.Label
			}
		}
		nodes = append(nodes, GraphNodeReadback{ID: closed.Node, Kind: kind, Stage: Stage(kind), Label: label, Title: NodeTitle(label, closed.Member), Lane: closed.Basis, SubLane: per, Member: closed.Member, State: "not needed", Notes: []string{}, Gated: true, SkippedReason: closed.Reason, Reads: []string{}})
		done++
	}
	previewNote := ""
	if displayGraph == nil {
		for _, pl := range view.Plans {
			if len(pl.Movements) > 0 {
				previewNote = "Analysis of change is compiled when the period runs. This preview shows base declarations only."
				break
			}
		}
	}
	lanes := []DisplayAOCLadder{}
	raw, _ := json.Marshal(AOCLanes(displayGraph))
	_ = json.Unmarshal(raw, &lanes)
	return &GraphReadback{AOCLanes: lanes, PreviewNote: previewNote, ProgressText: fmt.Sprintf("running %d of %d", done, len(nodes)), Nodes: nodes, Aliases: view.Aliases, Requirements: view.Requirements.Sentences()}
}

func (p *Period) DisplayInspection(options ReadbackOptions) (*Inspection, *DisplayGraph, error) {
	view, err := p.InspectForDisplay()
	if err != nil {
		return nil, nil, err
	}
	graph, err := p.ReadDisplayGraph(options)
	if err != nil || graph == nil {
		return view, graph, err
	}
	view.Nodes = nil
	for _, node := range graph.Nodes {
		view.Nodes = append(view.Nodes, rungraph.Node{ID: node.ID, Key: node.Key, Deps: node.Deps})
	}
	view.Aliases = graph.Aliases
	view.Requirements.Inactive = graph.Inactive
	return view, graph, nil
}
