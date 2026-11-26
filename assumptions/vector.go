package assumptions

import "math"

// Rates by policy year come in two kinds, told apart by their type, so a
// reader says which tail rule it means.

// RepeatingVector is a rate by policy year whose last value repeats; empty
// is 0.
type RepeatingVector []float64

// At is the rate for a 1-based policy year: the last value repeats past the
// end (and the first before policy year 1); an empty vector is 0.
func (v RepeatingVector) At(policyYear int) float64 {
	if len(v) == 0 {
		return 0
	}
	return v[clamp(policyYear-1, len(v))]
}

// AtOr is At, or def when the vector is empty (a parameter not given).
func (v RepeatingVector) AtOr(policyYear int, def float64) float64 {
	if len(v) == 0 {
		return def
	}
	return v.At(policyYear)
}

// EndingVector is a rate by policy year that is 0 after its last value.
type EndingVector []float64

// At is the rate for a 1-based policy year: 0 after the last value (and
// before policy year 1).
func (v EndingVector) At(policyYear int) float64 {
	if policyYear < 1 || policyYear > len(v) {
		return 0
	}
	return v[policyYear-1]
}

// Min is the element-wise lesser of v and o, each repeating its last value,
// out to the longer one's length (an empty vector is 0 every year): the
// rate by policy year capped at a maximum by policy year (a UL charge and
// its guaranteed maximum, charges.guaranteed). Both empty is empty.
func (v RepeatingVector) Min(o RepeatingVector) RepeatingVector {
	n := max(len(v), len(o))
	if n == 0 {
		return RepeatingVector{}
	}
	out := make(RepeatingVector, n)
	for i := range out {
		out[i] = math.Min(v.At(i+1), o.At(i+1))
	}
	return out
}

// ListIndex is where a policy's months fall in one of its lists read over
// time (TB1a §3.6): the one accessor's resolver, set up once per policy
// when its basis is resolved (ListIndexFor) and read every month with the
// policy month (RepeatingVector.AtMonth). The zero ListIndex is a list by
// policy year: month k of the policy reads element k/12, policy year
// k/12 + 1, exactly as At does. A table by calendar or projection year
// shifts the month and offsets the row instead; AtMonth holds its first
// row before the table and its last row past it (D8).
type ListIndex struct {
	shift, off int32 // month k reads row (k + shift)/12 + off
	// A table by two indexes but attained age × policy year is a grid,
	// row-major with cols columns (0: a list): month k reads column
	// (k + shift2)/12 + off2 of its row.
	shift2, off2, cols int32 // a negative width marks Continue by attained age
}

// row is the list row policy month k reads (before clamping).
func (ix ListIndex) row(k int) int { return (k+int(ix.shift))/12 + int(ix.off) }

// A grid's shift can also carry a fixed axis (issue age). The lower bits
// retain the month's offset and bit four turns off time on that axis.
const fixedListAxis = 16

func listAxisRow(k int, shift, offset int32) int {
	return (k+int(shift&15))/12*(1-int(shift>>4)) + int(offset)
}

// AtMonth is the rate in policy month k (0 = the issue month), as At reads
// policy year k/12 + 1 for the zero ListIndex: the row ix gives, the last
// repeating past the end and the first before the start; an empty vector
// is 0.
func (v RepeatingVector) AtMonth(ix ListIndex, k int) float64 {
	if len(v) == 0 {
		return 0
	}
	if ix.cols == 0 {
		return v[clamp(ix.row(k), len(v))]
	}
	n := int(ix.cols)
	x := listAxisRow(k, ix.shift, ix.off)
	y := listAxisRow(k, ix.shift2, ix.off2)
	if n < 0 {
		n = -n
		if y >= n {
			x = continuedIssueAge(x, y, n-1)
		}
	}
	return v[clamp(x, len(v)/n)*n+clamp(y, n)]
}

// AtMonthOr is AtMonth, or def when the vector is empty (a parameter not
// given), as AtOr.
func (v RepeatingVector) AtMonthOr(ix ListIndex, k int, def float64) float64 {
	if len(v) == 0 {
		return def
	}
	return v.AtMonth(ix, k)
}
