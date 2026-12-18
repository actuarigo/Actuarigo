//go:build audit

package gui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

func TestAuditPortfolioCacheStale(t *testing.T) {
	s, dir := almModel(t)
	first := listOf(t, s).Portfolios[0]
	t.Logf("projection A: errors=%v warnings=%v", first.Errors, first.Warnings)

	b := filepath.Join(dir, "later.yaml")
	os.WriteFile(b, []byte("extends: projection.yaml\nvaluation_date: 2045-12-31\n"), 0o644)
	rf, _ := runner.LoadRunFile(s.prefs.RunFile)
	rf.Projection = b
	runner.SaveRunFile(s.prefs.RunFile, rf)
	if got := s.runSettings(); got == nil || got.ValuationDate.Year() != 2045 {
		t.Fatalf("projection B does not load: %v", got)
	}
	cached := listOf(t, s).Portfolios[0]

	portfolioCache.Lock()
	portfolioCache.m = map[string]*portfolioEntry{}
	portfolioCache.Unlock()
	fresh := listOf(t, s).Portfolios[0]
	t.Logf("projection B, cached: errors=%v warnings=%v", cached.Errors, cached.Warnings)
	t.Logf("projection B, fresh:  errors=%v warnings=%v", fresh.Errors, fresh.Warnings)
	if len(cached.Errors) != len(fresh.Errors) || len(cached.Warnings) != len(fresh.Warnings) {
		t.Errorf("the page shows projection A's check while B is current")
	}
}
