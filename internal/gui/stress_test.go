package gui

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// The stress-test bases (testdata/stress, one line each in its
// projection.yaml): every basis, opened and saved through each of the
// GUI's emitters (the save of the file as opened, a patch; and the whole
// file, as a new file, Save as and the fallback write it), saves, loads on
// its product, and projects byte-identically to the original.
func TestStressBasesSaveAndProject(t *testing.T) {
	td := copyTree(t)
	dir := filepath.Join(td, "stress")
	proj := filepath.Join(dir, "projection.yaml")
	set, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Lines) < 26 {
		t.Fatalf("only %d stress lines", len(set.Lines))
	}
	originals := map[string][]byte{}
	for _, l := range set.Lines {
		raw, err := os.ReadFile(l.Assumptions)
		if err != nil {
			t.Fatal(err)
		}
		originals[l.Assumptions] = raw
	}
	want := stressRun(t, td, proj)
	// The run file names the stress projection (its default), so a save is
	// checked on the projection's scenario files.
	s := &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}
	for _, rewrite := range []bool{false, true} {
		mode := map[bool]string{false: "patch", true: "rewrite"}[rewrite]
		for _, l := range set.Lines {
			if err := os.WriteFile(l.Assumptions, originals[l.Assumptions], 0o644); err != nil {
				t.Fatal(err)
			}
			d := apiGetDoc(t, s, docLiability, l.Assumptions, l.Product)
			req := reqFrom(d, l.Product)
			req.Rewrite = rewrite
			out := apiSaveDoc(t, s, req)
			if out["saved"] != true || !loads(out) {
				t.Errorf("%s (%s): saved %v, ok %v: %v", l.Name, mode, out["saved"], out["ok"], out["errors"])
			}
		}
		got := stressRun(t, td, proj)
		// The outputs name each basis file's SHA-256: a whole file written
		// again has another.
		var shas [][2]string
		for _, l := range set.Lines {
			now, _ := os.ReadFile(l.Assumptions)
			shas = append(shas, [2]string{sha(now), sha(originals[l.Assumptions])})
		}
		if d := outputDiff(want, got, shas); d != "" {
			t.Errorf("%s: the projection on the saved bases differs from the originals': %s", mode, d)
		}
	}
}

// stressRun runs the stress projection, returning the output folder.
func stressRun(t *testing.T, td, proj string) string {
	t.Helper()
	out := t.TempDir()
	err := runner.Run(context.Background(), runner.Options{Projection: proj, Out: out,
		Reserves: filepath.Join(td, "reserves", "reserves.yaml"), Nonforfeiture: filepath.Join(td, "nonforfeiture", "preneed_us_snfl.yaml"),
		Financials: "none", PolicySummary: true, Workers: 1, Log: io.Discard})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return out
}

func sha(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// outputDiff names the first CSV two output folders differ in, "" when
// every one is the same bytes, once each pair of shas (b's, a's) is read
// as a's.
func outputDiff(a, b string, shas [][2]string) string {
	list := func(root string) map[string][]byte {
		out := map[string][]byte{}
		filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() && strings.HasSuffix(p, ".csv") && e.Name() != "run_inputs.csv" { // run_inputs.csv: the files each run read
				r, _ := filepath.Rel(root, p)
				out[r], _ = os.ReadFile(p)
			}
			return nil
		})
		return out
	}
	fa, fb := list(a), list(b)
	for n, x := range fb {
		for _, p := range shas {
			x = bytes.ReplaceAll(x, []byte(p[0]), []byte(p[1]))
		}
		fb[n] = x
	}
	if len(fa) == 0 {
		return "no output files"
	}
	var names []string
	for n := range fa {
		names = append(names, n)
	}
	for n := range fb {
		if _, ok := fa[n]; !ok {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		if !bytes.Equal(fa[n], fb[n]) {
			return n + ": " + firstDiff(fa[n], fb[n])
		}
	}
	return ""
}
