package gui

// A valuation's Scenarios and rates and Capital (VP2d): the current
// close's nine scenarios (built from the risk-free curve, or read from a
// scenario file: EF1c's shock set with a file, in the close's curves file)
// and its three curves, each a table (a tenor,rate CSV, P3) named in the
// close's curves file under a name the page owns, the valuation's three
// curve settings naming those curves; the risk margin curve shown again,
// read only, on Capital.
//
// Where it is saved (P2, D12): the close's own curves file (the at_close
// entry's market for the current close's date). A close whose curves are
// carried from an earlier close (EB2a P3), or that has none, gets a file
// of its own the first time one of these inputs is saved, beside the
// valuation's file (<valuation>/curves/<date>.yaml), the carried file's
// curves and sets copied into it; the earlier close's entry and file are
// never written. A new table's file goes in the close's own folder
// (<valuation>/curves/<date>/<name>.csv). The page computes nothing: every
// count, date and sentence here is the server's.

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/goccy/go-yaml"
)

// The nine scenarios' source (the scenarios row's two values).
const (
	scenariosBuilt = "built"
	scenariosFile  = "file"
)

// tableCurve is a curve's declared shape (P3): rows by tenor, one rate
// column (scenarios.ReadStartingCurve's tenor,rate CSV).
const tableCurve = "curve"

// curveIndex is a curve table's row index: a tenor, a whole number of
// months or years (3m, 10y; scenarios.ParseTenor).
const curveIndex = "tenor"

// curveNames are the names the page owns for each curve setting's curve
// in the close's curves file: the user never types a curve name.
var curveNames = map[string]string{"sba_curve": "risk_free", "sa_curve": "sa_discount", "rm_curve": "risk_margin", "current_curve": "current_discount"}

// curveRow is what a curve row shows: the table the close's curve reads
// (an absolute path, "" for none), the words on it, and a file that
// cannot be read.
type curveRow struct {
	File  string
	Words string // "Spot rates · 5 tenors"
	Name  string // the table's name as the field shows it, "#risk_free"
	Error string
	Found bool // the close's curves file has the curve the setting names
	// Inline: the curve is given by its rates in the curves file, File an
	// inlineCurveRef.
	Inline bool
}

// closeMarket is the curves file the current close reads, the date of the
// entry it comes from, and whether that entry is the close's own.
func (vc *valuationCtx) closeMarket() (path, from string, own bool) {
	path, from = vc.setup.Market(vc.date)
	return path, from, path != "" && from == vc.date
}

// carriedWords is the small print a value carried from an earlier close
// shows until it is replaced ("" for the close's own).
func carriedWords(from, date string) string {
	if from == "" || from == date {
		return ""
	}
	return "carried from " + from
}

// withCarried adds the carried words to a row's small print.
func withCarried(small, from, date string) string {
	c := carriedWords(from, date)
	switch {
	case c == "":
		return small
	case small == "":
		return strings.ToUpper(c[:1]) + c[1:]
	}
	return small + " · " + c
}

// marketDoc is a curves file decoded (nil, nil for none).
func (s *Server) marketDoc(path string) (map[string]any, error) {
	if path == "" {
		return nil, nil
	}
	raw, err := s.files().Read(path)
	if err != nil {
		return nil, namingFile(path, err)
	}
	var doc map[string]any
	if err := yamlx.Decode(raw, &doc); err != nil {
		return nil, namingFile(path, err)
	}
	return doc, nil
}

// marketRead is a curves file as the engine reads it: layer the file's own
// text decoded; merged what the run reads, the chain it extends merged by
// the engine's own loader (yamlx.LoadMerged with scenarios.MarketPathKeys,
// as scenarios.LoadSnapshot reads it: paths relative to the file), the
// layer itself for a file that extends none; base what it extends, merged
// the same way (nil for none).
type marketRead struct {
	layer, merged, base map[string]any
}

// readMarket is the curves file at path read as the engine reads it (nil,
// nil for none).
func (s *Server) readMarket(path string) (*marketRead, error) {
	layer, err := s.marketDoc(path)
	if err != nil || layer == nil {
		return nil, err
	}
	r := &marketRead{layer: layer, merged: layer}
	ext, _ := layer[yamlx.ExtendsKey].(string)
	if ext == "" {
		return r, nil
	}
	if r.merged, err = mergedMarket(path); err != nil {
		return nil, namingFile(path, err)
	}
	if r.base, err = mergedMarket(yamlx.Rel(path, ext)); err != nil {
		return nil, namingFile(path, err)
	}
	return r, nil
}

// mergedMarket is the curves file at path with the chain it extends merged
// by the engine's loader, decoded.
func mergedMarket(path string) (map[string]any, error) {
	doc, _, _, err := yamlx.LoadMerged(path, scenarios.MarketPathKeys)
	if err != nil {
		return nil, err
	}
	text, _ := doc.Canonical()
	m := map[string]any{}
	if err := yamlx.Decode(text, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// mergedDoc is the curves file at path as the run reads it, a curve or set
// it inherits through extends included (nil for none).
func (s *Server) mergedDoc(path string) (map[string]any, error) {
	r, err := s.readMarket(path)
	if err != nil || r == nil {
		return nil, err
	}
	return r.merged, nil
}

// curveEntry is the curves file's entry of the curve named name (nil for
// none) and its place in the list.
func curveEntry(doc map[string]any, name string) (map[string]any, int) {
	list, _ := doc["curves"].([]any)
	for i, c := range list {
		if m, ok := c.(map[string]any); ok && fmt.Sprint(m["name"]) == name && name != "" {
			return m, i
		}
	}
	return nil, -1
}

// curveOf is what the curve setting names at the current close.
func (s *Server) curveOf(vc *valuationCtx, setting string) curveRow {
	name, _ := vc.setup.Settings[vc.regime][setting].(string)
	return s.curveNamed(vc, setting, name)
}

// curveNamed is the close's curve of the name the row of the curve input
// setting (its Key) gives it: what curveOf reads for a curve setting, and
// a curve named elsewhere (a key of the valuation's file, NamedBy).
func (s *Server) curveNamed(vc *valuationCtx, setting, name string) curveRow {
	out := curveRow{Words: "Spot rates"}
	path, _, _ := vc.closeMarket()
	if path == "" || name == "" {
		return out
	}
	// Each curve is read on its own (the curves file's entry of its name),
	// so a table one curve names that cannot be read is that row's one red
	// line alone, in plain words naming the table, and the other curves
	// show as they are.
	words := func(tenors int, par bool) {
		out.Found = true
		if par {
			out.Words = "Par rates"
		}
		out.Words += " · " + strconv.Itoa(tenors) + map[bool]string{true: " tenor", false: " tenors"}[tenors == 1]
	}
	doc, err := s.mergedDoc(path)
	if err != nil {
		// The curves file itself cannot be read: said once, on the first
		// curve's row, in plain words (curvesFileWords).
		if setting == firstCurveSetting(vc.regime) {
			out.Error = curvesFileWords(vc, path, err)
		}
		return out
	}
	e, _ := curveEntry(doc, name)
	if e == nil {
		// Not in the file's own list (a file extending another): read
		// through the engine's loader, else as blank.
		if snap, err := scenarios.LoadSnapshot(path); err == nil {
			if c, err := snap.Curve(name); err == nil {
				words(len(c.Tenors), c.Rates.Type == scenarios.RatePar)
				out.File, out.Name, out.Inline = inlineCurveRef(path, name), "#"+name, true
			}
		}
		return out
	}
	rates, _ := e["rates"].(map[string]any)
	par := fmt.Sprint(rates["type"]) == scenarios.RatePar
	if f, ok := e["file"].(string); ok && f != "" {
		file := yamlx.Rel(path, f)
		out.File = file
		out.Name = "#" + strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
		if why := curveTableProblem(curveLabel(vc.regime, setting), file); why != "" {
			// A table two curves read is said once, on the first of them.
			if !sharedBefore(vc, setting) {
				out.Error = uiMessage(fmt.Errorf("%s", why)).Text
			}
			return out
		}
		if c, err := scenarios.ReadStartingCurve(nil, &file, nil, path); err == nil {
			words(len(c.Tenors), par)
		}
		return out
	}
	// A curve the file gives by its rates, not a table: shown as the value
	// all the same, by its name, at its place in the curves file (its table
	// page reads it from there: inlineCurveGrid).
	values, _ := e["values"].(map[string]any)
	words(len(values), par)
	out.File, out.Name, out.Inline = inlineCurveRef(path, name), "#"+name, true
	return out
}

// sharedBefore: a curve row placed before setting's names the same curve.
func sharedBefore(vc *valuationCtx, setting string) bool {
	name, _ := vc.setup.Settings[vc.regime][setting].(string)
	for _, h := range valuationHomesFor(vc.regime) {
		if h.Table != tableCurve {
			continue
		}
		if h.Key == setting {
			return false
		}
		if name != "" && vc.setup.Settings[vc.regime][h.Key] == name {
			return true
		}
	}
	return false
}

// curvesFileWords say, in plain words, that the close's curves file cannot
// be found or read: a file the user gave by its name, one the page wrote
// (beside the valuation's file, closeCurvesFile) as the close's.
func curvesFileWords(vc *valuationCtx, path string, err error) string {
	what := "cannot be read"
	if errors.Is(err, fs.ErrNotExist) {
		what = "cannot be found"
	}
	text := "The curves file " + filepath.Base(path) + " " + what + "."
	if inFolder(path, filepath.Join(filepath.Dir(vc.setup.File), safeName(vc.name), "curves")) {
		text = "The close's curves file, written by these pages, " + what + "."
	}
	return uiMessage(errors.New(text)).Text
}

// curvesUnreadable is a save's refusal of the inputs the close's curves
// file holds when it cannot be read (Text in plain words): the other
// inputs are saved.
type curvesUnreadable struct{ Text string }

func (e *curvesUnreadable) Error() string { return e.Text }

// firstCurveSetting is the basis's first curve row's setting.
func firstCurveSetting(regime string) string {
	for _, h := range valuationHomesFor(regime) {
		if h.Table == tableCurve {
			return h.Key
		}
	}
	return ""
}

// curveLabel is a curve setting's row label.
func curveLabel(regime, setting string) string {
	for _, h := range valuationHomesFor(regime) {
		if h.Table == tableCurve && h.Key == setting {
			return h.Label
		}
	}
	return setting
}

// inlineCurveRef is where a curve the curves file gives by its rates is
// read as a table: <curves file>/<curve name>. parseInlineCurveRef is its
// inverse (ok false for any other path).
func inlineCurveRef(file, name string) string { return file + "/" + name }

func parseInlineCurveRef(p string) (file, name string, ok bool) {
	file, name = filepath.Dir(p), filepath.Base(p)
	ext := strings.ToLower(filepath.Ext(file))
	if ext != ".yaml" && ext != ".yml" {
		return "", "", false
	}
	if st, err := disk.Stat(file); err != nil || st.IsDir() {
		return "", "", false
	}
	return file, name, true
}

// inlineCurveGrid is the table page's grid of a curve the curves file
// gives by its rates (an inlineCurveRef): its tenors and rates as a
// tenor,rate table, opened to be saved as a new table (ok false for any
// other path).
func inlineCurveGrid(path string) (tableGrid, bool) {
	file, name, ok := parseInlineCurveRef(path)
	if !ok {
		return tableGrid{}, false
	}
	g := tableGrid{Path: path, Name: name, Header: []string{curveIndex, "rate"}, Rows: [][]string{}, Keys: []tableKey{}, Age: -1, UsedBy: []tableUse{}}
	snap, err := scenarios.LoadSnapshot(file)
	if err != nil {
		g.Error = uiErr(namingFile(file, err))
		return g, true
	}
	c, err := snap.Curve(name)
	if err != nil {
		g.Error = uiErr(err)
		return g, true
	}
	for i, t := range c.Tenors {
		g.Rows = append(g.Rows, []string{t.Label, strconv.FormatFloat(c.Values[i], 'g', -1, 64)})
	}
	return g, true
}

// scenarioSetName is the shock set the basis's market step runs the
// scenario-based approach on (its shocks:, else its only set): the set a
// scenario file is named under (EF1c).
func (vc *valuationCtx) scenarioSetName() string {
	if vc.plan == nil {
		return ""
	}
	for _, st := range vc.plan.Steps {
		if st.Snapshot == nil || st.Snapshot.Source != "market" || len(st.Snapshot.ShockSets) == 0 {
			continue
		}
		if _, ok := st.Snapshot.ShockSets[st.Snapshot.Shocks]; ok {
			return st.Snapshot.Shocks
		}
		return slices.Sorted(maps.Keys(st.Snapshot.ShockSets))[0]
	}
	return ""
}

// scenarioFileOf is the scenario file the current close names for the
// basis's set (its description, absolute; "" for none: the nine built).
func (s *Server) scenarioFileOf(vc *valuationCtx) string {
	path, _, _ := vc.closeMarket()
	doc, err := s.mergedDoc(path)
	if err != nil || doc == nil {
		return ""
	}
	sets, _ := doc["shock_sets"].(map[string]any)
	set, _ := sets[vc.scenarioSetName()].(map[string]any)
	if f, ok := set["file"].(string); ok && f != "" {
		return yamlx.Rel(path, f)
	}
	return ""
}

// scenarioFileWords are a scenario file's name (its data file's, as the
// run names it) and what it holds ("9 scenarios · 600 months · 10
// tenors"), or why it cannot be read.
type scenarioFileWords struct {
	Name  string `json:"name"`
	Small string `json:"small"`
	Error string `json:"error,omitempty"`
}

func scenarioFileSaid(path string) scenarioFileWords {
	out := scenarioFileWords{Name: filepath.Base(path)}
	if data, err := scenarios.InterestDataFile(path); err == nil {
		out.Name = filepath.Base(data)
		if _, err := disk.Stat(data); err != nil {
			out.Error = scenarioFileWordsOf(path, data, err)
			return out
		}
	}
	rates, err := scenarios.LoadInterestRates(path)
	if err != nil {
		out.Error = scenarioFileWordsOf(path, "", err)
		return out
	}
	months := 0
	if len(rates.Scenarios) > 0 {
		months = len(rates.Scenarios[0].Rates) - 1
	}
	count := func(n int, one string) string {
		if n == 1 {
			return "1 " + one
		}
		return strconv.Itoa(n) + " " + one + "s"
	}
	out.Small = count(len(rates.Scenarios), "scenario") + " · " + count(months, "month") + " · " + count(len(rates.Tenors), "tenor")
	return out
}

// scenarioFileWordsOf say why a scenario file cannot be read, in plain
// words naming only files by name (never a path, the reader's text or a
// pointer to an example): its data file (data, "" for none) not found, a
// data file chosen for its description, the file not found, or not read
// as interest rate scenarios.
func scenarioFileWordsOf(path, data string, err error) string {
	base := filepath.Base(path)
	var dataFile *scenarios.DataFileError
	text := base + " cannot be read as interest rate scenarios."
	switch {
	case data != "":
		text = "The scenario file's data, " + filepath.Base(data) + ", cannot be found."
	case errors.As(err, &dataFile):
		text = base + " is a scenario data file, not its description: choose it again to describe it."
	case errors.Is(err, fs.ErrNotExist):
		text = base + " cannot be found."
	}
	return uiMessage(errors.New(text)).Text
}

// scenariosRowValues fills the Scenarios and rates and Capital rows the
// close's curves file gives (valuationRows calls it for each such row).
func (s *Server) scenariosRowValue(vc *valuationCtx, h valuationHome, r *valuationRow) {
	_, from, _ := vc.closeMarket()
	switch {
	case h.In == vinClose && h.Key == "scenarios":
		r.BlankValue = scenariosBuilt
		if s.scenarioFileOf(vc) != "" {
			r.Value = scenariosFile
			r.Small = withCarried(r.Small, from, vc.date)
		}
	case h.In == vinClose && h.Key == "scenario_file":
		// No file: the row says what its blank means (after its own small
		// print, IP2d).
		r.Small = "Blank: " + h.Blank
		if h.Small != "" {
			r.Small = h.Small + " · " + r.Small
		}
		if f := s.scenarioFileOf(vc); f != "" {
			said := scenarioFileSaid(f)
			r.Value, r.ValueName, r.Small, r.Error = f, said.Name, withCarried(said.Small, from, vc.date), said.Error
		}
	case h.In == vinSetting && h.Table == tableCurve:
		c := s.curveOf(vc, h.Key)
		r.Small = fmt.Sprintf(h.Small, c.Words)
		curveValue(vc, c, from, r)
		// Another curve reading the same curve says so: a table saved here
		// gives this curve its own while no earlier close reads a curves
		// file, else it changes both (the valuation's settings name the
		// curves for every close; per-close curve names would need the
		// engine).
		// (Only while there is a curve: a row with none says nothing of it.)
		if name, _ := vc.setup.Settings[vc.regime][h.Key].(string); name != "" && c.File != "" {
			for _, o := range valuationHomesFor(vc.regime) {
				if o.Table == tableCurve && o.Key != h.Key && vc.setup.Settings[vc.regime][o.Key] == name {
					other := strings.ToLower(o.Label[:1]) + o.Label[1:]
					if vc.earlierCurves() {
						r.Small += " · the same curve as the " + other + ": a table saved here changes both"
					} else {
						r.Small += " · the same curve as the " + other + " until a table is saved here"
					}
				}
			}
		}
		if c.Found {
			r.Small = withCarried(r.Small, from, vc.date)
		}
		r.Error = c.Error
	case h.In == vinSee:
		// The input shown elsewhere: the curve's table by its name, and
		// the section it is set in.
		c := s.curveOf(vc, h.Key)
		r.Value, r.Href = c.Name, valuationSectionOf(vc.regime, vinSetting+":"+h.Key)
		if c.Name == "" {
			r.Value = "None yet"
		}
	}
}

// curveValue fills a curve row's value from the curve it reads (from: the
// date of the close entry its curves file comes from).
func curveValue(vc *valuationCtx, c curveRow, from string, r *valuationRow) {
	if c.File == "" {
		return
	}
	r.Value, r.ValueName, r.Inline = c.File, c.Name, c.Inline
	switch {
	case c.Inline:
		r.SourceWords = "Given as rates in the close's curves file; saved here, it becomes a table of this close's"
	case !inFolder(c.File, closeTablesDir(vc)):
		// A table outside this close's own folder (carried from an
		// earlier close, or picked from elsewhere): edited, it is
		// saved as a new table of this close's, so no other close's
		// table changes (the answer to question 26).
		r.CopyOnSave = true
		r.SourceWords = "Saved here, it becomes a table of this close's; the table it was read from stays as it is"
		if from != "" && from != vc.date {
			r.SourceWords = "Carried from " + from + "; saved here, it becomes a table of this close's, and the earlier close keeps its own"
		}
	}
}

// valuationSectionOf is the section an input is placed in.
func valuationSectionOf(regime, input string) string {
	for _, h := range valuationHomesFor(regime) {
		if h.In+":"+h.Key == input {
			return h.Section
		}
	}
	return ""
}

// marketSave are the Scenarios and rates inputs of one save: each changed
// curve setting's table (an absolute path, nil blank), the nine scenarios'
// source and file (set: sent).
type marketSave struct {
	curves     map[string]any
	source     any
	sourceSent bool
	file       any
	fileSent   bool
	// UP2e: the close's sets by their names, each a published file for one
	// date (an absolute path, nil blank), and the curves named by a key of
	// the valuation's file, by that name (a table, nil blank).
	sets, named map[string]any
}

// sameMemberValue: a value the file holds and one sent for it are the same (a
// number by its value, 5000 and 5000.0 alike; anything else as written).
func sameMemberValue(a, b any) bool {
	num := func(x any) (float64, bool) {
		f, err := yamlx.ParseFinite(fmt.Sprint(x))
		return f, err == nil
	}
	if x, ok := num(a); ok {
		if y, ok := num(b); ok {
			return x == y
		}
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}

// marketSaveOut is what a save writes for them: the curves file (nil for
// nothing to write), the curve settings, and the close's entry naming a
// new curves file.
type marketSaveOut struct {
	change   *yamlx.FileChange
	settings map[string]any
	atClose  map[string]any
	// said: what a row's change came to, the row's one line (a blank not
	// kept), by setting.
	said map[string]string
}

// closeCurvesFile is a close's own curves file beside the valuation's
// file: <valuation>/curves/<date>.yaml, with _2, _3, … when another file
// has the name.
func (s *Server) closeCurvesFile(vc *valuationCtx) string {
	dir := filepath.Join(filepath.Dir(vc.setup.File), safeName(vc.name), "curves")
	for n := 1; ; n++ {
		name := vc.date + ".yaml"
		if n > 1 {
			name = vc.date + "_" + strconv.Itoa(n) + ".yaml"
		}
		if p := filepath.Join(dir, name); !s.files().Exists(p) {
			return p
		}
	}
}

// closeTablesDir is the folder a close's new curve tables are written in.
func closeTablesDir(vc *valuationCtx) string {
	return filepath.Join(filepath.Dir(vc.setup.File), safeName(vc.name), "curves", vc.date)
}

// curveTables fills the page's curve tables' folder and, for each curve,
// the file a new table of it is written to: <name>.csv by the page's own
// name for the curve, _2, _3, … when a file has the name.
func (s *Server) curveTables(vc *valuationCtx, out *valuationPage) {
	if !slices.ContainsFunc(valuationHomesFor(vc.regime), func(h valuationHome) bool { return h.Table == tableCurve }) {
		return
	}
	out.CurvesDir = closeTablesDir(vc)
	out.NewTables = map[string]string{}
	for setting, owned := range curveOwnedNames(vc.regime) {
		for n := 1; ; n++ {
			name := owned + ".csv"
			if n > 1 {
				name = owned + "_" + strconv.Itoa(n) + ".csv"
			}
			if p := filepath.Join(out.CurvesDir, name); !s.files().Exists(p) {
				out.NewTables[setting] = p
				break
			}
		}
	}
}

// curveOwnedNames are the page's own names for the curves of the basis's
// curve rows, by the row's key: a curve setting's its curveNames entry
// (every one, as before, on a basis with any curve row), a curve named
// elsewhere (NamedBy) its key's last part.
func curveOwnedNames(regime string) map[string]string {
	out := maps.Clone(curveNames)
	for _, h := range valuationHomesFor(regime) {
		if h.Table == tableCurve && h.NamedBy != "" {
			out[h.Key] = h.Key[strings.LastIndex(h.Key, ".")+1:]
		}
	}
	return out
}

// inFolder: path is a file directly in dir.
func inFolder(path, dir string) bool {
	return filepath.Clean(filepath.Dir(path)) == filepath.Clean(dir)
}

// safeName is a name as a file name.
func safeName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

// marketPathKeys are the curves file's keys holding a path, rewritten
// when a carried file's content is copied into another folder.
func rebaseMarketPaths(doc map[string]any, from, to string) {
	re := func(v any) any {
		p, ok := v.(string)
		if !ok || p == "" || filepath.IsAbs(p) {
			return v
		}
		return relTo(filepath.Dir(to), yamlx.Rel(from, p))
	}
	if v, ok := doc["extends"]; ok {
		doc["extends"] = re(v)
	}
	if list, ok := doc["curves"].([]any); ok {
		for _, c := range list {
			if m, ok := c.(map[string]any); ok {
				if _, has := m["file"]; has {
					m["file"] = re(m["file"])
				}
			}
		}
	}
	if sets, ok := doc["shock_sets"].(map[string]any); ok {
		for _, v := range sets {
			set, ok := v.(map[string]any)
			if !ok {
				continue
			}
			for _, k := range []string{"file", "definition"} {
				if _, has := set[k]; has {
					set[k] = re(set[k])
				}
			}
			if g, ok := set["goes"].(map[string]any); ok {
				if _, has := g["file"]; has {
					g["file"] = re(g["file"])
				}
			}
		}
	}
}

// saveMarket works out what a save of the Scenarios and rates inputs
// writes: the current close's own curves file with each changed curve
// under the name the page owns and the scenario file named or not, each
// curve setting naming its curve. Nothing is written here; a change that
// leaves the file as it is writes nothing.
func (s *Server) saveMarket(vc *valuationCtx, m *marketSave) (*marketSaveOut, error) {
	out := &marketSaveOut{settings: map[string]any{}, said: map[string]string{}}
	// No input the curves file holds was changed: it is not read (a file
	// that cannot be read stops no other input's save).
	if len(m.curves) == 0 && !m.sourceSent && !m.fileSent && len(m.sets) == 0 && len(m.named) == 0 {
		return out, nil
	}
	path, _, own := vc.closeMarket()
	mr, err := s.readMarket(path)
	if err != nil {
		return nil, &curvesUnreadable{curvesFileWords(vc, path, err)}
	}
	target := path
	if !own {
		target = s.closeCurvesFile(vc)
	}
	// A curves file that extends another is changed as the run reads it
	// (its chain merged), so every curve and set it inherits, with its
	// conventions, is there to keep; it is written as a layer over what it
	// extends (layerText).
	var doc map[string]any
	switch {
	case mr == nil:
		doc = map[string]any{"format_version": 1}
	case mr.base != nil:
		doc = copyDoc(mr.merged)
	default:
		doc = mr.layer
	}
	if mr != nil && !own {
		rebaseMarketPaths(doc, path, target)
	}
	if !own {
		doc["valuation_date"] = vc.date
	}
	before := copyDoc(doc)
	var entries []map[string]any // the curves' entries written, in order
	for _, setting := range slices.Sorted(maps.Keys(m.curves)) {
		v := m.curves[setting]
		// The curve keeps the name the valuation's setting gives it: every
		// close reads that setting, so an earlier close's curves file keeps
		// meaning what it did (D11). Only a blank setting is set, to a name
		// no other close's curves file uses (freeCurveName).
		name, _ := vc.setup.Settings[vc.regime][setting].(string)
		if v == nil {
			if name == "" {
				continue
			}
			if vc.earlierCurves() {
				// The setting is the valuation's, read by every close: left
				// blank, an earlier close would lose its curve, and a blank
				// for this close alone would need the engine. Nothing is
				// written; the row says what the run reads.
				out.said[setting] = fmt.Sprintf("Not left blank: an earlier close reads this curve, so the run reads #%s at this close too.", name)
				continue
			}
			// Blank: this input names no curve (its setting blank; another
			// input naming the same curve keeps it). Rates the user wrote
			// stay in the curves file; only an entry the page wrote (a
			// table in this close's own folder) that no other input names
			// goes.
			out.settings[setting] = nil
			if e, i := curveEntry(doc, name); i >= 0 && own && !curveNamedElsewhere(vc, setting, name, m.curves) {
				if f, _ := e["file"].(string); f != "" && inFolder(yamlx.Rel(path, f), closeTablesDir(vc)) {
					list := doc["curves"].([]any)
					doc["curves"] = slices.Delete(slices.Clone(list), i, i+1)
				}
			}
			continue
		}
		file, _ := v.(string)
		if !filepath.IsAbs(file) {
			file = filepath.Join(filepath.Dir(vc.setup.File), file)
		}
		was := name
		switch {
		case name == "":
			name = s.freeCurveName(vc, doc, curveNames[setting])
			out.settings[setting] = name
		case sharedCurve(vc, setting, m.curves) && !vc.earlierCurves():
			// Another curve setting reads the same curve and is not given
			// this table too: this one takes a name of its own, so only
			// what the user changed moves. Safe only while no earlier close
			// reads a curves file (the settings are the valuation's, read
			// by every close; an earlier close's file would lack the name).
			name = s.freeCurveName(vc, doc, curveNames[setting])
			out.settings[setting] = name
		}
		entry := map[string]any{"name": name, "file": relTo(filepath.Dir(target), file)}
		// What the curve was read as stays: its rates' type, compounding
		// and extrapolation.
		if e, _ := curveEntry(doc, was); e != nil {
			for _, k := range []string{"rates", "extrapolation"} {
				if x, ok := e[k]; ok {
					entry[k] = x
				}
			}
		}
		entries = append(entries, entry)
		list, _ := doc["curves"].([]any)
		if _, i := curveEntry(doc, name); i >= 0 {
			list[i] = entry
		} else {
			list = append(list, entry)
		}
		doc["curves"] = list
	}
	saveSets(doc, target, m.sets)
	entries = append(entries, saveNamedCurves(vc, doc, path, target, own, m.named)...)
	if set := vc.scenarioSetName(); set != "" && (m.sourceSent || m.fileSent) {
		sets, _ := doc["shock_sets"].(map[string]any)
		cur, _ := sets[set].(map[string]any)
		file, _ := cur["file"].(string)
		if file != "" {
			file = yamlx.Rel(target, file)
		}
		if m.fileSent {
			file, _ = m.file.(string)
			if file != "" && !filepath.IsAbs(file) {
				file = filepath.Join(filepath.Dir(vc.setup.File), file)
			}
		}
		source := scenariosBuilt
		if file != "" {
			source = scenariosFile
		}
		if m.sourceSent {
			source, _ = m.source.(string)
		}
		if source == scenariosFile && file != "" {
			if sets == nil {
				sets = map[string]any{}
			}
			sets[set] = map[string]any{"file": relTo(filepath.Dir(target), file)}
			doc["shock_sets"] = sets
		} else if sets != nil {
			// Built from the risk-free curve: the set's file named no more.
			delete(sets, set)
			if len(sets) == 0 {
				delete(doc, "shock_sets")
			}
		}
	}
	// Nothing the close reads changes: nothing is written (a carried file
	// stays carried).
	if equalDocs(before, doc) {
		return out, nil
	}
	var raw []byte
	if own {
		if raw, err = s.files().Read(target); err != nil {
			return nil, namingFile(target, err)
		}
	} else {
		raw = []byte("# " + vc.name + "'s curves for the close of " + vc.date + ", written by the valuation's pages.\n")
	}
	var next []byte
	if mr != nil && mr.base != nil {
		if !own {
			// The carried file's own text copied (it extends what it did,
			// its paths rebased), then changed as a layer over it.
			layer := copyDoc(mr.layer)
			rebaseMarketPaths(layer, path, target)
			req := map[string]any{}
			for k, v := range layer {
				req[k] = wholeValue{v}
			}
			if raw, err = patchLeaves(raw, req); err != nil {
				return nil, err
			}
		}
		next, err = s.layerText(target, raw, own && mr.layer["curves"] != nil, doc, mr.base, entries)
	} else {
		next, err = marketText(raw, own, before, doc, entries, vc.scenarioSetName())
	}
	if err != nil {
		return nil, err
	}
	if err := yamlx.CheckFinite(next, target); err != nil {
		return nil, err
	}
	if err := s.checkCurvesFile(target, next); err != nil {
		return nil, err
	}
	out.change = &yamlx.FileChange{Path: target, Data: next}
	if !own {
		out.atClose = map[string]any{vc.date: map[string]any{reporting.MarketKey: relTo(filepath.Dir(vc.setup.File), target)}}
	}
	return out, nil
}

// curveNamedElsewhere: another curve setting names the curve name after
// this save (as it is, or given a table of its own in it).
func curveNamedElsewhere(vc *valuationCtx, setting, name string, sent map[string]any) bool {
	for _, o := range valuationHomesFor(vc.regime) {
		if o.Table != tableCurve || o.Key == setting || vc.setup.Settings[vc.regime][o.Key] != name {
			continue
		}
		if v, ok := sent[o.Key]; ok && v == nil {
			continue // left blank in this save too
		}
		return true
	}
	return false
}

// sharedCurve: another curve setting names the same curve as setting and
// is not set to the same table in this save (sent).
func sharedCurve(vc *valuationCtx, setting string, sent map[string]any) bool {
	name, _ := vc.setup.Settings[vc.regime][setting].(string)
	if name == "" {
		return false
	}
	for _, o := range valuationHomesFor(vc.regime) {
		if o.Table != tableCurve || o.Key == setting || vc.setup.Settings[vc.regime][o.Key] != name {
			continue
		}
		if v, ok := sent[o.Key]; !ok || fmt.Sprint(v) != fmt.Sprint(sent[setting]) {
			return true
		}
	}
	return false
}

// earlierCurves: a close before the current one reads a curves file (an
// at_close entry dated earlier names one), so a curve setting cannot be
// renamed without that close losing the curve.
func (vc *valuationCtx) earlierCurves() bool {
	for d, entry := range vc.setup.AtClose {
		if p, _ := entry[reporting.MarketKey].(string); p != "" && d < vc.date {
			return true
		}
	}
	return false
}

// freeCurveName is the name a curve whose setting is blank is given: the
// page's own (risk_free), with _2, _3, … while any close's curves file
// (this one included, doc) already has a curve of the name.
func (s *Server) freeCurveName(vc *valuationCtx, doc map[string]any, owned string) string {
	var docs []map[string]any
	for _, entry := range vc.setup.AtClose {
		if p, _ := entry[reporting.MarketKey].(string); p != "" {
			if d, err := s.mergedDoc(p); err == nil && d != nil {
				docs = append(docs, d)
			}
		}
	}
	docs = append(docs, doc)
	for n := 1; ; n++ {
		name := owned
		if n > 1 {
			name = owned + "_" + strconv.Itoa(n)
		}
		used := false
		for _, d := range docs {
			if e, _ := curveEntry(d, name); e != nil {
				used = true
			}
		}
		if !used {
			return name
		}
	}
}

// decimalProblem is why a rate typed for a row that takes a decimal looks
// like a percent ("" when it does not): a row marked Decimal, a value of 1
// or more.
func decimalProblem(h valuationHome, v any) string {
	f, ok := v.(float64)
	if !h.Decimal || !ok || f < 1 {
		return ""
	}
	return fmt.Sprintf("%s: %s looks like a percent; rates are decimals, %s for %s%%.", h.Label, strconv.FormatFloat(f, 'g', -1, 64), strconv.FormatFloat(f/100, 'g', -1, 64), strconv.FormatFloat(f, 'g', -1, 64))
}

// valuationCurveCheck answers POST /api/valuation/curve-check?name=: a
// curve's table as its table page is about to write it (path, header and
// rows, as POST /api/table/write takes them), checked as a table picked for
// the curve is (curveTableProblem, on the bytes writeTableCSV would write,
// from a scratch copy under the table's own name), before anything is
// written: {problem} in the row's words, "" when it can be the curve.
func (s *Server) valuationCurveCheck(r *http.Request, vc *valuationCtx) (any, error) {
	req, err := decode[struct {
		Input  string     `json:"input"`
		Path   string     `json:"path"`
		Header []string   `json:"header"`
		Rows   [][]string `json:"rows"`
	}](r)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(valuationHomesFor(vc.regime), func(h valuationHome) bool {
		return h.Table == tableCurve && h.In+":"+h.Key == req.Input
	})
	if i < 0 {
		return nil, errors.New(textNoInput)
	}
	h := valuationHomesFor(vc.regime)[i]
	if !filepath.IsAbs(req.Path) || !strings.EqualFold(filepath.Ext(req.Path), ".csv") {
		return nil, errors.New("internal error: a curve's table is an absolute .csv path")
	}
	orig, _ := disk.Read(req.Path) // a new table has none
	data, err := writeTableCSV(orig, req.Header, req.Rows)
	if err != nil {
		return nil, err
	}
	var standIn string
	for n := time.Now().UnixNano(); ; n++ {
		standIn = filepath.Join(os.TempDir(), ".actuarigo-curve-"+strconv.FormatInt(n, 36)+".csv")
		if !s.files().Exists(standIn) {
			break
		}
	}
	if err := s.files().Write(standIn, data); err != nil {
		return nil, err
	}
	defer func() { _ = s.files().Remove(standIn) }()
	problem := ""
	if why := curveTableProblemAs(h.Label, standIn, filepath.Base(req.Path)); why != "" {
		problem = uiMessage(errors.New(why)).Text
	}
	return map[string]string{"problem": problem}, nil
}

// curveTableProblem is why a table picked for a curve row cannot be the
// curve, in plain words naming the row and only the file's name ("" when
// it can): read through the engine's own curve reader
// (scenarios.ReadStartingCurve), a rate of 1 or more taken for a percent.
func curveTableProblem(label, file string) string {
	return curveTableProblemAs(label, file, filepath.Base(file))
}

// curveTableProblemAs is curveTableProblem for the table at file, said as
// the file named base (a scratch copy said by the table's own name).
func curveTableProblemAs(label, file, base string) string {
	if _, err := disk.Stat(file); err != nil {
		return fmt.Sprintf("%s: %s cannot be found.", label, base)
	}
	c, err := scenarios.ReadStartingCurve(nil, &file, nil, file)
	if err != nil {
		text := err.Error()
		why := "this table cannot be read as a curve"
		switch {
		case strings.Contains(text, "header"):
			why = "this table has no tenor and rate columns"
		case strings.Contains(text, "tenor") && strings.Contains(text, "whole number"):
			why = "a tenor in this table is not a whole number of months or years, such as 3m or 10y"
		case strings.Contains(text, "rate") && strings.Contains(text, "not a"):
			why = "a rate in this table is not a number"
		case strings.Contains(text, "at least one"):
			why = "this table has no rates"
		case strings.Contains(strings.ToLower(text), "same"):
			why = "two rows of this table are the same tenor"
		case strings.Contains(text, "-1") || strings.Contains(text, "above"):
			why = "a rate in this table is -100% or less"
		}
		return fmt.Sprintf("%s: %s (%s).", label, why, base)
	}
	for _, v := range c.Values {
		if v >= 1 || v <= -1 {
			return fmt.Sprintf("%s: a rate of %s in this table looks like a percent; rates are decimals, 0.03 for 3%% (%s).", label, strconv.FormatFloat(v, 'g', -1, 64), base)
		}
	}
	return ""
}

// checkCurvesFile loads the curves file about to be saved (data, for the
// file at path) through the engine's own loader, from a scratch file beside
// it, so one it refuses stops the save before anything is written.
func (s *Server) checkCurvesFile(path string, data []byte) error {
	return s.withStandIn(path, data, func(standIn string) error {
		if _, err := scenarios.LoadSnapshot(standIn); err != nil {
			return rulesRefused(path, standIn, err, nil)
		}
		return nil
	})
}

// withStandIn writes data, the text of the curves file at path, to a
// scratch file beside it (so a relative extends or table reads as from
// path), calls f with it and removes it.
func (s *Server) withStandIn(path string, data []byte, f func(standIn string) error) error {
	dir := filepath.Dir(path)
	if err := s.files().MkdirAll(dir); err != nil {
		return err
	}
	var standIn string
	for n := time.Now().UnixNano(); ; n++ {
		standIn = filepath.Join(dir, ".curves-"+strconv.FormatInt(n, 36)+".yaml")
		if !s.files().Exists(standIn) {
			break
		}
	}
	if err := s.files().Write(standIn, data); err != nil {
		return err
	}
	defer func() { _ = s.files().Remove(standIn) }()
	return f(standIn)
}

// engineReads is what the run reads from data, the text of the curves file
// at path that extends another: the chain merged by the engine's loader.
func (s *Server) engineReads(path string, data []byte) (map[string]any, error) {
	var got map[string]any
	err := s.withStandIn(path, data, func(standIn string) error {
		var err error
		got, err = mergedMarket(standIn)
		return err
	})
	return got, err
}

// layerText is the text of a curves file that extends another (raw, the
// file at path) after a save, written so the run reads doc: every curve
// and set it reads today, inherited or its own, with its conventions,
// reads the same unless the save changed it. Each change is written in the
// file as a layer over what it extends (base, merged): a value in place of
// the inherited one, a key the save removes written empty (~) when base
// gives it, which the merge reads as no key. ownList: the file has its own
// curves list, patched in place first so its comments stay. What the
// engine's loader reads back from the text must be doc, or nothing is
// written.
func (s *Server) layerText(path string, raw []byte, ownList bool, doc, base map[string]any, entries []map[string]any) ([]byte, error) {
	reads := func(text []byte) bool {
		got, err := s.engineReads(path, text)
		return err == nil && equalDocs(normalDoc(got), normalDoc(doc))
	}
	layered := func(text []byte) ([]byte, error) {
		read, err := s.engineReads(path, text)
		if err != nil {
			return nil, namingFile(path, err)
		}
		if req := layerRequest(read, doc, base); len(req) > 0 {
			return patchLeaves(text, req)
		}
		return text, nil
	}
	if ownList {
		next, ok := raw, true
		for _, e := range entries {
			if next, ok = patchCurveItem(next, e); !ok {
				break
			}
		}
		if ok {
			if next, err := layered(next); err == nil && reads(next) {
				return next, nil
			}
		}
	}
	next, err := layered(raw)
	if err != nil {
		return nil, err
	}
	if !reads(next) {
		return nil, fmt.Errorf("%s cannot be saved so that the run reads its other curves as it does now", filepath.Base(path))
	}
	return next, nil
}

// layerRequest is what patchLeaves writes in a file merged over base so
// that the run, reading read today, reads want: each key that changes, a
// map key by key (maps merge), anything else whole (it replaces the
// inherited value), a key want has not written empty when base gives it.
func layerRequest(read, want, base map[string]any) map[string]any {
	req := map[string]any{}
	keys := slices.Collect(maps.Keys(read))
	for k := range want {
		if _, ok := read[k]; !ok {
			keys = append(keys, k)
		}
	}
	for _, k := range keys {
		r, rok := read[k]
		w, wok := want[k]
		if rok == wok && fmt.Sprint(r) == fmt.Sprint(w) {
			continue
		}
		b, bok := base[k]
		rm, rIsMap := r.(map[string]any)
		wm, wIsMap := w.(map[string]any)
		bm, _ := b.(map[string]any)
		switch {
		case !wok && bok:
			req[k] = wholeValue{nil}
		case !wok:
			req[k] = nil
		case rIsMap && wIsMap && len(wm) > 0:
			if sub := layerRequest(rm, wm, bm); len(sub) > 0 {
				req[k] = sub
			}
		default:
			req[k] = wholeValue{overlayValue(w, b)}
		}
	}
	return req
}

// overlayValue is a value written whole over base's (want, when base's is
// not a map too): a map gives each of base's keys it has not as empty, so
// none is inherited.
func overlayValue(want, base any) any {
	wm, ok := want.(map[string]any)
	bm, bok := base.(map[string]any)
	if !ok || !bok {
		return want
	}
	m := map[string]any{}
	for k, v := range wm {
		m[k] = overlayValue(v, bm[k])
	}
	for k := range bm {
		if _, has := wm[k]; !has {
			m[k] = nil
		}
	}
	return m
}

// copyDoc is a decoded YAML document copied.
func copyDoc(v map[string]any) map[string]any {
	var cp func(any) any
	cp = func(x any) any {
		switch t := x.(type) {
		case map[string]any:
			m := map[string]any{}
			for k, y := range t {
				m[k] = cp(y)
			}
			return m
		case []any:
			l := make([]any, len(t))
			for i, y := range t {
				l[i] = cp(y)
			}
			return l
		}
		return x
	}
	return cp(v).(map[string]any)
}

// equalDocs: two decoded documents hold the same values.
func equalDocs(a, b map[string]any) bool { return fmt.Sprint(a) == fmt.Sprint(b) }

// valuationScenarioFile answers POST /api/valuation/scenario-file?name=:
// a scenario file picked on Scenarios and rates, not saved yet, in the
// server's words: its name, what it holds, or why it cannot be read.
func (s *Server) valuationScenarioFile(r *http.Request, vc *valuationCtx) (any, error) {
	req, err := decode[struct {
		Path  string `json:"path"`
		Input string `json:"input"` // a dated row's (UP2e): its words
	}](r)
	if err != nil {
		return nil, err
	}
	p := req.Path
	if p == "" {
		return scenarioFileWords{}, nil
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(filepath.Dir(vc.setup.File), p)
	}
	if said, ok := valuationDatedFile(vc, req.Input, p); ok {
		return said, nil
	}
	return scenarioFileSaid(p), nil
}

// marketText is the curves file's text after a save: a new file (own
// false) every key of doc; the close's own file (raw) as it is but for
// what changed, so its comments, its other curves and their layout stay:
// each curve entry written (entries) in place of the item of its name or
// after the last item, the scenario set (set) patched at its key. A file
// whose curves cannot be patched that way has its curves list written
// whole. The text is read back and must give doc.
func marketText(raw []byte, own bool, before, doc map[string]any, entries []map[string]any, set string) ([]byte, error) {
	whole := func() ([]byte, error) {
		req := map[string]any{}
		for k, v := range doc {
			if !own || fmt.Sprint(before[k]) != fmt.Sprint(v) {
				req[k] = wholeValue{v}
			}
		}
		for k := range before {
			if _, kept := doc[k]; !kept {
				req[k] = nil
			}
		}
		return patchLeaves(raw, req)
	}
	if !own {
		return whole()
	}
	next := raw
	for _, e := range entries {
		var ok bool
		if next, ok = patchCurveItem(next, e); !ok {
			return whole()
		}
	}
	bs, _ := before["shock_sets"].(map[string]any)
	ds, _ := doc["shock_sets"].(map[string]any)
	// The scenario set (set), and any other set the save changed (UP2e:
	// a close's sets by their names), each patched at its key.
	sets := []string{set}
	for _, k := range slices.Sorted(maps.Keys(bs)) {
		sets = append(sets, k)
	}
	for _, k := range slices.Sorted(maps.Keys(ds)) {
		sets = append(sets, k)
	}
	seen := map[string]bool{}
	for _, set := range sets {
		if set == "" || seen[set] || fmt.Sprint(bs[set]) == fmt.Sprint(ds[set]) {
			continue
		}
		seen[set] = true
		var v any
		if x, ok := ds[set]; ok {
			v = wholeValue{x}
		}
		var err error
		if next, err = patchLeaves(next, map[string]any{"shock_sets": map[string]any{set: v}}); err != nil {
			return nil, err
		}
	}
	var got map[string]any
	if err := yamlx.Decode(next, &got); err != nil || !equalDocs(normalDoc(got), normalDoc(doc)) {
		return whole()
	}
	return next, nil
}

// normalDoc is a decoded document with an empty scenario sets block taken
// out (the patch may leave the key with nothing under it).
func normalDoc(d map[string]any) map[string]any {
	d = copyDoc(d)
	if m, ok := d["shock_sets"].(map[string]any); d["shock_sets"] == nil || (ok && len(m) == 0) {
		delete(d, "shock_sets")
	}
	return d
}

// patchCurveItem writes one curve entry into the curves list of a curves
// file's text: in place of the list's item of the entry's name, else after
// its last item; false when the list is not a block list under a top-level
// curves: key.
func patchCurveItem(raw []byte, entry map[string]any) ([]byte, bool) {
	lines := strings.Split(string(raw), "\n")
	start := slices.IndexFunc(lines, func(l string) bool { return strings.TrimRight(l, " \t") == "curves:" })
	if start < 0 {
		return nil, false
	}
	topLevel := func(l string) bool {
		return l != "" && l[0] != ' ' && l[0] != '\t' && l[0] != '-' && l[0] != '#'
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if topLevel(lines[i]) {
			end = i
			break
		}
	}
	indent := -1
	var items [][2]int // each item's first line and the line after it
	for i := start + 1; i < end; i++ {
		t := strings.TrimLeft(lines[i], " ")
		n := len(lines[i]) - len(t)
		if strings.HasPrefix(t, "- ") && (indent < 0 || n == indent) {
			indent = n
			if len(items) > 0 {
				items[len(items)-1][1] = i
			}
			items = append(items, [2]int{i, end})
		}
	}
	// An item ends at its last line of content (trailing blanks and
	// comments belong after it).
	for k := range items {
		for items[k][1] > items[k][0]+1 {
			t := strings.TrimSpace(lines[items[k][1]-1])
			if t != "" && !strings.HasPrefix(t, "#") {
				break
			}
			items[k][1]--
		}
	}
	if indent < 0 {
		indent = 2
	}
	b, err := yaml.MarshalWithOptions([]any{entry}, plainFloats)
	if err != nil {
		return nil, false
	}
	pad := strings.Repeat(" ", indent)
	var item []string
	for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		item = append(item, pad+l)
	}
	name := regexp.MustCompile(`(^|[\s{,])name:\s*["']?` + regexp.QuoteMeta(fmt.Sprint(entry["name"])) + `["']?\s*([,}]|$)`)
	at, upto := start+1, start+1
	if len(items) > 0 {
		at, upto = items[len(items)-1][1], items[len(items)-1][1]
	}
	for _, it := range items {
		for i := it[0]; i < it[1]; i++ {
			if name.MatchString(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), "- "))) {
				at, upto = it[0], it[1]
			}
		}
	}
	out := append(append(slices.Clone(lines[:at]), item...), lines[upto:]...)
	return []byte(strings.Join(out, "\n")), true
}
