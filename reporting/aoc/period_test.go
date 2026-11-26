package aoc

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// The analysis of change inside a period's run (VB01_11b): the periods
// opened with the ladder hook, as the CLI opens them.
func ladderFolder(t *testing.T, c *chain) *period.Folder {
	t.Helper()
	set, err := projection.LoadSettings(c.model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, c.model.Projection, period.Options{Version: "test", Workers: 1, Ladder: Runner{}})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// samePinned checks movements.csv against a pinned table: values to 1e-9
// relative, every other column exactly.
func samePinned(t *testing.T, gotB []byte, pinned string) {
	t.Helper()
	got, want := readCSV(t, gotB), readCSV(t, []byte(pinned))
	if len(got) != len(want) {
		t.Fatalf("%d rows, want %d:\n%s", len(got), len(want), gotB)
	}
	for i := range want {
		for j := range want[i] {
			if j == 7 && i > 0 {
				g, _ := yamlx.ParseFinite(got[i][j])
				w, _ := yamlx.ParseFinite(want[i][j])
				if math.Abs(g-w) > 1e-9*math.Max(1, math.Abs(w)) {
					t.Errorf("row %d value %s, want %s", i, got[i][j], want[i][j])
				}
			} else if got[i][j] != want[i][j] {
				t.Errorf("row %d column %s %q, want %q", i, want[0][j], got[i][j], want[i][j])
			}
		}
	}
}

// Run → Sign → Verify on VB01_8a's fixture: the period's run writes
// movements.csv (VB01_9a's pinned table, reconciling), the rungs' costs are
// in run_log.txt, the period signs with movements.csv in its hash, and
// Verify reproduces it (a Verify without the ladder does not).
func TestPeriodRunsTheLadder(t *testing.T) {
	c := newChain(t, blockPlan, "")
	f := ladderFolder(t, c)
	p, err := f.Get(c.current.Date)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("open %v failed %v", res.Open, res.Failed)
	}
	mv, err := os.ReadFile(filepath.Join(p.Dir, period.MovementsFile))
	if err != nil {
		t.Fatal(err)
	}
	samePinned(t, mv, movementsPinned)
	log, err := os.ReadFile(filepath.Join(p.Dir, period.RunLogFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"t: analysis of change, cost per rung:", "  non_economic: 1 line projections, 0 solves", "  new_business: 1 line projections"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("run_log.txt has no %q:\n%s", want, log)
		}
	}
	// The rungs are nodes of the period's one graph.
	rungNodes := 0
	for _, n := range res.Report.Nodes {
		if strings.HasPrefix(n.ID, "aoc/t/") {
			rungNodes++
		}
	}
	if rungNodes == 0 {
		t.Error("no rung node in the period's graph")
	}
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	signed, err := f.Get(c.current.Date)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(signed.Dir, period.MovementsFile)); err != nil || !bytes.Equal(b, mv) {
		t.Fatalf("signed movements.csv %v", err)
	}
	h, err := period.Hash(signed.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := signed.Signed(); s != h {
		t.Fatalf("SIGNED %s, hash %s", s, h)
	}
	v, err := f.Verify(context.Background(), c.current.Date)
	if err != nil {
		t.Fatalf("verify: %v (%+v)", err, v)
	}
	// Without the hook the re-run writes no table: Verify says so.
	_, err = openFolder(t, c).Verify(context.Background(), c.current.Date)
	if err == nil || !strings.Contains(err.Error(), period.MovementsFile) {
		t.Errorf("verify without the ladder: %v", err)
	}
	// movements.csv is in the signed hash: changed, the folder no longer
	// verifies.
	if err := os.WriteFile(filepath.Join(signed.Dir, period.MovementsFile), append(mv, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Verify(context.Background(), c.current.Date); err == nil || !strings.Contains(err.Error(), "has changed since sign-off") {
		t.Errorf("verify of an edited movements.csv: %v", err)
	}
}

// A broken rung (the test hook) is a requirement, and sign-off waits.
func TestPeriodLadderBrokenRung(t *testing.T) {
	c := newChain(t, blockPlan, "")
	levelHook = func(rung, node string, v float64) float64 {
		if rung == Closing && node == "t/pv/block=general" {
			return v + 0.01
		}
		return v
	}
	defer func() { levelHook = nil }()
	f := ladderFolder(t, c)
	p, err := f.Get(c.current.Date)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(res.Open, "\n"); !strings.Contains(got, "the analysis of change for pv, block general, does not reconcile with the period's own value") {
		t.Fatalf("open %q", got)
	}
	if err := p.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "sign-off waits") {
		t.Fatalf("sign: %v", err)
	}
}

// A bad aoc_order (or aoc_full_components) is a requirement naming the
// setting at Run, not an error.
func TestPeriodLadderBadSettings(t *testing.T) {
	for _, k := range []struct{ settings, want string }{
		{"settings:\n  aoc_order: [opening, expected, closing]\n", "aoc_order: missing model_setup"},
		{"settings:\n  aoc_order: opening\n", "aoc_order: a list of rung names"},
		{"settings:\n  aoc_full_components: maybe\n", "aoc_full_components: true or false"},
	} {
		c := newChain(t, blockPlan, "")
		// The setting goes in for the current period only (the prior is
		// signed already).
		raw, err := os.ReadFile(c.setup)
		if err != nil {
			t.Fatal(err)
		}
		write(t, c.setup, string(raw)+k.settings)
		f := ladderFolder(t, c)
		p, err := f.Get(c.current.Date)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Refresh(c.model.Files); err != nil {
			t.Fatal(err)
		}
		res, err := p.Run(context.Background())
		if err != nil {
			t.Fatalf("%s: run: %v (a bad setting is a requirement)", k.want, err)
		}
		if got := strings.Join(res.Open, "\n"); !strings.Contains(got, k.want) {
			t.Errorf("open %q, want %q", got, k.want)
		}
		if _, err := os.Stat(filepath.Join(p.Dir, period.MovementsFile)); err == nil {
			t.Errorf("%s: movements.csv written", k.want)
		}
	}
}

// A re-opened prior (VB01_11e): the period's run opens on the prior's last
// signed close, which keeps only its balances and groups, so the ladder,
// which reads the prior's signed folder, does not run: no movements.csv and
// a note in run_log.txt.
func TestPeriodLadderReopenedPrior(t *testing.T) {
	c := newChain(t, blockPlan, "")
	f := ladderFolder(t, c)
	if _, err := f.Reopen(c.prior.Date, "a correction"); err != nil {
		t.Fatal(err)
	}
	p, err := f.Get(c.current.Date)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p.Meta.PriorSigned == "" {
		t.Fatal("the run used no close: want the prior's last signed close")
	}
	if _, err := os.Stat(filepath.Join(p.Dir, period.MovementsFile)); !os.IsNotExist(err) {
		t.Errorf("movements.csv on a re-opened prior: %v", err)
	}
	log, err := os.ReadFile(filepath.Join(p.Dir, period.RunLogFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "analysis of change: none: the run used the prior period "+c.prior.Date) {
		t.Errorf("run_log.txt has no note on the missing ladder:\n%s", log)
	}
}
