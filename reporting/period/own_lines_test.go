package period

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// A valuation stands on its own (PF1d): it loads, prepares and snapshots
// the lines of the entities it values, and no other entity's line can stop
// it. On EB2a's two-entity fixture (testdata/reporting/ebs_two): entity A,
// company_b (valuation company_b_ebs: term and whole life), and
// entity B, reinsurer_a (valuation reinsurer_a_ebs: deal 7's SPIA and the FDA,
// which credits off its assets' earned rate).

const (
	ownA = "company_b_ebs"
	ownB = "reinsurer_a_ebs"
	// earnedRateRefusal is today's message for a line crediting off the
	// earned rate in a run given no asset file (not reworded here, D5).
	earnedRateRefusal = "a crediting earned_rate follows the portfolio's earned rate, so give a financials config (an asset portfolio or a NIER), not -financials none"
)

// ownLinesModel is the fixture with both valuations listed; with noAssets,
// A's valuation is given no financials (the model names none, its file
// none), so B's FDA cannot be prepared for it.
func ownLinesModel(t *testing.T, noAssets bool) (Model, string) {
	t.Helper()
	dir := ebsTwo(t)
	m := valuationsOf(t, dir, "projection.yaml", ownB+": reporting/re.yaml", ownA+": reporting/life.yaml")
	if noAssets {
		life := filepath.Join(dir, "reporting/life.yaml")
		raw := readText(t, life)
		if !strings.Contains(raw, "financials: ../financials.yaml\n") {
			t.Fatal("the fixture's life.yaml no longer gives financials")
		}
		write(t, life, strings.Replace(raw, "financials: ../financials.yaml\n", "", 1))
		m.Financials = ""
	}
	return m, dir
}

// snapshotFiles are a close's input files, relative to the model folder.
func snapshotFiles(t *testing.T, p *Period, dir string) []string {
	t.Helper()
	inputs, err := p.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, in := range inputs {
		rel, err := filepath.Rel(dir, in.File)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, filepath.ToSlash(rel))
	}
	return out
}

// Step 0's case, kept: A's valuation, given no asset file, is made, runs,
// closes and verifies although B's FDA credits off an earned rate; its
// balances equal those of A's close on the model with the asset file given.
func TestValuationStandsOnItsOwn(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	ctl, _ := ownLinesModel(t, false)
	want, _ := closeOf(t, folderOf(t, ctl, ownA), ctl, "2026-01-31", "", true)

	m, _ := ownLinesModel(t, true)
	f := folderOf(t, m, ownA)
	got, _ := closeOf(t, f, m, "2026-01-31", "", true)
	if a, b := readText(t, filepath.Join(got.Dir, BalancesFile)), readText(t, filepath.Join(want.Dir, BalancesFile)); a != b || a == "" {
		t.Errorf("A's balances with B's line unpreparable:\n%s\nwith the asset file given:\n%s", a, b)
	}
	v, err := f.Verify(context.Background(), "2026-01-31")
	if err != nil || len(v.Differ) > 0 {
		t.Errorf("verify: %+v %v", v, err)
	}
}

// A's snapshot holds A's lines' files and the model's shared files, and no
// file only B's lines read (A given no asset file: with one, A's statements
// read the model's asset pool, B's segment's holdings among them, as
// before).
func TestValuationSnapshotsOwnFiles(t *testing.T) {
	m, dir := ownLinesModel(t, true)
	p, err := folderOf(t, m, ownA).New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	files := snapshotFiles(t, p, dir)
	for _, own := range []string{"projection.yaml", "entities.yaml", "blocks.yaml", "segments.yaml", "reporting/life.yaml",
		"inforce/term.csv", "inforce/wl.csv", "inforce/layout.yaml", "term.yaml", "wl.yaml"} {
		if !slices.Contains(files, own) {
			t.Errorf("A's snapshot lacks %s: %v", own, files)
		}
	}
	for _, other := range []string{"inforce/spia.csv", "inforce/fda.csv", "inforce/spia.yaml", "inforce/fda.yaml", "spia.yaml", "fda.yaml",
		"deal_7.yaml", "reserves.yaml", "assets/holdings.csv"} {
		if slices.Contains(files, other) {
			t.Errorf("A's snapshot holds %s, which only B's lines read", other)
		}
	}
	// B's own snapshot holds them.
	pb, err := folderOf(t, m, ownB).New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	b := snapshotFiles(t, pb, dir)
	for _, own := range []string{"inforce/spia.csv", "inforce/fda.csv", "deal_7.yaml", "reserves.yaml", "assets/holdings.csv"} {
		if !slices.Contains(b, own) {
			t.Errorf("B's snapshot lacks %s", own)
		}
	}
	for _, other := range []string{"inforce/term.csv", "inforce/wl.csv", "term.yaml", "wl.yaml"} {
		if slices.Contains(b, other) {
			t.Errorf("B's snapshot holds %s, which only A's lines read", other)
		}
	}
}

// A valuation's own broken line still stops it, with today's message: B's,
// given no asset file, on its FDA; A's on its whole life's missing in-force
// file.
func TestValuationStopsOnItsOwnLine(t *testing.T) {
	m, dir := ownLinesModel(t, false)
	re := filepath.Join(dir, "reporting/re.yaml")
	write(t, re, strings.Replace(readText(t, re), "financials: ../financials.yaml\n", "", 1))
	mb := m
	mb.Financials = ""
	if _, err := folderOf(t, mb, ownB).New(mb, "2026-01-31", ""); err == nil || err.Error() != earnedRateRefusal {
		t.Errorf("B's valuation with no asset file: %v", err)
	}

	if err := os.Remove(filepath.Join(dir, "inforce/wl.csv")); err != nil {
		t.Fatal(err)
	}
	// Today's message: the snapshot cannot store the file.
	wl := filepath.Join(dir, "inforce/wl.csv")
	_, err := folderOf(t, m, ownA).New(m, "2026-01-31", "")
	if want := "snapshot of " + wl + ": the file " + wl + " cannot be found"; err == nil || err.Error() != want {
		t.Errorf("A's valuation with its own in-force file missing: %v, want %q", err, want)
	}
}

// A model of one entity, and a valuation of every entity, load every line:
// the snapshot holds every file a dry load of every line reads.
func TestOneEntitySnapshotsEveryLine(t *testing.T) {
	m, setup, dir := ebsFixture(t)
	set, err := projection.LoadSettings(m.Projection)
	if err != nil {
		t.Fatal(err)
	}
	if sel := OwnLines(set, setup); sel != nil {
		t.Fatalf("a one-entity model's valuation selects %+v", sel)
	}
	p, err := open(t, setup, m).New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	files := snapshotFiles(t, p, dir)
	full, err := runner.LoadModel(runner.Options{Projection: m.Projection, Reserves: "none", Nonforfeiture: "none", Financials: m.Financials})
	if err != nil {
		t.Fatal(err)
	}
	read, err := full.InputFiles()
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range read {
		rel, _ := filepath.Rel(dir, in.Path)
		if !slices.Contains(files, filepath.ToSlash(rel)) {
			t.Errorf("the snapshot lacks %s (%s)", rel, in.Role)
		}
	}
	if !slices.Contains(files, "inforce/spia.csv") || !slices.Contains(files, "inforce/term.csv") {
		t.Errorf("no SPIA in-force in %v", files)
	}
}
