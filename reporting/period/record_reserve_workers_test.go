//go:build bench

package period

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// closeWithWorkers closes entity A's US statutory valuation of the US5
// fixture (testdata/reporting/us_stat_two_entities) at 2026-01-31 with the
// given engine workers, in a fresh copy of the fixture at root (its own
// store, so no close reads another's stored results; at one path, so the
// inputs' paths and the keys are the same every time). It returns the
// close's files by path, but for the run log and the timing file.
func closeWithWorkers(t *testing.T, root string, workers int) map[string]string {
	t.Helper()
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	m, _ := twoEntitiesIn(t, root)
	set, err := projection.LoadSettings(m.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(set, "a_stat")
	if err != nil {
		t.Fatal(err)
	}
	f, err := Open(setup, m.Projection, Options{Version: "test", Workers: workers, now: func() time.Time { return time.Date(2026, 2, 3, 9, 12, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatalf("%d workers: %v", workers, err)
	}
	out := map[string]string{}
	err = filepath.WalkDir(p.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(p.Dir, path)
		if err != nil {
			return err
		}
		if rel = filepath.ToSlash(rel); rel == RunLogFile || rel == RuntimeFile {
			return nil
		}
		raw, err := os.ReadFile(path)
		out[rel] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// sameClose fails unless got's files are want's, byte for byte.
func sameClose(t *testing.T, workers int, got, want map[string]string) {
	t.Helper()
	for rel, w := range want {
		if g, ok := got[rel]; !ok {
			t.Errorf("%d workers: no %s", workers, rel)
		} else if g != w {
			t.Errorf("%d workers: %s differs from the 2-worker close's", workers, rel)
		}
	}
	for rel := range got {
		if _, ok := want[rel]; !ok {
			t.Errorf("%d workers: %s, which the 2-worker close does not write", workers, rel)
		}
	}
}

// The VM-20 net premium reserve per record is computed whatever the number
// of workers, and the close is the same on any: on 8 and 16 workers every
// file of the close but the run log and the timing file is the 2-worker
// close's, byte for byte. (It once was refused on 4 or more: the step held
// 2 × workers × 1,000 policies' whole monthly output in flight.) The
// fixture as built: three closes of about 20 s each, so behind the bench
// tag.
func TestRecordReservesOnManyWorkers(t *testing.T) {
	root := filepath.Join(t.TempDir(), "model")
	base := closeWithWorkers(t, root, 2)
	if strings.Contains(strings.Join(mapValues(base), "\n"), "not computed") {
		t.Fatal("the 2-worker close has a step not computed")
	}
	for _, workers := range []int{8, 16} {
		sameClose(t, workers, closeWithWorkers(t, root, workers), base)
	}
}

func mapValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}
