//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// Shared deals (SPEC_47): Add treaty's "covers other products too?", the
// shared deal's treaty page, taking a product out, the Deals list, Join an existing
// deal, the deal's results.

// dealProjection is a model with a whole life line, a term line and an FDA
// line.
const dealProjection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
scenarios: {interest: interest_scenarios.yaml, run: 1}
lines_of_business:
  - {name: wl, product: whole_life, inforce: modelpoints_wl.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_wl.yaml, reserve_method: pv_cash_flows}
  - {name: term, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml, reserve_method: pv_cash_flows}
  - {name: fda, product: fda, inforce: modelpoints_fda.csv, inforce_layout: inforce/actuarigo_fda.yaml, assumptions: liability_assumptions_fda.yaml, reserve_method: pv_cash_flows}
`

const dealPath = "deals/closed_block_2026.yaml"

// dealLines are the model's lines as the engine reads them, by name.
func (e *env) dealLines() map[string]projection.Line {
	e.t.Helper()
	s, err := projection.LoadSettings(filepath.Join(e.td, "e2e_projection.yaml"))
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[string]projection.Line{}
	for _, l := range s.Lines {
		out[l.Name] = l
	}
	return out
}

// namesDeal reports whether a line names the deal file, and whether first.
func (e *env) namesDeal(l projection.Line) (names, first bool) {
	want := filepath.Join(e.td, dealPath)
	i := slices.Index(l.ReinsurancePaths(), want)
	return i >= 0, i == 0
}

// tick ticks (or unticks) a product in Add treaty's list.
func (e *env) tick(line string) {
	e.t.Helper()
	e.clickSel(`dialog.presets input[aria-label='Covers ` + line + `']`)
}

// tileDisabled reports whether a preset's tile is disabled.
func (e *env) tileDisabled(id string) bool {
	var d bool
	e.js(`document.querySelector("dialog.presets [data-preset='`+id+`']").disabled`, &d)
	return d
}

// createClosedBlock is test 1's deal: from whole life, term and FDA
// ticked, Funds withheld block deal, 80%, 2.5%, 4.25%, allowance whole
// life 0.02, term 0.05, FDA none.
func (e *env) createClosedBlock(check bool) {
	e.t.Helper()
	e.open("/product/wl/reinsurance")
	e.reinsOn()
	e.wait(reinsEmpty)
	e.clickSel("#reinsurance #add-treaty")
	e.wait(`!!document.querySelector("dialog.presets #cover-link")`)
	if check {
		var line string
		e.js(`document.getElementById("covers-line").textContent`, &line)
		if line != "Covers wl only · Add other products to make a deal" {
			e.t.Errorf("the covers line %q", line)
		}
	}
	e.clickSel("dialog.presets #cover-link")
	e.wait(`!!document.querySelector("dialog.presets #deal-cover")`)
	var fixed bool
	e.js(`document.querySelector("dialog.presets input[aria-label='Covers wl']").checked && document.querySelector("dialog.presets input[aria-label='Covers wl']").disabled`, &fixed)
	if !fixed {
		e.t.Error("the current product is not ticked and fixed")
	}
	e.tick("term")
	e.tick("fda")
	if check {
		var notice, covers string
		e.js(`(document.getElementById("deal-notice") || {}).textContent || ""`, &notice)
		e.js(`document.getElementById("deal-covers").textContent`, &covers)
		if notice != "YRT and retentions aren't offered because the deal includes an annuity product, which has no face amount. Add those to a life product on its own." {
			e.t.Errorf("the notice %q", notice)
		}
		if covers != "Covers 3 products: life and annuity" {
			e.t.Errorf("covers %q", covers)
		}
		// With an annuity in the deal there is no YRT choice; the
		// coinsurance choice shows its YRT tile disabled.
		var yrt bool
		e.js(`!!document.getElementById("reins-take-yrt")`, &yrt)
		if yrt {
			e.t.Error("Death claims (YRT) is offered with FDA ticked")
		}
		if !e.tileDisabled("coins_yrt") || e.tileDisabled("coins_qs") || e.tileDisabled("coins_block") {
			e.t.Error("the coinsurance tiles with FDA ticked: want only coins_yrt disabled")
		}
		e.screenshot("deal_cover_with_fda")
		e.tick("fda")
		var gone bool
		e.js(`!document.getElementById("deal-notice")`, &gone)
		e.takes("yrt")
		if !gone || e.tileDisabled("qs_yrt") || e.tileDisabled("cap") {
			e.t.Error("unticking FDA did not bring the YRT tiles back")
		}
		e.tick("fda")
		e.js(`!!document.getElementById("reins-take-yrt")`, &yrt)
		if yrt || !e.tileDisabled("coins_yrt") {
			e.t.Error("ticking FDA again did not take YRT away")
		}
	}
	e.typeIn(`dialog.presets input[aria-label='Deal name']`, "Closed block 2026")
	e.takes("modco")
	e.clickSel(`dialog.presets [data-preset='fw_block']`)
	e.wait(`!!document.getElementById("create-deal")`)
	e.typeIn(`dialog.presets input[aria-label='Share ceded']`, "0.8")
	e.typeIn(`dialog.presets [data-input='modco_rate'] input[type=text]`, "0.0425")
	e.typeIn(`dialog.presets input[aria-label='Ceding commission']`, "0.025")
	e.typeIn(`dialog.presets input[aria-label='Allowance: wl as a list']`, "0.02")
	e.typeIn(`dialog.presets input[aria-label='Allowance: term as a list']`, "0.05")
	if check {
		var foot string
		e.js(`document.getElementById("deal-foot").textContent`, &foot)
		if foot != "Saved as a shared deal and linked to: wl, term, fda" {
			e.t.Errorf("the foot %q", foot)
		}
		e.screenshot("deal_terms")
	}
	e.clickSel("#create-deal")
	e.wait(`!document.querySelector("dialog.presets") || !!document.getElementById("preset-errors").textContent`)
	var msg string
	e.js(`document.querySelector("dialog.presets") ? document.getElementById("preset-errors").textContent : ""`, &msg)
	if msg != "" {
		e.t.Fatalf("not created: %s", msg)
	}
	e.wait(`!!document.querySelector("#reinsurance [data-deal-badge]")`)
}

// 1. Create deal writes deals/closed_block_2026.yaml with deal:, one modco
// treaty and whole life's allowance as the deal's; the three lines name it
// first; term and FDA override the allowance.
func TestDealCreate(t *testing.T) {
	e := newEnvWith(t, dealProjection)
	e.createClosedBlock(true)
	text := e.readFile(dealPath)
	if !strings.Contains(text, "\ndeal: Closed block 2026\ntreaties:\n") || strings.Count(text, "- name: ") != 1 {
		t.Errorf("the deal file:\n%s", text)
	}
	block := treatyBlock(text, "funds_withheld_1")
	for _, want := range []string{"form: modco", "effective: valuation_date", "applies_to: inforce_only", "initial_ceding_commission_pct_of_ceded_reserve: 0.025", "modco_rate: 0.0425"} {
		if !strings.Contains(block, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if !regexp.MustCompile(`allowance_pct_of_premium_by_policy_year:\s*(\[0\.02\]|\n\s*- 0\.02\n)`).MatchString(block) || !regexp.MustCompile(`quota_share: 0\.8\b`).MatchString(block) {
		t.Errorf("the share or the allowance:\n%s", block)
	}
	lines := e.dealLines()
	for _, n := range []string{"wl", "term", "fda"} {
		l := lines[n]
		if names, first := e.namesDeal(lines[n]); !names || !first {
			t.Errorf("%s names the deal %v, first %v: %v", n, names, first, l.ReinsurancePaths())
		}
	}
	proj := e.readFile("e2e_projection.yaml")
	if got := len(lines["wl"].Reinsurance[0].AllowanceOverrides); got != 0 {
		t.Errorf("wl has %d overrides:\n%s", got, proj)
	}
	for _, c := range []struct{ line, value string }{{"term", "[0.05]"}, {"fda", "[]"}} {
		if _, ok := lines[c.line].Reinsurance[0].AllowanceOverrides["funds_withheld_1"]; !ok {
			t.Errorf("%s has no override:\n%s", c.line, proj)
		}
		if !strings.Contains(proj, "funds_withheld_1: "+c.value) {
			t.Errorf("no %s override %s in\n%s", c.line, c.value, proj)
		}
	}
	// The run checks it: the engine reads the deal on all three.
	e.noErrors("create deal")
}

// 2, 3, 4. Whole life's and FDA's treaty lists show the deal's treaty as a
// shared deal; the interest rate edited from FDA is the
// whole life page's after a reload. Taking FDA out keeps the file and the
// others' links; taking the last product out asks, and Keep keeps it.
func TestDealSharedTreaty(t *testing.T) {
	e := newEnvWith(t, dealProjection)
	e.createClosedBlock(false)
	var state string
	e.wait(`!!document.querySelector("#reinsurance a.row[data-item='funds_withheld_1'] .val")`)
	e.js(`document.querySelector("#reinsurance a.row[data-item='funds_withheld_1'] .val").textContent`, &state)
	if state != "Shared deal" {
		t.Errorf("the whole life row says %q", state)
	}
	e.shotReins("deal_wl_list")

	e.open("/product/fda/reinsurance")
	e.reinsOn()
	e.wait(`document.querySelector("#reinsurance a.row[data-item='funds_withheld_1'] .val")?.textContent === "Shared deal"`)
	e.shotReins("deal_fda_stack")
	e.openTreaty("funds_withheld_1")
	var page struct {
		Banner   string
		Products []string
		YRT      bool
		Rows     []string
	}
	e.js(`({ Banner: document.getElementById("deal-banner-text").textContent, Products: [...document.querySelectorAll("#deal-products [data-deal-product]")].map(c => c.textContent),
		YRT: !!document.querySelector('#treaty-page [data-seg="Form"] input[value="yrt"]'),
		Rows: [...document.querySelectorAll("#allowance-table [data-allowance-row]")].map(r => r.dataset.allowanceRow + "=" + r.querySelector("input.mono").value) })`, &page)
	if page.Banner != "Closed block 2026. Changes here apply to every product in the deal:" || strings.Join(page.Products, ",") != "wl Life,term Life,fda Annuity" {
		t.Errorf("the banner %q, products %v", page.Banner, page.Products)
	}
	if page.YRT {
		t.Error("YRT is offered in a deal with an annuity product")
	}
	if strings.Join(page.Rows, " ") != "wl=0.02 term=0.05 fda=" {
		t.Errorf("the allowance rows %v", page.Rows)
	}
	e.screenshot("deal_treaty")
	e.typeIn(`#treaty-page [data-keys~='modco_rate'] input[type=text]`, "0.045")
	if msg := e.treatySave(); msg != "" {
		t.Fatalf("not saved: %s", msg)
	}
	if b := treatyBlock(e.readFile(dealPath), "funds_withheld_1"); !strings.Contains(b, "modco_rate: 0.045\n") {
		t.Errorf("the rate:\n%s", b)
	}
	e.open("/liabilities/products")
	e.open("/product/wl/reinsurance")
	e.reinsOn()
	e.openTreaty("funds_withheld_1")
	var rate string
	e.js(`document.querySelector("#treaty-page [data-keys~='modco_rate'] input[type=text]").value`, &rate)
	if rate != "0.045" {
		t.Errorf("whole life's treaty page shows the rate %q", rate)
	}

	// 3. FDA out: its link gone, the file kept, the others still link.
	e.open("/product/fda/reinsurance")
	e.reinsOn()
	e.openTreaty("funds_withheld_1")
	e.pageMenu("Take this product out of the deal")
	e.wait(reinsEmpty)
	lines := e.dealLines()
	if names, _ := e.namesDeal(lines["fda"]); names {
		t.Error("fda still names the deal")
	}
	for _, n := range []string{"wl", "term"} {
		if names, _ := e.namesDeal(lines[n]); !names {
			t.Errorf("%s no longer names the deal", n)
		}
	}
	if _, err := os.Stat(filepath.Join(e.td, dealPath)); err != nil {
		t.Errorf("the deal's file: %v", err)
	}
	if strings.Contains(e.readFile("e2e_projection.yaml"), "funds_withheld_1: []") {
		t.Error("fda's override is still in the projection")
	}

	// 4. Term out, then whole life, the last: asked; Keep keeps the file.
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.openTreaty("funds_withheld_1")
	e.pageMenu("Take this product out of the deal")
	e.wait(reinsEmpty)
	e.open("/product/wl/reinsurance")
	e.reinsOn()
	e.openTreaty("funds_withheld_1")
	e.pageMenu("Take this product out of the deal")
	e.wait(`!!document.getElementById("deal-orphan")`)
	var ask string
	e.js(`document.getElementById("deal-orphan").textContent`, &ask)
	if ask != "No product uses Closed block 2026 now. Delete its file?" {
		t.Errorf("asked %q", ask)
	}
	e.click("dialog", "Keep")
	e.wait(`!document.getElementById("deal-orphan") && ` + reinsEmpty)
	if _, err := os.Stat(filepath.Join(e.td, dealPath)); err != nil {
		t.Errorf("Keep: %v", err)
	}
	for n, l := range e.dealLines() {
		if names, _ := e.namesDeal(l); names {
			t.Errorf("%s names the deal", n)
		}
	}
	e.noErrors("shared deal treaty")
}

// 5. Deals list: hidden with no deal; one row with three products; Delete
// deal asks, naming them; confirmed, the links and the file are gone.
func TestDealsList(t *testing.T) {
	e := newEnvWith(t, dealProjection)
	e.open("/liabilities/products")
	hidden := func() bool {
		var h bool
		e.js(`document.querySelector('.menubar .menu.full [data-item="liabilities/deals"]').classList.contains("hidden")`, &h)
		return h
	}
	e.wait(`!!document.querySelector('.menubar [data-item="liabilities/deals"]')`)
	if !hidden() {
		t.Error("Deals is in the menu of a model with no deal")
	}
	e.createClosedBlock(false)
	e.wait(`!document.querySelector('.menubar .menu.full [data-item="liabilities/deals"]').classList.contains("hidden")`)
	e.open("/liabilities/deals")
	e.wait(`!!document.querySelector("#deal-list [data-deal]")`)
	var row struct {
		Deals    int
		Products []string
		Treaty   string
		Opens    []string
	}
	e.js(`({ Deals: document.querySelectorAll("#deal-list [data-deal]").length, Products: [...document.querySelectorAll("[data-deal-products] [data-product]")].map(c => c.textContent),
		Treaty: document.querySelector('[data-deal] tr[data-treaty="funds_withheld_1"]').textContent, Opens: [...document.querySelectorAll("[data-deal] [data-open]")].map(b => b.dataset.open) })`, &row)
	if row.Deals != 1 || strings.Join(row.Products, ",") != "wl Life,term Life,fda Annuity" || row.Treaty != "funds_withheld_1Funds withheld80%—" || strings.Join(row.Opens, ",") != "wl,term,fda" {
		t.Errorf("the row %+v", row)
	}
	e.screenshot("deals_list")
	e.clickSel(`[data-delete-deal="Closed block 2026"]`)
	e.wait(`!!document.getElementById("delete-deal-note")`)
	var ask string
	e.js(`document.getElementById("delete-deal-note").textContent`, &ask)
	if ask != "Closed block 2026 is used by wl, term and fda. Delete it and remove it from all three?" {
		t.Errorf("asked %q", ask)
	}
	e.click("dialog", "Delete deal")
	e.wait(`!!document.getElementById("no-deals")`)
	if _, err := os.Stat(filepath.Join(e.td, dealPath)); !os.IsNotExist(err) {
		t.Errorf("the deal's file: %v", err)
	}
	for n, l := range e.dealLines() {
		if len(l.Reinsurance) != 0 {
			t.Errorf("%s still names %v", n, l.ReinsurancePaths())
		}
	}
	e.wait(`document.querySelector('.menubar .menu.full [data-item="liabilities/deals"]').classList.contains("hidden")`)
	e.noErrors("deals list")
}

// 6. Join an existing deal from a new term line: the deal is listed and
// joining names it first; a deal holding YRT is not listed for an FDA
// line.
func TestDealJoin(t *testing.T) {
	proj := strings.Replace(dealProjection, "assumptions: liability_assumptions_wl.yaml,", "assumptions: liability_assumptions_wl.yaml, reinsurance: [deals/closed_block_2026.yaml, deals/yrt_pool.yaml],", 1) +
		"  - {name: term2, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml}\n"
	e := newEnvWith(t, proj)
	os.MkdirAll(filepath.Join(e.td, "deals"), 0o755)
	os.WriteFile(filepath.Join(e.td, dealPath), []byte("deal: Closed block 2026\ntreaties:\n  - name: fw_closed\n    form: modco\n    quota_share: 0.8\n    modco_rate: 0.0425\n    allowance_pct_of_premium_by_policy_year: [0.02]\n"), 0o644)
	os.WriteFile(filepath.Join(e.td, "deals/yrt_pool.yaml"), []byte("deal: YRT pool\ntreaties:\n  - name: yrt_top\n    form: yrt\n    excess_of_retention: 1000000\n    rates: {table: yrt_rates_made_up.csv, scalar: 1}\n"), 0o644)
	listed := func(line string) []string {
		e.open("/product/" + line + "/reinsurance")
		e.reinsOn()
		e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
		e.clickSel("#reinsurance #add-treaty")
		e.wait(`!!document.querySelector("dialog.presets [data-preset='join']")`)
		e.clickSel("dialog.presets [data-preset='join']")
		e.wait(`!!document.getElementById("join-list")`)
		var out []string
		e.js(`[...document.querySelectorAll("#join-list [data-join-deal]")].map(d => d.dataset.joinDeal)`, &out)
		return out
	}
	if got := listed("term2"); strings.Join(got, ",") != "Closed block 2026,YRT pool" {
		t.Errorf("term2 is offered %v", got)
	}
	e.screenshot("deal_join")
	e.clickSel(`#join-list [data-join-deal="Closed block 2026"] [data-join]`)
	e.wait(`!!document.querySelector('#treaty-page[data-treaty="fw_closed"] #allowance-table [data-allowance-row="term2"]')`)
	if names, first := e.namesDeal(e.dealLines()["term2"]); !names || !first {
		t.Error("term2 does not name the deal first")
	}
	if got := listed("fda"); strings.Join(got, ",") != "Closed block 2026" {
		t.Errorf("fda is offered %v", got)
	}
	e.noErrors("join a deal")
}

// 7. After a run (term and FDA: whole life's fixture needs a
// nonforfeiture basis), Open the deal's results shows reinsurance_deals.csv's
// rows for that deal only; before one, it says to run.
// 8. The deal file and the projection, with list-valued reinsurance,
// opened and saved unchanged stay byte-identical.
func TestDealResultsAndRoundTrip(t *testing.T) {
	e := newEnvWith(t, dealProjection)
	out := filepath.Join(filepath.Dir(e.td), "out")
	os.WriteFile(filepath.Join(e.td, "e2e_run.yaml"), []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+out+"\nlines: [term, fda]\n"), 0o644)
	e.createClosedBlock(false)
	// A second deal on FDA, so the file holds another deal's rows.
	os.WriteFile(filepath.Join(e.td, "deals/second.yaml"), []byte("deal: Second\ntreaties:\n  - name: co_second\n    form: coinsurance\n    quota_share: 0.1\n    allowance_pct_of_premium_by_policy_year: []\n"), 0o644)
	p := filepath.Join(e.td, "e2e_projection.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, bytes.Replace(raw, []byte("    reinsurance:\n      - file: deals/closed_block_2026.yaml\n        allowance_overrides:\n          funds_withheld_1: []\n"),
		[]byte("    reinsurance:\n      - file: deals/closed_block_2026.yaml\n        allowance_overrides:\n          funds_withheld_1: []\n      - deals/second.yaml\n"), 1), 0o644)
	fda := e.dealLines()["fda"]
	if names := fda.ReinsurancePaths(); len(names) != 2 {
		t.Fatalf("fda names %v:\n%s", names, e.readFile("e2e_projection.yaml"))
	}

	// 8. Round trip.
	files := []string{"e2e_projection.yaml", dealPath}
	before := map[string]string{}
	for _, f := range files {
		before[f] = e.readFile(f)
	}
	e.open("/product/wl/reinsurance")
	e.reinsOn()
	e.openTreaty("funds_withheld_1")
	if msg := e.treatySave(); msg != "" {
		t.Fatalf("not saved: %s", msg)
	}
	var saved bool
	e.js(`(async () => { const { api } = await import("/api.js");
		for (const [kind, path] of [["projection", `+"`"+p+"`"+`], ["reinsurance", `+"`"+filepath.Join(e.td, dealPath)+"`"+`]]) {
			const d = await api.doc(kind, path);
			const r = await api.saveDoc({ kind, path, values: d.values });
			if (!r.saved) return false;
		}
		return true; })()`, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	for _, f := range files {
		if after := e.readFile(f); after != before[f] {
			t.Errorf("%s saved unchanged:\n%s\nwas\n%s", f, after, before[f])
		}
	}

	// 7. Before a run: run first.
	e.open("/product/wl/reinsurance")
	e.reinsOn()
	e.openTreaty("funds_withheld_1")
	e.pageMenu("Open the deal's results")
	e.wait(`!!document.getElementById("deal-no-run")`)
	e.runFromPage(out)
	e.open("/product/wl/reinsurance")
	e.reinsOn()
	e.openTreaty("funds_withheld_1")
	e.pageMenu("Open the deal's results")
	e.wait(`!!document.querySelector('[data-file="reinsurance_deals.csv"][data-filter="Closed block 2026"] table')`)
	var cells []string
	e.js(`[...document.querySelectorAll('[data-file="reinsurance_deals.csv"] tbody tr')].map(r => r.cells[0].textContent + "|" + r.cells[1].textContent)`, &cells)
	if len(cells) < 12 {
		t.Errorf("%d rows", len(cells))
	}
	for _, c := range cells {
		if c != "Closed block 2026|funds_withheld_1" {
			t.Errorf("a row %q", c)
			break
		}
	}
	if csv := readOut(t, out, "reinsurance_deals.csv"); !strings.Contains(csv, "Second,co_second") {
		t.Errorf("the run's reinsurance_deals.csv has no Second rows:\n%.400s", csv)
	}
	e.js(`(() => { document.querySelector('[data-file="reinsurance_deals.csv"]').scrollIntoView({ block: "start" }); return true; })()`, nil)
	e.screenshot("deal_results")
	e.noErrors("deal results")
}

func readOut(t *testing.T, dir, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
