package aoc

import (
	"fmt"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// Read the actual rung's own account values while its model is loaded, from
// the holdings its compiled solves start from (compile.HeldAccount: an SBA
// block's eligible holdings). This reads holdings; it never solves or
// projects another valuation.
func rungHeldAssets(model *runner.Model, plans []*plan.Plan, req compile.Requirements, basis string) map[string]float64 {
	needed := false
	for _, p := range plans {
		if p.Regime == basis {
			for _, s := range flatSteps(p, "") {
				needed = needed || (s.Compose != nil && s.Compose.Fn == "standalone_deficits")
			}
		}
	}
	if !needed {
		return nil
	}
	out := map[string]float64{}
	if st := model.Structure(); st != nil {
		for _, b := range st.Blocks {
			if b.Fungibility != projection.FungibilityStandalone {
				continue
			}
			if value, why := compile.HeldAccount(model, req, basis, b.Name); why == "" {
				out[b.Name] = value
			}
		}
	}
	return out
}

// Mixed requirements already use real rung BEL and the actual opening amount
// of endpoint-only components. Apply the compiler's same deficit function to
// those requirements and the rung's actual assets; no LapC is revalued here.
func (lv *ladderValues) resolveStandaloneDeficits(steps map[string]*plan.Step, rungs []RungGraph) {
	for _, c := range lv.comps {
		step := steps[c.step]
		if step == nil || step.Compose == nil || step.Compose.Fn != "standalone_deficits" {
			continue
		}
		for i := 1; i < len(rungs)-1; i++ {
			if c.has[i] {
				continue
			} // Full-component ladders retain their actual valuation.
			input := &compile.Result{}
			for _, source := range step.Of {
				found := false
				for _, child := range lv.comps {
					if child.step == source && child.own.block == c.own.block && child.own.entity == c.own.entity && i < len(child.has) && child.has[i] {
						s := child.scal
						s.Value = child.vals[i]
						input.Scalars = append(input.Scalars, s)
						found = true
					}
				}
				if !found {
					input.NotComputed = "the rung has no complete standalone asset requirement"
					break
				}
			}
			out := compile.StandaloneDeficits(c.scal.Name, lv.basis, []string{c.own.block}, rungs[i].held, input)
			if out.NotComputed != "" {
				c.notes = append(c.notes, fmt.Sprintf("%s: %s", rungs[i].Rung.Name, out.NotComputed))
				continue
			}
			for _, value := range out.Scalars {
				if value.Owner == c.own.block {
					c.vals[i], c.has[i] = value.Value, true
				}
			}
		}
		if c.end {
			c.end = false
			c.mixed = true
			c.recomposed = true
			c.carriedEndpoint = true
			c.recompositionNote = "standalone deficit evaluated by the declared function using actual rung assets and reconstructed requirement; endpoint components carried at their opening amounts"
		}
	}
}
