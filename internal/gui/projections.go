package gui

// Projections (spec 14): several run files over one model. The model is the
// projection file that holds lines_of_business at the root of the current
// run file's projection chain; every Liabilities page reads and writes its
// lines. A projection is a run file in the model's folder or its
// projections/ subfolder whose projection is the model or a file extending
// it: it picks the lines (the run file's lines:), its bases, financials,
// output folder and sensitivities, and may change the model's dates,
// horizon and scenarios in a projection file of its own
// (projections/<name>.projection.yaml, extends: the model). The current
// projection is prefs.RunFile.

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// errNoModel is the answer when no model is open (MF1b: Home then shows
// the start screen, where one is opened).
var errNoModel = errors.New("No model is open. Open a model folder from Home.")

// projectionsDir is the model folder's subfolder new projections go in.
const projectionsDir = "projections"

// ownProjectionSuffix ends a projection's own projection file's name.
const ownProjectionSuffix = ".projection.yaml"

// projectionName is what a projection's name may hold (it names files).
var projectionName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// overrideKeys are the projection file's keys Settings sets for a
// projection in its own projection file (own_keys lists every key a
// hand-written one sets). The scenarios to run are not one: they are the
// run file's scenarios.
var overrideKeys = []string{"valuation_date", "horizon_years", "time_step", "cash_flow_timing", "scenarios.interest", "scenarios.index"}

// overridePathKeys are the override keys whose value is a file: the page
// sends it relative to the model's folder, the own file holds it relative
// to its own.
var overridePathKeys = []string{"scenarios.interest", "scenarios.index"}

// yamlTop reads a YAML file's top level as a map (nil when it does not read).
func yamlTop(files Files, path string) map[string]any {
	raw, err := files.Read(path)
	if err != nil {
		return nil
	}
	return yamlTopOf(raw)
}

// yamlTopOf is yamlTop on a file's bytes.
func yamlTopOf(raw []byte) map[string]any {
	var m map[string]any
	if yaml.Unmarshal(raw, &m) != nil || m == nil {
		return nil
	}
	return m
}

// projectionChain is a projection file's extends chain: the file first, the
// root last. A cycle or a file that does not read ends it.
func projectionChain(files Files, path string) []string {
	return projectionChainOf(nil, files, path)
}

// projectionChainOf is projectionChain, its files' top levels read through
// the cache c (nil: none).
func projectionChainOf(c *parseCache, files Files, path string) []string {
	var chain []string
	for p := path; p != "" && len(chain) < 32 && !slices.Contains(chain, p); {
		chain = append(chain, p)
		ext := c.top(files, p).extends
		if strings.TrimSpace(ext) == "" {
			break
		}
		p = resolve(filepath.Dir(p), strings.TrimSpace(ext))
	}
	return chain
}

// modelOf is the model of a projection file: the file nearest the root of
// its chain that holds lines_of_business, else the root. c is the cache
// the files' top levels are read through (nil: none).
func modelOf(c *parseCache, files Files, path string) string {
	chain := projectionChainOf(c, files, path)
	if len(chain) == 0 {
		return path
	}
	for i := len(chain) - 1; i >= 0; i-- {
		if c.top(files, chain[i]).hasLines {
			return chain[i]
		}
	}
	return chain[len(chain)-1]
}

// runProjectionPath is the current run file's projection, or "". A
// current run file that does not exist (no projection yet, or every one
// removed) reads the remembered model (heldModel).
func (s *Server) runProjectionPath() string {
	run := s.prefs.RunFile
	if run == "" {
		return ""
	}
	if m := s.heldModel(run); m != "" {
		return m
	}
	// loadRunFileOrDefault's Projection, through the cache.
	proj, err := s.parsed.runProjection(run)
	if errors.Is(err, os.ErrNotExist) {
		proj, err = runner.DefaultRunFile().Projection, nil
	}
	if err != nil {
		return ""
	}
	return resolve(filepath.Dir(run), proj)
}

// heldModel is the remembered model (prefs.Model) when the run file does
// not exist and sits in that model's folder or its projections/ folder;
// "" otherwise. It keeps the model open while it has no projection.
func (s *Server) heldModel(run string) string {
	m := s.prefs.Model
	if m == "" || s.files().Exists(run) || !s.files().Exists(m) {
		return ""
	}
	mdir, dir := filepath.Dir(m), filepath.Dir(run)
	if dir != mdir && dir != filepath.Join(mdir, projectionsDir) {
		return ""
	}
	return m
}

// projectionNameOf is a projection's name: its run file's name without
// .yaml. A run file beside the model is an ordinary projection, shown
// under its own name.
func projectionNameOf(run string) string {
	return strings.TrimSuffix(filepath.Base(run), ".yaml")
}

// currentName is the current projection's name, as Home lists it.
func (s *Server) currentName() string {
	return projectionNameOf(s.prefs.RunFile)
}

// modelPath is the model: the projection file holding the lines every
// Liabilities page reads and writes, whichever projection is current; "".
func (s *Server) modelPath() string {
	p := s.runProjectionPath()
	if p == "" {
		return ""
	}
	return modelOf(&s.parsed, s.files(), p)
}

// projectionRow is one projection as /api/projections lists it (Home's
// rows, their ⋯ menu, and the projection page).
type projectionRow struct {
	Name           string `json:"name"`
	RunFile        string `json:"run_file"`        // absolute
	ProjectionFile string `json:"projection_file"` // the run file's projection, absolute
	// OwnKeys are the keys the projection's own projection file sets
	// (empty when its projection is the model).
	OwnKeys       []string `json:"own_keys"`
	Lines         []string `json:"lines"` // the run file's lines: empty runs every line
	ValuationDate string   `json:"valuation_date"`
	Scenarios     string   `json:"scenarios"` // the scenarios to run
	// The scenario sets it reads, through its chain: absolute, "" for none;
	// their names (setName); OwnScenarios when a file of its own, not the
	// model, sets either.
	InterestFile     string     `json:"interest_file"`
	IndexFile        string     `json:"index_file"`
	InterestSet      string     `json:"interest_set"`
	IndexSet         string     `json:"index_set"`
	OwnScenarios     bool       `json:"own_scenarios"`
	Sensitivities    string     `json:"sensitivities"` // the sensitivities file, as written; "" for none
	SensitivitiesRun []string   `json:"sensitivities_run"`
	Out              string     `json:"out"` // absolute
	LastRun          *runFolder `json:"last_run"`
	Warning          string     `json:"warning,omitempty"`
	Current          bool       `json:"current"`
	// Editable: a run file in projections/, which can be renamed and gets
	// a projection file of its own when Settings changes the model's
	// dates; a run file beside the model edits the model itself.
	Editable  bool `json:"editable"`
	Removable bool `json:"removable"`
	// RemoveWhy says why Remove cannot be done, when it cannot.
	RemoveWhy string `json:"remove_why,omitempty"`
	rf        runner.RunFile
}

type projectionsResp struct {
	Model       string          `json:"model"`
	Projections []projectionRow `json:"projections"`
	// SharedWith lists, by run file, the other projections (by name) that
	// read the same interest rate and index scenario files.
	SharedWith map[string][]string `json:"shared_with"`
}

// runFileMark is the key every run file has, for a quick look before the
// strict read.
var runFileMark = regexp.MustCompile(`(?m)^projection:`)

// readRunFileWith reads a run file through files; ok is false when it is
// not one (strict: a projection or assumptions file is not).
func readRunFileWith(files Files, path string) (runner.RunFile, bool) {
	var rf runner.RunFile
	raw, err := files.Read(path)
	if err != nil || !runFileMark.Match(raw) {
		return rf, false
	}
	if _, err := yamlx.Parse(raw, path, &rf); err != nil {
		return rf, false
	}
	return rf, true
}

// chainValue is a top-level key's value as the chain gives it: the first
// file of the chain (the file first) that sets it; sub reads a key inside.
func chainValue(files Files, chain []string, key, sub string) string {
	v, _ := chainSource(files, chain, key, sub)
	return v
}

// chainSource is chainValue with the file that sets it ("" when none does).
func chainSource(files Files, chain []string, key, sub string) (string, string) {
	for _, p := range chain {
		v, ok := yamlTop(files, p)[key]
		if !ok {
			continue
		}
		if sub != "" {
			m, _ := v.(map[string]any)
			if v, ok = m[sub]; !ok {
				continue
			}
		}
		return fmt.Sprint(v), p
	}
	return "", ""
}

// chainFile is a key whose value is a file, as the chain gives it:
// absolute, resolved against the folder of the file that sets it; "" for
// none. own reports whether a file before the model sets it.
func chainFile(files Files, chain []string, model, key, sub string) (path string, own bool) {
	v, from := chainSource(files, chain, key, sub)
	if v = strings.TrimSpace(v); v == "" || v == "none" {
		return "", false
	}
	path, _ = filepath.Abs(resolve(filepath.Dir(from), v))
	return path, from != model && slices.Index(chain, from) < slices.Index(chain, model)
}

// setName is a scenario set's name: its layout file's name without .yaml
// and without the _interest or _index the generators add
// (scenarios/out/bma_sba_2026q3_interest.yaml is bma_sba_2026q3); "" for
// none.
func setName(path string) string {
	if path == "" {
		return ""
	}
	n := strings.TrimSuffix(filepath.Base(filepath.FromSlash(path)), ".yaml")
	for _, suf := range []string{"_interest", "_index"} {
		if t := strings.TrimSuffix(n, suf); t != n && t != "" {
			return t
		}
	}
	return n
}

// projections lists the current model's projections, the current first.
func (s *Server) projections() projectionsResp {
	files := s.files()
	cur, _ := filepath.Abs(s.prefs.RunFile)
	model := s.modelPath()
	resp := projectionsResp{Model: model, Projections: []projectionRow{}, SharedWith: map[string][]string{}}
	if model == "" {
		return resp
	}
	mdir := filepath.Dir(model)
	var cands []string
	for _, dir := range []string{mdir, filepath.Join(mdir, projectionsDir)} {
		des, err := files.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, de := range des {
			n := de.Name()
			if de.IsDir() || strings.HasPrefix(n, ".") || !strings.HasSuffix(n, ".yaml") || strings.HasSuffix(n, ownProjectionSuffix) {
				continue
			}
			cands = append(cands, filepath.Join(dir, n))
		}
	}
	// Only run files that exist are projections: a current run file not
	// saved yet (a new model's, or the place-holder kept when the last
	// projection is removed) is not listed.
	for _, path := range cands {
		rf, ok := readRunFileWith(files, path)
		if !ok {
			continue
		}
		proj := resolve(filepath.Dir(path), rf.Projection)
		chain := projectionChain(files, proj)
		i := slices.Index(chain, model)
		if i < 0 {
			continue // another model's run file
		}
		row := projectionRow{Name: projectionNameOf(path), RunFile: path, ProjectionFile: proj, rf: rf,
			OwnKeys: []string{}, Lines: append([]string{}, rf.Lines...), Sensitivities: rf.Sensitivities, SensitivitiesRun: append([]string{}, rf.SensitivitiesRun...),
			Current: path == cur, Editable: filepath.Dir(path) == filepath.Join(mdir, projectionsDir)}
		for _, p := range chain[:i] {
			if _, ok := yamlTop(files, p)["lines_of_business"]; ok {
				row.Warning = filepath.Base(p) + " defines its own products; edit it as text"
			}
		}
		if proj != model {
			for k := range yamlTop(files, proj) {
				if k != yamlx.ExtendsKey && k != "format_version" {
					row.OwnKeys = append(row.OwnKeys, k)
				}
			}
			sort.Strings(row.OwnKeys)
		}
		row.ValuationDate = chainValue(files, chain, "valuation_date", "")
		var ownI, ownX bool
		row.InterestFile, ownI = chainFile(files, chain, model, "scenarios", "interest")
		row.IndexFile, ownX = chainFile(files, chain, model, "scenarios", "index")
		row.InterestSet, row.IndexSet, row.OwnScenarios = setName(row.InterestFile), setName(row.IndexFile), ownI || ownX
		row.Scenarios = rf.Scenarios
		if row.Scenarios == "" {
			if row.Scenarios = chainValue(files, chain, "scenarios", "run"); row.Scenarios == "" {
				row.Scenarios = "1"
			}
		}
		if out := rf.Options(path).Out; out != "" {
			row.Out, _ = filepath.Abs(out)
			if rfo, ok := readRunFolder(row.Out); ok {
				s.withSpeed(&rfo)
				row.LastRun = &rfo
			}
		}
		resp.Projections = append(resp.Projections, row)
	}
	sort.SliceStable(resp.Projections, func(i, j int) bool {
		a, b := resp.Projections[i], resp.Projections[j]
		if a.Current != b.Current {
			return a.Current
		}
		return a.Name < b.Name
	})
	for _, r := range resp.Projections {
		shared := []string{}
		for _, q := range resp.Projections {
			if q.RunFile != r.RunFile && (r.InterestFile != "" || r.IndexFile != "") && q.InterestFile == r.InterestFile && q.IndexFile == r.IndexFile {
				shared = append(shared, q.Name)
			}
		}
		resp.SharedWith[r.RunFile] = shared
	}
	for i := range resp.Projections {
		r := &resp.Projections[i]
		// Any projection can be removed, the last one too: the model and
		// its products stay, and Home offers New projection.
		r.Removable = true
	}
	return resp
}

func (s *Server) getProjections(r *http.Request) (any, error) {
	return s.projections(), nil
}

// projectionsReq is a change to the projections: create (Name, Lines; a
// copy of the current), duplicate (RunFile, Name), rename (RunFile, Name),
// remove (RunFile), detach (RunFile: its empty own projection file deleted)
// or override (RunFile, Set and Unset: the model's keys the projection sets
// for itself, in its own projection file).
type projectionsReq struct {
	Action  string         `json:"action"`
	RunFile string         `json:"run_file"`
	Name    string         `json:"name"`
	Lines   []string       `json:"lines"`
	Set     map[string]any `json:"set"`
	Unset   []string       `json:"unset"`
}

func (s *Server) postProjections(r *http.Request) (any, error) {
	req, err := decode[projectionsReq](r)
	if err != nil {
		return nil, err
	}
	if err := s.changeProjections(req); err != nil {
		return nil, err
	}
	return s.projections(), nil
}

// changeProjections makes one change; every path it writes or deletes is a
// listed projection's run file, or its own projection file, in the model's
// folder or its projections/ subfolder.
func (s *Server) changeProjections(req projectionsReq) error {
	list := s.projections()
	if list.Model == "" {
		return errNoModel
	}
	mdir := filepath.Dir(list.Model)
	pdir := filepath.Join(mdir, projectionsDir)
	find := func() (*projectionRow, error) {
		abs, _ := filepath.Abs(req.RunFile)
		for i := range list.Projections {
			if list.Projections[i].RunFile == abs {
				return &list.Projections[i], nil
			}
		}
		return nil, fmt.Errorf("%s is not a projection of this model", req.RunFile)
	}
	newName := func() (string, error) {
		n := strings.TrimSpace(req.Name)
		if !projectionName.MatchString(n) {
			return "", fmt.Errorf("name %q may use only letters, digits, _ and -", n)
		}
		for _, p := range list.Projections {
			if p.Name == n {
				return "", fmt.Errorf("name %q is already used", n)
			}
		}
		if s.files().Exists(filepath.Join(pdir, n+".yaml")) || s.files().Exists(filepath.Join(pdir, n+ownProjectionSuffix)) {
			return "", fmt.Errorf("name %q is already used", n)
		}
		return n, nil
	}
	switch req.Action {
	case "create", "duplicate":
		var src *projectionRow
		if req.Action == "create" {
			for i := range list.Projections {
				if list.Projections[i].Current {
					src = &list.Projections[i]
				}
			}
			if src == nil {
				// No projection yet: start from the defaults, as a run
				// file beside the model.
				rf := runner.DefaultRunFile()
				// A default basis file the model does not have is none.
				for _, f := range []*string{&rf.Reserves, &rf.Nonforfeiture, &rf.Financials} {
					if !s.files().Exists(filepath.Join(mdir, *f)) {
						*f = "none"
					}
				}
				src = &projectionRow{RunFile: filepath.Join(mdir, "run.yaml"), ProjectionFile: list.Model, rf: rf}
			}
		} else {
			var err error
			if src, err = find(); err != nil {
				return err
			}
		}
		name, err := newName()
		if err != nil {
			return err
		}
		run := filepath.Join(pdir, name+".yaml")
		rf := movedRunFile(src.rf, filepath.Dir(src.RunFile), pdir)
		rf.Projection = relTo(pdir, list.Model)
		if req.Action == "create" {
			// A new projection runs the products ticked, never the
			// current one's entity or block (ST3b: it starts on
			// Everything in the model when every product is ticked).
			rf.Lines, rf.Entities, rf.Blocks = req.Lines, nil, nil
			if len(req.Lines) == 0 {
				rf.Portfolios = nil // every product ticked: Everything in the model
			}
		} else if src.ProjectionFile != list.Model {
			own := filepath.Join(pdir, name+ownProjectionSuffix)
			if err := s.copyOwnProjection(src.ProjectionFile, own, list.Model); err != nil {
				return err
			}
			rf.Projection = relTo(pdir, own)
		}
		base := src.Out
		if src.Editable && filepath.Base(base) == src.Name {
			base = filepath.Dir(base) // a projection's own folder: its sibling
		}
		if base == "" {
			base = filepath.Join(mdir, "..", "output")
		}
		rf.Out = relTo(pdir, filepath.Join(base, name))
		if err := s.createRunFile(run, rf); err != nil {
			return err
		}
		if req.Action == "create" {
			s.prefs.RunFile = run
			s.savePrefs()
		}
		return nil
	case "rename":
		p, err := find()
		if err != nil {
			return err
		}
		name, err := newName()
		if err != nil {
			return err
		}
		if !p.Editable {
			// Beside the model (the base): renamed where it is, so it
			// still edits the model's own dates.
			run := filepath.Join(mdir, name+".yaml")
			if s.files().Exists(run) {
				return fmt.Errorf("name %q is already used: %s exists", name, run)
			}
			if err := s.createRunFile(run, p.rf); err != nil {
				return err
			}
			if err := s.files().Remove(p.RunFile); err != nil {
				return err
			}
			if p.Current {
				s.prefs.RunFile = run
				s.savePrefs()
			}
			return nil
		}
		run := filepath.Join(pdir, name+".yaml")
		rf := p.rf
		var oldOwn string
		if s.ownFile(p, list.Model) {
			if filepath.Base(p.ProjectionFile) == p.Name+ownProjectionSuffix && filepath.Dir(p.ProjectionFile) == pdir {
				own := filepath.Join(pdir, name+ownProjectionSuffix)
				raw, err := s.files().Read(p.ProjectionFile)
				if err != nil {
					return err
				}
				if err := s.files().Write(own, raw); err != nil {
					return err
				}
				oldOwn, rf.Projection = p.ProjectionFile, relTo(pdir, own)
			}
		}
		if err := s.createRunFile(run, rf); err != nil {
			return err
		}
		if err := s.files().Remove(p.RunFile); err != nil {
			return err
		}
		if oldOwn != "" {
			s.files().Remove(oldOwn)
		}
		if p.Current {
			s.prefs.RunFile = run
			s.savePrefs()
		}
		return nil
	case "remove":
		p, err := find()
		if err != nil {
			return err
		}
		if err := s.files().Remove(p.RunFile); err != nil {
			return err
		}
		// Its own projection file goes with it, unless another reads it
		// or it is a hand-written one holding products (read-only).
		if s.ownFile(p, list.Model) && !sharedOwn(list, p) && p.Warning == "" {
			s.files().Remove(p.ProjectionFile)
		}
		if p.Current {
			// The run file beside the model, else the first left; with
			// none left, a place-holder beside the model that is not
			// written, the model remembered (heldModel).
			next := ""
			for _, q := range list.Projections {
				if q.RunFile != p.RunFile && (next == "" || !q.Editable) {
					next = q.RunFile
				}
			}
			if next == "" {
				next = s.placeholderRun(mdir)
				s.prefs.Model = list.Model
			}
			s.prefs.RunFile = next
			s.savePrefs()
		}
		return nil
	case "detach":
		p, err := find()
		if err != nil {
			return err
		}
		if !s.ownFile(p, list.Model) {
			return fmt.Errorf("%s has no projection file of its own", p.Name)
		}
		if len(p.OwnKeys) > 0 {
			return fmt.Errorf("%s still changes %s: revert them first", filepath.Base(p.ProjectionFile), strings.Join(p.OwnKeys, ", "))
		}
		return s.detach(p, list)
	case "override":
		p, err := find()
		if err != nil {
			return err
		}
		return s.override(p, list, req.Set, req.Unset)
	}
	return fmt.Errorf("unknown action %q", req.Action)
}

// ownFile reports whether a projection's projection is a file of its own
// the GUI may write or delete: a *.projection.yaml in the model's folder or
// its projections/ subfolder, not the model.
func (s *Server) ownFile(p *projectionRow, model string) bool {
	mdir := filepath.Dir(model)
	dir := filepath.Dir(p.ProjectionFile)
	return p.ProjectionFile != model && strings.HasSuffix(p.ProjectionFile, ownProjectionSuffix) &&
		(dir == mdir || dir == filepath.Join(mdir, projectionsDir))
}

// sharedOwn reports whether another projection reads p's projection file.
func sharedOwn(list projectionsResp, p *projectionRow) bool {
	for _, q := range list.Projections {
		if q.RunFile != p.RunFile && q.ProjectionFile == p.ProjectionFile {
			return true
		}
	}
	return false
}

// detach deletes a projection's own projection file and points its run
// file back at the model.
func (s *Server) detach(p *projectionRow, list projectionsResp) error {
	rf := p.rf
	rf.Projection = relTo(filepath.Dir(p.RunFile), list.Model)
	if err := s.writeRunFile(p.RunFile, rf); err != nil {
		return err
	}
	if !sharedOwn(list, p) {
		return s.files().Remove(p.ProjectionFile)
	}
	return nil
}

// override sets (set) and reverts (unset) the model's keys a projection in
// projections/ changes for itself, in its own projection file: written,
// with the run file pointed at it, when the first is set; deleted, with the
// run file pointed back at the model, when the last is reverted.
func (s *Server) override(p *projectionRow, list projectionsResp, set map[string]any, unset []string) error {
	if !p.Editable {
		return fmt.Errorf("%s edits the model's dates itself: only a projection in the %s folder has its own", p.Name, projectionsDir)
	}
	if p.Warning != "" {
		return errors.New(p.Warning)
	}
	for k := range set {
		if !slices.Contains(overrideKeys, k) {
			return fmt.Errorf("%s is not a key a projection sets for itself", k)
		}
	}
	pdir := filepath.Dir(p.RunFile)
	own, write := p.ProjectionFile, false
	var raw []byte
	if s.ownFile(p, list.Model) {
		var err error
		if raw, err = s.files().Read(own); err != nil {
			return err
		}
	} else if p.ProjectionFile == list.Model {
		if len(set) == 0 {
			return nil // nothing of its own, and none to write
		}
		own, write = filepath.Join(pdir, p.Name+ownProjectionSuffix), true
		if s.files().Exists(own) {
			return fmt.Errorf("%s already exists", own)
		}
		raw = []byte("extends: " + yamlString(relTo(pdir, list.Model)) + "\n")
	} else {
		return fmt.Errorf("%s reads %s, which the GUI does not write: edit it as text", p.Name, p.ProjectionFile)
	}
	patch, err := yamlx.NewPatch(raw)
	if err != nil {
		return err
	}
	mdir := filepath.Dir(list.Model)
	for _, k := range overrideKeys {
		if _, ok := set[k]; !ok {
			continue
		}
		var text string
		var err error
		if slices.Contains(overridePathKeys, k) {
			text, err = overridePath(set[k], mdir, pdir)
		} else {
			text, err = overrideValue(set[k])
		}
		if err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
		if err := patch.Set(k, func(string) string { return " " + text }, overrideKeys); err != nil {
			return err
		}
	}
	for _, k := range unset {
		if slices.Contains(overrideKeys, k) && patch.Has(k) {
			if err := patch.Delete(k); err != nil {
				return err
			}
		}
	}
	text := patch.Bytes()
	if len(text) > 0 && text[len(text)-1] != '\n' {
		text = append(text, '\n')
	}
	var left map[string]any
	yaml.Unmarshal(text, &left)
	delete(left, yamlx.ExtendsKey)
	delete(left, "format_version")
	if len(left) == 0 {
		if write {
			return nil
		}
		p.OwnKeys = nil
		return s.detach(p, list)
	}
	if err := s.files().Write(own, text); err != nil {
		return err
	}
	if write {
		rf := p.rf
		rf.Projection = relTo(pdir, own)
		return s.writeRunFile(p.RunFile, rf)
	}
	return nil
}

// isoDate is a YYYY-MM-DD date.
var isoDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// overrideValue writes a value from the page as YAML.
func overrideValue(v any) (string, error) {
	switch x := v.(type) {
	case string:
		if strings.TrimSpace(x) == "" {
			return "", errors.New("blank")
		}
		if isoDate.MatchString(x) {
			return x, nil // as the model writes a date
		}
		return yamlString(x), nil
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), nil
	case bool:
		return strconv.FormatBool(x), nil
	}
	return "", fmt.Errorf("cannot write %v", v)
}

// overridePath writes a file from the page (relative to the model's
// folder, from) as YAML, relative to the own file's folder (to).
func overridePath(v any, from, to string) (string, error) {
	x, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("cannot write %v as a file", v)
	}
	if x = strings.TrimSpace(x); x == "" {
		return "", errors.New("blank")
	}
	return yamlString(relTo(to, resolve(from, x))), nil
}

// copyOwnProjection copies a projection's own projection file to dst, its
// extends pointed at the model from dst's folder.
func (s *Server) copyOwnProjection(src, dst, model string) error {
	raw, err := s.files().Read(src)
	if err != nil {
		return err
	}
	text := replaceTopKey(string(raw), yamlx.ExtendsKey, yamlString(relTo(filepath.Dir(dst), model)))
	return s.files().Write(dst, []byte(text))
}

// movedRunFile is a run file moved from one folder to another: its paths
// written relative to the new one.
func movedRunFile(rf runner.RunFile, from, to string) runner.RunFile {
	move := func(p string) string {
		if p == "" || p == "none" {
			return p
		}
		return relTo(to, resolve(from, p))
	}
	rf.Projection = move(rf.Projection)
	rf.Reserves = move(rf.Reserves)
	rf.Nonforfeiture = move(rf.Nonforfeiture)
	rf.Financials = move(rf.Financials)
	rf.Sensitivities = move(rf.Sensitivities)
	rf.Out = move(rf.Out)
	rf.Lines = slices.Clone(rf.Lines)
	rf.SensitivitiesRun = slices.Clone(rf.SensitivitiesRun)
	return rf
}

// placeholderRun is a run file path beside the model (mdir) that does not
// exist: the current run file while the model has no projection.
func (s *Server) placeholderRun(mdir string) string {
	for i := 0; ; i++ {
		n := "run.yaml"
		if i > 0 {
			n = fmt.Sprintf("run_%d.yaml", i)
		}
		if p := filepath.Join(mdir, n); !s.files().Exists(p) {
			return p
		}
	}
}

// errNoRunFile refuses a write of a run file that does not exist: only
// adding a projection makes one (MF1a, D6 and P12).
var errNoRunFile = errors.New("this projection does not exist any more: add a projection on Home to make one")

// mayWriteRunFile is the one check every write of a run file goes
// through (MF1a, P12): a run file that exists may be rewritten; one that
// does not may be written only when creating, which only the projections'
// create, duplicate and rename actions pass (TestRunFileCreators). So no
// save, list update or start-up path brings a removed projection back, or
// writes the place-holder a model with no projection is held open by
// (heldModel).
func (s *Server) mayWriteRunFile(path string, creating bool) error {
	if creating || s.files().Exists(path) {
		return nil
	}
	return errNoRunFile
}

// writeRunFile rewrites a run file that exists, through the Files seam
// (atomic on disk); a run file that does not exist is refused
// (errNoRunFile).
func (s *Server) writeRunFile(path string, rf runner.RunFile) error {
	return s.putRunFile(path, rf, false)
}

// createRunFile writes a new run file: a projection added, duplicated or
// renamed (changeProjections only).
func (s *Server) createRunFile(path string, rf runner.RunFile) error {
	return s.putRunFile(path, rf, true)
}

// putRunFile writes a run file's text when mayWriteRunFile lets it.
func (s *Server) putRunFile(path string, rf runner.RunFile, creating bool) error {
	if err := s.mayWriteRunFile(path, creating); err != nil {
		return err
	}
	text, err := runner.RunFileText(path, rf)
	if err != nil {
		return err
	}
	return s.files().Write(path, text)
}
