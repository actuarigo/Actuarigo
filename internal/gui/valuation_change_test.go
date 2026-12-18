package gui

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// changeOf is GET /api/valuation's change for name on close ("" the
// current close), decoded, and the section's line under its title.
func changeOf(t *testing.T, s *Server, name, close string) (*valuationChange, string) {
	t.Helper()
	path := "/api/valuation?name=" + name
	if close != "" {
		path += "&close=" + close
	}
	page := reportingOK(t, s, "GET", path, nil)
	line := ""
	for _, sec := range page["sections"].([]any) {
		if m := sec.(map[string]any); m["id"] == vsecChange {
			line, _ = m["subtitle"].(string)
		}
	}
	if page["change"] == nil {
		return nil, line
	}
	raw, _ := json.Marshal(page["change"])
	var c valuationChange
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return &c, line
}

// movementsOf are a close's movements.csv rows, read here on their own.
func movementsOf(t *testing.T, dir string) []map[string]string {
	t.Helper()
	f, err := os.Open(filepath.Join(dir, period.MovementsFile))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cr := yamlx.NewCSVReader(f)
	cr.Comment = '#'
	rows, err := cr.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return period.MovementRecords(rows)
}

// checkChangeView checks a view's lines against the close's movements.csv
// rows of the total component comp of the owner (entity, or block when
// block is not ""): the earlier close's level, each step's change, the
// endpoint lines and the closing level, as Results writes amounts; each
// step's amount after is the amount before it plus its change; the steps
// in the engine's order (steps), then the total's unwind and all other
// changes where movements.csv has them; a component valued at the two
// closes only names those two lines (ends, "" for none).
func checkChangeView(t *testing.T, v changeView, rows []map[string]string, comp, entity, block string, steps []string, ends string) {
	t.Helper()
	var mine []map[string]string
	for _, r := range rows {
		if r["component"] == comp && r["unit"] == "" && r["block"] == block && (block != "" || r["entity"] == entity) {
			mine = append(mine, r)
		}
	}
	if len(mine) == 0 {
		t.Fatalf("%s: no movements for %s", v.Key, comp)
	}
	// (CL1d) The inputs no step swaps: a last line of their own, after
	// the chosen close, with no amounts.
	if n := len(v.Lines); n > 0 && v.Lines[n-1].Name == changedOtherRow {
		if l := v.Lines[n-1]; l.Kind != "quiet" || l.Label != changedOther || l.Cells[0].Text != "" || l.Cells[1].Text != "" {
			t.Errorf("%s: the other inputs' line %+v", v.Key, l)
		}
		v.Lines = v.Lines[:n-1]
	}
	var names []string
	for _, l := range v.Lines {
		names = append(names, l.Name)
	}
	want := append([]string{"opening"}, steps...)
	for _, row := range []string{"unwind", "other_endpoint"} {
		if slices.ContainsFunc(mine, func(r map[string]string) bool { return r["row"] == row }) {
			want = append(want, row)
		}
	}
	want = append(want, "closing")
	if !slices.Equal(names, want) {
		t.Fatalf("%s: lines %v, want %v", v.Key, names, want)
	}
	byRow := map[string]float64{}
	for _, r := range mine {
		x, err := yamlx.ParseFinite(r["value"])
		if err != nil {
			t.Fatal(err)
		}
		byRow[r["row"]] = x
	}
	money := func(x float64) string { return resultsAmount(&x).Text }
	// shownCents is an amount as the page shows it, in cents.
	shownCents := func(text string) float64 {
		x, err := yamlx.ParseFinite(strings.ReplaceAll(text, ",", ""))
		if err != nil {
			t.Fatalf("%s: not an amount: %q", v.Key, text)
		}
		return math.Round(x * 100)
	}
	stepsShown := 0.0
	for i, l := range v.Lines {
		switch l.Name {
		case "opening":
			if l.Kind != "total" || l.Cells[0].Text != "" || l.Cells[1].Text != money(byRow["opening"]) {
				t.Errorf("%s: the earlier close's line %+v, want %s", v.Key, l, money(byRow["opening"]))
			}
		case "closing":
			// The whole change: the chosen close's level less the earlier
			// close's (CL1b 1), and the sum of the lines between them to
			// the cent.
			// As shown, the whole change is the chosen close's amount as
			// shown less the earlier close's, and the steps as shown add
			// up to it (CL1b: the table adds up line by line).
			whole := byRow["closing"] - byRow["opening"]
			wholeShown := math.Round(byRow["closing"]*100) - math.Round(byRow["opening"]*100)
			if l.Kind != "total" || l.Cells[0].Text != money(wholeShown/100) || l.Cells[0].Value == nil || *l.Cells[0].Value != whole || l.Cells[1].Text != money(byRow["closing"]) {
				t.Errorf("%s: the chosen close's line %+v, want %s and %s", v.Key, l, money(wholeShown/100), money(byRow["closing"]))
			}
			if stepsShown != wholeShown {
				t.Errorf("%s: the steps as shown add up to %v cents, the whole change as shown is %v", v.Key, stepsShown, wholeShown)
			}
			sum := 0.0
			for _, m := range v.Lines[1:i] {
				sum += *m.Cells[0].Value
			}
			if math.Round(sum*100) != math.Round(*l.Cells[0].Value*100) {
				t.Errorf("%s: the steps add up to %v, the whole change is %v", v.Key, sum, *l.Cells[0].Value)
			}
		default:
			// The amount is movements.csv's; as shown, within a cent of it.
			x, ok := byRow[l.Name]
			if !ok || l.Cells[0].Value == nil || *l.Cells[0].Value != x || math.Abs(shownCents(l.Cells[0].Text)-x*100) > 1+1e-6 {
				t.Errorf("%s: %s's change %+v, movements.csv %v", v.Key, l.Name, l.Cells[0], x)
			}
			if ok {
				stepsShown += shownCents(l.Cells[0].Text)
			}
		}
		// The amount after a step is the amount before it plus its change.
		// The unwind's too (CL1b 1): it holds an amount.
		if l.Name == "unwind" && l.Cells[1].Value == nil {
			t.Errorf("%s: the unwind's amount after is %q", v.Key, l.Cells[1].Text)
		}
		if l.Kind == "block" && l.Cells[1].Value != nil && i > 0 {
			before := v.Lines[i-1].Cells[1].Value
			if before == nil {
				t.Errorf("%s: no amount before %s", v.Key, l.Name)
			} else if got := *before + *l.Cells[0].Value; math.Abs(got-*l.Cells[1].Value) > 1e-6*math.Max(1, math.Abs(got)) {
				t.Errorf("%s: %s: %v + %v is not %v", v.Key, l.Name, *before, *l.Cells[0].Value, *l.Cells[1].Value)
			}
		}
	}
	if ends != "" {
		u, o := v.Lines[len(v.Lines)-3], v.Lines[len(v.Lines)-2]
		if u.Label != ends+": unwind" || o.Label != ends+": all other changes" || u.Cells[1].Value == nil || u.Small != "The "+strings.ToLower(ends)+" is valued at the two closes only" {
			t.Errorf("%s: the endpoint lines %+v %+v", v.Key, u, o)
		}
	}
	if v.Foot != "The steps add up to the change in technical provisions." && v.Foot != "The steps add up to the change in statutory reserve." {
		t.Errorf("%s: the foot %q", v.Key, v.Foot)
	}
}

// closingLine is a view's line of the chosen close (the last but for
// CL1d's line of the inputs no step swaps).
func closingLine(t *testing.T, v changeView) resultsLine {
	t.Helper()
	for _, l := range v.Lines {
		if l.Name == changeRowClosing {
			return l
		}
	}
	t.Fatalf("%s: no closing line", v.Key)
	return resultsLine{}
}

// ebsSteps are EBS's steps in the engine's order, the economic step in
// two (CL1c).
var ebsSteps = []string{"model_setup", "expected", "new_business", "experience_liability", "experience_asset", "non_economic", "economic_risk_free", "economic_spreads"}

// On the EBS fixture through two closes: one close, its first close's
// sentence; the second made and run on the first unsigned, the sentence
// and its link to Results on the first; the first signed, Run this close
// (with Run); run again: the chooser (the entity's total, then its blocks
// in Results' order) and a view each whose lines are the close's
// movements.csv, each amount after a step the amount before it plus its
// change, the lapse cost's two lines where the total has them, the
// closing line Results' total, the two economic steps by the plan's
// labels and what each step changed beneath its label; the earlier close
// chosen, its first close's sentence.
func TestValuationChangeEBS(t *testing.T) {
	s, dir := valuationServer(t, false)
	if c, _ := changeOf(t, s, "ebs", ""); c == nil || c.Empty != changeFirst {
		t.Fatalf("no close: %+v", c)
	}
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	if c, line := changeOf(t, s, "ebs", ""); c == nil || c.Empty != "This is the valuation's first close, so there is nothing to compare it with." || line != "" || len(c.Views) != 0 {
		t.Fatalf("the first close: %+v %q", c, line)
	}
	reportingOK(t, s, "POST", "/api/valuation/close?name=ebs", map[string]any{"date": "2026-04-30"})
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the second run: %+v", end)
	}
	c, line := changeOf(t, s, "ebs", "")
	if c.Empty != "The 2026-01-31 close is not signed off, so the change since then is not calculated." || c.Link != closeSeeResults || c.Href != "#/valuation/ebs/results?close=2026-01-31" || c.Run || line != "2026-01-31 to 2026-04-30" {
		t.Fatalf("the earlier close unsigned: %+v %q", c, line)
	}
	signVia(t, s, "ebs", "2026-01-31", "A")
	if c, _ = changeOf(t, s, "ebs", ""); c.Empty != "Run this close to calculate the change." || !c.Run || c.Href != "" {
		t.Fatalf("not run since the earlier close was signed: %+v", c)
	}
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the third run: %+v", end)
	}
	c, line = changeOf(t, s, "ebs", "")
	if c.Empty != "" || line != "2026-01-31 to 2026-04-30" || c.Heading != "From the last close to this one" || !slices.Equal(c.Columns, []string{"Step", "Change", "Technical provisions after"}) {
		t.Fatalf("the change: %+v %q", c, line)
	}
	var keys []string
	for _, ch := range c.Choices {
		keys = append(keys, ch.Value+"="+ch.Label)
	}
	if !slices.Equal(keys, []string{"entity:reinsurer_a=reinsurer_a", "block:deal_7=deal_7", "block:general=general"}) || len(c.Views) != 3 {
		t.Fatalf("the chooser: %v, %d views", keys, len(c.Views))
	}
	idx, err := period.Scan(filepath.Join(dir, "reporting/periods"))
	if err != nil {
		t.Fatal(err)
	}
	e, _ := idx.Get("2026-04-30")
	if c.File != "movements.csv" || c.FilePath != filepath.Join(e.Dir, "movements.csv") {
		t.Errorf("the file's link: %q %q", c.File, c.FilePath)
	}
	rows := movementsOf(t, e.Dir)
	checkChangeView(t, c.Views[0], rows, "tp_entity", "reinsurer_a", "", ebsSteps, "Lapse cost")
	checkChangeView(t, c.Views[1], rows, "tp", "reinsurer_a", "deal_7", ebsSteps, "Lapse cost")
	checkChangeView(t, c.Views[2], rows, "tp", "reinsurer_a", "general", ebsSteps, "")
	// The closing line is Results' total.
	r := resultsOf(t, s, "ebs")
	last := closingLine(t, c.Views[0])
	if tp := resultsLineOf(t, r, "total", "reinsurer_a").Cells[3]; last.Cells[1].Text != tp.Text {
		t.Errorf("the closing line %s, Results' total %s", last.Cells[1].Text, tp.Text)
	}
	for _, b := range []string{"deal_7", "general"} {
		view := c.Views[slices.IndexFunc(c.Views, func(v changeView) bool { return v.Key == "block:"+b })]
		if got, want := closingLine(t, view).Cells[1].Text, resultsLineOf(t, r, "block", b).Cells[3].Text; got != want {
			t.Errorf("%s's closing line %s, Results %s", b, got, want)
		}
	}
	labels := map[string]string{}
	small := map[string]string{}
	for _, l := range c.Views[0].Lines {
		labels[l.Name], small[l.Name] = l.Label, l.Small
	}
	for name, want := range map[string]string{"opening": "2026-01-31 close, as signed off", "closing": "2026-04-30 close", "economic_risk_free": "Risk-free rate update",
		"economic_spreads": "Spread update", "model_setup": "Model and methodology changes", "expected": "Expected run-off (incl. unwind)"} {
		if labels[name] != want {
			t.Errorf("%s's label %q, want %q", name, labels[name], want)
		}
	}
	// No input differs between the two closes: a step says only what
	// differs (CL5), never the earlier close's files rolled forward.
	for name, want := range map[string]string{"expected": "The 2026-01-31 close rolled forward to 2026-04-30", "experience_liability": "",
		"experience_asset": "", "economic_risk_free": "", "economic_spreads": ""} {
		if small[name] != want {
			t.Errorf("%s's line %q, want %q", name, small[name], want)
		}
	}
	if len(c.Views[1].Bindings) != 0 {
		t.Errorf("a binding scenario unchanged said: %v", c.Views[1].Bindings)
	}
	// The earlier close chosen: its own change, from no close before it.
	if c, line = changeOf(t, s, "ebs", "2026-01-31"); c.Empty != changeFirst || line != "" {
		t.Fatalf("the earlier close chosen: %+v %q", c, line)
	}
	// The rail: Results, the Analysis of change, then the divider.
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	var ids []string
	for _, sec := range page["sections"].([]any) {
		m := sec.(map[string]any)
		id := m["id"].(string)
		if m["rule"] == true {
			id = "|" + id
		}
		ids = append(ids, id)
	}
	if !slices.Equal(ids[:3], []string{"results", "change", "|covered"}) {
		t.Errorf("the rail: %v", ids)
	}
}

// The US statutory fixture through two closes: one economic step and the
// statutory reserve as the total, the closing line Home's statutory
// reserve.
func TestValuationChangeUSStat(t *testing.T) {
	s, dir := usStatShort(t)
	// The second close's market data (its GOES files), as the first's.
	file := filepath.Join(dir, "a", "valuation.yaml")
	raw, _ := os.ReadFile(file)
	next := strings.Replace(string(raw), "    market: ../market/2026-01-31.yaml\n", "    market: ../market/2026-01-31.yaml\n  2027-01-31:\n    market: ../market/2027-01-31.yaml\n", 1)
	if next == string(raw) {
		t.Fatal("the fixture's market line moved")
	}
	if err := os.WriteFile(file, []byte(next), 0o644); err != nil {
		t.Fatal(err)
	}
	usStatSave(t, s, map[string]any{"members": map[string]any{inSetCertfied: map[string]any{"a_wl/all_other": "marked"}}})
	if end := runValuationOf(t, s, "a_stat"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	vc, err := s.valuationContext("a_stat")
	if err != nil {
		t.Fatal(err)
	}
	idx, err := period.Scan(vc.setup.Periods)
	if err != nil {
		t.Fatal(err)
	}
	first := idx.Periods[0].Date
	signVia(t, s, "a_stat", first, "A")
	next = "2027-01-31"
	reportingOK(t, s, "POST", "/api/valuation/close?name=a_stat", map[string]any{"date": next})
	if end := runValuationOf(t, s, "a_stat"); end.Error != "" {
		t.Fatalf("the second run: %+v", end)
	}
	c, line := changeOf(t, s, "a_stat", "")
	if c == nil || c.Empty != "" || line != first+" to "+next || !slices.Equal(c.Columns, []string{"Step", "Change", "Statutory reserve after"}) || len(c.Views) == 0 {
		t.Fatalf("the US statutory change: %+v %q", c, line)
	}
	if idx, err = period.Scan(vc.setup.Periods); err != nil {
		t.Fatal(err)
	}
	e, _ := idx.Get(next)
	rows := movementsOf(t, e.Dir)
	steps := []string{"model_setup", "expected", "new_business", "experience_liability", "experience_asset", "non_economic", "economic"}
	for i, ch := range c.Choices {
		entity, block, comp := strings.TrimPrefix(ch.Value, "entity:"), "", "reserve_entity"
		if b, ok := strings.CutPrefix(ch.Value, "block:"); ok {
			entity, block, comp = "", b, "reserve"
		}
		checkChangeView(t, c.Views[i], rows, comp, entity, block, steps, "")
	}
	for _, l := range c.Views[0].Lines {
		if l.Name == "economic" && (l.Label != "Economic and market changes" || l.Small != "" && l.Small != "The curve and spreads of "+next) {
			t.Errorf("the economic step: %+v", l)
		}
	}
	f, err := period.Open(vc.setup, s.modelPath(), session.Options(s.version, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.Get(next)
	if err != nil {
		t.Fatal(err)
	}
	if total, ok := s.closeTotal(vc, p); !ok || closingLine(t, c.Views[0]).Cells[1].Text != resultsAmount(&total).Text {
		t.Errorf("the closing line %+v, the statutory reserve %v", closingLine(t, c.Views[0]), total)
	}
}

// The US statutory fixture's second close with no market data of its own
// (its VM-20 scenario sets not built): its movements.csv carries no
// statutory reserve, so the section says so in one sentence, offers
// nothing, and draws no table.
func TestValuationChangeUSStatNoReserve(t *testing.T) {
	s, _ := usStatShort(t)
	usStatSave(t, s, map[string]any{"members": map[string]any{inSetCertfied: map[string]any{"a_wl/all_other": "marked"}}})
	if end := runValuationOf(t, s, "a_stat"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	vc, err := s.valuationContext("a_stat")
	if err != nil {
		t.Fatal(err)
	}
	idx, err := period.Scan(vc.setup.Periods)
	if err != nil {
		t.Fatal(err)
	}
	first := idx.Periods[0].Date
	signVia(t, s, "a_stat", first, "A")
	next := "2027-01-31"
	reportingOK(t, s, "POST", "/api/valuation/close?name=a_stat", map[string]any{"date": next})
	runValuationOf(t, s, "a_stat")
	if idx, err = period.Scan(vc.setup.Periods); err != nil {
		t.Fatal(err)
	}
	e, _ := idx.Get(next)
	for _, r := range movementsOf(t, e.Dir) {
		if (r["component"] == "reserve_entity" || r["component"] == "reserve") && r["unit"] == "" && r["value"] != "" {
			t.Fatalf("the fixture's second close carries a statutory reserve: %v", r)
		}
	}
	c, line := changeOf(t, s, "a_stat", "")
	if c == nil || c.Empty != "The steps of the change in statutory reserve were not calculated for this close." || c.Run || c.Href != "" ||
		len(c.Views) != 0 || len(c.Choices) != 0 || line != first+" to "+next {
		t.Fatalf("no statutory reserve in the close's movements: %+v %q", c, line)
	}
}

// The chooser's entries: the entity's total then its blocks, in Results'
// order (the scope, then the structure); several entities each followed
// by its blocks.
func TestValuationChangeChooser(t *testing.T) {
	st := &projection.Structure{Entities: []projection.Entity{{Name: "re", Label: "Bermuda Re"}, {Name: "life"}},
		Blocks: []projection.Block{{Name: "deal_9", Entity: "re"}, {Name: "deal_7", Entity: "re"}, {Name: "general", Entity: "life"}}}
	records := func(owners ...[2]string) []map[string]string {
		var out []map[string]string
		for _, o := range owners {
			comp := "tp"
			if o[1] == "" {
				comp = "tp_entity"
			}
			out = append(out, map[string]string{"basis": "ebs", "entity": o[0], "block": o[1], "component": comp, "row": "opening", "value": "1"},
				// A result of another component names no owner of its own.
				map[string]string{"basis": "ebs", "entity": o[0] + "/x", "component": "other", "row": "opening", "value": "1"})
		}
		return out
	}
	keys := func(os []changeOwner) []string {
		var out []string
		for _, o := range os {
			out = append(out, o.key()+"="+o.label)
		}
		return out
	}
	one := &valuationCtx{set: projection.Settings{Structure: st}}
	if got := keys(changeOwners(one, records([2]string{"re", ""}, [2]string{"re", "deal_7"}, [2]string{"re", "deal_9"}), "tp_entity", "tp")); !slices.Equal(got, []string{"entity:re=Bermuda Re", "block:deal_9=deal_9", "block:deal_7=deal_7"}) {
		t.Errorf("one entity: %v", got)
	}
	two := &valuationCtx{set: projection.Settings{Structure: st}, membersKnown: true}
	two.members.Entities, two.members.Blocks = []string{"life", "re"}, []string{"general", "deal_7", "deal_9"}
	got := keys(changeOwners(two, records([2]string{"re", ""}, [2]string{"re", "deal_7"}, [2]string{"re", "deal_9"}, [2]string{"life", ""}, [2]string{"life", "general"}), "tp_entity", "tp"))
	if !slices.Equal(got, []string{"entity:life=life", "block:general=general", "entity:re=Bermuda Re", "block:deal_7=deal_7", "block:deal_9=deal_9"}) {
		t.Errorf("two entities: %v", got)
	}
}

// A binding scenario that changed between the two closes is one line; a
// check that fails is said in words, by how much where the residual or
// the defect gives it; one that passes says the steps add up.
func TestValuationChangeBindingAndChecks(t *testing.T) {
	p, err := plan.Load(filepath.Join("../..", "regimes/ebs/plan.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	v := func(x float64) *float64 { return &x }
	rungs := []period.LadderRung{{Row: "opening"}, {Row: "economic_spreads", Name: "Spread update", Levels: []period.LadderLevel{{Component: "tp", Entity: "re", Block: "deal_7", Value: v(110)}}},
		{Row: "closing", Levels: []period.LadderLevel{{Component: "tp", Entity: "re", Block: "deal_7", Value: v(110), Residual: v(0.5)}}}}
	rec := func(comp, row, value, binding string) map[string]string {
		return map[string]string{"basis": "ebs", "entity": "re", "block": "deal_7", "component": comp, "row": row, "value": value, "binding": binding}
	}
	in := changeInput{ladder: &period.LadderReadback{Basis: "ebs", Rungs: rungs}, prior: "2026-01-31", date: "2026-04-30", entity: "tp_entity", block: "tp",
		total: "technical provisions", scenarios: "bel_sba", words: newReportingWords([]*plan.Plan{p}), plan: p,
		records: []map[string]string{rec("tp", "opening", "100", ""), rec("tp", "economic_spreads", "10", ""), rec("tp", "closing", "110", ""),
			rec("bel_sba", "opening", "90", "4"), rec("bel_sba", "closing", "95", "7")}}
	view := changeViewOf(in, changeOwner{entity: "re", block: "deal_7", label: "deal_7"})
	if !slices.Equal(view.Bindings, []string{"The binding scenario of deal_7 was scenario 4 at the 2026-01-31 close and is scenario 7 at the 2026-04-30 close."}) {
		t.Errorf("the binding scenario: %v", view.Bindings)
	}
	if view.Foot != "The steps do not add up to the change in technical provisions: they are out by 0.50." {
		t.Errorf("a residual: %q", view.Foot)
	}
	if got := changeFoot("technical provisions", v(0), defectsOf([]string{"the analysis of change for tp, block deal_7, does not reconcile by 0.25: this is a defect, report it"}, "tp", changeOwner{block: "deal_7"})); got != "The steps do not add up to the change in technical provisions: they are out by 0.25." {
		t.Errorf("a defect by an amount: %q", got)
	}
	if got := changeFoot("technical provisions", v(0), defectsOf([]string{"the analysis of change for tp, block deal_7, has no row for the rung transition x: this is a defect, report it"}, "tp", changeOwner{block: "deal_7"})); got != "The steps do not add up to the change in technical provisions." {
		t.Errorf("a defect: %q", got)
	}
	if got := changeFoot("technical provisions", v(0), defectsOf([]string{"the analysis of change for tp, block general, does not reconcile by 1: this is a defect, report it"}, "tp", changeOwner{block: "deal_7"})); got != "The steps add up to the change in technical provisions." {
		t.Errorf("another block's defect: %q", got)
	}
	// The entity sees its blocks' binding scenarios.
	if got := changeViewOf(in, changeOwner{entity: "re", label: "re"}).Bindings; len(got) != 1 {
		t.Errorf("the entity's binding scenarios: %v", got)
	}
}

// Every sentence the section can show says "close", never VP D28's
// "period" or "reporting".
func TestValuationChangeWords(t *testing.T) {
	for _, x := range []string{changeTitle, changeSubtitle, changeHeading, changeChooser, changeStepCol, changeChangeCol, changeAfterCol, changeOpening, changeClosing,
		changeFirst, changeUnsigned, changeRunFirst, changeRunning, changeAddsUp, changeOutBy, changeNotAdding, changeUnwind, changeOther, changeUnwindOf,
		changeOtherOf, changeTwoEnds, changeBinding, changeRolled, changeIssued, changeInforce, changeHoldings, changeAssumptions, changeSetup, changeRiskFree,
		changeSpreads, changeCurves, changeOtherInputs, closeSeeResults} {
		low := strings.ToLower(x)
		if strings.Contains(low, "period") || strings.Contains(low, "reporting") || strings.Contains(low, "re-run") {
			t.Errorf("%q", x)
		}
	}
}

// A step's line names the roles the ladder changed whose files differ
// between the two closes (CL5): a roll-forward of the earlier close's
// in-force or holdings files, with no file of that role differing, has no
// line; with no read-back of the differences, every changed role is said.
func TestStepWordsOnlyWhatDiffers(t *testing.T) {
	rung := period.LadderRung{Row: "experience_liability", SelectedRoles: []string{"inforce", "layout", "holdings"}, ChangedRoles: []string{"inforce", "holdings"}}
	in := changeInput{prior: "2026-01-31", date: "2026-04-30"}
	for _, c := range []struct {
		differs map[string]bool
		want    string
	}{
		{nil, "The in-force files of 2026-04-30 and the holdings files of 2026-04-30"},
		{map[string]bool{}, ""},
		{map[string]bool{"inforce": true}, "The in-force files of 2026-04-30"},
		{map[string]bool{"holdings": true, "assumptions": true}, "The holdings files of 2026-04-30"},
	} {
		in.differs = c.differs
		if got := stepWords(in, rung); got != c.want {
			t.Errorf("differs %v: %q, want %q", c.differs, got, c.want)
		}
	}
}

// TestFootShown: steps that each round to nothing on their own still add
// up, as shown, to the whole change as shown (CL1b: the table adds up line
// by line); a dash is skipped; each shown step is within a cent of its
// amount, which stays unrounded.
func TestFootShown(t *testing.T) {
	v := func(x float64) *float64 { return &x }
	cell := func(x *float64) resultsCell { return resultsAmount(x) }
	lines := []resultsLine{
		{Name: "opening", Cells: []resultsCell{{}, cell(v(1000.004))}},
		{Name: "a", Cells: []resultsCell{cell(v(0.004)), cell(v(1000.008))}},
		{Name: "b", Cells: []resultsCell{cell(nil), cell(nil)}},
		{Name: "c", Cells: []resultsCell{cell(v(0.004)), cell(v(1000.012))}},
		{Name: "closing", Cells: []resultsCell{cell(v(0.008)), cell(v(1000.012))}},
	}
	footShown(lines)
	var got []string
	for _, l := range lines {
		got = append(got, l.Cells[0].Text)
	}
	if want := []string{"", "0.01", resultsDash, "0.00", "0.01"}; !slices.Equal(got, want) {
		t.Errorf("shown %q, want %q", got, want)
	}
	if *lines[1].Cells[0].Value != 0.004 || *lines[4].Cells[0].Value != 0.008 {
		t.Error("the amounts were rounded")
	}
}
