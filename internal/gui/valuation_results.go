package gui

// A valuation's Results (VP3b, D26, D27, P10, P11): the current close's
// result as its last run left it, read from the close's own read-backs
// (its results folder through period.ReadNodes, its snapshot through
// InspectForDisplay, composed by period.BuildResults, and its
// requirements file through closeCauses). Nothing is calculated here: a
// figure the read-backs do not give is not shown, and a value not
// calculated is a dash, never zero. The page shows what this serves.

import (
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// valuationResultsDecl is what a basis's Results shows beyond its plan's
// own composition: the per-block setting that names a block's method
// (its labels the placement table's options), the step whose scenarios a
// scenario-based block shows, the scalar of the market value it left out
// as not eligible, and the sentence under its scenarios.
// (UP3: statement, a basis whose Results is its statement's tables,
// valuation_results_statement.go.)
type valuationResultsDecl struct {
	method    string
	scenarios string
	excluded  string
	greatest  string
	statement *resultsStatementDecl
	// (IP2a) rollForward: a basis whose Results is a roll-forward of what
	// a chooser names (valuation_results_rollforward.go).
	rollForward *resultsRollForwardDecl
}

// valuationResultsDecls are the bases with a Results summary.
var valuationResultsDecls = map[string]valuationResultsDecl{
	"ebs": {method: "bel_method", scenarios: "bel_sba", excluded: "excluded_assets",
		greatest: "The best estimate liability is the greatest of the %s."},
	"us_stat": {statement: usStatStatement},
	"ifrs17":  {rollForward: ifrs17RollForward},
}

// The page's words.
const (
	resultsNeverRun    = "This valuation has not been run yet. Run it to see its results."
	resultsCloseNotRun = "The %s close has not been run yet. Run it to see its results."
	resultsRunning     = "The valuation is running. Its results show here when the run ends."
	resultsUnfinished  = "%s, so no results are shown. Run it again to see them."
	resultsHeading     = "Technical provisions"
	resultsScenarioH   = "Scenario-based approach"
	resultsThisRun     = "This run"
	resultsBlock       = "Block"
	resultsMethod      = "Method"
	resultsTotal       = "Total"
	resultsScenario    = "Scenario"
	resultsRequired    = "Required starting market value"
	resultsBinding     = "binding"
	resultsLeftOut     = "%s and %s of market value left out as not eligible"
	resultsLeftOutMV   = "%s of market value left out as not eligible"
	resultsNoneLeftOut = "No holding left out as not eligible"
	resultsDash        = "—"
	resultsLinkWords   = "%s ›" // a note's link to a section
)

// valuationResults is GET /api/valuation's results: Empty its one
// sentence when there is nothing to show (never run, running, a last run
// that did not finish); else what is not calculated (the page's one note),
// the technical provisions table, each scenario-based block's scenarios
// and the run's other information lines.
type valuationResults struct {
	Empty   string           `json:"empty,omitempty"`
	Missing []resultsMissing `json:"missing,omitempty"`
	Heading string           `json:"heading,omitempty"`
	Columns []string         `json:"columns,omitempty"`
	Lines   []resultsLine    `json:"lines,omitempty"`
	// ScenarioHeading names the block chooser ("Scenario-based
	// approach"; each block's group heading is its own Heading);
	// Scenarios one per scenario-based block; ScenarioColumns the table's
	// two headings.
	ScenarioHeading string             `json:"scenario_heading,omitempty"`
	ScenarioColumns []string           `json:"scenario_columns,omitempty"`
	Binding         string             `json:"binding,omitempty"`
	Scenarios       []resultsScenarios `json:"scenarios,omitempty"`
	ThisRunHeading  string             `json:"this_run_heading,omitempty"`
	ThisRun         []string           `json:"this_run,omitempty"`
	// ThisRunStanding are the run's lines that are the same at every
	// close (what the basis does not cover in this version, the products
	// it does not value), said once beneath the others, folded under
	// ThisRunStandingHeading (walk 15).
	ThisRunStanding        []string `json:"this_run_standing,omitempty"`
	ThisRunStandingHeading string   `json:"this_run_standing_heading,omitempty"`
	// Tables are a statement's tables (UP3), each its group; Alternative
	// the line on the investment strategies, under its heading.
	Tables             []resultsTable `json:"tables,omitempty"`
	AlternativeHeading string         `json:"alternative_heading,omitempty"`
	Alternative        string         `json:"alternative,omitempty"`
	// Shape names the drawing a Results of its own shape is drawn by
	// (IP2a: "roll_forward", RollForward).
	Shape       string              `json:"shape,omitempty"`
	RollForward *resultsRollForward `json:"roll_forward,omitempty"`
}

// resultsTable is one of a statement's tables (UP3): its id and entity,
// its group's heading, its columns (the label's first) and which hold
// amounts, its lines and the line beneath it.
type resultsTable struct {
	ID      string        `json:"id"`
	Entity  string        `json:"entity"`
	Heading string        `json:"heading"`
	Columns []string      `json:"columns"`
	Numeric []bool        `json:"numeric"`
	Lines   []resultsLine `json:"lines"`
	Line    string        `json:"line,omitempty"`
}

// resultsMissing is one thing not calculated and why, the sentence as
// the page shows it, with the section where its input is entered and the
// link's words ("Capital ›").
type resultsMissing struct {
	Text string `json:"text"`
	Href string `json:"href"`
	Link string `json:"link"`
}

// resultsLine is a line of the technical provisions table: an entity's
// heading (several entities), a block, or an entity's total.
type resultsLine struct {
	Kind   string        `json:"kind"` // "entity", "block" or "total"
	Name   string        `json:"name,omitempty"`
	Label  string        `json:"label"`
	Method string        `json:"method,omitempty"`
	Cells  []resultsCell `json:"cells,omitempty"`
	// Small is a quiet line under the label (CL1b: what a step of the
	// analysis of change changed).
	Small string `json:"small,omitempty"`
	// Sub marks an "of which" line (kind "quiet"): a part of the line
	// above it, drawn as a sub-line of it and never added into its
	// column's total.
	Sub bool `json:"sub,omitempty"`
}

// resultsCell is an amount as the engine reported it (Value) and as the
// page writes it (Text); a value not calculated has no Value and a dash.
// (UP3: Reason, the text is why there is no value, in a few words; Sets,
// the cell sets its line's result.)
type resultsCell struct {
	Value  *float64 `json:"value"`
	Text   string   `json:"text"`
	Reason bool     `json:"reason,omitempty"`
	Sets   bool     `json:"sets,omitempty"`
}

// resultsScenarios is a scenario-based block's scenarios as its run
// named them, each with its required starting market value and the
// binding one marked; Line the sentence under them (the count the run's);
// Holdings what the run left out as not eligible.
type resultsScenarios struct {
	Block    string               `json:"block"`
	Label    string               `json:"label"`
	Heading  string               `json:"heading"`
	Rows     []resultsScenarioRow `json:"rows"`
	Line     string               `json:"line,omitempty"`
	Holdings string               `json:"holdings,omitempty"`
}

type resultsScenarioRow struct {
	Number  int      `json:"number"`
	Name    string   `json:"name"`
	Value   *float64 `json:"value"`
	Text    string   `json:"text"`
	Binding bool     `json:"binding"`
}

// resultsAmount is an amount as Results writes it: the engine's value,
// thousands separated, two decimals (the money formatter Home's headline
// uses).
func resultsAmount(v *float64) resultsCell {
	if v == nil {
		return resultsCell{Text: resultsDash}
	}
	x := *v
	return resultsCell{Value: &x, Text: reinsurance.FormatMoney(x)}
}

// resultsSubtitle is Results' line under its title: the valuation date,
// when the close last ran and with which build (CL2a), and VP3a's status
// ("Valuation date 2026-01-31 · ran 2026-11-14 10:31 with Actuarigo 0.2.0
// (abc123def456) · up to date").
// A model with no valuation date of its own and no close: no date to say.
func resultsSubtitle(date string, row homeValuation) string {
	var parts []string
	if d := shownDate(date); d != "" {
		parts = append(parts, "Valuation date "+d)
	}
	ran := "ran " + row.ran
	if row.ranWith != "" {
		ran += " " + row.ranWith
	}
	switch row.State {
	case valNotRun:
		parts = append(parts, "not run")
	case valRunning:
		parts = append(parts, "running")
	case valUpToDate:
		parts = append(parts, ran, "up to date")
	case valSignedOff:
		parts = append(parts, ran, "signed off")
	case valFailed:
		parts = append(parts, ran, "failed", row.Why)
	case valOutOfDate:
		if row.ran != "" {
			parts = append(parts, ran)
		}
		parts = append(parts, "out of date")
		if row.Why != "" {
			parts = append(parts, row.Why)
		}
	}
	return strings.Join(parts, " · ")
}

// valuationResultsOf is the Results of the close chosen (CL1a: the index
// of idx's close, the current close's for the last), row its status; nil
// for a basis with no Results summary.
func (s *Server) valuationResultsOf(vc *valuationCtx, row homeValuation, idx *period.Index, chosen int) (*valuationResults, error) {
	decl, ok := valuationResultsDecls[vc.regime]
	if !ok || vc.plan == nil || vc.words == nil {
		return nil, nil
	}
	if len(idx.Periods) == 0 {
		return &valuationResults{Empty: resultsNeverRun}, nil
	}
	return s.valuationResultsAt(vc, row, decl, idx, chosen)
}

// valuationResultsAt is the Results of the close idx.Periods[i], read
// from its own folder; row its status.
func (s *Server) valuationResultsAt(vc *valuationCtx, row homeValuation, decl valuationResultsDecl, idx *period.Index, i int) (*valuationResults, error) {
	cur := idx.Periods[i]
	switch {
	case row.State == valRunning:
		return &valuationResults{Empty: resultsRunning}, nil
	case cur.State == period.StateDraft:
		if i == 0 {
			return &valuationResults{Empty: resultsNeverRun}, nil
		}
		return &valuationResults{Empty: fmt.Sprintf(resultsCloseNotRun, cur.Date)}, nil
	}
	// A close's run is complete when it wrote its requirements, the run's
	// last file (VP3a's rule): with none, or a run interrupted, its
	// results are not the last run's whole result and none is shown.
	if _, err := s.files().Stat(filepath.Join(cur.Dir, period.RequirementsFile)); err != nil || cur.State == period.StateInterrupted {
		return &valuationResults{Empty: fmt.Sprintf(resultsUnfinished, sentenceStart(s.lastRunWords(vc.name)))}, nil
	}
	if decl.rollForward != nil {
		return s.rollForwardResults(vc, decl.rollForward, cur, s.sameInforceLines(vc, idx, i))
	}
	f, err := period.Open(vc.setup, s.modelPath(), session.Options(s.version, nil, nil))
	if err != nil {
		return nil, err
	}
	p, err := f.Get(cur.Date)
	if err != nil {
		return nil, err
	}
	nodes, err := p.ReadNodes(period.ReadbackOptions{ReadFile: s.files().Read, Cache: vc.reads})
	if err != nil {
		return nil, err
	}
	view, err := p.InspectForDisplay()
	if err != nil {
		return nil, err
	}
	entries, err := closeEntries(cur.Dir)
	if err != nil {
		return nil, err
	}
	out := &valuationResults{Heading: resultsHeading}
	if decl.statement != nil {
		out.Heading = ""
		return out, s.statementOf(out, vc, decl.statement, cur.Dir, view, nodes, entries)
	}
	info, causes := vc.words.closeCauses(entries)
	notice := ""
	if on, text := reportingNotice(vc.plan); on {
		notice = strings.ToLower(strings.TrimSpace(text))
	}
	finish := func() *valuationResults { return resultsThisRunOf(out, info, notice) }
	var basis *period.DisplayBasisResults
	for _, b := range period.BuildResults(view, nodes, nil) {
		if b.Regime == vc.regime {
			b := b
			basis = &b
		}
	}
	pl := vc.plan
	total := resultsTotalStep(pl)
	if total == nil {
		return finish(), nil
	}
	out.Columns = []string{resultsBlock, resultsMethod}
	for _, id := range append(slices.Clone(total.Of), total.ID) {
		out.Columns = append(out.Columns, resultsLabel(vc.words.stepLabel(id)))
	}
	// What was not calculated: a cause only where it names a figure the
	// page shows and its input is entered on a valuation page (QA 1: the
	// earlier close's sign-off, which no page offers, stays in the run's
	// log).
	for _, c := range causes {
		if m, ok := s.resultsMissingOf(vc, c, out.Columns[2:]); ok {
			out.Missing = append(out.Missing, m)
		}
	}
	var groups []period.DisplayWaterfall
	if basis != nil {
		groups = basis.Waterfall
	}
	out.Lines = resultsLines(view, vc.regime, groups, len(total.Of)+1, s.resultsMethods(view, vc, decl.method))
	if basis != nil {
		out.Scenarios = resultsScenariosOf(basis, vc.regime, decl, view)
	}
	if len(out.Scenarios) > 0 {
		out.ScenarioHeading = resultsScenarioH
		out.ScenarioColumns = []string{resultsScenario, resultsRequired}
		out.Binding = resultsBinding
	}
	return finish(), nil
}

// resultsThisRunOf adds the run's other lines (info) to out: not the
// basis's note (notice, lower case: said above the first group), nor a
// block's holdings left out as not eligible where its scenarios already
// say it (QA 1).
func resultsThisRunOf(out *valuationResults, info []string, notice string) *valuationResults {
	shown := map[string]bool{}
	for _, sc := range out.Scenarios {
		shown[sc.Block] = sc.Holdings != ""
	}
	for _, line := range info {
		if notice != "" && strings.ToLower(strings.TrimSpace(line)) == notice {
			continue
		}
		if m := leftOutLine.FindStringSubmatch(line); m != nil && shown[m[1]] {
			continue
		}
		out.ThisRun = append(out.ThisRun, outflowWords(line))
	}
	if len(out.ThisRun) > 0 {
		out.ThisRunHeading = resultsThisRun
	}
	return out
}

// outflowLine is the close's horizon line's final-year outflow as the
// run writes it (runner HorizonFacts.OutflowNote: "accounts for 4500591.15
// in net cash outflow (100.000% of the projected total)").
var outflowLine = regexp.MustCompile(`accounts for (-?\d+(?:\.\d+)?) in net cash outflow \((\d+(?:\.\d+)?)% of the projected total\)`)

// outflowWords is a line of This run with the final-year outflow written
// as the page writes amounts (whole, with thousands separators, as the
// line's account value) and its share as the line's other share (one
// decimal), 12-09 #15. The run's own text, in its files, is unchanged.
func outflowWords(line string) string {
	return outflowLine.ReplaceAllStringFunc(line, func(m string) string {
		g := outflowLine.FindStringSubmatch(m)
		amount, err1 := yamlx.ParseFinite(g[1])
		share, err2 := yamlx.ParseFinite(g[2])
		if err1 != nil || err2 != nil {
			return m
		}
		return "accounts for " + thousands(int64(math.Round(amount))) + " in net cash outflow (" +
			strconv.FormatFloat(share, 'f', 1, 64) + "% of the projected total)"
	})
}

// leftOutLine is the run's line on a block's holdings left out as not
// eligible, in the words the run's log says it ("1 holding of block
// deal_7 has SBA category not eligible: left out (market value 25,000)"):
// the block it names.
var leftOutLine = regexp.MustCompile(`\bblock ([^\s:;,()]+)\b.*\bnot eligible: left out\b`)

// resultsTotalStep is the plan's block total (the last block-level sum,
// as period.BuildWaterfall finds it).
func resultsTotalStep(pl *plan.Plan) *plan.Step {
	var total *plan.Step
	for i := range pl.Steps {
		st := &pl.Steps[i]
		if st.Compose != nil && st.Compose.Level == "block" && st.Compose.Fn == "sum" {
			total = st
		}
	}
	return total
}

// resultsLabel is a result's label as a heading: the plan's short words
// written out ("BEL" best estimate liability), its first letter a capital.
func resultsLabel(label string) string {
	if full, ok := resultWords[label]; ok {
		label = full
	}
	return sentenceStart(label)
}

// resultsMethods are each block's method as the close read it (its
// snapshot's setting), by the placement table's option labels.
func (s *Server) resultsMethods(view *period.Inspection, vc *valuationCtx, setting string) map[string]string {
	labels := map[string]string{}
	for _, h := range valuationHomes {
		if h.In == vinSetting && h.Key == setting && (h.Basis == "" || h.Basis == vc.regime) {
			for _, o := range h.Options {
				labels[fmt.Sprint(o.Value)] = o.Label
			}
		}
	}
	out := map[string]string{}
	for _, v := range view.Settings[vc.regime] {
		if v.Declaration.Name != setting || !v.Set {
			continue
		}
		_, member, found := strings.Cut(v.Member, "=")
		if !found {
			member = v.Member
		}
		if l, ok := labels[fmt.Sprint(v.Value)]; ok {
			out[member] = l
		}
	}
	return out
}

// resultsLines are the technical provisions table's lines: for each of
// the close's entities in its scope, its blocks (each with its method and
// its amounts) and its total; a heading line each when there are several.
// A block or entity the read-backs give no line for has dashes.
func resultsLines(view *period.Inspection, regime string, groups []period.DisplayWaterfall, cols int, methods map[string]string) []resultsLine {
	byMember := map[string]period.DisplayWaterfall{}
	var entityOrder, blockOrder []string
	for _, g := range groups {
		byMember[g.Level+"="+g.Member] = g
		if g.Level == "entity" {
			entityOrder = append(entityOrder, g.Member)
		} else if g.Level == "block" {
			blockOrder = append(blockOrder, g.Member)
		}
	}
	entityOf, labels := map[string]string{}, map[string]string{}
	var scope compile.ScopeMembers
	if view.Scopes != nil {
		scope = view.Scopes[regime]
	}
	if view.Structure != nil {
		for _, e := range view.Structure.Entities {
			labels[e.Name] = e.Label
			if e.Label == "" {
				labels[e.Name] = e.Name
			}
		}
		for _, b := range view.Structure.Blocks {
			entityOf[b.Name] = b.Entity
		}
	}
	add := func(list []string, xs ...string) []string {
		for _, x := range xs {
			if x != "" && !slices.Contains(list, x) {
				list = append(list, x)
			}
		}
		return list
	}
	entities := add(add(nil, scope.Entities...), entityOrder...)
	blocks := add(add(nil, scope.Blocks...), blockOrder...)
	// A block with no entity the structure names belongs to the one
	// entity there is (a model with its implied entity).
	for _, b := range blocks {
		if entityOf[b] == "" && len(entities) == 1 {
			entityOf[b] = entities[0]
		}
	}
	cells := func(g period.DisplayWaterfall, ok bool) []resultsCell {
		out := make([]resultsCell, 0, cols)
		for i := 0; i < cols; i++ {
			var v *float64
			if ok {
				var r period.DisplayScalar
				if i < cols-1 && i < len(g.Components) {
					r = g.Components[i]
				} else if i == cols-1 {
					r = g.Total
				}
				if r.Computed {
					v = r.Value
				}
			}
			out = append(out, resultsAmount(v))
		}
		return out
	}
	var out []resultsLine
	for _, e := range entities {
		label := labels[e]
		if label == "" {
			label = e
		}
		if len(entities) > 1 {
			out = append(out, resultsLine{Kind: "entity", Name: e, Label: label})
		}
		for _, b := range blocks {
			if entityOf[b] != e {
				continue
			}
			g, ok := byMember["block="+b]
			out = append(out, resultsLine{Kind: "block", Name: b, Label: b, Method: methods[b], Cells: cells(g, ok)})
		}
		g, ok := byMember["entity="+e]
		total := label
		if len(entities) > 1 {
			total = resultsTotal
		}
		out = append(out, resultsLine{Kind: "total", Name: e, Label: total, Cells: cells(g, ok)})
	}
	return out
}

// heldOut reads the count of holdings a solve's note says it left out
// ("1 holding left out: …").
var heldOut = regexp.MustCompile(`^(\d[\d,]*) (holdings?) left out\b`)

// resultsScenariosOf are the scenario-based blocks' scenarios: the
// declared step's scenario table for each block (not a stress's), as the
// run named and valued them, and what that block's solve left out.
func resultsScenariosOf(b *period.DisplayBasisResults, regime string, decl valuationResultsDecl, view *period.Inspection) []resultsScenarios {
	var out []resultsScenarios
	for _, d := range b.Details {
		if d.Kind != "scenarios" || d.Stress || d.Level != "block" || d.Table == nil {
			continue
		}
		if !strings.HasPrefix(d.Node, regime+"/"+decl.scenarios+"/") && view.Aliases[regime+"/"+decl.scenarios+"/block="+d.Member] != d.Node {
			continue
		}
		sc := resultsScenarios{Block: d.Member, Label: d.Member, Heading: resultsScenarioH + " · " + d.Member}
		for _, r := range d.Table.Rows {
			v := r.Value
			c := resultsAmount(&v)
			sc.Rows = append(sc.Rows, resultsScenarioRow{Number: r.Number, Name: r.Name, Value: c.Value, Text: c.Text, Binding: r.Binding})
		}
		if n := len(sc.Rows); n > 0 {
			sc.Line = fmt.Sprintf(decl.greatest, countWord(n))
		}
		sc.Holdings = resultsHoldings(b.Nodes, d.Node+"/"+decl.excluded, decl.scenarios+"."+decl.excluded)
		out = append(out, sc)
	}
	return out
}

// resultsHoldings is what a block's solve left out as not eligible: the
// count its note gives and the market value its scalar does; "" when the
// run wrote nothing on it.
func resultsHoldings(nodes []period.NodeReadback, id, scalar string) string {
	for _, n := range nodes {
		if n.ID != id || n.NotComputed != "" {
			continue
		}
		for _, s := range n.Scalars {
			if s.Name != scalar {
				continue
			}
			if s.Value == 0 {
				return resultsNoneLeftOut
			}
			mv := reinsurance.FormatMoney(s.Value)
			for _, note := range n.Notes {
				if m := heldOut.FindStringSubmatch(note); m != nil {
					return fmt.Sprintf(resultsLeftOut, m[1]+" "+m[2], mv)
				}
			}
			return fmt.Sprintf(resultsLeftOutMV, mv)
		}
	}
	return ""
}

// resultsMissingOf is one thing not calculated, linked to the section
// where its input is entered: a setting's (the placement table's
// section), the curves' (Scenarios and rates). False when it names none
// of the figures shown (by their headings; shown nil: every figure, for a
// Results whose figures all follow from the whole close) or has no input
// on a valuation page to link to: the earlier close's sign-off, a line the
// rule cannot read.
func (s *Server) resultsMissingOf(vc *valuationCtx, c closeCause, shown []string) (resultsMissing, bool) {
	m := resultsMissing{Text: c.text}
	if !strings.HasSuffix(m.Text, ".") {
		m.Text += "."
	}
	if !c.known || shown != nil && !slices.ContainsFunc(c.results, func(r string) bool {
		return slices.ContainsFunc(shown, func(x string) bool { return strings.EqualFold(resultsLabel(r), x) })
	}) {
		return m, false
	}
	section := ""
	switch c.cause.kind {
	case "curves":
		section = vsecScenarios
	case "setting":
		for _, h := range valuationHomes {
			if (h.In == vinSetting || h.In == vinFile) && h.Key == c.cause.ref && (h.Basis == "" || h.Basis == vc.regime) {
				section = h.Section
				break
			}
		}
	}
	for _, info := range valuationSectionInfo {
		if section != "" && info.ID == section {
			m.Href, m.Link = "#/valuation/"+vc.name+"/"+section, fmt.Sprintf(resultsLinkWords, info.Title)
		}
	}
	return m, m.Href != ""
}
