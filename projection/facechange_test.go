package projection

import (
	"strings"
	"testing"
)

// face_change_policy_year and face_before_change go together, the year 2 or
// later (USL01_2b): each is a load error naming the record.
func TestFaceChangeFields(t *testing.T) {
	for _, c := range []struct {
		year   int
		before float64
		want   string
	}{
		{6, 0, "give both or neither"},
		{0, 1000, "give both or neither"},
		{1, 1000, "must be 2 or later"},
		{6, -5, "must be positive"},
		{6, 1000, ""},
		{0, 0, ""},
	} {
		mp := ModelPoint{ID: "FC1", IssueAge: 45, Face: 1500, PolicyCount: 1, PremiumMode: Annual, PayYears: 55, ModalPremium: 30,
			Traditional: TraditionalTerms{FaceChangeYear: c.year, FaceBeforeChange: c.before}}
		err := mp.validateProduct(ProductWholeLife)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%d, %v: %v", c.year, c.before, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "FC1")):
			t.Errorf("%d, %v: err %v, want %q", c.year, c.before, err, c.want)
		}
	}
}
