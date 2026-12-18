//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Covered business, Methodology (with New close…) and Liabilities (with
// the lapse cost subpage) on the EBS fixture's valuation (VP2b): untick
// and tick the entity, save and reload; change the horizon; New close
// from Methodology, a refused date said in the dialog, then the rail on
// the new date and Scenarios and rates still reading the curves; a block
// switched to the standard approach leaves the lapse cost subpage; the
// UI02 rule and D28's words on each page.
func TestValuationFirstSections(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	setup := filepath.Join(e.td, "reporting", "ebs", "reporting", "setup.yaml")
	read := func() string { raw, _ := os.ReadFile(setup); return string(raw) }

	// Covered business: the entity ticked, its two blocks beneath it.
	e.open("/valuation/ebs/covered")
	e.wait(`document.querySelectorAll('[data-table="file:entities"] tr[data-read-only]').length === 2`)
	var blocks string
	e.js(`[...document.querySelectorAll('[data-table="file:entities"] tr[data-read-only]')].map((r) => r.textContent.replace(/\s+/g, " ").trim() + " " + r.querySelector("a").getAttribute("href")).join("|")`, &blocks)
	if blocks != "deal_7Standalone2 products› #/structure/entities|generalPooled2 products› #/structure/entities" {
		t.Fatalf("the blocks: %q", blocks)
	}
	valuationRuleCheck(e, "Covered business")
	e.vpShot("covered_business")
	// Untick: the blocks go; saved, the file lists no entity.
	e.clickSel(`[data-table="file:entities"] input[aria-label="Covered: reinsurer_a"]`)
	e.wait(`document.querySelectorAll('[data-table="file:entities"] tr[data-read-only]').length === 0`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if !strings.Contains(read(), "entities: []") {
		t.Fatalf("unticked, the file reads:\n%s", read())
	}
	e.open("/valuation/ebs/covered")
	e.wait(`document.querySelector('[data-table="file:entities"] input[aria-label="Covered: reinsurer_a"]').checked === false`)
	e.vpShot("covered_business_unticked")
	e.clickSel(`[data-table="file:entities"] input[aria-label="Covered: reinsurer_a"]`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	e.open("/valuation/ebs/covered")
	e.wait(`document.querySelector('[data-table="file:entities"] input[aria-label="Covered: reinsurer_a"]').checked === true && document.querySelectorAll('[data-table="file:entities"] tr[data-read-only]').length === 2`)
	if !strings.Contains(read(), "entities: [reinsurer_a]") && !strings.Contains(read(), "- reinsurer_a") {
		t.Fatalf("ticked again, the file reads:\n%s", read())
	}

	// Methodology: the current close's date with New close…; the horizon
	// changed, saved and read back.
	e.open("/valuation/ebs/methodology")
	e.wait(`document.querySelector("[data-close-date]").textContent === "2026-01-31" && !!document.getElementById("new-close")`)
	var small string
	e.js(`document.querySelector('[data-row="file:horizon_years"] .lbl small').textContent`, &small)
	if small != "Blank: 50 years" {
		t.Fatalf("the horizon's small print: %q", small)
	}
	valuationRuleCheck(e, "Methodology")
	e.vpShot("methodology")
	e.typeIn(`[data-row="file:horizon_years"] input`, "20")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if !strings.Contains(read(), "horizon_years: 20") {
		t.Fatalf("the horizon did not reach the file:\n%s", read())
	}
	e.open("/valuation/ebs/methodology")
	e.wait(`document.querySelector('[data-row="file:horizon_years"] input').value === "20"`)

	// New close…: the dialog pre-filled with the next quarter end; a date
	// not after the last is said in the dialog and Create does nothing;
	// a good date makes the close and the page reads it. An unsaved edit
	// (the modified ECR, on Capital) is asked about first; discarded, it
	// never reaches the new close.
	e.open("/valuation/ebs/capital")
	e.typeIn(`input[aria-label="Modified ECR: reinsurer_a"]`, "7777")
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	e.clickSel(`#rail a[href$="/methodology"]`)
	e.wait(`location.hash === "#/valuation/ebs/methodology" && !!document.getElementById("new-close")`)
	e.clickSel(`#new-close`)
	e.wait(`!!document.querySelector("dialog[open]") && document.querySelector("dialog").textContent.includes("You have changes that are not saved.")`)
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Discard").click()`, nil)
	e.wait(`document.querySelector("dialog [data-close-input]")?.value === "2026-03-31" && document.getElementById("unsaved").classList.contains("hidden")`)
	text := e.dialogText()
	for _, want := range []string{"New close · Bermuda EBS", "The last close was 2026-01-31", "The new close starts with the 2026-01-31 close's scenarios, index scenarios, curves and modified ECR. Replace them for the new date. The 2026-01-31 close and its results are kept.", "Create close"} {
		if !strings.Contains(text, want) {
			t.Errorf("the dialog lacks %q: %q", want, text)
		}
	}
	valuationRuleCheck(e, "New close")
	e.vpShot("val_new_close")
	e.typeIn(`dialog [data-close-input]`, "2025-12-31")
	e.wait(`document.querySelector("dialog [data-close-problem]").textContent === "2025-12-31 is not after the last close, 2026-01-31."`)
	e.vpShot("val_new_close_refused")
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Create close").click()`, nil)
	e.wait(`!!document.querySelector("dialog[open]") && document.querySelector("dialog [data-close-problem]").textContent.includes("not after")`)
	if entries, _ := os.ReadDir(filepath.Join(e.td, "reporting", "ebs", "reporting", "periods")); len(entries) != 0 {
		t.Fatalf("a refused date made a close: %v", entries)
	}
	e.typeIn(`dialog [data-close-input]`, "2026-03-31")
	e.wait(`document.querySelector("dialog [data-close-problem]").textContent === ""`)
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Create close").click()`, nil)
	e.wait(`!document.querySelector("dialog[open]") && document.querySelector("[data-close-date]").textContent === "2026-03-31" && document.querySelector("#rail .product").textContent.includes("close 2026-03-31")`)
	e.noErrors("New close")
	if strings.Contains(read(), "7777") || strings.Contains(read(), "2026-03-31:") {
		t.Fatalf("the discarded edit reached the new close:\n%s", read())
	}
	// Capital shows the modified ECR the new close carries (5000 from
	// the 2026-01-31 entry), with nothing unsaved.
	e.open("/valuation/ebs/capital")
	e.wait(`document.querySelector('input[aria-label="Modified ECR: reinsurer_a"]').value === "5000" && document.getElementById("unsaved").classList.contains("hidden")`)
	// Scenarios and rates reads the curves the new close starts with.
	e.open("/valuation/ebs/scenarios")
	// (VP2d: the curves are tables of the close's curves file, which this
	// fixture's closes do not name: the rows say what a blank means, under
	// the new close's date.)
	e.wait(`/2026-03-31/.test((document.querySelector("[data-subtitle]") || {}).textContent || "") && /^no scenario-based/.test(document.querySelector('[data-row="setting:sba_curve"] input').placeholder) && /^no standard approach/.test(document.querySelector('[data-row="setting:sa_curve"] input').placeholder)`)
	e.open("/valuation/ebs/methodology")
	e.wait(`document.querySelector("[data-close-date]").textContent === "2026-03-31"`)
	e.clickSel(`#new-close`)
	e.wait(`document.querySelector("dialog [data-close-input]")?.value === "2026-06-30" && document.querySelector("dialog").textContent.includes("The last close was 2026-03-31")`)
	e.js(`document.querySelector("dialog .dhead button.x").click()`, nil)

	// Liabilities: each block's method, Standalone or Pooled beneath it;
	// the lapse cost row counts the scenario-based blocks.
	e.open("/valuation/ebs/liabilities")
	e.wait(`!!document.querySelector('[data-table="setting:bel_method"]') && document.querySelector('[data-sub="lapse_cost"] .val').textContent === "1 block"`)
	var bel struct {
		Smalls  string
		Checked string
		Default string
	}
	e.js(`(() => { const t = document.querySelector('[data-table="setting:bel_method"]');
		return {Smalls: [...t.querySelectorAll("tbody tr td:first-child small")].map((s) => s.textContent).join("|"),
			Checked: [...t.querySelectorAll("tbody tr")].map((r) => (r.querySelector("input:checked") || {}).value || "-").join("|"),
			Default: [...t.querySelectorAll("label[data-blank-default]")].map((l) => l.textContent).join("|")}; })()`, &bel)
	if bel.Smalls != "Standalone|Pooled" || bel.Checked != "sba|-" || bel.Default != "Standard" {
		t.Fatalf("the methods: %+v", bel)
	}
	valuationRuleCheck(e, "Liabilities")
	e.vpShot("liabilities")
	// The subpage: one line, deal_7, its sigma and two shocks.
	e.clickSel(`[data-sub="lapse_cost"]`)
	e.wait(`location.hash === "#/valuation/ebs/liabilities/lapse_cost" && document.getElementById("page-title").textContent === "Lapse cost"`)
	var lapse struct {
		Heads string
		Rows  string
		Foot  string
	}
	e.js(`(() => { const t = document.querySelector("#valuation-page table.ctable");
		return {Heads: [...t.querySelectorAll("thead th")].map((x) => x.textContent).join("|"), Rows: [...t.querySelectorAll("tbody tr")].map((r) => r.querySelector("td").textContent + ":" + [...r.querySelectorAll("input")].map((i) => i.value || i.placeholder).join(",")).join("|"),
			Foot: (document.querySelector("[data-sub-foot]") || {}).textContent || ""}; })()`, &lapse)
	if lapse.Heads != "Block|Sigma|Lapse increase shock|Lapse decrease shock|" || lapse.Rows != "deal_7:0.1,0.25,0.2" || !strings.HasPrefix(lapse.Foot, "Each scenario-based block") {
		t.Fatalf("the lapse cost subpage: %+v", lapse)
	}
	// A blank shock shows the shipped 0.40, grayed.
	e.typeIn(`input[aria-label="Lapse increase shock: deal_7"]`, "")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	e.open("/valuation/ebs/liabilities/lapse_cost")
	e.wait(`document.querySelector('input[aria-label="Lapse increase shock: deal_7"]').value === "" && document.querySelector('input[aria-label="Lapse increase shock: deal_7"]').placeholder === "0.40"`)
	valuationRuleCheck(e, "Lapse cost")
	e.vpShot("lapse_cost")
	// deal_7 on the standard approach: its line leaves the subpage.
	e.open("/valuation/ebs/liabilities")
	e.pick(`[data-table="setting:bel_method"] tr[data-row="deal_7"]`, "Standard")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && document.querySelector('[data-sub="lapse_cost"] .val').textContent === "No blocks"`)
	e.open("/valuation/ebs/liabilities/lapse_cost")
	e.wait(`document.querySelector("[data-sub-empty]")?.textContent === "No block is on the scenario-based approach, so no block has a lapse cost." && !document.querySelector("#valuation-page table.ctable")`)
	valuationRuleCheck(e, "Lapse cost, none")
	e.vpShot("lapse_cost_none")
	e.noErrors("valuation's first sections")
}

// Two valuations on one basis, one legal entity each: each page says
// where the other's entity is valued; ticking it on one and saving moves
// it, and the other page then says so.
func TestValuationEntityMove(t *testing.T) {
	repo, _ := filepath.Abs("../../..")
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/ebs/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		dir := filepath.Join(td, "reporting", "ebs")
		if err := os.CopyFS(dir+".two", os.DirFS(filepath.Join(repo, "testdata", "reporting", "ebs_two"))); err != nil {
			t.Fatal(err)
		}
		_ = filepath.WalkDir(dir+".two", func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(dir+".two", path)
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
		if err := os.WriteFile(model, []byte(next), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	held := func(entity string) string {
		var s string
		e.js(`(document.querySelector('[data-table="file:entities"] tr[data-row="`+entity+`"] [data-held]') || {}).textContent || ""`, &s)
		return s
	}
	e.open("/valuation/life/covered")
	e.wait(`!!document.querySelector('[data-table="file:entities"] tr[data-row="reinsurer_a"]')`)
	if h := held("reinsurer_a"); h != "In re" {
		t.Fatalf("life's page says %q of Reinsurer A", h)
	}
	valuationRuleCheck(e, "Covered business, two valuations")
	e.vpShot("covered_business_two_valuations")
	e.clickSel(`[data-table="file:entities"] input[aria-label="Covered: reinsurer_a"]`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	raw, _ := os.ReadFile(filepath.Join(e.td, "reporting", "ebs", "reporting", "re.yaml"))
	if !strings.Contains(string(raw), "entities: []") {
		t.Fatalf("re's file still lists its entity:\n%s", raw)
	}
	e.open("/valuation/re/covered")
	e.wait(`document.querySelector('[data-table="file:entities"] input[aria-label="Covered: reinsurer_a"]').checked === false`)
	if h := held("reinsurer_a"); h != "In life" {
		t.Fatalf("re's page says %q of Reinsurer A after the move", h)
	}
	e.noErrors("entity move")
}
