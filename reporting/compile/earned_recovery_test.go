package compile

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestEarnedRecoveryArgumentAndIdentity(t *testing.T) {
	enabled, err := runner.ParseEarnedRecovery("midpoint_after_limit")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name  string
		args  map[string]any
		want  runner.EarnedRecovery
		valid bool
	}{{"absent", nil, runner.EarnedRecoveryNone, true}, {"none", map[string]any{"earned_recovery": "none"}, runner.EarnedRecoveryNone, true}, {"enabled", map[string]any{"earned_recovery": "midpoint_after_limit"}, enabled, true}, {"unknown", map[string]any{"earned_recovery": "future"}, runner.EarnedRecoveryNone, false}, {"number", map[string]any{"earned_recovery": 1}, runner.EarnedRecoveryNone, false}, {"bool", map[string]any{"earned_recovery": true}, runner.EarnedRecoveryNone, false}, {"null", map[string]any{"earned_recovery": nil}, runner.EarnedRecoveryNone, false}} {
		t.Run(tt.name, func(t *testing.T) {
			s := &plan.Solve{Target: "run_off", Args: tt.args}
			got, why := solveRecovery(s)
			if (why == "") != tt.valid || got != tt.want {
				t.Fatalf("mode%v reason%s", got, why)
			}
			if tt.valid && got != runner.EarnedRecoveryNone && !strings.Contains(solveText(s, "overlay"), runner.RecoveryIdentity(got)) {
				t.Fatal("solve key omitted engine canonical recovery identity")
			}
		})
	}
	if solveText(&plan.Solve{Target: "run_off"}, "") == solveText(&plan.Solve{Target: "run_off", Args: map[string]any{"earned_recovery": "midpoint_after_limit"}}, "") {
		t.Fatal("opt-in recovery reused legacy solve identity")
	}
}

func TestEarnedRecoveryTransportAndUnavailable(t *testing.T) {
	old := solveBlockHook
	defer func() { solveBlockHook = old }()
	enabled, _ := runner.ParseEarnedRecovery("midpoint_after_limit")
	for _, tt := range []struct {
		name, arg string
		want      runner.EarnedRecovery
		valid     bool
		raw       *runner.EarnedResidualReadback
	}{
		{"absent", "", runner.EarnedRecoveryNone, true, nil},
		{"none", ", args: {earned_recovery: none}", runner.EarnedRecoveryNone, true, nil},
		{"enabled_unknown", ", args: {earned_recovery: midpoint_after_limit}", enabled, true, nil},
		{"enabled_known_zero", ", args: {earned_recovery: midpoint_after_limit}", enabled, true, &runner.EarnedResidualReadback{}},
		{"enabled_positive_fact", ", args: {earned_recovery: midpoint_after_limit}", enabled, true, &runner.EarnedResidualReadback{MaximumAnnualRateDifference: 7.1549525775482792e-05, Month: 180}},
		{"unknown", ", args: {earned_recovery: future}", runner.EarnedRecoveryNone, false, nil},
		{"number", ", args: {earned_recovery: 1}", runner.EarnedRecoveryNone, false, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, reg := fixture(t), registry(t)
			p := load(t, reg, write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: recovery\nsteps:\n  - {id: bel, kind: run, per: block, solve: {target: run_off"+tt.arg+"}}\n"))
			calls := 0
			solveBlockHook = func(_ context.Context, _ *runner.Model, bs runner.BlockSolve) (runner.SolveOutcome, error) {
				calls++
				if bs.Recovery != tt.want {
					t.Fatalf("mode%v want%v", bs.Recovery, tt.want)
				}
				out := runner.SolveOutcome{SetResult: assets.SetResult{SolveResult: assets.SolveResult{Settled: true, StartMarketValue: 100}}, Scenarios: bs.Scenarios}
				if bs.Recovery == enabled {
					out.Recovery = &runner.EarnedRecoveryReadback{Declared: "midpoint_after_limit", Used: false, Passes: len(bs.Scenarios), InitialPasses: len(bs.Scenarios), RawResidual: tt.raw}
				}
				return out, nil
			}
			graph, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
			if err != nil || !req.Empty() {
				t.Fatalf("%v %v", err, req.Sentences())
			}
			rep, err := graph.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, block := range []string{"trad", "wl"} {
				value, _ := rep.Output("recovery/bel/block=" + block)
				r := value.(*Result)
				if !tt.valid {
					if r.NotComputed == "" || len(r.Scalars) != 0 || calls != 0 || len(RunNotComputed(rep, req)) == 0 {
						t.Fatalf("unsupported recovery invoked solve or invented value: %+v calls%d", r, calls)
					}
					continue
				}
				if len(r.Scalars) != 1 || r.Scalars[0].Value != 100 {
					t.Fatalf("transport changed solve value: %+v", r)
				}
				if tt.want == enabled {
					got := r.SolverReadback.Recovery
					actual := r.Solve.Recovery
					if got == nil || actual == nil || got.Declared != actual.Declared || got.Used != actual.Used || !reflect.DeepEqual([]int{got.Passes, got.InitialPasses, got.RecoveryPasses}, []int{actual.Passes, actual.InitialPasses, actual.RecoveryPasses}) {
						t.Fatalf("actual recovery metadata not copied: %+v %+v", got, actual)
					}
					if (got.RawResidual == nil) != (actual.RawResidual == nil) {
						t.Fatalf("unknown and known-zero raw facts collapsed: %+v %+v", got.RawResidual, actual.RawResidual)
					}
					if raw := actual.RawResidual; raw != nil && (got.RawResidual.MaximumAnnualRateDifference != raw.MaximumAnnualRateDifference || got.RawResidual.Month != raw.Month) {
						t.Fatalf("actual raw rate/month changed: %+v %+v", got.RawResidual, raw)
					}
				} else if r.SolverReadback.Recovery != nil {
					t.Fatal("default solve invented recovery metadata")
				}
			}
		})
	}
}

func TestEarnedRecoveryDefaultKeyHistoricalBytes(t *testing.T) {
	const historical = "solve run_off statistic max 0 args path_timing=actual,unused=3\nasset_overlay overlay"
	absent := &plan.Solve{Target: "run_off", Statistic: "max", Args: map[string]any{"path_timing": "actual", "unused": 3}}
	none := &plan.Solve{Target: "run_off", Statistic: "max", Args: map[string]any{"path_timing": "actual", "unused": 3, "earned_recovery": "none"}}
	if got := solveText(absent, "overlay"); got != historical {
		t.Fatalf("absent recovery changed historical bytes: %q != %q", got, historical)
	}
	if got := solveText(none, "overlay"); got != historical {
		t.Fatalf("disabled recovery changed historical bytes: %q != %q", got, historical)
	}
}

func TestEarnedRecoveryEmittedDefaultKeys(t *testing.T) {
	m := fixture(t)
	reg := registry(t)
	build := func(arg string) *rungraph.Graph {
		p := load(t, reg, write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: identity\nsettings:\n  - {name: marker, kind: number, per: block}\nsteps:\n  - {id: bel, kind: run, per: block, solve: {target: run_off, args: {marker: setting.marker"+arg+"}}}\n"))
		graph, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"identity": {"marker": 1}}}, []*plan.Plan{p}, m, Inputs{})
		if err != nil || !req.Empty() {
			t.Fatalf("%v %v", err, req.Sentences())
		}
		if arg == ", earned_recovery: none" && p.Steps[0].Run.Solve.Args["earned_recovery"] != "none" {
			t.Fatal("semantic key normalization mutated shared plan")
		}
		return graph
	}
	absent, none, enabled, invalid := build(""), build(", earned_recovery: none"), build(", earned_recovery: midpoint_after_limit"), build(", earned_recovery: future")
	for _, block := range []string{"trad", "wl"} {
		id := "identity/bel/block=" + block
		oldKey, noneKey, enabledKey, invalidKey := nodeOf(absent, id).Key, nodeOf(none, id).Key, nodeOf(enabled, id).Key, nodeOf(invalid, id).Key
		if oldKey == "" || oldKey != noneKey {
			t.Fatalf("explicitly disabled recovery changed emitted %s key: %s != %s", id, oldKey, noneKey)
		}
		if enabledKey == oldKey || invalidKey == oldKey || invalidKey == enabledKey {
			t.Fatalf("recovery keys not isolated for%s", id)
		}
	}
}

func TestEarnedRecoveryFailedFacts(t *testing.T) {
	old := solveBlockHook
	defer func() { solveBlockHook = old }()
	for _, tt := range []struct {
		name, arg string
		recovery  *runner.EarnedRecoveryReadback
	}{
		{"default", "", nil},
		{"enabled_unknown", ", args: {earned_recovery: midpoint_after_limit}", &runner.EarnedRecoveryReadback{Declared: "midpoint_after_limit"}},
		{"enabled_zero", ", args: {earned_recovery: midpoint_after_limit}", &runner.EarnedRecoveryReadback{Declared: "midpoint_after_limit", RawResidual: &runner.EarnedResidualReadback{}}},
		{"enabled_observed", ", args: {earned_recovery: midpoint_after_limit}", &runner.EarnedRecoveryReadback{Declared: "midpoint_after_limit", RawResidual: &runner.EarnedResidualReadback{MaximumAnnualRateDifference: 7.1549525775482792e-05, Month: 180}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, reg := fixture(t), registry(t)
			p := load(t, reg, write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: failedfacts\nsteps:\n  - {id: bel, kind: run, per: block, solve: {target: run_off"+tt.arg+"}}\n"))
			solveBlockHook = func(context.Context, *runner.Model, runner.BlockSolve) (runner.SolveOutcome, error) {
				return runner.SolveOutcome{SetResult: assets.SetResult{SolveResult: assets.SolveResult{Reason: "observed solver failure"}}, Recovery: tt.recovery}, nil
			}
			graph, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
			if err != nil || !req.Empty() {
				t.Fatalf("%v %v", err, req.Sentences())
			}
			rep, err := graph.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
			if err != nil {
				t.Fatal(err)
			}
			value, _ := rep.Output("failedfacts/bel/block=trad")
			got := value.(*Result)
			if got.NotComputed == "" || len(got.Scalars) != 0 || got.Path != nil || len(RunNotComputed(rep, req)) == 0 {
				t.Fatalf("failed facts supplied a valuation: %+v", got)
			}
			if tt.recovery == nil {
				if got.SolverReadback != nil {
					t.Fatal("default failure shape changed")
				}
				return
			}
			if got.SolverReadback == nil || got.SolverReadback.Recovery == nil {
				t.Fatal("observed enabled failure facts discarded")
			}
			raw := got.SolverReadback.Recovery.RawResidual
			if (raw == nil) != (tt.recovery.RawResidual == nil) {
				t.Fatal("unknown versus measured zero lost")
			}
			if actual := tt.recovery.RawResidual; actual != nil && (raw.MaximumAnnualRateDifference != actual.MaximumAnnualRateDifference || raw.Month != actual.Month) {
				t.Fatal("observed failed raw fact changed")
			}
		})
	}
}
