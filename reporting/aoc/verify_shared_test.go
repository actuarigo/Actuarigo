package aoc

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// sharingMovements are the movements of the analysis of change whose prefix
// ("aoc/<basis>/<movement>/") starts one of ids.
func sharingMovements(ids []string) map[string]bool {
	out := map[string]bool{}
	for _, id := range ids {
		parts := strings.SplitN(id, "/", 4)
		if len(parts) == 4 && parts[0] == "aoc" {
			out[parts[2]] = true
		}
	}
	return out
}

// TestVerifySharedNodesSeveralWorkers: an IFRS 17 close whose movements
// share nodes (a group's opening balances read from the prior close, a
// group of reinsurance contracts held's among them) runs, signs and
// verifies on four workers, every time: which movement's expansion adds a
// shared node first varies from run to run, and its name does not. A value
// changed in a shared node's results file, the folder signed again over
// it, still fails. ACTUARIGO_VERIFY_REPEAT sets how many times the close
// is verified (3 by default; 20 for a longer check).
func TestVerifySharedNodesSeveralWorkers(t *testing.T) {
	repeat := 3
	if s := os.Getenv("ACTUARIGO_VERIFY_REPEAT"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			t.Fatalf("ACTUARIGO_VERIFY_REPEAT=%q: want a whole number of at least 1", s)
		}
		repeat = n
	}
	c := newCSMChainWith(t, false, 4, nil)
	c.closes(t, csmClose{date: csmD1}, csmClose{date: csmD2})
	p := c.ps[1]
	var shared, held string
	for _, n := range c.runs[1].Report.Nodes {
		if n.State != rungraph.Done || len(sharingMovements(append([]string{n.ID}, n.Aliases...))) < 2 {
			continue
		}
		if shared == "" && strings.Contains(n.ID, "/opening_csm/unit=") {
			shared = n.ID
		}
		if held == "" && strings.Contains(n.ID, "/unit=held/") {
			held = n.ID
		}
	}
	if shared == "" || held == "" {
		t.Fatalf("no group opening (%q) or held group's node (%q) shared by two movements: the test does not check what it means to", shared, held)
	}
	for k := range repeat {
		if v, err := c.f.Verify(context.Background(), p.Date); err != nil {
			t.Fatalf("verify %d of %d: %v (%+v)", k+1, repeat, err, v)
		}
	}
	// A shared node's value changed and the folder signed again over it:
	// the re-run's value differs, under the same name.
	dir := filepath.Join(p.Dir, period.ResultsFolder)
	o, err := rungraph.ReadScalars(dir, shared)
	if err != nil || len(o.Scalars) == 0 {
		t.Fatalf("%s: %+v %v", shared, o, err)
	}
	o.Scalars[0].Value += 1
	if err := rungraph.WriteOutput(dir, shared, o); err != nil {
		t.Fatal(err)
	}
	h, err := period.Hash(p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.Dir, period.SignedFile), []byte(h+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := c.f.Verify(context.Background(), p.Date)
	want := "node " + shared + ": " + rungraph.FileName(shared) + ".scalars.yaml"
	if err == nil || v == nil || len(v.Differ) != 1 || !strings.HasPrefix(v.Differ[0], want) {
		t.Errorf("verify of a changed shared value: %v (%+v), want one difference %s", err, v, want)
	}
}
