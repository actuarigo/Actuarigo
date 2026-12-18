package gui

// The model's asset classes (AC2a): Assets › Asset classes and assumptions,
// New asset class and the class page.
//
//	POST /api/asset-classes            {action, ...}: create, attach, attach_companion, set_assumptions
//	GET  /api/asset-classes/summary    ?name=: a class's holdings file in its format
//
// create is New asset class: a class of type Type named Name in portfolio
// Portfolio (a new one with NewPortfolio), its assumptions file
// assets/<Name>_assumptions.yaml (classStem: the name made file-safe) started (Start) blank, as a copy of class
// From's, or extending it; its holdings file, when given, attached
// (attachClass), else a place for one (assets/<Name>.csv, not on disk,
// with a format of the type's record: the portfolio stays out of runs
// until the file is there, as a product without its in-force file; a file
// whose columns do not make a format is left out the same way, the error
// in attach_error).
// attach makes File the class's holdings file. A class that has a format
// (built-in, or one that reads a column: classHasFormat) keeps it, only
// the file read changes; one with none gets its columns matched by header
// to the record's fields (headerMatch, the product page's) and the format
// written: the class's own when no other class reads it, else a new one.
// set_assumptions names a class's assumptions file once its page has
// written it. attach_companion makes File one of the class's companion
// files of Record (an external class's cash flows), in place of At
// (keeping At's format) or added, its format written as attach's. Each refuses while a run is in progress and never writes over
// a file that exists.

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// Where a new class's holdings format goes, beside the model.
const classFormatDir = "formats/assets"

// className is the rule for an asset class's name, the loader's
// (projection checkClassName): one line of text, any character but a
// control character, the name trimmed; unique in the model in any case
// (changeAssetClasses). model.js' CLASS_NAME matches it
// (TestClassNameRuleMatchesServer).
var className = regexp.MustCompile(`^\P{Cc}+$`)

// classStem is a class's name as a file name's stem: every character but
// letters, digits, _ and - as _ ("CML 2026 Q3": CML_2026_Q3).
func classStem(name string) string {
	return strings.Map(func(r rune) rune {
		if r < 128 && productName.MatchString(string(r)) {
			return r
		}
		return '_'
	}, name)
}

// classRow is one class as the Assets pages list it.
type classRow struct {
	Name      string `json:"name"`
	Portfolio string `json:"portfolio"`
	Type      string `json:"type"`       // as written, else read from the format
	TypeLabel string `json:"type_label"` // the type in words
	File      string `json:"file"`       // absolute
	Rel       string `json:"rel"`        // as the model writes it
	Exists    bool   `json:"exists"`
	Layout    string `json:"layout"` // absolute, or a built-in's name
	// Assumptions is its assumptions file (absolute; "" for none), BasedOn
	// the file it extends.
	Assumptions string `json:"assumptions"`
	BasedOn     string `json:"based_on,omitempty"`
	Records     int    `json:"records"`
}

// classTypeOf is a class's type: as written, else read from its format
// (the built-in legacy holdings: bonds); "" when neither says.
func classTypeOf(dir string, c classForm) string {
	if c.Type != "" {
		return c.Type
	}
	if c.Layout == assets.BuiltinLegacyHoldings {
		return assets.ClassBonds
	}
	if l, err := assets.LoadLayout(resolve(dir, c.Layout)); err == nil {
		return assets.ClassTypeOf(l)
	}
	return ""
}

// classRows are portfolio p's classes, their record counts from its files
// as read (rows, in p.holdings()'s order).
func classRows(files Files, dir string, p portfolioForm, rows []assetFileRow) []classRow {
	out := []classRow{}
	for _, c := range p.Classes {
		typ := classTypeOf(dir, c)
		r := classRow{Name: c.Name, Portfolio: p.Name, Type: typ, TypeLabel: classTypeLabel(typ), File: resolve(dir, c.File), Rel: c.File, Layout: layoutRef(dir, c.Layout)}
		for _, f := range rows {
			if f.File == r.File && f.Role == "holdings" {
				r.Exists, r.Records = f.Exists, f.Accepted
				break
			}
		}
		if c.Assumptions != "" {
			r.Assumptions = resolve(dir, c.Assumptions)
			if ext, _ := yamlTop(files, r.Assumptions)[yamlx.ExtendsKey].(string); strings.TrimSpace(ext) != "" {
				r.BasedOn = resolve(filepath.Dir(r.Assumptions), strings.TrimSpace(ext))
			}
		}
		out = append(out, r)
	}
	return out
}

// classesReq is a change to the model's asset classes.
type classesReq struct {
	Action       string `json:"action"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	Portfolio    string `json:"portfolio"`
	NewPortfolio bool   `json:"new_portfolio"`
	Start        string `json:"start"` // blank, copy or extend
	From         string `json:"from"`  // the class whose file a copy or extend starts from
	File         string `json:"file"`  // a holdings file (absolute)
	Assumptions  string `json:"assumptions"`
	// Record and At: attach_companion's record and the file it replaces.
	Record string `json:"record"`
	At     string `json:"at"`
}

func (s *Server) postAssetClasses(r *http.Request) (any, error) {
	return postChange(r, s.changeAssetClasses)
}

// changeAssetClasses carries out a class change on the model.
func (s *Server) changeAssetClasses(req classesReq) (map[string]any, error) {
	model := s.modelPath()
	if model == "" {
		return nil, errNoModel
	}
	if s.run.isRunning() {
		return nil, errors.New("a run is in progress: change the asset classes when it has finished")
	}
	dir := filepath.Dir(model)
	files := s.files()
	ps, _, err := modelAssets(files, model)
	if err != nil {
		return nil, err
	}
	find := func(name string) (int, int) {
		for i, p := range ps {
			for j, c := range p.Classes {
				if c.Name == name {
					return i, j
				}
			}
		}
		return -1, -1
	}
	out := map[string]any{"ok": true, "errors": []string{}}
	switch req.Action {
	case "create":
		switch {
		case req.Name != strings.TrimSpace(req.Name) || !className.MatchString(req.Name):
			return nil, fmt.Errorf("name %q: give the asset class one line of text, with no line break, tab or space at either end", req.Name)
		case slices.ContainsFunc(ps, func(p portfolioForm) bool {
			return slices.ContainsFunc(p.Classes, func(c classForm) bool { return strings.EqualFold(c.Name, req.Name) })
		}):
			return nil, fmt.Errorf("name %q is already used", req.Name)
		case !slices.ContainsFunc(classTypes, func(t classTypeInfo) bool { return t.ID == req.Type && t.Offered }):
			return nil, fmt.Errorf("no class type %q", req.Type)
		}
		pi := slices.IndexFunc(ps, func(p portfolioForm) bool { return p.Name == req.Portfolio })
		if req.NewPortfolio {
			if pi >= 0 {
				return nil, fmt.Errorf("portfolio %q exists already: choose it", req.Portfolio)
			}
			if err := s.changePortfolios(portfoliosReq{Action: "create", Name: req.Portfolio, Start: "blank"}); err != nil {
				return nil, err
			}
			if ps, _, err = modelAssets(files, model); err != nil {
				return nil, err
			}
			pi = slices.IndexFunc(ps, func(p portfolioForm) bool { return p.Name == req.Portfolio })
		}
		if pi < 0 {
			return nil, fmt.Errorf("the model has no portfolio %s", req.Portfolio)
		}
		asm, err := s.newClassFile(dir, req, ps)
		if err != nil {
			return nil, err
		}
		c := classForm{Name: req.Name, Type: req.Type, Assumptions: relTo(dir, asm)}
		// The holdings file: attached, or a place for one (not on disk)
		// read through a new format of the type's record.
		lay := newClassFormat(files, dir, req.Name)
		var matched map[string][]string
		if req.File != "" {
			if matched, err = attachClass(files, req.File, lay, req.Name, req.Type); err != nil {
				out["attach_error"] = uiErr(err)
			}
		}
		if req.File == "" || out["attach_error"] != nil {
			if err := files.Write(lay, emptyClassFormat(req.Name, req.Type)); err != nil {
				return nil, err
			}
		}
		// A file whose columns do not make a format stays out (the run
		// would refuse the portfolio): the page says why, and its format
		// is set up on Assets › File formats.
		c.Layout = relTo(dir, lay)
		c.File = filepath.Join(portfolioDir, classStem(req.Name)+".csv")
		for n := 2; files.Exists(resolve(dir, c.File)); n++ {
			c.File = filepath.Join(portfolioDir, fmt.Sprintf("%s_%d.csv", classStem(req.Name), n))
		}
		if req.File != "" && out["attach_error"] == nil {
			c.File = relInside(dir, req.File)
		}
		ps[pi].Classes = append(ps[pi].Classes, c)
		out["assumptions"], out["layout"], out["matched"] = asm, lay, matched
	case "attach":
		i, j := find(req.Name)
		if i < 0 {
			return nil, fmt.Errorf("the model has no asset class %s", req.Name)
		}
		if req.File == "" {
			return nil, errors.New("choose a file")
		}
		c := &ps[i].Classes[j]
		typ := classTypeOf(dir, *c)
		// A class that has a format keeps it (its own, shared or
		// built-in): only which file is read changes (owner's decision).
		if classHasFormat(files, dir, *c) {
			c.File = relInside(dir, req.File)
			if c.Type == "" {
				c.Type = typ
			}
			out["layout"], out["matched"], out["kept"] = resolveLayout(dir, c.Layout), map[string][]string{}, true
			break
		}
		lay := resolve(dir, c.Layout)
		if strings.HasPrefix(c.Layout, projection.BuiltinPrefix) || c.Layout == "" || classFormatShared(ps, dir, c.Name, lay) {
			lay = newClassFormat(files, dir, c.Name)
		}
		matched, err := attachClass(files, req.File, lay, c.Name, typ)
		if err != nil {
			return nil, err
		}
		c.File, c.Layout = relInside(dir, req.File), relTo(dir, lay)
		if c.Type == "" {
			c.Type = typ
		}
		out["layout"], out["matched"] = lay, matched
	case "attach_companion":
		// A companion file (a principal schedule, call schedule, penalty
		// file, or an external class's cash flows): its columns matched by
		// header to the record's fields, a new format written, the file
		// put in place of At (the file it replaces; "" adds it).
		i, j := find(req.Name)
		if i < 0 {
			return nil, fmt.Errorf("the model has no asset class %s", req.Name)
		}
		if req.File == "" {
			return nil, errors.New("choose a file")
		}
		c := &ps[i].Classes[j]
		info, ok := companionInfo[req.Record]
		if !ok || !slices.Contains(classCompanionRecords(classTypeOf(dir, *c)), req.Record) {
			return nil, fmt.Errorf("a %s class takes no %s file", classTypeLabel(classTypeOf(dir, *c)), strings.ToLower(info.Label))
		}
		list := &c.Companions
		if req.Record == assets.RecordExternalCashflows {
			list = &c.Cashflows
		}
		at := slices.IndexFunc(*list, func(f assetFileForm) bool {
			return req.At != "" && filepath.Clean(resolve(dir, f.File)) == filepath.Clean(resolve(dir, req.At))
		})
		// The file it replaces had a format: kept, only the file changes.
		if at >= 0 && (*list)[at].Layout != "" {
			(*list)[at].File = relInside(dir, req.File)
			out["layout"], out["matched"], out["kept"] = resolveLayout(dir, (*list)[at].Layout), map[string][]string{}, true
			break
		}
		lay := newClassFormat(files, dir, c.Name+"_"+info.ID)
		matched, err := attachRecord(files, req.File, lay, c.Name+" "+strings.ToLower(info.Label), req.Record, nil)
		if err != nil {
			return nil, err
		}
		entry := assetFileForm{File: relInside(dir, req.File), Layout: relTo(dir, lay)}
		if at >= 0 {
			(*list)[at] = entry
		} else {
			*list = append(*list, entry)
		}
		out["layout"], out["matched"] = lay, matched
	case "set_assumptions":
		i, j := find(req.Name)
		if i < 0 {
			return nil, fmt.Errorf("the model has no asset class %s", req.Name)
		}
		ps[i].Classes[j].Assumptions = relTo(dir, req.Assumptions)
	default:
		return nil, fmt.Errorf("unknown action %q", req.Action)
	}
	if err := s.writePortfolios(model, ps); err != nil {
		return nil, err
	}
	return out, nil
}

// newClassFile writes a new class's assumptions file,
// assets/<name>_assumptions.yaml: blank (every key blank, its blank
// meaning), a copy of class From's file, or a file extending it. Only a
// class of the same type may be started from.
func (s *Server) newClassFile(dir string, req classesReq, ps []portfolioForm) (string, error) {
	path := filepath.Join(dir, portfolioDir, classStem(req.Name)+"_assumptions.yaml")
	if s.files().Exists(path) {
		return "", fmt.Errorf("%s already exists: choose another name", path)
	}
	v := upgrade.Current(upgradeKind(docAssetClass))
	from := ""
	if req.Start == "copy" || req.Start == "extend" {
		for _, p := range ps {
			for _, c := range p.Classes {
				if c.Name == req.From && c.Assumptions != "" && classTypeOf(dir, c) == req.Type {
					from = resolve(dir, c.Assumptions)
				}
			}
		}
		if from == "" {
			return "", fmt.Errorf("no %s class %q with assumptions to start from", classTypeLabel(req.Type), req.From)
		}
	}
	var body string
	switch req.Start {
	case "", "blank":
		body = fmt.Sprintf("# Asset class assumptions for %s, saved by the Actuarigo GUI: what applies to each of its\n# holdings. Every key left out is blank (its blank meaning). Paths are relative to this file.\n\nformat_version: %d\n", req.Name, v)
	case "copy":
		var err error
		if body, err = rebaseCopy(s.files(), from, path, assets.ClassPathKeys); err != nil {
			return "", err
		}
	case "extend":
		body = extendStub(from, path, "Asset class assumptions for", req.Name, v)
	default:
		return "", fmt.Errorf("unknown start %q: blank, copy or extend", req.Start)
	}
	if err := s.files().Write(path, []byte(body)); err != nil {
		return "", err
	}
	return path, nil
}

// newClassFormat is a new holdings format file for class name:
// formats/assets/<name>.yaml, or the first of <name>_2.yaml ... not there
// yet.
func newClassFormat(files Files, dir, name string) string {
	for n := 1; ; n++ {
		f := classStem(name) + ".yaml"
		if n > 1 {
			f = fmt.Sprintf("%s_%d.yaml", classStem(name), n)
		}
		if p := filepath.Join(dir, classFormatDir, f); !files.Exists(p) {
			return p
		}
	}
}

// absentColumns are the columns the format l names that the file at path
// lacks, each read from the column headed with its field's name or blank
// (layout.Reader.Absent, through assets.NewRecordReader as every asset
// record file is read): the header alone is read. Nil when none, or the
// file cannot be opened.
func absentColumns(files Files, path string, l *layout.Layout) []layout.AbsentColumn {
	f, err := files.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	rd, err := assets.NewRecordReader(f, l)
	if err != nil {
		return nil
	}
	return rd.Absent()
}

// classHasFormat reports whether class c has a format a file chosen for it
// keeps: every format but none at all (a blank layout, or a file not on
// disk) and the empty one a class created with no holdings file gets
// (emptyClassFormat), which the first file replaces with one built by its
// headings. A built-in format, one of fixed values or rules only and one
// the page cannot read are all kept.
func classHasFormat(files Files, dir string, c classForm) bool {
	switch {
	case c.Layout == "":
		return false
	case strings.HasPrefix(c.Layout, projection.BuiltinPrefix):
		return true
	}
	raw, err := files.Read(resolve(dir, c.Layout))
	if err != nil {
		return false
	}
	return !isEmptyClassFormat(raw, classTypeOf(dir, c))
}

// isEmptyClassFormat reports whether raw is, byte for byte, the format
// emptyClassFormat writes for a class of type typ under the name it gives,
// but for the date in its first comment. Any edit, a comment included,
// makes the format the user's: kept.
func isEmptyClassFormat(raw []byte, typ string) bool {
	st, err := fromYAML(raw, "format.yaml")
	if err != nil || !strings.HasSuffix(st.Name, " holdings") {
		return false
	}
	undated := func(b []byte) string { return setUpOn.ReplaceAllString(string(b), "set up in the GUI on") }
	return undated(raw) == undated(emptyClassFormat(strings.TrimSuffix(st.Name, " holdings"), typ))
}

// setUpOn is the date in a generated format's first comment ("set up in
// the GUI on 2026-12-15").
var setUpOn = regexp.MustCompile(`set up in the GUI on \d{4}-\d{2}-\d{2}`)

// resolveLayout is a format's path as the page takes it: a built-in's name
// as written, a file's absolute.
func resolveLayout(dir, layout string) string {
	if strings.HasPrefix(layout, projection.BuiltinPrefix) {
		return layout
	}
	return resolve(dir, layout)
}

// classFormatShared reports whether a class other than name reads the
// format at lay.
func classFormatShared(ps []portfolioForm, dir, name, lay string) bool {
	for _, p := range ps {
		for _, c := range p.Classes {
			if c.Name != name && c.Layout != "" && filepath.Clean(resolve(dir, c.Layout)) == filepath.Clean(lay) {
				return true
			}
		}
	}
	return false
}

// classConstants are the values a class type fixes in its format: a
// structure (CMBS, CLO, ABS), the statement schedule BA.
func classConstants(typ string) map[string]string {
	switch typ {
	case assets.ClassCMBS, assets.ClassCLO, assets.ClassABS:
		return map[string]string{"structure": typ}
	case assets.ClassScheduleBA:
		return map[string]string{"statement_schedule": "BA"}
	}
	return nil
}

// attachClass writes the format at lay for a class of type typ reading the
// holdings file at file: its columns matched by header to the record's
// fields (headerMatch, as the product page's attach), the type's
// constants. The fields matched with their columns.
func attachClass(files Files, file, lay, name, typ string) (map[string][]string, error) {
	rec := assets.ClassRecord(typ)
	if assetCatalog(rec) == nil {
		return nil, fmt.Errorf("no class type %q", typ)
	}
	return attachRecord(files, file, lay, name+" holdings", rec, classConstants(typ))
}

// attachRecord writes the format at lay (named name) for a file of record
// rec at file: its columns matched by header to the record's fields
// (headerMatch), the constants given. The fields matched with their
// columns.
func attachRecord(files Files, file, lay, name, rec string, constants map[string]string) (map[string][]string, error) {
	cat := assetCatalog(rec)
	if cat == nil {
		return nil, fmt.Errorf("no record %q", rec)
	}
	want := map[string]bool{}
	for _, f := range cat.Fields {
		want[f.Name] = constants[f.Name] == ""
	}
	st, sn, taken, matched, err := headerMatch(files, file, name, cat, want)
	if err != nil {
		return nil, err
	}
	st.Record = rec
	for k, v := range constants {
		val := v
		st.Fields[k] = &specState{Value: &val}
	}
	var unused []string
	for _, col := range sn.Columns {
		if !taken[col.Index] {
			unused = append(unused, col.Name)
		}
	}
	raw := renderLayout(st, file, unused, time.Now())
	if _, err := assets.ParseLayout(raw, lay); err != nil {
		return nil, fmt.Errorf("the columns matched do not make a format (%v): set up its format on Assets › File formats", err)
	}
	if err := files.Write(lay, raw); err != nil {
		return nil, err
	}
	return matched, nil
}

// emptyClassFormat is the format of a class with no holdings file yet: the
// type's record and constants, a delimited file with a header, no column
// read.
func emptyClassFormat(name, typ string) []byte {
	header := true
	st := &layoutState{Name: name + " holdings", Record: assets.ClassRecord(typ), File: fileState{Type: "delimited", Delimiter: ",", Header: &header},
		Fields: map[string]*specState{}, Attributes: map[string]*specState{}}
	for k, v := range classConstants(typ) {
		val := v
		st.Fields[k] = &specState{Value: &val}
	}
	return renderLayout(st, "", nil, time.Now())
}

// classSummary is a class's holdings file as its page's source fields
// read it: the file and format, the file's columns, where the format
// reads each field (the in-force summary's mapped), the records read and
// the columns no field reads.
type classSummary struct {
	Name    string                  `json:"name"`
	Type    string                  `json:"type"`
	Inforce string                  `json:"inforce"` // the holdings file (absolute)
	Layout  string                  `json:"layout"`
	Exists  bool                    `json:"exists"`
	Records int                     `json:"records"`
	Columns []string                `json:"columns"`
	Mapped  map[string]*fieldSource `json:"mapped"`
	Unused  []string                `json:"unused"`
	// NoColumn and NoColumnAttrs are the fields and attributes the format
	// reads from a column the file lacks, with none headed with the field's
	// name to read in its place: each reads blank (the in-force summary's).
	NoColumn      []string `json:"no_column,omitempty"`
	NoColumnAttrs []string `json:"no_column_attrs,omitempty"`
	// NoColumnEntries are, by list field, its columns the file lacks with
	// no value for a blank (the in-force summary's).
	NoColumnEntries map[string][]string `json:"no_column_entries,omitempty"`
	Dims            map[string]any      `json:"dims"`
	Error           string              `json:"error,omitempty"`
	// AC2b: the Holdings, Current balances and Classification pages'.
	// First is each mapped field's first record's value, Fields its values and
	// blanks; Totals the balances' sums (each mapped balance field's);
	// Companions the companion files; Scale the rating scale; AttrNames
	// and AttrMapped the format's declared attributes and where each is
	// read; Fixed the values the class type fixes in the format; Feeds the
	// fields read from a column that another section's page uses; Words
	// the three pages' read-backs.
	First       map[string][]string      `json:"first"`
	Fields      map[string]*fieldSummary `json:"fields"`
	Totals      map[string]float64       `json:"totals"`
	Companions  []classCompanion         `json:"companions"`
	Scale       *classScale              `json:"scale"`
	AttrNames   []string                 `json:"attr_names"`
	AttrNumbers []string                 `json:"attr_numbers"`
	AttrMapped  map[string]*fieldSource  `json:"attr_mapped"`
	Fixed       map[string]string        `json:"fixed"`
	Feeds       int                      `json:"feeds"`
	Words       classWords               `json:"words"`
	// YellowText is a structured class's one note (AM3d's yellow line, AC3c):
	// how many tranches are rated below A and why that matters; "" for none.
	YellowText string `json:"yellow_text,omitempty"`
	// AC3a: AttrColumns the column each declared attribute reads (the
	// source field's In-force pick); Noun what a record is called (loan,
	// loans); Method the portfolio's default method (its words on Credit,
	// read only) and Portfolio its name.
	AttrColumns map[string]string `json:"attr_columns"`
	Noun        [2]string         `json:"noun"`
	Method      string            `json:"method"`
	Portfolio   string            `json:"portfolio"`
	// ColumnFacts are what each column of the file holds, by its name in
	// Columns (the in-force summary's column_facts, with no field's
	// conversions): the column picker's types (TB2a).
	ColumnFacts map[string]*columnFact `json:"column_facts"`
	counts      map[string]map[string]int
	// val is the valuation date its holdings are read at (holdingsDate).
	val     time.Time
	tallies []*columnTally
	flows   flowStats // an external class's cash flows files' (AC3d)
	// bonds are a bond class's counts for its read-backs (describe_bonds.go).
	bonds *bondFacts
}

func (s *Server) assetClassSummary(r *http.Request) (any, error) {
	name := r.URL.Query().Get("name")
	model := s.modelPath()
	if model == "" {
		return nil, errNoModel
	}
	files := s.files()
	ps, _, err := modelAssets(files, model)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(model)
	for _, p := range ps {
		for _, c := range p.Classes {
			if c.Name == name {
				return summarizeClass(files, dir, c, p, s.holdingsDate()), nil
			}
		}
	}
	return nil, fmt.Errorf("the model has no asset class %s", name)
}

// portfolioMethod is portfolio p's default method ("" when its file does
// not give one, or does not load).
func portfolioMethod(dir string, p portfolioForm) string {
	if p.Assumptions == "" {
		return ""
	}
	a, err := assets.LoadPortfolioAssumptions(resolve(dir, p.Assumptions), nil)
	if err != nil {
		return ""
	}
	return a.DefaultMethod
}

// summarizeClass reads class c of portfolio p's holdings file through its
// format. No projection's date is read (PJ1a §5): the holdings' dates are
// as the file gives them.
func summarizeClass(files Files, dir string, c classForm, p portfolioForm, val time.Time) *classSummary {
	out := &classSummary{Name: c.Name, Type: classTypeOf(dir, c), Inforce: resolve(dir, c.File), Layout: layoutRef(dir, c.Layout),
		Columns: []string{}, Mapped: map[string]*fieldSource{}, Unused: []string{}, Dims: map[string]any{},
		First: map[string][]string{}, Fields: map[string]*fieldSummary{}, Totals: map[string]float64{}, AttrNames: []string{}, AttrNumbers: []string{}, AttrMapped: map[string]*fieldSource{},
		Fixed: map[string]string{}, AttrColumns: map[string]string{}, Portfolio: p.Name}
	out.Noun[0], out.Noun[1] = classNoun(out.Type)
	out.Method = portfolioMethod(dir, p)
	for k, v := range classConstants(out.Type) {
		out.Fixed[k] = v
	}
	out.Scale = classScaleOf(dir, out.Type, p)
	out.val = val
	out.Companions, out.flows = classCompanions(files, dir, out.Type, c, val)
	defer func() { out.Feeds = classFeeds(out); out.Words = classWordsOf(out) }()
	if strings.HasPrefix(c.Layout, projection.BuiltinPrefix) {
		out.Error = "it is read through a built-in format"
		return out
	}
	l, err := assets.LoadLayout(out.Layout)
	if err != nil {
		out.Error = uiErr(err)
		return out
	}
	out.Exists = files.Exists(out.Inforce)
	// A column the format names that the file lacks: read from the column
	// headed with the field's name (every pass by heading reads that one:
	// ReadingFrom), as the format's value for a blank (its mapping stays,
	// said absent), or blank (named in the page's one quiet note).
	var absent []layout.AbsentColumn
	if out.Exists {
		absent = absentColumns(files, out.Inforce, l)
	}
	readFrom, valued := map[string]string{}, map[string][]string{}
	var attrValued []string
	for _, a := range absent {
		multi := false
		for _, m := range l.Mappings() {
			if m.Field == a.Name && !a.Attribute {
				multi = len(m.Columns) > 0 || len(m.Positions) > 0
			}
		}
		switch {
		case a.ReadFrom != "":
			readFrom[a.Name] = a.ReadFrom
		case a.Attribute && a.Blank != "":
			attrValued = append(attrValued, a.Name)
		case a.Blank != "":
			valued[a.Name] = append(valued[a.Name], a.Heading) // a list's entries: each absent one
		case a.Attribute:
			out.NoColumnAttrs = appendNew(out.NoColumnAttrs, a.Name)
		case multi:
			if out.NoColumnEntries == nil {
				out.NoColumnEntries = map[string][]string{}
			}
			out.NoColumnEntries[a.Name] = append(out.NoColumnEntries[a.Name], a.Heading)
		default:
			out.NoColumn = appendNew(out.NoColumn, a.Name)
		}
	}
	if len(readFrom) > 0 {
		l = l.ReadingFrom(readFrom)
	}
	for _, m := range l.Mappings() {
		if slices.Contains(out.NoColumn, m.Field) && m.Column != "" {
			continue // read blank, as a field the format does not map
		}
		out.Mapped[m.Field] = sourceOf(m)
		out.Mapped[m.Field].Absent, out.Mapped[m.Field].AbsentColumns = valued[m.Field] != nil, valued[m.Field]
	}
	// The attributes: one reading the format's default is said absent; one
	// reading blank reads no column (as a field the format does not map).
	defer func() {
		for _, a := range attrValued {
			if mp := out.AttrMapped[a]; mp != nil {
				mp.Absent, mp.AbsentColumns = true, slices.Clone(mp.Columns)
			}
		}
		for _, a := range out.NoColumnAttrs {
			delete(out.AttrMapped, a)
			delete(out.AttrColumns, a)
		}
	}()
	classHoldingsInfo(files, out, l)
	if !out.Exists {
		return out
	}
	if isBondType(out.Type) {
		out.bonds = observeBonds(files, out, l)
	}
	il := &projection.InforceLayout{Layout: l}
	for _, col := range fileColumns(files, out.Inforce, il) {
		out.Columns = append(out.Columns, col.Name)
	}
	out.ColumnFacts = map[string]*columnFact{}
	for i, name := range out.Columns {
		t := &columnTally{}
		if i < len(out.tallies) {
			t = out.tallies[i]
		}
		out.ColumnFacts[name] = &columnFact{Filled: t.filled, Blanks: t.blanks, NotNumbers: t.bad, NotNumberValues: t.badValues, Dates: t.dates}
	}
	out.Unused = unusedInFile(files, out.Inforce, out.Layout, il)
	for _, c := range readFrom {
		out.Unused = slices.DeleteFunc(out.Unused, func(u string) bool { return u == c })
	}
	fr := readAssetFile(files, dir, "holdings", assetFileForm{File: c.File, Layout: c.Layout}, val)
	out.Records = fr.Accepted
	if structuredType(out.Type) {
		out.YellowText = yellowNoteText(fr.bonds)
	}
	if fr.Error != "" {
		out.Error = fr.Error
	}
	return out
}
