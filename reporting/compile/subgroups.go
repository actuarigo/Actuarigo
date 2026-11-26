package compile

// A PBR chapter's block groups in the valuation's file (US2b §4, D5): SR
// aggregation subgroups and exclusion-test groups. Each chapter has its own
// rule for what a group may hold (the overview's seams row "Aggregation");
// a group that breaks it keeps what it may and says once, in labels, what
// it left out and why. Nothing is refused. A block no group lists stands
// alone (the blank, D5). The groups are read here and said in the close's
// information; the chapters' solves and tests read GroupsOf (US3a, US3b).
// Simplification: VM-20 stochastic subgroups cannot cross exclusion-test
// groups. A split or a larger group overriding a strict subgroup is
// explained once (AF1e).

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
)

// groupRule is a chapter's rule for its block groups.
type groupRule struct {
	// oneEntity: a group lies within one legal entity (VM-20 2.A, D4).
	oneEntity bool
	// standaloneAlone: a standalone block never offsets another (P4), so
	// a subgroup listing one with others leaves it out.
	standaloneAlone bool
}

// chapterGroupRules are each chapter's rules, for its SR subgroups and its
// exclusion-test groups. VM-20's subgroups may span categories and blocks
// within one entity (5.A); VM-22's (not built) never aggregate categories
// but Payout with Accumulation (3.F) and are its own row when it is.
var chapterGroupRules = map[string]struct{ subgroups, exclusion groupRule }{
	"vm20": {subgroups: groupRule{oneEntity: true, standaloneAlone: true}, exclusion: groupRule{oneEntity: true}},
}

// GroupsOf are a chapter's groups of one kind ("subgroups" or
// "exclusion_groups") as the chapter's rule keeps them in the valuation's
// entities, and the lines saying what was left out: the first group
// listing a block keeps it; a block of another entity than the group's
// first, a standalone block among others (subgroups), a block that is not
// the model's or not valued here, each left out with one line.
func GroupsOf(setup reporting.Setup, st *projection.Structure, chapter, kind string) ([]reporting.BlockGroup, []string) {
	rules, ok := chapterGroupRules[chapter]
	cc, given := setup.USStat.Chapters[chapter]
	if !ok || !given {
		return nil, nil
	}
	groups, rule, what := cc.Subgroups, rules.subgroups, "Subgroup"
	if kind == "exclusion_groups" {
		groups, rule, what = cc.ExclusionGroups, rules.exclusion, "Exclusion test group"
	}
	valued := func(entity string) bool {
		if _, held := setup.HeldElsewhere[entity]; held {
			return false
		}
		sc, scoped := setup.Scope[setup.Regime]
		return !scoped || sc.Entities == nil || slices.Contains(sc.Entities, entity)
	}
	var kept []reporting.BlockGroup
	var lines []string
	first := map[string]string{} // block → the group that keeps it
	for _, g := range groups {
		out := reporting.BlockGroup{Name: g.Name}
		entity := ""
		var standalone []string
		for _, name := range g.Blocks {
			var b *projection.Block
			if st != nil {
				for i := range st.Blocks {
					if st.Blocks[i].Name == name {
						b = &st.Blocks[i]
					}
				}
			}
			switch {
			case b == nil:
				lines = append(lines, fmt.Sprintf("%s %s: %s is not a block of the model, so it is left out.", what, g.Name, name))
				continue
			case !valued(b.Entity):
				lines = append(lines, fmt.Sprintf("%s %s: %s is in %s, which this valuation does not value, so it is left out.", what, g.Name, name, b.Entity))
				continue
			case first[name] != "":
				lines = append(lines, fmt.Sprintf("%s %s: %s is already in %s %s, so it is left out here.", what, g.Name, name, what, first[name]))
				continue
			case rule.oneEntity && entity != "" && b.Entity != entity:
				lines = append(lines, fmt.Sprintf("%s %s keeps the blocks of %s: %s is in %s, so it is left out (a group lies within one entity).", what, g.Name, entity, name, b.Entity))
				continue
			}
			if entity == "" {
				entity = b.Entity
			}
			if rule.standaloneAlone && b.Fungibility == projection.FungibilityStandalone {
				standalone = append(standalone, name)
			}
			out.Blocks = append(out.Blocks, name)
		}
		if len(out.Blocks) > 1 {
			for _, name := range standalone {
				out.Blocks = slices.DeleteFunc(out.Blocks, func(x string) bool { return x == name })
				lines = append(lines, fmt.Sprintf("%s %s: %s is a standalone block, which never offsets another, so it is left out and valued alone.", what, g.Name, name))
			}
		}
		for _, name := range out.Blocks {
			first[name] = g.Name
		}
		kept = append(kept, out)
	}
	return kept, lines
}

// subgroupPartitionNotes explains when VM-20's exclusion-test groups use a
// different block grouping than the requested stochastic subgroup.
func subgroupPartitionNotes(setup reporting.Setup, st *projection.Structure, chapter string) []string {
	if chapter != "vm20" {
		return nil
	}
	subgroups, _ := GroupsOf(setup, st, chapter, "subgroups")
	exclusions, _ := GroupsOf(setup, st, chapter, "exclusion_groups")
	groupOf := map[string]string{}
	members := map[string][]string{}
	for _, g := range exclusions {
		if g.Name == "" {
			continue
		}
		members[g.Name] = append(members[g.Name], g.Blocks...)
		for _, block := range g.Blocks {
			groupOf[block] = g.Name
		}
	}
	var notes []string
	for _, g := range subgroups {
		var units []reporting.BlockGroup
		seen := map[string]bool{}
		for _, block := range g.Blocks {
			name := groupOf[block]
			if name == "" {
				// An unlisted block uses its own reserving category groups.
				units = append(units, reporting.BlockGroup{Blocks: []string{block}})
			} else if !seen[name] {
				units = append(units, reporting.BlockGroup{Name: name, Blocks: members[name]})
				seen[name] = true
			}
		}
		switch {
		case len(units) == 0:
			continue
		case len(units) == 1:
			unit := units[0]
			if len(unit.Blocks) > len(g.Blocks) {
				subject := "block "
				if len(g.Blocks) > 1 {
					subject = "blocks "
				}
				notes = append(notes, fmt.Sprintf("Subgroup %s contains %s%s. The stochastic reserve calculation uses the larger exclusion test group %s, which contains blocks %s.",
					g.Name, subject, groupBlockList(g.Blocks), unit.Name, groupBlockList(unit.Blocks)))
			}
		case !slices.ContainsFunc(units, func(unit reporting.BlockGroup) bool { return len(unit.Blocks) > 1 }):
			notes = append(notes, "Blocks "+groupBlockList(g.Blocks)+" are in different exclusion test groups, so their stochastic reserves were calculated separately, not together.")
		default:
			sentences := []string{fmt.Sprintf("Subgroup %s spans exclusion test groups, so its stochastic reserve calculations follow those groups.", g.Name)}
			for _, unit := range units {
				switch {
				case unit.Name == "":
					sentences = append(sentences, fmt.Sprintf("Block %s uses its own reserving category groups.", unit.Blocks[0]))
				case len(unit.Blocks) == 1:
					sentences = append(sentences, fmt.Sprintf("The %s group contains block %s.", unit.Name, unit.Blocks[0]))
				default:
					sentences = append(sentences, fmt.Sprintf("The %s group contains blocks %s.", unit.Name, groupBlockList(unit.Blocks)))
				}
			}
			notes = append(notes, strings.Join(sentences, " "))
		}
	}
	return notes
}

func groupBlockList(blocks []string) string {
	if len(blocks) == 1 {
		return blocks[0]
	}
	return strings.Join(blocks[:len(blocks)-1], ", ") + " and " + blocks[len(blocks)-1]
}

// groupsNode says GroupsOf's lines once in the close's information, for
// each chapter the basis's valuation file gives choices for.
func (c *compiler) groupsNode(b *basis) error {
	if c.prefix != "" || b.plan.Methods == nil {
		return nil
	}
	chapters := make([]string, 0, len(c.setup.USStat.Chapters))
	for ch := range c.setup.USStat.Chapters {
		chapters = append(chapters, ch)
	}
	sort.Strings(chapters)
	var lines []string
	for _, ch := range chapters {
		lines = append(lines, subgroupPartitionNotes(c.setup, c.model.Structure(), ch)...)
		for _, kind := range []string{"subgroups", "exclusion_groups"} {
			_, l := GroupsOf(c.setup, c.model.Structure(), ch, kind)
			lines = append(lines, l...)
		}
	}
	if len(lines) == 0 {
		return nil
	}
	_, err := c.g.Add(rungraph.Node{ID: b.name + "/groups", Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		return &Result{Information: lines, Notes: lines}, nil
	}})
	return err
}
