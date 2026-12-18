package compile

import "math/big"

// ExactPrec is a precision at which a sum of a few hundred float64s is
// exact.
const ExactPrec = 2200

// ExactSum is the sum of xs, exactly (the movements' residual and the
// IFRS 17 reconciliations' closure).
func ExactSum(xs ...float64) *big.Float {
	s := new(big.Float).SetPrec(ExactPrec)
	for _, x := range xs {
		s.Add(s, new(big.Float).SetPrec(ExactPrec).SetFloat64(x))
	}
	return s
}
