//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Reinsurance section on the kit (UI01_4c): the treaty file row, the
// treaties as list rows with a sub-page each, Add treaty's question and
// shapes, the stack on one policy and the read-back; a treaty's page in
// the spec's groups, its ladder of bands the engine's check of the treaty
// as entered, saved by the page's Save.

// treatyRow clicks treaty name's list row and waits for its page.
func (e *env) treatyRow(name string) {
	e.t.Helper()
	e.wait(`!!document.querySelector("#reinsurance [data-list='treaties'] a.row[data-item='` + name + `']")`)
	e.js(`(() => { document.querySelector("#reinsurance [data-list='treaties'] a.row[data-item='`+name+`']").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector("#treaty-page[data-treaty='` + name + `']")`)
}

// TestTreatyPages: Add treaty → coinsurance → a share; on its page the
// share and a layer limit; the ladder reads the engine's check as entered;
// Save writes them; the section's stack reads the engine's amounts.
func TestTreatyPages(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
	e.screenshot("UI01_4c_term_reinsurance_empty")
	e.pickPreset("coins_qs")
	e.typeIn("dialog.presets [data-input='share'] input", "0.5")
	if msg := e.addAndSavePreset(); msg != "" {
		t.Fatalf("Add: %s", msg)
	}
	e.treatyRow("coinsurance_1")
	var groups []string
	e.js(`[...document.querySelectorAll("#treaty-page .kgroup .gh")].map((g) => g.textContent)`, &groups)
	if strings.Join(groups, "|") != "What it covers|Allowances|Recapture|More|Read-back" {
		t.Errorf("a coinsurance treaty's groups: %v", groups)
	}
	var form string
	e.js(`document.querySelector("#treaty-page [data-seg='Form'] input:checked")?.value || ""`, &form)
	if form != "coinsurance" {
		t.Errorf("form %q", form)
	}
	e.typeIn("#treaty-page [data-row='quota_share'] input", "0.4")
	e.typeIn("#treaty-page [data-row='layer_limit'] input", "500000")
	// The ladder: the engine's bands with the treaty as entered.
	e.wait(`!!document.querySelector("#treaty-page #ladder .kband[data-upper='500000'][data-shares='coinsurance_1 0.4']")`)
	e.screenshot("UI01_4c_term_treaty")
	e.save()
	raw := e.readFile("reinsurance_term.yaml")
	blk := treatyBlock(raw, "coinsurance_1")
	if !strings.Contains(blk, "quota_share: 0.4") || !strings.Contains(blk, "layer_limit: 500000") {
		t.Errorf("the saved treaty:\n%s", raw)
	}
	// The section: its row's words, the stack's amounts, the read-back.
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.wait(`!!document.querySelector("#reinsurance #check-table [data-holder]")`)
	var got struct {
		Line, Head, File string
		Holders          []string
		RB               string
	}
	e.js(`(() => ({ Line: document.querySelector("#reinsurance a.row[data-item='coinsurance_1'] small").textContent,
		Head: document.querySelector("#reins-stack .gh").textContent, File: document.getElementById("reins-foot").textContent,
		Holders: [...document.querySelectorAll("#check-table [data-holder]")].map((r) => r.dataset.holder),
		RB: document.querySelector("[data-readback='reinsurance']").textContent }))()`, &got)
	if !strings.Contains(got.Line, "40% of the band") || !strings.Contains(got.Line, "500,000") {
		t.Errorf("the row's line: %q", got.Line)
	}
	if !strings.HasPrefix(got.Head, "On a ") || !strings.HasSuffix(got.Head, " policy") {
		t.Errorf("the stack's heading: %q", got.Head)
	}
	if got.File != "reinsurance_term.yaml" {
		t.Errorf("the treaty file: %q", got.File)
	}
	if strings.Join(got.Holders, ",") != "coinsurance_1,You" {
		t.Errorf("the stack: %v", got.Holders)
	}
	if !strings.Contains(got.RB, "coinsurance_1: Coinsurance") {
		t.Errorf("the read-back: %q", got.RB)
	}
	e.screenshot("UI01_4c_term_reinsurance")
	e.noErrors("treaty pages")
}

// kitProjection is a UL with two riders and a layered YRT over a quota
// share coinsurance band, a UL with no riders, and an FIA with a lifetime
// income rider.
const kitProjection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: ul, product: ul, inforce: modelpoints_riders_ul.csv, inforce_layout: inforce/actuarigo_ul_riders.yaml, assumptions: kit_riders_ul.yaml, reinsurance: kit_treaties.yaml}
  - {name: ulplain, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: liability_assumptions_ul.yaml}
  - {name: fia, product: fia, inforce: modelpoints_fia_glwb.csv, inforce_layout: inforce/actuarigo_fia_glwb.yaml, assumptions: fia_glwb.yaml}
  - {name: over, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml, reinsurance: kit_over.yaml}
`

// kitOver is a YRT pool above 1,000,000 ceding 105% of the band.
const kitOver = "treaties:\n" +
	"  - {name: pool_a, form: yrt, excess_of_retention: 1000000, quota_share: 0.5, rates: {table: yrt_rates_made_up.csv, scalar: 1}}\n" +
	"  - {name: pool_b, form: yrt, excess_of_retention: 1000000, quota_share: 0.3, rates: {table: yrt_rates_made_up.csv, scalar: 1}}\n" +
	"  - {name: pool_c, form: yrt, excess_of_retention: 1000000, quota_share: 0.25, rates: {table: yrt_rates_made_up.csv, scalar: 1}}\n"

const kitTreaties = "format_version: 2\ntreaties:\n" +
	"  - {name: yrt_excess, form: yrt, excess_of_retention: 1000000, rates: {table: yrt_rates_made_up.csv, scalar: 1}, applies_to_retained: true, nar_basis: death_benefit_less_account_value}\n" +
	"  - {name: quota_coins, form: coinsurance, reinsurer: Re Co A, quota_share: 0.5, layer_limit: 1000000, allowance_pct_of_premium_by_policy_year: [1.0, 0.10]}\n"

func kitEnv(t *testing.T) *env {
	e := newEnvWith(t, kitProjection)
	b, err := os.ReadFile(filepath.Join(e.td, "riders_ul.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	spouse := "  - name: SPOUSE\n    kind: term\n    life: secondary\n    premium_per_1000: {table: riders/term_prem_per_1000.csv, by_issue_age: level}\n    term_years: 10\n"
	os.WriteFile(filepath.Join(e.td, "kit_riders_ul.yaml"), append(b, spouse...), 0o644)
	os.WriteFile(filepath.Join(e.td, "kit_treaties.yaml"), []byte(kitTreaties), 0o644)
	os.WriteFile(filepath.Join(e.td, "kit_over.yaml"), []byte(kitOver), 0o644)
	return e
}

// TestRidersReinsuranceStates: the states the spec names, on UL (and the
// FIA's lifetime income rider), each page screenshotted beside its mockup
// (E2E_KIT_SHOTS): Riders off, on with two riders, each kind's rows; the
// Reinsurance page and each form's treaty page with its ladder; an
// over-full band, the engine's message in red.
func TestRidersReinsuranceStates(t *testing.T) {
	e := kitEnv(t)
	// Riders off: the master switch only.
	e.open("/product/ulplain/riders")
	e.wait(`!!document.querySelector("[data-master='riders']")`)
	var off bool
	e.js(`!document.querySelector("[data-master='riders'] input").checked && !document.querySelector("[data-list='riders']")`, &off)
	if !off {
		t.Error("a UL with no riders: not off")
	}
	e.chargesShot("UI01_4c_ul_riders_off")
	// On, empty: Add rider only.
	e.clickSel("[data-master='riders'] .switch")
	e.wait(`!!document.querySelector("[data-list='riders'] .addrow") && !document.querySelector("[data-list='riders'] a.row")`)
	e.chargesShot("UI01_4c_ul_riders_empty")
	e.clickSel("[data-master='riders'] .switch") // off again: nothing to save
	e.wait(`!document.querySelector("[data-list='riders']")`)
	e.js(`(async () => { const { shell } = await import("/shell.js"); shell.setDirty(false); return true; })()`, nil)

	// Two riders.
	e.open("/product/ul/riders")
	e.wait(`(() => { const r = document.querySelectorAll("[data-list='riders'] a.row small"); return r.length === 2 && [...r].every((x) => x.textContent); })()`)
	e.chargesShot("UI01_4c_ul_riders")
	e.open("/product/ul/riders/0")
	e.wait(`document.querySelector("[data-readback='rider']")?.textContent.includes("ADB pays")`)
	e.chargesShot("UI01_4c_ul_rider")
	e.open("/product/ul/riders/1")
	e.wait(`!!document.querySelector(".krider[data-kind='term'] [data-row='life']")`)
	e.chargesShot("UI01_4c_ul_rider_term")
	// Each kind's claim rows, the kind changed on the page.
	want := map[string][]string{"accidental_death": {"claim_rate"}, "term": {"life", "mortality"}, "claim_cost": {"claim_cost_per_1000", "benefit_basis"},
		"accelerated_ci": {"incidence", "premiums_after_claim", "residual_death_benefit"}}
	for _, k := range []string{"claim_cost", "accelerated_ci", "accidental_death", "term"} {
		e.js(`(() => { const s = document.querySelector(".krider [data-row='kind'] select"); s.value = "`+k+`"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
		e.wait(`!!document.querySelector(".krider [data-row='` + want[k][0] + `']")`)
		var rows []string
		e.js(`[...document.querySelectorAll(".krider [data-row]")].map((r) => r.dataset.row)`, &rows)
		for _, r := range want[k] {
			if !strings.Contains(","+strings.Join(rows, ",")+",", ","+r+",") {
				t.Errorf("%s: no %s row: %v", k, r, rows)
			}
		}
		if k == "accelerated_ci" {
			e.chargesShot("UI01_4c_ul_rider_ci")
		}
	}

	// The kinds tried are not kept: a fresh page.
	e.js(`(async () => { const { shell } = await import("/shell.js"); shell.setDirty(false); return true; })()`, nil)
	e.open("/liabilities/products")

	// Reinsurance: the file, the two treaties, the stack, the read-back.
	e.open("/product/ul/reinsurance")
	e.reinsOn()
	e.wait(`!!document.querySelector("#check-table[data-face] tbody")`)
	var items []string
	e.js(`[...document.querySelectorAll("#reinsurance [data-list='treaties'] a.row")].map((r) => r.dataset.item)`, &items)
	if strings.Join(items, ",") != "yrt_excess,quota_coins" {
		t.Errorf("treaties %v", items)
	}
	e.chargesShot("UI01_4c_ul_reinsurance")
	// Each form's page: YRT, coinsurance (a layered band), modco.
	e.treatyRow("quota_coins")
	e.wait(`!!document.querySelector("#ladder .kband[data-upper='1000000']")`)
	e.chargesShot("UI01_4c_ul_treaty")
	e.open("/product/ul/reinsurance")
	e.reinsOn()
	e.treatyRow("yrt_excess")
	e.wait(`!!document.querySelector("#ladder .kband") && !!document.querySelector("#nar-basis select")`)
	e.chargesShot("UI01_4c_ul_treaty_yrt")
	e.open("/product/ul/reinsurance")
	e.reinsOn()
	e.treatyRow("quota_coins")
	e.seg("Form", "modco")
	e.wait(`document.querySelector("#treaty-page").dataset.form === "modco" && !!document.querySelector("#treaty-page [data-row='modco_rate']")`)
	e.chargesShot("UI01_4c_ul_treaty_modco")
	e.seg("Form", "coinsurance")
	e.js(`(async () => { const { shell } = await import("/shell.js"); shell.setDirty(false); return true; })()`, nil)
	// An over-full band (a pool ceding 105% above 1,000,000): the engine's
	// message in red, on the section and in the band.
	e.open("/product/over/reinsurance")
	e.reinsOn()
	e.wait(`document.querySelectorAll("#reinsurance [data-engine-error]").length > 0`)
	e.chargesShot("UI01_4c_preneed_reinsurance_over")
	e.treatyRow("pool_a")
	e.wait(`!!document.querySelector("#ladder .kband.over [data-band-error]")`)
	e.chargesShot("UI01_4c_preneed_treaty_over")

	// FIA: the lifetime income rider.
	e.open("/product/fia/riders")
	e.wait(`!!document.querySelector("[data-income-riders] a.row[data-item='Every policy'] small")`)
	e.chargesShot("UI01_4c_fia_riders")
	e.open("/product/fia/riders/0")
	e.wait(`!!document.querySelector(".kincome [data-row='fee_pct']")`)
	e.chargesShot("UI01_4c_fia_income_rider")
	e.noErrors("states")
}

// TestTreatyRatesNotGuaranteed: a YRT treaty's page has the yes/no for
// rates the reinsurer may change, No while blank; Yes saves
// rates_not_guaranteed: true. A coinsurance treaty's page has no such row.
func TestTreatyRatesNotGuaranteed(t *testing.T) {
	e := kitEnv(t)
	e.open("/product/ul/reinsurance")
	e.reinsOn()
	e.treatyRow("yrt_excess")
	const row = "#treaty-page [data-row='rates_not_guaranteed']"
	e.wait(`!!document.querySelector("` + row + `")`)
	if got := e.segChosen(row, "Rates are not guaranteed"); got != "No" {
		t.Errorf("blank reads %q, want No", got)
	}
	e.segIn(row, "Rates are not guaranteed", "Yes")
	e.save()
	// (yrt_excess is the file's one YRT treaty.)
	if raw := e.readFile("kit_treaties.yaml"); !strings.Contains(raw, "rates_not_guaranteed: true") {
		t.Errorf("the saved treaties:\n%s", raw)
	}
	e.open("/product/ul/reinsurance")
	e.reinsOn()
	e.treatyRow("quota_coins")
	var has bool
	e.js(`!!document.querySelector("`+row+`")`, &has)
	if has {
		t.Error("a coinsurance treaty shows the YRT rates' guarantee")
	}
	e.noErrors("rates not guaranteed")
}
