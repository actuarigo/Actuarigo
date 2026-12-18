//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// Walk finding 97, Done means b: the finding's cases replayed in the
// browser on a copy of the holdings mappings fixture
// (testdata/holdings_mappings: one portfolio, bonds, ABS, commercial
// mortgage loans and external assets, 15 holdings each, three to a group
// G1 to G5 in the grp column). Each case sets a holdings mapping on its
// class's page to a Table or to Varies by › grp rules (and Everyone
// else), chooses Save and check, opens the model again in a fresh server
// and tab, reads the rules back in the Varies by editor, and checks what
// the Holdings files page, the holdings table and the class's read-backs
// show; then it chooses the original column again and checks that the
// holdings are back as they were and the format is byte for byte the
// fixture's. Holdings fields no page lists per holding (sector, segment,
// call price, cap, vendor duration) are checked in the class summary
// the class's pages read (GET /api/asset-classes/summary), beside the
// read-backs that do show them.

// hmGroupOf is a holding's group (0 to 4): holdings are in file order, three to a group (rows 1 to
// 3 G1, 4 to 6 G2, …).
func hmGroupOf(i int) int { return i / 3 }

// hmEnv is a server and a tab on a fresh copy of the fixture model; the
// model's folder.
func hmEnv(t *testing.T) (*env, string) {
	t.Helper()
	parallel(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "holdings_mappings")
	if err := os.CopyFS(model, os.DirFS("../../../testdata/holdings_mappings")); err != nil {
		t.Fatal(err)
	}
	run := "projection: projection.yaml\nout: " + filepath.Join(dir, "out") + "\n"
	if err := os.WriteFile(filepath.Join(model, "e2e_run.yaml"), []byte(run), 0o644); err != nil {
		t.Fatal(err)
	}
	return hmStart(t, model), model
}

// hmStart is a fresh server and tab on the model as it is now (the
// model opened again: nothing kept from the earlier page).
func hmStart(t *testing.T, model string) *env {
	t.Helper()
	dir := filepath.Dir(model)
	run := filepath.Join(model, "e2e_run.yaml")
	return startServer(t, needChrome(t), model, userDirs{config: filepath.Join(dir, "config"), home: dir}, nil, func(s *gui.Server) { s.OpenRunFile(run) })
}

// hmSection opens a section of a class's page, its read-backs drawn.
func (e *env) hmSection(class, section string) {
	e.t.Helper()
	e.open("/assets/classes")
	e.wait(`!!document.querySelector(".pcard[data-class]")`)
	e.bondPage(class, section)
}

// hmSource is where the row of field says its value comes from now:
// default, value, inforce, table or varies.
func (e *env) hmSource(field string) string {
	e.t.Helper()
	var s string
	e.js(`(document.querySelector('#inforce-`+field+` [data-inforce-key]') || { dataset: {} }).dataset.inforceSource || ""`, &s)
	return s
}

// hmWaitSource waits for field's row to read from source.
func (e *env) hmWaitSource(field, source string) {
	e.t.Helper()
	e.wait(`!!document.querySelector('#inforce-` + field + ` [data-inforce-key][data-inforce-source="` + source + `"]')`)
}

// hmOpenRules opens field's Varies by… › grp: the values dialog.
func (e *env) hmOpenRules(field string) {
	e.t.Helper()
	e.openMenu("#inforce-" + field)
	e.clickSel(`.kmenu button[data-value="more:Varies by…"]`)
	e.wait(`!!document.querySelector('.kmenu[data-menu=varies-by] button[data-value="grp"]:not(:disabled)')`)
	e.clickSel(`.kmenu[data-menu=varies-by] button[data-value="grp"]`)
	e.wait(`!!document.querySelector('dialog [data-vary-by="grp"] [data-vary-value=""]')`)
}

// hmRules sets field to rules by grp through the page: a value for each
// group (G1 to G5; "" leaves the group to Everyone else) and Everyone
// else's (rest, "" for none), saved in the dialog.
func (e *env) hmRules(field string, vals [5]string, rest string) {
	e.t.Helper()
	e.hmOpenRules(field)
	want := map[string]string{"": rest}
	for g, v := range vals {
		want[fmt.Sprintf("G%d", g+1)] = v
	}
	var bad []string
	e.js(`(() => { const want = `+jsMap(want)+`, bad = [];
		for (const [k, v] of Object.entries(want)) {
			const i = document.querySelector('dialog [data-vary-value="' + k + '"]');
			if (!i) { bad.push(k + ": no box"); continue; }
			i.value = v; i.dispatchEvent(new Event("input")); i.dispatchEvent(new Event("change"));
			if (i.value !== v) bad.push(k + ": " + v + " is not offered (" + [...(i.options || [])].map((o) => o.value).join(",") + ")");
		}
		return bad; })()`, &bad)
	if len(bad) > 0 {
		e.t.Fatalf("%s's values: %v", field, bad)
	}
	e.js(`(document.querySelector("dialog .dfoot .primary").click(), true)`, nil)
	e.wait(`!document.querySelector('dialog [data-vary-by]')`)
	e.hmWaitSource(field, "varies")
}

// hmShownRules opens field's Varies by… › grp again and reads each box
// (G1 to G5, "" Everyone else), then cancels.
func (e *env) hmShownRules(field string) map[string]string {
	e.t.Helper()
	e.hmOpenRules(field)
	var got map[string]string
	e.js(`Object.fromEntries([...document.querySelectorAll('dialog [data-vary-value]')].map((i) => [i.dataset.varyValue, i.value]))`, &got)
	e.js(`([...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Cancel").click(), true)`, nil)
	e.wait(`!document.querySelector('dialog [data-vary-by]')`)
	return got
}

// hmColumn reads field from column col again (the source menu's
// In-force pick).
func (e *env) hmColumn(field, col string) {
	e.t.Helper()
	e.openMenu("#inforce-" + field)
	e.wait(`!!document.querySelector('.kmenu button[data-value="inforce:` + col + `"]')`)
	e.clickSel(`.kmenu button[data-value="inforce:` + col + `"]`)
	e.wait(`!!document.querySelector('#inforce-` + field + ` [data-inforce-key][data-inforce-source="inforce"][data-mapped="` + col + `"]')`)
}

// hmTable reads field from the table file at path (Table… › Choose a
// file…).
func (e *env) hmTable(field, path string) {
	e.t.Helper()
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
	e.chooseTable("#inforce-"+field, path)
	e.hmWaitSource(field, "table")
}

// hmSaveCheck is the page's Save and check.
func (e *env) hmSaveCheck() {
	e.t.Helper()
	var ok bool
	e.js(saveClick, &ok)
	if !ok {
		var banner string
		e.js(`[...document.querySelectorAll(".banner")].map((b) => b.textContent).join(" | ")`, &banner)
		e.t.Fatalf("Save and check did not save: %s", banner)
	}
}

// hmReadback is a class section's read-backs, as the page shows them.
func (e *env) hmReadback(class, section string) string {
	e.t.Helper()
	e.hmSection(class, section)
	e.wait(`!!document.querySelector("#main .readback") && document.querySelector("#main .readback").textContent.trim() !== ""`)
	var rb string
	e.js(`[...document.querySelectorAll("#main .readback")].map((r) => r.textContent).join(" ")`, &rb)
	return rb
}

// hmCounts is how many holdings of class hold each value of field, as
// the class summary its pages read counts them (numbers written as Go's
// shortest form, so 1.0 and 1 are one value).
func (e *env) hmCounts(class, field string) map[string]int {
	e.t.Helper()
	var raw map[string]int
	e.js(`(async () => { const { api } = await import("./api.js"); const s = await api.classSummary(`+jsString(class)+`);
		return ((s.fields || {})[`+jsString(field)+`] || {}).counts || {}; })()`, &raw)
	out := map[string]int{}
	for k, n := range raw {
		if f, err := strconv.ParseFloat(k, 64); err == nil {
			k = strconv.FormatFloat(f, 'g', -1, 64)
		}
		out[k] += n
	}
	return out
}

// hmPage is what Assets › Holdings files shows for the portfolio: the
// card's line, each file's numbers and rejected rows, its load errors and
// the holdings table's rows (by asset: rating, par).
type hmPage struct {
	Held    string               `json:"held"`
	Files   map[string]string    `json:"files"`
	Rejects map[string]string    `json:"rejects"`
	Errors  string               `json:"errors"`
	Rows    map[string][2]string `json:"rows"`
	Table   string               `json:"table"`
}

func (e *env) hmHoldings() hmPage {
	e.t.Helper()
	e.open("/assets/holdings")
	e.wait(`!!document.querySelector('.holdingscard[data-portfolio="mapped"]') && !!document.querySelector('#holdings-table-mapped .tablebox') && !/Reading the holdings/.test(document.querySelector('#holdings-table-mapped .tablebox').textContent)`)
	var p hmPage
	e.js(`(() => { const card = document.querySelector('.holdingscard[data-portfolio="mapped"]');
		const base = (f) => f.split(/[\\/]/).pop();
		return {
			held: card.querySelector("header > span").textContent,
			files: Object.fromEntries([...card.querySelectorAll(".assetfile[data-file]")].map((f) => [base(f.dataset.file), f.children[1].textContent])),
			rejects: Object.fromEntries([...card.querySelectorAll("[data-rejects]")].map((r) => [base(r.dataset.rejects), r.textContent])),
			errors: [...card.querySelectorAll(".note, .banner")].map((n) => n.textContent).join(" | "),
			rows: Object.fromEntries([...card.querySelectorAll("[data-holdings-table] tbody tr")].map((r) => [r.dataset.asset, [r.cells[3].firstChild ? r.cells[3].firstChild.textContent : "", r.cells[4].textContent]])),
			table: document.querySelector('#holdings-table-mapped .tablebox').textContent,
		}; })()`, &p)
	return p
}

// hmAccepts fails unless the card says file's 15 rows are all accepted
// and the card's line holds held (its count of that record).
func hmAccepts(t *testing.T, where string, p hmPage, file, held string) {
	t.Helper()
	if got := p.Files[file]; !strings.HasPrefix(got, "15 rows, 15 accepted, 0 rejected") {
		t.Errorf("%s: %s on Holdings files reads %q (rejected: %q; errors: %q), want all 15 accepted", where, file, got, p.Rejects[file], p.Errors)
	}
	if !strings.Contains(p.Held, held) {
		t.Errorf("%s: the portfolio's line reads %q, want %q", where, p.Held, held)
	}
}

// hmPrefixRows are the table's rows of one class (their IDs start with
// prefix), in ID order.
func hmPrefixRows(p hmPage, prefix string) []string {
	var ids []string
	for id := range p.Rows {
		if strings.HasPrefix(id, prefix) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// hmSameRows fails unless the table's rows are the original ones.
func hmSameRows(t *testing.T, where string, got, want hmPage) {
	t.Helper()
	if !maps.Equal(got.Rows, want.Rows) {
		for id, w := range want.Rows {
			if got.Rows[id] != w {
				t.Errorf("%s: %s reads %v, originally %v", where, id, got.Rows[id], w)
			}
		}
		if len(got.Rows) != len(want.Rows) {
			t.Errorf("%s: %d holdings, originally %d", where, len(got.Rows), len(want.Rows))
		}
	}
	if !maps.Equal(got.Files, want.Files) {
		t.Errorf("%s: the files read %v, originally %v", where, got.Files, want.Files)
	}
}

// hmSameFormat fails unless the class's format is byte for byte the
// fixture's.
func hmSameFormat(t *testing.T, where, model, format string) {
	t.Helper()
	now, _ := os.ReadFile(filepath.Join(model, format))
	was, _ := os.ReadFile(filepath.Join("../../../testdata/holdings_mappings", format))
	if !bytes.Equal(now, was) {
		t.Errorf("%s: back to its column, %s is not the fixture's:\n%s", where, format, now)
	}
}

// hmWantRules fails unless the Varies by editor reads back the values
// entered (numbers compared as numbers).
func hmWantRules(t *testing.T, where string, got map[string]string, vals [5]string, rest string) {
	t.Helper()
	want := map[string]string{"": rest}
	for g, v := range vals {
		want[fmt.Sprintf("G%d", g+1)] = v
	}
	same := func(a, b string) bool {
		x, e1 := strconv.ParseFloat(a, 64)
		y, e2 := strconv.ParseFloat(b, 64)
		return a == b || (e1 == nil && e2 == nil && x == y)
	}
	for k, w := range want {
		if !same(got[k], w) {
			t.Errorf("%s: reopened, the Varies by editor reads %q for %q, saved %q (all: %v)", where, got[k], k, w, got)
		}
	}
}

// hmGroupCounts are the counts five group values give (three holdings
// each), numbers in Go's shortest form.
func hmGroupCounts(vals [5]string) map[string]int {
	out := map[string]int{}
	for _, v := range vals {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			v = strconv.FormatFloat(f, 'g', -1, 64)
		}
		out[v] += 3
	}
	return out
}

// jsMap is a JavaScript object literal of m.
func jsMap(m map[string]string) string {
	var b strings.Builder
	b.WriteString("{")
	for _, k := range slices.Sorted(maps.Keys(m)) {
		b.WriteString(jsString(k) + ": " + jsString(m[k]) + ",")
	}
	b.WriteString("}")
	return b.String()
}

// hmMoney is n as the Holdings page writes an amount.
func hmMoney(n int) string { return commas(n) }

// 1. Bonds › Current balances › Par amount by rules: every bond accepted,
// each with its group's par; back to par, every bond's original par.
func TestHoldingsMappingsBondPar(t *testing.T) {
	e, model := hmEnv(t)
	orig := e.hmHoldings()
	hmAccepts(t, "the fixture", orig, "bonds.csv", "15 bonds")
	pars := [5]string{"1050000", "1080000", "1110000", "1140000", "1170000"}
	e.hmSection("Bonds", "balances")
	e.hmRules("par", pars, "1000000")
	e.hmSaveCheck()

	e = hmStart(t, model)
	e.hmSection("Bonds", "balances")
	if s := e.hmSource("par"); s != "varies" {
		t.Errorf("reopened, Par amount reads from %q, want Varies by", s)
	}
	hmWantRules(t, "Par amount", e.hmShownRules("par"), pars, "1000000")
	p := e.hmHoldings()
	hmAccepts(t, "Par amount by rules", p, "bonds.csv", "15 bonds")
	ids := hmPrefixRows(p, "B")
	if len(ids) != 15 {
		t.Fatalf("Par amount by rules: the holdings table shows %d bonds, want 15 (%s)", len(ids), p.Table)
	}
	for i, id := range ids {
		n, _ := strconv.Atoi(pars[hmGroupOf(i)])
		if got := p.Rows[id][1]; got != hmMoney(n) {
			t.Errorf("Par amount by rules: %s's par reads %q, want G%d's %s", id, got, hmGroupOf(i)+1, hmMoney(n))
		}
	}
	if !strings.Contains(p.Files["bonds.csv"], "par 16,650,000") {
		t.Errorf("Par amount by rules: bonds.csv's par %q, want 16,650,000 (3 × the five groups' par)", p.Files["bonds.csv"])
	}

	e.hmSection("Bonds", "balances")
	e.hmColumn("par", "par")
	e.hmSaveCheck()
	hmSameRows(t, "Par amount back to its column", e.hmHoldings(), orig)
	hmSameFormat(t, "Par amount", model, "formats/bonds.yaml")
	e.noErrors("bond par by rules")
}

// 2. Bonds › Classification › Rating by rules: each bond shows its
// group's rating, none blank; back to rating, the originals.
func TestHoldingsMappingsBondRating(t *testing.T) {
	e, model := hmEnv(t)
	orig := e.hmHoldings()
	ratings := [5]string{"AA", "A", "BBB", "BB", "AAA"}
	e.hmSection("Bonds", "classification")
	e.hmRules("rating", ratings, "A")
	e.hmSaveCheck()

	e = hmStart(t, model)
	e.hmSection("Bonds", "classification")
	if s := e.hmSource("rating"); s != "varies" {
		t.Errorf("reopened, Rating reads from %q, want Varies by", s)
	}
	hmWantRules(t, "Rating", e.hmShownRules("rating"), ratings, "A")
	p := e.hmHoldings()
	hmAccepts(t, "Rating by rules", p, "bonds.csv", "15 bonds")
	ids := hmPrefixRows(p, "B")
	if len(ids) != 15 {
		t.Fatalf("Rating by rules: the holdings table shows %d bonds, want 15", len(ids))
	}
	for i, id := range ids {
		if got := p.Rows[id][0]; got != ratings[hmGroupOf(i)] {
			t.Errorf("Rating by rules: %s's rating reads %q, want G%d's %s", id, got, hmGroupOf(i)+1, ratings[hmGroupOf(i)])
		}
	}
	if rb := e.hmReadback("Bonds", "classification"); !strings.Contains(rb, "3 AAA, 3 AA, 3 A, 3 BBB, 3 BB") {
		t.Errorf("Rating by rules: Classification's read-back %q", rb)
	}

	e.hmSection("Bonds", "classification")
	e.hmColumn("rating", "rating")
	e.hmSaveCheck()
	hmSameRows(t, "Rating back to its column", e.hmHoldings(), orig)
	hmSameFormat(t, "Rating", model, "formats/bonds.yaml")
	e.noErrors("bond rating by rules")
}

// 3. Bonds › Classification › Sector and Segment by rules with an
// Everyone else value: each bond takes its group's label (no Other);
// back to their columns, the originals.
func TestHoldingsMappingsBondSectorSegment(t *testing.T) {
	e, model := hmEnv(t)
	orig := e.hmHoldings()
	origRB := e.hmReadback("Bonds", "classification")
	sectors := [5]string{"corporate", "private", "municipal", "agency", "treasury"}
	segments := [5]string{"s1", "s2", "s3", "s4", "s5"}
	e.hmSection("Bonds", "classification")
	e.hmRules("asset_class", sectors, "corporate")
	e.hmRules("segment", segments, "core")
	e.hmSaveCheck()

	e = hmStart(t, model)
	e.hmSection("Bonds", "classification")
	for _, f := range []string{"asset_class", "segment"} {
		if s := e.hmSource(f); s != "varies" {
			t.Errorf("reopened, %s reads from %q, want Varies by", f, s)
		}
	}
	hmWantRules(t, "Sector", e.hmShownRules("asset_class"), sectors, "corporate")
	hmWantRules(t, "Segment", e.hmShownRules("segment"), segments, "core")
	rb := e.hmReadback("Bonds", "classification")
	for _, s := range sectors {
		if !strings.Contains(rb, s+" 20%") {
			t.Errorf("Sector by rules: Classification's read-back %q has no %q", rb, s+" 20%")
		}
	}
	if strings.Contains(strings.ToLower(rb), "other") {
		t.Errorf("Sector by rules: Classification's read-back %q says Other", rb)
	}
	for f, vals := range map[string][5]string{"asset_class": sectors, "segment": segments} {
		if got, want := e.hmCounts("Bonds", f), hmGroupCounts(vals); !maps.Equal(got, want) {
			t.Errorf("%s by rules: the class's holdings hold %v, want %v", f, got, want)
		}
	}
	p := e.hmHoldings()
	hmAccepts(t, "Sector and Segment by rules", p, "bonds.csv", "15 bonds")

	e.hmSection("Bonds", "classification")
	e.hmColumn("asset_class", "asset_class")
	e.hmColumn("segment", "segment")
	e.hmSaveCheck()
	hmSameRows(t, "Sector and Segment back to their columns", e.hmHoldings(), orig)
	if rb := e.hmReadback("Bonds", "classification"); rb != origRB {
		t.Errorf("Sector back to its column: the read-back %q, originally %q", rb, origRB)
	}
	if got := e.hmCounts("Bonds", "segment"); !maps.Equal(got, map[string]int{"core": 15}) {
		t.Errorf("Segment back to its column: %v, want core for all 15", got)
	}
	hmSameFormat(t, "Sector and Segment", model, "formats/bonds.yaml")
	e.noErrors("bond sector and segment by rules")
}

// 4. Bonds › Calls › Call price by rules: every callable bond accepted
// with its group's price; the file's accepted count is the portfolio's
// count of bonds and the table's.
func TestHoldingsMappingsBondCallPrice(t *testing.T) {
	e, model := hmEnv(t)
	orig := e.hmHoldings()
	prices := [5]string{"1", "1.01", "1.02", "1.03", "1.04"}
	e.hmSection("Bonds", "calls")
	e.hmRules("call_price", prices, "1.02")
	e.hmSaveCheck()

	e = hmStart(t, model)
	e.hmSection("Bonds", "calls")
	if s := e.hmSource("call_price"); s != "varies" {
		t.Errorf("reopened, Call price reads from %q, want Varies by", s)
	}
	hmWantRules(t, "Call price", e.hmShownRules("call_price"), prices, "1.02")
	if rb := e.hmReadback("Bonds", "calls"); !strings.Contains(rb, "15 bonds are callable") {
		t.Errorf("Call price by rules: Calls' read-back %q", rb)
	}
	if got, want := e.hmCounts("Bonds", "call_price"), hmGroupCounts(prices); !maps.Equal(got, want) {
		t.Errorf("Call price by rules: the bonds' call prices %v, want %v", got, want)
	}
	p := e.hmHoldings()
	hmAccepts(t, "Call price by rules", p, "bonds.csv", "15 bonds")
	if n := len(hmPrefixRows(p, "B")); n != 15 {
		t.Errorf("Call price by rules: the card accepts 15 bonds, the holdings table shows %d", n)
	}

	e.hmSection("Bonds", "calls")
	e.hmColumn("call_price", "call_price")
	e.hmSaveCheck()
	hmSameRows(t, "Call price back to its column", e.hmHoldings(), orig)
	if got := e.hmCounts("Bonds", "call_price"); !maps.Equal(got, map[string]int{"1": 15}) {
		t.Errorf("Call price back to its column: %v, want 1 for all 15", got)
	}
	hmSameFormat(t, "Call price", model, "formats/bonds.yaml")
	e.noErrors("bond call price by rules")
}

// 5. ABS › Current balances › Accrued interest by rules: each tranche's
// accrued interest is its group's, the class's accrual not zero.
func TestHoldingsMappingsABSAccrued(t *testing.T) {
	e, model := hmEnv(t)
	orig := e.hmHoldings()
	if rb := e.hmReadback("ABS", "balances"); !strings.Contains(rb, "$25,500 accrued interest") {
		t.Fatalf("the fixture's ABS read-back %q", rb)
	}
	acc := [5]string{"500", "1000", "1500", "2000", "2500"}
	e.hmSection("ABS", "balances")
	e.hmRules("accrued_interest", acc, "1200")
	e.hmSaveCheck()

	e = hmStart(t, model)
	e.hmSection("ABS", "balances")
	if s := e.hmSource("accrued_interest"); s != "varies" {
		t.Errorf("reopened, Accrued interest reads from %q, want Varies by", s)
	}
	hmWantRules(t, "Accrued interest", e.hmShownRules("accrued_interest"), acc, "1200")
	if rb := e.hmReadback("ABS", "balances"); !strings.Contains(rb, "$22,500 accrued interest") {
		t.Errorf("Accrued interest by rules: Current balances' read-back %q, want $22,500 accrued interest (3 × (500 + 1,000 + 1,500 + 2,000 + 2,500))", rb)
	}
	if got, want := e.hmCounts("ABS", "accrued_interest"), hmGroupCounts(acc); !maps.Equal(got, want) {
		t.Errorf("Accrued interest by rules: the tranches' accrued interest %v, want %v", got, want)
	}
	hmAccepts(t, "Accrued interest by rules", e.hmHoldings(), "abs.csv", "15 structured")

	e.hmSection("ABS", "balances")
	e.hmColumn("accrued_interest", "accrued_interest")
	e.hmSaveCheck()
	hmSameRows(t, "Accrued interest back to its column", e.hmHoldings(), orig)
	if rb := e.hmReadback("ABS", "balances"); !strings.Contains(rb, "$25,500 accrued interest") {
		t.Errorf("Accrued interest back to its column: the read-back %q", rb)
	}
	hmSameFormat(t, "Accrued interest", model, "formats/abs.yaml")
	e.noErrors("ABS accrued interest by rules")
}

// 6. ABS › Coupon › Coupon cap by a Table, then by rules: the floating
// tranches carry their group's cap; back to cap, 8.5% on every one.
func TestHoldingsMappingsABSCap(t *testing.T) {
	e, model := hmEnv(t)
	orig := e.hmHoldings()
	caps := [5]string{"0.07", "0.075", "0.08", "0.083", "0.09"}
	table := filepath.Join(model, "formats", "tables", "cap.csv")
	os.MkdirAll(filepath.Dir(table), 0o755)
	body := "grp,value\n"
	for g, v := range caps {
		body += fmt.Sprintf("G%d,%s\n", g+1, v)
	}
	if err := os.WriteFile(table, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	check := func(where string, e *env) {
		t.Helper()
		if got, want := e.hmCounts("ABS", "cap"), hmGroupCounts(caps); !maps.Equal(got, want) {
			t.Errorf("%s: the tranches' caps %v, want %v", where, got, want)
		}
		if rb := e.hmReadback("ABS", "coupon"); !strings.Contains(rb, "15 are floating") {
			t.Errorf("%s: Coupon's read-back %q", where, rb)
		}
		hmAccepts(t, where, e.hmHoldings(), "abs.csv", "15 structured")
	}

	e.hmSection("ABS", "coupon")
	e.hmTable("cap", table)
	e.hmSaveCheck()
	e = hmStart(t, model)
	e.hmSection("ABS", "coupon")
	if s := e.hmSource("cap"); s != "table" {
		t.Errorf("reopened, Coupon cap reads from %q, want Table", s)
	}
	var shown string
	e.js(`document.querySelector('#inforce-cap [data-inforce-key]').textContent`, &shown)
	if !strings.Contains(shown, "cap.csv") {
		t.Errorf("reopened, Coupon cap's field reads %q, want the table cap.csv", shown)
	}
	check("Coupon cap by a Table", e)

	e.hmSection("ABS", "coupon")
	e.hmRules("cap", caps, "0.083")
	e.hmSaveCheck()
	e = hmStart(t, model)
	e.hmSection("ABS", "coupon")
	if s := e.hmSource("cap"); s != "varies" {
		t.Errorf("reopened, Coupon cap reads from %q, want Varies by", s)
	}
	hmWantRules(t, "Coupon cap", e.hmShownRules("cap"), caps, "0.083")
	check("Coupon cap by rules", e)

	e.hmSection("ABS", "coupon")
	e.hmColumn("cap", "cap")
	e.hmSaveCheck()
	hmSameRows(t, "Coupon cap back to its column", e.hmHoldings(), orig)
	if got := e.hmCounts("ABS", "cap"); !maps.Equal(got, map[string]int{"0.085": 15}) {
		t.Errorf("Coupon cap back to its column: %v, want 8.5%% for all 15", got)
	}
	hmSameFormat(t, "Coupon cap", model, "formats/abs.yaml")
	e.noErrors("ABS coupon cap by a table and rules")
}

// 7. ABS › Credit › Own default rate by rules: the tranches carry their
// group's rate, which the expected loss shows.
func TestHoldingsMappingsABSDefaultRate(t *testing.T) {
	e, model := hmEnv(t)
	orig := e.hmHoldings()
	origRB := e.hmReadback("ABS", "credit")
	if !strings.Contains(origRB, "$17,100") {
		t.Fatalf("the fixture's ABS Credit read-back %q", origRB)
	}
	rates := [5]string{"0.001", "0.002", "0.003", "0.004", "0.005"}
	e.hmSection("ABS", "credit")
	e.hmRules("default_rate", rates, "0.0025")
	e.hmSaveCheck()

	e = hmStart(t, model)
	e.hmSection("ABS", "credit")
	if s := e.hmSource("default_rate"); s != "varies" {
		t.Errorf("reopened, Own default rate reads from %q, want Varies by", s)
	}
	hmWantRules(t, "Own default rate", e.hmShownRules("default_rate"), rates, "0.0025")
	// Year 1's expected loss: each group's face (1.53m, 1.62m, 1.71m,
	// 1.80m, 1.89m) at its rate (10 to 50 bps): $26,550.
	if rb := e.hmReadback("ABS", "credit"); !strings.Contains(rb, "$26,550") {
		t.Errorf("Own default rate by rules: Credit's read-back %q, want year 1's expected loss $26,550", rb)
	}
	if got, want := e.hmCounts("ABS", "default_rate"), hmGroupCounts(rates); !maps.Equal(got, want) {
		t.Errorf("Own default rate by rules: the tranches' rates %v, want %v", got, want)
	}
	hmAccepts(t, "Own default rate by rules", e.hmHoldings(), "abs.csv", "15 structured")

	e.hmSection("ABS", "credit")
	e.hmColumn("default_rate", "default_rate")
	e.hmSaveCheck()
	hmSameRows(t, "Own default rate back to its column", e.hmHoldings(), orig)
	if rb := e.hmReadback("ABS", "credit"); rb != origRB {
		t.Errorf("Own default rate back to its column: the read-back %q, originally %q", rb, origRB)
	}
	hmSameFormat(t, "Own default rate", model, "formats/abs.yaml")
	e.noErrors("ABS own default rate by rules")
}

// 8. Commercial mortgage loans › Outstanding balance and Penalty by
// rules: every loan accepted with its group's balance; Penalty the kind
// chosen (yield maintenance, defeasance), not None.
func TestHoldingsMappingsMortgageBalancePenalty(t *testing.T) {
	e, model := hmEnv(t)
	orig := e.hmHoldings()
	const cml = "Commercial mortgage loans"
	origRB := e.hmReadback(cml, "prepayments")
	if !strings.Contains(origRB, "Penalties: 15 none") {
		t.Fatalf("the fixture's Prepayments read-back %q", origRB)
	}
	bals := [5]string{"2100000", "2200000", "2300000", "2400000", "2500000"}
	pens := [5]string{"yield_maintenance", "defeasance", "yield_maintenance", "defeasance", ""}
	e.hmSection(cml, "balances")
	e.hmRules("par", bals, "2000000")
	e.hmSaveCheck()
	e.hmSection(cml, "prepayments")
	e.hmRules("penalty_type", pens, "yield_maintenance")
	e.hmSaveCheck()

	e = hmStart(t, model)
	e.hmSection(cml, "balances")
	if s := e.hmSource("par"); s != "varies" {
		t.Errorf("reopened, Outstanding balance reads from %q, want Varies by", s)
	}
	hmWantRules(t, "Outstanding balance", e.hmShownRules("par"), bals, "2000000")
	e.hmSection(cml, "prepayments")
	if s := e.hmSource("penalty_type"); s != "varies" {
		t.Errorf("reopened, Penalty reads from %q, want Varies by", s)
	}
	hmWantRules(t, "Penalty", e.hmShownRules("penalty_type"), pens, "yield_maintenance")
	p := e.hmHoldings()
	hmAccepts(t, "Outstanding balance and Penalty by rules", p, "mortgages.csv", "15 mortgage loans")
	ids := hmPrefixRows(p, "M")
	if len(ids) != 15 {
		t.Fatalf("Outstanding balance by rules: the holdings table shows %d loans, want 15", len(ids))
	}
	for i, id := range ids {
		n, _ := strconv.Atoi(bals[hmGroupOf(i)])
		if got := p.Rows[id][1]; got != hmMoney(n) {
			t.Errorf("Outstanding balance by rules: %s's par reads %q, want G%d's %s", id, got, hmGroupOf(i)+1, hmMoney(n))
		}
	}
	rb := e.hmReadback(cml, "prepayments")
	if !strings.Contains(rb, "9 yield maintenance") || !strings.Contains(rb, "6 defeasance") || strings.Contains(rb, "none") {
		t.Errorf("Penalty by rules: Prepayments' read-back %q, want 9 yield maintenance and 6 defeasance, none None", rb)
	}
	want := map[string]int{"yield_maintenance": 9, "defeasance": 6}
	if got := e.hmCounts(cml, "penalty_type"); !maps.Equal(got, want) {
		t.Errorf("Penalty by rules: the loans' penalties %v, want %v", got, want)
	}

	e.hmSection(cml, "balances")
	e.hmColumn("par", "par")
	e.hmSaveCheck()
	e.hmSection(cml, "prepayments")
	e.hmColumn("penalty_type", "penalty_type")
	e.hmSaveCheck()
	hmSameRows(t, "Outstanding balance and Penalty back to their columns", e.hmHoldings(), orig)
	if rb := e.hmReadback(cml, "prepayments"); rb != origRB {
		t.Errorf("Penalty back to its column: the read-back %q, originally %q", rb, origRB)
	}
	hmSameFormat(t, "Outstanding balance and Penalty", model, "formats/mortgages.yaml")
	e.noErrors("mortgage balance and penalty by rules")
}

// 9. External cash flows › Apply defaults by Yes and No rules and an
// Everyone else value, and Vendor duration by rules: each holding takes
// its group's value.
func TestHoldingsMappingsExternal(t *testing.T) {
	e, model := hmEnv(t)
	orig := e.hmHoldings()
	origRB := e.hmReadback("External", "credit")
	if !strings.Contains(origRB, "Defaults are applied to 8 of 15 holdings") {
		t.Fatalf("the fixture's External Credit read-back %q", origRB)
	}
	apply := [5]string{"Y", "N", "Y", "", ""}
	durs := [5]string{"3", "4", "5", "6", "7"}
	e.hmSection("External", "credit")
	e.hmRules("apply_defaults", apply, "N")
	e.hmSaveCheck()
	e.hmSection("External", "balances")
	e.hmRules("vendor_duration", durs, "4.5")
	e.hmSaveCheck()

	e = hmStart(t, model)
	e.hmSection("External", "credit")
	if s := e.hmSource("apply_defaults"); s != "varies" {
		t.Errorf("reopened, Apply defaults reads from %q, want Varies by", s)
	}
	hmWantRules(t, "Apply defaults", e.hmShownRules("apply_defaults"), apply, "N")
	e.hmSection("External", "balances")
	if s := e.hmSource("vendor_duration"); s != "varies" {
		t.Errorf("reopened, Vendor duration reads from %q, want Varies by", s)
	}
	hmWantRules(t, "Vendor duration", e.hmShownRules("vendor_duration"), durs, "4.5")
	if rb := e.hmReadback("External", "credit"); !strings.Contains(rb, "Defaults are applied to 6 of 15 holdings") {
		t.Errorf("Apply defaults by rules: Credit's read-back %q, want 6 of 15 (G1 and G3 Yes)", rb)
	}
	if got, want := e.hmCounts("External", "apply_defaults"), map[string]int{"Y": 6, "N": 9}; !maps.Equal(got, want) {
		t.Errorf("Apply defaults by rules: the holdings' flags %v, want %v", got, want)
	}
	if got, want := e.hmCounts("External", "vendor_duration"), hmGroupCounts(durs); !maps.Equal(got, want) {
		t.Errorf("Vendor duration by rules: the holdings' durations %v, want %v", got, want)
	}
	hmAccepts(t, "Apply defaults and Vendor duration by rules", e.hmHoldings(), "external.csv", "15 external")

	e.hmSection("External", "credit")
	e.hmColumn("apply_defaults", "apply_defaults")
	e.hmSaveCheck()
	e.hmSection("External", "balances")
	e.hmColumn("vendor_duration", "vendor_duration")
	e.hmSaveCheck()
	hmSameRows(t, "Apply defaults and Vendor duration back to their columns", e.hmHoldings(), orig)
	if rb := e.hmReadback("External", "credit"); rb != origRB {
		t.Errorf("Apply defaults back to its column: the read-back %q, originally %q", rb, origRB)
	}
	if got := e.hmCounts("External", "vendor_duration"); got["4.5"] == 0 {
		t.Errorf("Vendor duration back to its column: %v", got)
	}
	hmSameFormat(t, "Apply defaults and Vendor duration", model, "formats/external.yaml")
	e.noErrors("external apply defaults and vendor duration by rules")
}

// 10. A mapping with options of its own (Done means e): the bonds' Rating
// read through a code table and Par amount with a scale, each given a
// Table, then rules, with the app opened again between, and then its
// column again: the format is byte for byte as it was, code table and
// scale included.
func TestHoldingsMappingsRestoreOptions(t *testing.T) {
	e, model := hmEnv(t)
	format := filepath.Join(model, "formats", "bonds.yaml")
	raw, err := os.ReadFile(format)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(raw), "  rating: {column: rating}", "  rating: {column: rating, values: {AAA: AAA, AA: AA, A: A, BBB: BBB, BB: BB, Aaa: AAA}}", 1)
	text = strings.Replace(text, "  par: {column: par}", "  par: {column: par, scale: 1.0}", 1)
	if text == string(raw) {
		t.Fatal("the fixture's bonds format has no rating or par column to give options")
	}
	if err := os.WriteFile(format, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	orig := e.hmHoldings()
	for _, c := range []struct {
		field, section, rest string
		vals                 [5]string
	}{
		{"rating", "classification", "A", [5]string{"AA", "A", "BBB", "BB", "AAA"}},
		{"par", "balances", "1000000", [5]string{"1050000", "1080000", "1110000", "1140000", "1170000"}},
	} {
		table := filepath.Join(model, "formats", "tables", c.field+".csv")
		os.MkdirAll(filepath.Dir(table), 0o755)
		body := "grp,value\n"
		for g, v := range c.vals {
			body += fmt.Sprintf("G%d,%s\n", g+1, v)
		}
		if err := os.WriteFile(table, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		e.hmSection("Bonds", c.section)
		e.hmTable(c.field, table)
		e.hmSaveCheck()
		e.hmSection("Bonds", c.section)
		e.hmRules(c.field, c.vals, c.rest)
		e.hmSaveCheck()
		e = hmStart(t, model)
		e.hmSection("Bonds", c.section)
		e.hmColumn(c.field, c.field)
		e.hmSaveCheck()
		os.RemoveAll(filepath.Dir(table))
		if now, _ := os.ReadFile(format); string(now) != text {
			t.Errorf("%s back to its column: formats/bonds.yaml is not as it was:\n%s", c.field, now)
		}
	}
	hmSameRows(t, "Rating and Par amount back to their columns", e.hmHoldings(), orig)
	e.noErrors("bond rating and par with options, by a table and rules")
}

// 11. Assets › File formats edits a bonds format whose Call price reads a
// table by a path relative to the format (as a class page writes it): the
// preview places the table, Save is on with no error, and the save works.
// A table that is not there is shown, and Save stays off.
func TestHoldingsMappingsWizardTable(t *testing.T) {
	for _, tc := range []struct {
		name, table string
		missing     bool
	}{{"a table beside the format", "cp.csv", false}, {"a table that is not there", "nope.csv", true}} {
		t.Run(tc.name, func(t *testing.T) {
			e, model := hmEnv(t)
			os.MkdirAll(filepath.Join(model, "formats", "tables"), 0o755)
			os.WriteFile(filepath.Join(model, "formats", "tables", "cp.csv"), []byte("grp,value\nG1,1.01\nG2,1.02\nG3,1.03\nG4,1.04\nG5,1.05\n"), 0o644)
			format := filepath.Join(model, "formats", "bonds.yaml")
			raw, _ := os.ReadFile(format)
			text := strings.Replace(string(raw), "  call_price: {column: call_price}", "  call_price: {from_table: tables/"+tc.table+"}", 1)
			os.WriteFile(format, []byte(text), 0o644)
			e.open("/assets/formats/edit?layout=" + enc(format) + "&sample=" + enc(filepath.Join(model, "bonds.csv")))
			var got struct {
				Disabled bool   `json:"disabled"`
				Text     string `json:"text"`
			}
			e.js(`(async () => { `+wizJS+`
				await until(() => q("#w-save"), "save");
				await settled();
				return { disabled: q("#w-save").disabled, text: document.querySelector("#main").textContent }; })()`, &got)
			if !tc.missing {
				if got.Disabled || strings.Contains(got.Text, "cannot be found") {
					t.Fatalf("Save disabled %v; the page: %q", got.Disabled, got.Text)
				}
				e.js(`(async () => { `+wizJS+` await click("#w-save"); await sleep(300); return true; })()`, nil)
				e.wait(`!location.hash.startsWith("#/assets/formats/edit")`)
				now, _ := os.ReadFile(format)
				if !strings.Contains(string(now), "call_price: {from_table: tables/cp.csv}") {
					t.Errorf("the saved format:\n%s", now)
				}
				e.noErrors("a format reading a table, in Assets › File formats")
				return
			}
			if !got.Disabled || !strings.Contains(got.Text, "nope.csv cannot be found") {
				t.Errorf("Save disabled %v; want the missing table said: %q", got.Disabled, got.Text)
			}
		})
	}
}

// 12. Bonds › Rating from a table along years to maturity: the Holdings
// page shows each bond the rating a run reads, its row at the bond's own
// years to maturity on the projection's valuation date (decision 1).
func TestHoldingsMappingsRatingByMaturity(t *testing.T) {
	e, model := hmEnv(t)
	file := filepath.Join(model, "bonds.csv")
	raw, _ := os.ReadFile(file)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	for i := range lines[1:] { // bond i matures in 2031 + i: 5.4 + i years from 2026-01-31
		lines[i+1] = strings.Replace(lines[i+1], "2036-06-30", fmt.Sprintf("%d-06-30", 2031+i), 1)
	}
	os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	os.MkdirAll(filepath.Join(model, "formats", "tables"), 0o755)
	os.WriteFile(filepath.Join(model, "formats", "tables", "r.csv"), []byte("years_to_maturity,value\n0,AA\n8,A\n12,BBB\n"), 0o644)
	format := filepath.Join(model, "formats", "bonds.yaml")
	text, _ := os.ReadFile(format)
	os.WriteFile(format, []byte(strings.Replace(string(text), "  rating: {column: rating}", "  rating: {from_table: tables/r.csv}", 1)), 0o644)
	p := e.hmHoldings()
	ids := hmPrefixRows(p, "B")
	if len(ids) != 15 {
		t.Fatalf("the holdings table shows %d bonds, want 15 (%s)", len(ids), p.Table)
	}
	for i, id := range ids {
		want := "AA"
		switch {
		case i >= 7: // 12.4 years and more
			want = "BBB"
		case i >= 3: // 8.4 to 11.4 years
			want = "A"
		}
		if got := p.Rows[id][0]; got != want {
			t.Errorf("%s (maturing %d): rated %q, want %s", id, 2031+i, got, want)
		}
	}
	e.noErrors("ratings by years to maturity")
}
