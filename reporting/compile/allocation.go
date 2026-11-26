package compile

import (
	"fmt"
	"math"
)

// nonnegativeAllocationDriver validates an explicitly declared allocation
// policy. Signed driver values remain intact; no weight is floored or replaced.
func nonnegativeAllocationDriver(blocks []string, values map[string]float64, by string) string {
	total := 0.0
	for _, block := range blocks {
		value, ok := values[block]
		if !ok {
			return fmt.Sprintf("allocation driver %s for block %s is unavailable: allocation not computed", by, block)
		}
		if value < 0 {
			return fmt.Sprintf("allocation driver %s for block %s is negative: allocation not computed", by, block)
		}
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Sprintf("allocation driver %s for block %s is not finite: allocation not computed", by, block)
		}
		total += value
	}
	if total <= 0 || math.IsNaN(total) || math.IsInf(total, 0) {
		return fmt.Sprintf("allocation driver %s must have a positive total: allocation not computed", by)
	}
	return ""
}

// positiveAllocationWeights is an explicit policy: negative signed BEL
// contributes a known zero allocation weight. It never changes BEL itself.
func positiveAllocationWeights(blocks []string, values map[string]float64, by string) (map[string]float64, string) {
	weights := make(map[string]float64, len(values))
	for _, block := range blocks {
		value, ok := values[block]
		if !ok {
			return nil, fmt.Sprintf("allocation driver %s for block %s is unavailable: allocation not computed", by, block)
		}
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, fmt.Sprintf("allocation driver %s for block %s is not finite: allocation not computed", by, block)
		}
		weights[block] = math.Max(value, 0)
	}
	if why := nonnegativeAllocationDriver(blocks, weights, by); why != "" {
		return nil, why
	}
	return weights, ""
}
