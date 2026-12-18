package compile

// Records not valued (VB01_5a step 7): rejected records, records with no
// unit under a grouping step's rule set, and uncovered records (in a
// basis's scope but in no nested plan's), counted at compile time by
// reading each in-scope line's in-force once and running every scope over
// it. Each count is a requirement and a missing node (a hole: a scalar
// marked "not computed: <reason>") that the steps that would value those
// records read, so their results show the hole; the requirement lists the
// hole and its readers. After a run, the rejections each LCF node's result
// reports (RunRequirements) and every node not computed (RunNotComputed).

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// hole is records not valued: its missing node and its requirement.
type hole struct {
	id   string
	req  int    // its entry in Requirements.Inputs; -1 for a run-time hole (noUnitHole), whose requirement is RunRequirements'
	line string // an uncovered-records hole's line: a block's or entity's member reads its own lines' only (memberHoles)
	// leftOut is records a reserve method refuses, left out (UC1a): no
	// node; a reader is listed in its requirement and valued on the other
	// records, never made not computed by it.
	leftOut bool
	plan    *fstep // a left-out hole's chapter: only a read of its result reads it
}

type coverage struct {
	b       *basis
	top     scope
	nested  []*fstep     // the basis's nested plan steps, with their scopes
	flat    bool         // a basis with no nested plan: its own steps value every record of its scope
	methods *methodTable // the basis's rule table, nil for none: uncovered records are told apart by chapter
	// transitions are the records that read the transition chapter for
	// a row whose election their entity has not made, by line and row.
	transitions map[transitionKey]*gap
	order       []transitionKey
}

type transitionKey struct {
	line string
	row  *methodRow
}

func (cv *coverage) transition(line string, row *methodRow, issued time.Time) {
	k := transitionKey{line, row}
	if cv.transitions == nil {
		cv.transitions = map[transitionKey]*gap{}
	}
	g := cv.transitions[k]
	if g == nil {
		g = &gap{min: issued, max: issued}
		cv.transitions[k] = g
		cv.order = append(cv.order, k)
	}
	if issued.Before(g.min) {
		g.min = issued
	}
	if issued.After(g.max) {
		g.max = issued
	}
	g.n++
}

// transitionLines say once, for each line and row, the records valued
// under the transition chapter because their entity has not made the
// row's election (the election's blank, US2b §2.1).
func (cv *coverage) transitionLines() []string {
	var out []string
	for _, k := range cv.order {
		g, d := cv.transitions[k], cv.methods.decl
		out = append(out, fmt.Sprintf("%d records of %s issued %s to %s are valued under %s: the entity has not elected %s (left blank, the transition).",
			g.n, k.line, g.min.Format(yamlx.DateLayout), g.max.Format(yamlx.DateLayout), d.Label(d.Transition), d.Label(k.row.election)))
	}
	return out
}

type grouping struct {
	fs    *fstep
	rules *projection.UnitRules
	views unitViews // the held rule set's views (nil: the rules)
}

type gap struct {
	n        int
	min, max time.Time
}

// addHole records a requirement for records not valued and adds its
// missing node.
func (c *compiler) addHole(in MissingInput, id string) (*hole, error) {
	id = c.prefix + id
	h := &hole{id: id, req: len(c.req.Inputs)}
	in.Nodes = append(in.Nodes, id)
	c.req.Inputs = append(c.req.Inputs, in)
	if _, err := c.g.Add(missingNode(id, in.What)); err != nil {
		return nil, err
	}
	return h, nil
}

// readHoles are the holes' node ids, a reader depends on; reader is
// listed in each hole's requirement (at compile time only).
func (c *compiler) readHoles(hs []*hole, reader string) []string {
	ids := make([]string, 0, len(hs))
	for _, h := range hs {
		if !c.built && h.req >= 0 && !(h.leftOut && slices.Contains(c.req.Inputs[h.req].Nodes, reader)) {
			c.req.Inputs[h.req].Nodes = append(c.req.Inputs[h.req].Nodes, reader)
		}
		if h.leftOut {
			continue // the reader carries the count; it is valued on the other records
		}
		ids = append(ids, h.id)
	}
	return ids
}

// linesHoles are the rejected-record holes of the runs' lines.
func (c *compiler) linesHoles(runs []lcfRun, reader string) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range runs {
		if !seen[r.r.Line] {
			seen[r.r.Line] = true
			out = append(out, c.readHoles(c.rejectHoles[r.r.Line], reader)...)
		}
	}
	return out
}

func (c *compiler) records() error {
	var covs []*coverage
	for _, fs := range c.steps {
		if fs.ns != "" || fs.s.Kind != plan.KindPlan || fs.dropped {
			continue
		}
		var cv *coverage
		for _, x := range covs {
			if x.b == fs.b {
				cv = x
			}
		}
		if cv == nil {
			top, _, _ := parseScope(fs.b.plan.Scope, fs.b.settings)
			top, _ = c.setupScope(fs.b.name, top)
			t, err := c.methods(fs.b)
			if err != nil {
				return err
			}
			cv = &coverage{b: fs.b, top: top, methods: t}
			covs = append(covs, cv)
		}
		cv.nested = append(cv.nested, fs)
	}
	// A basis with no nested plan whose lines' own reserve bases refuse
	// records (UC1a): its steps value every record of its scope but those.
	for _, r := range c.refused {
		if slices.ContainsFunc(covs, func(x *coverage) bool { return x.b == r.b }) {
			continue
		}
		top, _, _ := parseScope(r.b.plan.Scope, r.b.settings)
		top, _ = c.setupScope(r.b.name, top)
		covs = append(covs, &coverage{b: r.b, top: top, flat: true})
	}
	var groups []grouping
	for _, fs := range c.steps {
		if fs.s.Derived != nil && fs.s.Derived.Fn == "group" && fs.missing == "" && !fs.dropped {
			_, path := rulesFile(fs)
			u, err := projection.LoadUnitRules(path)
			if err == nil && len(u.Needs()) == 0 {
				var views unitViews
				if heldRules(u) {
					views = c.unitLineFacts(fs, u) // what the held groups' line parts read (IF6a)
				}
				groups = append(groups, grouping{fs: fs, rules: u, views: views})
			}
		}
	}
	for _, l := range c.model.Lines() {
		if l.Inforce == "" || !c.lineInScope(l) {
			continue
		}
		line := l
		if len(groups) > 0 {
			// A rule's basis part reads the line's basis (US2b).
			line.SecondaryGuarantees, _ = c.model.SecondaryGuarantees(l.Name)
		}
		for _, cv := range covs {
			if cv.methods != nil {
				cv.methods.chapters(line) // read before the records below: a chapter's scope reads them
			}
		}
		gaps := make([]map[string]*gap, len(covs))
		refusedGaps := make([]map[*refusal]*gap, len(covs))
		noUnit := make([]int, len(groups))
		entity, block := "", ""
		if st := c.model.Structure(); st != nil {
			if b := st.BlockOf(l.Name); b != nil {
				entity, block = b.Entity, b.Name
			}
		}
		rejected, err := c.model.Records(l.Name, func(mp *projection.ModelPoint) error {
			for i, cv := range covs {
				if !cv.top.keepsLine(line) || !cv.top.keeps(&line, mp) {
					continue
				}
				covered := cv.flat && c.refusedRecord(cv.b, &line, mp) == nil
				for _, n := range cv.nested {
					if n.scope.keepsLine(line) && n.scope.keeps(&line, mp) {
						covered = true
						break
					}
				}
				method := ""
				if cv.methods != nil {
					ch, row := cv.methods.chapterOf(&line, mp)
					if row != nil {
						cv.transition(line.Name, row, mp.IssueDate)
					}
					method = cv.methods.decl.Label(ch)
				}
				if covered {
					c.counts.valued(cv.b.name, entity, block, method)
					continue
				}
				if r := c.refusedRecord(cv.b, &line, mp); r != nil {
					// Left out of the chapter its reserve method refuses
					// (UC1a): counted, never a gap in the basis.
					if refusedGaps[i] == nil {
						refusedGaps[i] = map[*refusal]*gap{}
					}
					g := refusedGaps[i][r]
					if g == nil {
						g = &gap{}
						refusedGaps[i][r] = g
					}
					g.add(mp.IssueDate)
					reason := r.reason(string(line.Product))
					c.counts.notValued(cv.b.name, entity, block, method, reason, 1)
					c.addEntityLeftOut(cv.b.name, entity, string(line.Product), reason, mp.IssueDate)
					continue
				}
				if !covered {
					ch := ""
					if cv.methods != nil {
						ch = cv.methods.chapter(&line, mp)
					}
					if gaps[i] == nil {
						gaps[i] = map[string]*gap{}
					}
					g := gaps[i][ch]
					if g == nil {
						g = &gap{}
						gaps[i][ch] = g
					}
					if g.n == 0 || mp.IssueDate.Before(g.min) {
						g.min = mp.IssueDate
					}
					if g.n == 0 || mp.IssueDate.After(g.max) {
						g.max = mp.IssueDate
					}
					g.n++
					c.counts.notValued(cv.b.name, entity, block, method, uncoveredReason(cv, ch), 1)
				}
			}
			for i, gr := range groups {
				if gr.fs.scope.keepsLine(line) && gr.fs.scope.keeps(&line, mp) {
					var ye projection.MonthDay
					if gr.rules.Fiscal() {
						var ok bool
						if ye, ok = c.yearEnd(line.Name); !ok {
							continue // no year end: the grouping step is a requirement (rules)
						}
					}
					for _, mb := range gr.views.members(gr.rules, line.Name, mp) {
						if _, _, err := mb.rules.AssignAs(mb.id, mp, &line, c.carried, c.period(), ye, nil); err != nil {
							noUnit[i]++
						}
					}
				}
			}
			return nil
		})
		if err != nil {
			h, herr := c.addHole(MissingInput{Basis: "model", What: fmt.Sprintf("in-force of %s cannot be read: %v", l.Name, err)}, "model/not_valued/"+l.Name+"/unreadable")
			if herr != nil {
				return herr
			}
			c.rejectHoles[l.Name] = append(c.rejectHoles[l.Name], h)
			continue
		}
		reasons := make([]string, 0, len(rejected))
		for r := range rejected {
			reasons = append(reasons, r)
		}
		sort.Strings(reasons)
		for _, cv := range covs {
			if cv.top.keepsLine(line) {
				for _, r := range reasons {
					c.counts.notValued(cv.b.name, entity, block, "", "the in-force reader rejects them ("+r+")", rejected[r])
				}
			}
		}
		for i, cv := range covs {
			if err := c.addLeftOut(cv, line, refusedGaps[i]); err != nil {
				return err
			}
		}
		if b := c.rejectsLeftOut(line); b != nil && len(reasons) > 0 {
			// Left out and counted, the rest of the line valued: said in
			// the close's information, never waited for.
			for i, r := range reasons {
				req := len(c.req.Inputs)
				c.req.Inputs = append(c.req.Inputs, MissingInput{Basis: b.name, Kind: "not_valued", Ref: l.Name, Count: rejected[r], LeftOut: true, What: RejectedLeftOutText(string(l.Product), rejected[r], r)})
				c.rejectHoles[l.Name] = append(c.rejectHoles[l.Name], &hole{id: fmt.Sprintf("%smodel/not_valued/%s/rejected=%d", c.prefix, l.Name, i+1), req: req, line: l.Name, leftOut: true})
			}
			if c.rejectedLeftOut == nil {
				c.rejectedLeftOut = map[string][]string{}
			}
			c.rejectedLeftOut[l.Name] = reasons
			reasons = nil
		}
		for i, r := range reasons {
			h, err := c.addHole(MissingInput{Basis: "model", Count: rejected[r],
				What: fmt.Sprintf("%d records of %s are rejected (%s): not valued", rejected[r], l.Name, r)}, fmt.Sprintf("model/not_valued/%s/rejected=%d", l.Name, i+1))
			if err != nil {
				return err
			}
			c.rejectHoles[l.Name] = append(c.rejectHoles[l.Name], h)
		}
		for i, gr := range groups {
			if n := noUnit[i]; n > 0 {
				h, err := c.addHole(MissingInput{Basis: gr.fs.b.name, Count: n,
					What: fmt.Sprintf("%d records of %s have no %s unit: not valued", n, l.Name, rulesName(gr.fs))}, nodeID(gr.fs, "no_unit="+l.Name))
				if err != nil {
					return err
				}
				c.unitHoles[gr.fs] = append(c.unitHoles[gr.fs], h)
			}
		}
		for i, byChapter := range gaps {
			chs := make([]string, 0, len(byChapter))
			for ch := range byChapter {
				chs = append(chs, ch)
			}
			sort.Strings(chs)
			for _, ch := range chs {
				g, cv := byChapter[ch], covs[i]
				id := cv.b.name + "/not_valued/" + l.Name + "/uncovered"
				if ch != "" {
					id += "/" + ch
				}
				h, err := c.addHole(MissingInput{Basis: cv.b.name, Count: g.n, What: uncoveredText(cv, l.Name, ch, g)}, id)
				if err != nil {
					return err
				}
				h.line = l.Name
				c.coverHoles[cv.b] = append(c.coverHoles[cv.b], h)
			}
		}
	}
	for _, k := range c.leftOutOrder {
		lo := c.leftOut[k]
		c.req.Inputs[lo.req].Count = lo.gap.n
		c.req.Inputs[lo.req].What = refusedText(k.product, k.reason, lo.gap)
	}
	c.req.Records = c.counts.rows
	c.req.EntityNotValued = c.entityNotValued()
	for _, cv := range covs {
		if lines := cv.transitionLines(); len(lines) > 0 && c.prefix == "" {
			if _, err := c.g.Add(rungraph.Node{ID: cv.b.name + "/methods/transitions", Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
				return &Result{Information: lines}, nil
			}}); err != nil {
				return err
			}
		}
	}
	return nil
}

// rejectsLeftOut is the basis with a step reading line that leaves the
// records of line the in-force reader rejects out and values the line's
// other records (IFRS 17: owner, 2026-12-10), nil for none: every other
// basis's readers of those records are not computed (the rejected-records
// hole).
func (c *compiler) rejectsLeftOut(line projection.Line) *basis {
	for _, fs := range c.steps {
		if fs.ns == "" && !fs.dropped && fs.b.plan.Regime == reporting.IFRS17Regime && fs.scope.keepsLine(line) {
			return fs.b
		}
	}
	return nil
}

// RejectedLeftOutText is the close's line for n records of product the
// in-force reader rejects for reason (it names the record), left out of an
// IFRS 17 close: the other records are valued. The product is in its
// words, as refusedText says it.
func RejectedLeftOutText(product string, n int, reason string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s record is left out: its in-force row cannot be read (%s). The other records are valued.", ProductWords(product), reason)
	}
	return fmt.Sprintf("%d %s records are left out: their in-force rows cannot be read (%s). The other records are valued.", n, ProductWords(product), reason)
}

// add counts a record issued on issued.
func (g *gap) add(issued time.Time) {
	if g.n == 0 || issued.Before(g.min) {
		g.min = issued
	}
	if g.n == 0 || issued.After(g.max) {
		g.max = issued
	}
	g.n++
}

// addLeftOut records line's records left out of cv's basis (gaps, by
// refusal): one requirement per basis, product and reserve method, marked
// LeftOut, summed over the lines (its sentence written once every line is
// read), and a hole per line the basis's members of the line's block and
// entity read (memberHoles), which lists them and leaves them computed.
func (c *compiler) addLeftOut(cv *coverage, line projection.Line, gaps map[*refusal]*gap) error {
	rs := make([]*refusal, 0, len(gaps))
	for r := range gaps {
		rs = append(rs, r)
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].key() < rs[j].key() })
	for _, r := range rs {
		g := gaps[r]
		k := leftOutKey{b: cv.b, product: string(line.Product), reason: r.reason(string(line.Product))}
		if c.leftOut == nil {
			c.leftOut = map[leftOutKey]*leftOut{}
		}
		lo := c.leftOut[k]
		if lo == nil {
			lo = &leftOut{req: len(c.req.Inputs)}
			c.leftOut[k] = lo
			c.leftOutOrder = append(c.leftOutOrder, k)
			c.req.Inputs = append(c.req.Inputs, MissingInput{Basis: cv.b.name, Kind: "not_valued", LeftOut: true, Nodes: c.chapterReaders(r)})
		}
		if lo.gap.n == 0 || g.min.Before(lo.gap.min) {
			lo.gap.min = g.min
		}
		if lo.gap.n == 0 || g.max.After(lo.gap.max) {
			lo.gap.max = g.max
		}
		lo.gap.n += g.n
		c.coverHoles[cv.b] = append(c.coverHoles[cv.b], &hole{id: c.prefix + cv.b.name + "/not_valued/" + line.Name + "/left_out/" + r.key(), req: lo.req, line: line.Name, leftOut: true, plan: r.plan})
	}
	return nil
}

// uncoveredReason is the reason uncoveredText gives, alone, for the
// close's counts by block (RecordCount).
func uncoveredReason(cv *coverage, chapter string) string {
	switch {
	case cv.methods == nil:
		return "they are in no nested plan's scope"
	case chapter == "":
		return "no row of the rule table says how they are valued"
	case cv.methods.decl.NotBuilt[chapter] != "":
		return cv.methods.decl.NotBuilt[chapter]
	}
	return "they are valued under " + cv.methods.decl.Label(chapter) + ", which this basis does not value"
}

// uncoveredText is the sentence for records of line in no nested plan's
// scope: with a rule table, by what the table gives them (no row, or a
// chapter this version does not value, with the plan's own line for it).
func uncoveredText(cv *coverage, line, chapter string, g *gap) string {
	issued := fmt.Sprintf("%d records of %s issued %s to %s", g.n, line, g.min.Format(yamlx.DateLayout), g.max.Format(yamlx.DateLayout))
	switch {
	case cv.methods == nil:
		return fmt.Sprintf("%s are in no nested plan's scope (%s): not valued", issued, strings.Join(nestedIDs(cv), ", "))
	case chapter == "":
		return fmt.Sprintf("%s are in no row of the rule table (%s), which says how each product and issue date is valued: not valued", issued, filepath.Base(cv.methods.path))
	case cv.methods.decl.NotBuilt[chapter] != "":
		return fmt.Sprintf("%s are not valued: %s", issued, cv.methods.decl.NotBuilt[chapter])
	}
	return fmt.Sprintf("%s are valued under %s, which this basis does not value: not valued", issued, chapter)
}

// memberHoles are the uncovered-records holes member m reads: a block's,
// those of its lines; an entity's, those of its blocks' lines; any other
// member's, all.
func (c *compiler) memberHoles(hs []*hole, m string) []*hole {
	st := c.model.Structure()
	kind, name, _ := strings.Cut(m, "=")
	if st == nil || (kind != "block" && kind != "entity") {
		return hs
	}
	var out []*hole
	for _, h := range hs {
		b := st.BlockOf(h.line)
		if h.line == "" || b != nil && (kind == "block" && b.Name == name || kind == "entity" && b.Entity == name) {
			out = append(out, h)
		}
	}
	return out
}

func nestedIDs(cv *coverage) []string {
	out := make([]string, 0, len(cv.nested))
	for _, n := range cv.nested {
		out = append(out, n.id)
	}
	return out
}

// lineInScope reports whether some basis's plan keeps the line.
func (c *compiler) lineInScope(l projection.Line) bool {
	for _, fs := range c.steps {
		if fs.ns == "" && !fs.dropped && fs.scope.keepsLine(l) {
			return true
		}
	}
	return false
}

// RunRequirements are the records not valued that a run's LCF nodes
// report (each line result's rejections by reason: no unit value, a bad
// row, a record the projection refuses), per line and reason, with the
// nodes that read them. A count is the largest any node reports (the same
// records in every scenario; a scoped run's are a part of the whole's).
// Then the records a grouping step reading run results gave no unit
// (Result.NoUnit, VB01_12c), per basis, rule set and line, each naming the
// grouping node, its hole and their not-computed readers (noUnitCauses);
// a ladder rung's counts are not the period's.
func RunRequirements(rep *rungraph.Report) []MissingInput {
	type k struct{ line, reason string }
	counts := map[k]int{}
	nodes := map[k][]string{}
	for _, n := range rep.Nodes {
		out, ok := rep.Output(n.ID)
		if !ok {
			continue
		}
		r, ok := out.(*Result)
		if !ok {
			continue
		}
		if r.Line == nil {
			continue
		}
		for reason, cnt := range r.Line.Rejected() {
			if slices.Contains(r.LeftOutRejected, reason) {
				continue // left out and said at compile (rejectsLeftOut)
			}
			key := k{r.Line.Line, reason}
			counts[key] = max(counts[key], cnt)
			nodes[key] = append(nodes[key], n.ID)
		}
	}
	keys := make([]k, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].line != keys[j].line {
			return keys[i].line < keys[j].line
		}
		return keys[i].reason < keys[j].reason
	})
	out := make([]MissingInput, 0, len(keys))
	for _, key := range keys {
		out = append(out, MissingInput{Basis: "model", Count: counts[key], Nodes: nodes[key],
			What: fmt.Sprintf("%d records of %s are rejected (%s): not valued", counts[key], key.line, key.reason)})
	}
	// Records a grouping step reading run results gave no unit (VB01_12c):
	// the period's own counts, each naming its nodes; a rung's count is
	// said by the rung's defects.
	for _, nc := range noUnitCauses(rep) {
		if !nc.rung {
			out = append(out, nc.in)
		}
	}
	return out
}

// WithInputConsequences associates propagated not-computed outputs with their
// existing input cause, using the source node's actual result reason. It never
// infers source identities from user-facing sentences.
func WithInputConsequences(req Requirements, rep *rungraph.Report) Requirements {
	req.Inputs = slices.Clone(req.Inputs)
	for i := range req.Inputs {
		input := &req.Inputs[i]
		sources := map[string][]string{}
		for _, id := range input.Nodes {
			if out, ok := rep.Output(id); ok {
				if r, ok := out.(*Result); ok && r.NotComputed != "" {
					canonical := id
					if n, ok := rep.Node(id); ok {
						canonical = n.ID
					}
					sources[r.NotComputed] = append(sources[r.NotComputed], canonical)
				}
			}
		}
		input.Nodes = slices.Clone(input.Nodes)
		for _, node := range rep.Nodes {
			out, ok := rep.Output(node.ID)
			if !ok {
				continue
			}
			r, ok := out.(*Result)
			if !ok || r.NotComputed == "" {
				continue
			}
			ancestors := sources[r.NotComputed]
			if len(ancestors) == 0 {
				continue
			}
			seen := map[string]bool{}
			var linked func(string) bool
			linked = func(id string) bool {
				if slices.Contains(ancestors, id) {
					return true
				}
				if seen[id] {
					return false
				}
				seen[id] = true
				for _, dep := range rep.Dependencies(id) {
					if linked(dep) {
						return true
					}
				}
				return false
			}
			if linked(node.ID) && !slices.Contains(input.Nodes, node.ID) {
				input.Nodes = append(input.Nodes, node.ID)
			}
		}
	}
	return req
}

// RunNotComputed are the nodes a run left not computed that the compile's
// requirements do not list (a solve whose inputs failed at run time, a
// ratio over zero, a node reading one of those), by reason, so nothing
// escapes the requirements note.
func RunNotComputed(rep *rungraph.Report, req Requirements) []MissingInput {
	req = WithInputConsequences(req, rep)
	listed := map[string]bool{}
	// A no-unit cause lists its hole and readers (RunRequirements); a
	// rung's is said by the rung's defects.
	for _, nc := range noUnitCauses(rep) {
		for _, n := range nc.in.Nodes {
			listed[n] = true
		}
	}
	for _, m := range req.Missing {
		for _, n := range m.Nodes {
			listed[n] = true
		}
	}
	for _, in := range req.Inputs {
		if in.LeftOut {
			continue // its readers are valued: a reader not computed is for another reason
		}
		for _, n := range in.Nodes {
			listed[n] = true
		}
	}
	byReason := map[string][]string{}
	for _, n := range rep.Nodes {
		if listed[n.ID] {
			continue
		}
		out, ok := rep.Output(n.ID)
		if !ok {
			continue
		}
		r, ok := out.(*Result)
		if !ok {
			continue
		}
		// An exclusion test can recover from a missing scenario index.
		// The minimum step records each group that still needs the fund.
		if r.NotComputed != "" && !vm20IndexOmission(r.NotComputed) {
			byReason[r.NotComputed] = append(byReason[r.NotComputed], n.ID)
		}
		for _, why := range r.VM20UnavailableGroups {
			if !slices.Contains(byReason[why], n.ID) {
				byReason[why] = append(byReason[why], n.ID)
			}
		}
	}
	reasons := make([]string, 0, len(byReason))
	for r := range byReason {
		reasons = append(reasons, r)
	}
	sort.Strings(reasons)
	out := make([]MissingInput, 0, len(reasons))
	for _, r := range reasons {
		ids := byReason[r]
		sort.Strings(ids)
		out = append(out, MissingInput{Basis: "run", What: r, Nodes: ids})
	}
	return out
}

// noUnitCause is the records one grouping node reading run results gave no
// unit on one line: the requirement, naming the grouping node, its hole and
// the nodes not computed for want of them; rung is a ladder rung's.
type noUnitCause struct {
	in   MissingInput
	rung bool
}

// noUnitCauses are a run's no-unit causes (Result.NoUnit), sorted. A hole's
// readers are the nodes under the grouping node's prefix whose result is
// not computed with the hole's own reason (collect passes it on as it is),
// and not under a longer prefix (another rung's).
func noUnitCauses(rep *rungraph.Report) []noUnitCause {
	type entry struct {
		nu    NoUnitCount
		group string
	}
	var entries []entry
	reasons := map[string]string{} // node → its not-computed reason
	prefixes := map[string]bool{}
	for _, n := range rep.Nodes {
		out, ok := rep.Output(n.ID)
		if !ok {
			continue
		}
		r, ok := out.(*Result)
		if !ok {
			continue
		}
		if r.NotComputed != "" {
			reasons[n.ID] = r.NotComputed
		}
		for _, nu := range r.NoUnit {
			entries = append(entries, entry{nu, n.ID})
			prefixes[nu.Prefix] = true
		}
	}
	under := func(id, prefix string) bool {
		if !strings.HasPrefix(id, prefix) {
			return false
		}
		for p := range prefixes {
			if len(p) > len(prefix) && strings.HasPrefix(p, prefix) && strings.HasPrefix(id, p) {
				return false
			}
		}
		return true
	}
	out := make([]noUnitCause, 0, len(entries))
	for _, e := range entries {
		nodes := []string{e.group}
		if why, ok := reasons[e.nu.Hole]; ok {
			for id, r := range reasons {
				if r == why && under(id, e.nu.Prefix) {
					nodes = append(nodes, id)
				}
			}
		}
		nodes = dedup(nodes)
		sort.Strings(nodes)
		out = append(out, noUnitCause{rung: e.nu.Prefix != "", in: MissingInput{Basis: e.nu.Basis, Count: e.nu.Count, Nodes: nodes,
			What: e.nu.What() + " (" + strings.Join(nodes, ", ") + ")"}})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].in, out[j].in
		if a.Basis != b.Basis {
			return a.Basis < b.Basis
		}
		return a.What < b.What
	})
	return out
}
