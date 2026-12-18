package period

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// ReadNodes lists the results folder a fixed number of times, not once per
// node, and finds each node's *.path.csv files as the glob
// FileName(node)+"*.path.csv" does: a node whose name begins another's
// takes that one's files too, a file that is only the suffix is not one.
func TestReadNodesListsTheFolderOnce(t *testing.T) {
	ids := []string{"value", "value2", "us_stat/reserve", "us_stat/reserve/entity=a", "other"}
	g := &rungraph.Graph{}
	for _, id := range ids {
		r := &compile.Result{Scalars: []runner.Scalar{{Name: "x", Value: 1}}, Path: []float64{1000, 750, 0}}
		if _, err := g.Add(rungraph.Node{ID: id, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return r, nil }}); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := &Period{Dir: t.TempDir()}
	results := filepath.Join(p.Dir, ResultsFolder)
	if err := writeResults(results, rep, "test"); err != nil {
		t.Fatal(err)
	}
	// Path files in the folder itself (an older layout), named so the
	// glob's edges show: prefixes of other nodes, and a bare suffix.
	path := readText(t, filepath.Join(results, "value", "path.csv"))
	for _, name := range []string{"value.a.path.csv", "value2.b.path.csv", "us_stat__reserve.path.csv", "us_stat__reserve__entity-a.c.path.csv", ".path.csv", "valu.path.csv"} {
		write(t, filepath.Join(results, name), path)
	}
	globs := 0
	nodes, err := p.ReadNodes(ReadbackOptions{Glob: func(pattern string) ([]string, error) { globs++; return filepath.Glob(pattern) }})
	if err != nil {
		t.Fatal(err)
	}
	if globs != 2 || len(nodes) != len(ids) {
		t.Fatalf("%d nodes read with %d listings of the folder, want %d with 2", len(nodes), globs, len(ids))
	}
	for _, n := range nodes {
		want, err := filepath.Glob(filepath.Join(results, rungraph.FileName(n.ID)+"*.path.csv"))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for name := range n.Parts {
			got = append(got, name)
		}
		slices.Sort(got)
		for i := range want {
			want[i] = filepath.Base(want[i])
		}
		if !slices.Equal(got, want) {
			t.Errorf("node %s's path files: %q, the glob's %q", n.ID, got, want)
		}
	}
}

// A ReadCache reads a close once: a second ReadNodes opens no file; once
// the results folder changes, the close is read again.
func TestReadCacheReadsACloseOnce(t *testing.T) {
	g := &rungraph.Graph{}
	for _, id := range []string{"a", "b"} {
		r := &compile.Result{Scalars: []runner.Scalar{{Name: "x", Value: 1}}}
		if _, err := g.Add(rungraph.Node{ID: id, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return r, nil }}); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := &Period{Dir: t.TempDir()}
	results := filepath.Join(p.Dir, ResultsFolder)
	if err := writeResults(results, rep, "test"); err != nil {
		t.Fatal(err)
	}
	reads := 0
	o := ReadbackOptions{Cache: NewReadCache(), ReadFile: func(name string) ([]byte, error) { reads++; return os.ReadFile(name) }}
	first, err := p.ReadNodes(o)
	if err != nil || len(first) != 2 || reads == 0 {
		t.Fatalf("first read: %d nodes, %d files read, %v", len(first), reads, err)
	}
	reads = 0
	second, err := p.ReadNodes(o)
	if err != nil || reads != 0 || !reflect.DeepEqual(first, second) {
		t.Fatalf("second read: %d files read, same nodes %v, %v", reads, reflect.DeepEqual(first, second), err)
	}
	// A third node's results arrive (the folder changes): read again.
	extra := filepath.Join(t.TempDir(), "extra")
	g = &rungraph.Graph{}
	r := &compile.Result{Scalars: []runner.Scalar{{Name: "x", Value: 2}}}
	if _, err := g.Add(rungraph.Node{ID: "c", Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return r, nil }}); err != nil {
		t.Fatal(err)
	}
	if rep, err = g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil); err != nil {
		t.Fatal(err)
	}
	if err := writeResults(extra, rep, "test"); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour)
	if err := os.Rename(filepath.Join(extra, "c.scalars.yaml"), filepath.Join(results, "c.scalars.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(results, future, future); err != nil {
		t.Fatal(err)
	}
	third, err := p.ReadNodes(o)
	if err != nil || len(third) != 3 || reads == 0 {
		t.Fatalf("after the folder changed: %d nodes, %d files read, %v", len(third), reads, err)
	}
	// Without a cache every read opens the files.
	reads = 0
	if _, err := p.ReadNodes(ReadbackOptions{ReadFile: o.ReadFile}); err != nil || reads == 0 {
		t.Fatalf("uncached read: %d files read, %v", reads, err)
	}
}
