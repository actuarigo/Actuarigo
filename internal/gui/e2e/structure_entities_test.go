//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// entitiesShape is what the Entities page shows that should not depend
// on the model (A1): both tables' columns, the group row, the notes.
type entitiesShape struct {
	Entities, Blocks string
	Group            bool
	Notes            int
	Valuations       bool
}

func (e *env) entitiesShape() entitiesShape {
	var s entitiesShape
	e.js(`(()=>({
		Entities: [...document.querySelectorAll('[data-table="entities"] thead th')].map(x=>x.textContent).join("|"),
		Blocks: [...document.querySelectorAll('[data-table="blocks"] thead th')].map(x=>x.textContent).join("|"),
		Group: !!document.querySelector('#group-name'),
		Notes: document.querySelectorAll('#main .note').length,
		Valuations: /Valuation/.test(document.querySelector('#main').textContent),
	}))()`, &s)
	return s
}

// setText types value into a text cell and leaves it.
func (e *env) setText(sel, value string) {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString(sel) + `)`)
	e.act(`(()=>{const x=document.querySelector(` + jsString(sel) + `);x.value=` + jsString(value) + `;x.dispatchEvent(new Event('change',{bubbles:true}));return true})()`)
}

// entitiesFailureDetails logs the page and the structure and setup files
// when a test fails.
func entitiesFailureDetails(t *testing.T, e *env, dir string) {
	t.Helper()
	t.Cleanup(func() {
		if t.Failed() {
			var body string
			e.js(`document.body.textContent`, &body)
			t.Logf("Entities page: %s\nBrowser errors: %v", body, e.errors)
			for _, name := range []string{"e2e_projection.yaml", "projection.yaml", "entities.yaml", "blocks.yaml", "segments.yaml", "reporting/setup.yaml"} {
				if raw, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
					t.Logf("%s:\n%s", name, raw)
				}
			}
		}
	})
}

// The page on a model with no reporting: key and on the thin slice (which
// has one): the same columns, no Valuations column, no note; the UI02
// rule; #/structure/treaties is not a page.
func TestEntitiesPageWithAndWithoutReporting(t *testing.T) {
	e := newEnv(t)
	entitiesFailureDetails(t, e, e.td)
	e.open("/structure/entities")
	e.wait(`!!document.querySelector('[data-table="entities"] [data-entity-name="company"]') && !!document.querySelector('[data-table="blocks"] tbody tr[data-row]')`)
	plain := e.entitiesShape()
	e.ruleCheck("Entities, no reporting key")
	e.screenshot("ST2b_entities_one_entity")
	e.noErrors("entities without reporting")

	r := newReportingFixtureEnv(t, "thin_slice")
	entitiesFailureDetails(t, r, filepath.Join(r.td, "reporting", "thin_slice"))
	r.open("/structure/entities")
	r.wait(`!!document.querySelector('[data-table="entities"] [data-entity-name]') && !document.querySelector('.menubar [data-menu="reporting"]')`)
	reported := r.entitiesShape()
	r.ruleCheck("Entities, thin slice")
	if plain.Entities != "Entity|Jurisdiction|Year end|Currency|" || plain.Blocks != "Block|Entity|Standalone|Reinvestment strategy|Products|Portfolios|" ||
		plain != reported || plain.Valuations || !plain.Group || plain.Notes != 0 {
		t.Fatalf("the page differs with a reporting key, or has a Valuations column:\nwithout %+v\nwith    %+v", plain, reported)
	}
	r.screenshot("ST2b_entities_thin_slice")
	r.open("/structure/treaties")
	r.wait(`document.querySelector('#main')?.textContent.includes('No such page.')`)
	r.noErrors("entities on the thin slice")
}

// Renaming an entity on a model with a valuation updates the valuation's
// entity list, after the page says so and asks.
func TestEntitiesRenameUpdatesSetupScope(t *testing.T) {
	r := newReportingFixtureEnv(t, "thin_slice")
	dir := filepath.Join(r.td, "reporting", "thin_slice")
	entitiesFailureDetails(t, r, dir)
	p := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, append(raw, []byte("structure: {entities: entities.yaml, blocks: blocks.yaml}\n")...), 0o644)
	os.WriteFile(filepath.Join(dir, "entities.yaml"), []byte("# entities\ngroup: {name: holdco, label: HoldCo}\nentities:\n  - {name: bermuda, label: Reinsurer A, jurisdiction: Bermuda}\n  - {name: us, label: US Sub}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "blocks.yaml"), []byte("blocks:\n  - {name: life, entity: us, fungibility: pooled, lines: [term]}\n  - {name: wl_block, entity: bermuda, fungibility: pooled, lines: [wl]}\n"), 0o644)
	setup := filepath.Join(dir, "reporting", "setup.yaml")
	raw, _ = os.ReadFile(setup)
	os.WriteFile(setup, append(raw, []byte("entities: [bermuda] # covered\n")...), 0o644)
	r.open("/structure/entities")
	r.wait(`document.querySelector('.idx .product span')?.textContent === 'HoldCo · 2 entities'`)
	r.setText(`[data-entity-name="bermuda"]`, "reinsurer_a")
	r.wait(`!!document.querySelector('[data-entity-name="reinsurer_a"]') && document.querySelector('[data-entity-of="wl_block"]')?.value === 'reinsurer_a' && !document.querySelector('#unsaved').classList.contains('hidden')`)
	r.act(`(()=>{document.querySelector('#btnSave').click();return true})()`)
	r.wait(`document.querySelector('#structure-save-also')?.textContent === 'This also updates the valuation settings.'`)
	r.screenshot("ST2b_entities_save_dialog")
	r.act(`(()=>{document.querySelector('dialog button.primary').click();return true})()`)
	r.wait(quiet + ` && document.querySelector('#unsaved').classList.contains('hidden')`)
	text, _ := os.ReadFile(setup)
	if !strings.Contains(string(text), "entities: [reinsurer_a] # covered") {
		t.Fatalf("the setup's scope:\n%s", text)
	}
	blocks, _ := os.ReadFile(filepath.Join(dir, "blocks.yaml"))
	if !strings.Contains(string(blocks), "entity: reinsurer_a") {
		t.Fatalf("blocks.yaml:\n%s", blocks)
	}
	r.open("/structure/entities")
	r.wait(`!!document.querySelector('[data-entity-name="reinsurer_a"]')`)
	r.ruleCheck("Entities after a rename")
	r.noErrors("renaming an entity")
}

// Renaming a block that a US statutory valuation's VM-20 lists name: the
// page says it also updates the valuation settings and asks; saved, the file
// has the new name in the set and the exclusion test group, and the
// Exclusion test groups page shows the group with it.
func TestEntitiesRenameBlockUpdatesVM20Groups(t *testing.T) {
	e := blockSetsEnv(t, setsKey+groupKey)
	file := filepath.Join(e.td, usTwoFile)
	groups := func(block string) {
		t.Helper()
		e.open("/valuation/a_stat/liabilities/exclusion_groups")
		e.wait(`!!document.querySelector('` + groupsTable + ` tr[data-row="ulsg_wl"]')`)
		var row string
		e.js(`document.querySelector('`+groupsTable+` tr[data-row="ulsg_wl"]').textContent`, &row)
		if got := e.groupsRows(); !slices.Equal(got, []string{"ulsg_wl", "a_term/term"}) || !strings.Contains(row, "a_ulsg · ULSG, "+block+" · All Other") {
			t.Errorf("the exclusion test groups: %q, want ulsg_wl with %s: %q", got, block, row)
		}
	}
	groups("a_wl")
	before, _ := os.ReadFile(file)
	e.open("/structure/entities")
	e.menuPick(`[data-row-menu="block:a_wl"]`, "Rename")
	e.wait(`!!document.querySelector("dialog input")`)
	e.typeIn("dialog input", "whole_life")
	e.click("dialog", "Rename")
	e.wait(`!document.querySelector("dialog[open]") && !!document.querySelector('[data-block-name="whole_life"]')`)
	e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	e.wait(`!!document.getElementById("structure-save-also")`)
	var also string
	if e.js(`document.getElementById("structure-save-also").textContent`, &also); also != "This also updates the valuation settings." {
		t.Errorf("the dialog says %q", also)
	}
	e.click("dialog .dfoot", "Save")
	e.wait(quiet + ` && document.getElementById("unsaved").classList.contains("hidden")`)
	after, _ := os.ReadFile(file)
	// Each row in the file's own form, the name alone changed.
	want := strings.ReplaceAll(string(before), "blocks: [a_ulsg, a_wl]}", "blocks: [a_ulsg, whole_life]}")
	if strings.Count(want, "whole_life") != 2 || string(after) != want {
		t.Errorf("the valuation file after the rename:\n%s\nwant:\n%s", after, want)
	}
	groups("whole_life")
	e.noErrors("renaming a block")
}

// A block's Standalone switch, the group's name and a new block, saved.
func TestEntitiesStandaloneSaved(t *testing.T) {
	e := newEnvWith(t, `valuation_date: 2026-01-31
horizon_years: 10
time_step: monthly
lines_of_business:
  - {name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml}
  - {name: term, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml}
structure: {entities: entities.yaml, blocks: blocks.yaml}
`)
	entitiesFailureDetails(t, e, e.td)
	os.WriteFile(filepath.Join(e.td, "entities.yaml"), []byte("entities:\n  - {name: bermuda, label: Reinsurer A}\n  - {name: us, label: US Sub}\n"), 0o644)
	os.WriteFile(filepath.Join(e.td, "blocks.yaml"), []byte("# blocks\nblocks:\n  - {name: life, entity: us, fungibility: pooled, lines: [preneed, term]}\n"), 0o644)
	e.open("/structure/entities")
	e.wait(`!!document.querySelector('[data-standalone-of="life"] input')`)
	e.act(`(()=>{document.querySelector('[data-standalone-of="life"] input').click();return true})()`)
	e.wait(`document.querySelector('[data-standalone-of="life"] input')?.checked && !document.querySelector('#unsaved').classList.contains('hidden')`)
	e.setText(`#group-name`, "holdco")
	e.wait(`document.querySelector('#group-name')?.value === 'holdco' && !!document.querySelector('[data-row-menu="group"]')`)
	e.act(`(()=>{document.querySelector('#btnSave').click();return true})()`)
	e.wait(quiet + ` && document.querySelector('#unsaved').classList.contains('hidden')`)
	blocks, _ := os.ReadFile(filepath.Join(e.td, "blocks.yaml"))
	entities, _ := os.ReadFile(filepath.Join(e.td, "entities.yaml"))
	if !strings.Contains(string(blocks), "# blocks") || !strings.Contains(string(blocks), "fungibility: standalone") || !strings.Contains(string(entities), "name: holdco") {
		t.Fatalf("saved:\n%s\n%s", blocks, entities)
	}
	e.open("/structure/entities")
	e.wait(`document.querySelector('[data-standalone-of="life"] input')?.checked && document.querySelector('.idx .product span')?.textContent === 'holdco · 2 entities'`)
	// The Products count links to Mapping grouped by block, that block
	// opened.
	e.act(`(()=>{document.querySelector('tr[data-row="block:life"] a.count').click();return true})()`)
	e.wait(`location.hash === '#/structure/mapping?block=life' && document.querySelector('tr[data-open]')?.dataset.groupRow === 'life · US Sub'`)
	e.ruleCheck("Mapping opened at a block")
	e.noErrors("standalone switch")
}

// A deal with its own assets derives a block: a read-only row with its
// source and a chevron to Liabilities › Deals.
func TestEntitiesDealBlockReadOnly(t *testing.T) {
	e := newALMEnv(t)
	entitiesFailureDetails(t, e, e.td)
	os.MkdirAll(filepath.Join(e.td, "deals"), 0o755)
	os.WriteFile(filepath.Join(e.td, "deals", "deal7.yaml"), []byte("# SYNTHETIC TEST FIXTURE\ndeal: Deal 7\nassets: {kind: funds_withheld, portfolio: treaty_b}\ntreaties:\n  - {name: fw, form: modco, quota_share: 0.8, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\n"), 0o644)
	p := filepath.Join(e.td, "e2e_projection.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(raw), "assumptions: liability_assumptions_term.yaml}", "assumptions: liability_assumptions_term.yaml, reinsurance: deals/deal7.yaml}", 1)), 0o644)
	e.open("/structure/entities")
	sel := `document.querySelector('[data-table="blocks"] tr[data-read-only]')`
	e.wait(sel + ` && ` + sel + `.querySelector('td.chev a')?.getAttribute('href') === '#/liabilities/deals' && ` + sel + `.textContent.includes('From deal7.yaml') && !` + sel + `.querySelector('select, input') && !` + sel + `.querySelector('[data-row-menu]')`)
	e.wait(`!!document.querySelector('[data-table="blocks"] tr[data-row]:not([data-read-only]) [data-standalone-of]')`)
	e.ruleCheck("Entities with a deal")
	e.screenshot("ST2b_entities_deal")
	e.noErrors("deal block row")
}

// Removing the entity a projection selects alone saves (nothing refuses
// it): the dialog says the projection will run nothing, the run file
// keeps the name, and the projection page says it selects nothing.
func TestEntitiesRemoveLeavesProjectionSelectingNothing(t *testing.T) {
	run := "projection: ../projection.yaml\nentities: [bermuda]\nnonforfeiture: none\nfinancials: none\nout: ../out_p6\n"
	var dir string
	r := newModelEnv(t, "e2e_run.yaml", "projection: reporting/thin_slice/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		dir = filepath.Join(td, "reporting", "thin_slice")
		p := filepath.Join(dir, "projection.yaml")
		raw, _ := os.ReadFile(p)
		os.WriteFile(p, append(raw, []byte("structure: {entities: entities.yaml, blocks: blocks.yaml}\n")...), 0o644)
		os.WriteFile(filepath.Join(dir, "entities.yaml"), []byte("entities:\n  - {name: bermuda, label: Reinsurer A}\n  - {name: us, label: US Sub}\n"), 0o644)
		os.WriteFile(filepath.Join(dir, "blocks.yaml"), []byte("blocks:\n  - {name: life, entity: us, fungibility: pooled, lines: [term]}\n  - {name: wl_block, entity: bermuda, fungibility: pooled, lines: [wl]}\n"), 0o644)
		os.MkdirAll(filepath.Join(dir, "projections"), 0o755)
		os.WriteFile(filepath.Join(dir, "projections", "p6.yaml"), []byte(run), 0o644)
	})
	entitiesFailureDetails(t, r, dir)
	r.open("/structure/entities")
	r.wait(`!!document.querySelector('[data-entity-name="bermuda"]')`)
	r.act(`(()=>{document.querySelector('[data-entity-name="bermuda"]').closest('tr').querySelector('button.more').click();return true})()`)
	r.wait(`!!document.querySelector('.kmenu[data-menu="row-menu"]')`)
	r.act(`(()=>{[...document.querySelectorAll('.kmenu[data-menu="row-menu"] button')].find(b=>b.textContent.trim()==='Remove').click();return true})()`)
	r.wait(`!document.querySelector('[data-entity-name="bermuda"]') && !document.querySelector('#unsaved').classList.contains('hidden')`)
	r.act(`(()=>{document.querySelector('#btnSave').click();return true})()`)
	r.wait(`(document.querySelector('#structure-save-also')?.textContent || '').includes('Projection p6 runs only bermuda, so it will run nothing until it is given another entity, block or product.')`)
	r.act(`(()=>{document.querySelector('dialog button.primary').click();return true})()`)
	r.wait(quiet + ` && document.querySelector('#unsaved').classList.contains('hidden')`)
	if text, _ := os.ReadFile(filepath.Join(dir, "entities.yaml")); strings.Contains(string(text), "bermuda") {
		t.Fatalf("entities.yaml still names bermuda:\n%s", text)
	}
	if text, _ := os.ReadFile(filepath.Join(dir, "projections", "p6.yaml")); string(text) != run {
		t.Fatalf("the run file was rewritten:\n%s", text)
	}
	r.open("/projection/p6/liabilities")
	r.wait(`(document.querySelector('#scope-readback')?.textContent || '').includes('bermuda is no longer in the model, so it selects nothing.')`)
	r.ruleCheck("the projection page on a selection whose entity is gone")
	r.noErrors("removing the entity a projection selects alone")
}

// New product leaves a projection on an entity as it is (no lines beside
// its entities, so it keeps following Structure › Mapping); a projection
// of every product names the others, as before.
func TestNewProductLeavesEntityProjection(t *testing.T) {
	byEntity := "projection: ../projection.yaml\nentities: [bermuda]\nnonforfeiture: none\nfinancials: none\nout: ../out_p6\n"
	var dir string
	r := newModelEnv(t, "e2e_run.yaml", "projection: reporting/thin_slice/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		dir = filepath.Join(td, "reporting", "thin_slice")
		p := filepath.Join(dir, "projection.yaml")
		raw, _ := os.ReadFile(p)
		os.WriteFile(p, append(raw, []byte("structure: {entities: entities.yaml, blocks: blocks.yaml}\n")...), 0o644)
		os.WriteFile(filepath.Join(dir, "entities.yaml"), []byte("entities:\n  - {name: bermuda, label: Reinsurer A}\n  - {name: us, label: US Sub}\n"), 0o644)
		os.WriteFile(filepath.Join(dir, "blocks.yaml"), []byte("blocks:\n  - {name: life, entity: us, fungibility: pooled, lines: [term]}\n  - {name: wl_block, entity: bermuda, fungibility: pooled, lines: [wl]}\n"), 0o644)
		os.MkdirAll(filepath.Join(dir, "projections"), 0o755)
		os.WriteFile(filepath.Join(dir, "projections", "p6.yaml"), []byte(byEntity), 0o644)
		os.WriteFile(filepath.Join(dir, "projections", "all.yaml"), []byte("projection: ../projection.yaml\nnonforfeiture: none\nfinancials: none\nout: ../out_all\n"), 0o644)
	})
	entitiesFailureDetails(t, r, dir)
	r.newProduct("term", "term_two")
	r.wait(quiet)
	if text, _ := os.ReadFile(filepath.Join(dir, "projections", "p6.yaml")); string(text) != byEntity {
		t.Errorf("the entity projection was rewritten:\n%s", text)
	}
	if text, _ := os.ReadFile(filepath.Join(dir, "projections", "all.yaml")); !strings.Contains(string(text), "lines:") || strings.Contains(string(text), "term_two") {
		t.Errorf("the projection of every product does not name the others:\n%s", text)
	}
	r.noErrors("New product beside an entity projection")
}
