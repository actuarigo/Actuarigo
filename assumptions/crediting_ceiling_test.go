package assumptions

import (
	"strings"
	"testing"
)

// A negative crediting ceiling is refused for being negative, not as below
// the floor, when it is above an even lower floor (group 229,
// LIM-SHARED-007); a ceiling below the floor is still refused as that.
func TestCreditingCeilingNegativeMessage(t *testing.T) {
	for name, c := range map[string]struct{ floor, ceiling, want, not string }{
		"negative, above the floor": {"floor: -0.99998", "ceiling: -0.9999", "ceiling = -0.9999 must not be negative", "below the floor"},
		"below the floor":           {"floor: 0.05", "ceiling: 0.02", "ceiling = 0.02 must not be below the floor 0.05", "negative"},
	} {
		_, err := loadFixture(t, fdaWithLeaves(t, fixtureFloor, c.floor, "ceiling: 0.20", c.ceiling))
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), c.not) {
			t.Errorf("%s: err = %v, want %q and no %q", name, err, c.want, c.not)
		}
	}
}
