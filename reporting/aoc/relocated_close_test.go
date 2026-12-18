package aoc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
)

func TestEBSNextCloseAfterModelCopy(t *testing.T) {
	t.Run("packaged_layout", func(t *testing.T) { nextAfterModelCopy(t, false) })
	t.Run("already_open", func(t *testing.T) { nextAfterModelCopy(t, true) })
}

func nextAfterModelCopy(t *testing.T, alreadyOpen bool) {
	t.Helper()
	ctx := context.Background()
	folder, model, source := ebsChain(t, false)
	// Use the shipped EBS plan without a scenario-based solve: this test
	// exercises moving the signed snapshot, not the choice of valuation method.
	setupPath := filepath.Join(source, "reporting", "setup.yaml")
	write(t, setupPath, strings.Replace(ebsRead(t, setupPath),
		"bel_method: {default: standard, blocks: {deal_7: sba}}", "bel_method: standard", 1))
	if alreadyOpen {
		// Keeping carried groups exercises the case where a pre-created
		// close reads the prior groups at their new path in the copy.
		groups := write(t, filepath.Join(source, "opening-groups.csv"), "rules,line,id,unit,formed,basis\n")
		model.Files["groups"] = []string{groups}
	}
	first, err := folder.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if run, err := first.Run(ctx); err != nil || len(run.Open) != 0 || len(run.Failed) != 0 {
		t.Fatalf("first close: %+v, %v", run, err)
	}
	if err := first.Sign("EBS relocation test"); err != nil {
		t.Fatal(err)
	}
	signature, err := first.Signed()
	if err != nil || signature == "" {
		t.Fatalf("signed first close: %q, %v", signature, err)
	}

	root, sourceRoot := t.TempDir(), filepath.Join(source, "../../..")
	dest := filepath.Join(root, "config")
	const nextDate = "2026-04-30"
	if alreadyOpen {
		delete(model.Files, "groups")
		ebsChange(t, source)
		if _, err := folder.New(model, nextDate, first.Date); err != nil {
			t.Fatal(err)
		}
		// Copy the open close and keep the live model's layout unchanged.
		dest = filepath.Join(root, "testdata", "reporting", "ebs")
		if err := os.CopyFS(root, os.DirFS(sourceRoot)); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := os.CopyFS(dest, os.DirFS(source)); err != nil {
			t.Fatal(err)
		}
		// As in the packaged starter, shared tables are now beside the model.
		// The earlier close was signed on the repository paths, three levels up.
		table := "tables/USA_Mortality/2015_preneed_basic_alb.csv"
		copyFile(t, filepath.Join(sourceRoot, table), filepath.Join(root, table))
		for _, file := range []string{"fda.yaml", "spia.yaml", "term.yaml", "wl.yaml"} {
			p := filepath.Join(dest, file)
			write(t, p, strings.ReplaceAll(ebsRead(t, p), "../../../tables/", "../tables/"))
		}
		ebsChange(t, dest)
	}
	if err := os.RemoveAll(sourceRoot); err != nil {
		t.Fatal(err)
	}

	proj := filepath.Join(dest, "projection.yaml")
	set, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	folder, err = period.Open(setup, proj, period.Options{Version: "test", Workers: 1, Ladder: Runner{}})
	if err != nil {
		t.Fatal(err)
	}
	var next *period.Period
	if alreadyOpen {
		next, err = folder.Get(nextDate)
	} else {
		model.Projection = proj
		model.Financials = filepath.Join(dest, "financials.yaml")
		model.Files["market"] = []string{filepath.Join(dest, "reporting", "market.yaml")}
		next, err = folder.New(model, nextDate, first.Date)
	}
	if err != nil {
		t.Fatal(err)
	}
	run, err := next.Run(ctx)
	if err != nil || len(run.Open) != 0 || len(run.Failed) != 0 {
		t.Fatalf("second close after copy: %+v, %v", run, err)
	}
	movements, err := next.ReadMovements(period.ReadbackOptions{})
	if err != nil || movements == nil || !movements.Available {
		t.Fatalf("second close's analysis of change: %+v, %v", movements, err)
	}
	copied, err := folder.Get(first.Date)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := copied.Signed(); err != nil || got != signature {
		t.Fatalf("copied prior's signature changed: %q, want %q, %v", got, signature, err)
	}
	if got, err := period.Hash(copied.Dir); err != nil || got != signature {
		t.Fatalf("copied prior's signed files changed: %q, want %q, %v", got, signature, err)
	}
}
