package gui

// Remove (spec 16c): what a user added, taken out again, from one endpoint.
//
//	POST /api/remove {kind, name | path, delete_files, dry}
//
// kind is line (a product: the model's line, its <line>_nb with it, and
// its entries in every projection's lines: and every sensitivities file's
// lines:, and its IFRS 17 entries in every valuation file, with those of a
// treaty or block it leaves to no product: planValuations), generator (a scenario generator config), layout (an in-force
// or asset file format no line or portfolio uses) or inforce (a line's
// in-force file unassigned: its inforce and inforce_layout cleared). Spec
// 19 adds portfolio (the model's asset portfolio, and its entries in every
// projection's portfolios: and every sensitivity's portfolios:; refused
// where a projection lists it alone, since an empty list means every
// portfolio), strategy (a reinvestment strategy no projection or
// sensitivity uses) and asset_file (a portfolio's holdings or cash flow
// file, path, taken out of portfolio name; the data file stays). dry answers the plan the dialog
// shows: the projections and sensitivities it is removed from, the files
// the "also delete" box may delete (deletable) and why it cannot be done
// now (refused). Without dry it does it and answers the plan with the files
// it changed. Only a file the plan lists as deletable, inside the model's
// folder, is ever deleted; in-force data, layouts a line uses, tables and
// scenario files never are. Writes go through the Files seam (atomic on
// disk), the documents patched as the page saves them (emitDoc).

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

type removeReq struct {
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Path        string   `json:"path" path:"file"`
	DeleteFiles []string `json:"delete_files" path:"file"`
	Dry         bool     `json:"dry"`
}

// removePlan is what a removal does, as the dialog lists it.
type removePlan struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Projections are the projections whose lines: (or portfolios:) lose
	// the line (by name).
	Projections []string `json:"projections"`
	// Sensitivities are the sensitivities whose lines: (or portfolios:)
	// lose it.
	Sensitivities []string `json:"sensitivities"`
	// Deletable are the files the dialog's box may delete (absolute).
	Deletable []string `json:"deletable"`
	// Refused says why it cannot be removed now; empty when it can.
	Refused []string `json:"refused"`
	// UsedBy are what uses it, when that is why it is refused (one of
	// Refused, starting "used by ", says so in words): the dialog lists
	// each as a link, then UsedByFix.
	UsedBy    []removeUser `json:"used_by"`
	UsedByFix string       `json:"used_by_fix,omitempty"`
	// Changed are the files written or deleted (not on a dry run).
	Changed []string `json:"changed"`
	// Linked are a removed line's linked new-sales lines (new_sales_of),
	// removed with it; their files are kept.
	Linked []string `json:"linked"`
	// Valuations are the valuations (by name) whose files lose the removed
	// product's IFRS 17 entries: its own, and those of a treaty or block
	// no product left has.
	Valuations []string `json:"valuations"`
	// Blocks are the blocks a removed product is taken out of; Segments
	// the segments a removed portfolio is, and SegmentsGone those that held
	// nothing else, removed with it.
	Blocks       []string `json:"blocks"`
	Segments     []string `json:"segments"`
	SegmentsGone []string `json:"segments_gone"`

	model string     // the model (absolute)
	file  string     // an asset_file removal's file (absolute)
	runs  []runEdit  // the run files whose lines change
	sens  []sensEdit // the sensitivities files whose lines change
	vals  []valEdit  // the valuation files that change
	// structure are the blocks and segments files that change.
	structure []valEdit
}

// valEdit is a valuation file a removal rewrites: its path and its text
// with the entries taken out.
type valEdit struct {
	path string
	text []byte
}

// removeUser is something that uses what a removal would remove: a line,
// a portfolio, a strategy, a projection, a block or a deal (its file), by
// name.
type removeUser struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// refuseUsedBy refuses a removal because users use it: in words ("used by
// fda, term: give them another format first") and as UsedBy and UsedByFix
// ("Give them another format first.").
func (p *removePlan) refuseUsedBy(users []removeUser, fix string) {
	names := make([]string, len(users))
	for i, u := range users {
		names[i] = u.Name
		if slices.Contains([]string{"strategy", "block", "deal"}, u.Kind) {
			names[i] = u.Kind + " " + u.Name
		}
	}
	p.UsedBy = users
	p.UsedByFix = strings.ToUpper(fix[:1]) + fix[1:] + "."
	p.Refused = append(p.Refused, fmt.Sprintf("used by %s: %s", strings.Join(names, ", "), fix))
}

// themIt is "it" for one, "them" for more.
func themIt(n int) string {
	if n == 1 {
		return "it"
	}
	return "them"
}

type runEdit struct {
	path  string
	lines []string
	key   string // the run file's list: lines (when "") or portfolios
}

type sensEdit struct {
	path  string
	lines []string // the lines (or portfolios) to drop from its sensitivities
	key   string   // the sensitivities' block: lines (when "") or portfolios
}

func newRemovePlan(kind, name string) *removePlan {
	return &removePlan{Kind: kind, Name: name, Projections: []string{}, Sensitivities: []string{}, Deletable: []string{}, Refused: []string{}, UsedBy: []removeUser{}, Changed: []string{}, Linked: []string{}, Valuations: []string{}, Blocks: []string{}, Segments: []string{}, SegmentsGone: []string{}}
}

// planHead starts a plan on the model, refused while a run is in progress
// when whileRunning is false.
func (s *Server) planHead(kind, name string, whileRunning bool) (*removePlan, error) {
	plan := newRemovePlan(kind, name)
	plan.model = s.modelPath()
	if plan.model == "" {
		return nil, errNoModel
	}
	if !whileRunning && s.run.isRunning() {
		plan.Refused = append(plan.Refused, "a run is in progress: remove it when the run has finished")
	}
	return plan, nil
}

// dropFromRuns takes the names gone picks out of each projection's list
// (field; key is the run file's list, as runEdit's); a projection left
// with none is refused, refuse saying why, since an empty list means every
// one.
func (p *removePlan) dropFromRuns(list projectionsResp, files Files, field func(*runner.RunFile) []string, key string, gone func(string) bool, refuse func(proj string) string) {
	for _, pr := range list.Projections {
		rf, ok := readRunFileWith(files, pr.RunFile)
		if !ok || !slices.ContainsFunc(field(&rf), gone) {
			continue
		}
		left := slices.DeleteFunc(slices.Clone(field(&rf)), gone)
		if len(left) == 0 {
			p.Refused = append(p.Refused, refuse(pr.Name))
			continue
		}
		p.Projections = append(p.Projections, pr.Name)
		p.runs = append(p.runs, runEdit{pr.RunFile, left, key})
	}
}

// chainInto adds the files in each path's extends chain to set.
func chainInto(set map[string]bool, files Files, paths ...string) {
	for _, p := range paths {
		for _, c := range projectionChain(files, p) {
			set[c] = true
		}
	}
}

func (s *Server) remove(r *http.Request) (any, error) {
	req, err := decode[removeReq](r)
	if err != nil {
		return nil, err
	}
	var plan *removePlan
	switch req.Kind {
	case "line":
		plan, err = s.planLine(req.Name, false)
	case "inforce":
		plan, err = s.planLine(req.Name, true)
	case "generator":
		plan, err = s.planGenerator(req.Path)
	case "layout":
		plan, err = s.planLayout(req.Path)
	case "portfolio":
		plan, err = s.planPortfolio(req.Name)
	case "strategy":
		plan, err = s.planStrategy(req.Name)
	case "asset_file":
		plan, err = s.planAssetFile(req.Name, req.Path)
	default:
		err = fmt.Errorf("internal error: unknown kind %q: line, generator, layout, inforce, portfolio, strategy or asset_file", req.Kind)
	}
	if err != nil {
		return nil, err
	}
	if req.Dry {
		return plan, nil
	}
	if len(plan.Refused) > 0 {
		return nil, conflict(errors.New(strings.Join(plan.Refused, "; ")))
	}
	for _, p := range req.DeleteFiles {
		if abs, _ := filepath.Abs(p); !slices.Contains(plan.Deletable, abs) || !inside(filepath.Dir(plan.model), abs) {
			return nil, fmt.Errorf("%s is not a file this removal may delete", p)
		}
	}
	if err := s.doRemove(plan, req); err != nil {
		return nil, err
	}
	return plan, nil
}

// planLine is the plan for removing a line (unassign false) or clearing
// its in-force file (unassign true).
func (s *Server) planLine(name string, unassign bool) (*removePlan, error) {
	kind := "line"
	if unassign {
		kind = "inforce"
	}
	plan, err := s.planHead(kind, name, false)
	if err != nil {
		return nil, err
	}
	lines, err := projectionLines(plan.model)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(lines, func(l lineForm) bool { return l.Name == name })
	if i < 0 {
		return nil, fmt.Errorf("the model has no product %s", name)
	}
	line := lines[i]
	if unassign {
		if line.Inforce == "" && line.InforceLayout == "" {
			plan.Refused = append(plan.Refused, name+" has no in-force file")
		}
		s.planRunsUnassign(plan, lines, name)
		return plan, nil
	}
	gone := []string{name, name + "_nb"} // and the old form's line
	plan.Linked = []string{}
	for _, l := range lines {
		if l.NewSalesOf == name {
			plan.Linked = append(plan.Linked, l.Name)
			gone = append(gone, l.Name)
		}
	}
	list := s.projections()
	plan.dropFromRuns(list, s.files(), func(rf *runner.RunFile) []string { return rf.Lines }, "",
		func(n string) bool { return slices.Contains(gone, n) },
		func(proj string) string {
			return fmt.Sprintf("projection %s runs only %s: remove that projection, or add another product to it, first", proj, name)
		})
	others := map[string]bool{} // files another line or a sensitivity left reads
	for _, f := range s.sensFilesOf(list) {
		got, err := runner.LoadSensitivities(f)
		if err != nil {
			if slices.Contains(sensMentions(s.files(), f), name) {
				plan.Refused = append(plan.Refused, fmt.Sprintf("%s does not load (%v): fix it first", filepath.Base(f), err))
			}
			continue
		}
		var drop []string
		for _, x := range got {
			for _, l := range x.LineOrder {
				if slices.Contains(gone, l) {
					continue
				}
				chainInto(others, s.files(), x.Lines[l], x.Plans[l])
			}
			if !slices.ContainsFunc(x.LineOrder, func(n string) bool { return slices.Contains(gone, n) }) {
				continue
			}
			left := slices.DeleteFunc(slices.Clone(x.LineOrder), func(n string) bool { return slices.Contains(gone, n) })
			if len(left) == 0 && x.Financials == "" && x.AllLines == "" {
				plan.Refused = append(plan.Refused, fmt.Sprintf("sensitivity %s changes only %s: remove it on Sensitivities first", x.Name, name))
				continue
			}
			plan.Sensitivities = append(plan.Sensitivities, x.Name)
			for _, l := range x.LineOrder {
				if slices.Contains(gone, l) && !slices.Contains(drop, l) {
					drop = append(drop, l)
				}
			}
		}
		if len(drop) > 0 {
			plan.sens = append(plan.sens, sensEdit{f, drop, ""})
		}
	}
	// Files only this line reads: its assumptions and treaties, when no
	// other line's files (with their extends chains) nor a sensitivity's
	// override left reads them.
	mdir := filepath.Dir(plan.model)
	for _, l := range lines {
		if l.Name == name {
			continue
		}
		for _, p := range append([]string{l.Assumptions, l.StatutoryBasis, l.Nonforfeiture, l.Ledger, l.NewBusiness, l.Inforce, l.InforceLayout}, treatyPaths(l.Reinsurance)...) {
			if p == "" || p == "none" {
				continue
			}
			chainInto(others, s.files(), resolve(mdir, p))
		}
	}
	for _, p := range append([]string{line.Assumptions}, treatyPaths(line.Reinsurance)...) {
		if p == "" || p == "none" {
			continue
		}
		abs, _ := filepath.Abs(resolve(mdir, p))
		if !others[abs] && inside(mdir, abs) && s.files().Exists(abs) && !slices.Contains(plan.Deletable, abs) {
			plan.Deletable = append(plan.Deletable, abs)
		}
	}
	s.planValuations(plan, lines, gone)
	s.refuseDeals(plan, lines, gone)
	return plan, s.planStructure(plan, gone)
}

// planValuations finds the valuation files that name what a removed
// product leaves behind (the run would stop on it): the product's IFRS 17
// facts and per-product settings, and the IFRS 17 facts of a treaty no
// product left has and of a block left holding none of the model's
// products. Nothing else in a valuation file changes. A valuation file
// that cannot be edited and names the product refuses the removal.
func (s *Server) planValuations(plan *removePlan, lines []lineForm, gone []string) {
	_, vals, err := s.modelValuations(plan.model)
	if err != nil || len(vals) == 0 {
		return
	}
	mdir := filepath.Dir(plan.model)
	var edits []entityEdit
	for _, g := range gone {
		edits = append(edits, entityEdit{Kind: editLine, Name: g, Remove: true})
	}
	treatiesOf := func(l lineForm) []string {
		var out []string
		for _, p := range treatyPaths(l.Reinsurance) {
			if p == "" || p == "none" {
				continue
			}
			if ts, err := reinsurance.Load(resolve(mdir, p)); err == nil && ts != nil {
				for _, t := range ts.Treaties {
					if t != nil {
						out = append(out, t.Name)
					}
				}
			}
		}
		return out
	}
	kept := map[string]bool{}
	for _, l := range lines {
		if !slices.Contains(gone, l.Name) {
			for _, t := range treatiesOf(l) {
				kept[t] = true
			}
		}
	}
	seen := map[string]bool{}
	for _, l := range lines {
		if !slices.Contains(gone, l.Name) {
			continue
		}
		for _, t := range treatiesOf(l) {
			if !kept[t] && !seen[t] {
				seen[t] = true
				edits = append(edits, entityEdit{Kind: editTreaty, Name: t, Remove: true})
			}
		}
	}
	// A block holding products (as IFRS 17's cohorts read it) only
	// removed ones.
	if set, _, err := s.parsed.settings(plan.model); err == nil && set.Structure != nil {
		held, had := map[string]bool{}, map[string]bool{}
		for _, l := range set.Lines {
			b, _, declared := compile.IFRS17CohortPlace(set.Structure, l.Name)
			switch {
			case !declared:
			case slices.Contains(gone, l.Name):
				had[b] = true
			default:
				held[b] = true
			}
		}
		for _, b := range slices.Sorted(maps.Keys(had)) {
			if !held[b] {
				edits = append(edits, entityEdit{Kind: editIFRS17Block, Name: b, Remove: true})
			}
		}
	}
	for _, v := range vals {
		path, _ := filepath.Abs(resolve(mdir, v.File))
		raw, err := s.files().Read(path)
		if err != nil {
			continue // a valuation file not found stops its run as it is
		}
		text, changed, err := setupText(raw, edits)
		if err != nil {
			if slices.ContainsFunc(gone, func(g string) bool { return strings.Contains(string(raw), g) }) {
				plan.Refused = append(plan.Refused, fmt.Sprintf("valuation %s does not load (%v): fix it first", v.Name, err))
			}
			continue
		}
		if changed {
			plan.Valuations = append(plan.Valuations, v.Name)
			plan.vals = append(plan.vals, valEdit{path, text})
		}
	}
}

// planRunsUnassign keeps a line whose in-force file is cleared out of the
// runs (the page's leaveOutOfRuns rule): a run file that runs every line
// (lines: [], and no entities: or blocks:) names the others, one that
// lists it with others drops it.
// A run file listing it alone is left: an empty list would run every line,
// and the run says the line has no in-force file.
func (s *Server) planRunsUnassign(plan *removePlan, lines []lineForm, name string) {
	var all []string
	for _, l := range lines {
		if l.Name != name {
			all = append(all, l.Name)
		}
	}
	for _, p := range s.projections().Projections {
		rf, ok := readRunFileWith(s.files(), p.RunFile)
		if !ok {
			continue
		}
		var left []string
		switch {
		case len(rf.Lines) == 0 && len(rf.Entities)+len(rf.Blocks) > 0:
			// A selection by entity or block stays living: no lines: is
			// written beside it (the union would run the others' entities'
			// products); the run leaves out a product with no in-force file.
			continue
		case len(rf.Lines) == 0 && len(all) > 0:
			left = all
		case len(rf.Lines) > 1 && slices.Contains(rf.Lines, name):
			left = slices.DeleteFunc(slices.Clone(rf.Lines), func(n string) bool { return n == name })
		default:
			continue
		}
		plan.Projections = append(plan.Projections, p.Name)
		plan.runs = append(plan.runs, runEdit{p.RunFile, left, ""})
	}
}

// sensMentions are the line names a sensitivities file that does not load
// seems to name: every key of a lines: block, read from the text.
func sensMentions(files Files, path string) []string {
	raw, err := files.Read(path)
	if err != nil {
		return nil
	}
	var out []string
	_, _ = dropSensitivityLines(raw, func(l string) bool { out = append(out, l); return false })
	return out
}

// planGenerator is the plan for removing a scenario generator config in
// the model's scenarios folder: the config only, never what it generated.
func (s *Server) planGenerator(path string) (*removePlan, error) {
	plan, err := s.planHead("generator", filepath.Base(path), true)
	if err != nil {
		return nil, err
	}
	abs, _ := filepath.Abs(path)
	raw, err := s.files().Read(abs)
	if err != nil {
		return nil, err
	}
	if !inside(filepath.Dir(plan.model), abs) || upgrade.Kind(raw) != upgrade.KindGenerator {
		return nil, fmt.Errorf("%s is not a generator of this model", path)
	}
	s.gen.mu.Lock()
	busy := s.gen.running && s.gen.path == abs
	s.gen.mu.Unlock()
	if busy {
		plan.Refused = append(plan.Refused, "it is generating: remove it when the generation has finished")
	}
	plan.Deletable = append(plan.Deletable, abs)
	return plan, nil
}

// planLayout is the plan for removing an in-force layout no line or sales mix uses.
func (s *Server) planLayout(path string) (*removePlan, error) {
	plan, err := s.planHead("layout", filepath.Base(path), true)
	if err != nil {
		return nil, err
	}
	lines, err := projectionLines(plan.model)
	if err != nil {
		return nil, err
	}
	abs, _ := filepath.Abs(path)
	if slices.Contains(assetLayoutsIn(filepath.Dir(plan.model)), abs) {
		return s.planAssetLayout(plan, abs)
	}
	i := slices.IndexFunc(describeLayouts(&s.parsed, filepath.Dir(plan.model), lines), func(l layoutInfo) bool { return l.Path == abs })
	if i < 0 || !inside(filepath.Dir(plan.model), abs) {
		return nil, fmt.Errorf("%s is not an in-force file format of this model", path)
	}
	users := s.inforceFormatUsers(plan.model, lines, abs)
	if len(users) > 0 {
		plan.refuseUsedBy(users, "give "+themIt(len(users))+" another format first")
	}
	plan.Deletable = append(plan.Deletable, abs)
	return plan, nil
}

// doRemove carries a plan out: the model's line, the run files' and the
// sensitivities files' lines, then the files to delete.
func (s *Server) doRemove(plan *removePlan, req removeReq) error {
	// The structure files first: with a name taken out of them the model
	// still loads, and with only the model written it would not.
	if len(plan.structure) > 0 {
		var changes []yamlx.FileChange
		for _, e := range plan.structure {
			changes = append(changes, yamlx.FileChange{Path: e.path, Data: e.text})
			plan.Changed = append(plan.Changed, e.path)
		}
		if err := yamlx.WriteFileSet(s.files(), changes); err != nil {
			return err
		}
	}
	switch plan.Kind {
	case "line", "inforce":
		err := s.changeDoc(docProjection, plan.model, func(v map[string]any) {
			items, _ := v["lines_of_business"].([]any)
			var out []any
			for _, it := range items {
				m, _ := it.(map[string]any)
				if m == nil || (m["name"] != plan.Name && !(plan.Kind == "line" && slices.Contains(plan.Linked, fmt.Sprint(m["name"])))) {
					out = append(out, it)
					continue
				}
				if plan.Kind == "inforce" {
					m["inforce"], m["inforce_layout"] = "", ""
					out = append(out, m)
				}
			}
			if out == nil {
				out = []any{}
			}
			v["lines_of_business"] = out
		})
		if err != nil {
			return err
		}
		plan.Changed = append(plan.Changed, plan.model)
		if err := s.editRunsAndSensitivities(plan); err != nil {
			return err
		}
		for _, e := range plan.vals {
			if err := s.files().Write(e.path, e.text); err != nil {
				return err
			}
			plan.Changed = append(plan.Changed, e.path)
		}
	case "portfolio", "strategy", "asset_file":
		if err := s.removeAsset(plan); err != nil {
			return err
		}
		if err := s.editRunsAndSensitivities(plan); err != nil {
			return err
		}
	case "generator", "layout":
		req.DeleteFiles = plan.Deletable
	}
	for _, p := range req.DeleteFiles {
		abs, _ := filepath.Abs(p)
		if err := s.files().Remove(abs); err != nil {
			return err
		}
		plan.Changed = append(plan.Changed, abs)
	}
	return nil
}

// editRunsAndSensitivities writes a plan's run files' lists and drops its
// sensitivities' entries.
func (s *Server) editRunsAndSensitivities(plan *removePlan) error {
	for _, e := range plan.runs {
		key := e.key
		if key == "" {
			key = "lines"
		}
		if err := s.changeDoc(docRun, e.path, func(v map[string]any) {
			l := make([]any, len(e.lines))
			for i, n := range e.lines {
				l[i] = n
			}
			v[key] = l
		}); err != nil {
			return err
		}
		plan.Changed = append(plan.Changed, e.path)
	}
	for _, e := range plan.sens {
		if err := s.dropSensitivities(e); err != nil {
			return err
		}
		plan.Changed = append(plan.Changed, e.path)
	}
	return nil
}

// changeDoc opens a document, changes its values and saves it as the page
// does: the changed keys patched into the file's text.
// A run file that does not exist is not written (mayWriteRunFile): the
// change has nothing to change.
func (s *Server) changeDoc(kind docKind, path string, change func(map[string]any)) error {
	text, err := s.changedDocText(kind, path, change)
	if errors.Is(err, errNoRunFile) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.files().Write(path, text)
}

// changedDocText is changeDoc's text, written nowhere: a save of several
// files checks every one before writing any (yamlx.WriteFileSet).
// A run file that does not exist is refused (errNoRunFile).
func (s *Server) changedDocText(kind docKind, path string, change func(map[string]any)) ([]byte, error) {
	if kind == docRun {
		if err := s.mayWriteRunFile(path, false); err != nil {
			return nil, err
		}
	}
	d, err := s.loadDoc(kind, path, "")
	if err != nil {
		return nil, err
	}
	req := docReq{Kind: kind, Path: path, Values: d.Values}
	if s.overridesMode(kind, path) && d.ExtendsPath != "" {
		// A file that extends another keeps writing only what it sets,
		// and what the change sets.
		before := jsonRoundMap(d.Values)
		change(d.Values)
		req.Extends, req.Overrides, req.Operators = d.ExtendsPath, d.Overrides, d.Operators
		for k, v := range d.Values {
			if !sameValue(before[k], jsonRound(v)) && !slices.Contains(req.Overrides, k) {
				req.Overrides = append(req.Overrides, k)
				delete(req.Operators, k)
			}
		}
	} else {
		change(d.Values)
	}
	text, _, err := s.emitDoc(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return text, nil
}

// dropSensitivities takes lines out of a sensitivities file's lines:
// blocks, in its text (comments and the other entries as they are), and
// checks the file then reads as before less those lines; else it is put
// back.
func (s *Server) dropSensitivities(e sensEdit) error {
	before, err := runner.LoadSensitivities(e.path)
	if err != nil {
		return err
	}
	raw, err := s.files().Read(e.path)
	if err != nil {
		return err
	}
	key := e.key
	if key == "" {
		key = "lines"
	}
	text, err := dropSensitivityBlock(raw, key, func(l string) bool { return slices.Contains(e.lines, l) })
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(e.path), err)
	}
	if err := s.files().Write(e.path, text); err != nil {
		return err
	}
	after, err := runner.LoadSensitivities(e.path)
	same := err == nil && len(after) == len(before)
	order := func(x runner.Sensitivity) []string {
		if key == "portfolios" {
			return x.PortfolioOrder
		}
		return x.LineOrder
	}
	for i := 0; same && i < len(after); i++ {
		want := slices.DeleteFunc(slices.Clone(order(before[i])), func(n string) bool { return slices.Contains(e.lines, n) })
		same = after[i].Name == before[i].Name && slices.Equal(order(after[i]), want)
	}
	if !same {
		s.files().Write(e.path, raw)
		return fmt.Errorf("%s: its products could not be edited here; edit it as text", filepath.Base(e.path))
	}
	return nil
}

// dropSensitivityLines removes from a sensitivities file's text the entries
// of its lines: blocks (block style) whose line drop picks, each with the
// lines under it; a lines: left empty goes too.
func dropSensitivityLines(raw []byte, drop func(line string) bool) ([]byte, error) {
	return dropSensitivityBlock(raw, "lines", drop)
}

// dropSensitivityBlock is dropSensitivityLines for any block of named
// entries (lines:, portfolios:).
func dropSensitivityBlock(raw []byte, block string, drop func(line string) bool) ([]byte, error) {
	lines := strings.Split(string(raw), "\n")
	indent := func(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }
	blank := func(l string) bool { t := strings.TrimSpace(l); return t == "" || strings.HasPrefix(t, "#") }
	var out []string
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		t := strings.TrimLeft(l, " ")
		ind := indent(l)
		if strings.HasPrefix(t, "- ") {
			t, ind = strings.TrimLeft(t[2:], " "), ind+2+len(t[2:])-len(strings.TrimLeft(t[2:], " "))
		}
		rest, ok := strings.CutPrefix(t, block+":")
		if !ok || strings.TrimSpace(uncomment(rest)) != "" {
			out = append(out, l)
			continue
		}
		// The block: every line below indented more than lines:.
		j := i + 1
		for j < len(lines) && (strings.TrimSpace(lines[j]) == "" || indent(lines[j]) > ind) {
			j++
		}
		for j > i+1 && strings.TrimSpace(lines[j-1]) == "" {
			j-- // trailing blank lines stay outside the block
		}
		var kept []string
		entries := 0
		for k := i + 1; k < j; k++ {
			e := lines[k]
			if blank(e) {
				kept = append(kept, e)
				continue
			}
			end := k + 1
			for end < j && (strings.TrimSpace(lines[end]) == "" || indent(lines[end]) > indent(e)) {
				end++
			}
			for end > k+1 && strings.TrimSpace(lines[end-1]) == "" {
				end--
			}
			key, _, _ := strings.Cut(strings.TrimSpace(e), ":")
			if !drop(strings.Trim(strings.TrimSpace(key), `"'`)) {
				kept = append(kept, lines[k:end]...)
				entries++
			}
			k = end - 1
		}
		if entries > 0 {
			out = append(out, l)
			out = append(out, kept...)
		} else if strings.HasPrefix(strings.TrimLeft(l, " "), "- ") {
			what := map[string]string{"lines": "products", "portfolios": "portfolios"}[block]
			return nil, fmt.Errorf("a sensitivity would be left without the %s it changes: remove the sensitivity first", what)
		}
		i = j - 1
	}
	return []byte(strings.Join(out, "\n")), nil
}

// uncomment is a YAML line's text before its comment.
func uncomment(s string) string {
	if i := strings.Index(s, " #"); i >= 0 {
		return s[:i]
	}
	if strings.HasPrefix(strings.TrimSpace(s), "#") {
		return ""
	}
	return s
}
