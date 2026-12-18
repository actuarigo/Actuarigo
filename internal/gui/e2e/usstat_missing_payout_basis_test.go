//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUSStatResultsWithoutPayoutBasis(t *testing.T) {
	const projection = "reporting/us_stat_all_products/projection.yaml"
	e := newModelEnv(t, "e2e_run.yaml", "projection: "+projection+"\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		file := filepath.Join(td, projection)
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		before, spia, ok := strings.Cut(string(raw), "  - name: spia\n")
		const basis = "    reserve_method: us_stat\n    statutory_basis: ../../us_stat/fixture_basis.yaml\n"
		if !ok || !strings.Contains(strings.SplitN(spia, "  # Fixed deferred annuities:", 2)[0], basis) {
			t.Fatal("the payout fixture no longer names its reserve basis")
		}
		if err := os.WriteFile(file, []byte(before+"  - name: spia\n"+strings.Replace(spia, basis, "", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	e.open("/valuation/us_stat_all/results")
	e.wait(`!!document.getElementById("results-empty")`)
	var made string
	e.js(`(async () => { const t = new URLSearchParams(location.search).get("t") || "";
		const r = await fetch("/api/valuation/close?name=us_stat_all", {method: "POST", headers: {"X-Token": t, "Content-Type": "application/json"}, body: JSON.stringify({date: "2026-01-31"})});
		return r.ok ? "" : await r.text(); })()`, &made)
	if made != "" {
		t.Fatalf("the close: %s", made)
	}
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.open("/valuation/us_stat_all/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.waitRun(`!document.getElementById("results-empty") && !!document.querySelector('[data-results-table="reserve"]')`)

	r := e.usResults()
	payout := e.usLine(r, "reserve", "spia")
	if payout[0].Value != "" || payout[2].Value != "" {
		t.Errorf("payout without a basis has no legacy or statutory amount, got %+v", payout)
	}
	if term := e.usLine(r, "reserve", "term"); term[2].Value == "" || term[2].Value == "0" {
		t.Errorf("the valued term amount should remain available, got %+v", term)
	}
	e.usAt("us_stat_all", "covered", "Covered business")
	e.wait(`!!document.querySelector('[data-counts="co"]')`)
	counts := e.counts("co")
	if !strings.Contains(counts.Foot, "7 payout annuity records") || !strings.Contains(counts.Foot, "no legacy reserve basis") {
		t.Errorf("Covered business should show seven payouts not valued, got %+v", counts)
	}
	e.noErrors("payout annuities without a reserve basis")
}
