// =============================================================================
// PRODUCT:            Every product a statutory method is registered for in
//
//	usStatMethods: whole life, preneed, endowment and term
//	(USL01_2a, us_stat_life.go); spia (USL01_2c,
//	us_stat_payout.go); fda (USL01_3d, us_stat_carvm.go); fia
//	(us_stat_ag35.go); ul (USL02_1, us_stat_ul.go); iswl (UC2a,
//	us_stat_iswl.go); iul (UC2b, us_stat_iul.go). A line of
//	any other product is refused (CheckLine).
//
// VALUATION BASIS:    US statutory formulaic (pre-PBR) reserves, by product
//
//	and issue-date band, on the valuation basis file the
//	config names (valuation_basis; us_stat_basis.go).
//
// REGULATORY REGIME:  US statutory (NAIC), formulaic; not vetted
// CONFIG:             a reserve config with method: us_stat and
//
//	valuation_basis: <file>, relative to the config.
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// The method is a router. For each policy it finds the band of the line's
// product that covers the policy's issue date in the valuation-basis file
// (issued_from ≤ issue date ≤ issued_to), the policy's guarantee duration
// and the band's rates (us_stat_basis.go), and calls the product's
// statutory method (usStatMethods, filled in this file: no registry at
// init). A method gives the reserve per policy at the end of each policy
// month from issue, on the valuation basis alone (never the projection's
// experience assumptions); the router holds it for the policies in force at
// each projection month-end (cf.Reserves) and at the valuation date (the
// opening reserve).
//
// The method reads the line's product, bound per line by the runner
// (Basis.ForProduct): a reserve config can be shared by lines of different
// products.
//
// Simplifications to review:
//   - The method is unvetted: no credentialed reviewer has checked it, and
//     the run log says so for every line on it. The numbers are not for
//     filing.
//   - The life products' method is us_stat_life.go's, spia's
//     us_stat_payout.go's, fda's us_stat_carvm.go's, fia's us_stat_ag35.go's,
//     ul's us_stat_ul.go's, iswl's us_stat_iswl.go's and iul's
//     us_stat_iul.go's, each with its own simplifications; a band's method
//     option chooses VM-20's net premium reserve (usStatBandMethods).
//   - A method whose per-policy reserve depends on a state the projection
//     follows (usStatFiller: the payout annuity's annuitant states, a
//     deferred annuity's account value) fills the month-end reserves itself
//     from the projection.
//   - The policies in force at a month-end are the next month's opening in
//     force (CashFlows.InForce[t+1]); in the last projection month, that
//     month's opening less its deaths, lapses, expiries, maturities and CI
//     claims (pinned against a projection by TestUSStatInForceCounts).
//   - Opening extended term insurance and elections on eligible policies
//     are refused because the base in-force count excludes converted policies.
//   - Active attached term riders are refused. Other attached riders are
//     excluded from the reserve, with one counted note per line.
//   - Conversion options are not counted in the guarantee duration (see
//     us_stat_basis.go).
package reserves

import (
	"fmt"
	"sync/atomic"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// USStat is the us_stat reserve method: US statutory formulaic reserves,
// routed by product and issue-date band.
type USStat struct {
	basis   *usStatBasis
	product string // the line's product (ForProduct); "" until bound
	// pricing is the line's best-estimate basis (ForLineAssumptions), read
	// by ix_c_qualifying_table pricing, and tally the line's AG IX run-log
	// tally (us_stat_ag9.go); nil until bound.
	pricing *assumptions.Basis
	tally   *ag9Tally
	// zeros is the line's count of policies whose net premium reserve came
	// out negative and is held at 0 (us_stat_life.go); nil until bound.
	zeros *zeroFloorTally
	// xxx is the line's Model 830 run-log tally (us_stat_xxx.go); nil
	// until bound.
	xxx *xxxTally
	// strategies is the line's AG 35 count by case of the policies holding
	// several strategies (us_stat_ag35_strategies.go); nil until bound.
	strategies *strategiesTally
	// blocks are the line's AG IX-B blocks (us_stat_ag9b.go), tested once
	// before its projection; nil until bound.
	blocks *ag9bBlocks
	// riderRecords counts valued records with attached riders. Nil until bound.
	riderRecords *atomic.Int64
}

// usStatMethod is a product's statutory method.
type usStatMethod interface {
	// policyValues gives the reserve per policy at the end of policy months
	// 0..last from issue (index k is the end of policy month k; 0 is the
	// issue date), on the policy's resolved valuation basis; end is an
	// endowment line's terms for the policy (nil on another line).
	policyValues(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, end *assumptions.PolicyEndowment) ([]float64, error)
	// label names the method for a policy's band (policy_summary.csv
	// reserve_method).
	label(pb *usStatPolicyBasis) string
}

// usStatTimed is a method that reports, besides the reserve per policy (with
// the deficiency reserve in it) and the deficiency reserve (as
// usStatAdjusted), a deferred premium asset and whether all are held per
// policy in force at the start of the policy year (the mean reserve,
// us_stat_timing.go).
type usStatTimed interface {
	monthEndValues(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, end *assumptions.PolicyEndowment, cv issueCVs) (lifeMonthEnd, error)
}

// usStatFiller is a method that fills cf.Reserves itself, from the
// projection's own state counts (a payout annuity's annuitant states), and
// returns the reserve at the valuation date.
type usStatFiller interface {
	fillReserves(s *projection.Summary, pb *usStatPolicyBasis, cf *projection.CashFlows) (float64, error)
}

// usStatAdjusted is a method whose values carry the US statutory
// adjustments (us_stat_life_adjust.go): the reserve with the deficiency
// reserve in it, and the deficiency reserve (nil when the band has none),
// on the line's cash values from issue cv (the 1985 test).
type usStatAdjusted interface {
	adjustedValues(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, end *assumptions.PolicyEndowment, cv issueCVs) (reserve, deficiency []float64, err error)
}

// usStatMethods are the statutory methods by product. Each spec that adds
// one registers it here.
var usStatMethods = map[string]usStatMethod{
	projection.ProductWholeLife: usStatLife{}, // USL01_2a (us_stat_life.go)
	projection.ProductPreneed:   usStatLife{},
	projection.ProductEndowment: usStatLife{},
	projection.ProductTerm:      usStatLife{},
	projection.ProductSPIA:      usStatPayout{}, // USL01_2c (us_stat_payout.go)
	projection.ProductFIA:       usStatIndexedCARVM{},
	projection.ProductFDA:       usStatCARVM{}, // USL01_3d (us_stat_carvm.go)
	projection.ProductUL:        usStatUL{},    // USL02_1 Phase 4 (us_stat_ul.go)
	projection.ProductISWL:      usStatISWL{},  // UC2a (us_stat_iswl.go)
	projection.ProductIUL:       usStatIUL{},   // UC2b (us_stat_iul.go)
}

// usStatBandMethods are the methods a band chooses with its method option
// in place of its product's (a term band's vm20_npr). Each spec that adds
// one registers it here.
var usStatBandMethods = map[string]usStatMethod{
	methodVM20NPR:                     usStatVM20NPR{},   // US1b (us_stat_vm20_npr.go)
	methodVM20NPR + ":" + nprAllOther: usStatVM20Other{}, // US1c (us_stat_vm20_other.go)
	methodVM20NPR + ":" + nprULSG:     usStatVM20ULSG{},  // US1c (us_stat_vm20_ulsg.go)
}

// bandMethod is the method a policy's band chooses, nil for its product's.
func bandMethod(b *usStatBand) usStatMethod {
	if b.life == nil {
		return nil
	}
	return usStatBandMethods[b.life.bandKey()]
}

// usStatRecordRouted is a band method that sends some records to another
// method (VM-20: a universal life record with no secondary guarantee, or
// the record of a universal-life-type product on an All Other band, to the
// All Other route, us_stat_vm20_fund.go).
type usStatRecordRouted interface {
	forRecord(product string, s *projection.Summary) usStatMethod
}

// recordBandMethod is the method a policy's band chooses for its record (s,
// of product), nil for its product's.
func recordBandMethod(product string, b *usStatBand, s *projection.Summary) usStatMethod {
	m := bandMethod(b)
	if r, ok := m.(usStatRecordRouted); ok {
		return r.forRecord(product, s)
	}
	return m
}

// usStatComing names, for a product with no method yet, the spec that adds
// it. The products not in the USL01 series are the feature table's
// (projection.ProductStatDeferred).
var usStatComing = map[string]string{
	projection.ProductSPIA: "USL01_2c",
}

func newUSStat(f *file) (projection.ReserveBasis, []error) {
	errs := noKeys("us_stat", map[string]bool{"discount_rate": f.DiscountRate != nil, "anchor": f.Anchor != nil, "anchor_missing_groups": f.AnchorMissingGroups != nil})
	if f.ValuationBasis == nil || *f.ValuationBasis == "" {
		errs = append(errs, yamlx.Missing("valuation_basis", "the valuation-basis file, relative to this config"))
	}
	if len(errs) > 0 {
		return nil, errs
	}
	b, err := loadUSStatBasisWith(yamlx.Rel(f.path, *f.ValuationBasis), f.allowAG38MethodII)
	if err != nil {
		return nil, []error{fmt.Errorf("valuation_basis: %w", err)}
	}
	return &USStat{basis: b}, nil
}

// Name describes the method.
func (u *USStat) Name() string {
	return "US statutory (" + u.basis.label.ValuationBasis + "; unvetted)"
}

// notes are the run-log notes for a line of product on the basis: each
// spia band whose ag9b_rate_year is premium_received, read at the issue
// date (no in-force field records the date the consideration was received);
// a life band's age-basis conversion and term valued without XXX
// (usStatBasis.Notes).
func (u *USStat) notes(product string) []string {
	var out []string
	for _, b := range u.basis.products[product] {
		if b.payout != nil && b.payout.rateYear == rateYearPremiumReceived {
			out = append(out, fmt.Sprintf("valuation basis %s, product %s, band %s: ag9b_rate_year premium_received: no in-force field records the date the consideration was received, so the issue date stands for it",
				u.basis.SourceFile, product, b.name))
		}
	}
	for _, n := range u.basis.Notes(product) {
		out = append(out, "reserves on method us_stat: "+n)
	}
	if _, ok := usStatMethods[product].(usStatUL); ok && u.basis.hasBandNotMethod(product, methodVM20NPR) {
		out = append(out, "reserves on method us_stat: universal life on Model 585 and Model 830 §7 with AG 38 8A–8C / 8E Method I (unvetted; annual zero-to-zero premiums; zero valuation lapse); 2020+ and vm20_elected business retain the prior Model 585 / §7 calculation: AG38 excluded; VM-20 NOT CALCULATED. Section 8D block overlay and 8C asset adequacy additions are not included; Method II and multi-charge designs are refused (us_stat_ag38.go); ul_585_reserve_eom, sg_basic_reserve_eom and sg_deficiency_reserve_eom are its parts")
	}
	if _, ok := usStatMethods[product].(usStatISWL); ok {
		out = append(out, iswlNote)
	}
	return out
}

// InputFiles are the files the valuation basis read, by run_inputs.csv role.
func (u *USStat) InputFiles() map[string][]string { return u.basis.InputFiles() }

// checkProduct refuses a product with no statutory method, or one the
// valuation basis has no bands for.
func (u *USStat) checkProduct(product string) error {
	if usStatMethods[product] == nil {
		return noUSStatMethod(product)
	}
	_, err := u.basis.bands(product)
	return err
}

// noUSStatMethod is the refusal of a product with no statutory method.
func noUSStatMethod(product string) error {
	if spec, ok := usStatComing[product]; ok {
		return fmt.Errorf("us_stat has no method for product %s yet (%s)", product, spec)
	}
	if projection.ProductStatDeferred(product) {
		return fmt.Errorf("us_stat has no method for product %s: not in this series (USL01_overview, Deferred)", product)
	}
	return fmt.Errorf("us_stat has no method for product %s", product)
}

// PolicyReserves is PolicyReservesWith with no cash values from issue (a
// band with endowment_test_1985 then refuses a policy the test applies to).
func (u *USStat) PolicyReserves(s *projection.Summary, cf *projection.CashFlows) (float64, error) {
	return u.PolicyReservesWith(s, cf, projection.IssueCashValues{})
}

// PolicyReservesWith holds the product's statutory reserve per policy for
// the policies in force at each month-end, and returns it at the valuation
// date; cvs values the line's cash values from issue (the 1985 test). A
// band with deficiency or cash_value_floor also writes the adjustment
// columns (CashFlows.StatAdjustments), and with cash_value_floor holds at
// least the base plus PUA cash value per policy (excluding separately
// carried dividend accumulations) at each month-end and at
// the valuation date.
func (u *USStat) PolicyReservesWith(s *projection.Summary, cf *projection.CashFlows, cvs projection.IssueCashValues) (float64, error) {
	s.ReserveIncludesAccumulations = false
	if u.product == "" {
		return 0, fmt.Errorf("us_stat: the method has no product (bind it to the line with ForProduct)")
	}
	m := usStatMethods[u.product]
	if m == nil {
		return 0, noUSStatMethod(u.product)
	}
	mp := &s.ModelPoint
	if mp.Traditional.ETI != nil || cf.ETI.CanElect(mp) {
		return 0, extendedTermReserveRefusal()
	}
	if cf.Riders.HasActiveTermRider() {
		return 0, attachedTermReserveRefusal()
	}
	pb, err := u.basis.resolve(u.product, mp)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", mp.ID, err)
	}
	pb.pricing, pb.tally, pb.blocks, pb.zeros, pb.xxx, pb.strategies.tally = u.pricing, u.tally, u.blocks, u.zeros, u.xxx, u.strategies
	if bm := recordBandMethod(u.product, pb.band, s); bm != nil {
		m = bm
	}
	if f, ok := m.(usStatFiller); ok {
		opening, err := f.fillReserves(s, pb, cf)
		if err != nil {
			return 0, fmt.Errorf("%s: %w", mp.ID, err)
		}
		s.ReserveMethod = m.label(pb)
		if s.UniversalLife != nil && len(s.UniversalLife.SecondaryGuarantees) > 1 {
			switch m.(type) {
			case usStatUL, usStatIUL, usStatVM20ULSG:
				s.ReserveMethod += ". " + greatestULGuaranteeNote + "."
			}
		}
		u.noteRiders(mp, cf)
		return opening, nil
	}
	start, n := mp.DurationMonths, len(cf.Reserves)
	last := max(start+n, 0)
	var me lifeMonthEnd
	cv := func(months int) ([]float64, error) { return cvs.Values(mp, months) }
	switch x := m.(type) {
	case usStatTimed:
		me, err = x.monthEndValues(mp, pb, last, s.Endowment, cv)
	case usStatAdjusted:
		me.reserve, me.deficiency, err = x.adjustedValues(mp, pb, last, s.Endowment, cv)
	default:
		me.reserve, err = m.policyValues(mp, pb, last, s.Endowment)
	}
	if err != nil {
		return 0, fmt.Errorf("%s: %w", mp.ID, err)
	}
	v, def := me.reserve, me.deficiency
	// The deposit is already a separate liability. Compare the reserve with
	// the base plus PUA cash value captured before deposits entered it.
	floorCV, openingFloorCV := cf.CashValueEOM, s.OpeningCashValue
	if cf.Par != nil {
		floorCV, openingFloorCV = cf.Par.CashValueWithoutAccumulations, cf.Par.OpeningCashValueWithoutAccumulations
	}
	pua := holdParReserves(s, cf, me.pua)
	puaAt := func(t int) float64 {
		if pua == nil {
			return 0
		}
		return pua.Reserve[t]
	}
	s.ReserveMethod = m.label(pb)
	at := func(x []float64, k int) float64 {
		if k < 0 || k >= len(x) {
			return 0
		}
		return x[k]
	}
	// The policies a month-end's values are held for: those in force at the
	// month-end.
	count := func(t int) float64 { return inForceAtEnd(cf, t) }
	var adj *lifeAdjust
	if pb.band.life != nil && pb.band.life.adjust.columns() {
		adj = &pb.band.life.adjust
	}
	if adj == nil {
		for t := range cf.Reserves {
			cf.Reserves[t] = count(t)*at(v, start+t+1) + puaAt(t)
		}
	} else {
		dCol, fCol := cf.StatAdjustments()
		for t := range cf.Reserves {
			inForce, r := count(t), at(v, start+t+1)
			if pua != nil && inForce > 0 {
				r += puaAt(t) / inForce
			}
			if adj.floor {
				var excess float64
				r, excess = floorAtCashValue(r, floorCV[t])
				fCol[t] = inForce * excess
			}
			cf.Reserves[t] = inForce * r
			dCol[t] = inForce * at(def, start+t+1)
		}
	}
	if me.asset != nil {
		dp := cf.DeferredPremiumAsset()
		for t := range dp {
			dp[t] = count(t) * at(me.asset, start+t+1)
		}
		if len(cf.InForce) > 0 {
			// At the valuation date, for the policies in force then (VM-20
			// 2.A's B; no output writes it).
			cf.DeferredPremium.Opening = cf.InForce[0] * at(me.asset, start)
		}
	}
	opening := 0.0
	if len(cf.InForce) > 0 {
		r := at(v, start)
		if pua != nil && cf.InForce[0] > 0 {
			r += pua.Opening / cf.InForce[0]
		}
		if adj != nil && adj.floor && mp.PolicyCount > 0 {
			r, _ = floorAtCashValue(r, openingFloorCV/mp.PolicyCount)
		}
		opening = cf.InForce[0] * r
	}
	u.noteRiders(mp, cf)
	return opening, nil
}

func (u *USStat) noteRiders(mp *projection.ModelPoint, cf *projection.CashFlows) {
	if u.riderRecords == nil || cf.Riders == nil {
		return
	}
	for _, rider := range cf.Riders.ByRider {
		if rider.Kind != assumptions.RiderTerm {
			u.riderRecords.Add(int64(max(mp.Records, 1)))
			return
		}
	}
}

// inForceAtEnd is the policies in force at the end of projection month t.
func inForceAtEnd(cf *projection.CashFlows, t int) float64 {
	if t+1 < len(cf.InForce) {
		return cf.InForce[t+1]
	}
	return cf.InForce[t] - cf.Deaths[t] - cf.Lapses[t] - cf.Expiries[t] - cf.MaturityCount[t] - cf.CIClaimants[t]
}
