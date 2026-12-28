package gui

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// ACT-192: a mix grouped by issue age only. In the older band the commonest
// premium mode is single (tied with monthly, first seen) and the commonest
// paying years are 3, which no policy combines: the copied point takes the
// paying years of the single-premium policies, and the plan loads. In the
// younger band one policy holds the commonest value of every field, and the
// point is those values, as before.
func TestRecentMixPointsAreValid(t *testing.T) {
	td := copyTree(t)
	head := "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort\n"
	row := func(id, sex, age, count, mode, years, prem string) string {
		return id + ",A," + sex + "," + age + ",2025-03-01,6000,0," + count + "," + mode + "," + years + "," + prem + ",N,,,N,,,,standard,nonsmoker,t\n"
	}
	inforce := head +
		row("S1", "F", "82", "3", "single", "1", "6000") + row("M1", "F", "81", "3", "monthly", "3", "180") +
		row("H1", "F", "83", "2", "semiannual", "3", "1100") + row("Q1", "M", "82", "1", "quarterly", "3", "550") + row("A1", "M", "80", "1", "annual", "5", "1300") +
		row("Y1", "M", "61", "5", "monthly", "10", "50") + row("Y2", "F", "62", "2", "annual", "5", "1000")
	for name, text := range map[string]string{
		"mix.csv":             inforce,
		"mix_projection.yaml": "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n  - {name: pre, product: preneed, inforce: mix.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml}\n",
		"mix_run.yaml":        "projection: mix_projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n",
	} {
		if err := os.WriteFile(filepath.Join(td, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{}
	s.prefs.RunFile = filepath.Join(td, "mix_run.yaml")
	rec := httptest.NewRecorder()
	handle(s.recentIssues)(rec, httptest.NewRequest("GET", "/api/newsales/recent?line=pre&months=24&group=issue_age:5", nil))
	var out struct {
		Columns []string
		Rows    [][]string
		Groups  []struct{ Policies float64 }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Rows) != 2 {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	at := func(r int, col string) string { return out.Rows[r][slices.Index(out.Columns, col)] }
	if at(0, "premium_mode") != "monthly" || at(0, "pay_years") != "10" || at(0, "sex") != "M" {
		t.Errorf("ages 60-64: %v", out.Rows[0])
	}
	if at(1, "premium_mode") != "single" || at(1, "pay_years") != "1" || at(1, "sex") != "F" {
		t.Errorf("ages 80-84: %v", out.Rows[1])
	}
	if out.Groups[1].Policies != 10 || !strings.HasPrefix(at(1, "weight"), "0.588") {
		t.Errorf("ages 80-84: %v policies, share %s", out.Groups[1].Policies, at(1, "weight"))
	}

	// The points load as a plan's.
	var cells strings.Builder
	cells.WriteString(strings.Join(out.Columns, ",") + "\n")
	for _, r := range out.Rows {
		cells.WriteString(strings.Join(r, ",") + "\n")
	}
	plan := "issues: [{from: 2026-02, to: 2026-12, policies_per_year: 10}]\ncells: c.csv\ncells_layout: builtin:standard\n"
	p, err := runner.CheckPlanText(filepath.Join(td, "sales_pre_nb.yaml"), []byte(plan), []byte(cells.String()), nil, projection.ProductPreneed, nil, nil)
	if err != nil || len(p.Cells) != 2 {
		t.Fatalf("the copied points: %v\n%s", err, cells.String())
	}
	total := 0.0
	for _, c := range p.Cells {
		total += c.Weight
	}
	if math.Abs(total-1) > 1e-12 {
		t.Errorf("shares total %v", total)
	}
}
