package projection

import "testing"

func TestInforceFlagSpellings(t *testing.T) {
	for _, field := range []int{fROP, fGraded, fGLWBStarted} {
		for text, want := range map[string]bool{"yes": true, "TRUE": true, "1": true, "y": true, "No": false, "false": false, "0": false, "n": false} {
			var col record
			col[field] = text
			r := fieldReader{col: &col}
			if got := r.yesNo(field); got != want || !r.errs.Empty() {
				t.Fatalf("field %d, %q: %v, %v", field, text, got, r.errs)
			}
		}
	}
}
