package compile

import "math"

// nearlyCancelRatio is how small the sum of the parts' own reserves may be
// against the sum of their sizes before a proportion to them is dropped
// (splitByOwn). The 10% is a judgment, not from the regulation (owner,
// 2026-12-22): at 10% no part is more than 5.5 times the total.
const nearlyCancelRatio = 0.10

// splitRule is the rule splitByOwn split by.
type splitRule int

const (
	splitProportion   splitRule = iota // in proportion to the parts' own
	splitNearlyCancel                  // the parts' own nearly cancel: each keeps its own
	splitOtherSign                     // total has the opposite sign to their sum: each keeps its own
	splitWeightsOnly                   // the parts' own are all zero
)

// kept is whether each part keeps its own reserve under the rule.
func (r splitRule) kept() bool { return r == splitNearlyCancel || r == splitOtherSign }

// splitByOwn is a VM-20 reserve solved for several parts together, total,
// split to the parts by their own reserves, own: a group's deterministic
// reserve to its reserving categories (VM-20 4.C, vm20Group) and a
// subgroup's stochastic reserve to its blocks (poolShareNode).
//
// These calculations have not been vetted. Do not rely on them for
// valuation reporting.
//
// The split is in proportion, total × x / sum, as 4.C says ("allocated to
// each such subgroup proportionally"), whatever the signs of own: with
// mixed signs a part can be below zero or above total. 4.C is silent on
// opposite signs, and two cases have no usable proportion (owner,
// 2026-12-22 and 2026-12-23). When the parts' own nearly cancel, their sum
// in size under nearlyCancelRatio of the sum of their sizes, the proportion
// grows without limit. When total has the opposite sign to the sum, it
// turns every part's sign around. In both each part keeps its own reserve
// and only the difference between total and the sum goes to them, by
// weights: the parts' net premium reserves as shares (sharesOf), so the
// parts still sum to total. Own reserves all zero have no proportion:
// total goes by weights.
//
// The method changes at the ratio, and a part steps there by at most 5.5
// times the difference between total and the sum.
func splitByOwn(total float64, own, weights []float64) ([]float64, splitRule) {
	sum, size := sumValues(own), 0.0
	for _, x := range own {
		size += math.Abs(x)
	}
	rule := splitProportion
	switch {
	case size == 0:
		rule = splitWeightsOnly
	case math.Abs(sum) < nearlyCancelRatio*size:
		rule = splitNearlyCancel
	case total > 0 && sum < 0 || total < 0 && sum > 0:
		rule = splitOtherSign
	}
	parts := make([]float64, len(own))
	for i, x := range own {
		if rule == splitProportion {
			parts[i] = total * x / sum
		} else {
			parts[i] = x + (total-sum)*weights[i]
		}
	}
	return parts, rule
}

// sharesOf is xs as shares of their sum, or equal shares (equal) when they
// are none: a sum of zero or less, or a value below zero.
func sharesOf(xs []float64) (shares []float64, equal bool) {
	sum := sumValues(xs)
	equal = !(sum > 0)
	for _, x := range xs {
		equal = equal || x < 0
	}
	shares = make([]float64, len(xs))
	for i, x := range xs {
		if equal {
			shares[i] = 1 / float64(len(xs))
		} else {
			shares[i] = x / sum
		}
	}
	return shares, equal
}

func sumValues(xs []float64) float64 {
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return s
}
