//go:build e2e

package e2e

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The riders (SPEC_V9): the product page's Riders row on Policies › In-force file
// (the file's riders as code and amount pairs, the code table with an
// ignored code and the amount column's meaning per kind, the spouse's
// columns only with a rider on a second life) and the riders list's item
// editor in Features and riders (the kind first, only the kind's inputs,
// the premium charged as a rate or a share, the base's commission or its
// own, the read-back).

const ridersRowProjection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: rterm, product: term, inforce: e2e_riders_pairs.csv, inforce_layout: inforce/e2e_riders_pairs.yaml, assumptions: riders_term.yaml}
  - {name: rins, product: term, inforce: e2e_riders_pairs.csv, inforce_layout: inforce/e2e_riders_nolife.yaml, assumptions: e2e_riders_ins.yaml}
`

// adminCodes are the codes the admin file writes for the fixture's riders.
var adminCodes = map[string]string{"ADB": "ADB01", "TERM_SPOUSE": "TSP", "TERM_INS": "TI"}

// ridersEnv writes the riders fixture as an admin file of three code and
// amount pairs (RDR_CD_k, RDR_AMT_k), a CHILD rider on one policy, and
// layouts reading it: one with the code table, ignore and the second
// life, one without the second life; and a basis with no rider on a
// second life.
func ridersEnv(t *testing.T) *env {
	e := newEnvWith(t, ridersRowProjection)
	f, err := os.Open(filepath.Join(e.td, "modelpoints_riders_term.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(f).ReadAll()
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	ri := -1
	for i, h := range rows[0] {
		if h == "riders" {
			ri = i
		}
	}
	var out [][]string
	for r, row := range rows {
		o := append([]string(nil), row[:ri]...)
		var names, amts []string
		if r > 0 && row[ri] != "" {
			for _, e := range strings.Split(row[ri], "|") {
				n, a, _ := strings.Cut(e, "=")
				names, amts = append(names, adminCodes[n]), append(amts, a)
			}
		}
		if r == 4 {
			names, amts = append(names, "CHILD"), append(amts, "10000")
		}
		for k := range 3 {
			switch {
			case r == 0:
				o = append(o, "RDR_CD_"+string(rune('1'+k)), "RDR_AMT_"+string(rune('1'+k)))
			case k < len(names):
				o = append(o, names[k], amts[k])
			default:
				o = append(o, "", "")
			}
		}
		out = append(out, append(o, row[ri+1:]...))
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	w.WriteAll(out)
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(e.td, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("e2e_riders_pairs.csv", b.String())
	lay, err := os.ReadFile(filepath.Join(e.td, "inforce/actuarigo_riders.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	pairs := strings.Replace(string(lay), `  riders:               {column: riders, separator: "|"}`,
		"  riders:\n    columns: [RDR_CD_1, RDR_CD_2, RDR_CD_3]\n    values: {ADB01: ADB, TSP: TERM_SPOUSE}\n    ignore: [CHILD]\n  rider_amounts: {columns: [RDR_AMT_1, RDR_AMT_2, RDR_AMT_3]}", 1)
	if pairs == string(lay) {
		t.Fatal("the riders layout fixture changed")
	}
	write("inforce/e2e_riders_pairs.yaml", pairs)
	var nolife []string
	for _, l := range strings.Split(pairs, "\n") {
		if !strings.Contains(l, "rider_life_") {
			nolife = append(nolife, l)
		}
	}
	write("inforce/e2e_riders_nolife.yaml", strings.Join(nolife, "\n"))
	basis, err := os.ReadFile(filepath.Join(e.td, "riders_term.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	ins := strings.Replace(string(basis), "  - name: TERM_SPOUSE\n    kind: term\n    life: secondary\n    premium_per_1000: {table: riders/term_prem_per_1000.csv, by_issue_age: level}\n    term_years: 20\n", "", 1)
	if ins == string(basis) {
		t.Fatal("the riders basis fixture changed")
	}
	write("e2e_riders_ins.yaml", ins)
	return e
}

func TestRidersRow(t *testing.T) {
	e := ridersEnv(t)
	e.open("/product/rterm/riders")
	e.wait(`!!document.querySelector("#src-riders[data-list-line]")`)
	var got struct {
		Line, SexLabel, AgeLabel string
		Define                   bool
		Radios                   []string
		Codes                    []string
		Child, Meaning, Pending  string
		After                    string
	}
	e.js(`(async () => {
		const wait = (ms = 300) => new Promise((r) => setTimeout(r, ms));
		const until = async (f, what) => { for (let i = 0; i < 100; i++) { const x = f(); if (x) return x; await wait(100); } throw new Error("waiting for " + what); };
		const out = {};
		const row = document.getElementById("src-riders");
		out.Line = row.dataset.listLine;
		out.Define = !!row.querySelector("[data-define='riders']");
		out.SexLabel = document.querySelector("#inforce-rider_life_sex .fname")?.textContent || "";
		out.AgeLabel = document.querySelector("#inforce-rider_life_issue_age .fname")?.textContent || "";
		row.querySelector("[data-chip='riders']").click();
		const dlg = await until(() => document.getElementById("list-columns"), "the File columns drawer");
		out.Radios = [...dlg.querySelectorAll("input[type=radio]")].map((r) => r.value + ":" + r.closest("label").textContent.trim());
		out.Codes = [...dlg.querySelectorAll("[data-desc-row]")].map((x) => x.dataset.descRow);
		out.Child = dlg.querySelector("select[data-desc='CHILD']")?.value || "";
		out.Meaning = dlg.querySelector("[data-meaning='ADB01']")?.textContent || "";
		out.Pending = dlg.querySelector("[data-desc-row='TI']")?.dataset.pending || "";
		const sel = dlg.querySelector("select[data-desc='TI']");
		await wait(200);
		sel.value = "TERM_INS"; sel.dispatchEvent(new Event("change"));
		await until(() => { const d = document.getElementById("list-columns"); return d && d.querySelector("[data-desc-row='TI']") && d.querySelector("[data-desc-row='TI']").dataset.pending === "0"; }, "TI matched");
		out.After = document.getElementById("src-riders").dataset.listLine;
		return out;
	})()`, &got)
	if !strings.Contains(got.Line, "riders on") || !strings.Contains(got.Line, "ADB on") || !strings.Contains(got.Line, "1 CHILD rider ignored.") {
		t.Errorf("the Riders line: %q", got.Line)
	}
	if !got.Define {
		t.Error("no Define a new rider link on the Riders row")
	}
	if got.SexLabel != "Spouse's sex (TERM_SPOUSE)" || got.AgeLabel != "Spouse's issue age (TERM_SPOUSE)" {
		t.Errorf("the second life rows: %q %q", got.SexLabel, got.AgeLabel)
	}
	if strings.Join(got.Radios, "|") != "columns:One column per rider|pairs:Code and amount pairs|one:One cell, codes separated by | (legacy)" {
		t.Errorf("the forms: %v", got.Radios)
	}
	if strings.Join(got.Codes, ",") != "ADB01,TSP,TI,CHILD" && len(got.Codes) != 4 {
		t.Errorf("the codes: %v", got.Codes)
	}
	if got.Child != "__ignore" {
		t.Errorf("CHILD: %q, want ignored", got.Child)
	}
	if got.Meaning != "The amount column is the rider's face" {
		t.Errorf("ADB01's meaning: %q", got.Meaning)
	}
	if got.Pending != "1" {
		t.Errorf("TI: pending %q", got.Pending)
	}
	raw, err := os.ReadFile(filepath.Join(e.td, "inforce/e2e_riders_pairs.yaml"))
	if err != nil || !strings.Contains(string(raw), `"TI": TERM_INS`) || !strings.Contains(string(raw), "CHILD") {
		t.Errorf("the layout after the pick:\n%s", raw)
	}
	if !strings.Contains(got.After, "TERM_INS on") {
		t.Errorf("the Riders line after the pick: %q", got.After)
	}
	e.noErrors("riders row")
	e.js(`(() => { document.querySelector("dialog")?.close(); document.getElementById("src-riders").scrollIntoView({ block: "center" }); return true; })()`, nil)
	e.js(`new Promise((r) => setTimeout(() => r(true), 500))`, nil)
	e.screenshot("riders-row")
	e.js(`(() => { document.querySelector("#src-riders [data-chip='riders']").click(); return true; })()`, nil)
	e.js(`new Promise((r) => setTimeout(() => r(true), 800))`, nil)
	e.screenshot("riders-drawer")

	// No rider on a second life: the spouse's columns are not asked.
	e.open("/product/rins/riders")
	e.wait(`!!document.querySelector("#src-riders[data-list-line]")`)
	var shown bool
	e.js(`!!document.getElementById("src-rider_life_sex") || !!document.getElementById("src-rider_life_issue_age")`, &shown)
	if shown {
		t.Error("the spouse's rows are asked with no rider on a second life")
	}
	e.noErrors("riders row, no second life")
}

// TestRiderPages: the Riders page (UI01_4c) lists each rider with its kind
// and basis, the policies holding it and the read-back; a rider's
// sub-page shows only its kind's rows in the spec's groups; Add rider asks
// the kind, opens the new rider's page, and its claim table and age are
// saved and read back when the page is opened again.
func TestRiderPages(t *testing.T) {
	e := ridersEnv(t)
	e.open("/product/rterm/riders")
	e.wait(`(() => { const r = document.querySelector("[data-list='riders'] a.row[data-item='ADB'] small"); return r && r.textContent !== ""; })()`)
	var list struct {
		Master          bool
		Line, State, RB string
		Items           []string
	}
	e.js(`(async () => {
		const until = async (f) => { for (let i = 0; i < 100; i++) { const x = f(); if (x) return x; await new Promise((r) => setTimeout(r, 100)); } return ""; };
		const row = document.querySelector("[data-list='riders'] a.row[data-item='ADB']");
		return { Master: !!document.querySelector("[data-master='riders']"), Line: row.querySelector("small").textContent, State: row.querySelector(".val").textContent,
			Items: [...document.querySelectorAll("[data-list='riders'] a.row")].map((r) => r.dataset.item),
			RB: await until(() => document.querySelector("[data-readback='riders']")?.textContent) };
	})()`, &list)
	if !list.Master {
		t.Error("no Riders master switch")
	}
	if list.Line != "Accidental death · claim rate from adb_q.csv · to age 70" {
		t.Errorf("ADB's line: %q", list.Line)
	}
	if !strings.HasSuffix(list.State, "policies") && !strings.HasSuffix(list.State, "policy") {
		t.Errorf("ADB's policies: %q", list.State)
	}
	if !strings.Contains(list.RB, "ADB on") || !strings.Contains(list.RB, "matched by the in-force file's rider codes") {
		t.Errorf("the read-back: %q", list.RB)
	}
	e.screenshot("UI01_4c_term_riders")

	// ADB's sub-page: its kind's rows only, in the spec's groups.
	e.js(`(() => { document.querySelector("[data-list='riders'] a.row[data-item='ADB']").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector(".krider[data-rider='ADB'] [data-readback='rider']") && document.querySelector("[data-readback='rider']").textContent.includes("ADB pays")`)
	var sub struct {
		Groups []string
		Rows   []string
		RB     string
	}
	e.js(`(() => ({ Groups: [...document.querySelectorAll(".krider .kgroup .gh")].map((g) => g.textContent),
		Rows: [...document.querySelectorAll(".krider [data-row]")].map((r) => r.dataset.row),
		RB: document.querySelector("[data-readback='rider']").textContent }))()`, &sub)
	has := func(ps []string, k string) bool {
		for _, p := range ps {
			if p == k {
				return true
			}
		}
		return false
	}
	if strings.Join(sub.Groups, "|") != "Claims|Premium|Term|Commission and expense|Read-back" {
		t.Errorf("ADB's groups: %v", sub.Groups)
	}
	for _, k := range []string{"name", "kind", "claim_rate", "charged_as", "premium_per_1000", "premium_years", "premium_mode", "to_age", "term_years", "commission_pct_of_premium", "expense_pct_of_premium"} {
		if !has(sub.Rows, k) {
			t.Errorf("ADB has no %s row: %v", k, sub.Rows)
		}
	}
	for _, k := range []string{"life", "incidence", "mortality", "benefit_basis", "premium_pct_of_base_premium", "residual_death_benefit"} {
		if has(sub.Rows, k) {
			t.Errorf("ADB draws %s: %v", k, sub.Rows)
		}
	}
	if !strings.Contains(sub.RB, "ADB pays its face on an accidental death, at adb_q.csv's rates, until age 70.") {
		t.Errorf("ADB's read-back: %q", sub.RB)
	}
	e.screenshot("UI01_4c_term_rider")
	e.noErrors("rider page")

	// Add rider: the kind first, then the new rider's page.
	e.open("/product/rterm/riders")
	e.wait(`!!document.querySelector("[data-list='riders'] .addrow")`)
	var kinds []string
	e.js(`(async () => {
		document.querySelector("[data-list='riders'] .addrow").click();
		for (let i = 0; i < 50 && !document.querySelector("dialog .kind-opt"); i++) await new Promise((r) => setTimeout(r, 100));
		return [...document.querySelectorAll("dialog .kind-opt")].map((x) => x.dataset.kind);
	})()`, &kinds)
	if strings.Join(kinds, ",") != "accidental_death,term,claim_cost,accelerated_ci" {
		t.Errorf("the kinds: %v", kinds)
	}
	e.js(`(() => { document.querySelector("dialog .kind-opt[data-kind='accidental_death'] input").click(); [...document.querySelectorAll("dialog button")].find((b) => b.textContent === "Add").click(); return true; })()`, nil)
	e.wait(`/\/riders\/\d+$/.test(location.hash) && !!document.querySelector(".krider [data-row='claim_rate'] input")`)
	var at string
	e.js(`location.hash`, &at)
	e.typeIn(".krider [data-row='claim_rate'] input", "riders/adb_q.csv")
	e.typeIn(".krider [data-row='to_age'] input", "65")
	e.save()
	body := e.readFile("riders_term.yaml")
	blk := body[strings.Index(body, "- name: ADB_2"):]
	if !strings.Contains(blk, "kind: accidental_death") || !strings.Contains(blk, "adb_q.csv") || !strings.Contains(blk, "to_age: 65") {
		t.Errorf("the new rider as saved:\n%s", blk)
	}
	e.open(strings.TrimPrefix(at, "#"))
	e.wait(`!!document.querySelector(".krider[data-rider='ADB_2'] [data-row='to_age'] input")`)
	var back struct{ Table, Age string }
	e.js(`(() => ({ Table: document.querySelector(".krider [data-row='claim_rate'] input").value, Age: document.querySelector(".krider [data-row='to_age'] input").value }))()`, &back)
	if !strings.Contains(back.Table, "adb_q.csv") || back.Age != "65" {
		t.Errorf("reopened: %+v", back)
	}
	e.noErrors("add rider")
}

// TestRidersConstantListNoAmounts: a layout giving the riders as a
// constant list with no rider amounts mapped attaches them to every
// record with no amount, as the projection reads it (finding group 96):
// the Riders page counts every policy as holding ADB.
func TestRidersConstantListNoAmounts(t *testing.T) {
	e := newEnvWith(t, `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: rconst, product: term, inforce: modelpoints_riders_term.csv, inforce_layout: inforce/e2e_riders_const.yaml, assumptions: riders_term.yaml}
`)
	lay, err := os.ReadFile(filepath.Join(e.td, "inforce/actuarigo_riders.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, l := range strings.Split(string(lay), "\n") {
		if strings.Contains(l, "rider_life_") {
			continue
		}
		kept = append(kept, l)
	}
	constant := strings.Replace(strings.Join(kept, "\n"), `  riders:               {column: riders, separator: "|"}`, "  riders: {value: [ADB]}", 1)
	if !strings.Contains(constant, "riders: {value: [ADB]}") {
		t.Fatal("the riders layout fixture changed")
	}
	if err := os.WriteFile(filepath.Join(e.td, "inforce/e2e_riders_const.yaml"), []byte(constant), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/product/rconst/riders")
	e.wait(`(() => { const r = document.querySelector("[data-list='riders'] a.row[data-item='ADB'] .val"); return r && r.textContent !== ""; })()`)
	var state string
	e.js(`document.querySelector("[data-list='riders'] a.row[data-item='ADB'] .val").textContent`, &state)
	if state != "4 policies" {
		t.Errorf("ADB's policies with riders as a constant list and no amounts: %q, want 4 policies", state)
	}
	e.noErrors("riders as a constant list")
}
