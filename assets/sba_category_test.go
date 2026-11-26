package assets

import (
	"testing"
	"unsafe"
)

// Match the pre-reporting holding strides: these are copied for every holding
// in the monthly projection, including when no reporting basis runs.
func TestSBACategoryPreservesHoldingFootprint(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("64-bit baseline footprint")
	}
	if got := unsafe.Sizeof(Bond{}); got != 592 {
		t.Errorf("Bond stride %d, baseline 592 (600 before US2a packed its bools)", got)
	}
	if got := unsafe.Sizeof(HoldingRow{}); got != 432 {
		t.Errorf("HoldingRow stride %d, baseline 432", got)
	}
	for category, want := range map[SBACategory]string{SBAUncategorised: "", SBAAcceptable: "acceptable", SBAApproval: "approval", SBALimited: "limited", SBANotEligible: "not_eligible"} {
		if category.String() != want {
			t.Errorf("category %d = %q, want %q", category, category.String(), want)
		}
	}
}
