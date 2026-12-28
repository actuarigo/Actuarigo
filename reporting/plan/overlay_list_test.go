package plan

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A run step's asset_overlay may be a list applied in order (EB2b §1.1):
// files resolved against the plan, settings kept as names, a base's files
// rewritten through extends from another folder.
func TestAssetOverlayList(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) string {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	base := write("base/overlays/base.yaml", "format_version: 1\nasset_overlay: base\nforbid: [borrowing]\n")
	write("base/plan.yaml", `format_version: 1
regime: k
settings:
  - {name: rules, kind: file}
steps:
  - {id: b, kind: run, per: block, asset_overlay: [overlays/base.yaml, setting.rules], solve: {target: run_off}}
`)
	p, err := Load(filepath.Join(dir, "base/plan.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Steps[0].Run.AssetOverlay; !slices.Equal(got, []string{base, "setting.rules"}) {
		t.Fatalf("asset overlays %v", got)
	}
	write("other/plan.yaml", "format_version: 1\nextends: ../base/plan.yaml\nregime: k\n")
	q, err := Load(filepath.Join(dir, "other/plan.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := q.Steps[0].Run.AssetOverlay; !slices.Equal(got, []string{base, "setting.rules"}) {
		t.Fatalf("extended asset overlays %v", got)
	}
	// The same with \, as files saved on Windows can hold.
	write("base/back.yaml", `format_version: 1
regime: k
settings:
  - {name: rules, kind: file}
steps:
  - {id: b, kind: run, per: block, asset_overlay: [overlays\base.yaml, setting.rules], solve: {target: run_off}}
`)
	write("other/back.yaml", "format_version: 1\nextends: ..\\base\\back.yaml\nregime: k\n")
	if q, err = Load(filepath.Join(dir, "other/back.yaml")); err != nil {
		t.Fatal(err)
	}
	if got := q.Steps[0].Run.AssetOverlay; !slices.Equal(got, []string{base, "setting.rules"}) {
		t.Fatalf("extended asset overlays named with \\: %v", got)
	}
	write("bad/plan.yaml", "format_version: 1\nregime: k\nsteps:\n  - {id: b, kind: run, per: block, asset_overlay: [none, ../base/overlays/base.yaml], solve: {target: run_off}}\n")
	if _, err := Load(filepath.Join(dir, "bad/plan.yaml")); err == nil {
		t.Fatal("none in a list loaded")
	}
}
