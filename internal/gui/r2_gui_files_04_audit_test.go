//go:build audit

package gui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
)

func TestAuditPortfolioRejectRows(t *testing.T) {
	s, dir := almModel(t)
	rf, _ := runner.LoadRunFile(s.prefs.RunFile)
	if rf.RejectRows {
		t.Fatal("run file has reject_rows on")
	}
	hold := filepath.Join(dir, "assets", "holdings.csv")
	raw, _ := os.ReadFile(hold)
	raw = append(raw, []byte("BAD,fixed,100000,100000,100000,abc,2,2030-01-31,,,A,\n")...)
	os.WriteFile(hold, raw, 0o644)

	p := listOf(t, s).Portfolios[0]
	t.Logf("page: files[0] rows=%d accepted=%d rejected=%d, errors=%v, par=%v", p.Files[0].Rows, p.Files[0].Accepted, p.Files[0].Rejected, p.Errors, p.Par)

	// The run's own load (internal/runner/portfolios.go:115: RejectRows: o.RejectRows).
	set := s.runSettings()
	spec := assets.PoolSpec{Source: "x", ValuationDate: set.ValuationDate, RejectRows: rf.RejectRows,
		Portfolios: []assets.PortfolioSpec{{Name: p.Name, Tags: p.Tags, Assumptions: p.Assumptions,
			Classes: []assets.ClassSpec{{Name: "bonds", Type: "bonds", Holdings: assets.FileRef{File: p.Files[0].File, Layout: p.Files[0].Layout}}}}}}
	_, err := assets.LoadPool(spec, assets.LoadOptions{InterestRates: set.InterestRates})
	t.Logf("run (reject_rows %v): %v", rf.RejectRows, err)
	if err != nil && len(p.Errors) == 0 {
		t.Errorf("the run refuses the portfolio, the page shows no error")
	}
}
