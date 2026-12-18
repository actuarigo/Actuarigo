//go:build audit

package compile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

func TestAuditSBA07GeneratedLinkedCurveKey(t *testing.T) {
	dir := t.TempDir()
	market := filepath.Join(dir, "market.yaml")
	csv := filepath.Join(dir, "rf.csv")
	write := func(path, body string) {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(market, "valuation_date: 2026-01-31\ncurves:\n  - {name: rf, file: rf.csv}\n")
	keys := make([]string, 0, 2)
	for _, levels := range []string{"1y,0.01\n10y,0.02\n30y,0.03\n", "1y,0.08\n10y,0.09\n30y,0.10\n"} {
		write(csv, "tenor,rate\n"+levels)
		snap, err := scenarios.LoadSnapshot(market)
		if err != nil {
			t.Fatal(err)
		}
		g, why := gradedSet(snap, &scenarios.ShockSet{Name: "bma_sba", Curve: "rf", Deterministic: "bma_sba"}, "market.shocks", 180)
		if why != "" {
			t.Fatal(why)
		}
		keys = append(keys, string(g.key))
	}
	if keys[0] == keys[1] {
		t.Errorf("BMA generated set reuses key %s after linked curve content changes by 700 bps", keys[0])
	}
}
