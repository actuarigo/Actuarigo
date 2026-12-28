package compile

// Named scenario sets (VB01_11c): a run step's scenarios: names a set the
// period builds from its market snapshot when the graph is compiled.
// Each scenario's LCF node is keyed by the scenario files it reads.
// The set's node stores the layouts and data as blobs and outputs their
// hashes. Its key includes the snapshot or source file and the set's
// definition.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// ShocksSet is the part of a scenarios: name ("<market step>.shocks") that
// names the snapshot's shocks with their base curves.
const ShocksSet = "shocks"

// ForwardSet is the part of a scenarios: name ("<market step>.forward.<curve>",
// EB2b §2) that names a curve rolled forward on its own forwards: one
// scenario, the generators' forward curve with no shift (generate's
// forward generator, through gradedSet), where "<market step>.<curve>"
// holds the curve level.
const ForwardSet = "forward"

// scenarioSet is a named set as written: its node, its layout file (what
// the LCF runs read: runner.LineRun.Interest) and its scenarios, numbered
// from 1 in the order of names.
type scenarioSet struct {
	name       string // as the plan names it: "market.shocks"
	node       string
	key        store.Hash
	layout     string
	data       string
	index      runner.ScenarioIndex // a paired index file, or an explicit empty VM-20 set
	indexFunds map[string]string    // each index written and its published fund
	names      []string             // the curves and shocks, scenario k is names[k−1]
	scenarios  []int
	// published are a GOES set's scenarios' published numbers (App1.F's
	// for the exclusion set), scenario k is published[k−1]; nil for a set
	// numbered as written.
	published []int
}

// snapshot is the market snapshot the inputs name (Files["market"]),
// loaded once; why is the requirement when there is none or it does not
// load. what names the reader in the message ("curve X").
func (c *compiler) snapshot(what string) (*scenarios.Snapshot, string, string) {
	files := c.in.Files["market"]
	if len(files) == 0 {
		return nil, "", fmt.Sprintf("%s: %s", what, NoMarketText)
	}
	snap, err := c.loadSnapshot(files[0])
	if err != nil {
		return nil, files[0], fmt.Sprintf("%s: %s", what, c.refuse(fmt.Sprintf("market snapshot %s does not load: %v", filepath.Base(files[0]), err), files[0], err))
	}
	return snap, files[0], ""
}

// loadSnapshot is the market snapshot file, loaded once per compile and
// read as at the model's valuation date: a close's date (EB2a §3.5). A
// carried curves file starts the close's scenarios, and is written into
// their headers, at the close's date, whatever date the file says.
func (c *compiler) loadSnapshot(file string) (*scenarios.Snapshot, error) {
	if c.snapshots == nil {
		c.snapshots = map[string]*scenarios.Snapshot{}
	}
	if snap, done := c.snapshots[file]; done {
		return snap, nil
	}
	load := scenarios.LoadSnapshot
	if c.setup.AsRun {
		load = scenarios.LoadSnapshotAsRun
	}
	snap, err := load(file)
	if err != nil {
		return nil, err
	}
	if c.model != nil {
		snap.ValuationDate = c.model.Settings().ValuationDate
	}
	c.snapshots[file] = snap
	return snap, nil
}

// setNames are the curves and shocks a set name stands for:
// "<step>.<shock set>" the snapshot's named set (VB01_12f; a deterministic
// one returned as det, names nil); "<step>.shocks" the set the step's
// shocks: names when the snapshot has shock_sets, else each base curve (the
// market step's curves:, else each shock's base in the snapshot's order)
// held level followed by its shocks; "<step>.<curve>" the curve held level;
// "<step>.<shock>" the shocked curve. A curve or shock named "shocks" is
// itself, unless the market step names its shocks: set: the plan's named
// set wins over a snapshot curve or shock that happens to be called
// "shocks". why is the requirement when the snapshot cannot build it.
//
// own are the market step's own sets (EB1a, stepShockSets), read before the
// snapshot's: a set of the same name in the snapshot file is not used.
func setNames(snap *scenarios.Snapshot, file string, step *plan.SnapshotStep, own []scenarios.ShockSet, name, part string) ([]string, *scenarios.ShockSet, string) {
	isCurve := func(n string) bool { _, err := snap.Curve(n); return err == nil }
	isShock := func(n string) bool {
		return slices.ContainsFunc(snap.Shocks, func(s scenarios.ShockDef) bool { return s.Name == n })
	}
	named := func(set *scenarios.ShockSet) ([]string, *scenarios.ShockSet, string) {
		if set.Deterministic != "" || set.GOES || set.File != "" {
			return nil, set, ""
		}
		return set.Scenarios(), nil, ""
	}
	shockSet := func(n string) (*scenarios.ShockSet, bool) {
		for i := range own {
			if own[i].Name == n {
				return &own[i], true
			}
		}
		return snap.ShockSet(n)
	}
	if set, ok := shockSet(part); ok {
		return named(set)
	}
	if part == ShocksSet && len(snap.ShockSets)+len(own) > 0 && step.Shocks != "" {
		set, ok := shockSet(step.Shocks)
		if !ok {
			return nil, nil, fmt.Sprintf("scenario set %s: the market step's shocks: %s is not a shock set of the market snapshot %s (shock sets: %s)", name, step.Shocks, filepath.Base(file), strings.Join(snap.ShockSetNames(), ", "))
		}
		return named(set)
	}
	if part == ShocksSet && !isCurve(part) && !isShock(part) {
		bases := slices.Clone(step.Curves)
		if len(bases) == 0 {
			for _, s := range snap.Shocks {
				if !slices.Contains(bases, s.Base) {
					bases = append(bases, s.Base)
				}
			}
		}
		var out []string
		for _, b := range bases {
			var shocks []string
			for _, s := range snap.Shocks {
				if s.Base == b {
					shocks = append(shocks, s.Name)
				}
			}
			if len(shocks) > 0 {
				out = append(append(out, b), shocks...)
			}
		}
		if len(out) == 0 {
			return nil, nil, fmt.Sprintf("scenario set %s: the market snapshot %s has no shocks on %s", name, filepath.Base(file), orNone(bases))
		}
		return out, nil, ""
	}
	if !isCurve(part) && !isShock(part) {
		if len(snap.ShockSets) > 0 {
			return nil, nil, fmt.Sprintf("scenario set %s: %s is neither a curve, a shock nor a shock set of the market snapshot %s (shock sets: %s)", name, part, filepath.Base(file), strings.Join(snap.ShockSetNames(), ", "))
		}
		return nil, nil, fmt.Sprintf("scenario set %s: %s is neither a curve nor a shock of the market snapshot %s", name, part, filepath.Base(file))
	}
	return []string{part}, nil, ""
}

func orNone(xs []string) string {
	if len(xs) == 0 {
		return "any curve"
	}
	return strings.Join(xs, ", ")
}

// scenarioSet builds the set a run step's scenarios: names: written into
// Inputs.ScenarioSets at compile time (so its scenarios' LCF keys read the
// file), with its node. why is the requirement when it cannot be built: a
// name that is not "<market snapshot step>.<…>" (a generator, a package's
// set), an unknown curve or shock, no folder to write it in.
// "<step>.forward.<curve>" (ForwardSet, EB2b §2) is the curve on its own
// forwards, one scenario; any other name is setNames'.
func (c *compiler) scenarioSet(fs *fstep, name string) (*scenarioSet, string, error) {
	resolved, why := resolveCurveSetting(name, fs.settings)
	if why != "" {
		return nil, why, nil
	}
	name = resolved
	step, part, ok := strings.Cut(name, ".")
	t, _ := c.refStep(fs, step)
	if !ok || t == nil || t.s.Snapshot == nil || t.s.Snapshot.Source != "market" {
		return nil, fmt.Sprintf("scenario set %s is not built: only a set of the market snapshot (<market step>.shocks, <market step>.<curve or shock>) is built; a generator or a package's set is not configured", name), nil
	}
	snap, file, why := c.snapshot("scenario set " + name)
	if why != "" {
		if file == "" && len(c.in.Files["market"]) == 0 {
			c.noteCloseInput(fs, why, CloseInput{Reason: ReserveNoScenarioFile, Ref: part})
		}
		return nil, why, nil
	}
	own, why := c.stepShockSets(fs, t, snap)
	if why != "" {
		return nil, why, nil
	}
	var names []string
	var det *scenarios.ShockSet
	if curve, forward := strings.CutPrefix(part, ForwardSet+"."); forward {
		// The curve on its own forwards (EB2b §2): a deterministic set of
		// one scenario, built by the generators' forward path.
		if _, err := snap.Curve(curve); err != nil {
			return nil, fmt.Sprintf("scenario set %s: %s is not a curve of the market snapshot %s", name, curve, filepath.Base(file)), nil
		}
		det = &scenarios.ShockSet{Name: ForwardSet, Curve: curve, Deterministic: ForwardSet}
	} else if names, det, why = setNames(snap, file, t.s.Snapshot, own, name, part); why != "" {
		return nil, why, nil
	}
	// For a deterministic shocks declaration, the first setting-selected
	// curve is its explicit starting curve. A mismatch is a requirement,
	// never an implicit override of the user's named shock set.
	if det != nil && !det.GOES && det.File == "" && det.Deterministic != ForwardSet && t.s.Snapshot.Shocks != "" && len(t.s.Snapshot.Curves) > 0 && strings.HasPrefix(t.s.Snapshot.Curves[0], "setting.") {
		selected, why := resolveCurveSetting(t.s.Snapshot.Curves[0], fs.settings)
		if why != "" {
			return nil, why, nil
		}
		if selected != det.Curve {
			return nil, fmt.Sprintf("scenario set %s uses curve %s, but the snapshot step selects starting curve %s: affected solve not computed", name, det.Curve, selected), nil
		}
	}
	horizon := c.model.Settings().HorizonYears * 12
	var key store.Hash
	var graded *graded
	var given *givenSet
	var err error
	var indexFunds map[string]string
	useSetIndex := fs.b.name == "us_stat" && fs.scope.chapter == "vm20" && isVM20ScenarioSet(part)
	switch {
	case det != nil && det.File != "":
		// A scenario file the close gives (EF1c): read where a run has a
		// folder for its sets, as a built set is written there; a file that
		// cannot be found or read stops the run.
		if c.in.ScenarioSets == "" {
			return nil, noSetsFolder(name), nil
		}
		var err error
		if given, err = readGivenSet(det); err != nil {
			return nil, "", err
		}
		key, names = given.key, given.names
	case det != nil && det.GOES:
		if graded, why = c.goesSet(snap, det, name, horizon); why != "" {
			if det.GOESFile == "" {
				c.noteCloseInput(fs, why, CloseInput{Reason: ReserveNoScenarioFile, Ref: part})
			}
			return nil, why, nil
		}
		key, names = graded.key, graded.names
		if useSetIndex {
			indexFunds, err = vm20SetIndexFunds(det.GOESFile, c.vm20ScenarioFundMappings(fs))
			if err != nil {
				return nil, "", err
			}
			if len(indexFunds) != 0 {
				graded.cfg.GOES.PriceOnly, graded.cfg.GOES.Funds = true, indexFunds
				key = vm20IndexKey(key, indexFunds)
			}
		}
		if err := c.goesStart(snap, graded); err != nil {
			return nil, "", err
		}
	case det != nil:
		if graded, why = gradedSet(snap, det, name, horizon); why != "" {
			return nil, why, nil
		}
		key, names = graded.key, graded.names
	default:
		key = hashText("scenario set", "snapshot "+snap.SHA256, "names "+strings.Join(names, "\n"), "horizon_months "+strconv.Itoa(horizon), "roll none")
	}
	if s, ok := c.sets[key]; ok {
		same := *s
		same.name = name
		same.index = vm20ScenarioIndex(useSetIndex, len(indexFunds) != 0)
		return &same, "", nil
	}
	if c.in.ScenarioSets == "" {
		return nil, noSetsFolder(name), nil
	}
	base := strings.NewReplacer(".", "_", "/", "_").Replace(name)
	dir := filepath.Join(c.in.ScenarioSets, string(key[:16]))
	var ws *scenarios.ScenarioSet
	var index string
	switch {
	case given != nil:
		// The file is the set: nothing is written.
		ws = &scenarios.ScenarioSet{Layout: given.layout, Data: given.data, Scenarios: slices.Clone(names)}
		err = c.givenInformation(given)
	case graded != nil:
		ws, index, err = graded.write(dir, base)
	default:
		ws, err = scenarios.WriteScenarioSet(snap, names, horizon, dir, scenarios.SetOptions{Name: base})
	}
	if err != nil {
		// The set's file or its values refused (a GOES file's rate, IV1a).
		refusedFile := ""
		if graded != nil {
			refusedFile = graded.cfg.GOES.File
		}
		return nil, c.refuse(fmt.Sprintf("scenario set %s is not built: %v", name, err), refusedFile, err), nil
	}
	s := &scenarioSet{name: name, key: key, layout: ws.Layout, data: ws.Data, names: names, index: vm20ScenarioIndex(useSetIndex, index != ""), indexFunds: indexFunds}
	if graded != nil {
		s.published = slices.Clone(graded.published)
	}
	for i := range names {
		s.scenarios = append(s.scenarios, i+1)
	}
	blobs := c.in.Blobs
	files := []string{ws.Layout, ws.Data}
	if index != "" {
		files = append(files, index, filepath.Join(dir, base+".index.csv"))
	}
	id, err := c.g.Add(rungraph.Node{ID: c.prefix + fs.b.name + "/scenarios=" + name, Key: key, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		out := &Result{}
		for _, f := range files {
			var h store.Hash
			if blobs != nil {
				var err error
				if h, err = blobs.PutFile(f); err != nil {
					return nil, err
				}
			} else {
				hx, err := fileHash(f)
				if err != nil {
					return nil, err
				}
				h = store.Hash(hx)
			}
			out.Files = append(out.Files, h)
		}
		return out, nil
	}})
	if err != nil {
		return nil, "", err
	}
	s.node = id
	c.sets[key] = s
	return s, "", nil
}

// stepShockSets are the market step t's own shock sets (EB1a), each on the
// curve its setting names, for the step fs reading them. A set of the same
// name in the snapshot file is not used: the close says so in one
// information line. The one exception is a scenario file under the name
// (EF1c): the file's scenarios are the set. why is the requirement when a set's curve is not set
// or its definition is not one the generators ship.
func (c *compiler) stepShockSets(fs, t *fstep, snap *scenarios.Snapshot) ([]scenarios.ShockSet, string) {
	sets := t.s.Snapshot.ShockSets
	var out []scenarios.ShockSet
	for _, name := range slices.Sorted(maps.Keys(sets)) {
		d := sets[name]
		// A scenario file the close's curves file gives under the set's
		// name is the set (EF1c, D4): the built one is not made, and its
		// curve is not read.
		if given, ok := snap.ShockSet(name); ok && given.File != "" {
			out = append(out, *given)
			continue
		}
		curve, why := resolveCurveSetting(d.Curve, fs.settings)
		if why != "" {
			return nil, why
		}
		// forward: the curve on its own forwards, one scenario (EB2b §2),
		// the blank of a set a close may give as a file.
		if d.Deterministic != ForwardSet && !slices.Contains(scenarios.DeterministicAliases, d.Deterministic) {
			return nil, fmt.Sprintf("scenario set %s.%s is not built: deterministic %q is not one of the generators' definitions (%s)", t.s.ID, name, d.Deterministic, strings.Join(scenarios.DeterministicAliases, ", "))
		}
		out = append(out, scenarios.ShockSet{Name: name, Curve: curve, Deterministic: d.Deterministic})
		if _, ok := snap.ShockSet(name); ok && c.prefix == "" {
			key := fs.b.name + "/" + name
			if c.shadowed == nil {
				c.shadowed = map[string]bool{}
			}
			if !c.shadowed[key] {
				c.shadowed[key] = true
				line := fmt.Sprintf("%s · scenario set %s: the plan declares it, so the market snapshot's shock set %s is not used", fs.b.name, name, name)
				if _, err := c.g.Add(rungraph.Node{ID: fs.b.name + "/" + t.s.ID + "/" + name + "/not_used", Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
					return &Result{Information: []string{line}}, nil
				}}); err != nil {
					return nil, err.Error()
				}
			}
		}
	}
	return out, ""
}

// noSetsFolder is the requirement of a set compiled with no folder for
// scenario sets.
func noSetsFolder(name string) string {
	return fmt.Sprintf("scenario set %s is not built: no folder to write scenario sets in (a compile outside a period)", name)
}

// givenSet is a scenario file the close gives (EF1c, D4): the interest
// scenario file a projection would name, read by the projections' reader
// (scenarios.LoadInterestRates) and run as it is, every scenario in the
// file's order under the file's own number, no roll-forward and no shift.
// Its key is the two files' content hashes.
type givenSet struct {
	layout, data string
	key          store.Hash
	names        []string
}

// readGivenSet reads the set's file. A file that cannot be found or read
// is an error naming it: the run stops.
func readGivenSet(set *scenarios.ShockSet) (*givenSet, error) {
	rates, err := scenarios.LoadInterestRates(set.File)
	if err != nil {
		var missing *yamlx.FileError
		if errors.As(err, &missing) {
			return nil, err // "the file … cannot be found"
		}
		return nil, fmt.Errorf("the scenario file %s cannot be read: %w", filepath.Base(set.File), err)
	}
	if len(rates.Scenarios) == 0 {
		return nil, fmt.Errorf("the scenario file %s cannot be read: it holds no scenarios", filepath.Base(rates.DataFile))
	}
	g := &givenSet{layout: rates.LayoutFile, data: rates.DataFile,
		key: hashText("scenario set", "file", "layout "+rates.LayoutSHA256, "data "+rates.DataSHA256)}
	for k := range rates.Scenarios {
		g.names = append(g.names, fmt.Sprintf("scenario %d of %s", k+1, filepath.Base(rates.DataFile)))
	}
	return g, nil
}

// ScenariosText is the close's line on where a scenario-based solve's
// scenarios came from and how many there are (EF1c §3): from, a file's
// name or "the risk-free curve".
func ScenariosText(n int, verb, from string) string {
	noun := "scenarios"
	if n == 1 {
		noun = "scenario"
	}
	return fmt.Sprintf("%d %s %s from %s.", n, noun, verb, from)
}

// givenInformation says once, in the close's information, how many
// scenarios were read from the file.
func (c *compiler) givenInformation(g *givenSet) error {
	if c.prefix != "" {
		return nil
	}
	line := ScenariosText(len(g.names), "read", filepath.Base(g.data))
	_, err := c.g.Add(rungraph.Node{ID: "scenario_sets/given/" + string(g.key[:16]), Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		return &Result{Information: []string{line}}, nil
	}})
	return err
}

// setRequirement records once per basis that a named scenario set cannot
// be built; it returns the reason the step's nodes say.
func (c *compiler) setRequirement(fs *fstep, what string) string {
	for _, in := range c.req.Inputs {
		if in.Basis == fs.b.name && in.What == what {
			return what
		}
	}
	c.req.Inputs = append(c.req.Inputs, MissingInput{Basis: fs.b.name, What: what})
	return what
}

// graded is a deterministic shock set (VB01_12f): the generators'
// deterministic engine (generate.Run) on the snapshot's curve as the
// starting curve, months 0 to the horizon. Its key is the snapshot's hash,
// the set's definition and the definition file's content hash.
type graded struct {
	cfg   *generate.Config
	key   store.Hash
	names []string
	head  string
	start time.Time // a GOES set's own start (goesSet); zero for the others
	// published are a GOES set's scenarios' published numbers (goesSet).
	published []int
}

// gradedSet checks a deterministic set as the generator would (an alias
// with no shipped definition is the generator's own error, naming the
// document to transcribe) and keys it; why is the requirement.
func gradedSet(snap *scenarios.Snapshot, set *scenarios.ShockSet, name string, horizon int) (*graded, string) {
	notBuilt := func(err error) string { return fmt.Sprintf("scenario set %s is not built: %v", name, err) }
	nc, err := snap.Curve(set.Curve)
	if err != nil {
		return nil, notBuilt(err)
	}
	gen, def := "deterministic", set.Deterministic
	if slices.Contains(scenarios.DeterministicAliases, set.Deterministic) {
		gen, def = set.Deterministic, set.Definition
		if def == "" {
			def = "default"
		}
	}
	if gen == "bma_sba" && nc.StartingCurve.Rates.Type == scenarios.RatePar {
		return nil, notBuilt(fmt.Errorf("curve %s: bma_sba needs spot rates, not par yields (Schedule XXVI para 28(8))", set.Curve))
	}
	cfg := &generate.Config{Path: snap.Files[0], Generator: gen, Months: horizon, ValuationDate: snap.ValuationDate, Curve: nc.StartingCurve,
		Deterministic: generate.DeterministicSettings{Definition: def}}
	if nc.Extrapolation != nil {
		// The curve the discounting reads (NamedCurve.SpotsTo) is the one
		// the scenarios start from: an extrapolated curve's long end is the
		// extrapolation's, not flat beyond the last quoted tenor.
		last := nc.Tenors[len(nc.Tenors)-1].Months
		if cfg.Spots, err = nc.SpotsTo(min(horizon+(last+5)/6*6, yamlx.MaxMonths)); err != nil {
			return nil, notBuilt(err)
		}
	}
	if set.Deterministic == ForwardSet {
		// The curve rolled forward on its own forwards, no shift (EB2b §2):
		// the generators' forward generator, one scenario.
		gen, def = ForwardSet, "default"
		cfg.Generator, cfg.Deterministic, cfg.Forward = gen, generate.DeterministicSettings{}, generate.ForwardSettings{Shifts: []float64{0}}
	}
	_, p, err := generate.Describe(cfg, generate.Options{})
	if err != nil {
		return nil, notBuilt(err)
	}
	defHash := "none"
	if def != "default" {
		h, err := fileHash(def)
		if err != nil {
			return nil, notBuilt(err)
		}
		defHash = h
	}
	g := &graded{cfg: cfg}
	for k := 1; k <= p.Scenarios; k++ {
		scenarioName := fmt.Sprintf("%s %d", set.Name, k)
		if gen == ForwardSet {
			scenarioName = set.Curve + " on its forwards"
		}
		if k <= len(p.ScenarioNames) {
			scenarioName = p.ScenarioNames[k-1]
		}
		g.names = append(g.names, scenarioName)
	}
	g.key = hashText("scenario set", "snapshot "+snap.SHA256, "shock set "+set.Name, "curve "+set.Curve, "generator "+gen,
		"definition "+defHash, "horizon_months "+strconv.Itoa(horizon))
	var b strings.Builder
	b.WriteString("# Interest rate scenarios written from a market data snapshot's shock set: do not edit.\n")
	fmt.Fprintf(&b, "# shock set: %s (generator %s on curve %s)\n", set.Name, gen, set.Curve)
	if p.Note != "" {
		fmt.Fprintf(&b, "# %s\n", p.Note)
	}
	fmt.Fprintf(&b, "# definition sha256: %s\n", defHash)
	fmt.Fprintf(&b, "# valuation date: %s; %d scenarios, months 0 to %d\n", snap.ValuationDate.Format(yamlx.DateLayout), p.Scenarios, p.Months)
	g.head = b.String()
	return g, ""
}

// goesSet is a GOES shock set (US1a §4): the published file imported by
// the generators' goes_import (generate.Describe/Run), months 0 to the
// horizon or the file's last, whichever is first (the reader
// repeats the last month after it). Its key is the set and the file's
// content hash and its start date; the scenarios start on the file's own
// curve and on the date in its name, the set's typed start_date overriding
// it (OT1e); with neither date the set is not built, and the reason says so.
//
// A GOES file named that does not import (a rate it refuses) is a present
// input refused: its readers fail (IV1a, refuse).
func (c *compiler) goesSet(snap *scenarios.Snapshot, set *scenarios.ShockSet, name string, horizon int) (*graded, string) {
	notBuilt := func(err error) string {
		return c.refuse(fmt.Sprintf("scenario set %s is not built: %v", name, err), set.GOESFile, err)
	}
	if set.GOESFile == "" {
		return nil, fmt.Sprintf("scenario set %s is not built: the market snapshot names no GOES file for it", name)
	}
	cfg := &generate.Config{Path: snap.Files[0], Generator: "goes_import", ValuationDate: set.GOESStart, GOES: generate.GOESSettings{File: set.GOESFile, Set: set.GOESSet}}
	gen, p, err := generate.Describe(cfg, generate.Options{})
	if err != nil {
		return nil, notBuilt(err)
	}
	if gen == nil { // nothing to import: no date in the file's name and none typed
		return nil, fmt.Sprintf("scenario set %s is not built: %s", name, p.Note)
	}
	if horizon > 0 && horizon < p.Months {
		cfg.Months, p.Months = horizon, horizon
	}
	fileHashText, err := fileHash(set.GOESFile)
	if err != nil {
		return nil, notBuilt(err)
	}
	g := &graded{cfg: cfg, names: slices.Clone(p.ScenarioNames), start: p.StartDate, published: slices.Clone(p.Published)}
	g.key = hashText("scenario set", "goes "+set.GOESSet, "file "+fileHashText, "shock set "+set.Name,
		"start "+p.StartDate.Format(yamlx.DateLayout), "horizon_months "+strconv.Itoa(horizon))
	var b strings.Builder
	b.WriteString("# Interest rate scenarios written from a market data snapshot's GOES set: do not edit.\n")
	fmt.Fprintf(&b, "# shock set: %s (GOES %s set, file sha256 %s)\n", set.Name, set.GOESSet, fileHashText)
	if p.Assumed != "" {
		fmt.Fprintf(&b, "# %s\n", p.Assumed)
	}
	fmt.Fprintf(&b, "# %s\n", p.PublishedLine(set.GOESSet))
	fmt.Fprintf(&b, "# the scenarios start on %s; %d scenarios, months 0 to %d\n", p.StartDate.Format(yamlx.DateLayout), p.Scenarios, p.Months)
	g.head = b.String()
	return g, ""
}

// goesStart says once, in the close's information, when a GOES set starts
// on another date than the close's (US1a §3); the run goes on.
func (c *compiler) goesStart(snap *scenarios.Snapshot, g *graded) error {
	if c.prefix != "" || g.start.IsZero() || g.start.Equal(snap.ValuationDate) {
		return nil
	}
	line := fmt.Sprintf("The GOES scenarios start on %s; this close is at %s.", g.start.Format("2 Jan 2006"), snap.ValuationDate.Format("2 Jan 2006"))
	if c.goesDated == nil {
		c.goesDated = map[string]bool{}
	}
	if c.goesDated[line] {
		return nil
	}
	c.goesDated[line] = true
	_, err := c.g.Add(rungraph.Node{ID: "scenario_sets/goes_start/" + g.start.Format(yamlx.DateLayout) + "/close=" + snap.ValuationDate.Format(yamlx.DateLayout), Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		return &Result{Information: []string{line}}, nil
	}})
	return err
}

// write runs the generator into dir/<base>.yaml and its CSV, one worker so
// nothing else runs at compile time.
func (g *graded) write(dir, base string) (*scenarios.ScenarioSet, string, error) {
	cfg := *g.cfg
	cfg.Output = generate.OutputPaths{Interest: filepath.Join(dir, base+".yaml")}
	if cfg.GOES.PriceOnly {
		cfg.Output.Index = scenarios.PairedIndexLayout(cfg.Output.Interest)
	}
	header := g.head
	if cfg.GOES.PriceOnly {
		header += "# Index levels compound published monthly fund Price returns.\n"
	}
	s, err := generate.Run(context.Background(), &cfg, generate.Options{Workers: 1, Header: header})
	if err != nil {
		return nil, "", err
	}
	return &scenarios.ScenarioSet{Layout: s.Interest, Data: filepath.Join(dir, base+".csv"), Tenors: s.Plan.Tenors, Scenarios: slices.Clone(g.names)}, s.Index, nil
}
