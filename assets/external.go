// =============================================================================
// ASSETS:             Externally projected asset cash flows: any asset whose
//
//	principal and interest were projected outside the engine
//	(structured products, MBS/CMBS, callables with an option
//	model, private placements), hold-only
//
// VALUATION BASIS:    Book value by the effective interest (constant yield)
//
//	method on the given cash flows, interest accrued evenly
//	over each payment's period (straight-line when no yield
//	solves); market value by discounting the remaining flows
//	at the scenario curve + a spread calibrated to the input
//	market value on scenario 1
//
// REGULATORY REGIME:  None (an asset cash flow model; the statements that
//
//	use it carry their own regime)
//
// CONFIG:             an external class of a portfolio: its holdings file
//
//	and its cash flow files, each through its layout (or
//	the built-in columns: holdings rows with source
//	external, a long-format cash flow CSV by cashflow_id)
//
// STATUS:             First draft for review.
// =============================================================================
//
// An external asset is a holdings row with source external. Its cash flows
// come from a CSV that external_cashflows.file names, in long format, one
// row per asset and month:
//
//	cashflow_id, date | month, principal, interest[, default_loss][, scenario]
//
// read through the built-in layout legacy_external_cashflows.yaml; or a row
// of an external holdings file, whose cash flows, by asset_id, are read
// through an external_cashflows layout (catalog.go), which may also map
// principal as scheduled_principal + prepayment, recovery (cash on
// defaulted par) and the vendor's balances (reconcile.go). A field not
// mapped is 0. Below, P_t is principal (either form) + recovery: it is
// principal-like cash, which reduces par and book value, not income. The
// legacy file's par is its flows' P + L; a holdings file's par is the
// opening par, which the flows' P + L must reach within 0.01%: a shortfall
// is written off with the last flow (a default loss), an overage is the
// last flow's principal rounding (Result.PrincipalRounding: principal cash
// above the par, income, never a negative default loss).
//
// date (YYYY-MM-DD, after the valuation date) is mapped to the projection
// month holding it; month is that month (1, 2, ...). Rows of the same asset,
// scenario and month add up; months with no row are 0. A blank scenario is
// the asset's one path, used in every scenario; numbered rows (1..N, N the
// asset interest_scenarios file's count, every one given) are a path per
// scenario. An asset is either one or the other.
//
// With j the monthly book yield and, for month t, I_t, P_t and L_t the
// file's interest, principal and default loss:
//
//	accrual_t   = each interest payment spread evenly over the months since
//	              the one before (the first since the valuation date, less
//	              the opening accrued_interest); 0 after the last
//	j           solves book_value = Σ_t (accrual_t + P_t + L_t) / (1 + j)^t
//	              (straight-line, with a warning, when no j in [−4%, 10%] a
//	              month does, or some month's accrual + P + L is negative)
//	par         = Σ of the remaining P + L, falling as principal is paid
//	amortization = book value × j − accrual_t  (straight-line: (par − book
//	              value) / months to the last flow); in the last month
//	              par − book value
//	book value  += amortization − P_t − L_t
//	accrued     += accrual_t − I_t
//	cash        += (I_t + P_t) × survival − investment expense
//
// so book value reaches the remaining principal at the last flow, and a file
// holding a fixed bond's coupons and principal reproduces that bond exactly
// (book yield, book value, accrued interest, income, cash and market value).
// Defaults: the file's flows are taken as net of defaults; its default_loss
// (principal lost) is written off book value and par and is the month's
// default loss. With apply_defaults: true (the asset then gives no
// default_loss) the portfolio's annual rate for the asset (default_rate, by
// rating, the portfolio's) cuts each payment as the haircut method does,
// survival = (1 − q)^t, whatever defaults.method says (par_decrement is not
// available on externals).
//
// Market value at the end of month t = Σ_{u>t} (P_u + I_u) discounted at the
// scenario curve at t + the asset's spread, less accrued interest. The
// spread is solved at the valuation date on scenario 1's curve and flows (or
// the one path) to reproduce market_value + accrued_interest, and is used in
// every scenario, on each scenario's own flows: the vendor's option model is
// in its flows, and the engine adds none. Durations from those flows
// (analytics.go) are therefore cash flow durations, not option-adjusted.
//
// External assets are hold-only: they pay down as the file says and cannot
// be sold (executor.sell refuses them). Strategies skip them: they count in
// the cash floor's total assets and in target_mix's total T, but are in no
// bucket and never sold for a shortfall (State.Sellable).
package assets

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Holding sources (the source column of the holdings CSV).
const (
	SourceBond     = "bond"     // a bond the engine models (the default)
	SourceExternal = "external" // cash flows projected outside the engine
)

// bondOnlyColumns must be blank on an external row; externalOnlyColumns on
// a bond row.
var (
	bondOnlyColumns     = []string{"coupon_type", "coupon_rate", "frequency", "maturity_date", "index", "spread"}
	externalOnlyColumns = []string{"accrued_interest", "apply_defaults", "cashflow_id", "vendor_duration"}
)

// Path is one path of an external asset's monthly cash flows: a slice per
// field, month t at index t−1, every slice the same length. A field the
// cash flow file does not map is nil (0 every month), so a file stores one
// number per field it maps, per month, asset and scenario.
type Path struct {
	Principal   []float64 // total principal received: scheduled and prepaid
	Interest    []float64
	DefaultLoss []float64 // par written off with no cash
	Prepayment  []float64 // the prepaid part of Principal (the split mapped)
	Recovery    []float64 // cash received on defaulted par
	// Rounding is the part of Principal above the holding's opening par
	// (writeOffToPar): cash that repays no par; nil when none.
	Rounding []float64
	// The file's balances at the end of the month, a reconciliation check
	// only: NaN in a month the file gives none.
	ParBalance, BookBalance, MarketBalance []float64
}

// Len is the number of months the path holds.
func (p *Path) Len() int { return len(p.Interest) }

// fields are the path's slices, for what every field shares.
func (p *Path) fields() []*[]float64 {
	return []*[]float64{&p.Principal, &p.Interest, &p.DefaultLoss, &p.Prepayment, &p.Recovery, &p.Rounding, &p.ParBalance, &p.BookBalance, &p.MarketBalance}
}

// balance reports whether s is one of the balance slices (NaN when none).
func (p *Path) balance(s *[]float64) bool {
	return s == &p.ParBalance || s == &p.BookBalance || s == &p.MarketBalance
}

// grow extends every mapped field to n months: 0, or NaN for a balance.
func (p *Path) grow(n int) {
	for _, f := range p.fields() {
		if *f == nil {
			continue
		}
		fill := 0.0
		if p.balance(f) {
			fill = math.NaN()
		}
		for len(*f) < n {
			*f = append(*f, fill)
		}
	}
}

// clip copies each field whose spare capacity is large to an exact size, so
// that the stored flows stay compact once read.
func (p *Path) clip() {
	for _, f := range p.fields() {
		if cap(*f) > len(*f)+len(*f)/8+8 {
			*f = slices.Clone(*f)
		}
	}
}

// head is p's first n months (the slices shared).
func (p *Path) head(n int) *Path {
	q := *p
	for _, f := range q.fields() {
		if *f != nil {
			*f = (*f)[:n]
		}
	}
	return &q
}

// at is xs[t], or 0 for a field not mapped.
func at(xs []float64, t int) float64 {
	if xs == nil {
		return 0
	}
	return xs[t]
}

// out is the par leaving in month index t: principal, recovery and default
// loss, less any principal rounding. A field not mapped adds nothing, so a
// legacy file's arithmetic is exactly principal + default loss.
func (p *Path) out(t int) float64 {
	v := p.Principal[t]
	if p.Recovery != nil {
		v += p.Recovery[t]
	}
	if p.DefaultLoss != nil {
		v += p.DefaultLoss[t]
	}
	if p.Rounding != nil {
		v -= p.Rounding[t]
	}
	return v
}

// cash is the cash in month index t before defaults: principal, interest
// and recovery.
func (p *Path) cash(t int) float64 {
	v := p.Principal[t] + p.Interest[t]
	if p.Recovery != nil {
		v += p.Recovery[t]
	}
	return v
}

// flows reports whether month index t has a cash flow (balances aside).
func (p *Path) flows(t int) bool {
	return p.Principal[t] != 0 || p.Interest[t] != 0 || at(p.DefaultLoss, t) != 0 || at(p.Recovery, t) != 0
}

// ExternalAsset is an external asset's cash flows and, on a holding, its
// terms and calibration.
type ExternalAsset struct {
	ID             string        // the key into the cash flows file: cashflow_id (legacy) or asset_id
	Paths          map[int]*Path // by scenario (1..N), or 0 for the one path
	HasScenarios   bool          // a path per scenario
	HasDefaultLoss bool          // some row gives a default_loss
	// HasRounding reports a path whose principal adds up to more than the
	// opening par (Path.Rounding).
	HasRounding    bool
	ApplyDefaults  bool     // the holding's apply_defaults
	VendorDuration *float64 // the holding's vendor_duration, or nil
	// HasPrepayment and HasRecovery report whether the cash flow file maps
	// the principal split and recovery; HasBalances some balance.
	HasPrepayment, HasRecovery, HasBalances bool

	accrued float64 // accrued interest at the valuation date
	// parGiven: the holdings' par is the opening par (a file read through a
	// user's layout), and the flows must add up to it.
	parGiven bool

	// Set by calibration on the config's scenario.
	flows     *Path     // this scenario's path, to its last flow
	balances  *Path     // this scenario's path, balances included, as read
	accrual   []float64 // interest accrued in each month
	last      int       // the last month with a flow
	bookYield float64   // monthly j (0 when straight)
	straight  bool      // straight-line amortization: no book yield solves
}

// externalFile is a portfolio's external cash flow files as loaded
// (pool.go), or the pool's, merged.
type externalFile struct {
	path, sha256 string
	require      bool
	assets       map[string]*ExternalAsset // by cashflow_id, as read
	warnings     []string
	// An external holding with no cash flows and cash flows of no holding
	// are errors (each listing up to maxListed IDs), or with reject_rows
	// the holding's rejection and, for the flows, orphans.
	orphans []string // with reject: the cash flow IDs no holding has, sorted
}

// maxListed is how many IDs an error on missing or orphan cash flows lists.
const maxListed = 20

// listIDs is up to maxListed IDs, and how many more there are.
func listIDs(ids []string) string {
	if len(ids) <= maxListed {
		return strings.Join(ids, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(ids[:maxListed], ", "), len(ids)-maxListed)
}

// IsExternal reports whether b is an external asset.
func (b *Bond) IsExternal() bool { return b.ext != nil }

// CashflowKey is an external asset's key into the cash flows file: its
// asset_id, or the legacy file's cashflow_id; "" for a bond.
func (b *Bond) CashflowKey() string {
	if b.ext == nil {
		return ""
	}
	return b.ext.ID
}

// parseExternal reads an external row of the holdings CSV.
func parseExternal(get func(string) string) (Bond, error) {
	b := Bond{ID: get("asset_id")}
	var errs errList
	num := func(k string) float64 {
		v, err := yamlx.ParseFinite(get(k))
		if err != nil {
			errs.addf("%s %q is not a %s", k, get(k), yamlx.Number(err))
		}
		return v
	}
	if b.ID == "" {
		errs.addf("asset_id is blank")
	}
	for _, k := range bondOnlyColumns {
		if get(k) != "" {
			errs.addf("%s is for bonds; leave it blank for an external asset (its cash flows are in external_cashflows)", k)
		}
	}
	b.Par, b.BookValue, b.MarketValue = num("par"), num("book_value"), num("market_value")
	errs = yamlx.AppendErrs(errs, yamlx.NonNegative("par", b.Par),
		yamlx.Positive("book_value", b.BookValue), yamlx.Positive("market_value", b.MarketValue))
	readRating(&b, get, num, &errs)
	x := &ExternalAsset{ID: get("cashflow_id")}
	if x.ID == "" {
		x.ID = b.ID
	}
	if get("accrued_interest") != "" {
		x.accrued = num("accrued_interest")
		errs = yamlx.AppendErrs(errs, yamlx.NonNegative("accrued_interest", x.accrued))
	}
	if v := get("apply_defaults"); v != "" {
		// Y or N through a layout (a switch); true or false in the legacy file.
		switch strings.ToLower(v) {
		case "y", "true":
			x.ApplyDefaults = true
		case "n", "false":
		default:
			errs = append(errs, yamlx.Hint(yamlx.ChoiceError("apply_defaults", v, "true", "false"), "or Y, N, or blank"))
		}
	}
	if get("default_survival") != "" { // apply_defaults' survival since the valuation date before this file's (a rolled snapshot's row, VB01_13c)
		v := num("default_survival")
		if !(v > 0 && v <= 1) {
			errs.addf("default_survival = %v must be above 0 and at most 1", v)
		}
		if !x.ApplyDefaults {
			errs.addf("default_survival is the survival apply_defaults cuts payments by: it needs apply_defaults true")
		}
		b.Survival = &v
	}
	if get("vendor_duration") != "" {
		d := num("vendor_duration")
		if math.Abs(d) > 100 {
			errs.addf("vendor_duration = %v looks wrong (a duration in years)", d)
		}
		x.VendorDuration = &d
	}
	b.accrued, b.ext = x.accrued, x
	if err := errors.Join(errs...); err != nil {
		return Bond{}, fmt.Errorf("asset %s: %w", b.ID, err)
	}
	return b, nil
}

// loadExternal gives each external holding its cash flows, read from f's
// files (a pool's portfolio has both, pool.go): a file the holdings do not
// match is an error, and so is a path that
// cannot be calibrated. Book yields that fall back to straight-line, cash
// flow ids no holding uses and a par that is not the file's principal are
// warnings (ExternalNotes). On a holding whose par is the opening par (a
// user's layout), flows that miss it by more than 0.01% are the holding's
// error, which reject, when set, takes in place of failing the load.
func (c *Config) loadExternal(f *externalFile, reject func(b *Bond, reason string)) error {
	var ext []*Bond
	for i := range c.Bonds {
		if c.Bonds[i].ext != nil {
			ext = append(ext, &c.Bonds[i])
		}
	}
	c.External = f

	scenarios := 0
	if c.InterestRates != nil {
		scenarios = len(c.InterestRates.Scenarios)
	}
	var errs errList
	used := map[string]string{}
	var missing []string
	for _, b := range ext {
		x := b.ext
		a := f.assets[x.ID]
		if a == nil {
			if reject != nil {
				reject(b, "no cash flows in "+f.path)
			} else {
				missing = append(missing, b.ID)
			}
			continue
		}
		if other, dup := used[x.ID]; dup {
			errs.addf("assets %s and %s both use cashflow_id %s", other, b.ID, x.ID)
			continue
		}
		used[x.ID] = b.ID
		x.Paths, x.HasScenarios, x.HasDefaultLoss = a.Paths, a.HasScenarios, a.HasDefaultLoss
		x.HasPrepayment, x.HasRecovery, x.HasBalances = a.HasPrepayment, a.HasRecovery, a.HasBalances
		if x.ApplyDefaults && x.HasDefaultLoss {
			errs.addf("asset %s: apply_defaults is true and its cash flows give a default_loss: model defaults one way", b.ID)
		}
		paths := []int{0}
		if x.HasScenarios {
			if scenarios == 0 {
				errs.addf("asset %s: cashflow_id %s has a path per scenario, %s", b.ID, x.ID, needScenarios)
				continue
			}
			paths = nil
			for sc := range x.Paths {
				if sc > scenarios {
					errs.addf("asset %s: cashflow_id %s has scenario %d, but %s has %d", b.ID, x.ID, sc, c.InterestRates.LayoutFile, scenarios)
				}
				paths = append(paths, sc)
			}
			sort.Ints(paths)
			if len(x.Paths) < scenarios {
				errs.addf("asset %s: cashflow_id %s has %d scenarios, but %s has %d: give a path for every scenario", b.ID, x.ID, len(x.Paths), c.InterestRates.LayoutFile, scenarios)
			}
		}
		if x.parGiven {
			if why := x.writeOffToPar(paths, b.Par); why != "" {
				if reject == nil {
					errs.addf("asset %s: %s", b.ID, why)
				} else {
					reject(b, why)
				}
				continue
			}
		}
		var straight []string
		for _, sc := range paths {
			p, err := x.path(sc)
			if err != nil {
				errs.addf("asset %s%s: %w", b.ID, scenarioLabel(sc), err)
				continue
			}
			if _, _, why := p.solveBookYield(b.BookValue); why != "" {
				straight = append(straight, strings.TrimPrefix(scenarioLabel(sc), ", "))
				if sc == 0 {
					straight[len(straight)-1] = why
				}
			}
			if par := p.par(0); !x.parGiven && math.Abs(par-b.Par) > 1e-4*math.Max(1, par) {
				f.warnings = append(f.warnings, fmt.Sprintf("asset %s%s: par %v is not the %v of principal (and default loss) in its cash flows, which the projection uses",
					b.ID, scenarioLabel(sc), b.Par, par))
			}
		}
		if len(straight) > 0 {
			f.warnings = append(f.warnings, fmt.Sprintf("asset %s: no book yield reproduces book_value (%s), so it amortizes straight-line", b.ID, strings.Join(straight, ", ")))
		}
	}
	if len(missing) > 0 {
		errs.addf("external holdings %s have no cash flows in %s: every external holding needs its flows in the portfolio's cash flow files", listIDs(missing), f.path)
	}
	var unused []string
	for id := range f.assets {
		if _, ok := used[id]; !ok {
			unused = append(unused, id)
		}
	}
	if len(unused) > 0 {
		sort.Strings(unused)
		if reject == nil {
			errs.addf("cash flows of %s in %s are for no holding of the portfolio: every asset_id in a cash flow file must be a holding of its portfolio", listIDs(unused), f.path)
		} else {
			f.orphans = unused
			f.warnings = append(f.warnings, fmt.Sprintf("%s: cash flows of %s match no holding of the portfolio and are left out (the load report lists them)", f.path, listIDs(unused)))
		}
	}
	return errors.Join(errs...)
}

// scale returns a copy of x with every cash flow and balance (each
// scenario path, and the calibrated path and its accruals) and the opening
// accrued interest scaled by f.
func (x *ExternalAsset) scale(f float64) *ExternalAsset {
	p := *x
	by := func(q *Path) *Path {
		if q == nil {
			return nil
		}
		out := *q
		for _, fl := range out.fields() {
			if *fl == nil {
				continue
			}
			v := make([]float64, len(*fl))
			for t, a := range *fl {
				v[t] = f * a
			}
			*fl = v
		}
		return &out
	}
	p.Paths = make(map[int]*Path, len(x.Paths))
	for sc, fl := range x.Paths {
		p.Paths[sc] = by(fl)
	}
	p.flows, p.balances = by(x.flows), by(x.balances)
	p.accrual = make([]float64, len(x.accrual))
	for t, a := range x.accrual {
		p.accrual[t] = f * a
	}
	p.accrued *= f
	return &p
}

// writeOffToPar checks each path's par out (principal, recovery and default
// loss) adds up to the holding's opening par within 0.01% of it, and puts
// the difference on the path's last flow: a shortfall written off (a
// default loss), an overage as principal rounding (Path.Rounding); why says
// why a path misses. It changes x's paths: call it once, as they load.
func (x *ExternalAsset) writeOffToPar(paths []int, par float64) (why string) {
	for _, sc := range paths {
		p := x.Paths[sc]
		sum, last := 0.0, -1
		for t := range p.Len() {
			sum += p.out(t)
			if p.flows(t) {
				last = t
			}
		}
		if math.Abs(sum-par) > 1e-4*par {
			return fmt.Sprintf("par %v, but the principal, recovery and default loss in its cash flows%s add up to %v (more than 0.01%% apart)", par, scenarioLabel(sc), sum)
		}
		switch d := par - sum; {
		case last < 0 || d == 0:
		case d > 0:
			if p.DefaultLoss == nil {
				p.DefaultLoss = make([]float64, p.Len())
			}
			p.DefaultLoss[last] += d
		default:
			if p.Rounding == nil {
				p.Rounding = make([]float64, p.Len())
			}
			p.Rounding[last] -= d
			x.HasRounding = true
		}
	}
	return ""
}

// scenarioLabel is ", scenario n" for a path of scenario n, "" for the one path.
func scenarioLabel(sc int) string {
	if sc == 0 {
		return ""
	}
	return fmt.Sprintf(", scenario %d", sc)
}

// path returns a copy of x on scenario sc's flows (0: the one path), with
// its accruals and last month.
func (x *ExternalAsset) path(sc int) (*ExternalAsset, error) {
	p := *x
	full := x.Paths[sc]
	p.last = 0
	if full == nil {
		return nil, fmt.Errorf("cashflow_id %s has no cash flows", x.ID)
	}
	for t := full.Len(); t >= 1; t-- {
		if full.flows(t - 1) {
			p.last = t
			break
		}
	}
	if p.last == 0 {
		return nil, fmt.Errorf("cashflow_id %s has no cash flows", x.ID)
	}
	p.flows, p.balances = full.head(p.last), full
	p.accrual = make([]float64, p.last)
	prev, carried := 0, x.accrued
	for t := 1; t <= p.last; t++ {
		i := p.flows.Interest[t-1]
		if i == 0 {
			continue
		}
		if i < 0 {
			return nil, fmt.Errorf("cashflow_id %s%s: interest %v in month %d is negative: an interest payment below 0 (a net interest adjustment) is not supported",
				x.ID, scenarioLabel(sc), i, t)
		}
		if carried > i {
			return nil, fmt.Errorf("accrued_interest %v is more than the first interest payment, %v in month %d", carried, i, t)
		}
		per := (i - carried) / float64(t-prev)
		for k := prev; k < t; k++ {
			p.accrual[k] = per
		}
		prev, carried = t, 0
	}
	if carried > 0 {
		return nil, fmt.Errorf("accrued_interest %v, but cashflow_id %s pays no interest", carried, x.ID)
	}
	return &p, nil
}

// par is the principal, recovery and default loss still to come after
// month t.
func (x *ExternalAsset) par(t int) float64 {
	s := 0.0
	for u := min(t, x.flows.Len()); u < x.flows.Len(); u++ {
		s += x.flows.out(u)
	}
	return s
}

// solveBookYield finds the monthly j with book = Σ_t (accrual_t + P_t + R_t
// + L_t) / (1 + j)^t; why says why there is none.
func (x *ExternalAsset) solveBookYield(book float64) (j float64, ok bool, why string) {
	n := x.flows.Len()
	for t := range n {
		if x.parIn(t) < 0 {
			return 0, false, fmt.Sprintf("month %d's accrual + principal + default loss is negative", t+1)
		}
	}
	price := func(j float64) float64 {
		v, d, pv := 1/(1+j), 1.0, 0.0
		for t := range n {
			d *= v
			pv += x.parIn(t) * d
		}
		return pv
	}
	if j, ok = solveDecreasing(price, book, -0.04, 0.1); !ok {
		return 0, false, fmt.Sprintf("none between -40%% and 214%% a year reproduces book_value %v", book)
	}
	return j, true, ""
}

// parIn is month index t's accrual + principal + recovery + default loss
// − principal rounding, added in that order (a legacy file's exactly as
// before recovery).
func (x *ExternalAsset) parIn(t int) float64 {
	p := x.flows
	v := x.accrual[t] + p.Principal[t]
	if p.Recovery != nil {
		v += p.Recovery[t]
	}
	if p.DefaultLoss != nil {
		v += p.DefaultLoss[t]
	}
	if p.Rounding != nil {
		v -= p.Rounding[t]
	}
	return v
}

// dirtyValue is the value at the end of month t of the flows after it, at
// the curve at t + spread s.
func (x *ExternalAsset) dirtyValue(t int, s float64, cv Curve) float64 {
	var d discountSeries
	pv := 0.0
	for u := t + 1; u <= x.last; u++ {
		cf := x.flows.cash(u - 1)
		if cf == 0 {
			continue
		}
		base := 1 + cv.Rate(t, u-t) + s
		if base <= 0 {
			return math.Inf(1)
		}
		pv += cf * d.factor(base, u-t)
	}
	return pv
}

// calibrateExternal puts external asset b on the config's scenario: its
// path, par, book yield, last month (as its maturity) and the market
// spread, solved on scenario 1. b gets its own copy: ForScenario's bonds
// share the pointer with the config's.
func (c *Config) calibrateExternal(b *Bond) error {
	sc := 0
	if b.ext.HasScenarios {
		sc = c.Scenario
	}
	x, err := b.ext.path(sc)
	if err != nil {
		return err
	}
	x.bookYield, x.straight = 0, false
	if j, ok, _ := x.solveBookYield(b.BookValue); ok {
		x.bookYield = j
	} else {
		x.straight = true
	}
	if !x.parGiven {
		b.Par = x.par(0) // the legacy file's: its flows' principal and default loss
	}
	b.couponMonths = []int{x.last}
	start := c.ValuationDate.AddDate(0, 0, 1)
	b.Maturity = addMonths(start, x.last).AddDate(0, 0, -1)

	base, cv := x, Curve(zeroCurve{})
	if c.InterestRates != nil {
		if cv, err = newScenarioCurve(*c.InterestRates, 1); err != nil {
			return err
		}
		if b.ext.HasScenarios && sc != 1 {
			if base, err = b.ext.path(1); err != nil {
				return err
			}
		}
	}
	s, ok := solveDecreasing(func(s float64) float64 { return base.dirtyValue(0, s, cv) }, b.MarketValue+x.accrued, -0.5, 2)
	if !ok {
		return fmt.Errorf("no spread between -50%% and 200%% reproduces market_value %v", b.MarketValue)
	}
	b.mvSpread = s
	b.bookYield = x.bookYield
	b.ext = x
	return nil
}

// ExternalNotes are the run log's lines on the external assets for a
// projection of months months: the cash flow file, the load's warnings, and
// the assets with cash flows after the horizon, by how many months (not
// projected; they still count in book yields and market values). Nil with no
// externals.
func (c *Config) ExternalNotes(months int) []string {
	f := c.External
	if f == nil {
		return nil
	}
	n := 0
	for _, b := range c.Bonds {
		if b.ext != nil {
			n++
		}
	}
	out := []string{fmt.Sprintf("external cash flows %s (%d assets, sha256 %.12s)", f.path, n, f.sha256)}
	out = append(out, f.warnings...)
	var beyond []string
	for _, b := range c.Bonds {
		if b.ext == nil {
			continue
		}
		last := 0 // the last month with a flow, on any path
		for _, p := range b.ext.Paths {
			for t := p.Len(); t > last; t-- {
				if p.flows(t - 1) {
					last = t
					break
				}
			}
		}
		if last > months {
			beyond = append(beyond, fmt.Sprintf("%s (%d months)", b.ID, last-months))
		}
	}
	if len(beyond) > 0 {
		out = append(out, fmt.Sprintf("external cash flows after the %d-month horizon are not projected (book yields and market values still count them): %s",
			months, strings.Join(beyond, ", ")))
	}
	return out
}

// addExternalHoldings links each external holding to its cash flows.
func addExternalHoldings(s *State) {
	for i := range s.Holdings {
		s.Holdings[i].External = s.Holdings[i].Bond.ext
	}
}

// Sellable reports whether a strategy may sell holding i: it is live, not
// an external asset (hold-only in this version) and not in sale_priority's
// never tier (salepriority.go), which is unsellable exactly as an external
// asset is.
func (s *State) Sellable(i int) bool { return sellable(&s.Holdings[i]) }

func sellable(h *Holding) bool {
	return !h.Matured && h.External == nil && h.Bond.saleTier() != saleNever
}

// open reports whether h holds anything still to come: a live bond with par,
// or a live external asset (an interest-only one has none).
func (h *Holding) open() bool { return !h.Matured && (h.Par != 0 || h.External != nil) }

// step projects external holding h through month t+1, as Project does a
// bond (see the top of this file).
func (x *ExternalAsset) step(h *Holding, t int, c *Config, r *Result, s *State, cv Curve, marketValues bool) {
	month := t + 1
	f, k, accrual := x.flows, month-1, x.accrual[month-1]
	principal, interest, defaultLoss := f.Principal[k], f.Interest[k], at(f.DefaultLoss, k)
	recovery, rounding := at(f.Recovery, k), at(f.Rounding, k)
	expense := c.expenseAt(h.Bond, month) / 12 * h.BookValue

	var amort float64
	switch {
	case month == x.last:
		amort = h.Par - h.BookValue // the remaining principal at the last flow
	case x.straight:
		amort = (h.Par - h.BookValue) / float64(x.last-month+1)
	default:
		amort = h.BookValue*x.bookYield - accrual
	}
	out := amort - principal
	if f.Recovery != nil {
		out -= recovery
	}
	h.BookValue += out - defaultLoss + rounding
	h.Par -= f.out(k)
	h.AccruedInterest += accrual
	if interest != 0 {
		h.AccruedInterest = 0 // the payment settles what accrued since the last
	}
	if month == x.last {
		h.Par, h.BookValue, h.AccruedInterest, h.Matured = 0, 0, 0, true
	}

	survival, loss := 1.0, defaultLoss
	if x.ApplyDefaults {
		survival = h.Bond.survival0() * math.Pow(1-h.q, float64(month)) // survival0: before the valuation date (default_survival), 1 when not given
		if c.defaultsVary(h.Bond) {
			h.surv *= 1 - c.scaledDefault(h, month)
			survival = h.surv
		}
	}
	cash := interest + principal
	if f.Recovery != nil {
		cash += recovery
	}
	received := cash * survival
	loss += cash - received

	r.Coupons[t] += interest * survival
	r.Principal[t] += principal * survival
	if f.Prepayment != nil {
		r.Prepayment[t] += f.Prepayment[k] * survival
	}
	if f.Recovery != nil {
		r.Recovery[t] += recovery * survival
	}
	r.InterestIncome[t] += accrual
	r.Amortization[t] += amort
	r.InvestmentExpenses[t] += expense
	r.DefaultLosses[t] += loss
	if f.Rounding != nil {
		r.PrincipalRounding[t] += rounding
	}
	s.Cash += received - expense

	h.MarketValue = 0
	if marketValues && !h.Matured {
		h.MarketValue = x.dirtyValue(month, h.Bond.mvSpread, cv) - h.AccruedInterest
	}
	if x.HasBalances {
		x.reconcile(h, month, c, r, cv, marketValues)
	}
}

// remainingFlows are the file's cash flows (principal and interest, before
// any apply_defaults haircut) after the end of month, at the asset's spread.
func (x *ExternalAsset) remainingFlows(h *Holding, month int) Flows {
	fl := Flows{Spread: h.Bond.mvSpread}
	if h.Matured {
		return fl
	}
	fl.CF = make([]float64, x.last-month)
	for u := month + 1; u <= x.last; u++ {
		fl.CF[u-month-1] = x.flows.cash(u - 1)
	}
	return fl
}

// ExternalALM is the analytics of the live external holdings alone, and
// at the valuation date their vendor durations for comparison: the
// average of the holdings' vendor_duration weighted by their PV, when every
// live external gives one (HasVendor). The engine's durations are cash flow
// durations (the bump does not re-run the vendor's model).
type ExternalALM struct {
	Analytics
	VendorDuration float64
	HasVendor      bool
}

// externalALM measures the live external holdings at the end of month, or
// returns nil when there are none.
func externalALM(month int, s *State, cv Curve, tenors []int) *ExternalALM {
	var fl []Stream
	vendor, weight, every := 0.0, 0.0, true
	none := func(int) float64 { return 0 }
	for i := range s.Holdings {
		h := &s.Holdings[i]
		if h.External == nil || !h.open() {
			continue
		}
		f := h.remainingFlows(month, cv)
		fl = append(fl, Static(f))
		if d := h.External.VendorDuration; d != nil {
			w := pv(month, cv, none, []Flows{f})
			vendor += w * *d
			weight += w
		} else {
			every = false
		}
	}
	if len(fl) == 0 {
		return nil
	}
	a := &ExternalALM{Analytics: Analyze(month, cv, tenors, DefaultBump, fl...)}
	if month == 0 && every && weight > 0 {
		a.VendorDuration, a.HasVendor = vendor/weight, true
	}
	return a
}

// CheckExternalScenarios is the scenario rule for a run of n interest rate
// scenarios (n > 1): an external asset with one path uses it in every
// scenario, which the note says, unless external_cashflows says
// require_scenario_cashflows: true, which makes it an error.
func (c *Config) CheckExternalScenarios(n int) (note string, err error) {
	if c.External == nil || n < 2 {
		return "", nil
	}
	var one []string
	for _, b := range c.Bonds {
		if b.ext != nil && !b.ext.HasScenarios {
			one = append(one, b.ID)
		}
	}
	if len(one) == 0 {
		return "", nil
	}
	if c.External.require {
		return "", fmt.Errorf("%s: require_scenario_cashflows is true, but external assets %s have one path in %s for this %d-scenario run: give them a path per scenario",
			c.SourceFile, strings.Join(one, ", "), c.External.path, n)
	}
	return fmt.Sprintf("external cash flows: one path used for %d scenarios (%s)", n, strings.Join(one, ", ")), nil
}

// wal is the weighted average life in years, from the end of month, of
// the asset's remaining vendor principal on the projection's scenario
// (asset_holdings_eoy.csv's wal_years, AM4a); false when none is left.
func (x *ExternalAsset) wal(month int) (float64, bool) {
	sum, w := 0.0, 0.0
	if f := x.flows; f != nil {
		for u := month + 1; u <= x.last && u-1 < len(f.Principal); u++ {
			sum += f.Principal[u-1]
			w += f.Principal[u-1] * float64(u-month) / 12
		}
	}
	if !(sum > 0) {
		return 0, false
	}
	return w / sum, true
}
