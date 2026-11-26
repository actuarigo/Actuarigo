package gui

// Three more declared shapes (UP1c), each a table any basis could read,
// declared as a spread table is (meta.Table, served as the field's
// table_shape) and opened by the standard table field, the drawer and the
// table page:
//
//   - tableAverages, yearly averages: a row for each year, the averages of
//     the 12 and of the 36 months to June 30 (the Moody's corporate bond
//     yield averages a net premium reserve's interest rate is set from).
//     Read by reserves.LoadRateSeries, a year-keyed series, its columns
//     moodys_12m and moodys_36m (the reserve basis's Averages); a file as
//     it holds it (year, the two averages across), so the table page's
//     own-format grid (rawPage), with rows added and removed.
//   - tableCostWAL, a default cost by rating and weighted average life
//     (NAIC Table A): rating, wal_at_valuation, rate; read by
//     assumptions.LoadHoldingTable on the weighted average life alone, as
//     the asset side's VM-20 default costs read it, at the nearest weighted
//     average life the table has (at most 30; halfway, the longer).
//   - tableSpreadWAL, a spread by rating and weighted average life (NAIC
//     Tables F and G, H and I): rating, wal_at_valuation, spread; read the
//     same way.
//
// The spread shape is not tableSpread with another heading: its rows are
// by another index (the weighted average life at the valuation date, which
// does not move), its value column is another (spread, not value) and it
// is read at the nearest row, not in a straight line between rows.
//
// The file format the engine reads does not change, and a table's comment
// lines above its header (a source note) are written back as they are
// (writeTableCSV). The server computes and the page shows: a table's
// small line, its read-back sentence, the last year it holds and why one
// cannot be saved (a percent typed for a decimal, refused in words) come
// from here (shapeCheck), never from the page.
//
//	GET  /api/table/shaped?key=&dir=   the model's tables of the key's shape, for the drawer
//	POST /api/table/check {path, key, header, rows}   a table about to be written, read through its shape's reader

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reserves"
)

// The three shapes (meta.Table).
const (
	tableAverages  = "averages"
	tableCostWAL   = "cost_wal"
	tableSpreadWAL = "spread_wal"
)

// The yearly averages' columns, as the reserve basis reads them
// (reserves: a series' 12- and 36-month average columns).
const (
	averagesYear = "year"
	averages12   = "moodys_12m"
	averages36   = "moodys_36m"
)

// shapedTable is one of the three shapes as declared once: what it holds in
// words, a new table's columns (the file's header) and their headings, its
// value column (a long table's) and the row index.
type shapedTable struct {
	Label string // the table page's name of the format
	Holds string // in words: "spreads by rating and weighted average life"
	Rows  string // its rows in words, for a file of another shape: "a row for each year"
	Value string // a long table's value column ("" for the yearly averages)
	// Header is a new table's header, the columns the engine's reader
	// takes; Words each column's heading on the table page (every column:
	// a refusal names the columns by these words, never the file's).
	Header []string
	Words  map[string]string
	// Decimal says how a value is written ("each average a decimal: 0.0559
	// for 5.59%").
	Decimal string
	// ValueLabel is a long table's value heading (Words[Value]).
	ValueLabel string
}

// shapedTables are the shapes by name.
var shapedTables = map[string]shapedTable{
	tableAverages: {Label: "Averages by year", Holds: "averages by year of the 12 and 36 months to June 30", Rows: "a row for each year",
		Header:  []string{averagesYear, averages12, averages36},
		Words:   map[string]string{averagesYear: "Year", averages12: "12 months to June 30", averages36: "36 months to June 30"},
		Decimal: "each average a decimal: 0.0559 for 5.59%"},
	tableCostWAL: {Label: "Default cost table", Holds: "default costs by rating and weighted average life", Rows: "a row for each rating and weighted average life",
		Header: []string{"rating", assumptions.IndexWALAtValuation, "rate"}, Value: "rate", ValueLabel: "Annual default cost",
		Words:   map[string]string{"rating": "Rating", assumptions.IndexWALAtValuation: textWALYears, "rate": "Annual default cost"},
		Decimal: "the annual default cost a decimal: 0.0011 for 0.11%"},
	tableSpreadWAL: {Label: "Spread table", Holds: "spreads by rating and weighted average life", Rows: "a row for each rating and weighted average life",
		Header: []string{"rating", assumptions.IndexWALAtValuation, "spread"}, Value: "spread", ValueLabel: "Annual spread",
		Words:   map[string]string{"rating": "Rating", assumptions.IndexWALAtValuation: textWALYears, "spread": "Annual spread"},
		Decimal: "the annual spread a decimal: 0.0150 for 1.50%"},
}

// needs is what a file of the shape holds, in the page's words, for a file
// of another shape: "a row for each year, with the columns Year, 12 months
// to June 30 and 36 months to June 30 (each average a decimal: …)".
func (st shapedTable) needs() string {
	cols := make([]string, len(st.Header))
	for i, c := range st.Header {
		cols[i] = st.Words[c]
	}
	return fmt.Sprintf("%s, with the columns %s and %s (%s)", st.Rows, strings.Join(cols[:len(cols)-1], ", "), cols[len(cols)-1], st.Decimal)
}

const (
	textWALYears   = "Weighted average life (years)"
	textWALBetween = "read at the nearest weighted average life the table has, at most 30 years; halfway between two, the longer"
	textNoYears    = "No years yet."
)

// shapedInput fills the table page's input for a key of one of the three
// shapes; false for another shape.
func shapedInput(in *tableInput, shape string) bool {
	st, ok := shapedTables[shape]
	if !ok {
		return false
	}
	in.Label, in.Checked = st.Label, true
	if shape == tableAverages {
		// The file as it holds it: a row a year, the two averages across
		// (the table page's own-format grid), rows added and removed.
		in.Format, in.Rows, in.Columns = "averages", averagesYear, "12 and 36 months to June 30"
		in.IndexWords, in.ColumnWords = map[string]string{averagesYear: st.Words[averagesYear]}, st.Words
		in.NewHeader, in.AddRows, in.NoPast = slices.Clone(st.Header), true, true
		return true
	}
	wal := assumptions.IndexWALAtValuation
	in.Format, in.Generic, in.Holdings = "generic", true, true
	in.Indexes, in.Default, in.OneIndex = []string{wal}, wal, true
	in.KeyColumns = []string{"rating"}
	in.Value, in.ValueLabel = st.Value, st.ValueLabel
	in.Between, in.BetweenLabel, in.BetweenWords = "nearest", "The nearest row", textWALBetween
	in.IndexWords = map[string]string{wal: textWALYears}
	in.ColumnWords = st.Words // the drawer's preview headings
	return true
}

// shapedGrid fills a table grid read for a key of one of the three shapes:
// a file of another shape is refused in words (the grid's error); else
// its small line, its read-back sentence and the last year it holds (the
// yearly averages'). False for another shape.
func shapedGrid(g *tableGrid, shape string) bool {
	if _, ok := shapedTables[shape]; !ok {
		return false
	}
	if g.Error != "" {
		return true
	}
	c := shapeCheck(shape, g.Path, g.Name)
	if c.Wrong != "" {
		g.Error = c.Wrong
		return true
	}
	g.Summary, g.Words, g.Through = c.Summary, c.Words, c.Through
	if shape == tableAverages {
		// The year column is the grid's rows; nothing varies.
		g.Age, g.Keys = slices.IndexFunc(g.Header, func(h string) bool { return strings.EqualFold(strings.TrimSpace(h), averagesYear) }), []tableKey{}
		return true
	}
	r := slices.IndexFunc(g.Header, func(h string) bool { return strings.EqualFold(strings.TrimSpace(h), "rating") })
	k := tableKey{Col: r, Name: strings.TrimSpace(g.Header[r]), Values: []string{}}
	for _, row := range g.Rows {
		if r < len(row) && !slices.Contains(k.Values, row[r]) {
			k.Values = append(k.Values, row[r])
		}
	}
	g.Keys = []tableKey{k}
	return true
}

// shapeChecked is what the shape's reader made of a table: Wrong, why it
// is not a table of the shape; Problem, why it cannot be saved as it is (a
// percent typed for a decimal, or the reader's own refusal); else its
// small line, its read-back sentence and, for the yearly averages, the
// last year it holds ("through 2025").
type shapeChecked struct {
	Wrong   string `json:"wrong,omitempty"`
	Problem string `json:"problem,omitempty"`
	Summary string `json:"summary,omitempty"`
	Words   string `json:"words,omitempty"`
	Through string `json:"through,omitempty"`
}

// shapeCheck reads the table at path through its shape's reader, said as
// the file named name.
func shapeCheck(shape, path, name string) shapeChecked {
	st := shapedTables[shape]
	raw, err := disk.Read(path)
	if err != nil {
		return shapeChecked{Wrong: uiErr(err)}
	}
	header, rows := csvRecords(raw)
	col := func(c string) int {
		return slices.IndexFunc(header, func(h string) bool { return strings.EqualFold(strings.TrimSpace(h), c) })
	}
	for _, c := range st.Header {
		if col(c) < 0 {
			return shapeChecked{Wrong: fmt.Sprintf("%s is not a table of %s: it needs %s.", name, st.Holds, st.needs())}
		}
	}
	if shape == tableAverages && col(averagesYear) != 0 {
		return shapeChecked{Wrong: fmt.Sprintf("%s is not a table of %s: it needs %s.", name, st.Holds, st.needs())}
	}
	// A percent typed for a decimal, refused in words (before the reader,
	// whose own words would be "not a rate").
	values := []int{col(st.Value)}
	if shape == tableAverages {
		values = []int{col(averages12), col(averages36)}
	}
	for _, r := range rows {
		for _, j := range values {
			if j >= len(r) {
				continue
			}
			x, err := yamlx.ParseFinite(strings.TrimSpace(r[j]))
			if err != nil || (x < 1 && x > -1) {
				continue
			}
			at := fmt.Sprintf("%s at %s years", cell(r, col("rating")), cell(r, col(assumptions.IndexWALAtValuation)))
			if shape == tableAverages {
				at = fmt.Sprintf("%s, %s", cell(r, 0), lowerFirst(st.Words[header[j]]))
			}
			return shapeChecked{Problem: fmt.Sprintf("%s holds %s for %s, which looks like a percent; rates are decimals: %s for %s%%.", name,
				strings.TrimSpace(r[j]), at, strconv.FormatFloat(x/100, 'f', -1, 64), strings.TrimSpace(r[j]))}
		}
	}
	if shape == tableAverages {
		if len(rows) == 0 {
			return shapeChecked{Summary: "by year · no years", Words: textNoYears}
		}
		s, err := reserves.LoadRateSeries(path)
		if err == nil {
			_, err = s.Averages(averages12, averages36)
		}
		if err != nil {
			return shapeChecked{Problem: readerWords(err, path, name, st)}
		}
		years, _ := s.Years()
		first, last := years[0], years[len(years)-1]
		through := "through " + strconv.Itoa(last)
		return shapeChecked{Summary: fmt.Sprintf("by year · %d %s · %s", len(years), map[bool]string{true: "year", false: "years"}[len(years) == 1], through),
			Words:   fmt.Sprintf("%s: the averages of the 12 and of the 36 months to June 30, for each year from %d %s.", name, first, through),
			Through: through}
	}
	if len(rows) > 0 {
		t, err := assumptions.LoadHoldingRateTable(path, st.Label, st.Value, []string{assumptions.IndexWALAtValuation})
		if err == nil && t.Index() != assumptions.IndexWALAtValuation {
			err = errors.New("its rows are not by weighted average life")
		}
		if err != nil {
			return shapeChecked{Problem: readerWords(err, path, name, st)}
		}
	}
	wal := map[string]bool{}
	for _, r := range rows {
		wal[cell(r, col(assumptions.IndexWALAtValuation))] = true
	}
	n := len(wal)
	return shapeChecked{Summary: fmt.Sprintf("weighted average life · %d %s · by rating", n, map[bool]string{true: "row", false: "rows"}[n == 1])}
}

// cell is a record's cell j trimmed ("" past its end or for j < 0).
func cell(r []string, j int) string {
	if j < 0 || j >= len(r) {
		return ""
	}
	return strings.TrimSpace(r[j])
}

// readerWords is a shape reader's refusal said by the file's name only,
// each column the reader names said by its heading on the page
// (moodys_12m: "12 months to June 30").
func readerWords(err error, path, name string, st shapedTable) string {
	text := uiErr(err)
	for _, p := range []string{path, filepath.Base(path)} {
		text = strings.ReplaceAll(text, "rate series "+p+": ", "")
		text = strings.ReplaceAll(text, p, name)
	}
	for _, c := range st.Header {
		if strings.ContainsAny(c, "_0123456789") { // a name no plain word shares
			text = strings.ReplaceAll(text, c, st.Words[c])
		}
	}
	return name + ": " + strings.TrimSuffix(text, ".") + "."
}

// csvRecords is a CSV body's header and rows as the table page reads them:
// the comment lines above the header and blank lines left out.
func csvRecords(raw []byte) (header []string, rows [][]string) {
	_, recs := rawRecords(raw)
	recs = recs[commentLead(recs):]
	if len(recs) == 0 {
		return nil, nil
	}
	return recs[0], recs[1:]
}

// tableCheckReq is a table about to be written (as POST /api/table/write
// takes it).
type tableCheckReq struct {
	// Path is where it is written ("" for a new table not yet named, said
	// as Name).
	Path   string     `json:"path"`
	Name   string     `json:"name,omitempty"`
	Key    string     `json:"key"`
	Header []string   `json:"header"`
	Rows   [][]string `json:"rows"`
}

// tableCheck answers POST /api/table/check: a table of a declared shape as
// its page is about to write it, read through the shape's reader from a
// scratch copy (the bytes writeTableCSV would write) before anything is
// written: {problem} in words, "" when it can be saved, and its read-back
// ({words, summary, through}). A key of no such shape: nothing to say.
func (s *Server) tableCheck(r *http.Request) (any, error) {
	req, err := decode[tableCheckReq](r)
	if err != nil {
		return nil, err
	}
	return s.checkShaped(req)
}

// checkShaped is tableCheck's answer for req.
func (s *Server) checkShaped(req tableCheckReq) (shapeChecked, error) {
	shape := tableShapeOf(req.Key)
	if _, ok := shapedTables[shape]; !ok {
		return shapeChecked{}, nil
	}
	if (req.Path != "" || req.Name == "") && (!filepath.IsAbs(req.Path) || !strings.EqualFold(filepath.Ext(req.Path), ".csv")) {
		return shapeChecked{}, errors.New("internal error: a table is an absolute .csv path")
	}
	var orig []byte // a new table has none
	if req.Path != "" {
		orig, _ = disk.Read(req.Path)
	}
	name := req.Name
	if name == "" {
		name = filepath.Base(req.Path)
	}
	data, err := writeTableCSV(orig, req.Header, req.Rows)
	if err != nil {
		return shapeChecked{}, err
	}
	var standIn string
	for n := time.Now().UnixNano(); ; n++ {
		standIn = filepath.Join(os.TempDir(), ".actuarigo-table-"+strconv.FormatInt(n, 36)+".csv")
		if !disk.Exists(standIn) {
			break
		}
	}
	if err := disk.Write(standIn, data); err != nil {
		return shapeChecked{}, err
	}
	defer func() { _ = disk.Remove(standIn) }()
	c := shapeCheck(shape, standIn, name)
	if c.Wrong != "" {
		c.Problem, c.Wrong = c.Wrong, ""
	}
	return c, nil
}

// shapedTableFile is a table of a key's shape found in the model.
type shapedTableFile struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Folder string `json:"folder"` // its folder, relative to the model's ("" for the model's own)
}

// The model's folder is looked through at most this deep, and at most
// this many table files are opened.
const (
	shapedMaxDepth = 6
	shapedMaxFiles = 5000
)

// tableShaped answers GET /api/table/shaped?key=&dir=: for a key of one of
// the three shapes, the model's tables of that shape (each CSV under the
// model's folder, and in dir, the folder the field reads from, whose
// header is the shape's: the drawer's list); {listed: false} for any other
// key (the drawer lists its folder, as before).
func (s *Server) tableShaped(r *http.Request) (any, error) {
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	shape := tableShapeOf(key)
	st, ok := shapedTables[shape]
	if !ok {
		return map[string]any{"listed": false}, nil
	}
	root := ""
	if m := s.modelPath(); m != "" {
		root = filepath.Dir(m)
	}
	out := []shapedTableFile{}
	seen := map[string]bool{}
	opened := 0
	add := func(p string) {
		p = filepath.Clean(p)
		if seen[p] || opened >= shapedMaxFiles {
			return
		}
		seen[p] = true
		opened++
		if !headerOfShape(p, st) {
			return
		}
		folder := ""
		if root != "" {
			if rel, err := filepath.Rel(root, filepath.Dir(p)); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
				folder = filepath.ToSlash(rel)
			}
		}
		if folder == "" && (root == "" || filepath.Dir(p) != root) {
			folder = filepath.ToSlash(filepath.Dir(p))
		}
		out = append(out, shapedTableFile{Path: p, Name: filepath.Base(p), Folder: folder})
	}
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		des, err := disk.ReadDir(dir)
		if err != nil || depth > shapedMaxDepth {
			return
		}
		// A run's output folder is no model's table.
		if slices.ContainsFunc(des, func(d fs.DirEntry) bool { return d.Name() == "run_inputs.csv" || d.Name() == "RUN_INCOMPLETE.txt" }) {
			return
		}
		for _, d := range des {
			n := d.Name()
			switch {
			case strings.HasPrefix(n, "."):
			case d.IsDir():
				walk(filepath.Join(dir, n), depth+1)
			case strings.EqualFold(filepath.Ext(n), ".csv"):
				add(filepath.Join(dir, n))
			}
		}
	}
	if root != "" {
		walk(root, 0)
	}
	if dir := strings.TrimSpace(r.URL.Query().Get("dir")); dir != "" && filepath.IsAbs(dir) {
		if des, err := disk.ReadDir(dir); err == nil {
			for _, d := range des {
				if !d.IsDir() && strings.EqualFold(filepath.Ext(d.Name()), ".csv") {
					add(filepath.Join(dir, d.Name()))
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Folder != out[j].Folder {
			return out[i].Folder < out[j].Folder
		}
		return out[i].Name < out[j].Name
	})
	return map[string]any{"listed": true, "tables": out}, nil
}

// headerOfShape reports whether the table file at p has the shape's
// header (its first record past any comment lines): every column of a new
// table of the shape.
func headerOfShape(p string, st shapedTable) bool {
	f, err := disk.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	br := bufio.NewReader(io.LimitReader(f, 64<<10))
	for {
		line, err := br.ReadString('\n')
		t := strings.TrimSpace(strings.TrimPrefix(line, "\uFEFF"))
		if t != "" && !strings.HasPrefix(t, "#") {
			cols := strings.Split(t, ",")
			for i := range cols {
				cols[i] = strings.ToLower(strings.Trim(strings.TrimSpace(cols[i]), `"`))
			}
			for _, c := range st.Header {
				if !slices.Contains(cols, c) {
					return false
				}
			}
			return true
		}
		if err != nil {
			return false
		}
	}
}
