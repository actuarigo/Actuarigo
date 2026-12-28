package assets

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// AM2b: balloon extension, the rate-triggered step.

const extAssumptions = "investment_expense: 0\ndefaults: {method: par_decrement, rate: 0}\n"

// ioValue is an interest-only monthly loan's value per 1 of par with n
// payments left, coupon c, on a flat annual effective curve y.
func ioValue(n int, c, y float64) float64 {
	pv := 0.0
	for k := 1; k <= n; k++ {
		pv += c / 12 * math.Pow(1+y, -float64(k)/12)
	}
	return pv + math.Pow(1+y, -float64(n)/12)
}

// ioLoan is the benchmark loan's row: interest only, fixed 5% monthly, par
// 1,000,000, originated at the valuation date, its balloon at month 60, at
// book = par and market value its PV on a flat 5% curve (calibrated spread
// 0).
func ioLoan(id string) string {
	return fmt.Sprintf("%s,fixed,1000000,1000000,%.17g,0.05,12,%s,%s,0,,,,\n", id, 1e6*ioValue(60, 0.05, 0.05),
		poolVal.Format("2006-01-02"), addMonths(poolVal, 60).Format("2006-01-02"))
}

// loadExt loads a one-portfolio pool of mortgage rows (and, optionally,
// bond rows) on rates, with the assumptions body.
func loadExt(t *testing.T, body string, rates *scenarios.InterestRates, mortgages, bonds string) (*Config, error) {
	t.Helper()
	d := newPoolDir(t)
	files := []FileRef{d.holdings("loans", RecordMortgageHoldings, mortgageHead+mortgages)}
	if bonds != "" {
		files = append(files, d.holdings("bonds", RecordBondHoldings, bondHead+bonds))
	}
	p := oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", body), Holdings: files})
	return LoadPool(d.spec(p), LoadOptions{InterestRates: rates})
}

func projectExt(t *testing.T, c *Config, months int, strat Strategy) *Result {
	t.Helper()
	if strat == nil {
		strat = NoTrades{}
	}
	r, err := Project(c, Options{ValuationDate: poolVal, Months: months, Strategy: strat, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

const benchExtension = "extension: {trigger: 0.01, share: 0.5, months: 24, refinance_term_years: 10}\n"

// The benchmark (closed form): the curve moves from 5% to 6% flat at month
// 1. At month 60, 0.06 + 0 − 0.05 = 0.01 ≥ 0.01, so 500,000 is paid and
// 500,000 extends, earning 0.05/12 × 500,000 a month to month 84, when it
// is paid. Book value is par throughout, with no gain or loss. At 5.5%
// flat: no extension, 1,000,000 at month 60.
func TestBalloonExtensionBenchmark(t *testing.T) {
	c, err := loadExt(t, extAssumptions+benchExtension, dropRates(1, 0.06), ioLoan("M1"), "")
	if err != nil {
		t.Fatal(err)
	}
	b := &c.Bonds[0]
	if math.Abs(b.mvSpread) > 1e-10 || b.extension == nil || *b.extension != (extensionRule{trigger: 0.01, share: 0.5, months: 24, refi: 120}) {
		t.Fatalf("spread %v, rule %+v", b.mvSpread, b.extension)
	}
	r := projectExt(t, c, 96, nil)
	const par, half = 1e6, 5e5
	coupon := func(p float64) float64 { return p * 0.05 / 12 }
	for k := range 59 {
		if r.Par[k] != par || r.Principal[k] != 0 || !near(r.Coupons[k], coupon(par), 1e-12) || r.ExtendedBalance[k] != 0 {
			t.Fatalf("month %d: par %v principal %v coupons %v extended %v", k+1, r.Par[k], r.Principal[k], r.Coupons[k], r.ExtendedBalance[k])
		}
	}
	k := 59
	if !near(r.Principal[k], half, 1e-12) || !near(r.Par[k], half, 1e-12) || r.BookValue[k] != r.Par[k] ||
		!near(r.ExtendedPrincipal[k], half, 1e-12) || r.ExtendedBalance[k] != r.Par[k] || !near(r.Coupons[k], coupon(par), 1e-12) {
		t.Fatalf("month 60: principal %v par %v book %v extended %v / %v coupons %v", r.Principal[k], r.Par[k], r.BookValue[k], r.ExtendedPrincipal[k], r.ExtendedBalance[k], r.Coupons[k])
	}
	for k := 60; k < 83; k++ {
		if r.Principal[k] != 0 || !near(r.Par[k], half, 1e-12) || !near(r.Coupons[k], coupon(half), 1e-12) || math.Abs(r.Amortization[k]) > 1e-6 ||
			r.ExtendedBalance[k] != r.Par[k] || r.ExtendedPrincipal[k] != 0 || !(r.MarketValue[k] > 0) {
			t.Fatalf("month %d: principal %v par %v coupons %v amortization %v extended %v mv %v", k+1, r.Principal[k], r.Par[k], r.Coupons[k], r.Amortization[k], r.ExtendedBalance[k], r.MarketValue[k])
		}
	}
	// Valued after T on its new schedule at the curve plus its calibrated
	// spread (0): at month 70, 14 payments left at 6%; its remaining flows
	// run to month 84.
	if want := half * ioValue(14, 0.05, 0.06); !near(r.MarketValue[69], want, 1e-9) {
		t.Fatalf("market value at month 70 %v, closed form %v", r.MarketValue[69], want)
	}
	// Month 84: paid off, whatever rates are then (once only, D7: the
	// trigger is still met at 6%).
	k = 83
	if !near(r.Principal[k], half, 1e-12) || r.Par[k] != 0 || r.BookValue[k] != 0 || r.ExtendedBalance[k] != 0 || !near(r.Coupons[k], coupon(half), 1e-12) {
		t.Fatalf("month 84: principal %v par %v book %v extended %v", r.Principal[k], r.Par[k], r.BookValue[k], r.ExtendedBalance[k])
	}
	for k := range r.RealizedGains {
		if r.RealizedGains[k] != 0 {
			t.Fatalf("month %d: gain %v", k+1, r.RealizedGains[k])
		}
	}
	for k := 84; k < 96; k++ {
		if r.Principal[k] != 0 || r.Coupons[k] != 0 {
			t.Fatalf("month %d after T': principal %v coupons %v", k+1, r.Principal[k], r.Coupons[k])
		}
	}
	// The config's bond is untouched: another projection extends again.
	if b.MaturityMonth() != 60 || b.sch.sched[59] != 1 {
		t.Fatalf("the shared bond moved: maturity %d", b.MaturityMonth())
	}
	if again := projectExt(t, c, 96, nil); again.Principal[83] != r.Principal[83] || again.Par[70] != r.Par[70] {
		t.Fatal("a second projection differs")
	}

	// 5.5%: 0.055 − 0.05 < 0.01, no extension.
	low, err := loadExt(t, extAssumptions+benchExtension, dropRates(1, 0.055), ioLoan("M1"), "")
	if err != nil {
		t.Fatal(err)
	}
	rl := projectExt(t, low, 96, nil)
	if !near(rl.Principal[59], par, 1e-12) || rl.Par[59] != 0 || rl.ExtendedPrincipal[59] != 0 {
		t.Fatalf("5.5%%: principal %v par %v extended %v", rl.Principal[59], rl.Par[59], rl.ExtendedPrincipal[59])
	}
	for k := range rl.ExtendedBalance {
		if rl.ExtendedBalance[k] != 0 {
			t.Fatalf("5.5%%: extended balance %v at month %d", rl.ExtendedBalance[k], k+1)
		}
	}
	// Without a rule, no extension series.
	off, err := loadExt(t, extAssumptions, dropRates(1, 0.06), ioLoan("M1"), "")
	if err != nil {
		t.Fatal(err)
	}
	if ro := projectExt(t, off, 96, nil); ro.ExtendedBalance != nil || ro.ExtendedPrincipal != nil || !near(ro.Principal[59], par, 1e-12) {
		t.Fatalf("no rule: series %v, principal %v", ro.ExtendedBalance != nil, ro.Principal[59])
	}
}

// Amortizing continuation: a fixed 5% monthly loan on a 30-year
// amortization, maturing at month 120, extended whole (share 1) by 24
// months: it keeps paying the level payment past month 120, its balance at
// each month the annuity balance B(1+i)^k − P((1+i)^k − 1)/i, and pays off
// that balance at month 144.
func TestBalloonExtensionAmortizing(t *testing.T) {
	row := fmt.Sprintf("M1,fixed,1000000,1000000,1000000,0.05,12,%s,%s,360,,,,\n", poolVal.Format("2006-01-02"), addMonths(poolVal, 120).Format("2006-01-02"))
	c, err := loadExt(t, extAssumptions+"extension: {trigger: 0, share: 1, months: 24}\n", dropRates(-1, 0), row, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Bonds[0].extension.refi; got != 120 {
		t.Fatalf("refinance term %d months, want the original term, 120", got)
	}
	const par, i = 1e6, 0.05 / 12
	pay := level(par, i, 360)
	bal := func(k int) float64 { g := math.Pow(1+i, float64(k)); return par*g - pay*(g-1)/i }
	r := projectExt(t, c, 150, nil)
	const tol = 1e-8 * par
	for k := 1; k < 144; k++ {
		if math.Abs(r.Par[k-1]-bal(k)) > tol || math.Abs(r.Coupons[k-1]+r.Principal[k-1]-pay) > tol || math.Abs(r.BookValue[k-1]-r.Par[k-1]) > tol {
			t.Fatalf("month %d: par %v (balance %v) paid %v (want %v) book %v", k, r.Par[k-1], bal(k), r.Coupons[k-1]+r.Principal[k-1], pay, r.BookValue[k-1])
		}
	}
	if math.Abs(r.ExtendedPrincipal[119]-bal(120)) > tol || r.ExtendedBalance[119] != r.Par[119] || r.ExtendedBalance[118] != 0 {
		t.Fatalf("month 120: extended %v (want %v), balance %v", r.ExtendedPrincipal[119], bal(120), r.ExtendedBalance[119])
	}
	if paid := r.Coupons[143] + r.Principal[143]; math.Abs(paid-bal(143)*(1+i)) > tol || r.Par[143] != 0 {
		t.Fatalf("month 144: paid %v, want %v; par %v", paid, bal(143)*(1+i), r.Par[143])
	}
}

// A floating loan keeps resetting in extension: its coupons after the
// balloon are at the scenario's rate at each reset.
func TestBalloonExtensionFloating(t *testing.T) {
	row := fmt.Sprintf("M1,float,1000000,1000000,1000000,0.05,12,%s,%s,0,,,,\n", poolVal.Format("2006-01-02"), addMonths(poolVal, 60).Format("2006-01-02"))
	head := strings.TrimSuffix(mortgageHead, "\n") + ",index,spread\n"
	d := newPoolDir(t)
	p := oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", extAssumptions+"extension: {trigger: 0, share: 1, months: 12}\n"),
		Holdings: []FileRef{d.holdings("loans", RecordMortgageHoldings, head+strings.TrimSuffix(row, "\n")+",1y,0.01\n")}})
	c, err := LoadPool(d.spec(p), LoadOptions{InterestRates: dropRates(65, 0.07)})
	if err != nil {
		t.Fatal(err)
	}
	r := projectExt(t, c, 80, nil)
	if !near(r.ExtendedPrincipal[59], 1e6, 1e-12) || r.Principal[59] != 0 {
		t.Fatalf("month 60: extended %v principal %v", r.ExtendedPrincipal[59], r.Principal[59])
	}
	// Reset at month 65 (paid at 66) to 7% + 1%.
	if !near(r.Coupons[64], 1e6*0.06/12, 1e-12) || !near(r.Coupons[65], 1e6*0.08/12, 1e-12) || !near(r.Principal[71], 1e6, 1e-12) || r.Par[71] != 0 {
		t.Fatalf("coupons %v, %v; principal at month 72 %v", r.Coupons[64], r.Coupons[65], r.Principal[71])
	}
}

// The strategies see T': a holding's remaining term after the extension
// runs to month 84, and sell_shortest sells a bond maturing at month 72
// before it.
func TestBalloonExtensionStrategies(t *testing.T) {
	bond := fmt.Sprintf("B1,fixed,1000000,1000000,1000000,0.05,12,%s,\n", addMonths(poolVal, 72).Format("2006-01-02"))
	body := extAssumptions + "extension: {trigger: [{kind: mortgages, value: 0.01}], share: [{kind: mortgages, value: 0.5}], months: [{kind: mortgages, value: 24}]}\n"
	c, err := loadExt(t, body, dropRates(1, 0.06), ioLoan("M1"), bond)
	if err != nil {
		t.Fatal(err)
	}
	rec := &recordTerm{at: 61}
	projectExt(t, c, 62, rec)
	if rec.term["M1"] != 23.0/12 || rec.term["B1"] != 11.0/12 || rec.first != "B1" {
		t.Fatalf("remaining %v, sold first %s", rec.term, rec.first)
	}
}

// recordTerm records, at month at, each holding's remaining term and the
// holding a sell_shortest shortfall sells first.
type recordTerm struct {
	NoTrades
	at    int
	term  map[string]float64
	first string
}

func (s *recordTerm) Sales(t int, st *State, _ *Context) []Sale {
	if t != s.at {
		return nil
	}
	s.term = map[string]float64{}
	var live []int
	full := make([]float64, len(st.Holdings))
	for i := range st.Holdings {
		h := &st.Holdings[i]
		s.term[h.Bond.ID] = remaining(h, t)
		live, full[i] = append(live, i), h.Par
	}
	sc := &shortfallSales{s: st, full: full, short: 1, rest: func(int) float64 { return 1 }, sold: map[int]bool{}}
	sc.cover(ShortfallSellShortest, live)
	s.first = st.Holdings[sc.out[0].Holding].Bond.ID
	return nil
}

func TestBalloonExtensionErrors(t *testing.T) {
	for _, x := range []struct{ body, bonds, want string }{
		{"extension: {trigger: 0.01, share: 0.5}\n", "", "loans.csv): trigger and share resolve for it but months does not"},
		{"extension: {trigger: 0.01, share: [{kind: bonds, value: 0.5}], months: 24}\n", "", "trigger and months resolve for it but share does not"},
		{benchExtension, fmt.Sprintf("B1,fixed,1000,1000,1000,0.05,2,%s,\n", addMonths(poolVal, 72).Format("2006-01-02")),
			"bonds.csv) is a bond holding, and the extension rules reach it: extension applies to mortgage and CMBS holdings"},
		{"extension: {trigger: 0.01, share: 1.5, months: 24}\n", "", "extension.share = 1.5 must be above 0 and at most 1"},
		{"extension: {trigger: 0.01, share: 0.5, months: 2.5}\n", "", "extension.months = 2.5 must be a whole number of months, above 0"},
		{"extension: {trigger: -0.01, share: 0.5, months: 24}\n", "", "extension.trigger = -0.01 looks wrong"},
		{"extension: {trigger: 0.01, share: 0.5, months: 24, refinance_term_years: 0}\n", "", "extension.refinance_term_years = 0 must be a whole number of years"},
		{"extension: {}\n", "", "extension is empty"},
	} {
		_, err := loadExt(t, extAssumptions+x.body, dropRates(1, 0.06), ioLoan("M1"), x.bonds)
		if err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s: %v, want %q", strings.TrimSpace(x.body), err, x.want)
		}
	}
	// A rule that reaches no holding is off; refinance_term_years alone too.
	for _, body := range []string{
		"extension: {trigger: [{rating: CM1, value: 0}], share: [{rating: CM1, value: 1}], months: [{rating: CM1, value: 24}]}\n",
		"extension: {refinance_term_years: [{kind: mortgages, value: 5}]}\n",
	} {
		c, err := loadExt(t, extAssumptions+body, dropRates(1, 0.06), ioLoan("M1"), "")
		if err != nil {
			t.Fatal(err)
		}
		if c.Bonds[0].extension != nil {
			t.Fatalf("%s: on: %+v", body, c.Bonds[0].extension)
		}
	}
}

// A trigger rule with no value beside a share and months is a trigger of 0; a
// share or months rule with none is no extension for its loans, where both
// stopped the load ("must be above 0"); a refinance term with none is the
// loan's original term.
func TestExtensionBlankRule(t *testing.T) {
	run := func(body string) (string, *Bond) {
		t.Helper()
		c, err := loadExt(t, extAssumptions+body, dropRates(1, 0.06), ioLoan("M1"), "")
		if err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		r := projectExt(t, c, 90, nil)
		return fmt.Sprint(r.Par, r.Coupons, r.Principal), &c.Bonds[0]
	}
	none, _ := run("")
	on, _ := run(benchExtension)
	if none == on {
		t.Fatal("the extension changes nothing")
	}
	for _, blank := range []string{"[{value: ~}]", "[{rating: CM1, value: 1}, {}]"} {
		for _, body := range []string{
			"extension: {trigger: 0.01, share: " + blank + ", months: 24}\n",
			"extension: {trigger: 0.01, share: 0.5, months: " + blank + "}\n",
			"extension: {trigger: " + strings.Replace(blank, "1}", "0.02}", 1) + ", share: " + blank + ", months: " + blank + "}\n",
		} {
			if got, b := run(body); got != none || b.extension != nil {
				t.Errorf("%s: extends", strings.TrimSpace(body))
			}
		}
		at0, _ := run("extension: {trigger: 0, share: 0.5, months: 24, refinance_term_years: 10}\n")
		if got, b := run("extension: {trigger: " + strings.Replace(blank, "1}", "0.02}", 1) + ", share: 0.5, months: 24, refinance_term_years: 10}\n"); got != at0 || b.extension == nil || b.extension.trigger != 0 {
			t.Errorf("trigger %s: not at 0", blank)
		}
		_, want := run("extension: {trigger: 0.01, share: 0.5, months: 24}\n")
		if _, b := run("extension: {trigger: 0.01, share: 0.5, months: 24, refinance_term_years: " + blank + "}\n"); b.extension == nil || b.extension.refi != want.extension.refi {
			t.Errorf("refinance term %s: not the loan's own", blank)
		}
	}
}

// qioValue is a quarterly interest-only loan's value per 1 of par with n
// payments left, coupon c, on a flat annual effective curve y.
func qioValue(n int, c, y float64) float64 {
	pv := 0.0
	for k := 1; k <= n; k++ {
		pv += c / 4 * math.Pow(1+y, -float64(3*k)/12)
	}
	return pv + math.Pow(1+y, -float64(3*n)/12)
}

// A short last period: a quarterly loan extended by a number of months
// that is not a whole number of quarters ends on a payment one month after
// the one before it, and is valued on that one month's coupon, not a
// quarter's. Interest only, fixed 5%, its balloon at month 60, extended
// whole (share 1) as the curve moves from 5% to 6% at month 1; calibrated
// spread 0. Extended 1 month: at month 60, after the quarter's coupon (no
// accrued), the flows left are 1 + 0.05/12 at month 61. Extended 4 months:
// payments at 63 (a quarter) and 64 (one month); at month 61, a month
// accrued, 0.05/4 at 63 and 1 + 0.05/12 at 64; at month 63, as at 60
// for 1 month. The cash is a month's coupon at the last payment.
func TestBalloonExtensionShortLastPeriod(t *testing.T) {
	const par, c, y = 1e6, 0.05, 0.06
	v := func(m int) float64 { return math.Pow(1+y, -float64(m)/12) }
	row := fmt.Sprintf("M1,fixed,%g,%g,%.17g,%g,4,%s,%s,0,,,,\n", par, par, par*qioValue(20, c, 0.05), c,
		poolVal.Format("2006-01-02"), addMonths(poolVal, 60).Format("2006-01-02"))
	for _, tc := range []struct {
		months int
		mv     map[int]float64 // month: clean market value
		last   int
	}{
		{1, map[int]float64{60: par * (1 + c/12) * v(1)}, 61},
		{4, map[int]float64{
			61: par*(c/4*v(2)+(1+c/12)*v(3)) - par*c/12,
			63: par * (1 + c/12) * v(1),
		}, 64},
	} {
		body := fmt.Sprintf("%sextension: {trigger: 0, share: 1, months: %d}\n", extAssumptions, tc.months)
		cfg, err := loadExt(t, body, dropRates(1, y), row, "")
		if err != nil {
			t.Fatal(err)
		}
		if s := cfg.Bonds[0].mvSpread; math.Abs(s) > 1e-10 {
			t.Fatalf("%d months: spread %v", tc.months, s)
		}
		r := projectExt(t, cfg, 70, nil)
		if !near(r.ExtendedPrincipal[59], par, 1e-12) {
			t.Fatalf("%d months: extended %v", tc.months, r.ExtendedPrincipal[59])
		}
		for m, want := range tc.mv {
			if !near(r.MarketValue[m-1], want, 1e-9) {
				t.Fatalf("%d months: market value at month %d %v, want %v", tc.months, m, r.MarketValue[m-1], want)
			}
		}
		k := tc.last - 1
		if !near(r.Coupons[k], par*c/12, 1e-12) || !near(r.Principal[k], par, 1e-12) || r.Par[k] != 0 {
			t.Fatalf("%d months: month %d coupons %v principal %v par %v", tc.months, tc.last, r.Coupons[k], r.Principal[k], r.Par[k])
		}
	}
}
