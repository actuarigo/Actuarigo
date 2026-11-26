package runner

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
)

// RolledSegment contains an actual held segment's closing state. Files use
// the existing ordinary-input codec; Portfolio identifies the original role.
type RolledSegment struct {
	Name       string
	Standalone bool
	Cash       float64
	Portfolios []RolledPortfolio
}
type RolledPortfolio struct {
	Name  string
	Files []assets.RolledFile
}

func rolledHoldingsFrom(sh shared, pls []*preparedLine, totals []*projection.Aggregate, statements []*financials.Statement, t int, dir string, result *RollResult) ([]rolledFile, error) {
	if sh.finCfg == nil || sh.finCfg.Assets == nil || sh.finCfg.InvestmentIncome != financials.IncomeAssetPortfolio || len(pls) == 0 {
		return nil, nil
	}
	if sh.segments == nil {
		held := portfolioOf(statements, projection.TotalGroup)
		if held == nil {
			return nil, fmt.Errorf("rolled snapshot: the company's statement projected no asset portfolio")
		}
		files, err := assets.RolledHoldings(held, t)
		if err != nil {
			return nil, err
		}
		out := make([]rolledFile, len(files))
		for i, file := range files {
			out[i] = rolledFile{filepath.Join(dir, file.Name), file.Body}
		}
		return out, nil
	}
	var out []rolledFile
	var segments []RolledSegment
	for _, pool := range sh.segments.pools {
		if !safeRolledRole(pool.name) {
			return nil, fmt.Errorf("rolled snapshot: unsafe segment role %q", pool.name)
		}
		sr := segmentResult(statements, pool.name)
		if sr == nil || sr.Result == nil {
			return nil, fmt.Errorf("rolled snapshot: segment %s has no projected held assets", pool.name)
		}
		if err := sr.Assets.RolledSupport(); err != nil {
			return nil, fmt.Errorf("segment %s: %w", pool.name, err)
		}
		var snap *assets.Snapshot
		for i := range sr.Result.Snapshots {
			if sr.Result.Snapshots[i].Month == t {
				snap = &sr.Result.Snapshots[i]
			}
		}
		if snap == nil {
			return nil, fmt.Errorf("rolled snapshot: segment %s has no snapshot at month %d", pool.name, t)
		}
		seg := RolledSegment{Name: pool.name, Standalone: sr.Standalone, Cash: snap.Cash}
		var names []string
		for _, s := range sh.structure.Segments {
			if s.Name == pool.name {
				names = s.Portfolios
			}
		}
		if len(names) == 0 {
			return nil, fmt.Errorf("rolled snapshot: segment %s has no original portfolio role", pool.name)
		}
		for _, h := range snap.Holdings {
			if !slices.Contains(names, h.Portfolio) && h.Portfolio != assets.PortfolioReinvestment {
				return nil, fmt.Errorf("rolled snapshot: segment %s holding %s has unknown portfolio role %q", pool.name, h.ID, h.Portfolio)
			}
		}
		for _, name := range names {
			if !safeRolledRole(name) {
				return nil, fmt.Errorf("rolled snapshot: unsafe portfolio role %q", name)
			}
			cp := *snap
			cp.Holdings = nil
			for _, h := range snap.Holdings {
				if h.Portfolio == assets.PortfolioReinvestment && len(names) != 1 {
					return nil, fmt.Errorf("rolled snapshot: segment %s has reinvestment with several portfolio roles; no unique destination", pool.name)
				}
				if h.Portfolio == name || len(names) == 1 && h.Portfolio == assets.PortfolioReinvestment {
					cp.Holdings = append(cp.Holdings, h)
				}
			}
			ar := *sr.Result
			ar.Snapshots = []assets.Snapshot{cp}
			fs, err := assets.RolledHoldings(&ar, t)
			if err != nil {
				return nil, fmt.Errorf("segment %s portfolio %s: %w", pool.name, name, err)
			}
			seg.Portfolios = append(seg.Portfolios, RolledPortfolio{Name: name, Files: fs})
			for _, f := range fs {
				out = append(out, rolledFile{filepath.Join(dir, pool.name, name, f.Name), f.Body})
			}
		}
		segments = append(segments, seg)
	}
	result.Segments = segments
	return out, nil
}

func safeRolledRole(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\")
}
