package aoc

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestDatedInforceAndLayoutFilenames: a close that gives a line's in-force
// file and its layout under new (dated) names runs, and values as the
// close that keeps both names (owner, 2026-12-10: a change of file name
// alone changes nothing).
func TestDatedInforceAndLayoutFilenames(t *testing.T) {
	c := newCSMChain(t, true, nil)
	c.close(t, csmClose{date: "2026-01-31"})
	c.close(t, csmClose{date: "2026-04-30", edit: func(t *testing.T, dir string) {
		t.Helper()
		if err := os.Rename(filepath.Join(dir, "inforce", "spia.csv"), filepath.Join(dir, "inforce", "spia_2026-04-30.csv")); err != nil {
			t.Fatal(err)
		}
		layout := filepath.Join(dir, "..", "inforce", "spia_layout.yaml")
		if err := os.Rename(layout, filepath.Join(dir, "..", "inforce", "spia_layout_2026-04-30.yaml")); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "projection.yaml")
		replaceIn(t, path, "inforce: inforce/spia.csv", "inforce: inforce/spia_2026-04-30.csv")
		replaceIn(t, path, "inforce_layout: ../inforce/spia_layout.yaml", "inforce_layout: ../inforce/spia_layout_2026-04-30.yaml")
	}})
	sameAsNamesKept(t, c)
}

// sameAsNamesKept checks a two-close payout chain (January, then April
// with renamed input files) against the same chain with every name kept:
// April's result files are the same to the byte (inputs.csv aside, which
// lists the files by name), and the signed January close still
// reproduces.
func sameAsNamesKept(t *testing.T, c *csmChain) {
	t.Helper()
	same := newCSMChain(t, true, nil)
	same.closes(t, csmClose{date: "2026-01-31"}, csmClose{date: "2026-04-30"})
	entries, err := os.ReadDir(same.ps[1].Dir)
	if err != nil {
		t.Fatal(err)
	}
	compared := 0
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".csv" || e.Name() == "inputs.csv" {
			continue
		}
		want, err := os.ReadFile(filepath.Join(same.ps[1].Dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(c.ps[1].Dir, e.Name()))
		if err != nil {
			t.Fatalf("April with the renamed files has no %s: %v", e.Name(), err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("April's %s differs when only file names change", e.Name())
		}
		compared++
	}
	if compared == 0 {
		t.Fatal("April wrote no result files to compare")
	}
	if v, err := c.f.Verify(context.Background(), "2026-01-31"); err != nil {
		t.Fatal(err)
	} else if len(v.Differ) > 0 {
		t.Errorf("January's signed close no longer reproduces: %v", v.Differ)
	}
}
