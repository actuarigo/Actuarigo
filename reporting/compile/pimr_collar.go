package compile

// The allocated interest maintenance reserve in a VM-20 collar (VM-20
// 7.D.3, with 4.A and 5.F; finding group 45, LIM-VMS-002). The minimum
// reserve deducts each exclusion test group's allocated PIMR (the
// valuation's us_stat: vm20: amounts) from its DR and SR, split to its
// categories by net premium reserve (vm20Group). The collar a solve's
// starting assets are funded to measures the same way: the starting
// assets less the solve's part of the PIMR within the collar about the
// reserve less it (assets.Collar.PIMR). A solve's part, split as the
// reserves are (owner, 2026-12-09):
//
//   - a solve of a whole group (a unit of the groups' expansion): the
//     group's PIMR;
//   - a solve of one category of a group (split: category): the group's
//     PIMR × the category's NPR / the group's, the NPRs read from the step
//     the collar's upper_at_least names (the categories' own nodes);
//   - a pool of an elected subgroup: each group's PIMR × the NPR of the
//     group's records in the pool / the group's, summed;
//
// equal shares by category when the group's NPR sums to zero or less, as
// runner.Allocate's fallback in vm20Group. The NPR is the solve's basis's:
// gross before reinsurance, the policy minimum NPR after. A solve with a
// stated amount (no collar), or a category solve whose collar names no
// upper_at_least step, takes none.

import (
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
)

// pimrRead is a solve block's read of its allocated PIMR.
type pimrRead struct {
	amount float64 // the group's allocated PIMR; 0: none
	group  string
	// self and all are, for a category unit, its own NPR node and every
	// category of the group's (the upper_at_least step's), nil for a whole
	// group's unit, whose part is its records' share of its upper_at_least
	// nodes (every record: the whole group).
	self, all []string
	cats      int // the group's categories, for equal shares
}

// pimrReads is fs's block's PIMR read in unit u.
func (c *compiler) pimrReads(fs *fstep, block string, u *unitCtx) pimrRead {
	mc := fs.modeled
	if mc == nil || u == nil || mc.amount.given || fs.scope.chapter == "" || fs.s.Run == nil || fs.s.Run.Solve == nil || fs.s.Run.Solve.Target != "collar" {
		return pimrRead{}
	}
	ch, ok := c.setup.USStat.Chapters[fs.scope.chapter]
	if !ok {
		return pimrRead{}
	}
	group, cat := u.name, ""
	if e := c.expanders[expanderKey(fs)]; e != nil && e.groupStep != nil && e.groupStep.s.Derived.Args["split"] == SplitByCategory {
		if i := strings.LastIndex(group, "/"); i > 0 {
			group, cat = group[:i], group[i+1:]
		}
	}
	a := ch.Amounts[group]
	if a.PIMR == 0 {
		return pimrRead{}
	}
	p := pimrRead{amount: a.PIMR, group: group, cats: 1}
	if cat == "" {
		return p
	}
	if mc.upper.ref == "" || u.all == nil {
		return pimrRead{}
	}
	p.self, _ = c.depsOne(fs, "block="+block, mc.upper.ref, u.name)
	p.cats = 0
	for _, o := range u.all.units {
		rest, ok := strings.CutPrefix(o.name, group+"/")
		if !ok || rest == "" || strings.Contains(rest, "/") {
			continue
		}
		ids, _ := c.depsOne(fs, "block="+block, mc.upper.ref, o.name)
		p.all = append(p.all, ids...)
		p.cats++
	}
	if len(p.self) == 0 || len(p.all) == 0 {
		return pimrRead{}
	}
	return p
}

// pimrKey is the text a collar solve's key gains for its allocated PIMR in
// unit u, "" for none.
func (c *compiler) pimrKey(fs *fstep, u *unitCtx) string {
	p := c.pimrReads(fs, "", u)
	if p.amount == 0 {
		return ""
	}
	return "allocated pimr " + p.group + " " + strconv.FormatFloat(p.amount, 'g', -1, 64)
}

// allocatedPIMR is the PIMR the solve over blocks takes (see the top of
// this file), or why it cannot be read.
func allocatedPIMR(in rungraph.Inputs, blocks []solveBlockRun, gross bool) (float64, string) {
	basis := VM20Post
	if gross {
		basis = VM20Pre
	}
	type acc struct {
		p       pimrRead
		whole   bool
		records map[string]map[string]bool
		upper   []string
	}
	byGroup := map[string]*acc{}
	var order []string
	for _, b := range blocks {
		if b.pimr.amount == 0 {
			continue
		}
		a := byGroup[b.pimr.group]
		if a == nil {
			a = &acc{p: b.pimr}
			byGroup[b.pimr.group] = a
			order = append(order, b.pimr.group)
		}
		a.p.cats = max(a.p.cats, b.pimr.cats)
		if b.pimr.self != nil {
			continue // a category's nodes are the unit's, whatever the block
		}
		a.upper = append(a.upper, b.upperIDs...)
		if b.records == nil {
			a.whole = true
			continue
		}
		if a.records == nil {
			a.records = map[string]map[string]bool{}
		}
		for line, ids := range b.records {
			if a.records[line] == nil {
				a.records[line] = map[string]bool{}
			}
			for id := range ids {
				a.records[line][id] = true
			}
		}
	}
	total := 0.0
	for _, g := range order {
		a := byGroup[g]
		self, all := a.p.self, a.p.all
		var kept map[string]map[string]bool
		switch {
		case self != nil:
		case a.whole:
			total += a.p.amount
			continue
		default:
			self, all, kept = a.upper, a.upper, a.records
		}
		x, why := nprOf(in, self, basis, kept)
		if why != "" {
			return 0, why
		}
		n, why := nprOf(in, all, basis, nil)
		if why != "" {
			return 0, why
		}
		share := 1 / float64(max(a.p.cats, 1))
		if n > 0 {
			share = x / n
		}
		total += a.p.amount * share
	}
	return total, ""
}

// nprOf is the NPR of the nodes ids on basis (nprParts), over the records
// kept alone (line → record; nil every record).
func nprOf(in rungraph.Inputs, ids []string, basis string, kept map[string]map[string]bool) (float64, string) {
	sum := 0.0
	for _, d := range dedup(resolveIDs(in, append([]string(nil), ids...))) {
		r, why := result(in[d])
		if why != "" {
			return 0, why
		}
		if r == nil {
			continue
		}
		if kept != nil {
			for _, v := range r.Records {
				if !kept[v.Line][v.ID] {
					continue
				}
				x := v.Gross
				if basis == VM20Post {
					x = v.Value
				}
				sum += x
			}
			continue
		}
		nprParts(r, basis, func(_ string, x float64, _ *float64) { sum += x })
	}
	return sum, ""
}
