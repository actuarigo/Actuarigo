package compile

import "testing"

// TestRecognitionCostScenariosText: the onerous test's line in every shape
// (K72): one path or none projected on the scenarios reads the one-path
// line; all on the scenarios the scenarios line; a mix splits the count,
// singular and plural on each side.
func TestRecognitionCostScenariosText(t *testing.T) {
	for _, c := range []struct {
		n, onPaths, paths int
		want              string
	}{
		{0, 0, 3, "IFRS 17: 0 contracts recognized at this close were projected once more to test whether they are onerous."},
		{1, 0, 1, "IFRS 17: 1 contract recognized at this close was projected once more to test whether it is onerous."},
		{21, 0, 1, "IFRS 17: 21 contracts recognized at this close were projected once more to test whether they are onerous."},
		{21, 1, 1, "IFRS 17: 21 contracts recognized at this close were projected once more to test whether they are onerous."},
		{20, 0, 3, "IFRS 17: 20 contracts recognized at this close were projected once more to test whether they are onerous."},
		{1, 1, 3, "IFRS 17: 1 contract recognized at this close was projected once more on each of the close's 3 scenarios to test whether it is onerous."},
		{5, 5, 2, "IFRS 17: 5 contracts recognized at this close were projected once more on each of the close's 2 scenarios to test whether they are onerous."},
		{21, 1, 3, "IFRS 17: 21 contracts recognized at this close were projected once more to test whether they are onerous: 1 on each of the close's 3 scenarios, and 20 once, as their lines read no scenarios."},
		{2, 1, 3, "IFRS 17: 2 contracts recognized at this close were projected once more to test whether they are onerous: 1 on each of the close's 3 scenarios, and 1 once, as its line reads no scenarios."},
		{7, 6, 1000, "IFRS 17: 7 contracts recognized at this close were projected once more to test whether they are onerous: 6 on each of the close's 1000 scenarios, and 1 once, as its line reads no scenarios."},
		{9, 4, 3, "IFRS 17: 9 contracts recognized at this close were projected once more to test whether they are onerous: 4 on each of the close's 3 scenarios, and 5 once, as their lines read no scenarios."},
	} {
		if got := RecognitionCostScenariosText(c.n, c.onPaths, c.paths); got != c.want {
			t.Errorf("(%d, %d, %d) = %q, want %q", c.n, c.onPaths, c.paths, got, c.want)
		}
	}
}
