package compile

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// A stress declared by its change (EB1a): each block runs under the file
// the engine writes for its own shock; two blocks with different shocks
// run under their own multipliers, a block with no shock typed under the
// plan's default (1.40 up, 0.60 down), and two blocks with the same shock
// share one file and so their stressed projections' keys.
func TestStressChangePerBlockShock(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "asset.yaml", "format_version: 1\nasset_overlay: synthetic\nforbid: [borrowing]\n")
	p := load(t, registry(t), write(t, dir, "plan.yaml", `format_version: 1
regime: changes
stresses:
  - {name: lapse_up, shock_setting: up, change: {target: lapse.scalar, operator: times, direction: up}}
  - {name: lapse_down, shock_setting: down, change: {target: lapse.scalar, operator: times, direction: down}}
settings:
  - {name: method, kind: choice, per: block, values: [sba, standard]}
  - {name: up, kind: rate, per: block, default: 0.40}
  - {name: down, kind: rate, per: block, default: 0.40}
steps:
  - {id: stress, kind: run, per: stress, stresses: [lapse_up, lapse_down], asset_overlay: asset.yaml, solve: {target: run_off}, when: 'setting.method == sba'}
`))
	m := fixture(t)
	compile := func(up, down map[string]any) (map[string]string, map[string][]string) {
		t.Helper()
		work := t.TempDir()
		settings := map[string]any{"method": "sba", "up": map[string]any{"blocks": up}, "down": map[string]any{"blocks": down}}
		g, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"changes": settings}}, []*plan.Plan{p}, m, Inputs{Work: work})
		if err != nil || !req.Empty() {
			t.Fatalf("%v %v", err, req.Sentences())
		}
		files := map[string]string{}
		entries, _ := os.ReadDir(filepath.Join(work, "stresses"))
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".lines.yaml") {
				raw, _ := os.ReadFile(filepath.Join(work, "stresses", e.Name()))
				files[e.Name()] = string(raw)
			}
		}
		// The overlay ids each block's stressed lines carry, by stress.
		overlays := map[string][]string{}
		for _, n := range g.Nodes() {
			if !strings.HasPrefix(n.ID, "lcf/") || !strings.Contains(n.ID, "/overlay=") {
				continue
			}
			line, _, _ := strings.Cut(strings.TrimPrefix(n.ID, "lcf/"), "/")
			_, ov, _ := strings.Cut(n.ID, "/overlay=")
			ov, _, _ = strings.Cut(ov, "/")
			if !slicesContains(overlays[line], ov) {
				overlays[line] = append(overlays[line], ov)
			}
		}
		return files, overlays
	}
	multipliers := func(files map[string]string) []string {
		var out []string
		for _, body := range files {
			_, x, _ := strings.Cut(body, "times: ")
			x, _, _ = strings.Cut(x, "}")
			out = append(out, x)
		}
		sort.Strings(out)
		return out
	}
	files, overlays := compile(map[string]any{"trad": 0.25}, map[string]any{"trad": 0.20})
	if got := strings.Join(multipliers(files), " "); got != "0.6 0.8 1.25 1.4" {
		t.Fatalf("multipliers %s, want 0.8 and 1.25 for trad, the defaults 0.6 and 1.4 for wl: %v", got, files)
	}
	for name, body := range files {
		if !strings.HasPrefix(body, "format_version: 2\nlapse: {scalar: {times: ") {
			t.Fatalf("%s: %q", name, body)
		}
	}
	if len(overlays["term"]) != 2 || len(overlays["whole_life"]) != 2 || slicesContains(overlays["term"], overlays["whole_life"][0]) || slicesContains(overlays["term"], overlays["whole_life"][1]) {
		t.Fatalf("blocks with different shocks share a stressed projection: %v", overlays)
	}
	files, overlays = compile(map[string]any{"trad": 0.25, "wl": 0.25}, map[string]any{"trad": 0.2, "wl": 0.2})
	if got := strings.Join(multipliers(files), " "); got != "0.8 1.25" {
		t.Fatalf("one shock is one file per stress: %s", got)
	}
	if strings.Join(overlays["term"], ",") != strings.Join(overlays["preneed"], ",") {
		t.Fatalf("the same shock gives other keys: %v", overlays)
	}
}

func slicesContains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// A block whose shock is blank and with no default is not stressed: its
// stress run is not computed on the shock setting's requirement.
func TestStressChangeNoShock(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "asset.yaml", "format_version: 1\nasset_overlay: synthetic\nforbid: [borrowing]\n")
	p := load(t, registry(t), write(t, dir, "plan.yaml", `format_version: 1
regime: changes
stresses:
  - {name: lapse_up, shock_setting: up, change: {target: lapse.scalar, operator: times, direction: up}}
settings:
  - {name: method, kind: choice, per: block, values: [sba, standard]}
  - {name: up, kind: rate, per: block}
steps:
  - {id: stress, kind: run, per: stress, stresses: [lapse_up], asset_overlay: asset.yaml, solve: {target: run_off}, when: 'setting.method == sba'}
`))
	_, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"changes": {"method": map[string]any{"default": "standard", "blocks": map[string]any{"trad": "sba"}}}}}, []*plan.Plan{p}, fixture(t), Inputs{Work: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Inputs) != 1 || req.Inputs[0].Kind != "setting" || req.Inputs[0].Ref != "up" || req.Inputs[0].Member != "block=trad" {
		t.Fatalf("%+v", req.Inputs)
	}
}

func TestStressBlockGates(t *testing.T) {
	dir := t.TempDir()
	overlay := write(t, dir, "asset.yaml", "format_version: 1\nasset_overlay: synthetic\nforbid: [borrowing]\n")
	p := load(t, registry(t), write(t, dir, "plan.yaml", `format_version: 1
regime: stressblocks
settings:
  - {name: method, kind: choice, per: block, values: [sba, standard]}
steps:
  - {id: stress, kind: run, per: stress, stresses: [up], asset_overlay: asset.yaml, solve: {target: run_off}, when: 'setting.method == sba'}
`))
	m := fixture(t)
	in := Inputs{Stresses: map[string]map[string]string{"stressblocks": {"up": filepath.Join(stressDir, "preneed_mort_up.yaml")}}}
	compile := func(method any) *rungraph.Graph {
		g, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"stressblocks": {"method": method}}}, []*plan.Plan{p}, m, in)
		if err != nil || !req.Empty() {
			t.Fatalf("%v %v", err, req.Sentences())
		}
		return g
	}
	old := solveBlockHook
	defer func() { solveBlockHook = old }()
	seen := []string{}
	solveBlockHook = func(_ context.Context, _ *runner.Model, bs runner.BlockSolve) (runner.SolveOutcome, error) {
		seen = append(seen, bs.Block)
		return runner.SolveOutcome{SetResult: assets.SetResult{SolveResult: assets.SolveResult{Settled: true, StartMarketValue: 10}}}, nil
	}
	method := map[string]any{"default": "standard", "blocks": map[string]any{"trad": "sba"}}
	graph := compile(method)
	for _, n := range graph.Nodes() {
		if strings.Contains(n.ID, "block=wl") || strings.Contains(n.ID, "whole_life") {
			t.Errorf("inactive block emitted %s", n.ID)
		}
	}
	if _, err := graph.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0] != "trad" {
		t.Fatal(seen)
	}
	// With all branches closed neither missing stress nor missing overlay is read.
	before := GraphHash(compile("standard"))
	if err := os.Remove(overlay); err != nil {
		t.Fatal(err)
	}
	in.Stresses = nil
	if after := GraphHash(compile("standard")); before != after {
		t.Fatal("closed stress inputs changed graph")
	}
}

// A blank file setting, written as nothing or as "", top-level or for a
// block, runs at its default: the plan's own file (kickback 1).
func TestFileSettingBlankRunsAtDefault(t *testing.T) {
	dir := t.TempDir()
	overlay := write(t, dir, "asset.yaml", "format_version: 1\nasset_overlay: synthetic\nforbid: [borrowing]\n")
	for _, per := range []string{"", ", per: block"} {
		p := load(t, registry(t), write(t, dir, "plan.yaml", `format_version: 1
regime: files
settings:
  - {name: rules, kind: file, default: asset.yaml`+per+`}
steps:
  - {id: stress, kind: run, per: block, asset_overlay: setting.rules, solve: {target: run_off}}
`))
		hash := func(v any, set bool) string {
			t.Helper()
			settings := map[string]any{}
			if set {
				settings["rules"] = v
			}
			g, req, err := Compile(reporting.Setup{File: filepath.Join(dir, "setup.yaml"), Settings: map[string]map[string]any{"files": settings}}, []*plan.Plan{p}, fixture(t), Inputs{})
			if err != nil || !req.Empty() {
				t.Fatalf("%q%s: %v %v", v, per, err, req.Sentences())
			}
			return string(GraphHash(g))
		}
		want := hash(overlay, true)
		for _, v := range []any{nil, "", "  "} {
			if got := hash(v, true); got != want {
				t.Errorf("blank %q%s did not read the default", v, per)
			}
		}
		if got := hash(nil, false); got != want {
			t.Errorf("absent%s did not read the default", per)
		}
		if per != "" {
			if got := hash(map[string]any{"blocks": map[string]any{"trad": "", "wl": nil}}, true); got != want {
				t.Error("blank members did not read the default")
			}
		}
	}
}
