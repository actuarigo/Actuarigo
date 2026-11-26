package aoc

import (
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// US5: the economic rung takes the files the period's market snapshot
// names that the prior's set does not hold (a close's own GOES files); a
// path the set holds keeps its file, and files of other roles are not
// taken.
func TestWithNewNamedFiles(t *testing.T) {
	cur := InputSet{files: map[string]entry{
		"curves.csv":          {hash: store.Hash("prior curves"), roles: []string{period.RoleNamed}},
		"goes/2026/stoch.csv": {hash: store.Hash("2026"), roles: []string{period.RoleNamed}},
	}}
	from := InputSet{files: map[string]entry{
		"curves.csv":          {hash: store.Hash("period curves"), roles: []string{period.RoleNamed}},
		"goes/2027/stoch.csv": {hash: store.Hash("2027"), roles: []string{period.RoleNamed}},
		"inforce.csv":         {hash: store.Hash("inforce"), roles: []string{"inforce"}},
	}}
	got := cur.withNew(period.RoleNamed, from)
	want := map[string]store.Hash{"curves.csv": "prior curves", "goes/2026/stoch.csv": "2026", "goes/2027/stoch.csv": "2027"}
	if len(got.files) != len(want) {
		t.Fatalf("files %v", got.files)
	}
	for p, h := range want {
		if got.files[p].hash != h {
			t.Errorf("%s: %s, want %s", p, got.files[p].hash, h)
		}
	}
	if len(cur.files) != 2 {
		t.Error("withNew changed its receiver")
	}
}
