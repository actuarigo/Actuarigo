package invariants

import (
	"strings"
	"testing"
	"time"
)

// The suite's own test: each relation, run through the same function the
// relation's test uses, reports a difference when one error is planted in
// a throwaway copy of the inputs. A relation that cannot see a planted
// error would pass whatever the engine did.
func TestPlantedErrors(t *testing.T) {
	t.Parallel()
	v := valuations[0]
	caught := func(t *testing.T, what, d string) {
		t.Helper()
		if d == "" {
			t.Errorf("the relation did not catch %s", what)
			return
		}
		t.Logf("caught %s:\n%s", what, firstLines(d, 2))
	}
	// firstInForce is the index of the first record that is not a new
	// sale.
	firstInForce := func(records []record) int {
		for i, r := range records {
			if r["issue_date"] != v.Format(time.DateOnly) {
				return i
			}
		}
		t.Fatal("no in-force record")
		return -1
	}

	t.Run("roll-forward", func(t *testing.T) {
		t.Parallel()
		tp := templateNamed(t, "ul")
		m := newModel(t)
		interest, index := shiftScenarios(t, m)
		rr := newRollRun(t, m, tp, newRollContext(t, m, tp), v, interest, index, generate(t, tp).byVal[v])
		if len(rr.rolled) == 0 {
			t.Fatal("no record carried forward")
		}
		rolled := cloneRecords(rr.rolled)
		rolled[0]["account_value"] = fmtNum(num(rolled[0]["account_value"]) + 1)
		caught(t, "one record's account value perturbed by 1", rr.diff(t, "planted", rr.carried, rolled, nil))
	})
	t.Run("issue day", func(t *testing.T) {
		t.Parallel()
		tp := templateNamed(t, "term")
		records := generate(t, tp).byVal[v]
		i := firstInForce(records)
		d := issueDayDiff(t, newModel(t), tp, records, v, "planted_issueday", func(first []record) []record {
			issue := mustDate(first[i]["issue_date"])
			first[i]["issue_date"] = issue.AddDate(0, -1, 0).Format(time.DateOnly) // another month, not another day
			return first
		})
		caught(t, "one record issued a month earlier", d)
	})
	t.Run("heterogeneous split", func(t *testing.T) {
		t.Parallel()
		tp := templateNamed(t, "fda_glwb")
		m := newModel(t)
		// At u = 0 the split holds (nobody withdraws in either run): the
		// control, then the planted error on it.
		if d := splitDiff(t, m, tp, glwbBlock[tp.name], 0, nil); d != "" {
			t.Fatalf("the split at utilisation 0 does not hold:\n%s", d)
		}
		d := splitDiff(t, m, tp, glwbBlock[tp.name], 0, func(started, never []record) ([]record, []record) {
			never[0]["policy_count"] = fmtNum(num(never[0]["policy_count"]) * 1.001)
			return started, never
		})
		caught(t, "one cell's policies × 1.001", d)
	})
	t.Run("grouped == seriatim", func(t *testing.T) {
		t.Parallel()
		tp := templateNamed(t, "term")
		records := withTwins(tp, generate(t, tp).byVal[v], v)
		d, _ := groupedDiff(t, newModel(t), tp, records, v, "planted_grouping", func(rs []record) []record {
			rs[0]["policy_count"] = fmtNum(num(rs[0]["policy_count"]) * 1.0001)
			return rs
		})
		caught(t, "one record's policies × 1.0001 in the seriatim run", d)
	})
	t.Run("zero reinsurance", func(t *testing.T) {
		t.Parallel()
		tp := templateNamed(t, "term")
		m := newModel(t)
		records := generate(t, tp).byVal[v]
		m.writeProjection(t, projectionSpec{file: "planted_zero_none.yaml", valuation: v, lines: []genLine{{tp: tp, records: records, reinsurance: "none"}}})
		none := m.run(t, "planted_zero_none.yaml", runOpts{detail: true})
		d, err := zeroDiff(t, m, tp, records, v, none, "planted_zero", "coins_1pct", "coinsurance", "    quota_share: 0.01\n    allowance_pct_of_premium_by_policy_year: [0.0]\n")
		if err != nil {
			t.Fatal(err)
		}
		caught(t, "a treaty ceding 1%", d)
	})
	t.Run("closed block", func(t *testing.T) {
		t.Parallel()
		tp := templateNamed(t, "term")
		m := newModel(t)
		doc := mergedBasis(t, m, tp)
		// The modco interest 0.1% above the earned rate. (An allowance is no
		// planted error since SPEC_G2b: on the pv_cash_flows reserve the
		// ceded reserve values it, so the block still closes.)
		m.write(t, "gen/planted_treaties.yaml", strings.Replace(closedTreaties, "modco_rate: 0.05", "modco_rate: 0.051", 1))
		d := closedBlockDiff(t, m, tp, generate(t, tp).byVal[v], v, "planted_closed", closedBasis(t, doc, false), "gen/planted_treaties.yaml")
		caught(t, "a modco rate of 5.1% against an earned rate of 5%", d)
	})
	t.Run("count scaling", func(t *testing.T) {
		t.Parallel()
		tp := templateNamed(t, "spia")
		d := scalingDiff(t, newModel(t), tp, generate(t, tp).byVal[v], v, "planted_scaling", func(rs []record) []record {
			rs[0]["policy_count"] = fmtNum(num(rs[0]["policy_count"]) * 1.05)
			return rs
		})
		caught(t, "one record's policies × 10.5 instead of × 10", d)
	})
}

// firstLines is the first n lines of a report.
func firstLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}
