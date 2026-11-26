//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	fdaCharge = "account_value.contract.surrender_charge_by_policy_year"
	fiaCharge = "fixed_indexed_annuity.contract.surrender_charge_by_policy_year"
)

// surrenderBlock is what What a surrender pays draws: the fields in it, in
// page order, after its heading and before the next.
func (e *env) surrenderBlock() []string {
	e.t.Helper()
	var keys []string
	// Its own page (Product features › Surrender charge): the group's
	// rows in order.
	e.js(`(() => { const g = document.querySelector("#main .kpage .group"); if (!g) return []; const out = [];
		for (const el of g.children) { if (el.dataset.key) out.push(el.dataset.key); else if (el.id && el.id.startsWith("feature-")) out.push(el.id); else if (el.dataset.sub) out.push("sub-" + el.dataset.sub); else if (el.matches(".block-end")) out.push("end"); }
		return out; })()`, &keys)
	return keys
}

// Product features › Surrender charge on an FDA: the charge, the free
// amount (a source field), the free amount on a full surrender, then the
// formula and the read-back (the MVA and the minimum cash value are rows
// of Product features, UI02_3e); the minimum cash value's sentence (on its
// page) writes its three keys; Free on a full surrender No changes the
// formula's lines.
func TestSurrenderBlockFDA(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fda/features/surrender")
	e.wait(`!!document.getElementById("readback-` + fdaCharge + `")`)
	want := []string{fdaCharge, "account_value.contract.free_withdrawal", "account_value.contract.free_withdrawal_on_full_surrender", "end"}
	if got := e.surrenderBlock(); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("the block draws %v, want %v", got, want)
	}
	var parts struct{ Column, After, Labels, Features string }
	e.js(`(() => ({ Column: (document.querySelector("[id='field-`+fdaCharge+`'] .num .txt") || {}).textContent || "",
		After: document.querySelector("[id='field-account_value.contract.free_withdrawal'] .num .unit").textContent,
		Labels: [...document.querySelectorAll("[id='field-account_value.contract.free_withdrawal_on_full_surrender'] .seg label")].map(l => l.textContent).join("|"),
		Features: !!document.querySelector("#section-Features-and-riders #feature-mva, #section-Features-and-riders #feature-minimum_cash_value") + "" }))()`, &parts)
	if parts.Column != "By policy year · varies by plan" || parts.After != "share" ||
		parts.Labels != "Yes|No, withdrawals only" || parts.Features != "false" {
		t.Errorf("the block's parts: %+v", parts)
	}
	if rb := e.readBackFor(fdaCharge); !strings.HasPrefix(rb, "A surrender pays the account value less a surrender charge that varies by policy, with 10% of the account value free of the charge.") {
		t.Errorf("the read-back: %q", rb)
	}
	formula := func() string {
		var s string
		e.js(`document.querySelector("[data-surrender-formula]").textContent`, &s)
		return s
	}
	if f := formula(); !strings.Contains(f, "Surrender value = free amount + (account value − free amount) × (1 − surrender charge)") ||
		!strings.Contains(f, "never less than the minimum cash value") || !strings.Contains(f, "10,000 + 90,000 × (1 − 0.04) = 96,400") ||
		!strings.Contains(f, "the minimum cash value after 2 years from a 100,000 premium is 89,259") {
		t.Errorf("the formula: %q", f)
	}

	// The minimum cash value's three source fields (its own page) write its three keys.
	const mcv = "account_value.contract.minimum_cash_value."
	e.toSection("features")
	if s := e.subState("minimum_cash_value"); s != "On" {
		t.Errorf("the minimum cash value's row says %q", s)
	}
	e.toSection("features/minimum_cash_value")
	value := func(k string) string {
		return "[id='field-" + mcv + k + "'] [data-varied] .num[data-source=value] input"
	}
	e.typeIn(value("premium_pct"), "0.9")
	e.typeIn(value("rate"), "0.02")
	e.typeIn(value("annual_fee"), "30")
	// The sentence is the minimum cash value row's summary on Product
	// features; the surrender page's read-back is the charge and the free
	// amount only (UI02_3f).
	e.toSection("features")
	e.wait(`document.querySelector('#main [data-summary="minimum_cash_value"]').textContent === "Never less than 90% of premiums, less withdrawals, growing at 2% per year, less $30 per year"`)
	e.toSection("features/surrender")
	if rb := e.readBackFor(fdaCharge); strings.Contains(rb, "never less than") || strings.Contains(rb, "MVA") {
		t.Errorf("the surrender page's read-back says more than the charge and the free amount: %q", rb)
	}
	// Free on a full surrender No: the formula says the free amount is 0.
	e.pick("[id='field-account_value.contract.free_withdrawal_on_full_surrender']", "No, withdrawals only")
	e.wait(`document.querySelector("[data-surrender-formula]").textContent.includes("free only as a withdrawal")`)
	e.save()
	raw, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_fda.yaml"))
	for _, w := range []string{"premium_pct: 0.9", "rate: 0.02", "annual_fee: 30", `free_withdrawal_on_full_surrender: "false"`} {
		if !strings.Contains(string(raw), w) {
			t.Errorf("saved without %q:\n%s", w, raw)
		}
	}
	e.js(`document.getElementById("field-`+fdaCharge+`").scrollIntoView(); true`, nil)
	e.screenshot("surrender_fda")
	e.noErrors("surrender block FDA")
}

// mvaPage is the FDA's Product features › Market value adjustment page.
const mvaPage = `.kpage[data-sub="mva"]`

// The MVA: switched on on its own page (Product features › Market value
// adjustment, UI02_3e), its terms open in place; its period is written
// from the crediting's guarantee period, never asked, and follows it; the
// formula switch changes the formula line and example; Done folds it to
// its summary; Product features' row says On with the MVA's summary, and
// the surrender's read-back adds the MVA.
func TestSurrenderMVA(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fda/features/mva")
	e.wait(`!!document.querySelector("#feature-mva .switch input")`)
	e.clickSel("#feature-mva .switch input")
	e.wait(`!!document.querySelector('` + mvaPage + ` [data-mva-terms]')`)
	var asked int
	e.js(`document.querySelectorAll('`+mvaPage+` [data-part="period_months"] input').length`, &asked)
	if asked != 0 {
		t.Error("the MVA asks for its period")
	}
	var years string
	e.js(`document.querySelector('`+mvaPage+` [data-years-left]').textContent`, &years)
	if !strings.HasPrefix(years, "In the guarantee period: 1 year from issue") {
		t.Errorf("years left: %q", years)
	}
	mvaFormula := func() string {
		var s string
		e.js(`document.querySelector('`+mvaPage+` [data-formula="mva"]').textContent`, &s)
		return s
	}
	if f := mvaFormula(); !strings.Contains(f, "MVA = ((1 + crediting rate) ÷ (1 + market rate)) to the power of the years left − 1") || !strings.Contains(f, "MVA = −2.82% (standard; linear: −3%)") {
		t.Errorf("the standard formula: %q", f)
	}
	e.pick(mvaPage+` [data-part='formula']`, "Linear")
	e.wait(`document.querySelector('` + mvaPage + ` [data-formula="mva"]').textContent.includes("MVA = (crediting rate − market rate) × years left")`)
	if f := mvaFormula(); !strings.Contains(f, "MVA = −3% (linear; standard: −2.82%)") {
		t.Errorf("the linear example: %q", f)
	}
	e.js(`(() => { const s = document.querySelector('`+mvaPage+` select[data-key="market_rate.tenor"]'); s.value = s.options[s.options.length - 1].value; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.typeIn(mvaPage+` input[data-key='market_rate.spread']`, "0.005")
	e.typeIn(mvaPage+` input[data-key='floor']`, "-0.1")
	e.typeIn(mvaPage+` input[data-key='cap']`, "0.1")
	e.js(`document.getElementById("feature-mva").scrollIntoView(); true`, nil)
	e.screenshot("surrender_mva")
	e.save()
	raw, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_fda.yaml"))
	if s := string(raw); !strings.Contains(s, "market_value_adjustment:") || !strings.Contains(s, "period_months: 12") || !strings.Contains(s, "formula: linear") || !strings.Contains(s, "spread: 0.005") {
		t.Errorf("the saved MVA:\n%s", raw)
	}
	// The guarantee period changed: the MVA's period follows, written in
	// the same turn as the guarantee period, so a save straight after has
	// both.
	e.toSection("crediting")
	e.typeIn("[id='field-account_value.crediting'] [data-part='guarantee_months'] input", "24")
	e.save()
	raw, _ = os.ReadFile(filepath.Join(e.td, "liability_assumptions_fda.yaml"))
	if !strings.Contains(string(raw), "period_months: 24") || !strings.Contains(string(raw), "guarantee_months: 24") {
		t.Errorf("the MVA's period did not follow the guarantee period:\n%s", raw)
	}
	e.toSection("features/mva")
	e.wait(`document.querySelector('` + mvaPage + ` [data-years-left]').textContent.startsWith("In the guarantee period: 2 years from issue")`)
	e.click(mvaPage, "Done")
	var sum string
	e.js(`document.querySelector('`+mvaPage+` [data-mva-summary]').textContent`, &sum)
	if !strings.HasPrefix(sum, "On: 2-year period, linear,") || !strings.Contains(sum, "scenario rate + 0.5%, between −10% and 10%") {
		t.Errorf("the summary: %q", sum)
	}
	// Product features: the MVA's row On, its summary the formula and the
	// market rate.
	e.toSection("features")
	if s := e.subState("mva"); s != "On" {
		t.Errorf("the MVA's row says %q", s)
	}
	e.wait(`document.querySelector('#main [data-summary="mva"]').textContent.startsWith("Linear, against the ")`)
	var row string
	e.js(`document.querySelector('#main [data-summary="mva"]').textContent`, &row)
	if !strings.Contains(row, "scenario rate plus 0.5%") {
		t.Errorf("the MVA's row summary: %q", row)
	}
	e.toSection("features/surrender")
	// The MVA is its own row's summary; the surrender page's read-back
	// does not repeat it (UI02_3f).
	if rb := e.readBackFor(fdaCharge); strings.Contains(rb, "MVA") {
		t.Errorf("the surrender read-back with the MVA on: %q", rb)
	}
	e.noErrors("surrender MVA")
}

// The FIA’s Surrender charge page shows its formula and read-back with
// the adjustment switched off.
func TestSurrenderBlockFIA(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fia/features/surrender")
	e.wait(`!!document.getElementById("readback-` + fiaCharge + `")`)
	got := strings.Join(e.surrenderBlock(), " ")
	if strings.Contains(got, "mva") || !strings.HasPrefix(got, fiaCharge) || !strings.HasSuffix(got, "end") {
		t.Errorf("the FIA's block draws %s", got)
	}
	var f string
	e.js(`document.querySelector("[data-surrender-formula]").textContent`, &f)
	if strings.Contains(f, "MVA") || !strings.Contains(f, "× (1 − surrender charge)") {
		t.Errorf("the FIA's formula: %q", f)
	}
	if rb := e.readBackFor(fiaCharge); !strings.HasPrefix(rb, "A surrender pays the account value") || strings.Contains(rb, "MVA") {
		t.Errorf("the FIA's read-back: %q", rb)
	}
	e.noErrors("surrender block FIA")
}
