package compile

// The net premium reserve the VM-20 minimum reserve holds (owner,
// 2026-12-09, reading the 2026 Valuation Manual's 3.B.5): an indexed
// universal life policy with a secondary guarantee takes the ULSG NPR
// (3.B.5) for the exclusion tests and while its group calculates a
// modeled reserve; once both of its group's modeled reserves are excluded,
// its NPR is the All Other route's (3.B.6), a second NPR run of those
// records (formula_reserve with indexed_guarantee: basic, gated on both
// tests passing). vm20_npr_held, per group, of: [npr, npr_basic], is the
// first with the second's lines put in place of the same lines' values.

import (
	"context"
	"slices"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// vm20NPRHeldFn is the function's name in the plan.
const vm20NPRHeldFn = "vm20_npr_held"

// indexedGuaranteeRuns are the runs of lines whose product's secondary
// guarantee takes 3.B.5 (projection.ProductVM20IndexedSG).
func (c *compiler) indexedGuaranteeRuns(runs []lcfRun) []lcfRun {
	indexed := map[string]bool{}
	for _, l := range c.model.Lines() {
		indexed[l.Name] = projection.ProductVM20IndexedSG(l.Product)
	}
	return slices.DeleteFunc(slices.Clone(runs), func(lr lcfRun) bool { return !indexed[lr.r.Line] })
}

func (c *compiler) vm20NPRHeldNode(fs *fstep, id string, groups [][]string, deps []string, emit emitter) (string, error) {
	if len(groups) != 2 {
		why := "vm20_npr_held reads [npr, npr after both modeled reserves are excluded] per group"
		c.requireInput(fs, why)
		n := missingNode(id, why)
		n.Deps = deps
		return emit(n)
	}
	return emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		var base, basic *Result
		for k, ids := range groups {
			for _, d := range resolveIDs(in, ids) {
				if _, ok := in[d].(rungraph.NotNeededOutput); ok {
					continue
				}
				r, why := result(in[d])
				if why != "" {
					return &Result{NotComputed: why}, nil
				}
				if k == 0 {
					base = r
				} else {
					basic = r
				}
			}
		}
		if base == nil {
			return &Result{NotComputed: "not computed: the net premium reserve is not there"}, nil
		}
		if basic == nil || len(basic.Records) == 0 {
			out := *base
			out.Scalars = slices.Clone(base.Scalars)
			for i := range out.Scalars {
				out.Scalars[i].Name = fs.id
			}
			return &out, nil
		}
		swapped := map[string]bool{}
		for _, v := range basic.Records {
			swapped[v.Line] = true
		}
		out := *base
		out.Records = slices.DeleteFunc(slices.Clone(base.Records), func(v RecordValue) bool { return swapped[v.Line] })
		out.Records = append(out.Records, basic.Records...)
		out.Scalars = slices.DeleteFunc(slices.Clone(base.Scalars), func(s runner.Scalar) bool { return swapped[s.Owner] })
		for _, s := range basic.Scalars {
			if swapped[s.Owner] {
				out.Scalars = append(out.Scalars, s)
			}
		}
		for i := range out.Scalars {
			out.Scalars[i].Name = fs.id
		}
		out.Information = append(slices.Clone(base.Information), basic.Information...)
		return &out, nil
	}})
}
