package compile

// Business still in force at the horizon (EB2b §3, D10): the projection's
// run log warns by policy count or final-year net cash outflow (runner's
// HorizonFacts). A close says the same facts in its information, once per
// line, for the scenario with the highest warning rank.

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
)

// HorizonText is the close's line on a line's business still in force at
// the horizon (f reaching the run log's threshold), in plain words: "fda:
// 3.2% of policies are still in force at the horizon, 31 Jan 2041, with an
// account value of 1,250,000. What they would be paid after that date is
// not in this valuation." A line settled at the horizon says so. The
// final-year outflow and its share are included when applicable.
func HorizonText(f runner.HorizonFacts) string {
	value, paid := "", "They are lapsed at that date."
	switch {
	case f.AccountValue:
		value, paid = ", with an account value of "+thousands(f.Value), "They are paid their account value at that date."
	case f.Value != 0:
		value, paid = ", with a cash value of "+thousands(f.Value), "They are paid their cash value at that date."
	}
	what := "What they would be paid after that date is not in this valuation."
	if f.Lapsed {
		what = paid
	}
	return fmt.Sprintf("%s: %s%% of policies are still in force at the horizon, %s%s.%s %s",
		f.Line, strconv.FormatFloat(100*f.Share(), 'f', 1, 64), f.Date.Format("2 Jan 2006"), value, f.OutflowNote(), what)
}

// thousands is an amount rounded to a whole number with thousands
// separators ("1,250,000").
func thousands(x float64) string {
	s := strconv.FormatFloat(math.Abs(math.Round(x)), 'f', 0, 64)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if math.Round(x) < 0 {
		return "-" + b.String()
	}
	return b.String()
}

// centsWord is an amount with thousands separators, and its cents when it
// has any ("2,000", "72,030.75").
func centsWord(x float64) string {
	s := strconv.FormatFloat(math.Abs(x), 'f', 2, 64)
	whole, _ := strconv.ParseInt(s[:len(s)-3], 10, 64)
	out := thousands(float64(whole))
	if cents := s[len(s)-3:]; cents != ".00" {
		out += cents
	}
	if x < 0 && out != "0" {
		return "-" + out
	}
	return out
}

// horizonNodes add, to the close's own graph (never a ladder rung's), one
// unkeyed information node per line over the line's base projections: its
// LCF nodes and its coupled lines' values from their solves, not those
// under a stress, a reserve basis override, a unit, a scope or gross. It
// says the line's facts (HorizonText) for the highest-ranked scenario
// reaching either threshold. Information never holds a sign-off. A line
// projected only in its units (an IFRS 17 close's) has none here: its node
// is added with its units (horizonUnitNodes).
func (c *compiler) horizonNodes() error {
	if c.prefix != "" {
		return nil
	}
	byLine := map[string][]string{}
	var lines []string
	for _, n := range c.g.Nodes() {
		rest, ok := strings.CutPrefix(n.ID, "lcf/")
		if !ok {
			continue
		}
		skip := false
		for _, part := range []string{"/overlay=", "/reserve=", "/unit=", "/scope=", "/gross"} {
			skip = skip || strings.Contains(rest, part)
		}
		if skip {
			continue
		}
		line, _, _ := strings.Cut(rest, "/")
		if _, seen := byLine[line]; !seen {
			lines = append(lines, line)
		}
		byLine[line] = append(byLine[line], n.ID)
	}
	c.horizonLines = map[string]bool{}
	for _, line := range lines {
		c.horizonLines[line] = true
		if _, err := c.g.Add(c.horizonNode(line, byLine[line], false)); err != nil {
			return err
		}
	}
	return nil
}

// horizonUnitNodes are, for an IFRS 17 close's own graph (never a ladder
// rung's), the horizon nodes of the lines its cohorts' expansion projects
// (nodes, the expansion's): each line's issued cohorts' base projections
// (not those under a stress, a scope or gross, nor a cohort of reinsurance
// held), added up by scenario (horizonSum), so the line says what an
// ordinary projection of it says. A line with a base projection of its own
// keeps its node from horizonNodes.
func (c *compiler) horizonUnitNodes(e *expander, nodes []rungraph.Node) []rungraph.Node {
	if c.prefix != "" || e.groupStep.b.prefix != "" || e.groupStep.b.plan.Regime != reporting.IFRS17Regime {
		return nil
	}
	known := c.ifrs17Known()
	byLine := map[string][]string{}
	seen := map[string]bool{}
	var lines []string
	for _, n := range nodes {
		rest, ok := strings.CutPrefix(n.ID, "lcf/")
		if !ok || seen[n.ID] {
			continue
		}
		seen[n.ID] = true
		_, unit, isUnit := strings.Cut(rest, "/unit=")
		skip := !isUnit
		for _, part := range []string{"/overlay=", "/reserve=", "/scope=", "/gross"} {
			skip = skip || strings.Contains(rest, part)
		}
		if k, ok := known.Parse(unit); skip || !ok || k.Held {
			continue
		}
		line, _, _ := strings.Cut(rest, "/")
		if c.horizonLines[line] {
			continue
		}
		if _, ok := byLine[line]; !ok {
			lines = append(lines, line)
		}
		byLine[line] = append(byLine[line], n.ID)
	}
	var out []rungraph.Node
	for _, line := range lines {
		out = append(out, c.horizonNode(line, byLine[line], true))
	}
	return out
}

// horizonNode is a line's horizon information node over deps, its
// projections; summed, they are its cohorts' (lcf/<line>/scenario=<n>
// .../unit=<cohort>), added up for each projection the unit drops out of.
func (c *compiler) horizonNode(line string, deps []string, summed bool) rungraph.Node {
	model := c.model
	return rungraph.Node{ID: "setup/horizon/" + line, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		var facts []runner.HorizonFacts
		var keys []string // the projection each fact is of, its unit dropped when summed
		for _, d := range deps {
			r, why := result(in[d])
			if why != "" || r == nil || r.Line == nil {
				continue
			}
			f, ok, err := model.Horizon(r.Line)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			key := d
			if summed {
				key, _, _ = strings.Cut(d, "/unit=")
			}
			facts, keys = append(facts, f), append(keys, key)
		}
		if summed {
			facts = horizonSum(facts, keys)
		}
		var best runner.HorizonFacts
		var bestRank float64
		for _, f := range facts {
			if rank := f.WarningRank(); rank > bestRank {
				best, bestRank = f, rank
			}
		}
		if bestRank == 0 {
			return &Result{}, nil
		}
		return &Result{Information: []string{HorizonText(best)}}, nil
	}}
}

// horizonSum adds up the facts of the same projection's cohorts (keys[i]
// names the projection facts[i] is a cohort of), in first-met order: the
// policies, the value and the outflows add; the line, its product, the
// scenario, the date and the lapse at the horizon are the projection's.
func horizonSum(facts []runner.HorizonFacts, keys []string) []runner.HorizonFacts {
	var out []runner.HorizonFacts
	at := map[string]int{}
	for i, f := range facts {
		j, ok := at[keys[i]]
		if !ok {
			at[keys[i]] = len(out)
			out = append(out, f)
			continue
		}
		s := &out[j]
		s.InForce += f.InForce
		s.Policies += f.Policies
		s.Value += f.Value
		s.FinalYearOutflow += f.FinalYearOutflow
		s.TotalOutflow += f.TotalOutflow
	}
	return out
}
