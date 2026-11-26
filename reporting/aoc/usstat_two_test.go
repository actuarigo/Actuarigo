package aoc

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// US5 §4: entity a's second close of the two-entity acceptance fixture
// (testdata/reporting/us_stat_two_entities; reporting/period's
// TestUSStatTwoEntities) produces movements.csv on the canonical rows, and
// the residual check passes (a failed check is a requirement that blocks
// sign-off), and it opens with the basis's unvetted notice (P10), a #
// line its reader skips. On entity a's shortened valuation
// (a/shortened.yaml: a 3-year horizon, every election blank; at 60 years
// the ladder's rungs take the test past the suite's time limit). The
// second close takes the year's GOES files and NAIC
// tables. The test logs the rows the VM-20 reserve's movement lands on.
func TestUSStatTwoEntitiesMovements(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	link := func(from, to string) {
		if err := os.Symlink(from, to); err != nil {
			t.Fatal(err)
		}
	}
	link(filepath.Join(repo, "tables"), filepath.Join(root, "tables"))
	entries, err := os.ReadDir(filepath.Join(repo, "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "testdata", "reporting"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "reporting" {
			link(filepath.Join(repo, "testdata", e.Name()), filepath.Join(root, "testdata", e.Name()))
		}
	}
	for _, d := range []string{"ebs", "vm20"} {
		link(filepath.Join(repo, "testdata/reporting", d), filepath.Join(root, "testdata/reporting", d))
	}
	dir := filepath.Join(root, "testdata/reporting/us_stat_two_entities")
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(repo, "testdata/reporting/us_stat_two_entities"))); err != nil {
		t.Fatal(err)
	}
	edit := func(file string, pairs ...string) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		for i := 0; i < len(pairs); i += 2 {
			if !strings.Contains(text, pairs[i]) {
				t.Fatalf("%s has no %q", file, pairs[i])
			}
			text = strings.ReplaceAll(text, pairs[i], pairs[i+1])
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	edit("projection.yaml", "file: a/valuation.yaml}", "file: a/shortened.yaml}") // the fixture's shortened valuation
	proj := filepath.Join(dir, "projection.yaml")
	set, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "a_stat")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, proj, period.Options{Version: "test", Workers: 1, Ladder: Runner{}})
	if err != nil {
		t.Fatal(err)
	}
	model := period.Model{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none"}
	ctx := context.Background()
	first, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if res, err := first.Run(ctx); err != nil || len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("first close: %+v %v", res, err)
	}
	if err := first.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	edit("a/asset_rules.yaml", "naic/2026-01-31/", "naic/2027-01-31/")
	model.Files = map[string][]string{"market": {filepath.Join(dir, "market/2027-01-31.yaml")}}
	next, err := f.New(model, "2027-01-31", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	res, err := next.Run(ctx)
	if err != nil || len(res.Failed) != 0 {
		t.Fatalf("second close: %+v %v", res, err)
	}
	if len(res.Open) != 0 {
		req, _ := os.ReadFile(filepath.Join(next.Dir, "requirements.yaml"))
		t.Fatalf("second close open (a residual or coverage defect is one): %v\n%s", res.Open, req)
	}
	raw, err := os.ReadFile(filepath.Join(next.Dir, period.MovementsFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(raw), "# us_stat: "+yamlx.UnvettedNote+"\n") {
		t.Errorf("movements.csv does not open with the unvetted notice:\n%.300s", raw)
	}
	if mv, err := next.ReadMovements(period.ReadbackOptions{}); err != nil || mv == nil {
		t.Errorf("movements.csv does not read back: %v", err)
	}
	var body []string
	for _, ln := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(ln, "#") {
			body = append(body, ln)
		}
	}
	rows, err := csv.NewReader(strings.NewReader(strings.Join(body, "\n"))).ReadAll()
	if err != nil || len(rows) < 2 || !slices.Equal(rows[0], MovementsHeader) {
		t.Fatalf("movements.csv: %v\n%s", err, raw)
	}
	canonical := append(slices.Clone(Rows), "opening", "closing")
	landed := map[string]bool{}
	components := map[string]bool{}
	for _, r := range rows[1:] {
		row, component := r[5], r[4]
		components[component] = true
		if !slices.Contains(canonical, row) {
			t.Errorf("a movement on row %q, not a canonical row: %v", row, r)
		}
		if component == "vm20_reserve" && r[7] != "0" && r[7] != "0.00" && row != "opening" && row != "closing" {
			landed[row+" ("+r[6]+")"] = true
		}
	}
	var on []string
	for k := range landed {
		on = append(on, k)
	}
	slices.Sort(on)
	t.Logf("the VM-20 reserve's movement lands on: %s", strings.Join(on, "; "))
	if len(on) == 0 {
		t.Errorf("no movement of the VM-20 reserve:\n%s", raw)
	}
	// OT2a §4: the analysis closes (no residual defect left the close
	// open, above) with the new balances among its components.
	for _, c := range []string{"legacy_reserve", "legacy_reserve_pre", "legacy_credit", "reserve_pre", "reserve"} {
		if !components[c] {
			t.Errorf("movements.csv has no component %s", c)
		}
	}
	if err := next.Sign("A. Actuary"); err != nil {
		t.Errorf("the second close does not sign: %v", err)
	}
}
