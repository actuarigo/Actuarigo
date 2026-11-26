//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// rowsIn are a range editor's rows within sel, each "years|values".
func (e *env) rowsIn(sel string) []string {
	e.t.Helper()
	var rows []string
	e.js(`[...document.querySelectorAll(`+jsString(sel+" .rangetable .rrow:not(.rhead)")+`)].map(r => {
		const y = r.querySelector(".ryears"); const yt = y ? [...y.childNodes].map(n => n.value ?? n.textContent).join("") : "";
		return yt + "|" + [...r.querySelectorAll(".rval")].map(td => { const i = td.querySelector("input"); return i ? i.value : td.textContent; }).join("/"); })`, &rows)
	return rows
}

// headIn is a range editor's column heads within sel.
func (e *env) headIn(sel string) []string {
	e.t.Helper()
	var head []string
	e.js(`[...document.querySelectorAll(`+jsString(sel+" .rangetable .rhead .rc")+`)].map(c => c.textContent)`, &head)
	return head
}

// fileHas fails unless the file holds every line.
func fileHas(t *testing.T, path string, lines ...string) {
	t.Helper()
	raw, _ := os.ReadFile(path)
	for _, l := range lines {
		if !strings.Contains(string(raw), l) {
			t.Errorf("%s lacks %q:\n%s", filepath.Base(path), l, raw)
		}
	}
}

// cellsIn are a list field's values within sel, as its table page holds
// them (TB3: a list by year is a Table), a comma list; none for a field
// not on Table.
func (e *env) cellsIn(sel string) []string {
	e.t.Helper()
	var on bool
	e.js(`!!document.querySelector(`+jsString(sel+" .num[data-source=table] a[data-table-open]")+`)`, &on)
	if !on {
		return nil
	}
	return []string{e.listOf(sel)}
}

// Commissions (UI01_4d, preneed): On premium's Upfront and Trail, by
// policy year (a source field and a Table) read back the file's
// values and save; Chargebacks, a switch, its base (Upfront / All) and its
// lists on lapse and on death under it; the page's read-back after each
// change.
func TestCommissionsSchedule(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions.yaml")
	raw, _ := os.ReadFile(p)
	text := strings.Replace(string(raw), "  upfront_pct_of_premium: 0.00 ", "  upfront_pct_of_premium: 0.55 ", 1)
	text = strings.Replace(text, "  trail_pct_of_premium_by_policy_year: []", "  trail_pct_of_premium_by_policy_year: [0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.02]", 1)
	if text == string(raw) {
		t.Fatal("the preneed fixture's commissions are not the ones this test knows")
	}
	os.WriteFile(p, []byte(text), 0o644)
	e.open("/product/preneed/commissions")
	const up, trail = `[id="field-commissions.upfront_pct_of_premium"]`, `[id="field-commissions.trail_pct_of_premium_by_policy_year"]`
	e.wait(`!!document.querySelector('` + up + ` [data-varied] .num input') && !!document.querySelector('` + trail + ` .num[data-source=table]')`)
	var groups []string
	e.js(`[...document.querySelectorAll(".kpage > .kgroup > .gh > span:first-child")].map(x => x.textContent)`, &groups)
	if !slices.Equal(groups, []string{"On premium", "Chargebacks", "Read-back"}) {
		t.Errorf("the groups %v", groups)
	}
	var upfront string
	e.js(`document.querySelector('`+up+` [data-varied] .num input').value`, &upfront)
	if got := e.cellsIn(trail); upfront != "0.55" || len(got) != 1 || got[0] != "0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.02" {
		t.Errorf("read back: upfront %q, trail %q", upfront, got)
	}
	var picks int
	e.js(`document.querySelectorAll("#picks-commissions, .picks").length`, &picks)
	if picks != 0 {
		t.Errorf("%d tick lists on Commissions", picks)
	}
	if rb := e.readBackFor("commissions"); rb != "Commissions are 55% of premium in year 1, 5% in years 2–10, then 2%. There are no chargebacks." {
		t.Errorf("the read-back: %q", rb)
	}
	e.typeIn(up+` [data-varied] .num input`, "0.6")
	e.pasteList(trail, "0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.03")
	e.wait(`/60% of premium in year 1, 5% in years 2–10, then 3%/.test(document.querySelector('[data-readback-for="commissions"]').textContent)`)
	e.chargesShot("UI01_4d_preneed_commissions")

	// Chargebacks on: a share of every commission paid so far; all back
	// on a lapse or death in year 1, half on a lapse in year 2.
	base := `[id="field-commissions.chargebacks.base"]`
	var shown bool
	if e.js(`!!document.querySelector('`+base+`')`, &shown); shown {
		t.Error("chargebacks off, their base is shown")
	}
	e.clickSel("#feature-chargebacks .switch input")
	e.wait(`!!document.querySelector('` + base + `')`)
	if got := e.segChosen(base, "Chargeback base"); got != "Upfront" {
		t.Errorf("the base shown: %q", got)
	}
	e.segIn(base, "Chargeback base", "All")
	e.pasteList(`[id="field-commissions.chargebacks.lapse_by_policy_year"]`, "1, 0.5")
	e.pasteList(`[id="field-commissions.chargebacks.death_by_policy_year"]`, "1")
	want := "Commissions are 60% of premium in year 1, 5% in years 2–10, then 3%. A lapse in year 1 pays back all of the commissions paid so far, in year 2 half of it; a death in year 1 pays back all of the commissions paid so far."
	e.wait(`document.querySelector('[data-readback-for="commissions"]').textContent === ` + jsString(want))
	e.chargesShot("UI01_4d_preneed_commissions_chargebacks")
	var saved bool
	if e.js(saveClick, &saved); !saved {
		t.Fatal("not saved")
	}
	fileHas(t, p, "upfront_pct_of_premium: 0.6", "trail_pct_of_premium_by_policy_year: [0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.03]",
		"base: all", "lapse_by_policy_year: [1, 0.5]", "death_by_policy_year: [1]")
	// Reopened, the same.
	e.open("/product/preneed/commissions")
	e.wait(`!!document.querySelector('` + base + `')`)
	if got := e.cellsIn(`[id="field-commissions.chargebacks.lapse_by_policy_year"]`); len(got) != 1 || got[0] != "1, 0.5" {
		t.Errorf("reopened, the lapse chargebacks: %q", got)
	}
	if got := e.segChosen(base, "Chargeback base"); got != "All" {
		t.Errorf("reopened, the base: %q", got)
	}
	e.noErrors("commissions")
}

// UL's commissions on premium (UI01_4d): UL takes no upfront or trail on
// premium (the engine's commissions_on_premium), so On premium is the two
// lists, up to target and above target; On account value a switch, on
// while the file gives a commission there. An edit writes its own key
// only.
func TestCommissionsAtTarget(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	before, _ := os.ReadFile(p)
	e.open("/product/ul/commissions")
	const up = `[id="field-universal_life.commissions_on_premium.up_to_target_by_policy_year"]`
	const above = `[id="field-universal_life.commissions_on_premium.excess_by_policy_year"]`
	e.wait(`!!document.querySelector('` + up + ` .num[data-source=table]') && !!document.querySelector('` + above + ` .num[data-source]')`)
	var upfront, onAV bool
	e.js(`!!document.querySelector('[id="field-commissions.upfront_pct_of_premium"]')`, &upfront)
	e.js(`!!document.querySelector("#feature-commissions_on_av.on [id='field-commissions.trail_pct_of_av_by_policy_year'] .num[data-source]")`, &onAV)
	if upfront || !onAV {
		t.Errorf("UL: an upfront on premium %v; the account value's trail under its switch %v", upfront, onAV)
	}
	if got := e.cellsIn(up); len(got) != 1 || got[0] != "0.85, 0.05, 0.05, 0.05, 0.05, 0.02" {
		t.Errorf("up to target %q", got)
	}
	e.pasteList(up, "0.85, 0.05, 0.05, 0.05, 0.05, 0.03")
	e.wait(`/85% of premium up to target in year 1, 5% in years 2–5, then 3%; 3% of premium above target in year 1, then 2%; 0.1% of account value per year from year 3/.test(document.querySelector('[data-readback-for="commissions"]').textContent)`)
	e.chargesShot("UI01_4d_ul_commissions")
	e.save()
	after, _ := os.ReadFile(p)
	if d := lineDiff(before, after); !slices.Equal(d, []string{"+    up_to_target_by_policy_year: [0.85, 0.05, 0.05, 0.05, 0.05, 0.03]", "-    up_to_target_by_policy_year: [0.85, 0.05, 0.05, 0.05, 0.05, 0.02]"}) {
		t.Errorf("saving changed %q", d)
	}
	e.noErrors("commissions at target")
}

// Expenses (UI01_4d, a new FDA's): the groups Acquisition, Each year and
// Inflation, every row shown (no tick list, nothing to add); the premium
// tax a muted crumb to Premiums, where it is set; the Acquisition rows
// save, changing their keys only; the read-back says them, the per-policy
// amount growing with inflation.
func TestExpensesTable(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("fda", "f1")
	e.toSection("expenses")
	e.wait(`!!document.querySelector("[id='field-expenses.acquisition.per_policy'] [data-varied] .num input")`)
	var page struct {
		Groups, Rows []string
		Crumb        string
		Picks        int
	}
	e.js(`(() => ({ Groups: [...document.querySelectorAll(".kpage > .kgroup > .gh > span:first-child")].map(x => x.textContent),
		Rows: [...document.querySelectorAll(".kpage .group > .field[data-key]")].map(f => f.dataset.key),
		Crumb: (document.querySelector("a[data-crumb=premiums]") || {}).textContent || "",
		Picks: document.querySelectorAll(".picks, [data-add-expense]").length }))()`, &page)
	if !slices.Equal(page.Groups, []string{"Acquisition", "Each year", "Inflation", "Read-back"}) {
		t.Errorf("the groups %v", page.Groups)
	}
	want := []string{"expenses.acquisition.per_policy", "expenses.acquisition.per_1000_face", "expenses.acquisition.pct_of_first_year_premium",
		"expenses.per_policy_annual", "expenses.pct_of_premium", "expenses.pct_of_av", "expenses.inflation"}
	if !slices.Equal(page.Rows, want) || page.Crumb != "Premium taxSet on Premiums ›" || page.Picks != 0 {
		t.Errorf("the rows %v, the crumb %q, %d tick lists", page.Rows, page.Crumb, page.Picks)
	}
	if rb := e.readBackFor("expenses"); rb != "No expenses." {
		t.Errorf("no expenses read back %q", rb)
	}
	p := filepath.Join(e.td, "liability_assumptions_f1.yaml")
	before, _ := os.ReadFile(p)
	e.typeIn(`[id='field-expenses.acquisition.per_policy'] [data-varied] .num input`, "250")
	e.typeIn(`[id='field-expenses.acquisition.pct_of_first_year_premium'] [data-varied] .num input`, "0.1")
	e.wait(`document.querySelector('[data-readback-for="expenses"]').textContent === "Acquisition: $250 per policy and 10% of first-year premium."`)
	e.save()
	after, _ := os.ReadFile(p)
	d := lineDiff(before, after)
	slices.Sort(d)
	if !slices.Equal(d, []string{"+    pct_of_first_year_premium: 0.1", "+    per_policy: 250", "-    pct_of_first_year_premium: 0", "-    per_policy: 0"}) {
		t.Errorf("saving changed %q, want only the two acquisition expenses", d)
	}
	// Inflation grows the per-policy amounts.
	e.typeIn(`[id='field-expenses.inflation'] input`, "0.025")
	e.wait(`document.querySelector('[data-readback-for="expenses"]').textContent === "Acquisition: $250 per policy, growing 2.5% per year, and 10% of first-year premium."`)
	e.chargesShot("UI01_4d_fda_expenses")
	// The crumb leads to Premiums, where the premium tax is set.
	e.clickSel("a[data-crumb=premiums]")
	e.wait(`location.hash.startsWith("#/product/f1/premiums") && !!document.querySelector("[id='field-expenses.premium_tax']")`)
	e.save()
	fileHas(t, p, "per_policy: 250", "inflation: 0.025")
	e.noErrors("expenses")
}
