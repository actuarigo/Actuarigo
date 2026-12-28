package compile

// IFRS 17's fulfillment cash flows (IF2b): the present value of each
// component of a projection's cash flows at each column's own timing, at a
// monthly discount curve with a spread, after the projection. The cash
// flows are the projection's own (an aggregate of a line's records, a
// group's, or one record's): nothing is projected again for another curve
// or another expense share (S7). Paragraph numbers are IFRS 17's.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The components of ifrs17_fcf, each a part of its step
// (<step>.<component>) with a PV and the path of its undiscounted monthly
// amounts (keptPathMonths); the step's own value is fcf_pv.
const (
	IFRS17Premiums            = "premiums"
	IFRS17Claims              = "claims"
	IFRS17InvestmentComponent = "investment_component"
	IFRS17Expenses            = "expenses"
	IFRS17Acquisition         = "acquisition"
	IFRS17NotAttributable     = "not_attributable"
	IFRS17Loans               = "loans"
	IFRS17Outflows            = "outflows"
	IFRS17FCFPV               = "fcf_pv"
	IFRS17CoverageUnitsFuture = "cu_future"
)

// IFRS17Components are ifrs17_fcf's parts, in order.
var IFRS17Components = []string{IFRS17Premiums, IFRS17Claims, IFRS17InvestmentComponent, IFRS17Expenses, IFRS17Acquisition,
	IFRS17NotAttributable, IFRS17Loans, IFRS17Outflows, IFRS17FCFPV, IFRS17CoverageUnitsFuture}

// IFRS17CUBands are the parts holding the future coverage units by band of
// time after the close (<step>.cu_band_<n>), each discounted as the
// coverage units are: within 1, 2, 3, 4 and 5 years, 5 to 10 years and
// over 10 years (the CSM's expected release, IFRS 17 109, P19's fixed
// bands). They add up to cu_future.
var IFRS17CUBands = []string{"cu_band_1", "cu_band_2", "cu_band_3", "cu_band_4", "cu_band_5", "cu_band_6", "cu_band_7"}

// IFRS17CUBandWords are the bands of IFRS17CUBands in words.
var IFRS17CUBandWords = []string{"Within 1 year", "1 to 2 years", "2 to 3 years", "3 to 4 years", "4 to 5 years", "5 to 10 years", "Over 10 years"}

// cuBand is the band (0 to 6) of the coverage units of month t (t from 0,
// the month after the close).
func cuBand(t int) int {
	switch {
	case t < 60:
		return t / 12
	case t < 120:
		return 5
	}
	return 6
}

// IFRS17PathMonths is how many months of a component's undiscounted
// amounts a part keeps when no close reads it as the period's expected
// amounts: the year after the close. A part the next close reads on its
// opening rung keeps every month of the projection (keptPathMonths), so a
// period of any length between the closes has its expected amounts.
const IFRS17PathMonths = 12

// IFRS17Basis is what values one aggregate's components: the line's
// attributable expense shares (D3), its investment component and coverage
// units (§2, §3) and whether coverage units are discounted (D14).
type IFRS17Basis struct {
	MaintenanceShare, AcquisitionShare float64
	InvestmentComponent, CoverageUnits string
	UndiscountedUnits                  bool
}

// IFRS17Values are an aggregate's components: each one's PV (CoverageUnits
// the sum of future coverage units, discounted unless undiscounted) and its
// undiscounted monthly path (Paths[component][i], month i+1 after the
// close; the coverage units' path under IFRS17CoverageUnitsFuture). Hedge
// is the PV of an indexed contract's hedge, left out of every component
// (§1.3): with it, the components and NotAttributable add up to the PV of
// the net cash flow (projection.Aggregate.PVNetAt). HasHedge and
// DeathNotSeparated say that the aggregate had a hedge, and deaths whose
// cash value the projection's totals do not carry.
type IFRS17Values struct {
	Premiums, Claims, InvestmentComponent, Expenses, Acquisition, NotAttributable, Loans float64
	CoverageUnits, Hedge                                                                 float64
	CUBands                                                                              [7]float64
	Paths                                                                                map[string][]float64
	HasHedge, DeathNotSeparated                                                          bool
	// Recovered are, by ceding line and then treaty, the PV of the
	// recoveries the treaty is expected to pay before non-performance
	// (IFRS17HeldFCF's claims at none): an underlying group's lines'
	// recovery shares (IF6a).
	Recovered map[string]map[string]float64
}

// Outflows are claims, investment components, expenses and acquisition.
func (v IFRS17Values) Outflows() float64 {
	return v.Claims + v.InvestmentComponent + v.Expenses + v.Acquisition
}

// FCF is the PV of the future cash flows: outflows less premiums, plus
// the net policy loan cash paid out (before the risk adjustment).
func (v IFRS17Values) FCF() float64 { return v.Outflows() - v.Premiums + v.Loans }

// Value is a component's value by name.
func (v IFRS17Values) Value(component string) float64 {
	switch component {
	case IFRS17Premiums:
		return v.Premiums
	case IFRS17Claims:
		return v.Claims
	case IFRS17InvestmentComponent:
		return v.InvestmentComponent
	case IFRS17Expenses:
		return v.Expenses
	case IFRS17Acquisition:
		return v.Acquisition
	case IFRS17NotAttributable:
		return v.NotAttributable
	case IFRS17Loans:
		return v.Loans
	case IFRS17Outflows:
		return v.Outflows()
	case IFRS17FCFPV:
		return v.FCF()
	case IFRS17CoverageUnitsFuture:
		return v.CoverageUnits
	}
	if i := slices.Index(IFRS17CUBands, component); i >= 0 {
		return v.CUBands[i]
	}
	return 0
}

// add adds o times w into v (paths too).
func (v *IFRS17Values) add(o IFRS17Values, w float64) {
	v.Premiums += w * o.Premiums
	v.Claims += w * o.Claims
	v.InvestmentComponent += w * o.InvestmentComponent
	v.Expenses += w * o.Expenses
	v.Acquisition += w * o.Acquisition
	v.NotAttributable += w * o.NotAttributable
	v.Loans += w * o.Loans
	v.CoverageUnits += w * o.CoverageUnits
	for i := range v.CUBands {
		v.CUBands[i] += w * o.CUBands[i]
	}
	v.Hedge += w * o.Hedge
	v.HasHedge = v.HasHedge || o.HasHedge
	v.DeathNotSeparated = v.DeathNotSeparated || o.DeathNotSeparated
	for l, byTreaty := range o.Recovered {
		for k, x := range byTreaty {
			if v.Recovered == nil {
				v.Recovered = map[string]map[string]float64{}
			}
			if v.Recovered[l] == nil {
				v.Recovered[l] = map[string]float64{}
			}
			v.Recovered[l][k] += w * x
		}
	}
	if v.Paths == nil {
		v.Paths = map[string][]float64{}
	}
	for k, p := range o.Paths {
		q := v.Paths[k]
		if q == nil {
			q = make([]float64, len(p))
		}
		for i := range p {
			q[i] += w * p[i]
		}
		v.Paths[k] = q
	}
}

// TimedCurveDiscount is the discount factor to the projection start of a
// flow paid at τ in month t (t from 0, the month after the close), at a
// curve's annual effective spots by month term (spots[m], the last
// repeating, as PVAtCurveSpread reads them) plus spread: D(m) =
// (1 + s(m) + spread)^(−m/12) at the month ends (scenarios.Discounts), and
// within month t the month's own forward, D(t) × (D(t+1)/D(t))^τ. A flow
// paid at the end of its month (τ = 1) is discounted as PVAtCurveSpread
// discounts it.
func TimedCurveDiscount(spots []float64, spread float64, months int) (func(t int, tau float64) float64, error) {
	if len(spots) == 0 {
		return nil, fmt.Errorf("the curve has no spots")
	}
	expanded := make([]float64, months+1)
	for m := range expanded {
		expanded[m] = spots[min(m, len(spots)-1)]
		if spread != 0 {
			expanded[m] += spread
		}
		if m > 0 && expanded[m] <= -1 {
			return nil, fmt.Errorf("spot %v at %d months is -100%% or less", expanded[m], m)
		}
	}
	d := scenarios.Discounts(expanded, months)
	return func(t int, tau float64) float64 {
		switch tau {
		case 0:
			return d[t]
		case 1:
			return d[t+1]
		}
		return d[t] * math.Pow(d[t+1]/d[t], tau)
	}, nil
}

// errNoDeathCash refuses an account value aggregate whose run did not total
// the cash value at death (projection.Engine.SetDeathCashValue).
var errNoDeathCash = errors.New("the run did not total the cash value at death of its account value contracts, which the investment component needs")

// errNoSurrenderMVA refuses an account value aggregate whose run did not
// total the positive market value adjustments paid on surrender (the same
// setter), which would otherwise read as none.
var errNoSurrenderMVA = errors.New("the run did not total the market value adjustments paid on surrender of its account value contracts, which the investment component needs")

// IFRS17FCF are the components of an aggregate's cash flows at the
// discount d (TimedCurveDiscount, or any factor of a flow paid at τ in
// month t), each column at its own timing (the aggregate's Timing, as
// PVNet values it: projection.MonthFlows). Usable on a group's aggregate
// or on one record's (an aggregate of the one record).
//
//   - premiums: premiums received.
//   - claims: death benefits, living rider claims, surrenders (partial
//     withdrawals, maturities and survival benefits in them), annuity
//     payments, annuitization benefits and cash dividends, less the
//     investment component.
//   - investment component (§2, b.InvestmentComponent): none; cash_value:
//     full surrenders less contingent terminal dividends, maturities
//     up to the account value released
//     (whole on a contract with no account value), deaths up to the
//     cash value a surrender would pay that month before any market value
//     adjustment, each contract's own, every month (an account value
//     contract's: the aggregate's DeathCash, which the run totals for
//     IFRS 17; the projection's totals carry no cash value of the
//     contracts that die otherwise, DeathNotSeparated when the contracts
//     pay a cash value); account_value: cash_value with
//     partial withdrawals and annuitization benefits whole, less the
//     positive market value adjustments paid on full surrender (each
//     record's own: the account value less surrender charges, at most
//     what is paid, so a negative adjustment lowers it).
//   - expenses: the maintenance share of the maintenance and premium
//     expenses, premium tax, and the renewal commissions net of the
//     chargebacks made after policy year 1.
//   - acquisition: the acquisition share of the acquisition expenses, and
//     the heaped commissions (each item's heaped election, blank: policy
//     year 1) net of the chargebacks made in policy year 1 (the aggregate's Year1, which the run totals for IFRS 17: IP1 §3,
//     D3), in full.
//   - not attributable: the rest of the maintenance and acquisition
//     expenses, outside the fulfillment cash flows (D3, P23).
//   - loans: new policy loans less the loan balances netted from benefits.
//   - coverage units (§3, b.CoverageUnits), each month's: death_benefit,
//     the death benefit in force (Aggregate.DBInForce: on the contracts in
//     force at the start, every death benefit they pay on death in the
//     month, riders and extended term included, with or without expected
//     deaths); annuity_payment,
//     the payments of the month; account_value, the account value at the
//     start; policies, the policies in force at the start; premium, the
//     premiums of the month. Their sum is discounted at the start of each
//     month unless b.UndiscountedUnits.
//
// The lapse at the horizon is paid at the end of the last month, as PVNet
// pays it. The hedge of an indexed contract is not a contract cash flow
// (§1.3): Hedge holds its PV apart.
//
// The paths hold the first IFRS17PathMonths months (ifrs17FCFFor builds
// more for the parts the next close reads).
func IFRS17FCF(a *projection.Aggregate, d func(t int, tau float64) float64, b IFRS17Basis) (IFRS17Values, error) {
	return ifrs17FCFFor(a, d, b, IFRS17PathMonths)
}

// ifrs17FCFFor is IFRS17FCF with paths of the first months months (all of
// the projection's when it has fewer).
func ifrs17FCFFor(a *projection.Aggregate, d func(t int, tau float64) float64, b IFRS17Basis, months int) (IFRS17Values, error) {
	tm, err := a.ColumnTiming()
	if err != nil {
		return IFRS17Values{}, err
	}
	n := a.Len()
	v := IFRS17Values{}
	paths := newIFRS17Paths(&v, min(n, months))
	at := func(t int) func(float64) float64 { return func(tau float64) float64 { return d(t, tau) } }
	survival := func(t int) float64 {
		if a.Endowment == nil {
			return 0
		}
		return a.Endowment.SurvivalBenefits[t]
	}
	traditionalDeaths, paysCash := false, false
	sum := func(fl []projection.TimedFlow) float64 {
		s := 0.0
		for _, x := range fl {
			s += x.Amount
		}
		return s
	}
	for t := range n {
		f := a.MonthFlows(t)
		dt := at(t)
		// Undiscounted amounts, each with its τ.
		claims := []projection.TimedFlow{{Amount: f.DeathBenefits, Tau: tm.DeathBenefits}, {Amount: f.RiderClaims, Tau: tm.DeathBenefits},
			{Amount: f.Surrenders, Tau: tm.Surrenders}, {Amount: f.AnnuityPayments, Tau: tm.AnnuityPayments},
			{Amount: f.Annuitizations, Tau: tm.Annuitizations}, {Amount: f.CashDividends, Tau: tm.Surrenders}}
		var ic []projection.TimedFlow
		if b.InvestmentComponent != "none" && b.InvestmentComponent != "" {
			pw := a.PartialWithdrawals[t]
			full := a.Surrenders[t] - pw - a.Maturities[t] - survival(t)
			if p := a.Par; p != nil && b.InvestmentComponent == "cash_value" {
				if t < len(p.ContingentSurrenderDividends) {
					full -= p.ContingentSurrenderDividends[t]
				} else if t < len(p.TerminalDividends) && full > 0 && a.DeathBenefits[t] == 0 && a.Maturities[t] == 0 {
					// Without the split, only a surrender-only month is unambiguous.
					full -= p.TerminalDividends[t]
				}
			}
			matured, died := a.Maturities[t], 0.0
			if a.AV != nil {
				matured = math.Min(matured, a.AV.MaturityAV[t])
				cash, ok := a.DeathCashValue(t)
				if !ok && a.Deaths[t] > 0 {
					return IFRS17Values{}, errNoDeathCash
				}
				died = cash
				if b.InvestmentComponent == "account_value" {
					gain, ok := a.SurrenderMVAGain(t)
					if !ok && full != 0 {
						return IFRS17Values{}, errNoSurrenderMVA
					}
					full -= gain
				}
			} else {
				traditionalDeaths = traditionalDeaths || a.Deaths[t] > 0
				paysCash = paysCash || full > 0
			}
			ic = []projection.TimedFlow{{Amount: full, Tau: tm.Surrenders}, {Amount: matured, Tau: tm.Surrenders}, {Amount: died, Tau: tm.DeathBenefits}}
			if b.InvestmentComponent == "account_value" {
				ic = append(ic, projection.TimedFlow{Amount: pw, Tau: tm.Surrenders}, projection.TimedFlow{Amount: f.Annuitizations, Tau: tm.Annuitizations})
			}
		}
		maint := []projection.TimedFlow{{Amount: f.Maintenance + f.PremiumExpenses, Tau: tm.Maintenance}}
		// Heaped commission, net of the chargebacks made in policy year
		// 1, is an acquisition cash flow; renewal commission, net of the
		// later chargebacks, a maintenance expense (IP1 §3, D3). Neither takes an expense share.
		year1 := a.NetCommissionsYear1(t)
		expenses := []projection.TimedFlow{{Amount: b.MaintenanceShare * maint[0].Amount, Tau: tm.Maintenance}, {Amount: f.PremiumTax, Tau: tm.PremiumTax},
			{Amount: f.NetCommissions - year1, Tau: tm.Commissions}}
		acquisition := []projection.TimedFlow{{Amount: b.AcquisitionShare * f.Acquisition, Tau: tm.Acquisition}, {Amount: year1, Tau: tm.Commissions}}
		notAttributable := []projection.TimedFlow{{Amount: (1 - b.MaintenanceShare) * maint[0].Amount, Tau: tm.Maintenance},
			{Amount: (1 - b.AcquisitionShare) * f.Acquisition, Tau: tm.Acquisition}}
		pvIC := projection.AtTiming(ic, dt)
		v.Premiums += f.Premiums * dt(tm.Premiums)
		v.Claims += projection.AtTiming(claims, dt) - pvIC
		v.InvestmentComponent += pvIC
		v.Expenses += projection.AtTiming(expenses, dt)
		v.Acquisition += projection.AtTiming(acquisition, dt)
		v.NotAttributable += projection.AtTiming(notAttributable, dt)
		v.Loans -= f.LoanCash * dt(tm.Surrenders)
		if f.HasHedge {
			v.HasHedge = true
			v.Hedge += f.Hedge * dt(tm.Premiums)
		}
		// Coverage units.
		units, err := coverageUnitsAt(a, b, t)
		if err != nil {
			return IFRS17Values{}, err
		}
		if b.UndiscountedUnits {
			v.CoverageUnits += units
			v.CUBands[cuBand(t)] += units
		} else {
			v.CoverageUnits += units * d(t, 0)
			v.CUBands[cuBand(t)] += units * d(t, 0)
		}
		if t < paths.months {
			icT := sum(ic)
			paths.set(t, f.Premiums, sum(claims)-icT, icT, sum(expenses), sum(acquisition), sum(notAttributable), -f.LoanCash, units)
		}
	}
	// Contracts with a cash value die: the totals do not carry it.
	v.DeathNotSeparated = traditionalDeaths && (paysCash || a.Horizon.Paid > 0)
	// The lapse at the horizon, paid at the end of the last month (PVNet):
	// the surrender (an investment component under any but none), the
	// cash dividend with it, the loan balance netted from it.
	if h := &a.Horizon; n > 0 && (h.Paid != 0 || h.Cash != 0) {
		last := n - 1
		move := d(last, 1) - d(last, tm.Surrenders)
		if b.InvestmentComponent != "none" && b.InvestmentComponent != "" {
			dividend := 0.0
			if b.InvestmentComponent == "cash_value" {
				dividend = h.ContingentDividend
			}
			v.InvestmentComponent += (h.Paid - dividend) * move
			v.Claims += (h.Cash + dividend) * move
		} else {
			v.Claims += (h.Paid + h.Cash) * move
		}
		v.Loans += h.LoanNetting * move * -1
	}
	return v, nil
}

// coverageUnitsAt are an aggregate's coverage units of month t on the
// basis b (IFRS17FCF's): death_benefit, the death benefit in force (on
// the contracts in force at the start, every death benefit they pay on
// death in the month,
// Aggregate.DBInForce, which a run totals for IFRS 17: a policy with no
// expected deaths still has cover); annuity_payment, the payments;
// account_value, the account value at the start; policies, the policies
// in force at the start; premium, the premiums. Undiscounted. An aggregate
// with policies in force that did not total the death benefit in force is
// an error, never read as no cover.
func coverageUnitsAt(a *projection.Aggregate, b IFRS17Basis, t int) (float64, error) {
	switch b.CoverageUnits {
	case "death_benefit":
		x, ok := a.DeathBenefitInForceAt(t)
		if !ok && a.InForce[t] != 0 {
			return 0, fmt.Errorf("death benefit coverage units: the projection did not total the death benefit in force")
		}
		return x, nil
	case "annuity_payment":
		return a.AnnuityPayments[t], nil
	case "account_value":
		if a.AV != nil {
			return a.AV.AccountValueBOM[t], nil
		}
	case "policies":
		return a.InForce[t], nil
	case "premium":
		return a.Premiums[t], nil
	}
	return 0, nil
}

// ifrs17LineBasis is a line's IFRS17Basis: its facts (the valuation file's
// ifrs17: key over the products table) and the per-line expense shares;
// why is a requirement (a share outside 0 to 1).
func (c *compiler) ifrs17LineBasis(fs *fstep, facts IFRS17LineFacts) (IFRS17Basis, string) {
	b := IFRS17Basis{MaintenanceShare: 1, AcquisitionShare: 1, InvestmentComponent: facts.InvestmentComponent, CoverageUnits: facts.CoverageUnits,
		UndiscountedUnits: fs.settings["coverage_units_discount"] == "none"}
	for _, share := range []struct {
		name string
		into *float64
	}{{"maintenance_expense_share", &b.MaintenanceShare}, {"acquisition_expense_share", &b.AcquisitionShare}} {
		if _, declared := settingDecls(fs.p)[share.name]; !declared {
			continue
		}
		resolved, why := structureSettingsForMemberReads(fs, "line="+facts.Line, []string{share.name}, c.model.Structure())
		if why != "" {
			continue // blank: all of them
		}
		x, ok := c.number(resolved, "setting."+share.name)
		if !ok {
			continue
		}
		if x < 0 || x > 1 {
			return b, fmt.Sprintf("%s for %s is %v, not a share from 0 to 1", share.name, facts.Line, resolved.settings[share.name])
		}
		*share.into = x
	}
	return b, ""
}

// IFRS17LinePremium is ifrs17_fcf's spread argument that reads each line's
// own illiquidity premium (the valuation file's ifrs17: lines).
const IFRS17LinePremium = "line.illiquidity_premium"

// IFRS17NotAttributableText is the close's line for a line's expenses left
// out of the fulfillment cash flows (§1.4).
func IFRS17NotAttributableText(line string, pv float64) string {
	return fmt.Sprintf("%s: expenses of %s (present value) are not attributable to the contracts and are left out of the fulfillment cash flows.", line, thousands(pv))
}

// IFRS17HedgeText is the close's line for an indexed line's hedge (§1.3).
func IFRS17HedgeText(line string) string {
	return fmt.Sprintf("%s: the option budget's hedge is not a contract cash flow and is left out of the fulfillment cash flows.", line)
}

// IFRS17DeathNotSeparatedText is the close's line for a line whose
// contracts that die have a cash value the projection's totals do not
// carry (§2).
func IFRS17DeathNotSeparatedText(line string) string {
	return fmt.Sprintf("%s: the cash value of contracts that die is not separated as an investment component in this version; it stays in claims.", line)
}

// ifrs17FCFNode is ifrs17_fcf's node and its parts: for each line of the
// run it reads (by scenario), the line's components at the curve (args:
// curve) plus the spread (args: spread, a number, a setting or
// line.illiquidity_premium), the mean over the run's scenarios of each
// line, summed over the lines. The node's value is fcf_pv; each component
// is a part node <id>/<component> (read as <step>.<component>) with its
// value and its path. Nothing is keyed: the node reads the run's
// projections from the store and values them each time, so no other curve
// or share re-runs a projection.
func (c *compiler) ifrs17FCFNode(fs *fstep, m string, u *unitCtx, id string, groups [][]string, deps []string, emit emitter) (string, error) {
	de := fs.s.Derived
	side, _ := de.Args["side"].(string)
	if side != "" && side != IFRS17SideCeded {
		c.requireInput(fs, fmt.Sprintf("ifrs17_fcf: side %s is not ceded (the reinsurer's cash flows; blank for the contracts' own)", side))
		return emit(missingNode(id, fs.missing))
	}
	held := side == IFRS17SideCeded
	var heldOnly []string
	heldWhy, treaty := "", ""
	if held {
		treaty, heldOnly, heldWhy = heldLines(u)
	}
	curve, _ := de.Args["curve"].(string)
	// A curve balance (<balances step>.<name>, IF2a §4.3) is read at run
	// time from the unit's curve file; any other curve now.
	locked, lockedName := -1, ""
	if step, name, ok := strings.Cut(curve, "."); ok {
		if t, _ := c.refStep(fs, step); t != nil && t.s.Balances != nil {
			locked, lockedName = slices.Index(fs.s.Of, step), name
		}
	}
	var spots []float64
	if locked < 0 {
		var why string
		if spots, why = c.curve(fs, curve); why != "" {
			c.requireCurveInput(fs, curve, why)
			return emit(missingNode(id, fs.missing))
		}
	} else if locked >= len(groups) || c.in.Blobs == nil {
		c.requireInput(fs, fmt.Sprintf("ifrs17_fcf: curve %s is a balance its of: does not read", curve))
		return emit(missingNode(id, fs.missing))
	}
	if len(groups) == 0 {
		c.requireInput(fs, "ifrs17_fcf reads a run (of: [step])")
		return emit(missingNode(id, fs.missing))
	}
	perLine, spread := false, 0.0
	if raw, set := de.Args["spread"]; set {
		if raw == IFRS17LinePremium {
			perLine = true
		} else {
			var ok bool
			if spread, ok = c.number(fs, raw); !ok {
				c.requireInput(fs, fmt.Sprintf("ifrs17_fcf: spread %v is not a number (a setting that is not set?)", raw))
				return emit(missingNode(id, fs.missing))
			}
		}
	}
	products, err := LoadIFRS17Products(filepath.Join(fs.b.plan.Dir, IFRS17ProductsFile))
	if err != nil {
		return "", err
	}
	facts, _ := ifrs17Facts(c.setup.IFRS17, products, c.model.Lines(), c.cohortPlace)
	type lineBasis struct {
		basis  IFRS17Basis
		spread float64
	}
	bases := map[string]lineBasis{}
	for _, f := range facts {
		if !f.InScope {
			continue
		}
		b, why := c.ifrs17LineBasis(fs, f)
		if why != "" {
			c.requireInput(fs, why)
			return emit(missingNode(id, fs.missing))
		}
		s := spread
		if perLine {
			s = f.IlliquidityPremium
		}
		bases[f.Line] = lineBasis{basis: b, spread: s}
	}
	level, owner := MemberOwner(m)
	name := fs.id
	run := groups[0]
	blobs, months := c.in.Blobs, c.model.Settings().HorizonYears*12
	np := c.nonPerformance
	treatiesOf := map[string][]string{}
	for _, l := range c.model.Lines() {
		if c.model.Cedes(l.Name) {
			treatiesOf[l.Name] = c.treatyNames(l.Name)
		}
	}
	keep := c.keptPathMonths(fs)
	pathMonths := slices.Max(slices.Collect(maps.Values(keep))) // the paths built: the longest a part keeps
	mainID, err := emit(rungraph.Node{ID: id, Deps: deps, Keep: true, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		spots := spots
		if locked >= 0 {
			ref := ""
			for _, dep := range resolveIDs(in, groups[locked]) {
				r, why := result(in[dep])
				if why != "" {
					return &Result{NotComputed: why}, nil
				}
				if r != nil && r.Refs[lockedName] != "" {
					ref = r.Refs[lockedName]
				}
			}
			if ref == "" {
				return &Result{NotComputed: "not computed: no curve " + curve}, nil
			}
			var err error
			if spots, err = lockedSpots(blobs, ref, months); err != nil {
				return nil, fmt.Errorf("ifrs17_fcf: curve %s: %w", curve, err)
			}
		}
		if held {
			// The reinsurer's cash flows of the group's lines, each
			// underlying group's run valued on its own and summed.
			if heldWhy != "" {
				return &Result{NotComputed: "not computed: " + heldWhy}, nil
			}
			total := IFRS17Values{}
			for _, dep := range resolveIDs(in, run) {
				r, why := result(in[dep])
				if why != "" {
					return &Result{NotComputed: why}, nil
				}
				if r == nil {
					continue
				}
				for _, lines := range r.Collected {
					for _, line := range heldOnly {
						lb, ok := bases[line]
						if !ok || len(lines[line]) == 0 {
							continue
						}
						x, err := ifrs17HeldLineMean(lines[line], spots, lb.spread, lb.basis, np, treaty, pathMonths)
						if err != nil {
							return nil, fmt.Errorf("ifrs17_fcf: %s: %w", line, err)
						}
						total.add(x, 1)
					}
				}
			}
			total.keepPaths(keep)
			return &Result{Scalars: []runner.Scalar{{Name: name, Level: level, Owner: owner, Value: total.FCF()}}, IFRS17: &total}, nil
		}
		byLine := map[string][]*runner.LineValue{}
		for _, dep := range resolveIDs(in, run) {
			r, why := result(in[dep])
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
			if r == nil {
				continue
			}
			for line, vs := range r.Lines {
				byLine[line] = append(byLine[line], vs...)
			}
		}
		total := IFRS17Values{}
		var info []string
		for _, line := range slices.Sorted(func(yield func(string) bool) {
			for l := range byLine {
				if !yield(l) {
					return
				}
			}
		}) {
			lb, ok := bases[line]
			if !ok {
				continue // a line out of scope: in no run of the basis
			}
			vs := byLine[line]
			mean, err := ifrs17LineMean(vs, spots, lb.spread, lb.basis, pathMonths)
			if err != nil {
				return nil, fmt.Errorf("ifrs17_fcf: %s: %w", line, err)
			}
			total.add(mean, 1)
			for _, k := range treatiesOf[line] {
				// The line's expected recoveries under each treaty before
				// non-performance, for its share of the group's losses the
				// treaty's held group recovers (IF6a).
				x, err := ifrs17HeldLineMean(vs, spots, lb.spread, lb.basis, noNonPerformance, k, IFRS17PathMonths)
				if err != nil {
					return nil, fmt.Errorf("ifrs17_fcf: %s: %w", line, err)
				}
				if total.Recovered == nil {
					total.Recovered = map[string]map[string]float64{}
				}
				if total.Recovered[line] == nil {
					total.Recovered[line] = map[string]float64{}
				}
				total.Recovered[line][k] += x.Claims
			}
			if mean.NotAttributable != 0 {
				info = append(info, IFRS17NotAttributableText(line, mean.NotAttributable))
			}
			if mean.HasHedge {
				info = append(info, IFRS17HedgeText(line))
			}
			if mean.DeathNotSeparated {
				info = append(info, IFRS17DeathNotSeparatedText(line))
			}
		}
		total.keepPaths(keep)
		return &Result{Scalars: []runner.Scalar{{Name: name, Level: level, Owner: owner, Value: total.FCF()}}, Information: info, IFRS17: &total}, nil
	}})
	if err != nil {
		return "", err
	}
	// Each part reads its component back from the main node's output.
	for _, part := range append(slices.Clone(IFRS17Components), IFRS17CUBands...) {
		if _, err := emit(rungraph.Node{ID: mainID + "/" + part, Deps: []string{mainID}, Keep: true, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
			r, why := result(in[mainID])
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
			if r == nil || r.IFRS17 == nil {
				return &Result{NotComputed: "not computed: " + name + " has no components"}, nil
			}
			out := &Result{Scalars: []runner.Scalar{{Name: name + "." + part, Level: level, Owner: owner, Value: r.IFRS17.Value(part)}}}
			if p := r.IFRS17.Paths[part]; len(p) > 0 {
				// The monthly path: month 0 the close (nothing paid), month i
				// the i-th month after it; the path's grid is annual, the
				// close and the last month kept.
				monthly := append([]float64{0}, p...)
				last := len(monthly) - 1
				out.Path, out.PathMonths, out.MonthlyPath = []float64{0, monthly[last]}, []int{0, last}, monthly
			}
			return out, nil
		}}); err != nil {
			return "", err
		}
	}
	return mainID, nil
}

// ifrs17LineMean is a line's components at the curve plus spread, the
// mean over its scenarios' projections (one each: a line that reads no
// interest is projected once, its scenario 0).
func ifrs17LineMean(vs []*runner.LineValue, spots []float64, spread float64, b IFRS17Basis, months int) (IFRS17Values, error) {
	return ifrs17LineMeanBy(vs, spots, spread, func(a *projection.Aggregate, d func(int, float64) float64) (IFRS17Values, error) {
		return ifrs17FCFFor(a, d, b, months)
	})
}

// ifrs17LineMeanBy is a line's values by value (an aggregate's components
// at a discount) at the curve plus spread, the mean over its scenarios'
// projections.
func ifrs17LineMeanBy(vs []*runner.LineValue, spots []float64, spread float64, value func(*projection.Aggregate, func(int, float64) float64) (IFRS17Values, error)) (IFRS17Values, error) {
	xs := make([]IFRS17Values, len(vs)) // a projection with no aggregate: zero
	got := false
	for i, lv := range vs {
		agg := lv.Total()
		if agg == nil {
			continue
		}
		dsc, err := TimedCurveDiscount(spots, spread, agg.Len())
		if err != nil {
			return IFRS17Values{}, err
		}
		if xs[i], err = value(agg, dsc); err != nil {
			return IFRS17Values{}, err
		}
		got = true
	}
	if !got {
		return IFRS17Values{}, nil
	}
	return meanValues(xs), nil
}

// pathMean is the mean of x(k) over n paths (k from 0): x(0) plus the mean
// of each path's difference from it. Every path giving x(0) gives x(0)
// exactly, whatever n (a sum of x(k) ÷ n does not), and one path gives
// x(0) + 0. IFRS 17 takes every mean over its scenarios with it.
func pathMean(n int, x func(k int) float64) float64 {
	x0 := x(0)
	d := 0.0
	for k := 1; k < n; k++ {
		if xk := x(k); xk != x0 {
			d += xk - x0
		}
	}
	return x0 + d/float64(n)
}

// meanValues are each of xs' amounts, its paths and recoveries month by
// month, the mean over xs (pathMean; one missing from a path is 0 there);
// a flag is set when any path sets it.
func meanValues(xs []IFRS17Values) IFRS17Values {
	n := len(xs)
	of := func(get func(IFRS17Values) float64) float64 {
		return pathMean(n, func(k int) float64 { return get(xs[k]) })
	}
	out := IFRS17Values{
		Premiums:            of(func(v IFRS17Values) float64 { return v.Premiums }),
		Claims:              of(func(v IFRS17Values) float64 { return v.Claims }),
		InvestmentComponent: of(func(v IFRS17Values) float64 { return v.InvestmentComponent }),
		Expenses:            of(func(v IFRS17Values) float64 { return v.Expenses }),
		Acquisition:         of(func(v IFRS17Values) float64 { return v.Acquisition }),
		NotAttributable:     of(func(v IFRS17Values) float64 { return v.NotAttributable }),
		Loans:               of(func(v IFRS17Values) float64 { return v.Loans }),
		CoverageUnits:       of(func(v IFRS17Values) float64 { return v.CoverageUnits }),
		Hedge:               of(func(v IFRS17Values) float64 { return v.Hedge }),
		Paths:               map[string][]float64{},
	}
	for i := range out.CUBands {
		out.CUBands[i] = of(func(v IFRS17Values) float64 { return v.CUBands[i] })
	}
	for _, x := range xs {
		out.HasHedge = out.HasHedge || x.HasHedge
		out.DeathNotSeparated = out.DeathNotSeparated || x.DeathNotSeparated
		for l, byTreaty := range x.Recovered {
			for k := range byTreaty {
				if out.Recovered == nil {
					out.Recovered = map[string]map[string]float64{}
				}
				if out.Recovered[l] == nil {
					out.Recovered[l] = map[string]float64{}
				}
				if _, done := out.Recovered[l][k]; !done {
					out.Recovered[l][k] = of(func(v IFRS17Values) float64 { return v.Recovered[l][k] })
				}
			}
		}
		for k, p := range x.Paths {
			if len(out.Paths[k]) < len(p) {
				out.Paths[k] = make([]float64, len(p))
			}
		}
	}
	for k, q := range out.Paths {
		for i := range q {
			q[i] = of(func(v IFRS17Values) float64 {
				if p := v.Paths[k]; i < len(p) {
					return p[i]
				}
				return 0
			})
		}
	}
	return out
}

// ifrs17FCFPart reports whether t is an ifrs17_fcf step and whether part
// is one of its components.
func ifrs17FCFPart(t *fstep, part string) (isFCF, known bool) {
	if t == nil || t.s.Derived == nil || t.s.Derived.Fn != "ifrs17_fcf" {
		return false, false
	}
	return true, slices.Contains(IFRS17Components, part) || slices.Contains(IFRS17CUBands, part)
}

// keptPathMonths are the months of its undiscounted path each part of fs
// keeps: every month for a part of the close's own valuation that a step
// reads on the opening rung (<step>.<part>@opening: the next close's
// expected amounts for the period since this close, however long, which
// this close cannot know), IFRS17PathMonths for the rest (an analysis of
// change rung's parts, and parts no close reads as expected amounts).
func (c *compiler) keptPathMonths(fs *fstep) map[string]int {
	keep := map[string]int{}
	for _, part := range IFRS17Components {
		keep[part] = IFRS17PathMonths
	}
	if c.prefix != "" || fs.p == nil {
		return keep
	}
	// The readers are the steps of fs's own plan (a ref resolves in its
	// step's namespace, refStep), compiled yet or not.
	local := strings.TrimPrefix(fs.id, fs.ns)
	for i := range fs.p.Steps {
		for _, ref := range fs.p.Steps[i].RungReads() {
			step, rung, _ := plan.SplitRungRef(ref)
			id, part, _ := strings.Cut(step, ".")
			if rung != plan.RungOpening || id != local {
				continue
			}
			if _, ok := keep[part]; ok {
				keep[part] = math.MaxInt
			}
		}
	}
	return keep
}

// keepPaths cuts each component's path to the months its part keeps
// (keptPathMonths).
func (v *IFRS17Values) keepPaths(keep map[string]int) {
	for k, p := range v.Paths {
		v.Paths[k] = p[:min(len(p), keep[k])]
	}
}

// ifrs17Paths are an IFRS17Values' component paths of months months, one
// backing array, written a month at a time (set).
type ifrs17Paths struct {
	months                                                              int
	premiums, claims, ic, expenses, acquisition, notAttributable, loans []float64
	outflows, fcf, units                                                []float64
}

// newIFRS17Paths gives v its component paths of months months each.
func newIFRS17Paths(v *IFRS17Values, months int) ifrs17Paths {
	all := make([]float64, months*len(IFRS17Components))
	v.Paths = make(map[string][]float64, len(IFRS17Components))
	for i, c := range IFRS17Components {
		v.Paths[c] = all[i*months : (i+1)*months : (i+1)*months]
	}
	return ifrs17Paths{months: months, premiums: v.Paths[IFRS17Premiums], claims: v.Paths[IFRS17Claims], ic: v.Paths[IFRS17InvestmentComponent],
		expenses: v.Paths[IFRS17Expenses], acquisition: v.Paths[IFRS17Acquisition], notAttributable: v.Paths[IFRS17NotAttributable],
		loans: v.Paths[IFRS17Loans], outflows: v.Paths[IFRS17Outflows], fcf: v.Paths[IFRS17FCFPV], units: v.Paths[IFRS17CoverageUnitsFuture]}
}

// set writes month t's undiscounted amounts; outflows and fcf_pv as
// IFRS17Values.Outflows and FCF add them.
func (p ifrs17Paths) set(t int, premiums, claims, ic, expenses, acquisition, notAttributable, loans, units float64) {
	outflows := claims + ic + expenses + acquisition
	p.premiums[t], p.claims[t], p.ic[t], p.expenses[t], p.acquisition[t] = premiums, claims, ic, expenses, acquisition
	p.notAttributable[t], p.loans[t], p.units[t] = notAttributable, loans, units
	p.outflows[t], p.fcf[t] = outflows, outflows-premiums+loans
}
