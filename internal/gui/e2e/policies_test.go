//go:build e2e

package e2e

import (
	"context"
	"encoding/csv"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/goccy/go-yaml"
)

// mapIn picks column col in the In-force pick of the source field that
// maps the in-force field key (inforcemap.js: data-inforce-key), on the
// page drawn.
func (e *env) mapIn(key, col string) {
	e.t.Helper()
	sel := `[data-inforce-key="` + key + `"] .src`
	e.wait(`!!document.querySelector('` + sel + `')`)
	e.clickSel(sel)
	item := `.kmenu button[data-value="inforce:` + col + `"]`
	e.wait(`!!document.querySelector('` + item + `')`)
	e.clickSel(item)
}

// mapped is the column the page's source field for key says it reads.
func (e *env) mapped(key string) string {
	e.t.Helper()
	var col string
	e.js(`(() => { const el = document.querySelector('[data-inforce-key="`+key+`"]'); return el ? el.dataset.mapped : "missing"; })()`, &col)
	return col
}

// waitMapped waits for the page's source field for key to read col.
func (e *env) waitMapped(key, col string) {
	e.t.Helper()
	e.wait(`(() => { const el = document.querySelector('[data-inforce-key="` + key + `"]'); return el && el.dataset.mapped === ` + jsString(col) + `; })()`)
}

// identityGrid is the In-force file page's identity grid: by field, the
// column picked ("" not mapped), the first record and the blank or odd
// values.
type identityRow struct{ Column, First, Odd string }

func (e *env) identityGrid() map[string]identityRow {
	e.t.Helper()
	var rows map[string]identityRow
	e.js(`Object.fromEntries([...document.querySelectorAll("#identity-grid tr[data-identity]")].map((tr) => [tr.dataset.identity,
		{ Column: tr.querySelector("select").value, First: tr.querySelector("td.s").textContent, Odd: tr.querySelector("td.n").textContent }]))`, &rows)
	return rows
}

// mapIdentity picks col for an identity field in the grid (the move
// dialog answered yes when it asks).
func (e *env) mapIdentity(field, col string) {
	e.t.Helper()
	e.js(`(() => { const s = document.querySelector('select[data-map="`+field+`"]'); s.value = `+jsString(col)+`; s.dispatchEvent(new Event("change")); return true; })()`, nil)
}

// usedRows are the In-force file page's Columns used by input pages: by
// field, the column it reads ("" for a muted row).
func (e *env) usedRows() map[string]string {
	e.t.Helper()
	var rows map[string]string
	e.js(`Object.fromEntries([...document.querySelectorAll("[data-used]")].map((r) => [r.dataset.used, r.dataset.column || ""]))`, &rows)
	return rows
}

// UL › Policies and Policies › In-force file (UI01_6a): Policies' rows to
// the In-force file and New sales and its read-back; the In-force file's
// File, As of and Load filter rows, the identity grid (each field's
// column, first record, a date's snap and the plans), the columns used by
// input pages with their crumbs, the read-back; Load filter Off; the same
// on an FIA, its strategy balances on the strategy's page.
func TestPoliciesPages(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/policies")
	e.wait(`!!document.getElementById("policies-inforce") && /12 records/.test(document.getElementById("policies-inforce").textContent)`)
	var pol struct {
		Rows     []string
		Readback string
	}
	e.js(`({ Rows: [...document.querySelectorAll("#policies-page .group > .row")].map((r) => r.querySelector(".lbl span").textContent + "|" + ((r.querySelector(".val") || {}).textContent || "")),
		Readback: document.querySelector("#policies-page .readback").textContent })`, &pol)
	if !slices.Equal(pol.Rows, []string{"In-force file|", "New sales|Off"}) || pol.Readback != "12 policies in force in three plans." {
		t.Errorf("Policies: %+v", pol)
	}
	e.noErrors("policies")
	e.chargesShot("UI01_6a_ul_policies")

	e.clickSel("#policies-inforce")
	e.wait(`location.hash === "#/product/ul/policies/inforce" && !!document.querySelector("#identity-grid [data-first=issue_date]")`)
	var crumb, title string
	e.js(`document.getElementById("page-crumb").textContent`, &crumb)
	e.js(`document.getElementById("page-title").textContent`, &title)
	if title != "In-force file" || !strings.Contains(crumb, "Policies") {
		t.Errorf("the page: %q, crumb %q", title, crumb)
	}
	g := e.identityGrid()
	if g["id"].Column != "id" || g["issue_date"].Column != "issue_date" || g["issue_date"].Odd != "snaps to 2026-01-01" || !strings.HasPrefix(g["plan_code"].Odd, "3 plans: UL1") ||
		g["sex"].Column != "sex" || g["issue_age"].First != "35" || g["smoker"].Column != "smoker" || g["uw_class"].Column != "uw_class" {
		t.Errorf("the identity grid: %+v", g)
	}
	used := e.usedRows()
	if used["face"] != "face" || used["account_value"] != "account_value" || used["modal_premium"] != "modal_premium" || used["credited_rate"] != "credited_rate" ||
		used["db_option"] != "db_option" {
		t.Errorf("the columns used by input pages: %+v", used)
	}
	for _, k := range []string{"loan_balance", "premiums_paid"} {
		if _, listed := used[k]; listed {
			t.Errorf("%s has no column and is listed on the In-force file page", k)
		}
	}
	var crumbs map[string]string
	e.js(`Object.fromEntries([...document.querySelectorAll("[data-used]")].map((r) => [r.dataset.used, (r.querySelector("a.chev, .val a") || {}).getAttribute ? r.querySelector("a.chev, .val a").getAttribute("href") : ""]))`, &crumbs)
	if crumbs["face"] != "#/product/ul/balances" || crumbs["account_value"] != "#/product/ul/balances" { // CB1
		t.Errorf("the crumbs: %+v", crumbs)
	}
	var reread bool
	e.js(`!!document.getElementById("reread-file")`, &reread)
	if !reread {
		t.Error("no Re-read file in the footer")
	}
	e.noErrors("in-force file")
	e.chargesShot("UI01_6a_ul_inforce_file")

	// The load filter: Off, no rules.
	e.clickSel("#inforce-load-filter")
	e.wait(`location.hash === "#/product/ul/policies/filter" && !!document.getElementById("load-filter-switch")`)
	var on bool
	e.js(`document.querySelector("#load-filter-switch input").checked`, &on)
	if on {
		t.Error("the load filter is on with no rules")
	}
	e.chargesShot("UI01_6a_ul_load_filter")

	// FIA: the same pages; the strategy balances on the strategy's page.
	e.open("/product/fia/policies")
	e.wait(`!!document.getElementById("policies-inforce") && /records/.test(document.getElementById("policies-inforce").textContent)`)
	e.chargesShot("UI01_6a_fia_policies")
	e.toSection("policies/inforce")
	e.wait(`!!document.querySelector("#identity-grid [data-first=issue_date]")`)
	if used := e.usedRows(); used["account_value"] != "account_value" {
		t.Errorf("FIA's columns used: %+v", used)
	}
	e.chargesShot("UI01_6a_fia_inforce_file")
	// The account value on Current balances (CB1), not on Fixed account.
	e.toSection("balances")
	e.wait(`!!document.querySelector('[data-inforce-key="account_value"]')`)
	var groups []string
	e.js(`[...document.querySelectorAll("#main .kgroup > .gh")].map((g) => g.textContent)`, &groups)
	if len(groups) == 0 || groups[0] != "Current balances" {
		t.Errorf("Current balances' groups: %v", groups)
	}
	e.toSection("fixed")
	e.wait(`!!document.querySelector("[data-master=fixed_account]")`)
	var onFixed bool
	e.js(`!!document.querySelector('#main [data-inforce-key="account_value"]')`, &onFixed)
	if onFixed {
		t.Error("the account value is also on Fixed account")
	}
	e.chargesShot("UI01_6a_fia_fixed_account")
	e.toSection("policies/filter")
	e.wait(`!!document.getElementById("load-filter-switch")`)
	e.chargesShot("UI01_6a_fia_load_filter")
	e.noErrors("fia")
}

// An FIA from an admin file whose issue age column is not named as the
// catalog knows it: the other identity fields matched by name, issue age
// left at its blank meaning (0, decided 2026-11-05) with no
// note that the product cannot run; its columns used by input pages muted.
func TestNewFIALanding(t *testing.T) {
	e := newEnv(t)
	raw, _ := os.ReadFile(filepath.Join(e.td, "modelpoints_fia.csv"))
	lines := strings.SplitN(string(raw), "\n", 2)
	os.WriteFile(filepath.Join(e.td, "inforce", "fia_admin.csv"), []byte(strings.Replace(lines[0], "issue_age", "entry_yrs", 1)+"\n"+lines[1]), 0o644)
	e.newProductWith("fia", "fia_new", "copy of…", []string{"inforce"}, "fia_admin.csv", "fia")
	e.wait(`!!document.querySelector("#identity-grid [data-odd=issue_age]")`)
	var warn bool
	e.js(`!!document.querySelector("#inforce-page .note.warn, #inforce-page .bad")`, &warn)
	if warn {
		t.Error("the landing warns (UI02_3a: nothing nags)")
	}
	var odd string
	e.js(`document.querySelector("#identity-grid [data-odd=issue_age]").textContent`, &odd)
	if !strings.Contains(odd, "0") {
		t.Errorf("issue age not mapped: %q, want its blank meaning, 0", odd)
	}
	if g := e.identityGrid(); g["issue_age"].Column != "" || g["sex"].Column != "sex" || g["id"].Column != "id" {
		t.Errorf("the landing's grid: %+v", g)
	}
	if used := e.usedRows(); used["account_value"] != "" {
		t.Errorf("the landing's columns used: %+v", used)
	}
	e.noErrors("fia landing")
	e.chargesShot("UI01_6a_fia_new_product_landing")
}

// Hold the first format write while the last draft mapping changes. The
// projection must link the revised format only after it reaches disk.
func TestInforcePendingFormat(t *testing.T) {
	for _, tc := range []struct{ name, column string }{{"clear", ""}, {"replace", "SRC_B"}} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			file := filepath.Join(e.td, "inforce", "draft.csv")
			if err := os.WriteFile(file, []byte("SRC_A,SRC_B,SEQ_NO\nF,M,1\nM,F,2\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			setLineFile(t, e, "ul", file)
			e.open("/product/ul/policies/inforce")
			e.wait(`!!document.querySelector('select[data-map="sex"] option[value="SRC_A"]')`)
			e.holdAction("/api/layouts/save", "", false, "")
			e.js(`(() => {
				const send = window.fetch;
				probe.links = [];
				window.fetch = (url, opts) => {
					if (url === "/api/doc" && opts?.method === "POST") probe.links.push(probe.finished);
					return send(url, opts);
				};
			})()`, nil)
			e.mapIdentity("sex", "SRC_A")
			e.wait(`!!probe.release`)
			e.mapIdentity("sex", tc.column)
			e.js(`probe.release()`, nil)
			e.wait(`probe.links.length > 0`)
			e.quietPage()
			var links []int
			e.js(`probe.links`, &links)
			if len(links) != 1 || links[0] != 2 {
				t.Errorf("completed format writes at each link = %v, want [2]", links)
			}
			line := projectionLine(t, filepath.Join(e.td, "e2e_projection.yaml"), "ul")
			lay, err := projection.LoadInforceLayout(filepath.Join(e.td, line.Layout))
			if err != nil {
				t.Fatal(err)
			}
			got := lay.Mappings()
			if tc.column == "" && len(got) != 0 || tc.column != "" && (len(got) != 1 || got[0].Field != "sex" || got[0].Column != tc.column) {
				t.Errorf("saved mappings = %+v, want Sex column %q", got, tc.column)
			}
			reopened := newEnvOn(t, filepath.Dir(e.td))
			reopened.reopenInforceFile("ul", "")
			if row, ok := reopened.identityGrid()["sex"]; !ok || row.Column != tc.column {
				t.Errorf("reopened Sex = %+v, want column %q", row, tc.column)
			}
		})
	}
}

// A UL product from a CSV whose headers are its admin system's (UI01_6a):
// New product lands on Policies › In-force file with the identity fields
// matched by name filled in and the format written (no field is required:
// an unmatched issue age is 0 until mapped, decided
// 2026-11-05); the identity fields mapped there; the face mapped from Product features ›
// Death benefit, the account value from Crediting rates, the premium, its
// mode and paying years from Premiums, the policies per record on the
// In-force file page; saved, the In-force file page lists the columns
// and the product runs.
func TestNewULFromCSV(t *testing.T) {
	e := newEnv(t)
	// Preserve the failed page and saved inputs before newEnv closes its tab
	// and removes the temporary fixture. This does not refresh or change it.
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		ctx, cancel := context.WithTimeout(e.ctx, 5*time.Second)
		defer cancel()
		var snapshot string
		err := chromedp.Run(ctx, chromedp.Evaluate(`JSON.stringify({hash:location.hash, grid:document.querySelector('#identity-grid')?.outerHTML, main:document.querySelector('main')?.innerText, selects:[...document.querySelectorAll('#identity-grid select')].map(s=>({field:s.dataset.map,value:s.value})), network:window.__e2eNet})`, &snapshot, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }))
		t.Logf("UL identity failure DOM: %s; capture error: %v; page errors: %v", snapshot, err, e.errors)
		for _, name := range []string{"e2e_projection.yaml", "inforce/ul_new_format.yaml"} {
			raw, err := os.ReadFile(filepath.Join(e.td, name))
			t.Logf("UL identity failure saved %s (read error %v):\n%s", name, err, raw)
		}
	})
	raw, _ := os.ReadFile(filepath.Join(e.td, "modelpoints_ul.csv"))
	lines := strings.SplitN(string(raw), "\n", 2)
	firstRecord, err := csv.NewReader(strings.NewReader(lines[1])).Read()
	if err != nil && err != io.EOF {
		t.Fatal(err)
	}
	if len(firstRecord) == 0 {
		t.Fatal("UL fixture has no first record")
	}
	firstID := firstRecord[0]
	head := strings.NewReplacer("id,", "pol_id,", "issue_age", "entry_yrs", "face", "face_amt", "account_value", "av", "modal_premium", "prem",
		"premium_mode", "mode", "pay_years", "pay_yrs", "db_option", "dbo", "policy_count", "pols").Replace(lines[0])
	os.WriteFile(filepath.Join(e.td, "inforce", "ul_admin.csv"), []byte(head+"\n"+lines[1]), 0o644)

	e.newProductWith("ul", "ul_new", "copy of…", []string{"inforce"}, "ul_admin.csv", "ul")
	e.wait(`!!document.getElementById("identity-grid")`)
	var warn bool
	e.js(`!!document.querySelector("#inforce-page .note.warn, #inforce-page .bad")`, &warn)
	if warn {
		t.Error("the landing warns (UI02_3a: nothing nags)")
	}
	g := e.identityGrid()
	if g["id"].Column != "" || g["issue_age"].Column != "" || g["issue_date"].Column != "issue_date" || g["sex"].Column != "sex" || g["plan_code"].Column != "plan_code" {
		t.Errorf("the landing's grid: %+v", g)
	}
	if used := e.usedRows(); used["face"] != "" || used["account_value"] != "" || used["modal_premium"] != "" {
		t.Errorf("the landing's columns used: %+v", used)
	}
	// The index shows names only, no count (UI04).
	if x := e.indexExtras(); len(x) > 0 {
		t.Errorf("the index shows more than names: %v", x)
	}
	e.noErrors("landing")
	e.chargesShot("UI01_6a_ul_new_product_landing")

	// The identity fields, mapped on the format written at the landing.
	e.mapIdentity("id", "pol_id")
	// The select changes immediately; the first-record readback changes only
	// after the saved format has been re-read. Finish that save before mapping
	// the next field, as two independent format edits otherwise can overlap.
	e.wait(`document.querySelector('select[data-map="id"]').value === "pol_id" && document.querySelector('#identity-grid [data-first="id"]')?.textContent === ` + jsString(firstID))
	e.mapIdentity("issue_age", "entry_yrs")
	e.wait(`/attached=1/.test(location.hash) && !!document.querySelector("#identity-grid [data-first=issue_age]") && document.querySelector("#identity-grid [data-first=issue_age]").textContent === "35"`)
	proj := filepath.Join(e.td, "e2e_projection.yaml")
	l := projectionLine(t, proj, "ul_new")
	if l.Inforce != "inforce/ul_admin.csv" || l.Layout != "inforce/ul_new_format.yaml" {
		t.Fatalf("the line: %+v", l)
	}
	e.noErrors("identity mapped")

	// Each page's in-force fields, mapped on its page: the face on Current
	// balances (CB1).
	e.toSection("balances")
	e.mapIn("face", "face_amt")
	e.waitMapped("face", "face_amt")
	e.toSection("features/death_benefit")
	e.mapIn("db_option", "dbo")
	e.waitMapped("db_option", "dbo")
	e.chargesShot("UI01_6a_ul_death_benefit_mapped")
	e.toSection("balances")
	e.mapIn("account_value", "av")
	e.waitMapped("account_value", "av")
	// The policies per record, on Current balances too (CB1).
	e.mapIn("policy_count", "pols")
	e.waitMapped("policy_count", "pols")
	e.chargesShot("UI01_6a_ul_balances_mapped")
	e.toSection("premiums")
	e.mapIn("modal_premium", "prem")
	e.waitMapped("modal_premium", "prem")
	e.mapIn("pay_years", "pay_yrs")
	e.waitMapped("pay_years", "pay_yrs")
	// The mode: its In-force pick lists the file's columns.
	e.clickSel(`[data-inforce-source="premium_mode"] .src`)
	e.wait(`!!document.querySelector('.kmenu button[data-value="inforce:mode"]')`)
	e.clickSel(`.kmenu button[data-value="inforce:mode"]`)
	e.wait(`(() => { const r = document.querySelector('[data-inforce-source="premium_mode"] [data-linked]'); return r && r.dataset.linked === "mode"; })()`)
	e.toSection("policies/inforce")
	e.wait(`!!document.querySelector('[data-used="policy_count"]')`)
	used := e.usedRows()
	if used["policy_count"] != "pols" || used["face"] != "face_amt" || used["account_value"] != "av" || used["modal_premium"] != "prem" || used["pay_years"] != "pay_yrs" || used["premium_mode"] != "mode" || used["db_option"] != "dbo" {
		t.Errorf("the columns used by input pages: %+v", used)
	}
	e.chargesShot("UI01_6a_ul_inforce_file_mapped")
	var saved bool
	e.js(saveClick, &saved)
	e.noBad("saved")
	lay, err := projection.LoadInforceLayout(filepath.Join(e.td, "inforce", "ul_new_format.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if missing := lay.MissingNeeds("ul", nil); len(missing) > 0 {
		t.Errorf("the format still lacks %v", missing)
	}
	out := filepath.Join(filepath.Dir(e.td), "out_ul_new")
	e.runLine(proj, "ul_new", out)
	if _, err := os.Stat(filepath.Join(out, "ul_new")); err != nil {
		entries, _ := os.ReadDir(out)
		t.Errorf("the run wrote no ul_new folder (%v): %v", err, entries)
	}
}

// The Scheduled premium's column changed on Premiums (UI01_6a): a column
// another field reads asks before it is moved; moved, the In-force file
// page lists the new column for the premium and the other field as not
// mapped.
func TestScheduledPremiumColumnMoves(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/premiums")
	e.waitMapped("modal_premium", "modal_premium")
	e.mapIn("modal_premium", "target_premium")
	e.wait(`!!document.getElementById("move-column")`)
	var ask string
	e.js(`document.getElementById("move-column").textContent`, &ask)
	if ask != "target_premium is read for Target premium. Read it for Premium instead? Target premium is then not mapped." {
		t.Errorf("the dialog asks %q", ask)
	}
	e.chargesShot("UI01_6a_ul_move_column")
	e.click("dialog .dfoot", "Move it")
	e.waitMapped("modal_premium", "target_premium")
	e.toSection("policies/inforce")
	e.wait(`!!document.querySelector('[data-used="modal_premium"]')`)
	if used := e.usedRows(); used["modal_premium"] != "target_premium" {
		t.Errorf("the In-force file page lists the premium from %q", used["modal_premium"])
	}
	var other string
	e.js(`(document.querySelector('[data-other="target_premium"]') || {}).dataset ? document.querySelector('[data-other="target_premium"]').dataset.kind : "missing"`, &other)
	if other != "missing" {
		t.Errorf("the target premium is still listed as read (%s)", other)
	}
	format, _ := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_ul.yaml"))
	if !strings.Contains(string(format), "modal_premium:         {column: target_premium}") && !strings.Contains(string(format), "modal_premium: {column: target_premium}") {
		t.Errorf("the format:\n%s", format)
	}
	if strings.Contains(string(format), "target_premium: ") {
		t.Errorf("the format still reads the target premium:\n%s", format)
	}
	e.noErrors("moved")
}

// projectionLine is the line named name of the projection file at proj.
func projectionLine(t *testing.T, proj, name string) goldenLineForm {
	t.Helper()
	raw, _ := os.ReadFile(proj)
	var p struct {
		Lines []goldenLineForm `yaml:"lines_of_business"`
	}
	if err := yaml.Unmarshal(raw, &p); err != nil {
		t.Fatalf("the projection (%v):\n%s", err, raw)
	}
	for _, l := range p.Lines {
		if l.Name == name {
			return l
		}
	}
	t.Fatalf("the projection has no line %s:\n%s", name, raw)
	return goldenLineForm{}
}

// matchCodes opens a coded field's codes from the In-force file page (its
// link in the identity grid or its row in the columns used) and matches
// each code to a value, saved.
func (e *env) matchCodes(field string, codes map[string]string) {
	e.t.Helper()
	e.clickSel(`[data-codes="` + field + `"]`)
	e.wait(`!!document.querySelector('dialog [data-code-table="` + field + `"]')`)
	for code, v := range codes {
		e.js(`(() => { const s = document.querySelector('dialog [data-code-table="`+field+`"] select[data-code="`+code+`"]'); if (!s) return false; s.value = `+jsString(v)+`; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	}
	e.click("dialog .dfoot", "Save")
	e.wait(`!document.querySelector('dialog [data-code-table="` + field + `"]')`)
	e.quietPage()
}

// mapOther maps an in-force field no input page reads on the In-force file
// page: its row's chip, or Map another field, its source picker's column (and scale, "" for
// as written), saved.
func (e *env) mapOther(field, col, scale string) {
	e.t.Helper()
	// On an input page the field is the standard in-force source field in
	// one of the page's groups (UI04): its In-force pick, then the scale.
	var placed bool
	e.js(`(async () => { for (let i = 0; i < 30 && !document.querySelector('#main [data-inforce="`+field+`"]') && !document.getElementById("identity-grid"); i++) await new Promise(r => setTimeout(r, 100)); return !!document.querySelector('#main [data-inforce="`+field+`"]') && !document.getElementById("identity-grid"); })()`, &placed)
	if placed {
		row := `#main [data-inforce="` + field + `"]`
		e.pickSource(row, "inforce:"+col)
		// A column read for another field is read for both.
		e.js(`(async () => { for (let i = 0; i < 10; i++) { const b = [...document.querySelectorAll("dialog .dfoot button")].find(x => x.textContent === "Read it for both"); if (b) { b.click(); return true; } await new Promise(r => setTimeout(r, 100)); } return false; })()`, nil)
		e.wait(`!!document.querySelector(` + jsString(row+` .num[data-source="inforce"]`) + `)`)
		if scale != "" {
			label := map[string]string{"1": "Units", "1000": "Thousands", "0.01": "Percent ÷ 100"}[scale]
			e.wait(`!!document.querySelector('[data-inforce-scale="` + field + `"]')`)
			e.js(`(() => { const l = [...document.querySelector('[data-inforce-scale="`+field+`"]').querySelectorAll("label")].find(x => x.textContent.trim() === `+jsString(label)+`); l.click(); return true; })()`, nil)
		}
		return
	}
	e.wait(`!!document.getElementById("map-another") || !!document.querySelector('[data-chip="` + field + `"]')`)
	// Listed already (a needed field): its chip; else Map another field.
	e.js(`(() => { const c = document.querySelector('[data-chip="`+field+`"]'); if (c) { c.click(); return true; }
		const s = document.getElementById("map-another"); s.value = `+jsString(field)+`; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`!!document.querySelector("dialog.srcpicker[data-picker=` + field + `] #picker-column")`)
	e.clickSel(`dialog.srcpicker input[data-how="column"]`)
	e.wait(`!document.querySelector("#picker-column").disabled`)
	e.js(`(() => { const s = document.querySelector("#picker-column"); s.value = `+jsString(col)+`; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	if scale != "" {
		e.clickSel(`dialog.srcpicker input[data-scale="` + scale + `"]`)
	}
	e.clickSel("dialog.srcpicker #picker-save")
	e.wait(`!document.querySelector("dialog.srcpicker") && !!document.querySelector('[data-other="` + field + `"][data-kind="column"]')`)
}

// reopenInforceFile opens a line's Policies › In-force file page and
// checks its read-back starts with words.
func (e *env) reopenInforceFile(line, words string) {
	e.t.Helper()
	e.open("/product/" + line + "/policies/inforce")
	e.wait(`!!document.querySelector("#inforce-page .readback") && !!document.querySelector("#identity-grid")`)
	var rb string
	e.js(`document.querySelector("#inforce-page .readback").textContent`, &rb)
	if !strings.HasPrefix(rb, words) {
		e.t.Errorf("reopened, the In-force file reads %q", rb)
	}
}

// setLineFile makes file (absolute) the in-force file of the projection's
// line named line, with no format: its In-force file page maps it.
func setLineFile(t *testing.T, e *env, line, file string) {
	t.Helper()
	proj := filepath.Join(e.td, "e2e_projection.yaml")
	raw, _ := os.ReadFile(proj)
	var out []string
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.Contains(l, "{name: "+line+",") {
			parts := strings.Split(strings.Trim(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "-")), "{}"), ", ")
			var kept []string
			for _, p := range parts {
				switch {
				case strings.HasPrefix(p, "inforce_layout:"):
				case strings.HasPrefix(p, "inforce:"):
					kept = append(kept, "inforce: "+file)
				default:
					kept = append(kept, p)
				}
			}
			l = "  - {" + strings.Join(kept, ", ") + "}"
		}
		out = append(out, l)
	}
	os.WriteFile(proj, []byte(strings.Join(out, "\n")), 0o644)
}
