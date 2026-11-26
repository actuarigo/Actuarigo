package rungraph_test

// Tests that tie node outputs to the runner, which the package itself
// cannot import (test imports are not import edges).

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

func hashOf(s string) store.Hash {
	sum := sha256.Sum256([]byte(s))
	return store.Hash(hex.EncodeToString(sum[:]))
}

// rungraph.Scalar is runner.Scalar field for field, with Level as its word.
func TestScalarMatchesRunner(t *testing.T) {
	r, g := reflect.TypeOf(runner.Scalar{}), reflect.TypeOf(rungraph.Scalar{})
	if r.NumField() != g.NumField() {
		t.Fatalf("runner.Scalar has %d fields, rungraph.Scalar %d", r.NumField(), g.NumField())
	}
	for i := range r.NumField() {
		rf, gf := r.Field(i), g.Field(i)
		if rf.Name != gf.Name {
			t.Errorf("field %d: runner %s, rungraph %s", i, rf.Name, gf.Name)
			continue
		}
		want := rf.Type
		if rf.Name == "Level" {
			want = reflect.TypeOf("")
		}
		if gf.Type != want {
			t.Errorf("%s: runner %s, rungraph %s", rf.Name, rf.Type, gf.Type)
		}
	}
	for l, w := range map[runner.Level]string{runner.LevelLine: "line", runner.LevelBlock: "block", runner.LevelEntity: "entity", runner.LevelConsolidation: "consolidation"} {
		if l.String() != w {
			t.Errorf("level %d is %q, the scalars file writes %q", l, l.String(), w)
		}
	}
}

func companyResult(months int) projection.RunResult {
	res := projection.RunResult{Groups: map[string]*projection.Aggregate{}}
	for gi, k := range []string{projection.TotalGroup, "fda"} {
		a := projection.NewAggregate(months)
		for m := range months {
			v := float64(gi*100+m) + 0.25
			a.InForce[m], a.Premiums[m], a.Reserves[m] = v, v/3, v*7
		}
		res.Groups[k] = a
	}
	return res
}

// A node's monthly file decompresses to exactly what runner.WriteMonthly
// writes, which is aggregate_cashflows.csv's bytes for each member
// (TestWriteMonthlyIsAggregateCashFlows in the runner).
func TestMonthlyFileIsRunnerAggregates(t *testing.T) {
	s := projection.Settings{ValuationDate: time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)}
	members := []runner.MonthlyMember{{Name: "deal7", Result: companyResult(12), Months: 12, Settings: s}, {Name: "deal8", Result: companyResult(6), Months: 6, Settings: s}}
	var want bytes.Buffer
	if err := runner.WriteMonthly(&want, members); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	o := &rungraph.NodeOutput{Key: hashOf("n"), Monthly: rungraph.MonthlyRef{Members: []string{"deal7", "deal8"}, Write: func(w io.Writer) error { return runner.WriteMonthly(w, members) }}}
	if err := rungraph.WriteOutput(dir, "ebs/block=all", o); err != nil {
		t.Fatal(err)
	}
	r, err := rungraph.OpenMonthly(dir, "ebs/block=all")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(got, want.Bytes()) {
		t.Errorf("monthly file decompressed to %d bytes (%v), want %d", len(got), err, want.Len())
	}
}

// period writes one node output per period: a monthly file, and an LCF
// reference, under its own key.
type period struct {
	ref rungraph.PeriodRef
	lcf store.Hash
}

func makePeriods(t *testing.T, root string) []period {
	var ps []period
	for i, d := range []string{"2025-12-31", "2026-03-31", "2026-06-30", "2026-09-30"} {
		date, _ := yamlx.ParseDate(d)
		p := period{ref: rungraph.PeriodRef{Dir: filepath.Join(root, d), Date: date, Signed: i < 3}, lcf: hashOf("lcf" + d)}
		res := rungraph.ResultsFolder(p.ref.Dir)
		if err := rungraph.WriteOutput(res, "ebs/reserve", &rungraph.NodeOutput{
			Key:       hashOf("reserve" + d),
			Scalars:   []rungraph.Scalar{{Name: "reserve", Level: "entity", Owner: "re", Value: float64(i) + 0.5}},
			Scenarios: &rungraph.ScenarioTable{Columns: []string{"reserve"}, Rows: []rungraph.ScenarioRow{{Scenario: 1, Values: []float64{1}}}},
			Monthly:   rungraph.MonthlyRef{Write: func(w io.Writer) error { _, err := io.WriteString(w, "group,month\n"); return err }},
		}); err != nil {
			t.Fatal(err)
		}
		if err := rungraph.WriteOutput(res, "ebs/base", &rungraph.NodeOutput{Key: hashOf("base" + d), Monthly: rungraph.MonthlyRef{LCF: p.lcf}}); err != nil {
			t.Fatal(err)
		}
		ps = append(ps, p)
	}
	return ps
}

// putLCF files an entry as the LCF store lays it out
// (lcf/<xx>/<hash>.gob.gz and its key listing).
func putLCF(t *testing.T, dir string, h store.Hash) string {
	shard := filepath.Join(dir, "lcf", string(h[:2]))
	if err := os.MkdirAll(shard, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(shard, string(h)+".gob.gz")
	if err := yamlx.WriteFileAtomic(path, []byte("entry"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := yamlx.WriteFileAtomic(filepath.Join(shard, string(h)+".key.txt"), []byte("key"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// Three signed periods and one open: the oldest two lose their monthly
// detail (markers written, scalars and scenarios kept); the last signed
// and the open keep theirs; an LCF entry a projection folder's manifest
// names is kept though only an old period's node references it.
func TestRetainOpenAndLastSigned(t *testing.T) {
	root := t.TempDir()
	ps := makePeriods(t, filepath.Join(root, "periods"))
	storeDir := filepath.Join(root, "store")
	st, err := store.Open(storeDir)
	if err != nil {
		t.Fatal(err)
	}
	entries := map[store.Hash]string{}
	for _, p := range ps {
		entries[p.lcf] = putLCF(t, storeDir, p.lcf)
	}
	other := hashOf("a projection's own entry")
	entries[other] = putLCF(t, storeDir, other)
	blob, _, err := st.Put(strings.NewReader("an input snapshot"))
	if err != nil {
		t.Fatal(err)
	}

	// A projection output folder whose manifest names the second period's
	// LCF key (the same line, the same inputs).
	proj := filepath.Join(root, "output")
	os.MkdirAll(proj, 0o755)
	manifest := "format_version: 1\nprogram: test\ninputs:\n  - hash: " + string(blob) + "\n    file: in.csv\n    role: inforce\nresults:\n  - id: fda\n    kind: lcf\n    key: " + string(ps[1].lcf) + "\n    reads: []\n    reused: false\n"
	if err := yamlx.WriteFileAtomic(filepath.Join(proj, runner.ManifestFile), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := runner.ReadManifest(proj)
	if err != nil {
		t.Fatal(err)
	}

	var refs []rungraph.PeriodRef
	for _, p := range ps {
		refs = append(refs, p.ref)
	}
	policy := rungraph.RetainPolicy{Protect: m.Hashes(), SweepLCF: func(keep func(store.Hash) bool) (int, int64, error) {
		return runner.SweepLCF(storeDir, keep)
	}}
	rm, err := rungraph.Retain(policy, refs, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(rm.Monthly) != 2 || rm.LCF != 1 || rm.Blobs != 0 {
		t.Errorf("removed %+v; want two monthly files, one LCF entry, no blobs", rm)
	}
	for i, p := range ps {
		res := rungraph.ResultsFolder(p.ref.Dir)
		old := i < 2
		_, err := os.Stat(filepath.Join(res, "ebs__reserve.monthly.csv.gz"))
		if (err == nil) == old {
			t.Errorf("period %d: monthly file exists %v", i, err == nil)
		}
		key, removed, err := rungraph.MonthlyRemoved(res, "ebs/reserve")
		if err != nil || removed != old || (old && key != hashOf("reserve"+p.ref.Dir[len(p.ref.Dir)-10:])) {
			t.Errorf("period %d: marker %v %q %v", i, removed, key, err)
		}
		if old {
			if _, err := rungraph.OpenMonthly(res, "ebs/reserve"); !errors.Is(err, rungraph.ErrMonthlyRemoved) {
				t.Errorf("period %d: OpenMonthly = %v, want ErrMonthlyRemoved", i, err)
			}
		}
		if o, err := rungraph.ReadScalars(res, "ebs/reserve"); err != nil || o.Scalars[0].Value != float64(i)+0.5 {
			t.Errorf("period %d: scalars %+v, %v", i, o, err)
		}
		if sc, err := rungraph.ReadScenarios(res, "ebs/reserve"); err != nil || sc == nil {
			t.Errorf("period %d: scenarios %v, %v", i, sc, err)
		}
		// Period 0's LCF entry is removed (marker written); period 1's is
		// the projection's, so kept with no marker.
		_, lcfMarked, _ := rungraph.MonthlyRemoved(res, "ebs/base")
		_, statErr := os.Stat(entries[p.lcf])
		if gone := i == 0; lcfMarked != gone || (statErr != nil) != gone {
			t.Errorf("period %d: LCF marker %v, entry exists %v", i, lcfMarked, statErr == nil)
		}
	}
	if _, err := os.Stat(entries[other]); err != nil {
		t.Error("an LCF entry no period references was removed")
	}
	if !st.Has(blob) {
		t.Error("an input blob was removed")
	}

	// Run again: nothing more to remove, the markers stay.
	rm, err = rungraph.Retain(policy, refs, st)
	if err != nil || len(rm.Monthly) != 0 || rm.LCF != 0 || len(rm.Markers) != 0 {
		t.Errorf("second Retain removed %+v, %v", rm, err)
	}
	// A re-run of an old period's node rewrites its monthly detail and
	// drops the marker.
	res0 := rungraph.ResultsFolder(ps[0].ref.Dir)
	if err := rungraph.WriteOutput(res0, "ebs/reserve", &rungraph.NodeOutput{Monthly: rungraph.MonthlyRef{Write: func(w io.Writer) error { return nil }}}); err != nil {
		t.Fatal(err)
	}
	if _, removed, _ := rungraph.MonthlyRemoved(res0, "ebs/reserve"); removed {
		t.Error("the marker survived a re-run")
	}
}

func TestRetainPolicies(t *testing.T) {
	root := t.TempDir()
	ps := makePeriods(t, root)
	var refs []rungraph.PeriodRef
	for _, p := range ps {
		refs = append(refs, p.ref)
	}
	if rm, err := rungraph.Retain(rungraph.RetainPolicy{MonthlyFor: rungraph.MonthlyAll}, refs, nil); err != nil || len(rm.Monthly) != 0 {
		t.Errorf("MonthlyAll removed %+v, %v", rm, err)
	}
	var swept []store.Hash
	rm, err := rungraph.Retain(rungraph.RetainPolicy{MonthlyFor: rungraph.MonthlyNone, SweepLCF: func(keep func(store.Hash) bool) (int, int64, error) {
		for _, p := range ps {
			if !keep(p.lcf) {
				swept = append(swept, p.lcf)
			}
		}
		return len(swept), 0, nil
	}}, refs, nil)
	if err != nil || len(rm.Monthly) != 4 || len(swept) != 4 || rm.LCF != 4 {
		t.Errorf("MonthlyNone removed %+v (swept %d), %v", rm, len(swept), err)
	}
	if !slices.IsSorted(rm.Monthly) {
		t.Error("Removed.Monthly is not sorted")
	}
	if _, err := rungraph.Retain(rungraph.RetainPolicy{MonthlyFor: 9}, refs, nil); err == nil {
		t.Error("an unknown policy: no error")
	}
}
