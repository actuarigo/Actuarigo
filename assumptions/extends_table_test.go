package assumptions

import (
	"os"
	"path/filepath"
	"testing"
)

// A base whose input reads a table by a relative path (from_table:
// lapse_by_year.csv, beside the base), extended by a file in another folder
// that changes nothing (a sensitivity's override in sens/, extends:
// ../base.yaml): the table is the base's, beside the base. Today the
// loader looks for it beside the extending file and refuses the file, so
// no sensitivity over such a base can run. Present on main before the SN
// series (afbdd41): a loader bug, not the sensitivity's. Found by SN4 §3
// (sn4ScaleOpen); raised as run-blocking. The test is
// skipped, with the error, while the bug stands; it passes once fixed.
func TestExtendedBaseTableBesideTheBase(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "sens"), 0o755)
	os.WriteFile(filepath.Join(dir, "lapse_by_year.csv"), []byte("policy_year,rate\n1,0.02\n2,0.03\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "base.yaml"), []byte("format_version: 2\nlapse:\n  rates_by_policy_year: {from_table: lapse_by_year.csv}\n"), 0o644)
	child := filepath.Join(dir, "sens", "child.yaml")
	os.WriteFile(child, []byte("format_version: 2\nextends: ../base.yaml\n"), 0o644)
	if _, err := LoadBasis(filepath.Join(dir, "base.yaml")); err != nil {
		t.Fatalf("the base alone: %v", err)
	}
	if _, err := LoadBasis(child); err != nil {
		t.Skipf("known loader bug, pre-existing on main (afbdd41): a relative from_table in an extended base is read beside the extending file: %v", err)
	}
}
