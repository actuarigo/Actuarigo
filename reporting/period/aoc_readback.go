package period

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

type DisplayAOCLadder struct {
	Basis  string            `json:"basis"`
	Label  string            `json:"label"`
	Roles  []string          `json:"roles"`
	Rows   []DisplayAOCRung  `json:"rows"`
	Groups []DisplayAOCGroup `json:"groups"`
}
type DisplayAOCRung struct {
	Row        string                   `json:"row"`
	Name       string                   `json:"name"`
	Prefix     string                   `json:"prefix"`
	Roles      []DisplayAOCRole         `json:"roles"`
	Totals     []DisplayAOCTotal        `json:"totals"`
	Bindings   []DisplayAOCBinding      `json:"bindings"`
	Cost       *LadderCost              `json:"cost"`
	Notes      []string                 `json:"notes"`
	Omitted    []string                 `json:"omitted"`
	NodeIDs    []string                 `json:"node_ids"`
	Elapsed    string                   `json:"elapsed"`
	Runtime    []rungraph.ProgressEvent `json:"runtime"`
	SolveNotes []DisplaySolveNote       `json:"solve_notes"`
}
type DisplayAOCRole struct {
	Role     string            `json:"role"`
	Changed  bool              `json:"changed"`
	Selected bool              `json:"selected"`
	Summary  string            `json:"summary"`
	Inputs   []DisplayAOCInput `json:"inputs"`
}
type DisplayAOCInput struct {
	LadderInput
	Origin string `json:"origin"`
}
type DisplayAOCTotal struct {
	Level    string   `json:"level"`
	Member   string   `json:"member"`
	Label    string   `json:"label"`
	Value    *float64 `json:"value"`
	Movement *float64 `json:"movement"`
	Residual *float64 `json:"residual"`
	Note     string   `json:"note"`
}
type DisplayAOCBinding struct {
	Block     string `json:"block"`
	Entity    string `json:"entity"`
	Component string `json:"component"`
	Text      string `json:"text"`
}
type DisplaySolveNote struct {
	Node       string `json:"node"`
	Text       string `json:"text"`
	Label      string `json:"label"`
	Iterations int    `json:"iterations"`
	Binding    *int   `json:"binding,omitempty"`
}
type DisplayAOCGroup struct {
	Level              string                        `json:"level"`
	Member             string                        `json:"member"`
	Components         []string                      `json:"components"`
	Rows               []DisplayAOCMovement          `json:"rows"`
	EndpointComponents []string                      `json:"endpoint_components"`
	NotApplicable      []DisplayUnavailableComponent `json:"not_applicable"`
}
type DisplayUnavailableComponent struct {
	Label  string `json:"label"`
	Reason string `json:"reason"`
}
type DisplayAOCMovement struct {
	Label    string              `json:"label"`
	Name     string              `json:"name"`
	Opening  bool                `json:"opening"`
	Closing  bool                `json:"closing"`
	Values   map[string]*float64 `json:"values"`
	Notes    []string            `json:"notes"`
	Note     string              `json:"note"`
	Residual *float64            `json:"residual,omitempty"`
}
type DisplayMovements struct {
	Ladders   []DisplayAOCLadder `json:"ladders"`
	Reason    string             `json:"reason"`
	Available bool               `json:"available"`
}

// ReadDisplayGraph accepts only evidence for this immutable input snapshot.
func (p *Period) ReadDisplayGraph(options ReadbackOptions) (*DisplayGraph, error) {
	o := options.defaults()
	raw, err := o.ReadFile(filepath.Join(p.Dir, ResultsFolder, DisplayGraphFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	graph, err := DecodeDisplayGraph(raw)
	if err != nil {
		return nil, err
	}
	inputs, err := p.Inputs()
	if err != nil {
		return nil, err
	}
	if graph.Snapshot != DisplaySnapshotKey(inputs) {
		return nil, nil
	}
	if graph.Complete {
		if _, err := o.ReadFile(filepath.Join(p.Dir, RequirementsFile)); errors.Is(err, os.ErrNotExist) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
	}
	return graph, nil
}

// BuildAOCReadback combines signed financial evidence with separate unsigned
// runtime observations. Its public contract contains no log-derived values.
func BuildAOCReadback(plans []*plan.Plan, graph *DisplayGraph, records []map[string]string, nodes []NodeReadback, runtime *RuntimeReadback) ([]DisplayAOCLadder, error) {
	legacy, err := AOCViews(plans, graph, records)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		return nil, err
	}
	out := []DisplayAOCLadder{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	for bi := range out {
		for ri := range out[bi].Rows {
			row := &out[bi].Rows[ri]
			row.NodeIDs = LadderNodeIDs(graph, out[bi].Basis, row.Row, row.Prefix)
			row.SolveNotes = []DisplaySolveNote{}
			for _, node := range nodes {
				if node.SolverReadback == nil || !slices.Contains(row.NodeIDs, node.ID) {
					continue
				}
				solve := node.SolverReadback
				row.SolveNotes = append(row.SolveNotes, DisplaySolveNote{Node: node.ID, Text: solveSummary(solve), Label: fmt.Sprintf("%d iterations", solve.Iterations), Iterations: solve.Iterations, Binding: solve.Binding})
			}
			var start, end time.Time
			if runtime != nil {
				for _, event := range runtime.Nodes {
					if slices.Contains(row.NodeIDs, event.ID) {
						row.Runtime = append(row.Runtime, event)
					}
					if !slices.Contains(row.NodeIDs, event.ID) || event.Start.IsZero() || event.End.IsZero() {
						continue
					}
					if start.IsZero() || event.Start.Before(start) {
						start = event.Start
					}
					if end.IsZero() || event.End.After(end) {
						end = event.End
					}
				}
			}
			if !start.IsZero() && !end.Before(start) {
				row.Elapsed = end.Sub(start).Round(time.Millisecond).String()
			}
		}
	}
	return out, nil
}

func (p *Period) ReadMovements(options ReadbackOptions) (*DisplayMovements, error) {
	o := options.defaults()
	graph, err := p.ReadDisplayGraph(o)
	if err != nil {
		return nil, err
	}
	out := &DisplayMovements{Ladders: []DisplayAOCLadder{}}
	if graph == nil {
		if none(p.Meta.Prior) {
			out.Reason = "No prior period was selected."
		} else {
			out.Reason = "This period has no retained analysis of change."
		}
		return out, nil
	}
	out.Reason = graph.LadderUnavailable
	view, err := p.InspectForDisplay()
	if err != nil {
		return nil, err
	}
	records, err := p.ReadMovementRecords(o)
	if err != nil {
		return nil, err
	}
	nodes, err := p.ReadNodes(o)
	if err != nil {
		return nil, err
	}
	runtime, err := p.ReadProgress(o)
	if err != nil {
		return nil, err
	}
	out.Ladders, err = BuildAOCReadback(view.Plans, graph, records, nodes, runtime)
	if err != nil {
		return nil, err
	}
	out.Available = len(out.Ladders) > 0
	if !out.Available && out.Reason == "" {
		out.Reason = "This period has no analysis of change on a signed prior close."
	}
	return out, nil
}

// ReadMovementRecords is the period's movements.csv, a record per row by
// its header (MovementRecords), the basis's notice lines skipped; nil when
// the period wrote none.
func (p *Period) ReadMovementRecords(options ReadbackOptions) ([]map[string]string, error) {
	o := options.defaults()
	var records []map[string]string
	raw, err := o.ReadFile(filepath.Join(p.Dir, MovementsFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		cr := yamlx.NewCSVReader(bytes.NewReader(raw))
		cr.Comment = '#' // a basis's notice (movements.csv's first lines)
		rows, err := cr.ReadAll()
		if err != nil {
			return nil, err
		}
		records = MovementRecords(rows)
	}
	return records, nil
}

func solveSummary(solve *rungraph.SolverReadback) string {
	text := fmt.Sprintf("%d iterations", solve.Iterations)
	if solve.Binding != nil {
		text += fmt.Sprintf(" · binding %d", *solve.Binding)
	}
	return text + fmt.Sprintf(" · coupled re-projected %d", solve.CoupledProjections)
}
