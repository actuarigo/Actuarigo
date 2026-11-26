package gui

import (
	"strings"
	"testing"
)

// TB2a: the column picker's types and Varies by's record counts. A
// column's dates are counted (issue_date: a date column), the rule
// conditions' values carry their records as a rule writes the value
// (sex: male, female), and an asset class's summary has its columns'
// facts too.
func TestSummaryTypesAndDimCounts(t *testing.T) {
	s, _, _ := countsModel(t)
	sum, err := s.summaryFor("", "", "a")
	if err != nil || sum.Error != "" {
		t.Fatal(err, sum.Error)
	}
	if f := sum.ColumnFacts["issue_date"]; f.Filled != 3 || f.Dates != 3 {
		t.Errorf("issue_date: %+v", f)
	}
	if f := sum.ColumnFacts["plan_code"]; f.Dates != 0 {
		t.Errorf("plan_code: %+v", f)
	}
	sex := sum.Dims["sex"]
	if sex == nil || sex.Counts["male"] != 1 || sex.Counts["female"] != 1 {
		t.Errorf("sex dim: %+v", sex)
	}
	if plan := sum.Dims["plan"]; plan == nil || plan.Counts["T10"] != 3 {
		t.Errorf("plan dim: %+v", plan)
	}

	cs, _ := scheduledModel(t)
	cml := classSummaryOf(t, cs, "scheduled_mortgages")
	if len(cml.ColumnFacts) != len(cml.Columns) || len(cml.Columns) == 0 {
		t.Fatalf("class facts for %d of %d columns", len(cml.ColumnFacts), len(cml.Columns))
	}
	if f := cml.ColumnFacts["origination_date"]; f == nil || f.Filled == 0 || f.Dates != f.Filled {
		t.Errorf("origination_date: %+v", f)
	}
}

// TB2a: the check covers a from_table pick on any key: one number per
// record (a scalar), a list by attained age (a key read over time), the
// records without a row named in the page's words; a table that does not
// load gives its errors and no count.
func TestFromTableCheck(t *testing.T) {
	scalar := "plan_code,value\nT20,1.0\nT30,0.9\n"
	byAge := "plan_code,attained_age,rate\nT20,30,0.05\nT20,60,0.04\nT30,30,0.03\nT30,60,0.02\nT65,30,0.01\nT65,60,0.01\nT2065,30,0.01\nT2065,60,0.01\n"
	broken := "plan_code\nT20\n"
	s := rateTableModel(t, map[string]string{"scalar.csv": scalar, "byage.csv": byAge, "broken.csv": broken})

	c := postRateTableCheck(t, s, rateTableCheckReq{Line: "attributes", Key: "mortality.scalar", File: "scalar.csv"})
	if !c.Checked || c.Records != 8 || c.Missing == 0 || len(c.Combos) == 0 || len(c.Errors) != 0 {
		t.Fatalf("scalar: %+v", c)
	}
	for _, x := range c.Combos {
		if strings.Contains(x.Words, "plan_code") || !strings.HasPrefix(x.Combo, "plan_code ") || x.Words == "" {
			t.Errorf("combination %+v: its words name the key", x)
		}
	}
	c = postRateTableCheck(t, s, rateTableCheckReq{Line: "attributes", Key: "lapse.rates_by_policy_year", File: "byage.csv"})
	if !c.Checked || c.Missing != 0 || len(c.Errors) != 0 {
		t.Errorf("by attained age: %+v", c)
	}
	c = postRateTableCheck(t, s, rateTableCheckReq{Line: "attributes", Key: "mortality.scalar", File: "broken.csv"})
	if c.Checked || len(c.Errors) == 0 {
		t.Errorf("broken: %+v", c)
	}
	// A rate table key's index column reads as the rows' index (TB1a's
	// attained age), not as an unknown key column.
	c = postRateTableCheck(t, s, rateTableCheckReq{Line: "attributes", Key: "lapse.rates_table", File: "byage.csv"})
	if got := hows(c); !strings.Contains(got, "attained_age:year:") || !c.Checked {
		t.Errorf("rate table by attained age: %s %+v", got, c)
	}
}

// TB2a: a rule's own table (a Varies by row on Table) counts only the
// records the rule matches.
func TestRuleTableCheck(t *testing.T) {
	s := rateTableModel(t, map[string]string{"bank.csv": "Channel,value\nbank,1.1\n"})
	c := postRateTableCheck(t, s, rateTableCheckReq{Line: "attributes", Key: "mortality.scalar", File: "bank.csv", Shape: "number", Rule: map[string]any{"plan": "T20"}})
	if !c.Checked || c.Records != 3 || c.Missing != 2 || len(c.Errors) != 0 { // T20 bank finds its row; T20 direct and blank (direct) do not
		t.Fatalf("a row's table: %+v", c)
	}
}
