//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A treaty's share read from a table with no row for some policies says
// they are not ceded, never that they run at the share's blank ("1 for a
// layer") (owner, 2026-12-23).
func TestQuotaShareTableMissSaysNotCeded(t *testing.T) {
	proj := strings.Replace(salesProjection, "assumptions: liability_assumptions_fda.yaml,", "assumptions: liability_assumptions_fda.yaml, reinsurance: reinsurance_fda.yaml,", 1)
	e := newEnvWith(t, proj)
	for file, body := range map[string]string{
		"reinsurance_fda.yaml": "format_version: 2\ntreaties:\n  - {name: coins, form: coinsurance, quota_share: {from_table: shares.csv}}\n",
		"shares.csv":           "plan_code,value\nNONE,0.4\n",
	} {
		if err := os.WriteFile(filepath.Join(e.td, file), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e.open("/product/fda/reinsurance/0")
	const words = `document.querySelector("#treaty-page [data-row='quota_share'] [data-warn-words]")`
	e.wait(`!!` + words)
	var got string
	e.js(words+`.textContent`, &got)
	if !strings.Contains(got, "find no row in shares.csv") || !strings.HasSuffix(got, " They are not ceded.") {
		t.Errorf("the share's warning: %q", got)
	}
}
