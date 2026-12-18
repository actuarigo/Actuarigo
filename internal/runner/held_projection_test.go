package runner

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/projection"
)

func heldFixtureOptions(t *testing.T) Options {
	t.Helper()
	dir, err := filepath.Abs("../../testdata/reporting/ebs")
	if err != nil {
		t.Fatal(err)
	}
	return Options{Projection: filepath.Join(dir, "projection.yaml"), Financials: filepath.Join(dir, "financials.yaml"), Nonforfeiture: "none", Workers: 1, Log: io.Discard}
}

// A standard-only caller needs the full actual account, even when an SBA
// filter would exclude uncategorized and ineligible assets.
func TestHeldAssetsReadsActualStandaloneAccount(t *testing.T) {
	m, err := LoadModel(heldFixtureOptions(t))
	if err != nil {
		t.Fatal(err)
	}
	m.sh.settings.Structure.Segments[0].OpeningCash = 1234
	held, err := m.HeldAssets("deal_7", nil)
	if err != nil {
		t.Fatal(err)
	}
	if held != 240_001_234 {
		t.Fatalf("actual account %g, want all 240,000,000 holdings plus 1234 cash", held)
	}
	eligible := &assets.HoldingsFilter{Field: "sba_category", Keep: []string{"acceptable", "approval"}}
	selected, err := m.FilteredHoldings("deal_7", eligible)
	if err != nil || selected.ExcludedMarketValue != 40_000_000 {
		t.Fatalf("selection %+v: %v", selected, err)
	}
	// An SBA block's account is the solve's starting position: the eligible
	// holdings plus the standalone cash.
	if held, err := m.HeldAssets("deal_7", eligible); err != nil || held != 200_001_234 {
		t.Fatalf("eligible account %g (%v), want 200,000,000 eligible holdings plus 1234 cash", held, err)
	}
	if _, err := m.HeldAssets("missing", nil); err == nil {
		t.Fatal("unknown account silently valued at zero")
	}
	if _, err := m.HeldAssets("general", nil); err == nil {
		t.Fatal("missing segment silently valued at zero")
	}
}

// Roll's callback uses the same real seriatim projection as production. A
// coupled FDA requires multiple passes, while the SPIA/term/WL totals and info
// survive from pass one. This guards the shared company cache, not an SBA solve.
func TestCompanyProjectionCachesUncoupledRoll(t *testing.T) {
	o := heldFixtureOptions(t)
	sh, lines, err := load(o, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	prepared := map[string]*preparedLine{}
	for _, line := range lines {
		pl, err := prepareLine(line, sh)
		if err != nil {
			t.Fatal(err)
		}
		prepared[line.Name] = pl
	}
	out := &scenarioResults{periodStarts: prepared[lines[0].Name].engine.PeriodStarts(), info: map[int]map[string]*lineInfo{}}
	counts := map[string]int{}
	info := map[string]*lineInfo{}
	root := t.TempDir()
	_, _, err = sh.buildCompany(0, lines, out, nil, func(line projection.Line, ep *earnedPass) (*lineResult, bool, error) {
		if ep.writing {
			return ep.results[line.Name], true, nil
		}
		pl := prepared[line.Name]
		if _, err := ep.apply(line.Name, pl); err != nil {
			return nil, false, err
		}
		counts[line.Name]++
		_, total, err := rolledInforce(pl, sh, 3, root, new(rolledHeld))
		if err != nil {
			return nil, false, err
		}
		li := new(lineInfo)
		if info[line.Name] == nil {
			info[line.Name] = li
		}
		return &lineResult{res: projection.RunResult{Groups: map[string]*projection.Aggregate{projection.TotalGroup: total}}, info: li}, true, nil
	}, sh.finCfg, nil, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if counts["fda"] < 2 {
		t.Fatalf("coupled FDA projected %d times, want multiple earned passes", counts["fda"])
	}
	for _, name := range []string{"spia", "term", "wl"} {
		if counts[name] != 1 {
			t.Errorf("uncoupled %s projected %d times", name, counts[name])
		}
		if out.info[0][name] != info[name] {
			t.Errorf("uncoupled %s lost first-pass info", name)
		}
	}
}

func TestReportingStructureKeyKeepsProjectionTopology(t *testing.T) {
	st := &projection.Structure{Declared: true, Files: []string{"old/segments.yaml"}, Blocks: []projection.Block{{Name: "b", Entity: "e", Segment: "s", Lines: []string{"l"}, LinesFrom: "from old/deal.yaml"}}, Segments: []projection.Segment{{Name: "s", Entity: "e", Portfolios: []string{"p"}, OpeningCash: 1, Where: map[string]string{"segment": "trust"}}}}
	key := func() string {
		t.Helper()
		k, err := reportingStructureKey(st)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	before := key()
	st.Segments[0].OpeningCash = 500
	st.Files[0] = "new/segments.yaml"
	st.Blocks[0].LinesFrom = "from new/deal.yaml"
	if key() != before {
		t.Fatal("asset-only cash or relocation invalidated liability topology")
	}
	for _, change := range []func(){func() { st.Blocks[0].Name = "other" }, func() { st.Blocks[0].Segment = "other" }, func() { st.Segments[0].Where["segment"] = "other" }, func() { st.Segments[0].Portfolios[0] = "other" }} {
		prior := key()
		change()
		if key() == prior {
			t.Fatal("changed projection topology reused the old key")
		}
	}
}

// Both key policies read the same raw files. Reporting opts in to projection
// dependencies; ordinary CLI models retain the historical raw-file key scope.
func TestReportingProjectionKeysScopeCashOnly(t *testing.T) {
	root := copyTree(t)
	dir := filepath.Join(root, "testdata", "reporting", "ebs")
	o := heldFixtureOptions(t)
	o.Projection, o.Financials = filepath.Join(dir, "projection.yaml"), filepath.Join(dir, "financials.yaml")
	keys := func(reporting bool) map[string]string {
		t.Helper()
		o.ReportingProjectionKeys = reporting
		m, err := LoadModel(o)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, name := range []string{"spia", "term", "wl"} {
			k, text, err := m.LineKey(LineRun{Line: name, Scenario: 1})
			if err != nil || k == "" {
				t.Fatalf("%s key: %s %v", name, text, err)
			}
			out[name] = string(k)
		}
		return out
	}
	raw, scoped := keys(false), keys(true)
	path := filepath.Join(dir, "segments.yaml")
	body := readFile(t, path)
	if err := os.WriteFile(path, []byte(strings.Replace(body, "portfolios: [fw_7]", "portfolios: [fw_7], opening_cash: 1234", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	rawCash, scopedCash := keys(false), keys(true)
	for name, key := range scoped {
		if scopedCash[name] != key {
			t.Errorf("reporting %s key changed for asset-only cash", name)
		}
		if rawCash[name] == raw[name] {
			t.Errorf("ordinary %s raw-file key policy changed", name)
		}
	}
	path = filepath.Join(dir, "blocks.yaml")
	if err := os.WriteFile(path, []byte(strings.Replace(readFile(t, path), "name: general", "name: changed_general", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	changed := keys(true)
	if changed["term"] == scopedCash["term"] {
		t.Fatal("changed block assignment reused reporting key")
	}
}

// Final cash validation belongs to the shared company path: no-reader runs
// report free borrowing, while earned readers reject it after settlement.
func TestCompanyProjectionChecksFinalPoolCash(t *testing.T) {
	for _, reads := range []bool{false, true} {
		t.Run(fmt.Sprint(reads), func(t *testing.T) {
			o := heldFixtureOptions(t)
			sh, lines, err := load(o, newRunInputs())
			if err != nil {
				t.Fatal(err)
			}
			var line projection.Line
			for _, l := range lines {
				if l.Name == "fda" {
					line = l
				}
			}
			pl, err := prepareLine(line, sh)
			if err != nil {
				t.Fatal(err)
			}
			sh.segments = nil
			fin := *sh.finCfg
			pool := *fin.Assets
			pool.Strategy, pool.Cash.BorrowingRate = assets.StrategySpec{}, nil
			fin.Assets = &pool
			for i := range pool.Bonds {
				fin.InitialSurplus += pool.Bonds[i].BookValue + pool.Bonds[i].AccruedInterest()
			}
			sh.finCfg = &fin // fund the opening holdings; the deficit begins after month one
			out := &scenarioResults{periodStarts: pl.engine.PeriodStarts(), info: map[int]map[string]*lineInfo{}}
			var log bytes.Buffer
			_, _, err = sh.buildCompany(0, []projection.Line{line}, out, nil, func(_ projection.Line, ep *earnedPass) (*lineResult, bool, error) {
				if ep.writing {
					return ep.results[line.Name], true, nil
				}
				if reads {
					if _, err := ep.apply(line.Name, pl); err != nil {
						return nil, false, err
					}
				}
				total := projection.NewAggregate(sh.settings.RunConfig().HorizonMonths)
				total.DeathBenefits[0] = 1e9
				return &lineResult{res: projection.RunResult{Groups: map[string]*projection.Aggregate{projection.TotalGroup: total}}}, true, nil
			}, &fin, nil, &log)
			if reads {
				if err == nil || !strings.Contains(err.Error(), "cash is negative") {
					t.Fatalf("earned reader: %v", err)
				}
			} else if err != nil || !strings.Contains(log.String(), "cash is negative") {
				t.Fatalf("no-reader warning: %v %s", err, log.String())
			}
		})
	}
}

func TestHeldAssetsIncludesActualAccruedInterest(t *testing.T) {
	m, err := LoadModel(heldFixtureOptions(t))
	if err != nil {
		t.Fatal(err)
	}
	p := &m.sh.settings.Portfolios[0]
	raw, err := os.ReadFile(p.Classes[0].File)
	if err != nil {
		t.Fatal(err)
	}
	layout, err := os.ReadFile(p.Classes[0].Layout)
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
	rows[0] += ",accrued_interest"
	for i := 1; i < len(rows); i++ {
		rows[i] += ",123.45"
	}
	dir := t.TempDir()
	holdings := filepath.Join(dir, "holdings.csv")
	lay := filepath.Join(dir, "layout.yaml")
	if err := os.WriteFile(holdings, []byte(strings.Join(rows, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lay, append(layout, []byte("  accrued_interest: {column: accrued_interest}\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	p.Classes[0].File, p.Classes[0].Layout = holdings, lay
	m.sh.settings.Structure.Segments[0].OpeningCash = 1234
	got, err := m.HeldAssets("deal_7", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := 240_001_234 + float64(len(rows)-1)*123.45
	if math.Abs(got-want) > 1e-12*want {
		t.Fatalf("dirty actual account %.12g, want %.12g", got, want)
	}
}

func TestSegmentHoldingsSelectionUsesEngineExternalRefusal(t *testing.T) {
	// The trading model's portfolio with external assets (TD1c).
	sh, _, err := load(Options{Projection: writeAssetProjection(t, "trading"), Financials: "../../testdata/financials_assets_external.yaml",
		Portfolios: "asset_inforce_external", Strategy: "assets_external", Nonforfeiture: "none"}, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	cfg := sh.finCfg.Assets
	g := projection.Segment{Name: "account", Where: map[string]string{"segment": "owned"}}
	_, err = selectSegmentHoldings(cfg, g, []string{"mixed"})
	want := "structure: segment account selects holdings with where:, and its portfolios mixed hold external assets, which where does not split: give the account its own portfolio"
	if err == nil || err.Error() != want {
		t.Fatalf("engine refusal %v", err)
	}
	g.Where = nil
	got, err := selectSegmentHoldings(cfg, g, []string{"mixed"})
	if err != nil || got != cfg {
		t.Fatalf("unfiltered external pool changed: %v", err)
	}
	cfg.External = nil
	cfg.Bonds = []assets.Bond{{ID: "a", Segment: "owned"}, {ID: "b", Segment: "other"}}
	g.Where = map[string]string{"segment": "owned"}
	original := cfg.Bonds
	got, err = selectSegmentHoldings(cfg, g, []string{"mixed"})
	if err != nil || len(got.Bonds) != 1 || got.Bonds[0].ID != "a" || len(original) != 2 || original[1].ID != "b" {
		t.Fatalf("selected %+v: %v", got, err)
	}
}
