//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Removing a product the IFRS 17 valuation gives entries (the mixed
// fixture's term_coins: its own facts and method, its treaty's
// non-performance, its block's cohorts): the dialog lists the valuation
// as one whose IFRS 17 entries it is taken out of; afterwards the
// valuation file no longer names term_coins, coins_term_50 or deal_t, and
// the other products' and blocks' entries and the file's comments are as
// they were; the valuation's Liabilities page opens.
func TestRemoveLineIFRS17Entries(t *testing.T) {
	const entries = `settings:
  current_curve: ifrs_rf
  # The method by product.
  ra_method:
    lines:
      term_coins: supplied
      wl: stressed_pv
`
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/ifrs17/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		file := filepath.Join(td, "reporting", "ifrs17", "valuations", "ifrs17.yaml")
		raw, _ := os.ReadFile(file)
		text := strings.Replace(string(raw), "settings:\n  current_curve: ifrs_rf\n", entries, 1)
		text = strings.Replace(text, "ifrs17:\n  lines:\n    term: {}\n", `ifrs17:
  lines:
    term: {coverage_units: premium}
    term_coins: {finance_income: oci}
  treaties:
    coins_term_50: {non_performance: 0.01}
  blocks:
    # The blocks' cohorts.
    general: {cohorts_by: whole_block}
    deal_t: {cohorts_by: whole_block}
`, 1)
		os.WriteFile(file, []byte(text), 0o644)
	})
	file := filepath.Join(e.td, "reporting", "ifrs17", "valuations", "ifrs17.yaml")

	e.open("/liabilities/products")
	e.wait(`!!document.querySelector("[data-remove='term_coins']") && !document.querySelector("[data-remove='term_coins']").disabled`)
	e.clickSel("[data-remove='term_coins']")
	text := e.dialogText()
	if !strings.Contains(text, "Its IFRS 17 entries are also taken out of these valuations:ifrs17") {
		t.Errorf("the dialog does not list the valuation: %s", text)
	}
	e.screenshot("remove-line-ifrs17")
	e.click("dialog .dfoot", "Remove")
	e.wait(`!document.querySelector("dialog") && !document.querySelector(".pcard[data-line='term_coins']")`)

	raw, _ := os.ReadFile(file)
	after := string(raw)
	for _, gone := range []string{"term_coins", "coins_term_50", "deal_t"} {
		if strings.Contains(after, gone) {
			t.Errorf("the valuation file still names %s:\n%s", gone, after)
		}
	}
	for _, kept := range []string{"# TEST FIXTURE (IF1a)", "# The method by product.", "wl: stressed_pv", "term: {coverage_units: premium}", "# The blocks' cohorts.", "general: {cohorts_by: whole_block}", "2026-10-31: {market: ../market/2026-10-31.yaml}"} {
		if !strings.Contains(after, kept) {
			t.Errorf("the valuation file lost %q:\n%s", kept, after)
		}
	}
	// Remove leaves the blocks file naming term_coins (a separate open
	// finding): taken out here by hand, deal_t with it, the valuation runs
	// without stopping on a name the model does not have.
	blocks := filepath.Join(e.td, "reporting", "ifrs17", "blocks.yaml")
	raw, _ = os.ReadFile(blocks)
	os.WriteFile(blocks, []byte(strings.Replace(string(raw), "  - {name: deal_t, entity: ifrs_co, fungibility: pooled, lines: [term_coins]}\n", "", 1)), 0o644)
	if log, failed := ip2dRun(e, "ifrs17"); failed != "" || strings.Contains(log, "names a") {
		t.Errorf("the valuation's run after the removal: %s\n%s", failed, log)
	}
	e.noErrors("remove a product with IFRS 17 entries")
}
