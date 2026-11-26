package period

import (
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// A period's graph runs inside the engine's in-flight limit, a test's
// override included (VB01_13a), not yamlx.MaxInFlightBytes by hand.
func TestGraphBudgetFollowsInFlightLimit(t *testing.T) {
	if b := graphBudget(3); b.Bytes != yamlx.MaxInFlightBytes || b.Workers != 3 {
		t.Errorf("default budget %+v", b)
	}
	restore := projection.SetInFlightLimitForTest(12345)
	defer restore()
	if b := graphBudget(0); b.Bytes != 12345 {
		t.Errorf("budget bytes %d under a lowered in-flight limit, want 12345", b.Bytes)
	}
}
