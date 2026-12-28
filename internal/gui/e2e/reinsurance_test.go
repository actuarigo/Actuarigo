//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The product page's Reinsurance section (SPEC_46, on the kit since
// UI01_4c): presets, the treaties' list, a treaty's page and its ladder,
// the share stack, the stack on one policy.

// presetChoice is the answer to "What does the reinsurer take?" each
// preset's tile (or link) is under; the links Join and Something else show
// under every answer.
var presetChoice = map[string]string{
	"qs_yrt": "yrt", "yrt_excess": "yrt", "pool": "yrt", "cap": "yrt",
	"coins_qs": "coinsurance", "coins_yrt": "coinsurance", "coins_block": "coinsurance",
	"fw_block": "modco",
}

// takes answers Add treaty's "What does the reinsurer take?".
func (e *env) takes(choice string) {
	e.t.Helper()
	e.wait(`!!document.getElementById("reins-take-` + choice + `")`)
	e.js(`(() => { document.querySelector("label[for='reins-take-`+choice+`']").click(); return true; })()`, nil)
	e.wait(`document.getElementById("reins-take-` + choice + `").checked`)
}

// pickPreset opens Add treaty, answers its question and clicks the tile.
func (e *env) pickPreset(id string) {
	e.t.Helper()
	e.js(`(() => { document.querySelector("#reinsurance #add-treaty").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector("dialog.presets #preset-tiles")`)
	if c, ok := presetChoice[id]; ok {
		e.takes(c)
	}
	e.wait(`!!document.querySelector("dialog.presets [data-preset='` + id + `']")`)
	e.js(`(() => { document.querySelector("dialog.presets [data-preset='`+id+`']").click(); return true; })()`, nil)
	e.wait(`!!document.getElementById("preset-add") || /\/reinsurance\/\d+$/.test(location.hash)`)
}

// presetAdd clicks Add and waits for the dialog to close (or an error).
func (e *env) presetAdd() string {
	e.t.Helper()
	e.js(`(() => { document.getElementById("preset-add").click(); return true; })()`, nil)
	e.wait(`!document.querySelector("dialog.presets") || !!document.getElementById("preset-errors").textContent`)
	var msg string
	e.js(`document.querySelector("dialog.presets") ? document.getElementById("preset-errors").textContent : ""`, &msg)
	return msg
}

// addAndSavePreset uses the product's explicit save to commit staged treaties.
func (e *env) addAndSavePreset() string {
	e.t.Helper()
	if msg := e.presetAdd(); msg != "" {
		return msg
	}
	return e.treatySave()
}

// treatySave clicks the page's Save on a treaty's page and waits for it:
// "" when saved, else the page's banner (the loader's refusal).
func (e *env) treatySave() string {
	e.t.Helper()
	e.save()
	var msg string
	e.js(`(document.querySelector(".banner.bad") || {}).textContent || ""`, &msg)
	return msg
}

// seg picks a segmented choice's option by value, on a treaty's page (or
// in a dialog).
func (e *env) seg(name, value string) {
	e.t.Helper()
	var ok bool
	e.js(`(() => { const i = document.querySelector('#treaty-page [data-seg="`+name+`"] input[value="`+value+`"], dialog [data-seg="`+name+`"] input[value="`+value+`"]'); if (!i) return false; i.click(); return true; })()`, &ok)
	if !ok {
		e.t.Fatalf("no %s option %s", name, value)
	}
}

// reinsEmpty is a JavaScript condition: the line is not reinsured (Add
// treaty, no treaty listed).
const reinsEmpty = `(!!document.querySelector("#reinsurance #add-treaty") && !document.querySelector("#reinsurance [data-list='treaties'] a.row"))`

// openTreaty opens a treaty's page from the section's list, from any
// route of the line (the section first).
func (e *env) openTreaty(name string) {
	e.t.Helper()
	var at string
	e.js(`location.hash.replace(/^#/, "").split("?")[0]`, &at)
	if parts := strings.Split(at, "/"); len(parts) > 3 && parts[1] == "product" {
		e.open("/product/" + parts[2] + "/reinsurance")
	}
	e.treatyRow(name)
}

// shotReins is a screenshot (E2E_SHOTS) with the Reinsurance section at
// the top of the window.
func (e *env) shotReins(name string) {
	e.js(`(() => { const s = document.getElementById("section-Reinsurance"); if (s) s.scrollIntoView({ block: "start" }); return true; })()`, nil)
	e.screenshot(name)
}

func (e *env) readFile(name string) string {
	e.t.Helper()
	raw, err := os.ReadFile(filepath.Join(e.td, name))
	if err != nil {
		e.t.Fatal(err)
	}
	return string(raw)
}

// treatyBlock is the text of one treaty of a file (its list item).
func treatyBlock(text, name string) string {
	i := strings.Index(text, "- name: "+name+"\n")
	if i < 0 {
		return ""
	}
	rest := text[i+1:]
	if j := strings.Index(rest, "\n  - name: "); j >= 0 {
		rest = rest[:j]
	}
	return "-" + rest
}

// treatyKeys are the keys a treaty's block sets, at its first level.
func treatyKeys(block string) []string {
	var out []string
	for _, l := range strings.Split(block, "\n") {
		if m := regexp.MustCompile(`^(?:\s*- |    )([a-z_]+):`).FindStringSubmatch(l); m != nil {
			out = append(out, m[1])
		}
	}
	return out
}

// 1. A term line: Add treaty → YRT above a retention → 1,000,000 and the
// rates → the file holds exactly the form, the retention and the rates (no
// nar_basis: the default, death benefit, on a traditional product); the
// ladder shows two bands.
func TestReinsuranceYRTAboveRetention(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
	e.shotReins("reins_term_before")
	e.js(`(() => { document.querySelector("#reinsurance #add-treaty").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector("dialog.presets .tiles")`)
	e.screenshot("reins_term_tiles")
	e.js(`(() => { document.querySelector("dialog.presets").remove(); return true; })()`, nil)
	e.pickPreset("yrt_excess")
	e.typeIn(`dialog.presets input[aria-label='Retention']`, "1000000")
	e.typeIn(`dialog.presets input[aria-label='YRT rates table']`, "yrt_rates_made_up.csv")
	if msg := e.addAndSavePreset(); msg != "" {
		t.Fatalf("not added: %s", msg)
	}
	e.wait(`!!document.getElementById("reins-most")`)
	text := e.readFile("reinsurance_term.yaml")
	block := treatyBlock(text, "yrt_excess_1")
	if got := strings.Join(treatyKeys(block), ","); got != "name,form,excess_of_retention,rates" {
		t.Errorf("the treaty's keys %s:\n%s", got, text)
	}
	for _, want := range []string{"form: yrt", "excess_of_retention: 1000000", "table: yrt_rates_made_up.csv", "scalar: 1"} {
		if !strings.Contains(block, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "nar_basis") {
		t.Errorf("nar_basis written on a term line:\n%s", text)
	}
	if proj := e.readFile("e2e_projection.yaml"); !regexp.MustCompile(`(?m)^  - \{name: term, .*, reinsurance: reinsurance_term\.yaml\}$`).MatchString(proj) {
		t.Errorf("the projection does not name the file:\n%s", proj)
	}
	var most string
	e.js(`document.getElementById("reins-most").textContent`, &most)
	if most != "The most you keep on any one life: 1,000,000." {
		t.Errorf("most kept %q", most)
	}
	var foot string
	e.js(`document.getElementById("reins-foot").textContent`, &foot)
	if foot != "reinsurance_term.yaml" {
		t.Errorf("the treaty file %q", foot)
	}
	e.shotReins("reins_term_after")
	e.openTreaty("yrt_excess_1")
	e.wait(`!!document.querySelector("#ladder .kband")`)
	var bands []string
	e.js(`[...document.querySelectorAll("#ladder .kband")].map(b => b.dataset.band)`, &bands)
	if strings.Join(bands, "|") != "Up to 1,000,000|From 1,000,000 up" {
		t.Errorf("bands %v", bands)
	}
	e.screenshot("reins_term_treaty")
	e.noErrors("YRT above a retention")
}

// A term line's YRT band given no retention basis: the engine's default
// depends on the policy (level death benefit: proportional; a changing
// one: constant), so the drawer picks neither and says which policies
// take which.
func TestReinsuranceRetentionDefaultByPolicy(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
	e.pickPreset("yrt_excess")
	e.typeIn(`dialog.presets input[aria-label='Retention']`, "1000000")
	e.typeIn(`dialog.presets input[aria-label='YRT rates table']`, "yrt_rates_made_up.csv")
	if msg := e.addAndSavePreset(); msg != "" {
		t.Fatalf("not added: %s", msg)
	}
	e.wait(`!!document.getElementById("reins-most")`)
	e.openTreaty("yrt_excess_1")
	e.wait(`!!document.querySelector("[data-row='retention_basis']")`)
	var got struct {
		Checked []string
		Note    string
		Help    string
	}
	e.js(`(() => {
		const r = document.querySelector("[data-row='retention_basis']");
		const help = document.querySelector("[data-retention-default]");
		return { Checked: [...r.querySelectorAll("input[type=radio]:checked")].map((i) => i.value),
			Note: (r.querySelector(".lbl small") || {}).textContent || "", Help: help ? help.textContent : "" };
	})()`, &got)
	if len(got.Checked) != 0 {
		t.Errorf("the drawer shows %v as the default for every policy", got.Checked)
	}
	if got.Note != "The default depends on the policy" || !strings.Contains(got.Help, "(Proportional)") || !strings.Contains(got.Help, "(Constant)") {
		t.Errorf("the default's words: note %q, help %q", got.Note, got.Help)
	}
	if text := e.readFile("reinsurance_term.yaml"); strings.Contains(text, "retention_basis") {
		t.Errorf("retention_basis written with no choice made:\n%s", text)
	}
	e.noErrors("retention default by policy")
}

// 2. The excess pool: two blank reinsurer rows, listed as missing; 0.5,
// 0.4, 0.3 is refused live, with the engine's message (its band check on
// the line with the pool); 0.5, 0.3, 0.2 writes three treaties, each with
// its reinsurer.
func TestReinsuranceExcessPool(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.pickPreset("pool")
	e.typeIn(`dialog.presets input[aria-label='Retention']`, "1000000")
	e.addReinsurer(3)
	for i, r := range []struct{ name, share string }{{"Reinsurer A", "0.5"}, {"Reinsurer B", "0.4"}, {"Reinsurer C", "0.3"}} {
		n := string(rune('1' + i))
		e.typeIn(`dialog.presets input[aria-label='Reinsurer `+n+` name']`, r.name)
		e.typeIn(`dialog.presets input[aria-label='Reinsurer `+n+` share']`, r.share)
		e.typeIn(`dialog.presets input[aria-label='Reinsurer `+n+` rates table']`, "yrt_rates_made_up.csv")
	}
	want := engineMessages(t, e.td, "term", "term", poolYAML("0.5", "0.4", "0.3"))
	if len(want) != 1 || !strings.Contains(want[0], "120% in total") {
		t.Fatalf("the engine says %q", want)
	}
	e.wait(`document.getElementById("preset-errors").textContent !== ""`)
	var live string
	e.js(`document.getElementById("preset-errors").textContent`, &live)
	if live != want[0] {
		t.Errorf("the live check says\n%q\nthe engine\n%q", live, want[0])
	}
	if msg := e.presetAdd(); msg != want[0] {
		t.Errorf("Add with 0.5, 0.4, 0.3: %q", msg)
	}
	if _, err := os.Stat(filepath.Join(e.td, "reinsurance_term.yaml")); err == nil {
		t.Error("a pool over 100% was written")
	}
	e.typeIn(`dialog.presets input[aria-label='Reinsurer 2 share']`, "0.3")
	e.typeIn(`dialog.presets input[aria-label='Reinsurer 3 share']`, "0.2")
	if msg := e.addAndSavePreset(); msg != "" {
		t.Fatalf("not added: %s", msg)
	}
	text := e.readFile("reinsurance_term.yaml")
	for _, want := range []string{"pool_reinsurer_a", "pool_reinsurer_b", "pool_reinsurer_c", "reinsurer: Reinsurer A", "reinsurer: Reinsurer B", "reinsurer: Reinsurer C"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if n := strings.Count(text, "excess_of_retention: 1000000"); n != 3 {
		t.Errorf("%d treaties above 1,000,000, want 3:\n%s", n, text)
	}
	e.wait(`document.querySelectorAll("#reinsurance [data-list='treaties'] a.row").length === 3`)
	e.noErrors("excess pool")
}

// 3. The retention cap: 10%, at most 1,000,000, reinsurers 40/30/20 below
// and 45/35/20 above is SPEC_45a's structure 2; and 7. Check a policy at
// 15,000,000 shows 6,250,000 / 4,750,000 / 3,000,000 / 1,000,000.
func TestReinsuranceRetentionCap(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.pickPreset("cap")
	e.typeIn(`dialog.presets input[aria-label='Your share']`, "0.1")
	e.addReinsurer(3)
	e.typeIn(`dialog.presets input[aria-label='Your most per life']`, "1000000")
	for i, r := range []struct{ name, low, high string }{{"A", "0.4", "0.45"}, {"B", "0.3", "0.35"}, {"C", "0.2", "0.2"}} {
		n := string(rune('1' + i))
		e.typeIn(`dialog.presets input[aria-label='Reinsurer `+n+` name']`, r.name)
		e.typeIn(`dialog.presets input[aria-label='Reinsurer `+n+` share below']`, r.low)
		e.typeIn(`dialog.presets input[aria-label='Reinsurer `+n+` share above']`, r.high)
		e.typeIn(`dialog.presets input[aria-label='Reinsurer `+n+` rates table']`, "yrt_rates_made_up.csv")
	}
	var note string
	e.js(`document.getElementById("preset-note").textContent`, &note)
	if !strings.Contains(note, "10,000,000") {
		t.Errorf("the note says %q", note)
	}
	if msg := e.addAndSavePreset(); msg != "" {
		t.Fatalf("not added: %s", msg)
	}
	text := e.readFile("reinsurance_term.yaml")
	for _, c := range []struct{ name, edge, share string }{
		{"cap_a_low", "layer_limit: 10000000", "0.4"}, {"cap_b_low", "layer_limit: 10000000", "0.3"}, {"cap_c_low", "layer_limit: 10000000", "0.2"},
		{"cap_a_high", "excess_of_retention: 10000000", "0.45"}, {"cap_b_high", "excess_of_retention: 10000000", "0.35"}, {"cap_c_high", "excess_of_retention: 10000000", "0.2"},
	} {
		b := treatyBlock(text, c.name)
		if !strings.Contains(b, c.edge) || !regexp.MustCompile(`quota_share:\s*(\n\s*- \{value: |\{value: )?`+regexp.QuoteMeta(c.share)+`\b`).MatchString(b) || !strings.Contains(b, "form: yrt") {
			t.Errorf("%s: want %s and share %s:\n%s", c.name, c.edge, c.share, b)
		}
	}
	e.wait(`!!document.getElementById("reins-most")`)
	var most string
	e.js(`document.getElementById("reins-most").textContent`, &most)
	if most != "The most you keep on any one life: 1,000,000." {
		t.Errorf("most kept %q", most)
	}
	e.typeIn(`#check-policy input[aria-label='Face amount']`, "15000000")
	e.wait(`document.querySelector("#stack-head").textContent === "On a 15,000,000 policy" && !!document.querySelector("#check-table[data-face='15000000'] tbody")`)
	var amounts []string
	e.js(`[...document.querySelectorAll("#check-table [data-amount]")].map(c => c.textContent)`, &amounts)
	if strings.Join(amounts, " / ") != "6,250,000 / 4,750,000 / 3,000,000 / 1,000,000" {
		t.Errorf("at 15,000,000: %v", amounts)
	}
	e.noErrors("retention cap")
}

// 4. An FDA line: no YRT presets; the funds withheld block deal writes
// modco, the valuation date, in-force only, the commission as a share and
// the rate; the stack says "You hold 80 for …".
func TestReinsuranceFDABlockDeal(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fda/reinsurance")
	e.reinsOn()
	e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
	e.js(`(() => { document.querySelector("#reinsurance #add-treaty").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector("dialog.presets .tiles")`)
	var tiles []string
	e.js(`[...document.querySelectorAll("dialog.presets [data-preset]")].map(b => b.dataset.preset)`, &tiles)
	if strings.Join(tiles, ",") != "coins_qs,coins_block,other" {
		t.Errorf("FDA tiles %v", tiles)
	}
	e.takes("modco")
	e.js(`(() => { document.querySelector("dialog.presets [data-preset='fw_block']").click(); return true; })()`, nil)
	e.wait(`!!document.getElementById("preset-add")`)
	var chips string
	e.js(`document.getElementById("preset-chips").textContent`, &chips)
	for _, want := range []string{"Modco / funds withheld", "In-force only", "Takes effect on the valuation date", "Commission as % of ceded reserve", "Change"} {
		if !strings.Contains(chips, want) {
			t.Errorf("chips %q: no %q", chips, want)
		}
	}
	e.typeIn(`dialog.presets input[aria-label='Share ceded']`, "0.8")
	e.typeIn(`dialog.presets input[aria-label='Interest credited (Rate)'], dialog.presets [data-input='modco_rate'] input[type=text]`, "0.0425")
	e.typeIn(`dialog.presets input[aria-label='Ceding commission']`, "0.025")
	if msg := e.addAndSavePreset(); msg != "" {
		t.Fatalf("not added: %s", msg)
	}
	// testdata has a reinsurance_fda.yaml (another projection's): the new
	// file takes the next name, and that one is left as it was.
	text := e.readFile("reinsurance_fda_2.yaml")
	block := treatyBlock(text, "funds_withheld_1")
	if orig, _ := os.ReadFile("../../../testdata/reinsurance_fda.yaml"); e.readFile("reinsurance_fda.yaml") != string(orig) {
		t.Error("reinsurance_fda.yaml was changed")
	}
	for _, want := range []string{"form: modco", "effective: valuation_date", "applies_to: inforce_only", "initial_ceding_commission_pct_of_ceded_reserve: 0.025", "modco_rate: 0.0425"} {
		if !strings.Contains(block, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	e.wait(`!!document.getElementById("who-holds")`)
	var reserve string
	e.js(`document.getElementById("reserve-bar").textContent`, &reserve)
	if !strings.Contains(reserve, "You hold 80 for funds_withheld_1 · earns it 4.25%") {
		t.Errorf("the reserve bar says %q", reserve)
	}
	var note string
	e.js(`document.getElementById("reins-annuity-note").textContent`, &note)
	if !strings.Contains(note, "there is no face amount") {
		t.Errorf("the annuity note %q", note)
	}
	e.shotReins("reins_fda_after")
	e.noErrors("FDA block deal")
}

// 5. A treaty's page: the ceding commission per policy and as a share of
// the ceded reserve are rows of their own, as are the recapture and its
// fee; Takes effect Always drops the commission and its keys.
func TestReinsuranceTreatyRows(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.pickPreset("coins_block")
	e.typeIn(`dialog.presets input[aria-label='Share ceded']`, "0.8")
	e.typeIn(`dialog.presets input[aria-label='Ceding commission']`, "0.05")
	if msg := e.addAndSavePreset(); msg != "" {
		t.Fatalf("not added: %s", msg)
	}
	name := "coinsurance_block_1"
	e.openTreaty(name)
	e.typeIn(`#treaty-page [data-row='initial_ceding_commission_pct_of_ceded_reserve'] input`, "")
	e.typeIn(`#treaty-page [data-row='initial_ceding_commission'] input`, "12")
	if msg := e.treatySave(); msg != "" {
		t.Fatalf("not saved: %s", msg)
	}
	b := treatyBlock(e.readFile("reinsurance_term.yaml"), name)
	if !strings.Contains(b, "initial_ceding_commission: 12") || strings.Contains(b, "initial_ceding_commission_pct_of_ceded_reserve") {
		t.Errorf("per policy:\n%s", b)
	}
	// A recapture after year 10, its fee as a share.
	e.openTreaty(name)
	e.typeIn(`#treaty-page [data-row='recapture_after_policy_year'] input`, "10")
	e.typeIn(`#treaty-page [data-row='recapture_fee_pct_of_ceded_reserve'] input`, "0.02")
	if msg := e.treatySave(); msg != "" {
		t.Fatalf("not saved: %s", msg)
	}
	b = treatyBlock(e.readFile("reinsurance_term.yaml"), name)
	if !strings.Contains(b, "recapture_after_policy_year: 10") || !strings.Contains(b, "recapture_fee_pct_of_ceded_reserve: 0.02") || strings.Contains(b, "recapture_fee:") {
		t.Errorf("after year 10:\n%s", b)
	}
	// A date keeps the choice while it is entered, and the commission;
	// Always drops the commission.
	e.openTreaty(name)
	e.seg("Takes effect", "date")
	var dated struct{ Input, Commission bool }
	e.js(`({ Input: !!document.querySelector("#treaty-page input[aria-label='Takes effect on']"), Commission: !!document.querySelector("#treaty-page [data-row='initial_ceding_commission']") })`, &dated)
	if !dated.Input || !dated.Commission {
		t.Errorf("Takes effect on a date: %+v", dated)
	}
	e.seg("Takes effect", "always")
	e.typeIn(`#treaty-page [data-row='recapture_after_policy_year'] input`, "")
	// The fee held is kept without a recapture, and the page says once that
	// it is not used.
	var said []string
	e.js(`[...document.querySelectorAll("#treaty-page [data-recapture-fee-unused]")].map((x) => x.textContent)`, &said)
	if len(said) != 1 || !strings.Contains(said[0], "not used until a recapture year or date") {
		t.Errorf("the recapture cleared with a fee held, the page says %q", said)
	}
	if msg := e.treatySave(); msg != "" {
		t.Fatalf("not saved: %s", msg)
	}
	b = treatyBlock(e.readFile("reinsurance_term.yaml"), name)
	for _, gone := range []string{"effective", "initial_ceding_commission", "recapture_after"} {
		if strings.Contains(b, gone) {
			t.Errorf("%s still in\n%s", gone, b)
		}
	}
	if !strings.Contains(b, "recapture_fee_pct_of_ceded_reserve: 0.02") {
		t.Errorf("the fee is not kept in\n%s", b)
	}
	e.noErrors("treaty rows")
}

// 6. Something else: a new YRT treaty's page, not saved until Save;
// Above and the rates; no allowance.
func TestReinsuranceSomethingElse(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.pickPreset("other")
	e.wait(`!!document.querySelector("#treaty-page[data-form='yrt']")`)
	var has struct{ Above, Rates, Allowance bool }
	e.js(`({ Above: !!document.querySelector("#treaty-page [data-row='excess_of_retention'] input"), Rates: !!document.querySelector("#treaty-page [data-row='rates'] input"),
		Allowance: !!document.querySelector("#treaty-page [data-keys='allowance_pct_of_premium_by_policy_year']") })`, &has)
	if !has.Above || !has.Rates || has.Allowance {
		t.Errorf("a new YRT treaty shows %+v", has)
	}
	e.typeIn(`#treaty-page [data-row='excess_of_retention'] input`, "250000")
	// The rates' Table is the rate table itself (UI03; Value is one rate).
	e.clickSel(`#treaty-page [data-row='rates'] .src`)
	e.browserPick("yrt_rates_made_up.csv")
	e.wait(`!!document.querySelector("#treaty-page [data-row='rates.scalar']")`)
	if msg := e.treatySave(); msg != "" {
		t.Fatalf("not saved: %s", msg)
	}
	if b := treatyBlock(e.readFile("reinsurance_term.yaml"), "yrt_1"); !strings.Contains(b, "excess_of_retention: 250000") || strings.Contains(b, "allowance") {
		t.Errorf("the new treaty:\n%s", b)
	}
	e.noErrors("something else")
}

// A share that varies by policy (preneed_re's coinsurance of plan MP5) is
// drawn at its largest, said so, and the stack is not drawn; a file that
// does not load lists its treaties, with why.
func TestReinsuranceListFallback(t *testing.T) {
	e := newEnv(t)
	e.open("/product/preneed_re/reinsurance")
	e.reinsOn()
	e.wait(`!!document.querySelector("#reins-varies")`)
	var reason string
	e.js(`document.getElementById("reins-varies").textContent`, &reason)
	if reason != "Drawn at the largest share: coins_mp5_50 has a share that varies by policy." {
		t.Errorf("reason %q", reason)
	}
	var check string
	e.js(`document.getElementById("check-policy").textContent`, &check)
	if !strings.Contains(check, "Not drawn: a share varies by policy") {
		t.Errorf("the stack: %q", check)
	}
	p := filepath.Join(e.td, "reinsurance_preneed.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, bytes.Replace(raw, []byte("    per_policy_annual: 1.00\n"), []byte("    per_policy_annual: 1.00\n    color: red\n"), 1), 0o644)
	e.open("/liabilities/products")
	e.open("/product/preneed_re/reinsurance")
	e.reinsOn()
	e.wait(`!!document.querySelector('.reins-errors[data-file="reinsurance_preneed.yaml"]')`)
	var rows []string
	e.js(`[...document.querySelectorAll("#reinsurance [data-list='treaties'] a.row")].map(c => c.dataset.item)`, &rows)
	if strings.Join(rows, ",") != "coins_mp5_50,yrt_xs_600" {
		t.Errorf("treaties %v", rows)
	}
	var file string
	e.js(`document.querySelector('.reins-errors[data-file="reinsurance_preneed.yaml"]').textContent`, &file)
	if !strings.Contains(file, "color") {
		t.Errorf("the file's error %q", file)
	}
	e.noErrors("list fallback")
}

// Whole life with coinsurance and YRT on the retained share: a YRT
// treaty's ladder is the bands of what you keep; the most kept on a life.
func TestReinsuranceRetainedLadder(t *testing.T) {
	e := newEnvWith(t, strings.Replace(e2eProjection, "reinsurance: reinsurance_preneed.yaml,", "reinsurance: reinsurance_layers_base_pool.yaml,", 1))
	e.open("/product/preneed_re/reinsurance")
	e.reinsOn()
	e.wait(`!!document.getElementById("reins-most")`)
	var most string
	e.js(`document.getElementById("reins-most").textContent`, &most)
	if most != "The most you keep on any one life: 500,000." {
		t.Errorf("most %q", most)
	}
	e.shotReins("reins_wl_retained")
	var yrt string
	e.js(`[...document.querySelectorAll("#reinsurance [data-list='treaties'] a.row")].find((r) => /^YRT/.test(r.querySelector("small").textContent)).dataset.item`, &yrt)
	e.treatyRow(yrt)
	e.wait(`!!document.querySelector("#ladder .kband")`)
	var bands []string
	e.js(`[...document.querySelectorAll("#ladder .kband")].map(b => b.dataset.band)`, &bands)
	if strings.Join(bands, "|") != "Up to 500,000 of what you keep|From 500,000 up of what you keep" {
		t.Errorf("bands %v", bands)
	}
	e.screenshot("reins_wl_treaty")
	e.noErrors("retained ladder")
}

// 8. Every testdata/ treaty file, opened on a treaty's page and saved
// with no change, stays byte-identical.
func TestReinsuranceRoundTrip(t *testing.T) {
	root := "../../../testdata"
	var files []string
	for _, pat := range []string{"*.yaml", "golden/inputs/*.yaml", "gui_emitted/*.yaml", "v1/*.yaml"} {
		m, _ := filepath.Glob(filepath.Join(root, pat))
		for _, p := range m {
			raw, _ := os.ReadFile(p)
			if regexp.MustCompile(`(?m)^treaties:`).Match(raw) {
				rel, _ := filepath.Rel(root, p)
				files = append(files, rel)
			}
		}
	}
	if len(files) < 20 {
		t.Fatalf("only %d treaty files found", len(files))
	}
	e := newEnv(t)
	for _, f := range files {
		proj := strings.Replace(e2eProjection, "reinsurance: reinsurance_preneed.yaml,", "reinsurance: "+f+",", 1)
		os.WriteFile(filepath.Join(e.td, "e2e_projection.yaml"), []byte(proj), 0o644)
		before, _ := os.ReadFile(filepath.Join(e.td, f))
		e.open("/liabilities/products")
		e.open("/product/preneed_re/reinsurance")
		e.reinsOn()
		e.wait(`!!document.querySelector("#reinsurance [data-list='treaties'] a.row")`)
		e.js(`(() => { document.querySelector("#reinsurance [data-list='treaties'] a.row").click(); return true; })()`, nil)
		e.wait(`!!document.querySelector("#treaty-page")`)
		if msg := e.treatySave(); msg != "" {
			t.Errorf("%s: %s", f, msg)
		}
		after, _ := os.ReadFile(filepath.Join(e.td, f))
		if !bytes.Equal(before, after) {
			t.Errorf("%s: saved with no change, the file changed", f)
		}
	}
	e.noErrors("round trip")
}

// 9. Edit as text opens today's editor; an edit there shows in the view
// after Back.
func TestReinsuranceEditAsText(t *testing.T) {
	e := newEnvWith(t, strings.Replace(e2eProjection, "reinsurance: reinsurance_preneed.yaml,", "reinsurance: reinsurance_loans.yaml,", 1))
	e.open("/product/preneed_re/reinsurance")
	e.reinsOn()
	e.wait(`!!document.getElementById("reins-file")`)
	e.js(`(() => { document.getElementById("reins-file").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector(".kmenu")`)
	e.js(`(() => { [...document.querySelectorAll(".kmenu button")].find((b) => /as text$/.test(b.textContent)).click(); return true; })()`, nil)
	e.wait(`/^#\/doc\/reinsurance\/.*reinsurance_loans\.yaml\?line=preneed_re$/.test(location.hash) && !!document.querySelector("section.card")`)
	p := filepath.Join(e.td, "reinsurance_loans.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, bytes.Replace(raw, []byte("quota_share: 0.40"), []byte("quota_share: 0.45"), 1), 0o644)
	e.js(`(() => { document.querySelector("a.back").click(); return true; })()`, nil)
	e.wait(`location.hash.split("?")[0].split("/").slice(0, 3).join("/") === "#/product/preneed_re" && !!document.querySelector("#reinsurance a.row[data-item='coins_40'] small")`)
	var v string
	e.js(`document.querySelector("#reinsurance a.row[data-item='coins_40'] small").textContent`, &v)
	if !strings.Contains(v, "45%") {
		t.Errorf("after Back the coinsurance reads %q", v)
	}
	e.noErrors("edit as text")
}

// 10. Searching "allowance" on a reinsured line lands on its treaty's
// page, at the field.
func TestReinsuranceSearchLandsOnTreaty(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	e.searchFor("allowance coins_mp5_50")
	e.expandAll()
	sel := `[...document.querySelectorAll('.gsgroup[data-menu="liabilities"] .gsrow')].find(r => r.querySelector(".gstitle").textContent === "Allowance by policy year" && /coins_mp5_50/.test(r.textContent))`
	e.wait(`!!` + sel)
	e.js(`(() => { `+sel+`.click(); return true; })()`, nil)
	e.wait(`!!document.querySelector('#treaty-page[data-treaty="coins_mp5_50"] [data-keys="allowance_pct_of_premium_by_policy_year"].focus')`)
	e.noErrors("search to the treaty")
}

// addTreatyStep is Add treaty's first step as drawn: the answer chosen,
// the answers offered, the tiles and the links under them.
type addTreatyStep struct {
	Chosen  string
	Choices []string
	Tiles   []string
	Titles  []string
	Links   []string
}

func (e *env) addTreatyStep() addTreatyStep {
	e.t.Helper()
	var s addTreatyStep
	e.js(`({
		Chosen: (document.querySelector("dialog.presets [data-seg='What does the reinsurer take?'] input:checked") || {}).value || "",
		Choices: [...document.querySelectorAll("dialog.presets [data-seg='What does the reinsurer take?'] input")].map(i => i.value),
		Tiles: [...document.querySelectorAll("dialog.presets #preset-tiles [data-preset]")].map(b => b.dataset.preset),
		Titles: [...document.querySelectorAll("dialog.presets #preset-tiles [data-preset] strong")].map(b => b.textContent),
		Links: [...document.querySelectorAll("dialog.presets #preset-links [data-preset]")].map(b => b.dataset.preset),
	})`, &s)
	return s
}

// SPEC_E1a. Add treaty asks what the reinsurer takes, then shows at most
// three tiles: on a life product it opens on Death claims; Whole policy
// (coinsurance) shows three tiles, the modco choice one; the retention cap
// and Something else are links (a new treaty's page); an annuity product
// has no YRT choice.
func TestAddTreatyOneQuestion(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
	e.js(`(() => { document.querySelector("#reinsurance #add-treaty").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector("dialog.presets #preset-tiles")`)
	var line string
	e.js(`document.getElementById("covers-line").textContent`, &line)
	if line != "Covers term only · Add other products to make a deal" {
		t.Errorf("the covers line %q", line)
	}
	s := e.addTreatyStep()
	if s.Chosen != "yrt" || strings.Join(s.Choices, ",") != "yrt,coinsurance,modco" ||
		strings.Join(s.Tiles, ",") != "qs_yrt,yrt_excess,pool" || strings.Join(s.Titles, "|") != "A share|Above a retention|Excess pool" ||
		strings.Join(s.Links, ",") != "cap,other" {
		t.Errorf("Death claims (YRT): %+v", s)
	}
	e.screenshot("add_treaty_life_yrt")
	e.takes("coinsurance")
	s = e.addTreatyStep()
	if strings.Join(s.Tiles, ",") != "coins_qs,coins_yrt,coins_block" || strings.Join(s.Titles, "|") != "A share|A share, YRT on the rest|In-force block" ||
		strings.Join(s.Links, ",") != "other" {
		t.Errorf("Whole policy (coinsurance): %+v", s)
	}
	e.screenshot("add_treaty_life_coinsurance")
	e.takes("modco")
	if s = e.addTreatyStep(); strings.Join(s.Tiles, ",") != "fw_block" || strings.Join(s.Titles, "|") != "In-force block" {
		t.Errorf("Whole policy, you keep assets: %+v", s)
	}
	// The terms keep the preset's full title.
	e.clickSel(`dialog.presets [data-preset='fw_block']`)
	e.wait(`!!document.getElementById("preset-add")`)
	var head string
	e.js(`document.querySelector("dialog.presets h2").textContent`, &head)
	if head != "Funds withheld block deal" {
		t.Errorf("the terms' heading %q", head)
	}
	e.js(`(() => { document.querySelector("dialog.presets").remove(); return true; })()`, nil)

	// Retention cap opens its terms; Something else the interview.
	e.pickPreset("cap")
	e.js(`document.querySelector("dialog.presets h2").textContent`, &head)
	if head != "Retention cap" {
		t.Errorf("Retention cap opens %q", head)
	}
	e.js(`(() => { document.querySelector("dialog.presets").remove(); return true; })()`, nil)
	e.pickPreset("other")
	e.wait(`!!document.querySelector("#treaty-page")`)

	e.open("/product/fda/reinsurance")
	e.reinsOn()
	e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
	e.js(`(() => { document.querySelector("#reinsurance #add-treaty").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector("dialog.presets #preset-tiles")`)
	s = e.addTreatyStep()
	if s.Chosen != "coinsurance" || strings.Join(s.Choices, ",") != "coinsurance,modco" ||
		strings.Join(s.Tiles, ",") != "coins_qs,coins_block" || strings.Join(s.Links, ",") != "other" {
		t.Errorf("an annuity product: %+v", s)
	}
	e.screenshot("add_treaty_annuity")
	e.noErrors("Add treaty's one question")
}

// SPEC_E1a. Every preset input starts blank: the pool and the cap open
// with two blank reinsurer rows and gray example shares, and Add lists
// what is missing; a share ceded shows 0.5 in gray.
func TestAddTreatyBlankInputs(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/reinsurance")
	e.reinsOn()
	type box struct{ Value, Placeholder string }
	boxes := func(sel string) []box {
		var out []box
		e.js(`[...document.querySelectorAll("dialog.presets `+sel+`")].map(i => ({ Value: i.value, Placeholder: i.placeholder }))`, &out)
		return out
	}
	e.pickPreset("pool")
	var rows int
	e.js(`document.querySelectorAll("dialog.presets [data-reinsurer-row]").length`, &rows)
	if bs := boxes(`input[aria-label$=' share']`); rows != 2 || len(bs) != 2 || bs[0] != (box{"", "0.5"}) || bs[1] != (box{"", "0.5"}) {
		t.Errorf("the pool: %d rows, shares %+v", rows, bs)
	}
	var errText string
	e.js(`document.getElementById("preset-errors").textContent`, &errText)
	if errText != "" {
		t.Errorf("a blank pool shows %q before Add", errText)
	}
	e.screenshot("add_treaty_pool_blank")
	if msg := e.presetAdd(); msg != "Still to enter: Retention, Reinsurers." {
		t.Errorf("Add on a blank pool: %q", msg)
	}
	e.js(`(() => { document.querySelector("dialog.presets").remove(); return true; })()`, nil)

	e.pickPreset("cap")
	e.js(`document.querySelectorAll("dialog.presets [data-reinsurer-row]").length`, &rows)
	low, high := boxes(`input[aria-label$=' share below']`), boxes(`input[aria-label$=' share above']`)
	if rows != 2 || len(low) != 2 || len(high) != 2 || low[0] != (box{"", "0.4"}) || high[1] != (box{"", "0.45"}) {
		t.Errorf("the cap: %d rows, below %+v, above %+v", rows, low, high)
	}
	if kept := boxes(`input[aria-label='Your share']`); len(kept) != 1 || kept[0] != (box{"", "0.1"}) {
		t.Errorf("Your share %+v", kept)
	}
	if msg := e.presetAdd(); msg != "Still to enter: Your share, Your most per life, Reinsurers." {
		t.Errorf("Add on a blank cap: %q", msg)
	}
	e.js(`(() => { document.querySelector("dialog.presets").remove(); return true; })()`, nil)

	e.pickPreset("qs_yrt")
	if share := boxes(`input[aria-label='Share ceded']`); len(share) != 1 || share[0] != (box{"", "0.5"}) {
		t.Errorf("Share ceded %+v", share)
	}
	if msg := e.presetAdd(); msg != "Still to enter: Share ceded, YRT rates." {
		t.Errorf("Add on a blank quota share: %q", msg)
	}
	e.noErrors("blank preset inputs")
}
