package runner

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/layout"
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
	Name    string
	Files   []assets.RolledFile
	Classes []RolledAssetClass
}

// RolledAssetClass holds the ordinary roll for one original holdings input.
type RolledAssetClass struct {
	Input assets.FileInfo
	Files []assets.RolledFile
	Empty bool
}

func rolledHoldingsFrom(sh shared, pls []*preparedLine, totals []*projection.Aggregate, statements []*financials.Statement, t int, dir string, result *RollResult, byClass bool) ([]rolledFile, error) {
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
	var usedIDs map[string]bool
	if byClass {
		usedIDs = make(map[string]bool, len(sh.finCfg.Assets.Bonds))
		for _, b := range sh.finCfg.Assets.Bonds {
			usedIDs[b.ID] = true
		}
	}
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
					if byClass && h.Portfolio == assets.PortfolioReinvestment {
						h.ID = rolledPurchaseID(usedIDs, name, h.ID)
					}
					cp.Holdings = append(cp.Holdings, h)
				}
			}
			ar := *sr.Result
			ar.Snapshots = []assets.Snapshot{cp}
			if byClass {
				classes, err := rolledAssetClasses(sr.Assets, &ar, cp, name, t)
				if err != nil {
					return nil, fmt.Errorf("segment %s portfolio %s: %w", pool.name, name, err)
				}
				seg.Portfolios = append(seg.Portfolios, RolledPortfolio{Name: name, Classes: classes})
				for i, c := range classes {
					for _, f := range c.Files {
						out = append(out, rolledFile{filepath.Join(dir, pool.name, name, fmt.Sprint(i), f.Name), f.Body})
					}
				}
				continue
			}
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

// ErrBuiltinLayoutRoll refuses the roll of holdings read through a built-in
// layout: a rolled file needs a layout file of its own to be read through.
var ErrBuiltinLayoutRoll = errors.New("holdings read through a built-in layout are not rolled forward")

// rolledAssetClasses partitions the held state using the already-loaded
// holdings inputs. In particular, CLO and ABS have the same record type
// but must keep their own source and class assumptions.
func rolledAssetClasses(cfg *assets.Config, ar *assets.Result, snap assets.Snapshot, portfolio string, t int) ([]RolledAssetClass, error) {
	var dest []RolledAssetClass
	purchases := -1
	fileIndex := map[string]int{}
	for _, p := range cfg.Pool.Portfolios {
		if p.Name != portfolio {
			continue
		}
		for _, f := range p.Files {
			if f.Role != "holdings" {
				continue
			}
			switch f.Record {
			case assets.RecordBondHoldings:
				if purchases < 0 {
					purchases = len(dest)
				}
			case assets.RecordMortgageHoldings, assets.RecordStructuredHoldings:
			case assets.RecordPrincipalSchedule, assets.RecordBondCallSchedule, assets.RecordMortgagePenalties:
				continue
			default:
				if layout.Builtin(f.Layout) {
					return nil, fmt.Errorf("%s: %w", f.File, ErrBuiltinLayoutRoll)
				}
				return nil, fmt.Errorf("cannot place a rolled %s input", f.Record)
			}
			fileIndex[f.File] = len(dest)
			dest = append(dest, RolledAssetClass{Input: f})
		}
	}
	rows := make([][]assets.HoldingRow, len(dest))
	for _, h := range snap.Holdings {
		i := purchases
		if h.Portfolio != assets.PortfolioReinvestment {
			var ok bool
			i, ok = fileIndex[cfg.HoldingFile(h.ID)]
			if !ok {
				return nil, fmt.Errorf("holding %s has no original holdings input", h.ID)
			}
		}
		if i < 0 {
			return nil, fmt.Errorf("reinvestment holding %s has no bond holdings input", h.ID)
		}
		rows[i] = append(rows[i], h)
	}
	for i := range dest {
		snap.Holdings = rows[i]
		cp := *ar
		cp.Snapshots = []assets.Snapshot{snap}
		files, err := assets.RolledClassHoldings(&cp, t, dest[i].Input.Record)
		if err != nil {
			return nil, err
		}
		dest[i].Files = files
		dest[i].Empty = len(rows[i]) == 0
	}
	return dest, nil
}

// Keep a purchase's usual ID when it is free. Investment strategies use
// the same template names and months in different accounts, so scope an
// otherwise-colliding ID to the destination portfolio. An in-force ID
// can have any spelling; reserve those IDs before allocating purchases.
func rolledPurchaseID(used map[string]bool, portfolio, id string) string {
	if used[id] {
		base := portfolio + "/" + id
		id = base
		for i := 2; used[id]; i++ {
			id = base + "/" + strconv.Itoa(i)
		}
	}
	used[id] = true
	return id
}
