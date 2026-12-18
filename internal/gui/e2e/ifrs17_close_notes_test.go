//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestIFRS17CloseNotes: the IFRS 17 close's notes reach This run on
// Results (audit 2026-12-10 18 and 20, owner decision 11), each checked
// for its text only (not its place in the list). The first close (a
// block by whole block) says business remains at the 15-year horizon;
// the second, with the block's choice cleared, says the cohorts are now by
// product type for contracts recognized from it (its actuals give
// outstanding claims); the third, whose close gives none, says none are
// carried.
func TestIFRS17CloseNotes(t *testing.T) {
	var vfile string
	e := newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", usWalkRun("ifrs17"), func(td string) {
		dir := filepath.Join(td, "reporting", "ifrs17")
		vfile = filepath.Join(dir, "valuations", "ifrs17.yaml")
		raw, err := os.ReadFile(vfile)
		if err != nil {
			t.Fatal(err)
		}
		next := strings.Replace(string(raw), "ifrs17:\n  lines:", "ifrs17:\n  blocks:\n    deal_t: {cohorts_by: whole_block}\n  lines:", 1)
		next = strings.Replace(next, "2026-04-30: {market: ../market/2026-04-30.yaml}", "2026-04-30: {market: ../market/2026-04-30.yaml, actuals: ../actuals/2026-04-30.csv}", 1)
		if !strings.Contains(next, "cohorts_by: whole_block") || !strings.Contains(next, "actuals: ../actuals/2026-04-30.csv") {
			t.Fatal("the fixture's valuation file changed")
		}
		if err := os.WriteFile(vfile, []byte(next), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "actuals"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "actuals", "2026-04-30.csv"), []byte("# Synthetic actuals, made up.\nline,cohort,item,amount\nterm,,outstanding_claims,800.00\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	thisRun := func() string {
		var s string
		e.js(`document.getElementById("results-this-run")?.textContent || ""`, &s)
		return s
	}
	sign := func(date string) {
		var signed string
		e.js(`(async () => { const t = new URLSearchParams(location.search).get("t") || "";
			const r = await fetch("/api/reporting/periods/`+date+`/sign?valuation=ifrs17", {method: "POST", headers: {"X-Token": t, "Content-Type": "application/json"}, body: JSON.stringify({by: "Z. Tester"})});
			return r.ok ? "" : await r.text(); })()`, &signed)
		if signed != "" {
			t.Fatalf("signing the %s close: %s", date, signed)
		}
	}
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)

	// The first close: business remains at the horizon.
	e.ifrs17Close("2026-01-31")
	e.ifrs17Run()
	if s := thisRun(); !strings.Contains(s, "of policies are still in force at the horizon, 2041-01-31") {
		t.Errorf("first close, This run has no horizon line: %q", s)
	}
	sign("2026-01-31")

	// The second close: the block's choice cleared.
	raw, err := os.ReadFile(vfile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vfile, []byte(strings.Replace(string(raw), "  blocks:\n    deal_t: {cohorts_by: whole_block}\n", "", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	e.ifrs17Close("2026-04-30")
	e.ifrs17Run()
	if s := thisRun(); !strings.Contains(s, "cohorts are now by product type: contracts already in a cohort keep it, and the change applies to contracts recognized from this close.") {
		t.Errorf("second close, This run has no line on the cleared cohorts choice: %q", s)
	}
	if s := thisRun(); strings.Contains(s, "close had outstanding claims") {
		t.Errorf("second close says outstanding claims are not carried: %q", s)
	}
	sign("2026-04-30")

	// The third close gives no outstanding claims after the second gave some.
	e.ifrs17Close("2026-07-31")
	e.ifrs17Run()
	if s := thisRun(); !strings.Contains(s, "The 2026-04-30 close had outstanding claims; this close gives none, so none are carried.") {
		t.Errorf("third close, This run has no line on the outstanding claims: %q", s)
	}
	e.noErrors("This run")
}
