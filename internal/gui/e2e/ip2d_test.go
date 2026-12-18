//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// ip2dRun runs a valuation from its Results page and waits for the run's
// end: its log and its error.
func ip2dRun(e *env, name string) (log, failed string) {
	e.t.Helper()
	e.open("/valuation/" + name + "/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	var seq float64
	e.js(`(async () => { const { api } = await import("./api.js"); return (await api.runStatus(0)).seq || 0; })()`, &seq)
	e.clickSel("#valuation-run")
	var st struct {
		Done       bool
		Log, Error string
	}
	e.js(`(async () => { const { api } = await import("./api.js"); for (let i = 0; i < 1800; i++) { const s = await api.runStatus(0);
		if ((s.seq || 0) > `+strconv.FormatFloat(seq, 'f', -1, 64)+` && !s.running) return { Done: true, Log: s.log, Error: s.error || "" };
		await new Promise((r) => setTimeout(r, 100)); } return { Done: false }; })()`, &st)
	if !st.Done {
		e.t.Fatal("the valuation's run did not end in three minutes")
	}
	return st.Log, st.Error
}

// IP2d §6 in the browser: a new IFRS 17 valuation of the mixed fixture
// (its products' tables, Risk adjustment's note while no shock is given,
// Scenarios and rates' while no curve is); the curve, one shock, one
// product's coverage units and one treaty's non-performance set on their
// pages and saved; read again, each is there; run, the close's risk
// adjustment on Results (the roll-forward's Risk adjustment column) is
// not 0. A product out of scope keeps its row, its other
// cells quiet; the supplied cells quiet unless the method is Supplied,
// typing in one clearing the other.
// The four pages' screenshots.
func TestIP2dInputs(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/ifrs17/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		dir := filepath.Join(td, "reporting", "ifrs17")
		proj := filepath.Join(dir, "projection.yaml")
		raw, _ := os.ReadFile(proj)
		os.WriteFile(proj, []byte(strings.Replace(string(raw), "valuations: [{name: ifrs17, file: valuations/ifrs17.yaml}]\n", "", 1)), 0o644)
		os.Remove(filepath.Join(dir, "valuations", "ifrs17.yaml"))
		os.WriteFile(filepath.Join(dir, "current.csv"), []byte("tenor,rate\n1y,0.03\n5y,0.035\n10y,0.04\n30y,0.042\n"), 0o644)
	})
	dir := filepath.Join(e.td, "reporting", "ifrs17")
	file := filepath.Join(dir, "valuations", "ip2d.yaml")
	read := func() string { raw, _ := os.ReadFile(file); return string(raw) }

	// New valuation on IFRS 17.
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.clickSel("#home-new-valuation")
	e.wait(`!!document.querySelector('dialog[aria-label="New valuation"] #new-valuation-name')`)
	e.pick(`dialog[aria-label="New valuation"]`, "IFRS 17")
	e.typeIn("#new-valuation-name", "ip2d")
	// PJ1a: New valuation offers no date; the dialog's date is typed.
	e.typeIn("#new-valuation-date", "2026-01-31")
	e.click("dialog", "Create")
	e.wait(`location.hash.startsWith("#/valuation/ip2d/") && !!document.querySelector("#valuation-page")`)
	e.noErrors("New valuation")

	// Scenarios and rates: no curve, the note; the curve chosen.
	e.open("/valuation/ip2d/scenarios")
	e.wait(`!!document.querySelector('[data-row="setting:current_curve"]') && !!document.querySelector('[data-section-note="scenarios"]')`)
	var note string
	e.js(`document.querySelector('[data-section-note="scenarios"]').textContent`, &note)
	if note != "Nothing is measured until a current discount curve is given." {
		t.Errorf("Scenarios and rates' note: %q", note)
	}
	e.openMenu(`[data-row="setting:current_curve"]`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
	e.clickSel(".kbrowser [data-browser-browse]")
	e.pickPath(filepath.Join(dir, "current.csv"))
	e.wait(`document.querySelector('[data-row="setting:current_curve"] input').value === "#current"`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !document.querySelector('[data-section-note="scenarios"]')`)
	if !strings.Contains(read(), "current_curve: current_discount") {
		t.Fatalf("the curve saved:\n%s", read())
	}
	e.vpShot("scenarios_and_rates")

	// Risk adjustment: the note while every shock is blank; one shock.
	e.open("/valuation/ip2d/risk")
	e.wait(`!!document.querySelector('[data-row="setting:ra_mortality_shock@ifrs_co"]') && !!document.querySelector('[data-section-note="risk"]')`)
	e.js(`document.querySelector('[data-section-note="risk"]').textContent`, &note)
	if note != "ifrs_co's risk adjustment is 0 until a shock is given." {
		t.Errorf("Risk adjustment's note: %q", note)
	}
	// The stress method's short description compares net cash flows, as
	// the detailed explanation does (audit 2026-12-10, 19).
	var described bool
	e.js(`(() => { const t = document.body.textContent; return t.includes("Stressed present value: the present value of the stressed less the base net cash flows (outflows less premiums) at the current curve.") && !t.includes("base outflows"); })()`, &described)
	if !described {
		t.Error("Risk adjustment does not describe the stressed method by net cash flows")
	}
	var quiet []string
	e.js(`[...document.querySelectorAll('[data-member-table="setting:ra_method setting:ra_supplied"] [data-row="wl"] td')].map((c) => c.querySelector("[data-quiet]") ? "quiet" : c.querySelector("input,select") ? "control" : "text")`, &quiet)
	if strings.Join(quiet[:4], " ") != "text control quiet quiet" {
		t.Errorf("the supplied cells under Stressed present value: %q", quiet)
	}
	e.typeIn(`select[aria-label="Method: wl"]`, "supplied")
	share, amount := `input[aria-label="Supplied risk adjustment: wl · Supplied share of outflows"]`, `input[aria-label="Supplied risk adjustment: wl · Supplied amount"]`
	e.wait(`!!document.querySelector('` + share + `')`)
	// Typing in one supplied cell clears the other (the file holds one).
	e.typeIn(share, "0.05")
	e.wait(`document.querySelector('` + share + `').value === "0.05" && document.querySelector('` + amount + `').value === ""`)
	e.typeIn(amount, "1000")
	e.wait(`document.querySelector('` + amount + `').value === "1000" && document.querySelector('` + share + `').value === ""`)
	e.typeIn(amount, "")
	e.wait(`document.querySelector('` + amount + `').value === "" && document.querySelector('` + share + `').value === ""`)
	e.typeIn(`select[aria-label="Method: wl"]`, "stressed_pv")
	e.typeIn(`[data-row="setting:ra_mortality_shock@ifrs_co"] input`, "0.1")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !document.querySelector('[data-section-note="risk"]')`)
	if !strings.Contains(read(), "ra_mortality_shock:\n    entities:\n      ifrs_co: 0.1") || strings.Contains(read(), "ra_method") || strings.Contains(read(), "ra_supplied") {
		t.Fatalf("the shock saved:\n%s", read())
	}
	e.vpShot("risk_adjustment")
	e.noErrors("Risk adjustment")

	// Liabilities: the products' tables; spia out of scope keeps its row,
	// its other cells quiet; wl's coverage units and the treaty's
	// non-performance.
	e.open("/valuation/ip2d/liabilities")
	e.wait(`!!document.querySelector('[data-member-table] [data-row="wl"]') && !!document.querySelector('[data-row="block:ifrs17.treaties.coins_term_50.non_performance"] input')`)
	var head []string
	e.js(`[...document.querySelector("[data-member-table] thead tr").children].map((c) => c.textContent)`, &head)
	if strings.Join(head[:5], "|") != "Product|In scope|Coverage units|Investment component|Illiquidity premium" {
		t.Errorf("the measurement table's heading: %q", head)
	}
	// Commissions are described by each commission's heaped election, not
	// by policy year alone (audit 2026-12-10, 21).
	var heaped bool
	e.js(`document.body.textContent.includes("Heaped commissions count as acquisition cash flows and renewal commissions as expenses, as each commission's Heaped or renewal says (Default: heaped in policy year 1, renewal after); a chargeback reduces the acquisition cash flows in policy year 1 and the expenses after.")`, &heaped)
	if !heaped {
		t.Error("Liabilities does not describe commissions by their heaped election")
	}
	var blank struct {
		Value string
		Blank bool
	}
	e.js(`(() => { const s = document.querySelector('select[aria-label="Coverage units: spia"]'); return { Value: s.value, Blank: s.classList.contains("blank") }; })()`, &blank)
	if blank.Value != "annuity_payment" || !blank.Blank {
		t.Errorf("spia's coverage units blank: %+v", blank)
	}
	e.act(`(() => { document.querySelector('input[aria-label="In scope: spia"]').click(); return true; })()`)
	e.wait(`!document.querySelector('select[aria-label="Coverage units: spia"]') && document.querySelectorAll('[data-member-table] [data-row="spia"] [data-quiet]').length === 3`)
	e.act(`(() => { document.querySelector('input[aria-label="In scope: spia"]').click(); return true; })()`)
	e.wait(`!!document.querySelector('select[aria-label="Coverage units: spia"]')`)
	e.typeIn(`select[aria-label="Coverage units: wl"]`, "premium")
	e.typeIn(`[data-row="block:ifrs17.treaties.coins_term_50.non_performance"] input`, "0.01")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if text := read(); !strings.Contains(text, "coverage_units: premium") || !strings.Contains(text, "non_performance: 0.01") || strings.Contains(text, "in_scope") {
		t.Fatalf("Liabilities saved:\n%s", text)
	}
	e.vpShot("ip2d_liabilities")
	e.noErrors("Liabilities")

	// Read again: each is there.
	e.open("/")
	e.open("/valuation/ip2d/liabilities")
	e.wait(`!!document.querySelector('select[aria-label="Coverage units: wl"]')`)
	var got struct{ Units, Treaty string }
	e.js(`({ Units: document.querySelector('select[aria-label="Coverage units: wl"]').value, Treaty: document.querySelector('[data-row="block:ifrs17.treaties.coins_term_50.non_performance"] input').value })`, &got)
	if got.Units != "premium" || got.Treaty != "0.01" {
		t.Errorf("Liabilities read again: %+v", got)
	}
	e.open("/valuation/ip2d/risk")
	e.wait(`!!document.querySelector('[data-row="setting:ra_mortality_shock@ifrs_co"] input')`)
	var shock string
	e.js(`document.querySelector('[data-row="setting:ra_mortality_shock@ifrs_co"] input').value`, &shock)
	if shock != "0.1" {
		t.Errorf("the shock read again: %q", shock)
	}
	e.open("/valuation/ip2d/scenarios")
	e.wait(`document.querySelector('[data-row="setting:current_curve"] input').value === "#current"`)
	e.open("/valuation/ip2d/methodology")
	e.wait(`!!document.querySelector('[data-row="setting:premium_experience"]')`)
	e.vpShot("methodology")
	e.noErrors("read again")

	// Run: the close's risk adjustment is not 0.
	if _, failed := ip2dRun(e, "ip2d"); failed != "" {
		t.Fatalf("the run: %s", failed)
	}
	// Results: the roll-forward's Risk adjustment at Closing is not 0.
	e.open("/home")
	e.open("/valuation/ip2d/results")
	e.wait(`!!document.querySelector('[data-results-rollforward] tr[data-line="total"]')`)
	var ra struct {
		Head  []string
		Value string
	}
	e.js(`(() => { const t = document.querySelector("[data-results-rollforward]");
		const head = [...t.querySelectorAll("thead th")].map((x) => x.textContent.trim()).filter(Boolean);
		const i = head.indexOf("Risk adjustment");
		const cells = [...t.querySelector('tr[data-line="total"]').querySelectorAll("td.kr-number")];
		return { Head: head, Value: i > 0 && cells[i - 1] ? cells[i - 1].dataset.value || "" : "" }; })()`, &ra)
	if x, err := strconv.ParseFloat(ra.Value, 64); err != nil || x == 0 {
		t.Errorf("Results' risk adjustment at Closing: %q (columns %q)", ra.Value, ra.Head)
	}
	e.noErrors("Results")
}
