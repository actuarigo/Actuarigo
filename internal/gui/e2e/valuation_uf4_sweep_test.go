//go:build e2e && sweep

package e2e

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// UF4 repeats the from-scratch first close twenty times, cycling through
// the six possible orders of the three table saves.
func TestUF4FirstCloseTwentyWalks(t *testing.T) {
	serial(t)
	ref, refClose := usReferenceA(t)
	want := up2dReserve(t, refClose)
	read := func(path string) []byte {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	wantBalances := read(filepath.Join(refClose, "balances.run.csv"))
	orders := [6][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
	covered := map[[3]int]bool{}
	for i := 1; i <= 20; i++ {
		order := orders[(i-1)%len(orders)]
		covered[order] = true
		t.Run(fmt.Sprintf("walk_%02d", i), func(t *testing.T) {
			serial(t)
			tables := []usWalkTable{usWalkTables[order[0]], usWalkTables[order[1]], usWalkTables[order[2]]}
			t.Logf("table save order: %s, %s, %s", tables[0].file, tables[1].file, tables[2].file)
			_, model, _ := usFirstCloseA(t, ref, refClose, tables, defaultBrowserLifetime)
			closes := filepath.Join(model, "valuations", "a_walk", "closes")
			close := usCloseDir(t, closes, "2026-01-31")
			if got := up2dReserve(t, close); got != want {
				t.Errorf("deterministic reserve = %.12f, fixture = %.12f", got, want)
			}
			if !bytes.Equal(read(filepath.Join(close, "balances.run.csv")), wantBalances) {
				t.Errorf("the first close's balances differ from the fixture")
			}
		})
	}
	if len(covered) != 6 {
		t.Fatalf("covered %d of six table orders", len(covered))
	}
	t.Logf("fixture deterministic reserve %.12f", want)
}
