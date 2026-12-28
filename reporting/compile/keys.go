package compile

// Plan keys the compiler does not act on are named, never silent
// (VB01_11d): each is a Missing entry of kind KindPlanKey whose name says
// the key, and its step is not computed. The audit,
// TestEveryPlanKeyActsOrIsNamed, holds every key plan.AcceptedKeys lists to
// acting (a test of its effect) or to being named here. Also here: the
// rolled snapshot's node (source: rolled), a sum_no_offset's deficits and
// the entity year end grouping reads.

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// KindPlanKey is the Missing kind of a plan key the compiler does not act
// on: its Name is "<key>: <value> (<why>)".
const KindPlanKey = "plan key"

// keyChecks names the step's keys the compiler does not act on (before its
// nodes are built). A snapshot, derived or compose step is then missing; a
// run step keeps its LCF nodes and its own nodes say not computed (a hole,
// as a named scenario set), so the lines still run for the steps sharing
// them.
func (c *compiler) keyChecks(fs *fstep) {
	s := fs.s
	if reads := s.RungReads(); len(reads) > 0 && fs.b.plan.Ladder != plan.LadderInClose {
		c.markMissing(fs, KindPlanKey, strings.Join(reads, ", ")+" (a step reads the analysis of change only in a plan with ladder: "+plan.LadderInClose+")")
		return
	}
	switch s.Kind {
	case plan.KindSnapshot:
		sn := s.Snapshot
		switch {
		case sn.Shocks != "" && sn.Source == "market" && len(sn.ShockSets) == 0 && !c.hasShockSets():
			c.markMissing(fs, KindPlanKey, "shocks: "+sn.Shocks+" (the market snapshot has no shock_sets: a run step's scenarios: "+fs.s.ID+".shocks takes every shock of the market snapshot, VB01_11c)")
		case sn.Shocks != "" && sn.Source != "market":
			c.markMissing(fs, KindPlanKey, "shocks: "+sn.Shocks+" (shocks name a shock set of a market snapshot, not of a "+sn.Source+" snapshot)")
		case sn.Set != "":
			c.markMissing(fs, KindPlanKey, "set: "+sn.Set+" (a named table set on a snapshot is not built)")
		case sn.Overlay != "" && sn.Source != "assumptions":
			c.markMissing(fs, KindPlanKey, "overlay: "+filepath.Base(sn.Overlay)+" (an overlay acts on an assumptions snapshot only, not on "+sn.Source+")")
		case len(sn.Curves) > 0 && sn.Source != "market":
			c.markMissing(fs, KindPlanKey, "curves: on a "+sn.Source+" snapshot (curves are a market snapshot's)")
		case len(sn.Curves) > 0:
			c.checkCurves(fs)
		case sn.Source == "rolled":
			c.checkRolled(fs)
		}
	case plan.KindRun:
		ru := s.Run
		if ru.Flavor == "risk_neutral" {
			c.keyHole(fs, "flavor: risk_neutral (risk-neutral runs are not built yet: "+fs.id+")")
		}
		if ru.Assumptions != "" {
			if t, _ := c.refStep(fs, ru.Assumptions); t == nil || t.s.Snapshot == nil || t.s.Snapshot.Source != "assumptions" {
				c.keyHole(fs, "assumptions: "+ru.Assumptions+" (not an assumptions snapshot step)")
			}
		}
		if ru.Assets != "" {
			if t, part := c.refStep(fs, ru.Assets); t == nil || part != "" || t.s.Snapshot == nil || t.s.Snapshot.Source != "holdings" {
				c.keyHole(fs, "assets: "+ru.Assets+" (not a holdings snapshot step)")
			}
		}
	case plan.KindDerived:
		if s.Derived.Sticky {
			c.checkSticky(fs)
		}
	case plan.KindCompose:
		co := s.Compose
		switch {
		case co.Rules != "":
			c.markMissing(fs, KindPlanKey, "rules: "+filepath.Base(co.Rules)+" (a rule-driven balance is not built)")
		case len(co.Reads) > 0:
			c.markMissing(fs, KindPlanKey, "reads: "+strings.Join(co.Reads, ", ")+" (a compose reading named parts is not built)")
		case co.AllocateTo != "" && co.Fn != "allocate" && co.Fn != "allocate_nonnegative" && co.Fn != "allocate_positive":
			c.markMissing(fs, KindPlanKey, "allocate_to: "+co.AllocateTo+" (allocate_to belongs to fn: allocate)")
		case co.AllocateTo != "" && co.AllocateTo != "block":
			c.markMissing(fs, KindPlanKey, "allocate_to: "+co.AllocateTo+" (allocate splits to blocks only)")
		}
	}
}

// keyHole names a run step's key and makes its own nodes not computed.
func (c *compiler) keyHole(fs *fstep, name string) {
	c.req.Missing = append(c.req.Missing, Missing{Basis: fs.b.name, Step: fs.id, Name: name, Kind: KindPlanKey})
	if fs.hole == "" {
		fs.hole = KindPlanKey + " " + name + " is not available"
	}
}

// markHoleNode lists a run step's own node in its plan key requirements.
func (c *compiler) markHoleNode(fs *fstep, id string) {
	for i := range c.req.Missing {
		if m := &c.req.Missing[i]; m.Basis == fs.b.name && m.Step == fs.id && m.Kind == KindPlanKey {
			m.Nodes = append(m.Nodes, id)
		}
	}
}

// hasShockSets: the market snapshot the inputs name loads and has
// shock_sets: (VB01_12f), so a snapshot step's shocks: <set> makes
// <step>.shocks that set. With none, or a snapshot that does not load (its
// readers say why), shocks: does nothing and is named.
func (c *compiler) hasShockSets() bool {
	if len(c.in.Files["market"]) == 0 {
		return false
	}
	snap, _, why := c.snapshot("shocks")
	return why == "" && len(snap.ShockSets) > 0
}

// checkCurves: every curve a market snapshot lists is in the market
// snapshot file; one that is not is a requirement.
func (c *compiler) checkCurves(fs *fstep) {
	files := c.in.Files["market"]
	if len(files) == 0 {
		return // the snapshot node says no market snapshot is named
	}
	snap, err := c.loadSnapshot(files[0])
	if err != nil {
		c.requireInputRef(fs, "file", files[0], fs.memberContext, c.refuse(fmt.Sprintf("market snapshot %s does not load: %v", filepath.Base(files[0]), err), files[0], err))
		return
	}
	for _, name := range fs.s.Snapshot.Curves {
		resolved, why := resolveCurveSetting(name, fs.settings)
		if why != "" {
			c.requireInputRef(fs, "setting", strings.TrimPrefix(name, "setting."), fs.memberContext, why)
			return
		}
		name = resolved
		if _, err := snap.Curve(name); err != nil {
			c.requireInputRef(fs, "curve", name, fs.memberContext, fmt.Sprintf("curve %s is not in the market snapshot %s", name, filepath.Base(files[0])))
			return
		}
	}
}

// checkSticky: sticky: true is a grouping step's, and its rule set must be
// sticky (projection.UnitRules.Sticky: records keep their carried unit).
func (c *compiler) checkSticky(fs *fstep) {
	if fs.s.Derived.Fn != "group" {
		c.markMissing(fs, KindPlanKey, "sticky: true on fn "+fs.s.Derived.Fn+" (sticky belongs to a grouping step, fn: group)")
		return
	}
	u, err := c.loadUnitRules(fs)
	if err != nil {
		return // the grouping node says why
	}
	if !u.Sticky() {
		c.markMissing(fs, KindPlanKey, "sticky: true (the rule set "+u.Name+" is not sticky: say sticky: true in it)")
	}
}

// checkRolled: a rolled snapshot rolls the model's own run (runner.Model.Roll)
// at month: a whole number of months; from: must name a run step that is
// that run (no scenario set, overlay, assumptions, stresses, gross or
// scope) and has no solve (the roll carries the liabilities only).
func (c *compiler) checkRolled(fs *fstep) {
	sn := fs.s.Snapshot
	if t, err := strconv.Atoi(sn.Month); err != nil || t <= 0 {
		c.markMissing(fs, KindPlanKey, "month: "+sn.Month+" (a rolled snapshot's month is a whole number of months above 0)")
		return
	}
	t, _ := c.refStep(fs, sn.From)
	if t == nil || t.s.Run == nil {
		c.markMissing(fs, KindPlanKey, "from: "+sn.From+" (not a run step of this plan)")
		return
	}
	ru := t.s.Run
	var why []string
	if ru.Scenarios != "" {
		why = append(why, "scenarios")
	}
	if ru.LiabilityOverlay != "" && ru.LiabilityOverlay != "none" {
		why = append(why, "liability_overlay")
	}
	if ru.Assumptions != "" {
		why = append(why, "assumptions")
	}
	if len(ru.Stresses) > 0 || t.s.Per == "stress" {
		why = append(why, "stresses")
	}
	if ru.Reinsurance == "gross" {
		why = append(why, "reinsurance: gross")
	}
	if len(t.s.Scope) > 0 {
		why = append(why, "scope")
	}
	var parts []string
	if len(why) > 0 {
		parts = append(parts, "only the model's own run rolls; "+strings.Join(why, ", ")+" not carried")
	}
	if ru.Solve != nil {
		parts = append(parts, "the solve is not carried: the roll carries the liabilities only")
	}
	if len(parts) > 0 {
		c.markMissing(fs, KindPlanKey, "from: "+sn.From+" ("+strings.Join(parts, "; ")+")")
		return
	}
	if c.in.Blobs == nil || c.in.Work == "" {
		c.markMissing(fs, "engine", "rolled snapshot outside a period (no blob store for its files)")
	}
}

// RolledFile is a rolled snapshot's file stored as a blob: the line ("" for
// the scenarios), its role (inforce, layout, scenarios), its name under
// rolled/ and its hash.
type RolledFile struct {
	Line, Role, Name string
	Hash             store.Hash
}

// rolledNode rolls the model's run to month t (runner.Model.Roll, the call
// the analysis of change's expected rung makes) under the period's work
// folder and outputs the rolled files as blobs; the Snapshot hash names
// them all. A roll the engine refuses is not computed, with its reason.
func (c *compiler) rolledNode(fs *fstep, id string, emit emitter) (string, error) {
	t, _ := strconv.Atoi(fs.s.Snapshot.Month)
	model, blobs := c.model, c.in.Blobs
	dir := filepath.Join(c.in.Work, "rolled_snapshots", strings.NewReplacer("/", "_", "=", "_", ":", "_").Replace(id))
	return emit(rungraph.Node{ID: id, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		ro, err := model.Roll(t, dir)
		if err != nil {
			return &Result{Scalars: []runner.Scalar{{Name: id}}, NotComputed: "not computed: rolled snapshot at month " + strconv.Itoa(t) + ": " + err.Error()}, nil
		}
		out := &Result{}
		put := func(line, role, name string, body []byte) error {
			h, _, err := blobs.Put(bytes.NewReader(body))
			if err != nil {
				return err
			}
			out.Rolled = append(out.Rolled, RolledFile{Line: line, Role: role, Name: name, Hash: h})
			return nil
		}
		for _, l := range ro.Lines {
			if err := put(l.Line, "inforce", filepath.Join(l.Line, fmt.Sprintf("inforce_t%d.csv", t)), l.Inforce); err != nil {
				return nil, err
			}
			if err := put(l.Line, "layout", filepath.Join(l.Line, fmt.Sprintf("inforce_t%d_layout.yaml", t)), l.Layout); err != nil {
				return nil, err
			}
		}
		if sc := ro.Scenarios; sc != nil {
			if err := put("", "scenarios", filepath.Join("scenarios", sc.Base+".yaml"), sc.Layout); err != nil {
				return nil, err
			}
			if err := put("", "scenarios", filepath.Join("scenarios", sc.Base+".csv"), sc.Data); err != nil {
				return nil, err
			}
		}
		parts := []string{"snapshot rolled", strconv.Itoa(t)}
		for _, f := range out.Rolled {
			parts = append(parts, f.Name, string(f.Hash))
		}
		out.Snapshot = hashText(parts...)
		if ro.Assets {
			out.Notes = append(out.Notes, "the rolled holdings are not stored: the snapshot carries the in-force and scenarios")
		}
		return out, nil
	}})
}

// heldOf is what a solve's block holds of its own, measured against what
// it requires: a sufficiency target's held amount (Required − Additional),
// else the segment's starting holdings at scale 1 (the solve scales them,
// D10: StartMarketValue / Scale; nothing required at scale 0).
func heldOf(target string, o runner.SolveOutcome) (float64, bool) {
	if target == "sufficiency" {
		return o.Required - o.Additional, true
	}
	switch {
	case o.Scale > 0:
		h := o.StartMarketValue / o.Scale
		return h, !math.IsNaN(h) && !math.IsInf(h, 0)
	case o.Scale == 0 && o.StartMarketValue == 0:
		return 0, true
	}
	return 0, false
}

// deficitNode is a sum_no_offset's deficits (runner.Deficits): for each
// member whose requirement its own account does not cover, a scalar
// "<compose>.deficit" at the member's level and owner, and a line of
// information for the requirements note (it does not block sign-off).
func (c *compiler) deficitNode(fs *fstep, id string, of, deps []string, emit emitter) (string, error) {
	name, basis := fs.id, fs.b.name
	return emit(rungraph.Node{ID: id + "/deficit", Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		r := collect(in, of)
		if r.NotComputed != "" {
			return r, nil
		}
		out := &Result{}
		for _, s := range r.Scalars {
			if _, ok := r.Held[s.Owner]; !ok {
				out.Information = append(out.Information, fmt.Sprintf("%s · %s: %s %s has no held amount (not a solve): no deficit can be shown",
					basis, name, s.Level, s.Owner))
			}
		}
		for _, d := range runner.Deficits(r.Scalars, r.Held) {
			d.Name = name + ".deficit"
			out.Scalars = append(out.Scalars, d)
			out.Information = append(out.Information, fmt.Sprintf("%s · %s: %s %s needs %s more than its account holds",
				basis, name, d.Level, d.Owner, strconv.FormatFloat(d.Value, 'f', 2, 64)))
		}
		return out, nil
	}})
}

// RunInformation are the run's lines of information for the requirements
// note, in node order: a sum_no_offset's deficits. They do not block
// sign-off. The IFRS 17 cohorts' lines on items taken as expected are
// one note (ifrs17FoldExpected), and those on claims and investment
// components are part of it (ifrs17FoldNotes).
func RunInformation(rep *rungraph.Report) []string {
	var out []string
	for _, n := range rep.Nodes {
		o, ok := rep.Output(n.ID)
		if !ok {
			continue
		}
		if r, ok := o.(*Result); ok {
			for _, line := range r.Information {
				// One line said by several nodes (an overlay's blanks under
				// each solve) is said once.
				if !slices.Contains(out, line) {
					out = append(out, line)
				}
			}
		}
	}
	if slices.ContainsFunc(out, func(s string) bool { _, _, ok := ifrs17ExpectedOf(s); return ok }) {
		out = ifrs17FoldExpected(out, ifrs17ActualsGiven(rep))
	}
	return ifrs17FoldNotes(out)
}

// yearEnd is the fiscal year end grouping reads for a line: its block's
// entity's year_end, when the entities file states it
// (projection.Entity.YearEndGiven). A model declaring no structure, a line
// in no block, or an entity with only the loader's 12-31 default has none:
// a rule set reading the fiscal year on it is a requirement, never the
// calendar year.
func (c *compiler) yearEnd(line string) (projection.MonthDay, bool) {
	st := c.model.Structure()
	if st == nil || !st.Declared {
		return projection.MonthDay{}, false
	}
	b := st.BlockOf(line)
	if b == nil {
		return projection.MonthDay{}, false
	}
	e := st.EntityOf(b)
	if e == nil || !e.YearEndGiven {
		return projection.MonthDay{}, false // the loader's 12-31 default is not a year end the entity states
	}
	t, err := time.Parse("01-02", e.YearEnd)
	if err != nil {
		return projection.MonthDay{}, false
	}
	return projection.MonthDay{Month: t.Month(), Day: t.Day()}, true
}

// fiscalLines are the lines a fiscal rule set groups that have no year end.
func (c *compiler) fiscalLines(fs *fstep) []string {
	var out []string
	for _, l := range c.model.Lines() {
		if l.Inforce == "" || !fs.scope.keepsLine(l) {
			continue
		}
		if _, ok := c.yearEnd(l.Name); !ok && !slices.Contains(out, l.Name) {
			out = append(out, l.Name)
		}
	}
	return out
}

// valuesFrom are the values a choice setting's values_from lists (the
// loader resolved the path and checked it, or it with .csv or .yaml,
// exists): a folder's file names without their extensions (dot files left
// out); a .csv file's first cell of each row (a first row whose first cell
// is "value" is a header); a .yaml file's values: list.
func valuesFrom(path string) ([]string, error) {
	var out []string
	add := func(v string) {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				add(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())))
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("values_from %s: the folder lists no values", filepath.Base(path))
		}
		return out, nil
	}
	file := path
	for _, ext := range []string{"", ".csv", ".yaml"} {
		if _, err := os.Stat(path + ext); err == nil {
			file = path + ext
			break
		}
	}
	switch strings.ToLower(filepath.Ext(file)) {
	case ".csv":
		f, err := yamlx.Open(file)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		r := yamlx.NewCSVReader(f)
		r.FieldsPerRecord = -1
		rows, err := r.ReadAll()
		if err != nil {
			return nil, fmt.Errorf("values_from %s: %w", filepath.Base(file), err)
		}
		for i, row := range rows {
			if len(row) == 0 || i == 0 && strings.TrimSpace(row[0]) == "value" {
				continue
			}
			add(row[0])
		}
	case ".yaml", ".yml":
		var doc struct {
			Values []any `yaml:"values"`
		}
		if _, err := yamlx.Load(file, &doc); err != nil {
			return nil, fmt.Errorf("values_from %s: %w", filepath.Base(file), err)
		}
		for _, v := range doc.Values {
			add(fmt.Sprint(v))
		}
	default:
		return nil, fmt.Errorf("values_from %s: a folder, a .csv or a .yaml file", filepath.Base(file))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("values_from %s lists no values", filepath.Base(file))
	}
	return out, nil
}
