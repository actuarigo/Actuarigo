package period

import (
	"context"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/scenarios"
)

func TestIULOptionPricingUnusedCloseIndexAndScopedRun(t *testing.T) {
	m, dir := allProducts(t)
	nameIULIndex(t, dir, true)
	val := filepath.Join(dir, "valuation.yaml")
	write(t, val, strings.Replace(readText(t, val), "at_close:\n", "at_close:\n  2025-12-31:\n    us_stat:\n      vm20:\n        option_pricing: {risk_free: 0.035, indices: {SP50O: {volatility: 0.18, dividend_yield: 0.01}}}\n", 1))
	folder, close, res := firstClose(t, m, "us_stat_all")
	const unused = `VM-20 option pricing is unused for indices absent from the current indexed universal life lines: "SP50O".`
	if n := strings.Count(strings.Join(informationLines(t, close), "\n"), unused); n != 1 {
		t.Errorf("unused pricing information appears %d times, want 1", n)
	}
	if len(res.Open) != 0 {
		t.Errorf("unused carried pricing opened requirements: %v", res.Open)
	}
	if err := close.Sign("A. Actuary"); err != nil {
		t.Fatalf("unused carried pricing prevents sign-off: %v", err)
	}
	signed, err := folder.Get(close.Date)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(signed.Dir, CloseResultsFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := folder.Verify(context.Background(), signed.Date); err == nil || !strings.Contains(err.Error(), "changed since sign-off") {
		t.Errorf("Verify after removing signed close results: %v", err)
	}

	basis := readText(t, filepath.Join(dir, "../../us_stat/fixture_iul_basis.yaml"))
	basis = strings.ReplaceAll(basis, "../../tables/", "../../../tables/")
	basis = strings.ReplaceAll(basis, "moodys_june30.csv", "../../us_stat/moodys_june30.csv")
	basis = strings.ReplaceAll(basis, "dividend_yield: 0.01}", "dividend_yield: 0.01, by_index: {SP50O: {volatility: 0.2}}}")
	write(t, filepath.Join(dir, "iul_basis.yaml"), basis)
	write(t, filepath.Join(dir, "iul_reserves.yaml"), "method: us_stat\nvaluation_basis: iul_basis.yaml\n")
	proj := readText(t, m.Projection)
	proj = strings.Replace(proj, "reserves: ../../us_stat/fixture_iul_reserves.yaml", "reserves: iul_reserves.yaml", 1)
	write(t, m.Projection, proj)
	o := runner.Options{Projection: m.Projection, Reserves: "none", Nonforfeiture: "none", Financials: "none"}
	const want = `unknown indexed universal life index "SP50O"`
	_, err = runner.LoadModel(o)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("the reserve basis should report the misspelled index, got %v", err)
	}
	write(t, filepath.Join(dir, "iul_basis.yaml"), strings.ReplaceAll(basis, "SP50O", "SP500"))
	proj = strings.Replace(proj, "  - name: term\n    product: term\n", "  - name: term\n    product: iul\n", 1)
	proj = strings.Replace(proj, "    assumptions: ../../us_stat/fixture_vm20_assumptions.yaml\n    reserves: ../us_stat_two_entities/legacy_reserves.yaml",
		"    assumptions: unavailable.yaml\n    reserves: iul_reserves.yaml", 1)
	write(t, m.Projection, proj)
	o.Lines = "iul"
	model, err := runner.LoadModel(o)
	if err != nil {
		t.Fatalf("selected IUL line was affected by the unselected line: %v", err)
	}
	if _, err := model.ProjectLine(context.Background(), runner.LineRun{Line: "iul"}); err != nil {
		t.Fatal(err)
	}
}

func nameIULIndex(t *testing.T, dir string, mapped bool) {
	t.Helper()
	proj := filepath.Join(dir, "projection.yaml")
	raw := readText(t, proj)
	raw = strings.Replace(raw, "run: 1}", "index: index.yaml, run: 1}", 1)
	raw = strings.Replace(raw, "assumptions: ../../us_stat/fixture_iul_assumptions.yaml", "assumptions: named_iul.yaml", 1)
	write(t, proj, raw)
	write(t, filepath.Join(dir, "index.yaml"), "file: {path: index.csv}\nscenario: {column: scenario}\ntime: {column: time}\nindices: [{index: SP500, column: SP500}]\n")
	write(t, filepath.Join(dir, "index.csv"), "scenario,time,SP500\n1,0,1\n1,12,1.06\n1,24,1.1236\n1,36,1.191016\n")
	// Keep the basis in the same relative folder as the model. Rewrite
	// only paths that are relative to the original assumptions file.
	basis := readText(t, filepath.Join(dir, "../../us_stat/fixture_iul_assumptions.yaml"))
	basis = strings.ReplaceAll(basis, "table: ../../tables/", "table: ../../../tables/")
	basis = strings.ReplaceAll(basis, "table: ../ul_", "table: ../../ul_")
	basis = strings.ReplaceAll(basis, "index: {fixed_growth: 0.06}", "index: SP500")
	write(t, filepath.Join(dir, "named_iul.yaml"), basis)
	if mapped {
		val := filepath.Join(dir, "valuation.yaml")
		write(t, val, strings.Replace(readText(t, val), "  vm20:\n", "  vm20:\n    index_funds: {SP500: Large Cap}\n", 1))
	}
}

// turnOffSET makes the modelled reserves exercise both scenario sets.
func turnOffSET(t *testing.T, dir string) {
	t.Helper()
	path := filepath.Join(dir, "valuation.yaml")
	write(t, path, strings.Replace(readText(t, path), "  vm20:\n", "  vm20:\n    elections: {run_set: false}\n", 1))
}

func removeStochasticFund(t *testing.T, dir string) {
	t.Helper()
	const basename = "goes_stochastic_20260131.csv"
	other := filepath.Join(dir, "../us_stat_two_entities")
	stoch := readText(t, filepath.Join(other, "goes/2026-01-31", basename))
	write(t, filepath.Join(dir, basename), strings.Replace(stoch, "Large Cap Price,Large Cap Income", "Other Cap Price,Other Cap Income", 1))
	market := readText(t, filepath.Join(other, "market/2026-01-31.yaml"))
	market = strings.ReplaceAll(market, "file: ../goes/", "file: ../us_stat_two_entities/goes/")
	market = strings.Replace(market, "../us_stat_two_entities/goes/2026-01-31/"+basename, basename, 1)
	write(t, filepath.Join(dir, "market.yaml"), market)
	path := filepath.Join(dir, "valuation.yaml")
	write(t, path, strings.Replace(readText(t, path), "../us_stat_two_entities/market/2026-01-31.yaml", "market.yaml", 1))
}

func TestVM20NamedIndexClose(t *testing.T) {
	control, _, _ := allProductsRun(t, turnOffSET)
	for _, tc := range []struct {
		name              string
		mapped, missingSR bool
	}{
		{name: "mapped", mapped: true},
		{name: "blank"},
		{name: "stochastic fund missing", mapped: true, missingSR: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configure := func(t *testing.T, dir string) {
				nameIULIndex(t, dir, tc.mapped)
				turnOffSET(t, dir)
				if tc.missingSR {
					removeStochasticFund(t, dir)
				}
			}
			var out allProductsClose
			var dir string
			if tc.missingSR {
				m, fixture := allProducts(t)
				dir = fixture
				configure(t, dir)
				_, p, res := firstClose(t, m, "us_stat_all")
				out = readAllProductsClose(t, p, res)
				const missing = "no scenario column is given for the index SP500"
				if !strings.Contains(strings.Join(res.Open, "\n"), missing) {
					t.Errorf("missing fund is absent from the open requirements: %v", res.Open)
				}
				if err := p.Sign("A. Actuary"); err == nil {
					t.Fatal("the close signed with a required scenario fund missing")
				}
				for _, id := range []string{"us_stat/vm20_reserve/block=iul", "us_stat/reserve/block=iul", "us_stat/reserve_pre/block=iul"} {
					r := nodeOut(t, p.Dir, id)
					if len(r.Scalars) != 0 || !strings.Contains(r.NotComputed, missing) {
						t.Errorf("%s: expected an unavailable reserve, got %+v", id, r)
					}
				}
				result, err := p.CloseResults()
				if err != nil {
					t.Fatal(err)
				}
				group := slices.IndexFunc(result.VM20Groups, func(g VM20GroupResult) bool { return g.Group == "iul/all_other" })
				if group < 0 {
					t.Fatalf("IUL group missing from close results: %+v", result.VM20Groups)
				}
				r := result.VM20Groups[group]
				if r.NetNPR == nil || *r.NetNPR <= 0 || r.MinimumReason.Reason == "" {
					t.Errorf("IUL close results should show the NPR and unavailable minimum: %+v", r)
				}
			} else {
				out, _, dir = allProductsRun(t, configure)
			}
			iul := 0
			for _, row := range out.rows {
				if row["line"] == "iul" {
					iul++
				}
			}
			for _, row := range control.rows {
				if row["line"] == "iul" {
					continue
				}
				if got := out.vm20[row["policy"]]; got != control.vm20[row["policy"]] {
					t.Errorf("%s reserve = %s, control %s", row["policy"], got, control.vm20[row["policy"]])
				}
			}
			complete := tc.mapped && !tc.missingSR
			if (iul > 0) != complete {
				t.Fatalf("IUL rows = %d, want complete reserve = %v. Information: %v", iul, complete, out.info)
			}
			said := strings.Count(strings.Join(out.info, "\n"), "no scenario column is given for the index SP500")
			if complete && said != 0 || !complete && said != 1 {
				t.Errorf("index notices = %d, complete = %v. Information: %v", said, complete, out.info)
			}
			if complete {
				assertVM20StochasticPair(t, out, filepath.Join(dir, "../us_stat_two_entities/goes/2026-01-31/goes_stochastic_20260131.csv"))
			}
			if tc.mapped {
				for _, step := range []string{"dr_max", "sr_max"} {
					r, err := readNode(out.p.Dir, "us_stat/vm20."+step+"/unit=iul/all_other")
					want := step == "dr_max" || !tc.missingSR
					if err != nil || (len(r.Scalars) > 0 && r.NotComputed == "") != want {
						t.Errorf("IUL %s result: %+v, %v (want amount = %v)", step, r, err, want)
					}
				}
			}
		})
	}
}

// Read back the actual paired files stored by the close's scenario node.
func assertVM20StochasticPair(t *testing.T, close allProductsClose, published string) {
	t.Helper()
	const node = "us_stat/scenarios=market.vm20_stochastic"
	output, _ := close.res.Report.Output(node)
	r, ok := output.(*compile.Result)
	if !ok || len(r.Files) != 4 {
		t.Fatalf("%s did not retain its paired files: %+v", node, output)
	}
	dir := t.TempDir()
	base := filepath.Join(dir, "market_vm20_stochastic")
	for i, ext := range []string{".yaml", ".csv", ".index.yaml", ".index.csv"} {
		f, err := close.p.f.st.Open(r.Files[i])
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		write(t, base+ext, string(raw))
	}
	index, err := scenarios.LoadIndexLevels(base + ".index.yaml")
	if err != nil {
		t.Fatal(err)
	}
	rates, err := scenarios.LoadInterestRates(base + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(published)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	csv := yamlx.NewCSVReader(f)
	head, err := csv.Read()
	if err != nil {
		t.Fatal(err)
	}
	indexCol, rateCol := slices.Index(head, "Large Cap Price"), slices.Index(head, "US Treasury 1 Month Yield - Coupon")
	if indexCol < 0 || rateCol < 0 {
		t.Fatal("missing control columns in the published fixture")
	}
	row := func(scenario string) []string {
		t.Helper()
		for {
			cells, err := csv.Read()
			if err != nil {
				t.Fatal(err)
			}
			if cells[0] == scenario && cells[1] == "1" {
				return cells
			}
		}
	}
	for k, n := range []string{"1", "2"} {
		cells := row(n)
		price, err := yamlx.ParseFinite(cells[indexCol])
		if err != nil {
			t.Fatal(err)
		}
		rate, err := yamlx.ParseFinite(cells[rateCol])
		if err != nil {
			t.Fatal(err)
		}
		gotIndex, gotRate := index.Scenarios[k].Levels[1][0], rates.Scenarios[k].Rates[1][0]
		if math.Abs(gotIndex-1-price) > 1e-10 || math.Abs(gotRate-rate) > 1e-10 {
			t.Errorf("published scenario %s: index level %.10g and rate %.10g; want %.10g and %.10g", n, gotIndex, gotRate, 1+price, rate)
		}
	}
}
