package projection

// What a reserve basis that values a fixed deferred annuity's guarantees
// (the us_stat CARVM method, reserves/us_stat_carvm.go) reads of a policy
// after its projection: the contract terms (Summary.Deferred), the minimum
// cash value per policy at the valuation date and at each month-end of the
// projection (CashFlows.MinimumCashValueOpening, MinimumCashValueEOM), and
// the minimum stepped forward with no further premiums (MinimumForward), on
// the same GuaranteedMinimum the projection uses. Nothing here changes the
// projection; a line without such a reserve basis reads none of it.

import (
	"errors"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
)

// DeferredValuation is a deferred annuity's contract as projected,
// for a reserve basis that values its guarantees: the policy's account
// value terms and the run's cash flow timing. Terms holds an FDA contract;
// FIA holds an indexed contract when its reserve basis requests it.
type DeferredValuation struct {
	// IndexProgress returns a point-to-point strategy's return from the
	// current term's start to projection month m (0 is opening). It reads
	// observed history only, never future scenario levels.
	IndexProgress        func(strategy, m int) (float64, error)              `json:"-" yaml:"-"`
	IndexAverageProgress func(strategy, m int) (IndexAverageProgress, error) `json:"-" yaml:"-"`
	GLWB                 []GLWBValuationPool                                 `json:"-" yaml:"-"`
	IndexTerms           []IndexTerms
	FIA                  *assumptions.PolicyFIA // indexed contract, instead of Terms
	Terms                *assumptions.PolicyAccountValue
	Timing               float64
	MaturityAge          int // the policy's maturity age; 0: none
}

// MinimumCashValueOpening is a deferred annuity's guaranteed minimum cash
// value per policy at the valuation date, and whether its terms have one:
// the cash value projection's opening value. Read it right after the
// policy's projection (the reserve basis is), before the next contract.
func (c *CashFlows) MinimumCashValueOpening() (float64, bool) {
	if c.cvs == nil {
		return 0, false
	}
	v, ok := c.cvs.opening.ctx.values[fdaMinimum]
	if !ok || len(v) == 0 {
		return 0, false
	}
	return v[0], true
}

// MinimumCashValueEOM is a deferred annuity's guaranteed minimum cash value
// per policy at the end of each projection month (grown to the month-end,
// with no flow of the next month), or nil when its terms have none. It
// shares the cash value scratch's array: read it right after the policy's
// projection, before the next contract, and do not change it.
func (c *CashFlows) MinimumCashValueEOM() []float64 {
	if c.cvs == nil {
		return nil
	}
	return c.cvs.end.ctx.values[fdaMinimum]
}

// DeferredDeclaredRates is the fixed deferred account's declarations for
// each coverage month, including the extra month after the projection ends.
// Read the shared scratch immediately after projection and do not change it.
func (c *CashFlows) DeferredDeclaredRates() []float64 {
	if c.cvs == nil || len(c.cvs.flows.Accounts) == 0 {
		return nil
	}
	return c.cvs.flows.Accounts[0].declared
}

// MinimumForward steps a deferred annuity's guaranteed minimum cash value
// forward a policy month at a time with no premium, as the projection's
// GuaranteedMinimum does (its rate, redetermination, fee timing): what a
// reserve basis projecting the guaranteed values reads.
type MinimumForward struct {
	s                      gmcvStep
	initial                gmcvStep
	valuation              bool
	knownRate, unknownRate float64
	unknownMonth           int
}

// NewMinimumForward is the minimum of contract terms for the policy mp at
// the run's cash flow timing tau; an error when the terms have no minimum.
func NewMinimumForward(terms *assumptions.PolicyContractTerms, mp *ModelPoint, tau float64) (*MinimumForward, error) {
	if terms.MinimumCashValue.PremiumPct == 0 {
		return nil, errors.New("the contract has no minimum cash value")
	}
	g := minimumOf(terms)
	m := &MinimumForward{}
	if err := g.initStep(&m.s, tau, mp); err != nil {
		return nil, err
	}
	m.initial = m.s
	return m, nil
}

// ForValuation projects an unknown future Model 805 redetermination under
// AG41: NI = min(max(valuation rate, current nonforfeiture rate), 3%).
// Historical rates through policy month k remain known; future scenario
// CMT observations and the indexed offset are not used. Fixed rates hold.
func (m *MinimumForward) ForValuation(k int, valuationRate float64) *MinimumForward {
	if m == nil {
		return nil
	}
	if m.initial.m == nil {
		return m.At(k)
	}
	s := m.initial
	s.redetermine(k)
	rate := math.Pow(s.growTo*s.growAfter, 12) - 1
	every := s.every * 12
	return &MinimumForward{initial: s, valuation: true, knownRate: rate, unknownRate: min(max(valuationRate, rate), 0.03), unknownMonth: (k/every + 1) * every}
}

// At returns independent advancement state at policy month pm, restored from
// the original issue rate and then redetermined through pm. In gmcvStep all
// mutable rates, period and fee arrays are values; its pointer refers only to
// the resolved Model805 input tables, which Month reads without mutation.
// A nil minimum stays nil.
func (m *MinimumForward) At(pm int) *MinimumForward {
	if m == nil {
		return nil
	}
	out := *m
	if out.valuation {
		return &out
	}
	out.s = m.initial
	if out.s.m != nil {
		out.s.redetermine(pm)
	}
	return &out
}

// Month is the minimum at the end of policy month pm (0 = the issue month)
// from v at its start, with no premium and a withdrawal w per policy at τ,
// taken dollar for dollar (the projection's default reduction).
func (m *MinimumForward) Month(v float64, pm int, w float64) float64 {
	if m.valuation {
		s := m.initial
		s.m = nil
		rate := m.knownRate
		if pm >= m.unknownMonth {
			rate = m.unknownRate
		}
		s.setRate(rate)
		_, end := s.close(s.open(v, 0, pm)-w, pm)
		return end
	}
	if m.s.m != nil && pm/12/m.s.every < m.s.period {
		m.s = m.initial
	}
	_, end := m.s.close(m.s.open(v, 0, pm)-w, pm)
	return end
}

// CARVMBinding is the stream that binds a CARVM reserve (CARVMFlows.Stream).
type CARVMBinding int

// The binding streams; 0 is none (no policy in force).
const (
	CARVMCashValue               CARVMBinding = 1 + iota // the cash value now
	CARVMSurrender                                       // deaths, then surrender at the duration
	CARVMAnnuitization                                   // deaths, then annuitization at the duration
	CARVMWithdrawal                                      // free partial withdrawals, then surrender at the duration
	CARVMExpenseFloor                                    // the fund less the expense allowance (expense_allowance_floor_pct)
	CARVMWithdrawalAnnuitization                         // free partial withdrawals, then annuitization
	CARVMMaturity                                        // deaths, then mandatory maturity without surrender charges
	CARVMIncome                                          // a GLWB rider's lifetime income from the duration (not vetted)
)

// String is the binding stream's name in the output.
func (b CARVMBinding) String() string {
	switch b {
	case CARVMCashValue:
		return "cash_value"
	case CARVMSurrender:
		return "surrender"
	case CARVMAnnuitization:
		return "annuitization"
	case CARVMWithdrawal:
		return "withdrawal"
	case CARVMWithdrawalAnnuitization:
		return "withdrawal_annuitization"
	case CARVMExpenseFloor:
		return "expense_floor"
	case CARVMMaturity:
		return "maturity"
	case CARVMIncome:
		return "income"
	}
	return ""
}

// CARVMFlows are the binding stream of a us_stat CARVM reserve at the end
// of each projection month: the stream (a CARVMBinding; 0 with no policy in
// force) and the policy years from issue at which it takes its benefit.
// Only a line on that reserve has them (CashFlows.CARVM): they are made by
// CARVMColumns for the policy it values, so no other line allocates them.
type CARVMFlows struct {
	Stream, Duration []float64
}

// carvmFlowCols are CARVMFlows' monthly columns.
var carvmFlowCols = colSet[CARVMFlows]{
	{"Stream", func(f *CARVMFlows) *[]float64 { return &f.Stream }, nil},
	{"Duration", func(f *CARVMFlows) *[]float64 { return &f.Duration }, nil},
}

func (f *CARVMFlows) clone() *CARVMFlows { return cloneFlows(f, carvmFlowCols) }

// CARVMColumns makes the policy's binding stream columns (CashFlows.CARVM,
// set to nil at the start of each policy's projection) and returns them,
// for the reserve basis to fill.
func (c *CashFlows) CARVMColumns() (stream, duration []float64) {
	c.CARVM = &CARVMFlows{}
	carvmFlowCols.alloc(c.CARVM, len(c.Reserves))
	return c.CARVM.Stream, c.CARVM.Duration
}
