//go:build e2e

package e2e

import (
	"slices"
	"strings"
	"testing"
)

// rollRows are the roll-forward's rows as the page draws them: each
// row's label (its small print left out), its small print, its cells and
// whether it is a quiet line.
const rollRows = `[...document.querySelectorAll("[data-results-rollforward] tbody tr")].map((r) => ({
	Label: (r.querySelector(".kr-label")?.firstChild?.textContent || "").trim(),
	Small: (r.querySelector("[data-small]")?.textContent || "").trim(),
	Cells: [...r.querySelectorAll("td")].slice(1).map((c) => c.textContent.trim()),
	Quiet: r.dataset.line === "quiet",
	Sub: r.dataset.sub !== undefined,
	Pad: parseFloat(getComputedStyle(r.querySelector(".kr-label") || r).paddingLeft) || 0}))`

type rollRow struct {
	Label, Small string
	Cells        []string
	Quiet        bool
	// Sub: drawn as an "of which" sub-line; Pad: its label's left padding.
	Sub bool
	Pad float64
}

// ACT-5, ACT-7 group A in the browser, the mixed fixture's first close
// (its 2026 term contracts recognized at it, some onerous, with premiums
// paid before the close). Results on the entity: no step drawn with
// nothing at this level (walk 23), the step names in full words (walk 19),
// contracts initially recognized without the cash flows paid before the
// close, which follow on a row of their own under Disclosures' words (walk
// 4), the loss on onerous contracts recognized an "of which" sub-line
// directly beneath contracts initially recognized, in no column's sum
// (walk 13; owner's decision), and the page's one line beneath its tables on what the closes strip
// counts and the rounding (walks 2 and 3). The onerous cohort recognized at this
// close shows its amounts, not dashes, "First recognized at this close"
// beneath (IP2a #3). Disclosures' reconciliation draws no step with
// nothing in it.
func TestIFRS17ResultsLines(t *testing.T) {
	e := newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", usWalkRun("ifrs17"), nil)
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.ifrs17Close("2026-01-31")
	e.ifrs17Run()

	var rows []rollRow
	e.js(rollRows, &rows)
	if len(rows) < 3 {
		t.Fatalf("the roll-forward's rows: %+v", rows)
	}
	recognized, before, loss := -1, -1, -1
	for i, r := range rows {
		if strings.Contains(r.Label, "CSM") {
			t.Errorf("a step says CSM: %q", r.Label)
		}
		dashes := true
		for _, c := range r.Cells {
			dashes = dashes && c == "—"
		}
		if dashes && r.Label != "Opening" && r.Label != "Closing" {
			t.Errorf("a step with nothing drawn: %+v", r)
		}
		switch r.Label {
		case "Contracts initially recognized in the period":
			recognized = i
		case "Paid before the close":
			before = i
		case "Of which: loss component of the onerous contracts recognized":
			loss = i
		}
	}
	if recognized < 0 || loss != recognized+1 || before != loss+1 {
		t.Fatalf("contracts recognized, their cash flows before the close and the loss: %d %d %d in %+v", recognized, before, loss, rows)
	}
	if b := rows[before]; b.Small != "Cash received or paid before the close by the contracts recognized: in Cash flows below, so taken off here; not part of the present value." || !strings.HasPrefix(b.Cells[0], "-") || b.Cells[1] != "—" || b.Cells[2] != "—" {
		t.Errorf("the cash flows before the close: %+v", b)
	}
	if l := rows[loss]; !l.Quiet || l.Cells[3] == "—" || l.Cells[0] != "—" {
		t.Errorf("the loss on onerous contracts recognized: %+v", l)
	}
	checkOfWhich(t, "the entity", rows, recognized)
	// The page's one line, beneath both tables (the result of the period
	// and the roll-forward), outside the roll-forward's box.
	var line struct {
		Text  string
		After bool
		InBox bool
	}
	e.js(`(() => { const p = document.querySelector("[data-results-page-line]"); const r = document.querySelector("[data-results-rollforward]");
		return p ? {Text: p.textContent, After: !!(r.compareDocumentPosition(p) & Node.DOCUMENT_POSITION_FOLLOWING), InBox: !!p.closest(".vbox")} : {}; })()`, &line)
	if line.Text != "The total in the closes strip and on Home also counts incurred claims, for contracts issued only (not reinsurance held). Amounts on this page are rounded separately, so rows may not add to their totals to the cent." || !line.After || line.InBox {
		t.Errorf("the page's line: %+v", line)
	}
	var lines int
	e.js(`document.querySelectorAll("[data-results-page-line]").length`, &lines)
	if lines != 1 {
		t.Errorf("%d page lines", lines)
	}
	valuationRuleCheck(e, "IFRS 17 Results, contracts recognized")

	// The onerous cohort recognized at this close: its amounts.
	e.ifrs17Pick("#results-for", "general", false)
	e.wait(`!!document.getElementById("results-cohort")`)
	e.ifrs17Pick("#results-cohort", "Term life 2026 · Onerous", true)
	e.wait(`document.querySelector("[data-results-for]")?.dataset.resultsCohort.includes("cohort=")`)
	var period struct {
		Line     string
		Expenses string
	}
	e.js(`({Line: document.querySelector("[data-period-line]")?.textContent || "",
		Expenses: document.querySelector('[data-period="Insurance service expenses"]')?.textContent || ""})`, &period)
	if period.Line != "First recognized at this close" || period.Expenses == "" || period.Expenses == "—" {
		t.Errorf("the onerous cohort recognized at this close: %+v", period)
	}
	// The cohort's roll-forward (the page a Cohorts row opens): the loss
	// is its own "of which" sub-line too.
	rows = nil
	e.js(rollRows, &rows)
	recognized = slices.IndexFunc(rows, func(r rollRow) bool { return r.Label == "Contracts initially recognized in the period" })
	checkOfWhich(t, "the onerous cohort", rows, recognized)

	// Cohorts: its table draws no reconciliation line (no of-which line to
	// mark); its onerous cohort's row opens that cohort's roll-forward,
	// the loss on its own of-which sub-line.
	e.open("/valuation/ifrs17/cohorts")
	e.wait(`!!document.querySelector("#valuation-cohorts [data-cohorts] tr[data-line='block']")`)
	var onCohorts int
	e.js(`[...document.querySelectorAll("#valuation-cohorts tr")].filter((r) => /loss component of the onerous contracts recognized/i.test(r.textContent)).length`, &onCohorts)
	if onCohorts != 0 {
		t.Errorf("Cohorts draws %d loss-on-recognition lines", onCohorts)
	}
	var clicked bool
	e.js(`(() => { for (const r of document.querySelectorAll("#valuation-cohorts [data-cohorts] tr[data-line='block']")) {
		if ((r.dataset.name || "").endsWith("|Term life 2026 · Onerous")) { r.querySelector("td.kr-word").click(); return true; } }
		return false; })()`, &clicked)
	if !clicked {
		t.Fatal("Cohorts has no row for Term life 2026 · Onerous")
	}
	e.wait(`location.hash.startsWith("#/valuation/ifrs17/results?") && location.hash.includes("cohort=") && !!document.querySelector("[data-results-rollforward] tbody tr")`)
	rows = nil
	e.js(rollRows, &rows)
	recognized = slices.IndexFunc(rows, func(r rollRow) bool { return r.Label == "Contracts initially recognized in the period" })
	checkOfWhich(t, "the onerous cohort, from Cohorts", rows, recognized)
	valuationRuleCheck(e, "IFRS 17 Results, an onerous cohort recognized")

	// Disclosures' reconciliation: no step with nothing in it.
	e.open("/valuation/ifrs17/disclosures")
	e.wait(`!!document.querySelector('#valuation-disclosures [data-results-table="reconciliation"]')`)
	var empty []string
	e.js(`[...document.querySelectorAll('#valuation-disclosures [data-results-table="reconciliation"] tbody tr')].filter((r) =>
		[...r.querySelectorAll("td")].slice(1).every((c) => c.textContent.trim() === "—")).map((r) => r.querySelector(".kr-label").textContent.trim())`, &empty)
	for _, label := range empty {
		if label != "Opening" && label != "Closing" {
			t.Errorf("Disclosures draws a step with nothing in it: %q", label)
		}
	}
	e.noErrors("IFRS 17 Results lines")
}

// checkOfWhich checks the roll-forward's "of which" line on the loss on
// onerous contracts recognized: drawn directly beneath contracts
// initially recognized (at; before its cash flows paid before the close
// where the level has them), marked a sub-line, indented further than every row
// that adds into the columns, and the one sub-line of the table; every
// other row is a full row (not marked, not indented).
func checkOfWhich(t *testing.T, where string, rows []rollRow, at int) {
	t.Helper()
	const words = "Of which: loss component of the onerous contracts recognized"
	if at < 0 {
		t.Fatalf("%s: no contracts initially recognized in %+v", where, rows)
	}
	sub := -1
	for i, r := range rows {
		switch {
		case r.Label == words:
			sub = i
			if !r.Sub || !r.Quiet {
				t.Errorf("%s: the loss is not drawn as an of-which sub-line: %+v", where, r)
			}
		case r.Sub:
			t.Errorf("%s: a row that adds is drawn as a sub-line: %+v", where, r)
		}
	}
	if sub < 0 {
		t.Fatalf("%s: no %q line in %+v", where, words, rows)
	}
	if sub != at+1 {
		t.Errorf("%s: the of-which line (%d) is not under contracts initially recognized (%d): %+v", where, sub, at, rows)
	}
	for i, r := range rows {
		if i != sub && r.Pad >= rows[sub].Pad {
			t.Errorf("%s: the of-which line's label (padding %v) is not indented beyond %q (%v)", where, rows[sub].Pad, r.Label, r.Pad)
		}
	}
}
