package compile

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

const memberMissingOverlayPlan = `format_version: 1
regime: paths
settings:
  - {name: method, kind: choice, per: block, values: [sba, standard]}
steps:
  - {id: sba, kind: run, per: block, asset_overlay: overlay.yaml, solve: {target: run_off}, when: 'setting.method == sba'}
  - {id: standard, kind: derived, per: block, fn: scale, args: {by: 50}, when: 'setting.method == standard'}
`

func TestMemberFalseGateDoesNotReadOverlay(t *testing.T) {
	m, reg, dir := fixture(t), registry(t), t.TempDir()
	path := write(t, dir, "overlay.yaml", "format_version: 1\nasset_overlay: prescribed\nforbid: [borrowing]\n")
	p := load(t, reg, write(t, dir, "plan.yaml", memberMissingOverlayPlan))
	compile := func() *rungraph.Graph {
		g, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"paths": {"method": "standard"}}}, []*plan.Plan{p}, m, Inputs{})
		if err != nil || !req.Empty() {
			t.Fatalf("inactive overlay branch: %v %v", err, req.Sentences())
		}
		for _, n := range g.Nodes() {
			if strings.Contains(n.ID, "/sba/") || strings.HasPrefix(n.ID, "lcf/") {
				t.Errorf("inactive run emitted body node %s", n.ID)
			}
		}
		return g
	}
	before := GraphHash(compile())
	write(t, dir, "overlay.yaml", "format_version: 1\nasset_overlay: prescribed\nforbid: [borrowing, external_sales]\n")
	if after := GraphHash(compile()); after != before {
		t.Fatal("inactive overlay content changed independent graph keys")
	}
	// The loader checks paths. Remove the file after loading to exercise
	// the compiler's gate/body separation when a frozen input disappears.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if after := GraphHash(compile()); after != before {
		t.Fatal("missing inactive overlay changed independent graph keys")
	}
}

func TestMemberActiveMissingOverlayIsScoped(t *testing.T) {
	m, reg, dir := fixture(t), registry(t), t.TempDir()
	path := write(t, dir, "overlay.yaml", "format_version: 1\nasset_overlay: prescribed\nforbid: [borrowing]\n")
	p := load(t, reg, write(t, dir, "plan.yaml", memberMissingOverlayPlan))
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	settings := map[string]any{"default": "standard", "blocks": map[string]any{"wl": "sba"}}
	g, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"paths": {"method": settings}}}, []*plan.Plan{p}, m, Inputs{})
	if err != nil {
		t.Fatalf("missing overlay failed the whole compile: %v", err)
	}
	if len(req.Inputs) != 1 || !strings.Contains(req.Inputs[0].What, "asset overlay overlay.yaml does not load") || len(req.Inputs[0].Nodes) != 1 || req.Inputs[0].Nodes[0] != "paths/sba/block=wl" {
		t.Fatalf("missing overlay escaped its member: %+v", req)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := rep.Output("paths/standard/block=trad")
	r, resultOK := v.(*Result)
	if !ok || !resultOK || r.NotComputed != "" || len(r.Scalars) != 1 || r.Scalars[0].Value != 50 {
		t.Fatalf("independent block did not run: %+v", v)
	}
	v, _ = rep.Output("paths/sba/block=wl")
	if r, ok := v.(*Result); !ok || r.NotComputed == "" {
		t.Fatalf("missing overlay was silently valued: %+v", v)
	}
}

func TestSemanticMissingPathIdentityAndOtherErrors(t *testing.T) {
	makeStep := func(dir string) *fstep {
		return &fstep{p: &plan.Plan{Dir: dir}, s: &plan.Step{Kind: plan.KindRun, Run: &plan.RunStep{AssetOverlay: []string{filepath.Join(dir, "overlay.yaml")}}}}
	}
	a, err := semanticMemberStep(makeStep(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	b, err := semanticMemberStep(makeStep(t.TempDir()))
	if err != nil || string(a) != string(b) || !strings.Contains(string(a), "file_absent") {
		t.Fatalf("missing path includes unstable work root: %s / %s / %v", a, b, err)
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "overlay.yaml"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := semanticMemberStep(makeStep(dir)); err == nil {
		t.Fatal("swallowed a non-missing file I/O error")
	}
}
