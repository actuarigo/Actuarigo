package compile

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

func recordFailedSolve(model *runner.Model, blocks []solveBlockRun, err error) {
	var failed runner.BlockRunError
	switch {
	case errors.As(err, &failed):
		model.RecordBlockFailure(failed.Block, err)
	case len(blocks) == 1:
		model.RecordBlockFailure(blocks[0].block, err)
	}
}

// A statutory block's failure removes it from the chapter runs and their
// groups. The top-level reserve keeps its member and displays the reason.
func (c *compiler) excludeFailedBlocks() {
	c.failedBlocks = c.model.FailedBlocks()
	if len(c.failedBlocks) == 0 {
		return
	}
	st := c.model.Structure()
	lines := c.model.Lines()
	for _, fs := range c.steps {
		if fs.b.name != "us_stat" || fs.ns == "" {
			continue
		}
		keep := make([]string, 0, len(lines))
		for _, line := range lines {
			b := st.BlockOf(line.Name)
			if fs.scope.keepsLine(line) && (b == nil || c.failedBlocks[b.Name] == "") {
				keep = append(keep, line.Name)
			}
		}
		fs.scope.lines = keep
	}
}

// Match the model's holdings paths to the blocks whose segments use them.
func (c *compiler) holdingBlocks() map[string][]string {
	byPortfolio := map[string][]string{}
	if st := c.model.Structure(); st != nil {
		for _, block := range st.Blocks {
			names, err := c.model.SegmentPortfolios(block.Name)
			if err != nil {
				continue
			}
			for _, name := range names {
				byPortfolio[name] = append(byPortfolio[name], block.Name)
			}
		}
	}
	files := map[string][]string{}
	for _, portfolio := range c.model.Settings().Portfolios {
		for _, class := range portfolio.Classes {
			holdings := append([]projection.AssetFile{{File: class.File, Layout: class.Layout}}, class.Companions...)
			for _, holding := range holdings {
				for _, path := range []string{holding.File, holding.Layout} {
					if path != "" {
						files[path] = append(files[path], byPortfolio[portfolio.Name]...)
					}
				}
			}
		}
	}
	return files
}

// holdingsForValuedBlocks are the holdings files of the blocks valued: a
// file only failed blocks read is left out, and so is one only blocks of
// lines the model has not loaded read (another entity's, on a valuation's
// own lines, PF1d; a block of no lines is kept).
func (c *compiler) holdingsForValuedBlocks(files []string, blocks map[string][]string) []string {
	other := c.otherBlocks()
	if len(c.failedBlocks) == 0 && len(other) == 0 {
		return files
	}
	return slices.DeleteFunc(slices.Clone(files), func(file string) bool {
		return len(blocks[file]) > 0 && !slices.ContainsFunc(blocks[file], func(block string) bool {
			return c.failedBlocks[block] == "" && !other[block]
		})
	})
}

// otherBlocks are the structure's blocks holding lines, none of which the
// model loaded (none in a model of every line).
func (c *compiler) otherBlocks() map[string]bool {
	st := c.model.Structure()
	if st == nil {
		return nil
	}
	loaded := map[string]bool{}
	for _, l := range c.model.Lines() {
		loaded[l.Name] = true
	}
	var out map[string]bool
	for _, b := range st.Blocks {
		if len(b.Lines) > 0 && !slices.ContainsFunc(b.Lines, func(l string) bool { return loaded[l] }) {
			if out == nil {
				out = map[string]bool{}
			}
			out[b.Name] = true
		}
	}
	return out
}

func (c *compiler) valuedBlockDependencies(ids []string) (kept, omitted []string) {
	for _, id := range ids {
		_, block, ok := strings.Cut(id, "/block=")
		if ok && c.failedBlocks[block] != "" {
			if !slices.Contains(omitted, block) {
				omitted = append(omitted, block)
			}
		} else {
			kept = append(kept, id)
		}
	}
	return kept, omitted
}

func entityReserveNode(id string, kept, omitted []string, args runner.ComposeArgs) rungraph.Node {
	return rungraph.Node{ID: id, Deps: kept, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		r := collect(in, kept)
		if r.NotComputed != "" {
			return r, nil
		}
		if len(r.Scalars) == 0 {
			return &Result{NotComputed: "not computed: no block reserve was calculated"}, nil
		}
		s, err := runner.Compose("sum", args, r.Scalars)
		if err != nil {
			return nil, err
		}
		return &Result{Scalars: []runner.Scalar{s}, Notes: []string{
			"Sum of the blocks valued. Reserve unavailable for " + strings.Join(omitted, ", ") + ".",
		}}, nil
	}}
}
