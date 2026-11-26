//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func structureFailureDetails(t *testing.T, e *env) {
	t.Helper()
	t.Cleanup(func() {
		if t.Failed() {
			var body string
			e.js(`document.body.textContent`, &body)
			t.Logf("Structure page: %s\nBrowser errors: %v", body, e.errors)
			for _, name := range []string{"e2e_projection.yaml", "e2e_run.yaml", "entities.yaml", "blocks.yaml", "segments.yaml"} {
				if raw, err := os.ReadFile(filepath.Join(e.td, name)); err == nil {
					t.Logf("Structure failure input %s:\n%s", name, raw)
				}
			}
		}
	})
}

func structureQuiet(t *testing.T, e *env, where string) {
	t.Helper()
	reportingRuleCheck(e, where)
	e.wait(`!document.querySelector('#structure-check .tag') && document.querySelectorAll('[data-column-hint]').length<=1 && !document.querySelector('#main').innerText.includes('A file column is read when present') && !document.querySelector('#btnSave').disabled && !document.querySelector('#btnSave').classList.contains('hidden')`)
}

// Keep the setup's declared package path valid in this browser's isolated copy.
func structureBasisFixture(t *testing.T, e *env) {
	t.Helper()
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(filepath.Dir(e.td), "regimes"), os.DirFS(filepath.Join(repo, "regimes"))); err != nil {
		t.Fatal(err)
	}
}

func TestStructureHoldingsStrayAndSBACategory(t *testing.T) {
	e := newALMEnv(t)
	structureBasisFixture(t, e)
	structureFailureDetails(t, e)
	p := filepath.Join(e.td, "e2e_projection.yaml")
	raw, _ := os.ReadFile(p)
	raw = []byte(strings.Replace(string(raw), "layout: builtin:legacy_holdings", "layout: assets/structure_format.yaml", 1) + "\nvaluations: [{name: ebs, file: reporting/thin_slice/reporting/setup.yaml}]\nstructure: {blocks: blocks.yaml, segments: segments.yaml}\n")
	os.WriteFile(p, raw, 0o644)
	os.WriteFile(filepath.Join(e.td, "blocks.yaml"), []byte("blocks:\n  - {name: general, entity: company, fungibility: pooled, segment: owned, lines: [preneed, term]}\n"), 0o644)
	os.WriteFile(filepath.Join(e.td, "segments.yaml"), []byte("segments:\n  - {name: owned, entity: company, portfolios: [treaty_b], where: {segment: owned}}\n"), 0o644)
	format := "name: Structure holdings\nrecord: bond_holdings\nfile: {type: delimited, delimiter: ',', header: true}\nfields:\n"
	for _, key := range []string{"asset_id", "coupon_type", "par", "book_value", "market_value", "coupon_rate", "frequency", "maturity_date", "index", "spread", "segment", "sba_category"} {
		format += "  " + key + ": {column: " + key + "}\n"
	}
	os.WriteFile(filepath.Join(e.td, "assets", "structure_format.yaml"), []byte(format), 0o644)
	holdings := filepath.Join(e.td, "assets", "asset_inforce.csv")
	raw, _ = os.ReadFile(holdings)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	lines[0] += ",segment,sba_category"
	for i := 1; i < len(lines); i++ {
		if i == 1 {
			lines[i] += ",owned,acceptable"
		} else {
			lines[i] += ",stray,"
		}
	}
	os.WriteFile(holdings, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	holdingsBefore, err := os.ReadFile(holdings)
	if err != nil {
		t.Fatal(err)
	}
	segmentsPath := filepath.Join(e.td, "segments.yaml")
	segmentsBefore, err := os.ReadFile(segmentsPath)
	if err != nil {
		t.Fatal(err)
	}
	checkFacts := func(where string) {
		t.Helper()
		var structure struct {
			Findings []struct{ Text string }
			Segments []struct {
				Name  string
				Where map[string]string
			}
		}
		e.js(`(async()=>{const {api}=await import('./api.js');return api.structure()})()`, &structure)
		strayFinding := false
		ownedSelection := false
		for _, finding := range structure.Findings {
			if strings.Contains(finding.Text, "B2") && strings.Contains(finding.Text, "is in no segment") {
				strayFinding = true
			}
		}
		for _, segment := range structure.Segments {
			if segment.Name == "owned" && segment.Where["segment"] == "owned" {
				ownedSelection = true
			}
		}
		if !strayFinding || !ownedSelection {
			t.Fatalf("%s: engine structure facts lost: %+v", where, structure)
		}
		type holdingFact struct {
			ID          string
			Blocks      []string
			SBACategory string `json:"sba_category"`
		}
		var table struct {
			Rows              []holdingFact
			Error             string
			Reporting         bool
			SBACategoryMapped bool `json:"sba_category_mapped"`
		}
		e.js(`(async()=>{const {api}=await import('./api.js');return api.holdingsTable('treaty_b')})()`, &table)
		var mapped, stray *holdingFact
		for i := range table.Rows {
			switch table.Rows[i].ID {
			case "B1":
				mapped = &table.Rows[i]
			case "B2":
				stray = &table.Rows[i]
			}
		}
		if table.Error != "" || !table.Reporting || !table.SBACategoryMapped || mapped == nil || stray == nil {
			t.Fatalf("%s: holdings facts unavailable: %+v", where, table)
		}
		if len(mapped.Blocks) != 1 || mapped.Blocks[0] != "general" || mapped.SBACategory != "acceptable" {
			t.Fatalf("%s: mapped holding changed: %+v", where, mapped)
		}
		if len(stray.Blocks) != 0 {
			t.Fatalf("%s: invented an assignment for the stray holding: %+v", where, stray)
		}
	}
	e.open("/structure/mapping")
	e.wait(`document.querySelector('#page-title')?.textContent==='Mapping' && document.querySelector('#main .note.muted')?.textContent==='3 holdings are in no segment and 1 portfolio\'s segments do not add up to it, so a run stops.'`)
	structureQuiet(t, e, "Mapping with a stray holding")
	checkFacts("on Mapping")
	e.act(`(()=>{const x=document.querySelector('[data-block-of="term"]');x.value='@new';x.dispatchEvent(new Event('change',{bubbles:true}));return true})()`)
	e.wait(`!!document.querySelector('dialog input[aria-label="Name"]')`)
	e.act(`(()=>{const x=document.querySelector('dialog input[aria-label="Name"]');x.value='term_block';x.dispatchEvent(new Event('input',{bubbles:true}));document.querySelector('dialog button.primary').click();return true})()`)
	e.wait(`document.querySelector('[data-block-of="term"]')?.value==='term_block'`)
	e.act(`(()=>{document.querySelector('#btnSave').click();return true})()`)
	e.wait(quiet + ` && document.querySelector('#unsaved').classList.contains('hidden')`)
	e.open("/structure/mapping")
	e.wait(`document.querySelector('[data-block-of="term"]')?.value==='term_block' && document.querySelector('#main .note.muted')`)
	structureQuiet(t, e, "Mapping with a stray holding after save and reload")
	checkFacts("after save and reload")
	for path, before := range map[string][]byte{holdings: holdingsBefore, segmentsPath: segmentsBefore} {
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("Structure save changed holdings or segment source %s: %v\n%s", path, err, after)
		}
	}
	for i := 0; i < 2; i++ {
		e.open("/assets/holdings")
		e.wait(`document.querySelector('tr[data-asset="B2"] [data-block]')?.textContent==='none' && !document.querySelector('tr[data-asset="B2"] [data-block] .tag')`)
		e.wait(`document.querySelector('tr[data-asset="B1"] [data-block]')?.textContent==='general' && document.querySelector('tr[data-asset="B1"] [data-sba-category]')?.textContent==='Acceptable'`)
	}
	reportingRuleCheckIn(e, "holdings with reporting on", "[data-holdings-table] [data-block], [data-holdings-table] [data-sba-category]")
	e.screenshot("VB02_1c_holdings_structure")
	e.noErrors("holding block and category saved and reloaded")
}
