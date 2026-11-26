package period

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// OT2d (VB01_13b QA): two projection files in one folder share its run
// store. A close's run lists its model in the store; while the store lists
// another projection file that exists, sign-off's retention sweeps nothing
// (the other model's closes may reference what this model's older close
// does) and says why in one log line; the sign-off stands. Once the other
// file is gone, retention sweeps as before.
func TestRetentionRefusesASharedStore(t *testing.T) {
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	m, f, dir := chain(t)
	var log bytes.Buffer
	f.o.Log = &log
	lcf := func(k string) string { return filepath.Join(f.StoreDir, "lcf", k[:2], k+".gob.gz") }

	p1 := newPeriod(t, f, m, "2026-01-31", "none")
	run(t, p1)
	names, err := f.storeModels()
	if err != nil || !slices.Equal(names, []string{filepath.Base(m.Projection)}) {
		t.Fatalf("the store lists %v (%v), want this model's projection file", names, err)
	}
	sign(t, f, "2026-01-31")
	var older []string
	for k := range periodKeys(t, filepath.Join(f.Dir, "2026-01-31")) {
		if exists(lcf(k)) {
			older = append(older, k)
		}
	}
	if len(older) == 0 {
		t.Fatal("period 1 stored no LCF entry")
	}

	// Another model in the folder has run closes on the store.
	other := filepath.Join(dir, "other.yaml")
	write(t, other, "a projection file\n")
	write(t, filepath.Join(f.StoreDir, storeModelsFile), filepath.Base(m.Projection)+"\nother.yaml\n")
	p2 := newPeriod(t, f, m, "2026-02-28", "2026-01-31")
	run(t, p2)
	log.Reset()
	sign(t, f, "2026-02-28")
	k2 := periodKeys(t, filepath.Join(f.Dir, "2026-02-28"))
	for _, k := range older {
		if !exists(lcf(k)) {
			t.Errorf("%s swept from a store another model's closes share", k)
		}
	}
	if got := log.String(); strings.Count(got, "retention: ") != 1 || !strings.Contains(got, "nothing swept from the run store") || !strings.Contains(got, "other.yaml") {
		t.Errorf("log %q: want one line naming the other projection file", got)
	}

	// The other file gone: retention sweeps the older close's entries.
	if err := os.Remove(other); err != nil {
		t.Fatal(err)
	}
	if err := f.retain(); err != nil {
		t.Fatal(err)
	}
	swept := 0
	for _, k := range older {
		if !k2[k] && !exists(lcf(k)) {
			swept++
		}
	}
	if swept == 0 {
		t.Error("nothing swept once the store is this model's alone")
	}
}
