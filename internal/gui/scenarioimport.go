package gui

// Bring your own scenario file (SCN_1): a scenario CSV from outside
// Actuarigo (an ESG run, a regulator's set, a client's file) picked where a
// scenario set is wanted. POST /api/scenario-sniff reads its header and a
// sample of rows through the in-force layout sniff (sniff, layoutwizard.go)
// and proposes the description file (the scenario layout the loaders read:
// which column is the scenario, which the month, which the tenors or
// indices); POST /api/scenario-save writes it to the model folder's
// scenarios/ folder, pointing at the CSV where it is, once the engine's
// loader has read it in memory. A description this sheet wrote carries
// describedMark in its first line, and only such a file reopens on the
// sheet (Economics › Scenario sets' Edit).

import (
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// describedMark starts the first line of a description the sheet wrote.
const describedMark = "# Described in the Actuarigo GUI from "

// The headers read as the scenario number and the projection month, and
// those that say the file is by year or long (a tenor column), matched
// case-insensitively.
var (
	scenarioHeaders = []string{"scenario", "scen", "scenario_number", "scenario_id", "sim", "simulation", "trial", "path"}
	monthHeaders    = []string{"time", "month", "months", "t", "proj_month", "projection_month"}
	yearHeaders     = []string{"year", "years", "yr", "proj_year", "projection_year"}
	longHeaders     = []string{"tenor", "term", "maturity", "tenor_months", "term_months", "maturity_months"}
)

// tenorWords reads a header as a tenor once spaces, underscores, hyphens
// and dots are dropped: 3m, 10y, 10yr, 10years, 6months, y10, m3.
var (
	tenorAfter  = regexp.MustCompile(`^0*([1-9][0-9]{0,3})(m|mo|mos|mth|mths|month|months|y|yr|yrs|year|years)$`)
	tenorBefore = regexp.MustCompile(`^([my])0*([1-9][0-9]{0,3})$`)
	tenorStrip  = strings.NewReplacer(" ", "", "_", "", "-", "", ".", "")
	indexChars  = regexp.MustCompile(`[^A-Za-z0-9_]`)
)

// canonicalTenor is a header's tenor label (10y, 3m), "" when it reads as
// none.
func canonicalTenor(header string) string {
	s := tenorStrip.Replace(strings.ToLower(strings.TrimSpace(header)))
	n, unit := "", ""
	if m := tenorAfter.FindStringSubmatch(s); m != nil {
		n, unit = m[1], m[2][:1]
	} else if m := tenorBefore.FindStringSubmatch(s); m != nil {
		n, unit = m[2], m[1]
	} else {
		return ""
	}
	label := n + unit
	if _, err := scenarios.ParseTenor(label); err != nil {
		return ""
	}
	return label
}

// indexNameOf is a header as an index name: characters outside
// [A-Za-z0-9_] as _ (the loader's rule).
func indexNameOf(header string) string {
	return indexChars.ReplaceAllString(strings.TrimSpace(header), "_")
}

// headerIs finds the first header matching one of names, case-insensitively.
func headerIs(headers []string, names []string) string {
	for _, h := range headers {
		if slices.Contains(names, strings.ToLower(strings.TrimSpace(h))) {
			return h
		}
	}
	return ""
}

type scenarioColumn struct {
	Column string `json:"column"` // the file's header
	Tenor  string `json:"tenor,omitempty"`
	Index  string `json:"index,omitempty"`
}

// scenarioDescription is the sheet's state: what the description file
// says. The sniff proposes it, the sheet edits it, the save writes it.
type scenarioDescription struct {
	CSV         string           `json:"csv" path:"file"` // the data file, absolute
	Kind        string           `json:"kind"`            // interest or index
	Name        string           `json:"name"`
	Delimiter   string           `json:"delimiter"`
	SkipRows    int              `json:"skip_rows"`
	Scenario    string           `json:"scenario"`
	Time        string           `json:"time"`
	Columns     []scenarioColumn `json:"columns"` // the tenor or index columns
	Percent     bool             `json:"percent"` // interest: rates as percents (scale 0.01)
	RateType    string           `json:"rate_type"`
	Compounding string           `json:"compounding"`
	Edit        string           `json:"edit,omitempty" path:"file"` // the description being edited
	// Dry (a save's request only): read the description, write nothing
	// (the sheet's summary as its choices change).
	Dry bool `json:"dry,omitempty"`
	// Header (a dry save's request only): the CSV's columns as the sniff
	// read them, for the answer's not_read (none given: read again).
	Header []string `json:"header,omitempty"`
}

type scenarioSummary struct {
	Scenarios  int      `json:"scenarios"`
	FirstMonth int      `json:"first_month"`
	LastMonth  int      `json:"last_month"`
	Labels     []string `json:"labels"`
}

type scenarioSniffResp struct {
	scenarioDescription
	Headers []string `json:"headers"`
	NotRead []string `json:"not_read"`
	// Detected says which parts came from the header (the sheet asks
	// about the rest): scenario, time, columns.
	Detected map[string]bool  `json:"detected"`
	Note     string           `json:"note,omitempty"`     // percents, a year column
	Summary  *scenarioSummary `json:"summary,omitempty"`  // what the loader read from the proposal
	Problem  string           `json:"problem,omitempty"`  // the loader's error on the proposal, in plain words
	Existing string           `json:"existing,omitempty"` // a description in the model folder already reading this CSV
	Error    string           `json:"error,omitempty"`    // a refusal: the file cannot be described
	// LayoutKind is a .yaml's kind as a scenario layout (interest, index,
	// "" for none), when it is not reopened on the sheet.
	LayoutKind string `json:"layout_kind,omitempty"`
}

type scenarioSniffReq struct {
	Path string `json:"path" path:"file"` // the CSV, or a description (a .yaml)
	Kind string `json:"kind"`
	// Edit reopens a description this sheet wrote (path, a .yaml) on the
	// sheet; without it a .yaml is only said to be a layout of its kind.
	Edit bool `json:"edit"`
}

// modelFolder is the folder of the open model ("" with none).
func (s *Server) modelFolder() string {
	if m := s.projections().Model; m != "" {
		return filepath.Dir(m)
	}
	return ""
}

func (s *Server) postScenarioSniff(r *http.Request) (any, error) {
	req, err := decode[scenarioSniffReq](r)
	if err != nil {
		return nil, err
	}
	if req.Kind != "interest" && req.Kind != "index" {
		return nil, fmt.Errorf("kind %q must be interest or index", req.Kind)
	}
	return s.scenarioSniff(req), nil
}

// scenarioSniff proposes a description of the CSV at req.Path, or, for a
// description this sheet wrote, reads it back over a sniff of its CSV.
func (s *Server) scenarioSniff(req scenarioSniffReq) *scenarioSniffResp {
	files := s.files()
	var edit *scenarioDescription
	csv := req.Path
	if strings.EqualFold(filepath.Ext(req.Path), ".yaml") && !req.Edit {
		return &scenarioSniffResp{LayoutKind: setKind(yamlTop(files, req.Path))}
	}
	if req.Edit {
		d, err := readDescribed(files, req.Path)
		if err != nil {
			return &scenarioSniffResp{Error: uiErr(err)}
		}
		edit, csv = d, d.CSV
		req.Kind = d.Kind
	}
	out := sniffScenarioCSV(files, csv, req.Kind)
	if out.Error != "" {
		return out
	}
	if edit != nil {
		out.scenarioDescription = *edit
		out.Detected = map[string]bool{"scenario": true, "time": true, "columns": true}
		out.NotRead = notRead(out.Headers, edit)
		out.Note = ""
	} else if dir := s.modelFolder(); dir != "" {
		out.Existing = describedIn(&s.parsed, files, dir, csv, req.Kind)
	}
	target := s.describePath(&out.scenarioDescription)
	if raw, err := renderDescription(&out.scenarioDescription, target); err == nil {
		sum, err := loadDescription(&out.scenarioDescription, target, raw)
		if err != nil {
			out.Problem = uiErr(err)
		}
		out.Summary = sum
	}
	return out
}

// sniffScenarioCSV reads the CSV's header and sample (the layout sniff)
// and proposes its description.
func sniffScenarioCSV(files Files, csv, kind string) *scenarioSniffResp {
	base := strings.TrimSuffix(filepath.Base(csv), filepath.Ext(csv))
	out := &scenarioSniffResp{scenarioDescription: scenarioDescription{CSV: csv, Kind: kind, Name: setFileName(base),
		Columns: []scenarioColumn{}, RateType: scenarios.RateSpot, Compounding: scenarios.CompoundAnnual},
		Headers: []string{}, NotRead: []string{}, Detected: map[string]bool{}}
	sn := sniff(files, sniffReq{Path: csv})
	if sn.Error != "" && len(sn.Columns) == 0 {
		out.Error = fmt.Sprintf("%s could not be read: %s", filepath.Base(csv), sn.Error)
		return out
	}
	if sn.FileType != "delimited" || len(sn.Columns) < 3 {
		out.Error = fmt.Sprintf("%s isn't a scenario file. Choose the scenario CSV, or its description file.", filepath.Base(csv))
		return out
	}
	if !sn.Header {
		out.Error = "This file has no header row. Add one naming the scenario, month and tenor columns."
		return out
	}
	out.Delimiter, out.SkipRows = sn.Delimiter, sn.SkipRows
	for _, c := range sn.Columns {
		out.Headers = append(out.Headers, c.Name)
	}
	out.Scenario = headerIs(out.Headers, scenarioHeaders)
	out.Time = headerIs(out.Headers, monthHeaders)
	out.Detected["scenario"], out.Detected["time"] = out.Scenario != "", out.Time != ""
	if out.Time == "" {
		if y := headerIs(out.Headers, yearHeaders); y != "" {
			out.Note = fmt.Sprintf("This file looks to be by year (column %s). Scenario files are read by month: one row per scenario and month, from month 0.", y)
		}
	}
	var rest []sniffColumn
	for _, c := range sn.Columns {
		if c.Name != out.Scenario && c.Name != out.Time {
			rest = append(rest, c)
		}
	}
	switch kind {
	case "interest":
		months := map[int]bool{}
		type tenorCol struct {
			col    scenarioColumn
			months int
		}
		var tcs []tenorCol
		for _, c := range rest {
			label := canonicalTenor(c.Name)
			if label == "" {
				out.NotRead = append(out.NotRead, c.Name)
				continue
			}
			t, _ := scenarios.ParseTenor(label)
			if months[t.Months] { // the same term twice: the first is read
				out.NotRead = append(out.NotRead, c.Name)
				continue
			}
			months[t.Months] = true
			tcs = append(tcs, tenorCol{scenarioColumn{Column: c.Name, Tenor: label}, t.Months})
		}
		if len(tcs) == 0 && headerIs(out.Headers, longHeaders) != "" {
			out.Error = "One column per tenor is needed: one row per scenario and month, with a column for each tenor (such as 3m, 1y, 10y). This file has the tenor in a column of its own."
			return out
		}
		sort.SliceStable(tcs, func(i, j int) bool { return tcs[i].months < tcs[j].months })
		for _, t := range tcs {
			out.Columns = append(out.Columns, t.col)
		}
		// Percents: the sampled rates' median above 1.
		var vals []float64
		for _, row := range sn.Rows {
			for _, t := range tcs {
				if k := slices.Index(out.Headers, t.col.Column); k >= 0 && k < len(row) {
					if x, err := yamlx.ParseFinite(strings.TrimSpace(row[k])); err == nil {
						vals = append(vals, x)
					}
				}
			}
		}
		if len(vals) > 0 {
			sort.Float64s(vals)
			if vals[len(vals)/2] > 1 {
				out.Percent = true
				out.Note = strings.TrimSpace(out.Note + " These look like percents (4.0 = 4%).")
			}
		}
	case "index":
		for _, c := range rest {
			if !c.Number {
				out.NotRead = append(out.NotRead, c.Name)
				continue
			}
			out.Columns = append(out.Columns, scenarioColumn{Column: c.Name, Index: indexNameOf(c.Name)})
		}
	}
	out.Detected["columns"] = len(out.Columns) > 0
	return out
}

// notRead are the headers a description does not read.
func notRead(headers []string, d *scenarioDescription) []string {
	out := []string{}
	for _, h := range headers {
		if h == d.Scenario || h == d.Time || slices.ContainsFunc(d.Columns, func(c scenarioColumn) bool { return c.Column == h }) {
			continue
		}
		out = append(out, h)
	}
	return out
}

// setFileName is a name as a set's file name: letters, digits, _ and -.
func setFileName(name string) string {
	n := strings.Trim(regexp.MustCompile(`[^A-Za-z0-9_-]+`).ReplaceAllString(strings.TrimSpace(name), "_"), "_")
	if n == "" {
		return "scenarios"
	}
	return n
}

// describePath is where a description is written: the file edited, else
// the model folder's scenarios/<name>.yaml (else beside the CSV, with no
// model open).
func (s *Server) describePath(d *scenarioDescription) string {
	if d.Edit != "" {
		return d.Edit
	}
	dir := s.modelFolder()
	if dir == "" {
		dir = filepath.Dir(d.CSV)
	} else {
		dir = filepath.Join(dir, "scenarios")
	}
	return filepath.Join(dir, setFileName(d.Name)+".yaml")
}

// describedIn is a description under dir of kind reading csv, "" when
// there is none.
func describedIn(c *parseCache, files Files, dir, csv, kind string) string {
	want := filepath.Clean(csv)
	for _, p := range scenarioLayoutsIn(c, files, dir) {
		top := yamlTop(files, p)
		if setKind(top) != kind {
			continue
		}
		f, _ := top["file"].(map[string]any)
		path, _ := f["path"].(string)
		if path != "" && filepath.Clean(resolve(filepath.Dir(p), path)) == want {
			return p
		}
	}
	return ""
}

// renderDescription is the description file written at target.
func renderDescription(d *scenarioDescription, target string) ([]byte, error) {
	q := yamlx.QuoteTextScalar
	csvPath := d.CSV
	if rel, err := filepath.Rel(filepath.Dir(target), d.CSV); err == nil && filepath.IsAbs(d.CSV) {
		csvPath = filepath.ToSlash(rel)
	}
	var b strings.Builder
	what := "Interest rate scenarios"
	if d.Kind == "index" {
		what = "Index scenarios"
	}
	fmt.Fprintf(&b, "%s%s.\n# %s: one row per scenario and month (0 = the valuation date). The data file's path is relative to this file.\n", describedMark, filepath.Base(d.CSV), what)
	fmt.Fprintf(&b, "name: %s\nfile:\n  path: %s\n", q(d.Name), q(csvPath))
	if d.Delimiter != "" && d.Delimiter != "," {
		delim := d.Delimiter
		if delim == "\t" {
			delim = "tab"
		}
		fmt.Fprintf(&b, "  delimiter: %s\n", q(delim))
	}
	if d.SkipRows > 0 {
		fmt.Fprintf(&b, "  skip_rows: %d\n", d.SkipRows)
	}
	fmt.Fprintf(&b, "scenario: {column: %s}\ntime: {column: %s}\n", q(d.Scenario), q(d.Time))
	if d.Kind == "index" {
		b.WriteString("indices:\n")
		for _, c := range d.Columns {
			fmt.Fprintf(&b, "  - {index: %s, column: %s}\n", q(c.Index), q(c.Column))
		}
	} else {
		b.WriteString("tenors:\n")
		for _, c := range d.Columns {
			scale := ""
			if d.Percent {
				scale = ", scale: 0.01"
			}
			fmt.Fprintf(&b, "  - {tenor: %s, column: %s%s}\n", q(c.Tenor), q(c.Column), scale)
		}
		rt, cp := d.RateType, d.Compounding
		if rt != "" && rt != scenarios.RateSpot || cp != "" && cp != scenarios.CompoundAnnual {
			if rt == "" {
				rt = scenarios.RateSpot
			}
			if cp == "" {
				cp = scenarios.CompoundAnnual
			}
			fmt.Fprintf(&b, "rates: {type: %s, compounding: %s}\n", yamlx.TextScalar(rt), yamlx.TextScalar(cp))
		}
	}
	return []byte(b.String()), nil
}

// loadDescription reads the description through the engine's loader, in
// memory, as the file at target: what it reads, or the loader's error in
// plain words (files named by their names, not their folders).
func loadDescription(d *scenarioDescription, target string, raw []byte) (*scenarioSummary, error) {
	sum := &scenarioSummary{Labels: []string{}}
	var err error
	lastOf := func(n int) {
		sum.LastMonth = max(sum.LastMonth, n-1)
	}
	if d.Kind == "index" {
		var l scenarios.IndexLevels
		if l, err = scenarios.ParseIndexLevels(target, raw); err == nil {
			sum.Scenarios, sum.Labels = len(l.Scenarios), slices.Clone(l.Indices)
			for _, sc := range l.Scenarios {
				lastOf(len(sc.Levels))
			}
		}
	} else {
		var r scenarios.InterestRates
		if r, err = scenarios.ParseInterestRates(target, raw); err == nil {
			sum.Scenarios = len(r.Scenarios)
			for _, t := range r.Tenors {
				sum.Labels = append(sum.Labels, t.Label)
			}
			for _, sc := range r.Scenarios {
				lastOf(len(sc.Rates))
			}
		}
	}
	if err != nil {
		msg := err.Error()
		for _, p := range []string{target, d.CSV} {
			msg = strings.ReplaceAll(msg, p, filepath.Base(p))
		}
		return nil, fmt.Errorf("%s", msg)
	}
	return sum, nil
}

// describedLayout is a description file as this sheet writes it.
type describedLayout struct {
	Name string `yaml:"name"`
	File struct {
		Path      string `yaml:"path"`
		Delimiter string `yaml:"delimiter"`
		SkipRows  int    `yaml:"skip_rows" blank:"0" blankclass:"feature"`
	} `yaml:"file"`
	Scenario struct {
		Column string `yaml:"column"`
	} `yaml:"scenario"`
	Time struct {
		Column string `yaml:"column"`
	} `yaml:"time"`
	Tenors []struct {
		Tenor  string   `yaml:"tenor"`
		Column string   `yaml:"column"`
		Scale  *float64 `yaml:"scale" blank:"0" blankclass:"feature"`
	} `yaml:"tenors"`
	Indices []struct {
		Index  string `yaml:"index"`
		Column string `yaml:"column"`
	} `yaml:"indices"`
	Rates *struct {
		Type        string `yaml:"type"`
		Compounding string `yaml:"compounding"`
	} `yaml:"rates"`
}

// isDescribed reports whether raw is a description this sheet wrote.
func isDescribed(raw []byte) bool { return strings.HasPrefix(string(raw), describedMark) }

// readDescribed reads back a description this sheet wrote.
func readDescribed(files Files, path string) (*scenarioDescription, error) {
	raw, err := files.Read(path)
	if err != nil {
		return nil, err
	}
	if !isDescribed(raw) {
		return nil, fmt.Errorf("%s was not described here: open it as a file to change it", filepath.Base(path))
	}
	var l describedLayout
	if err := yamlx.Decode(raw, &l); err != nil {
		return nil, fmt.Errorf("%s cannot be read: %v", filepath.Base(path), yamlx.Brief(err))
	}
	d := &scenarioDescription{CSV: resolve(filepath.Dir(path), l.File.Path), Kind: "interest", Name: l.Name, Delimiter: l.File.Delimiter,
		SkipRows: l.File.SkipRows, Scenario: l.Scenario.Column, Time: l.Time.Column, Columns: []scenarioColumn{},
		RateType: scenarios.RateSpot, Compounding: scenarios.CompoundAnnual, Edit: path}
	if d.Delimiter == "tab" {
		d.Delimiter = "\t"
	}
	if d.Delimiter == "" {
		d.Delimiter = ","
	}
	if len(l.Indices) > 0 {
		d.Kind = "index"
		for _, x := range l.Indices {
			d.Columns = append(d.Columns, scenarioColumn{Column: x.Column, Index: x.Index})
		}
	}
	for _, t := range l.Tenors {
		d.Columns = append(d.Columns, scenarioColumn{Column: t.Column, Tenor: t.Tenor})
		if t.Scale != nil && *t.Scale == 0.01 {
			d.Percent = true
		}
	}
	if l.Rates != nil {
		if l.Rates.Type != "" {
			d.RateType = l.Rates.Type
		}
		if l.Rates.Compounding != "" {
			d.Compounding = l.Rates.Compounding
		}
	}
	return d, nil
}

type scenarioSaveResp struct {
	Path    string           `json:"path,omitempty"`
	Name    string           `json:"name,omitempty"`
	Summary *scenarioSummary `json:"summary,omitempty"`
	Error   string           `json:"error,omitempty"` // in plain words, shown on the sheet
	// NotRead (a dry save's) are the CSV's columns the description as it
	// stands does not use (notRead), for the sheet's Not read line.
	NotRead []string `json:"not_read"`
}

// postScenarioSave writes the sheet's description once the loader has
// read it in memory; nothing is written when it cannot be read.
func (s *Server) postScenarioSave(r *http.Request) (any, error) {
	d, err := decode[scenarioDescription](r)
	if err != nil {
		return nil, err
	}
	if d.Kind != "interest" && d.Kind != "index" {
		return nil, fmt.Errorf("kind %q must be interest or index", d.Kind)
	}
	out, err := s.saveScenario(d)
	if err != nil {
		return nil, err
	}
	if d.Dry {
		headers := d.Header
		if len(headers) == 0 {
			for _, c := range sniff(s.files(), sniffReq{Path: d.CSV}).Columns {
				headers = append(headers, c.Name)
			}
		}
		out.NotRead = notRead(headers, &d)
	}
	return out, nil
}

// saveScenario is postScenarioSave's check and write of a description.
func (s *Server) saveScenario(d scenarioDescription) (scenarioSaveResp, error) {
	files := s.files()
	if d.Edit != "" {
		raw, err := files.Read(d.Edit)
		if err != nil || !isDescribed(raw) {
			return scenarioSaveResp{Error: fmt.Sprintf("%s was not described here: open it as a file to change it", filepath.Base(d.Edit))}, nil
		}
	}
	switch {
	case strings.TrimSpace(d.Name) == "":
		return scenarioSaveResp{Error: "Give the set a name."}, nil
	case d.Scenario == "" || d.Time == "":
		return scenarioSaveResp{Error: "Choose the scenario column and the month column."}, nil
	case len(d.Columns) == 0 && d.Kind == "interest":
		return scenarioSaveResp{Error: "No column reads as a tenor: give at least one column's tenor (such as 3m or 10y)."}, nil
	case len(d.Columns) == 0:
		return scenarioSaveResp{Error: "No column reads as an index: give at least one column's index name."}, nil
	}
	target := s.describePath(&d)
	if d.Edit == "" && files.Exists(target) && !d.Dry {
		return scenarioSaveResp{Error: fmt.Sprintf("A scenario set named %s is already in this model: choose another name.", setName(target))}, nil
	}
	raw, err := renderDescription(&d, target)
	if err != nil {
		return scenarioSaveResp{}, err
	}
	sum, err := loadDescription(&d, target, raw)
	if err != nil {
		return scenarioSaveResp{Error: uiErr(err)}, nil
	}
	if d.Dry {
		return scenarioSaveResp{Summary: sum}, nil
	}
	if err := files.Write(target, raw); err != nil {
		return scenarioSaveResp{}, err
	}
	return scenarioSaveResp{Path: target, Name: setName(target), Summary: sum}, nil
}
