package assumptions

import (
	"strings"
	"testing"
)

func TestAuditTGHeldMortalityColumnDoesNotEndTable(t *testing.T) {
	table, err := ReadSelectUltimateCSV("simplified mortality.csv", strings.NewReader(`# actuarigo table: 1
# units: rate
# past last column: hold
issue_age,policy_year,rate
40,1,0.01
40,2,0.02
41,1,0.03
41,2,0.04
`))
	if err != nil {
		t.Fatal(err)
	}
	m := ExperienceMortality{Table: table, Scalar: 1}
	// At issue age 40 and policy year 4 the stated hold rule keeps that issue age's
	// year-2 rate of .02. Neither axis says to stop and no table rate reaches 1.
	if q := m.Qx(40, 4, 2030, 2027); q.Q != .02 {
		t.Fatalf("issue age 40, policy year 4: annual experience q = %.2f, want .02; raw table q = %.2f", q.Q, q.Table)
	}
}

func TestSingleHeldMortalityColumnKeepsIssueAgeCoverage(t *testing.T) {
	table := endTable(t, `# actuarigo table: 1
# past last column: hold
issue_age,policy_year,rate
40,1,0.02
41,1,1
`)
	if q, err := table.QxStrict(40, 30); err != nil || q != .02 || table.Ended(40, 30) {
		t.Fatalf("covered issue age 40: q = %g, error = %v, ended = %v", q, err, table.Ended(40, 30))
	}
	if _, err := table.QxStrict(42, 1); err == nil {
		t.Error("issue age 42 is not covered")
	}
	if !table.Ended(41, 30) {
		t.Error("the held rate of 1 still ends the table")
	}
}
