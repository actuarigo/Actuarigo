//go:build audit

package assumptions

import (
	"fmt"
	"strings"
	"testing"
)

func TestAuditImprovementAgeBoundR2(t *testing.T) {
	for _, tc := range []struct {
		age   int
		valid bool
	}{{150, true}, {151, false}} {
		s, err := ReadImprovementScaleCSV("scale.csv", strings.NewReader(fmt.Sprintf("attained_age,rate\n%d,0.01\n", tc.age)))
		if tc.valid && (err != nil || s.Rate(tc.age, 2026) != 0.01) {
			t.Fatalf("ordinary boundary age %d did not load: %v", tc.age, err)
		}
		if !tc.valid && (err == nil || !strings.Contains(err.Error(), "not an attained age")) {
			t.Fatalf("age %d should be refused by the age bound, got %v", tc.age, err)
		}
	}
}
