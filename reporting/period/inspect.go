package period

import (
	"context"
	"os"
	"path/filepath"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// Inspection is a view compiled from the period's immutable input snapshot.
// Inspect retains the CLI's full ladder semantics. InspectForDisplay never
// builds a ladder or runs the prior-roll projection.
type Inspection struct {
	Nodes        []rungraph.Node
	Aliases      map[string]string
	Plans        []*plan.Plan
	Requirements compile.Requirements
	Notices      map[string]string
	Settings     map[string][]compile.SettingValue
	Structure    *projection.Structure
	Scopes       map[string]compile.ScopeMembers
	// RequirementEntries describes the compile's unmet inputs before a first
	// run, with editable source identities rather than scratch-folder paths.
	RequirementEntries []RequirementEntry
}

// Inspect uses a private scratch folder so opening Progress while a period is
// running cannot interfere with that run's work folder.
func (p *Period) Inspect() (*Inspection, error) { return p.inspect(true) }

// InspectForDisplay compiles only base declarations. Executed rung identities
// come from the persisted display graph, not another ladder compilation. The
// close's own copy of its valuation's file is read as its run read it
// (reporting.LoadSetupAsRun): a close already run shows its results whatever a
// run now refuses.
func (p *Period) InspectForDisplay() (*Inspection, error) { return p.inspect(false) }

func (p *Period) inspect(includeLadder bool) (*Inspection, error) {
	inputs, err := p.Inputs()
	if err != nil {
		return nil, err
	}
	scratch, err := os.MkdirTemp("", "actuarigo-period-inspect-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	pr, err := p.f.prepare(context.Background(), filepath.Join(scratch, WorkFolder), p.Meta, inputs, "", !includeLadder)
	if err != nil {
		return nil, err
	}
	op, err := p.f.opening(p.Meta, inputs, nil)
	if err != nil {
		return nil, err
	}
	g, req, err := compile.Compile(pr.setup, pr.plans, pr.model, compile.Inputs{Adequacy: pr.adequacy, Files: pr.files, Balances: op, ScenarioSets: filepath.Join(scratch, ScenarioSetsFolder), Blobs: p.f.st, Work: scratch, Prior: p.Meta.Prior, PriorResults: p.PriorResults()})
	if err != nil {
		return nil, err
	}
	if includeLadder && p.f.o.Ladder != nil {
		prior, _, err := p.f.signedPrior(p.Meta)
		if err != nil {
			return nil, err
		}
		lp, err := p.f.o.Ladder.Ladder(&LadderBase{Period: p, Prior: prior, Inputs: inputs, Graph: g, Requirements: req, Model: pr.model, Setup: pr.setup, Plans: pr.plans, Files: pr.files, Dir: pr.w.dir, Work: filepath.Join(scratch, "aoc"), StoreDir: p.f.StoreDir, Workers: p.f.o.Workers, Version: p.f.o.Version, Balances: op})
		if err != nil {
			return nil, err
		}
		if lp != nil {
			req.Missing = append(req.Missing, lp.Requirements.Missing...)
			req.Inputs = append(req.Inputs, lp.Requirements.Inputs...)
			req.Capabilities = append(req.Capabilities, lp.Requirements.Capabilities...)
		}
	}
	// The plans' notices must remain readable after scratch is removed. File and
	// Dir are retained only as provenance; callers consume metadata, not paths.
	notices := map[string]string{}
	for _, pl := range pr.plans {
		if unvetted, note := pl.Notice(); unvetted {
			notices[pl.Regime] = note
		}
	}
	settings := map[string][]compile.SettingValue{}
	scopes := map[string]compile.ScopeMembers{}
	for _, pl := range pr.plans {
		values, err := compile.EffectiveSettings(pr.setup, pl, pr.model)
		if err != nil {
			return nil, err
		}
		settings[pl.Regime] = values
		selected, err := compile.EffectiveScope(pr.setup, pl, pr.model.Structure(), pr.model.Lines())
		if err != nil {
			return nil, err
		}
		scopes[pl.Regime] = selected
	}
	rf := requirementsOf(req, &rungraph.Report{})
	restoreRequirementPaths(rf.Entries, pr.w)
	raw, err := rf.bytes()
	if err != nil {
		return nil, err
	}
	entries, err := DecodeRequirementEntries(raw)
	if err != nil {
		return nil, err
	}
	return &Inspection{RequirementEntries: entries, Scopes: scopes, Structure: pr.model.Structure(), Settings: settings, Notices: notices, Nodes: g.Nodes(), Aliases: g.Aliases(), Plans: pr.plans, Requirements: req}, nil
}

// PreviewRequirementEntries compiles the immutable input snapshot without
// projecting policies or writing results. Runtime findings remain the run's.
func (p *Period) PreviewRequirementEntries() ([]RequirementEntry, error) {
	view, err := p.InspectForDisplay()
	if err != nil {
		return nil, err
	}
	return view.RequirementEntries, nil
}
