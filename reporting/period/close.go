package period

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/scenarios"
)

// ModelSources are the model's own projection file and its extends chain
// as a close's model read them (set.SourceFile, set.SourceFiles) without
// the close's model file (compile.CloseModel) at their head: what the model itself
// declares.
func ModelSources(set projection.Settings) (file string, files []string) {
	file, files = set.SourceFile, set.SourceFiles
	if strings.HasPrefix(filepath.Base(file), compile.CloseModelPrefix) && len(files) > 1 {
		return files[1], files[1:]
	}
	return file, files
}

// closeInputs are a close's valuation and model as its run reads them from
// its materialized snapshot.
type closeInputs struct {
	setup reporting.Setup
	// projection is the close's model file (compile.CloseModel); own the model's
	// own file's settings.
	projection string
	own        projection.Settings
	date       string
}

// openClose reads the close's valuation from the snapshot's copy of the
// model (meta.Valuation, else the folder's) and writes its model file; asRun
// as OpenCloseAsRun does.
func (f *Folder) openClose(w work, meta *File, asRun bool) (*closeInputs, error) {
	name := meta.Valuation
	if name == "" {
		name = f.setup.Name
	}
	open := OpenClose
	if asRun {
		open = OpenCloseAsRun
	}
	cp, setup, own, err := open(w.at(meta.Model.Projection), name, meta.ValuationDate)
	if err != nil {
		return nil, err
	}
	if !w.inside(setup.File) {
		return nil, outside(setup.File, RoleSetup)
	}
	return &closeInputs{setup: setup, projection: cp, own: own, date: meta.ValuationDate}, nil
}

// OpenClose reads the valuation named valuation of the model whose
// projection file (a close's materialized copy) is projectionFile, and
// writes the close of date's model file beside it (compile.CloseModel): the one
// way a close's run, its analysis of change's rungs and its verify load a
// close's model. own are the model's own file's settings.
func OpenClose(projectionFile, valuation, date string) (closeModel string, setup reporting.Setup, own projection.Settings, err error) {
	return openClose(projectionFile, valuation, date, LoadValuation)
}

// OpenCloseAsRun is OpenClose for a close already run (its read-back, the
// next close's analysis of change), its valuation's file read as its run
// read it (reporting.LoadSetupAsRun), whatever a run now refuses.
func OpenCloseAsRun(projectionFile, valuation, date string) (closeModel string, setup reporting.Setup, own projection.Settings, err error) {
	return openClose(projectionFile, valuation, date, loadValuationAsRun)
}

func openClose(projectionFile, valuation, date string, load func(projection.Settings, string) (reporting.Setup, error)) (closeModel string, setup reporting.Setup, own projection.Settings, err error) {
	if own, err = compile.ModelSettings(projectionFile); err != nil { // never the model's index scenarios (compile.CloseModel)
		return "", setup, own, err
	}
	if setup, err = load(own, valuation); err != nil {
		return "", setup, own, err
	}
	closeModel, err = compile.CloseModel(filepath.Dir(projectionFile), projectionFile, date, setup.HorizonYears)
	return closeModel, setup, own, err
}

// information are the close's own information lines (EB2a), each said
// once: each per-close value carried from an earlier close (§3.3), and the
// curves file's own date when it is not the close's (§3.5). No line names
// a model's valuation date: a model has none (PJ1a).
func (c *closeInputs) information(plans []*plan.Plan, carried []compile.Carried, files map[string][]string) []string {
	var out []string
	if _, from := c.setup.Market(c.date); from != "" {
		fileDate := ""
		var given []string
		if m := files[reporting.MarketKey]; len(m) > 0 {
			if snap, err := scenarios.LoadSnapshot(m[0]); err == nil {
				fileDate = snap.ValuationDate.Format(time.DateOnly)
				given = givenScenarioFiles(plans, snap)
			}
		}
		switch {
		case from != c.date && fileDate != "" && fileDate != c.date:
			out = append(out, fmt.Sprintf("Curves carried from %s (the curves file is dated %s), read as at %s.", compile.DayText(from), compile.DayText(fileDate), compile.DayText(c.date)))
		case from != c.date:
			out = append(out, fmt.Sprintf("Curves carried from %s.", compile.DayText(from)))
		case fileDate != "" && fileDate != c.date:
			out = append(out, fmt.Sprintf("The curves file is dated %s; this close reads it as at %s.", compile.DayText(fileDate), compile.DayText(c.date)))
		}
		// A scenario file named beside the curves is carried with them
		// (EF1c §5).
		if from != c.date {
			for _, f := range given {
				out = append(out, fmt.Sprintf("Scenario file %s carried from %s.", f, compile.DayText(from)))
			}
		}
	}
	for _, cv := range carried {
		out = append(out, cv.Text())
	}
	return append(out, c.heldElsewhere(plans)...)
}

// givenScenarioFiles are the scenario files the curves file gives in place
// of a set the plans' market steps build (EF1c): each one's name, once, in
// the sets' order.
func givenScenarioFiles(plans []*plan.Plan, snap *scenarios.Snapshot) []string {
	var out []string
	for _, p := range plans {
		for _, s := range p.Steps {
			if s.Snapshot == nil {
				continue
			}
			for _, name := range slices.Sorted(maps.Keys(s.Snapshot.ShockSets)) {
				set, ok := snap.ShockSet(name)
				if !ok || set.File == "" {
					continue
				}
				// Named as the run names it: by its data file.
				f := filepath.Base(set.File)
				if data, err := scenarios.InterestDataFile(set.File); err == nil {
					f = filepath.Base(data)
				}
				if !slices.Contains(out, f) {
					out = append(out, f)
				}
			}
		}
	}
	return out
}

// heldElsewhere are the close's lines on the entities an earlier valuation
// on its basis values (EB2a §5): one per entity this valuation would value,
// the last saying so when that leaves it none.
func (c *closeInputs) heldElsewhere(plans []*plan.Plan) []string {
	if len(c.setup.HeldElsewhere) == 0 {
		return nil
	}
	basis := c.setup.Regime
	for _, p := range plans {
		if p.Regime == c.setup.Regime && p.Label != "" {
			basis = p.Label
		}
	}
	mine := c.setup.Scope[c.setup.Regime].Entities
	if mine == nil && c.own.Structure != nil {
		for _, e := range c.own.Structure.Entities {
			mine = append(mine, e.Name)
		}
	}
	var out []string
	left := 0
	for _, e := range mine {
		other, held := c.setup.HeldElsewhere[e]
		if !held {
			left++
			continue
		}
		out = append(out, fmt.Sprintf("%s is valued under %s by %s, so it is left out here.", e, basis, ValuationLabel(other, c.setup.Regime)))
	}
	if left == 0 && len(out) > 0 {
		last := out[len(out)-1]
		out[len(out)-1] = strings.TrimSuffix(last, ".") + "; this valuation values no entity, so nothing runs."
	}
	return out
}
