package period

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/goccy/go-yaml"
)

func TestPortableAnnualPathCache(t *testing.T) {
	r := &compile.Result{Scalars: []runner.Scalar{{Name: "rm", Value: math.Nextafter(100, 200)}}, Path: []float64{1000, 750, 0}, Notes: []string{"CoC rate: 0.06", "Run-off years: 2"}, NotesPortable: true}
	if !compile.Portable(r) || compile.Portable(&compile.Result{Notes: []string{"opening contextual note"}}) {
		t.Fatal("note portability contract changed")
	}
	key := store.Hash(strings.Repeat("e", 64))
	g := &rungraph.Graph{}
	if _, err := g.Add(rungraph.Node{ID: "rm", Key: key, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return r, nil }}); err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cache := nodeCache{dir: t.TempDir()}
	if err := cache.put(rep); err != nil {
		t.Fatal(err)
	}
	got, ok := cache.Get(key)
	if !ok || !reflect.DeepEqual(r, got) {
		t.Fatalf("cache dropped scalar/path/notes: %+v %+v", r, got)
	}
	dir := t.TempDir()
	if err := writeResults(dir, rep, "test"); err != nil {
		t.Fatal(err)
	}
	path, err := rungraph.ReadPath(dir, "rm")
	if err != nil || !reflect.DeepEqual(path, r.Path) {
		t.Fatalf("%v %v", path, err)
	}
	other := t.TempDir()
	if err := os.CopyFS(other, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(other, "rm", "path.csv"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(other, "rm", "path.csv"), strings.Replace(string(body), "750", "751", 1))
	differ, _, err := sameFiles(dir, other)
	if err != nil || len(differ) != 1 || differ[0] != filepath.Join("rm", "path.csv") {
		t.Fatalf("nested replay path ignored: %v %v", differ, err)
	}
}

func TestPortableTimedPathCacheAndNativeEvidence(t *testing.T) {
	monthly := make([]float64, 19)
	monthly[0], monthly[12] = -10, -4
	r := &compile.Result{Scalars: []runner.Scalar{{Name: "bel", Value: -10}}, Path: []float64{-10, -4, 0}, PathMonths: []int{0, 12, 18}, MonthlyPath: monthly, NotesPortable: true}
	r.RunOffTerminals = []compile.RunOffTerminal{{Month: 18, CoveredThroughMonth: 24, Value: 0, Tolerance: 0.0001, Source: "actual final solve"}}
	r.SolverReadback = &compile.SolverReadback{Passes: 21, Recovery: &rungraph.EarnedRecoveryReadback{Declared: "engine-declared mode", Used: true, Passes: 21, InitialPasses: 20, RecoveryPasses: 1, RawResidual: &rungraph.EarnedResidualReadback{}}}
	key := store.Hash(strings.Repeat("d", 64))
	g := &rungraph.Graph{}
	if _, err := g.Add(rungraph.Node{ID: "value", Key: key, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return r, nil }}); err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cache := nodeCache{dir: t.TempDir()}
	if err := cache.put(rep); err != nil {
		t.Fatal(err)
	}
	got, ok := cache.Get(key)
	if !ok || !reflect.DeepEqual(r, got) {
		t.Fatalf("timing coverage lost in cache: %+v %+v", r, got)
	}
	p := &Period{Dir: t.TempDir()}
	results := filepath.Join(p.Dir, ResultsFolder)
	if err := writeResults(results, rep, "test"); err != nil {
		t.Fatal(err)
	}
	before, err := Hash(p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := p.ReadNodes(ReadbackOptions{})
	if err != nil || len(nodes) != 1 || !reflect.DeepEqual(nodes[0].PathMonths, r.PathMonths) || !reflect.DeepEqual(nodes[0].MonthlyPath, r.MonthlyPath) {
		t.Fatalf("native timing lost: %+v %v", nodes, err)
	}
	// A finite monthly edit still changes the signed artifact hash and must
	// agree with the independently retained public path at its grid points.
	file := filepath.Join(results, "value.scalars.yaml")
	raw := readText(t, file)
	var wire map[string]any
	if err := yaml.Unmarshal([]byte(raw), &wire); err != nil {
		t.Fatal(err)
	}
	wire["monthly_path"].([]any)[0] = -11
	encoded, err := yaml.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	mutated := string(encoded)
	write(t, file, mutated)
	after, err := Hash(p.Dir)
	if err != nil || before == after {
		t.Fatalf("monthly evidence unsigned: %s %s %v", before, after, err)
	}
	if _, err := p.ReadNodes(ReadbackOptions{}); err == nil {
		t.Fatal("finite metadata/public-path contradiction accepted")
	}
	write(t, file, raw)
	// The native path's independently retained grid must also match metadata.
	pathfile := filepath.Join(results, "value", "path.csv")
	write(t, pathfile, strings.Replace(readText(t, pathfile), "12,-4", "11,-4", 1))
	if _, err := p.ReadNodes(ReadbackOptions{}); err == nil {
		t.Fatal("native/header month contradiction accepted")
	}
}
