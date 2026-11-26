package gui

// The product page's list rows (SPEC_V0c), generalized from the Index
// strategies row (SPEC_I3a): an aligned list group of the in-force
// catalogue (projection's Catalogue.Aligned, and the groups later specs
// add), whose entries are read one column per entry. The forms a file
// holds them in:
//   - one column per item: a value column per item of the product (a
//     strategy, a rider), the codes' field then the constant list of the
//     items read (columns), as ADB_FACE, WP_FLAG;
//   - code and value pairs: a code column and its value columns, pair by
//     pair (RDR_CD_1 + RDR_AMT_1, …, up to maxStrategyPairs), found from
//     the headers as detectPairs finds them (pairs);
//   - one cell, entries separated by | (one): legacy, kept for old files,
//     never offered first.
// For pairs, the code table maps each code the file holds to an item the
// product defines (the codes' field's values:), or leaves the policies out
// (leave_out:), or, where the group allows it, drops the entry and keeps
// the policy (ignore:); each code with its policies and a suggestion.
//
// The row is read from the file's cells as written (scanList), not through
// the reader: a code not in the code table stops a read (SPEC_I1a), and the
// row is where it is resolved. The summary leaves the rows holding one out
// (Layout.AddLeaveOut) so the rest of the page reads. The Index strategies
// row is the first group (strategiesrow.go), whose summary keeps its own
// words (strategiesRow).

import (
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// listValue is a value field of a group: an amount, a current rate or a
// return to date, its place in a pair (Role: listPair's amount, rate or
// return), its column's name on the page and what no column means.
type listValue struct {
	Field string `json:"field"`
	Role  string `json:"role"`
	Label string `json:"label"`
	None  string `json:"none"`
}

// listItem is an item the product defines, a code is mapped to: its name
// and, for a strategy, its crediting method and index; Meaning is what
// its value column holds, where the group says (a rider's face, or Y).
type listItem struct {
	Name    string `json:"name"`
	Method  string `json:"method,omitempty"`
	Index   string `json:"index,omitempty"`
	Meaning string `json:"meaning,omitempty"`
	// Kind is a rider's kind; SecondLife a term rider on a second life
	// (its record gives the second life's sex and issue age).
	Kind       string `json:"kind,omitempty"`
	SecondLife bool   `json:"second_life,omitempty"`
}

// listGroup is a list group the product page reads as one row.
type listGroup struct {
	// Names is the field naming each entry (the codes' field: strategies,
	// riders); Values its aligned value fields in pair order; Fields every
	// field of the group (the reader's rejections on any are the row's).
	Names  string      `json:"names"`
	Values []listValue `json:"values"`
	Fields []string    `json:"fields"`
	// Label is the row's name ("Index strategies"); Item and Items what an
	// entry is called ("strategy", "strategies").
	Label string `json:"label"`
	Item  string `json:"item"`
	Items string `json:"items"`
	// Total is the field the amounts add up to (account_value), "" none.
	Total string `json:"total,omitempty"`
	// Ignorable: a code may be mapped to ignore (ignore:), its entry
	// dropped and the policy kept.
	Ignorable bool `json:"ignorable,omitempty"`
	// Words are the row's own words on the page, over listrow.js
	// wordsOf's (how, columnsLabel, pairsLabel, oneText ...); with
	// oneText, the legacy one-cell form is offered last.
	Words map[string]string `json:"words,omitempty"`
	// Takes reports whether a product takes the group (its row shows
	// though the layout reads none of it).
	takes func(product string) bool
	// defined are the items the product defines (its basis; nil when it
	// does not load), and whether they are known (false: every item is
	// taken as defined); suggest the item a code's words point to, and
	// why; detect what a file's headers say, given the items' names.
	defined func(b *assumptions.Basis) ([]listItem, bool)
	suggest func(code string, b *assumptions.Basis, items []listItem) (string, string)
	detect  func(headers, names []string) *listDetection
	// held reports whether a cell of an item's value column holds the
	// item (one value column per item); nil: an amount other than 0.
	held func(cell string) bool
}

// role is the group's value field in a role, or nil.
func (g *listGroup) role(r string) *listValue {
	for i := range g.Values {
		if g.Values[i].Role == r {
			return &g.Values[i]
		}
	}
	return nil
}

// has reports whether a field is the group's.
func (g *listGroup) has(field string) bool { return slices.Contains(g.Fields, field) }

// listGroups are the groups the page reads as one row each: the
// catalogue's aligned strategies, and those RegisterListGroup adds.
var listGroups = struct {
	sync.Mutex
	gs []*listGroup
}{gs: []*listGroup{strategiesGroup, ridersGroup}}

// allListGroups is the list groups, a copy.
func allListGroups() []*listGroup {
	listGroups.Lock()
	defer listGroups.Unlock()
	return slices.Clone(listGroups.gs)
}

// ListValue is a value field of a registered list group (RegisterListGroup).
type ListValue struct {
	Field, Role, Label, None string
}

// ListGroupSpec is a list group declared outside the catalogue's aligned
// groups (RegisterListGroup): its codes' field and value fields (in-force
// catalogue lists), its words, the products that take it and the items it
// maps codes to.
type ListGroupSpec struct {
	Names       string
	Values      []ListValue
	Label, Item string
	Items       string
	Products    []string
	Defined     []string
	Meanings    map[string]string
	Ignorable   bool
	Total       string
}

// RegisterListGroup adds a list group the product page reads as one row,
// beside the catalogue's (a browser test's test-only group, a group a
// feature brings), and returns the function that removes it.
func RegisterListGroup(s ListGroupSpec) (remove func()) {
	g := &listGroup{Names: s.Names, Fields: []string{s.Names}, Label: s.Label, Item: s.Item, Items: s.Items, Ignorable: s.Ignorable, Total: s.Total,
		takes: func(p string) bool { return slices.Contains(s.Products, p) }}
	for _, v := range s.Values {
		g.Values = append(g.Values, listValue(v))
		g.Fields = append(g.Fields, v.Field)
	}
	items := make([]listItem, len(s.Defined))
	for i, n := range s.Defined {
		items[i] = listItem{Name: n, Meaning: s.Meanings[n]}
	}
	g.defined = func(*assumptions.Basis) ([]listItem, bool) { return slices.Clone(items), true }
	listGroups.Lock()
	listGroups.gs = append(listGroups.gs, g)
	listGroups.Unlock()
	return func() {
		listGroups.Lock()
		listGroups.gs = slices.DeleteFunc(listGroups.gs, func(x *listGroup) bool { return x == g })
		listGroups.Unlock()
	}
}

// listPair is one pair of columns: a code (a description), its amount
// and, optionally, its current rate and return to date; Filled counts the
// rows whose code is not blank.
type listPair struct {
	Description string `json:"description"`
	Amount      string `json:"amount,omitempty"`
	Rate        string `json:"rate,omitempty"`
	Return      string `json:"return,omitempty"`
	Filled      int    `json:"filled"`
}

// col is the pair's column in a role ("description" the code's).
func (p listPair) col(role string) string {
	switch role {
	case "description":
		return p.Description
	case "amount":
		return p.Amount
	case "rate":
		return p.Rate
	case "return":
		return p.Return
	}
	return ""
}

// set sets the pair's column in a role.
func (p *listPair) set(role, c string) {
	switch role {
	case "amount":
		p.Amount = c
	case "rate":
		p.Rate = c
	case "return":
		p.Return = c
	}
}

// listColumn is one item's columns, one value column per item.
type listColumn struct {
	Item   string `json:"item"`
	Amount string `json:"amount,omitempty"`
	Rate   string `json:"rate,omitempty"`
	Return string `json:"return,omitempty"`
}

// listCode is one distinct code across the pairs: the pairs and rows
// holding it, their amounts, the item its code table gives (or the item of
// that name, with no code table), left out (leave_out) or ignored
// (ignore), and, with none, Pending, with a suggestion and why;
// NotDefined: its item is not one the product defines (it isn't an item
// yet, as Pending is).
type listCode struct {
	Value    string  `json:"value"`
	Pairs    int     `json:"pairs"`
	Policies int     `json:"policies"`
	Amount   float64 `json:"amount"`
	Item     string  `json:"item,omitempty"`
	LeftOut  bool    `json:"left_out,omitempty"`
	Ignored  bool    `json:"ignored,omitempty"`
	// IgnoredEntries are the entries holding the code that ignore drops.
	IgnoredEntries int    `json:"ignored_entries,omitempty"`
	Pending        bool   `json:"pending,omitempty"`
	NotDefined     bool   `json:"not_defined,omitempty"`
	Suggest        string `json:"suggest,omitempty"`
	Why            string `json:"why,omitempty"`
}

// listHeld is one item the file holds: the codes mapping to it (pairs),
// the rows holding it and their amounts, and whether the product defines
// it (true while its items are not known).
type listHeld struct {
	Item     string   `json:"item"`
	Codes    []string `json:"codes,omitempty"`
	Policies int      `json:"policies"`
	Amount   float64  `json:"amount"`
	Defined  bool     `json:"defined"`
}

// listDetection is what a file's headers say: pairs (headers that differ
// only by a number), one value column per item (headers naming an item),
// both (the user chooses), or nothing; Text says it.
type listDetection struct {
	Form    string       `json:"form"`
	Pairs   []listPair   `json:"pairs,omitempty"`
	Columns []listColumn `json:"columns,omitempty"`
	Text    string       `json:"text"`
}

// reasonCount is a rejection reason and the rows it rejected.
type reasonCount struct {
	Text  string `json:"text"`
	Count int    `json:"count"`
}

// listRow is a list row's summary of the line's file.
type listRow struct {
	// Group is the group read (its fields and words, for the page).
	Group *listGroup `json:"group"`
	// Form is how the layout reads the group: "pairs", "columns" (one
	// value column per item), "one" (| between entries in one column) or
	// "" (not read).
	Form    string       `json:"form"`
	Pairs   []listPair   `json:"pairs,omitempty"`
	PerItem []listColumn `json:"per_item,omitempty"`
	Codes   []listCode   `json:"codes,omitempty"`
	// Rows are the rows scanned; TotalRows those giving the total (the
	// account value), AddUp those of them whose amounts add up to it.
	Rows      int `json:"rows"`
	TotalRows int `json:"total_rows"`
	AddUp     int `json:"add_up"`
	// Twice are the rows holding one item in two pairs (added together);
	// Skipped the pairs with no code and no amount; NoItem the rows
	// holding an amount in a pair with no code; Ignored the entries
	// dropped (ignore:).
	Twice   int `json:"twice"`
	Skipped int `json:"skipped"`
	NoItem  int `json:"no_item"`
	Ignored int `json:"ignored"`
	// HeldRows are the rows scanned holding at least one item (a code
	// not ignored, or a value column holding its item).
	HeldRows int `json:"held_rows"`
	// Rejected are the reader's rejections on the group's lists (the
	// pairing rules), by reason; LeftOut the rows leave_out rejects.
	Rejected []reasonCount `json:"rejected"`
	LeftOut  int           `json:"left_out"`
	// Detected is what the headers say; Items the items the product
	// defines, for the picker.
	Detected *listDetection `json:"detected,omitempty"`
	Items    []listItem     `json:"items,omitempty"`
	// Held are the items the file holds, the product's first, in its
	// order, then the others by name; Amount the amounts on the rows
	// scanned, every item's.
	Held   []listHeld `json:"held,omitempty"`
	Amount float64    `json:"amount"`
	// Unmatched are the codes with no item (Pending) or one the product
	// lacks (NotDefined), or, one value column per item, the items the
	// product lacks; UnmatchedPolicies the rows holding one: things to
	// confirm, a run refused.
	Unmatched         int `json:"unmatched"`
	UnmatchedPolicies int `json:"unmatched_policies"`
	// Coded: the codes' field has a code table (a code not in it is no
	// item's, whatever its words); rowsBy are the rows holding each code,
	// or, one value column per item, each item (an amount not 0);
	// amountBy their amounts; unknown the codes the code table lacks (and
	// leave_out and ignore do not name).
	Coded    bool `json:"coded,omitempty"`
	rowsBy   map[string]map[int]bool
	amountBy map[string]float64
	unknown  []string
}

// mappingOf is the layout's mapping of a field.
func mappingOf(l *projection.InforceLayout, name string) (projection.FieldMapping, bool) {
	for _, m := range l.Mappings() {
		if m.Field == name {
			return m, true
		}
	}
	return projection.FieldMapping{}, false
}

// entryNames are a multi mapping's columns by name: header names, or the
// file's column names by position; nil for fixed width (Spans).
func entryNames(m projection.FieldMapping, cols []layoutColumn) []string {
	switch {
	case len(m.Columns) > 0:
		return slices.Clone(m.Columns)
	case len(m.Positions) > 0:
		out := make([]string, len(m.Positions))
		for k, p := range m.Positions {
			out[k] = fmt.Sprintf("Column %d", p)
			if p-1 < len(cols) {
				out[k] = cols[p-1].Name
			}
		}
		return out
	}
	return nil
}

// listForm is how a layout reads a group (listRow.Form).
func listForm(l *projection.InforceLayout, g *listGroup) string {
	m, ok := mappingOf(l, g.Names)
	switch {
	case !ok:
		return ""
	case m.List != nil:
		return "columns"
	case m.Multi():
		return "pairs"
	}
	return "one"
}

// scanPlan is what scanList reads: the code columns (pairs; none for one
// value column per item), the amount columns, the total's, by 0-based
// index (-1: none), the scales, and the codes' field's code table,
// leave_out and ignore.
type scanPlan struct {
	desc, amount      []int
	av                int
	amtScale, avScale float64
	values            map[string]string
	leaveOut, ignore  []string
	names             []string // one value column per item: the items
	held              func(cell string) bool
}

// codeOf is a code's item in the code table (as the reader looks it up:
// as written, then upper case), and whether it has one.
func codeOf(values map[string]string, v string) (string, bool) {
	if s, ok := values[v]; ok {
		return strings.TrimSpace(s), true
	}
	s, ok := values[strings.ToUpper(v)]
	return strings.TrimSpace(s), ok
}

// leftOutBy reports whether a leave_out (or ignore) list names v (as the
// reader matches it).
func leftOutBy(leaveOut []string, v string) bool {
	return slices.ContainsFunc(leaveOut, func(x string) bool { return strings.EqualFold(strings.TrimSpace(x), v) })
}

// cellAmount is an amount cell as a number, scaled; blank is 0, and ok is
// false when the cell is not a number.
func cellAmount(s string, scale float64) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, true
	}
	x, err := yamlx.ParseFinite(s)
	if err != nil {
		return 0, false
	}
	return x * scale, true
}

// scanList reads a delimited file's cells as written, up to
// summaryMaxRecords rows, into row: each pair's filled count, the codes
// (pairs), the rows whose amounts add up to the total, an item held in two
// pairs, pairs with no code, entries ignored.
func scanList(open func() (io.ReadCloser, error), spec layout.CSVSpec, p scanPlan, row *listRow) {
	f, err := open()
	if err != nil {
		return
	}
	defer f.Close()
	c, err := layout.OpenCSV(f, spec)
	if err != nil {
		return
	}
	cell := func(rec []string, i int) string {
		if i < 0 || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	byValue := map[string]*listCode{}
	row.rowsBy, row.amountBy = map[string]map[int]bool{}, map[string]float64{}
	pairsOf := map[string]map[int]bool{}
	for row.Rows < summaryMaxRecords {
		rec, err := c.Next()
		if err == io.EOF || err != nil {
			break
		}
		if len(rec) == 0 || (len(rec) == 1 && strings.TrimSpace(rec[0]) == "") {
			continue
		}
		r := row.Rows
		row.Rows++
		holds := false
		sum, sumOK := 0.0, true
		held := map[string]int{}
		ignoredAt := map[int]bool{}
		for k, i := range p.desc {
			if d := cell(rec, i); d != "" && leftOutBy(p.ignore, d) {
				ignoredAt[k] = true
			}
		}
		for k, i := range p.amount {
			if ignoredAt[k] {
				continue // dropped with its code
			}
			x, ok := cellAmount(cell(rec, i), p.amtScale)
			sumOK = sumOK && ok
			sum += x
			if p.desc == nil && k < len(p.names) {
				n := p.names[k]
				held[n]++
				if p.held != nil && p.held(cell(rec, i)) || p.held == nil && x != 0 {
					if row.rowsBy[n] == nil {
						row.rowsBy[n] = map[int]bool{}
					}
					row.rowsBy[n][r] = true
					row.amountBy[n] += x
				}
			}
		}
		row.Amount += sum
		for k, i := range p.desc {
			d := cell(rec, i)
			amt := ""
			if k < len(p.amount) {
				amt = cell(rec, p.amount[k])
			}
			if d == "" {
				if x, ok := cellAmount(amt, 1); ok && x == 0 {
					row.Skipped++
				} else {
					row.NoItem++
				}
				continue
			}
			if k < len(row.Pairs) {
				row.Pairs[k].Filled++
			}
			e := byValue[d]
			if e == nil {
				e = &listCode{Value: d}
				byValue[d] = e
				row.rowsBy[d], pairsOf[d] = map[int]bool{}, map[int]bool{}
			}
			if !row.rowsBy[d][r] {
				row.rowsBy[d][r] = true
				e.Policies++
			}
			pairsOf[d][k] = true
			if ignoredAt[k] {
				row.Ignored++
				e.IgnoredEntries++
				continue
			}
			holds = true
			if x, ok := cellAmount(amt, p.amtScale); ok {
				e.Amount += x
			}
			s := d
			if p.values != nil {
				if v, ok := codeOf(p.values, d); ok {
					s = v
				}
			}
			held[s]++
		}
		for _, n := range held {
			if n > 1 && p.desc != nil {
				row.Twice++
				break
			}
		}
		if p.desc == nil {
			for _, n := range p.names {
				holds = holds || row.rowsBy[n][r]
			}
		}
		if holds {
			row.HeldRows++
		}
		if p.av >= 0 && sumOK {
			if av := cell(rec, p.av); av != "" {
				if x, ok := cellAmount(av, p.avScale); ok {
					row.TotalRows++
					if d := x - sum; d < 0.005 && d > -0.005 {
						row.AddUp++
					}
				}
			}
		}
	}
	for d, e := range byValue {
		e.Pairs = len(pairsOf[d])
		if p.values != nil {
			row.Coded = true
			if s, ok := codeOf(p.values, d); ok {
				e.Item = s
			}
		}
		e.LeftOut, e.Ignored = leftOutBy(p.leaveOut, d), leftOutBy(p.ignore, d)
		if p.values != nil && e.Item == "" && !e.LeftOut && !e.Ignored {
			row.unknown = append(row.unknown, d)
		}
		row.Codes = append(row.Codes, *e)
	}
	sort.Strings(row.unknown)
	sort.Slice(row.Codes, func(i, j int) bool {
		a, b := row.Codes[i], row.Codes[j]
		if a.Policies != b.Policies {
			return a.Policies > b.Policies
		}
		return a.Value < b.Value
	})
}

// listRowOf is a group's row as the layout reads the file (nil when the
// layout reads none of the group and the product takes none): its form,
// the pairs or columns per item, and the cells scanned. A delimited file
// only: a fixed-width one gives the form alone.
func listRowOf(files Files, inforce string, l *projection.InforceLayout, product string, g *listGroup) *listRow {
	form := listForm(l, g)
	if form == "" && (g.takes == nil || !g.takes(product)) {
		return nil
	}
	row := &listRow{Group: g, Form: form, Rejected: []reasonCount{}}
	cols := fileColumns(files, inforce, l)
	names, _ := mappingOf(l, g.Names)
	maps := map[string]projection.FieldMapping{}
	for _, v := range g.Values {
		if m, ok := mappingOf(l, v.Field); ok {
			maps[v.Role] = m
		}
	}
	entry := func(role string, k int) string {
		m, ok := maps[role]
		if !ok || !m.Multi() {
			return ""
		}
		if ns := entryNames(m, cols); k < len(ns) {
			return ns[k]
		}
		return ""
	}
	switch form {
	case "pairs":
		for k, d := range entryNames(names, cols) {
			row.Pairs = append(row.Pairs, listPair{Description: d, Amount: entry("amount", k), Rate: entry("rate", k), Return: entry("return", k)})
		}
	case "columns":
		for k, s := range names.List {
			row.PerItem = append(row.PerItem, listColumn{Item: s, Amount: entry("amount", k), Rate: entry("rate", k), Return: entry("return", k)})
		}
	}
	if (form != "pairs" && form != "columns") || l.FixedWidth || len(cols) == 0 {
		return row
	}
	index := func(name string) int {
		for i, c := range cols {
			if layout.HeaderKey(c.Name) == layout.HeaderKey(name) {
				return i
			}
		}
		return -1
	}
	p := scanPlan{av: -1, amtScale: 1, avScale: 1, values: names.Values, leaveOut: names.LeaveOut, ignore: names.Ignore, held: g.held}
	if m, ok := maps["amount"]; ok && m.Multi() {
		p.amtScale = m.Scale
		for _, n := range entryNames(m, cols) {
			p.amount = append(p.amount, index(n))
		}
	}
	if form == "pairs" {
		for _, n := range entryNames(names, cols) {
			p.desc = append(p.desc, index(n))
		}
	} else {
		p.names = names.List
	}
	if g.Total != "" {
		if m, ok := mappingOf(l, g.Total); ok && m.Column != "" {
			p.av, p.avScale = index(m.Column), m.Scale
		} else if ok && m.Position > 0 {
			p.av, p.avScale = m.Position-1, m.Scale
		}
	}
	scanList(func() (io.ReadCloser, error) { return files.Open(inforce) },
		layout.CSVSpec{Delimiter: l.Delimiter, Header: l.Header, SkipRows: l.SkipRows}, p, row)
	return row
}

// addRejection counts a reader's rejection on the group's lists by its
// reason (the record's name taken off, numbers alike), the first one's
// words kept; leave_out's are counted apart.
func (row *listRow) addRejection(r projection.Rejection) {
	if !slices.ContainsFunc(r.Fields, row.Group.has) {
		return
	}
	if strings.Contains(r.Reason, "is set to be left out") {
		// The rows the summary leaves out for a code with no item are the
		// codes' to count, not leave_out's.
		if !slices.ContainsFunc(strings.Split(r.Values[row.Group.Names], "|"), func(v string) bool { return slices.Contains(row.unknown, strings.TrimSpace(v)) }) {
			row.LeftOut++
		}
		return
	}
	text := r.Reason
	if id, rest, ok := strings.Cut(text, ": "); ok && !strings.Contains(id, " ") {
		text = rest
	}
	key := reasonDigits.ReplaceAllString(text, "#")
	for i := range row.Rejected {
		if reasonDigits.ReplaceAllString(row.Rejected[i].Text, "#") == key {
			row.Rejected[i].Count++
			return
		}
	}
	if len(row.Rejected) < 10 {
		row.Rejected = append(row.Rejected, reasonCount{Text: text, Count: 1})
	}
}

// clone is a copy of the row to resolve: the summary's is cached.
func (row *listRow) clone() *listRow {
	c := *row
	c.Codes = slices.Clone(row.Codes)
	c.PerItem = slices.Clone(row.PerItem)
	c.Items, c.Detected, c.Held = nil, nil, nil
	return &c
}

// resolve completes the row with the basis (nil when it does not load):
// the items the product defines, for the picker; a code with no code
// table is the item of its name; one with no item, not left out nor
// ignored, is pending, with a suggestion; and the headers' detection.
func (row *listRow) resolve(b *assumptions.Basis, headers []string) {
	g := row.Group
	items, known := g.defined(b)
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Name
	}
	row.Items = items
	defined := func(s string) bool { return !known || slices.Contains(names, s) }
	row.Unmatched, row.UnmatchedPolicies = 0, 0
	pendingRows := map[int]bool{}
	unmatched := func(rows map[int]bool) {
		row.Unmatched++
		for r := range rows {
			pendingRows[r] = true
		}
	}
	// The items held: by code (pairs), else by the value columns' items.
	heldRows := map[string]map[int]bool{}
	held := map[string]*listHeld{}
	hold := func(s string, rows map[int]bool, amount float64, code string) {
		h := held[s]
		if h == nil {
			h = &listHeld{Item: s, Defined: defined(s)}
			held[s], heldRows[s] = h, map[int]bool{}
		}
		for r := range rows {
			heldRows[s][r] = true
		}
		h.Amount += amount
		if code != "" {
			h.Codes = append(h.Codes, code)
		}
	}
	for i := range row.Codes {
		d := &row.Codes[i]
		if !row.Coded && d.Item == "" && slices.Contains(names, d.Value) {
			d.Item = d.Value
		}
		off := d.LeftOut || d.Ignored
		d.Pending = d.Item == "" && !off
		d.NotDefined = d.Item != "" && !off && !defined(d.Item)
		if d.Item != "" && !off {
			hold(d.Item, row.rowsBy[d.Value], d.Amount, d.Value)
		}
		if d.NotDefined {
			unmatched(row.rowsBy[d.Value])
		}
		if !d.Pending {
			continue
		}
		unmatched(row.rowsBy[d.Value])
		if g.suggest != nil {
			d.Suggest, d.Why = g.suggest(d.Value, b, items)
		} else {
			d.Suggest, d.Why = suggestItem(d.Value, items)
		}
	}
	if row.Form == "columns" {
		for _, c := range row.PerItem {
			if rows := row.rowsBy[c.Item]; len(rows) > 0 && held[c.Item] == nil {
				hold(c.Item, rows, row.amountBy[c.Item], "")
				if !defined(c.Item) {
					unmatched(rows)
				}
			}
		}
	}
	for s, h := range held {
		h.Policies = len(heldRows[s])
		row.Held = append(row.Held, *h)
	}
	at := func(s string) int {
		if i := slices.Index(names, s); i >= 0 {
			return i
		}
		return len(names)
	}
	sort.Slice(row.Held, func(i, j int) bool {
		a, b := row.Held[i].Item, row.Held[j].Item
		if at(a) != at(b) {
			return at(a) < at(b)
		}
		return a < b
	})
	row.UnmatchedPolicies = len(pendingRows)
	if len(headers) > 0 {
		if g.detect != nil {
			row.Detected = g.detect(headers, names)
		} else {
			row.Detected = detectList(g, headers, names)
		}
	}
}

// suggestItem is the item a code's words name, for a group with no words
// of its own: the item whose name the code holds (compared as headers
// are), the longest; none for a tie.
func suggestItem(code string, items []listItem) (string, string) {
	c := normHeader(code)
	best, n, tie := "", 0, false
	for _, it := range items {
		w := normHeader(it.Name)
		if w == "" || !strings.Contains(c, w) {
			continue
		}
		switch {
		case len(w) > n:
			best, n, tie = it.Name, len(w), false
		case len(w) == n:
			tie = true
		}
	}
	if best == "" || tie {
		return "", ""
	}
	return best, "its name"
}

// detectList is what a file's headers say for a group with no detection
// of its own: pairs (detectPairs), and one value column per item (a header
// starting with an item's name, as ADB_FACE) among the headers no pair
// takes. Both found is "both": the user chooses.
func detectList(g *listGroup, headers, names []string) *listDetection {
	d := &listDetection{Pairs: detectPairs(headers)}
	inPair := map[string]bool{}
	for _, p := range d.Pairs {
		for _, h := range []string{p.Description, p.Amount, p.Rate, p.Return} {
			inPair[h] = true
		}
	}
	for _, n := range names {
		w := normHeader(n)
		for _, h := range headers {
			if w != "" && !inPair[h] && strings.HasPrefix(normHeader(h), w) {
				d.Columns = append(d.Columns, listColumn{Item: n, Amount: h})
				inPair[h] = true
				break
			}
		}
	}
	np := len(d.Pairs)
	pairsText := ""
	if np > 0 {
		pairsText = fmt.Sprintf("%d pairs found from the headers %s … %s and %s … %s", np,
			d.Pairs[0].Description, d.Pairs[np-1].Description, d.Pairs[0].Amount, d.Pairs[np-1].Amount)
	}
	colsText := ""
	if len(d.Columns) > 0 {
		var each []string
		for _, c := range d.Columns {
			each = append(each, c.Amount+" ("+c.Item+")")
		}
		colsText = fmt.Sprintf("%d %s found from the headers: %s", len(d.Columns), plural(len(d.Columns), "column per "+g.Item, "columns per "+g.Item), strings.Join(each, ", "))
	}
	switch {
	case np > 0 && len(d.Columns) > 0:
		d.Form, d.Text = "both", pairsText+"; and "+colsText+". Choose how the file holds them."
	case np > 0:
		d.Form, d.Text = "pairs", pairsText+"."
	case len(d.Columns) > 0:
		d.Form, d.Text = "columns", upperFirst(colsText)+"."
	default:
		d.Text = "No " + g.Item + " columns found from the headers: choose how the file holds them."
	}
	return d
}

// listSpecs are a group's lists' specs for pairs (the columns of each list
// every pair gives), with the codes' field's code table, leave_out and
// ignore.
func listSpecs(g *listGroup, pairs []listPair, values map[string]string, leaveOut, ignore []string) map[string]*specState {
	out := map[string]*specState{}
	list := func(role string) []any {
		cols := make([]any, len(pairs))
		for i, p := range pairs {
			if p.col(role) == "" {
				return nil
			}
			cols[i] = p.col(role)
		}
		return cols
	}
	out[g.Names] = &specState{Columns: list("description"), LeaveOut: leaveOut, Ignore: ignore}
	if len(values) > 0 {
		out[g.Names].Values = values
	}
	for _, v := range g.Values {
		if c := list(v.Role); c != nil {
			out[v.Field] = &specState{Columns: c}
		}
	}
	return out
}

// listRowsOf are the rows of every group but the strategies (theirs is
// the summary's Strategies), by the group's codes' field; nil for none.
func listRowsOf(files Files, inforce string, l *projection.InforceLayout, product string) map[string]*listRow {
	var out map[string]*listRow
	for _, g := range allListGroups() {
		if g == strategiesGroup {
			continue
		}
		if row := listRowOf(files, inforce, l, product, g); row != nil {
			if out == nil {
				out = map[string]*listRow{}
			}
			out[g.Names] = row
		}
	}
	return out
}
