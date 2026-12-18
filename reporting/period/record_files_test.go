package period

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
)

// TestVerifyComparesRecordFiles: Verify compares the per-record files a
// close writes (ifrs17_groups.csv here) to the byte: a signed close whose
// file was changed and its folder re-sealed does not reproduce.
func TestVerifyComparesRecordFiles(t *testing.T) {
	model, _, _ := ifrs17Fixture(t, "payout")
	f, p, run := ifrs17Close(t, model)
	if len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("open %v failed %v", run.Open, run.Failed)
	}
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	if v, err := f.Verify(context.Background(), p.Date); err != nil {
		t.Fatalf("verify: %v (%+v)", err, v)
	}
	s, err := f.Get(p.Date)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Dir, compile.IFRS17GroupsFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(raw, []byte("\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := Hash(s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, SignedFile), []byte(h+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := f.Verify(context.Background(), p.Date)
	if err == nil || v == nil || !strings.Contains(strings.Join(v.Differ, " "), compile.IFRS17GroupsFile) {
		t.Fatalf("a changed %s verifies: %v (%+v)", compile.IFRS17GroupsFile, err, v)
	}
}
