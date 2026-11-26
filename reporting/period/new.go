package period

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Model is what a period runs: the model's projection, the runner's
// defaults for lines that name no basis of their own (as the command
// line's -reserves, -nonforfeiture, -financials; "none" for none, "" for
// the reporting setup's reserves:, nonforfeiture:, financials:, none when
// it names none, VB01_13b),
// and the snapshot sources the model does not name, by role
// (compile.Inputs.Files: market, holdings, assumptions, actuals, tables).
// Opening is an opening balances import (VB01_7b: a balances.csv for a
// period with no prior, or for a basis its prior does not carry), "" for
// none.
type Model struct {
	Projection    string
	Reserves      string
	Nonforfeiture string
	Financials    string
	Files         map[string][]string
	Opening       string
}

func none(p string) bool { return p == "" || p == "none" }

// orSetup is a runner default given to New, or the setup's when none is
// given ("").
func orSetup(given, setup string) string {
	if given == "" {
		return setup
	}
	return given
}

// abs is a path made absolute; "none" stays.
func abs(p string) (string, error) {
	if none(p) {
		return "none", nil
	}
	return filepath.Abs(p)
}

// planDirs are the package folders a plan reads: its own, its base's and
// every nested plan's, recursively.
func planDirs(p *plan.Plan, into map[string]bool) {
	if p == nil {
		return
	}
	into[p.Dir] = true
	if p.Extends != "" {
		into[filepath.Dir(p.Extends)] = true
	}
	for _, s := range p.Steps {
		if s.Nested != nil {
			if s.Nested.Loaded != nil {
				planDirs(s.Nested.Loaded, into)
			} else if s.Nested.Plan != "" {
				into[filepath.Dir(s.Nested.Plan)] = true
			}
		}
	}
}

// overlayNamed are the files a sensitivities file names (each line's,
// the all-lines and financials files, the portfolios' and the strategy
// file) and what each assumption file reads (its extends chain and
// tables), when path is one; none otherwise (US4: a prudent-estimate
// overlay snapshotted with what it needs). name, when given, is the one
// sensitivity of the file read (UP2b); the others' files are not.
func overlayNamed(path, name string) []string {
	sens, err := runner.LoadSensitivities(path)
	if err != nil {
		return nil
	}
	var out []string
	add := func(f string) {
		if f != "" && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	for _, s := range sens {
		if name != "" && s.Name != name {
			continue
		}
		files := []string{s.Financials, s.AllLines, s.StrategyFile}
		for _, k := range slices.Sorted(maps.Keys(s.Lines)) {
			files = append(files, s.Lines[k])
		}
		for _, k := range slices.Sorted(maps.Keys(s.Portfolios)) {
			files = append(files, s.Portfolios[k])
		}
		for _, f := range files {
			add(f)
		}
		for _, k := range slices.Sorted(maps.Keys(s.Lines)) {
			if b, err := assumptions.LoadBasisWith(s.Lines[k], assumptions.LoadOptions{ScenarioFromProjection: true}); err == nil {
				for _, f := range b.SourceFiles {
					add(f)
				}
				for _, f := range b.InputFiles {
					add(f.Path)
				}
			}
		}
	}
	return out
}

// planFiles are the files a plan's path keys name, as the plan loader
// resolved them, its nested plans' too: the plan file and its base
// (extends), each step's file, overlay, liability_overlay, asset_overlay,
// matrix, rules (compose's and a derived step's, VB01_13b), template and nested plan, each setting's values_from
// (a file, or a folder: valuesFrom finds its files) and the methods table (US2b). A key may name a file
// outside the plan's package folder, which planDirs does not reach.
func planFiles(p *plan.Plan) []string {
	var out []string
	add := func(path string) {
		if path != "" && path != "none" && path != "market.curves" && !strings.HasPrefix(path, "setting.") {
			out = append(out, path)
		}
	}
	if p == nil {
		return nil
	}
	add(p.File)
	add(p.Extends)
	if p.Methods != nil {
		add(p.Methods.Table)
	}
	for _, d := range p.Settings {
		add(d.ValuesFrom)
	}
	for _, s := range p.Steps {
		add(s.File)
		if s.Snapshot != nil {
			add(s.Snapshot.Overlay)
		}
		if s.Run != nil {
			add(s.Run.LiabilityOverlay)
			for _, o := range s.Run.AssetOverlay {
				add(o)
			}
			// The tables an asset overlay names, wherever they are (EB2b §1).
			for _, t := range compile.OverlayTables(s.Run.AssetOverlay) {
				add(t)
			}
			if s.Run.Solve != nil {
				if v, _ := s.Run.Solve.Args[plan.SolveStrategy].(string); v != "" {
					add(yamlx.Resolve(p.Dir, v)) // a reinvestment mix's rules file (US4)
				}
			}
		}
		if s.Derived != nil {
			add(s.Derived.Rules)
		}
		if s.Compose != nil {
			add(s.Compose.Matrix)
			add(s.Compose.Rules)
		}
		if s.Pack != nil {
			add(s.Pack.Template)
		}
		if s.Nested != nil {
			add(s.Nested.Plan)
			out = append(out, planFiles(s.Nested.Loaded)...)
		}
	}
	return out
}

// valuesFrom are the files a setting's values_from reads: the path when it
// is a file, every file under it when a folder, else the path with .csv or
// .yaml (as the plan loader looks for it); none when nothing is there.
func valuesFrom(path string, into func(string)) error {
	for _, p := range []string{path, path + ".csv", path + ".yaml"} {
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		if !fi.IsDir() {
			into(p)
			return nil
		}
		return filepath.WalkDir(p, func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.Type().IsRegular() {
				into(path)
			}
			return nil
		})
	}
	return nil
}

// loadModel loads the model for a dry load or a run, on the valuation's
// own lines (own, OwnLines; nil every line). Of what the runner says, only
// its sentence that this build saves no results (StoreOff) is written to
// o's log (PF1e); the runner itself is given no log.
func loadModel(m Model, storeDir string, o Options, regime string, own *runner.StructureSelection) (*runner.Model, error) {
	model, err := runner.LoadModel(runner.Options{StatutoryValuation: regime == "us_stat", ReportingProjectionKeys: true, Projection: m.Projection, Reserves: orNone(m.Reserves), Nonforfeiture: orNone(m.Nonforfeiture),
		Financials: orNone(m.Financials), Store: storeDir, Workers: o.Workers, Version: o.Version, Select: own})
	if err == nil && model.StoreOff() != "" {
		fmt.Fprintln(o.log(), model.StoreOff())
	}
	return model, err
}

// OwnLines is the runner's selection of a valuation's own lines (PF1d): the
// lines of the entities it values (its entities, less those an earlier
// valuation on its basis holds), so another entity's line is never read and
// never stops it. nil, every line as before, for a model with no entities,
// a valuation of every entity, and one of none.
func OwnLines(set projection.Settings, setup reporting.Setup) *runner.StructureSelection {
	if set.Structure == nil || len(set.Structure.Entities) == 0 {
		return nil
	}
	listed := setup.Scope[setup.Regime].Entities
	var own []string
	for _, e := range set.Structure.Entities {
		if _, held := setup.HeldElsewhere[e.Name]; !held && (listed == nil || slices.Contains(listed, e.Name)) {
			own = append(own, e.Name)
		}
	}
	if len(own) == 0 || len(own) == len(set.Structure.Entities) {
		return nil
	}
	return &runner.StructureSelection{Entities: strings.Join(own, ","), Own: true}
}

func orNone(p string) string {
	if none(p) {
		return "none"
	}
	return p
}

// snapshot is what New and Refresh put in the store: every file the
// model's run reads (a dry load through the runner, runner.Model.InputFiles:
// what run_inputs.csv lists, and the structure files), the reporting setup,
// the regime packages, the runner's default bases and the snapshot sources
// the model does not name, each stored once by hash.
type snapshot struct {
	inputs   []Input
	model    ModelFiles
	bases    []string
	entities []string
	labels   map[string]string
	// label is the period's label when the model declares no entities:
	// the quarter on a calendar year (12-31).
	label string
}

// snapshot takes the inputs of the close of date: the model's files as
// they are now (P9), whatever valuation date the model's own file says,
// and the valuation's file (EB2a).
func (f *Folder) snapshot(m Model, date string) (*snapshot, error) {
	closeDate, err := parseDate("period", date)
	if err != nil {
		return nil, err
	}
	var mf ModelFiles
	if mf.Projection, err = abs(m.Projection); err != nil || none(m.Projection) {
		return nil, errors.New("a period needs the model's projection file")
	}
	m.Reserves = orSetup(m.Reserves, f.setup.Reserves)
	m.Nonforfeiture = orSetup(m.Nonforfeiture, f.setup.Nonforfeiture)
	m.Financials = orSetup(m.Financials, f.setup.Financials)
	if mf.Reserves, err = abs(m.Reserves); err != nil {
		return nil, err
	}
	if mf.Nonforfeiture, err = abs(m.Nonforfeiture); err != nil {
		return nil, err
	}
	if mf.Financials, err = abs(m.Financials); err != nil {
		return nil, err
	}
	set, err := projection.LoadSettings(mf.Projection)
	if err != nil {
		return nil, err
	}
	setup, err := LoadValuation(set, f.setup.Name)
	if err != nil {
		return nil, err
	}
	model, err := loadModel(Model{Projection: mf.Projection, Reserves: mf.Reserves, Nonforfeiture: mf.Nonforfeiture, Financials: mf.Financials}, "", f.o, f.setup.Regime, OwnLines(set, setup))
	if err != nil {
		return nil, err
	}
	// The asset rules the close's entry names for a chapter (UP2d), held in
	// place of the standing ones.
	setup = setup.AtDate(date)
	// The close's curves file is the valuation's at_close entry for its
	// date, or the latest earlier one (EB2a §3): one place records it.
	m.Files = withMarket(m.Files, setup, date)
	plans, err := compile.LoadPlans(setup, compile.StoreBuiltins(f.StoreDir))
	if err != nil {
		return nil, err
	}
	files, err := model.InputFiles()
	if err != nil {
		return nil, err
	}

	var list []runner.InputFile
	list = append(list, runner.InputFile{Role: RoleModel, Path: mf.Projection})
	list = append(list, files...)
	for _, d := range []struct{ role, path string }{{"reserves", mf.Reserves}, {"nonforfeiture", mf.Nonforfeiture}, {"financials", mf.Financials}} {
		if !none(d.path) {
			list = append(list, runner.InputFile{Role: d.role, Path: d.path})
		}
	}
	for _, s := range append(slices.Clone(setup.Sources), setup.Others...) {
		list = append(list, runner.InputFile{Role: RoleSetup, Path: s})
	}
	dirs := map[string]bool{}
	for _, p := range plans {
		planDirs(p, dirs)
	}
	sortedDirs := make([]string, 0, len(dirs))
	for d := range dirs {
		sortedDirs = append(sortedDirs, d)
	}
	sort.Strings(sortedDirs)
	for _, d := range sortedDirs {
		err := filepath.WalkDir(d, func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.Type().IsRegular() {
				list = append(list, runner.InputFile{Role: RolePlan, Path: path})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	for _, p := range plans {
		values := map[string]bool{}
		for _, d := range allSettings(p) {
			values[d] = true
		}
		for _, path := range planFiles(p) {
			if !values[path] {
				list = append(list, runner.InputFile{Role: RolePlan, Path: path})
				continue
			}
			if err := valuesFrom(path, func(file string) { list = append(list, runner.InputFile{Role: RolePlan, Path: file}) }); err != nil {
				return nil, err
			}
		}
		// The model's files a file setting names (EB1a), with the plan's.
		for _, path := range compile.SettingFiles(setup, p) {
			// One sensitivity of a sensitivities file by its name (UP2b):
			// the file, and that sensitivity's files only.
			path, sens := runner.SplitSensitivity(path)
			list = append(list, runner.InputFile{Role: RolePlan, Path: path})
			// A liability overlay a file setting names (US4: VM-20's
			// prudent estimate) reads files of its own: snapshot them too.
			for _, f := range overlayNamed(path, sens) {
				list = append(list, runner.InputFile{Role: RoleNamed, Path: f})
			}
		}
	}
	roles := make([]string, 0, len(m.Files))
	for r := range m.Files {
		roles = append(roles, r)
	}
	sort.Strings(roles)
	for _, r := range roles {
		for _, p := range m.Files[r] {
			list = append(list, runner.InputFile{Role: RoleInput + r, Path: p})
			for _, n := range namedBy(r, p) {
				list = append(list, runner.InputFile{Role: RoleNamed, Path: n})
			}
		}
	}

	if !none(m.Opening) {
		if _, err := ReadBalances(m.Opening); err != nil {
			return nil, fmt.Errorf("opening balances: %w", err)
		}
		list = append(list, runner.InputFile{Role: RoleOpening, Path: m.Opening})
	}

	snap := &snapshot{model: mf, labels: map[string]string{}}
	seen := map[string]bool{}
	for _, in := range list {
		p, err := filepath.Abs(in.Path)
		if err != nil {
			return nil, err
		}
		if seen[p] {
			continue
		}
		if len(snap.inputs) >= yamlx.MaxPeriodInputs {
			return nil, yamlx.OverLimit("a period's input files", len(snap.inputs)+1, yamlx.MaxPeriodInputs, "a period snapshots every file its model reads")
		}
		seen[p] = true
		h, n, err := f.put(p)
		if err != nil {
			return nil, fmt.Errorf("snapshot of %s: %w", p, err)
		}
		snap.inputs = append(snap.inputs, Input{Role: in.Role, File: p, Hash: h, Size: n})
	}
	for _, p := range plans {
		if !slices.Contains(snap.bases, p.Regime) {
			snap.bases = append(snap.bases, p.Regime)
		}
	}
	if st := model.Structure(); st != nil {
		for _, e := range st.Entities {
			snap.entities = append(snap.entities, e.Name)
			l, err := Label(closeDate, e.YearEnd)
			if err != nil {
				return nil, fmt.Errorf("entity %s: %w", e.Name, err)
			}
			snap.labels[e.Name] = l
		}
	}
	if len(snap.entities) == 0 {
		// No structure or no entities: the calendar year, so period.yaml
		// always has a label.
		if snap.label, err = Label(closeDate, "12-31"); err != nil {
			return nil, err
		}
	}
	return snap, nil
}

// allSettings are the values_from paths of a plan and its nested plans.
func allSettings(p *plan.Plan) []string {
	if p == nil {
		return nil
	}
	var out []string
	for _, d := range p.Settings {
		if d.ValuesFrom != "" && d.ValuesFrom != "market.curves" {
			out = append(out, d.ValuesFrom)
		}
	}
	for _, s := range p.Steps {
		if s.Nested != nil {
			out = append(out, allSettings(s.Nested.Loaded)...)
		}
	}
	return out
}

// namedBy are the files a snapshot source names, which a run in the
// period's work folder reads beside it (VB01_12a): for a market snapshot,
// every path its scenarios.Snapshot.Files lists (the YAML files of its
// extends chain, its curves' file: CSVs, and whatever later loaders add to
// that list). A source that does not load names none here: the compile
// says why.
func namedBy(role, path string) []string {
	if role != "market" {
		return nil
	}
	snap, err := scenarios.LoadSnapshot(path)
	if err != nil {
		return nil
	}
	return snap.Files
}

// put stores a file, returning its hash and size.
func (f *Folder) put(path string) (store.Hash, int64, error) {
	fh, err := yamlx.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer fh.Close()
	return f.st.Put(fh)
}

// New creates the close of date under the valuation's closes folder, as
// <date>.tmp/, and snapshots its inputs into the store: from here the close
// never reads the model folder again (Run reads the blobs). Its date is its
// valuation date (EB2a §2), a month-end as the model's valuation_date is,
// whatever the model's own file says. prior is the prior close's date, ""
// or "none" for a first close or a one-off valuation. A curves file given
// as m.Files["market"] is written into the valuation's at_close entry for
// date (§3.7), the one place a close's curves are recorded.
func (f *Folder) New(m Model, date, prior string) (*Period, error) {
	d, err := parseDate("period", date)
	if err != nil {
		return nil, err
	}
	if err := yamlx.MonthEnd("valuation_date", d); err != nil {
		return nil, err
	}
	if none(prior) {
		prior = "none"
	} else if pd, err := parseDate("prior", prior); err != nil {
		return nil, err
	} else if !pd.Before(d) {
		return nil, fmt.Errorf("prior %s is not before the period %s", prior, date)
	}
	for _, dir := range []string{f.openDir(date), f.signedDir(date)} {
		if _, err := os.Stat(dir); err == nil {
			return nil, fmt.Errorf("period %s already exists (%s)", date, dir)
		}
	}
	// The carried groups.csv (VB01_7a): the prior signed period's, or for
	// a first period an opening groups import (input "groups").
	opening := m.Files[compile.GroupsRole]
	if len(opening) > 1 {
		return nil, fmt.Errorf("an opening groups import is one groups.csv, not %d", len(opening))
	}
	if len(opening) == 1 && prior != "none" {
		return nil, fmt.Errorf("an opening groups import is for a first period: period %s carries its groups from its prior %s", date, prior)
	}
	if prior != "none" {
		if _, err := os.Stat(f.openDir(prior)); err != nil {
			if g := f.priorGroups(prior); g != "" {
				opening = []string{g}
			}
		}
	}
	var carried *projection.UnitTable
	if len(opening) == 1 {
		if carried, err = readGroups(opening[0]); err != nil {
			return nil, err
		}
		files := maps.Clone(m.Files)
		if files == nil {
			files = map[string][]string{}
		}
		files[compile.GroupsRole] = opening
		m.Files = files
	}
	if m.Files, err = f.recordMarket(m.Projection, m.Files, date); err != nil {
		return nil, err
	}
	snap, err := f.snapshot(m, date)
	if err != nil {
		return nil, err
	}
	meta := &File{FormatVersion: FormatVersion, Valuation: f.setup.Name, ValuationDate: date, Prior: prior, Engine: Engine(f.o.Version), Created: f.o.time().Format("2006-01-02T15:04:05Z")}
	if prior != "none" {
		if h, err := readSigned(f.signedDir(prior)); err == nil && h != "" {
			meta.PriorSigned = h
		}
	}
	meta.apply(snap)
	if err := f.checkSnapshot(meta, snap.inputs); err != nil {
		return nil, err
	}
	dir := f.openDir(date)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	p := &Period{Dir: dir, Date: date, Meta: meta, f: f}
	if err := writeInputs(dir, snap.inputs); err != nil {
		return nil, err
	}
	if carried != nil {
		if err := writeGroups(filepath.Join(dir, GroupsFile), carried); err != nil {
			return nil, err
		}
	}
	if err := p.writeMeta(); err != nil {
		return nil, err
	}
	return p, nil
}

// apply sets the snapshot's parts of period.yaml.
func (m *File) apply(s *snapshot) {
	m.Bases, m.Entities, m.Model = s.bases, s.entities, s.model
	if m.Bases == nil {
		m.Bases = []string{}
	}
	if m.Entities == nil {
		m.Entities = []string{}
	}
	m.Inputs = map[string][]store.Hash{}
	for _, in := range s.inputs {
		m.Inputs[in.Role] = append(m.Inputs[in.Role], in.Hash)
	}
	m.Label, m.Labels = "", nil
	distinct := map[string]bool{}
	for _, e := range s.entities {
		distinct[s.labels[e]] = true
	}
	if len(s.entities) > 0 {
		m.Label = s.labels[s.entities[0]]
	} else {
		m.Label = s.label
	}
	if len(distinct) > 1 {
		m.Labels = s.labels
	}
}

// Change is an input whose file differs from the snapshot.
type Change struct {
	Role, File string
	Was, Now   store.Hash // Now is "" for a file gone
}

// InputsChanged compares each snapshot file with the file now at its
// path: the changes are "inputs changed since the snapshot", taken only by
// Refresh. It reads the model folder; Run never does.
func (p *Period) InputsChanged() ([]Change, error) {
	in, err := p.Inputs()
	if err != nil {
		return nil, err
	}
	var out []Change
	for _, r := range in {
		sum, err := fileSum(r.File)
		if errors.Is(err, os.ErrNotExist) {
			out = append(out, Change{Role: r.Role, File: r.File, Was: r.Hash})
			continue
		}
		if err != nil {
			return nil, err
		}
		if store.Hash(sum) != r.Hash {
			out = append(out, Change{Role: r.Role, File: r.File, Was: r.Hash, Now: store.Hash(sum)})
		}
	}
	return out, nil
}

// Refresh re-snapshots an open period's inputs from the model it was
// created from (its files' paths at snapshot time, and the sources given
// now): the next run takes them. Results stay until the run rewrites them;
// requirements.yaml and run_log.txt are removed, so sign-off waits for it.
func (p *Period) Refresh(files map[string][]string) error {
	if !p.Open() {
		return fmt.Errorf("period %s is signed: re-open it to change its inputs", p.Date)
	}
	mf := p.Meta.Model
	// The opening balances import is re-snapshotted from its file too.
	in, err := p.Inputs()
	if err != nil {
		return err
	}
	opening := ""
	for _, r := range in {
		if r.Role == RoleOpening {
			opening = r.File
		}
	}
	was, err := p.Files()
	if err != nil {
		return err
	}
	if files, err = p.f.recordMarket(mf.Projection, files, p.Date, was[reporting.MarketKey]...); err != nil {
		return err
	}
	snap, err := p.f.snapshot(Model{Projection: mf.Projection, Reserves: mf.Reserves, Nonforfeiture: mf.Nonforfeiture, Financials: mf.Financials, Files: files, Opening: opening}, p.Date)
	if err != nil {
		return err
	}
	if err := p.f.checkSnapshot(&File{Model: snap.model, Valuation: p.Meta.Valuation, ValuationDate: p.Date}, snap.inputs); err != nil {
		return err
	}
	for _, name := range []string{RequirementsFile, RunLogFile, RuntimeFile, CloseResultsFile} {
		if err := os.Remove(filepath.Join(p.Dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := writeInputs(p.Dir, snap.inputs); err != nil {
		return err
	}
	p.Meta.apply(snap)
	return p.writeMeta()
}

// Files are the snapshot sources the model does not name, as New was
// given them (role → the files at snapshot time), for Refresh.
func (p *Period) Files() (map[string][]string, error) {
	in, err := p.Inputs()
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, r := range in {
		if role, ok := strings.CutPrefix(r.Role, RoleInput); ok {
			// A successor's carried groups are the prior's, taken again at
			// each run (takeOpening); a first period's opening import stays.
			if role == compile.GroupsRole && p.Meta.Prior != "none" {
				continue
			}
			out[role] = append(out[role], r.File)
		}
	}
	return out, nil
}
