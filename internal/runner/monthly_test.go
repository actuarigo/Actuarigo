package runner

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/projection"
)

// monthlyResult is a small company result with a total and two groups,
// every month's values distinct.
func monthlyResult(months int, seed float64) projection.RunResult {
	res := projection.RunResult{Groups: map[string]*projection.Aggregate{}}
	for gi, k := range []string{projection.TotalGroup, "fda", "spia"} {
		a := projection.NewAggregate(months)
		for t := range months {
			v := seed + float64(gi)*1000 + float64(t)/3
			a.InForce[t], a.Premiums[t], a.DeathBenefits[t], a.Expenses[t], a.Reserves[t] = v, v/7, v/11, v/13, v*17
			a.CededPremiums[t], a.AccountValue[t] = v/19, v*0.1
		}
		res.Groups[k] = a
	}
	return res
}

// A node's monthly block is exactly what writeAggregates writes to
// aggregate_cashflows.csv for the same aggregate; several members are
// those blocks in order.
func TestWriteMonthlyIsAggregateCashFlows(t *testing.T) {
	s := projection.Settings{ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), HorizonYears: 1}
	var files []string
	var members []MonthlyMember
	for i, name := range []string{"deal7", "deal8"} {
		res := monthlyResult(4, float64(i)+0.5)
		dir := t.TempDir()
		if err := writeAggregates(dir, res, 4, basisLookup(nil, &assumptions.Basis{}), s, func(string) basisLabels { return basisLabels{} }, nil); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(dir, "aggregate_cashflows.csv"))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, string(b))
		members = append(members, MonthlyMember{Name: name, Result: res, Months: 4, Settings: s})
	}
	var one bytes.Buffer
	if err := WriteMonthly(&one, members[:1]); err != nil {
		t.Fatal(err)
	}
	if one.String() != files[0] {
		t.Errorf("one member's block differs from aggregate_cashflows.csv:\n%s\nvs\n%s", one.String(), files[0])
	}
	var two bytes.Buffer
	if err := WriteMonthly(&two, members); err != nil {
		t.Fatal(err)
	}
	if two.String() != strings.Join(files, "") {
		t.Error("two members' blocks are not the two files in order")
	}
	if err := WriteMonthly(&two, []MonthlyMember{{Name: "empty"}}); err == nil {
		t.Error("a member with no total group: no error")
	}
}

// SweepLCF removes the entries keep rejects, with their key listings, and
// leaves the rest and the store's other folders alone.
func TestSweepLCF(t *testing.T) {
	dir := t.TempDir()
	keepH, dropH := store.Hash(strings.Repeat("ab", 32)), store.Hash(strings.Repeat("cd", 32))
	for _, h := range []store.Hash{keepH, dropH} {
		shard := filepath.Join(dir, "lcf", string(h[:2]))
		os.MkdirAll(shard, 0o755)
		os.WriteFile(filepath.Join(shard, string(h)+".gob.gz"), []byte("entry"), 0o644)
		os.WriteFile(filepath.Join(shard, string(h)+".key.txt"), []byte("key"), 0o644)
	}
	os.MkdirAll(filepath.Join(dir, "lcf", "files"), 0o755)
	os.WriteFile(filepath.Join(dir, "lcf", "files", "x"), []byte("hash"), 0o644)
	n, b, err := SweepLCF(dir, func(h store.Hash) bool { return h != dropH })
	if err != nil || n != 1 || b != 5 {
		t.Fatalf("SweepLCF = %d, %d, %v; want 1, 5, nil", n, b, err)
	}
	for path, want := range map[string]bool{
		"lcf/ab/" + string(keepH) + ".gob.gz": true, "lcf/ab/" + string(keepH) + ".key.txt": true,
		"lcf/cd/" + string(dropH) + ".gob.gz": false, "lcf/cd/" + string(dropH) + ".key.txt": false,
		"lcf/files/x": true,
	} {
		if _, err := os.Stat(filepath.Join(dir, path)); (err == nil) != want {
			t.Errorf("%s: exists %v, want %v", path, err == nil, want)
		}
	}
	if n, _, err := SweepLCF(t.TempDir(), func(store.Hash) bool { return false }); n != 0 || err != nil {
		t.Errorf("an empty store: %d, %v", n, err)
	}
}

func TestManifestHashes(t *testing.T) {
	m := &Manifest{Inputs: []ManifestInput{{Hash: "bb"}, {Hash: "aa"}, {Hash: "bb"}}, Results: []ManifestResult{{Key: "cc"}, {}}}
	if got := m.Hashes(); strings.Join([]string{string(got[0]), string(got[1]), string(got[2])}, ",") != "aa,bb,cc" || len(got) != 3 {
		t.Errorf("Hashes = %v", got)
	}
}
