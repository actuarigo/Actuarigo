package compile

import (
	"context"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// HeldSource is the holdings a basis's asset solve of a block starts from:
// its holdings filter (nil: every holding), or why the filter cannot be read.
type HeldSource struct {
	Filter *assets.HoldingsFilter
	Why    string
}

// heldSources is shared by the compiler's graph expanders. Its lock covers
// the map and the read-modify-write that detects conflicting sources.
type heldSources struct {
	mu      sync.Mutex
	byBasis map[string]map[string]HeldSource
}

// recordHeldSource notes the holdings a block's solve starts from. Two solves
// of one block on different holdings leave its account ambiguous.
func (c *compiler) recordHeldSource(basis, block string, filter *assets.HoldingsFilter, why string) {
	h := &c.heldFrom
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.byBasis == nil {
		h.byBasis = map[string]map[string]HeldSource{}
	}
	if h.byBasis[basis] == nil {
		h.byBasis[basis] = map[string]HeldSource{}
	}
	src := HeldSource{Filter: filter, Why: why}
	if prior, ok := h.byBasis[basis][block]; ok && (prior.Why != why || filterText(prior.Filter) != filterText(filter)) {
		src = HeldSource{Why: fmt.Sprintf("the solves of block %s start from different holdings", block)}
	}
	h.byBasis[basis][block] = src
}

func (h *heldSources) source(basis, block string) HeldSource {
	if h == nil {
		return HeldSource{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.byBasis[basis][block]
}

// HeldAccount is a standalone block's account for its deficit: the holdings
// its basis's asset solve starts from (an SBA block's eligible holdings) at
// dirty value plus its standalone cash, or with no solve with assets every
// holding. A reason is returned when the account cannot be read.
func HeldAccount(model *runner.Model, req Requirements, basis, block string) (float64, string) {
	return heldAccount(model, req.heldFrom, basis, block)
}

func heldAccount(model *runner.Model, sources *heldSources, basis, block string) (float64, string) {
	a, why := blockAccount(model, sources, basis, block)
	if why != "" {
		return 0, why
	}
	if other, what := sharedAccount(model, sources, basis, block, a); other != "" {
		return 0, fmt.Sprintf("blocks %s and %s are each valued on their own, but both count the same assets (%s): give each block its own assets: deficit not computed", block, other, what)
	}
	return a.Value, ""
}

func blockAccount(model *runner.Model, sources *heldSources, basis, block string) (runner.Account, string) {
	src := sources.source(basis, block)
	if src.Why != "" {
		return runner.Account{}, fmt.Sprintf("actual assets for block %s are unavailable: %s: deficit not computed", block, src.Why)
	}
	a, err := model.BlockAccount(block, src.Filter)
	if err != nil {
		return runner.Account{}, fmt.Sprintf("actual assets for block %s are unavailable: %v: deficit not computed", block, err)
	}
	return a, ""
}

// sharedAccount is another standalone block of block's legal entity whose
// account counts some of the same assets as a (the same segment, or a holding
// both keep), and what they share; "" when none does. Each standalone block's
// account is its own, so a shared one would credit the same assets twice.
func sharedAccount(model *runner.Model, sources *heldSources, basis, block string, a runner.Account) (string, string) {
	st := model.Structure()
	if st == nil {
		return "", ""
	}
	entity := ""
	for _, b := range st.Blocks {
		if b.Name == block {
			entity = b.Entity
		}
	}
	for _, b := range st.Blocks {
		if b.Name == block || b.Entity != entity || b.Fungibility != projection.FungibilityStandalone {
			continue
		}
		o, why := blockAccount(model, sources, basis, b.Name)
		if why != "" {
			continue
		}
		if o.Segment == a.Segment {
			return b.Name, "segment " + a.Segment
		}
		for _, h := range o.Holdings {
			if slices.Contains(a.Holdings, h) {
				return b.Name, "holding " + h
			}
		}
	}
	return "", ""
}

// standaloneDeficitsNode compares each standalone requirement with its own
// actual assets: the holdings the block's solve starts from (HeldAccount).
// Pooled requirements do not create standalone deficits. The plan declares
// the requirement (EBS uses BEL plus LapC, excluding RM).
func (c *compiler) standaloneDeficitsNode(fs *fstep, id, entity string, of, deps []string, emit emitter) (string, error) {
	held := map[string]float64{}
	var blocks []string
	var unavailable string
	if st := c.model.Structure(); st != nil {
		for _, block := range st.Blocks {
			if block.Entity != entity || block.Fungibility != projection.FungibilityStandalone {
				continue
			}
			blocks = append(blocks, block.Name)
			value, why := heldAccount(c.model, &c.heldFrom, fs.b.name, block.Name)
			if why != "" {
				unavailable = why
				continue
			}
			held[block.Name] = value
		}
	}
	// Only the standalone blocks' requirements are read: a pooled block's
	// requirement creates no standalone deficit, so its missing input does not
	// hide one that can be calculated. The pooled block's own result stays
	// missing, and the close still waits on it.
	of = standaloneOf(of, blocks)
	// Requirements vary independently of held assets across ladder rungs.
	// Leave this cheap evaluation unkeyed so equal accounts never alias them.
	return emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		if len(blocks) == 0 {
			return &Result{}, nil
		}
		if unavailable != "" {
			return &Result{NotComputed: unavailable}, nil
		}
		r := collect(in, of)
		if r.NotComputed != "" {
			return r, nil
		}
		return StandaloneDeficits(fs.id, fs.b.name, blocks, held, r), nil
	}})
}

// standaloneOf is of without the requirements of blocks not in standalone:
// an id naming a member block=<name> is kept only for a standalone block; an
// id naming no block is kept.
func standaloneOf(of, standalone []string) []string {
	var out []string
	for _, id := range of {
		_, member, ok := strings.Cut(path.Base(id), "block=")
		if ok && !slices.Contains(standalone, member) {
			continue
		}
		out = append(out, id)
	}
	return out
}

// StandaloneDeficits evaluates already-composed requirements for known standalone
// blocks against their actual assets. Missing facts remain unavailable.
func StandaloneDeficits(name, basis string, blocks []string, held map[string]float64, r *Result) *Result {
	if r == nil {
		return &Result{NotComputed: "the standalone asset requirement is unavailable: deficit not computed"}
	}
	if r.NotComputed != "" {
		return &Result{NotComputed: r.NotComputed}
	}
	requirements := map[string]float64{}
	for _, scalar := range r.Scalars {
		requirements[scalar.Owner] += scalar.Value
	}
	out := &Result{Held: held}
	for _, block := range blocks {
		requirement, ok := requirements[block]
		if !ok {
			return &Result{NotComputed: fmt.Sprintf("block %s has no complete asset requirement: deficit not computed", block)}
		}
		actual, available := held[block]
		if !available {
			return &Result{NotComputed: fmt.Sprintf("block %s has no actual assets: deficit not computed", block)}
		}
		deficit := math.Max(requirement-actual, 0)
		out.Scalars = append(out.Scalars, runner.Scalar{Name: name, Level: runner.LevelBlock, Owner: block, Value: deficit})
		if deficit > 0 {
			out.Information = append(out.Information, fmt.Sprintf("%s · %s: block %s needs %.2f more than its account holds", basis, name, block, deficit))
		}
	}
	return out
}
