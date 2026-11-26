package runner

// A change in the face marked in the in-force record (the fields
// face_change_policy_year and face_before_change) is valued only by a
// nonforfeiture basis with the change-in-benefit allowance
// (reserves/us_snfl_change.go). On a line whose basis does not take it, or
// with no nonforfeiture basis, the record runs as one without the fields:
// from issue on its current face. The run log says so once per line, with
// the count (decided 2026-11-13; to revisit after the beta).

import (
	"fmt"

	"github.com/actuarigo/actuarigo/reserves"
)

// faceChangeNote is the run log's note for a line with n accepted records
// marking a change in the face, on the nonforfeiture basis nf (nil for
// none); "" when there are none or the basis values the change.
func faceChangeNote(line string, nf *reserves.USSNFL, n int) string {
	if n == 0 || nf != nil && nf.ValuesBenefitChange() {
		return ""
	}
	why := "the line has no nonforfeiture basis"
	if nf != nil {
		why = "the line's nonforfeiture basis does not take the change-in-benefit allowance"
	}
	return fmt.Sprintf("note        %s: %d records mark a change in the face amount (the policy year of the change and the face before it): "+
		"the change is not valued, and each runs from issue on its current face, as a record without them, because %s", line, n, why)
}
