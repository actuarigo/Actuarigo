package gui

// A valuation's Analysis of change compares the chosen close with the
// close before it, as one table of the steps from the earlier signed close,
// each with the change it made and the amount after it, for the entity's
// total or one of its blocks (the chooser). Every figure is read back: the
// steps' changes, the levels at the two closes and a component valued at
// the two closes only (its unwind and all other changes) from the close's
// own movements.csv (period.ReadMovementRecords), the amount after each
// step and the binding scenarios from the engine's ladder
// (period.ReadDisplayGraph), and whether it adds up from the residual the
// ladder records and the defects the run left open. Two figures are sums
// of those read back: the whole
// change (the chosen close's level less the earlier close's) and the
// amount after a component's unwind (the amount after the last step plus
// the unwind); either is a dash where a figure it needs is. The page
// shows what this serves and adds nothing up.

import (
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// The section's words (VP D28: "close", never "period").
const (
	changeTitle     = "Analysis of change"
	changeSubtitle  = "%s to %s"
	changeHeading   = "From the last close to this one"
	changeChooser   = "Change for"
	changeStepCol   = "Step"
	changeChangeCol = "Change"
	changeAfterCol  = "%s after"
	changeOpening   = "%s close, as signed off"
	changeClosing   = "%s close"
	changeFirst     = "This is the valuation's first close, so there is nothing to compare it with."
	changeUnsigned  = "The %s close is not signed off, so the change since then is not calculated."
	changeRunFirst  = "Run this close to calculate the change."
	changeRunning   = "The valuation is running. The change shows here when the run ends."
	changeNoTotal   = "The steps of the change in %s were not calculated for this close."
	changeAddsUp    = "The steps add up to the change in %s."
	changeOutBy     = "The steps do not add up to the change in %s: they are out by %s."
	changeNotAdding = "The steps do not add up to the change in %s."
	changeUnwind    = "%s: unwind"
	changeOther     = "%s: all other changes"
	changeUnwindOf  = "Unwind"
	changeOtherOf   = "All other changes"
	changeTwoEnds   = "The %s %s valued at the two closes only"
	changeBinding   = "The binding scenario of %s was scenario %s at the %s close and is scenario %s at the %s close."
	// What a step changed, by the engine's input roles.
	changeRolled      = "The %s close rolled forward to %s"
	changeIssued      = "Policies issued since %s"
	changeInforce     = "the in-force files of %s"
	changeHoldings    = "the holdings files of %s"
	changeAssumptions = "the assumptions of %s"
	changeSetup       = "the model's set-up of %s"
	changeRiskFree    = "the risk-free curve of %s"
	changeSpreads     = "the spreads of %s"
	changeCurves      = "the curve and spreads of %s"
	changeOtherInputs = "other inputs of %s"
)

// The ladder's rows the page draws apart from the steps (aoc.Rows' names,
// read from movements.csv).
const (
	changeRowOpening  = "opening"
	changeRowClosing  = "closing"
	changeRowUnwind   = "unwind"
	changeRowEndpoint = "other_endpoint"
)

// valuationChange is GET /api/valuation's change: Empty its one sentence
// when there is nothing to show (with Link and Href, or Run, where it
// offers them); else the group's heading, the chooser's entries (the
// entity's total, then each of its blocks, in Results' order), the
// table's columns and one view per entry, and the close's movements.csv
// (File its name, FilePath where it is: the link shows it in its folder,
// as the Outputs page's Show in folder does, and leaves the page where it
// is: closes stay inside valuations).
type valuationChange struct {
	Empty    string       `json:"empty,omitempty"`
	Link     string       `json:"link,omitempty"`
	Href     string       `json:"href,omitempty"`
	Run      bool         `json:"run,omitempty"`
	Heading  string       `json:"heading,omitempty"`
	Chooser  string       `json:"chooser,omitempty"`
	Choices  []choiceItem `json:"choices,omitempty"`
	Columns  []string     `json:"columns,omitempty"`
	Views    []changeView `json:"views,omitempty"`
	File     string       `json:"file,omitempty"`
	FilePath string       `json:"file_path,omitempty"`
	// Inputs are the inputs that differ between the two closes, by step
	// (CL1d): each step's line opens its list.
	Inputs *changeInputs `json:"inputs,omitempty"`
}

// changeView is one entry's table: its lines (the earlier close, each
// step, a component valued at the two closes only, the chosen close),
// the binding scenarios that changed, and the line on whether it adds up.
type changeView struct {
	Key      string        `json:"key"`
	Lines    []resultsLine `json:"lines"`
	Bindings []string      `json:"bindings,omitempty"`
	Foot     string        `json:"foot,omitempty"`
}

// changeOwner is whose change a view shows: an entity's total or a block.
type changeOwner struct {
	entity, block, label string
}

func (o changeOwner) key() string {
	if o.block != "" {
		return "block:" + o.block
	}
	return "entity:" + o.entity
}

// changeInput is what a close's analysis of change is read from: its
// ladder for the basis, its movements.csv's rows for the basis, the open
// requirements' texts its run left, and the words.
type changeInput struct {
	ladder        *period.LadderReadback
	records       []map[string]string
	open          []string
	prior, date   string
	entity, block string // the total's components: the entity's, a block's
	total         string // the total's name in a sentence
	scenarios     string // the step whose binding scenario a block reports
	words         *reportingWords
	plan          *plan.Plan
	// differs are the roles of the inputs that differ between the two
	// closes (CL1d's read-back); nil when that cannot be read, and every
	// role the ladder changed is said.
	differs map[string]bool
}

// valuationChangeOf is the Analysis of change of the close idx.Periods
// [chosen] (idx may be empty), row the valuation's status, inputs the
// inputs that differ from the close before it (nil for none); nil for a
// basis with no total to follow. subtitle is the section's line.
func (s *Server) valuationChangeOf(vc *valuationCtx, row homeValuation, idx *period.Index, chosen int, inputs *closeInputs) (out *valuationChange, subtitle string, err error) {
	head, ok := valuationHeadlines[vc.regime]
	if !ok || head.block == "" || vc.plan == nil || vc.words == nil {
		return nil, "", nil
	}
	out = &valuationChange{}
	n := len(idx.Periods)
	if n == 0 {
		out.Empty = changeFirst
		return out, "", nil
	}
	e := idx.Periods[chosen]
	prior, found := priorEntry(idx, chosen)
	if !found {
		out.Empty = changeFirst
		return out, "", nil
	}
	subtitle = fmt.Sprintf(changeSubtitle, prior.Date, e.Date)
	if prior.Signed == "" {
		out.Empty = fmt.Sprintf(changeUnsigned, prior.Date)
		out.Link, out.Href = closeSeeResults, "#/valuation/"+vc.name+"/"+vsecResults+"?close="+prior.Date
		return out, subtitle, nil
	}
	current := chosen == n-1
	if current && row.State == valRunning {
		out.Empty = changeRunning
		return out, subtitle, nil
	}
	runFirst := func() (*valuationChange, string, error) {
		out.Empty, out.Run = changeRunFirst, current && e.Signed == ""
		return out, subtitle, nil
	}
	if _, ran := s.closeRan(e); !ran || e.State == period.StateNeedsRerun {
		return runFirst()
	}
	f, err := period.Open(vc.setup, s.modelPath(), session.Options(s.version, nil, nil))
	if err != nil {
		return nil, "", err
	}
	p, err := f.Get(e.Date)
	if err != nil {
		return nil, "", err
	}
	// Run on the earlier close as it is signed now: an open close run
	// before it was signed, or since re-opened and signed again, runs
	// again first (its sign-off's own reason, read through SignAction).
	if e.Signed == "" {
		action, err := p.SignAction()
		if err != nil {
			return nil, "", err
		}
		if !action.Available && signWaitsChanged.MatchString(action.Reason) {
			return runFirst()
		}
	}
	opts := s.reportingReadbackOptions()
	graph, err := p.ReadDisplayGraph(opts)
	if err != nil {
		return nil, "", err
	}
	var ladder *period.LadderReadback
	if graph != nil {
		for i := range graph.Ladders {
			if graph.Ladders[i].Basis == vc.regime {
				ladder = &graph.Ladders[i]
			}
		}
	}
	records, err := p.ReadMovementRecords(opts)
	if err != nil {
		return nil, "", err
	}
	records = slices.DeleteFunc(records, func(r map[string]string) bool { return r["basis"] != vc.regime })
	if ladder == nil || len(ladder.Rungs) < 2 || len(records) == 0 {
		return runFirst()
	}
	// A close whose movements carry no value of the basis's total (a US
	// statutory close whose VM-20 scenario sets were not built): one sentence, not a table of dashes.
	if !slices.ContainsFunc(records, func(r map[string]string) bool {
		return (r["component"] == head.step || r["component"] == head.block) && r["unit"] == "" && r["value"] != ""
	}) {
		out.Empty = fmt.Sprintf(changeNoTotal, strings.ToLower(head.label))
		return out, subtitle, nil
	}
	entries, err := closeEntries(e.Dir)
	if err != nil {
		return nil, "", err
	}
	in := changeInput{ladder: ladder, records: records, prior: prior.Date, date: e.Date, entity: head.step, block: head.block,
		total: strings.ToLower(head.label), scenarios: valuationResultsDecls[vc.regime].scenarios, words: vc.words, plan: vc.plan}
	for _, x := range entries {
		if x.Category == "open" {
			in.open = append(in.open, x.Text)
		}
	}
	out.Heading, out.Chooser = changeHeading, changeChooser
	out.Columns = []string{changeStepCol, changeChangeCol, fmt.Sprintf(changeAfterCol, head.label)}
	var other []string
	if inputs != nil {
		out.Inputs, other = changeInputsOf(inputs, ladder)
		in.differs = map[string]bool{}
		for _, x := range inputs.diffs {
			in.differs[x.Role] = true
		}
	}
	for _, o := range changeOwners(vc, records, head.step, head.block) {
		out.Choices = append(out.Choices, choiceItem{Value: o.key(), Label: o.label})
		v := changeViewOf(in, o)
		if len(other) > 0 {
			// (CL1d) The inputs no step of the basis swaps: the last line.
			v.Lines = append(v.Lines, resultsLine{Kind: "quiet", Name: changedOtherRow, Label: changedOther, Cells: []resultsCell{{Text: ""}, {Text: ""}}})
		}
		out.Views = append(out.Views, v)
	}
	out.File = period.MovementsFile
	out.FilePath = filepath.Join(e.Dir, period.MovementsFile)
	return out, subtitle, nil
}

// priorEntry is the close the close idx.Periods[i] measures its change
// from (its prior; the close before it when it names none), false for a
// first close.
func priorEntry(idx *period.Index, i int) (period.Entry, bool) {
	switch d := idx.Periods[i].Prior; {
	case d == "none":
		return period.Entry{}, false
	case d != "":
		return idx.Get(d)
	case i > 0:
		return idx.Periods[i-1], true
	}
	return period.Entry{}, false
}

// changeOwners are the chooser's entries: each entity's total followed by
// its blocks, the entities and blocks in Results' order (the valuation's
// scope as the page reads it, then the model's structure), then any owner
// the close's movements give the total for (entityTotal, blockTotal: the
// total's components) that neither lists. (A valuation of several
// entities has no total of its own in the read-backs.)
func changeOwners(vc *valuationCtx, records []map[string]string, entityTotal, blockTotal string) []changeOwner {
	entityOf, labels := map[string]string{}, map[string]string{}
	var entities, blocks []string
	add := func(list []string, xs ...string) []string {
		for _, x := range xs {
			if x != "" && !slices.Contains(list, x) {
				list = append(list, x)
			}
		}
		return list
	}
	if vc.membersKnown {
		entities, blocks = add(nil, vc.members.Entities...), add(nil, vc.members.Blocks...)
	}
	if st := vc.set.Structure; st != nil {
		for _, en := range st.Entities {
			labels[en.Name] = en.Label
			entities = add(entities, en.Name)
		}
		for _, b := range st.Blocks {
			entityOf[b.Name] = b.Entity
			blocks = add(blocks, b.Name)
		}
	}
	// Who the close's movements give the total for (its own entities and
	// blocks). A block belongs to the entity the close valued it under,
	// whatever the live structure says now: a block moved to another
	// owner after the close keeps its place in that close's chooser.
	var named, namedBlocks []string
	for _, r := range records {
		if r["unit"] != "" || r["component"] != entityTotal && r["component"] != blockTotal {
			continue
		}
		named = add(named, r["entity"])
		if r["block"] != "" {
			namedBlocks = add(namedBlocks, r["block"])
			entityOf[r["block"]] = r["entity"]
		}
	}
	entities = slices.DeleteFunc(add(entities, named...), func(x string) bool { return !slices.Contains(named, x) })
	blocks = slices.DeleteFunc(add(blocks, namedBlocks...), func(x string) bool { return !slices.Contains(namedBlocks, x) })
	var out []changeOwner
	for _, en := range entities {
		label := labels[en]
		if label == "" {
			label = en
		}
		out = append(out, changeOwner{entity: en, label: label})
		for _, b := range blocks {
			if entityOf[b] == en {
				out = append(out, changeOwner{entity: en, block: b, label: b})
			}
		}
	}
	return out
}

// changeViewOf is the table of the owner o's total from the read-backs
// in: the earlier close as signed (its opening level), each step's change
// and the amount after it (the ladder's level at that step), a component
// valued at the two closes only as its two lines (the total's unwind and
// all other changes, named by the component), and the chosen close (its
// closing level, Results' total). The whole change is the closing level
// less the opening level, and the amount after an unwind the amount after
// the last step plus the unwind: a dash where a figure either needs is
// missing.
func changeViewOf(in changeInput, o changeOwner) changeView {
	comp := in.entity
	if o.block != "" {
		comp = in.block
	}
	mine := func(entity, block, unit string) bool {
		if unit != "" {
			return false
		}
		if o.block != "" {
			return block == o.block
		}
		return block == "" && entity == o.entity
	}
	var rows []map[string]string
	for _, r := range in.records {
		if r["component"] == comp && mine(r["entity"], r["block"], r["unit"]) {
			rows = append(rows, r)
		}
	}
	rowOf := func(name string) map[string]string {
		for _, r := range rows {
			if r["row"] == name {
				return r
			}
		}
		return nil
	}
	value := func(r map[string]string) resultsCell {
		if r == nil {
			return resultsAmount(nil)
		}
		v, err := yamlx.ParseFinite(r["value"])
		if err != nil {
			return resultsAmount(nil)
		}
		return resultsAmount(&v)
	}
	level := func(rung period.LadderRung, component string) *period.LadderLevel {
		for i := range rung.Levels {
			l := &rung.Levels[i]
			if l.Component == component && mine(l.Entity, l.Block, l.Unit) {
				return l
			}
		}
		return nil
	}
	rungs := in.ladder.Rungs
	closing := rungs[len(rungs)-1]
	v := changeView{Key: o.key()}
	blank := resultsCell{Text: ""}
	opening := value(rowOf(changeRowOpening))
	v.Lines = append(v.Lines, resultsLine{Kind: "total", Name: changeRowOpening, Label: fmt.Sprintf(changeOpening, in.prior), Cells: []resultsCell{blank, opening}})
	// The amount after the last step (nil where it is not read back).
	var lastAfter *float64
	for _, rung := range rungs[1 : len(rungs)-1] {
		after := resultsAmount(nil)
		if l := level(rung, comp); l != nil {
			after = resultsAmount(l.Value)
		}
		lastAfter = after.Value
		v.Lines = append(v.Lines, resultsLine{Kind: "block", Name: rung.Row, Label: period.RungTitle(rung.Row, rung.Name), Small: stepWords(in, rung),
			Cells: []resultsCell{value(rowOf(rung.Row)), after}})
	}
	// A component valued at the two closes only: its own two lines, by its
	// name, in movements.csv's order.
	var ends []string
	for _, l := range closing.Levels {
		if l.EndpointOnly && mine(l.Entity, l.Block, l.Unit) && totalPart(in.plan, in.block, l.Step) {
			name := in.words.stepLabel(l.Step)
			if name == "" {
				name = l.Component
			}
			if !slices.Contains(ends, name) {
				ends = append(ends, name)
			}
		}
	}
	for _, r := range rows {
		switch r["row"] {
		case changeRowUnwind:
			unwind := value(r)
			line := resultsLine{Kind: "block", Name: changeRowUnwind, Label: changeUnwindOf, Cells: []resultsCell{unwind, amountSum(lastAfter, unwind.Value)}}
			if len(ends) > 0 {
				verb := "is"
				if len(ends) > 1 {
					verb = "are"
				}
				line.Label = fmt.Sprintf(changeUnwind, joinAnd(ends))
				line.Small = fmt.Sprintf(changeTwoEnds, lowerFirst(joinAnd(ends)), verb)
			}
			v.Lines = append(v.Lines, line)
		case changeRowEndpoint:
			label := changeOtherOf
			if len(ends) > 0 {
				label = fmt.Sprintf(changeOther, joinAnd(ends))
			}
			// It spans to the chosen close: the amount after it is the close's.
			v.Lines = append(v.Lines, resultsLine{Kind: "block", Name: changeRowEndpoint, Label: label, Cells: []resultsCell{value(r), value(rowOf(changeRowClosing))}})
		}
	}
	closingLevel := value(rowOf(changeRowClosing))
	var whole *float64
	if closingLevel.Value != nil && opening.Value != nil {
		x := *closingLevel.Value - *opening.Value
		whole = &x
	}
	v.Lines = append(v.Lines, resultsLine{Kind: "total", Name: changeRowClosing, Label: fmt.Sprintf(changeClosing, in.date), Cells: []resultsCell{resultsAmount(whole), closingLevel}})
	footShown(v.Lines)
	// Binding scenarios: each of the owner's blocks whose binding scenario
	// at the chosen close differs from the earlier close's.
	if in.scenarios != "" {
		var seen []string
		for _, r := range in.records {
			if r["component"] != in.scenarios || r["row"] != changeRowOpening || r["binding"] == "" || r["block"] == "" || slices.Contains(seen, r["block"]) {
				continue
			}
			if !mine(r["entity"], "", r["unit"]) && !mine(r["entity"], r["block"], r["unit"]) {
				continue
			}
			if o.block == "" && r["entity"] != o.entity {
				continue
			}
			seen = append(seen, r["block"])
			for _, c := range in.records {
				if c["component"] == in.scenarios && c["row"] == changeRowClosing && c["block"] == r["block"] && c["unit"] == r["unit"] && c["binding"] != "" && c["binding"] != r["binding"] {
					v.Bindings = append(v.Bindings, fmt.Sprintf(changeBinding, r["block"], r["binding"], in.prior, c["binding"], in.date))
					break
				}
			}
		}
	}
	var residual *float64
	if l := level(closing, comp); l != nil {
		residual = l.Residual
	}
	v.Foot = changeFoot(in.total, residual, defectsOf(in.open, comp, o))
	return v
}

// footShown makes the change column as shown add up line by line (CL1b:
// "the table still adds up line by line"): each step's shown change is
// the running total after it, in cents, less the running total before it,
// from the earlier close's amount as shown; the whole change shown is the
// chosen close's amount as shown less the earlier close's. Each shown
// change is within a cent of its amount; the amounts (Value) are
// movements.csv's, unrounded. A step with no amount (a dash) is skipped.
// Where the steps do not add up to the change, the foot says by how much,
// and the shown steps miss the shown whole by that.
func footShown(lines []resultsLine) {
	n := len(lines)
	if n < 2 {
		return
	}
	open := lines[0].Cells[1].Value
	if open == nil {
		return
	}
	cents := func(x float64) float64 { return math.Round(x * 100) }
	running, shown := *open, cents(*open)
	for _, l := range lines[1 : n-1] {
		c := l.Cells[0].Value
		if c == nil {
			continue
		}
		running += *c
		next := cents(running)
		l.Cells[0].Text = reinsurance.FormatMoney((next - shown) / 100)
		shown = next
	}
	if w, closing := lines[n-1].Cells[0].Value, lines[n-1].Cells[1].Value; w != nil && closing != nil {
		lines[n-1].Cells[0].Text = reinsurance.FormatMoney((cents(*closing) - cents(*open)) / 100)
	}
}

// amountSum is the amount a plus b, a dash where either is missing.
func amountSum(a, b *float64) resultsCell {
	if a == nil || b == nil {
		return resultsAmount(nil)
	}
	x := *a + *b
	return resultsAmount(&x)
}

// totalPart says whether the plan's step id is a part of the block total
// (one of the steps it sums), or an entity's sum of one: a component the
// total's own lines are about, not a result it is worked out from.
func totalPart(p *plan.Plan, total, id string) bool {
	if p == nil {
		return false
	}
	var parts []string
	for _, st := range p.Steps {
		if st.ID == total {
			parts = st.Of
		}
	}
	if slices.Contains(parts, id) {
		return true
	}
	for _, st := range p.Steps {
		if st.ID == id && st.Compose != nil && st.Compose.Level == "entity" {
			return slices.ContainsFunc(st.Of, func(x string) bool { return slices.Contains(parts, x) })
		}
	}
	return false
}

// stepWords is what a step changed, in one line: the inputs whose
// roles the step both selects and changed, and whose files differ
// between the two closes (in.differs, CL5: never a roll-forward of the
// earlier close's files where none differs), in words with the chosen
// close's date (the expected step: the earlier close rolled forward); ""
// for a step with nothing to say.
func stepWords(in changeInput, rung period.LadderRung) string {
	switch rung.Row {
	case "expected":
		return fmt.Sprintf(changeRolled, in.prior, in.date)
	}
	roles := rung.ChangedRoles
	if len(rung.SelectedRoles) > 0 {
		roles = slices.DeleteFunc(slices.Clone(roles), func(r string) bool { return !slices.Contains(rung.SelectedRoles, r) })
	}
	if in.differs != nil {
		roles = slices.DeleteFunc(slices.Clone(roles), func(r string) bool { return !in.differs[r] })
	}
	if len(roles) == 0 {
		return ""
	}
	if rung.Row == "new_business" {
		return fmt.Sprintf(changeIssued, in.prior)
	}
	var parts []string
	for _, r := range roles {
		var w string
		switch r {
		case "inforce", "layout":
			w = changeInforce
		case "holdings":
			w = changeHoldings
		case "assumptions", "table", "reinsurance", "portfolio":
			w = changeAssumptions
		case "model", "setup", "plan", "structure":
			w = changeSetup
		case "scenarios", "input:market":
			switch rung.Row {
			case "economic_risk_free":
				w = changeRiskFree
			case "economic_spreads":
				w = changeSpreads
			default:
				w = changeCurves
			}
		default:
			w = changeOtherInputs
		}
		if w = fmt.Sprintf(w, in.date); !slices.Contains(parts, w) {
			parts = append(parts, w)
		}
	}
	return sentenceStart(joinAnd(parts))
}

// aocDefect is a defect of the analysis of change the run left open (the
// engine's own words, aoc's table): the component, its owner, and what.
var aocDefect = regexp.MustCompile(`^the analysis of change for (\S+), (entity|block|unit|basis) ([^,]+), (.*)$`)

// reconcileBy is the amount a defect says the table does not reconcile by.
var reconcileBy = regexp.MustCompile(`^does not reconcile by (\S+?):`)

// defectsOf are what the open requirements say of the analysis of change
// of the owner o's total component comp (what follows its owner).
func defectsOf(open []string, comp string, o changeOwner) []string {
	kind, name := "entity", o.entity
	if o.block != "" {
		kind, name = "block", o.block
	}
	var out []string
	for _, t := range open {
		if m := aocDefect.FindStringSubmatch(t); m != nil && m[1] == comp && m[2] == kind && m[3] == name {
			out = append(out, m[4])
		}
	}
	return out
}

// changeFoot is the line at the table's foot: the steps add up to the
// change in the total; or, where the ladder's residual is not zero or the
// run left a defect of this table open, that they do not, and by how much
// where that is known.
func changeFoot(total string, residual *float64, defects []string) string {
	by := ""
	if residual != nil && *residual != 0 {
		by = resultsAmount(residual).Text
	}
	for _, d := range defects {
		if m := reconcileBy.FindStringSubmatch(d); m != nil && by == "" {
			if x, err := yamlx.ParseFinite(m[1]); err == nil {
				by = resultsAmount(&x).Text
			}
		}
	}
	switch {
	case by != "":
		return fmt.Sprintf(changeOutBy, total, by)
	case len(defects) > 0:
		return fmt.Sprintf(changeNotAdding, total)
	}
	return fmt.Sprintf(changeAddsUp, total)
}
