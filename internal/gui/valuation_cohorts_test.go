package gui

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// closePagesPage is GET /api/valuation for name on close ("" the current
// close): its sections' ids (a section under another "<under>>" before
// its id) and its pages under Results, decoded.
func closePagesPage(t *testing.T, s *Server, name, close string) (ids []string, cohorts cohortsPage, disclosures disclosuresPage, found bool) {
	t.Helper()
	path := "/api/valuation?name=" + name
	if close != "" {
		path += "&close=" + close
	}
	page := reportingOK(t, s, "GET", path, nil)
	for _, sec := range page["sections"].([]any) {
		m := sec.(map[string]any)
		id := m["id"].(string)
		if u, _ := m["under"].(string); u != "" {
			id = u + ">" + id
		}
		ids = append(ids, id)
	}
	pages, ok := page["pages"].(map[string]any)
	if !ok {
		return ids, cohorts, disclosures, false
	}
	for key, into := range map[string]any{vsecCohorts: &cohorts, vsecDisclosures: &disclosures} {
		raw, _ := json.Marshal(pages[key])
		if err := json.Unmarshal(raw, into); err != nil {
			t.Fatal(err)
		}
	}
	return ids, cohorts, disclosures, true
}

// closePagesDir is the valuation's close date's folder.
func closePagesDir(t *testing.T, modelDir, closes, date string) string {
	t.Helper()
	idx, err := period.Scan(filepath.Join(modelDir, "valuations", closes))
	if err != nil {
		t.Fatal(err)
	}
	e, ok := idx.Get(date)
	if !ok {
		t.Fatalf("no close %s in %s", date, closes)
	}
	return e.Dir
}

// fileAmount is a file's amount as the pages write it: thousands
// separated, a blank or zero a dash.
func fileAmount(t *testing.T, text string) string {
	t.Helper()
	if text == "" {
		return resultsDash
	}
	x, err := yamlx.ParseFinite(text)
	if err != nil {
		t.Fatalf("not an amount: %q", text)
	}
	if x == 0 {
		return resultsDash
	}
	return resultsAmount(&x).Text
}

// lineTexts are a line's cells as the page writes them.
func lineTexts(l cohortsLine) []string {
	var out []string
	for _, c := range l.Cells {
		out = append(out, c.Text)
	}
	return out
}

// The two-entity model's December valuation at its June close: Cohorts
// and Disclosures indented under Results, before the Analysis of change's
// place; a row per cohort of contracts issued, each its file's row in
// words and amounts, the blocks in Structure's order, each block's and
// the entity's totals its reconciliation's closing; the Show line every
// block then each block; each row opening Results on its cohort; the
// table of reinsurance held its file's held rows with their total; the
// March close chosen, its own cohorts, each row opening Results on that
// close.
func TestCohortsPage(t *testing.T) {
	r := ifrs17ClosesOf(t)
	ids, c, _, ok := closePagesPage(t, r.two, "dec_ifrs17", "")
	if !ok {
		t.Fatal("no pages under Results")
	}
	if len(ids) < 4 || !slices.Equal(ids[:3], []string{"results", "results>cohorts", "results>disclosures"}) {
		t.Errorf("the rail: %v", ids)
	}
	if c.Empty != "" || c.Table == nil || c.Show != "Show" || c.Search != "Search cohorts" {
		t.Fatalf("the cohorts: %+v", c)
	}
	var choices []string
	for _, ch := range c.Choices {
		choices = append(choices, ch.Value+"="+ch.Label)
	}
	if !slices.Equal(choices, []string{"=Every block", "block=dec_life&entity=dec_co=dec_life", "block=dec_deal&entity=dec_co=dec_deal"}) {
		t.Errorf("the Show line: %v", choices)
	}
	if c.Table.Heading != "Cohorts at 2026-06-30" || !slices.Equal(c.Table.Columns, []string{"Block", "Product", "Issue year", "Profitability", "Present value of future cash flows",
		"Risk adjustment", "Contractual service margin", "Loss component", "Liability for remaining coverage"}) {
		t.Errorf("the table: %q %v", c.Table.Heading, c.Table.Columns)
	}
	dir := closePagesDir(t, r.twoDir, "dec_closes", "2026-06-30")
	checkCohortLines(t, c, dir, "dec_ifrs17", "", []string{"dec_life", "dec_deal"})
	recon := readFileRows(t, filepath.Join(dir, compile.IFRS17ReconciliationFile))
	checkTotal(t, c.Table.Lines, recon, "block", "dec_co", "dec_life", "issued", 3)
	checkTotal(t, c.Table.Lines, recon, "block", "dec_co", "dec_deal", "issued", 3)
	checkTotal(t, c.Table.Lines, recon, "entity", "dec_co", "", "issued", 3)
	if c.Foot == nil || c.Foot.Text != "A row opens Results on that cohort." || c.Foot.Term != "" {
		t.Errorf("the line beneath: %+v", c.Foot)
	}
	// Reinsurance held.
	if c.Held == nil || c.Held.Heading != "Reinsurance held at 2026-06-30" || !slices.Equal(c.Held.Columns, []string{"Treaty", "Issue year", "Present value of future cash flows",
		"Risk adjustment", "Contractual service margin", "Loss-recovery component", "Reinsurance held for remaining coverage"}) {
		t.Fatalf("the held table: %+v", c.Held)
	}
	var held []map[string]string
	for _, row := range readFileRows(t, filepath.Join(dir, compile.IFRS17GroupsFile)) {
		if row["held"] == "yes" {
			held = append(held, row)
		}
	}
	if len(held) == 0 || len(c.Held.Lines) != len(held)+1 {
		t.Fatalf("held lines %d, file rows %d", len(c.Held.Lines), len(held))
	}
	for i, row := range held {
		l := c.Held.Lines[i]
		want := []string{row["issue_year"]}
		for _, col := range []string{"fcf_current", "ra", "csm", compile.IFRS17LossRecovery, "lrc"} {
			want = append(want, fileAmount(t, row[col]))
		}
		if l.Label != row["block"] || !slices.Equal(lineTexts(l), want) || l.Href != "#/valuation/dec_ifrs17/results?"+(url.Values{"entity": {"dec_co"}, "treaty": {row["block"]}}).Encode() {
			t.Errorf("held line %d: %+v, want %s %v", i, l, row["block"], want)
		}
	}
	checkTotal(t, c.Held.Lines, recon, "entity", "dec_co", "", "held", 1)

	// The March close chosen: its own cohorts, opening Results on it.
	_, c, _, _ = closePagesPage(t, r.two, "dec_ifrs17", "2026-03-31")
	if c.Table == nil || c.Table.Heading != "Cohorts at 2026-03-31" {
		t.Fatalf("the March close: %+v", c)
	}
	checkCohortLines(t, c, closePagesDir(t, r.twoDir, "dec_closes", "2026-03-31"), "dec_ifrs17", "2026-03-31", []string{"dec_life", "dec_deal"})
}

// checkCohortLines checks the table's cohort lines against the close's
// file: one per row of contracts issued, in the blocks' order, each its
// block, product (All products for a block by whole block), issue year,
// profitability and amounts, drawn under Every block and its block,
// searched by its four place columns and opening Results on it (on close,
// "" the current one).
func checkCohortLines(t *testing.T, c cohortsPage, dir, name, close string, blocks []string) {
	t.Helper()
	var rows []map[string]string
	for _, b := range blocks {
		for _, row := range readFileRows(t, filepath.Join(dir, compile.IFRS17GroupsFile)) {
			if row["held"] != "yes" && row["block"] == b {
				rows = append(rows, row)
			}
		}
	}
	var lines []cohortsLine
	for _, l := range c.Table.Lines {
		if l.Kind == "block" {
			lines = append(lines, l)
		}
	}
	if len(rows) == 0 || len(lines) != len(rows) {
		t.Fatalf("%d cohort lines, the file has %d", len(lines), len(rows))
	}
	for i, row := range rows {
		l := lines[i]
		product := row["product"]
		if product == "" {
			product = "All products"
		}
		want := []string{product, row["issue_year"], row["profitability"]}
		for _, col := range []string{"fcf_current", "ra", "csm", "loss_component", "lrc"} {
			want = append(want, fileAmount(t, row[col]))
		}
		q := url.Values{"entity": {row["entity"]}, "block": {row["block"]}, "cohort": {row["cohort"]}}
		if close != "" {
			q.Set("close", close)
		}
		if l.Label != row["block"] || !slices.Equal(lineTexts(l), want) || !slices.Equal(l.Shows, []string{"", url.Values{"entity": {row["entity"]}, "block": {row["block"]}}.Encode()}) ||
			l.Find != strings.Join([]string{row["block"], product, row["issue_year"], row["profitability"]}, " ") || l.Href != "#/valuation/"+name+"/results?"+q.Encode() {
			t.Errorf("line %d: %+v, want %s %v", i, l, row["block"], want)
		}
	}
}

// checkTotal checks the level's totals line (kind total, its label the
// block's or entity's name) against the reconciliation's closing: the
// measurement's present value, risk adjustment and margin, the loss
// component and the remaining coverage with it; skip its cells before the
// amounts.
func checkTotal(t *testing.T, lines []cohortsLine, recon []map[string]string, level, entity, block, coverage string, skip int) {
	t.Helper()
	label := entity
	if block != "" {
		label = block
	}
	i := slices.IndexFunc(lines, func(l cohortsLine) bool { return l.Kind == "total" && l.Name == level+":"+entity+"/"+block })
	if i < 0 {
		t.Fatalf("no totals line for %s %s/%s", level, entity, block)
	}
	l := lines[i]
	// The closing of each table is its last row for the level, read here
	// from the file's rows.
	closing := func(table string) map[string]string {
		rows := fileRows(recon).with(map[string]string{"level": level, "entity": entity, "block": block, "coverage": coverage, "table": table})
		if len(rows) == 0 {
			return nil
		}
		return rows[len(rows)-1]
	}
	m, rc := closing(compile.IFRS17Reconcile101), closing(compile.IFRS17Reconcile100)
	if m == nil || rc == nil || m["row"] != compile.RowClosing || rc["row"] != compile.RowClosing {
		t.Fatalf("no closing for %s %s/%s", level, entity, block)
	}
	a, _ := yamlx.ParseFinite(rc["lrc_excluding_loss_component"])
	b, _ := yamlx.ParseFinite(rc["loss_component"])
	want := []string{fileAmount(t, m["pv_future_cash_flows"]), fileAmount(t, m["risk_adjustment"]), fileAmount(t, m["csm"]), fileAmount(t, rc["loss_component"]), fileAmount(t, fmt.Sprintf("%.6f", a+b))}
	if got := lineTexts(l)[skip:]; l.Label != label || !slices.Equal(got, want) || l.Href != "" {
		t.Errorf("%s %s/%s totals %v (%q), want %v", level, entity, block, got, l.Label, want)
	}
	if level == "block" && !slices.Equal(l.Shows, []string{url.Values{"entity": {entity}, "block": {block}}.Encode()}) || level == "entity" && coverage == "issued" && !slices.Equal(l.Shows, []string{""}) {
		t.Errorf("%s %s/%s totals drawn under %v", level, entity, block, l.Shows)
	}
}

// The March valuation's block by whole block: each cohort's product All
// products, and the line beneath saying what that means with its link to
// Covered business; no reinsurance held, so no held table.
func TestCohortsWholeBlock(t *testing.T) {
	r := ifrs17ClosesOf(t)
	_, c, _, _ := closePagesPage(t, r.two, "mar_ifrs17", "")
	if c.Table == nil {
		t.Fatalf("the cohorts: %+v", c)
	}
	checkCohortLines(t, c, closePagesDir(t, r.twoDir, "mar_closes", "2026-09-30"), "mar_ifrs17", "", []string{"mar_life"})
	if f := c.Foot; f == nil || f.Term != "All products:" || f.Words != "the block's cohorts are by whole block, chosen on" || f.Link != "Covered business" ||
		f.Href != "#/valuation/mar_ifrs17/covered" || f.After != "." {
		t.Errorf("the line beneath: %+v", f)
	}
	if c.Held != nil {
		t.Errorf("a close with no reinsurance held draws a held table: %+v", c.Held)
	}
}

// The December valuation's Disclosures at its June close: the For line
// (the entity, its blocks beneath it, the treaty under Reinsurance held);
// for the entity the five tables, each line its files' row; for a block
// that recognized no contracts in the period, no such table; for the
// treaty reinsurance held's own rows in the engine's words; the March
// close chosen, its own.
func TestDisclosuresPage(t *testing.T) {
	r := ifrs17ClosesOf(t)
	_, _, d, _ := closePagesPage(t, r.two, "dec_ifrs17", "")
	if d.Empty != "" || d.For != "For" {
		t.Fatalf("the disclosures: %+v", d)
	}
	var choices []string
	for _, ch := range d.Choices {
		choices = append(choices, fmt.Sprintf("%s=%s/%v/%v", ch.Value, ch.Label, ch.Indent, ch.Heading))
	}
	if !slices.Equal(choices, []string{"entity=dec_co=dec_co/false/false", "block=dec_life&entity=dec_co=dec_life/true/false", "block=dec_deal&entity=dec_co=dec_deal/true/false",
		"=Reinsurance held/false/true", "entity=dec_co&treaty=coins_term_50=coins_term_50/true/false"}) {
		t.Errorf("the For line: %v", choices)
	}
	dir := closePagesDir(t, r.twoDir, "dec_closes", "2026-06-30")
	recon, disc := readFileRows(t, filepath.Join(dir, compile.IFRS17ReconciliationFile)), readFileRows(t, filepath.Join(dir, compile.IFRS17DisclosuresFile))
	view := func(key string) disclosuresView {
		i := slices.IndexFunc(d.Views, func(v disclosuresView) bool { return v.Key == key })
		if i < 0 {
			t.Fatalf("no view %s", key)
		}
		return d.Views[i]
	}
	headings := func(v disclosuresView) []string {
		var out []string
		for _, tb := range v.Tables {
			out = append(out, tb.Heading)
		}
		return out
	}
	five := []string{"Remaining coverage and incurred claims, from the prior close to this one", "Insurance revenue", "Contracts initially recognized in the period",
		"Contractual service margin expected to be recognized", "Risk adjustment"}
	if got := headings(view("entity=dec_co")); !slices.Equal(got, five) {
		t.Errorf("the entity's tables: %v", got)
	}
	if got := headings(view("block=dec_life&entity=dec_co")); !slices.Equal(got, five) {
		t.Errorf("dec_life's tables: %v", got)
	}
	if got := headings(view("block=dec_deal&entity=dec_co")); !slices.Equal(got, slices.Delete(slices.Clone(five), 2, 3)) {
		t.Errorf("dec_deal's tables (no contracts recognized): %v", got)
	}
	checkDisclosures(t, view("entity=dec_co"), recon, disc, "entity", "dec_co", "", "issued")
	checkDisclosures(t, view("block=dec_life&entity=dec_co"), recon, disc, "block", "dec_co", "dec_life", "issued")
	held := view("entity=dec_co&treaty=coins_term_50")
	if got := headings(held); !slices.Equal(got, []string{"Remaining coverage and incurred claims, from the prior close to this one", "Reinsurance result", "Contractual service margin expected to be recognized", "Risk adjustment"}) {
		t.Errorf("the treaty's tables: %v", got)
	}
	checkDisclosures(t, held, recon, disc, "treaty", "dec_co", "coins_term_50", "held")
	if l := held.Tables[0]; l.Columns[1] != "Remaining coverage without the loss-recovery component" || l.Line != compile.IFRS17HeldSignText {
		t.Errorf("the treaty's reconciliation: %v %q", l.Columns, l.Line)
	}
	// The March close chosen.
	_, _, d, _ = closePagesPage(t, r.two, "dec_ifrs17", "2026-03-31")
	dir = closePagesDir(t, r.twoDir, "dec_closes", "2026-03-31")
	checkDisclosures(t, d.Views[0], readFileRows(t, filepath.Join(dir, compile.IFRS17ReconciliationFile)), readFileRows(t, filepath.Join(dir, compile.IFRS17DisclosuresFile)), "entity", "dec_co", "", "issued")
}

// checkDisclosures checks a view's tables against the files' rows of the
// level: the reconciliation's steps with an amount (each its three
// columns and their total, Closing the total line); each disclosure item of the sections a
// table reads (its amount, or its words: a method, the confidence level).
func checkDisclosures(t *testing.T, v disclosuresView, recon, disc []map[string]string, level, entity, block, coverage string) {
	t.Helper()
	mine := func(rows []map[string]string) []map[string]string {
		var out []map[string]string
		for _, r := range rows {
			if r["level"] == level && r["entity"] == entity && r["block"] == block && r["coverage"] == coverage {
				out = append(out, r)
			}
		}
		return out
	}
	// The steps: a step with no amount is not drawn (walk 23), Opening
	// and Closing always are.
	var steps []map[string]string
	for _, r := range mine(recon) {
		if r["table"] != compile.IFRS17Reconcile100 {
			continue
		}
		moved := false
		for _, col := range []string{"lrc_excluding_loss_component", "loss_component", "liability_for_incurred_claims"} {
			x, _ := yamlx.ParseFinite(r[col])
			moved = moved || x != 0
		}
		if moved || r["row"] == compile.RowOpening || r["row"] == compile.RowClosing {
			steps = append(steps, r)
		}
	}
	rec := v.Tables[0]
	if len(rec.Lines) != len(steps) || len(steps) == 0 {
		t.Fatalf("%s %s: %d steps, the file has %d", level, entity+block, len(rec.Lines), len(steps))
	}
	for i, r := range steps {
		l := rec.Lines[i]
		var want []string
		sum := 0.0
		for _, col := range []string{"lrc_excluding_loss_component", "loss_component", "liability_for_incurred_claims"} {
			want = append(want, fileAmount(t, r[col]))
			x, _ := yamlx.ParseFinite(r[col])
			sum += x
		}
		want = append(want, fileAmount(t, fmt.Sprintf("%.6f", sum)))
		var got []string
		for _, c := range l.Cells {
			got = append(got, c.Text)
		}
		kind := "block"
		if r["row"] == compile.RowClosing {
			kind = "total"
		}
		if l.Label != r["row"] || !slices.Equal(got, want) || l.Kind != kind {
			t.Errorf("%s %s step %d: %+v, want %s %v", level, entity+block, i, l, r["row"], want)
		}
	}
	// Each disclosure item: in one of the tables, on a line of its label.
	shown := map[string][]string{}
	for _, tb := range v.Tables[1:] {
		for _, l := range tb.Lines {
			for _, c := range l.Cells {
				shown[l.Name] = append(shown[l.Name], c.Text)
			}
		}
	}
	n := 0
	for _, r := range mine(disc) {
		if strings.HasPrefix(r["section"], "Insurance finance income or expenses") {
			continue // not one of the page's tables
		}
		n++
		// The close's words for a treaty's products, reworded (engineWords).
		want := strings.ReplaceAll(r["note"], "the treaty's lines", "the treaty's products")
		if r["value"] != "" {
			want = fileAmount(t, r["value"])
			if r["item"] == "Confidence level" {
				x, _ := yamlx.ParseFinite(r["value"])
				want = shareWord(x)
			}
		}
		if !slices.Contains(shown[r["item"]], want) {
			t.Errorf("%s %s: %s / %s shows %v, want %q", level, entity+block, r["section"], r["item"], shown[r["item"]], want)
		}
	}
	if n == 0 {
		t.Errorf("%s %s: no disclosure rows", level, entity+block)
	}
}

// No word the two pages show names an engine key, or says group,
// portfolio, unit or line (the Terms): every label, heading, choice and
// line beneath, on each close of both valuations.
// lineWord is "line" or "lines" as a word, in any case.
var lineWord = regexp.MustCompile(`(?i)\blines?\b`)

func TestClosePagesWords(t *testing.T) {
	r := ifrs17ClosesOf(t)
	var said []string
	for _, c := range []struct{ name, close string }{{"dec_ifrs17", ""}, {"dec_ifrs17", "2026-03-31"}, {"mar_ifrs17", ""}} {
		_, co, d, _ := closePagesPage(t, r.two, c.name, c.close)
		said = append(said, co.Show, co.Search)
		choices := func(xs []resultsChoice) {
			for _, x := range xs {
				said = append(said, x.Label)
			}
		}
		choices(co.Choices)
		choices(d.Choices)
		for _, tb := range []*cohortsTable{co.Table, co.Held} {
			if tb == nil {
				continue
			}
			said = append(said, tb.Heading)
			said = append(said, tb.Columns...)
			for _, l := range tb.Lines {
				said = append(said, l.Label, l.Small)
				for _, cell := range l.Cells[:len(l.Cells)-5] {
					said = append(said, cell.Text)
				}
			}
		}
		if co.Foot != nil {
			said = append(said, co.Foot.Text, co.Foot.Term, co.Foot.Words, co.Foot.Link)
		}
		for _, v := range d.Views {
			said = append(said, v.Empty)
			for _, tb := range v.Tables {
				said = append(said, tb.Heading, tb.Line)
				said = append(said, tb.Columns...)
				for _, l := range tb.Lines {
					said = append(said, l.Label, l.Small)
					for i, cell := range l.Cells {
						if !tb.Numeric[i+1] {
							said = append(said, cell.Text)
						}
					}
				}
			}
		}
	}
	for _, s := range said {
		rest := ifrs17TwoEntitiesNames.ReplaceAllString(s, "")
		if k := engineKey.FindString(rest); k != "" {
			t.Errorf("%q names the engine key %s", s, k)
		}
		low := " " + strings.ToLower(s) + " "
		for _, bad := range []string{" group", "portfolio", " unit ", " units "} {
			if strings.Contains(low, bad) {
				t.Errorf("%q says %q", s, strings.TrimSpace(bad))
			}
		}
		if w := lineWord.FindString(s); w != "" {
			t.Errorf("%q says %q", s, w)
		}
	}
}

// EBS has no pages under Results: its rail is unchanged.
func TestClosePagesNotOnEBS(t *testing.T) {
	s, _ := valuationServer(t, false)
	ids, _, _, found := closePagesPage(t, s, "ebs", "")
	if found || slices.ContainsFunc(ids, func(id string) bool {
		return strings.Contains(id, vsecCohorts) || strings.Contains(id, vsecDisclosures)
	}) {
		t.Errorf("EBS: %v, pages %v", ids, found)
	}
}

// Every basis with pages under Results has Results (the closes strip the
// pages draw is Results'; valuationPage reads it only for those).
func TestClosePagesHaveResults(t *testing.T) {
	for regime := range closePagesDecls {
		if _, ok := valuationResultsDecls[regime]; !ok {
			t.Errorf("%s has pages under Results but no Results", regime)
		}
	}
}
