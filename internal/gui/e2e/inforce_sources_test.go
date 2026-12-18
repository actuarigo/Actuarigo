//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The product page's in-force sources (SPEC_I2), on Policies › In-force
// file (UI01_6a).

// sourceRow is an in-force field as Policies › In-force file draws it: its
// group (Record identity and dates, Columns used by input pages, Other
// in-force fields), its source (column, default, typed, missing) and where
// it comes from.
type sourceRow struct {
	Section, Kind, From string
}

// sourceRows are the In-force file page's fields by name.
func (e *env) sourceRows() map[string]sourceRow {
	e.t.Helper()
	var rows map[string]sourceRow
	e.js(`(() => {
		const out = {};
		const sec = (el) => el.closest("section.kgroup").querySelector(".gh").textContent;
		for (const tr of document.querySelectorAll("#identity-grid tr[data-identity]")) {
			const v = tr.querySelector("select").value;
			out[tr.dataset.identity] = { Section: sec(tr), Kind: v ? "column" : "default", From: v || tr.querySelector("td.n").textContent };
		}
		for (const r of document.querySelectorAll("[data-used]")) out[r.dataset.used] = { Section: sec(r), Kind: r.dataset.column ? "column" : "default", From: r.dataset.column || "" };
		for (const r of document.querySelectorAll("[data-other]")) out[r.dataset.other] = { Section: sec(r), Kind: r.dataset.kind, From: (r.querySelector(".val") || r.querySelector("small") || {}).textContent || "" };
		return out; })()`, &rows)
	return rows
}

// onInforceFile goes to the product's Policies › In-force file, unless it
// is there, and waits for it to read the file.
func (e *env) onInforceFile() {
	e.t.Helper()
	var here bool
	e.js(`/\/policies\/inforce/.test(location.hash)`, &here)
	if !here {
		e.toSection("policies/inforce")
	}
	e.wait(`!!document.getElementById("identity-grid")`)
}

// A new FIA with GLWB and the minimum cash value on, single premium:
// attaching the synthetic FIA + GLWB file (a column per strategy) from the
// In-force file page's File row matches every column the product reads and
// writes its format at once; the identity fields, the columns used by
// input pages and the other fields read their columns; premium_mode and
// pay_years are not used (single premium); the page lists the index
// returns to date to confirm, and Taking 0 is fine clears it, which
// survives a reload. A source changed in the picker changes the format's
// file; a balance cannot be typed.
func TestInforceSourcesFIA(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	file := filepath.Join(e.td, "inforce", "fia_glwb_columns.csv")
	e.newProduct("fia", "x1")
	e.toSection("riders")
	e.clickSel("#feature-glwb .switch")
	e.wait(`!!document.querySelector("#feature-glwb.on")`)
	e.toSection("features/minimum_cash_value")
	e.clickSel("#feature-minimum_cash_value .switch input")
	e.wait(`!!document.querySelector("[id='field-fixed_indexed_annuity.contract.minimum_cash_value.rate'] [data-varied] .num")`)
	e.save()
	e.toSection("policies/inforce")
	e.clickSel("#inforce-file")
	e.pickPath(file)
	e.wait(`/attached=1/.test(location.hash) && !!document.querySelector("#identity-grid [data-first=issue_age]")`)

	raw, err := os.ReadFile(filepath.Join(e.td, "inforce", "x1_format.yaml"))
	if err != nil {
		t.Fatalf("no format written: %v", err)
	}
	if !strings.Contains(string(raw), "strategy_values:") || !strings.Contains(string(raw), "[fixed_value, sp500_cap_value, sp500_par_value]") {
		t.Errorf("the strategy values are not read from their columns:\n%s", raw)
	}
	var titles []string
	e.js(`[...document.querySelectorAll("#inforce-page section.kgroup > .gh")].map((h) => h.textContent)`, &titles)
	// Nothing to confirm, and the product inputs' columns are on their own
	// pages (UI02_3a).
	if !slices.Equal(titles, []string{"Record identity and dates", "Columns used by input pages", "Also read from the file", "Not used", "Read-back"}) {
		t.Errorf("groups %v", titles)
	}
	rows := e.sourceRows()
	for _, f := range []string{"id", "plan_code", "sex", "issue_age", "issue_date"} {
		if r := rows[f]; r.Section != "Record identity and dates" || r.Kind != "column" {
			t.Errorf("%s: %+v, want a column in the identity grid", f, r)
		}
	}
	for _, f := range []string{"account_value", "modal_premium"} {
		if r := rows[f]; r.Section != "Columns used by input pages" || r.Kind != "column" {
			t.Errorf("%s: %+v, want a column used by an input page", f, r)
		}
	}
	if r := rows["strategy_values"]; r.Section != "Columns used by input pages" {
		t.Errorf("the strategy balances: %+v", r)
	}
	if r := rows["policy_count"]; r.Section != "Columns used by input pages" || r.Kind != "column" {
		t.Errorf("policy_count: %+v, want a column used by Current balances (CB1)", r)
	}
	for _, f := range []string{"minimum_cash_value", "glwb_benefit_base", "glwb_withdrawals_started", "glwb_start_age"} {
		if _, ok := rows[f]; ok {
			t.Errorf("%s is mapped on the In-force file page, not on its input page", f)
		}
	}
	for _, f := range []string{"smoker", "uw_class", "strategy_current_rates", "strategy_term_returns_to_date"} {
		if _, ok := rows[f]; ok {
			t.Errorf("%s is listed", f)
		}
	}
	var unused string
	e.js(`document.querySelector("[data-unused-list]").textContent`, &unused)
	if unused != "premium_mode, pay_years" {
		t.Errorf("columns not used: %q", unused)
	}
	e.screenshot("inforce_sources_fia")

	// The policies per record typed for every record, on Current balances
	// (CB1): the standard source field's Value.
	e.toSection("balances")
	const count = `[data-inforce-key="policy_count"]`
	e.wait(`!!document.querySelector('` + count + ` .src')`)
	e.clickSel(count + " .src")
	e.wait(`!!document.querySelector('.kmenu button[data-value="value"]')`)
	e.clickSel(`.kmenu button[data-value="value"]`)
	e.wait(`!!document.querySelector('` + count + `[data-source=value] input')`)
	e.typeIn(count+" input", "2")
	waitFor(t, func() bool {
		raw, _ = os.ReadFile(filepath.Join(e.td, "inforce", "x1_format.yaml"))
		return countTyped.Match(raw)
	})
	raw, _ = os.ReadFile(filepath.Join(e.td, "inforce", "x1_format.yaml"))
	if !countTyped.Match(raw) {
		t.Errorf("the count not typed in the format:\n%s", raw)
	}
	// The minimum cash value, on Product features, is the standard in-force
	// field (UI04: balances get Value too, decided in UI03).
	e.toSection("features")
	e.wait(`!!document.querySelector('#main .kgroup [data-inforce="minimum_cash_value"] .num[data-source]')`)
	e.noErrors("in-force sources")
}

// An input with no column: the FIA's format reads no strategies. Blank,
// each record's account value is held in the basis' fixed strategy
// (UI02_2a): the In-force file page never says the run cannot start.
func TestInforceSourcesNeededBlocksRun(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "inforce", "actuarigo_fia.yaml")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var keep []string
	for _, l := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "strateg") {
			keep = append(keep, l)
		}
	}
	os.WriteFile(p, []byte(strings.Join(keep, "\n")), 0o644)
	e.open("/product/fia/policies/inforce")
	e.wait(`!!document.querySelector("#identity-grid [data-first=issue_age]")`)
	e.js(`(async () => { await new Promise((r) => setTimeout(r, 600)); return true; })()`, nil)
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	if strings.Contains(text, "The run cannot start") || strings.Contains(text, "before this product can run") {
		t.Errorf("the page says the run cannot start: %.400s", text)
	}
	e.noErrors("blank strategies")
}

// The FIA's format maps no sex, issue age or issue date: the identity grid
// shows each one's blank meaning (male, 0, 2000-01-01, decided
// 2026-11-05), never that it is needed before the product can run, and
// the picker offers Not in the file.
func TestInforceIdentityBlank(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "inforce", "actuarigo_fia.yaml")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var keep []string
	for _, l := range strings.Split(string(raw), "\n") {
		if f := strings.TrimSpace(l); !strings.HasPrefix(f, "sex:") && !strings.HasPrefix(f, "issue_age:") && !strings.HasPrefix(f, "issue_date:") {
			keep = append(keep, l)
		}
	}
	os.WriteFile(p, []byte(strings.Join(keep, "\n")), 0o644)
	e.open("/product/fia/policies/inforce")
	e.wait(`!!document.querySelector("#identity-grid [data-odd=issue_date]")`)
	var odd map[string]string
	e.js(`Object.fromEntries(["sex", "issue_age", "issue_date"].map((n) => [n, document.querySelector("#identity-grid [data-odd=" + n + "]").textContent]))`, &odd)
	for name, want := range map[string]string{"sex": "male", "issue_age": "0", "issue_date": "2000-01-01"} {
		if !strings.Contains(odd[name], want) || strings.Contains(odd[name], "needed") {
			t.Errorf("%s: %q, want its blank meaning %s", name, odd[name], want)
		}
	}
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	if strings.Contains(text, "The run cannot start") || strings.Contains(text, "before this product can run") || strings.Contains(text, "every record must give") {
		t.Errorf("the page says a record or the run cannot start: %.400s", text)
	}
	e.screenshot("inforce_identity_blank")
	e.noErrors("blank identity fields")
}

// countTyped is the format's policy count typed as 2 for every record.
var countTyped = regexp.MustCompile(`policy_count:\s+\{value: "2"\}`)

// A new payout annuity: choosing a file whose premium column is headed
// single_premium (as the starter's payout file is) reads that column as
// the premium, in the format written and on the page; it is not listed as
// not used.
func TestInforceSourcesSinglePremiumHeading(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	file := filepath.Join(e.td, "inforce", "spia_single_premium.csv")
	e.newProduct("spia", "x1")
	e.toSection("policies/inforce")
	e.clickSel("#inforce-file")
	e.pickPath(file)
	e.wait(`/attached=1/.test(location.hash) && !!document.querySelector("#identity-grid [data-first=issue_age]")`)

	raw, err := os.ReadFile(filepath.Join(e.td, "inforce", "x1_format.yaml"))
	if err != nil {
		t.Fatalf("no format written: %v", err)
	}
	if !regexp.MustCompile(`(?m)^\s*modal_premium:\s*\{column: single_premium\b`).Match(raw) {
		t.Errorf("the premium is not read from single_premium:\n%s", raw)
	}
	if r := e.sourceRows()["modal_premium"]; r.Kind != "column" || r.From != "single_premium" {
		t.Errorf("modal_premium: %+v, want the column single_premium", r)
	}
	var unused string
	e.js(`(document.querySelector("[data-unused-list]") || {}).textContent || ""`, &unused)
	if strings.Contains(unused, "single_premium") {
		t.Errorf("single_premium listed as not used: %q", unused)
	}
	e.noErrors("single premium heading")
}
