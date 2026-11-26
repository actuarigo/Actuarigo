package compile

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/scenarios"
)

// openings is a balances runtime holding some block balances of a prior
// close: a read of a name it has none of is not computed, as a period's.
type openings map[string]float64

func (o openings) Read(r BalancesRead) (store.Hash, RunFunc, string) {
	return hashText("test opening", r.Member, strings.Join(r.Names, ",")), func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		_, blk := MemberOwner(r.Member)
		out := &Result{}
		for _, n := range r.Names {
			v, ok := o[blk+"/"+n]
			if !ok {
				return &Result{NotComputed: "not computed: no opening " + n}, nil
			}
			out.Scalars = append(out.Scalars, runner.Scalar{Name: n, Level: runner.LevelBlock, Owner: blk, Value: v})
		}
		return out, nil
	}, ""
}

func (o openings) Write(BalancesWrite) RunFunc {
	return func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return &Result{}, nil }
}

// US2b §5, §7.3: the asset split of the fixture's life block (whole life,
// term, endowment and UL records either side of VM-20's dates) under each
// driver, against shares built by hand from the runner's own projections of
// each chapter's records; the blocks of one chapter's records are not split.
func TestAssetSplit(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	proj, err := filepath.Abs("../../testdata/reporting/us_stat/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m, err := runner.LoadModel(runner.Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	p := load(t, registry(t), "../../regimes/us_stat/plan.yaml")
	snapshot, err := filepath.Abs("../../testdata/reporting/market/snapshot.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// By hand: each chapter's records of the life block on each line's own
	// basis (legacy before 2020, VM-20 from 2020 with no election made).
	cut := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	snap, err := scenarios.LoadSnapshot(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	nc, err := snap.Curve("upward_test")
	if err != nil {
		t.Fatal(err)
	}
	spots, err := nc.SpotsTo(15 * 12)
	if err != nil {
		t.Fatal(err)
	}
	reserve, pv := map[bool]float64{}, map[bool]float64{}
	for _, line := range []string{"us_wl", "us_term", "us_endowment", "us_ul"} {
		for _, vm20 := range []bool{false, true} {
			keep := func(mp *projection.ModelPoint) bool { return mp.IssueDate.Before(cut) != vm20 }
			v, err := m.ProjectLine(context.Background(), runner.LineRun{Line: line, Filter: keep, FilterHash: fmt.Sprint("hand ", vm20)})
			if err != nil {
				t.Fatal(err)
			}
			reserve[vm20] += v.Total().OpeningReserve
			cf := v.NetCashFlows()
			for i := range cf {
				cf[i] = -cf[i]
			}
			x, err := PVAtCurve(cf, spots)
			if err != nil {
				t.Fatal(err)
			}
			pv[vm20] += x
		}
	}
	split := func(split reporting.AssetSplit, bal BalancesRuntime) (*Result, []string) {
		t.Helper()
		setup := reporting.Setup{Regime: "us_stat", USStat: reporting.USStat{AssetSplit: split}}
		g, _, err := Compile(setup, []*plan.Plan{p}, m, Inputs{Files: map[string][]string{"market": {snapshot}}, Balances: bal})
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, n := range g.Nodes() {
			if strings.HasPrefix(n.ID, "us_stat/asset_split/") && !strings.Contains(n.ID, "/opening=") {
				ids = append(ids, n.ID)
			}
		}
		rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		out, ok := rep.Output("us_stat/asset_split/block=life")
		if !ok {
			t.Fatal("no split of the life block")
		}
		return out.(*Result), ids
	}
	check := func(what string, r *Result, legacy, vm20 float64) {
		t.Helper()
		got := map[string]float64{}
		for _, s := range r.Scalars {
			if s.Level != runner.LevelBlock || s.Owner != "life" {
				t.Errorf("%s: scalar %+v", what, s)
			}
			got[s.Name] = s.Value
		}
		if r.NotComputed != "" || len(got) != 2 || math.Abs(got["asset_split.legacy"]-legacy) > 1e-15 || math.Abs(got["asset_split.vm20"]-vm20) > 1e-15 {
			t.Errorf("%s: shares %v (%s), want legacy %v, vm20 %v; notes %q", what, got, r.NotComputed, legacy, vm20, r.Notes)
		}
	}
	// Blank (statutory_reserve) on a first close: the legacy reserve of
	// each chapter's records, said once; only the life block is split.
	r, ids := split(reporting.AssetSplit{}, nil)
	check("first close", r, reserve[false]/(reserve[false]+reserve[true]), reserve[true]/(reserve[false]+reserve[true]))
	if len(ids) != 1 || ids[0] != "us_stat/asset_split/block=life" {
		t.Errorf("split nodes %v: one, the life block's", ids)
	}
	if !strings.Contains(strings.Join(r.Notes, "\n"), "legacy reserve stands in") {
		t.Errorf("notes %q", r.Notes)
	}
	// With the prior close's chapter reserves: those; a chapter with none
	// reads its records' legacy reserve.
	r, _ = split(reporting.AssetSplit{Driver: reporting.SplitStatutoryReserve}, openings{"life/legacy_reserve": 300, "life/vm20_reserve": 100})
	check("openings", r, 0.75, 0.25)
	r, _ = split(reporting.AssetSplit{}, openings{"life/legacy_reserve": reserve[false]})
	check("one opening", r, reserve[false]/(reserve[false]+reserve[true]), reserve[true]/(reserve[false]+reserve[true]))
	if !strings.Contains(strings.Join(r.Notes, "\n"), "has no opening statutory reserve of VM-20 from a prior close") {
		t.Errorf("notes %q", r.Notes)
	}
	// pv_liability at the curve named.
	r, _ = split(reporting.AssetSplit{Driver: reporting.SplitPVLiability, Curve: "upward_test"}, nil)
	check("pv_liability", r, pv[false]/(pv[false]+pv[true]), pv[true]/(pv[false]+pv[true]))
	// pv_liability with no curve: by opening statutory reserve, said once.
	r, _ = split(reporting.AssetSplit{Driver: reporting.SplitPVLiability}, nil)
	check("no curve", r, reserve[false]/(reserve[false]+reserve[true]), reserve[true]/(reserve[false]+reserve[true]))
	if !strings.Contains(strings.Join(r.Notes, "\n"), "curve is blank") {
		t.Errorf("notes %q", r.Notes)
	}
	// specified: the shares given, normalised.
	r, _ = split(reporting.AssetSplit{Driver: reporting.SplitSpecified, Shares: map[string]float64{"legacy": 3, "vm20": 1}}, nil)
	check("specified", r, 0.75, 0.25)
}

func TestSplitShares(t *testing.T) {
	if s, equal := SplitShares([]float64{30, 10}); equal || s[0] != 0.75 || s[1] != 0.25 {
		t.Errorf("%v %v", s, equal)
	}
	if s, equal := SplitShares([]float64{0, 0}); !equal || s[0] != 0.5 || s[1] != 0.5 {
		t.Errorf("%v %v", s, equal)
	}
}
