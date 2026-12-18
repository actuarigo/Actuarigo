package compile

import "testing"

// TestNodeOfMember: a node ID's member as MemberOf reads it, and a unit
// whose name holds a slash (a grouping keyed on more than one field); a
// part node after the member is not the member's.
func TestNodeOfMember(t *testing.T) {
	for _, tc := range []struct {
		id, member string
		want       bool
	}{
		{"ebs/bel/block=b1", "block=b1", true},
		{"vm20/dr/unit=ten", "unit=ten", true},
		{"ifrs17/ra/unit=spia/female", "unit=spia/female", true},
		{"ifrs17/ra/unit=spia/female", "unit=female", false},
		{"ifrs17/ra/unit=spia/female/combined", "unit=spia/female", false},
		{"vm20/dr/unit=ten", "unit=te", false},
	} {
		if got := NodeOfMember(tc.id, tc.member); got != tc.want {
			t.Errorf("NodeOfMember(%q, %q) = %v, want %v", tc.id, tc.member, got, tc.want)
		}
	}
}
