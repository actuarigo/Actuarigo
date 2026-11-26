//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/chromedp/chromedp"
)

// featuresProjection adds a whole life line to the tests' projection.
var featuresProjection = e2eProjection + `  - {name: wl, product: whole_life, inforce: modelpoints_wl.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_wl.yaml}
`

// Every product's Product features page and each of its sub-pages draws
// without an error, and the index carries no state but Policies' count
// (UI01_3d). With E2E_SHOTS set, each page is a screenshot (1040 wide).
func TestFeaturesPages(t *testing.T) {
	e := newEnvWith(t, featuresProjection)
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1040, 900)); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"ul", "ulsg", "iul", "iswl", "wl", "preneed", "term", "endowment", "fia", "fda"} {
		e.open("/product/" + line + "/features")
		e.wait(`!!document.querySelector(".kpage[data-section=features]")`)
		if x := e.indexExtras(); len(x) > 0 {
			t.Errorf("%s: the index shows more than names: %v", line, x)
		}
		e.screenshot("ui01_3d_" + line + "_features")
		var subs []string
		e.js(`[...new Set([...document.querySelectorAll("#main a[data-sub]")].map(a => a.dataset.sub))]`, &subs)
		seen := map[string]bool{}
		for len(subs) > 0 {
			sub := subs[0]
			subs = subs[1:]
			if seen[sub] {
				continue
			}
			seen[sub] = true
			e.toSection("features/" + sub)
			e.wait(`!!document.querySelector('.kpage[data-sub="` + sub + `"]')`)
			e.screenshot("ui01_3d_" + line + "_" + sub)
			// A sub-page may lead to another (the minimum cash value).
			var more []string
			e.js(`[...document.querySelectorAll("#main a[data-sub]")].map(a => a.dataset.sub)`, &more)
			subs = append(subs, more...)
		}
		e.noErrors(line + " features")
	}
}

// subState is a sub-page row's state on its section's page (On, Off or
// "").
func (e *env) subState(sub string) string {
	e.t.Helper()
	var s string
	e.wait(`!!document.querySelector('#main a[data-sub="` + sub + `"]')`)
	e.js(`document.querySelector('#main a[data-sub="`+sub+`"] [data-state]').textContent`, &s)
	return s
}

// Secondary guarantees turned on from their sub-page (its master switch),
// a shadow account added and saved: reopened, the index shows no state and
// the section's row says On, the file holds the shadow account.
func TestFeaturesSecondaryGuaranteesOn(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	e.open("/product/ul/features")
	if s := e.subState("secondary_guarantees"); s != "Off" {
		t.Errorf("before: the row says %q", s)
	}
	e.toSection("features/secondary_guarantees")
	e.wait(`!!document.querySelector("[data-master=secondary_guarantees] input[type=checkbox]") && !document.querySelector(` + jsString(sgBlock) + `)`)
	e.clickSel("[data-master=secondary_guarantees] .switch")
	e.wait(`!!document.querySelector(` + jsString(sgBlock) + `)`)
	e.addGuarantee("Shadow account")
	e.openGuarantee("sg_shadow")
	e.setIn(sgItem("sg_shadow")+" [data-part='credited_rate_by_policy_year']", ".num[data-source] input[type=text]", "0.04")
	e.clickSel(sgItem("sg_shadow") + ` [data-sg-charges] [data-edit='coi']`)
	e.wait(`!!document.querySelector(` + jsString(sgItem("sg_shadow")+` [data-panel='coi'] [data-part='coi.table'] input`) + `)`)
	e.setIn(sgItem("sg_shadow")+" [data-panel='coi'] [data-part='coi.table']", "input", "ulsg_coi.csv")
	e.setIn(sgItem("sg_shadow")+" [data-panel='coi'] .pair", "input", "1")
	e.save()
	u := ulsgBasis(t, p)
	shadow := false
	for _, g := range u.SecondaryGuarantees {
		shadow = shadow || g.Kind == assumptions.SGShadowAccount
	}
	if !shadow {
		t.Errorf("saved guarantees %+v: no shadow account", u.SecondaryGuarantees)
	}
	e.open("/product/ul/features")
	if s := e.subState("secondary_guarantees"); s != "On" {
		t.Errorf("after: the row says %q", s)
	}
	for id, want := range map[string]string{"features": "", "loans": "Off", "riders": "Off"} {
		if s := e.indexState(id); s != want {
			t.Errorf("the index shows %q on %s, want %q", s, id, want)
		}
	}
	e.noErrors("secondary guarantees on")
}

// The corridor switched to Table shows its table as a sub-row; a table
// typed in is saved as the corridor.
func TestFeaturesCorridorTable(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	os.WriteFile(filepath.Join(e.td, "corridor_ul.csv"), []byte("attained_age,rate\n0,2.5\n40,2.5\n100,1\n"), 0o644)
	e.open("/product/ul/features/death_benefit")
	e.wait(`!!document.querySelector("[data-corridor] .seg") && !document.querySelector("[data-corridor-table]")`)
	e.clickSel("[data-corridor] label[data-value=table]")
	e.wait(`!!document.querySelector("[data-corridor-table] .num input")`)
	e.typeIn("[data-corridor-table] .num input", "corridor_ul.csv")
	e.save()
	raw, _ := os.ReadFile(p)
	if !regexp.MustCompile(`(?m)^\s+corridor: "?corridor_ul\.csv"?\s*$`).Match(raw) {
		t.Errorf("the corridor is not saved as the table:\n%s", raw)
	}
	e.clickSel("[data-corridor] label[data-value=gpt]")
	e.wait(`!document.querySelector("[data-corridor-table]")`)
	e.noErrors("corridor table")
}

// Whole life: Extended term shows what it covers and its mortality as
// sub-rows; Face chosen and saved, the file holds both.
func TestFeaturesExtendedTerm(t *testing.T) {
	e := newEnvWith(t, featuresProjection)
	p := filepath.Join(e.td, "liability_assumptions_wl.yaml")
	e.open("/product/wl/features")
	e.wait(`!!document.querySelector("[id='field-eti_election'] label[data-value='1']")`)
	e.clickSel("[id='field-eti_election'] label[data-value='1']")
	e.wait(`!!document.querySelector("[id='field-eti_amount'].sub label[data-value='face']") && !!document.querySelector("[id='field-eti_mortality_scalar'] .row.sub")`)
	e.clickSel("[id='field-eti_amount'] label[data-value='face']")
	e.save()
	raw, _ := os.ReadFile(p)
	if !regexp.MustCompile(`(?m)^eti_election: 1\s*$`).Match(raw) || !regexp.MustCompile(`(?m)^eti_amount: face\s*$`).Match(raw) {
		t.Errorf("extended term not saved:\n%s", raw)
	}
	e.noErrors("extended term")
}

// featureRows are Product features' sub-page rows: each "label: state"
// (state On, Off or "").
func (e *env) featureRows() []string {
	e.t.Helper()
	var rows []string
	e.wait(`!!document.querySelector("#main a[data-sub]")`)
	e.js(`[...document.querySelectorAll("#main a[data-sub]")].map(a => a.querySelector(".lbl > span").textContent + ": " + a.querySelector("[data-state]").textContent)`, &rows)
	return rows
}

// An FDA's Product features lists its features, a row each (UI02_3e):
// Surrender charge (with the free amount), Market value adjustment and
// Minimum cash value, each with its On or Off; the MVA's row opens its
// page, whose switch on opens its terms. An FIA shows the same rows.
// A term's Benefits list the return of premium and the graded
// death benefit from the in-force file.
func TestFeatureRows(t *testing.T) {
	e := newEnvWith(t, featuresProjection)
	e.open("/product/fia/features")
	if got, want := strings.Join(e.featureRows(), " | "), "Surrender charge:  | Market value adjustment: Off | Minimum cash value: On"; got != want {
		t.Errorf("the FIA's rows: %q, want %q", got, want)
	}
	// The page says each feature once, in its row's summary: no read-back
	// repeats them (UI02_3f).
	var readBacks int
	e.js(`document.querySelectorAll("#main [data-readback-for]").length`, &readBacks)
	if readBacks != 0 {
		t.Errorf("the FIA's Product features has %d read-backs beside its rows", readBacks)
	}
	e.noErrors("FIA features")

	e.open("/product/term/features")
	e.wait(`!!document.querySelector("#main [data-inforce=rop]") && !!document.querySelector("#main [data-inforce=graded]")`)
	var labels []string
	// The face is on Current balances (CB1).
	e.js(`["face", "rop", "graded"].filter(k => document.querySelector("#main [data-inforce=" + k + "]")).map(k => document.querySelector("#main [data-inforce=" + k + "] .fname").textContent)`, &labels)
	if strings.Join(labels, "|") != "Return of premium|Graded death benefit" {
		t.Errorf("the term's Benefits: %v", labels)
	}
	e.noErrors("term features")

	// Last: the MVA switched on is left unsaved.
	e.open("/product/fda/features")
	if got, want := strings.Join(e.featureRows(), " | "), "Surrender charge:  | Market value adjustment: Off | Minimum cash value: On"; got != want {
		t.Errorf("the FDA's rows: %q, want %q", got, want)
	}
	var sum string
	e.wait(`document.querySelector('#main [data-summary="surrender"]').textContent !== ""`)
	e.js(`document.querySelector('#main [data-summary="surrender"]').textContent`, &sum)
	if !strings.HasPrefix(sum, "A surrender pays the account value") || strings.Contains(sum, "MVA") || strings.Contains(sum, "minimum") {
		t.Errorf("the surrender charge's summary: %q", sum)
	}
	e.js(`document.querySelectorAll("#main [data-readback-for]").length`, &readBacks)
	if readBacks != 0 {
		t.Errorf("the FDA's Product features has %d read-backs beside its rows", readBacks)
	}
	e.screenshot("ui02_3e_fda_features")
	e.clickSel(`#main a[data-sub="mva"]`)
	e.wait(`location.hash.split("?")[0].endsWith("/features/mva") && !!document.querySelector("#feature-mva .switch input")`)
	if e.featureIsOn("mva") {
		t.Error("the FDA's MVA is on")
	}
	e.clickSel("#feature-mva .switch input")
	e.wait(`!!document.querySelector('.kpage[data-sub="mva"] [data-mva-terms]')`)
	e.toSection("features")
	if s := e.subState("mva"); s != "On" {
		t.Errorf("MVA on: its row says %q", s)
	}
	e.noErrors("FDA features")
}
