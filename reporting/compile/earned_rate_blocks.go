package compile

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
)

// excludeEarnedRateBlocks takes the blocks a US statutory close does not
// value for a line crediting the asset portfolio's earned rate out of the
// chapters, so every other block is valued as it is without them
// (withheldBlocks). A chapter reads some of a line's records, on its own
// reserve basis, and neither gives such a line a rate to credit. The
// block's own reserve and its entity's stay not computed, with the reason
// (composeNode): no value stands in for the block. Run after refusals, so a
// line a chapter leaves out already withholds nothing.
func (c *compiler) excludeEarnedRateBlocks() {
	for _, fs := range c.steps {
		if fs.ns == "" && fs.b.methods != nil && fs.b.name == "us_stat" {
			c.withheld = c.withheldBlocks(fs.b)
			break
		}
	}
	if len(c.withheld) == 0 {
		return
	}
	st := c.model.Structure()
	for _, fs := range c.steps {
		split := fs.s.Derived != nil && fs.s.Derived.Fn == "asset_split"
		if fs.b.name != "us_stat" || fs.ns == "" && !split {
			continue
		}
		keep := []string{}
		for _, l := range c.model.Lines() {
			b := st.BlockOf(l.Name)
			if b != nil {
				if w, ok := c.withheld[b.Name]; ok && (w.chapter == "" || w.chapter == fs.scope.chapter) {
					continue
				}
			}
			keep = append(keep, l.Name)
		}
		fs.scope = fs.scope.intersect(scope{lines: keep})
	}
}

// withheldBlock is why a block has no statutory reserve, in plain words;
// chapter is the one chapter it is left out of, "" for all of them.
type withheldBlock struct{ chapter, why string }

// withheldBlocks are the blocks of basis b with a line crediting the asset
// portfolio's earned rate (as it stands, or on a chapter run's own
// assumptions), and the blocks a chapter values together with one: an
// elected exclusion test group has one test and one minimum reserve, and an
// elected subgroup one stochastic reserve, over all of its blocks, so the
// rest of the group has no reserve of its own without the missing block.
func (c *compiler) withheldBlocks(b *basis) map[string]withheldBlock {
	st := c.model.Structure()
	if st == nil {
		return nil
	}
	out := map[string]withheldBlock{}
	for _, blk := range st.Blocks {
		var credit []string
		for _, l := range c.model.Lines() {
			if slices.Contains(blk.Lines, l.Name) && c.creditsEarnedRate(b, l) {
				credit = append(credit, l.Name)
			}
		}
		if len(credit) > 0 {
			out[blk.Name] = withheldBlock{why: earnedRateText(blk.Name, credit)}
		}
	}
	if len(out) == 0 {
		return nil
	}
	in := func(name, chapter string) bool {
		blk := blockNamed(st, name)
		return blk != nil && slices.Contains(c.blockChapters(b, *blk), chapter)
	}
	for _, ch := range slices.Sorted(maps.Keys(c.setup.USStat.Chapters)) {
		var groups []reporting.BlockGroup
		words := map[int]string{}
		for _, kind := range []struct{ key, words string }{{"exclusion_groups", "exclusion test group"}, {"subgroups", "subgroup"}} {
			gs, _ := GroupsOf(c.setup, st, ch, kind.key)
			for _, g := range gs {
				words[len(groups)] = kind.words + " " + g.Name
				groups = append(groups, g)
			}
		}
		// A block withheld by one group withholds the others of its next.
		for more := true; more; {
			more = false
			for i, g := range groups {
				at := slices.IndexFunc(g.Blocks, func(name string) bool { _, ok := out[name]; return ok && in(name, ch) })
				if at < 0 {
					continue
				}
				for _, name := range g.Blocks {
					if _, ok := out[name]; !ok && in(name, ch) {
						out[name] = withheldBlock{chapter: ch, why: fmt.Sprintf("Block %s's %s reserve is not calculated: it is calculated together with block %s's (%s), and block %s is not valued",
							name, b.methods.decl.Label(ch), g.Blocks[at], words[i], g.Blocks[at])}
						more = true
					}
				}
			}
		}
	}
	return out
}

// creditsEarnedRate reports whether a chapter of basis b values records of
// line l and l credits the asset portfolio's earned rate there: on its own
// assumptions, or on those a chapter's run projects it on.
func (c *compiler) creditsEarnedRate(b *basis, l projection.Line) bool {
	for _, fs := range c.steps {
		if fs.b != b || fs.ns == "" || fs.dropped || fs.scope.chapter == "" || !fs.scope.keepsLine(l) {
			continue
		}
		// An error is the line's own run's to say.
		if reads, err := c.model.ReadsPool(runner.LineRun{Line: l.Name}); err == nil && reads {
			return true
		}
		if sens := c.sensitivityOf(fs, ""); sens != "" {
			if reads, err := c.model.ReadsPool(runner.LineRun{Line: l.Name, Sensitivity: sens}); err == nil && reads {
				return true
			}
		}
	}
	return false
}

// withheldFrom is why the basis's own step fs has no value for member m, a
// block the close does not value (in the chapter fs sums, or at all), ""
// when it has one.
func (c *compiler) withheldFrom(fs *fstep, m string) string {
	block, ok := strings.CutPrefix(m, "block=")
	if !ok || fs.b.name != "us_stat" || fs.ns != "" {
		return ""
	}
	if w := c.withheld[block]; w.chapter == "" || fs.scope.chapter == "" || w.chapter == fs.scope.chapter {
		return w.why
	}
	return ""
}

// withheldEntities are the entities with a block that basis b's chapter
// would value but withholds, each with the first such block's reason: a sum
// over the entity's other blocks is not its figure, so the chapter gives it
// none. Each entity with a block in the chapter has an entry, "" for one
// with none withheld.
func (c *compiler) withheldEntities(b *basis, chapter string) map[string]string {
	st := c.model.Structure()
	if len(c.withheld) == 0 || st == nil || b.name != "us_stat" || chapter == "" {
		return nil
	}
	out := map[string]string{}
	for _, blk := range st.Blocks {
		if !slices.Contains(c.blockChapters(b, blk), chapter) {
			continue
		}
		why := out[blk.Entity]
		if w, ok := c.withheld[blk.Name]; ok && why == "" && (w.chapter == "" || w.chapter == chapter) {
			why = w.why
		}
		out[blk.Entity] = why
	}
	return out
}

// withheldChapter is why no entity has a figure from fs's chapter, "" when
// one has: a step for the whole chapter then has nothing to write or, with
// every block withheld, to read.
func (c *compiler) withheldChapter(fs *fstep) string {
	if fs.ns == "" {
		return ""
	}
	held := c.withheldEntities(fs.b, fs.scope.chapter)
	first := ""
	for _, e := range slices.Sorted(maps.Keys(held)) {
		if held[e] == "" {
			return ""
		}
		if first == "" {
			first = held[e]
		}
	}
	return first
}

// requireWithheld lists node id in the one requirement saying why.
func (c *compiler) requireWithheld(fs *fstep, why, id string) {
	if c.built {
		return
	}
	what := "not computed: " + why
	for i := range c.req.Inputs {
		if in := &c.req.Inputs[i]; in.Basis == fs.b.name && in.What == what {
			in.Nodes = append(in.Nodes, id)
			return
		}
	}
	c.req.Inputs = append(c.req.Inputs, MissingInput{Basis: fs.b.name, Kind: "not_valued", What: what, Nodes: []string{id}})
}

// earnedRateText is why a block with lines crediting the asset portfolio's
// earned rate is not valued.
func earnedRateText(block string, lines []string) string {
	subject, such := "its line "+lines[0]+" credits", "such a line"
	if n := len(lines); n > 1 {
		subject, such = "its lines "+strings.Join(lines[:n-1], ", ")+" and "+lines[n-1]+" credit", "such lines"
	}
	return fmt.Sprintf("Block %s is not valued: %s the asset portfolio's earned rate, and a US statutory close does not value %s", block, subject, such)
}
