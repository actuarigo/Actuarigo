package reserves

import "testing"

func TestAuditModel830DefaultMortalityRatioFloor(t *testing.T) {
	// §4B and A-830 ¶5: mortality declines from .10 to .09 so the
	// raw ratio is .90 but the minimum is 1. Equal premiums have a
	// ratio of 1, which does not exceed 1, so there is one segment.
	g := []float64{0, 100, 100}
	q := []float64{0, .10, .09}
	if s := segmentsOf(g, q, 2, 0); len(s) != 1 {
		t.Fatalf("equal premiums with declining mortality: got %s, want one segment", segsString(s))
	}
}

func TestModel830RatioFloorKeepsSection7Scope(t *testing.T) {
	g, q := []float64{0, 100, 100}, []float64{0, .10, .09}
	// The old comparison's .90 ratio applies on the separate Section
	// 7 path without an adjustment. With a positive adjustment its
	// existing floor still applies.
	if s := segmentByMortality(g, q, 2, 0, false); len(s) != 2 {
		t.Fatalf("Section 7 segments without adjustment %s, want two", segsString(s))
	}
	if s := segmentByMortality(g, q, 2, .01, false); len(s) != 1 {
		t.Fatalf("Section 7 segments with adjustment %s, want one", segsString(s))
	}
}
