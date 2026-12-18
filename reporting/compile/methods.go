package compile

// The rule table that picks the chapter each record is valued in (US2b,
// P2's first layer): a plan's methods: key names a CSV of product, issued
// from, issued before, chapter and election rows (the US stat basis's
// methods.csv). It is read through the unit rules (projection.UnitRules: the
// line's product and an issue-date band), so a record's chapter is the row
// its product and band select; a row with an election names its chapter
// only for an entity whose elections list it, else the transition chapter.
// A nested plan step scoped by chapter (scope: {chapter: legacy}) values the
// records the table gives that chapter. A record no row covers is not
// valued (records.go), as a chapter the table names that no step values.

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// MethodColumns are the rule table's columns, in order.
var MethodColumns = []string{"product", "issued_from", "issued_before", "chapter", "election"}

// methodRow is one row of the rule table.
type methodRow struct {
	product, chapter, election string
	from, before               time.Time // zero: open
	line                       int       // the row's line in the file
}

// methodTable is a basis's loaded rule table bound to the model: the
// entities' elections and, per line, the chapters its records fall in.
type methodTable struct {
	path, sha  string
	decl       plan.MethodsDecl
	rules      *projection.UnitRules // {line: product}, {bands: issue_date}
	rows       map[string]*methodRow // the rule set's label → its row
	elections  map[string][]string   // entity → its elections
	fingerprnt string                // the elections, for a scope's hash
	structure  *projection.Structure // the model's: a line's entity
	model      *runner.Model         // reads a line's records (chapters)
	mu         sync.Mutex
	present    map[string][]string // line → the chapters its records fall in, sorted
	// indices is line → chapter → the named scenario indices its records
	// in that chapter use, sorted (runner.Model.RecordIndexNames), read in
	// the same pass as present.
	indices map[string]map[string][]string
}

// loadMethods reads a plan's rule table, bound to the model and the
// basis's settings (the elections setting the table's declaration names).
func loadMethods(d *plan.MethodsDecl, settings map[string]any, st *projection.Structure, model *runner.Model) (*methodTable, error) {
	f, err := yamlx.Open(d.Table)
	if err != nil {
		return nil, fmt.Errorf("the rule table: %w", err)
	}
	defer f.Close()
	raw, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	r := yamlx.NewCSVReader(strings.NewReader(string(raw)))
	r.Comment = '#'
	r.FieldsPerRecord = len(MethodColumns)
	r.TrimLeadingSpace = true
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", d.Table, err)
	}
	for i, h := range head {
		if strings.TrimSpace(h) != MethodColumns[i] {
			return nil, fmt.Errorf("%s: the header is %s", d.Table, strings.Join(MethodColumns, ","))
		}
	}
	var rows []*methodRow
	edges := map[time.Time]bool{}
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.Table, err)
		}
		line, _ := r.FieldPos(0)
		row := &methodRow{product: strings.TrimSpace(rec[0]), chapter: strings.TrimSpace(rec[3]), election: strings.TrimSpace(rec[4]), line: line}
		if !slices.Contains(projection.ProductTypes, row.product) {
			return nil, fmt.Errorf("%s:%d: product %q is not one of %s", d.Table, line, row.product, strings.Join(projection.ProductTypes, ", "))
		}
		if row.chapter == "" {
			return nil, fmt.Errorf("%s:%d: a row names its chapter", d.Table, line)
		}
		for i, at := range []*time.Time{&row.from, &row.before} {
			if s := strings.TrimSpace(rec[1+i]); s != "" {
				t, err := time.Parse(yamlx.DateLayout, s)
				if err != nil {
					return nil, fmt.Errorf("%s:%d: %s %q is not a date (YYYY-MM-DD)", d.Table, line, MethodColumns[1+i], s)
				}
				*at, edges[t] = t, true
			}
		}
		if !row.from.IsZero() && !row.before.IsZero() && !row.from.Before(row.before) {
			return nil, fmt.Errorf("%s:%d: issued_from is not before issued_before", d.Table, line)
		}
		rows = append(rows, row)
	}
	dates := make([]time.Time, 0, len(edges))
	for t := range edges {
		dates = append(dates, t)
	}
	sort.Slice(dates, func(i, j int) bool { return dates[i].Before(dates[j]) })
	// The rule set: the line's product and its issue-date band, labeled
	// b0 (before the first edge) to bN (from the last).
	var doc strings.Builder
	doc.WriteString("units:\n  name: us_stat_methods\n  key:\n    - {line: product}\n")
	if len(dates) > 0 {
		var es, ls []string
		for i, t := range dates {
			es = append(es, t.Format(yamlx.DateLayout))
			ls = append(ls, fmt.Sprintf("b%d", i))
		}
		ls = append(ls, fmt.Sprintf("b%d", len(dates)))
		fmt.Fprintf(&doc, "    - {bands: {field: issue_date, edges: [%s], labels: [%s]}}\n", strings.Join(es, ", "), strings.Join(ls, ", "))
	}
	rules, err := projection.ParseUnitRules([]byte(doc.String()), d.Table)
	if err != nil {
		return nil, err
	}
	t := &methodTable{path: d.Table, sha: string(hashText(string(raw))), decl: *d, rules: rules, rows: map[string]*methodRow{}, structure: st, model: model, present: map[string][]string{}, indices: map[string]map[string][]string{}}
	for _, row := range rows {
		bands := []string{""}
		if len(dates) > 0 {
			bands = nil
			for i := 0; i <= len(dates); i++ {
				lo, hi := time.Time{}, time.Time{}
				if i > 0 {
					lo = dates[i-1]
				}
				if i < len(dates) {
					hi = dates[i]
				}
				// The band [lo, hi) lies in the row's [from, before).
				if (row.from.IsZero() || !lo.IsZero() && !lo.Before(row.from)) && (row.before.IsZero() || !hi.IsZero() && !hi.After(row.before)) {
					bands = append(bands, fmt.Sprintf("/b%d", i))
				}
			}
		}
		for _, b := range bands {
			label := row.product + b
			if o := t.rows[label]; o != nil {
				return nil, fmt.Errorf("%s:%d: the row overlaps line %d (%s)", d.Table, row.line, o.line, row.product)
			}
			t.rows[label] = row
		}
	}
	t.elections, t.fingerprnt = electionsBy(settings[d.Elections], t.structure)
	return t, nil
}

// electionsBy are each entity's elections from the per-entity list
// setting's value (a list for every entity, or {default:, entities:}); a
// blank is no election. fingerprint names them for a key.
func electionsBy(v any, st *projection.Structure) (map[string][]string, string) {
	out := map[string][]string{}
	if st == nil {
		return out, ""
	}
	var def any = v
	var by map[string]any
	if m, ok := v.(map[string]any); ok {
		def = m["default"]
		by, _ = m["entities"].(map[string]any)
	}
	var parts []string
	for _, e := range st.Entities {
		x, ok := by[e.Name]
		if !ok {
			x = def
		}
		list, _ := textList(x)
		list = slices.Clone(list)
		sort.Strings(list)
		list = slices.Compact(list)
		out[e.Name] = list
		parts = append(parts, e.Name+"="+strings.Join(list, ","))
	}
	return out, strings.Join(parts, ";")
}

// entity is the entity of the line's block, "" for none.
func (t *methodTable) entity(l *projection.Line) string {
	st := t.structure
	if st == nil {
		return ""
	}
	if b := st.BlockOf(l.Name); b != nil {
		if e := st.EntityOf(b); e != nil {
			return e.Name
		}
	}
	return ""
}

// chapter is the chapter the table gives a record of line l, "" when no
// row covers it.
func (t *methodTable) chapter(l *projection.Line, mp *projection.ModelPoint) string {
	ch, _ := t.chapterOf(l, mp)
	return ch
}

// chapterOf is chapter, with the row whose election the entity has not
// made when the record reads the transition chapter for it (nil when not).
func (t *methodTable) chapterOf(l *projection.Line, mp *projection.ModelPoint) (string, *methodRow) {
	label, err := t.rules.Label(mp, l, projection.MonthDay{})
	if err != nil {
		return "", nil // no issue date: no row covers it
	}
	row := t.rows[label]
	if row == nil {
		return "", nil
	}
	if row.election == "" || slices.Contains(t.elections[t.entity(l)], row.election) {
		return row.chapter, nil
	}
	return t.decl.Transition, row
}

// chapters are the chapters line l's records fall in, sorted (read once
// per line; a line with no in-force file has none).
func (t *methodTable) chapters(l projection.Line) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if got, ok := t.present[l.Name]; ok {
		return got
	}
	var out []string
	var used map[string][]string
	if l.Inforce != "" {
		indexNames, _ := t.model.RecordIndexNames(l.Name) // an error: the line's records do not read either
		_, err := t.model.Records(l.Name, func(mp *projection.ModelPoint) error {
			ch := t.chapter(&l, mp)
			if ch != "" && !slices.Contains(out, ch) {
				out = append(out, ch)
			}
			if indexNames != nil {
				for _, index := range indexNames(mp) {
					if used == nil {
						used = map[string][]string{}
					}
					if !slices.Contains(used[ch], index) {
						used[ch] = append(used[ch], index)
					}
				}
			}
			return nil
		})
		if err != nil {
			out, used = nil, nil // unreadable: the not-valued hole says so (records.go)
		}
	}
	sort.Strings(out)
	for _, names := range used {
		sort.Strings(names)
	}
	t.present[l.Name] = out
	t.indices[l.Name] = used
	return out
}

// indexNames are the named scenario indices line l's records in chapter
// ch use (read with chapters).
func (t *methodTable) indexNames(l projection.Line, ch string) []string {
	t.chapters(l)
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.indices[l.Name][ch]
}

// methods is the basis's rule table, loaded once; nil when its top plan
// declares none.
func (c *compiler) methods(b *basis) (*methodTable, error) {
	if b.plan.Methods == nil {
		return nil, nil
	}
	if b.methods == nil {
		t, err := loadMethods(b.plan.Methods, b.settings, c.model.Structure(), c.model)
		if err != nil {
			return nil, fmt.Errorf("%s: methods: %w", b.plan.File, err)
		}
		b.methods = t
	}
	return b.methods, nil
}

// bindChapter binds a scope's chapter to the basis's rule table: a scope
// naming a chapter in a basis with no rule table is an error.
func (c *compiler) bindChapter(b *basis, sc *scope) error {
	if sc.chapter == "" || sc.methods != nil {
		return nil
	}
	t, err := c.methods(b)
	if err != nil {
		return err
	}
	if t == nil {
		return fmt.Errorf("scope chapter %s: the plan %s declares no methods table", sc.chapter, b.plan.File)
	}
	sc.methods = t
	return nil
}

// blockChapters are, for a basis's rule table, a block's chapters: the
// chapters the records of its lines fall in, sorted (a block of one
// chapter's records is not split, US2b §5.4); a chapter a line is left out
// of (its reserve method refuses it, UC1a) holds none of its records.
func (c *compiler) blockChapters(b *basis, block projection.Block) []string {
	t, err := c.methods(b)
	if err != nil || t == nil {
		return nil
	}
	var out []string
	for _, l := range c.model.Lines() {
		if slices.Contains(block.Lines, l.Name) {
			for _, ch := range t.chapters(l) {
				if c.refusedChapter(b, l.Name, ch) {
					continue
				}
				if !slices.Contains(out, ch) {
					out = append(out, ch)
				}
			}
		}
	}
	sort.Strings(out)
	return out
}
