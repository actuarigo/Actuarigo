package gui

// The product page's in-force sections (SPEC_I2): what the line's
// in-force summary adds for them (each field's first rows and where it is
// read, the named checks, the policies part-way through an index term)
// and POST /api/inforce/attach, which matches a file's columns to the
// product's inputs by header and writes its format at once.
//
// Which inputs a product's page lists is the page's to decide (the
// feature table as the catalog serves it, wizardFields, narrowed by the
// features on and the setup answers, which the form knows): the attach
// request names them.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// firstRows is how many rows' values the page shows for each field.
const firstRows = 3

// fieldSource is where a layout reads one field, for the source picker:
// its columns (header names, or Column n), or a constant, with its scale
// and blank.
type fieldSource struct {
	Columns []string `json:"columns,omitempty"`
	// Absent is set when the file lacks the column (AbsentColumns: those
	// of a list's columns it lacks) and every record reads the format's
	// value for a blank (Blank) in its place.
	Absent        bool     `json:"absent,omitempty"`
	AbsentColumns []string `json:"absent_columns,omitempty"`
	Value         *string  `json:"value,omitempty"`
	List          []string `json:"list,omitempty"`
	Scale         float64  `json:"scale,omitempty"`
	Blank         *string  `json:"blank,omitempty"`
	// Rules, or Table and TableColumns, give a field from other in-force
	// fields in place of a column (UI03): its rule list as the file writes
	// it, or its table (the path as written) and the table's headers
	// mapped to in-force fields.
	Rules        []any             `json:"rules,omitempty"`
	Table        string            `json:"table,omitempty"`
	TableColumns map[string]string `json:"table_columns,omitempty"`
}

// sourceOf is a mapping as the picker shows it.
func sourceOf(m projection.FieldMapping) *fieldSource {
	s := &fieldSource{Value: m.Constant, List: m.List, Blank: m.Blank, Rules: m.Rules, Table: m.FromTable, TableColumns: m.TableColumns}
	if m.Scale != 1 {
		s.Scale = m.Scale
	}
	switch {
	case len(m.Columns) > 0:
		s.Columns = slices.Clone(m.Columns)
	case len(m.Positions) > 0:
		for _, p := range m.Positions {
			s.Columns = append(s.Columns, fmt.Sprintf("Column %d", p))
		}
	case m.Column != "":
		s.Columns = []string{m.Column}
	case m.Position > 0:
		s.Columns = []string{fmt.Sprintf("Column %d", m.Position)}
	case m.Start > 0:
		s.Columns = []string{fmt.Sprintf("characters %d–%d", m.Start, m.Start+m.Length-1)}
	}
	return s
}

// namedCheck is one of the page's checks on the file: a field, what it
// found in words, the rows it counted and whether that is as it should be.
type namedCheck struct {
	ID    string `json:"id"`
	Field string `json:"field"`
	Text  string `json:"text"`
	Count int    `json:"count"`
	OK    bool   `json:"ok"`
}

// fileChecks counts, over the rows that convert, what the named checks
// test, for the fields the layout maps.
type fileChecks struct {
	maps                                 func(string) bool
	rows, avDiffers, aboveAV, ageBad     int
	ageMissing, ageGiven, withdrawingMCV int
}

func newFileChecks(l *projection.InforceLayout) *fileChecks { return &fileChecks{maps: l.Maps} }

// cellNumber is a cell's number, NaN when blank or not one.
func cellNumber(s string) float64 {
	x, err := yamlx.ParseFinite(strings.TrimSpace(s))
	if err != nil {
		return math.NaN()
	}
	return x
}

func (c *fileChecks) observe(get func(string) string) {
	c.rows++
	if c.maps("account_value") && c.maps("strategy_values") {
		if av := cellNumber(get("account_value")); !math.IsNaN(av) {
			sum := 0.0
			for _, v := range strings.Split(get("strategy_values"), "|") {
				if x := cellNumber(v); !math.IsNaN(x) {
					sum += x
				}
			}
			if !projection.StrategyValuesAccepted(av, sum) {
				c.avDiffers++
			}
		}
	}
	if c.maps("glwb_benefit_base") && c.maps("account_value") {
		if b, av := cellNumber(get("glwb_benefit_base")), cellNumber(get("account_value")); b > av {
			c.aboveAV++
		}
	}
	if !c.maps("glwb_withdrawals_started") {
		return
	}
	// The engine's reader: Y, yes, true or 1 in any case (fieldReader.yesNo);
	// blank or a spelling it refuses counts as not started here.
	started, _ := yamlx.ParseYesNo(strings.TrimSpace(get("glwb_withdrawals_started")))
	if c.maps("glwb_start_age") {
		blank := strings.TrimSpace(get("glwb_start_age")) == ""
		switch {
		case started && blank:
			c.ageMissing++
		case !started && !blank:
			c.ageGiven++
		}
	}
	if started && (!c.maps("minimum_cash_value") || strings.TrimSpace(get("minimum_cash_value")) == "") {
		c.withdrawingMCV++
	}
}

// rowsText is "1 row", "12 rows".
func rowsText(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// result is the checks that apply: those whose fields the layout maps.
func (c *fileChecks) result() []namedCheck {
	out := []namedCheck{}
	if c.maps("account_value") && c.maps("strategy_values") {
		k := namedCheck{ID: "av_strategies", Field: "account_value", Count: c.avDiffers, OK: c.avDiffers == 0, Text: "Equals the strategy values on every row"}
		if !k.OK {
			k.Text = "Differs from the strategy values on " + rowsText(c.avDiffers, "row")
		}
		out = append(out, k)
	}
	if c.maps("glwb_benefit_base") && c.maps("account_value") {
		out = append(out, namedCheck{ID: "glwb_base", Field: "glwb_benefit_base", Count: c.aboveAV, OK: true, Text: "Above the account value on " + rowsText(c.aboveAV, "row")})
	}
	if c.maps("glwb_withdrawals_started") && c.maps("glwb_start_age") {
		k := namedCheck{ID: "glwb_start_age", Field: "glwb_start_age", Count: c.ageMissing + c.ageGiven, OK: c.ageMissing+c.ageGiven == 0, Text: "Blank only where withdrawals have not started"}
		var bad []string
		if c.ageMissing > 0 {
			bad = append(bad, "blank on "+rowsText(c.ageMissing, "row")+" where withdrawals have started")
		}
		if c.ageGiven > 0 {
			bad = append(bad, "given on "+rowsText(c.ageGiven, "row")+" where they have not")
		}
		if len(bad) > 0 {
			k.Text = upperFirst(strings.Join(bad, "; "))
		}
		out = append(out, k)
	}
	if c.maps("glwb_withdrawals_started") {
		k := namedCheck{ID: "glwb_mcv", Field: "minimum_cash_value", Count: c.withdrawingMCV, OK: c.withdrawingMCV == 0, Text: "Present for every withdrawing policy"}
		if !k.OK {
			k.Text = "Missing on " + rowsText(c.withdrawingMCV, "withdrawing policy")
			k.Text = strings.Replace(k.Text, "policys", "policies", 1)
		}
		out = append(out, k)
	}
	return out
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// termHistory counts the records holding index strategies whose file gives
// the months into the term (term_months_elapsed) by the strategies held
// and those months; MidTerm reads it against the basis' terms. A record
// the file gives no months for is not counted: where it is in its term
// depends on the valuation date, which the run has (a page outside a
// projection uses none).
type termHistory map[string]map[int]int

func (h termHistory) add(mp *projection.ModelPoint) {
	p := mp.FIA.TermMonthsElapsed
	if len(mp.FIA.Strategies) == 0 || p == nil {
		return
	}
	key := strings.Join(mp.FIA.Strategies, "|")
	if h[key] == nil {
		h[key] = map[int]int{}
	}
	h[key][*p]++
}

// midTerm is the records part-way through the term of an index strategy
// they hold, as the file gives it: months into the term not a whole number
// of the strategy's terms (terms: by strategy name, months; a strategy not
// in it is taken as 12 months, a fixed strategy as none).
func (h termHistory) midTerm(terms map[string]int) int {
	n := 0
	for key, whens := range h {
		names := strings.Split(key, "|")
		for elapsed, count := range whens {
			if slices.ContainsFunc(names, func(s string) bool {
				t, ok := terms[s]
				if !ok {
					t = 12
				}
				return t > 0 && elapsed%t != 0
			}) {
				n += count
			}
		}
	}
	return n
}

// strategyTerms are a basis' strategies' terms in months, by name: 0 for a
// fixed strategy.
func strategyTerms(b *assumptions.Basis) map[string]int {
	out := map[string]int{}
	var fia *assumptions.FixedIndexedAnnuity
	switch {
	case b == nil:
	case b.FixedIndexedAnnuity != nil:
		fia = b.FixedIndexedAnnuity
	case b.IndexedUniversalLife != nil:
		fia = b.IndexedUniversalLife.Indexed
	}
	if fia == nil {
		return out
	}
	for _, s := range fia.Strategies {
		out[s.Name] = 0
		if s.Method.Indexed() {
			out[s.Name] = s.TermMonths
		}
	}
	return out
}

// lineBasis loads a line's basis as the run does (the projection's
// scenarios), through the cache c (nil: none); nil when it does not load.
func lineBasis(c *parseCache, proj string, l lineForm) *assumptions.Basis {
	if l.Assumptions == "" {
		return nil
	}
	b, err := c.runBasis(proj, resolve(filepath.Dir(proj), l.Assumptions))
	if err != nil {
		return nil
	}
	return b
}

// lineSummary adds to a line's summary what its basis and the projection
// say: the characteristics the basis varies by, the needed fields the
// basis gives (a rate_per_1000 premium) taken out of NeedsMissing, the
// file's classes a keyed table has no rates for (ClassNote), and, for
// a product holding index strategies, the records mid-term at the
// valuation date. c is the cache the files are read through (nil: none).
func lineSummary(c *parseCache, proj string, l lineForm, lay *projection.InforceLayout, out *inforceSummary) {
	b := lineBasis(c, proj, l)
	if out.Strategies != nil {
		r := out.Strategies.clone()
		r.resolve(b, out.Columns)
		out.Strategies = r
	}
	if len(out.Lists) > 0 {
		lists := map[string]*listRow{}
		for name, lr := range out.Lists {
			r := lr.clone()
			r.resolve(b, out.Columns)
			lists[name] = r
		}
		out.Lists = lists
	}
	if designs := glwbDesigns(b); len(designs) > 0 {
		codes := maps.Clone(out.Codes) // the summary's are the cache's
		var values map[string]string
		if lay != nil {
			if m, ok := mappingOf(lay, glwbRiderField); ok {
				values = m.Values
			}
		}
		var cf *codedField
		if c := codes[glwbRiderField]; c != nil {
			cp := *c
			cp.Codes = slices.Clone(c.Codes)
			cf, codes[glwbRiderField] = &cp, &cp
		}
		out.Codes = codes
		out.Choices = map[string][]string{glwbRiderField: resolveRiderCodes(cf, values, designs)}
	}
	if b != nil {
		out.Tables = assumptions.KeyedTablesOf(b)
		out.Varies = variesOf(assumptions.AttributeUsesOf(b).BuiltinNames(), out.Tables)
		if lay != nil {
			out.NeedsMissing = lay.MissingNeeds(l.Product, b)
		}
		out.ClassNote = classNoteOf(l.Name, assumptions.ClassInputsOf(b), out.classes)
	}
	if !projection.ProductTakesStrategies(l.Product) || out.terms == nil {
		return
	}
	n := out.terms.midTerm(strategyTerms(b))
	out.MidTerm = &n
}

// variesOf is the built-in characteristics a basis varies by: those its
// rules name (rules) and the key columns of its keyed tables (a table with
// a smoker column varies by smoker), in rule order.
func variesOf(rules []string, tables []assumptions.KeyedTable) []string {
	var out []string
	for _, f := range assumptions.BuiltinRuleFields() {
		if slices.Contains(rules, f) || slices.ContainsFunc(tables, func(t assumptions.KeyedTable) bool { return slices.Contains(t.Keys, f) }) {
			out = append(out, f)
		}
	}
	return out
}

// ---- attaching a file ---------------------------------------------------------

// attachReq is POST /api/inforce/attach's body: the line, the in-force
// file (absolute), the product's inputs the page lists (catalog field
// names) and the basis' strategy names (for one column per strategy).
type attachReq struct {
	Line       string   `json:"line"`
	Inforce    string   `json:"inforce"`
	Fields     []string `json:"fields"`
	Strategies []string `json:"strategies"`
}

// attachResp is where the format was written and what it reads; with
// Kept, the line's format, unchanged (it had one), and nothing matched.
type attachResp struct {
	Layout  string              `json:"layout"` // absolute
	Kept    bool                `json:"kept,omitempty"`
	Matched map[string][]string `json:"matched"` // field → the columns read
	Unused  []string            `json:"unused"`  // the file's columns nothing reads
	// FloorAttribute is the attribute the guaranteed minimum is read from
	// (floorAttribute), declared from FloorColumn; "" when no column's
	// header names it. FloorKey is the crediting rules' key whose floor
	// the page then reads from it.
	FloorAttribute string `json:"floor_attribute,omitempty"`
	FloorColumn    string `json:"floor_column,omitempty"`
	FloorKey       string `json:"floor_key,omitempty"`
}

// floorAttribute is the number attribute an attach declares on a product
// with a crediting block from a column not otherwise matched whose header
// (normHeader) is one of floorHeaders: the page then reads the crediting's
// guaranteed minimum (floor) from it per policy. Not a catalog field.
const floorAttribute = "guaranteed_min_rate"

var floorHeaders = []string{"GUARRATE", "GUARANTEEDRATE", "GUARMINRATE", "MINGUARRATE", "GMIR", "MINRATE", "MINIMUMRATE", "GUARANTEEDMINIMUMRATE"}

// creditingKey is the key of a product's crediting rules, drawn by the
// Crediting block (creditingBlock: FDA, UL, ISWL); "" for a product
// without one.
func creditingKey(product string) string {
	key := ""
	layoutFor(product).walk(func(it layoutItem, _ string) {
		if key == "" && it.Widget == widgetCrediting {
			key = it.Key
		}
	})
	return key
}

// matchFloor declares floorAttribute in st from the first of unused whose
// header names a guaranteed minimum, on a product with a crediting block;
// the column, and unused without it ("" and unused as given when none).
func matchFloor(st *layoutState, unused []string, product string) (string, []string) {
	if creditingKey(product) == "" || st.Attributes[floorAttribute] != nil {
		return "", unused
	}
	i := slices.IndexFunc(unused, func(c string) bool { return slices.Contains(floorHeaders, normHeader(c)) })
	if i < 0 {
		return "", unused
	}
	col, kind := unused[i], "number"
	st.Attributes[floorAttribute] = &specState{Column: &col, Kind: &kind}
	return col, slices.Delete(slices.Clone(unused), i, i+1)
}

// attachInforce is POST /api/inforce/attach: for a line that has a format,
// the file chosen, read through that format, unchanged (keptFormat);
// otherwise the file's columns matched to the inputs by header (the field's name or a catalog alias, as the
// layout wizard suggests them; a column per strategy by a header ending in
// "value" that names no field), written as a new format for the line. The
// projection file is the page's to save. A format another line or a sales
// mix reads is never written over: only the line's own format can be
// rewritten. Otherwise, write a new file in the model's inforce/ folder. On a
// product with a crediting block, a column naming the guaranteed minimum
// is declared as an attribute (matchFloor), for the page to read the
// floor from.
func (s *Server) attachInforce(r *http.Request) (any, error) {
	req, err := decode[attachReq](r)
	if err != nil {
		return nil, err
	}
	proj := s.modelPath()
	lines, err := projectionLines(proj)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(lines, func(l lineForm) bool { return l.Name == req.Line })
	if i < 0 {
		return nil, fmt.Errorf("the model has no product %s", req.Line)
	}
	line, files := lines[i], s.files()
	// A line that has a format keeps it: only which file is read changes
	// (owner's decision). Building a format from the headings again is the
	// format wizard's, never a file choice's.
	if cur := keptFormat(files, proj, line); cur != "" {
		return attachResp{Layout: cur, Kept: true, Matched: map[string][]string{}, Unused: []string{}}, nil
	}
	st, matched, unused, err := matchColumns(files, req, line.Name, priorCodes(files, proj, line))
	if err != nil {
		return nil, err
	}
	floorCol, unused := matchFloor(st, unused, line.Product)
	raw := renderLayout(st, req.Inforce, unused, time.Now())
	path, owned, err := s.attachPath(proj, lines, line)
	if err != nil {
		return nil, err
	}
	if _, err := projection.ParseInforceLayout(raw, path); err != nil {
		return nil, fmt.Errorf("the columns matched do not make a format (%v): set up its format", err)
	}
	if owned {
		err = files.Write(path, raw)
	} else {
		for {
			err = files.WriteNew(path, raw)
			if !errors.Is(err, fs.ErrExist) {
				break
			}
			path, err = newFormatPath(files, proj, line.Name)
			if err != nil {
				break
			}
		}
	}
	if err != nil {
		return nil, err
	}
	resp := attachResp{Layout: path, Matched: matched, Unused: unused}
	if floorCol != "" {
		resp.FloorAttribute, resp.FloorColumn, resp.FloorKey = floorAttribute, floorCol, creditingKey(line.Product)
	}
	return resp, nil
}

// keptFormat is the format a line keeps when another in-force file is
// chosen for it: the one it reads now (absolute), its own or shared, or a
// built-in one by its name (builtin:standard); "" when it has none yet (no
// inforce_layout, or a file not on disk), so the file chosen builds one by
// its headings.
func keptFormat(files Files, proj string, line lineForm) string {
	switch lay := strings.TrimSpace(line.InforceLayout); {
	case lay == "":
		return ""
	case strings.HasPrefix(lay, projection.BuiltinPrefix):
		return lay
	}
	cur := filepath.Clean(resolve(filepath.Dir(proj), line.InforceLayout))
	if !files.Exists(cur) {
		return ""
	}
	return cur
}

// attachPath is the file an attach writes for a line: its own format when
// no other input uses it and it is in the model's inforce/ folder, else
// inforce/<line>_format.yaml, or the first of <line>_format_2.yaml ... not
// there yet.
func (s *Server) attachPath(proj string, lines []lineForm, line lineForm) (path string, owned bool, err error) {
	dir := filepath.Join(filepath.Dir(proj), "inforce")
	if line.InforceLayout != "" {
		cur := filepath.Clean(resolve(filepath.Dir(proj), line.InforceLayout))
		if filepath.Dir(cur) == dir && slices.Equal(s.inforceFormatUsers(proj, lines, cur), []removeUser{{Name: line.Name, Kind: "line"}}) {
			return cur, true, nil
		}
	}
	path, err = newFormatPath(s.files(), proj, line.Name)
	return path, false, err
}

// newFormatPath is a new format file for the line named line, in the
// model's inforce/ folder: <line>_format.yaml, or the first of
// <line>_format_2.yaml ... not there yet.
func newFormatPath(files Files, proj, line string) (string, error) {
	dir := filepath.Join(filepath.Dir(proj), "inforce")
	for n := 1; ; n++ {
		name := line + "_format.yaml"
		if n > 1 {
			name = fmt.Sprintf("%s_format_%d.yaml", line, n)
		}
		p, err := fileDirectlyIn(dir, name, fmt.Sprintf("The product name %q", line))
		if err != nil {
			return "", err
		}
		if err := checkDestination(files, p); !errors.Is(err, fs.ErrExist) {
			return p, err
		}
	}
}

// switchCodes are a switch column's obvious codes, upper case.
var switchCodes = map[string]string{"Y": "Y", "N": "N", "YES": "Y", "NO": "N", "TRUE": "Y", "FALSE": "N", "1": "Y", "0": "N"}

// matchColumns is the format an attach writes: the file block as sniffed,
// and each of the request's fields read from the first column not taken
// whose header names it (suggestColumns' rule), dates in the one format
// that reads the column, switches' obvious codes; strategy values from the
// columns per strategy (strategyColumns). The fields matched with their
// columns, and the columns nothing reads.
func matchColumns(files Files, req attachReq, line string, prior *specState) (*layoutState, map[string][]string, []string, error) {
	want := map[string]bool{}
	for _, f := range req.Fields {
		want[f] = !slices.Contains(guaranteeBalanceFields, f) // a guarantee's own input (guarantees.go)
	}
	cat := projection.InforceCatalog()
	st, sn, taken, matched, err := headerMatch(files, req.Inforce, line+" in-force file", cat, want)
	if err != nil {
		return nil, nil, nil, err
	}
	if want["strategies"] && st.Fields["strategies"] == nil && st.Fields["strategy_values"] == nil {
		var free []string
		for _, col := range sn.Columns {
			if !taken[col.Index] {
				free = append(free, col.Name)
			}
		}
		pairs := detectPairs(free)
		inPairs := map[string]bool{}
		for _, p := range pairs {
			for _, h := range []string{p.Description, p.Amount, p.Rate, p.Return} {
				inPairs[h] = h != ""
			}
		}
		perStrategy := maps.Clone(taken)
		for _, col := range sn.Columns {
			perStrategy[col.Index] = perStrategy[col.Index] || inPairs[col.Name]
		}
		names, cols := strategyColumns(cat, sn.Columns, perStrategy, req.Strategies)
		switch {
		case len(pairs) > 0 && len(cols) > 0:
			// Pairs and a column per strategy both found: the strategies
			// row asks which (SPEC_I3a: never guess between them).
			names, cols = nil, nil
		case len(pairs) > 0:
			values, leaveOut := pairCodes(files, sn, pairs, req.Strategies, prior)
			for f, sp := range pairSpecs(pairs, values, leaveOut) {
				st.Fields[f] = sp
				for _, c := range sp.Columns {
					matched[f] = append(matched[f], codeText(c))
				}
			}
			for _, col := range sn.Columns {
				taken[col.Index] = taken[col.Index] || inPairs[col.Name]
			}
		default:
			taken = perStrategy
		}
		if len(cols) > 0 {
			st.Fields["strategies"] = &specState{ValueList: names}
			st.Fields["strategy_values"] = &specState{Columns: make([]any, len(cols))}
			for i, c := range cols {
				st.Fields["strategy_values"].Columns[i] = c
			}
			matched["strategy_values"] = cols
		}
	}
	var unused []string
	for _, col := range sn.Columns {
		if !taken[col.Index] {
			unused = append(unused, col.Name)
		}
	}
	return st, matched, unused, nil
}

// headerMatch is the start of the format an attach writes for the file at
// path, named name: the file block as sniffed, and each field of cat that
// want names read from the first column not taken whose header names it
// (the field's name or an alias, else a fallback: headerColumn), its date
// format and codes preset (presetSpec). The sniff, the columns taken, and the fields matched with
// their columns. A file with no header row is an error: its columns have
// nothing to be matched by. The product page's attach (matchColumns) and
// an asset class's (assetclasses.go) both start here.
func headerMatch(files Files, path, name string, cat *layout.Catalog, want map[string]bool) (*layoutState, *sniffResp, map[int]bool, map[string][]string, error) {
	sn := sniff(files, sniffReq{Path: path})
	switch {
	case sn.Error != "":
		return nil, sn, nil, nil, errors.New(sn.Error)
	case sn.FileType != "delimited" || !sn.Header:
		return nil, sn, nil, nil, errors.New("the file has no header row to match its columns by: set up its format")
	}
	header := true
	st := &layoutState{Name: name, File: fileState{Type: "delimited", Delimiter: sn.Delimiter, Header: &header, SkipRows: sn.SkipRows},
		Fields: map[string]*specState{}, Attributes: map[string]*specState{}}
	taken := map[int]bool{}
	matched := map[string][]string{}
	for _, c := range cat.Fields {
		if !want[c.Name] {
			continue
		}
		i := headerColumn(c, sn.Columns, taken)
		if i < 0 {
			continue
		}
		col := sn.Columns[i]
		taken[col.Index] = true
		name := col.Name
		sp := &specState{Column: &name}
		presetSpec(sp, c, col)
		st.Fields[c.Name] = sp
		matched[c.Name] = []string{col.Name}
	}
	return st, sn, taken, matched, nil
}

// presetSpec sets how a matched column is written, where the column says:
// a date's format, a switch's obvious codes and its blank as N.
func presetSpec(sp *specState, c layout.Field, col sniffColumn) {
	switch c.Kind {
	case layout.Date:
		if len(col.Dates) > 0 {
			f := col.Dates[0]
			sp.DateFormat = &f
		}
	case layout.Switch:
		codes := map[string]string{}
		for _, v := range col.Values {
			if e, ok := switchCodes[strings.ToUpper(strings.TrimSpace(v))]; ok && v != e {
				codes[v] = e
			}
		}
		if len(codes) > 0 {
			sp.Values = codes
		}
		if col.Blank > 0 {
			n := "N"
			sp.Blank = &n
		}
	}
}

// strategyColumns are a file's columns per strategy: those not taken whose
// header ends in "value" after a name and names no catalog field, each
// strategy named as the basis names it (strategies, compared as headers
// are) or, when the basis has none by that name, as the header's name in
// upper case (fixed_value: FIXED). Marked taken.
func strategyColumns(cat *layout.Catalog, cols []sniffColumn, taken map[int]bool, strategies []string) (names, headers []string) {
	known := map[string]bool{}
	for _, c := range cat.Fields {
		known[normHeader(c.Name)] = true
		for _, a := range slices.Concat(c.Aliases, c.Fallbacks) {
			known[a] = true
		}
	}
	for _, col := range cols {
		n := normHeader(col.Name)
		if taken[col.Index] || known[n] || !strings.HasSuffix(n, "VALUE") || n == "VALUE" {
			continue
		}
		head := strings.TrimSpace(col.Name)
		base := strings.TrimRight(head[:len(head)-len("value")], " _-.")
		name := strings.ToUpper(base)
		for _, s := range strategies {
			if normHeader(s) == normHeader(base) {
				name = s
			}
		}
		if name == "" {
			continue
		}
		taken[col.Index] = true
		names, headers = append(names, name), append(headers, col.Name)
	}
	return names, headers
}

// priorCodes is the strategies field of the format the line reads now
// when it reads them from pairs: its code table and leave_out, kept when a
// new file is attached (next quarter's file asks only about descriptions
// not seen before). Nil for none.
func priorCodes(files Files, proj string, line lineForm) *specState {
	if line.InforceLayout == "" {
		return nil
	}
	raw, err := files.Read(resolve(filepath.Dir(proj), line.InforceLayout))
	if err != nil {
		return nil
	}
	st, err := fromYAML(raw, line.InforceLayout)
	if err != nil {
		return nil
	}
	sp := st.Fields["strategies"]
	if sp == nil || (len(sp.Values) == 0 && len(sp.LeaveOut) == 0) {
		return nil
	}
	return sp
}

// pairCodes are the strategies field's code table and leave_out for pairs
// attached: the prior format's (priorCodes), and each description in the
// file that is a strategy's name (compared as headers are) mapped to it.
func pairCodes(files Files, sn *sniffResp, pairs []strategyPair, strategies []string, prior *specState) (map[string]string, []string) {
	values := map[string]string{}
	var leaveOut []string
	if prior != nil {
		maps.Copy(values, prior.Values)
		leaveOut = slices.Clone(prior.LeaveOut)
	}
	index := map[string]int{}
	for _, c := range sn.Columns {
		index[c.Name] = c.Index
	}
	p := scanPlan{av: -1, amtScale: 1, avScale: 1}
	row := &listRow{Group: strategiesGroup, Pairs: slices.Clone(pairs)}
	for _, pr := range pairs {
		p.desc = append(p.desc, index[pr.Description])
	}
	delim, _ := utf8.DecodeRuneInString(sn.Delimiter)
	if strings.EqualFold(sn.Delimiter, "tab") {
		delim = '\t'
	}
	scanList(func() (io.ReadCloser, error) { return files.Open(sn.Path) },
		layout.CSVSpec{Delimiter: delim, Header: true, SkipRows: sn.SkipRows}, p, row)
	for _, d := range row.Codes {
		if _, ok := codeOf(values, d.Value); ok || leftOutBy(leaveOut, d.Value) {
			continue
		}
		for _, s := range strategies {
			if normHeader(s) == normHeader(d.Value) {
				values[d.Value] = s
			}
		}
	}
	return values, leaveOut
}
