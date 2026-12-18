//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Premiums block (SPEC_V6) on the term line, whose file sets no
// premium block.

const premiumSource = `[id="field-premium.type"]`

// premiumFieldsShown are the premium inputs drawn, of the source's.
func (e *env) premiumFieldsShown() []string {
	e.t.Helper()
	var out []string
	e.js(`["premium.rate_table", "premium.policy_fee_annual", "premium.modal_factors", "premium.pct_of", "premium.pct_by_policy_year"].filter(k => !!document.querySelector("[id='field-" + k + "']"))`, &out)
	return out
}

// pasteYears types a list by policy year into a field's range editor, as
// Paste a column does.
func (e *env) pasteYears(key, list string) {
	e.t.Helper()
	e.pasteList("[id='field-"+key+"']", list)
}

// readBackSays waits for a block's read-back to hold words with want in
// them (it is asked again a moment after each change) and returns them.
func (e *env) readBackSays(key, want string) string {
	e.t.Helper()
	sel := `[data-readback-for="` + key + `"]`
	var s string
	e.js(`(async () => { for (let i = 0; i < 40; i++) { const el = document.querySelector('`+sel+`'); if (el && !el.classList.contains("pending") && el.textContent.includes(`+jsString(want)+`)) break; await new Promise(r => setTimeout(r, 50)); }
		const el = document.querySelector('`+sel+`'); return el ? el.textContent : ""; })()`, &s)
	return s
}

// Each "The premium comes from" choice shows only its inputs and writes
// premium.type and its keys (UI01_4e: the short words): the in-force file
// (the default: the scheduled premium linked to the in-force column), a
// rate per 1,000 (the rate table and the fee, never the modal factors, no
// scheduled premium), a share of face (the scheduled premium a share,
// Share of set to Face); the read-back follows.
func TestPremiumComesFrom(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	e.open("/product/term/premiums")
	e.wait(`!!document.querySelector('` + premiumSource + ` [role=radiogroup]')`)
	var opts []string
	e.js(`[...document.querySelectorAll('`+premiumSource+` [role=radiogroup] label')].map(l => l.textContent)`, &opts)
	if strings.Join(opts, "|") != "In-force file|Rate per 1,000|Share of face" {
		t.Errorf("the sources: %q", opts)
	}
	if got := e.segChosen(premiumSource, "The premium comes from"); got != "In-force file" {
		t.Errorf("nothing written shows %q", got)
	}
	var linked string
	e.js(`document.querySelector("[data-scheduled-premium] .num.linked .txt").textContent`, &linked)
	if linked != "modal_premium" {
		t.Errorf("the in-force premium: %q", linked)
	}
	if got := e.premiumFieldsShown(); strings.Join(got, ",") != "premium.pct_by_policy_year" {
		t.Errorf("each policy's own premium shows %v", got)
	}
	var old bool
	e.js(`!!document.getElementById("feature-premium_pattern")`, &old)
	if old {
		t.Errorf("the premium pattern switch is still drawn")
	}
	if rb := e.readBackSays("premium.type", "premium-paying years"); !strings.Contains(rb, "Each policy pays its own premium from the in-force file") {
		t.Errorf("read-back: %q", rb)
	}

	// A rate per 1,000.
	e.segIn(premiumSource, "The premium comes from", "Rate per 1,000")
	e.wait(`!!document.querySelector("[id='field-premium.rate_table']")`)
	if got := strings.Join(e.premiumFieldsShown(), ","); got != "premium.rate_table,premium.policy_fee_annual" {
		t.Errorf("a rate per 1,000 shows %s", got)
	}
	var label string
	e.js(`document.querySelector("[id='field-premium.rate_table'] .fname").textContent`, &label)
	if label != "Annual rates per 1,000" {
		t.Errorf("the rate table's label %q", label)
	}
	e.chooseTable("[id='field-premium.rate_table']", filepath.Join(e.td, "term_premium_rates.csv"))
	e.typeIn(`[id='field-premium.policy_fee_annual'] .num input`, "60")
	if rb := e.readBackSays("premium.type", "plus $60"); !strings.Contains(rb, "annual rate per 1,000 for its issue age and policy year (term_premium_rates.csv), times its face at issue ÷ 1,000, plus $60") ||
		!strings.Contains(rb, "split evenly over the due dates") {
		t.Errorf("rate per 1,000 read-back: %q", rb)
	}
	e.js(`(document.querySelector('`+premiumSource+`').scrollIntoView({block: "start"}), true)`, nil)
	e.screenshot("premium_rate_per_1000")
	e.save()
	raw, _ := os.ReadFile(file)
	for _, s := range []string{"type: rate_per_1000", "rate_table: term_premium_rates.csv", "policy_fee_annual: 60"} {
		if !strings.Contains(string(raw), s) {
			t.Errorf("saved, the file has no %q:\n%s", s, raw)
		}
	}

	// A share of face: Of is the face, the only base a term policy has.
	e.segIn(premiumSource, "The premium comes from", "Share of face")
	e.wait(`!!document.querySelector("[data-scheduled-premium='fixed_pct'] .num[data-source=value] input")`)
	if got := strings.Join(e.premiumFieldsShown(), ","); got != "premium.pct_by_policy_year" {
		t.Errorf("a share of face shows %s", got)
	}
	if got := e.segChosen(`[data-premium-of]`, "Share of"); got != "Face" {
		t.Errorf("Share of shows %q, want Face", got)
	}
	e.typeIn("[data-scheduled-premium] .num input", "0.02")
	if rb := e.readBackSays("premium.type", "0.02"); !strings.Contains(rb, "Each policy's annual premium is 2% of its face in every year, split evenly over its due dates.") {
		t.Errorf("share read-back: %q", rb)
	}
	e.js(`(document.querySelectorAll(".toast").forEach((x) => x.remove()), true)`, nil) // the first save's
	e.save()
	raw, _ = os.ReadFile(file)
	for _, s := range []string{"type: fixed_pct", "pct_of: face", "pct_by_policy_year: [0.02]"} {
		if !strings.Contains(string(raw), s) {
			t.Errorf("saved, the file has no %q:\n%s", s, raw)
		}
	}
	for _, s := range []string{"rate_table", "policy_fee_annual"} {
		if strings.Contains(string(raw), s) {
			t.Errorf("saved with a share of face, the file keeps %s:\n%s", s, raw)
		}
	}

	// Back to the in-force file: Share of goes with the share (a fixed
	// amount naming it is refused at load), so the save drops it.
	e.segIn(premiumSource, "The premium comes from", "In-force file")
	e.wait(`!document.querySelector("[data-premium-of]")`)
	e.js(`(document.querySelectorAll(".toast").forEach((x) => x.remove()), true)`, nil)
	e.save()
	raw, _ = os.ReadFile(file)
	for _, s := range []string{"fixed_pct", "pct_of"} {
		if strings.Contains(string(raw), s) {
			t.Errorf("saved with the in-force premium, the file keeps %s:\n%s", s, raw)
		}
	}
	e.noErrors("premium comes from")
}

// Modal factors are not drawn and stay in the file: a file setting them
// lists them under Also set in the file, the read-back says so, and a save
// after another edit keeps them.
func TestPremiumModalFactorsKept(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	raw, _ := os.ReadFile(file)
	os.WriteFile(file, append(raw, []byte("premium:\n  type: rate_per_1000\n  rate_table: term_premium_rates.csv\n  policy_fee_annual: 60\n  modal_factors: {annual: 1, semiannual: 0.52, quarterly: 0.265, monthly: 0.0875}\n")...), 0o644)
	e.open("/product/term?s=field-premium.rate_table")
	e.wait(`!!document.querySelector("[id='field-premium.rate_table']")`)
	if got := e.segChosen(premiumSource, "The premium comes from"); got != "Rate per 1,000" {
		t.Errorf("the file's rate per 1,000 shows %q", got)
	}
	var drawn, also bool
	e.js(`!!document.querySelector("[id='field-premium.modal_factors']")`, &drawn)
	e.js(`!!document.querySelector('[data-also="premium.modal_factors"]')`, &also)
	if drawn || !also {
		t.Errorf("modal factors drawn %v, under Also set in the file %v", drawn, also)
	}
	if rb := e.readBackSays("premium.type", "mode factors"); !strings.Contains(rb, "mode's share set in the file (mode factors)") {
		t.Errorf("read-back: %q", rb)
	}
	e.typeIn(`[id='field-premium.policy_fee_annual'] .num input`, "70")
	e.save()
	raw, _ = os.ReadFile(file)
	for _, s := range []string{"policy_fee_annual: 70", "monthly: 0.0875", "semiannual: 0.52"} {
		if !strings.Contains(string(raw), s) {
			t.Errorf("saved, the file has no %q:\n%s", s, raw)
		}
	}
	e.noErrors("modal factors kept")
}

// The premium change by policy year (UI01_4e): no switch, the standard
// field; a list by policy year is a Table (TB3) of multiples, written as
// scale_by_policy_year and read back.
func TestPremiumChangeSchedule(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	e.open("/product/term/premiums")
	const grid = "[id='field-premium.scale_by_policy_year']"
	e.wait(`!!document.querySelector("` + grid + ` .num")`)
	if e.has("#feature-premium_scale") {
		t.Error("the premium change is still a switch")
	}
	e.pasteYears("premium.scale_by_policy_year", "1, 1, 1, 1, 1, 1.6")
	var text string
	e.js(`document.querySelector("`+grid+` .num .txt").textContent`, &text)
	if text != "By policy year · 2 steps" {
		t.Errorf("the schedule's shape %q", text)
	}
	if rb := e.readBackSays("premium.type", "1.6"); !strings.Contains(rb, "Each policy pays its own premium from the in-force file, and 1.6 times that from year 6.") {
		t.Errorf("read-back: %q", rb)
	}
	e.screenshot("premium_change_schedule")
	raw, _ := os.ReadFile(file)
	if !strings.Contains(string(raw), "scale_by_policy_year: [1, 1, 1, 1, 1, 1.6]") {
		t.Errorf("saved, the file has no schedule:\n%s", raw)
	}
	e.noErrors("premium change schedule")
}

// termOnly is a projection with the term line alone: its format is read
// by no other line.
const termOnly = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: term, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml}
`

// Premiums by year in the in-force file, one column per policy year: the
// In-force file page's picker (Map another field) finds PREM_Y1, PREM_Y2, PREM_Y3 from the
// headers and writes them as the format's columns:, and the row reads
// them; the legacy one cell stays offered.
func TestPremiumsByYearColumns(t *testing.T) {
	e := newEnvWith(t, termOnly)
	csv := filepath.Join(e.td, "modelpoints_term.csv")
	raw, _ := os.ReadFile(csv)
	var out []string
	for i, l := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		if i == 0 {
			out = append(out, l+",PREM_Y1,PREM_Y2,PREM_Y3")
			continue
		}
		out = append(out, l+",100,100,150")
	}
	os.WriteFile(csv, []byte(strings.Join(out, "\n")+"\n"), 0o644)
	e.open("/product/term/premiums")
	// The standard in-force field in Premiums' own group (UI04): on
	// Default, its In-force list offering the family of numbered columns.
	const row = `#main [data-inforce="modal_premium_by_policy_year"]`
	e.wait(`!!document.querySelector(` + jsString(row+" .num[data-source]") + `)`)
	var kind string
	e.js(`document.querySelector(`+jsString(row+" .num")+`).dataset.source`, &kind)
	if kind != "default" {
		t.Errorf("before: the premiums by year are read (%q)", kind)
	}
	e.clickSel(row + " .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='years:0']")`)
	var fam string
	e.js(`document.querySelector(".kmenu button[data-value='years:0']").textContent`, &fam)
	if !strings.Contains(fam, "PREM_Y1 … PREM_Y3") {
		t.Errorf("the In-force list's columns by year: %q", fam)
	}
	e.screenshot("premiums_by_year_picker")
	e.clickSel(".kmenu button[data-value='years:0']")
	e.wait(`document.querySelector(` + jsString(row+" .num") + `).dataset.source === "inforce"`)
	format, _ := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_standard.yaml"))
	if !strings.Contains(string(format), "modal_premium_by_policy_year") || !strings.Contains(string(format), "PREM_Y1") || !strings.Contains(string(format), "PREM_Y3") {
		t.Errorf("the format does not read the columns:\n%s", format)
	}
	var from string
	e.js(`(document.querySelector(`+jsString(row+" .num .txt")+`) || {}).textContent || ""`, &from)
	if !strings.Contains(from, "PREM_Y1") || !strings.Contains(from, "PREM_Y3") {
		t.Errorf("the field reads from %q", from)
	}
	e.noErrors("premiums by year")
}
