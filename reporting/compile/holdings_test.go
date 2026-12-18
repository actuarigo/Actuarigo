package compile

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// TestHoldingsSnapshotFilter exercises the real segment loader and real solve:
// five synthetic holdings, two eligible, with one uncategorized holding.
func TestHoldingsSnapshotFilter(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	o := fixtureOptions(t, filepath.Join(td, "modelpoints_term.csv"), false, "")
	dir := filepath.Dir(o.Projection)
	raw, err := os.ReadFile(filepath.Join(td, "modelpoints_term.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	premium := slices.Index(rows[0], "modal_premium")
	if premium < 0 {
		t.Fatal("missing modal_premium")
	}
	for _, row := range rows[1:] {
		row[premium] = "0"
	}
	var paidUp bytes.Buffer
	writer := csv.NewWriter(&paidUp)
	writer.WriteAll(rows)
	if err := writer.Error(); err != nil {
		t.Fatal(err)
	}
	inforce := write(t, dir, "paid_up_term.csv", paidUp.String())
	body := fmt.Sprintf("valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n  - name: term\n    product: term\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n    reserve_method: pv_cash_flows\nstructure: {entities: entities.yaml, blocks: blocks.yaml}\n", inforce, filepath.Join(td, "inforce/actuarigo_standard.yaml"), filepath.Join(td, "liability_assumptions_term.yaml"))
	ep := filepath.Join(td, "earned_portfolio")
	holdings := write(t, dir, "holdings.csv", "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate,sba_category\n"+
		"a,fixed,10000,10000,10000,0.04,2,2030-01-31,,,AA,,acceptable\n"+
		"b,fixed,20000,20000,20000,0.05,2,2031-01-31,,,AA,,approval\n"+
		"c,fixed,30000,30000,30000,0.06,2,2032-01-31,,,AA,,limited\n"+
		"d,fixed,40000,40000,40000,0.07,2,2033-01-31,,,AA,,not_eligible\n"+
		"blank,fixed,50000,50000,50000,0.08,2,2034-01-31,,,AA,,\n")
	layoutBody, err := os.ReadFile(filepath.Join(ep, "formats/assets/starter_bonds.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	layout := write(t, dir, "layout.yaml", string(layoutBody)+"  sba_category: {column: sba_category}\n")
	write(t, dir, "blocks.yaml", "format_version: 1\nblocks:\n  - {name: trad, entity: re_bm, fungibility: standalone, segment: trust, strategy: starter_fixed, lines: [term]}\n")
	write(t, dir, "segments.yaml", "format_version: 1\nsegments:\n  - {name: trust, entity: re_bm, portfolios: [bonds]}\n")
	bodyText := strings.Replace(body, "blocks: blocks.yaml}", "blocks: blocks.yaml, segments: segments.yaml}", 1)
	bodyText += fmt.Sprintf("\nscenarios:\n  interest: %s\n  run: 1\nasset_portfolios:\n  - name: bonds\n    assumptions: %s\n    classes:\n      - {name: bonds, file: %s, layout: %s, assumptions: %s}\nasset_strategies:\n  - {name: starter_fixed, file: %s}\n", filepath.Join(ep, "assets/interest_scenarios.yaml"), filepath.Join(ep, "assets/portfolio_assumptions.yaml"), holdings, layout, filepath.Join(ep, "assets/bonds_assumptions.yaml"), filepath.Join(ep, "strategies/starter_fixed.yaml"))
	write(t, dir, "projection.yaml", bodyText)
	m, err := runner.LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	// A generic snapshot must ignore an unrelated assetless block.
	st := m.Structure()
	assetless := st.Blocks[0]
	assetless.Name, assetless.Segment = "assetless", ""
	st.Blocks = append(st.Blocks, assetless)
	info, why := (&compiler{model: m}).holdingsInformation(&fstep{}, &assets.HoldingsFilter{Field: "sba_category", Keep: []string{"acceptable", "approval"}}, "")
	st.Blocks = st.Blocks[:len(st.Blocks)-1]
	if why != "" || len(info) != 1 {
		t.Fatalf("mixed holdings snapshot: %v (%s)", info, why)
	}
	p := load(t, registry(t), write(t, dir, "plan.yaml", `format_version: 1
regime: eligible
settings:
  - {name: categories, kind: list, values: [acceptable, approval, limited, not_eligible]}
steps:
  - {id: holdings, kind: snapshot, source: holdings, per: block, filter: {field: sba_category, keep: setting.categories}}
  - {id: bel, kind: run, per: block, assets: holdings, solve: {target: run_off}}
  - {id: excluded, kind: compose, fn: sum, level: entity, of: [bel.excluded_assets]}
  - {id: tp, kind: compose, fn: sum, level: entity, of: [bel]}
`))
	compile := func(categories []any) *rungraph.Graph {
		g, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"eligible": {"categories": categories}}}, []*plan.Plan{p}, m, Inputs{Files: map[string][]string{"holdings": {holdings, layout}}})
		if err != nil {
			t.Fatal(err)
		}
		if !req.Empty() {
			t.Fatal(req.Sentences())
		}
		return g
	}
	g := compile([]any{"acceptable", "approval"})
	g2 := compile([]any{"acceptable", "limited"})
	// A snapshot failure must stop the solve before any projection is attempted.
	solve, ok := nodeByID(g, "eligible/bel/block=trad")
	if !ok {
		t.Fatal("missing solve")
	}
	blocked, err := solve.Run(context.Background(), rungraph.Inputs{"eligible/holdings/block=trad": &Result{NotComputed: "missing synthetic holdings"}})
	if err != nil {
		t.Fatal(err)
	}
	if blocked.(*Result).NotComputed != "missing synthetic holdings" {
		t.Fatalf("snapshot failure lost: %+v", blocked)
	}

	keyMap := func(g *rungraph.Graph) map[string]string {
		out := map[string]string{}
		for _, n := range g.Nodes() {
			out[n.ID] = string(n.Key)
		}
		return out
	}
	a, b := keyMap(g), keyMap(g2)
	// A period does not need to repeat holdings already declared in its
	// model. The fallback uses the same files/layouts and content keys.
	fallbackSetup := reporting.Setup{Settings: map[string]map[string]any{"eligible": {"categories": []any{"acceptable", "approval"}}}}
	fallback, fallbackReq, err := Compile(fallbackSetup, []*plan.Plan{p}, m, Inputs{})
	if err != nil || !fallbackReq.Empty() {
		t.Fatalf("declared holdings fallback: %v %v", err, fallbackReq.Sentences())
	}
	fallbackKeys := keyMap(fallback)
	for _, id := range []string{"eligible/holdings/block=trad", "eligible/bel/block=trad"} {
		if fallbackKeys[id] != a[id] {
			t.Fatalf("fallback changed explicit source key %s", id)
		}
	}
	originalHoldings, err := os.ReadFile(holdings)
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir, "holdings.csv", strings.Replace(string(originalHoldings), "0.04,2", "0.041,2", 1))
	changed, changedReq, err := Compile(fallbackSetup, []*plan.Plan{p}, m, Inputs{})
	write(t, dir, "holdings.csv", string(originalHoldings))
	if err != nil || !changedReq.Empty() {
		t.Fatalf("changed fallback: %v %v", err, changedReq.Sentences())
	}
	changedKeys := keyMap(changed)
	for _, id := range []string{"eligible/holdings/block=trad", "eligible/bel/block=trad"} {
		if changedKeys[id] == fallbackKeys[id] {
			t.Fatalf("fallback ignores changed holdings: %s", id)
		}
	}

	for _, id := range []string{"eligible/holdings/block=trad", "eligible/bel/block=trad"} {
		if a[id] == "" || a[id] == b[id] {
			t.Errorf("%s key did not change", id)
		}
	}
	for id, key := range a {
		if strings.HasPrefix(id, "lcf/") && b[id] != key {
			t.Errorf("filter changed LCF key %s", id)
		}
	}
	summary, err := m.FilteredHoldings("trad", &assets.HoldingsFilter{Field: "sba_category", Keep: []string{"ACCEPTABLE", "approval"}})
	if err != nil || !slices.Equal(summary.KeptIDs, []string{"a", "b"}) || summary.ExcludedMarketValue != 120000 {
		t.Fatalf("summary %+v (%v)", summary, err)
	}
	old := solveBlockHook
	defer func() { solveBlockHook = old }()
	called := false
	solveBlockHook = func(ctx context.Context, m *runner.Model, bs runner.BlockSolve) (runner.SolveOutcome, error) {
		called = true
		if bs.HoldingsFilter == nil || !slices.Equal(bs.HoldingsFilter.Keep, []string{"acceptable", "approval"}) {
			t.Fatalf("solve filter %+v", bs.HoldingsFilter)
		}
		return m.SolveBlock(ctx, bs)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("solve did not run")
	}
	out, ok := rep.Output("eligible/bel/block=trad")
	if !ok {
		t.Fatal("missing BEL")
	}
	bel := out.(*Result)
	if bel.NotComputed != "" || len(bel.Scalars) != 1 || bel.Scalars[0].Value <= 0 {
		t.Fatalf("BEL %+v", bel)
	}
	for _, tc := range []struct {
		id    string
		value float64
	}{{"eligible/excluded", 120000}, {"eligible/tp", bel.Scalars[0].Value}} {
		out, ok := rep.Output(tc.id)
		if !ok {
			t.Fatalf("missing %s", tc.id)
		}
		r := out.(*Result)
		if len(r.Scalars) != 1 || r.Scalars[0].Value != tc.value {
			t.Fatalf("%s %+v want %g", tc.id, r, tc.value)
		}
	}
	out, _ = rep.Output("eligible/holdings/block=trad")
	info = out.(*Result).Information
	if len(info) != 1 || !strings.Contains(info[0], "1 holding in segment trust has no SBA category") || !strings.Contains(info[0], "market value 50,000") {
		t.Fatalf("information %v", info)
	}
	// All but these (drop, EF1d): the blank holding is held, only the
	// holdings marked are left out, and their count and value are said.
	t.Run("drop holds all but the listed values", func(t *testing.T) {
		write(t, dir, "holdings.csv", strings.Replace(string(originalHoldings), ",AA,,limited", ",AA,,not_eligible", 1))
		defer write(t, dir, "holdings.csv", string(originalHoldings))
		dp := load(t, registry(t), write(t, dir, "drop_plan.yaml", `format_version: 1
regime: eligible
steps:
  - {id: holdings, kind: snapshot, source: holdings, per: block, filter: {field: sba_category, drop: [not_eligible]}}
  - {id: bel, kind: run, per: block, assets: holdings, solve: {target: run_off}}
`))
		graph, req, err := Compile(reporting.Setup{}, []*plan.Plan{dp}, m, Inputs{Files: map[string][]string{"holdings": {holdings, layout}}})
		if err != nil || !req.Empty() {
			t.Fatalf("drop compile: %v %v", err, req.Sentences())
		}
		if k := keyMap(graph)["eligible/holdings/block=trad"]; k == "" || k == a["eligible/holdings/block=trad"] {
			t.Error("a drop filter shares the keep filter's key")
		}
		prior := solveBlockHook
		defer func() { solveBlockHook = prior }()
		solveBlockHook = func(ctx context.Context, m *runner.Model, bs runner.BlockSolve) (runner.SolveOutcome, error) {
			if bs.HoldingsFilter == nil || !slices.Equal(bs.HoldingsFilter.Drop, []string{"not_eligible"}) || bs.HoldingsFilter.Keep != nil {
				t.Fatalf("solve filter %+v", bs.HoldingsFilter)
			}
			return m.SolveBlock(ctx, bs)
		}
		summary, err := m.FilteredHoldings("trad", &assets.HoldingsFilter{Field: "sba_category", Drop: []string{"not_eligible"}})
		if err != nil || !slices.Equal(summary.KeptIDs, []string{"a", "b", "blank"}) || summary.ExcludedCount != 2 || summary.ExcludedMarketValue != 70000 {
			t.Fatalf("summary %+v (%v)", summary, err)
		}
		report, err := graph.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := report.Output("eligible/holdings/block=trad")
		if info := out.(*Result).Information; !slices.Equal(info, []string{"2 holdings in segment trust have SBA category not eligible: left out (market value 70,000); block trad"}) {
			t.Fatalf("information %v", info)
		}
		out, _ = report.Output("eligible/bel/block=trad/excluded_assets")
		r := out.(*Result)
		if len(r.Scalars) != 1 || r.Scalars[0].Value != 70000 || !slices.Equal(r.Notes, []string{"2 holdings left out: SBA category not eligible (market value 70,000)"}) {
			t.Fatalf("excluded %+v", r)
		}
	})
	t.Run("shared solve keeps logical excluded parts on both rungs", func(t *testing.T) {
		graph := &rungraph.Graph{}
		prefixes := []string{"aoc/eligible/experience_asset/", "aoc/eligible/non_economic/"}
		for _, prefix := range prefixes {
			req, err := CompileInto(graph, prefix, fallbackSetup, []*plan.Plan{p}, m, Inputs{Files: map[string][]string{"holdings": {holdings, layout}}})
			if err != nil || !req.Empty() {
				t.Fatalf("%s: %v %v", prefix, err, req.Sentences())
			}
		}
		first := prefixes[0] + "eligible/bel/block=trad"
		second := prefixes[1] + "eligible/bel/block=trad"
		if graph.Aliases()[second] != first {
			t.Fatalf("solve not shared: %v", graph.Aliases())
		}
		for _, prefix := range prefixes {
			id := prefix + "eligible/bel/block=trad/excluded_assets"
			node, ok := nodeByID(graph, id)
			if !ok || !slices.Equal(node.Deps, []string{first}) {
				t.Fatalf("logical auxiliary %s: %+v (%v)", id, node, ok)
			}
		}
		report, err := graph.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, prefix := range prefixes {
			id := prefix + "eligible/bel/block=trad/excluded_assets"
			out, ok := report.Output(id)
			if !ok {
				t.Fatal("missing " + id)
			}
			r := out.(*Result)
			if len(r.Scalars) != 1 || r.Scalars[0].Value != 120000 || r.Scalars[0].Owner != "trad" {
				t.Fatalf("%s: %+v", id, r)
			}
		}
	})
	t.Run("per-block lists isolate selection and keys", func(t *testing.T) {
		second := st.Blocks[0]
		second.Name = "other"
		st.Blocks = append(st.Blocks, second)
		defer func() { st.Blocks = st.Blocks[:len(st.Blocks)-1] }()
		p.Settings[0].Per = "block"
		defer func() { p.Settings[0].Per = "" }()
		compileMember := func(other string) *rungraph.Graph {
			setting := map[string]any{"blocks": map[string]any{"trad": []any{"acceptable"}, "other": []any{other}}}
			graph, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"eligible": {"categories": setting}}}, []*plan.Plan{p}, m, Inputs{Files: map[string][]string{"holdings": {holdings, layout}}})
			if err != nil || !req.Empty() {
				t.Fatalf("member compile: %v %v", err, req.Sentences())
			}
			return graph
		}
		graph, changed := compileMember("approval"), compileMember("limited")
		before, after := keyMap(graph), keyMap(changed)
		for _, id := range []string{"eligible/holdings/block=trad", "eligible/bel/block=trad"} {
			if before[id] == "" || before[id] != after[id] {
				t.Errorf("unrelated member key changed: %s", id)
			}
		}
		for _, id := range []string{"eligible/holdings/block=other", "eligible/bel/block=other"} {
			if before[id] == "" || before[id] == after[id] {
				t.Errorf("changed member key stable: %s", id)
			}
		}
		for id, key := range before {
			if strings.HasPrefix(id, "lcf/") && after[id] != key {
				t.Errorf("list changed LCF key %s", id)
			}
		}
		seen := map[string][]string{}
		solveBlockHook = func(_ context.Context, _ *runner.Model, bs runner.BlockSolve) (runner.SolveOutcome, error) {
			if bs.HoldingsFilter == nil {
				t.Fatal("missing member filter")
			}
			seen[bs.Block] = slices.Clone(bs.HoldingsFilter.Keep)
			return runner.SolveOutcome{SetResult: assets.SetResult{SolveResult: assets.SolveResult{Settled: true, StartMarketValue: 1}}}, nil
		}
		values, err := graph.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for block, want := range map[string][]string{"trad": {"acceptable"}, "other": {"approval"}} {
			if !slices.Equal(seen[block], want) {
				t.Errorf("%s solve filter %v want %v", block, seen[block], want)
			}
			value, ok := values.Output("eligible/bel/block=" + block)
			if !ok || value.(*Result).NotComputed != "" {
				t.Fatalf("%s solve unavailable: %+v", block, value)
			}
		}
	})

}

func TestListSettingValidation(t *testing.T) {
	d := plan.SettingDecl{Name: "categories", Kind: "list", Values: []string{"a", "b"}}
	for _, tc := range []struct {
		v     any
		valid bool
	}{{[]any{"a", "b"}, true}, {[]string{}, true}, {"a", false}, {[]any{"c"}, false}, {[]any{1}, false}} {
		if err := checkSetting(d, tc.v); (err == nil) != tc.valid {
			t.Errorf("%v: %v", tc.v, err)
		}
	}
}
