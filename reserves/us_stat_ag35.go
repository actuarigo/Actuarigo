package reserves

// PRODUCT: FIA (point-to-point, trigger, specified and fixed strategies; one
// held, or several, us_stat_ag35_strategies.go, UC2c; a GLWB rider,
// us_stat_carvm_glwb.go, UC2d).
// VALUATION BASIS: Legacy us_stat AG35 CARVM-UMV with AG33 integrated streams.
// REGULATORY REGIME: US statutory (NAIC), not vetted; actuarial draft.
//
// AG35 prices the indexed benefit above its guaranteed floor at the risk-free
// rate, accumulates that option value at the benefit-specific valuation rate,
// then sends floor plus accumulated option value to the AG33 stream kernel.
//
// Simplifications to review:
//   - Reserve calculations run at the opening date, policy anniversaries
//     and a final live projection endpoint. Monthly per-policy reserves are
//     linearly interpolated, then floored at that month's cash value and
//     applicable AG33 purchase-rate fund floor, before scaling by survivors.
//     This approximation can miss intra-year changes in index state and the
//     binding stream; it is not a monthly option revaluation. Interpolated
//     stream/duration detail is blank unless a current floor binds.
//   - Annuitization at the valuation point is tested only at issue or on
//     an anniversary. These immediate elections lift exact anniversary values
//     after interpolation; intervening month values keep their existing
//     annual-stream anchors.
//   - Pricing assumes a flat lognormal index with independent resets, flat
//     volatility, interest and dividend yield. Several strategies are valued
//     exactly where they are fixed accounts and strategies on one index and
//     one term, else each strategy on its own with its share, added (UC2c,
//     said in the label). A
//     current term's declared parameters and accrued index return are held;
//     future schedules without renewal are assumed to be contractual
//     guarantees. That last assumption requires confirmation from the
//     contract; an experience cap schedule is not a guaranteed benefit.
//   - One-reset benefit expectations use closed forms, including minimum
//     values and policy fees. Successive resets use bounded one-dimensional
//     distribution integration, preserving mass and the first two moments.
//     This is a numerical approximation: review grid convergence for each
//     design, especially long horizons, high volatility and depletion.
//   - grid_points (default 64) and integration_points (default 32) control
//     the numerical resolution. There is no Monte Carlo sampling or paths
//     input. Conditional fee steps can move the final bits of nonzero-fee
//     results relative to monthly subtraction.
//   - Mortality, purchase-rate conventions, elective stream coverage and
//     unvetted source readings are those listed in us_stat_carvm.go. Fees
//     in indexed guaranteed accounts are charged at each month-end; fixed
//     accounts retain monthly compounding. No future voluntary premiums.
//   - Monthly averaging and monthly sum use a one-term option valuation and
//     expected credit at later terms. The option pricer matches moments of
//     the average or capped monthly moves, using observed levels if supplied.
//   - On the change-in-fund basis, indexed option values accumulate at
//     each deposit year's rate before the parts of the stream are added.
//   - Specified term returns are a record refusal. Account-value rider fees
//     scale each monthly fund balance, including the index option
//     distribution. Market value adjustments use the AG33 surrender hook's
//     none, held or bound reading and the band's plan type in the streams;
//     at each valuation point the reserve is at least the cash value
//     payable there with that point's own adjustment, as the projection
//     computes it (the deferred annuity's floor, cashFloor).
//   - Minimum value reduced pro-rata for withdrawals, by the share of
//     account value the annual free-withdrawal election takes.
//   - CARVM-UMV is AG35 Type 2. The appointed actuary's quarterly option-
//     assumption certification (Attachment 4) is an external requirement;
//     this engine neither provides nor validates that certification.

import (
	"errors"
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// ag35PricingSpec is the band's flat option market: risk_free and
// dividend_yield annual effective decimals (the dividend yield's continuous
// yield is ln(1 + dividend_yield), as in the renewal pricer), volatility an
// annual decimal.
type ag35PricingSpec struct {
	RiskFree          *float64 `yaml:"risk_free" blank:"0" blankclass:"feature"`
	Volatility        *float64 `yaml:"volatility" blank:"0" blankclass:"rate"`
	DividendYield     *float64 `yaml:"dividend_yield" blank:"0" blankclass:"rate"`
	GridPoints        *int     `yaml:"grid_points" blank:"0" blankclass:"feature"`
	IntegrationPoints *int     `yaml:"integration_points" blank:"0" blankclass:"feature"`

	// ByIndex is the optional named-market override for indexed universal life.
	ByIndex map[string]ag36IndexPricingSpec `yaml:"by_index"`
}
type ag35Pricing struct {
	riskFree, volatility, dividendYield float64
	gridPoints, integrationPoints       int
	accountValueFee                     float64 // annual share resolved on the indexed contract
}

// market is the flat market the band prices indexed credits on.
func (p *ag35Pricing) market() indexOptionMarket {
	return indexOptionMarket{riskFree: p.riskFree, dividendYield: p.dividendYield, volatility: p.volatility}
}

func parseAG35(k func(string) string, _ string, s *usStatBandSpec) (*ag35Pricing, error) {
	if s.AG35Method == nil || *s.AG35Method != "carvm_umv" {
		return nil, fmt.Errorf("%s: give carvm_umv; MVRM, BSPM and EDIM are not supported", k("ag35_method"))
	}
	f := s.AG35Pricing
	if f == nil || f.RiskFree == nil || f.Volatility == nil {
		return nil, yamlx.Missing(k("ag35_pricing"), "risk_free and volatility (annual decimals)")
	}
	p := &ag35Pricing{riskFree: *f.RiskFree, volatility: *f.Volatility, gridPoints: 64, integrationPoints: 32}
	if f.DividendYield != nil {
		p.dividendYield = *f.DividendYield
	}
	if f.GridPoints != nil {
		p.gridPoints = *f.GridPoints
	}
	if f.IntegrationPoints != nil {
		p.integrationPoints = *f.IntegrationPoints
	}
	for name, x := range map[string]float64{"risk_free": p.riskFree, "volatility": p.volatility, "dividend_yield": p.dividendYield} {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, fmt.Errorf("%s.%s: must be finite", k("ag35_pricing"), name)
		}
	}
	if err := errors.Join(yamlx.AboveMinusOne(k("ag35_pricing.risk_free"), p.riskFree), yamlx.NonNegative(k("ag35_pricing.volatility"), p.volatility), yamlx.Unit(k("ag35_pricing.dividend_yield"), p.dividendYield)); err != nil {
		return nil, err
	}
	if p.dividendYield >= 1 || p.volatility > 5 {
		return nil, fmt.Errorf("%s: volatility is limited to 5 and dividend_yield must be less than 1", k("ag35_pricing"))
	}
	if p.gridPoints < 16 || p.gridPoints > 2048 {
		return nil, fmt.Errorf("%s.grid_points: give 16 to 2048 points", k("ag35_pricing"))
	}
	if p.integrationPoints < 8 || p.integrationPoints > 256 {
		return nil, fmt.Errorf("%s.integration_points: give 8 to 256 cells", k("ag35_pricing"))
	}

	return p, nil
}

// WantsIndexedValuation opts into the projection's indexed contract snapshot.
func (u *USStat) WantsIndexedValuation() bool {
	_, ok := usStatMethods[u.product].(usStatIndexedCARVM)
	return ok
}
func (b *Basis) WantsIndexedValuation() bool {
	r, ok := b.ReserveBasis.(interface{ WantsIndexedValuation() bool })
	return ok && r.WantsIndexedValuation()
}

type usStatIndexedCARVM struct{ usStatCARVM }

func (usStatIndexedCARVM) label(pb *usStatPolicyBasis) string {
	return "US statutory CARVM (AG33 / AG35 CARVM-UMV, annual valuation / monthly interpolation, not vetted; band " + pb.band.name + pb.strategies.words + pb.indexedMinimum + pb.indexedAggregate + pb.mva + ")"
}

func (usStatIndexedCARVM) fillReserves(sum *projection.Summary, pb *usStatPolicyBasis, cf *projection.CashFlows) (float64, error) {
	d := sum.Deferred
	if d.FIA == nil || cf.FIA == nil {
		return 0, errors.New("AG35 needs the indexed annuity contract and strategy projection")
	}
	fia := d.FIA
	fund, err := newCARVMIndexedFund(sum, cf, pb)
	if err != nil {
		return 0, err
	}

	// Resolve the same shared annuity contract through the FDA setup. Indexed
	// guarantees replace its account projection below, not its mortality or rates.
	clone := *sum
	clone.Deferred.Terms = indexedCARVMContract(fia)
	clone.Deferred.Terms.Crediting.GuaranteeMonths = fund.guaranteeMonths()
	p, err := newCARVMPolicy(&clone, pb.band)
	if err != nil {
		return 0, err
	}
	p.observeProjection(pb, cf)
	// Current cash uses the projection's charge schedule. The band can elect
	// the ending policy year's charge for future integrated streams.
	currentCashPolicy := p
	if clone.Deferred.Terms.MVA != nil && p.band.chargeEnding {
		current := *p
		band := *p.band
		band.chargeEnding = false
		current.band = &band
		currentCashPolicy = &current
	}
	if p.pwShare > 0 && p.mcv != nil {
		pb.indexedMinimum = "; minimum value reduced pro-rata for withdrawals"
	}
	stream, duration := cf.CARVMColumns()
	n := len(cf.Reserves)
	start := sum.ModelPoint.DurationMonths
	mcvEnd := cf.MinimumCashValueEOM()
	if p.mcv != nil && len(mcvEnd) < n {
		return 0, errors.New("AG35: missing projected minimum cash values")
	}
	value := func(t int, av, mcv, cash float64) (carvmValue, error) {
		k := start + t
		return p.valueGLWB(k, glwbPoint{av: av, mcv: mcv, cash: cash}, func(part *carvmPolicy, point glwbPoint) (carvmValue, error) {
			if clone.Deferred.Terms.MVA != nil && !point.pool {
				point.cash = currentCashPolicy.cashValue(point.av, point.mcv, k)
			}
			v, err := fund.value(part, t, point.av, point.mcv, point.cash)
			if err != nil || part == p || (t > 0 && len(p.glwb) == 1) {
				return v, err
			}
			return part.valuationAnnuitization(k, point.av, v)
		})
	}
	if n == 0 || len(cf.InForce) == 0 || cf.InForce[0] <= 0 {
		return 0, nil
	}
	// Retain exact prices at the initial point, policy anniversaries, and
	// terminal live point. Do not interpolate toward a zero caused by extinction.
	last := n
	for last > 0 && inForceAtEnd(cf, last-1) <= 0 {
		last--
	}
	values, err := ag35AnnualValues(start, last, func(t int) (carvmValue, error) {
		if t == 0 {
			m, _ := cf.MinimumCashValueOpening()
			return value(0, cf.AccountValueBOM[0]/cf.InForce[0], m, sum.OpeningCashValue/cf.InForce[0])
		}
		staying := inForceAtEnd(cf, t-1)
		m := 0.0
		if p.mcv != nil {
			m = mcvEnd[t-1]
		}
		return value(t, cf.AccountValue[t-1]/staying, m, cf.CashValueEOM[t-1])
	})
	if err != nil {
		return 0, err
	}
	for t := 0; t < n; t++ {
		stream[t], duration[t], cf.Reserves[t] = 0, 0, 0
		staying := inForceAtEnd(cf, t)
		if staying <= 0 {
			continue
		}
		v, err := p.valuationAnnuitization(start+t+1, cf.AccountValue[t]/staying, values[t+1])
		if err != nil {
			return 0, err
		}
		if clone.Deferred.Terms.MVA != nil {
			// The cash value payable there, with that point's own
			// adjustment (the deferred annuity's floor, cashFloor).
			mcv := 0.0
			if p.mcv != nil {
				mcv = mcvEnd[t]
			}
			v = p.cashFloor(v, t, start+t+1, mcv)
		} else if cash := cf.CashValueEOM[t]; cash > v.reserve {
			v = carvmValue{reserve: cash, binding: projection.CARVMCashValue, years: float64(start+t+1) / 12}
		}
		floor := p.expenseFloor(cf.AccountValue[t]/staying, kernelResult{reserve: v.reserve, binding: v.binding})
		if floor.reserve > v.reserve {
			v = carvmValue{reserve: floor.reserve, binding: floor.binding, years: float64(start+t+1) / 12}
		}
		cf.Reserves[t] = staying * v.reserve
		stream[t], duration[t] = float64(v.binding), v.years
	}
	opening, err := p.valuationAnnuitization(start, cf.AccountValueBOM[0]/cf.InForce[0], values[0])
	if err != nil {
		return 0, err
	}
	if clone.Deferred.Terms.MVA != nil {
		m, _ := cf.MinimumCashValueOpening()
		opening = p.cashFloor(opening, -1, start, m)
	}
	return cf.InForce[0] * opening.reserve, nil
}

// indexedCARVMContract gives the shared CARVM hooks the indexed contract's
// surrender and rider terms. With no reference rate the projection takes
// no adjustment, so its reserve uses the same contract reading.
func indexedCARVMContract(fia *assumptions.PolicyFIA) *assumptions.PolicyAccountValue {
	var mva *assumptions.AVMarketValueAdjustment
	if fia.MVA != nil && fia.MVA.ReferenceRate != nil {
		mva = fia.MVA
	}
	return &assumptions.PolicyAccountValue{
		AccountValue: &assumptions.AccountValue{ContractTerms: fia.ContractTerms},
		Terms:        fia.Terms, SurrenderCharge: fia.SurrenderCharge, FreeWithdrawal: fia.FreeWithdrawal,
		GLWB: fia.GLWB, MVA: mva,
	}
}

// ag35AnnualValues prices annual anchors and interpolates per-policy values.
// Only exact anchors have an identified binding stream/election duration.
func ag35AnnualValues(start, n int, price func(int) (carvmValue, error)) ([]carvmValue, error) {
	values := make([]carvmValue, n+1)
	opening, err := price(0)
	if err != nil {
		return nil, err
	}
	values[0] = opening
	left := 0
	for left < n {
		right := min(left+12-(start+left)%12, n)
		v, err := price(right)
		if err != nil {
			return nil, err
		}
		values[right] = v
		for t := left + 1; t < right; t++ {
			w := float64(t-left) / float64(right-left)
			values[t].reserve = values[left].reserve*(1-w) + v.reserve*w
		}
		left = right
	}
	return values, nil
}

// indexedCredit uses contractual parameters; after the current term a
// renewal's guaranteed parameter replaces the experience budget solve.
func indexedCredit(s *assumptions.PolicyFIAStrategy, py int, r float64, current *float64) float64 {
	cp, par, spread := s.Cap.AtOr(py, 0), s.Participation.AtOr(py, 1), s.Spread.AtOr(py, 0)
	if s.Renewal != nil {
		x := s.Renewal.Guaranteed
		if current != nil {
			x = *current
		}
		switch s.Renewal.Solve {
		case assumptions.SolveCap:
			cp = x
		case assumptions.SolveParticipation:
			par = x
		case assumptions.SolveSpread:
			spread = x
		}
	} else if current != nil {
		switch s.Method {
		case assumptions.FIACap:
			cp = *current
		case assumptions.FIAParticipation:
			par = *current
		case assumptions.FIASpread:
			spread = *current
		}
	}
	credit := s.Floor
	switch {
	case s.Method.Formula():
		x := par*r - spread
		if s.SpreadFirst {
			x = par * (r - spread)
		}
		credit = max(s.Floor, x)
		if len(s.Cap) > 0 || s.Method == assumptions.FIACap {
			credit = min(cp, credit)
		}
	case s.Method == assumptions.FIATrigger:
		x := s.TriggerRate.AtOr(py, 0)
		if current != nil {
			x = *current
		}
		if r >= s.TriggerLevel {
			credit = max(s.Floor, x)
		}
	case s.Method == assumptions.FIASpecified:
		x := s.Credit.AtOr(py, 0)
		if current != nil {
			x = *current
		}
		credit = max(s.Floor, x)
	}
	return credit * s.CreditMultiplier.AtOr(py, 1)
}

// indexedStreams prices the annual integrated streams used for interpolation.
// UC shares the existing grid/result calculation through indexedValueWith.
func (p *carvmPolicy) indexedStreams(k int, av, mcv, cash float64, s *assumptions.PolicyFIAStrategy, it ag35Term, progress float64, current *float64, pricing *ag35Pricing) (carvmValue, error) {
	return p.indexedValueWith(k, av, mcv, cash, s, it, progress, current, pricing, nil)
}

// indexedResult is the reserve per policy k policy months after issue on
// account value av per policy, from the indexed fund's grid g: the greatest
// stream, the expense allowance floor.
func (p *carvmPolicy) indexedResult(k int, av float64, g *grid) (carvmValue, error) {
	r, err := p.streamValue(g, k)
	if err != nil {
		return carvmValue{}, err
	}
	r = p.expenseFloor(av, r)
	if math.IsNaN(r.reserve) || math.IsInf(r.reserve, 0) {
		return carvmValue{}, errors.New("AG35 option valuation produced a non-finite reserve; check pricing assumptions")
	}
	return carvmValue{r.reserve, r.binding, float64(k)/12 + g.yrs[r.t]}, nil
}

// valuationAnnuitization tests the same purchase election as later anniversaries.
// Apply it after annual interpolation so it changes exact election dates only.
func (p *carvmPolicy) valuationAnnuitization(k int, av float64, v carvmValue) (carvmValue, error) {
	if k%12 != 0 || p.purchase == nil || k/12 >= len(p.q) || (p.maturityMonths > 0 && k >= p.maturityMonths) {
		return v, nil
	}
	ratio, err := p.ratesHook().annuitizationDiscount(p, k/12, 0)
	if err != nil {
		return carvmValue{}, err
	}
	if ann := av * ratio; ann > v.reserve || (ann == v.reserve && v.binding != projection.CARVMCashValue) {
		return carvmValue{reserve: ann, binding: projection.CARVMAnnuitization, years: float64(k) / 12}, nil
	}
	return v, nil
}
