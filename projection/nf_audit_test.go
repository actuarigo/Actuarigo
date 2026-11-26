package projection

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// nf-03 (SPEC_F2e): a plan coded "ALL" is a group of its own, apart from
// the total, which GroupKeys puts last; both print as TotalLabel.
func TestAuditPlanCodeALLGroups(t *testing.T) {
	e := tradEngine(t, 12)
	a := ModelPoint{ID: "a", PlanCode: "A", IssueAge: 40, Face: 100000, PolicyCount: 1, PremiumMode: Annual, PayYears: 20, ModalPremium: 1500}
	x := a
	x.ID, x.PlanCode = "x", "ALL"
	res, err := e.Run(context.Background(), NewSliceSource([]ModelPoint{a, x}), RunOptions{GroupBy: func(mp ModelPoint) string { return mp.PlanCode }})
	if err != nil {
		t.Fatal(err)
	}
	keys := res.GroupKeys()
	if !slices.Equal(keys, []string{"A", "ALL", TotalGroup}) {
		t.Fatalf("group keys %q, want A, the plan ALL and the total", keys)
	}
	if res.Groups["A"].Records != 1 || res.Groups["ALL"].Records != 1 || res.Groups[TotalGroup].Records != 2 {
		t.Errorf("records: A %d, plan ALL %d, total %d", res.Groups["A"].Records, res.Groups["ALL"].Records, res.Groups[TotalGroup].Records)
	}
	labels := make([]string, len(keys))
	for i, k := range keys {
		labels[i] = GroupLabel(k)
	}
	if !slices.Equal(labels, []string{"A", "ALL", "ALL"}) {
		t.Errorf("labels %q", labels)
	}
	if GroupKeyOf("ALL") != TotalGroup || GroupKeyOf("A") != "A" {
		t.Error("a name read back as ALL means the total")
	}
	if w := PlanCodeTotalWarning("wl", res, false); w == "" {
		t.Error("no warning for a plan coded ALL")
	}
	delete(res.Groups, "ALL")
	if w := PlanCodeTotalWarning("wl", res, true); w != "" {
		t.Errorf("warning without a plan coded ALL: %s", w)
	}
}

// A plan code with a control character is refused, so no plan code can be
// the total's key; ALL and ordinary codes load.
func TestPlanCodeControlCharacter(t *testing.T) {
	read := func(plan string) (ModelPoint, error) {
		var col record
		for i, d := range inforceFields {
			col[i] = d.dflt
		}
		for k, x := range map[string]string{"id": "P1", "sex": "M", "issue_age": "50", "issue_date": "2020-01-01", "face": "1000",
			"policy_count": "1", "premium_mode": "single", "pay_years": "1", "modal_premium": "700"} {
			col[fieldNum(t, k)] = x
		}
		col[fieldNum(t, "plan_code")] = plan
		return buildModelPoint(&col)
	}
	for _, p := range []string{TotalGroup, "A\tB", "A\x7f"} {
		if _, err := read(p); err == nil || !strings.Contains(err.Error(), "control character") {
			t.Errorf("plan code %q: %v, want refused", p, err)
		}
	}
	for _, p := range []string{"ALL", "A1", "", "Plan 7 ü"} {
		if mp, err := read(p); err != nil || mp.PlanCode != p {
			t.Errorf("plan code %q: %v", p, err)
		}
	}
}
