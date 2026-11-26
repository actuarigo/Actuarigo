package period

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A period's block solve reads its segments' pool files from the snapshot
// with none passed by hand (VB01_12a): the model has financials: none, so
// its dry load records no statement asset file, and the model's
// InputFiles records each segment's (holdings and their layout, portfolio
// assumptions, strategy). The period runs both blocks' solves with
// nothing open or failed, and its inputs hold the holdings files.
func TestBlockSolveSnapshotsPool(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, setup := deficitModel(t)
	model.Files = nil // no hand-passed holdings role
	f := open(t, setup, model)
	p, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := os.ReadFile(filepath.Join(p.Dir, "inputs.csv"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"holdings.csv", "small.csv", "starter_bonds.yaml", "portfolio_assumptions.yaml", "starter_fixed.yaml"} {
		if !strings.Contains(string(inputs), want) {
			t.Errorf("inputs.csv has no %s:\n%s", want, inputs)
		}
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("open %v failed %v", res.Open, res.Failed)
	}
	for _, n := range []string{"deficit/bel/block=term_blk", "deficit/bel/block=wl_blk"} {
		if v := scalar(t, p.Dir, n); v <= 0 {
			t.Errorf("%s = %v", n, v)
		}
	}
}

// A market snapshot whose curve reads a CSV by relative path (curves[].file):
// the period snapshots every file the snapshot names
// (scenarios.Snapshot.Files, role named), so the run in work/ finds the
// CSV, and BEL equals the thin slice's with the same curve given inline.
func TestMarketCurveFileSnapshotted(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	run := func(fileCurve bool) float64 {
		t.Helper()
		model, setup, m := thinSlice(t)
		if fileCurve {
			write(t, filepath.Join(m, "reporting", "curves", "rf.csv"), "tenor,rate\n1y,0.03\n5y,0.035\n10y,0.04\n20y,0.045\n")
			marketPath := filepath.Join(m, "reporting", "market.yaml")
			write(t, marketPath, strings.Replace(readText(t, marketPath), "values: {1y: 0.03, 5y: 0.035, 10y: 0.04, 20y: 0.045}", "file: curves/rf.csv", 1))
		}
		f := open(t, setup, model)
		p, err := f.New(model, "2026-01-31", "")
		if err != nil {
			t.Fatal(err)
		}
		if fileCurve {
			inputs, err := os.ReadFile(filepath.Join(p.Dir, "inputs.csv"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(inputs), RoleNamed+",") || !strings.Contains(string(inputs), "rf.csv") {
				t.Errorf("inputs.csv does not snapshot the curve file:\n%s", inputs)
			}
		}
		res, err := p.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Open) != 1 || len(res.Failed) != 0 {
			t.Fatalf("file curve %v: open %v failed %v", fileCurve, res.Open, res.Failed)
		}
		const cause = "cost_of_capital: the BEL at valuation must be positive for capital run-off: risk margin not computed"
		const rmNode = "ebs/rm_entity/entity=company"
		rm := reportResult(t, res.Report, rmNode)
		if rm.NotComputed != cause || len(rm.Scalars) != 0 || rm.Path != nil {
			t.Fatalf("file curve %v: nonpositive EBS RM status changed: %+v", fileCurve, rm)
		}
		entries, err := p.RequirementEntries()
		if err != nil {
			t.Fatal(err)
		}
		openEntries := 0
		for _, entry := range entries {
			if entry.Category == "open" {
				openEntries++
				if entry.Basis != "run" || entry.Consequence != cause || entry.Text != res.Open[0] || !slices.Contains(entry.Nodes, rmNode) {
					t.Fatalf("file curve %v: unexpected typed requirement: %+v", fileCurve, entry)
				}
			}
		}
		if openEntries != 1 {
			t.Fatalf("file curve %v: wanted only the nonpositive RM requirement: %+v", fileCurve, entries)
		}
		bel := reportResult(t, res.Report, "ebs/bel/block=general")
		if bel.NotComputed != "" || len(bel.Scalars) != 1 || bel.Scalars[0].Value >= 0 {
			t.Fatalf("file curve %v: signed EBS BEL must remain computed and negative: %+v", fileCurve, bel)
		}
		value := scalar(t, p.Dir, "ebs/bel/block=general")
		if value != bel.Scalars[0].Value {
			t.Fatal("native BEL differs from the actual computed result")
		}
		return value
	}
	inline, file := run(false), run(true)
	if inline != file {
		t.Errorf("BEL on the curve file %v, inline %v", file, inline)
	}
}
