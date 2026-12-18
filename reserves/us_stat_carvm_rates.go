package reserves

// PRODUCT: FDA and FIA (the CARVM and AG35 methods, us_stat_carvm.go and
// us_stat_ag35.go).
// VALUATION BASIS: Legacy us_stat CARVM, AG33 integrated benefit streams:
// the valuation rates hook.
// REGULATORY REGIME: US statutory; not vetted. These calculations have not been vetted. Do not rely on them for valuation reporting.
// The simplifications to review are listed in us_stat_carvm.go.
//
// The valuation rates say which rate values a benefit: today the contract's
// issue year basis (annuity_rate_basis: issue_year), the surrender rate for
// surrenders and withdrawals at the contract's guarantee duration (the band
// rate, and so the plan type, the surrender value hook names), the
// Plan A rate for deaths and, by the election's duration from issue, for
// annuitization; the surrender rate for the minimum cash value's unknown
// future redetermination (AG41); and on an indexed contract the same rates
// accumulate each benefit's option value (AG35 updated market values). On
// the change-in-fund basis (annuity_rate_basis: change_in_fund) each deposit
// year's part of the fund is valued on that year's rates
// (us_stat_carvm_cif.go, not vetted: see its header).

import (
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// carvmRates is the valuation rates hook of a policy's CARVM set-up.
type carvmRates interface {
	// benefitRates are the policy's surrender rate iC (surrenders and
	// withdrawals) and death rate iA.
	benefitRates(p *carvmPolicy) (iC, iA float64, err error)
	// annuitizationRate is the rate of an annuitization elected y policy
	// years after issue.
	annuitizationRate(p *carvmPolicy, y int) (float64, error)
	// annuitizationDiscount is the value at the valuation point of 1 of
	// fund applied to an annuitization elected y policy years after issue,
	// years after the valuation point: the factor ratio times the discount.
	annuitizationDiscount(p *carvmPolicy, y int, years float64) (float64, error)
	// discount fills the grid's discount factors from the valuation point
	// to each grid point, for surrender benefits (g.dC) and deaths (g.dA).
	discount(p *carvmPolicy, g *grid)
	// partDiscount fills the discount factors from the valuation point to
	// each grid point of a part of an extra stream (part.d), by the plan
	// type it is valued on; called after discount.
	partDiscount(p *carvmPolicy, g *grid, part *carvmStreamPart) error
	// minimumRate is the valuation rate the minimum cash value's unknown
	// future redetermination reads (AG41, MinimumForward.ForValuation).
	minimumRate(p *carvmPolicy) float64
	// updatedValue is an indexed benefit b at a grid point t years after
	// the valuation point on updated market values: its floor plus the
	// option value excess above it, priced at the valuation point on the
	// risk-free rate, accumulated at the benefit's valuation rate. The
	// kernel then discounts it (discount).
	updatedValue(p *carvmPolicy, b carvmBenefit, floor, excess, t, riskFree float64) float64
	// updatedAnnuitization is an indexed annuitization elected y policy
	// years after issue, t years after the valuation point, discounted to
	// the valuation point: floor plus the excess accumulated at the
	// election's rate, times the factor ratio and the discount. rate and
	// ratio are the election's (p.annuitization); ratio 0 is no
	// annuitization at that point.
	updatedAnnuitization(p *carvmPolicy, y int, rate, ratio, floor, excess, t, riskFree float64) (float64, error)
}

// carvmBenefit is the kind of benefit a valuation rate values.
type carvmBenefit int

const (
	carvmSurrenderBenefit carvmBenefit = iota // surrenders and withdrawals: the surrender rate
	carvmDeathBenefit                         // deaths: the death rate
)

// carvmRateBand is a band's valuation rate options beyond the rates
// themselves: annuity_rate_basis.
type carvmRateBand struct {
	// changeInFund: the change-in-fund basis, each deposit year's part of
	// the fund on that year's rates (us_stat_carvm_cif.go).
	changeInFund bool
}

// parseCARVMRateBand reads a band's annuity_rate_basis.
func parseCARVMRateBand(k func(string) string, s *usStatBandSpec) (carvmRateBand, []error) {
	b, err := yamlx.Choice(k("annuity_rate_basis"), *s.AnnuityRateBasis, string(IssueYearBasis), string(ChangeInFundBasis))
	if err != nil {
		return carvmRateBand{}, []error{err}
	}
	return carvmRateBand{changeInFund: b == string(ChangeInFundBasis)}, nil
}

// newCARVMRates is a policy's valuation rates hook: the issue year's rates,
// or on the change-in-fund basis its deposit years' (newChangeInFundRates).
func newCARVMRates(p *carvmPolicy) (carvmRates, error) {
	if p.band.rateBand.changeInFund {
		return newChangeInFundRates(p)
	}
	return issueYearRates{}, nil
}

// issueYearRates is today's valuation rates: every benefit on the rates of
// the contract's issue year.
type issueYearRates struct{}

func (issueYearRates) benefitRates(p *carvmPolicy) (iC, iA float64, err error) {
	return yearBenefitRates(p, p.issueYear, IssueYearBasis)
}

func (issueYearRates) annuitizationRate(p *carvmPolicy, y int) (float64, error) {
	return yearAnnuitizationRate(p, y, p.issueYear, IssueYearBasis)
}

// yearBenefitRates are the surrender rate iC and death rate iA of money
// valued on year's rates on an annuity basis (the issue year on the
// issue-year basis).
func yearBenefitRates(p *carvmPolicy, year int, basis AnnuityBasis) (iC, iA float64, err error) {
	c, band := p.band, p.table
	guaranteeYears := (p.guaranteeMonths + 11) / 12
	if c.guaranteeYearsSet {
		guaranteeYears = c.guaranteeYears
	}
	if iC, err = carvmRateOn(p.surrenderHook().surrenderRate(p), year, guaranteeYears, p.futureGuarantee, basis); err != nil {
		return 0, 0, fmt.Errorf("band %s surrender_rate: %w", band.name, err)
	}
	if iA, err = carvmRateOn(c.planA, year, 0, p.futureGuarantee, basis); err != nil {
		return 0, 0, fmt.Errorf("band %s plan_a_rate: %w", band.name, err)
	}
	if c.deathAtSurrender {
		iA = iC
	}
	return iC, iA, nil
}

// yearAnnuitizationRate is the rate of an annuitization elected y policy
// years after issue of money valued on year's rates on an annuity basis.
func yearAnnuitizationRate(p *carvmPolicy, y, year int, basis AnnuityBasis) (float64, error) {
	rate, err := carvmRateOn(p.band.planA, year, y, p.futureGuarantee, basis)
	if err != nil {
		return 0, fmt.Errorf("band %s plan_a_rate: %w", p.table.name, err)
	}
	return rate, nil
}

func (issueYearRates) annuitizationDiscount(p *carvmPolicy, y int, years float64) (float64, error) {
	rate, ratio, err := p.annuitization(y)
	if err != nil {
		return 0, err
	}
	return ratio * math.Pow(1+rate, -years), nil
}

func (issueYearRates) discount(p *carvmPolicy, g *grid) {
	g.discountAt(p.iC, p.iA)
}

// partDiscount: a part valued as the contract's withdrawals takes the
// surrender discount; a part valued as a life annuity the Plan A rate for
// the years from issue to its first payment.
func (issueYearRates) partDiscount(p *carvmPolicy, g *grid, part *carvmStreamPart) error {
	if len(part.d) < g.n {
		part.d = make([]float64, g.n)
	}
	if !part.planA {
		copy(part.d, g.dC)
		return nil
	}
	rate, err := p.ratesHook().annuitizationRate(p, part.electionYear)
	if err != nil {
		return err
	}
	for j := 0; j < g.n; j++ {
		part.d[j] = math.Pow(1+rate, -g.yrs[j])
	}
	if part.tail != nil {
		part.d[g.n-1] *= annuityDueOn(part.tail, rate) - 1
	}
	return nil
}

func (issueYearRates) minimumRate(p *carvmPolicy) float64 { return p.iC }

func (issueYearRates) updatedValue(p *carvmPolicy, b carvmBenefit, floor, excess, t, riskFree float64) float64 {
	rate := p.iC
	if b == carvmDeathBenefit {
		rate = p.iA
	}
	return floor + excess*math.Pow((1+rate)/(1+riskFree), t)
}

func (issueYearRates) updatedAnnuitization(p *carvmPolicy, y int, rate, ratio, floor, excess, t, riskFree float64) (float64, error) {
	return (floor + excess*math.Pow((1+rate)/(1+riskFree), t)) * ratio * math.Pow(1+rate, -t), nil
}

// ratesHook is the policy's valuation rates hook (today's when unset).
func (p *carvmPolicy) ratesHook() carvmRates {
	if p.rates == nil {
		return issueYearRates{}
	}
	return p.rates
}
