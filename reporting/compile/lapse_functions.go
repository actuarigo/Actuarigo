package compile

import (
	"context"
	"fmt"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
)

func argumentSetting(c *compiler, fs *fstep, arg string) string {
	if original := c.byID[fs.b.name+"/"+fs.id]; original != nil && original.s.Derived != nil {
		if ref, ok := original.s.Derived.Args[arg].(string); ok {
			return strings.TrimPrefix(ref, "setting.")
		}
	}
	return arg
}

// selectMaxNode chooses by unscaled losses; take values never affect ranking.
func (c *compiler) selectMaxNode(fs *fstep, m string, u *unitCtx, emit emitter) (string, error) {
	id := nodeID(fs, m)
	take, ok := textList(fs.s.Derived.Args["take"])
	if !ok || len(take) == 0 || len(take) != len(fs.s.Of) {
		c.requireInput(fs, "select_max needs equally sized nonempty of and take lists")
		return emit(missingNode(id, fs.missing))
	}
	scores, values := make([][]string, len(take)), make([][]string, len(take))
	for i, ref := range take {
		scores[i], _ = c.depsOne(fs, m, fs.s.Of[i], unitName(u))
		values[i], _ = c.depsOne(fs, m, ref, unitName(u))
	}
	level, owner := MemberOwner(m)
	return emit(rungraph.Node{ID: id, Deps: c.deps(fs, m, unitName(u)), Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		best, selected, nc := pairedLargest(in, "select_max", take, scores, values)
		if nc != nil {
			return nc, nil
		}
		return &Result{Scalars: []runner.Scalar{{Name: fs.id, Level: level, Owner: owner, Value: selected[best]}}, Notes: []string{fmt.Sprintf("binding direction: %s (largest %s)", take[best], fs.s.Of[best])}}, nil
	}})
}

// pairedLargest is the paired maximum selection (select_max, VB03_3a, and
// US3a's max_of_solves): candidate i is scored by the sum of scores[i]'s
// scalars and takes the sum of values[i]'s; best is the candidate with the
// largest score, the first on a tie, and selected each candidate's value.
// A candidate not computed or with no inputs (labels[i] in the message,
// fn the function's name) is the result not computed.
func pairedLargest(in rungraph.Inputs, fn string, labels []string, scores, values [][]string) (best int, selected []float64, nc *Result) {
	var largest float64
	selected = make([]float64, len(labels))
	for i := range labels {
		score, why := sumOf(in, scores[i])
		if why != "" {
			return 0, nil, &Result{NotComputed: why}
		}
		value, why := sumOf(in, values[i])
		if why != "" {
			return 0, nil, &Result{NotComputed: why}
		}
		if len(scores[i]) == 0 || len(values[i]) == 0 {
			return 0, nil, &Result{NotComputed: fn + " input " + labels[i] + " is unavailable"}
		}
		selected[i] = value
		if i == 0 || score > largest {
			best, largest = i, score
		}
	}
	return best, selected, nil
}
