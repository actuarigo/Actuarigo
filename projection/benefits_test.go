package projection

import (
	"math"
	"strings"
	"testing"
)

func TestPremiumDueByMode(t *testing.T) {
	count := func(mp ModelPoint) (n int, first, last int) {
		first, last = -1, -1
		for m := 0; m < 240; m++ {
			if mp.PremiumDue(m) {
				if first < 0 {
					first = m
				}
				last = m
				n++
			}
		}
		return
	}
	cases := []struct {
		mode           PremiumMode
		pay            int
		n, first, last int
	}{
		{Single, 1, 1, 0, 0},
		{Annual, 3, 3, 0, 24},
		{Semiannual, 5, 10, 0, 54},
		{Quarterly, 3, 12, 0, 33},
		{Monthly, 5, 60, 0, 59},
		{Monthly, 10, 120, 0, 119},
	}
	for _, c := range cases {
		n, first, last := count(ModelPoint{PremiumMode: c.mode, PayYears: c.pay})
		if n != c.n || first != c.first || last != c.last {
			t.Errorf("%s %d-pay: %d payments, months %d..%d; want %d, %d..%d", c.mode, c.pay, n, first, last, c.n, c.first, c.last)
		}
	}
}

func TestDeathBenefitRules(t *testing.T) {
	base := ModelPoint{ID: "x", PremiumMode: Monthly, PayYears: 5}
	face, rop := 1000.0, 400.0

	plain := base
	if got := plain.DeathBenefit(1, face, rop); got != 1000 {
		t.Errorf("no switches: %v, want 1000", got)
	}

	graded := base
	graded.Traditional.Graded, graded.Traditional.GradedPcts = true, []float64{0.3, 0.7}
	for py, want := range map[int]float64{1: 300, 2: 700, 3: 1000} {
		if got := graded.DeathBenefit(py, face, rop); got != want {
			t.Errorf("graded year %d: %v, want %v", py, got, want)
		}
	}

	ropOnly := base
	ropOnly.Traditional.ROP, ropOnly.Traditional.ROPYears = true, 2
	for py, want := range map[int]float64{1: 400, 2: 400, 3: 1000} {
		if got := ropOnly.DeathBenefit(py, face, rop); got != want {
			t.Errorf("ROP year %d: %v, want %v", py, got, want)
		}
	}

	both := graded
	both.Traditional.ROP, both.Traditional.ROPYears = true, 2
	for py, want := range map[int]float64{1: 400, 2: 700, 3: 1000} { // greater of graded and ROP
		if got := both.DeathBenefit(py, face, rop); got != want {
			t.Errorf("graded+ROP year %d: %v, want %v", py, got, want)
		}
	}
}

func TestROPAccumulatesPastAndFuturePremiums(t *testing.T) {
	// 5-pay monthly, $10 a month, ROP 3 years at 12% a year, issued 25 months
	// before the projection start. Premiums: months 0-24 paid before; 25 onward
	// paid during the projection.
	b := basisWith(flatTable(t, 0))
	mp := ModelPoint{ID: "a", IssueAge: 50, Face: 1000, PolicyCount: 1, DurationMonths: 25, PremiumMode: Monthly, PayYears: 5, ModalPremium: 10, Traditional: TraditionalTerms{ROP: true, ROPYears: 3, ROPInterest: 0.12}}
	r, err := Project(mp, b, Config{Product: ProductPreneed, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	g := math.Pow(1.12, 1.0/12)
	want := 0.0 // accumulated value at mid-month of policy month 25 (projection month 0)
	for m := 0; m <= 25; m++ {
		want += 10 * math.Pow(g, float64(25-m)+0.5)
	}
	if got := r.Flows.ROPAmount[0]; math.Abs(got-want) > 1e-9 {
		t.Fatalf("ROP amount %v, want %v", got, want)
	}
	// Policy month 36 (projection month 11) is year 4: ROP has ended.
	if r.Flows.DeathBenefit[11] != 1000 || r.Flows.DeathBenefit[10] != r.Flows.ROPAmount[10] {
		t.Fatalf("benefit month 10 %v (ROP %v), month 11 %v", r.Flows.DeathBenefit[10], r.Flows.ROPAmount[10], r.Flows.DeathBenefit[11])
	}
}

// Premiums fall due at the start of the policy month and are received at
// τ = 0.5 of it, discounted at v^((t+0.5)/12).
func TestPremiumsReceivedAtTiming(t *testing.T) {
	b := basisWith(flatTable(t, 0))
	b.DiscountRate = 0.05
	mp := ModelPoint{ID: "a", IssueAge: 50, Face: 1000, PolicyCount: 1, PremiumMode: Annual, PayYears: 3, ModalPremium: 100}
	r, _ := Project(mp, b, Config{Product: ProductPreneed, HorizonMonths: 60})
	want := 100 * (1 + 1/1.05 + 1/1.05/1.05) * math.Pow(1.05, -0.5/12)
	if math.Abs(r.PV.Premiums-want) > 1e-9 {
		t.Fatalf("PV premiums %v, want %v", r.PV.Premiums, want)
	}
}

// The record checks, on term: preneed and whole life take no return of
// premium or grading fields (SPEC_L2).
func TestModelPointValidation(t *testing.T) {
	header := strings.Join(FieldNames(), ",") + "\n"
	ok := "a,P,M,50,2026-01-01,1000,0.02,1,monthly,5,14,Y,2,0.05,Y,0.3|0.7,10,,standard,nonsmoker,test\n"
	if _, err := ReadInforce(strings.NewReader(header+ok), ropLayout(t), ProductTerm); err != nil {
		t.Fatalf("valid row rejected: %v", err)
	}
	cases := map[string]struct{ row, want string }{
		"bad mode":           {"a,P,M,50,2026-01-01,1000,0.02,1,weekly,5,14,N,,,N,,10,,standard,nonsmoker,test\n", "premium_mode"},
		"single not 1 year":  {"a,P,M,50,2026-01-01,1000,0.02,1,single,3,900,N,,,N,,10,,standard,nonsmoker,test\n", "pay_years = 1"},
		"zero pay years":     {"a,P,M,50,2026-01-01,1000,0.02,1,monthly,0,14,N,,,N,,10,,standard,nonsmoker,test\n", "pay_years"},
		"negative premium":   {"a,P,M,50,2026-01-01,1000,0.02,1,monthly,5,-1,N,,,N,,10,,standard,nonsmoker,test\n", "modal_premium"},
		"rop on no years":    {"a,P,M,50,2026-01-01,1000,0.02,1,monthly,5,14,Y,0,0,N,,10,,standard,nonsmoker,test\n", "rop_years"},
		"rop off with years": {"a,P,M,50,2026-01-01,1000,0.02,1,monthly,5,14,N,2,,N,,10,,standard,nonsmoker,test\n", "rop is off"},
		"bad switch":         {"a,P,M,50,2026-01-01,1000,0.02,1,monthly,5,14,maybe,,,N,,10,,standard,nonsmoker,test\n", "Y or N"},
		"graded no pcts":     {"a,P,M,50,2026-01-01,1000,0.02,1,monthly,5,14,N,,,Y,,10,,standard,nonsmoker,test\n", "graded_pcts is required"},
		"graded off pcts":    {"a,P,M,50,2026-01-01,1000,0.02,1,monthly,5,14,N,,,N,0.5,10,,standard,nonsmoker,test\n", "graded is off"},
		"pct over 100%":      {"a,P,M,50,2026-01-01,1000,0.02,1,monthly,5,14,N,,,Y,0.5|1.5,10,,standard,nonsmoker,test\n", "outside [0, 1]"},
		"pcts with commas":   {"a,P,M,50,2026-01-01,1000,0.02,1,monthly,5,14,N,,,Y,0.5;x,10,,standard,nonsmoker,test\n", "must be a list of numbers separated by |"},
		"bad uw class":       {"a,P,M,50,2026-01-01,1000,0.02,1,monthly,5,14,N,,,N,,10,,select,nonsmoker,test\n", "uw_class"},
		"bad smoker":         {"a,P,M,50,2026-01-01,1000,0.02,1,monthly,5,14,N,,,N,,10,,standard,Y,test\n", "smoker"},
		"duplicate id":       {ok, "duplicate"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			body := header + c.row
			if name == "duplicate id" {
				body = header + ok + ok
			}
			_, err := ReadInforce(strings.NewReader(body), ropLayout(t), ProductTerm)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want mention of %q", err, c.want)
			}
		})
	}
}
