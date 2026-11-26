package reserves

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func loadNF(t *testing.T) *USSNFL {
	t.Helper()
	r, err := LoadUSSNFL("../testdata/nonforfeiture/preneed_us_snfl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func nfSchedule(t *testing.T, r *USSNFL, mp projection.ModelPoint, months int) projection.NonforfeitureSchedule {
	t.Helper()
	s := projection.NonforfeitureSchedule{CashValue: make([]float64, months+1)}
	if err := r.PolicyValues(&mp, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// nspAt is an independent net single premium at policy month k on the
// shipped nonforfeiture basis (1980 CSO male, 4.5%, UDD), for a level or
// growing face with no grading or ROP.
func nspAt(t *testing.T, age, k int, face0, growth float64) float64 {
	tbl, err := loadValuationTable("../tables/USA_Mortality/1980_cso_ultimate_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	v := math.Pow(1.045, -1.0/12)
	pv, surv := 0.0, 1.0
	for m := k; m < (100-age)*12; m++ {
		qa := maleBlock(t, tbl).Qx(age+m/12, 1)
		qm := math.Min(1, (qa/12)/(1-float64(m%12)*qa/12))
		pv += surv * qm * face0 * math.Pow(1+growth, float64(m)/12) * math.Pow(v, float64(m-k)+0.5)
		surv *= 1 - qm
	}
	return pv
}

func TestNFLabel(t *testing.T) {
	l := loadNF(t).Label()
	if !strings.Contains(l.ValuationBasis, "nonforfeiture") || !strings.Contains(l.Regime, "US statutory") {
		t.Fatalf("label %+v", l)
	}
}

func TestSinglePayCashValueIsNetSinglePremium(t *testing.T) {
	r := loadNF(t)
	mp := issued(projection.ModelPoint{PremiumMode: projection.Single, PayYears: 1, ModalPremium: 700, FaceGrowth: 0.02})
	s := nfSchedule(t, r, mp, 30)
	for _, k := range []int{0, 1, 12, 30} {
		if want := nspAt(t, 50, k, 1000, 0.02); !near(s.CashValue[k], want, 1e-9) {
			t.Fatalf("month %d: cash value %v, NSP %v", k, s.CashValue[k], want)
		}
	}
}

func TestMultiPayCashValueZeroAtIssueAndAdjustedPremium(t *testing.T) {
	r := loadNF(t)
	mp := issued(projection.ModelPoint{PremiumMode: projection.Annual, PayYears: 5, ModalPremium: 200})
	s := nfSchedule(t, r, mp, 60)
	if s.CashValue[0] != 0 {
		t.Fatalf("cash value at issue %v, want 0", s.CashValue[0])
	}
	// Rebuild the adjusted premium independently: level face 1000, 5 annual payments.
	tbl, _ := loadValuationTable("../tables/USA_Mortality/1980_cso_ultimate_alb.csv")
	v := math.Pow(1.045, -1.0/12)
	A, an, surv := 0.0, 0.0, 1.0
	for m := 0; m < 50*12; m++ {
		if m%12 == 0 && m < 60 {
			an += surv * math.Pow(v, float64(m))
		}
		qa := maleBlock(t, tbl).Qx(50+m/12, 1)
		qm := math.Min(1, (qa/12)/(1-float64(m%12)*qa/12))
		A += surv * qm * 1000 * math.Pow(v, float64(m)+0.5)
		surv *= 1 - qm
	}
	nlp := A / an
	E := 0.01*1000 + 1.25*math.Min(nlp, 0.04*1000)
	if want := (A + E) / an; !near(s.AdjustedPremium, want, 1e-9) {
		t.Fatalf("adjusted premium %v, want %v", s.AdjustedPremium, want)
	}
	// Once paid up (after 5 years) the cash value equals the net single premium.
	if want := nspAt(t, 50, 60, 1000, 0); !near(s.CashValue[60], want, 1e-9) {
		t.Fatalf("paid-up cash value %v, NSP %v", s.CashValue[60], want)
	}
	// Cash values grow during the premium period.
	if !(s.CashValue[12] > 0 && s.CashValue[24] > s.CashValue[12] && s.CashValue[48] > s.CashValue[24]) {
		t.Fatalf("cash values not increasing: %v %v %v", s.CashValue[12], s.CashValue[24], s.CashValue[48])
	}
}

func TestCashValueStartMonth(t *testing.T) {
	base, err := os.ReadFile("../testdata/nonforfeiture/preneed_us_snfl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	abs, _ := filepath.Abs("../tables/USA_Mortality/1980_cso_ultimate_alb.csv")
	body := strings.Replace(string(base), "../../tables/USA_Mortality/1980_cso_ultimate_alb.csv", abs, 1)
	body = strings.Replace(body, "cash_values_from_policy_month: 0", "cash_values_from_policy_month: 36", 1)
	p := filepath.Join(t.TempDir(), "nf.yaml")
	os.WriteFile(p, []byte(body), 0o644)
	r, err := LoadUSSNFL(p)
	if err != nil {
		t.Fatal(err)
	}
	mp := issued(projection.ModelPoint{PremiumMode: projection.Single, PayYears: 1})
	s := nfSchedule(t, r, mp, 40)
	if s.CashValue[35] != 0 || s.CashValue[36] <= 0 {
		t.Fatalf("cash value month 35 %v (want 0), month 36 %v (want > 0)", s.CashValue[35], s.CashValue[36])
	}
}

func TestNFConfigValidation(t *testing.T) {
	base, _ := os.ReadFile("../testdata/nonforfeiture/preneed_us_snfl.yaml")
	abs, _ := filepath.Abs("../tables/USA_Mortality/1980_cso_ultimate_alb.csv")
	good := strings.Replace(string(base), "../../tables/USA_Mortality/1980_cso_ultimate_alb.csv", abs, 1)
	cases := map[string]struct{ from, to, want string }{
		"typo":           {"include_face_growth:", "include_face_grow:", "include_face_grow"},
		"missing cap":    {"  nonforfeiture_premium_cap_pct_of_amount: 0.04", "", "expense_allowance"},
		"negative start": {"cash_values_from_policy_month: 0", "cash_values_from_policy_month: -1", "must not be negative"},
		"no bands":       {"nonforfeiture_bands:", "other_bands:", "other_bands"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "nf.yaml")
			os.WriteFile(p, []byte(strings.Replace(good, c.from, c.to, 1)), 0o644)
			if _, err := LoadUSSNFL(p); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err %v, want mention of %q", err, c.want)
			}
		})
	}
}
