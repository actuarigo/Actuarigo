package compile

// Scopes: which in-force a step applies to. A scope by product or line keeps
// or drops whole lines (a line selection: the run's key is the unscoped
// run's); a scope by issue date or another in-force field cuts a line's
// records, so the line runs on a record filter whose hash is in its key.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// scopeFields are the in-force fields a scope may list values of, beside
// product, line and issue_date (projection.UnitFields, less issue_date).
var scopeFields = []string{"plan_code", "issue_age", "sex", "uw_class", "smoker", "cohort", "treaty"}

// scope is an intersected scope. nil lists are "any".
type scope struct {
	products, lines []string
	// outLines are lines the valuation file leaves out of its basis's
	// scope (IF1a §4.1: IFRS 17's lines marked out of scope), nil for none.
	outLines     []string
	from, before time.Time // zero: open
	fields       map[string][]string
	empty        bool
	// chapter is the rule table's chapter the scope keeps (scope:
	// {chapter: <name>}, US2b), "" for any; methods the basis's rule table
	// it is read on, bound by the compiler (bindChapter).
	chapter string
	methods *methodTable
	// out are records left out of the scope one by one (UC1a: a reserve
	// method refuses them; newOnly: the records carried), nil for none.
	out *outRecords
	// newOnly keeps the records not yet in the carried table (scope:
	// {new_this_period: true}, IF2a): the compiler leaves every carried
	// record out (bindNew), so a line with none carried runs whole.
	newOnly bool
	// lineSettings is scope: {line_setting: {<setting>: <values>}}: the
	// lines whose value of a per-line setting (the line's, else its
	// entity's, else the plan's default) is one of the values. parseScope
	// reads it; the compiler resolves it into outLines (lineSettingOut).
	lineSettings map[string][]string
	// ceded is scope: {ceded: true}: the lines under a reinsurance treaty
	// (IFRS 17's reinsurance held, IF6a). parseScope reads it; the
	// compiler resolves it into outLines (cededOut).
	ceded bool
}

// outRecords are records left out of a scope, by line and record ID; a
// value is never changed once made (with copies).
type outRecords struct {
	ids  map[string]map[string]bool
	hash map[string]string // a line's records' hash, for its runs' record filter
}

// with is o and line's records ids.
func (o *outRecords) with(line string, ids map[string]bool) *outRecords {
	n := &outRecords{ids: map[string]map[string]bool{}, hash: map[string]string{}}
	if o != nil {
		maps.Copy(n.ids, o.ids)
	}
	all := maps.Clone(n.ids[line])
	if all == nil {
		all = map[string]bool{}
	}
	maps.Copy(all, ids)
	n.ids[line] = all
	for l, set := range n.ids {
		keys := slices.Sorted(maps.Keys(set))
		sum := sha256.Sum256([]byte("left out\n" + strings.Join(keys, "\n")))
		n.hash[l] = hex.EncodeToString(sum[:])
	}
	return n
}

// union is the records either leaves out.
func (o *outRecords) union(p *outRecords) *outRecords {
	switch {
	case o == nil:
		return p
	case p == nil:
		return o
	}
	n := o
	for l, ids := range p.ids {
		n = n.with(l, ids)
	}
	return n
}

// leaves reports whether record id of line is left out.
func (o *outRecords) leaves(line, id string) bool { return o != nil && o.ids[line][id] }

// lineHash is the hash of line's records left out, "" for none.
func (o *outRecords) lineHash(line string) string {
	if o == nil {
		return ""
	}
	return o.hash[line]
}

// parseScope reads a plan's scope map, settings resolved; unset names the
// settings it reads that are not set.
func parseScope(m map[string]any, settings map[string]any) (sc scope, unset []string, err error) {
	resolve := func(v any) (any, bool) {
		if s, ok := v.(string); ok && strings.HasPrefix(s, "setting.") {
			name := strings.TrimPrefix(s, "setting.")
			x, ok := settings[name]
			if !ok {
				unset = append(unset, name)
				return nil, false
			}
			return x, true
		}
		return v, true
	}
	list := func(key string, v any) ([]string, error) {
		v, ok := resolve(v)
		if !ok {
			return nil, nil
		}
		switch x := v.(type) {
		case string:
			return []string{x}, nil
		case []any:
			out := make([]string, 0, len(x))
			for _, e := range x {
				e, ok := resolve(e)
				if !ok {
					continue
				}
				out = append(out, fmt.Sprint(e))
			}
			return out, nil
		}
		return nil, fmt.Errorf("scope %s: a value or a list of values", key)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := m[k]
		switch {
		case k == "product":
			if sc.products, err = list(k, v); err != nil {
				return sc, unset, err
			}
		case k == "line":
			if sc.lines, err = list(k, v); err != nil {
				return sc, unset, err
			}
		case k == "new_this_period":
			b, ok := v.(bool)
			if !ok {
				return sc, unset, fmt.Errorf("scope new_this_period: true or false")
			}
			sc.newOnly = b
		case k == "chapter":
			ch, ok := v.(string)
			if !ok || strings.TrimSpace(ch) == "" {
				return sc, unset, fmt.Errorf("scope chapter: the name of a chapter of the basis's methods table")
			}
			sc.chapter = strings.TrimSpace(ch)
		case k == "issue_date":
			r, ok := v.(map[string]any)
			if !ok {
				return sc, unset, fmt.Errorf("scope issue_date: {from: <date>, before: <date>}")
			}
			for rk, rv := range r {
				rv, ok := resolve(rv)
				if !ok {
					continue
				}
				d, err := date(rv)
				if err != nil {
					return sc, unset, fmt.Errorf("scope issue_date %s: %w", rk, err)
				}
				switch rk {
				case "from":
					sc.from = d
				case "before":
					sc.before = d
				default:
					return sc, unset, fmt.Errorf("scope issue_date: %q is not from or before", rk)
				}
			}
		case k == "ceded":
			b, ok := v.(bool)
			if !ok {
				return sc, unset, fmt.Errorf("scope ceded: true or false")
			}
			sc.ceded = b
		case k == "line_setting":
			r, ok := v.(map[string]any)
			if !ok || len(r) == 0 {
				return sc, unset, fmt.Errorf("scope line_setting: {<per-line setting>: <a value or a list of values>}")
			}
			sc.lineSettings = map[string][]string{}
			for name, vals := range r {
				if sc.lineSettings[name], err = list(k+" "+name, vals); err != nil {
					return sc, unset, err
				}
			}
		case slices.Contains(scopeFields, k):
			vals, err := list(k, v)
			if err != nil {
				return sc, unset, err
			}
			if sc.fields == nil {
				sc.fields = map[string][]string{}
			}
			sc.fields[k] = vals
		default:
			return sc, unset, fmt.Errorf("scope key %q is not one of product, line, line_setting, ceded, chapter, issue_date, new_this_period, %s", k, strings.Join(scopeFields, ", "))
		}
	}
	sc.empty = !sc.from.IsZero() && !sc.before.IsZero() && !sc.from.Before(sc.before)
	return sc, unset, nil
}

func date(v any) (time.Time, error) {
	switch x := v.(type) {
	case time.Time:
		return x, nil
	case string:
		return time.Parse(yamlx.DateLayout, x)
	}
	return time.Time{}, fmt.Errorf("%v is not a date (YYYY-MM-DD)", v)
}

func intersectList(a, b []string) []string {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	out := []string{}
	for _, x := range a {
		if slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}

// intersect is a ∩ b: product, line and field lists intersected, issue-date
// ranges intersected.
func (a scope) intersect(b scope) scope {
	out := scope{products: intersectList(a.products, b.products), lines: intersectList(a.lines, b.lines), from: a.from, before: a.before, chapter: a.chapter, methods: a.methods, out: a.out.union(b.out),
		newOnly: a.newOnly || b.newOnly, ceded: a.ceded || b.ceded}
	if len(b.outLines) > 0 {
		out.outLines = slices.Concat(a.outLines, b.outLines)
	} else {
		out.outLines = a.outLines
	}
	if b.chapter != "" {
		if out.chapter != "" && out.chapter != b.chapter {
			out.empty = true
		}
		out.chapter = b.chapter
	}
	if out.methods == nil {
		out.methods = b.methods
	}
	if b.from.After(out.from) {
		out.from = b.from
	}
	if !b.before.IsZero() && (out.before.IsZero() || b.before.Before(out.before)) {
		out.before = b.before
	}
	for _, m := range []map[string][]string{a.fields, b.fields} {
		for k, v := range m {
			if out.fields == nil {
				out.fields = map[string][]string{}
			}
			if cur, ok := out.fields[k]; ok {
				out.fields[k] = intersectList(cur, v)
			} else {
				out.fields[k] = v
			}
		}
	}
	out.empty = out.empty || a.empty || b.empty || (out.products != nil && len(out.products) == 0) || (out.lines != nil && len(out.lines) == 0) ||
		(!out.from.IsZero() && !out.before.IsZero() && !out.from.Before(out.before))
	for _, v := range out.fields {
		if v != nil && len(v) == 0 {
			out.empty = true
		}
	}
	return out
}

// keepsLine reports whether the scope selects the line (by product and line).
func (s scope) keepsLine(l projection.Line) bool {
	if s.empty {
		return false
	}
	if s.products != nil && !slices.Contains(s.products, string(l.Product)) {
		return false
	}
	if s.lines != nil && !slices.Contains(s.lines, l.Name) {
		return false
	}
	if slices.Contains(s.outLines, l.Name) {
		return false
	}
	// A chapter keeps a line with records in it.
	return s.chapter == "" || s.methods != nil && slices.Contains(s.methods.chapters(l), s.chapter)
}

// cuts reports whether the scope filters records inside a line.
func (s scope) cuts() bool {
	return !s.from.IsZero() || !s.before.IsZero() || len(s.fields) > 0 || s.chapter != ""
}

// keeps reports whether the scope keeps the record of line l (its line
// selected).
func (s scope) keeps(l *projection.Line, mp *projection.ModelPoint) bool {
	if s.out.leaves(l.Name, mp.ID) {
		return false
	}
	if !s.from.IsZero() && mp.IssueDate.Before(s.from) {
		return false
	}
	if !s.before.IsZero() && !mp.IssueDate.Before(s.before) {
		return false
	}
	for k, vals := range s.fields {
		if !slices.Contains(vals, fieldText(mp, k)) {
			return false
		}
	}
	return s.chapter == "" || s.methods != nil && s.methods.chapter(l, mp) == s.chapter
}

// hash names the record filter: the in-line part of the scope only, so two
// scopes that cut a line alike share its runs.
func (s scope) hash() string {
	var b strings.Builder
	if !s.from.IsZero() {
		fmt.Fprintf(&b, "issue_date from %s\n", s.from.Format(yamlx.DateLayout))
	}
	if !s.before.IsZero() {
		fmt.Fprintf(&b, "issue_date before %s\n", s.before.Format(yamlx.DateLayout))
	}
	keys := make([]string, 0, len(s.fields))
	for k := range s.fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		vals := slices.Clone(s.fields[k])
		sort.Strings(vals)
		fmt.Fprintf(&b, "%s %s\n", k, strings.Join(vals, ","))
	}
	if s.chapter != "" {
		// The chapter as the table and the elections give it.
		fmt.Fprintf(&b, "chapter %s\n", s.chapter)
		if t := s.methods; t != nil {
			fmt.Fprintf(&b, "methods %s transition %s elections %s\n", t.sha, t.decl.Transition, t.fingerprnt)
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// describe is the scope's in-line part in words, for a requirement.
func (s scope) describe() string {
	var parts []string
	switch {
	case !s.from.IsZero() && !s.before.IsZero():
		parts = append(parts, fmt.Sprintf("issued %s to %s", s.from.Format(yamlx.DateLayout), s.before.AddDate(0, 0, -1).Format(yamlx.DateLayout)))
	case !s.from.IsZero():
		parts = append(parts, "issued from "+s.from.Format(yamlx.DateLayout))
	case !s.before.IsZero():
		parts = append(parts, "issued before "+s.before.Format(yamlx.DateLayout))
	}
	if s.chapter != "" {
		parts = append(parts, "valued under "+s.chapter)
	}
	return strings.Join(parts, ", ")
}

// fieldText is a record's in-force field as text (projection's unit rules
// read the same fields).
func fieldText(mp *projection.ModelPoint, name string) string {
	switch name {
	case "plan_code":
		return mp.PlanCode
	case "issue_age":
		return strconv.Itoa(mp.IssueAge)
	case "sex":
		return mp.Sex.String()
	case "uw_class":
		return string(mp.UWClass)
	case "smoker":
		return string(mp.Smoker)
	case "cohort":
		return mp.Cohort
	case "treaty":
		return mp.Treaty
	}
	return ""
}

// bindNew leaves out of a new_this_period scope every record the carried
// table holds (under any rule set), line by line: the records already
// recognized at an earlier close. A first close carries none, so its
// lines run whole (the unscoped run's key).
func (c *compiler) bindNew(b *basis, s *plan.Step, sc *scope) {
	if !sc.newOnly {
		return
	}
	c.bindFresh(b, s, sc)
	if c.carried == nil {
		return
	}
	byLine := map[string]map[string]bool{}
	for _, r := range c.carried.Rows() {
		if byLine[r.Line] == nil {
			byLine[r.Line] = map[string]bool{}
		}
		byLine[r.Line][r.ID] = true
	}
	for _, line := range slices.Sorted(maps.Keys(byLine)) {
		sc.out = sc.out.with(line, byLine[line])
	}
}

// bindFresh leaves out of IFRS 17's recognition run (a run step reading
// the recognition measure, discount:) at a first close every record
// issued before the period (periodStart) that starts fresh: all of them
// when the close starts fresh, those whose cohort an imported opening
// leaves out otherwise. Such a contract is not tested for a loss (IP1
// §1.1, D1), so it is not projected for the test; its profitability is
// Other (freshRecords).
func (c *compiler) bindFresh(b *basis, s *plan.Step, sc *scope) {
	if b.plan.Regime != reporting.IFRS17Regime || s.Run == nil || s.Run.Discount == nil || !c.firstClose() {
		return
	}
	for _, l := range c.model.Lines() {
		if ids := c.freshRecords(b.name, b.plan.Dir, l); len(ids) > 0 {
			sc.out = sc.out.with(l.Name, ids)
		}
	}
}

// cededOut are the model's lines a scope's ceded: true leaves out: those
// under no reinsurance treaty.
func (c *compiler) cededOut() []string {
	var out []string
	for _, l := range c.model.Lines() {
		if !c.model.Cedes(l.Name) {
			out = append(out, l.Name)
		}
	}
	return out
}

// lineSettingOut are the model's lines a scope's line_setting leaves out:
// those whose value of each named per-line setting of p (given, resolved
// line over entity over the plan's default; a line given none has none)
// is not one of the listed values.
func (c *compiler) lineSettingOut(p *plan.Plan, settings map[string]any, want map[string][]string) ([]string, error) {
	decls := settingDecls(p)
	st := c.model.Structure()
	var out []string
	for _, l := range c.model.Lines() {
		entity := ""
		if st != nil {
			if b := st.BlockOf(l.Name); b != nil {
				entity = b.Entity
			}
		}
		for _, name := range slices.Sorted(maps.Keys(want)) {
			d, ok := decls[name]
			if !ok || d.Per != "line" {
				return nil, fmt.Errorf("scope line_setting: %s is not a per-line setting of the plan", name)
			}
			given, set := settings[name]
			value, exists := memberSettingValue(d, given, set, map[string]string{"lines": l.Name, "entities": entity})
			if !exists || !slices.Contains(want[name], fmt.Sprint(value)) {
				out = append(out, l.Name)
				break
			}
		}
	}
	return out, nil
}
