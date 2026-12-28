package gui

// A valuation's Results drawn as its statement's tables (UP3, D6, P3):
// for a basis whose close writes a reserve per block and per entity in
// chapters, and a chapter of exclusion test groups (US statutory), the
// reserve by block after reinsurance with the credit and the reserve
// before reinsurance beneath each entity's total; each group's reserves,
// the one that sets the group's reserve marked; each group's exclusion
// tests; which investment strategy gave the larger reserve; and the
// page's one note. Every figure is read from the current close's own
// files (its saved readback, result nodes and reserves by policy); nothing
// here is calculated but the sums the engine writes no node for (an
// entity's total of a per-block step, the groups' totals) and the credit
// for reinsurance where the engine writes none (before less after). A
// value not calculated is a dash, or, in a group's cell, its reason in a
// few words from the close's own result for that step. What a basis
// shows is declared once, in its valuationResultsDecl's statement.

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// resultsStatementDecl is a basis's Results as its statement's tables.
type resultsStatementDecl struct {
	// The reserve by block: its heading and the label column's, its
	// columns (each a step per block and the entity's after, before and
	// credit), the two quiet lines' labels.
	heading, blockWord   string
	columns              []resultsColumnDecl
	creditWord, preWord  string
	groups               resultsGroupsDecl
	tests                resultsTestsDecl
	alternative          resultsAlternativeDecl
	reasons              []resultsReason
	notes                []resultsInfoNote
	notCalculated, never string
}

// resultsColumnDecl is one column of the reserve by block: its heading,
// the step per block whose value is a block's line, and the entity's
// after reinsurance, before it and the credit.
type resultsColumnDecl struct {
	label                 string
	block                 string
	after, before, credit resultsSource
}

// resultsSource is where an entity's figure is read: a step per block
// summed over the entity's blocks (sum), an entity's scalar of a node
// (node, scalar: the node "<regime>/<node>/entity=<e>" or "<regime>/<node>",
// its scalar of that name owned by the entity), or the column's before
// less its after (diff: the engine writes no credit of its own).
type resultsSource struct {
	sum          string
	node, scalar string
	diff         bool
}

// resultsGroupsDecl is a chapter's exclusion test groups: the steps per
// group whose results are its reserves (the chapter's step ids, its
// nodes "<regime>/<step>/unit=<group>"), the one step over every group
// whose scalars owned by each group are its reserve, the close's reserves
// by policy (the net premium reserve the reserve is set from and the
// excess over it, by group), the columns' words and the line beneath.
type resultsGroupsDecl struct {
	heading, groupWord      string
	npr, dr, sr, reserve    string
	file                    string
	fileGroup, fileBlock    string
	fileCategory            string
	fileNPR, fileExcess     string
	nprWord, drWord, srWord string
	reserveWord, line       string
	// The line's last sentence, on the shaded cell; with a group of more
	// than one reserving category, the two sentences in its place.
	shaded, byCategory string
	// The entity's figure the groups add to: none, no total of them.
	total resultsSource
	// What a reserve not needed says: by the test that let it off.
	passed string
}

// resultsTestsDecl is the exclusion tests' table: its steps per group and
// the scalar names used for the ratio and older closes' pass results.
type resultsTestsDecl struct {
	heading, ratioWord, resultWord, detWord string
	set, setRatio, setPass, det, detPass    string
}

// resultsAlternativeDecl is the line on the investment strategies: each
// reserve's step under the company's strategy and the alternative's, by
// the reserve's words.
type resultsAlternativeDecl struct {
	heading      string
	pairs        [][3]string // step, the alternative's step, the reserve's words
	company, alt string
}

// resultsReason is a cause the close gives for a value it could not
// calculate: matched in a step's not-computed reason and in the close's
// requirements, the cell's few words and the input it is entered at (the
// placement table's row: the note's words and link); a match's first
// group fills a "$1" in the input.
type resultsReason struct {
	match *regexp.Regexp
	cell  string
	input string
	blank string // what a blank means, when not the row's own
}

// resultsInfoNote is a line of the close's information the note says: the
// sentence matched, its words (the match's first group, else the whole
// line) and the input it is entered at.
type resultsInfoNote struct {
	match *regexp.Regexp
	input string
}

// The words of US statutory's Results (UP_overview's placement table and
// UP3 §2), declared once.
var usStatStatement = &resultsStatementDecl{
	heading: "Statutory reserve, after reinsurance", blockWord: "Block",
	columns: []resultsColumnDecl{
		{label: "Legacy formula reserves", block: "legacy_reserve",
			after: resultsSource{sum: "legacy_reserve"}, before: resultsSource{sum: "legacy_reserve_pre"}, credit: resultsSource{sum: "legacy_credit"}},
		{label: "VM-20", block: "vm20_reserve",
			after:  resultsSource{node: "vm20.allocation", scalar: "vm20_reserve_entity"},
			before: resultsSource{node: "vm20.allocation", scalar: "vm20_reserve_pre"}, credit: resultsSource{node: "vm20.allocation", scalar: "vm20_credit"}},
		{label: "Statutory reserve", block: "reserve",
			after:  resultsSource{node: "reserve_entity", scalar: "reserve_entity"},
			before: resultsSource{node: "reserve_pre_entity", scalar: "reserve_pre_entity"}, credit: resultsSource{diff: true}},
	},
	creditWord: "Credit for reinsurance", preWord: "Before reinsurance",
	groups: resultsGroupsDecl{heading: "VM-20 by group", groupWord: "Group",
		npr: "vm20.npr", dr: "vm20.dr_max", sr: "vm20.sr_max", reserve: "vm20.minimum",
		total: resultsSource{node: "vm20.allocation", scalar: "vm20_reserve_entity"},
		file:  compile.VM20ReservesFile, fileGroup: "group", fileBlock: "block", fileCategory: "category", fileNPR: "minimum_npr", fileExcess: "allocated_excess",
		nprWord: "Net premium reserve", drWord: "Deterministic reserve", srWord: "Stochastic reserve", reserveWord: "VM-20 reserve",
		// The engine's minimum reserve (VM-20 2.A, compile's vm20Group):
		// the net premium reserve plus the excess over it of the
		// deterministic or stochastic reserve (the greater), the due and
		// deferred premium asset added to it and the group's amounts taken
		// in; the shaded cell is the net premium reserve when there is no
		// excess, else the greater of the other two.
		line:       "A group's VM-20 reserve is the greatest of the three, the deterministic and stochastic reserves taken with the due and deferred premium asset added and the group's amounts.",
		byCategory: "A group of more than one reserving category is tested category by category and its reserve is their sum, so it can differ from the greatest of the figures shown and none is shaded. For the other groups, the shaded one sets it.",
		shaded:     "The shaded one sets it.",
		passed:     "Passed the test"},
	tests: resultsTestsDecl{heading: "Exclusion tests", ratioWord: "Stochastic exclusion ratio", resultWord: "Result", detWord: "Deterministic exclusion test",
		set: "vm20.set_ok", setRatio: "vm20.set_ok", setPass: "vm20.set_ok.pass", det: "vm20.det_ok", detPass: "vm20.det_ok.pass"},
	alternative: resultsAlternativeDecl{heading: "Alternative investment strategy",
		pairs:   [][3]string{{"vm20.dr", "vm20.dr_alt", "deterministic reserve"}, {"vm20.sr", "vm20.sr_alt", "stochastic reserve"}},
		company: "the company's strategy", alt: "the alternative"},
	reasons: []resultsReason{
		{match: regexp.MustCompile(`\bMoody's averages\b`), cell: "No Moody's series", input: vinBlock + ":us_stat.vm20.npr_rates.series"},
		{match: regexp.MustCompile(`\bseed year its valuation interest rates\b`), cell: "No Moody's series", input: vinBlock + ":us_stat.vm20.npr_rates.seed",
			blank: "the net premium reserve is not calculated"},
		{match: regexp.MustCompile(`\bscenario set (?:market\.)?([a-z0-9_]+)(?: is not built|: no market snapshot is named)\b`), cell: "No scenario file", input: vinMarket + ":shock_sets.$1"},
	},
	notes: []resultsInfoNote{
		{match: regexp.MustCompile("^" + regexp.QuoteMeta(compile.VM20OptionFloorNote) + "$"), input: vinCloseOption + ":" + vm20RiskFreeKey},
		{match: regexp.MustCompile(`^The sensitivity ".+" is no longer in the model\.$`), input: vinBlock + ":us_stat.vm20.prudent_estimate"},
		{match: regexp.MustCompile(`(no file is given for NAIC Table A\b.*)$`), input: vinCloseTable + ":replace.defaults.baseline_table"},
		{match: regexp.MustCompile(`(no file is given for NAIC Tables F and G\b.*)$`), input: vinCloseTable + ":replace.defaults.current_spread_table"},
		{match: regexp.MustCompile(`(no file is given for NAIC Tables H and I\b.*)$`), input: vinCloseTable + ":replace.defaults.long_term_spread_table"},
		// An index the valuation's index scenario set does not have.
		{match: compile.IndexMissingLine, input: vinClose + ":" + reporting.IndexScenariosKey},
	},
	notCalculated: "Not calculated", never: "Test not run",
}

// gateWaits is a step's reason when its gate read a test not computed:
// the steps it waits for.
var gateWaits = regexp.MustCompile(`: ([a-z0-9_.]+(?:, [a-z0-9_.]+)*) is not computed, so the step is not run`)

// notNeededNote is the note a step not needed carries.
const notNeededNote = "not needed: "

// resultsBlankWords is a reason's line in the note: the input's label and
// what its blank leaves (the frame's form, reqBlankWords).
const resultsBlankWords = "%s is blank, so %s."

// statementReader reads one close's files for its statement's tables.
type statementReader struct {
	s      *Server
	vc     *valuationCtx
	decl   *resultsStatementDecl
	nodes  map[string]period.NodeReadback
	close  *period.CloseResults
	vm20   map[string]period.VM20GroupResult
	byPol  map[string]*groupPolicies
	hasPol bool
}

// groupPolicies are a group's reserves by policy summed: the net premium
// reserve the reserve is set from and the excess over it, the blocks its
// records are in.
type groupPolicies struct {
	npr, excess float64
	blocks      []string
	categories  []string
}

// readCloseResults reads the saved reporting readback through the GUI's file
// store. Older closes have only their original node and requirement files.
func (s *Server) readCloseResults(dir string) (*period.CloseResults, error) {
	raw, err := s.files().Read(filepath.Join(dir, period.CloseResultsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return period.DecodeCloseResults(raw)
}

// statementOf fills out with the statement's tables for the close at dir.
func (s *Server) statementOf(out *valuationResults, vc *valuationCtx, d *resultsStatementDecl, dir string, view *period.Inspection, nodes []period.NodeReadback, entries []period.RequirementEntry) error {
	r := &statementReader{s: s, vc: vc, decl: d, nodes: map[string]period.NodeReadback{}}
	for _, n := range nodes {
		r.nodes[n.ID] = n
	}
	results, err := s.readCloseResults(dir)
	if err != nil {
		return err
	}
	r.close = results
	if results != nil {
		r.vm20 = map[string]period.VM20GroupResult{}
		for _, g := range results.VM20Groups {
			if g.Basis == vc.regime {
				r.vm20[g.Group] = g
			}
		}
	}
	if err := r.readPolicies(filepath.Join(dir, d.groups.file)); err != nil {
		return err
	}
	out.Heading = ""
	entities, blocksOf, labels := r.members(view)
	several := len(entities) > 1
	groups := r.groupsOf(view)
	for _, e := range entities {
		suffix := ""
		if several {
			suffix = " · " + labels[e]
		}
		out.Tables = append(out.Tables, r.reserveTable(e, labels[e], blocksOf[e], suffix))
	}
	for _, e := range entities {
		suffix := ""
		if several {
			suffix = " · " + labels[e]
		}
		if gs := groupsIn(groups, blocksOf[e]); len(gs) > 0 {
			out.Tables = append(out.Tables, r.groupsTable(e, labels[e], gs, suffix), r.testsTable(e, gs, suffix))
		}
	}
	if line := r.alternativeLine(groups); line != "" {
		out.Alternative, out.AlternativeHeading = line, d.alternative.heading
	}
	out.Missing = r.notes(entries)
	return nil
}

// readPolicies reads the close's reserves by policy, summed by group; none
// when the close wrote none (its reserve not calculated).
func (r *statementReader) readPolicies(path string) error {
	f, err := r.s.files().Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	cr := yamlx.NewCSVReader(f)
	cr.Comment = '#'
	rows, err := cr.ReadAll()
	if err != nil || len(rows) == 0 {
		return err
	}
	g := r.decl.groups
	col := func(name string) int { return slices.Index(rows[0], name) }
	ig, ib, in, ie, ic := col(g.fileGroup), col(g.fileBlock), col(g.fileNPR), col(g.fileExcess), col(g.fileCategory)
	if ig < 0 || ib < 0 || ie < 0 || (r.close == nil && in < 0) {
		return nil
	}
	r.byPol, r.hasPol = map[string]*groupPolicies{}, true
	for _, row := range rows[1:] {
		ex, err := yamlx.ParseFinite(row[ie])
		if err != nil {
			return fmt.Errorf("%s: a value is not a %s", g.file, yamlx.Number(err))
		}
		p := r.byPol[row[ig]]
		if p == nil {
			p = &groupPolicies{}
			r.byPol[row[ig]] = p
		}
		if r.close == nil {
			npr, err := yamlx.ParseFinite(row[in])
			if err != nil {
				return fmt.Errorf("%s: a value is not a %s", g.file, yamlx.Number(err))
			}
			p.npr += npr
		}
		p.excess += ex
		if !slices.Contains(p.blocks, row[ib]) {
			p.blocks = append(p.blocks, row[ib])
		}
		if ic >= 0 && !slices.Contains(p.categories, row[ic]) {
			p.categories = append(p.categories, row[ic])
		}
	}
	return nil
}

// members are the close's entities in its scope, each one's blocks in the
// structure's order and each entity's label.
func (r *statementReader) members(view *period.Inspection) ([]string, map[string][]string, map[string]string) {
	var scope compile.ScopeMembers
	if view.Scopes != nil {
		scope = view.Scopes[r.vc.regime]
	}
	labels, blocksOf := map[string]string{}, map[string][]string{}
	var entities []string
	if view.Structure == nil {
		return nil, blocksOf, labels
	}
	inScope := func(list []string, x string) bool { return scope.All || len(list) == 0 || slices.Contains(list, x) }
	for _, e := range view.Structure.Entities {
		labels[e.Name] = e.Label
		if e.Label == "" {
			labels[e.Name] = e.Name
		}
	}
	for _, b := range view.Structure.Blocks {
		if !inScope(scope.Blocks, b.Name) || !inScope(scope.Entities, b.Entity) {
			continue
		}
		if !slices.Contains(entities, b.Entity) {
			entities = append(entities, b.Entity)
		}
		blocksOf[b.Entity] = append(blocksOf[b.Entity], b.Name)
	}
	return entities, blocksOf, labels
}

// node is the close's node id of the basis's step for member ("" none).
func (r *statementReader) node(step, member string) (period.NodeReadback, bool) {
	id := r.vc.regime + "/" + step
	if member != "" {
		id += "/" + member
	}
	n, ok := r.nodes[id]
	return n, ok
}

// value is a node's scalar of that name owned by owner ("" any), nil when
// not calculated or not there; reason the node's not-computed reason.
func (r *statementReader) value(step, member, scalar, owner string) (v *float64, there bool) {
	n, ok := r.node(step, member)
	if !ok {
		return nil, false
	}
	if n.NotComputed != "" {
		return nil, true
	}
	for _, s := range n.Scalars {
		if s.Name == scalar && (owner == "" || s.Owner == owner) {
			x := s.Value
			return &x, true
		}
	}
	return nil, true
}

// blockValue is a step per block's value for block b.
func (r *statementReader) blockValue(step, b string) (*float64, bool) {
	return r.value(step, "block="+b, step, "")
}

// entityValue is an entity's figure from its source (before and after
// the column's own, for a credit read as their difference).
func (r *statementReader) entityValue(src resultsSource, e string, blocks []string, before, after *float64) *float64 {
	switch {
	case src.diff:
		if before == nil || after == nil {
			return nil
		}
		x := *before - *after
		return &x
	case src.sum != "":
		total, any := 0.0, false
		for _, b := range blocks {
			v, there := r.blockValue(src.sum, b)
			if !there {
				continue
			}
			if v == nil {
				return nil // a block's not calculated: no total
			}
			total, any = total+*v, true
		}
		if !any {
			return nil
		}
		return &total
	case src.node != "":
		if v, there := r.value(src.node, "entity="+e, src.scalar, e); there {
			return v
		}
		v, _ := r.value(src.node, "", src.scalar, e)
		return v
	}
	return nil
}

// reserveTable is an entity's reserve by block after reinsurance: a line
// per block, the entity's total, and beneath it the credit for
// reinsurance and the reserve before reinsurance.
func (r *statementReader) reserveTable(e, label string, blocks []string, suffix string) resultsTable {
	d := r.decl
	t := resultsTable{ID: "reserve", Entity: e, Heading: d.heading + suffix, Columns: []string{d.blockWord}, Numeric: []bool{false}}
	for _, c := range d.columns {
		t.Columns, t.Numeric = append(t.Columns, c.label), append(t.Numeric, true)
	}
	for _, b := range blocks {
		line := resultsLine{Kind: "block", Name: b, Label: b}
		for _, c := range d.columns {
			v, _ := r.blockValue(c.block, b)
			line.Cells = append(line.Cells, resultsAmount(v))
		}
		t.Lines = append(t.Lines, line)
	}
	total := resultsLine{Kind: "total", Name: e, Label: label}
	credit := resultsLine{Kind: "quiet", Name: "credit", Label: d.creditWord}
	pre := resultsLine{Kind: "quiet", Name: "before", Label: d.preWord}
	for _, c := range d.columns {
		after := r.entityValue(c.after, e, blocks, nil, nil)
		before := r.entityValue(c.before, e, blocks, nil, nil)
		total.Cells = append(total.Cells, resultsAmount(after))
		credit.Cells = append(credit.Cells, resultsAmount(r.entityValue(c.credit, e, blocks, before, after)))
		pre.Cells = append(pre.Cells, resultsAmount(before))
	}
	t.Lines = append(t.Lines, total, credit, pre)
	return t
}

// resultsGroup is one exclusion test group of the close: its name, its
// words, its blocks.
type resultsGroup struct {
	name, label string
	blocks      []string
}

// groupsOf are the close's exclusion test groups (the units its steps per
// group ran on, its reserve's owners), in the structure's block order:
// each blank group "<block>/<category>" said "<block> · <Category>", a
// group the valuation names by its name.
func (r *statementReader) groupsOf(view *period.Inspection) []resultsGroup {
	g := r.decl.groups
	var names []string
	add := func(n string) {
		if n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	if n, ok := r.node(g.reserve, ""); ok {
		for _, s := range n.Scalars {
			add(s.Owner)
		}
	}
	for _, step := range []string{g.npr, r.decl.tests.set, r.decl.tests.det, g.dr, g.sr} {
		prefix := r.vc.regime + "/" + step + "/unit="
		for id := range r.nodes {
			if u, ok := strings.CutPrefix(id, prefix); ok && !strings.Contains(u, "/block=") && !strings.HasSuffix(u, "/gate") {
				add(u)
			}
		}
	}
	var blocks []string
	if view.Structure != nil {
		for _, b := range view.Structure.Blocks {
			blocks = append(blocks, b.Name)
		}
	}
	cats := compile.CategoryWords(r.vc.plan)
	var named map[string][]string
	out := make([]resultsGroup, 0, len(names))
	for _, n := range names {
		grp := resultsGroup{name: n, label: n}
		for _, b := range blocks {
			if c, ok := strings.CutPrefix(n, b+"/"); ok && !strings.Contains(c, "/") {
				w, known := cats[c]
				if !known {
					w = strings.ReplaceAll(c, "_", " ")
				}
				grp.label, grp.blocks = b+" · "+sentenceStart(w), []string{b}
			}
		}
		if len(grp.blocks) == 0 {
			if p := r.byPol[n]; p != nil {
				grp.blocks = p.blocks
			} else {
				if named == nil {
					named = map[string][]string{}
					if gs, err := compile.GroupsOf(r.vc.setup, view.Structure, "vm20", "exclusion_groups"); err == nil {
						for _, x := range gs {
							named[x.Name] = x.Blocks
						}
					}
				}
				grp.blocks = named[n]
			}
		}
		out = append(out, grp)
	}
	at := func(gr resultsGroup) int {
		best := len(blocks)
		for _, b := range gr.blocks {
			if i := slices.Index(blocks, b); i >= 0 && i < best {
				best = i
			}
		}
		return best
	}
	slices.SortStableFunc(out, func(a, b resultsGroup) int {
		if d := at(a) - at(b); d != 0 {
			return d
		}
		return strings.Compare(a.name, b.name)
	})
	return out
}

// groupsIn are the groups over an entity's blocks.
func groupsIn(groups []resultsGroup, blocks []string) []resultsGroup {
	var out []resultsGroup
	for _, g := range groups {
		if slices.ContainsFunc(g.blocks, func(b string) bool { return slices.Contains(blocks, b) }) {
			out = append(out, g)
		}
	}
	return out
}

// unitValue is a step per group's value for group g (its scalars' sum,
// one per block solved) and the step's reason when it has none.
func (r *statementReader) unitValue(step, g string) (*float64, string) {
	n, ok := r.node(step, "unit="+g)
	if !ok {
		return nil, ""
	}
	if n.NotComputed != "" {
		return nil, r.legacyReason(n.NotComputed, g, 0)
	}
	total, any := 0.0, false
	for _, s := range n.Scalars {
		if s.Name == step {
			total, any = total+s.Value, true
		}
	}
	if !any {
		return nil, ""
	}
	return &total, ""
}

// notNeeded reports whether the step for group g was not needed (its
// gate let it off).
func (r *statementReader) notNeeded(step, g string) bool {
	n, ok := r.node(step, "unit="+g)
	return ok && n.NotComputed == "" && len(n.Scalars) == 0 && slices.ContainsFunc(n.Notes, func(x string) bool { return strings.HasPrefix(x, notNeededNote) })
}

// legacyReason reads a cell's reason on closes with only node readbacks.
func (r *statementReader) legacyReason(text, g string, depth int) string {
	if r.close != nil {
		return ""
	}
	for _, c := range r.decl.reasons {
		if c.match.MatchString(text) {
			return c.cell
		}
	}
	if m := gateWaits.FindStringSubmatch(text); m != nil {
		if depth < 4 {
			for _, step := range strings.Split(m[1], ", ") {
				ns := step
				if i := strings.LastIndex(r.decl.groups.reserve, "."); i >= 0 && !strings.Contains(step, ".") {
					ns = r.decl.groups.reserve[:i+1] + step // a step of the same chapter
				}
				if n, ok := r.node(ns, "unit="+g); ok && n.NotComputed != "" {
					if why := r.legacyReason(n.NotComputed, g, depth+1); why != r.decl.notCalculated && why != r.decl.never {
						return why
					}
				}
			}
		}
		return r.decl.never
	}
	return r.decl.notCalculated
}

// testWord is a test's result for group g: its ratio (the stochastic
// exclusion ratio test's) and its word.
func (r *statementReader) testWord(step, ratio, pass, g string) (*float64, string) {
	t := r.decl.tests
	if r.close != nil {
		result := r.vm20[g].DeterministicTest
		if step == t.set {
			result = r.vm20[g].StochasticTest
		}
		v, _ := r.value(step, "unit="+g, ratio, "")
		return v, typedTestWord(result)
	}
	n, ok := r.node(step, "unit="+g)
	if !ok {
		return nil, ""
	}
	if n.NotComputed != "" {
		return nil, r.legacyReason(n.NotComputed, g, 0)
	}
	v, outcome := legacyExclusionTest(n, ratio, pass)
	return v, outcome.Words()
}

func typedTestWord(test period.ExclusionTestResult) string {
	if test.Outcome != "" {
		return test.Outcome.Words()
	}
	return test.Reason.Reason.Words()
}

func (r *statementReader) legacyExclusionReason(step, ratio, pass, group string) string {
	if _, word := r.testWord(step, ratio, pass, group); word == compile.ExclusionCertified.Words() {
		return compile.ReserveCertified.Words()
	}
	return r.decl.groups.passed
}

// groupsTable is an entity's reserves by group: each group's net premium
// reserve, deterministic, stochastic and VM-20 reserves, the one that
// sets the group's reserve marked, a reserve not calculated its reason;
// the entity's totals; the line beneath.
func (r *statementReader) groupsTable(e, label string, groups []resultsGroup, suffix string) resultsTable {
	g := r.decl.groups
	t := resultsTable{ID: "groups", Entity: e, Heading: g.heading + suffix, Columns: []string{g.groupWord, g.nprWord, g.drWord, g.srWord, g.reserveWord},
		Numeric: []bool{false, true, true, true, true}, Line: g.line + " " + g.shaded}
	var nprTotal, resTotal float64
	// A block with no reserve has no group here: with no figure for the
	// entity, a total of the groups listed would leave it out unsaid.
	whole := r.entityValue(g.total, e, nil, nil, nil) != nil
	nprWhole, resWhole := whole, whole
	reasonCell := func(why string) resultsCell { return resultsCell{Text: why, Reason: true} }
	for _, grp := range groups {
		line := resultsLine{Kind: "block", Name: grp.name, Label: grp.label}
		dr, drWhy := r.unitValue(g.dr, grp.name)
		sr, srWhy := r.unitValue(g.sr, grp.name)
		res, resWhy := r.reserveOf(grp.name)
		pol := r.byPol[grp.name]
		var npr *float64
		var nprWhy string
		if r.close != nil {
			data := r.vm20[grp.name]
			npr, nprWhy = data.NetNPR, data.NPRReason.Reason.Words()
			drWhy, srWhy, resWhy = data.DeterministicReason.Reason.Words(), data.StochasticReason.Reason.Words(), data.MinimumReason.Reason.Words()
		} else {
			_, nprWhy = r.unitValue(g.npr, grp.name)
			if pol != nil {
				npr = &pol.npr
			}
			if r.notNeeded(g.dr, grp.name) {
				drWhy = r.legacyExclusionReason(r.decl.tests.det, "", r.decl.tests.detPass, grp.name)
			}
			if r.notNeeded(g.sr, grp.name) {
				srWhy = r.legacyExclusionReason(r.decl.tests.set, r.decl.tests.setRatio, r.decl.tests.setPass, grp.name)
			}
			for _, why := range []string{nprWhy, drWhy, srWhy} {
				if res == nil && why != "" && why != g.passed && why != compile.ReserveCertified.Words() {
					resWhy = why
					break
				}
			}
		}
		if res == nil && resWhy == "" {
			resWhy = r.decl.notCalculated
		}
		cell := func(v *float64, why string) resultsCell {
			if v == nil && why != "" {
				return reasonCell(why)
			}
			return resultsAmount(v)
		}
		cells := []resultsCell{cell(npr, nprWhy), cell(dr, drWhy), cell(sr, srWhy), cell(res, resWhy)}
		// The one that sets the reserve (the engine's minimum reserve):
		// the net premium reserve with no excess over it, else the
		// greater of the deterministic and stochastic reserves. That test
		// is by reserving category (VM-20 2.A), so no figure of a group of
		// more than one sets its reserve.
		several := pol != nil && len(pol.categories) > 1
		if several {
			t.Line = g.line + " " + g.byCategory
		}
		if pol != nil && res != nil && !several {
			switch {
			case pol.excess == 0:
				cells[0].Sets = true
			case dr != nil && (sr == nil || *dr >= *sr):
				cells[1].Sets = true
			case sr != nil:
				cells[2].Sets = true
			}
		}
		line.Cells = cells
		t.Lines = append(t.Lines, line)
		if npr == nil {
			nprWhole = false
		} else {
			nprTotal += *npr
		}
		if res == nil {
			resWhole = false
		} else {
			resTotal += *res
		}
	}
	total := resultsLine{Kind: "total", Name: e, Label: label}
	sum := func(whole bool, x float64) resultsCell {
		if !whole {
			return resultsAmount(nil)
		}
		return resultsAmount(&x)
	}
	total.Cells = []resultsCell{sum(nprWhole, nprTotal), {}, {}, sum(resWhole, resTotal)}
	t.Lines = append(t.Lines, total)
	return t
}

// reserveOf is a group's reserve (the reserve step's scalar it owns) and
// the step's reason when it has none.
func (r *statementReader) reserveOf(g string) (*float64, string) {
	step := r.decl.groups.reserve
	n, ok := r.node(step, "")
	if !ok {
		return nil, ""
	}
	if n.NotComputed != "" {
		return nil, r.legacyReason(n.NotComputed, g, 0)
	}
	v, _ := r.value(step, "", step, g)
	return v, ""
}

// testsTable is an entity's exclusion tests: each group's stochastic
// exclusion ratio and its result, and the deterministic exclusion test's.
func (r *statementReader) testsTable(e string, groups []resultsGroup, suffix string) resultsTable {
	tw := r.decl.tests
	t := resultsTable{ID: "tests", Entity: e, Heading: tw.heading + suffix, Columns: []string{r.decl.groups.groupWord, tw.ratioWord, tw.resultWord, tw.detWord},
		Numeric: []bool{false, true, false, false}}
	for _, grp := range groups {
		ratio, set := r.testWord(tw.set, tw.setRatio, tw.setPass, grp.name)
		_, det := r.testWord(tw.det, "", tw.detPass, grp.name)
		rc := resultsAmount(nil)
		if ratio != nil {
			x := *ratio
			rc = resultsCell{Value: &x, Text: fmt.Sprintf("%.3f", x)}
		}
		t.Lines = append(t.Lines, resultsLine{Kind: "block", Name: grp.name, Label: grp.label, Cells: []resultsCell{rc, {Text: set}, {Text: det}}})
	}
	return t
}

// alternativeLine names, where both strategies ran, which gave the larger
// reserve for each group that has one; "" when neither did for any.
func (r *statementReader) alternativeLine(groups []resultsGroup) string {
	a := r.decl.alternative
	var parts []string
	for _, p := range a.pairs {
		var company, alt []string
		for _, g := range groups {
			c, _ := r.unitValue(p[0], g.name)
			x, _ := r.unitValue(p[1], g.name)
			if c == nil || x == nil {
				continue
			}
			if *x > *c {
				alt = append(alt, g.label)
			} else {
				company = append(company, g.label)
			}
		}
		if len(company)+len(alt) == 0 {
			continue
		}
		var said []string
		if len(company) > 0 {
			said = append(said, a.company+" gave the larger "+p[2]+" for "+joinAnd(company))
		}
		if len(alt) > 0 {
			said = append(said, a.alt+" gave the larger "+p[2]+" for "+joinAnd(alt))
		}
		parts = append(parts, sentenceStart(strings.Join(said, "; "))+".")
	}
	return strings.Join(parts, " ")
}

// historicNotValued recognizes the information sentence in closes written
// before the compiler stored a reason kind or the affected nodes.
var historicNotValued = regexp.MustCompile(`^.* (?:is|are) not valued(?: under VM-20)?: .*$`)

func (r *statementReader) notValuedNote(e period.RequirementEntry) (string, bool) {
	if r.vc.regime != "us_stat" || (e.Category != "information" && e.Category != "open") {
		return "", false
	}
	if e.Basis == r.vc.regime && (e.Kind == "not_valued" || slices.ContainsFunc(e.Nodes, func(id string) bool {
		return strings.HasPrefix(id, r.vc.regime+"/not_valued/")
	})) {
		if e.Consequence != "" {
			return strings.TrimPrefix(e.Consequence, "not computed: "), true
		}
		return e.Text, true
	}
	if e.Category == "information" && e.Basis == "" && e.Kind == "" && historicNotValued.MatchString(e.Text) {
		return e.Text, true
	}
	return "", false
}

// notes are the page's one note's lines: each cause the close gives for a
// value not calculated and each line of its information the basis says,
// once, each linking to the section where its input is entered. A
// requirement no declared cause reads is said once in the frame's words.
func (r *statementReader) notes(entries []period.RequirementEntry) []resultsMissing {
	var out []resultsMissing
	add := func(text, input string) {
		text = strings.TrimSpace(text)
		if !strings.HasSuffix(text, ".") {
			text += "."
		}
		text = sentenceStart(text)
		if slices.ContainsFunc(out, func(m resultsMissing) bool { return m.Text == text }) {
			return
		}
		m := resultsMissing{Text: text}
		if h, ok := r.placed(input); ok {
			for _, info := range valuationSectionInfo {
				if info.ID == h.Section {
					m.Href, m.Link = "#/valuation/"+r.vc.name+"/"+h.Section, fmt.Sprintf(resultsLinkWords, info.Title)
				}
			}
		}
		out = append(out, m)
	}
	addBlank := func(input, blank string) {
		h, ok := r.placed(input)
		if !ok || h.Blank == "" {
			return
		}
		if blank == "" {
			blank = strings.ToLower(h.Blank[:1]) + h.Blank[1:]
		}
		add(fmt.Sprintf(resultsBlankWords, h.Label, blank), input)
	}
	if r.close != nil {
		for _, missing := range r.close.MissingInputs {
			if missing.Basis != r.vc.regime {
				continue
			}
			switch missing.Reason {
			case compile.ReserveNoScenarioFile:
				addBlank(vinMarket+":shock_sets."+missing.Ref, "")
			case compile.ReserveNoMoodysSeries:
				blank := ""
				if missing.Ref == "seed" {
					blank = "the net premium reserve is not calculated"
				}
				addBlank(vinBlock+":us_stat.vm20.npr_rates."+missing.Ref, blank)
			}
		}
	}
	unread, unreadOpen := false, false
	coverageNotes := 0
	for _, e := range entries {
		if said, ok := r.notValuedNote(e); ok {
			before := len(out)
			add(r.vc.words.plain(said), vinComputed+":records_by_method")
			coverageNotes += len(out) - before
			continue
		}
		if e.Category == "information" {
			for _, n := range r.decl.notes {
				if m := n.match.FindStringSubmatch(e.Text); m != nil {
					said := m[0]
					if len(m) > 1 {
						said = m[1]
					}
					add(r.vc.words.plain(said), n.input)
				}
			}
			continue
		}
		matched := false
		if r.close == nil {
			for _, c := range r.decl.reasons {
				m := c.match.FindStringSubmatch(e.Text)
				if m == nil {
					continue
				}
				matched = true
				input := c.input
				if len(m) > 1 {
					input = strings.ReplaceAll(input, "$1", m[1])
				}
				addBlank(input, c.blank)
				break
			}
		}
		if !matched {
			for _, n := range r.decl.notes {
				if m := n.match.FindStringSubmatch(e.Text); m != nil && len(m) > 1 {
					matched = true
					add(r.vc.words.plain(m[1]), n.input)
				}
			}
		}
		// A requirement only waiting on another (a gate) is that one's.
		if !matched && !gateWaits.MatchString(e.Text) {
			unread = true
			unreadOpen = unreadOpen || e.Category == "open"
		}
	}
	// An exclusion explains why records were not valued, not why a
	// separate required input could not be read.
	if unread && len(out) == 0 || unreadOpen && len(out) == coverageNotes {
		out = append(out, resultsMissing{Text: unreadRequirementWords + "."})
	}
	return out
}

// placed is the placement table's row of an input ("<in>:<key>") for the
// valuation's basis.
func (r *statementReader) placed(input string) (valuationHome, bool) {
	in, key, _ := strings.Cut(input, ":")
	for _, h := range valuationHomes {
		if h.In == in && h.Key == key && (h.Basis == "" || h.Basis == r.vc.regime) {
			return h, true
		}
	}
	return valuationHome{}, false
}
