package aoc

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditIFRS17DatedInforceFilename(t *testing.T) {
	c := newCSMChain(t, true, nil)
	c.close(t, csmClose{date: "2026-01-31"})
	c.close(t, csmClose{date: "2026-04-30", edit: func(t *testing.T, dir string) {
		t.Helper()
		old := filepath.Join(dir, "inforce", "spia.csv")
		dated := filepath.Join(dir, "inforce", "spia_2026-04-30.csv")
		if err := os.Rename(old, dated); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "projection.yaml")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(raw, []byte("inforce: inforce/spia.csv")) {
			t.Fatal("expected the fixture's payout annuity in-force path")
		}
		if err := os.WriteFile(path, bytes.Replace(raw, []byte("inforce: inforce/spia.csv"), []byte("inforce: inforce/spia_2026-04-30.csv"), 1), 0o600); err != nil {
			t.Fatal(err)
		}
		// January's signed snapshot and April's renamed file contain the
		// same records and IDs, so the rename adds zero new contracts
		// and does not change any projected cash flow or prevent sign-off.
	}})
	// By design: a change of file name alone
	// changes nothing, and the signed January close is not changed.
	sameAsNamesKept(t, c)
}
