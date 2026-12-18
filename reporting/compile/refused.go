package compile

// Records a valuation's reserve method refuses (UC1a): a line whose product
// a chapter's reserve method has no method for (the method's own refusal,
// runner.Model.ReserveRefusal, read before anything is projected) is left
// out of that chapter: out of every step of the chapter's plan and of the
// basis's steps on the chapter's records, so the chapter values its other
// records exactly as if the line's were not in the file. Its records are
// counted per product, reserve method and reason as records not valued
// (records.go: a hole marked LeftOut, which the steps that would have read
// those records' reserve list and which sign-off does not wait for), said
// once in a product actuary's words in the close's information. A
// projection whose line names the reserve method directly (no valuation) is
// unchanged: a refusal there still stops the line's run.

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// refusal is records a reserve method refuses: a line whose product a
// nested plan step's method refuses (ids nil), or records the method
// refuses one by one (ids). plan is the chapter they are left out of; nil
// for records the line's own reserve basis refuses, which every run of the
// line would project, so they are left out of the whole basis.
type refusal struct {
	b      *basis
	plan   *fstep // the nested plan step (the chapter) left out of; nil: the whole basis
	orig   scope  // the plan step's scope before anything was left out
	line   string
	ids    map[string]bool // the records refused; nil: every record of the line (its product)
	method *fstep          // the formula_reserve step whose method refuses them; nil: the line's own basis
	// own is the line's own basis's words for its method and the feature
	// it refuses ("CARVM", "a market value adjustment"); feature is ""
	// for a product refused whole.
	own, feature, sentence string
	index                  string // VM-20 named index with no usable scenario column
}

const missingLegacyPayoutBasis = "no legacy reserve basis is given for the payout annuity"

// missingLegacyBasis is why a line with no statutory_basis is not valued in
// the legacy chapter (any product but the payout annuities').
const missingLegacyBasis = "no legacy reserve basis is given"

// refusals finds the records a basis's reserve methods refuse and leaves
// them out (leaveOut): for every nested plan step, the lines its reserve
// methods refuse whole and the records they refuse one by one; for every
// basis, the records its lines' own reserve bases refuse. Run once the
// plans are flattened, before the steps are decided, counted or built. It
// projects nothing.
func (c *compiler) refusals() error {
	for _, n := range c.steps {
		if n.s.Kind != plan.KindPlan || n.dropped {
			continue
		}
		c.vm20IndexRefusals(n)
		for _, t := range c.steps {
			if t.b != n.b || !strings.HasPrefix(t.id, n.id+".") || t.dropped || t.s.Derived == nil || t.s.Derived.Fn != "formula_reserve" {
				continue
			}
			if g, _ := t.s.Derived.Args[indexedGuaranteeArg].(string); g != "" {
				continue // the 3.B.5 step's refusals are the same lines' (vm20_npr_held)
			}
			file, err := c.reserveFile(t)
			if err != nil {
				return err
			}
			if file == "" {
				c.legacyPayoutRefusals(n, t)
				continue // otherwise the step itself handles a missing file
			}
			for _, l := range c.model.Lines() {
				if !t.scope.keepsLine(l) || c.refusedLine(n.b, l.Name, n) != nil {
					continue
				}
				if why := c.model.ReserveRefusal(l.Name, file); why != nil {
					c.refused = append(c.refused, &refusal{b: n.b, plan: n, orig: n.scope, line: l.Name, method: t})
					continue
				}
				if err := c.recordRefusals(n.b, n, t, l, file); err != nil {
					return err
				}
			}
		}
	}
	// The lines' own reserve bases, once per line, for every basis that
	// keeps it.
	own := map[string][]*refusal{}
	for _, l := range c.model.Lines() {
		if l.Inforce == "" || !c.lineInScope(l) {
			continue
		}
		var rs []*refusal
		byFeature := map[string]*refusal{}
		err := c.model.RecordRefusals(l.Name, "", func(mp *projection.ModelPoint, method, feature, reason string) error {
			r := byFeature[method+"\x00"+feature]
			if r == nil {
				r = &refusal{line: l.Name, ids: map[string]bool{}, own: method, feature: feature, sentence: reason}
				byFeature[method+"\x00"+feature] = r
				rs = append(rs, r)
			}
			r.ids[mp.ID] = true
			return nil
		})
		if err != nil {
			continue // the line's in-force cannot be read: records() says so
		}
		own[l.Name] = rs
	}
	var bases []*basis
	for _, fs := range c.steps {
		if fs.ns == "" && !slices.Contains(bases, fs.b) {
			bases = append(bases, fs.b)
		}
	}
	for _, b := range bases {
		for _, l := range c.model.Lines() {
			kept := false
			for _, fs := range c.steps {
				kept = kept || fs.b == b && fs.ns == "" && !fs.dropped && fs.scope.keepsLine(l)
			}
			if !kept {
				continue
			}
			for _, r := range own[l.Name] {
				x := *r
				x.b = b
				c.refused = append(c.refused, &x)
			}
		}
	}
	for _, r := range c.refused {
		c.leaveOut(r)
	}
	return c.emptiedLines()
}

// legacyPayoutRefusals leaves a payout line without an effective reserve
// basis out of the legacy chapter. Its cash flows can still be projected
// outside the close, and other records in the close remain valued.
func (c *compiler) legacyPayoutRefusals(n, step *fstep) {
	method, _ := step.s.Derived.Args["method"].(string)
	if n.b.name != "us_stat" || n.scope.chapter != "legacy" || method != FormulaReserveLine {
		return
	}
	for _, l := range c.model.Lines() {
		// The legacy chapter reads a line's statutory_basis, never its
		// reserve_method (PJ1b option (a): that is for its treaties' ceded
		// reserve only): a line with none is left out as a product the
		// chapter has no method for.
		if !step.scope.keepsLine(l) || l.Reserve.StatutoryBasis != "" || c.refusedLine(n.b, l.Name, n) != nil {
			continue
		}
		sentence := missingLegacyBasis
		if projection.ProductUsesLegacyPayoutBasis(l.Product) {
			sentence = missingLegacyPayoutBasis
		}
		c.refused = append(c.refused, &refusal{b: n.b, plan: n, orig: n.scope, line: l.Name, method: step, sentence: sentence})
	}
}

// missingLegacyRefusal reports whether r leaves a line out of the legacy
// chapter for want of a legacy reserve basis (legacyPayoutRefusals).
func missingLegacyRefusal(r *refusal) bool {
	return r.sentence == missingLegacyPayoutBasis || r.sentence == missingLegacyBasis
}

// missingLegacyPayoutNote distinguishes a block or entity with no reserve
// basis and no valued records from a calculated zero. A member with any
// valued records keeps the sum of those values.
func (c *compiler) missingLegacyPayoutNote(fs *fstep, member string) string {
	if fs.b.name != "us_stat" || fs.b.methods == nil || fs.scope.chapter != "" && fs.scope.chapter != "legacy" {
		return ""
	}
	if !slices.ContainsFunc(c.refused, func(r *refusal) bool { return r.b == fs.b && missingLegacyRefusal(r) }) {
		return ""
	}
	level, name, _ := strings.Cut(member, "=")
	if level != "block" && level != "entity" {
		return ""
	}
	missing := ""
	for _, row := range c.counts.rows {
		if row.Basis != fs.b.name || level == "block" && row.Block != name || level == "entity" && row.Entity != name {
			continue
		}
		if fs.scope.chapter == "legacy" && row.Method != fs.b.methods.decl.Label("legacy") {
			continue
		}
		if row.Valued > 0 {
			return ""
		}
		for _, n := range row.NotValued {
			if missing == "" && (n.Reason == missingLegacyPayoutBasis || n.Reason == missingLegacyBasis) {
				missing = n.Reason
			}
		}
	}
	if missing != "" {
		return "Not valued: " + missing + "."
	}
	return ""
}

// emptiedLine is a line every record of which a basis's chapter (plan; nil:
// the whole basis) leaves out one by one: as a line refused whole, a solve
// of the line's block passes over it (leftOutOf).
type emptiedLine struct {
	b    *basis
	plan *fstep
	line string
}

// emptiedLines finds the lines record refusals empty: for each basis, its
// whole (plan nil) and each of its chapters, and each line with records
// left out one by one, every record the whole (or the chapter's scope, as
// it was) keeps is left out, by a refusal of the chapter's or of the line's
// own basis.
func (c *compiler) emptiedLines() error {
	var keys []emptiedLine
	add := func(k emptiedLine) {
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	for _, r := range c.refused {
		if r.ids == nil {
			continue
		}
		add(emptiedLine{r.b, r.plan, r.line})
		if r.plan == nil {
			for _, n := range c.steps {
				if n.b == r.b && n.s.Kind == plan.KindPlan && !n.dropped && n.scope.keepsLine(c.line(r.line)) {
					add(emptiedLine{r.b, n, r.line})
				}
			}
		}
	}
	for _, k := range keys {
		l := c.line(k.line)
		orig := scope{}
		if k.plan != nil {
			orig = k.plan.scope
			for _, r := range c.refused {
				if r.plan == k.plan {
					orig = r.orig
					break
				}
			}
			orig.out = nil
		}
		kept, refused := 0, 0
		if _, err := c.model.Records(k.line, func(mp *projection.ModelPoint) error {
			if k.plan != nil && !orig.keeps(&l, mp) {
				return nil
			}
			kept++
			if c.refusedRecordIn(k.b, k.plan, &l, mp) {
				refused++
			}
			return nil
		}); err != nil {
			continue
		}
		if kept > 0 && refused == kept {
			c.emptied = append(c.emptied, k)
		}
	}
	return nil
}

// refusedRecordIn reports whether record mp of line l is left out of basis
// b's chapter plan (nil: the whole basis) one by one: by the chapter's own
// refusals or the line's own basis's.
func (c *compiler) refusedRecordIn(b *basis, plan *fstep, l *projection.Line, mp *projection.ModelPoint) bool {
	return slices.ContainsFunc(c.refused, func(r *refusal) bool {
		return r.b == b && r.line == l.Name && r.ids != nil && r.ids[mp.ID] && (r.plan == nil || r.plan == plan)
	})
}

// key orders and names a refusal: its chapter step (the line's own basis:
// "own") and the feature it refuses.
func (r *refusal) key() string {
	k := "own"
	if r.plan != nil {
		k = r.plan.id
	}
	if r.index != "" {
		return k + "/index=" + r.index
	}
	return k + "/" + r.feature
}

// recordRefusals adds the records of line l nested plan step n's reserve
// method (step t, its file) refuses one by one, by feature.
func (c *compiler) recordRefusals(b *basis, n, t *fstep, l projection.Line, file string) error {
	byFeature := map[string]*refusal{}
	err := c.model.RecordRefusals(l.Name, file, func(mp *projection.ModelPoint, method, feature, reason string) error {
		if !n.scope.keeps(&l, mp) {
			return nil
		}
		r := byFeature[feature]
		if r == nil {
			r = &refusal{b: b, plan: n, orig: n.scope, line: l.Name, ids: map[string]bool{}, method: t, own: method, feature: feature, sentence: reason}
			byFeature[feature] = r
			c.refused = append(c.refused, r)
		}
		r.ids[mp.ID] = true
		return nil
	})
	if err != nil {
		return nil // the line's in-force cannot be read: records() says so
	}
	return nil
}

// reserveFile is a formula_reserve step's reserve basis override file, as
// formulaReserve reads it; "" for each line's own basis (method: line) or
// a method whose file cannot be had (no interest rate inputs, no work
// folder, not in the package), which the step's own requirement says.
func (c *compiler) reserveFile(fs *fstep) (string, error) {
	method, _ := fs.s.Derived.Args["method"].(string)
	if method == "" || method == FormulaReserveLine {
		return "", nil
	}
	if tmpl := nprTemplate(fs, method); tmpl != "" {
		file, why, err := c.nprBasis(fs, method, tmpl)
		if err != nil || why != "" {
			return "", err
		}
		return file, nil
	}
	file := filepath.Join(fs.p.Dir, "reserves", method+".yaml")
	if _, err := fileHash(file); err != nil {
		return "", nil
	}
	return file, nil
}

// leaveOut takes r's records out of the scope of the steps that would
// value them: for a chapter, the nested plan step, every step nested in it,
// and the basis's steps at the plan step's level on the same chapter (their
// sums of the chapter by block); for the line's own basis, every step of
// the basis. A line refused whole leaves the scope's line selection, which
// is not in its record filter's hash, so the other lines' runs keep their
// keys; records refused one by one leave the scope's records (scope.out),
// whose hash is the line's own run's only (lcfRuns).
func (c *compiler) leaveOut(r *refusal) {
	n := r.plan
	for _, s := range c.steps {
		if s.b != r.b {
			continue
		}
		in := n == nil || s == n || strings.HasPrefix(s.id, n.id+".") ||
			s.ns == n.ns && n.scope.chapter != "" && s.scope.chapter == n.scope.chapter
		if !in || !s.scope.keepsLine(c.line(r.line)) {
			continue
		}
		if missingLegacyRefusal(r) && s.s.Kind == plan.KindSnapshot && s.s.Snapshot.Source == "inforce" {
			continue // the in-force snapshot is present even when its reserve is unavailable
		}
		if r.ids != nil {
			s.scope.out = s.scope.out.with(r.line, r.ids)
			continue
		}
		var keep []string
		for _, l := range c.model.Lines() {
			if l.Name != r.line && s.scope.keepsLine(l) {
				keep = append(keep, l.Name)
			}
		}
		if keep == nil {
			keep = []string{}
		}
		s.scope = s.scope.intersect(scope{lines: keep})
	}
}

// line is the model's line named name.
func (c *compiler) line(name string) projection.Line {
	for _, l := range c.model.Lines() {
		if l.Name == name {
			return l
		}
	}
	return projection.Line{Name: name}
}

// refusedLine is the refusal leaving line out of nested plan step n (any
// of the basis's nested plan steps for n nil), nil when none does.
func (c *compiler) refusedLine(b *basis, line string, n *fstep) *refusal {
	for _, r := range c.refused {
		if r.b == b && r.plan != nil && r.ids == nil && r.line == line && (n == nil || r.plan == n) {
			return r
		}
	}
	return nil
}

// refusedChapter reports whether line is left out of basis b's chapter ch.
func (c *compiler) refusedChapter(b *basis, line, ch string) bool {
	return slices.ContainsFunc(c.refused, func(r *refusal) bool {
		return r.b == b && r.plan != nil && r.ids == nil && r.line == line && r.orig.chapter == ch
	})
}

// leftOutOf reports whether line is left out of the chapter step fs is in
// (fs the nested plan step or a step nested in it).
func (c *compiler) leftOutOf(fs *fstep, line string) bool {
	in := func(plan *fstep) bool { return plan == nil || fs == plan || strings.HasPrefix(fs.id, plan.id+".") }
	return slices.ContainsFunc(c.refused, func(r *refusal) bool {
		return r.b == fs.b && r.plan != nil && r.ids == nil && r.line == line && in(r.plan)
	}) || slices.ContainsFunc(c.emptied, func(e emptiedLine) bool {
		return e.b == fs.b && e.line == line && in(e.plan)
	})
}

// leftOutLines are the lines of block b a solve of step fs is over when
// some of the block's lines are left out of fs's chapter (UC1a): the
// block's other lines, each read by the step (all) with no coupled line
// filtered; nil when none is left out, or when the step reads only part of
// the rest (partialBlock says so).
func (c *compiler) leftOutLines(fs *fstep, b projection.Block, all []lcfRun) []string {
	kept := map[string]bool{}
	for _, lr := range all {
		if lr.coupled && lr.r.Filter != nil {
			return nil
		}
		kept[lr.r.Line] = true
	}
	var lines []string
	out := false
	for _, l := range c.model.Lines() {
		switch {
		case !slices.Contains(b.Lines, l.Name):
		case c.leftOutOf(fs, l.Name):
			out = true
		case kept[l.Name]:
			lines = append(lines, l.Name)
		default:
			return nil
		}
	}
	if !out || len(lines) == 0 {
		return nil
	}
	return lines
}

// refusedRecord is the refusal leaving record mp of line l out of basis
// b's valuation: the record (or its line) refused by the line's own basis,
// or by a nested plan step whose scope, as it was, keeps the record. Nil
// when none does.
func (c *compiler) refusedRecord(b *basis, l *projection.Line, mp *projection.ModelPoint) *refusal {
	for _, r := range c.refused {
		if r.b == b && r.line == l.Name && (r.ids == nil || r.ids[mp.ID]) && (r.plan == nil || r.orig.keeps(l, mp)) {
			return r
		}
	}
	return nil
}

// methodWords are a refusing reserve method in words: its chapter's (or
// plan's) label and the step's label, "VM-20 net premium reserve"; for the
// line's own basis, the method's own words ("CARVM reserve").
func (r *refusal) methodWords() string {
	if r.method == nil {
		return r.own
	}
	label := r.plan.s.Label
	if n := r.plan.s.Nested; n != nil && n.Loaded != nil && n.Loaded.Label != "" {
		label = n.Loaded.Label
	}
	step := r.method.s.Label
	if step == "" {
		step = "reserve"
	}
	step = strings.ToLower(step[:1]) + step[1:]
	if label == "" {
		return step
	}
	return label + " " + step
}

// productWords are each product's name in a product actuary's sentence
// (TestProductWordsCoverProducts: every product has its words).
var productWords = map[string]string{
	projection.ProductPreneed:   "preneed whole life",
	projection.ProductWholeLife: "whole life",
	projection.ProductTerm:      "term life",
	projection.ProductSPIA:      "payout annuity",
	projection.ProductFDA:       "fixed deferred annuity",
	projection.ProductUL:        "universal life",
	projection.ProductFIA:       "fixed indexed annuity",
	projection.ProductEndowment: "endowment",
	projection.ProductISWL:      "interest-sensitive whole life",
	projection.ProductIUL:       "indexed universal life",
}

// ProductWords is a product's name in words, its key when it has none.
func ProductWords(product string) string {
	if w := productWords[product]; w != "" {
		return w
	}
	return product
}

// leftOutKey groups records left out: one sentence per basis, product,
// reserve method and reason (UC1a §2.3).
type leftOutKey struct {
	b       *basis
	product string
	reason  string // refusal.reason
}

// leftOut is one group of records left out: its requirement and its
// issue dates.
type leftOut struct {
	req int // its entry in Requirements.Inputs
	gap gap
}

// reason is why r's records of product are not valued, in words:
// "Actuarigo has no VM-20 net premium reserve for indexed universal life",
// "Actuarigo has no CARVM reserve for fixed deferred annuity with a market
// value adjustment". No key, file or section of the repository.
func (r *refusal) reason(product string) string {
	if r.sentence != "" {
		return r.sentence
	}
	if r.index != "" {
		return noVM20IndexColumn + r.index
	}
	out := fmt.Sprintf("Actuarigo has no %s for %s", r.methodWords(), ProductWords(product))
	if r.feature != "" {
		out += " with " + r.feature
	}
	return out
}

// refusedText is the sentence for the records g counts left out for
// reason: "412 indexed universal life records issued 2020-01-01 to
// 2023-06-01 are not valued: <reason>." (one date when all are issued on
// it; "1 ... record issued ... is not valued" for one).
func refusedText(product, reason string, g gap) string {
	action := "valued"
	if strings.HasPrefix(reason, noVM20IndexColumn) {
		action = "valued under VM-20"
	}
	issued := g.min.Format(yamlx.DateLayout)
	if !g.max.Equal(g.min) {
		issued += " to " + g.max.Format(yamlx.DateLayout)
	}
	if g.n == 1 {
		return fmt.Sprintf("1 %s record issued %s is not %s: %s.", ProductWords(product), issued, action, reason)
	}
	return fmt.Sprintf("%d %s records issued %s are not %s: %s.", g.n, ProductWords(product), issued, action, reason)
}

// RecordCount is, for a basis, a block and a reserve method (a rule
// table's chapter, in its label; "" for a basis with none), the records
// valued and those not valued by reason (UC1a §3): what the close covered,
// for the pages to show as they are. Not a requirement.
type RecordCount struct {
	Block     string           `yaml:"block,omitempty" json:"block,omitempty"`
	Entity    string           `yaml:"entity,omitempty" json:"entity,omitempty"`
	Method    string           `yaml:"method,omitempty" json:"method,omitempty"`
	Basis     string           `yaml:"basis" json:"basis"`
	Valued    int              `yaml:"valued" json:"valued" blank:"0" blankclass:"feature"`
	NotValued []NotValuedCount `yaml:"not_valued,omitempty" json:"not_valued,omitempty"`
}

// NotValuedCount is Count records not valued for Reason.
type NotValuedCount struct {
	Count  int    `yaml:"count" json:"count" blank:"0" blankclass:"feature"`
	Reason string `yaml:"reason" json:"reason"`
}

// recordCounts tallies RecordCount rows in the order first met.
type recordCounts struct {
	rows []RecordCount
	at   map[[4]string]int // a row's index by basis, entity, block and method
}

func (rc *recordCounts) row(basis, entity, block, method string) *RecordCount {
	k := [4]string{basis, entity, block, method}
	if i, ok := rc.at[k]; ok {
		return &rc.rows[i]
	}
	if rc.at == nil {
		rc.at = map[[4]string]int{}
	}
	rc.at[k] = len(rc.rows)
	rc.rows = append(rc.rows, RecordCount{Basis: basis, Entity: entity, Block: block, Method: method})
	return &rc.rows[len(rc.rows)-1]
}

func (rc *recordCounts) valued(basis, entity, block, method string) {
	rc.row(basis, entity, block, method).Valued++
}

func (rc *recordCounts) notValued(basis, entity, block, method, reason string, n int) {
	r := rc.row(basis, entity, block, method)
	i := slices.IndexFunc(r.NotValued, func(x NotValuedCount) bool { return x.Reason == reason })
	if i < 0 {
		r.NotValued = append(r.NotValued, NotValuedCount{Reason: reason})
		i = len(r.NotValued) - 1
	}
	r.NotValued[i].Count += n
}

// leftOutNote is, for member m (a block or an entity) of compose step fs,
// the note saying records of m in fs's scope are left out of the reserve
// that refuses them (UC1a), listing id as a reader of their counts; ""
// when none is. A member reading no member's result has the note and a
// value of zero (composeNode); any other is valued on the rest.
func (c *compiler) leftOutNote(fs *fstep, m, id string) string {
	if !strings.HasPrefix(m, "block=") && !strings.HasPrefix(m, "entity=") {
		return ""
	}
	var hs []*hole
	var whats []string
	for _, h := range c.memberHoles(c.coverHoles[fs.b], m) {
		if h.leftOut && fs.scope.keepsLine(c.line(h.line)) {
			hs = append(hs, h)
			if w := c.req.Inputs[h.req].What; !slices.Contains(whats, w) {
				whats = append(whats, w)
			}
		}
	}
	if len(hs) == 0 {
		return ""
	}
	c.readHoles(hs, id)
	return LeftOutNotePrefix + strings.Join(whats, " ")
}

// LeftOutNotePrefix heads the note of a sum whose member's records are all
// left out of the reserve that refuses them (UC1a): its value is zero.
const LeftOutNotePrefix = "None of its records is valued: "

// ValuedWithoutNotePrefix heads the note of a sum valued on its members'
// records less those left out of the reserve that refuses them (UC1a).
const ValuedWithoutNotePrefix = "Valued without the records left out: "

// chapterReaders are the chapter's steps over all its records that read
// the refusing method's reserve (the VM-20 minimum reserve, the
// allocation): they run on the records valued and carry the count (UC1a
// §2.5). A step per unit or member is listed by its readers above it.
func (c *compiler) chapterReaders(r *refusal) []string {
	if r.plan == nil || r.method == nil {
		return nil
	}
	local := strings.TrimPrefix(r.method.id, r.plan.id+".")
	var out []string
	for _, t := range c.steps {
		if t.b != r.plan.b || t.dropped || t.s.Per != "" || !strings.HasPrefix(t.id, r.plan.id+".") {
			continue
		}
		if t == r.method || slices.ContainsFunc(t.s.Of, func(ref string) bool { x, _, _ := strings.Cut(ref, "."); return x == local }) {
			out = append(out, nodeID(t, ""))
		}
	}
	return out
}
