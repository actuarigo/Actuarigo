package gui

// A strategy variant whose kind does not take a block the base sets
// (bought_assets, universe: a variant switched to Hold to maturity,
// ACT-183). The engine refuses the block even with every key in it ~, so
// the variant sets the block itself to ~, which removes it, as a feature
// switched off over a base is written (switchedoff.go).

import (
	"slices"
	"strings"
)

// strategyBlocks are the strategy file's blocks a kind may refuse whole.
var strategyBlocks = []string{"bought_assets", "universe"}

// blockBlanks are a generic save's blanked keys as written: a strategy's
// block with every key blanked is the block, once.
func blockBlanks(req docReq) []string {
	if req.Kind != docStrategy || len(req.Blanked) == 0 {
		return req.Blanked
	}
	sch, err := schemaFor(docStrategy)
	if err != nil {
		return req.Blanked
	}
	out, blanked := slices.Clone(req.Blanked), setOf(req.Blanked)
	for _, b := range strategyBlocks {
		in := func(k string) bool { return strings.HasPrefix(k, b+".") }
		whole := !slices.ContainsFunc(sch.Fields, func(f assumptionField) bool { return in(f.Key) && !blanked[f.Key] })
		if whole {
			out = append(slices.DeleteFunc(out, in), b)
		}
	}
	return out
}

// reopenBlocks is raw less the ~ of each strategy block the save no longer
// blanks whole.
func reopenBlocks(raw []byte, sch documentSchema, req docReq) ([]byte, error) {
	var keys []string
	for _, f := range sch.Fields {
		keys = append(keys, f.Key)
	}
	return offBlocksOf(raw, keys, req).reopen(raw)
}
