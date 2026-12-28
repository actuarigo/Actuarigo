package compile

import (
	"context"
	"slices"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// Only stress runs gain the block dimension; other above-level reads remain errors.
func blockStressRun(fs *fstep) bool {
	return fs.s.Kind == plan.KindRun && fs.s.Per == "stress" && fs.s.Run.Solve != nil && hasMemberWhen(fs)
}

func (c *compiler) stressBlockNodes(fs *fstep, m string, u *unitCtx, emit emitter) (string, error) {
	id := nodeID(fs, m)
	var ids []string
	if st := c.model.Structure(); st != nil {
		for _, block := range st.Blocks {
			if !c.blockInScope(fs, block) {
				continue
			}
			local, dropped, err := c.prepareMember(fs, "block="+block.Name)
			if err != nil {
				return "", err
			}
			if dropped {
				continue
			}
			copy := *local
			local = &copy
			local.memberContext = "block=" + block.Name
			local.scope = local.scope.intersect(scope{lines: slices.Clone(block.Lines)})
			child := nodeID(local, m)
			if local.missing != "" {
				// Retarget the typed member requirement to this stress's block node.
				for i := range c.req.Inputs {
					if c.built {
						break // none was made (requireInput)
					}
					x := &c.req.Inputs[i]
					for j, n := range x.Nodes {
						if n == nodeID(fs, "block="+block.Name) {
							x.Nodes[j] = child
						}
					}
				}
				actual, err := emit(missingNode(child, local.missing))
				if err != nil {
					return "", err
				}
				ids = append(ids, actual)
				continue
			}
			actual, err := c.runNodes(local, m, u, emit)
			if err != nil {
				return "", err
			}
			ids = append(ids, actual)
		}
	}
	return emit(rungraph.Node{ID: id, Deps: ids, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) { return collect(in, ids), nil }})
}
