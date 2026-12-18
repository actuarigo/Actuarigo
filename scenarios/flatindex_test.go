package scenarios

import "testing"

// TestFlatIndex: a valuation's flat index reads a constant level (a 0%
// return) for an index it does not have, on every path; a set that is not
// flat still refuses an index it does not have.
func TestFlatIndex(t *testing.T) {
	flat := FlatIndexLevels(3)
	k, err := flat.IndexColumn("NDX")
	if err != nil || !flat.Constant(k) {
		t.Fatalf("NDX: column %d, %v", k, err)
	}
	for sc := 1; sc <= 3; sc++ {
		if r, err := flat.TermReturn(sc, 7, 12, k); err != nil || r != 0 {
			t.Errorf("path %d: return %v, %v", sc, r, err)
		}
	}
	set := IndexLevels{Indices: []string{"SP500"}, Scenarios: []IndexScenario{{Number: 1, Levels: [][]float64{{100}, {110}}}}}
	if _, err := set.IndexColumn("NDX"); err == nil {
		t.Error("a set that is not flat gives an index it does not have")
	}
	set.Flat = true
	k, err = set.IndexColumn("NDX")
	if err != nil || k != 1 || !set.Constant(k) || set.Constant(0) {
		t.Fatalf("NDX on a flat set: %d, %v", k, err)
	}
	if r, _ := set.TermReturn(1, 0, 1, 0); r < 0.0999 || r > 0.1001 {
		t.Errorf("SP500 on a flat set returns %v, want its own 10%%", r)
	}
	if r, _ := set.TermReturn(1, 0, 1, k); r != 0 {
		t.Errorf("NDX on a flat set returns %v, want 0", r)
	}
}
