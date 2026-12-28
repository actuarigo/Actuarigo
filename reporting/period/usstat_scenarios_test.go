package period

import (
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// statClose is a US statutory first close's results: its signed balances
// by block and name, its entity's reserve after and before reinsurance,
// each block's legacy reserve and reinsurance credit by line, the VM-20 rows
// of the allocation (none without VM-20 business), its projected lines'
// result digests, and how many line projections it ran.
type statClose struct {
	balances map[string]float64
	lines    map[string]float64
	rows     []map[string]string
	digests  map[string][]string
	runs     int
}

// oneScenario is a fixture's scenarios: block of one scenario. The index set a
// model may name beside the interest file is dropped: no valuation reads it.
var oneScenario = regexp.MustCompile(`(?m)^(scenarios: \{interest: )[^,]+,.* run: 1\}$`)

// closeRunning is valuation name's first close, signed, with the
// projection running the scenarios run lists, of nine that all differ:
// scenario 1 is the fixture's own curve, each later one a parallel shift of
// it.
func closeRunning(t *testing.T, m Model, dir, name, entity, run string) statClose {
	t.Helper()
	path := filepath.Join(dir, "projection.yaml")
	raw := readText(t, path)
	if n := len(oneScenario.FindAllString(raw, -1)); n != 1 {
		t.Fatalf("%s: %d scenarios: blocks of one scenario, want 1", path, n)
	}
	write(t, path, oneScenario.ReplaceAllString(raw, "${1}nine_scenarios.yaml, run: "+run+"}"))
	layout := readText(t, filepath.Join(dir, "../ebs/assets/interest_scenarios.yaml"))
	write(t, filepath.Join(dir, "nine_scenarios.yaml"), strings.Replace(layout, "path: interest_scenarios.csv", "path: nine_scenarios.csv", 1))
	lines := strings.Split(strings.TrimSpace(readText(t, filepath.Join(dir, "../ebs/assets/interest_scenarios.csv"))), "\n")
	csv := lines[0] + "\n"
	for sc := 1; sc <= 9; sc++ {
		for _, ln := range lines[1:] {
			f := strings.Split(ln, ",")
			f[0] = strconv.Itoa(sc)
			for i := 2; i < len(f); i++ {
				f[i] = strconv.FormatFloat(number(t, f[i])+0.002*float64(sc-1), 'f', -1, 64)
			}
			csv += strings.Join(f, ",") + "\n"
		}
	}
	write(t, filepath.Join(dir, "nine_scenarios.csv"), csv)

	f, p, res := firstClose(t, m, name)
	if len(res.Open) > 0 {
		t.Fatalf("open: %v", res.Open)
	}
	out := statClose{balances: map[string]float64{}, lines: map[string]float64{}, digests: lineDigests(t, p)}
	if _, err := os.Stat(filepath.Join(p.Dir, "vm20_reserves.csv")); err == nil {
		out.rows = vm20Rows(t, p)
	}
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatalf("sign-off waits: %v", err)
	}
	p, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := ReadBalances(filepath.Join(p.Dir, BalancesFile))
	if err != nil {
		t.Fatal(err)
	}
	out.lines["reserve_entity"] = value(t, p.Dir, "us_stat/reserve_entity/entity="+entity)
	out.lines["reserve_pre_entity"] = value(t, p.Dir, "us_stat/reserve_pre_entity/entity="+entity)
	nodes, err := p.ReadNodes(ReadbackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nodes {
		if strings.HasPrefix(n.ID, "lcf/") {
			out.runs++
		}
	}
	for _, r := range rows {
		out.balances[r.Block+"/"+r.Name] = r.Value
		if r.Name != "legacy_reserve" {
			continue
		}
		for _, step := range []string{"legacy.reserve_pre", "legacy.credit", "legacy.reserve"} {
			for line, v := range lineReserves(t, p.Dir, "us_stat/"+step+"/block="+r.Block) {
				out.lines[line+"/"+step] = v
			}
		}
	}
	return out
}

// TestUSStatReservesWhateverScenariosRun (ACT-275): a US statutory close's
// formula reserves are deterministic, so the list of scenarios the
// projection runs (scenarios.run) changes nothing in it: every balance,
// each line's legacy reserve and reinsurance credit, and the VM-20
// allocation, each policy listed once, are those of the close on scenario
// 1 alone.
func TestUSStatReservesWhateverScenariosRun(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, fx := range []struct {
		valuation, entity string
		model             func(t *testing.T) (Model, string)
		runs              []string
	}{
		{"us_stat_all", "co", allProducts, []string{"2", "1-2", "1-9"}},
		{"a_stat", "a", func(t *testing.T) (Model, string) {
			m, dir := twoEntities(t)
			shortened(t, dir)
			return m, dir
		}, []string{"2", "1-2", "1-9"}},
	} {
		t.Run(fx.valuation, func(t *testing.T) {
			on := func(run string) statClose {
				m, dir := fx.model(t)
				return closeRunning(t, m, dir, fx.valuation, fx.entity, run)
			}
			want := on("1")
			reserve, credit := 0.0, 0.0
			for k, v := range want.balances {
				switch k[strings.LastIndex(k, "/")+1:] {
				case "legacy_reserve", "vm20_reserve":
					reserve += v
				case "legacy_credit":
					credit += v
				}
			}
			if !(reserve > 0 && credit > 0) || len(want.lines) == 0 {
				t.Fatalf("the close on scenario 1 has reserve %v, legacy credit %v and %d line values: it tests nothing", reserve, credit, len(want.lines))
			}
			for _, run := range fx.runs {
				got := on(run)
				sameValues(t, "run: "+run+": balance", got.balances, want.balances)
				sameValues(t, "run: "+run+": line", got.lines, want.lines)
				if got.runs != want.runs || want.runs == 0 {
					t.Errorf("run: %s: %d line projections, on scenario 1 %d: a formula reserve is projected once", run, got.runs, want.runs)
				}
				seen := map[string]int{}
				for _, r := range got.rows {
					seen[r["line"]+"/"+r["policy"]]++
				}
				for policy, n := range seen {
					if n != 1 {
						t.Errorf("run: %s: policy %s is listed %d times in the allocation", run, policy, n)
					}
				}
				if !slices.EqualFunc(got.rows, want.rows, maps.Equal) {
					t.Errorf("run: %s: the allocation's rows %v, on scenario 1 %v", run, got.rows, want.rows)
				}
			}
		})
	}
}

// nineIndexPaths writes nine_index.yaml in dir: nine index paths that all
// differ, SP500 growing 12% a year on the first and 3 points less on each
// later one (so falling on the last), NDX a point more than it.
func nineIndexPaths(t *testing.T, dir string) {
	t.Helper()
	write(t, filepath.Join(dir, "nine_index.yaml"), "file: {path: nine_index.csv}\nscenario: {column: scenario}\ntime: {column: month}\n"+
		"indices: [{index: SP500, column: SP500}, {index: NDX, column: NDX}]\n")
	csv := "scenario,month,SP500,NDX\n"
	for sc := 1; sc <= 9; sc++ {
		g := 0.12 - 0.03*float64(sc-1)
		for y := 0; y <= 15; y++ {
			csv += strconv.Itoa(sc) + "," + strconv.Itoa(12*y)
			for _, growth := range []float64{g, g + 0.01} {
				csv += "," + strconv.FormatFloat(1000*math.Pow(1+growth, float64(y)), 'f', 6, 64)
			}
			csv += "\n"
		}
	}
	write(t, filepath.Join(dir, "nine_index.csv"), csv)
}

// TestUSStatFormulaReservesWhateverIndexScenarios (ACT-275): a US
// statutory formula reserve of an indexed product credits guaranteed or
// prescribed values, never the index scenarios: an indexed annuity's and an
// indexed universal life's legacy reserves, and an indexed universal life's
// VM-20 net premium reserve, are the same with the valuation's index
// scenario set blank (flat) and naming nine differing paths, whichever of
// them the projection runs. Each line's strategies credit from a named
// index, and its projections do move with the set.
func TestUSStatFormulaReservesWhateverIndexScenarios(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, fx := range []struct {
		valuation string
		model     func(t *testing.T) (Model, string)
		choose    func(t *testing.T, dir string)
		indexed   []string // lines crediting from a named index
		legacy    []string // those with a legacy reserve
		vm20      []string // their policies with a net premium reserve
	}{
		{"us_stat", func(t *testing.T) (Model, string) {
			dir := indexFixture(t)
			return Model{Projection: filepath.Join(dir, "projection.yaml"), Nonforfeiture: "none", Financials: "none"}, dir
		}, func(t *testing.T, dir string) { chooseIndex(t, dir, "us_stat", "nine_index.yaml") }, []string{"fia", "iul"}, []string{"fia", "iul"}, nil},
		{"us_stat_all", func(t *testing.T) (Model, string) {
			m, dir := allProducts(t)
			uf4Markets(t, dir)
			addRefused(t, dir, "iul_named")
			return m, dir
		}, func(t *testing.T, dir string) {
			path := filepath.Join(dir, "valuation.yaml")
			raw := readText(t, path)
			const at = "at_close:\n  2026-01-31:\n"
			if strings.Count(raw, at) != 1 {
				t.Fatalf("%s: no at_close block of 2026-01-31", path)
			}
			write(t, path, strings.Replace(raw, at, at+"    index_scenarios: nine_index.yaml\n", 1))
		}, []string{"iul_named"}, nil, []string{"UF4_IUL_NAMED"}},
	} {
		t.Run(fx.valuation, func(t *testing.T) {
			on := func(named bool, run string) statClose {
				m, dir := fx.model(t)
				if named {
					nineIndexPaths(t, dir)
					fx.choose(t, dir)
				}
				return closeRunning(t, m, dir, fx.valuation, "co", run)
			}
			want := on(false, "1")
			for _, line := range fx.legacy {
				if want.lines[line+"/legacy.reserve_pre"] <= 0 {
					t.Fatalf("line %s has no legacy reserve: the test shows nothing of it: %v", line, want.lines)
				}
			}
			for _, policy := range fx.vm20 {
				if !slices.ContainsFunc(want.rows, func(r map[string]string) bool {
					return r["policy"] == policy && number(t, r["npr_pre_reinsurance"]) > 0
				}) {
					t.Fatalf("policy %s has no net premium reserve: the test shows nothing of it: %v", policy, want.rows)
				}
			}
			for _, run := range []string{"1", "2", "1-9"} {
				got := on(true, run)
				sameValues(t, "nine index paths, run: "+run+": balance", got.balances, want.balances)
				sameValues(t, "nine index paths, run: "+run+": line", got.lines, want.lines)
				if !slices.EqualFunc(got.rows, want.rows, maps.Equal) {
					t.Errorf("nine index paths, run: %s: the allocation's rows %v, on a flat index %v", run, got.rows, want.rows)
				}
				for _, line := range fx.indexed {
					if len(got.digests[line]) == 0 || slices.Equal(got.digests[line], want.digests[line]) {
						t.Errorf("nine index paths, run: %s: line %s projects as on a flat index, so the index paths are not read", run, line)
					}
				}
			}
		})
	}
}

// sameValues reports each value of got that is not want's, exactly.
func sameValues(t *testing.T, what string, got, want map[string]float64) {
	t.Helper()
	for _, k := range slices.Sorted(maps.Keys(want)) {
		if v, ok := got[k]; !ok || v != want[k] {
			t.Errorf("%s %s: %v, on scenario 1 %v", what, k, v, want[k])
		}
	}
	if len(got) != len(want) {
		t.Errorf("%s: %d values, on scenario 1 %d", what, len(got), len(want))
	}
}
