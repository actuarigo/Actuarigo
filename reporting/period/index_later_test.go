package period

import "testing"

// Later follows the chain from a date: a successor's successor too, a
// draft left out (it has nothing to run again), a close on another prior
// not.
func TestIndexLater(t *testing.T) {
	x := &Index{Periods: []Entry{
		{Date: "2026-03-31", Prior: "none", State: StateSigned},
		{Date: "2026-06-30", Prior: "2026-03-31", State: StateSigned},
		{Date: "2026-09-30", Prior: "2026-06-30", State: StateNeedsRerun},
		{Date: "2026-10-31", Prior: "2026-03-31", State: StateDraft},
		{Date: "2026-12-31", Prior: "2026-09-30", State: StateOpen},
	}}
	var got []string
	for _, e := range x.Later("2026-06-30") {
		got = append(got, e.Date)
	}
	if len(got) != 2 || got[0] != "2026-09-30" || got[1] != "2026-12-31" {
		t.Fatalf("Later(2026-06-30) = %v", got)
	}
	if n := len(x.Later("2026-12-31")); n != 0 {
		t.Fatalf("the last close has %d later", n)
	}
}
