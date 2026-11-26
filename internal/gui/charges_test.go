package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// chargeRule is a value as the page holds a Varying field's one rule.
func chargeRule(v any) []any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }

// POST /api/charges/coi-check compares the current COI rates with the
// guaranteed table's at every issue age and policy year, as the projection
// does: on a made-up table above its maximum at ages 63 to 65 and 69, it
// says so and lists the cells; scaled down, below at every age; the same
// table on both sides, at the maximum; no maximum, or one that varies by
// policy, says so.
func TestCOICheckEndpoint(t *testing.T) {
	dir := t.TempDir()
	var cur, max strings.Builder
	cur.WriteString("attained_age,rate\n")
	max.WriteString("attained_age,rate\n")
	for a := 60; a <= 70; a++ {
		r := float64(a-50) / 2 // per 1,000
		m := r * 1.5
		if a >= 63 && a <= 65 || a == 69 {
			m = r * 0.9
		}
		cur.WriteString(fmtNum(float64(a)) + "," + fmtNum(r) + "\n")
		max.WriteString(fmtNum(float64(a)) + "," + fmtNum(m) + "\n")
	}
	os.WriteFile(filepath.Join(dir, "coi.csv"), []byte(cur.String()), 0o644)
	os.WriteFile(filepath.Join(dir, "max.csv"), []byte(max.String()), 0o644)
	doc := filepath.Join(dir, "ul.yaml")
	post := func(values map[string]any) coiCheck {
		t.Helper()
		raw, _ := json.Marshal(coiCheckRequest{Path: doc, Product: "ul", Value: values})
		rec := httptest.NewRecorder()
		handle((&Server{}).chargesCOICheck)(rec, httptest.NewRequest("POST", "/api/charges/coi-check", bytes.NewReader(raw)))
		var out coiCheck
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%v: %s", err, rec.Body.String())
		}
		return out
	}
	v := map[string]any{"universal_life.coi.table": chargeRule("coi.csv"), "universal_life.coi.guaranteed_table": chargeRule("max.csv"),
		"universal_life.coi.scalar": chargeRule(1.0)}
	got := post(v)
	if got.Status != "above" || got.Text != "Above at ages 63–65 and age 69" || !slices.Equal(got.Ages, [][2]int{{63, 65}, {69, 69}}) {
		t.Errorf("above: %+v", got)
	}
	// Ultimate only: one cell per attained age from each issue age.
	if got.Count == 0 || got.Cells[0] != (coiCell{IssueAge: 60, PolicyYear: 4, AttainedAge: 63}) {
		t.Errorf("cells: %d, first %+v", got.Count, got.Cells)
	}
	v["universal_life.coi.scalar"] = chargeRule(0.8)
	if got := post(v); got.Status != "below" || got.Text != "Below at every age" {
		t.Errorf("scaled down: %+v", got)
	}
	v["universal_life.coi.guaranteed_table"] = chargeRule("coi.csv")
	v["universal_life.coi.scalar"] = chargeRule(1.0)
	if got := post(v); got.Status != "at" {
		t.Errorf("the same table: %+v", got)
	}
	v["universal_life.coi.guaranteed_table"] = nil
	if got := post(v); got.Status != "none" || got.Text != "No maximum" {
		t.Errorf("no maximum: %+v", got)
	}
	v["universal_life.coi.guaranteed_table"] = []any{map[string]any{"when": map[string]any{"plan": "A"}, "value": "max.csv"}, map[string]any{"when": map[string]any{}, "value": "coi.csv"}}
	if got := post(v); got.Status != "unchecked" {
		t.Errorf("varies by policy: %+v", got)
	}
}

// The shipped guaranteed fixture: its maximum COI table is 95% of the
// current table's rates from attained age 75, so the standard rates are
// above it from 75 to the table's end (age 120), and below it at a scale
// of 0.90.
func TestCOICheckFixture(t *testing.T) {
	dir, _ := filepath.Abs("../../testdata")
	v := map[string]any{"universal_life.coi.table": chargeRule("ul_coi_select_ultimate.csv"), "universal_life.coi.guaranteed_table": chargeRule("ul_guaranteed_coi.csv"),
		"universal_life.coi.scalar": chargeRule(1.0)}
	got := checkCOI(dir, ulPrefix, v)
	if got.Status != "above" || !slices.Equal(got.Ages, [][2]int{{75, 120}}) {
		t.Errorf("standard: %s %v", got.Text, got.Ages)
	}
	v["universal_life.coi.scalar"] = chargeRule(0.9)
	if got := checkCOI(dir, ulPrefix, v); got.Status != "below" {
		t.Errorf("at 0.90: %+v", got)
	}
}

func TestCOICheckDefersDatedTables(t *testing.T) {
	dir := t.TempDir()
	for _, axis := range []struct{ key, year string }{{"calendar_year", "2026"}, {"projection_year", "1"}} {
		body := axis.key + ",rate\n" + axis.year + ",3\n"
		if err := os.WriteFile(filepath.Join(dir, axis.key+".csv"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, side := range []string{"coi.table", "coi.guaranteed_table"} {
			t.Run(axis.key+"/"+side, func(t *testing.T) {
				values := map[string]any{ulPrefix + "coi.table": chargeRule("5"), ulPrefix + "coi.guaranteed_table": chargeRule("4")}
				values[ulPrefix+side] = chargeRule(map[string]any{"file": axis.key + ".csv", "between": "step"})
				got := checkCOI(dir, ulPrefix, values)
				if got.Status != "unchecked" || !strings.Contains(got.Text, "rates by calendar or projection year") || len(got.Grid) > 0 {
					t.Fatalf("dated table: %+v", got)
				}
			})
		}
		values := map[string]any{ulPrefix + "coi.table": chargeRule("5"), ulPrefix + "coi.guaranteed_table": chargeRule("4")}
		if got := checkCOIWith(dir, ulPrefix, values, body); got.Status != "unchecked" || !strings.Contains(got.Text, "rates by calendar or projection year") {
			t.Fatalf("unsaved dated table: %+v", got)
		}
	}
}

// The charges table's read-back names the charges above their maximums,
// the years, and what is charged; the charges with no maximum; and says
// when no maximum is set at all. A load split at target reads its parts,
// capped by the whole load's maximum when they have none of their own.
func TestDescribeCharges(t *testing.T) {
	p := ulPrefix
	say := func(v map[string]any) string {
		t.Helper()
		d, err := describeValue(describeRequest{Product: "ul", Key: p + "coi.guaranteed_table", Value: v})
		if err != nil || len(d.Errors) > 0 {
			t.Fatalf("%v %+v", err, d.Errors)
		}
		return d.Text
	}
	v := map[string]any{p + "charges.premium_load_by_policy_year": chargeRule([]any{0.06}), p + "charges.policy_fee_monthly": chargeRule(10.0),
		p + "charges.per_1000_face_monthly_by_policy_year": chargeRule([]any{0.12}), p + "charges.pct_of_av_annual": chargeRule(0.001)}
	if got := say(v); got != "No guaranteed maximums are set: every charge is taken at its current rate." {
		t.Errorf("no maximums: %q", got)
	}
	v[p+"charges.guaranteed.per_1000_face_monthly_by_policy_year"] = chargeRule([]any{0.10, 0.10, 0.10, 0.10, 0.10, 0.10, 0.10, 0.10, 0.10, 0.10, 0.15})
	v[p+"charges.guaranteed.policy_fee_monthly"] = chargeRule(12.0)
	want := "Current charges are at or below their guaranteed maximums, except the charge per 1,000 of face in years 1–10: 0.12 is above the 0.1 maximum, so 0.1 is charged."
	if got := say(v); !strings.HasPrefix(got, want) || !strings.Contains(got, "No maximum is set for the cost of insurance, the premium load, the charge per premium paid and the charge on the account value.") {
		t.Errorf("per 1,000 above in years 1–10:\n%q", got)
	}
	v[p+"charges.policy_fee_monthly"] = chargeRule(15.0)
	if got := say(v); !strings.Contains(got, "the policy fee: 15 is above the 12 maximum, so 12 is charged") {
		t.Errorf("the fee above: %q", got)
	}
	v[p+"charges.premium_load_up_to_target_by_policy_year"] = chargeRule([]any{0.08})
	v[p+"charges.premium_load_excess_by_policy_year"] = chargeRule([]any{0.02})
	v[p+"charges.guaranteed.premium_load_by_policy_year"] = chargeRule([]any{0.05})
	if got := say(v); !strings.Contains(got, "the premium load up to target in every policy year: 8% is above the 5% maximum, so 5% is charged") || strings.Contains(got, "above target in") {
		t.Errorf("the split load: %q", got)
	}
}
