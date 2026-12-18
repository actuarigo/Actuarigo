package runner

import (
	"fmt"
	"slices"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/projection"
)

// FilteredHoldings reads a block's starting segment through the same loader as
// SolveBlock, without projecting liabilities or assets.
func (m *Model) FilteredHoldings(block string, filter *assets.HoldingsFilter) (assets.HoldingSelection, error) {
	if st := m.Structure(); st != nil {
		for i := range st.Blocks {
			if st.Blocks[i].Name == block {
				cfg, _, err := segmentHoldings(m.sh, &st.Blocks[i])
				if err != nil {
					return assets.HoldingSelection{}, err
				}
				_, selected, err := cfg.FilterHoldings(filter)
				return selected, err
			}
		}
	}
	return assets.HoldingSelection{}, fmt.Errorf("block %s is not in the model structure", block)
}

// SegmentPortfolios are the portfolios a block's solve reads: its
// segment's, by the same lookup as SolveBlock (blockSegment), without
// loading them. A block not in the structure, or a segment the solve
// cannot read, is an error.
func (m *Model) SegmentPortfolios(block string) ([]string, error) {
	if st := m.Structure(); st != nil {
		for i := range st.Blocks {
			if st.Blocks[i].Name == block {
				seg, err := blockSegment(m.sh, &st.Blocks[i])
				if err != nil {
					return nil, err
				}
				return slices.Clone(seg.Portfolios), nil
			}
		}
	}
	return nil, fmt.Errorf("block %s is not in the model structure", block)
}

// OverlayRefusal applies the asset rules ov to a block's starting segment,
// through the same loader as SolveBlock and the same Overlay.Apply, on a
// copy, without projecting liabilities or assets: the refusal a solve of
// the block would meet, nil for none. Only the rules' refusal is
// answered: a block not in the structure, or a segment or portfolio that
// does not load, is nil (not the rules' doing; the run names it). Nothing
// is kept or changed.
func (m *Model) OverlayRefusal(block string, ov *assets.Overlay) error {
	if st := m.Structure(); st != nil {
		for i := range st.Blocks {
			if st.Blocks[i].Name != block {
				continue
			}
			cfg, _, err := segmentHoldings(m.sh, &st.Blocks[i])
			if err != nil {
				return nil
			}
			_, err = ov.Apply(cfg)
			return err
		}
	}
	return nil
}

// HeldAssets reads a block's actual starting holdings at dirty market value
// (market value plus accrued interest, as the solve's starting value), plus
// its standalone account cash. With a filter it keeps the holdings the solve
// keeps (BlockSolve.HoldingsFilter, through the same FilterHoldings): the
// solve's own starting position before scaling. A nil filter keeps every
// holding. It never overlays, scales or solves the portfolio.
func (m *Model) HeldAssets(block string, filter *assets.HoldingsFilter) (float64, error) {
	a, err := m.BlockAccount(block, filter)
	return a.Value, err
}

// Account is a block's actual starting account (HeldAssets): its value, the
// segment it is read from and the ids of the holdings it keeps.
type Account struct {
	Value    float64
	Segment  string
	Holdings []string
}

// BlockAccount is HeldAssets with the segment and holdings it read, so two
// blocks that would each take credit for the same assets can be told apart.
func (m *Model) BlockAccount(block string, filter *assets.HoldingsFilter) (Account, error) {
	if st := m.Structure(); st != nil {
		for i := range st.Blocks {
			b := &st.Blocks[i]
			if b.Name != block {
				continue
			}
			cfg, seg, err := segmentHoldings(m.sh, b)
			if err != nil {
				return Account{}, err
			}
			if cfg, _, err = cfg.FilterHoldings(filter); err != nil {
				return Account{}, err
			}
			a := Account{Segment: seg.Name, Holdings: make([]string, 0, len(cfg.Bonds))}
			for j := range cfg.Bonds {
				a.Value += cfg.Bonds[j].MarketValue + cfg.Bonds[j].AccruedInterest()
				a.Holdings = append(a.Holdings, cfg.Bonds[j].ID)
			}
			if b.Fungibility == projection.FungibilityStandalone {
				a.Value += seg.OpeningCash
			}
			return a, nil
		}
	}
	return Account{}, fmt.Errorf("block %s is not in the model structure", block)
}
