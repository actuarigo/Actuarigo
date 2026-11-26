package projection

import (
	"errors"
	"fmt"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A run that stops on a policy whose keyed table has no block for its
// combination of sex, smoker status and class (EM_2a): one message for the
// run, the reason first (the input, its file, the blocks the policy could
// have meant: assumptions.NoBlockError), then the policy and the product,
// then how many other policies of the run have the same combination. Once
// one policy fails so, Engine.Run projects no later batch: it reads the
// rest of the in-force only to count them (batch.gapKeys).

// TableGapError is a run stopped on a policy (Policy) whose keyed table
// has no block for it (Gap). Product is the line, set by the runner
// (WithProduct); More is the run's other policies with the same
// combination.
type TableGapError struct {
	Gap     *assumptions.NoBlockError
	Policy  string
	Product string
	More    int
}

func (e *TableGapError) Error() string {
	var sb strings.Builder
	sb.WriteString(e.Gap.Error())
	sb.WriteString(" Policy ")
	sb.WriteString(e.Policy)
	if e.Product != "" {
		sb.WriteString(", product ")
		sb.WriteString(e.Product)
	}
	switch {
	case e.More == 1:
		sb.WriteString(", and 1 more policy with the same combination.")
	case e.More > 1:
		fmt.Fprintf(&sb, ", and %d more policies with the same combination.", e.More)
	default:
		sb.WriteString(".")
	}
	return sb.String()
}

func (e *TableGapError) Unwrap() error { return e.Gap }

// tableGap is the TableGapError of err for the policy id: err's own when
// it is one, a new one when err holds a NoBlockError, else nil.
func tableGap(err error, id string) *TableGapError {
	var g *TableGapError
	if errors.As(err, &g) {
		return g
	}
	var nb *assumptions.NoBlockError
	if errors.As(err, &nb) {
		return &TableGapError{Gap: nb, Policy: id}
	}
	return nil
}

// WithProduct is err, when it holds a TableGapError, as that error alone
// naming the product (the line) after the policy: the message is complete
// without the prefixes a caller writes before it. Any other error is nil.
func WithProduct(err error, product string) error {
	var g *TableGapError
	if !errors.As(err, &g) {
		return nil
	}
	if g.Product == "" {
		g.Product = product
	}
	return g
}

// addGapKeys counts mps' records by their table key into keys (nil keys
// is made).
func addGapKeys(keys map[assumptions.TableKey]int, mps []ModelPoint) map[assumptions.TableKey]int {
	if len(mps) == 0 {
		return keys
	}
	if keys == nil {
		keys = map[assumptions.TableKey]int{}
	}
	for i := range mps {
		keys[mps[i].TableKey()] += max(mps[i].Records, 1)
	}
	return keys
}

// countSame adds to the error's More the records in keys with its
// combination.
func (e *TableGapError) countSame(keys map[assumptions.TableKey]int) {
	for k, n := range keys {
		if e.Gap.SameCombination(k) {
			e.More += n
		}
	}
}
