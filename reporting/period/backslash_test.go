package period

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/backslash"
	"github.com/actuarigo/actuarigo/projection"
)

// A close of a model whose every relative path is written with \, as one
// saved on Windows by 0.3.0 can hold, gives the results of the model
// written with / (ACT-386), through New (what is snapshot) and Run (what
// reads the snapshot): US statutory, and EBS on a plan folder on the disk
// that extends another.
func TestBackslashClose(t *testing.T) {
	// The runs' own files record when they ran and the keys of the input
	// files, whose text differs: hashes, times, durations.
	recorded := regexp.MustCompile(`\b[0-9a-f]{64}\b|\b[0-9a-f]{12,40}\b`)
	results := func(t *testing.T, fixture func(*testing.T) (Model, string, string), rewrite bool) map[string][]string {
		t.Helper()
		m, dir, date := fixture(t)
		root := filepath.Clean(filepath.Join(dir, "../../.."))
		if rewrite {
			n, err := backslash.Rewrite(dir, backslash.Options{Bare: true})
			if err != nil {
				t.Fatal(err)
			}
			more := 0
			if _, err := os.Stat(filepath.Join(root, "regimes", "mine")); err == nil {
				if more, err = backslash.Rewrite(filepath.Join(root, "regimes", "mine"), backslash.Options{Bare: true}); err != nil || more != 1 {
					t.Fatalf("%d paths of the plan's written with \\, %v", more, err)
				}
			}
			if n < 20 {
				t.Fatalf("only %d paths written with \\", n)
			}
		}
		settings, err := projection.LoadSettings(m.Projection)
		if err != nil {
			t.Fatal(err)
		}
		setup, err := LoadValuation(settings, "")
		if err != nil {
			t.Fatal(err)
		}
		p, err := open(t, setup, m).New(m, date, "")
		if err != nil {
			t.Fatal(err)
		}
		res, err := p.Run(context.Background())
		if err != nil || len(res.Failed) > 0 {
			t.Fatalf("run: %v, failed %v", err, res.Failed)
		}
		// What the US statutory fixture leaves open (it names no market) is
		// the same too.
		out := map[string][]string{"open": {fmt.Sprint(res.Open)}}
		at := filepath.Join(p.Dir, ResultsFolder)
		err = filepath.WalkDir(at, func(f string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			raw, err := os.ReadFile(f)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(at, f)
			// A file named by a hash is compared by what it holds.
			name := recorded.ReplaceAllString(filepath.ToSlash(rel), "HASH")
			out[name] = append(out[name], recorded.ReplaceAllString(strings.ReplaceAll(string(raw), root, "ROOT"), "HASH"))
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, texts := range out {
			slices.Sort(texts)
		}
		return out
	}
	for _, c := range []struct {
		name    string
		fixture func(*testing.T) (Model, string, string)
	}{
		{"us_stat", func(t *testing.T) (Model, string, string) {
			m, _, dir := usStatFixture(t)
			return m, dir, "2026-01-31"
		}},
		{"ebs", func(t *testing.T) (Model, string, string) {
			m, _, dir := ebsFixture(t)
			setup := filepath.Join(dir, "reporting/setup.yaml")
			write(t, setup, strings.Replace(readText(t, setup), "basis: ebs", "basis: ../../../../regimes/mine", 1))
			write(t, filepath.Join(dir, "../../../regimes/mine/plan.yaml"), "format_version: 1\nextends: ../ebs/plan.yaml\n")
			return m, dir, "2026-01-31"
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			want, got := results(t, c.fixture, false), results(t, c.fixture, true)
			if len(want) < 10 || len(got) != len(want) {
				t.Errorf("%d result files, want %d", len(got), len(want))
			}
			differ := 0
			for name, w := range want {
				if g := got[name]; !slices.Equal(g, w) {
					if differ++; differ > 5 {
						continue
					}
					if len(g) != len(w) {
						t.Errorf("%s: %d files, want %d", name, len(g), len(w))
						continue
					}
					i := 0
					for g[i] == w[i] {
						i++
					}
					gl, wl := strings.Split(g[i], "\n"), strings.Split(w[i], "\n")
					for j := range gl {
						if j >= len(wl) || gl[j] != wl[j] {
							t.Errorf("%s line %d: %.300s\nwant %.300s", name, j+1, gl[j], wl[min(j, len(wl)-1)])
							break
						}
					}
				}
			}
			t.Logf("%d result files, %d differ", len(want), differ)
		})
	}
}
