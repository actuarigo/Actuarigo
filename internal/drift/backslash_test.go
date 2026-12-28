package drift

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/backslash"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// backslashTree copies the inputs in dir (from the repository's root) and
// the tables beside them into a temporary tree, every relative path in the
// copied YAML written with \ and a file's name alone as .\name; it returns
// the copied folder and the tree's root.
func backslashTree(t *testing.T, dir string, atLeast int) (to, root string) {
	t.Helper()
	root = t.TempDir()
	tables, err := filepath.Abs(tablesDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(tables, filepath.Join(root, "tables")); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	to = filepath.Join(root, dir)
	if err := os.CopyFS(to, os.DirFS(filepath.Join("../..", dir))); err != nil {
		t.Fatal(err)
	}
	n, err := backslash.Rewrite(to, backslash.Options{Bare: true})
	if err != nil {
		t.Fatal(err)
	}
	if n < atLeast {
		t.Fatalf("only %d paths written with \\ in %s, want %d or more", n, dir, atLeast)
	}
	return to, root
}

// inputHash is an input file's hash as a run records it: the two models'
// files differ in their text, so their hashes do too.
var inputHash = regexp.MustCompile(`\b[0-9a-f]{64}\b`)

// asRecorded is a run's output text with its input files' hashes left out
// and the copied tree's folder, root, written as the repository's.
func asRecorded(text, root string) string {
	return inputHash.ReplaceAllString(strings.ReplaceAll(text, root+"/", "../../"), "HASH")
}

// sameButForInputs compares two runs' CSV files byte for byte, but for how
// they record their input files (asRecorded); got read those under root.
func sameButForInputs(t *testing.T, want, got, root string) {
	t.Helper()
	wf, err := csvFiles(want)
	if err != nil {
		t.Fatal(err)
	}
	gf, err := csvFiles(got)
	if err != nil {
		t.Fatal(err)
	}
	if len(wf) == 0 || !slices.Equal(wf, gf) {
		t.Fatalf("files %v, want %v", gf, wf)
	}
	for _, f := range wf {
		var text [2][]string
		for i, dir := range []string{want, got} {
			raw, err := os.ReadFile(filepath.Join(dir, f))
			if err != nil {
				t.Fatal(err)
			}
			text[i] = strings.Split(asRecorded(string(raw), root), "\n")
		}
		if len(text[0]) != len(text[1]) {
			t.Errorf("%s: %d lines, want %d", f, len(text[1]), len(text[0]))
			continue
		}
		for i, l := range text[0] {
			if text[1][i] != l {
				t.Errorf("%s line %d: %s\nwant %s", f, i+1, text[1][i], l)
				break
			}
		}
	}
}

// The golden runs, and the old ALM and IUL examples, on inputs whose every
// relative path is written with \, as a model saved on Windows by 0.3.0
// can hold: each writes what the inputs written with / give (ACT-386). They
// stand for a model moved from Windows to a Mac: in-force files and
// layouts, extends, liability and improvement tables, treaties and their
// rates, new business, nonforfeiture, statements, sensitivities, interest
// and index scenarios, asset portfolios, classes, holdings and strategies.
func TestBackslashInputsRunTheSame(t *testing.T) {
	golden := goldenOutputs(t)
	dir, root := backslashTree(t, "testdata/golden/inputs", 200)
	got := t.TempDir()
	for _, r := range goldenRuns {
		t.Run(r.name, func(t *testing.T) {
			out := filepath.Join(got, r.name)
			if err := run(r.options(dir, out)); err != nil {
				t.Fatal(err)
			}
			sameButForInputs(t, filepath.Join(golden, r.name), out, root)
		})
	}
	want, err := workbookDumps(golden)
	if err != nil {
		t.Fatal(err)
	}
	dumps, err := workbookDumps(got)
	if err != nil {
		t.Fatal(err)
	}
	if len(want) == 0 || len(dumps) != len(want) {
		t.Errorf("%d statements workbooks, want %d", len(dumps), len(want))
	}
	for f, d := range dumps {
		if asRecorded(d, root) != asRecorded(want[f], root) {
			t.Errorf("%s differs", f)
		}
	}
	for _, name := range []string{"alm", "iul"} {
		t.Run("example "+name, func(t *testing.T) {
			from := "testdata/examples_legacy/" + name
			outs := []string{}
			copied, root := backslashTree(t, from, 8)
			for _, in := range []string{filepath.Join("../..", from), copied} {
				rf, err := runner.LoadRunFile(filepath.Join(in, "run.yaml"))
				if err != nil {
					t.Fatal(err)
				}
				o := rf.Options(filepath.Join(in, "run.yaml"))
				o.Out, o.Workers, o.Batch = t.TempDir(), 1, goldenBatch
				if err := run(o); err != nil {
					t.Fatal(err)
				}
				outs = append(outs, o.Out)
			}
			sameButForInputs(t, outs[0], outs[1], root)
		})
	}
}
