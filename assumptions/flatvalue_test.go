package assumptions

// flatIs reports whether v is the one value x for every policy.
func flatIs(v Varying[float64], x float64) bool {
	return v.IsFlat() && v.Values()[0] == x
}
