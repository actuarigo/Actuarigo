package gui

// An entry of the current close's market file (vinMarket): a scenario set
// by its name (shock_sets.<name>), or the close's curve a key of the
// valuation's file names (NamedBy). Read here (UP1a); saved here (UP2e).
// A place of valuationPlaces.
//
// A set by its name is drawn as a scenario file published for one date
// (vkDatedScenarios, any basis's: the frame's scenario file row with its
// own choice, web/pages/valuation_dated.js): the file's start date and how
// many scenarios the set holds, the server's words; a start date other
// than the close's one quiet line; blank, the row's blank. Such a set is
// for its close alone: a new close does not carry it (uncarryDatedSets).
// A curve named by a key of the valuation's file is the frame's curve
// table, under the name that key gives it (a blank key given the page's
// own name, curveOwnedNames).

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// vkDatedScenarios is a scenario set read from a file published for one
// date (a GOES file): the set of its row's Key in the close's market file.
// Its row's Options are the rows whose file it may share ("Same file as
// …", by input).
const vkDatedScenarios = "dated_scenario_file"

// The dated row's words: its choices beside a file to share (a file
// picked as it is, pickChoice; none), its lines.
const (
	pickChoice     = "pick"
	sameChoice     = "same:" // and the input whose file the row shares
	textPickFile   = "Choose a file…"
	textNoFile     = "No file"
	textLastFiles  = "The last close's files were for %s."
	textStartsOn   = "The scenarios start on %s; this close is at %s."
	textNotDatedOf = "%s cannot be read as published scenarios."
	textNoDateIn   = "%s has no date in its name, such as 20260131."
)

var marketPlace = valuationPlace{
	Read: func(p *plainReader, h valuationHome, _ string) any {
		if strings.HasPrefix(h.Key, "shock_sets.") {
			return lookupPath(p.marketDoc(), h.Key)
		}
		// A curve of the close by the name a key of the valuation's file
		// gives it.
		if name, _ := lookupPath(p.fileDoc(), h.NamedBy).(string); h.NamedBy != "" && name != "" {
			if c, _ := curveEntry(p.marketDoc(), name); c != nil {
				return "#" + name
			}
		}
		return nil
	},
	Row: func(p *plainReader, h valuationHome, _ string, raw any, r *valuationRow) {
		switch {
		case h.Kind == vkDatedScenarios:
			p.s.datedRow(p, h, raw, r)
		case h.Table == tableCurve && h.NamedBy != "":
			name, _ := lookupPath(p.fileDoc(), h.NamedBy).(string)
			r.Value = nil
			c := p.s.curveNamed(p.vc, h.Key, name)
			_, from, _ := p.vc.closeMarket()
			curveValue(p.vc, c, from, r)
			if c.Found {
				r.Small = withCarried(c.Words, from, p.vc.date)
			}
			r.Error = c.Error
		}
	},
	Save: func(sv *valuationSaving, h valuationHome, in string, v any) error {
		p, _ := v.(string)
		if p != "" && !filepath.IsAbs(p) {
			p = filepath.Join(filepath.Dir(sv.vc.setup.File), p)
		}
		switch {
		case h.Kind == vkDatedScenarios:
			name := strings.TrimPrefix(h.Key, "shock_sets.")
			if p != "" {
				if said := datedSaid(sv.vc, name, p); said.Error != "" {
					sv.Refuse(in, said.Error, true)
					return nil
				}
			}
			if sv.market.sets == nil {
				sv.market.sets = map[string]any{}
			}
			sv.market.sets[name] = nil
			if p != "" {
				sv.market.sets[name] = p
			}
		case h.Table == tableCurve && h.NamedBy != "":
			if _, _, inline := parseInlineCurveRef(p); inline {
				return nil // the curve as the curves file gives it: unchanged
			}
			if p != "" {
				if why := curveTableProblem(h.Label, p); why != "" {
					_, missing := disk.Stat(p)
					sv.Refuse(in, uiMessage(errors.New(why)).Text, missing != nil)
					return nil
				}
			}
			name, _ := lookupPath(sv.s.plainReader(sv.vc).fileDoc(), h.NamedBy).(string)
			if name == "" {
				if p == "" {
					return nil // blank, and no curve named: nothing changes
				}
				doc := map[string]any{}
				if path, _, _ := sv.vc.closeMarket(); path != "" {
					if d, err := sv.s.mergedDoc(path); err == nil && d != nil {
						doc = d
					}
				}
				name = sv.s.freeCurveName(sv.vc, doc, curveOwnedNames(sv.vc.regime)[h.Key])
				putPath(sv.file, h.NamedBy, name)
			}
			if sv.market.named == nil {
				sv.market.named = map[string]any{}
			}
			sv.market.named[name] = nil
			if p != "" {
				sv.market.named[name] = p
			}
		default:
			return fmt.Errorf(textNotEntered, h.Label)
		}
		*sv.marketInputs = append(*sv.marketInputs, in)
		return nil
	},
}

// datedRow fills a dated scenario file's row: the file (absolute) by its
// name, its words after the row's small print, a start date other than
// the close's its line; blank, the blank's words (also its Words, which
// the page shows once a file is taken off), and on the group's last such
// row, while every one is blank, the date the last close's files were
// for; its choices: each row whose file it may share (the page offers it
// while that row holds a file and this one another), a file picked as it
// is, none.
func (s *Server) datedRow(p *plainReader, h valuationHome, raw any, r *valuationRow) {
	vc := p.vc
	r.Value = nil
	r.Words = h.Small + " · Blank: " + h.Blank
	file := datedFileOf(vc, raw)
	if file != "" {
		said := datedSaid(vc, strings.TrimPrefix(h.Key, "shock_sets."), file)
		r.Value, r.ValueName, r.Error = file, said.Name, said.Error
		if said.Small != "" {
			r.Small = h.Small + " · " + said.Small
		}
		r.Note = said.Line
	} else {
		r.Small = r.Words
		if s.lastDatedRow(vc, h) && s.datedAllBlank(p, h) {
			if d := s.lastDatedClose(vc); d != "" {
				r.Note = fmt.Sprintf(textLastFiles, d)
			}
		}
	}
	var opts []choiceItem
	for _, o := range h.Options {
		opts = append(opts, choiceItem{Value: sameChoice + o.Value, Label: o.Label})
	}
	r.Options = append(opts, choiceItem{Value: pickChoice, Label: textPickFile}, choiceItem{Value: "", Label: textNoFile})
}

// datedFileOf is the published file a set's entry names (absolute; "" for
// none), read against the close's market file.
func datedFileOf(vc *valuationCtx, raw any) string {
	set, _ := raw.(map[string]any)
	g, _ := set["goes"].(map[string]any)
	f, _ := g["file"].(string)
	if f == "" {
		return ""
	}
	path, _, _ := vc.closeMarket()
	return yamlx.Rel(path, f)
}

// lastDatedRow: h is the last dated row of its group.
func (s *Server) lastDatedRow(vc *valuationCtx, h valuationHome) bool {
	for _, o := range valuationHomesFor(vc.regime) {
		if o.Kind == vkDatedScenarios && o.Section == h.Section && o.Group == h.Group && o.Order > h.Order {
			return false
		}
	}
	return true
}

// datedAllBlank: no dated row of h's group names a file at the close.
func (s *Server) datedAllBlank(p *plainReader, h valuationHome) bool {
	for _, o := range valuationHomesFor(p.vc.regime) {
		if o.Kind == vkDatedScenarios && o.Section == h.Section && o.Group == h.Group && datedFileOf(p.vc, lookupPath(p.marketDoc(), o.Key)) != "" {
			return false
		}
	}
	return true
}

// lastDatedClose is the latest close before the current one whose own
// market file names a dated set's file ("" for none).
func (s *Server) lastDatedClose(vc *valuationCtx) string {
	var dates []string
	for d := range vc.setup.AtClose {
		if d < vc.date {
			dates = append(dates, d)
		}
	}
	slices.Sort(dates)
	for i := len(dates) - 1; i >= 0; i-- {
		path, from := vc.setup.Market(dates[i])
		if path == "" || from != dates[i] {
			continue
		}
		doc, err := s.mergedDoc(path)
		if err != nil || doc == nil {
			continue
		}
		for _, h := range valuationHomesFor(vc.regime) {
			if h.Kind != vkDatedScenarios {
				continue
			}
			g, _ := lookupPath(doc, h.Key+".goes").(map[string]any)
			if f, _ := g["file"].(string); f != "" {
				return dates[i]
			}
		}
	}
	return ""
}

// datedWords are a published file's name, what its set holds ("16
// scenarios · starting 2026-01-31"), a start other than the close's in one
// line, or why it cannot be read.
type datedWords struct {
	Name  string `json:"name"`
	Small string `json:"small"`
	Line  string `json:"line,omitempty"`
	Error string `json:"error,omitempty"`
}

// datedSaid reads the file at path as the published file of the set name
// (its kind the reserved name's, scenarios.GOESReservedSets, else the
// stochastic set), as the close reads it (generate.Describe).
func datedSaid(vc *valuationCtx, name, path string) datedWords {
	out := datedWords{Name: filepath.Base(path)}
	if _, err := disk.Stat(path); err != nil {
		out.Error = uiMessage(errors.New(out.Name + " cannot be found.")).Text
		return out
	}
	kind := datedKind(name)
	d, err := describeDated(path, kind)
	if err != nil {
		out.Error = uiMessage(fmt.Errorf(textNotDatedOf, out.Name)).Text
		return out
	}
	if d.start.IsZero() {
		out.Error = uiMessage(fmt.Errorf(textNoDateIn, out.Name)).Text
		return out
	}
	start := d.start.Format(yamlx.DateLayout)
	noun := " scenarios"
	if d.scenarios == 1 {
		noun = " scenario"
	}
	count := strconv.Itoa(d.scenarios) + noun
	if kind == generate.GOESScenario12 {
		if file, err := describeDated(path, generate.GOESExclusionTest); err == nil && file.scenarios > 1 {
			count = fmt.Sprintf("Scenario 12 of the file's %d", file.scenarios)
		}
	}
	out.Small = count + " · starting " + start
	if start != vc.date {
		out.Line = fmt.Sprintf(textStartsOn, start, vc.date)
	}
	return out
}

// datedKind is the published set a set of the name reads.
func datedKind(name string) string {
	if k, ok := scenarios.GOESReservedSets[name]; ok {
		return k
	}
	return scenarios.GOESSets[0]
}

// dated is what a published file's set holds: its start and count.
type dated struct {
	start     time.Time
	scenarios int
}

// datedCache holds each file's set as read, by path, kind, size and time
// changed, so a page shows a large file's count without reading it again.
var datedCache sync.Map

// describeDated is the file's set as the close's import describes it.
func describeDated(path, kind string) (dated, error) {
	st, err := disk.Stat(path)
	if err != nil {
		return dated{}, err
	}
	key := path + "\x00" + kind + "\x00" + strconv.FormatInt(st.Size(), 10) + "\x00" + st.ModTime().String()
	if d, ok := datedCache.Load(key); ok {
		return d.(dated), nil
	}
	cfg := &generate.Config{Path: path, Generator: "goes_import", GOES: generate.GOESSettings{File: path, Set: kind}}
	gen, p, err := generate.Describe(cfg, generate.Options{})
	if err != nil {
		return dated{}, err
	}
	d := dated{scenarios: p.Scenarios, start: p.StartDate}
	if gen == nil {
		// No date in the file's name: read all the same (on a date given
		// for the purpose), so a file that is not one is said so first.
		typed := *cfg
		typed.ValuationDate = time.Date(2000, 1, 31, 0, 0, 0, 0, time.UTC)
		if _, _, err := generate.Describe(&typed, generate.Options{}); err != nil {
			return dated{}, err
		}
		d = dated{}
	}
	datedCache.Store(key, d)
	return d, nil
}

// valuationDatedFile is POST /api/valuation/scenario-file's answer for a
// dated row (input): a file picked, not saved yet, in the row's words.
func valuationDatedFile(vc *valuationCtx, input, path string) (datedWords, bool) {
	for _, h := range valuationHomesFor(vc.regime) {
		if homeID(h) == input && h.Kind == vkDatedScenarios {
			return datedSaid(vc, strings.TrimPrefix(h.Key, "shock_sets."), path), true
		}
	}
	return datedWords{}, false
}

// saveSets writes a save's dated sets into doc (the close's market file as
// the run reads it, target the file it is written to): a file named under
// the set's goes: (its kind kept as the entry gives it; a start date typed
// for another file dropped), a blank naming no file.
func saveSets(doc map[string]any, target string, sets map[string]any) {
	if len(sets) == 0 {
		return
	}
	all, _ := doc["shock_sets"].(map[string]any)
	if all == nil {
		all = map[string]any{}
	}
	for _, name := range slices.Sorted(maps.Keys(sets)) {
		file, _ := sets[name].(string)
		if file == "" {
			// A name kept for a published set stays, with no file: the
			// close says the set has none (a set of any other name goes).
			delete(all, name)
			if _, reserved := scenarios.GOESReservedSets[name]; reserved {
				all[name] = map[string]any{}
			}
			continue
		}
		goes := map[string]any{"file": relTo(filepath.Dir(target), file)}
		if cur, _ := all[name].(map[string]any); cur != nil {
			if g, _ := cur["goes"].(map[string]any); g != nil && g["set"] != nil {
				goes["set"] = g["set"]
			}
		}
		all[name] = map[string]any{"goes": goes}
	}
	if len(all) == 0 {
		delete(doc, "shock_sets")
		return
	}
	doc["shock_sets"] = all
}

// saveNamedCurves writes a save's curves named by a key of the valuation's
// file into doc (own: the close's own file; path the file read, target
// the file written): a table under its name, its rates' type kept; blank,
// the close's entry of a table (in a carried file's copy any entry) taken
// out, so the close reads no curve of the name; rates the user wrote in
// the close's own file stay. It returns the entries written, in order.
func saveNamedCurves(vc *valuationCtx, doc map[string]any, path, target string, own bool, named map[string]any) []map[string]any {
	var entries []map[string]any
	for _, name := range slices.Sorted(maps.Keys(named)) {
		file, _ := named[name].(string)
		e, i := curveEntry(doc, name)
		if file == "" {
			if i < 0 {
				continue
			}
			if _, table := e["file"]; !own || table {
				list := doc["curves"].([]any)
				doc["curves"] = slices.Delete(slices.Clone(list), i, i+1)
			}
			continue
		}
		entry := map[string]any{"name": name, "file": relTo(filepath.Dir(target), file)}
		if e != nil {
			for _, k := range []string{"rates", "extrapolation"} {
				if x, ok := e[k]; ok {
					entry[k] = x
				}
			}
		}
		entries = append(entries, entry)
		list, _ := doc["curves"].([]any)
		if i >= 0 {
			list[i] = entry
		} else {
			list = append(list, entry)
		}
		doc["curves"] = list
	}
	return entries
}

// uncarryDatedSets gives a new close (date) of a basis with dated rows a
// market file of its own when it would carry an earlier close's dated
// sets: the carried file's content as the run reads it, its paths
// rebased, those sets naming no file (saveSets), so the close runs on no published file of
// another date; its curves and other sets are carried as before. A basis
// with no dated row, or a close carrying no dated set, is left as it is.
func (s *Server) uncarryDatedSets(name, date string) error {
	vc, err := s.valuationContext(name)
	if err != nil {
		return err
	}
	var names []string
	for _, h := range valuationHomesFor(vc.regime) {
		if h.Kind == vkDatedScenarios {
			names = append(names, strings.TrimPrefix(h.Key, "shock_sets."))
		}
	}
	if len(names) == 0 {
		return nil
	}
	path, from := vc.setup.Market(date)
	if path == "" || from == date {
		return nil
	}
	mr, err := s.readMarket(path)
	if err != nil || mr == nil {
		return nil // the close says what it cannot read; nothing is written here
	}
	all, _ := mr.merged["shock_sets"].(map[string]any)
	if !slices.ContainsFunc(names, func(n string) bool { _, ok := all[n]; return ok }) {
		return nil
	}
	vc.date = date
	target := s.closeCurvesFile(vc)
	doc := copyDoc(mr.merged)
	delete(doc, yamlx.ExtendsKey)
	rebaseMarketPaths(doc, path, target)
	doc["valuation_date"] = date
	blank := map[string]any{}
	for _, n := range names {
		if _, ok := all[n]; ok {
			blank[n] = nil
		}
	}
	saveSets(doc, target, blank)
	raw := []byte("# " + vc.name + "'s curves for the close of " + date + ", written by the valuation's pages.\n")
	next, err := marketText(raw, false, nil, doc, nil, "")
	if err != nil {
		return err
	}
	if err := s.checkCurvesFile(target, next); err != nil {
		return err
	}
	setupNext, err := s.valuationFileText(vc, map[string]any{"at_close": map[string]any{date: map[string]any{reporting.MarketKey: relTo(filepath.Dir(vc.setup.File), target)}}})
	if err != nil {
		return err
	}
	return yamlx.WriteFileSet(s.files(), []yamlx.FileChange{{Path: target, Data: next}, {Path: vc.setup.File, Data: setupNext}})
}
