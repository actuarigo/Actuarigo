package compile

// Business still in force at the horizon (EB2b §3, D10): the projection's
// run log warns when 1% or more of a line's policies are still in force at
// the end (runner.HorizonFacts, the run log's horizonNotes); a close says
// the same facts in its information, once per line, for the scenario with
// the largest share.

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// HorizonText is the close's line on a line's business still in force at
// the horizon (f reaching the run log's threshold), in plain words: "fda:
// 3.2% of policies are still in force at the horizon, 31 Jan 2041, with an
// account value of 1,250,000. What they would be paid after that date is
// not in this valuation."; with lapse_at_horizon on, the last sentence says
// they are paid their value at that date.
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
	return fmt.Sprintf("%s: %s%% of policies are still in force at the horizon, %s%s. %s",
		f.Line, strconv.FormatFloat(100*f.Share(), 'f', 1, 64), f.Date.Format("2 Jan 2006"), value, what)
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

// horizonNodes add, to the close's own graph (never a ladder rung's), one
// unkeyed information node per line over the line's base projections: its
// LCF nodes and its coupled lines' values from their solves, not those
// under a stress, a reserve basis override, a unit, a scope or gross. It
// says the line's facts (HorizonText) for the scenario with the largest
// share still in force, when that reaches the threshold; nothing
// otherwise. Information never holds a sign-off.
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
	model := c.model
	for _, line := range lines {
		deps := byLine[line]
		if _, err := c.g.Add(rungraph.Node{ID: "setup/horizon/" + line, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
			var best *runner.HorizonFacts
			for _, d := range deps {
				r, why := result(in[d])
				if why != "" || r == nil || r.Line == nil {
					continue
				}
				f, warn, ok, err := model.Horizon(r.Line)
				if err != nil {
					return nil, err
				}
				if ok && warn && (best == nil || f.Share() > best.Share()) {
					best = &f
				}
			}
			if best == nil {
				return &Result{}, nil
			}
			return &Result{Information: []string{HorizonText(*best)}}, nil
		}}); err != nil {
			return err
		}
	}
	return nil
}
