//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// IF4 I: a cohort's name follows its measure, so it can change between
// closes. On the mixed fixture with whole life's onerous test load 0.5,
// the 2026 whole life cohort sorted onerous carries a margin at the
// January close ("Whole life 2026 · Not onerous"); with maintenance per
// policy raised from 75 to 400 before the April close it carries a loss
// component there ("Whole life 2026 · Onerous"). Results on that cohort
// keeps it when another close is chosen in the strip, both ways, under
// that close's name, in the page and in the address.
func TestCohortNameAcrossCloses(t *testing.T) {
	const (
		shown  = "Whole life 2026 · Not onerous"
		sorted = "Whole life 2026 · Onerous"
	)
	var dir string
	e := newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", usWalkRun("ifrs17"), func(td string) {
		dir = filepath.Join(td, "reporting", "ifrs17")
		replaceIn(t, filepath.Join(dir, "valuations", "ifrs17.yaml"), "ifrs17:\n  lines:\n    term: {}\n", "ifrs17:\n  lines:\n    term: {}\n    wl: {onerous_ra_load: 0.5}\n")
	})
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.ifrs17Close("2026-01-31")
	e.ifrs17Run()
	var signed string
	e.js(`(async () => { const t = new URLSearchParams(location.search).get("t") || "";
		const r = await fetch("/api/reporting/periods/2026-01-31/sign?valuation=ifrs17", {method: "POST", headers: {"X-Token": t, "Content-Type": "application/json"}, body: JSON.stringify({by: "Z. Tester"})});
		return r.ok ? "" : await r.text(); })()`, &signed)
	if signed != "" {
		t.Fatalf("signing the first close: %s", signed)
	}
	replaceIn(t, filepath.Join(dir, "assumptions", "wl.yaml"), "      rate: 75.00\n", "      rate: 400.00\n")
	e.ifrs17Close("2026-04-30")
	e.ifrs17Run()

	// cohortAt is the cohort Results shows (its chooser's choice) and the
	// address's.
	cohortAt := func() (string, string) {
		_, c := e.ifrs17Chosen()
		var addr string
		e.js(`new URLSearchParams(location.hash.split("?")[1] || "").get("cohort") || ""`, &addr)
		return c.Get("cohort"), addr
	}
	open := func(close, cohort string) {
		q := "entity=ifrs_co&block=general&cohort=" + strings.ReplaceAll(cohort, " ", "%20")
		if close != "" {
			q = "close=" + close + "&" + q
		}
		e.open("/valuation/ifrs17/results?" + q)
		e.wait(`(document.querySelector("[data-results-for]")?.dataset.resultsCohort || "").includes("cohort=")`)
	}
	// The names at each close, as each close's own Results shows them.
	open("2026-01-31", shown)
	if c, _ := cohortAt(); c != shown {
		t.Fatalf("the January close's cohort %q, want %q (the load no longer sorts it onerous with a margin)", c, shown)
	}
	open("", sorted)
	if c, _ := cohortAt(); c != sorted {
		t.Fatalf("the April close's cohort %q, want %q (the maintenance no longer gives it a loss component)", c, sorted)
	}

	// April to January: the cohort kept, under January's name.
	e.clickSel(`[data-close="2026-01-31"]`)
	e.wait(`location.hash.includes("close=2026-01-31") && (document.querySelector("[data-results-for]")?.dataset.resultsCohort || "").includes("Not")`)
	if c, addr := cohortAt(); c != shown || addr != shown {
		t.Errorf("April to January: the cohort %q, the address %q, want %q", c, addr, shown)
	}
	// January to April: the cohort kept, under April's name.
	e.clickSel(`[data-close="2026-04-30"]`)
	e.wait(`!location.hash.includes("close=2026-01-31") && (document.querySelector("[data-results-for]")?.dataset.resultsCohort || "").includes("cohort=") && !(document.querySelector("[data-results-for]")?.dataset.resultsCohort || "").includes("Not")`)
	if c, addr := cohortAt(); c != sorted || addr != sorted {
		t.Errorf("January to April: the cohort %q, the address %q, want %q", c, addr, sorted)
	}
	e.noErrors("a cohort's name across closes")
}

// replaceIn replaces old with new once in the file at path, failing when
// the file does not hold old.
func replaceIn(t *testing.T, path, old, new string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), old) {
		t.Fatalf("%s does not hold %q", path, old)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), old, new, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}
