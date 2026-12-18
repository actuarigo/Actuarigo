package compile

// One block, several methods (US2b §5, P3; VM-20 7.D.2): a block whose
// records fall in more than one chapter of the basis's rule table splits its
// segment's starting assets between them before any solve. The split is a
// node per such block at the basis's level (the derived function
// asset_split): each chapter's share, by the valuation file's driver
// (us_stat: asset_split:). A chapter's solve scales the holdings it starts
// from by its share (asset_split.<chapter>, a block scalar), as a collar
// scales them; no chapter computes its own. A block of one chapter's
// records is not split (share 1, no node: build leaves the member out).

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
)

// ChapterReserveBalance is the balance a chapter's block reserve is written
// under (the basis's close step writes <chapter>_reserve): the opening the
// statutory_reserve driver reads.
func ChapterReserveBalance(chapter string) string { return chapter + "_reserve" }

// SplitShares are each chapter's share of drivers' total, in the chapters'
// order; a total of zero or less shares equally (said by the caller).
func SplitShares(drivers []float64) (shares []float64, equal bool) {
	total := 0.0
	for _, d := range drivers {
		total += d
	}
	shares = make([]float64, len(drivers))
	for i, d := range drivers {
		if total > 0 {
			shares[i] = d / total
		} else {
			shares[i] = 1 / float64(len(drivers))
		}
	}
	return shares, total <= 0
}

// splitMember reports whether block b is split: its records fall in two or
// more chapters of the basis's rule table.
func (c *compiler) splitMember(fs *fstep, b projection.Block) bool {
	return len(c.blockChapters(fs.b, b)) > 1
}

// assetSplitNode is the asset_split node of block member m.
func (c *compiler) assetSplitNode(fs *fstep, m, id string, deps []string, emit emitter) (string, error) {
	t, err := c.methods(fs.b)
	if err != nil {
		return "", err
	}
	_, blk := MemberOwner(m)
	var block projection.Block
	if st := c.model.Structure(); st != nil {
		for _, b := range st.Blocks {
			if b.Name == blk {
				block = b
			}
		}
	}
	if t == nil || block.Name == "" {
		c.requireInput(fs, "asset_split values a block of a basis with a methods table (per: block)")
		return emit(missingNode(id, fs.missing))
	}
	chapters := c.blockChapters(fs.b, block)
	split := c.setup.USStat.AssetSplit
	driver, notes := split.Driver, []string(nil)
	if driver == "" {
		driver = reporting.SplitStatutoryReserve
	}
	var spots []float64
	switch driver {
	case reporting.SplitPVLiability:
		if split.Curve == "" {
			notes = append(notes, "The asset split's curve is blank, so the split is by opening statutory reserve.")
			driver = reporting.SplitStatutoryReserve
			break
		}
		snap, _, why := c.snapshot("the asset split's curve " + split.Curve)
		if why == "" {
			if nc, err := snap.Curve(split.Curve); err != nil {
				why = fmt.Sprintf("the asset split's curve %s is not in the close's curves file", split.Curve)
			} else if spots, err = nc.SpotsTo(c.model.Settings().HorizonYears * 12); err != nil {
				why = fmt.Sprintf("the asset split's curve %s: %v", split.Curve, err)
			}
		}
		if why != "" {
			notes = append(notes, why+", so the split is by opening statutory reserve.")
			driver = reporting.SplitStatutoryReserve
		}
	case reporting.SplitSpecified:
		given := false
		for _, ch := range chapters {
			if split.Shares[ch] > 0 {
				given = true
			}
		}
		if !given {
			notes = append(notes, "No share is given for this block's methods, so the split is by opening statutory reserve.")
			driver = reporting.SplitStatutoryReserve
		}
	}
	// Each chapter's records of the block, on each line's own basis: the
	// legacy reserve a first close reads, and the liability cash flows.
	lcf := map[string][]string{}
	var all []string
	if driver != reporting.SplitSpecified {
		for _, ch := range chapters {
			cp := *fs
			cp.scope = fs.scope.intersect(scope{chapter: ch, methods: t})
			runs, err := c.lcfRuns(&cp, m, nil, "")
			if err != nil {
				return "", err
			}
			seen := map[string]bool{}
			for _, lr := range runs {
				if seen[lr.r.Line] {
					continue // one scenario a line: the reserve and a deterministic PV
				}
				seen[lr.r.Line] = true
				lid, err := c.emitLCF(&cp, lr, emit)
				if err != nil {
					return "", err
				}
				lcf[ch] = append(lcf[ch], lid)
				all = append(all, lid)
			}
		}
	}
	// The statutory_reserve driver's openings: each chapter's block reserve
	// in the prior close's balances, read inside the split's own node (one
	// read per chapter, so a chapter with none is told apart). A chapter
	// with none (a first close) reads its records' legacy reserve: the
	// declared fallback, said once, never a node left not computed (which
	// a close would list as a requirement).
	opening := map[string]RunFunc{}
	if driver == reporting.SplitStatutoryReserve && c.in.Balances != nil {
		for _, ch := range chapters {
			name := ChapterReserveBalance(ch)
			if _, run, why := c.in.Balances.Read(BalancesRead{Basis: fs.b.name, Step: fs.id, Member: m, Names: []string{name}}); why == "" {
				opening[ch] = run
			}
		}
	}
	name := fs.id
	labels := t.decl
	return emit(rungraph.Node{ID: id, Deps: dedup(append(slices.Clone(deps), all...)), Run: func(ctx context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		out := &Result{Notes: slices.Clone(notes), Information: slices.Clone(notes)}
		values := make([]float64, len(chapters))
		var first []string
		for i, ch := range chapters {
			switch driver {
			case reporting.SplitSpecified:
				values[i] = split.Shares[ch]
				continue
			case reporting.SplitStatutoryReserve:
				if read, ok := opening[ch]; ok {
					o, err := read(ctx, nil)
					if err != nil {
						return nil, err
					}
					if r, why := result(o); why == "" && r != nil && len(r.Scalars) > 0 {
						for _, s := range r.Scalars {
							values[i] += s.Value
						}
						continue
					}
				}
				first = append(first, labels.Label(ch))
			}
			for _, d := range lcf[ch] {
				r, why := result(in[d])
				if why != "" {
					return &Result{NotComputed: why}, nil
				}
				if driver == reporting.SplitPVLiability {
					pv, err := PVAtCurve(signedCashFlows(r.Line.NetCashFlows(), -1), spots)
					if err != nil {
						return nil, err
					}
					values[i] += pv
				} else {
					values[i] += r.Line.Total().OpeningReserve
				}
			}
		}
		if len(first) > 0 {
			line := fmt.Sprintf("Block %s has no opening statutory reserve of %s from a prior close: its contracts' legacy reserve stands in for the starting asset split.", blk, strings.Join(first, ", "))
			out.Notes = append(out.Notes, line)
			out.Information = append(out.Information, line)
		}
		shares, equal := SplitShares(values)
		if equal {
			out.Notes = append(out.Notes, "The split's drivers total zero or less, so the block's starting assets are shared equally.")
		}
		out.Notes = append(out.Notes, "Split by "+splitDriverLabel(driver)+".")
		for i, ch := range chapters {
			out.Scalars = append(out.Scalars, runner.Scalar{Name: name + "." + ch, Level: runner.LevelBlock, Owner: blk, Value: shares[i]})
			out.Notes = append(out.Notes, fmt.Sprintf("%s: %.17g, share %.17g", labels.Label(ch), values[i], shares[i]))
		}
		return out, nil
	}})
}

func splitDriverLabel(driver string) string {
	switch driver {
	case reporting.SplitPVLiability:
		return "each method's present value of the block's net liability outgo"
	case reporting.SplitSpecified:
		return "the shares given"
	}
	return "each method's opening statutory reserve"
}
