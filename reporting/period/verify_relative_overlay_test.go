package period

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestVerifyEBSWithRelativePlanFile(t *testing.T) {
	model, _, dir := ebsFixture(t)
	// The optional model overlay is absent. The shipped EBS rules still apply.
	setupFile := filepath.Join(dir, "reporting", "setup.yaml")
	write(t, setupFile, strings.Replace(readText(t, setupFile), "  sba_asset_rules: sba_asset_rules.yaml\n", "", 1))
	if err := os.Remove(filepath.Join(dir, "reporting", "sba_asset_rules.yaml")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	model.Projection = filepath.Base(model.Projection)
	settings, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(settings, "")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.IsAbs(setup.Periods) {
		t.Fatal("expected relative close folder as with a relative command-line model")
	}
	folder := open(t, setup, model)
	ctx := context.Background()
	p, err := folder.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(ctx)
	if err != nil || len(run.Open) != 0 || len(run.Failed) != 0 {
		t.Fatalf("EBS run %+v: %v", run, err)
	}
	if err := p.Sign("tester"); err != nil {
		t.Fatal(err)
	}
	verified, err := folder.Verify(ctx, p.Date)
	if err != nil {
		t.Fatal(err)
	}
	if verified.Files == 0 || len(verified.Differ) != 0 {
		t.Fatalf("signed close did not reproduce: %+v", verified)
	}
	t.Logf("Check reproduced %d files", verified.Files)
}
