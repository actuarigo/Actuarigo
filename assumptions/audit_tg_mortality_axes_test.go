//go:build audit

package assumptions

import (
	"math"
	"strings"
	"testing"
)

func TestAuditTGInterpolateMortalityBetweenRows(t *testing.T) {
	table, err := ReadSelectUltimateCSV("mortality by attained and issue age.csv", strings.NewReader(`# actuarigo table: 1
# units: rate
# between rows: interpolate
attained_age,issue_age,rate
40,40,0.01
40,42,0.05
42,40,0.03
42,42,0.07
`))
	if err != nil {
		t.Fatal(err)
	}
	// At issue age 41 the issue-age column uses step (age 40). Policy year
	// 1 is attained age 41, halfway between attained-age rows 40 and 42.
	// The selected column therefore gives (.01 + .03) / 2 = .02.
	if got := table.Qx(41, 1); math.Abs(got-.02) > 1e-12 {
		t.Fatalf("issue age 41, policy year 1: annual q = %g, want .02 (interpolate attained-age rows, not issue-age columns)", got)
	}
}
