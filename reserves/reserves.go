// Package reserves holds the reserve methods (reserves.go lists them, one
// file each) and the nonforfeiture bases, one file per basis and
// regulatory regime (us_snfl_nonforfeiture.go).
package reserves

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// Basis is a reserve method loaded from a config file.
type Basis struct {
	projection.ReserveBasis
	Method string // the config's method key
	// Anchor scales the line's aggregate reserve path, per group, so the
	// opening reserve equals the line's ledger (anchor: ledger;
	// pv_cash_flows only). The runner does the scaling (anchor.go there).
	Anchor bool
	// AnchorMissingUnscaled leaves a group the ledger lacks unscaled
	// (anchor_missing_groups: unscaled); otherwise such a group is an error.
	AnchorMissingUnscaled bool
	SourceFile            string
	SourceSHA256          string
}

// file is the YAML form of a reserve config: the method, and the keys the
// methods take. A method that needs a new key adds it here.
type file struct {
	Method              *string  `yaml:"method"`
	DiscountRate        *float64 `yaml:"discount_rate" blank:"0" blankclass:"rate"` // no method takes it: pv_cash_flows reads the line's
	Anchor              *string  `yaml:"anchor"`                                    // pv_cash_flows: "ledger"
	AnchorMissingGroups *string  `yaml:"anchor_missing_groups"`                     // pv_cash_flows with anchor: "error" (default) or "unscaled"
	ValuationBasis      *string  `yaml:"valuation_basis"`                           // us_stat: the valuation-basis file, relative to the config

	allowAG38MethodII bool
	path              string // the config's path, for paths relative to it
}

// methods are the reserve methods a config can name. To add one, write it in
// its own file as a projection.ReserveBasis and register its constructor
// here; the constructor checks the keys it takes and rejects the others.
var methods = map[string]func(f *file) (projection.ReserveBasis, []error){
	"pv_cash_flows": newPVCashFlows,
	"account_value": newAccountValue,
	"cash_value":    newCashValue,
	"us_stat":       newUSStat,
}

// Methods lists the method keys a config can name.
func Methods() []string {
	out := make([]string, 0, len(methods))
	for k := range methods {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Load reads a reserve config. Unknown or missing keys are errors.
func Load(path string) (*Basis, error) {
	return load(path, false)
}

// LoadForValuation accepts an AG 38 Method II band so a statutory close
// can count its records as not valued.
func LoadForValuation(path string) (*Basis, error) {
	return load(path, true)
}

func load(path string, allowAG38MethodII bool) (*Basis, error) {
	f := file{allowAG38MethodII: allowAG38MethodII}
	yf, err := yamlx.Load(path, &f)
	if err != nil {
		return nil, err
	}
	f.path = path
	if f.Method == nil {
		return nil, fmt.Errorf("%s: %w", path, yamlx.Missing("method", "one of "+strings.Join(Methods(), ", ")))
	}
	method, err := yamlx.Choice("method", *f.Method, Methods()...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	rb, errs := methods[method](&f)
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &Basis{ReserveBasis: rb, Method: method, SourceFile: path, SourceSHA256: yf.SHA256,
		Anchor: f.Anchor != nil, AnchorMissingUnscaled: f.AnchorMissingGroups != nil && *f.AnchorMissingGroups == "unscaled"}, nil
}

// ForLine returns the basis for a line whose liability discount_rate is
// rate: pv_cash_flows at that rate, as a copy, so that lines sharing one
// reserve file each have their own; the other methods as they are. Nil
// stays nil.
func (b *Basis) ForLine(rate float64) *Basis {
	if b == nil {
		return nil
	}
	if _, ok := b.ReserveBasis.(PVCashFlows); !ok {
		return b
	}
	c := *b
	c.ReserveBasis = PVCashFlows{Rate: rate}
	return &c
}

// PolicyReservesWith passes the line's cash values from issue to methods
// that read them (Model 830's unusual cash values and the 1985 endowment
// test). Other methods retain their ordinary PolicyReserves calculation.
func (b *Basis) PolicyReservesWith(s *projection.Summary, cf *projection.CashFlows, cv projection.IssueCashValues) (float64, error) {
	if r, ok := b.ReserveBasis.(projection.IssueCashValueReserve); ok {
		return r.PolicyReservesWith(s, cf, cv)
	}
	return b.ReserveBasis.PolicyReserves(s, cf)
}

// ReserveCredit writes the method's credit for reinsurance ceded when it has
// one (projection.ReserveCreditBasis: us_stat's VM-20 NPR,
// us_stat_vm20_npr.go); nothing for any other method.
func (b *Basis) ReserveCredit(s *projection.Summary, cf *projection.CashFlows) error {
	if r, ok := b.ReserveBasis.(projection.ReserveCreditBasis); ok {
		return r.ReserveCredit(s, cf)
	}
	return nil
}

// ForProduct returns the basis for a line of product: us_stat bound to the
// product, as a copy, so that lines of different products sharing one
// reserve file each route their own; account_value and cash_value on a UL
// or IUL line labelled "(not a statutory reserve)"; the other methods as
// they are. Nil stays nil.
func (b *Basis) ForProduct(product string) *Basis {
	if b == nil {
		return nil
	}
	notStat := projection.ProductAVReserveNotStatutory(product)
	switch r := b.ReserveBasis.(type) {
	case *USStat:
		c, cu := *b, *r
		cu.product = product
		c.ReserveBasis = &cu
		return &c
	case AccountValue:
		c := *b
		c.ReserveBasis = AccountValue{notStatutory: notStat}
		return &c
	case CashValue:
		c := *b
		c.ReserveBasis = CashValue{notStatutory: notStat}
		return &c
	}
	return b
}

// ForLineAssumptions returns the basis for a line whose assumptions are
// basis: us_stat, as a copy, with the line's best-estimate mortality
// (ix_c_qualifying_table pricing, us_stat_ag9.go) and a run-log tally of its
// own (RecordNotes); the other methods as they are. Nil stays nil.
func (b *Basis) ForLineAssumptions(basis *assumptions.Basis) *Basis {
	if b == nil {
		return nil
	}
	u, ok := b.ReserveBasis.(*USStat)
	if !ok {
		return b
	}
	c, cu := *b, *u
	cu.pricing, cu.tally, cu.blocks, cu.zeros, cu.xxx, cu.strategies = basis, &ag9Tally{}, &ag9bBlocks{}, &zeroFloorTally{}, &xxxTally{}, &strategiesTally{}
	cu.riderRecords = &atomic.Int64{}
	c.ReserveBasis = &cu
	return &c
}

// RefusesProduct is the method's refusal of a product it has no method or
// no bands for (us_stat: CheckLine's, without the file's path); nil for a
// product it values and for every other method. A reserve basis override
// reads it before projecting (the VM-20 chapter's NPR on an indexed UL or
// ISWL line, US4 question 10).
func (b *Basis) RefusesProduct(product string) error {
	if b == nil {
		return nil
	}
	if u, ok := b.ReserveBasis.(*USStat); ok {
		return u.checkProduct(product)
	}
	return nil
}

// CheckMortality checks a line of product whose assumptions are basis has
// the best-estimate mortality the method reads (us_stat: a band with
// ix_c_qualifying_table pricing); nil for the other methods.
func (b *Basis) CheckMortality(product string, basis *assumptions.Basis) error {
	if u, ok := b.ReserveBasis.(*USStat); ok {
		return u.checkPricing(product, basis)
	}
	return nil
}

// ResetRecordNotes empties the method's notes on the model points it
// values (us_stat on a payout line: their AG IX classifications); nothing
// for the other methods or a basis not bound by ForLineAssumptions.
func (b *Basis) ResetRecordNotes() {
	if u, ok := b.ReserveBasis.(*USStat); ok {
		u.tally.reset()
		u.zeros.reset()
		u.xxx.reset()
		u.strategies.reset()
		if u.riderRecords != nil {
			u.riderRecords.Store(0)
		}
	}
}

// RecordNotes are the method's run-log notes on the model points it valued
// since ResetRecordNotes (us_stat on a payout line: counts by AG IX
// classification, rate and impairment, and the first yamlx.MaxRecordNotes
// model points' classifications; on a life line: the policies whose net
// premium reserve was held at 0 and a count of records whose reserves
// exclude attached riders); none for the other methods.
func (b *Basis) RecordNotes() []string {
	if u, ok := b.ReserveBasis.(*USStat); ok {
		notes := append(append(append(u.blocks.notes(), u.tally.lines()...), u.zeros.lines()...), u.xxx.lines()...)
		notes = append(notes, u.strategies.lines()...)
		if u.riderRecords != nil {
			if n := u.riderRecords.Load(); n > 0 {
				notes = append(notes, fmt.Sprintf("The US statutory reserve is the base policy's. These riders' reserves are not included. (%d records)", n))
			}
		}
		return notes
	}
	return nil
}

// WantsBlocks reports whether the method tests blocks of the line's
// in-force before its projection (us_stat on a payout line with a band's
// ag9b_method, us_stat_ag9b.go), not yet done: the runner then passes every
// record to ObserveBlock and calls FinishBlocks.
func (b *Basis) WantsBlocks() bool {
	if u, ok := b.ReserveBasis.(*USStat); ok {
		return u.wantsBlocks()
	}
	return false
}

// ObserveBlock adds an in-force record to its AG IX-B block.
func (b *Basis) ObserveBlock(mp *projection.ModelPoint) {
	if u, ok := b.ReserveBasis.(*USStat); ok {
		u.observe(mp)
	}
}

// FinishBlocks tests the blocks observed (once per line).
func (b *Basis) FinishBlocks() {
	if u, ok := b.ReserveBasis.(*USStat); ok {
		u.blocks.finish()
	}
}

// Notes are the method's run-log notes for a line of product (us_stat: a
// reading a band's options rest on, an age-basis conversion, term valued
// without XXX); none for the other methods.
func (b *Basis) Notes(product string) []string {
	if u, ok := b.ReserveBasis.(*USStat); ok {
		return u.notes(product)
	}
	return nil
}

// InputFiles are the files a method read besides its config, by
// run_inputs.csv role (us_stat: its valuation basis, the files it extends,
// its rate tables and valuation tables); nil for a method with none.
func (b *Basis) InputFiles() map[string][]string {
	if n, ok := b.ReserveBasis.(interface{ InputFiles() map[string][]string }); ok {
		return n.InputFiles()
	}
	return nil
}

// ValuesLoans reports whether the method values the policy loan flows
// (pv_cash_flows), so that its reserve is already net of the loan.
func (b *Basis) ValuesLoans() bool {
	v, ok := b.ReserveBasis.(interface{ ValuesLoans() bool })
	return ok && v.ValuesLoans()
}

// CheckLine checks the method suits a line of business, so that no line
// holds a reserve of 0 for want of what the method reads: account_value only
// for products fda, fia, ul, iswl and iul (the products with an account
// value), cash_value only for a line with cash values (an FDA, FIA, UL, ISWL
// or IUL, or traditional life with a nonforfeiture basis or a cash_values
// block); us_stat only for a product with a statutory method and bands in
// its valuation basis.
func (b *Basis) CheckLine(product string, cashValues bool) error {
	switch {
	case b.Method == "us_stat":
		if err := b.ReserveBasis.(*USStat).checkProduct(product); err != nil {
			return fmt.Errorf("%s: %w", b.SourceFile, err)
		}
	case b.Method == "account_value" && !projection.ProductTakesAccountValue(product):
		return fmt.Errorf("%s: method account_value is for products fda, fia, ul, iswl and iul, which have an account value; product %s has none", b.SourceFile, product)
	case b.Method == "cash_value" && !projection.ProductHasCashValues(product):
		return fmt.Errorf("%s: method cash_value needs cash values, which product spia does not have", b.SourceFile)
	case b.Method == "cash_value" && !cashValues:
		return fmt.Errorf("%s: method cash_value needs cash values: give the line a nonforfeiture basis or its assumptions a cash_values block", b.SourceFile)
	}
	return nil
}

// noKeys reports each key in keys that is set, for a method that does not take it.
func noKeys(method string, keys map[string]bool) []error {
	var errs []error
	for _, k := range sortedKeys(keys) {
		if keys[k] {
			errs = append(errs, fmt.Errorf("method %s takes no %q", method, k))
		}
	}
	return errs
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
