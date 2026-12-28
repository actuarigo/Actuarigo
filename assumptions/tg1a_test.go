package assumptions

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestIndexedConstantReadsFirstCellPerBlock(t *testing.T) {
	for _, tc := range []struct {
		name, csv string
		first     []TableFirstIndex
	}{
		{"rows", "plan_code,policy_year,value\nA,4,40\nA,2,20\nB,3,30\nB,6,60\n", []TableFirstIndex{{"policy year", 2}}},
		{"rows and columns", "plan_code,calendar_year,issue_age,value\nA,2030,50,90\nA,2020,40,20\nA,2030,40,50\nA,2020,50,80\nB,2021,35,30\n", []TableFirstIndex{{"calendar year", 2020}, {"issue age", 35}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, base := pendingOf[float64](t, tc.csv)
			file := v.fromTable.file.File
			if err := v.loadTable(base); err != nil {
				t.Fatal(err)
			}
			v.setBlank(10)
			for plan, want := range map[string]float64{"A": 20, "B": 30, "C": 10} {
				got, err := v.For(Policy{PlanCode: plan, IssueAge: 55, Clock: PolicyClock{Start: 2030 * 12}})
				if err != nil || got != want {
					t.Fatalf("plan %s = %v, %v, want %v", plan, got, err, want)
				}
			}
			check, err := LoadFromTable(base, file, "constant", FromTableNumber, nil, nil, "")
			if err != nil {
				t.Fatal(err)
			}
			if got := check.FirstValueOnly(); !slices.Equal(got, tc.first) {
				t.Fatalf("first value report = %v, want %v", got, tc.first)
			}
		})
	}
}

func TestTG1aNewPolicyIndexes(t *testing.T) {
	p := Policy{IssueAge: 40, Clock: PolicyClock{Start: 2026*12 + 5, Duration: 17}, LevelMonths: 12}
	for _, tc := range []struct {
		csv  string
		want []float64
	}{
		{"issue_age,rate\n30,0.1\n40,0.2\n", []float64{0.2, 0.2, 0.2}},
		{"issue_age,calendar_year,rate\n30,2025,0.1\n30,2026,0.2\n40,2025,0.3\n40,2026,0.4\n", []float64{0.3, 0.4, 0.4}},
		{"post_level_year,rate\n1,0.1\n2,0.2\n3,0.3\n", []float64{0.1, 0.2, 0.3}},
		{"post_level_year,issue_age,rate\n1,40,0.1\n2,40,0.2\n3,40,0.3\n", []float64{0.1, 0.2, 0.3}},
		// policy_year is the policy's own: the first post-level year is
		// policy year 2 here, and a table that ends before it gives its last
		// row every year (ACT-429).
		{"policy_year,rate\n1,0.1\n2,0.2\n3,0.3\n", []float64{0.2, 0.3, 0.3}},
		{"policy_year,rate\n1,0.1\n", []float64{0.1, 0.1, 0.1}},
	} {
		v, base := pendingOf[[]float64](t, tc.csv)
		v.fromTable.indexes = withPolicyIndexes([]string{IndexPostLevelYear})
		if err := v.loadTable(base); err != nil {
			t.Fatal(err)
		}
		from := 0
		if tc.csv[0] == 'p' {
			from = p.LevelMonths
		}
		rows, err := v.ForFrom(p, from)
		if err != nil {
			t.Fatal(err)
		}
		vec := RepeatingVector(rows)
		for i, want := range tc.want {
			if got := vec.At(i + 1); got != want {
				t.Errorf("%q, year %d = %v, want %v", tc.csv, i+1, got, want)
			}
		}
	}
}

func TestTG1aStandardTableAlternateIndexes(t *testing.T) {
	p := Policy{IssueAge: 40, Clock: PolicyClock{Start: 2026*12 + 5, Duration: 17}}
	path := writeStd(t, "projection.csv", "projection_year,rate\n1,0.2\n2,0.4\n")
	check := func(year int, got float64, err error) {
		t.Helper()
		want := 0.2
		if year >= 4 {
			want = 0.4
		}
		if got != want || err != nil {
			t.Errorf("year %d = %v, %v, want %v", year, got, err, want)
		}
	}
	t.Run("premium rate", func(t *testing.T) {
		r, err := LoadPremiumRateCSV(path)
		if err != nil {
			t.Fatal(err)
		}
		list, err := r.Rates("premium.rate_table", p)
		if err != nil {
			t.Fatal(err)
		}
		for y := 1; y <= 5; y++ {
			check(y, list.At(y), nil)
		}
	})
	for _, spec := range []*stdSpec{scaleSpec, puaScaleSpec, reserveTableSpec} {
		t.Run(spec.what, func(t *testing.T) {
			r, err := readScaleTable(path, spec)
			if err != nil {
				t.Fatal(err)
			}
			r, err = r.For(p)
			if err != nil {
				t.Fatal(err)
			}
			for y := 1; y <= 5; y++ {
				x, err := r.Per1000(p.IssueAge, y)
				check(y, x, err)
			}
		})
	}
	for _, spec := range []*stdSpec{puaRateSpec, puaScaleAgeSpec} {
		t.Run(spec.what, func(t *testing.T) {
			r, err := loadAgeRates(path, spec, nil)
			if err != nil {
				t.Fatal(err)
			}
			r, err = r.For(p)
			if err != nil {
				t.Fatal(err)
			}
			for y := 1; y <= 5; y++ {
				x, err := r.Rate(p.IssueAge + y - 1)
				check(y, x, err)
			}
		})
	}
	t.Run("interest adjustment net premium", func(t *testing.T) {
		r, err := LoadNetPremiumCSV(path)
		if err != nil {
			t.Fatal(err)
		}
		r, err = r.For(p)
		if err != nil {
			t.Fatal(err)
		}
		a := InterestAdjustment{Reserve: noDividendScale("reserve"), NetPremium: r}
		for y := 1; y <= 5; y++ {
			x, err := a.Base(p.IssueAge, y, true)
			check(y, x, err)
		}
	})
	t.Run("surrender charge", func(t *testing.T) {
		r, err := LoadSurrenderChargeCSV(path)
		if err != nil {
			t.Fatal(err)
		}
		r, err = r.For(p)
		if err != nil {
			t.Fatal(err)
		}
		for y := 1; y <= 5; y++ {
			x, ok := r.Per1000(p.IssueAge, y)
			if !ok {
				t.Fatal("missing surrender charge")
			}
			check(y, x, nil)
		}
	})
	t.Run("bonus cash value", func(t *testing.T) {
		r, err := LoadBonusCashValuesCSV(path)
		if err != nil {
			t.Fatal(err)
		}
		r, err = r.For(p)
		if err != nil {
			t.Fatal(err)
		}
		r = r.ForMaturity(100)
		for y := 1; y <= 5; y++ {
			check(y, r.Rate(p.IssueAge+y-1), nil)
		}
	})
	t.Run("dividend scale multiplier", func(t *testing.T) {
		r, err := ReadDividends([]byte("dividends:\n  scale_scalar_by_calendar_year: {from_table: projection.csv}\n"), path)
		if err != nil {
			t.Fatal(err)
		}
		rates, err := r.For(p)
		if err != nil {
			t.Fatal(err)
		}
		for y := 1; y <= 5; y++ {
			check(y, rates.ScaleMultipliers.At(y), nil)
		}
	})
}

func TestTG1aGLWBWithdrawalUsesIssueAgeAndProjectionYear(t *testing.T) {
	base := writeTable(t, "withdrawals.csv", "issue_age,projection_year,rate\n30,1,0.01\n30,2,0.02\n40,1,0.04\n40,2,0.05\n")
	f := struct {
		GLWB *glwbFile `yaml:"glwb"`
	}{}
	if err := yamlUnmarshalAt([]byte("glwb: {withdrawal_pct_by_age: {from_table: withdrawals.csv}}\n"), "glwb", &f); err != nil {
		t.Fatal(err)
	}
	if errs := resolveTables(&f, base); len(errs) != 0 {
		t.Fatal(errs)
	}
	rider, errs := f.GLWB.build("glwb")
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	p := Policy{IssueAge: 40, Clock: PolicyClock{Start: 2026*12 + 5, Duration: 17}}
	r, err := rider.For(p)
	if err != nil {
		t.Fatal(err)
	}
	for waited, want := range map[int]float64{0: 0.04, 2: 0.04, 3: 0.05} {
		if got := r.Withdrawal(p.IssueAge+waited, waited); got != want {
			t.Errorf("waited %d = %v, want %v", waited, got, want)
		}
	}
}

// These comparisons run both representations through their product's YAML
// loader and the same per-policy preparation used by projection.
func TestTG1aNamedInputsMatchTheirPriorForms(t *testing.T) {
	p := Policy{IssueAge: 40, Sex: Female, UWClass: Preferred, Clock: PolicyClock{Start: 2026*12 + 5, Duration: 17}, LevelMonths: 12}
	const alternate = "projection_year,rate\n1,0.2\n2,0.4\n"
	const oldYears = "issue_age,policy_year,rate\n40,1,0.2\n40,2,0.2\n40,3,0.2\n40,4,0.4\n"
	const oldAges = "attained_age,rate\n40,0.2\n41,0.2\n42,0.2\n43,0.4\n"
	put := func(t *testing.T, base string, files map[string]string) {
		t.Helper()
		for name, contents := range files {
			if err := os.WriteFile(filepath.Join(filepath.Dir(base), name), []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	load := func(t *testing.T, base string) *PolicyBasis {
		t.Helper()
		b, err := loadFixture(t, base)
		if err != nil {
			t.Fatal(err)
		}
		out, err := b.For(p)
		if err != nil {
			t.Fatal(err)
		}
		return &out
	}
	check := func(t *testing.T, name string, year int, got, want float64) {
		t.Helper()
		if got != want {
			t.Errorf("%s year %d = %v, want %v", name, year, got, want)
		}
	}
	t.Run("premium.rate_table", func(t *testing.T) {
		block := "premium: {type: rate_per_1000, rate_table: rates.csv}\n"
		gotPath, wantPath := writeBasis(t, validYAML+block), writeBasis(t, validYAML+block)
		put(t, gotPath, map[string]string{"rates.csv": alternate})
		put(t, wantPath, map[string]string{"rates.csv": oldYears})
		got, want := load(t, gotPath).Premium.RatePer1000, load(t, wantPath).Premium.RatePer1000
		for y := 1; y <= 4; y++ {
			check(t, "premium rate", y, got.At(y), want.At(y))
		}
	})
	t.Run("dividend scale inputs", func(t *testing.T) {
		block := `dividends:
  scale: {table: scale.csv}
  pua_scale: {table: pua.csv}
  pua_purchase_rate: {table: purchase.csv}
  pua_cash_value_rate: {table: cash.csv}
  interest_adjustment:
    base:
      kind: reserve_table
      table: reserve.csv
      net_premium: {table: net.csv}
  scale_scalar_by_calendar_year: MULTIPLIER
`
		gotPath := writeBasis(t, validYAML+strings.Replace(block, "MULTIPLIER", "{from_table: multiplier.csv}", 1))
		wantPath := writeBasis(t, validYAML+strings.Replace(block, "MULTIPLIER", "{2026: 0.2, 2029: 0.4}", 1))
		put(t, gotPath, map[string]string{
			"scale.csv": alternate, "pua.csv": alternate, "purchase.csv": alternate, "cash.csv": alternate,
			"reserve.csv": alternate, "net.csv": "projection_year,rate\n1,0.55\n2,0.55\n", "multiplier.csv": alternate,
		})
		put(t, wantPath, map[string]string{
			"scale.csv": oldYears, "pua.csv": oldYears, "purchase.csv": oldAges, "cash.csv": oldAges,
			"reserve.csv": oldYears, "net.csv": "issue_age,rate\n40,0.55\n",
		})
		got, want := load(t, gotPath).Dividends, load(t, wantPath).Dividends
		for y := 1; y <= 4; y++ {
			for _, s := range []struct {
				name      string
				got, want *DividendScale
			}{{"scale", got.Scale, want.Scale}, {"pua_scale", got.PUAScale, want.PUAScale}, {"interest_adjustment.base", got.InterestAdjustment.Reserve, want.InterestAdjustment.Reserve}} {
				x, xe := s.got.Per1000(p.IssueAge, y)
				z, ze := s.want.Per1000(p.IssueAge, y)
				if err := errors.Join(xe, ze); err != nil {
					t.Fatal(err)
				}
				check(t, s.name, y, x, z)
			}
			for _, r := range []struct {
				name      string
				got, want *AgeRates
			}{{"pua_purchase_rate", got.PUAPurchaseRate, want.PUAPurchaseRate}, {"pua_cash_value_rate", got.PUACashValueRate, want.PUACashValueRate}} {
				x, xe := r.got.Rate(p.IssueAge + y - 1)
				z, ze := r.want.Rate(p.IssueAge + y - 1)
				if err := errors.Join(xe, ze); err != nil {
					t.Fatal(err)
				}
				check(t, r.name, y, x, z)
			}
			x, xe := got.InterestAdjustment.Base(p.IssueAge, y, true)
			z, ze := want.InterestAdjustment.Base(p.IssueAge, y, true)
			if err := errors.Join(xe, ze); err != nil {
				t.Fatal(err)
			}
			check(t, "interest_adjustment.base.net_premium", y, x, z)
			check(t, "scale_scalar_by_calendar_year", y, got.ScaleMultipliers.At(y), want.CalendarScalar(2025+y))
		}
	})
	t.Run("dividends.bonus.cash_value_rate.table", func(t *testing.T) {
		gotPath, wantPath := writeBonusBasis(t, bonusYAML), writeBonusBasis(t, bonusYAML)
		put(t, gotPath, map[string]string{"bonus_cv.csv": alternate})
		put(t, wantPath, map[string]string{"bonus_cv.csv": oldAges})
		got := load(t, gotPath).Dividends.BonusCashValues.ForMaturity(60)
		want := load(t, wantPath).Dividends.BonusCashValues.ForMaturity(60)
		for y := 1; y <= 4; y++ {
			check(t, "cash value", y, got.Rate(p.IssueAge+y-1), want.Rate(p.IssueAge+y-1))
		}
	})
	for _, tc := range []struct {
		key     string
		newPath func(*testing.T) string
		charge  func(*PolicyBasis) *SurrenderChargeTable
	}{
		{"universal_life", func(t *testing.T) string { return writeULBasis(t, universalLifeYAML) }, func(b *PolicyBasis) *SurrenderChargeTable { return b.UniversalLife.SurrenderCharge }},
		{"interest_sensitive_whole_life", func(t *testing.T) string {
			return writeBasis(t, validYAML+`interest_sensitive_whole_life:
  pua_purchase_rate: {table: purchase.csv}
  pua_cash_value_rate: {table: cash.csv}
  surrender_charge_per_1000: {table: sc.csv}
`)
		}, func(b *PolicyBasis) *SurrenderChargeTable { return b.ISWL.SurrenderChargePer1000 }},
		{"indexed_universal_life", func(t *testing.T) string {
			raw, err := os.ReadFile("../testdata/liability_assumptions_iul.yaml")
			if err != nil {
				t.Fatal(err)
			}
			return writeIULBasis(t, strings.ReplaceAll(string(raw), "ul_sc_per_1000.csv", "sc.csv"))
		}, func(b *PolicyBasis) *SurrenderChargeTable { return b.IndexedUniversalLife.PolicyUL.SurrenderCharge }},
	} {
		t.Run(tc.key, func(t *testing.T) {
			gotPath, wantPath := tc.newPath(t), tc.newPath(t)
			put(t, gotPath, map[string]string{"sc.csv": alternate, "purchase.csv": alternate, "cash.csv": alternate})
			put(t, wantPath, map[string]string{"sc.csv": oldYears, "purchase.csv": oldAges, "cash.csv": oldAges})
			gb, wb := load(t, gotPath), load(t, wantPath)
			got, want := tc.charge(gb), tc.charge(wb)
			if got == nil || want == nil {
				t.Fatal("policy has no surrender charge table")
			}
			for y := 1; y <= 4; y++ {
				x, ok := got.Per1000(p.IssueAge, y)
				z, expected := want.Per1000(p.IssueAge, y)
				if !ok || !expected {
					t.Fatal("policy has no surrender charge row")
				}
				check(t, "surrender_charge_per_1000.table", y, x, z)
				if gb.ISWL != nil {
					for _, r := range []struct {
						name      string
						got, want *AgeRates
					}{{"pua_purchase_rate", gb.ISWL.PUAPurchaseRate, wb.ISWL.PUAPurchaseRate}, {"pua_cash_value_rate", gb.ISWL.PUACashValueRate, wb.ISWL.PUACashValueRate}} {
						x, xe := r.got.Rate(p.IssueAge + y - 1)
						z, ze := r.want.Rate(p.IssueAge + y - 1)
						if err := errors.Join(xe, ze); err != nil {
							t.Fatal(err)
						}
						check(t, r.name, y, x, z)
					}
				}
			}
		})
	}
	for _, tc := range []struct {
		key, method string
		list        func(*PolicyPLT) RepeatingVector
	}{
		{"flat_multiple", "flat_multiple", func(s *PolicyPLT) RepeatingVector { return s.FlatMultiple }},
		{"excess_lapse_reference", "cohort", func(s *PolicyPLT) RepeatingVector { return s.ExcessLapseReference }},
	} {
		t.Run("post_level_term."+tc.key, func(t *testing.T) {
			block := fmt.Sprintf("post_level_term:\n  deterioration_method: %s\n  %s: ", tc.method, tc.key)
			gotPath := writeBasis(t, validYAML+block+"{from_table: rates.csv}\n")
			wantPath := writeBasis(t, validYAML+block+"[0.2, 0.2, 0.4, 0.4]\n")
			put(t, gotPath, map[string]string{"rates.csv": alternate})
			got, want := tc.list(load(t, gotPath).PLT), tc.list(load(t, wantPath).PLT)
			for y := 1; y <= 4; y++ {
				check(t, tc.key, y, got.At(y), want.At(y))
			}
		})
	}
}
