package reserves

// PRODUCT: FDA (flexible and single premium fixed deferred annuities, the
// CARVM method, us_stat_carvm.go).
// VALUATION BASIS: Legacy us_stat CARVM, AG33 integrated benefit streams, on
// the change-in-fund basis (annuity_rate_basis: change_in_fund): the
// valuation rates hook's change-in-fund rates.
// REGULATORY REGIME: US statutory; not vetted. These calculations have not been vetted. Do not rely on them for valuation reporting.
// The readings below and the simplifications listed in us_stat_carvm.go
// are to review.
//
// The standard valuation law's change-in-fund basis values each change in
// the fund at the valuation rate of the calendar year it was made (A-820
// section 4b; AG 33 section 5: elected for the whole contract, all streams).
// The fund at the valuation date is split into its deposit years' parts by
// the line's fund by deposit year (projection/depositfund.go,
// AccountValueTerms.FundByDepositYear); a policy with none has its whole
// fund from its issue year. Each part takes its year's rates on the band's
// rate formula or table, by plan type and guarantee duration as the
// issue-year basis does (yearBenefitRates, yearAnnuitizationRate): on the
// annuity formula with the change-in-fund weights (the formula's own
// change-in-fund add-on and reference rate, AnnuityRateInput.Basis); on a
// rate table its issue_year column read as the deposit year; a fixed rate
// is the same for every part.
//
// Each part is valued along each of the contract's streams at its own rates
// and the parts are added before the greatest present value is taken: one
// stream binds for the whole contract. The streams are the contract's,
// guaranteed forward from the fund to date with no future premiums (money
// deposited after the valuation date is not in the reserve, as on the
// issue-year basis).
//
// Readings (each the one that changes least; to be confirmed,
// the open questions list, UC2f):
//   - Every benefit of a stream, withdrawals included, is paid out of the
//     parts in proportion to their shares of the fund (the reference notes
//     give no other rule), and each part's share holds along the stream
//     (one guaranteed crediting rate for the whole fund). A stream's value
//     is then each benefit discounted on the share-weighted discount factor
//     of the parts, which is what this hook fills (discount, partDiscount,
//     annuitizationDiscount). The minimum cash value floor and a fixed
//     dollar free amount are split in proportion like every other benefit.
//   - A GLWB income stream's lifetime payments past the last grid point are
//     converted to a value there at each part's own Plan A rate, then
//     discounted at it (the December 2, 2026 owner decision, group 143).
//   - The annuitization rate of a part elected y policy years after issue
//     takes the guarantee duration from issue to the election, as on the
//     issue-year basis, not from the part's deposit.
//   - The minimum cash value's unknown future redetermination (AG41) reads
//     the issue year's surrender rate on the change-in-fund basis
//     (minimumRate).
//   - Indexed options accumulate at the rate of each deposit year. Parts
//     are combined as present values before testing the common stream.

import "math"

// newChangeInFundRates is a policy's change-in-fund rates: one part, its
// year's rates alone; several, their share-weighted blend.
func newChangeInFundRates(p *carvmPolicy) (carvmRates, error) {
	shares := p.mp.AccountValue.FundByDepositYear.SharesOf()
	if len(shares) <= 1 {
		year := p.issueYear // blank: the whole fund from the issue year
		if len(shares) == 1 {
			year = shares[0].Year
		}
		return depositYearRates{year: year}, nil
	}
	r := &changeInFundRates{parts: make([]cifPart, len(shares))}
	for i, s := range shares {
		q := *p
		q.rates = depositYearRates{year: s.Year}
		q.annRate, q.annRatio = map[int]float64{}, map[int]float64{}
		var err error
		if q.iC, q.iA, err = q.rates.benefitRates(&q); err != nil {
			return nil, err
		}
		r.parts[i] = cifPart{share: s.Share, p: &q}
	}
	return r, nil
}

// depositYearRates values all of a fund on the change-in-fund rates of one
// year; the rest is the issue-year hook's, on the policy's own rates.
type depositYearRates struct {
	issueYearRates
	year int
}

func (r depositYearRates) benefitRates(p *carvmPolicy) (iC, iA float64, err error) {
	return yearBenefitRates(p, r.year, ChangeInFundBasis)
}

func (r depositYearRates) annuitizationRate(p *carvmPolicy, y int) (float64, error) {
	return yearAnnuitizationRate(p, y, r.year, ChangeInFundBasis)
}

// changeInFundRates values a fund of several deposit years' parts, each on
// its own policy set-up p (the contract's, with its year's rates).
type changeInFundRates struct {
	depositYearRates // the issue year's: benefitRates, annuitizationRate, minimumRate
	parts            []cifPart
	dC, dA, d        []float64 // the blends being added up
}

// cifPart is one deposit year's part of the fund: its share and the
// contract's set-up on its year's rates.
type cifPart struct {
	share float64
	p     *carvmPolicy
}

func (r *changeInFundRates) benefitRates(p *carvmPolicy) (iC, iA float64, err error) {
	return yearBenefitRates(p, p.issueYear, ChangeInFundBasis)
}

func (r *changeInFundRates) annuitizationRate(p *carvmPolicy, y int) (float64, error) {
	return yearAnnuitizationRate(p, y, p.issueYear, ChangeInFundBasis)
}

// annuitizationDiscount is the parts' share-weighted factor ratio times
// discount, each part on its own annuitization rate.
func (r *changeInFundRates) annuitizationDiscount(_ *carvmPolicy, y int, years float64) (float64, error) {
	sum := 0.0
	for _, c := range r.parts {
		d, err := c.p.ratesHook().annuitizationDiscount(c.p, y, years)
		if err != nil {
			return 0, err
		}
		sum += c.share * d
	}
	return sum, nil
}

// discount fills the grid's discount factors with the parts' share-weighted
// factors, each part's on its own rates.
func (r *changeInFundRates) discount(_ *carvmPolicy, g *grid) {
	r.dC, r.dA = zeroed(r.dC, g.n), zeroed(r.dA, g.n)
	for _, c := range r.parts {
		c.p.ratesHook().discount(c.p, g)
		for j := 0; j < g.n; j++ {
			r.dC[j] += c.share * g.dC[j]
			r.dA[j] += c.share * g.dA[j]
		}
	}
	copy(g.dC, r.dC)
	copy(g.dA, r.dA)
}

// partDiscount fills an extra stream part's discount factors with the
// parts' share-weighted factors; called after discount.
func (r *changeInFundRates) partDiscount(_ *carvmPolicy, g *grid, part *carvmStreamPart) error {
	r.d = zeroed(r.d, g.n)
	for _, c := range r.parts {
		if err := c.p.ratesHook().partDiscount(c.p, g, part); err != nil {
			return err
		}
		for j := 0; j < g.n; j++ {
			r.d[j] += c.share * part.d[j]
		}
	}
	copy(part.d, r.d)
	return nil
}

func (r *changeInFundRates) updatedValue(_ *carvmPolicy, b carvmBenefit, floor, excess, t, riskFree float64) float64 {
	if excess == 0 {
		return floor
	}
	present, blendedDiscount := 0.0, 0.0
	for _, c := range r.parts {
		rate := c.p.iC
		if b == carvmDeathBenefit {
			rate = c.p.iA
		}
		d := c.share * math.Pow(1+rate, -t)
		present += d * c.p.ratesHook().updatedValue(c.p, b, floor, excess, t, riskFree)
		blendedDiscount += d
	}
	// The stream kernel will apply the blended discount to this amount.
	return present / blendedDiscount
}

func (r *changeInFundRates) updatedAnnuitization(_ *carvmPolicy, y int, _, ratio, floor, excess, t, riskFree float64) (float64, error) {
	if ratio == 0 {
		return 0, nil
	}
	present := 0.0
	for _, c := range r.parts {
		rate, ratio, err := c.p.annuitization(y)
		if err != nil {
			return 0, err
		}
		v, err := c.p.ratesHook().updatedAnnuitization(c.p, y, rate, ratio, floor, excess, t, riskFree)
		if err != nil {
			return 0, err
		}
		present += c.share * v
	}
	return present, nil
}

// zeroed is xs at length n, every value 0.
func zeroed(xs []float64, n int) []float64 {
	if cap(xs) < n {
		return make([]float64, n)
	}
	xs = xs[:n]
	clear(xs)
	return xs
}

// ChangeInFund reports whether the basis, bound to its line's product,
// values a band on the change-in-fund basis (the runner's note on the
// records with no fund by deposit year).
func (b *Basis) ChangeInFund() bool {
	if b == nil {
		return false
	}
	u, ok := b.ReserveBasis.(*USStat)
	if !ok || u.product == "" {
		return false
	}
	for i := range u.basis.products[u.product] {
		if c := u.basis.products[u.product][i].carvm; c != nil && c.rateBand.changeInFund {
			return true
		}
	}
	return false
}
