package compile

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// solveModels are the frozen models closes solve blocks of; the shipped
// starter's own test is TestStarterSolvesOpenOnlyKeyedFiles (-tags starter).
var solveModels = []string{"../../testdata/reporting/ebs", "../../testdata/reporting/us_stat_two_entities", "../../testdata/reporting/us_stat_all_products", "../../testdata/reporting/vm20"}

// TestSolveOpensOnlyKeyedFiles is the "opened, not recorded" check for a
// close's solves (the runner's verifyInputs watches plain runs only). On each
// shipped model, loading a block's segment opens no file but those its
// solve's key holds (AssetInputFiles, behind AssetInputsKey), and compiling
// and running the blocks' solves opens no other but the lines' own
// (InputFiles, held by the lines' keys).
func TestSolveOpensOnlyKeyedFiles(t *testing.T) { solveOpensOnlyKeyed(t, solveModels) }

func solveOpensOnlyKeyed(t *testing.T, models []string) {
	t.Helper()
	solve := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: held
steps:
  - {id: holdings, kind: snapshot, source: holdings, per: block}
  - {id: bel, kind: run, per: block, assets: holdings, solve: {target: run_off}}
`))
	for _, dir := range models {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			dir, err := filepath.Abs(dir)
			if err != nil {
				t.Fatal(err)
			}
			proj := write(t, t.TempDir(), "projection.yaml", "extends: "+filepath.Join(dir, "projection.yaml")+"\nvaluation_date: 2025-12-31\nhorizon_years: 2\ntime_step: monthly\n")
			financials := filepath.Join(dir, "financials.yaml")
			if _, err := os.Stat(financials); err != nil {
				financials = "none"
			}
			m, err := runner.LoadModel(runner.Options{Projection: proj, Nonforfeiture: "none", Financials: financials, Workers: 1})
			if err != nil {
				t.Fatal(err)
			}
			var mu sync.Mutex
			var opened []string
			defer yamlx.SetOpenHook(func(path string) {
				if abs, err := filepath.Abs(path); err == nil {
					path = abs
				}
				mu.Lock()
				opened = append(opened, path)
				mu.Unlock()
			})()
			keyed := map[string]bool{}
			check := func(what string) {
				t.Helper()
				mu.Lock()
				defer mu.Unlock()
				slices.Sort(opened)
				for _, p := range slices.Compact(opened) {
					if !keyed[p] {
						t.Errorf("%s opened %s, which no key holds", what, p)
					}
				}
				opened = nil
			}
			add := func(files []runner.InputFile) {
				for _, f := range files {
					abs, err := filepath.Abs(f.Path)
					if err != nil {
						t.Fatal(err)
					}
					keyed[abs] = true
				}
			}
			segments := 0
			for _, b := range m.AssetStructure().Blocks {
				files, err := m.AssetInputFiles(b.Name, "")
				if err != nil {
					t.Fatalf("block %s: %v", b.Name, err)
				}
				add(files)
				if len(files) > 0 {
					segments++
				}
				check("loading block " + b.Name + "'s segment")
			}
			if segments == 0 {
				t.Fatal("no block has a segment")
			}
			lines, err := m.InputFiles()
			if err != nil {
				t.Fatal(err)
			}
			add(lines)
			g, _, err := Compile(reporting.Setup{}, []*plan.Plan{solve}, m, Inputs{})
			if err != nil {
				t.Fatal(err)
			}
			rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
			if err != nil {
				t.Fatal(err)
			}
			check("the solves")
			solved := 0
			for _, b := range m.AssetStructure().Blocks {
				if out, ok := rep.Output("held/bel/block=" + b.Name); ok && out.(*Result).NotComputed == "" {
					solved++
				}
			}
			if solved == 0 {
				t.Error("no block was solved: the check shows nothing")
			}
		})
	}
}
