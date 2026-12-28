package projection

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func avContract() AccountValueContract {
	return AccountValueContract{
		ModelPoint:    ModelPoint{ID: "av", IssueAge: 55, PolicyCount: 100, Face: 100000, PremiumMode: Monthly, PayYears: 10, ModalPremium: 500, DurationMonths: 30},
		AccountValues: map[string]float64{"fixed": 8000, "sp500": 5000, "nasdaq": 3000, "equity": 4000, "nlg": 2500, "nlg2": 1000},
		DBOption:      DBLevel,
	}
}

func coiScale() RatesByAge {
	rates := make([]float64, 80)
	for i := range rates {
		rates[i] = 1 + 0.1*float64(i)
	}
	return RatesByAge{StartAge: 40, Rates: rates}
}

// avBasis has one account of each kind, two indexed and two shadow.
func avBasis() AccountValueBasis {
	return AccountValueBasis{
		Accounts: []Account{
			{Name: "fixed", Kind: FixedAccount, PremiumAllocation: 0.4, Crediting: FixedRate{[]float64{0.04, 0.035, 0.03}}},
			{Name: "sp500", Kind: IndexedAccount, PremiumAllocation: 0.3, CreditingMonths: 12,
				Crediting: CapCredit{IndexFormula: IndexFormula{Terms: IndexTerms{Months: 12}, Index: SpecifiedIndexReturns{[]float64{0.07}},
					Cap: []float64{0.10}, Participation: []float64{1}, Spread: []float64{0}, Floor: 0}}},
			{Name: "nasdaq", Kind: IndexedAccount, PremiumAllocation: 0.1, CreditingMonths: 36,
				Crediting: CapCredit{IndexFormula: IndexFormula{Terms: IndexTerms{Months: 36}, Index: SpecifiedIndexReturns{[]float64{0.09}},
					Cap: []float64{0.12}, Participation: []float64{0.8}, Spread: []float64{0.01}, Floor: 0.01}}},
			{Name: "equity", Kind: SeparateAccount, PremiumAllocation: 0.2, Crediting: FundReturn{[]float64{0.06}}, AssetFee: 0.012},
			{Name: "nlg", Kind: ShadowAccount, PremiumAllocation: 1, Crediting: FixedRate{[]float64{0.04}},
				Shadow: &ShadowCharges{PremiumLoad: 0.05, PctOfAV: 0.01, PolicyFee: 120, COIPer1000: coiScale()}},
			{Name: "nlg2", Kind: ShadowAccount, PremiumAllocation: 1, Crediting: FixedRate{[]float64{0.03}},
				Shadow: &ShadowCharges{PremiumLoad: 0.08, COIPer1000: coiScale()}},
		},
		PartialWithdrawal: []float64{0, 0, 0, 0.02},
		MEFee:             0.0125,
		RiderFee:          0.004,
		PolicyFee:         60,
		COIPer1000:        coiScale(),
		Timing:            DefaultAVTiming,
	}
}

// fixedOnly is a basis with a single fixed account.
func fixedOnly(rates ...float64) AccountValueBasis {
	return AccountValueBasis{Accounts: []Account{{Name: "fixed", Kind: FixedAccount, PremiumAllocation: 1, Crediting: FixedRate{rates}}},
		Timing: DefaultAVTiming}
}

func avEngine(t *testing.T, q, w float64) *Engine {
	t.Helper()
	b := basisWith(flatTable(t, q))
	b.DiscountRate = 0.05
	b.LapseByPolicyYear = assumptions.Flat([]float64{w})
	e, err := NewEngine(b, Config{Product: ProductFDA, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func rollsForward(t *testing.T, f *AccountFlows) {
	t.Helper()
	for m := range f.AVEnd {
		end := f.AVStart[m] + f.Premiums[m] - f.FrontEndLoads[m] + f.Bonuses[m] + f.Interest[m] - f.PartialWithdrawals[m] - f.Fees[m] - f.COI[m] -
			f.DeathAV[m] - f.SurrenderAV[m] - f.AnnuitizationAV[m] - f.MaturityAV[m] - f.LapseAV[m] + f.Transfers[m]
		if !near(end, f.AVEnd[m], 1e-6*math.Max(1, math.Abs(f.AVEnd[m]))) {
			t.Fatalf("%s month %d: components give %v, AV end is %v", f.Name, m, end, f.AVEnd[m])
		}
		if m > 0 && !near(f.AVStart[m], f.AVEnd[m-1], 1e-6*math.Max(1, math.Abs(f.AVEnd[m-1]))) {
			t.Fatalf("%s month %d: opens at %v, last month closed at %v", f.Name, m, f.AVStart[m], f.AVEnd[m-1])
		}
	}
}

// Every account, and the policy total, rolls forward exactly from its
// components. The total is the sum of the fixed, indexed and separate
// accounts; the shadow accounts stay out of it.
func TestAccountValueRollForward(t *testing.T) {
	b := avBasis()
	b.Annuitization = assumptions.ExperienceLapse{ByPolicyYear: []float64{0.01}, Scalar: 1}
	r, err := avEngine(t, 0.01, 0.06).ProjectAccountValue(avContract(), b)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	if len(f.Accounts) != 6 {
		t.Fatalf("%d accounts, want 6", len(f.Accounts))
	}
	for i := range f.Accounts {
		rollsForward(t, &f.Accounts[i])
	}
	rollsForward(t, &f.Total)
	for m := 0; m < 240; m++ {
		sum := 0.0
		for _, a := range f.Accounts {
			if a.Kind != ShadowAccount {
				sum += a.AVEnd[m]
			}
		}
		if !near(sum, f.Total.AVEnd[m], 1e-9*math.Max(1, sum)) {
			t.Fatalf("month %d: accounts sum to %v, total %v", m, sum, f.Total.AVEnd[m])
		}
		for _, a := range f.Accounts {
			if a.Transfers[m] != 0 {
				t.Fatalf("month %d: %s has transfers with no rebalancer", m, a.Name)
			}
		}
		for name, x := range map[string]float64{"interest": f.Total.Interest[m], "fees": f.Total.Fees[m], "COI": f.Total.COI[m],
			"death AV": f.Total.DeathAV[m], "surrender AV": f.Total.SurrenderAV[m], "annuitization AV": f.Total.AnnuitizationAV[m]} {
			if x <= 0 {
				t.Fatalf("month %d: total %s is %v, want positive", m, name, x)
			}
		}
	}
	if want := 100 * (8000.0 + 5000 + 3000 + 4000); f.Total.AVStart[0] != want {
		t.Fatalf("opening policy AV %v, want %v (shadow accounts left out)", f.Total.AVStart[0], want)
	}
	if f.Total.PartialWithdrawals[0] != 0 || f.Total.PartialWithdrawals[6] == 0 { // policy year 3, then 4
		t.Fatalf("withdrawals %v in policy year 3, %v in year 4", f.Total.PartialWithdrawals[0], f.Total.PartialWithdrawals[6])
	}
	if !near(r.EndAV, f.Total.AVEnd[239], 1e-9) {
		t.Fatalf("end AV %v, last month %v", r.EndAV, f.Total.AVEnd[239])
	}
}

// With no flows but interest, an account grows at its crediting rate.
func TestAccountValueInterestOnly(t *testing.T) {
	c := avContract()
	c.Face, c.ModalPremium, c.PayYears, c.PremiumMode, c.DurationMonths = 0, 0, 0, "", 0
	c.AccountValues = map[string]float64{"fixed": 20000}
	r, err := avEngine(t, 0, 0).ProjectAccountValue(c, fixedOnly(0.04, 0.03))
	if err != nil {
		t.Fatal(err)
	}
	want := 100 * 20000 * 1.04 * 1.03
	if got := r.Flows.Total.AVEnd[23]; !near(got, want, 1e-6) {
		t.Fatalf("AV after 2 years %v, want %v", got, want)
	}
}

// Every flow happens at τ: a premium paid in the month earns (1 + i)^(1 − τ)
// to the month-end, and every company cash flow is discounted at
// v^((t+τ)/12).
func TestAccountValueTiming(t *testing.T) {
	for _, tau := range []float64{0, 0.5, 1} {
		c := avContract()
		c.Face, c.AccountValues, c.DurationMonths, c.PremiumMode, c.PayYears = 0, nil, 0, Single, 1
		b := fixedOnly(0.06)
		b.Timing = tau
		r, err := avEngine(t, 0, 0).ProjectAccountValue(c, b)
		if err != nil {
			t.Fatal(err)
		}
		i := math.Pow(1.06, 1.0/12) - 1
		if want := 100 * 500 * math.Pow(1+i, 1-tau); !near(r.Flows.Total.AVEnd[0], want, 1e-9) {
			t.Fatalf("τ %v: AV end %v, want %v", tau, r.Flows.Total.AVEnd[0], want)
		}
		for _, m := range []int{0, 7, 100} {
			if want := math.Pow(1.05, -(float64(m)+tau)/12); !near(r.Flows.Discount[m], want, 1e-12) {
				t.Fatalf("τ %v month %d: discount %v, want %v", tau, m, r.Flows.Discount[m], want)
			}
		}
	}
}

// Index credits: min(cap, max(floor, participation × return − spread)), for
// the term, credited in the month it ends.
func TestIndexCredit(t *testing.T) {
	c := CapCredit{IndexFormula: IndexFormula{Terms: IndexTerms{Months: 12}, Index: SpecifiedIndexReturns{[]float64{0.20, -0.30, 0.05}},
		Participation: []float64{0.8}, Spread: []float64{0.01}, Floor: 0, Cap: []float64{0.10}}}
	rates, err := c.Rates(CreditingContext{Months: 120})
	if err != nil {
		t.Fatal(err)
	}
	for py, want := range map[int]float64{1: 0.10, 2: 0, 3: 0.03, 9: 0.03} {
		if got := rates[12*py-1]; !near(got, want, 1e-15) {
			t.Errorf("policy year %d: %v, want %v", py, got, want)
		}
		if rates[12*py-2] != 0 {
			t.Errorf("policy year %d: credited before the term ends", py)
		}
	}
}

// An independent per-policy rebuild of one month with every account and
// every component.
func TestAccountValueOneMonth(t *testing.T) {
	const q, w = 0.012, 0.08
	c, b := avContract(), avBasis()
	b.Annuitization = assumptions.ExperienceLapse{ByPolicyYear: []float64{0.02}, Scalar: 1}
	r, err := avEngine(t, q, w).ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	// Policy month 30: policy year 3, attained age 57, no withdrawals.
	half := func(r float64) float64 { return math.Pow(1+r, 1.0/24) } // half a month's growth
	// The indexed accounts are credited only on their anniversaries, so they
	// earn nothing this month.
	rates := map[string]float64{"fixed": 0.03, "sp500": 0, "nasdaq": 0, "equity": 0.06}
	alloc := map[string]float64{"fixed": 0.4, "sp500": 0.3, "nasdaq": 0.1, "equity": 0.2}
	av := 20000.0
	coi := (100000 - av) * (1 + 0.1*17) / 1000 / 12
	policyFees := av*0.0165/12 + 5
	pre := map[string]float64{}
	sumPre := 0.0
	for name, r := range rates {
		pre[name] = c.AccountValues[name]*half(r) + 500*alloc[name]
		if name == "equity" {
			pre[name] -= 4000 * 0.012 / 12
		}
		sumPre += pre[name]
	}
	qm, wm, am := 1-math.Pow(1-q, 1.0/12), 1-math.Pow(1-w, 1.0/12), 1-math.Pow(0.98, 1.0/12)
	deaths := 100 * qm
	surr := (100 - deaths) * wm
	ann := (100 - deaths - surr) * am
	stay := 100 - deaths - surr - ann
	totalTau := 0.0
	for name, r := range rates {
		share := pre[name] / sumPre
		avTau := pre[name] - (policyFees+coi)*share
		totalTau += avTau
		a, _ := f.Account(name)
		fees := policyFees * share
		if name == "equity" {
			fees += 4000 * 0.012 / 12
		}
		for _, chk := range []struct {
			what      string
			got, want float64
		}{
			{"credited rate", a.CreditedRate[0], r},
			{"premiums", a.Premiums[0], 100 * 500 * alloc[name]},
			{"COI", a.COI[0], 100 * coi * share},
			{"fees", a.Fees[0], 100 * fees},
			{"death AV", a.DeathAV[0], deaths * avTau},
			{"surrender AV", a.SurrenderAV[0], surr * avTau},
			{"annuitization AV", a.AnnuitizationAV[0], ann * avTau},
			{"AV end", a.AVEnd[0], stay * avTau * half(r)},
		} {
			if !near(chk.got, chk.want, 1e-8*math.Max(1, math.Abs(chk.want))) {
				t.Errorf("%s %s: %v, want %v", name, chk.what, chk.got, chk.want)
			}
		}
	}
	if !near(f.DeathBenefits[0], deaths*100000, 1e-8) || !near(f.Total.SurrenderAV[0], surr*totalTau, 1e-6) {
		t.Errorf("death benefits %v, surrender AV %v", f.DeathBenefits[0], f.Total.SurrenderAV[0])
	}
	// Shadow account nlg: 4% credited, premium less a 5% load, 1% of its value
	// and 120 a year, COI on face less its own value, no withdrawals.
	sh := 2500*half(0.04) + 500*0.95 - 2500*0.01/12 - 10 - (100000-2500)*(1+0.1*17)/1000/12
	if a, _ := f.Account("nlg"); !near(a.AVEnd[0], stay*sh*half(0.04), 1e-6) {
		t.Errorf("shadow AV end %v, want %v", a.AVEnd[0], stay*sh*half(0.04))
	}
}

// Fixed accounts credit every month. An indexed account earns nothing
// between crediting anniversaries, then its month-end value is credited the
// term rate: every 12 months for sp500, every 36 for nasdaq (from issue;
// the contract is in policy month 30, so month 5 completes both terms).
// Policies that leave before an anniversary forfeit the credit.
func TestAccountValueCreditingAnniversaries(t *testing.T) {
	r, err := avEngine(t, 0.01, 0.05).ProjectAccountValue(avContract(), avBasis())
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	fixed, _ := f.Account("fixed")
	cases := []struct {
		name string
		term int
		rate float64
	}{{"sp500", 12, 0.07}, {"nasdaq", 36, 0.8*0.09 - 0.01}}
	for _, c := range cases {
		a, _ := f.Account(c.name)
		credits := 0
		for m := 0; m < 240; m++ {
			if fixed.Interest[m] <= 0 {
				t.Fatalf("month %d: the fixed account credited %v", m, fixed.Interest[m])
			}
			if (30+m+1)%c.term != 0 {
				if a.Interest[m] != 0 || a.CreditedRate[m] != 0 {
					t.Fatalf("%s month %d: credited %v (rate %v) between anniversaries", c.name, m, a.Interest[m], a.CreditedRate[m])
				}
				continue
			}
			credits++
			before := a.AVEnd[m] - a.Interest[m]
			if !near(a.Interest[m], before*c.rate, 1e-8*a.AVEnd[m]) || !near(a.CreditedRate[m], c.rate, 1e-15) {
				t.Fatalf("%s month %d: credit %v, want %v × %v", c.name, m, a.Interest[m], before, c.rate)
			}
		}
		if want := (30+240)/c.term - 30/c.term; credits != want {
			t.Fatalf("%s: %d credits in 240 months, want %d", c.name, credits, want)
		}
	}
}

// A surrender releases the whole account value. Surrender charges are not
// part of the module: they belong to the cash value paid.
func TestAccountValueSurrenderReleasesWholeAV(t *testing.T) {
	c := avContract()
	c.Face, c.AccountValues = 0, map[string]float64{"fixed": 20000}
	r, err := avEngine(t, 0, 0.1).ProjectAccountValue(c, fixedOnly(0.03))
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	avTau := f.Total.AVEnd[0] / (f.InForce[0] - f.Surrenders[0]) / math.Pow(1.03, 1.0/24)
	if !near(f.Total.SurrenderAV[0], f.Surrenders[0]*avTau, 1e-8) {
		t.Fatalf("surrender AV %v, want the whole account %v", f.Total.SurrenderAV[0], f.Surrenders[0]*avTau)
	}
}

// Annuitization is off by default: its zero assumption moves nothing.
func TestAccountValueNoAnnuitization(t *testing.T) {
	r, err := avEngine(t, 0.01, 0.05).ProjectAccountValue(avContract(), avBasis())
	if err != nil {
		t.Fatal(err)
	}
	for m := range r.Flows.Annuitizations {
		if r.Flows.Annuitizations[m] != 0 || r.Flows.Total.AnnuitizationAV[m] != 0 {
			t.Fatalf("month %d: annuitizations with a zero assumption", m)
		}
	}
	if r.PV.Annuitizations != 0 {
		t.Fatalf("PV annuitizations %v", r.PV.Annuitizations)
	}
}

// Death benefit options: level pays the greater of face and AV, with COI on
// face − AV; increasing pays face + AV, with COI on the face.
func TestAccountValueDeathBenefitOptions(t *testing.T) {
	for _, opt := range []DeathBenefitOption{DBLevel, DBIncreasing} {
		c := avContract()
		c.DBOption = opt
		r, err := avEngine(t, 0.01, 0).ProjectAccountValue(c, avBasis())
		if err != nil {
			t.Fatal(err)
		}
		f := r.Flows
		avTau := f.Total.DeathAV[0] / f.Deaths[0]
		wantDB, wantNAR := 100000.0, 80000.0
		if opt == DBIncreasing {
			wantDB, wantNAR = 100000+avTau, 100000
		}
		if !near(f.DeathBenefits[0]/f.Deaths[0], wantDB, 1e-8) || f.NetAmountAtRisk[0] != wantNAR {
			t.Errorf("%s: death benefit %v, NAR %v; want %v, %v", opt, f.DeathBenefits[0]/f.Deaths[0], f.NetAmountAtRisk[0], wantDB, wantNAR)
		}
	}
	// A deferred annuity (no face) pays the account value and has no COI.
	c := avContract()
	c.Face, c.AccountValues = 0, map[string]float64{"fixed": 20000}
	r, err := avEngine(t, 0.01, 0).ProjectAccountValue(c, fixedOnly(0.03))
	if err != nil {
		t.Fatal(err)
	}
	pvDeathAV := 0.0
	for m := range r.Flows.Total.DeathAV {
		pvDeathAV += r.Flows.Total.DeathAV[m] * r.Flows.Discount[m]
	}
	if r.PV.COI != 0 || !near(r.PV.DeathBenefits, pvDeathAV, 1e-6) {
		t.Fatalf("deferred annuity: PV COI %v, PV death benefits %v, PV death AV %v", r.PV.COI, r.PV.DeathBenefits, pvDeathAV)
	}
}

// moveToFixed is a test rebalancer: everything into the first account.
type moveToFixed struct{}

func (moveToFixed) Rebalance(_ int, v []float64, _ []RebalanceAccount) {
	for i := 1; i < len(v); i++ {
		v[0] += v[i]
		v[i] = 0
	}
}

type leaky struct{}

func (leaky) Rebalance(_ int, v []float64, _ []RebalanceAccount) { v[0] *= 0.9 }

// With no rebalancer each account keeps its own value; a rebalancer's moves
// show as transfers, and one that changes the total is an error.
func TestAccountValueRebalancing(t *testing.T) {
	b := avBasis()
	b.Rebalancer = moveToFixed{}
	r, err := avEngine(t, 0.01, 0.05).ProjectAccountValue(avContract(), b)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	for i := range f.Accounts {
		rollsForward(t, &f.Accounts[i])
	}
	rollsForward(t, &f.Total)
	fixed, _ := f.Account("fixed")
	sp, _ := f.Account("sp500")
	nlg, _ := f.Account("nlg")
	if fixed.Transfers[0] <= 0 || sp.Transfers[0] >= 0 || sp.AVEnd[0] != 0 || nlg.Transfers[0] != 0 {
		t.Fatalf("transfers: fixed %v, sp500 %v (end %v), shadow %v", fixed.Transfers[0], sp.Transfers[0], sp.AVEnd[0], nlg.Transfers[0])
	}
	for m := range f.Total.Transfers {
		if !near(f.Total.Transfers[m], 0, 1e-6) {
			t.Fatalf("month %d: transfers net to %v", m, f.Total.Transfers[m])
		}
	}
	b.Rebalancer = leaky{}
	if _, err := avEngine(t, 0.01, 0.05).ProjectAccountValue(avContract(), b); err == nil || !strings.Contains(err.Error(), "rebalancing") {
		t.Fatalf("a rebalancer that loses value: got %v", err)
	}
}

// runDown projects a contract whose charges exhaust its account value in a
// few months, and returns the month it is exhausted.
func runDown(t *testing.T, g AccountValueGuarantee) (AccountValueResult, int) {
	t.Helper()
	c := avContract()
	c.ModalPremium = 0
	c.AccountValues = map[string]float64{"fixed": 150, "sp500": 100, "equity": 50, "nlg": 5000, "nlg2": 30}
	b := avBasis()
	b.Guarantee = g
	r, err := avEngine(t, 0.005, 0.02).ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	for i := range f.Accounts {
		rollsForward(t, &f.Accounts[i])
	}
	for m := range f.Total.AVEnd {
		for _, a := range f.Accounts {
			if a.Kind != ShadowAccount && a.AVEnd[m] < 0 {
				t.Fatalf("month %d: %s at %v, below 0", m, a.Name, a.AVEnd[m])
			}
		}
		if f.InForce[m] > 0 && f.Total.AVEnd[m] == 0 {
			return r, m
		}
	}
	t.Fatal("the account value was never exhausted")
	return r, -1
}

// With no guarantee, an exhausted account value lapses: the policies left
// after that month's deaths and surrenders go, with nothing paid.
func TestAccountValueLapsesAtZero(t *testing.T) {
	r, m := runDown(t, nil)
	f := r.Flows
	if m == 0 || f.Total.Fees[m] >= f.Total.Fees[m-1] {
		t.Fatalf("month %d: charges %v were not cut (last month %v)", m, f.Total.Fees[m], f.Total.Fees[m-1])
	}
	want := f.InForce[m] - f.Deaths[m] - f.Surrenders[m] - f.Annuitizations[m]
	if want <= 0 || !near(f.ZeroAVLapses[m], want, 1e-9) {
		t.Fatalf("month %d: zero-AV lapses %v, want %v", m, f.ZeroAVLapses[m], want)
	}
	if f.Total.SurrenderAV[m] != 0 || f.DeathBenefits[m] != f.Deaths[m]*100000 {
		t.Fatalf("month %d: surrender AV %v, death benefits %v", m, f.Total.SurrenderAV[m], f.DeathBenefits[m])
	}
	for k := 0; k < m; k++ {
		if f.ZeroAVLapses[k] != 0 {
			t.Fatalf("month %d: zero-AV lapses before the account value ran out", k)
		}
	}
	if nlg, _ := f.Account("nlg"); nlg.LapseAV[m] <= 0 || nlg.AVEnd[m] != 0 {
		t.Fatalf("shadow account at the lapse: released %v, end %v", nlg.LapseAV[m], nlg.AVEnd[m])
	}
	if f.InForce[m+1] != 0 || r.EndInForce != 0 || f.Total.COI[m+1] != 0 {
		t.Fatalf("still in force after lapsing: %v, end %v", f.InForce[m+1], r.EndInForce)
	}
}

// lifeGuarantee keeps an exhausted contract in force for life.
type lifeGuarantee struct{}

func (lifeGuarantee) Name() string                     { return "for life" }
func (lifeGuarantee) KeepsInForce(GuaranteeState) bool { return true }

// A guarantee keeps an exhausted contract in force at a zero account value:
// one for life, a shadow account guarantee while the shadow account is at
// or above 0.
func TestAccountValueGuarantees(t *testing.T) {
	r, m := runDown(t, lifeGuarantee{})
	for k, x := range r.Flows.ZeroAVLapses {
		if x != 0 {
			t.Fatalf("for life: zero-AV lapses in month %d", k)
		}
	}
	if f := r.Flows; f.InForce[m+1] <= 0 || f.Total.AVStart[m+1] != 0 || f.Total.COI[m+1] != 0 {
		t.Fatalf("for life: after exhaustion in force %v, AV %v, COI %v", f.InForce[m+1], f.Total.AVStart[m+1], f.Total.COI[m+1])
	}

	// nlg starts well funded and stays positive for a while; nlg2 is thin.
	r, m = runDown(t, ShadowAccountGuarantee{Account: "nlg"})
	f := r.Flows
	nlg, _ := f.Account("nlg")
	fails := -1
	for k := m; k < len(nlg.AVEnd); k++ {
		if f.ZeroAVLapses[k] > 0 {
			fails = k
			break
		}
	}
	if fails <= m || nlg.AVEnd[fails-1] < 0 {
		t.Fatalf("exhausted in month %d; the guarantee failed in month %d", m, fails)
	}
	if f.InForce[fails+1] != 0 {
		t.Fatalf("still in force after the shadow account went negative")
	}
	r, m = runDown(t, ShadowAccountGuarantee{Account: "nlg2"})
	if r.Flows.ZeroAVLapses[m] == 0 {
		t.Fatal("a negative shadow account kept the contract in force")
	}
	r, m = runDown(t, ShadowAccountGuarantee{Account: "nlg", ToPolicyYear: 1})
	if r.Flows.ZeroAVLapses[m] == 0 {
		t.Fatal("an expired guarantee kept the contract in force")
	}
}

func TestAccountValueValidation(t *testing.T) {
	e := avEngine(t, 0, 0)
	cases := []struct {
		edit func(*AccountValueContract, *AccountValueBasis)
		want string
	}{
		{func(c *AccountValueContract, b *AccountValueBasis) { c.DBOption = "" }, "level, increasing or return_of_premium"},
		{func(c *AccountValueContract, b *AccountValueBasis) { c.AccountValues["fixed"] = -1 }, "negative value"},
		{func(c *AccountValueContract, b *AccountValueBasis) { c.AccountValues["gold"] = 1 }, `no account for`},
		{func(c *AccountValueContract, b *AccountValueBasis) { b.Accounts[0].PremiumAllocation = 0.5 }, "sum to 1.1"},
		{func(c *AccountValueContract, b *AccountValueBasis) { b.Accounts[1].Name = "fixed" }, "duplicate account name"},
		{func(c *AccountValueContract, b *AccountValueBasis) { b.Accounts[0].Crediting = nil }, "no crediting"},
		{func(c *AccountValueContract, b *AccountValueBasis) { b.Accounts[0].Kind = "gold" }, "must be fixed, indexed, shadow, separate or collateral"},
		{func(c *AccountValueContract, b *AccountValueBasis) { b.Accounts[4].Shadow = nil }, "needs its shadow charges"},
		{func(c *AccountValueContract, b *AccountValueBasis) { b.Accounts[0].Shadow = &ShadowCharges{} }, "only a shadow account"},
		{func(c *AccountValueContract, b *AccountValueBasis) {
			b.Accounts[1].Crediting = CapCredit{IndexFormula: IndexFormula{Terms: IndexTerms{Months: 12}, Index: SpecifiedIndexReturns{[]float64{0}}, Floor: 0.02, Cap: []float64{0.01}}}
		}, "cap 0.01 is below the floor 0.02"},
		{func(c *AccountValueContract, b *AccountValueBasis) { b.Accounts[1].CreditingStart = 12 }, "crediting start 12 must be in [0, crediting months)"},
		{func(c *AccountValueContract, b *AccountValueBasis) { b.Accounts = b.Accounts[4:] }, "at least one fixed"},
		{func(c *AccountValueContract, b *AccountValueBasis) {
			b.Guarantee = ShadowAccountGuarantee{Account: "fixed"}
		}, `no shadow account "fixed"`},
		{func(c *AccountValueContract, b *AccountValueBasis) { b.Accounts[1].CreditingMonths = 0 }, "set its term"},
		{func(c *AccountValueContract, b *AccountValueBasis) { b.Accounts[0].CreditingMonths = 12 }, "a fixed account credits monthly"},
		{func(c *AccountValueContract, b *AccountValueBasis) { b.Accounts[3].CreditingMonths = 3 }, "a separate account credits monthly"},
		{func(c *AccountValueContract, b *AccountValueBasis) { b.Timing = 1.5 }, "timing"},
		{func(c *AccountValueContract, b *AccountValueBasis) { b.MEFee = -0.01 }, "M&E fee"},
		{func(c *AccountValueContract, b *AccountValueBasis) {
			b.COIPer1000 = RatesByAge{StartAge: 70, Rates: []float64{1}}
		}, "no COI rate at attained age 57"},
	}
	for _, tc := range cases {
		c, b := avContract(), avBasis()
		tc.edit(&c, &b)
		if _, err := e.ProjectAccountValue(c, b); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("got %v, want an error containing %q", err, tc.want)
		}
	}
}

func TestAccountValueValidationOrder(t *testing.T) {
	b := avBasis()
	b.Accounts[0].AssetFee = 2
	b.Accounts[4].Shadow.PolicyFee = -3
	b.COIPer1000 = RatesByAge{StartAge: 35, Rates: []float64{0, -1}}
	b.Per1000FaceMonthly = []float64{0, -2, math.Inf(1)}
	b.MaturityAge = -1
	b.DeathBenefit = DeathBenefitBasis{
		Corridor:        RatesByAge{StartAge: 40, Rates: []float64{1, math.NaN(), 0.9}},
		NARDiscountRate: -1,
	}
	want := "account 1 (fixed) asset fee = 2 is outside [0, 1]\n" +
		"account 5 (nlg): policy fee = -3 must not be negative\n" +
		"COI per 1,000 at age 36 = -1 must not be negative\n" +
		"charge per 1,000 of face in policy year 2 = -2 must not be negative\n" +
		"charge per 1,000 of face in policy year 3 = +Inf must not be negative\n" +
		"maturity age = -1 must not be negative\n" +
		"death benefit: corridor factor at age 41 = NaN must be at least 1\n" +
		"corridor factor at age 42 = 0.9 must be at least 1\n" +
		"NAR discount rate = -1 must be greater than -1"
	if err := b.Validate(); err == nil || err.Error() != want {
		t.Fatalf("got %v, want %s", err, want)
	}
}
