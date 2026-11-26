//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// sgBlock is the UL secondary guarantees block's selector.
const sgBlock = `[data-sg-block='universal_life.secondary_guarantees_block']`

// sgItem is a guarantee's row by its name.
func sgItem(name string) string { return sgBlock + ` .item[data-item='` + name + `']` }

// openGuarantee opens a guarantee's row (its form) unless it is open.
func (e *env) openGuarantee(name string) {
	e.t.Helper()
	e.js(`(() => { const r = document.querySelector(`+jsString(sgItem(name))+`); if (r && !r.querySelector(".ibody")) r.querySelector(".ihead").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector(` + jsString(sgItem(name)+` .ibody [data-guarantee]`) + `)`)
}

// addGuarantee adds a guarantee of a kind (its plain name), the kind asked
// first.
func (e *env) addGuarantee(kind string) {
	e.t.Helper()
	e.clickSel(sgBlock + ` [data-add='universal_life.secondary_guarantees']`)
	e.wait(`!!document.querySelector("dialog .kind-pick")`)
	var kinds []string
	e.js(`[...document.querySelectorAll("dialog .kind-opt .kind-name")].map(s => s.textContent)`, &kinds)
	if want := []string{"Shadow account", "Minimum premiums", "Specified premium"}; !slices.Equal(kinds, want) {
		e.t.Errorf("the kinds asked: %v, want %v", kinds, want)
	}
	e.screenshot("ui04_kind_pick")
	e.js(`(() => { const o = [...document.querySelectorAll("dialog .kind-opt")].find(l => l.querySelector(".kind-name").textContent === `+jsString(kind)+`); o.querySelector("input").click();
		[...document.querySelectorAll("dialog button")].find(b => b.textContent === "Add").click(); return true; })()`, nil)
	e.wait(`!document.querySelector("dialog .kind-pick")`)
}

// ulsgBasis loads the saved UL secondary guarantee basis.
func ulsgBasis(t *testing.T, p string) *assumptions.UniversalLife {
	t.Helper()
	b, err := assumptions.LoadBasis(p)
	if err != nil {
		raw, _ := os.ReadFile(p)
		t.Fatalf("the saved file does not load: %v\n%s", err, raw)
	}
	return b.UniversalLife
}

// The block on a UL page with secondary guarantees (SPEC_V11, UI01_3d):
// its groups (Guarantees, collapsed to their names and summaries; Testing,
// the keys every guarantee shares; Lapse while guaranteed; the read-back
// over the whole list).
// "+ Add a guarantee" asks the kind first, for each kind; each new
// guarantee opens with its test fixed by its kind and its kind's inputs
// only; filled in and saved, the file loads with the three new ones.
func TestGuaranteesKindFirst(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_ulsg.yaml")
	e.open("/product/ulsg/features/secondary_guarantees")
	e.wait(`!!document.querySelector("` + strings.ReplaceAll(sgBlock, `"`, `\"`) + `")`)
	var shape struct {
		Groups []string
		Items  []string
		Sums   []string
	}
	e.wait(`[...document.querySelectorAll("` + strings.ReplaceAll(sgBlock, `"`, `\"`) + ` .item .sum")].every(s => s.textContent)`)
	e.js(`(() => { const b = document.querySelector(`+jsString(sgBlock)+`); return { Groups: [...b.querySelectorAll("[data-sg-group]")].map(g => g.dataset.sgGroup),
		Items: [...b.querySelectorAll(".item")].map(i => i.dataset.item), Sums: [...b.querySelectorAll(".item .sum")].map(s => s.textContent) }; })()`, &shape)
	if want := []string{"Guarantees", "Testing", "Lapse while guaranteed", "Read-back"}; !slices.Equal(shape.Groups, want) {
		t.Errorf("the block's groups %v, want %v", shape.Groups, want)
	}
	if !slices.Equal(shape.Items, []string{"nlg", "min85", "spec"}) || shape.Sums[0] != "Shadow account · to age 100 · credited at a rate that varies by policy · own charges and COI" ||
		shape.Sums[2] != "Specified premium · to age 121 · no catch-up" {
		t.Errorf("the collapsed rows: %v %q", shape.Items, shape.Sums)
	}
	if rb := e.readBackFor("universal_life.secondary_guarantees_block"); !strings.HasPrefix(rb, "3 guarantees: nlg (Shadow account") || !strings.Contains(rb, "0.8 × the base lapse rate") {
		t.Errorf("the block's read-back: %q", rb)
	}

	// Specified premium: from the in-force file unless an amount is given.
	e.addGuarantee("Specified premium")
	e.openGuarantee("sg_specified")
	var form struct {
		Test  string
		Parts []string
	}
	e.js(`(() => { const f = document.querySelector(`+jsString(sgItem("sg_specified")+" [data-guarantee]")+`); return { Test: f.querySelector("[data-fixed='kind']").textContent,
		Parts: [...f.querySelectorAll(":scope > [data-part]")].map(p => p.dataset.part) }; })()`, &form)
	if form.Test != "Specified premium" || !slices.Equal(form.Parts, []string{"name", "kind", "duration", "test", "catch_up", "specified_premium_annual"}) {
		t.Errorf("a new specified premium guarantee: %+v", form)
	}
	// The specified premium is the standard field, on Default: each
	// policy's own from the in-force file (UI04).
	var src string
	e.js(`(document.querySelector(`+jsString(sgItem("sg_specified")+" [data-part='specified_premium_annual'] .num[data-source]")+`) || {dataset: {}}).dataset.source || ""`, &src)
	if src != "default" {
		t.Errorf("the specified premium's source: %q, want default", src)
	}
	e.segIn(sgItem("sg_specified"), "Runs", "To age")
	e.setIn(sgItem("sg_specified")+" [data-part='to_age']", "input[type=text]", "90")

	// Minimum premiums: an amount, accumulated annually at 0.03.
	e.addGuarantee("Minimum premiums")
	e.openGuarantee("sg_minimum")
	e.segIn(sgItem("sg_minimum"), "Minimum premium", "An amount")
	e.setIn(sgItem("sg_minimum")+" [data-part='minimum_premium_annual']", "input[type=text]", "1000")
	e.segIn(sgItem("sg_minimum"), "Accumulated", "Annually")
	e.setIn(sgItem("sg_minimum")+" [data-part='interest_rate']", "input[type=text]", "0.03")
	e.segIn(sgItem("sg_minimum"), "Withdrawals count against it", "No")
	e.segIn(sgItem("sg_minimum"), "A missed premium", "Ends the guarantee")
	var ex string
	e.js(`(async () => { for (let i = 0; i < 30 && !document.querySelector(`+jsString(sgItem("sg_minimum")+" [data-formula-example]")+`).textContent.includes("3% per year"); i++) await new Promise(r => setTimeout(r, 100)); return true; })()`, nil)
	e.js(`document.querySelector(`+jsString(sgItem("sg_minimum")+" [data-formula-example]")+`).textContent`, &ex)
	if !strings.Contains(ex, "minimum premiums of 1,000 a year, both accumulated at 3% per year") {
		t.Errorf("the minimum premium test's example: %q", ex)
	}

	// Shadow account: a credited rate by policy year and a COI table.
	e.addGuarantee("Shadow account")
	e.openGuarantee("sg_shadow")
	// The credited rate is the standard field (UI04): typed on Default, a
	// Value for every year.
	e.setIn(sgItem("sg_shadow")+" [data-part='credited_rate_by_policy_year']", ".num[data-source] input[type=text]", "0.045")
	e.clickSel(sgItem("sg_shadow") + ` [data-sg-charges] [data-edit='coi']`)
	e.wait(`!!document.querySelector(` + jsString(sgItem("sg_shadow")+` [data-panel='coi'] [data-part='coi.table'] input`) + `)`)
	e.setIn(sgItem("sg_shadow")+" [data-panel='coi'] [data-part='coi.table']", "input", "ulsg_coi.csv")
	e.setIn(sgItem("sg_shadow")+" [data-panel='coi'] .pair", "input", "1")
	var rows []string
	e.js(`[...document.querySelectorAll(`+jsString(sgItem("sg_shadow")+" [data-sg-charges] .crow[data-row]")+`)].map(r => r.dataset.row)`, &rows)
	if want := []string{"coi", "premium_load", "per_1000"}; !slices.Equal(rows, want) {
		t.Errorf("the shadow charges' rows: %v, want %v", rows, want)
	}
	// The single charges are standard fields under the table, Default none
	// (UI04).
	var singles []string
	e.js(`[...document.querySelectorAll(`+jsString(sgItem("sg_shadow")+" [data-guarantee] > .sg-std .num[data-source]")+`)].map(n => n.dataset.field + ":" + n.dataset.source)`, &singles)
	if !slices.Contains(singles, "Policy fee per month:default") || !slices.Contains(singles, "Charge on account value:default") {
		t.Errorf("the single charges: %v", singles)
	}
	e.wait(`/^Passes while its shadow account is at least 0, for life\. The shadow account is credited 4\.5% every year/.test(document.querySelector(` + jsString(sgItem("sg_shadow")+" [data-item-readback]") + `).textContent)`)
	e.save()
	u := ulsgBasis(t, p)
	byName := map[string]assumptions.SecondaryGuarantee{}
	for _, g := range u.SecondaryGuarantees {
		byName[g.Name] = g
	}
	if len(u.SecondaryGuarantees) != 6 {
		t.Fatalf("%d guarantees saved, want 6", len(u.SecondaryGuarantees))
	}
	if g := byName["sg_specified"]; g.Kind != assumptions.SGSpecifiedPremium || g.ToAge != 90 || g.HasSpecifiedPremium {
		t.Errorf("sg_specified: %+v", g.Kind)
	}
	if g := byName["sg_minimum"]; g.Kind != assumptions.SGCumulativePremium || !g.Lifetime || g.Accrual != assumptions.SGAccrueAnnual || g.InterestRate != 0.03 || g.WithdrawalsReducePremiumsPaid || g.CatchUp {
		t.Errorf("sg_minimum: %s lifetime %v accrual %s rate %v withdrawals %v catch-up %v", g.Kind, g.Lifetime, g.Accrual, g.InterestRate, g.WithdrawalsReducePremiumsPaid, g.CatchUp)
	}
	if g := byName["sg_shadow"]; g.Kind != assumptions.SGShadowAccount || !g.HasCOITable {
		t.Errorf("sg_shadow: %s, COI table %v", g.Kind, g.HasCOITable)
	}
	e.noErrors("guarantees kind first")
}

// Two shadow accounts, each with its own charges: nlg duplicated, the
// copy's policy fee and charge per 1,000 changed in its own table, leave
// nlg's as they were.
func TestGuaranteesTwoShadowAccounts(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_ulsg.yaml")
	e.open("/product/ulsg/features/secondary_guarantees")
	e.wait(`!!document.querySelector(` + jsString(sgItem("nlg")) + `)`)
	e.js(`(() => { [...document.querySelector(`+jsString(sgItem("nlg"))+`).querySelectorAll(".ihead button")].find(b => b.textContent === "Duplicate").click(); return true; })()`, nil)
	e.openGuarantee("nlg_COPY")
	e.setIn(sgItem("nlg_COPY")+" [data-part='policy_fee_monthly']", "input[type=text]", "3")
	// The copy's charge per 1,000 by policy year: a Table, edited on its
	// table page (TB3; saved there).
	e.pasteList(sgItem("nlg_COPY")+" [data-group-row='per_1000']", "0.05, 0.05, 0.05, 0.05, 0.05, 0.01")
	var open bool
	e.js(`!!document.querySelector(`+jsString(sgItem("nlg")+" .ibody")+`)`, &open)
	if open {
		t.Error("nlg's row opened with its copy's")
	}
	e.save()
	u := ulsgBasis(t, p)
	pol := assumptions.Policy{IssueAge: 45}
	fees := map[string][2]float64{}
	for _, g := range u.SecondaryGuarantees {
		if g.Kind != assumptions.SGShadowAccount {
			continue
		}
		fee, _ := g.PolicyFeeMonthly.For(pol)
		per, _ := g.Per1000FaceMonthly.For(pol)
		fees[g.Name] = [2]float64{fee, assumptions.RepeatingVector(per).At(10)}
	}
	if fees["nlg"] != [2]float64{7.5, 0.02} || fees["nlg_COPY"] != [2]float64{3, 0.01} {
		t.Errorf("the shadow accounts' fee and year-10 charge per 1,000: %v", fees)
	}
	e.noErrors("two shadow accounts")
}

// The keys every guarantee shares: tested at each anniversary, charges
// building up as a deficit (its rate then shown), lapses while guaranteed
// at 0.9 × the base rate; the read-back says so and the file holds them.
func TestGuaranteesShared(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_ulsg.yaml")
	e.open("/product/ulsg?s=field-universal_life.deficit_interest_rate")
	e.wait(`!!document.querySelector(` + jsString(sgBlock) + `)`)
	var deficit bool
	e.js(`!!document.querySelector("[id='field-universal_life.deficit_interest_rate']")`, &deficit)
	if deficit {
		t.Error("the deficit rate shows with charges waived")
	}
	e.segIn(sgBlock, "Tested", "Annually")
	e.segIn(sgBlock, "While the account value is zero", "Run a deficit")
	e.wait(`!!document.querySelector("[id='field-universal_life.deficit_interest_rate'] input")`)
	e.setIn("[id='field-universal_life.deficit_interest_rate']", "input", "0.03")
	e.setIn("[id='field-lapse.scalar_while_guaranteed']", "input", "0.9")
	e.wait(`/tested at each policy anniversary.*build up as a deficit, growing at 3% per year.*0\.9 × the base lapse rate/.test(document.querySelector("[data-readback-for='universal_life.secondary_guarantees_block']").textContent)`)
	e.save()
	u := ulsgBasis(t, p)
	scalar, _ := u.LapseScalarWhileGuaranteed.For(assumptions.Policy{IssueAge: 45})
	rate, _ := u.DeficitInterestRate.For(assumptions.Policy{IssueAge: 45})
	if u.SGTestFrequency != assumptions.SGTestAnnual || u.ZeroAVCharges != assumptions.SGDeficit || rate != 0.03 || scalar != 0.9 {
		t.Errorf("saved: %s, %s at %v, lapse × %v", u.SGTestFrequency, u.ZeroAVCharges, rate, scalar)
	}
	e.noErrors("guarantees shared")
}

// The guarantees' openings on the ULSG fixture (EM_3): a row per
// guarantee on Product features, each the standard source field. Each
// row's In-force picks its own column, saved on the guarantee as a read
// of the file (opening_value, premiums_paid, minimum_due); the layout's
// own shadow_account_value, sg_premiums_paid and sg_minimum_due columns
// stay as they were, and each guarantee reads its column per policy.
func TestGuaranteeBalanceColumns(t *testing.T) {
	e := newEnv(t)
	csv := filepath.Join(e.td, "modelpoints_ulsg.csv")
	raw, _ := os.ReadFile(csv)
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	lines[0] += ",SPEC_DUE,MIN85_DUE,SPEC_PAID,MIN85_PAID,NLG_SHADOW"
	lines[1] += ",2200,1800,2100,1700,950"
	for i := 2; i < len(lines); i++ {
		lines[i] += ",,,,,"
	}
	os.WriteFile(csv, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	lp := filepath.Join(e.td, "inforce", "actuarigo_ulsg.yaml")
	layoutBefore, _ := os.ReadFile(lp)
	e.open("/product/ulsg/features")
	want := map[string]string{"nlg:opening_value": "NLG_SHADOW", "min85:premiums_paid": "MIN85_PAID", "min85:minimum_due": "MIN85_DUE", "spec:premiums_paid": "SPEC_PAID", "spec:minimum_due": "SPEC_DUE"}
	var rows []string
	e.wait(`document.querySelectorAll("[data-sg-balance]").length === 5`)
	e.js(`[...document.querySelectorAll("[data-sg-balance]")].map(r => r.dataset.sgBalance)`, &rows)
	if !slices.Equal(rows, []string{"nlg:opening_value", "min85:premiums_paid", "min85:minimum_due", "spec:premiums_paid", "spec:minimum_due"}) {
		t.Errorf("the rows: %v", rows)
	}
	for _, item := range rows {
		if src, _ := e.balanceSource(item); src != "default" {
			t.Errorf("%s starts on %s, want Default", item, src)
		}
		e.pickSource(balanceRow(item), "inforce:"+want[item])
		e.wait(`(document.querySelector(` + jsString(balanceRow(item)+" .num[data-source]") + `) || {dataset: {}}).dataset.source === "inforce"`)
	}
	e.save()
	if after, _ := os.ReadFile(lp); !strings.Contains(string(after), "shadow_account_value:  {column: shadow_account_value}") ||
		!strings.Contains(string(after), "sg_premiums_paid:      {column: sg_premiums_paid}") {
		t.Errorf("the layout's own balance fields moved:\nbefore\n%s\nafter\n%s", layoutBefore, after)
	}
	b, err := assumptions.LoadBasis(filepath.Join(e.td, "liability_assumptions_ulsg.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cells := map[string]string{"NLG_SHADOW": "950", "MIN85_PAID": "1700", "SPEC_PAID": "2100", "MIN85_DUE": "1800", "SPEC_DUE": "2200"}
	l, err := projection.LoadInforceLayout(lp)
	if err != nil {
		t.Fatal(err)
	}
	p := assumptions.Policy{IssueAge: 45, Attrs: map[string]string{}}
	for _, name := range l.Attributes() {
		p.Attrs[name] = cells[strings.TrimPrefix(l.AttributeSource(name), "column ")]
	}
	got := map[string]float64{}
	for _, sg := range b.UniversalLife.SecondaryGuarantees {
		for k, o := range map[string]assumptions.Varying[float64]{"opening_value": sg.OpeningValue, "premiums_paid": sg.PremiumsPaid, "minimum_due": sg.MinimumDue} {
			v, err := o.Given(p)
			if err != nil {
				t.Fatal(err)
			}
			if v != nil {
				got[sg.Name+":"+k] = *v
			}
		}
	}
	for item, col := range want {
		if x, _ := strconv.ParseFloat(cells[col], 64); got[item] != x {
			t.Errorf("%s reads %v, want %v (%s)", item, got[item], x, col)
		}
	}
	e.noErrors("guarantee balance columns")
}
