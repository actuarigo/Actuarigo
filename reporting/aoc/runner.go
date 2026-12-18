package aoc

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// Runner is the analysis of change in a period's run (VB01_11b): the
// period's ladder hook (period.LadderRunner), passed in explicitly by the
// command that opens the periods (period.Options.Ladder). For each basis
// whose plan declares movements it checks the ladder settings, and with a
// signed prior adds the ladder's rungs to the period's graph; after the run
// it builds movements.csv, its defects (requirements that block sign-off)
// and the rungs' costs for run_log.txt.
type Runner struct{}

// laddered is one basis's ladder in a period's graph.
type laddered struct {
	base   *Compiled
	ladder Ladder
	rungs  []RungGraph
}

// Ladder implements period.LadderRunner.
func (Runner) Ladder(b *period.LadderBase) (*period.LadderPlan, error) {
	out := &period.LadderPlan{}
	var bases []*plan.Plan
	for _, p := range b.Plans {
		// A plan whose ladder is part of its valuation (ladder: in_close,
		// IF1b) has one with no movements too: the canonical rungs.
		if len(p.Movements) > 0 || p.Ladder == plan.LadderInClose {
			bases = append(bases, p)
		}
	}
	if len(bases) == 0 {
		return out, nil
	}
	st, err := store.Open(b.StoreDir)
	if err != nil {
		return nil, err
	}
	set, root, err := setOf(b.Inputs)
	if err != nil {
		return nil, err
	}
	val := &valuation{dir: b.Dir, model: b.Model, setup: b.Setup, plans: b.Plans, files: b.Files}
	var done []laddered
	for _, p := range bases {
		basis := p.Regime
		// The ladder's settings, checked when the period compiles: a bad
		// value is a requirement naming the setting, and the basis has no
		// analysis of change until it is fixed.
		settings := b.Setup.Settings[basis]
		if v, ok := settings[SettingFullComponents]; ok {
			if _, isBool := v.(bool); !isBool {
				out.Requirements.Inputs = append(out.Requirements.Inputs, compile.MissingInput{Basis: basis,
					What: fmt.Sprintf("reporting setup: settings: %s: %s: true or false, not %v (no analysis of change until it is)", basis, SettingFullComponents, v)})
				continue
			}
		}
		l, err := LadderOf(p, settings)
		if err != nil {
			out.Requirements.Inputs = append(out.Requirements.Inputs, compile.MissingInput{Basis: basis,
				What: fmt.Sprintf("%v (no analysis of change until it is fixed)", err)})
			continue
		}
		if b.Prior == nil {
			continue // a first period: no prior results to open from
		}
		c := &Compiled{Graph: b.Graph, Requirements: b.Requirements, Period: b.Period, st: st, inputs: set, root: root, val: val,
			o: Options{StoreDir: b.StoreDir, Work: filepath.Join(b.Work, basis), Workers: b.Workers, Version: b.Version, NoLCF: b.LCFStore == "", Balances: b.Balances}}
		rungs, err := CompileLadder(c, b.Prior, l)

		if err != nil {
			var unavailable *topologyUnavailable
			if errors.As(err, &unavailable) {
				out.Requirements.Inputs = append(out.Requirements.Inputs, compile.MissingInput{Basis: basis, What: "The analysis of change is unavailable: " + unavailable.Error()})
				continue
			}
			if runner.StatutoryRecordRefused(err) {
				out.Requirements.Inputs = append(out.Requirements.Inputs, compile.MissingInput{Basis: basis, What: "The analysis of change is unavailable: " + err.Error()})
				continue
			}
			return nil, fmt.Errorf("the analysis of change of %s: %w", basis, err)
		}
		for _, r := range rungs {
			for _, m := range r.Requirements.Missing {
				m.Step = r.Rung.Name + " rung: " + m.Step
				out.Requirements.Missing = append(out.Requirements.Missing, m)
			}
			for _, in := range r.Requirements.Inputs {
				if in.LeftOut {
					continue // the period's own records left out say it once (UC1a)
				}
				in.What = "the analysis of change's " + r.Rung.Name + " rung: " + in.What
				out.Requirements.Inputs = append(out.Requirements.Inputs, in)
			}
			out.Requirements.Capabilities = appendNew(out.Requirements.Capabilities, r.Requirements.Capabilities...)
		}
		out.Readback = append(out.Readback, ladderReadback(p, rungs, nil, nil))
		done = append(done, laddered{base: c, ladder: l, rungs: rungs})
	}
	if len(done) == 0 {
		return out, nil // no rungs: the period finishes the deferred steps, rung reads absent
	}
	// The close's steps that read the ladder, after its rungs (IF1b): each
	// read a rung's node, the opening the prior's results.
	if b.Deferred != nil {
		h, err := b.Prior.Signed()
		if err != nil {
			return nil, err
		}
		sources := map[string]compile.RungSource{}
		for _, d := range done {
			src := compile.RungSource{Prefixes: map[string]string{}, PriorResults: filepath.Join(b.Prior.Dir, period.ResultsFolder), PriorSigned: h}
			for _, r := range d.rungs {
				if r.Prefix != "" {
					src.Prefixes[r.Rung.Name] = r.Prefix
				}
			}
			sources[d.ladder.Basis] = src
		}
		req, err := b.Deferred.Finish(sources)
		if err != nil {
			return nil, fmt.Errorf("the steps reading the analysis of change: %w", err)
		}
		out.Close = &req
		for i := range done {
			done[i].base.Requirements = req
		}
	}
	out.Finish = func(rep *rungraph.Report) (*period.LadderResult, error) {
		all := &Movements{}
		var log bytes.Buffer
		readbacks := []period.LadderReadback{}
		for _, d := range done {
			m, err := BuildMovements(d.base, d.ladder, d.rungs, rep)
			if err != nil {
				return nil, fmt.Errorf("the analysis of change of %s: %w", d.ladder.Basis, err)
			}
			all.Rows = append(all.Rows, m.Rows...)
			all.Defects = append(all.Defects, m.Defects...)
			costs, err := Costs(d.rungs, rep)
			if err != nil {
				return nil, fmt.Errorf("the analysis of change of %s: %w", d.ladder.Basis, err)
			}
			for _, p := range d.base.val.plans {
				if p.Regime == d.ladder.Basis {
					readbacks = append(readbacks, ladderReadback(p, d.rungs, m.Levels, costs))
					if n := compile.OutputNotice(p); n != "" && !slices.Contains(all.Notices, d.ladder.Basis+": "+n) {
						all.Notices = append(all.Notices, d.ladder.Basis+": "+n) // P10, as balances.csv's
					}
					break
				}
			}
			fmt.Fprintf(&log, "%s: %s", d.ladder.Basis, costNotesText(costs, d.rungs))
		}
		return &period.LadderResult{Readback: readbacks, Movements: all.Bytes(), Defects: all.Defects, Log: log.String()}, nil
	}
	return out, nil
}

// costNotesText is CostText with each rung's notes (RungGraph.Notes: what
// its inputs rolled and kept, new issues counted) under its cost line.
func costNotesText(cs []Cost, rungs []RungGraph) string {
	notes := map[string][]string{}
	for _, r := range rungs {
		notes[r.Rung.Name] = append(notes[r.Rung.Name], r.Notes...)
	}
	var b strings.Builder
	b.WriteString("analysis of change, cost per rung:\n")
	for _, c := range cs {
		b.WriteString("  " + c.String() + "\n")
		for _, n := range notes[c.Rung] {
			b.WriteString("    note: " + n + "\n")
		}
	}
	return b.String()
}

func appendNew(xs []string, ys ...string) []string {
	for _, y := range ys {
		found := false
		for _, x := range xs {
			if x == y {
				found = true
			}
		}
		if !found {
			xs = append(xs, y)
		}
	}
	return xs
}
