//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mappingFailureDetails logs the page and the structure files when a test
// fails.
func mappingFailureDetails(t *testing.T, e *env, dir string) {
	t.Helper()
	t.Cleanup(func() {
		if t.Failed() {
			var body string
			e.js(`document.body.textContent`, &body)
			t.Logf("Mapping page: %s\nBrowser errors: %v", body, e.errors)
			for _, name := range []string{"e2e_projection.yaml", "projection.yaml", "entities.yaml", "blocks.yaml", "segments.yaml"} {
				if raw, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
					t.Logf("%s:\n%s", name, raw)
				}
			}
		}
	})
}

// pickMapping sets a row's dropdown (which: entity or block) to value.
func (e *env) pickMapping(which, item, value string) {
	e.t.Helper()
	e.wait(`!!document.querySelector('[data-` + which + `-of=` + jsString(item) + `]')`)
	e.act(`(()=>{const x=document.querySelector('[data-` + which + `-of=` + jsString(item) + `]');x.value=` + jsString(value) + `;x.dispatchEvent(new Event('change',{bubbles:true}));return true})()`)
}

// saveMapping presses Save and waits until nothing is unsaved.
func (e *env) saveMapping() {
	e.t.Helper()
	e.wait(`!document.querySelector('#unsaved').classList.contains('hidden')`)
	e.act(`(()=>{document.querySelector('#btnSave').click();return true})()`)
	e.wait(quiet + ` && document.querySelector('#unsaved').classList.contains('hidden')`)
}

// mappingShape is what the page shows that should not depend on the model
// (A1): the columns, each editable row's controls, the toolbar, the notes.
type mappingShape struct {
	Columns  string
	Controls []string
	Toolbar  string
	Notes    int
	Readback bool
}

func (e *env) mappingShape() mappingShape {
	var s mappingShape
	e.js(`(()=>({
		Columns: [...document.querySelectorAll('[data-table="mapping"] thead th')].map(x=>x.textContent).join("|"),
		Controls: [...new Set([...document.querySelectorAll('[data-table="mapping"] tbody tr[data-row]:not([data-read-only])')].map(r=>r.querySelectorAll('select').length+" selects, "+r.querySelectorAll('[data-row-menu]').length+" menu"))],
		Toolbar: [...document.querySelectorAll('#mapping-toolbar select, #mapping-toolbar button')].map(x=>x.getAttribute('aria-label')||x.textContent).join("|"),
		Notes: document.querySelectorAll('#main .note').length,
		Readback: !!document.querySelector('#mapping-readback')?.textContent.includes(' across 1 entity and 1 block.'),
	}))()`, &s)
	return s
}

// The page on a one-entity model with no reporting: key and no structure
// files (Company, General, muted, "Add an entity"), and on the VB01 thin
// slice (which has the key): the same columns, controls and notes; the old
// routes land on it; the menu is on the bar either way; the UI02 rule.
func TestMappingPageWithAndWithoutReporting(t *testing.T) {
	e := newEnv(t)
	mappingFailureDetails(t, e, e.td)
	for _, old := range []string{"/structure", "/reporting/structure"} {
		e.open(old)
		e.wait(`location.hash === "#/structure/mapping" && document.querySelector('#page-title')?.textContent === "Mapping"`)
	}
	e.wait(`!!document.querySelector('.menubar [data-menu="structure"]') && !document.querySelector('.menubar [data-menu="reporting"]')`)
	e.wait(`!!document.querySelector('[data-entity-of="term"]')`)
	var first struct {
		Entity, Block string
		Muted         bool
		Add           bool
		Rows          int
	}
	e.js(`(()=>{const en=document.querySelector('[data-entity-of="term"]'), bl=document.querySelector('[data-block-of="term"]');
		return {Entity: en.selectedOptions[0].textContent, Block: bl.selectedOptions[0].textContent, Muted: en.classList.contains('blank') && bl.classList.contains('blank'),
			Add: !!document.querySelector('#add-entity'), Rows: document.querySelectorAll('[data-table="mapping"] tbody tr[data-row]').length}})()`, &first)
	if first.Entity != "Company" || first.Block != "General" || !first.Muted || !first.Add || first.Rows != 11 {
		t.Fatalf("one-entity model: %+v", first)
	}
	e.ruleCheck("Mapping, one entity, no reporting key")
	plain := e.mappingShape()
	e.screenshot("ST2a_mapping_one_entity")
	e.noErrors("mapping without reporting")

	r := newReportingFixtureEnv(t, "thin_slice")
	mappingFailureDetails(t, r, filepath.Join(r.td, "reporting", "thin_slice"))
	r.open("/structure/mapping")
	r.wait(`!!document.querySelector('[data-entity-of="wl"]') && !document.querySelector('.menubar [data-menu="reporting"]')`)
	r.ruleCheck("Mapping, thin slice")
	reported := r.mappingShape()
	if plain.Columns != "Item|Kind|Entity|Block|" || plain.Columns != reported.Columns || strings.Join(plain.Controls, ",") != strings.Join(reported.Controls, ",") ||
		strings.Join(plain.Controls, ",") != "2 selects, 1 menu" || plain.Toolbar != reported.Toolbar || plain.Notes != reported.Notes || !plain.Readback || !reported.Readback {
		t.Fatalf("the page differs with a reporting key:\nwithout %+v\nwith    %+v", plain, reported)
	}
	r.screenshot("ST2a_mapping_thin_slice")
	r.noErrors("mapping on the thin slice")
}

// Moving a product to a new block and saving writes blocks.yaml only; the
// product page reads it back.
func TestMappingMoveProductWritesBlocks(t *testing.T) {
	e := newReportingFixtureEnv(t, "thin_slice")
	dir := filepath.Join(e.td, "reporting", "thin_slice")
	mappingFailureDetails(t, e, dir)
	e.open("/structure/mapping")
	e.pickMapping("block", "term", "@new")
	e.wait(`!!document.querySelector('dialog input[aria-label="Name"]')`)
	e.act(`(()=>{const x=document.querySelector('dialog input[aria-label="Name"]');x.value='term_block';x.dispatchEvent(new Event('input',{bubbles:true}));document.querySelector('dialog button.primary').click();return true})()`)
	e.wait(`document.querySelector('[data-block-of="term"]')?.value === 'term_block'`)
	e.saveMapping()
	for name, want := range map[string]bool{"blocks.yaml": true, "entities.yaml": false, "segments.yaml": false} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if (err == nil) != want || want && !strings.Contains(string(raw), "term_block") {
			t.Fatalf("%s written %v, want %v: %s", name, err == nil, want, raw)
		}
	}
	e.open("/structure/mapping")
	e.wait(`document.querySelector('[data-block-of="term"]')?.value === 'term_block' && document.querySelector('#mapping-readback')?.textContent.startsWith('2 items across 1 entity and 2 blocks.')`)
	e.open("/product/term/valuation")
	e.wait(`document.querySelector('#product-belongs-to a.row')?.textContent.includes('term_block (pooled)')`)
	e.noErrors("moving a product")
}

// Mapping a portfolio to a block with no segment writes both files.
func TestMappingPortfolioMakesSegment(t *testing.T) {
	e := newALMEnv(t)
	mappingFailureDetails(t, e, e.td)
	p := filepath.Join(e.td, "e2e_projection.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, append(raw, []byte("structure: {blocks: blocks.yaml}\n")...), 0o644)
	os.WriteFile(filepath.Join(e.td, "blocks.yaml"), []byte("blocks:\n  - {name: general, entity: company, fungibility: pooled, lines: [preneed, term]}\n  - {name: life, entity: company, fungibility: pooled, lines: []}\n"), 0o644)
	e.open("/structure/mapping")
	e.wait(`document.querySelector('[data-block-of="treaty_b"]')?.value === '@general'`)
	e.pickMapping("block", "treaty_b", "life")
	e.wait(`document.querySelector('[data-block-of="treaty_b"]')?.value === 'life'`)
	e.saveMapping()
	blocks, _ := os.ReadFile(filepath.Join(e.td, "blocks.yaml"))
	segments, err := os.ReadFile(filepath.Join(e.td, "segments.yaml"))
	if err != nil || !strings.Contains(string(blocks), "segment: life") || !strings.Contains(string(segments), "treaty_b") {
		t.Fatalf("a portfolio to a block with no segment:\n%s\n%s %v", blocks, segments, err)
	}
	model, _ := os.ReadFile(p)
	if !strings.Contains(string(model), "segments: segments.yaml") {
		t.Fatalf("projection:\n%s", model)
	}
	e.open("/structure/mapping")
	e.wait(`document.querySelector('[data-block-of="treaty_b"]')?.value === 'life'`)
	e.ruleCheck("Mapping after mapping a portfolio")
	e.noErrors("mapping a portfolio")
}

// A product of a deal with its own assets (and its portfolio), and a
// portfolio split by its holdings' segment column, are read-only rows that
// link out.
func TestMappingReadOnlyRows(t *testing.T) {
	e := newALMEnv(t)
	mappingFailureDetails(t, e, e.td)
	os.MkdirAll(filepath.Join(e.td, "deals"), 0o755)
	os.WriteFile(filepath.Join(e.td, "deals", "deal7.yaml"), []byte("# SYNTHETIC TEST FIXTURE\ndeal: Deal 7\nassets: {kind: funds_withheld, portfolio: treaty_b}\ntreaties:\n  - {name: fw, form: modco, quota_share: 0.8, modco_rate: 0.04, allowance_pct_of_premium_by_policy_year: []}\n"), 0o644)
	p := filepath.Join(e.td, "e2e_projection.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(raw), "assumptions: liability_assumptions_term.yaml}", "assumptions: liability_assumptions_term.yaml, reinsurance: deals/deal7.yaml}", 1)), 0o644)
	e.open("/structure/mapping")
	for _, row := range []string{"product:term", "portfolio:treaty_b"} {
		sel := `document.querySelector('tr[data-row="` + row + `"]')`
		e.wait(sel + `?.hasAttribute('data-read-only') && ` + sel + `.querySelector('td.chev a')?.getAttribute('href') === '#/liabilities/deals' && ` + sel + `.textContent.includes('From deal7.yaml') && !` + sel + `.querySelector('select')`)
	}
	e.wait(`!!document.querySelector('tr[data-row="product:preneed"] select')`)
	e.ruleCheck("Mapping with a deal")
	e.screenshot("ST2a_mapping_deal")
	e.noErrors("deal rows")

	s := newALMEnv(t)
	mappingFailureDetails(t, s, s.td)
	p = filepath.Join(s.td, "e2e_projection.yaml")
	raw, _ = os.ReadFile(p)
	os.WriteFile(p, append(raw, []byte("structure: {blocks: blocks.yaml, segments: segments.yaml}\n")...), 0o644)
	os.WriteFile(filepath.Join(s.td, "blocks.yaml"), []byte("blocks:\n  - {name: general, entity: company, fungibility: pooled, segment: owned, lines: [preneed]}\n  - {name: life, entity: company, fungibility: pooled, segment: rest, lines: [term]}\n"), 0o644)
	os.WriteFile(filepath.Join(s.td, "segments.yaml"), []byte("segments:\n  - {name: owned, entity: company, portfolios: [treaty_b], where: {segment: owned}}\n  - {name: rest, entity: company, portfolios: [treaty_b], where: {segment: rest}}\n"), 0o644)
	s.open("/structure/mapping")
	sel := `document.querySelector('tr[data-row="portfolio:treaty_b"]')`
	s.wait(sel + `?.hasAttribute('data-read-only') && ` + sel + `.querySelector('td.chev a')?.getAttribute('href').startsWith('#/doc/segments/') && ` + sel + `.textContent.includes("Split by the holdings' segment column · 2 blocks") && ` + sel + `.textContent.includes('general, life')`)
	s.wait(`document.querySelector("#mapping-readback")?.textContent === "3 items across 1 entity and 2 blocks."`)
	s.screenshot("ST2a_mapping_split")
	s.noErrors("split row")
}

// Two entities: a product set to None shows under "In no entity", muted,
// and a run still runs.
func TestMappingNoneStillRuns(t *testing.T) {
	e := newEnvWith(t, `valuation_date: 2026-01-31
horizon_years: 10
time_step: monthly
lines_of_business:
  - {name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml}
  - {name: term, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml}
structure: {entities: entities.yaml, blocks: blocks.yaml}
`)
	mappingFailureDetails(t, e, e.td)
	os.WriteFile(filepath.Join(e.td, "entities.yaml"), []byte("group: {name: holdco, label: HoldCo}\nentities:\n  - {name: bermuda, label: Reinsurer A}\n  - {name: us, label: US Sub}\n"), 0o644)
	os.WriteFile(filepath.Join(e.td, "blocks.yaml"), []byte("blocks:\n  - {name: life, entity: us, fungibility: pooled, lines: [preneed, term]}\n"), 0o644)
	// The run's sensitivities name lines this model does not have.
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	os.WriteFile(run, []byte(strings.Replace(string(raw), "sensitivities: sensitivities.yaml\n", "", 1)), 0o644)
	e.open("/structure/mapping")
	e.wait(`document.querySelector('.idx .product span')?.textContent === 'HoldCo · 2 entities'`)
	e.pickMapping("entity", "term", "@none")
	e.wait(`(()=>{const rows=[...document.querySelectorAll('[data-table="mapping"] tbody tr')];const g=rows.findIndex(r=>r.dataset.groupRow==='In no entity');return g>=0 && rows.slice(g).some(r=>r.dataset.row==='product:term') && document.querySelector('[data-block-of="term"]').disabled && document.querySelector('[data-entity-of="term"]').classList.contains('blank')})()`)
	e.wait(`document.querySelector('#mapping-readback')?.textContent.includes('term is in no entity: projections run it, and valuations leave it out until it is given one.')`)
	e.saveMapping()
	raw, _ = os.ReadFile(filepath.Join(e.td, "blocks.yaml"))
	if strings.Contains(string(raw), "term") {
		t.Fatalf("term is still in a block:\n%s", raw)
	}
	e.open("/structure/mapping")
	e.wait(`document.querySelector('[data-entity-of="term"]')?.value === '@none'`)
	e.ruleCheck("Mapping with an item in no entity")
	e.screenshot("ST2a_mapping_two_entities")
	e.runFromPage(filepath.Join(filepath.Dir(e.td), "out"))
	e.noErrors("an item in no entity runs")
}

// CSV import of a changed block, Save, and the export matches the file.
func TestMappingCSVRoundTrip(t *testing.T) {
	e := newEnv(t)
	mappingFailureDetails(t, e, e.td)
	e.open("/structure/mapping")
	e.wait(`!!document.querySelector('[data-block-of="term"]')`)
	var export string
	e.js(`(async()=>{const {api}=await import('./api.js');return api.structureMappingCSV()})()`, &export)
	if !strings.HasPrefix(export, "item,kind,entity,block,set_in\n") || !strings.Contains(export, "\nterm,product,company,,\n") {
		t.Fatalf("export:\n%s", export)
	}
	changed := strings.Replace(export, "\nterm,product,company,,\n", "\nterm,product,company,imported,\n", 1)
	path := filepath.Join(e.td, "structure_mapping.csv")
	os.WriteFile(path, []byte(changed), 0o644)
	e.act(`(()=>{document.querySelector('#mapping-import').click();return true})()`)
	e.pickPath(path)
	e.wait(`document.querySelector('[data-block-of="term"]')?.value === 'imported' && !document.querySelector('#unsaved').classList.contains('hidden')`)
	e.saveMapping()
	var after string
	e.js(`(async()=>{const {api}=await import('./api.js');return api.structureMappingCSV()})()`, &after)
	if after != changed {
		t.Fatalf("export after the import:\n%s\nwant\n%s", after, changed)
	}
	// Revert drops an unsaved import.
	os.WriteFile(path, []byte(strings.Replace(changed, "\nterm,product,company,imported,\n", "\nterm,product,company,,\nnosuch,product,company,,\n", 1)), 0o644)
	e.act(`(()=>{document.querySelector('#mapping-import').click();return true})()`)
	e.pickPath(path)
	e.wait(`document.querySelector('[data-block-of="term"]')?.value === '@general' && document.querySelector('#main .note')?.textContent === '1 row was skipped: 1 names an item not in this model.'`)
	e.ruleCheck("Mapping after an import")
	e.act(`(()=>{document.querySelector('#mapping-revert').click();return true})()`)
	e.wait(`document.querySelector('[data-block-of="term"]')?.value === 'imported' && !document.querySelector('#main .note') && document.querySelector('#unsaved').classList.contains('hidden')`)
	e.noErrors("CSV round trip")
}
