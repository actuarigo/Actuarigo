//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The VP2c screenshots: each page, subpage and dialog, named after its
// mockup where it has one (the mockups).

// newTwoValuationsEnv is the EBS fixture with the two-valuation fixture
// (testdata/reporting/ebs_two) laid over it: the model lists life and re.
func newTwoValuationsEnv(t *testing.T) *env {
	t.Helper()
	return newModelEnv(t, "e2e_run.yaml", "projection: reporting/ebs/projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		dir := filepath.Join(td, "reporting", "ebs")
		repo, _ := filepath.Abs("../../..")
		two := filepath.Join(repo, "testdata", "reporting", "ebs_two")
		_ = filepath.WalkDir(two, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(two, path)
			raw, _ := os.ReadFile(path)
			_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755)
			return os.WriteFile(filepath.Join(dir, rel), raw, 0o644)
		})
		model := filepath.Join(dir, "projection.yaml")
		raw, _ := os.ReadFile(model)
		next := strings.Replace(string(raw), "valuations: [{name: ebs, file: reporting/setup.yaml}]", "valuations: [{name: life, file: reporting/life.yaml}, {name: re, file: reporting/re.yaml}]", 1)
		if next == string(raw) {
			t.Fatal("the fixture's valuations line moved")
		}
		_ = os.WriteFile(model, []byte(next), 0o644)
	})
}

// rowsOf are the visible rows' labels of the page's groups, by group.
func (e *env) valuationGroups() map[string][]string {
	var out map[string][]string
	e.js(`(() => { const out = {}; for (const g of document.querySelectorAll("#valuation-page .kgroup")) {
		const head = (g.querySelector(".gh") || {}).textContent || "";
		out[head] = [...g.querySelectorAll(".krowset > .row, .krowset > a.row")].map((r) => (r.querySelector(".lbl > span") || r.querySelector(".lbl") || {}).textContent || ""); }
		return out; })()`, &out)
	return out
}

// Assets and Reinvestment on the EBS fixture beside their mockups: the
// groups and rows the spec names, the phase-in listing the scenario-based
// blocks only, the subpages in both methods, a spread table's table page
// (years to maturity, a tab for each rating) saved unchanged leaving the
// rules and the table as they were; the UI02 rule and D28's words on each.
func TestValuationAssetsPages(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	rules := filepath.Join(e.td, "reporting", "ebs", "reporting", "sba_asset_rules.yaml")
	e.open("/valuation/ebs/assets")
	e.wait(`document.getElementById("page-title").textContent === "Assets" && !!document.querySelector('[data-sub="costs"]')`)
	groups := e.valuationGroups()
	for head, want := range map[string][]string{
		"Credit": {"Default and downgrade costs", "Downgrade cost phase-in"},
		"Costs":  {"Transaction costs", "Investment expense"},
		"Cash":   {"Rate cash earns", "Minimum cash share", "Maximum cash share", "Minimum cash amount", "Borrowing"},
	} {
		if strings.Join(groups[head], "|") != strings.Join(want, "|") {
			t.Errorf("Assets › %s: %v, want %v", head, groups[head], want)
		}
	}
	// The fixture's one rate for each rating reads no cost of downgrade
	// table: the phase-in is read only, saying why.
	var phaseNeeds, subtitle string
	e.js(`(document.querySelector('[data-row="setting:dd_downgrade_share"] [data-needs]') || {}).textContent || ""`, &phaseNeeds)
	e.js(`(document.querySelector("#valuation-page [data-subtitle]") || {}).textContent || ""`, &subtitle)
	if !strings.HasPrefix(phaseNeeds, "Not read") {
		t.Errorf("the phase-in under one rate for each rating reads %q", phaseNeeds)
	}
	if !strings.HasPrefix(subtitle, "Rules for the assets a block holds at the valuation date.") {
		t.Errorf("the subtitle: %q", subtitle)
	}
	var summary string
	e.js(`document.querySelector('[data-sub="costs"] .val').textContent`, &summary)
	if summary != "One rate for each rating · 2 ratings" {
		t.Errorf("the costs row says %q", summary)
	}
	valuationRuleCheck(e, "Assets")
	e.vpShot("ebs_assets")
	// The subpage, one rate for each rating (the fixture's).
	e.clickSel(`[data-sub="costs"]`)
	e.wait(`location.hash === "#/valuation/ebs/assets/costs" && document.getElementById("page-title").textContent === "Default and downgrade costs" && !!document.querySelector('[data-table="rules:replace.defaults.by_rating"]')`)
	var rateLine string
	e.js(`[...document.querySelectorAll("#valuation-page .formula")].map((x) => x.textContent).join("|")`, &rateLine)
	if !strings.Contains(rateLine, "keeps it") || strings.Contains(rateLine, "Method 1.B") {
		t.Errorf("one rate for each rating's line: %q", rateLine)
	}
	valuationRuleCheck(e, "Default and downgrade costs, one rate for each rating")
	e.vpShot("ebs_costs_rates")
	// The tables: the shipped ones by default, with the basis's lines.
	e.segIn(`[data-row="rules:replace.defaults.method"]`, "Method", "BMA tables, method 1.B")
	e.wait(`!!document.querySelector('[data-row="rules:replace.defaults.expected_loss_table"]') && !document.querySelector('[data-table="rules:replace.defaults.by_rating"]')`)
	var tables struct{ EL, Lines string }
	e.js(`(() => ({EL: document.querySelector('[data-row="rules:replace.defaults.expected_loss_table"]').textContent, Lines: [...document.querySelectorAll("#valuation-page .formula")].map((x) => x.textContent).join("|")}))()`, &tables)
	if !strings.Contains(tables.EL, "Default") || !strings.Contains(tables.Lines, "year since its purchase") || !strings.Contains(tables.Lines, "Method 1.B") {
		t.Errorf("the tables: %+v", tables)
	}
	valuationRuleCheck(e, "Default and downgrade costs, the tables")
	e.wait(`!!document.querySelector('[data-row="rules:replace.defaults.expected_loss_table"] a[data-table-default]')`)
	e.vpShot("ebs_costs_tables")
	// Back on Assets with the tables chosen (not saved yet): the phase-in
	// lists the scenario-based blocks only.
	e.clickSel(`#page-back`)
	e.wait(`document.getElementById("page-title").textContent === "Assets" && !!document.querySelector('[data-table="setting:dd_downgrade_share"]')`)
	var phase []string
	e.js(`[...document.querySelectorAll('[data-table="setting:dd_downgrade_share"] tbody tr[data-row]')].map((r) => r.dataset.row)`, &phase)
	if strings.Join(phase, ",") != "deal_7" {
		t.Errorf("the phase-in lists %v, want the scenario-based block deal_7 only", phase)
	}
	e.vpShot("ebs_assets_tables")
	e.clickSel(`#valuation-reset`)
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	// A Default cost table opens the shipped table, read only, its source
	// in the read-back, the basis's note above it.
	e.open("/valuation/ebs/assets/table:replace.defaults.expected_loss_table")
	e.wait(`document.getElementById("page-title").textContent === "Expected loss" && !!document.querySelector("[data-table-source-line]")`)
	var shipped struct {
		Source, Note, Name, Rows, Text string
		ReadOnly                       bool
	}
	e.wait(`!!document.querySelector("[data-table-shipped]")`)
	e.js(`(() => ({Source: document.querySelector("[data-table-source-line]").textContent, Note: (document.querySelector(".pbody .note") || {}).textContent || "",
		Name: document.querySelector("[data-table-name]").textContent, Rows: (document.querySelector("[data-shape-rows]").selectedOptions || [{}])[0].textContent || document.querySelector("[data-shape-rows]").textContent,
		Text: document.getElementById("main").innerText,
		ReadOnly: !!document.querySelector("fieldset.readonly[disabled]") && !document.querySelector("#btnSave:not(.hidden):not([hidden])")}))()`, &shipped)
	if shipped.Name != "BMA Sr. Unsecured Bonds, expected loss" || shipped.Rows != "Projection year" || strings.Contains(shipped.Text, "dd_sr_unsecured") {
		t.Errorf("the shipped table's name %q, rows %q (or the page names its file)", shipped.Name, shipped.Rows)
	}
	if !strings.HasPrefix(shipped.Source, "Source: Bermuda Monetary Authority") || !strings.HasPrefix(shipped.Note, yamlx.UnvettedNote) || !shipped.ReadOnly {
		t.Errorf("the shipped table's page: %+v", shipped)
	}
	e.vpShot("ebs_costs_shipped_table")
	// Reinvestment.
	e.open("/valuation/ebs/reinvestment")
	e.wait(`document.getElementById("page-title").textContent === "Reinvestment" && !!document.querySelector('[data-sub="strategy"]')`)
	groups = e.valuationGroups()
	if g := strings.Join(groups["Spreads on new purchases"], "|"); g != "Current spreads|Long-term spreads|Grade-in period" {
		t.Errorf("the spreads: %s", g)
	}
	var small string
	e.js(`document.querySelector('[data-row="rules:replace.spreads.table"] .lbl small').textContent`, &small)
	if small != "years to maturity · 4 rows · by rating" {
		t.Errorf("the current spreads' small print: %q", small)
	}
	valuationRuleCheck(e, "Reinvestment")
	e.vpShot("ebs_reinvestment")
	e.clickSel(`[data-sub="strategy"]`)
	e.wait(`document.getElementById("page-title").textContent === "Reinvestment strategy" && !!document.querySelector('[data-row="rules:replace.strategy"] select')`)
	valuationRuleCheck(e, "Reinvestment strategy")
	e.vpShot("ebs_strategy")
	// The spread table shows rating rows and tenor columns. Saving it
	// untouched keeps the files the run reads.
	e.open("/valuation/ebs/reinvestment")
	e.wait(`!!document.querySelector('[data-row="rules:replace.spreads.table"] a.chev')`)
	beforeRules, _ := os.ReadFile(rules)
	table := filepath.Join(e.td, "reporting", "ebs", "assets", "spreads.csv")
	beforeTable, _ := os.ReadFile(table)
	e.clickSel(`[data-row="rules:replace.spreads.table"] a.chev`)
	e.wait(`location.hash.endsWith("/reinvestment/table:replace.spreads.table") && document.getElementById("page-title").textContent === "Current spreads" && !!document.querySelector("[data-shape-between]")`)
	var shape struct {
		Rows, Columns   string
		Ratings, Tenors []string
	}
	e.js(`(() => ({Rows: document.querySelector("[data-shape-rows]").value, Columns: document.querySelector("[data-shape-cols]").value,
		Ratings: [...document.querySelectorAll("[data-index-cell]")].map((i) => i.value),
		Tenors: [...document.querySelectorAll("[data-col-index]")].map((i) => i.value)}))()`, &shape)
	if shape.Rows != "rating" || shape.Columns != "tenor" || len(shape.Tenors) != 4 {
		t.Errorf("the table page's shape: %+v", shape)
	}
	for _, rating := range []string{"AAA", "A", "BBB"} {
		if !slices.Contains(shape.Ratings, rating) {
			t.Errorf("no row for %s: %v", rating, shape.Ratings)
		}
	}
	var spreadNote string
	e.js(`(document.querySelector(".pbody .note") || {}).textContent || ""`, &spreadNote)
	if !strings.HasPrefix(spreadNote, yamlx.UnvettedNote) {
		t.Errorf("the spread table's page has no basis note: %q", spreadNote)
	}
	e.vpShot("ebs_current_spreads")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	afterRules, _ := os.ReadFile(rules)
	if !bytes.Equal(beforeRules, afterRules) {
		t.Errorf("saving the table unchanged changed the rules:\n%s", afterRules)
	}
	afterTable, _ := os.ReadFile(table)
	if !sameSpreadTable(t, beforeTable, afterTable) {
		t.Errorf("saving the table unchanged changed its values:\n%s\n---\n%s", beforeTable, afterTable)
	}
	e.noErrors("Assets and Reinvestment")
}

// sameSpreadTable reports whether two spread tables hold the same rows
// (numbers compared as numbers).
func sameSpreadTable(t *testing.T, a, b []byte) bool {
	t.Helper()
	read := func(raw []byte) map[string]float64 {
		out := map[string]float64{}
		for i, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			c := strings.Split(strings.TrimSpace(line), ",")
			if i == 0 || len(c) < 3 {
				continue
			}
			v, err := yamlx.ParseFinite(c[2])
			if err != nil {
				t.Fatal(err)
			}
			y, _ := yamlx.ParseFinite(c[1])
			out[c[0]+"/"+yamlx.FormatNumber(y)] = v
		}
		return out
	}
	ra, rb := read(a), read(b)
	if len(ra) != len(rb) {
		return false
	}
	for k, v := range ra {
		if rb[k] != v {
			return false
		}
	}
	return true
}

// Saving on Assets and Reinvestment: the grade-in period read only until
// a long-term table is given; a value saved and read back; Copy from
// another valuation… replaces the rules with a copy, its tables beside
// it.
func TestValuationAssetsCopy(t *testing.T) {
	e := newTwoValuationsEnv(t)
	dir := filepath.Join(e.td, "reporting", "ebs", "reporting")
	e.open("/valuation/life/reinvestment")
	e.wait(`document.getElementById("page-title").textContent === "Reinvestment"`)
	var needs string
	e.js(`(document.querySelector('[data-row="rules:replace.spreads.grade_months"] [data-needs]') || {}).textContent || ""`, &needs)
	if needs != "Each portfolio's own" {
		t.Errorf("the grade-in period with no current spreads reads %q", needs)
	}
	var foot []string
	e.js(`[...document.querySelectorAll("#frame-foot button, .frame-foot button, footer button")].map((b) => b.textContent)`, &foot)
	e.clickSel(`#valuation-copy`)
	e.wait(`!!document.querySelector("dialog [data-copy-from]")`)
	var note string
	e.js(`document.querySelector("dialog [data-copy-note]").textContent`, &note)
	if !strings.Contains(note, "every input on Assets and Reinvestment, and their tables") {
		t.Errorf("the dialog says %q", note)
	}
	valuationRuleCheck(e, "Copy from another valuation")
	e.vpShot("ebs_copy_dialog")
	if _, err := os.Stat(filepath.Join(dir, "life_sba_asset_rules.yaml")); err == nil {
		t.Fatal("a rules file was written before Copy")
	}
	e.js(`(() => { [...document.querySelectorAll("dialog button")].find((b) => b.textContent === "Copy").click(); return true; })()`, nil)
	e.wait(`!document.querySelector("dialog") && !!document.querySelector('[data-row="rules:replace.spreads.table"] a.chev')`)
	raw, err := os.ReadFile(filepath.Join(dir, "life_sba_asset_rules.yaml"))
	if err != nil || !strings.Contains(string(raw), "life_sba_asset_rules_tables/spreads.csv") {
		t.Fatalf("life's rules after the copy (%v):\n%s", err, raw)
	}
	reBefore, _ := os.ReadFile(filepath.Join(dir, "sba_asset_rules.yaml"))
	e.open("/valuation/life/assets")
	e.wait(`!!document.querySelector('[data-row="rules:replace.transaction_costs_bps"] input')`)
	e.typeIn(`[data-row="rules:replace.transaction_costs_bps"] input`, "7")
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	reAfter, _ := os.ReadFile(filepath.Join(dir, "sba_asset_rules.yaml"))
	if !bytes.Equal(reBefore, reAfter) {
		t.Fatal("saving life's copy changed re's rules")
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "life_sba_asset_rules.yaml")); !strings.Contains(string(raw), "transaction_costs_bps: 7") {
		t.Fatalf("life's rules:\n%s", raw)
	}
	e.noErrors("Copy")
}
