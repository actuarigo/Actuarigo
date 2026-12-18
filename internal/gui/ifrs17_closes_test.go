package gui

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// The IFRS 17 closes the pages under Results read (IP2b): the two-entity
// acceptance model (testdata/reporting/ifrs17_two_entities, laid over the
// IF fixture's assumptions, layouts and treaty as reporting/aoc lays it)
// run through the server: the December entity's March and June closes
// (the first signed off, the second issuing contracts in the period on
// the June in-force files) and the March entity's September close; and
// the mixed fixture (testdata/reporting/ifrs17) at its first close, whose
// coinsured term deal is measured as reinsurance held. Each is run once
// per test binary, in a folder under the test home (TestMain removes it).

// ifrs17TwoProjection is the two-entity model's file, as the acceptance
// test writes it (every projection file under testdata/ is read by the
// grouping-pairs test, so the fixture holds none).
const ifrs17TwoProjection = `# TEST FIXTURE (IP2b): the two-entity IFRS 17 model, written by the test over
# a copy of testdata/reporting/ifrs17_two_entities. Made up.
valuation_date: 2026-03-31
horizon_years: 15
time_step: monthly
scenarios: {interest: ../../interest_scenarios.yaml, run: 1}
cash_flow_timing: 0.5
valuations:
  - {name: dec_ifrs17, file: valuations/dec.yaml}
  - {name: mar_ifrs17, file: valuations/mar.yaml}
structure: {entities: entities.yaml, blocks: blocks.yaml}
lines_of_business:
  - {name: term, product: term, inforce: inforce/term.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/term.yaml}
  - {name: wl, product: whole_life, inforce: inforce/wl.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/wl.yaml}
  - {name: term_coins, product: term, inforce: inforce/term_coins.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/term.yaml,
     reinsurance: reinsurance/coins_50.yaml, reserve_method: pv_cash_flows}
  - {name: term_m, product: term, inforce: inforce/term_m.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/term.yaml}
  - {name: spia_m, product: spia, inforce: inforce/spia_m.csv, inforce_layout: inforce/spia_layout.yaml, assumptions: assumptions/spia.yaml}
  - {name: wl_out, product: whole_life, inforce: inforce/wl_out.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/wl.yaml}
`

// ifrs17Closes is the shared run: the server on the two-entity model,
// the model's folder, and the mixed fixture's server.
type ifrs17Closes struct {
	two      *Server
	twoDir   string
	mixed    *Server
	mixedDir string
}

var ifrs17ClosesRun struct {
	sync.Mutex
	r    *ifrs17Closes
	done bool
}

// ifrs17Root is a folder holding the repository's tables, regimes and
// interest scenarios, and the IFRS 17 fixture's testdata under it.
func ifrs17Root(t *testing.T, name string) string {
	t.Helper()
	root, err := os.MkdirTemp(os.Getenv("HOME"), name)
	if err != nil {
		t.Fatal(err)
	}
	repo, _ := filepath.Abs("../..")
	for _, dir := range []string{"regimes", "tables", "testdata/reporting/ifrs17"} {
		if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(filepath.Join(repo, dir))); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"interest_scenarios.yaml", "interest_scenarios.csv"} {
		copyTestFile(t, filepath.Join(repo, "testdata", f), filepath.Join(root, "testdata", f))
	}
	return root
}

// closesServer is a server opening the model projection (relative to root).
func closesServer(t *testing.T, root, projection string) *Server {
	t.Helper()
	run := filepath.Join(root, "run.yaml")
	if err := os.WriteFile(run, []byte("projection: "+projection+"\nnonforfeiture: none\nfinancials: none\nout: out\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := New(run, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.OpenRunFile(run)
	return s
}

// ifrs17CloseRun makes the close date of the valuation name through the
// page's New close… and runs it; sign signs it off.
func ifrs17CloseRun(t *testing.T, s *Server, name, date string, sign bool) {
	t.Helper()
	reportingOK(t, s, "POST", "/api/valuation/close?name="+name, map[string]any{"date": date})
	if end := runValuationOf(t, s, name); end.Error != "" {
		t.Fatalf("%s %s: %+v", name, date, end)
	}
	if sign {
		signVia(t, s, name, date, "A. Actuary")
	}
}

// ifrs17ClosesOf is the shared run, made on first use.
func ifrs17ClosesOf(t *testing.T) *ifrs17Closes {
	t.Helper()
	if testing.Short() {
		t.Skip("-short")
	}
	ifrs17ClosesRun.Lock()
	defer ifrs17ClosesRun.Unlock()
	if ifrs17ClosesRun.done {
		if ifrs17ClosesRun.r == nil {
			t.Fatal("the IFRS 17 closes failed in an earlier test")
		}
		return ifrs17ClosesRun.r
	}
	ifrs17ClosesRun.done = true
	repo, _ := filepath.Abs("../..")
	r := &ifrs17Closes{}

	// The two-entity model.
	root := ifrs17Root(t, "ip2b-two-")
	r.twoDir = filepath.Join(root, "testdata/reporting/ifrs17_two_entities")
	base := filepath.Join(root, "testdata/reporting/ifrs17")
	for _, rel := range []string{"assumptions/term.yaml", "assumptions/wl.yaml", "assumptions/spia.yaml", "inforce/life_layout.yaml", "inforce/spia_layout.yaml",
		"reinsurance/coins_50.yaml"} {
		copyTestFile(t, filepath.Join(base, rel), filepath.Join(r.twoDir, rel))
	}
	own := filepath.Join(repo, "testdata/reporting/ifrs17_two_entities")
	err := filepath.WalkDir(own, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(own, path)
		if rel != "README.md" && !strings.HasPrefix(filepath.ToSlash(rel), "expected/") {
			copyTestFile(t, path, filepath.Join(r.twoDir, rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.twoDir, "projection.yaml"), []byte(ifrs17TwoProjection), 0o644); err != nil {
		t.Fatal(err)
	}
	r.two = closesServer(t, root, "testdata/reporting/ifrs17_two_entities/projection.yaml")
	ifrs17CloseRun(t, r.two, "dec_ifrs17", "2026-03-31", true)
	for _, f := range []string{"term", "wl"} {
		copyTestFile(t, filepath.Join(r.twoDir, "inforce", "2026-06-30", f+".csv"), filepath.Join(r.twoDir, "inforce", f+".csv"))
	}
	ifrs17CloseRun(t, r.two, "dec_ifrs17", "2026-06-30", false)
	ifrs17CloseRun(t, r.two, "mar_ifrs17", "2026-09-30", false)

	// The mixed fixture at its first close.
	mroot := ifrs17Root(t, "ip2b-mixed-")
	r.mixedDir = filepath.Join(mroot, "testdata/reporting/ifrs17")
	r.mixed = closesServer(t, mroot, "testdata/reporting/ifrs17/projection.yaml")
	ifrs17CloseRun(t, r.mixed, "ifrs17", "2026-01-31", false)

	ifrs17ClosesRun.r = r
	return r
}

// copyTestFile copies the file from to the path to, making its folder.
func copyTestFile(t *testing.T, from, to string) {
	t.Helper()
	raw, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}
