package period

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/gob"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestNodeCacheRejectsLegacyAndDifferentEngine(t *testing.T) {
	key := store.Hash(strings.Repeat("a", 64))
	cache := nodeCache{dir: t.TempDir(), engine: "current engine"}
	// This deliberately encodes the old store shape, without identity fields.
	legacy := struct {
		Path          []float64
		Notes         []string
		NotesPortable bool
		Scalars       []runner.Scalar
	}{Path: []float64{100, 50}, Notes: []string{"old risk margin"}, NotesPortable: true, Scalars: []runner.Scalar{{Name: "rm", Value: 999}}}
	var body bytes.Buffer
	zw := gzip.NewWriter(&body)
	if err := gob.NewEncoder(zw).Encode(legacy); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	path := cache.path(key)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	if _, ok := cache.Get(key); ok {
		t.Fatal("legacy risk margin/path/notes were accepted")
	}
	r := &compile.Result{Path: []float64{100, 0}, NotesPortable: true, CostOfCapitalReadback: &compile.CostOfCapitalReadback{Capital: 100, Rate: .06, RunoffYears: 1, ModifiedCapital: []float64{100, 0}}}
	g := &rungraph.Graph{}
	if _, err := g.Add(rungraph.Node{ID: "rm", Key: key, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return r, nil }}); err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.put(rep); err != nil {
		t.Fatal(err)
	}
	got, ok := cache.Get(key)
	if !ok || got.CostOfCapitalReadback == nil {
		t.Fatal("current metadata missing")
	}
	cache.engine = "different engine"
	if _, ok := cache.Get(key); ok {
		t.Fatal("different engine cache accepted")
	}
}

func TestDisplayReadbackUnavailableDiffersFromZero(t *testing.T) {
	pl := &plan.Plan{Regime: "basis", Steps: []plan.Step{{ID: "value", Label: "Value"}}}
	view := &Inspection{Plans: []*plan.Plan{pl}, Notices: map[string]string{"basis": yamlx.UnvettedNote}}
	scalar := rungraph.Scalar{Name: "value", Level: "block", Owner: "account", Value: 0}
	prior := []NodeReadback{{ID: "basis/value/block=account", Scalars: []rungraph.Scalar{{Name: "value", Level: "block", Owner: "account", Value: 5}}}}
	nodes := []NodeReadback{{ID: prior[0].ID, Scalars: []rungraph.Scalar{scalar}}}
	result := BuildResults(view, nodes, prior)
	row := result[0].Rows[0]
	if row.Current == nil || *row.Current != 0 || row.Change == nil || *row.Change != -5 || !result[0].Unvetted {
		t.Fatal(result)
	}
	nodes[0].NotComputed = "actual missing input"
	row = BuildResults(view, nodes, prior)[0].Rows[0]
	if row.Value != nil || row.Current != nil || row.Change != nil || row.Computed || row.Reason == "" {
		t.Fatal(row)
	}
}

func TestRuntimeEvidenceIsUnsigned(t *testing.T) {
	dir := t.TempDir()
	before, err := Hash(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeRuntime(dir, &rungraph.Report{}); err != nil {
		t.Fatal(err)
	}
	after, err := Hash(dir)
	if err != nil || before != after {
		t.Fatalf("runtime signed: %s %s %v", before, after, err)
	}
}

// Frozen directly from the pre-review CLI's January node store. This is the
// literal old RM key and payload, including its negative RM, path, and notice.
func TestActualLegacyRMCacheMissRetainsFreshNotice(t *testing.T) {
	key := store.Hash("05f02dc079c7844ddda1edd90cf187ef1c5383b247567433531af8c24a5890ec")
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "reporting", "legacy_cache", string(key)+".gob.gz"))
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var old cachedResult
	if err := gob.NewDecoder(zr).Decode(&old); err != nil {
		t.Fatal(err)
	}
	zr.Close()
	if len(old.Scalars) != 1 || old.Scalars[0].Value != -3713.795628716292 || len(old.Path) == 0 || !strings.Contains(strings.Join(old.Notes, " "), "CoC rate: 0.06") {
		t.Fatalf("wrong frozen witness: %+v", old)
	}
	cache := nodeCache{dir: t.TempDir(), engine: "current engine"}
	path := cache.path(key)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0644); err != nil {
		t.Fatal(err)
	}
	ran := false
	notice := yamlx.UnvettedNote
	g := &rungraph.Graph{Lookup: func(key store.Hash) (rungraph.Output, bool) { r, ok := cache.Get(key); return r, ok }}
	if _, err := g.Add(rungraph.Node{ID: "ebs/rm_entity/entity=reinsurer_a", Key: key, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		ran = true
		return &compile.Result{Scalars: []runner.Scalar{{Name: "rm_entity", Value: 1}}, Path: []float64{100, 0}, Notes: []string{notice}, NotesPortable: true}, nil
	}}); err != nil {
		t.Fatal(err)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !ran || rep.Nodes[0].State != rungraph.Done {
		t.Fatal("old literal cache entry served")
	}
	dir := t.TempDir()
	if err := writeResults(dir, rep, "current engine"); err != nil {
		t.Fatal(err)
	}
	output, err := rungraph.ReadScalars(dir, rep.Nodes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(output.Notes, " "), notice) {
		t.Fatal("unvetted notice dropped after miss")
	}
}

func TestSignActionInterruptedReopenIsReadOnly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "2026-01-31.tmp")
	write(t, filepath.Join(dir, PeriodFile), "unchanged metadata and history\n")
	write(t, filepath.Join(dir, SignedFile), strings.Repeat("a", 64)+"\n")
	p := &Period{Date: "2026-01-31", Dir: dir}
	before, err := Hash(dir)
	if err != nil {
		t.Fatal(err)
	}
	metadata, err := os.ReadFile(filepath.Join(dir, PeriodFile))
	if err != nil {
		t.Fatal(err)
	}
	action, err := p.SignAction()
	if err != nil || action.Available || !strings.Contains(action.Reason, "re-open interrupted") {
		t.Fatal(action, err)
	}
	if err := p.Sign("test signer"); err == nil || err.Error() != action.Reason {
		t.Fatalf("action predicate differs: %v %+v", err, action)
	}
	after, err := Hash(dir)
	if err != nil || before != after {
		t.Fatal("readback/action changed period", err)
	}
	current, err := os.ReadFile(filepath.Join(dir, PeriodFile))
	if err != nil || !bytes.Equal(metadata, current) {
		t.Fatal("metadata/history changed", err)
	}
}

func TestRuntimeReadbackRejectsStaleSnapshot(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, InputsFile), "role,file,sha256,size_bytes\n")
	if err := os.MkdirAll(filepath.Join(dir, ResultsFolder), 0755); err != nil {
		t.Fatal(err)
	}
	snapshot := DisplaySnapshotKey(nil)
	if err := writeDisplayGraph(dir, &DisplayGraph{FormatVersion: 1, Snapshot: snapshot, Nodes: []DisplayGraphNode{}}); err != nil {
		t.Fatal(err)
	}
	p := &Period{Dir: dir}
	if err := writeRuntime(dir, &rungraph.Report{}, snapshot); err != nil {
		t.Fatal(err)
	}
	got, err := p.ReadProgress(ReadbackOptions{})
	if err != nil || got == nil {
		t.Fatal("current observation unavailable", got, err)
	}
	if err := writeRuntime(dir, &rungraph.Report{}, "other input snapshot"); err != nil {
		t.Fatal(err)
	}
	got, err = p.ReadProgress(ReadbackOptions{})
	if err != nil || got != nil {
		t.Fatal("stale observation accepted", got, err)
	}
	if err := writeRuntime(dir, &rungraph.Report{}, snapshot); err != nil {
		t.Fatal(err)
	}
	if err := writeDisplayGraph(dir, &DisplayGraph{FormatVersion: 1, Snapshot: snapshot, Complete: true, Nodes: []DisplayGraphNode{}}); err != nil {
		t.Fatal(err)
	}
	got, err = p.ReadProgress(ReadbackOptions{})
	if err != nil || got != nil {
		t.Fatal("refreshed incomplete result accepted", got, err)
	}
}

func TestNodeCacheIdentityIncludesActualBinary(t *testing.T) {
	first := nodeCacheIdentity("actuarigo dev (rev unknown)")
	if first == "" || first != nodeCacheIdentity("actuarigo dev (rev unknown)") {
		t.Fatal("binary identity unavailable or unstable")
	}
	_, hash, ok := strings.Cut(first, " binary ")
	if !ok || len(hash) != 64 {
		t.Fatal(first)
	}
	if first == nodeCacheIdentity("other engine version") {
		t.Fatal("engine version omitted from identity")
	}
}

func TestSignActionInterruptedSignRemainsAvailable(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "2026-01-31")
	write(t, filepath.Join(dir, PeriodFile), "unchanged interrupted signing metadata\n")
	p := &Period{Date: "2026-01-31", Dir: dir}
	before, err := Hash(dir)
	if err != nil {
		t.Fatal(err)
	}
	action, err := p.SignAction()
	if err != nil || !action.Available {
		t.Fatal("Sign can complete this interrupted folder", action, err)
	}
	after, err := Hash(dir)
	if err != nil || before != after {
		t.Fatal("action changed period", err)
	}
}
