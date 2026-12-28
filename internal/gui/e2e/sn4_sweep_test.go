//go:build e2e && sweep

package e2e

import (
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// SN4 (SN4_sweep §1): the UI03/UI04/AC4/TB4 walk's
// sensitivity pass. For a new product of each type and each fixture line
// (walkProjection: every list item kind, UI04 §8), a sensitivity on that
// product and one on every product; for one class of each type and the
// starters' own (AC4's walkCases), a per-portfolio stress and an
// every-portfolio stress; a strategy variant and a financials override.
// Every section and sub-page is walked, each switch On, and the walk fails,
// naming the sensitivity, the product or class type, the section and the
// input, unless:
//   - every input is the standard field, its menu exactly Base · Scale × ·
//     Add + · — · Default · Value · In-force column › · Table… · — · Varies
//     by…, Scale and Add present exactly when the schema says the engine
//     takes one (P2), or, on a row of a number per name (bylinerates.js),
//     exactly sn4WantNamed, or the input is on the unique list
//     (uniqueInputs, classUnique) with its reason;
//   - each section's rows are the product or class page's (labels, order
//     and groups), less what SN2b §1.6 and SN3a §1.3 leave out;
//   - a field on Base is grayed, untinted and shows what the base has;
//     every other state is tinted (P3, P5);
//   - no Set or Clear link, no Set | × | + control, no "from Base" tag, no
//     "each line's own", no "Varies by: same for all…" dropdown, no "+ Add a
//     range", no text area for a table, no help sentence under a field;
//   - every switch offers Base · On · Off (P7);
//   - one value-area width and left edge per page, the product page's;
//   - the UI02 rule holds, on the sensitivity's page, the list and New
//     sensitivity too.
// A failure on an open defect (SN_STATUS) or an input the walk newly
// found is on sn4Exceptions, one input at a time, with its reason: it is
// logged and reported, not failed. Anything else fails.

// sn4Exception is one entry of the walk's exceptions list: where (a regexp
// on the walk's case: "one:<line>", "every:<model>", "stress:<model>/<p>",
// "stress-every:<model>", "strategy:<model>", "financials:<model>",
// "pages:<model>"), page (a regexp on the route after the product, class
// type or portfolio; "<item>" for a list item's index), label (a regexp on
// the input's label), check (one of sn4Checks) and why.
type sn4Exception struct{ where, page, label, check, why string }

// sn4Checks are the walk's checks (§1), by name.
var sn4Checks = []string{
	"field",  // not the standard field
	"menu",   // the menu is not exactly P2's
	"scale",  // Scale × and Add + offered not as the schema says
	"rows",   // the rows differ from the product or class page's
	"base",   // a field on Base not grayed, tinted or showing no base
	"tint",   // a field not on Base, untinted
	"old",    // a control or words §1 says must not be drawn
	"switch", // a switch not Base · On · Off
	"choice", // a choice without Base first
	"align",  // the value areas differ (UI04 §3)
	"table",  // a table page not read only, or not on Base (P3, P5, P9)
	"rule",   // the UI02 rule
}

// sn4Open (the entries for open defects, SN_STATUS) and sn4New (the
// inputs the walk newly found, to decide as Convert or Unique) are the
// walk's one exceptions list: sn4_exceptions_test.go.

// sn4Want is the P2 menu: Scale and Add when the input takes them;
// Default unless the schema says the engine has none for it (noDefault:
// the collateral's rate on standard loans, ACT-163).
func sn4Want(scale bool, noDefault ...bool) string {
	head := "Base"
	if scale {
		head += " · Scale × · Add +"
	}
	if len(noDefault) > 0 && noDefault[0] {
		return head + " · — · Value · In-force column · Table… · — · Varies by…"
	}
	return head + " · — · Default · Value · In-force column · Table… · — · Varies by…"
}

// sn4WantNamed is the menu of a row of a number per name (the earned rate by
// product, a strategy's shares by bond or bucket: bylinerates.js): its loader
// reads a number and nothing else, so no In-force column, Table or Varies by.
const sn4WantNamed = "Base · — · Default · Value"

// sn4NoDefault prefixes a key in sn4Ops' map whose schema field offers no
// Default (no_default).
const sn4NoDefault = "!no_default:"

type sn4Field struct {
	Key, Label, Source, Sens string
	Linked, Grayed, NoMenu   bool
	Empty                    bool // a Value box left empty: blank, untinted (P6)
	Text                     bool // a typed name or month: untinted on Value (decided 2026-11-09)
	Named                    bool // a row of a number per name (sn4WantNamed)
	BaseText                 string
	Menu                     []string
}

type sn4Choice struct {
	Label, Kind string
	Base        bool
}

type sn4Switch struct {
	Label, State string
	Options      []string
}

type sn4Plain struct{ Label, Kind string }

type sn4Fields struct {
	Fields  []sn4Field
	Choices []sn4Choice
	Old     []string
	Plain   []sn4Plain
	Links   []string
	Route   string
	Crumb   string
}

// sn4Read is a page's rows ("group › row", in order), its help lines and
// its value areas.
type sn4Read struct {
	Missing bool // the route drew another page
	Rows    []string
	Help    []string
	Align   []alignRow
}

// sn4Sweep gathers what the walk finds, each failure once with the cases
// it is on.
type sn4Sweep struct {
	mu     sync.Mutex
	fail   map[string]map[string]bool
	exc    map[string]map[string]bool // "why: finding" -> cases
	logged map[string]map[string]bool
	hit    map[string]bool // an exception's identity, used
	cases  map[string]bool // the cases walked
	fields int
	pages  int

	walks   map[string]*sn4Walk // the cases expected (sn4_coverage_test.go): nil until started
	tabs    []*sn4Tab
	crashed []string
}

func newSN4Sweep() *sn4Sweep {
	return &sn4Sweep{fail: map[string]map[string]bool{}, exc: map[string]map[string]bool{}, logged: map[string]map[string]bool{}, hit: map[string]bool{}, cases: map[string]bool{}, walks: map[string]*sn4Walk{}}
}

func (s *sn4Sweep) put(to map[string]map[string]bool, k, where string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if to[k] == nil {
		to[k] = map[string]bool{}
	}
	to[k][where] = true
}

func sn4ID(x sn4Exception) string { return x.where + "|" + x.page + "|" + x.label + "|" + x.check }

// bad is a finding: on the exceptions list it is logged with its reason,
// else it fails.
//
// With SN4_RAW set the list is not read: every finding fails, so that the
// list can be rebuilt from a run (one entry a finding).
func (s *sn4Sweep) bad(where, page, label, check, what string) {
	page = itemRel(page)
	lists := [][]sn4Exception{sn4Open, sn4New}
	if os.Getenv("SN4_RAW") != "" {
		lists = nil
	}
	for _, list := range lists {
		for _, x := range list {
			if x.check == check && regexpMatch(x.where, where) && regexpMatch(x.page, page) && regexpMatch(x.label, label) {
				s.mu.Lock()
				s.hit[sn4ID(x)] = true
				s.mu.Unlock()
				s.put(s.exc, fmt.Sprintf("%s · %s · %s: %s: %s", x.why, page, label, check, what), where)
				return
			}
		}
	}
	s.put(s.fail, fmt.Sprintf("%s · %s: %s: %s", page, label, check, what), where)
}

func (s *sn4Sweep) log(where, what string) { s.put(s.logged, what, where) }

// itemRel names a list item's index "<item>" (riders/0 -> riders/<item>).
func itemRel(rel string) string {
	return regexp.MustCompile(`/\d+(/|$)`).ReplaceAllString(rel, "/<item>$1")
}

func (s *sn4Sweep) report(t *testing.T) {
	for _, k := range slices.Sorted(maps.Keys(s.exc)) {
		t.Logf("SN4 exception: %s [%s]", k, strings.Join(slices.Sorted(maps.Keys(s.exc[k])), ", "))
	}
	for _, k := range slices.Sorted(maps.Keys(s.logged)) {
		t.Logf("SN4 (logged): %s [%s]", k, strings.Join(slices.Sorted(maps.Keys(s.logged[k])), ", "))
	}
	for _, list := range [][]sn4Exception{sn4Open, sn4New} {
		for _, x := range list {
			walked := false
			for c := range s.cases {
				walked = walked || regexpMatch(x.where, c)
			}
			if walked && !s.hit[sn4ID(x)] {
				t.Logf("SN4 exception not met in this run (%s): %s · %s · %s · %s", x.why, x.where, x.page, x.label, x.check)
			}
		}
	}
	d, longest := s.longest()
	t.Logf("SN4 tabs: %d opened, the longest open %.0f s (%s)", len(s.tabs), d.Seconds(), longest)
	// What failed last: a job's log keeps a failed test's last lines.
	for _, k := range slices.Sorted(maps.Keys(s.fail)) {
		t.Errorf("SN4: %s [%s]", k, strings.Join(slices.Sorted(maps.Keys(s.fail[k])), ", "))
	}
	broken, gaps := s.broken(), s.gaps()
	for _, x := range broken {
		t.Errorf("SN4 infrastructure failure: %s", x)
	}
	for _, x := range gaps {
		t.Errorf("SN4 incomplete coverage: %s", x)
	}
	state := "COMPLETE"
	if len(gaps) > 0 {
		state = "INCOMPLETE (the counts below are of the pages read only)"
	}
	t.Logf("SN4 coverage %s: %d of %d cases walked to their end; %d infrastructure failures", state, len(s.walks)-len(gaps), len(s.walks), len(broken))
	t.Logf("SN4: %d pages, %d fields walked; %d failures, %d excepted", s.pages, s.fields, len(s.fail), len(s.exc))
}

// sn4Ops are the keys whose loader takes an operator (the schema's
// operator flag, every kind and every list item's).
func (e *env) sn4Ops() map[string]bool {
	var ops map[string]bool
	e.js(`(async () => { const sn4NoDefault = `+jsString(sn4NoDefault)+`; const { api } = await import("./api.js"); const s = await api.schema(); const o = {};
		const add = (fs, pre) => { for (const f of fs || []) { const k = pre + f.key; o[k] = o[k] || !!f.operator; if (pre) o[f.key] = o[f.key] || !!f.operator; if (f.no_default) o[sn4NoDefault + k] = true; add(f.item, k + "."); } };
		for (const k of Object.values(s.kinds)) add(k.fields, "");
		return o; })()`, &ops)
	return ops
}

// sn4Unset says, from the files on disk, whether a key has nothing for an
// operator to apply to on any of lines (every line of the model with none
// named): no line whose product takes the key gives a value there. A list, and some numbers (assumptions.NumericKey.NeedsBase),
// have no default to apply it to, so the run would stop.
func (e *env) sn4Unset(lines ...string) func(key string) bool {
	e.t.Helper()
	var m struct {
		Lines    []struct{ Name, Product, Assumptions string }
		Products map[string][]string // a key's products, none for every one
	}
	e.js(`(async () => { const { model } = await import("./model.js"); const { api } = await import("./api.js");
		const m = await model(true), s = await api.schema(), products = {};
		for (const k of Object.values(s.kinds)) for (const f of k.fields || []) if ((f.products || []).length) products[f.key] = f.products;
		return { lines: m.lines.map((l) => ({ name: l.name, product: l.product, assumptions: l.assumptions })), products }; })()`, &m)
	needs := map[string]bool{}
	for _, k := range assumptions.NumericKeys() {
		needs[k.Key] = k.NeedsBase
	}
	unset, given := map[string]bool{}, map[string]bool{}
	read := 0
	for _, l := range m.Lines {
		if len(lines) > 0 && !slices.Contains(lines, l.Name) {
			continue
		}
		path := l.Assumptions
		if !filepath.IsAbs(path) {
			path = filepath.Join(e.td, path)
		}
		doc, _, _, err := yamlx.LoadMergedWith(path, assumptions.Options(nil))
		if err != nil {
			e.t.Fatalf("%s: %v", l.Name, err)
		}
		read++
		for k, needed := range needs {
			if ps := m.Products[k]; !needed || len(ps) > 0 && !slices.Contains(ps, l.Product) {
				continue
			}
			if n := doc.At(k); n == nil || n.Kind == yamlx.NullNode || n.Kind == yamlx.SeqNode && len(n.Items) == 0 {
				unset[k] = true
			} else {
				given[k] = true
			}
		}
	}
	if read == 0 {
		e.t.Fatalf("no file read for %v", lines)
	}
	return func(key string) bool { return unset[key] && !given[key] }
}

// rows are a sweepJS page's groups and rows, "group › row" in order.
func (p sweepPage) rows() []string {
	var out []string
	for _, g := range p.Groups {
		for _, r := range g.Rows {
			out = append(out, g.Heading+" › "+r)
		}
	}
	return out
}

// sn4ReadPage reads the product or class page at route (every switch on,
// items open): its rows, help lines, value areas and links under prefix.
func (e *env) sn4ReadPage(route, prefix string) (sn4Read, []string) {
	e.t.Helper()
	e.walkRoute(route)
	var hash string
	e.js(`location.hash.split("?")[0]`, &hash)
	if hash != "#"+route {
		return sn4Read{Missing: true}, nil
	}
	e.switchAllOn()
	e.js(`(async () => { for (const s of document.querySelectorAll('#main .feature:not(.on) > .fhead input[type=checkbox]')) { s.click(); await new Promise((r) => setTimeout(r, 80)); } return true; })()`, nil)
	var links []string
	e.js(strings.ReplaceAll(sn4ItemsJS, "PREFIX", prefix), &links)
	var p sweepPage
	e.js(sweepJS, &p)
	var al []alignRow
	e.js(sn4AlignJS, &al)
	return sn4Read{Rows: p.rows(), Help: p.Help, Align: al}, links
}

// sn4ReadSens reads a sensitivity's page at route: every switch On, then
// its rows, value areas, fields and their menus; the UI02 rule's breaks.
func (e *env) sn4ReadSens(route, prefix, where string) (sn4Read, sn4Fields, []sn4Switch, []string, []string) {
	e.t.Helper()
	// From a page of nothing to save: the last page's switches (turned On
	// by the walk, unsaved) are left (Discard), so each page is read as it
	// opens, as the product page it mirrors is.
	e.walkRoute("/sensitivities/all")
	e.walkRoute(route)
	var hash string
	e.js(`location.hash.split("?")[0]`, &hash)
	if hash != "#"+route {
		return sn4Read{Missing: true}, sn4Fields{}, nil, nil, nil
	}
	var on struct {
		Switches []sn4Switch
		Two      []string
	}
	e.js(sn4OnJS, &on)
	var p sweepPage
	e.js(sweepJS, &p)
	var al []alignRow
	e.js(sn4AlignJS, &al)
	var f sn4Fields
	e.js(strings.ReplaceAll(sn4FieldsJS, "PREFIX", prefix), &f)
	_, breaks := e.ruleBreaks(where)
	return sn4Read{Rows: p.rows(), Help: p.Help, Align: al}, f, on.Switches, on.Two, breaks
}

// check applies §1's field checks to one sensitivity page (rel, the route
// after the product, class type or portfolio): opNeedsBase, an asset or
// financials page, whose Scale and Add are offered only over a base number
// (form.js scalable). unset (a product's page) says which keys have none
// to scale (sn4Unset): Scale and Add are offered on every other operator
// key, and on none of those.
func (s *sn4Sweep) check(where, rel string, r sn4Read, f sn4Fields, sw []sn4Switch, two, breaks []string, ops map[string]bool, unset func(key string) bool, opNeedsBase bool) {
	s.mu.Lock()
	s.cases[where] = true
	s.pages++
	s.fields += len(f.Fields)
	s.mu.Unlock()
	page := itemRel(rel)
	for _, x := range f.Fields {
		s.p3p5(where, rel, x)
		// The unique list and the open questions exempt the menu
		// only (P3 and P5 above hold for them too).
		if why := sn4SignedOff(page, x.Label); why != "" {
			s.log(where, fmt.Sprintf("%s · %s: the menu not checked: on the unique list (%s)", page, x.Label, why))
			continue
		}
		got := strings.Join(x.Menu, " · ")
		if q := sn4OpenQuestion(page, x.Label); q != "" {
			// The question is about the menu's entries beside the five; its
			// head (Base, Scale and Add as the schema says) is checked.
			s.log(where, fmt.Sprintf("%s · %s: the menu past its head not checked: on the open questions (UI03/TB4): %s", page, x.Label, q))
			head := "Base · — · "
			if ops[x.Key] {
				head = "Base · Scale × · Add + · — · "
			}
			if !strings.HasPrefix(got+" · ", head) {
				s.bad(where, rel, x.Label, "menu", got)
			}
			continue
		}
		hasScale, hasAdd := slices.Contains(x.Menu, "Scale ×"), slices.Contains(x.Menu, "Add +")
		op, known := ops[x.Key]
		want := hasScale
		if known {
			want = op
			key := x.Key
			if x.Label == "Guaranteed maximum" {
				// Drawn under its charge, in the charge's row (charges.js).
				key = strings.Replace(key, ".charges.", ".charges.guaranteed.", 1)
			}
			if unset != nil && unset(key) {
				want = false
			}
			if opNeedsBase && op && !hasScale && !hasAdd {
				// The base sets no number here: nothing to scale (form.js
				// scalable; SN3a).
				want = false
			}
		} else if x.Key != "" {
			s.log(where, fmt.Sprintf("%s · %s: key %s not in the schema: Scale and Add not checked", page, x.Label, x.Key))
		}
		switch {
		case x.NoMenu:
			s.bad(where, rel, x.Label, "menu", "no menu")
		case x.Named:
			if got != sn4WantNamed {
				s.bad(where, rel, x.Label, "menu", got)
			}
		case got == sn4Want(want, ops[sn4NoDefault+x.Key]):
		case hasScale != hasAdd:
			s.bad(where, rel, x.Label, "scale", fmt.Sprintf("offers Scale × %v and Add + %v: one without the other (%s takes an operator: %v)", hasScale, hasAdd, x.Key, want))
		case got == sn4Want(!want, ops[sn4NoDefault+x.Key]):
			if hasScale {
				s.bad(where, rel, x.Label, "scale", "offers Scale × and Add +; the engine takes neither ("+x.Key+")")
			} else {
				s.bad(where, rel, x.Label, "scale", "offers no Scale × or Add +; the engine takes them ("+x.Key+")")
			}
		default:
			s.bad(where, rel, x.Label, "menu", got)
		}
	}
	for _, c := range f.Choices {
		if !c.Base {
			s.bad(where, rel, c.Label, "choice", "a "+c.Kind+" without Base")
		}
	}
	for _, x := range sw {
		if len(x.Options) != 3 || !strings.HasPrefix(x.Options[0], "Base · ") || x.Options[1] != "On" || x.Options[2] != "Off" {
			s.bad(where, rel, x.Label, "switch", strings.Join(x.Options, " | "))
		}
	}
	for _, x := range two {
		s.bad(where, rel, x, "switch", "on/off only (no Base)")
	}
	for _, x := range f.Plain {
		// A plain input on the unique list (a name, a table's cells) is not
		// the standard field by sign-off.
		if sn4SignedOff(page, x.Label) == "" {
			s.bad(where, rel, x.Label, "field", "not the standard field ("+x.Kind+")")
		}
	}
	for _, x := range f.Old {
		what, label, _ := strings.Cut(x, ": ")
		s.bad(where, rel, label, "old", what)
	}
	for _, x := range r.Help {
		label, what, _ := strings.Cut(x, ": ")
		s.bad(where, rel, label, "old", "a help sentence under the field: "+what)
	}
	for _, b := range breaks {
		s.bad(where, rel, regexp.MustCompile(`^.*? · `+regexp.QuoteMeta(rel)+`: `).ReplaceAllString(b, ""), "rule", "the UI02 rule")
	}
}

// p3p5 checks a field's state: on Base grayed, untinted and showing what
// the base has (P3); in any other state tinted, but a Value box left empty
// (P5, P6).
func (s *sn4Sweep) p3p5(where, rel string, x sn4Field) {
	if x.Source == "base" {
		switch {
		case x.Linked:
			s.bad(where, rel, x.Label, "base", "tinted on Base")
		case !x.Grayed:
			s.bad(where, rel, x.Label, "base", "on Base, not grayed")
		case strings.TrimSpace(x.BaseText) == "":
			s.bad(where, rel, x.Label, "base", "on Base, showing nothing")
		}
	} else if !x.Linked && !x.Empty && !(x.Text && x.Source == "value") {
		s.bad(where, rel, x.Label, "tint", "on "+x.Source+", untinted")
	}
}

// sn4Unique are the UI03 and AC4 sign-offs (uniqueInputs, classUnique) as
// they apply on a sensitivity's pages, narrowed to the inputs they mean:
// each a page and a label, both anchored, with the UI03 or AC4 reason.
// They exempt the menu check only.
var sn4Unique = []struct{ page, label, why string }{
	{`^(riders|strategies|fixed|features/secondary_guarantees|reinsurance|expenses|commissions)/<item>$`, `^Name$`, "UI03: text, not a number"},
	{`^modeling$`, `^Basis name$`, "UI03: text, not a number"},
	{`^features/secondary_guarantees$`, `^Name$`, "UI03: text, not a number (a guarantee's name, its item drawn in place)"},
	{`^buys$`, `^Name$`, "UI03: text, not a number (a purchase template's name)"},
	{`^features/minimum_cash_value$`, `^Redetermination CMT series$`, "UI03: text, not a number"},
	{`^crediting$`, `^Where the file is blank$`, "UI03: folds into Current credited rate"},
	{`^modeling$`, `^Discount rate$`, "UI03: one rate per line (decided 2026-11-06)"},
	{`^riders/<item>$`, `^Surrenders by moneyness$`, "UI03: an income rider's surrender factor by moneyness, to be dealt with later (decided 2026-11-06)"},
	{`(^|/)(table|coi_table|guaranteed_coi_table|scale_table|rates_table|table:[^/]+)$`, `^cell$`, "UI03, AC4: the cells are the table itself (TB2b)"},
}

// sn4OpenQuestion is openQuestion (UI03, TB4) with its label anchored at
// both ends: the input it means, not every label it starts.
func sn4OpenQuestion(page, label string) string {
	for _, q := range openQuestions {
		if regexp.MustCompile(q.page).MatchString(page) && regexp.MustCompile(`^(?:`+strings.TrimPrefix(q.label, "^")+`)$`).MatchString(label) {
			return q.asked
		}
	}
	return ""
}

// sn4SignedOff is the reason an input is on sn4Unique, or "".
func sn4SignedOff(page, label string) string {
	for _, u := range sn4Unique {
		if regexpMatch(u.page, page) && regexpMatch(u.label, label) {
			return u.why
		}
	}
	return ""
}

// align checks a sensitivity page's value areas: one left edge and width,
// the mirrored page's (UI04 §3): where most of the mirrored page's fields'
// are.
func (s *sn4Sweep) align(where, rel string, sens []alignRow, mirror []alignRow) {
	if len(sens) == 0 {
		return
	}
	// The page's value area: where most of its fields' are (a page's first
	// field may be drawn apart, as a pair's or with a control beside it).
	mode := func(rows []alignRow) alignRow {
		n := map[[2]int]int{}
		best := rows[0]
		for _, r := range rows {
			k := [2]int{r.Left, r.Width}
			if n[k]++; n[k] > n[[2]int{best.Left, best.Width}] {
				best = r
			}
		}
		return best
	}
	ref := mode(sens)
	if len(mirror) > 0 {
		ref = mode(mirror)
	}
	// A field the mirrored page draws too is where it draws it (a field on
	// Table draws its table's link beside it there as well).
	same := map[string]alignRow{}
	for _, r := range mirror {
		if _, ok := same[r.Label]; !ok {
			same[r.Label] = r
		}
	}
	for _, r := range sens {
		ref := ref
		if m, ok := same[r.Label]; ok {
			ref = m
		}
		if r.Left != ref.Left || r.Width != ref.Width {
			s.bad(where, rel, r.Label, "align", fmt.Sprintf("value area at %d (from the section's right edge), %d wide; the page's at %d, %d wide", r.Left, r.Width, ref.Left, ref.Width))
		}
	}
}

// rowsInOrder compares a sensitivity page's rows with the mirrored page's
// (labels, order and groups): each row only one side has, by the longest
// common order.
func (s *sn4Sweep) rowsInOrder(where, rel string, mirror, sens []string) {
	n, m := len(mirror), len(sens)
	l := make([][]int, n+1)
	for i := range l {
		l[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if mirror[i] == sens[j] {
				l[i][j] = l[i+1][j+1] + 1
			} else {
				l[i][j] = max(l[i+1][j], l[i][j+1])
			}
		}
	}
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && mirror[i] == sens[j]:
			i, j = i+1, j+1
		case j < m && (i == n || l[i][j+1] >= l[i+1][j]):
			what := "only the sensitivity has it"
			if slices.Contains(mirror, sens[j]) {
				what = "out of the page's order"
			}
			s.bad(where, rel, sens[j], "rows", what)
			j++
		default:
			what := "on the page, missing from the sensitivity"
			if slices.Contains(sens, mirror[i]) {
				what = "out of the page's order"
			}
			if what != "out of the page's order" {
				s.bad(where, rel, mirror[i], "rows", what)
			}
			i++
		}
	}
}

// rowsAsSet compares a page over several products or classes with the
// union of theirs: a row none has, one missing, one drawn more often than
// any of them draws it.
func (s *sn4Sweep) rowsAsSet(where, rel string, each [][]string, sens []string, elsewhere func(row string) bool) {
	most := map[string]int{}
	for _, rows := range each {
		c := map[string]int{}
		for _, r := range rows {
			c[r]++
		}
		for r, k := range c {
			most[r] = max(most[r], k)
		}
	}
	got := map[string]int{}
	for _, r := range sens {
		got[r]++
	}
	for _, r := range slices.Sorted(maps.Keys(got)) {
		switch {
		case most[r] == 0:
			s.bad(where, rel, r, "rows", "only the sensitivity has it")
		case got[r] > most[r]:
			s.bad(where, rel, r, "rows", fmt.Sprintf("drawn %d times, %d on the page", got[r], most[r]))
		}
	}
	for _, r := range slices.Sorted(maps.Keys(most)) {
		if got[r] == 0 && (elsewhere == nil || !elsewhere(r)) {
			s.bad(where, rel, r, "rows", "on the page, missing from the sensitivity")
		}
	}
}

// sn4Skip are routes the walk does not open: the sections a sensitivity
// leaves out (Policies, Reinsurance: SN2b §1.6; a class's Holdings,
// Current balances, Classification: SN3a §1.3).
var sn4Skip = regexp.MustCompile(`^(policies|reinsurance|holdings|balances|classification)(/|$)`)

// sn4TablePage is a field's table page (TB2b: <section>/table:<key>, a
// list by year's on Table, TB3) or a table's own sub-page (Base table, COI
// table): its cells are the table, not rows to compare with the product
// page's; the page is checked by tableCheck.
var sn4TablePage = regexp.MustCompile(`(^|/)table:[^/]+$|/(table|coi_table|guaranteed_coi_table|scale_table|rates_table)$`)

// sn4TableJS reads a table page on a sensitivity: whether it is the base's
// read only (Change it in this sensitivity), how many cells can be typed
// in, its add and remove controls, its fields on Base.
const sn4TableJS = `(() => {
	const main = document.getElementById("main");
	const shown = (x) => !!(x.offsetParent || x.getClientRects().length);
	const txt = (el) => (el ? el.textContent.trim().replace(/\s+/g, " ") : "");
	const change = [...main.querySelectorAll("button, a")].some((b) => shown(b) && /Change it in this sensitivity/.test(txt(b)));
	// A control one can use: shown, not disabled or read only, not inside an
	// inert part of the page, and taking focus (a locked cell takes none).
	const usable = (i) => {
		if (!shown(i) || i.disabled || i.readOnly || i.closest("[inert]")) return false;
		const was = document.activeElement;
		i.focus({ preventScroll: true });
		const took = document.activeElement === i;
		i.blur();
		if (was && was.focus) was.focus({ preventScroll: true });
		return took;
	};
	// (A segmented choice beside the table, a field of the page such as the
	// COI rate basis, is the choice check's: not a cell.)
	const editable = [...main.querySelectorAll("input, textarea, select")].filter((i) => i.type !== "search" && i.type !== "checkbox" && !i.closest("#page-foot, .kmenu, .num, .seg") && !i.classList.contains("kmsearch") && usable(i)).length;
	const add = [...main.querySelectorAll("button, a")].filter((b) => !b.closest("#page-foot") && /^(\+ ?Row|\+ Add.*|×)$/.test(txt(b)) && usable(b)).map(txt);
	const base = main.querySelectorAll(".num[data-source=base], [data-sens-base-table]").length;
	return { change, editable, add: [...new Set(add)], base, sensTable: !!main.querySelector("[data-sens-base-table]"), sensItem: !!main.querySelector(".ktablepage[data-sens-item]") };
})()`

// sn4Table is what sn4TableJS reads.
type sn4Table struct {
	Change    bool
	Editable  int
	Add       []string
	Base      int
	SensTable bool
	SensItem  bool // a named item's table on one product, edited as on the product
}

// tableCheck checks a table page on a sensitivity (P3, P5, P9): the base's
// table is read only with Change it in this sensitivity (its cells, rows
// and axes inert: none takes focus, sn4TableJS); any other (the
// sensitivity's own copy, a list's page) is tinted as the sensitivity's or
// shows the base on Base: typed cells, a + Row or × with nothing on Base and
// no Change it in this sensitivity is the product page's table, unmarked.
// A base table one can type in fails always: it is a write to the base's
// table, never on the exceptions list (P9; TestSN4TableCheckBites). A named
// item's table on one product (SensItem: an expense's rate by policy year)
// is edited as it opens, its shape too, the item the sensitivity's own or
// the base's: a cell typed makes the list the sensitivity's (owner,
// 2026-12-15, walk finding 51).
func (s *sn4Sweep) tableCheck(where, rel string, tb sn4Table) {
	switch {
	case tb.Change && (tb.Editable > 0 || len(tb.Add) > 0):
		// Not through bad: no exception reaches it.
		s.put(s.fail, fmt.Sprintf("%s · (the table): table: the base's table, read only by its Change it in this sensitivity, has %d cells that take focus and %v (P9: a sensitivity writes the base's table)", itemRel(rel), tb.Editable, tb.Add), where)
	case !tb.Change && tb.Base == 0 && !tb.SensItem && (tb.Editable > 0 || len(tb.Add) > 0):
		s.bad(where, rel, "(the table)", "table", fmt.Sprintf("%d cells to type in and %v, nothing on Base and no Change it in this sensitivity (P3, P5)", tb.Editable, tb.Add))
	}
}

// sn4Product is what the one-product pass reads of each product page, by
// line and route, for the every-product pass.
type sn4Product struct {
	mu    sync.Mutex
	rows  map[string]map[string][]string   // rel -> line -> rows
	align map[string]map[string][]alignRow // rel -> line -> value areas
}

// sn4Lifetime is a walk's tab's deadline, and sn4Every how many routes a
// tab walks before a fresh one. A tab left open, and its browser context, lives
// on to its test's end, one more live context on a shared Chrome, and with
// many (the walks beside the rest of the sweep tier)
// Chrome stops making tabs. So a walk keeps one tab long, with a deadline
// long enough for its routes under load, takes a fresh one rarely, and
// closes each when it is done with it (sn4Sweep.tab).
const sn4Lifetime = 25 * time.Minute

const sn4Every = 30

// sn4StartStarter is startStarter with the walk's deadline (sn4Lifetime).
func sn4StartStarter(t *testing.T, model string) *env {
	t.Helper()
	dir := filepath.Dir(filepath.Dir(filepath.Dir(model)))
	runFile := filepath.Join(model, "e2e_run.yaml")
	return startServerWithTimeout(t, needChrome(t), model, userDirs{config: filepath.Join(dir, "config"), home: dir}, nil, func(s *gui.Server) { s.OpenRunFile(runFile) }, sn4Lifetime)
}

// walkSensLine walks one product and its sensitivity sens over it, page by
// page: the product page and the sensitivity's at each route either has.
func walkSensLine(t *testing.T, newE func() *env, line, sens string, sw *sn4Sweep, ops map[string]bool, prod *sn4Product) {
	where := "one:" + line
	prefixP := "#/product/" + line + "/"
	prefixS := "#/sensitivity/" + url.PathEscape(sens) + "/product/" + url.PathEscape(line) + "/"
	w := sw.begin(where)
	e := sw.tab(newE(), where)
	e.open("/product/" + line + "/policies")
	unset := e.sn4Unset(line)
	var rels []string
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map(a => a.getAttribute("href").slice(1).split("?")[0])`, &rels)
	queue := []string{}
	add := func(prefix string, links []string) {
		for _, l := range links {
			r := strings.TrimPrefix("#"+l, prefix)
			if r != "#"+l && r != "" && !sn4Skip.MatchString(r) && !slices.Contains(queue, r) {
				queue = append(queue, r)
			}
		}
	}
	add(prefixP, rels)
	for i := 0; i < len(queue) && i < 120; i++ {
		rel := queue[i]
		w.next(rel, len(queue))
		if i > 0 && i%sn4Every == 0 {
			e.noErrors(where)
			sw.closeTab(e)
			e = sw.tab(newE(), where)
			e.open("/product/" + line + "/policies")
		}
		pr, plinks := e.sn4ReadPage("/product/"+line+"/"+rel, prefixP)
		add(prefixP, plinks)
		r, f, swi, two, breaks := e.sn4ReadSens(strings.TrimPrefix(prefixS, "#")+rel, prefixS, where+" · "+rel)
		add(prefixS, f.Links)
		switch {
		case pr.Missing && r.Missing:
			w.absent = append(w.absent, rel)
			continue
		case r.Missing:
			w.read++
			sw.bad(where, rel, "(the page)", "rows", "the product page has it; the sensitivity has no such page")
			continue
		}
		w.read++
		var tb sn4Table
		if sn4TablePage.MatchString(rel) {
			e.js(sn4TableJS, &tb)
			if tb.SensItem {
				f.Choices = nil // its shape is edited as on the product (tableCheck)
			}
		}
		sw.check(where, rel, r, f, swi, two, breaks, ops, unset, false)
		if sn4TablePage.MatchString(rel) {
			sw.tableCheck(where, rel, tb)
			if strings.Contains(rel, "table:") {
				continue // its cells are the table: no rows to compare
			}
		}
		if pr.Missing {
			sw.bad(where, rel, "(the page)", "rows", "only the sensitivity has the page")
			continue
		}
		sw.rowsInOrder(where, rel, pr.Rows, r.Rows)
		sw.align(where, rel, r.Align, pr.Align)
		if prod != nil {
			prod.mu.Lock()
			if prod.rows[rel] == nil {
				prod.rows[rel] = map[string][]string{}
			}
			prod.rows[rel][line] = pr.Rows
			if prod.align[rel] == nil {
				prod.align[rel] = map[string][]alignRow{}
			}
			prod.align[rel][line] = pr.Align
			prod.mu.Unlock()
		}
	}
	e.noErrors(where)
	sw.closeTab(e)
	w.finish(queue)
	t.Logf("SN4 walk %s: %s: %v", where, w, queue)
}

// walkSensEvery walks the every-product sensitivity sens of a model,
// against the union of its products' pages (prod, from the one-product
// pass).
func walkSensEvery(t *testing.T, newE func() *env, model, sens string, sw *sn4Sweep, ops map[string]bool, prod *sn4Product) {
	where := "every:" + model
	prefixS := "#/sensitivity/" + url.PathEscape(sens) + "/products/"
	w := sw.begin(where)
	e := sw.tab(newE(), where)
	e.open(strings.TrimPrefix(prefixS, "#") + "lapse")
	unset := e.sn4Unset()
	var rels []string
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map(a => a.getAttribute("href").slice(1).split("?")[0])`, &rels)
	queue := []string{}
	add := func(links []string) {
		for _, l := range links {
			r := strings.TrimPrefix("#"+l, prefixS)
			if r != "#"+l && r != "" && !sn4Skip.MatchString(r) && !slices.Contains(queue, r) {
				queue = append(queue, r)
			}
		}
	}
	add(rels)
	for i := 0; i < len(queue) && i < 120; i++ {
		rel := queue[i]
		w.next(rel, len(queue))
		if i > 0 && i%(2*sn4Every) == 0 {
			e.noErrors(where)
			sw.closeTab(e)
			e = sw.tab(newE(), where)
			e.open(strings.TrimPrefix(prefixS, "#") + "lapse")
		}
		r, f, swi, two, breaks := e.sn4ReadSens(strings.TrimPrefix(prefixS, "#")+rel, prefixS, where+" · "+rel)
		if r.Missing {
			w.absent = append(w.absent, rel)
			continue
		}
		w.read++
		add(f.Links)
		var tb sn4Table
		if sn4TablePage.MatchString(rel) {
			e.js(sn4TableJS, &tb)
			if tb.SensItem {
				f.Choices = nil // its shape is edited as on the product (tableCheck)
			}
		}
		sw.check(where, rel, r, f, swi, two, breaks, ops, unset, false)
		if sn4TablePage.MatchString(rel) {
			sw.tableCheck(where, rel, tb)
			if strings.Contains(rel, "table:") {
				continue
			}
		}
		prod.mu.Lock()
		each := slices.Collect(maps.Values(prod.rows[rel]))
		// The value areas of every product page at the route, the same
		// union the rows use.
		var mirror []alignRow
		for _, l := range slices.Sorted(maps.Keys(prod.align[rel])) {
			mirror = append(mirror, prod.align[rel][l]...)
		}
		prod.mu.Unlock()
		if len(each) == 0 {
			sw.bad(where, rel, "(the page)", "rows", "no product page has it")
			continue
		}
		sw.rowsAsSet(where, rel, each, r.Rows, nil)
		sw.align(where, rel, r.Align, mirror)
	}
	// A product's section or sub-page (not a list item's: on every product
	// a list is read only, SN2b §2) the every-product page lacks.
	prod.mu.Lock()
	for rel := range prod.rows {
		if !slices.Contains(queue, rel) && !regexp.MustCompile(`/\d+(/|$)`).MatchString(rel) {
			sw.bad(where, rel, "(the page)", "rows", "a product page has it; the every-product sensitivity has no such page")
		}
	}
	prod.mu.Unlock()
	e.noErrors(where)
	sw.closeTab(e)
	w.finish(queue)
	t.Logf("SN4 walk %s: %s: %v", where, w, queue)
}

// sn4Pages checks the UI02 rule on the sensitivity's page of each name,
// the list and New sensitivity.
func (s *sn4Sweep) sn4Pages(e *env, model string, names ...string) {
	where := "pages:" + model
	for _, r := range append(slices.Collect(func(yield func(string) bool) {
		for _, n := range names {
			if !yield("/sensitivity/" + url.PathEscape(n)) {
				return
			}
		}
	}), "/sensitivities/all", "/sensitivities/new") {
		e.walkRoute(r)
		e.quietPage()
		_, breaks := e.ruleBreaks(where + " · " + r)
		for _, b := range breaks {
			s.bad(where, r, regexp.MustCompile(`^.*? · `+regexp.QuoteMeta(r)+`: `).ReplaceAllString(b, ""), "rule", "the UI02 rule")
		}
	}
	e.noErrors(where)
}

// The liability pass: the fixture lines (walkProjection) and a new product
// of each type, each with a sensitivity on it and one on every product.
func TestSN4WalkProducts(t *testing.T) {
	// Serial at the top: the walk runs, its own cases in parallel, before
	// the parallel tests start, so it never shares the shared Chromes with
	// the other walks (beside them, under load, a Chrome stopped making
	// tabs and the walks ran past their deadlines).
	serial(t)
	t.Run("accounting", sn4AccountingBites)
	sw := newSN4Sweep()
	sw.expect("every:fixtures")
	for _, l := range sn4LineNames(walkProjection) {
		sw.expect("one:" + l)
	}
	for _, typ := range ui02Types {
		sw.expect("one:new_"+typ, "every:new_"+typ)
	}
	t.Run("walk", func(t *testing.T) {
		t.Run("fixtures", func(t *testing.T) {
			first := sw.tab(newEnvWith(t, walkProjection), "fixtures")
			model := filepath.Dir(first.td)
			var lines []string
			first.open("/liabilities/products")
			first.js(`(async () => { const { model } = await import("./model.js"); const m = await model(true); return m.lines.filter((l) => !l.new_sales_of).map((l) => l.name); })()`, &lines)
			reqs := []string{`{name: "sn4_every", all_lines: true}`}
			for _, l := range lines {
				reqs = append(reqs, fmt.Sprintf(`{name: "sn4_%s", lines: [%q]}`, l, l))
			}
			first.sn4Create(reqs...)
			ops := first.sn4Ops()
			sw.sn4Pages(first, "fixtures", "sn4_every", "sn4_"+lines[0])
			sw.closeTab(first) // set up: the walks outlast its lifetime
			prod := &sn4Product{rows: map[string]map[string][]string{}, align: map[string]map[string][]alignRow{}}
			t.Run("one", func(t *testing.T) {
				for _, l := range lines {
					t.Run(l, func(t *testing.T) {
						parallel(t)
						walkSensLine(t, func() *env { return newEnvOnWithTimeout(t, model, sn4Lifetime) }, l, "sn4_"+l, sw, ops, prod)
					})
				}
			})
			t.Run("every", func(t *testing.T) {
				walkSensEvery(t, func() *env { return newEnvOnWithTimeout(t, model, sn4Lifetime) }, "fixtures", "sn4_every", sw, ops, prod)
			})
		})
		for _, typ := range ui02Types {
			t.Run("new_"+typ, func(t *testing.T) {
				name := "new_" + typ
				first := sw.tab(newEnvWith(t, emptyProjection), name)
				first.newProduct(typ, name)
				model := filepath.Dir(first.td)
				first.sn4Create(`{name: "sn4_every", all_lines: true}`, fmt.Sprintf(`{name: "sn4_one", lines: [%q]}`, name))
				ops := first.sn4Ops()
				sw.closeTab(first)
				prod := &sn4Product{rows: map[string]map[string][]string{}, align: map[string]map[string][]alignRow{}}
				newE := func() *env { return newEnvOnWithTimeout(t, model, sn4Lifetime) }
				walkSensLine(t, newE, name, "sn4_one", sw, ops, prod)
				walkSensEvery(t, newE, name, "sn4_every", sw, ops, prod)
			})
		}
	})
	sw.report(t)
}

// sn4Classes are a model's classes by type label (AC4's walkCases'
// types), and its portfolios.
type sn4Classes struct {
	byType     map[string][]string
	portfolios []string
}

// walkSensStress walks a stress of sens over one portfolio (portfolio "":
// every portfolio) against the class pages of each type it covers and the
// portfolio page's sections. A class type's section is compared with the
// union of that type's classes' pages; a row missing from it may be on an
// earlier type's same section (a key once, on the first type's home that
// fits: SN3a §1.2).
//
// extra are routes (after the stress's) walked though no page links them:
// a class table's page, opened from its field as SN3a's test opens it.
func walkSensStress(t *testing.T, newE func() *env, where, sens, portfolio string, sw *sn4Sweep, ops map[string]bool, cl sn4Classes, extra ...string) {
	route := stressRoute(sens, portfolio, "")
	prefixS := "#" + route + "/"
	w := sw.begin(where)
	e := sw.tab(newE(), where)
	e.open(route)
	e.quietPage()
	var rels []string
	e.js(`[...document.querySelectorAll("#rail a[href]")].map(a => a.getAttribute("href").slice(1).split("?")[0])`, &rels)
	queue := []string{}
	add := func(links []string) {
		for _, l := range links {
			r := strings.TrimPrefix("#"+l, prefixS)
			if r != "#"+l && r != "" && !sn4Skip.MatchString(strings.TrimPrefix(regexp.MustCompile(`^class/[^/]+/`).ReplaceAllString(r, ""), "")) && !slices.Contains(queue, r) {
				queue = append(queue, r)
			}
		}
	}
	add(rels)
	for _, x := range extra {
		add([]string{strings.TrimPrefix(prefixS, "#") + x})
	}
	type pending struct {
		rel, typ, sec string
		each          [][]string
		rows          []string
	}
	var later []pending
	bySec := map[string]map[string][]string{} // section -> type -> rows
	mirrors := map[string]sn4Read{}
	mirror := func(e *env, route, prefix string) sn4Read {
		if r, ok := mirrors[route]; ok {
			return r
		}
		r, _ := e.sn4ReadPage(route, prefix)
		mirrors[route] = r
		return r
	}
	for i := 0; i < len(queue) && i < 80; i++ {
		rel := queue[i]
		w.next(rel, len(queue))
		if i > 0 && i%sn4Every == 0 {
			e.noErrors(where)
			sw.closeTab(e)
			e = sw.tab(newE(), where)
			e.open(route)
		}
		r, f, swi, two, breaks := e.sn4ReadSens(strings.TrimPrefix(prefixS, "#")+rel, prefixS, where+" · "+rel)
		if r.Missing {
			w.absent = append(w.absent, rel)
			continue
		}
		w.read++
		add(f.Links)
		sw.check(where, rel, r, f, swi, two, breaks, ops, nil, true)
		if sn4TablePage.MatchString(rel) {
			var tb sn4Table
			e.js(sn4TableJS, &tb)
			sw.tableCheck(where, rel, tb)
			continue // a class table's cells are the table: no rows to compare
		}
		p := pending{rel: rel, rows: r.Rows}
		var align []alignRow
		if m := regexp.MustCompile(`^class/([^/]+)/(.+)$`).FindStringSubmatch(rel); m != nil {
			crumb := strings.Split(f.Crumb, " › ")
			if len(crumb) >= 2 {
				p.typ = crumb[len(crumb)-2]
			}
			p.sec = m[2]
			for _, c := range cl.byType[p.typ] {
				mr := mirror(e, "/asset/"+url.PathEscape(c)+"/"+p.sec, "#/asset/"+url.PathEscape(c)+"/")
				if !mr.Missing {
					p.each = append(p.each, mr.Rows)
					if align == nil {
						align = mr.Align
					}
				}
			}
			if bySec[p.sec] == nil {
				bySec[p.sec] = map[string][]string{}
			}
			bySec[p.sec][p.typ] = r.Rows
		} else {
			for _, pf := range cl.portfolios {
				if portfolio != "" && pf != portfolio {
					continue
				}
				mr := mirror(e, "/portfolio/"+url.PathEscape(pf)+"/"+rel, "#/portfolio/"+url.PathEscape(pf)+"/")
				if !mr.Missing {
					p.each = append(p.each, mr.Rows)
					if align == nil {
						align = mr.Align
					}
				}
			}
		}
		sw.align(where, rel, r.Align, align)
		later = append(later, p)
	}
	for _, p := range later {
		if len(p.each) == 0 {
			sw.bad(where, p.rel, "(the page)", "rows", "no "+map[bool]string{true: "class", false: "portfolio"}[p.typ != ""]+" page has it")
			continue
		}
		sw.rowsAsSet(where, p.rel, p.each, p.rows, func(row string) bool {
			for typ, rows := range bySec[p.sec] {
				if typ != p.typ && slices.Contains(rows, row) {
					return true
				}
			}
			return false
		})
	}
	e.noErrors(where)
	sw.closeTab(e)
	w.finish(queue)
	t.Logf("SN4 walk %s: %s: %v", where, w, queue)
}

// walkSensOwn walks a sensitivity's own pages that mirror no product or
// class page section by section (a strategy variant, a financials
// override): §1's field checks on each, its rows not compared (the
// strategy page and the run's financials are one page each, not these
// sections). Its value areas are compared with the page mirror (the
// strategy page, #/strategy/<name>; the financials' own page,
// #/doc/financials/<file>), field by field where it draws the field and
// else with where most of its fields are; where mirror draws no field to
// compare with, the walk logs that and compares each page with itself.
func walkSensOwn(t *testing.T, newE func() *env, where, route, mirror string, sw *sn4Sweep, ops map[string]bool) {
	prefixS := "#" + route + "/"
	w := sw.begin(where)
	e := sw.tab(newE(), where)
	e.open(route)
	e.quietPage()
	var rels []string
	e.js(`[...document.querySelectorAll("#rail a[href]")].map(a => a.getAttribute("href").slice(1).split("?")[0])`, &rels)
	queue := []string{}
	add := func(links []string) {
		for _, l := range links {
			r := strings.TrimPrefix("#"+l, prefixS)
			if r != "#"+l && r != "" && !sn4Skip.MatchString(r) && !slices.Contains(queue, r) {
				queue = append(queue, r)
			}
		}
	}
	add(rels)
	var ref []alignRow
	if mirror != "" {
		e.walkRoute(mirror)
		e.quietPage()
		e.js(sn4AlignAnyJS, &ref)
	}
	if len(ref) == 0 {
		sw.log(where, fmt.Sprintf("no field on %q to compare the value areas with: each page compared with itself", mirror))
	}
	e.open(route)
	for i := 0; i < len(queue) && i < 60; i++ {
		rel := queue[i]
		w.next(rel, len(queue))
		if i > 0 && i%(2*sn4Every) == 0 {
			e.noErrors(where)
			sw.closeTab(e)
			e = sw.tab(newE(), where)
			e.open(route)
		}
		r, f, swi, two, breaks := e.sn4ReadSens(strings.TrimPrefix(prefixS, "#")+rel, prefixS, where+" · "+rel)
		if r.Missing {
			w.absent = append(w.absent, rel)
			continue
		}
		w.read++
		add(f.Links)
		sw.check(where, rel, r, f, swi, two, breaks, ops, nil, true)
		sw.align(where, rel, r.Align, ref)
	}
	e.noErrors(where)
	sw.closeTab(e)
	w.finish(queue)
	t.Logf("SN4 walk %s: %s: %v", where, w, queue)
}

// The asset pass: on the coverage starter with one class of each type
// besides its own (AC4's walkCases: a Structured class and a class of each
// type made with New asset class), and on the ALM starter, a stress on
// the portfolio and one on every portfolio, a strategy variant and a
// financials override.
func TestSN4WalkStresses(t *testing.T) {
	// Serial at the top: the walk runs, its own cases in parallel, before
	// the parallel tests start, so it never shares the shared Chromes with
	// the other walks (beside them, under load, a Chrome stopped making
	// tabs and the walks ran past their deadlines).
	serial(t)
	sw := newSN4Sweep()
	starters := []string{"assets_coverage", "alm"}
	for _, starter := range starters {
		sw.expect("stress-every:"+starter, "strategy:"+starter, "financials:"+starter)
	}
	t.Run("walk", func(t *testing.T) {
		for _, starter := range starters {
			t.Run(starter, func(t *testing.T) {
				e, model, cl := sn4Starter(t, starter)
				sw.tab(e, starter)
				ports := cl.portfolios
				sw.expect("stress:" + starter + "/" + ports[0])
				// A class table: the ALM bonds' expense read from a table by
				// rating (SN3a's TestSN3aClassTableCopied), its page walked.
				var extra []string
				if starter == "alm" {
					os.WriteFile(filepath.Join(model, "assets", "expense.csv"), []byte("rating,value\nA,0.001\nBBB,0.002\nAA,0.001\nAAA,0.001\nBB,0.003\n"), 0o644)
					class := filepath.Join(model, "assets", "bonds_assumptions.yaml")
					raw, _ := os.ReadFile(class)
					os.WriteFile(class, []byte(strings.Replace(string(raw), "investment_expense: 0.0010", "investment_expense: {from_table: expense.csv}", 1)), 0o644)
					extra = []string{"class/bonds/expenses/table:investment_expense"}
				}
				e.sn4Create(fmt.Sprintf(`{name: "sn4_p", portfolios: [%q]}`, ports[0]), `{name: "sn4_every", all_portfolios: true}`, `{name: "sn4_strategy", strategy_variant: true}`, `{name: "sn4_fin", financials: true}`)
				ops := e.sn4Ops()
				sw.sn4Pages(e, starter, "sn4_p", "sn4_every", "sn4_strategy", "sn4_fin")
				var sf []string
				e.js(`(async () => { const { api } = await import("./api.js"); const { model } = await import("./model.js"); const { sensFile } = await import("./pages/sensitivities.js");
					const m = await model(true); const { run } = await sensFile(m.st); const dir = m.st.run_file.replace(/[\\/][^\\/]*$/, "");
					const f = run.values.financials || ""; return [String(run.values.strategy || ""), f ? (/^([A-Za-z]:)?[\\/]/.test(f) ? f : dir + "/" + f) : ""]; })()`, &sf)
				strat, fin := sf[0], sf[1]
				sw.closeTab(e) // set up: the walks may outlast its lifetime
				newE := func() *env { return sn4StartStarter(t, model) }
				walkSensStress(t, newE, "stress:"+starter+"/"+ports[0], "sn4_p", ports[0], sw, ops, cl, extra...)
				walkSensStress(t, newE, "stress-every:"+starter, "sn4_every", "", sw, ops, cl, extra...)
				walkSensOwn(t, newE, "strategy:"+starter, "/sensitivity/sn4_strategy/strategy", "/strategy/"+url.PathEscape(strat), sw, ops)
				walkSensOwn(t, newE, "financials:"+starter, "/sensitivity/sn4_fin/financials", "/doc/financials/"+url.PathEscape(fin), sw, ops)
			})
		}
	})
	sw.report(t)
}

// The table check bites: a base table opened from a sensitivity is read
// only (its cells inert: tableCheck finds nothing to type in); made
// editable (its inert parts let go), the walk fails on it, whatever the
// exceptions list holds.
func TestSN4TableCheckBites(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "sens", "fda_bites.yaml")
	os.WriteFile(file, []byte("format_version: 2\n\nextends: ../liability_assumptions_fda.yaml\n"), 0o644)
	e.addSens("bites", "fda", file)
	route := sensRoute("bites", "fda", "mortality/table")
	e.open(route)
	e.wait(`!!document.querySelector("[data-sens-base-table]")`)
	e.quietPage()
	read := func() sn4Table {
		var tb sn4Table
		e.js(sn4TableJS, &tb)
		return tb
	}
	sw := newSN4Sweep()
	locked := read()
	if !locked.Change {
		t.Fatalf("the base table has no Change it in this sensitivity: %+v", locked)
	}
	sw.tableCheck("bites", "mortality/table", locked)
	if len(sw.fail) != 0 {
		t.Errorf("a read-only base table fails the check: %v", sw.fail)
	}
	// Its cells made editable: they take focus, and the check fails.
	e.js(`(document.querySelectorAll("#main [inert]").forEach((x) => { x.inert = false; }), true)`, nil)
	open := read()
	if open.Editable == 0 {
		t.Fatalf("the cells let go take no focus: %+v", open)
	}
	sw.tableCheck("bites", "mortality/table", open)
	if len(sw.fail) == 0 {
		t.Errorf("an editable base table passes the check: %+v", open)
	}
	e.noErrors("SN4 table check bites")
}
