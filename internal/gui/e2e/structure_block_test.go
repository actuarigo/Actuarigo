//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// blockModelEnv is the ALM model (preneed and term, the portfolio
// treaty_b) with two entities, a standalone block deal7 (preneed and the
// portfolio) and a pooled block life (term), and no reporting: key.
func blockModelEnv(t *testing.T) *env {
	t.Helper()
	e := newALMEnv(t)
	p := filepath.Join(e.td, "e2e_projection.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, append(raw, []byte("\nstructure: {entities: entities.yaml, blocks: blocks.yaml, segments: segments.yaml}\n")...), 0o644)
	os.WriteFile(filepath.Join(e.td, "entities.yaml"), []byte("entities:\n  - {name: bermuda, label: Reinsurer A, currency: USD}\n  - {name: us_sub, label: US Sub}\n"), 0o644)
	os.WriteFile(filepath.Join(e.td, "blocks.yaml"), []byte("blocks:\n  - {name: deal7, entity: bermuda, fungibility: standalone, segment: owned, lines: [preneed]}\n  - {name: life, entity: us_sub, fungibility: pooled, lines: [term]}\n"), 0o644)
	os.WriteFile(filepath.Join(e.td, "segments.yaml"), []byte("segments:\n  - {name: owned, entity: bermuda, portfolios: [treaty_b]}\n"), 0o644)
	return e
}

func blockFailureDetails(t *testing.T, e *env) {
	t.Helper()
	t.Cleanup(func() {
		if t.Failed() {
			var body string
			e.js(`document.body.textContent`, &body)
			t.Logf("Page: %s\nBrowser errors: %v", body, e.errors)
		}
	})
}

// The block view, opened from a block's name on Entities: its header, its
// two columns with their totals, its links to a product and a portfolio, the
// Mapping item and the Structure menu marked, "Change in Mapping" opening
// Mapping on that block; the UI02 rule holds.
func TestBlockViewFromEntities(t *testing.T) {
	e := blockModelEnv(t)
	blockFailureDetails(t, e)
	e.open("/structure/entities")
	e.wait(`!!document.querySelector('[data-table="blocks"] a[data-block-name="deal7"]')`)
	e.screenshot("ST3a_entities_block_links")
	e.clickSel(`[data-table="blocks"] a[data-block-name="deal7"]`)
	e.wait(`location.hash === "#/structure/block/deal7" && !!document.querySelector('#block-view [data-group="Assets"] a.row')`)
	var v struct {
		Title, Header, Crumb string
		Liab, Assets         []string
		LiabHeading          string
		AssetHeading         string
		LiabTotal            string
		AssetTotal           string
		LiabHref, AssetHref  string
		Menu, Rail           bool
		Buttons              []string
		Tables               int
	}
	e.js(`(()=>{const q=(s)=>document.querySelector(s), t=(s)=>q(s)?.textContent||"";
		return {Title: t('#page-title'), Header: t('#block-header'),
			Liab: [...document.querySelectorAll('#block-view [data-group="Liabilities"] a.row')].map(x=>x.textContent),
			Assets: [...document.querySelectorAll('#block-view [data-group="Assets"] a.row')].map(x=>x.textContent),
			LiabHeading: t('[data-heading="liabilities"]'), AssetHeading: t('[data-heading="assets"]'),
			LiabTotal: t('[data-total="liabilities"]'), AssetTotal: t('[data-total="assets"]'),
			LiabHref: q('#block-view [data-item="preneed"]')?.getAttribute('href')||"", AssetHref: q('#block-view [data-item="treaty_b"]')?.getAttribute('href')||"",
			Menu: q('.menubar [data-menu="structure"]').classList.contains('active') && q('.menubar [role=menuitem][data-item="structure/mapping"]')?.getAttribute('aria-current')==="page",
			Rail: q('#rail [data-section="mapping"]')?.getAttribute('aria-current')==="page",
			Buttons: [...document.querySelectorAll('#block-view ~ *, .foot button, #btnSave')].filter(x=>!x.classList.contains('hidden')).map(x=>x.textContent),
			Tables: document.querySelectorAll('#main table').length}})()`, &v)
	if v.Title != "deal7" || !strings.HasPrefix(v.Header, "Reinsurer A · USD · standalone · valuation date 31 Jan 2026 · from the in-force and holdings files") {
		t.Fatalf("title/header: %+v", v)
	}
	if len(v.Liab) != 1 || !strings.HasPrefix(v.Liab[0], "preneed") || v.LiabHeading != "Face amount" || v.LiabTotal == "" || v.LiabHref != "#/product/preneed" {
		t.Fatalf("liabilities: %+v", v)
	}
	if len(v.Assets) != 1 || v.AssetHeading != "Market value" || v.AssetTotal != "2,498,000.00" || v.AssetHref != "#/portfolio/treaty_b" || !strings.Contains(v.Assets[0], "holdings") {
		t.Fatalf("assets: %+v", v)
	}
	if !v.Menu || !v.Rail || v.Tables != 0 {
		t.Fatalf("menu or rail or a hand-built table: %+v", v)
	}
	e.ruleCheck("Block view")
	e.screenshot("ST3a_block_view")
	// To a portfolio and back.
	e.clickSel(`#block-view [data-item="treaty_b"]`)
	e.wait(`location.hash.startsWith("#/portfolio/treaty_b")`)
	e.act(`(()=>{history.back();return true})()`)
	e.wait(`location.hash === "#/structure/block/deal7" && !!document.querySelector('#block-change')`)
	e.clickSel(`#block-view [data-item="preneed"]`)
	e.wait(`location.hash.startsWith("#/product/preneed")`)
	e.open("/structure/block/deal7")
	e.wait(`!!document.querySelector('#block-change')`)
	e.clickSel(`#block-change`)
	e.wait(`location.hash === "#/structure/mapping?block=deal7" && !!document.querySelector('tr[data-open]')`)
	e.noErrors("block view")
}

// Mapping's group header, grouped by block, links to the block view; a block
// the model lacks says so.
func TestBlockViewFromMapping(t *testing.T) {
	e := blockModelEnv(t)
	blockFailureDetails(t, e)
	e.open("/structure/mapping?block=life")
	e.wait(`!!document.querySelector('tr[data-group-row] a[href="#/structure/block/life"]')`)
	e.screenshot("ST3a_mapping_block_group_link")
	e.clickSel(`tr[data-group-row] a[href="#/structure/block/life"]`)
	e.wait(`location.hash === "#/structure/block/life" && !!document.querySelector('#block-view')`)
	e.js(`document.querySelectorAll('#block-view [data-group="Liabilities"] a.row').length === 1 && document.querySelectorAll('#block-view [data-group="Assets"] a.row').length === 0 && !!document.querySelector('[data-group="Assets"]')`, nil)
	e.open("/structure/block/nothing")
	e.wait(`document.querySelector('#main')?.textContent.includes('The model has no block nothing')`)
}

// A product's "Belongs to" row, the same with and without a reporting: key,
// leading to the block view, with no "Valued under"; the holdings table's
// Block column on the model without the key.
func TestProductBelongsToWithAndWithoutReporting(t *testing.T) {
	e := blockModelEnv(t)
	blockFailureDetails(t, e)
	belongs := func(e *env, route string) string {
		e.open(route)
		e.wait(`!!document.querySelector('#product-belongs-to a.row')`)
		var text struct {
			Row, Href string
			Main      string
		}
		e.js(`(()=>({Row: document.querySelector('#product-belongs-to a.row').textContent, Href: document.querySelector('#product-belongs-to a.row').getAttribute('href'), Main: document.querySelector('#main').textContent}))()`, &text)
		if strings.Contains(text.Main, "Valued under") || strings.Contains(text.Main, "No valuation settings") {
			t.Fatalf("%s: %q", route, text.Main)
		}
		return text.Row + " -> " + text.Href
	}
	plain := belongs(e, "/product/preneed/valuation")
	if plain != "Belongs toSet on Structure › MappingReinsurer A · deal7 (standalone)› -> #/structure/block/deal7" {
		t.Fatalf("without reporting: %q", plain)
	}
	e.ruleCheck("Valuation settings, Belongs to")
	e.screenshot("ST3a_product_belongs_to")
	e.clickSel(`#product-belongs-to a.row`)
	e.wait(`location.hash === "#/structure/block/deal7"`)
	// The product page's read-back sentence no longer has the structure clause.
	e.open("/product/term/policies")
	e.wait(`!!document.querySelector('#main .kpage, #main .kgroup')`)
	e.js(`!document.querySelector('#product-structure-readback')`, nil)

	r := newReportingFixtureEnv(t, "thin_slice")
	blockFailureDetails(t, r)
	got := belongs(r, "/product/term/valuation")
	if got != "Belongs toSet on Structure › MappingCompany · General (pooled)› -> #/structure/block/general" {
		t.Fatalf("with reporting: %q", got)
	}

	// The portfolio page's "Belongs to".
	e.open("/portfolio/treaty_b")
	e.wait(`!!document.querySelector('#portfolio-belongs-to a.row')`)
	var pb string
	e.js(`document.querySelector('#portfolio-belongs-to a.row').textContent + " -> " + document.querySelector('#portfolio-belongs-to a.row').getAttribute('href')`, &pb)
	if pb != "Belongs toSet on Structure › MappingReinsurer A · deal7 (standalone)› -> #/structure/block/deal7" {
		t.Fatalf("portfolio belongs to: %q", pb)
	}
	e.screenshot("ST3a_portfolio_belongs_to")

	// The holdings table's Block column, with no reporting key.
	e.open("/assets/holdings?portfolio=treaty_b")
	e.wait(`!!document.querySelector('[data-holdings-table="treaty_b"] tbody tr') || !!document.querySelector('#holdings-table-treaty_b .tablebox p:not(:empty)') && !document.querySelector('#holdings-table-treaty_b .tablebox')?.textContent.includes('Reading')`)
	var cols []string
	e.js(`[...document.querySelectorAll('[data-holdings-table="treaty_b"] thead th')].map(x=>x.textContent)`, &cols)
	if !strings.Contains(strings.Join(cols, "|"), "Block") || strings.Contains(strings.Join(cols, "|"), "SBA") {
		t.Fatalf("holdings columns %v", cols)
	}
	e.wait(`document.querySelector('[data-holdings-table="treaty_b"] [data-block]')?.textContent === 'deal7'`)
	e.screenshot("ST3a_holdings_block_column")
	e.noErrors("belongs to")
}
