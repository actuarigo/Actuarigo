package period

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
)

func TestUF1cCloseResults(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	t.Run("two-entity fixture", func(t *testing.T) {
		m, dir := twoEntities(t)
		shortened(t, dir)
		for entity, expected := range map[string][]string{
			"a": {"a_term/term", "a_ulsg/ulsg", "a_wl/all_other"},
			"b": {"b_term/term"},
		} {
			_, p, _ := firstClose(t, m, entity+"_stat")
			got := checkUF1cOldDerivations(t, p)
			if names := got.ExclusionGroupNames["vm20"]; !slices.Equal(names, expected) {
				t.Errorf("%s's group choices = %v, want %v", entity, names, expected)
			}
		}
	})
	t.Run("all-products fixture", func(t *testing.T) {
		run, _, _ := allProductsRun(t, func(t *testing.T, dir string) { addRefused(t, dir, "") })
		got := checkUF1cOldDerivations(t, run.p)
		if len(got.EntityNotValued) != len(allProductsRefused) {
			t.Fatalf("not valued = %+v", got.EntityNotValued)
		}
		for _, row := range got.EntityNotValued {
			if row.Entity != "co" || row.Count != 1 || !slices.Contains(run.info, row.Text) {
				t.Errorf("not valued = %+v, old information %v", row, run.info)
			}
		}
	})
	t.Run("uncovered and rejected counts", func(t *testing.T) {
		m, dir := allProducts(t)
		val := filepath.Join(dir, "valuation.yaml")
		write(t, val, strings.Replace(readText(t, val), "closes: closes\n", "closes: closes\nsettings:\n  elections: {entities: {co: [vm22_early]}}\n", 1))
		_, p, _ := firstClose(t, m, "us_stat_all")
		got, err := p.CloseResults()
		if err != nil || got == nil {
			t.Fatalf("close results = %+v, %v", got, err)
		}
		if len(got.EntityNotValued) != 1 || got.EntityNotValued[0].Count != 4 || got.EntityNotValued[0].Entity != "co" ||
			!strings.HasPrefix(got.EntityNotValued[0].Text, "4 records are not valued: VM-22 ") {
			t.Errorf("VM-22 counts = %+v", got.EntityNotValued)
		}

		m, dir = twoEntities(t)
		shortened(t, dir)
		path := filepath.Join(dir, "inforce", "b_term.csv")
		raw := readText(t, path)
		first := strings.Split(raw, "\n")[1]
		bad := strings.Replace(strings.Replace(first, "B10P_M40_2022", "rejected", 1), ",40,2022", ",bad age,2022", 1)
		write(t, path, strings.TrimSuffix(raw, "\n")+"\n"+bad+"\n")
		_, p, _ = firstClose(t, m, "b_stat")
		got, err = p.CloseResults()
		if err != nil || got == nil {
			t.Fatalf("close results = %+v, %v", got, err)
		}
		if len(got.EntityNotValued) != 1 || got.EntityNotValued[0].Count != 1 || got.EntityNotValued[0].Entity != "b" ||
			!strings.HasPrefix(got.EntityNotValued[0].Text, "1 record was rejected by the in-force reader") {
			t.Errorf("reader counts = %+v", got.EntityNotValued)
		}
	})

	t.Run("missing stochastic scenarios", func(t *testing.T) {
		m, dir := twoEntities(t)
		shortened(t, dir)
		val := filepath.Join(dir, "a", "valuation.yaml")
		write(t, val, strings.Replace(readText(t, val), "    prudent_estimate:", "    elections: {run_set: false}\n    prudent_estimate:", 1))
		market := filepath.Join(dir, "market", "2026-01-31.yaml")
		raw := readText(t, market)
		for _, line := range strings.Split(raw, "\n") {
			if strings.Contains(line, "vm20_stochastic:") {
				raw = strings.Replace(raw, line, "  vm20_stochastic: {goes: {set: stochastic}}", 1)
			}
		}
		write(t, market, raw)
		_, p, _ := firstClose(t, m, "a_stat")
		got, err := p.CloseResults()
		if err != nil || got == nil || len(got.VM20Groups) != 3 {
			t.Fatalf("close results = %+v, %v", got, err)
		}
		for _, row := range got.VM20Groups {
			if row.StochasticTest.Outcome != compile.ExclusionNotRun || row.NetNPR == nil || *row.NetNPR <= 0 {
				t.Errorf("%s: NPR should be available and the stochastic test elected off: %+v", row.Group, row)
			}
			if row.StochasticReason != (compile.CloseInput{Reason: compile.ReserveNoScenarioFile, Ref: "vm20_stochastic"}) || row.MinimumReason != row.StochasticReason {
				t.Errorf("%s: reserve reasons = %+v, %+v", row.Group, row.StochasticReason, row.MinimumReason)
			}
		}
	})
}

func checkUF1cOldDerivations(t *testing.T, p *Period) *CloseResults {
	t.Helper()
	got, err := p.CloseResults()
	if err != nil || got == nil || len(got.VM20Groups) == 0 {
		t.Fatalf("close results = %+v, %v", got, err)
	}
	byGroup := map[string]float64{}
	byCategory := map[[2]string]float64{}
	for _, row := range vm20Rows(t, p) {
		v, err := strconv.ParseFloat(row["minimum_npr"], 64)
		if err != nil {
			t.Fatal(err)
		}
		byGroup[row["group"]] += v
		byCategory[[2]string{row["group"], row["category"]}] += v
	}
	for _, row := range got.VM20Groups {
		if row.NetNPR == nil || *row.NetNPR != byGroup[row.Group] {
			t.Errorf("%s: net NPR = %v, old CSV sum %v", row.Group, row.NetNPR, byGroup[row.Group])
		}
		delete(byGroup, row.Group)
		for cat, npr := range row.NetNPRByCategory {
			key := [2]string{row.Group, cat}
			if old, ok := byCategory[key]; !ok || npr != old {
				t.Errorf("%s, %s: net NPR = %v, old CSV sum %v", row.Group, cat, npr, old)
			}
			delete(byCategory, key)
		}
		for step, test := range map[string]ExclusionTestResult{
			"vm20.set_ok": row.StochasticTest, "vm20.det_ok": row.DeterministicTest, "vm20.set_ok_gross": row.GrossStochasticTest,
		} {
			n := nodeOut(t, p.Dir, row.Basis+"/"+step+"/unit="+row.Group)
			old := ""
			for _, s := range n.Scalars {
				if s.Name == step+".pass" {
					old = "Failed"
					if s.Value == 1 {
						old = "Passed"
					}
				}
			}
			if old == "" {
				for _, note := range n.Notes {
					switch {
					case strings.Contains(note, "certified as passing"):
						old = "Certified"
					case strings.Contains(note, "elects not to run"):
						old = "Not run"
					case strings.Contains(note, "may not be used for term"):
						old = "Not available for term"
					case strings.Contains(note, "does not pass"):
						old = "Failed"
						if test.Outcome != compile.ExclusionMaterialGuarantee {
							t.Errorf("%s: material guarantee outcome = %q", row.Group, test.Outcome)
						}
					}
				}
			}
			if test.Outcome.Words() != old {
				t.Errorf("%s %s: test = %q, old derivation %q", step, row.Group, test, old)
			}
		}
	}
	if len(byGroup) != 0 || len(byCategory) != 0 {
		t.Errorf("groups or categories missing from new readback: %v %v", byGroup, byCategory)
	}
	return got
}
