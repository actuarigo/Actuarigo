package runner

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reserves"
)

func repairMinimumFixture(t *testing.T, product, minimum string, tau float64, withdraw bool, opening string) (*preparedLine, shared) {
	t.Helper()
	strategy := "    - name: STRESS\n      method: fixed\n      declared_rate_by_policy_year: [0.01]\n"
	pl, sh := repairIndexedFixture(t, product, strategy, map[string]string{"minimum_cash_value": opening, "policy_count": "3"})
	raw, err := os.ReadFile(pl.line.Assumptions)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	block := "    minimum_cash_value:\n"
	for _, line := range strings.Split(strings.TrimSpace(minimum), "\n") {
		block += "      " + line + "\n"
	}
	if product == projection.ProductFDA {
		i := strings.Index(text, "    minimum_cash_value:")
		if i < 0 {
			t.Fatal("minimum fixture anchor missing")
		}
		text = text[:i] + block
	} else {
		re := regexp.MustCompile(`(?m)^    minimum_cash_value:.*\n`)
		text = re.ReplaceAllLiteralString(text, block)
	}
	pw := "[0]"
	if withdraw {
		pw = "[0.12]"
	}
	text = regexp.MustCompile(`(?m)^    partial_withdrawal_by_policy_year:.*$`).ReplaceAllString(text, "    partial_withdrawal_by_policy_year: "+pw)
	text = strings.ReplaceAll(text, "    annuitization_rate: 0.005", "    annuitization_rate: 0")
	if err := os.WriteFile(pl.line.Assumptions, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	sh.settings.CashFlowTiming = tau
	rb, err := reserves.Load(filepath.Join("..", "..", "testdata", "reserves", "reserves.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	sh.resBasis = map[string]*reserves.Basis{pl.line.Name: rb}
	pl, err = prepareLine(pl.line, sh)
	if err != nil {
		t.Fatal(err)
	}
	return pl, sh
}

func TestRepair11MinimumRestart(t *testing.T) {
	for _, product := range []string{"fda", "fia"} {
		for _, c := range []struct {
			name, minimum, opening string
			want                   float64
			withdraw               bool
			rolls                  []int
		}{
			{"model805", "premium_pct: 1\nrate: {model805: {cmt: 0.05, floor: 0.01}}", "100000", 103000, false, []int{12, 24}},
			{"end-year fee", "premium_pct: 1\nrate: 0.01\nannual_fee: 50\nfee_timing: end_of_year", "100000", 100950, false, []int{12, 24}},
			{"withdrawals", "premium_pct: 1\nrate: 0.01\nannual_fee: 50\nfee_timing: end_of_year", "100000", 0, true, []int{6, 12, 18}},
			{"zero", "premium_pct: 1\nrate: 0.01\nannual_fee: 50\nfee_timing: end_of_year", "0", 0, false, []int{12, 24}},
			{"none", "premium_pct: 0", "", 0, false, []int{12, 24}},
		} {
			for _, tau := range []float64{0, 0.5, 1} {
				t.Run(fmt.Sprintf("%s/%s/tau%v", product, c.name, tau), func(t *testing.T) {
					pl, sh := repairMinimumFixture(t, product, c.minimum, tau, c.withdraw, c.opening)
					src, f, err := pl.openInforce(sh)
					if err != nil {
						t.Fatal(err)
					}
					mp, err := src.Next()
					f.Close()
					if err != nil {
						t.Fatal(err)
					}
					cf := pl.engine.NewCashFlows()
					if _, err := pl.engine.ProjectInto(mp, cf); err != nil {
						t.Fatal(err)
					}
					end := append([]float64(nil), cf.MinimumCashValueEOM()...)
					if c.want != 0 && math.Abs(end[11]-c.want) > 1e-7 {
						t.Fatalf("independent annual minimum%v, want%v", end[11], c.want)
					}
					roll, err := pl.engine.ForRoll(c.rolls[0])
					if err != nil {
						t.Fatal(err)
					}
					res, err := roll.Project(mp)
					if err != nil {
						t.Fatal(err)
					}
					recs, err := pl.engine.RollRecord(&res.ModelPoint, &res, c.rolls[0])
					if err != nil {
						t.Fatal(err)
					}
					if len(end) > 0 {
						v := recs[0].AccountValue.MinimumCashValue
						if v == nil {
							t.Fatal("missing exported minimum")
						}
						if math.Abs(*v-end[c.rolls[0]-1]) > 1e-7 {
							t.Fatalf("exported minimum %.12f, authoritative month-end %.12f", *v, end[c.rolls[0]-1])
						}
					}
					steps := repairRestart(t, pl, sh, c.rolls...)
					for _, step := range steps[1:] {
						for _, r := range step.Records {
							if len(end) == 0 {
								if r.AccountValue.MinimumCashValue != nil {
									t.Fatal("exported a nonexistent minimum")
								}
								continue
							}
							v := r.AccountValue.MinimumCashValue
							if v == nil || math.Abs(*v-end[step.Months-1]) > 1e-7 {
								t.Fatalf("month%d exportedminimum%v, actual per-policy EOM%v", step.Months, v, end[step.Months-1])
							}
						}
					}
				})
			}
		}
	}
}

func TestRepair11RedeterminationRestart(t *testing.T) {
	for _, product := range []string{"fda", "fia"} {
		t.Run(product, func(t *testing.T) {
			series := filepath.Join(t.TempDir(), "cmt.csv")
			if err := os.WriteFile(series, []byte("year,cmt\n2027,0.05\n2029,0.02\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			minimum := fmt.Sprintf("premium_pct: 1\nrate: {model805: {cmt: 0.0225, floor: 0.01}}\nredetermination: {every_years: 2, cmt_series: %s}", series)
			pl, sh := repairMinimumFixture(t, product, minimum, 0.5, false, "100000")
			src, f, err := pl.openInforce(sh)
			if err != nil {
				t.Fatal(err)
			}
			mp, err := src.Next()
			f.Close()
			if err != nil && err != io.EOF {
				t.Fatal(err)
			}
			cf := pl.engine.NewCashFlows()
			if _, err := pl.engine.ProjectInto(mp, cf); err != nil {
				t.Fatal(err)
			}
			end := append([]float64(nil), cf.MinimumCashValueEOM()...)
			if math.Abs(end[11]-101000) > 1e-7 || math.Abs(end[23]-104030) > 1e-7 {
				t.Fatalf("independent redetermination path: %v then%v", end[11], end[23])
			}
			// Immediately before, exactly at, and immediately after the new period.
			steps := repairRestart(t, pl, sh, 11, 12, 13, 24)
			for _, step := range steps[1:] {
				v := step.Records[0].AccountValue.MinimumCashValue
				if v == nil || math.Abs(*v-end[step.Months-1]) > 1e-7 {
					t.Fatalf("month%d minimum%v, actual%v", step.Months, v, end[step.Months-1])
				}
			}
		})
	}
}
