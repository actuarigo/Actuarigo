package period

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
)

var keyLine = regexp.MustCompile(`(?m)^key: (\S+)$`)

// periodKeys are the node keys in a period's results.
func periodKeys(t *testing.T, dir string) map[string]bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(rungraph.ResultsFolder(dir), "*.scalars.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := keyLine.FindSubmatch(raw); m != nil {
			out[string(m[1])] = true
		}
	}
	return out
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// TestRetentionSweepsStoredResults (VB01_13b, Q78 and Q81): sign-off's
// retention removes the LCF entries and node cache entries only older
// signed periods reference; the last signed period's stay, and so does an
// entry a projection output folder's run_manifest.yaml names (Protect).
func TestRetentionSweepsStoredResults(t *testing.T) {
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	m, f, _ := chain(t)
	lcf := func(k string) string { return filepath.Join(f.StoreDir, "lcf", k[:2], k+".gob.gz") }

	p1 := newPeriod(t, f, m, "2026-01-31", "none")
	run(t, p1)
	sign(t, f, "2026-01-31")
	k1 := periodKeys(t, filepath.Join(f.Dir, "2026-01-31"))
	var lcfKeys, nodeKeys []string
	for k := range k1 {
		if exists(lcf(k)) {
			lcfKeys = append(lcfKeys, k)
		}
		if len(nodeEntries(f.StoreDir, k)) > 0 {
			nodeKeys = append(nodeKeys, k)
		}
	}
	if len(lcfKeys) == 0 || len(nodeKeys) == 0 {
		t.Fatalf("period 1 stored no LCF entry (%d) or node entry (%d)", len(lcfKeys), len(nodeKeys))
	}
	// A projection output folder names one of period 1's LCF keys.
	proj := filepath.Join(t.TempDir(), "out")
	write(t, filepath.Join(proj, "run_manifest.yaml"), "format_version: 1\nprogram: test\ninputs: []\nresults:\n  - {id: line/term/scenario_1, kind: lcf, key: "+lcfKeys[0]+", reads: [], reused: false}\n")
	f.o.Projections = []string{proj}

	p2 := newPeriod(t, f, m, "2026-02-28", "2026-01-31")
	run(t, p2)
	sign(t, f, "2026-02-28")
	k2 := periodKeys(t, filepath.Join(f.Dir, "2026-02-28"))
	swept := 0
	for _, k := range append(lcfKeys, nodeKeys...) {
		gone := !exists(lcf(k)) && len(nodeEntries(f.StoreDir, k)) == 0
		switch {
		case k2[k] && gone:
			t.Errorf("%s: the last signed period references it, and it was swept", k)
		case k == lcfKeys[0] && !exists(lcf(k)):
			t.Errorf("%s: a projection's manifest names it, and it was swept", k)
		case !k2[k] && k != lcfKeys[0] && !gone:
			t.Errorf("%s: only the older period references it, and it was kept", k)
		case gone:
			swept++
		}
	}
	if swept == 0 {
		t.Error("nothing was swept")
	}
	for k := range k2 {
		if (exists(lcf(k)) || len(nodeEntries(f.StoreDir, k)) > 0) == false && k1[k] {
			t.Errorf("%s: kept period's entry missing", k)
		}
	}
	// A projection folder with no manifest is an error, never ignored.
	f.o.Projections = []string{t.TempDir()}
	if err := f.retain(); err == nil {
		t.Error("retention with a projection folder lacking run_manifest.yaml did not fail")
	}
}
