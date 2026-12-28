package projection

import (
	"fmt"
	"slices"
)

// Column sets: each struct of monthly columns (CashFlows, the per-feature
// flows, Aggregate and its sub-aggregates) lists its columns once, here or
// next to the struct, and its alloc, clear, clone and same-type add (Merge)
// come from that list. Adds between two types (an Aggregate from a
// CashFlows, a TreatyAggregate from a CededFlows) come from a declared list
// of pairs. TestColumnSets fails when a list misses a field.
//
// Every add is dst[t] += src[t], each cell on its own, so the order the
// columns are visited in moves no result.

// col is one monthly column of a struct S, by name: a float column (get),
// or, with ops, an embedded struct with its own set (embed) or a column of
// another element type (sliceCol).
type col[S any] struct {
	name string
	get  func(*S) *[]float64
	ops  colOps[S] // nil for a float column
}

// colOps is what a set does with an entry that is not a float column.
type colOps[S any] interface {
	alloc(s *S, n int)
	clear(s *S)
	clone(dst, src *S)
	add(dst, src *S)
	addAt(dst, src *S, t int)
	copyAt(dst, src *S, t int)
	field(s *S) any // a pointer to the field, for the completeness test
}

// colSet lists S's monthly columns, in a fixed order.
type colSet[S any] []col[S]

// alloc sets each column to n zero months.
func (cs colSet[S]) alloc(s *S, n int) {
	for _, c := range cs {
		if c.ops != nil {
			c.ops.alloc(s, n)
			continue
		}
		*c.get(s) = make([]float64, n)
	}
}

// allocBlock is alloc with every float column cut from one array (one
// allocation in place of one a column), each capped at its length, so an
// append to one never writes into the next.
func (cs colSet[S]) allocBlock(s *S, n int) {
	k := 0
	for _, c := range cs {
		if c.ops == nil {
			k++
		}
	}
	block := make([]float64, k*n)
	for _, c := range cs {
		if c.ops != nil {
			c.ops.alloc(s, n)
			continue
		}
		*c.get(s), block = block[:n:n], block[n:]
	}
}

// clear zeroes each column in place.
func (cs colSet[S]) clear(s *S) {
	for _, c := range cs {
		if c.ops != nil {
			c.ops.clear(s)
			continue
		}
		clear(*c.get(s))
	}
}

// clearFrom zeroes months from on of each float column (a column with ops
// is left as it is).
func (cs colSet[S]) clearFrom(s *S, from int) {
	for _, c := range cs {
		if c.ops == nil {
			clear((*c.get(s))[from:])
		}
	}
}

// clone sets each column of dst to a copy of src's (nil stays nil). It is
// a copy, not an add into zeros: a -0 stays -0.
func (cs colSet[S]) clone(dst, src *S) {
	for _, c := range cs {
		if c.ops != nil {
			c.ops.clone(dst, src)
			continue
		}
		*c.get(dst) = append([]float64(nil), *c.get(src)...)
	}
}

// add adds each column of src into dst's: dst[t] += src[t].
func (cs colSet[S]) add(dst, src *S) {
	for _, c := range cs {
		if c.ops != nil {
			c.ops.add(dst, src)
			continue
		}
		d, x := *c.get(dst), *c.get(src)
		for t := range d {
			d[t] += x[t]
		}
	}
}

// addAt adds month t of each column of src into dst's.
func (cs colSet[S]) addAt(dst, src *S, t int) {
	for _, c := range cs {
		if c.ops != nil {
			c.ops.addAt(dst, src, t)
			continue
		}
		(*c.get(dst))[t] += (*c.get(src))[t]
	}
}

// copyAt copies month t of each column of src into dst's.
func (cs colSet[S]) copyAt(dst, src *S, t int) {
	for _, c := range cs {
		if c.ops != nil {
			c.ops.copyAt(dst, src, t)
			continue
		}
		(*c.get(dst))[t] = (*c.get(src))[t]
	}
}

// copyAll copies every month of each float column of src into dst's, in
// place (the built-in copy, no allocation; a column with ops is left as it
// is). copyAt for each month, whole columns at a time.
func (cs colSet[S]) copyAll(dst, src *S) {
	for _, c := range cs {
		if c.ops == nil {
			copy(*c.get(dst), *c.get(src))
		}
	}
}

// cloneFlows copies f: the struct copy carries its scalars and flags, and
// cols re-points every column at a copy. nil stays nil. Not for a struct
// with a nested slice of structs or a map: those keep their own clone.
func cloneFlows[T any](f *T, cols colSet[T]) *T {
	if f == nil {
		return nil
	}
	c := *f
	cols.clone(&c, f)
	return &c
}

// orNew returns *p, first making it with n zero months when nil: a
// group's feature aggregate, made on its first policy or merge.
func orNew[T any](p **T, n int, cols colSet[T]) *T {
	if *p == nil {
		*p = new(T)
		cols.alloc(*p, n)
	}
	return *p
}

// reuse returns *p sized to n months, making it only when nil or of
// another length (read on cols' first float column); the caller clears it
// where its contents must not carry over.
func reuse[T any](p **T, n int, cols colSet[T]) *T {
	if *p == nil || len(*firstFloat(cols)(*p)) != n {
		*p = new(T)
		cols.alloc(*p, n)
	}
	return *p
}

// firstFloat is the getter of cols' first float column.
func firstFloat[S any](cols colSet[S]) func(*S) *[]float64 {
	for _, c := range cols {
		if c.ops == nil {
			return c.get
		}
	}
	panic("projection: a column set with no float column")
}

// names lists the columns' names, in order.
func (cs colSet[S]) names() []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.name
	}
	return out
}

// embed is the entry of a struct E embedded in S (or held in a field of
// S) that has its own set: one entry, which applies E's set.
func embed[S, E any](name string, get func(*S) *E, set colSet[E]) col[S] {
	return col[S]{name: name, ops: embedded[S, E]{get: get, set: set}}
}

type embedded[S, E any] struct {
	get func(*S) *E
	set colSet[E]
}

func (x embedded[S, E]) alloc(s *S, n int)         { x.set.alloc(x.get(s), n) }
func (x embedded[S, E]) clear(s *S)                { x.set.clear(x.get(s)) }
func (x embedded[S, E]) clone(dst, src *S)         { x.set.clone(x.get(dst), x.get(src)) }
func (x embedded[S, E]) add(dst, src *S)           { x.set.add(x.get(dst), x.get(src)) }
func (x embedded[S, E]) addAt(dst, src *S, t int)  { x.set.addAt(x.get(dst), x.get(src), t) }
func (x embedded[S, E]) copyAt(dst, src *S, t int) { x.set.copyAt(x.get(dst), x.get(src), t) }
func (x embedded[S, E]) field(s *S) any            { return x.get(s) }

// sliceCol is the entry of a monthly column of another element type
// ([]time.Time, []int, []bool, []string): alloc, clear, clone and copyAt
// as a float column's; it cannot be added.
func sliceCol[S, E any](name string, get func(*S) *[]E) col[S] {
	return col[S]{name: name, ops: sliceOf[S, E]{name: name, get: get}}
}

type sliceOf[S, E any] struct {
	name string
	get  func(*S) *[]E
}

func (x sliceOf[S, E]) alloc(s *S, n int) { *x.get(s) = make([]E, n) }
func (x sliceOf[S, E]) clear(s *S)        { clear(*x.get(s)) }
func (x sliceOf[S, E]) clone(dst, src *S) { *x.get(dst) = append([]E(nil), *x.get(src)...) }
func (x sliceOf[S, E]) add(dst, src *S)   { panic("projection: column " + x.name + " cannot be added") }
func (x sliceOf[S, E]) addAt(dst, src *S, t int) {
	panic("projection: column " + x.name + " cannot be added")
}
func (x sliceOf[S, E]) copyAt(dst, src *S, t int) { (*x.get(dst))[t] = (*x.get(src))[t] }
func (x sliceOf[S, E]) field(s *S) any            { return x.get(s) }

// pair adds a column of S into a column of D.
type pair[D, S any] struct {
	dst func(*D) *[]float64
	src func(*S) *[]float64
}

// pairs adds columns of one type into another: an Aggregate from a
// CashFlows, a TreatyAggregate from a CededFlows, with renames and subsets
// declared. TestColumnSets checks each fills every float column of D but
// those it lists as filled elsewhere.
type pairs[D, S any] []pair[D, S]

// pairsByName pairs each float column of dst with src's of the same name,
// in dst's order; except lists dst's columns filled elsewhere. A dst column
// with no match in src, or an except name not in dst, panics at package
// init, so a missed column fails every test, not a run.
func pairsByName[D, S any](dst colSet[D], src colSet[S], except ...string) pairs[D, S] {
	from := map[string]func(*S) *[]float64{}
	for _, c := range src {
		if c.ops == nil {
			from[c.name] = c.get
		}
	}
	var ps pairs[D, S]
	skipped := 0
	for _, c := range dst {
		switch {
		case c.ops != nil:
		case slices.Contains(except, c.name):
			skipped++
		case from[c.name] == nil:
			panic("projection: pairsByName: no source column " + c.name)
		default:
			ps = append(ps, pair[D, S]{c.get, from[c.name]})
		}
	}
	if skipped != len(except) {
		panic(fmt.Sprintf("projection: pairsByName: except %q names a column not in the set", except))
	}
	return ps
}

// add adds each src column into its dst column: dst[t] += src[t].
func (ps pairs[D, S]) add(d *D, s *S) {
	for _, p := range ps {
		dst, src := *p.dst(d), *p.src(s)
		for t := range dst {
			dst[t] += src[t]
		}
	}
}

// USStatAggregate is a group's US statutory reserve adjustments by month
// (reserves/us_stat_life_adjust.go): the deficiency reserve held for the
// policies in force at each month-end, inside Aggregate.Reserves. Only
// policies whose band wrote them (CashFlows.StatAdjustments) are in it;
// the cash value floor's excess is a detail column only.
type USStatAggregate struct {
	DeficiencyReserves []float64
}

// usStatAggCols are USStatAggregate's monthly columns.
var usStatAggCols = colSet[USStatAggregate]{
	{"DeficiencyReserves", func(a *USStatAggregate) *[]float64 { return &a.DeficiencyReserves }, nil},
}

// usStatPairs add a policy's adjustment columns into the group's.
var usStatPairs = pairs[USStatAggregate, CashFlows]{
	{func(a *USStatAggregate) *[]float64 { return &a.DeficiencyReserves }, func(c *CashFlows) *[]float64 { return &c.DeficiencyReserves }},
}

// addUSStat adds a policy's US statutory adjustments; nothing for a policy
// that wrote none.
func (a *Aggregate) addUSStat(cf *CashFlows) {
	if !cf.HasStatAdjustments() {
		return
	}
	usStatPairs.add(orNew(&a.USStat, a.Len(), usStatAggCols), cf)
}

// mergeUSStat adds another group's US statutory adjustments.
func (a *Aggregate) mergeUSStat(o *USStatAggregate) {
	if o == nil {
		return
	}
	usStatAggCols.add(orNew(&a.USStat, a.Len(), usStatAggCols), o)
}

// DeferredPremiumFlows is a policy's deferred premium asset at each
// month-end: the valuation net premiums of the policy year not yet due, held
// beside a mean reserve (the US statutory reserve's deferred_premium_asset,
// reserves/us_stat_timing.go); output deferred_premium_asset_eom. It is not
// netted from the reserves or in the statements.
//
// Opening is the asset at the valuation date for the policies in force then
// (VM-20 2.A's B, read by the reporting layer's VM-20 minimum reserve; US4).
// No output writes it.
type DeferredPremiumFlows struct {
	Asset   []float64
	Opening float64
}

// deferredPremiumCols are DeferredPremiumFlows' monthly columns.
var deferredPremiumCols = colSet[DeferredPremiumFlows]{
	{"Asset", func(d *DeferredPremiumFlows) *[]float64 { return &d.Asset }, nil},
}

func (f *DeferredPremiumFlows) clone() *DeferredPremiumFlows {
	return cloneFlows(f, deferredPremiumCols)
}

// DeferredPremiumAsset is the deferred premium asset column for the reserve
// basis to fill, zeroed (made on first use); a basis that does not call it
// leaves DeferredPremium nil.
func (c *CashFlows) DeferredPremiumAsset() []float64 {
	d := reuse(&c.DeferredPremium, c.Len(), deferredPremiumCols)
	deferredPremiumCols.clear(d)
	d.Opening = 0
	return d.Asset
}

// DeferredPremiumAggregate is a group's deferred premium asset by month,
// and at the valuation date (Opening).
type DeferredPremiumAggregate struct {
	Asset   []float64
	Opening float64
}

// deferredPremiumAggCols are DeferredPremiumAggregate's monthly columns.
var deferredPremiumAggCols = colSet[DeferredPremiumAggregate]{
	{"Asset", func(d *DeferredPremiumAggregate) *[]float64 { return &d.Asset }, nil},
}

// deferredPremiumPairs add a policy's deferred premium asset into the
// group's.
var deferredPremiumPairs = pairsByName(deferredPremiumAggCols, deferredPremiumCols)

// addDeferredPremium adds a policy's deferred premium asset; nothing for a
// policy without.
func (a *Aggregate) addDeferredPremium(f *DeferredPremiumFlows) {
	if f == nil {
		return
	}
	d := orNew(&a.DeferredPremium, a.Len(), deferredPremiumAggCols)
	deferredPremiumPairs.add(d, f)
	d.Opening += f.Opening
}

// mergeDeferredPremium adds another aggregate's deferred premium asset.
func (a *Aggregate) mergeDeferredPremium(o *DeferredPremiumAggregate) {
	if o == nil {
		return
	}
	d := orNew(&a.DeferredPremium, a.Len(), deferredPremiumAggCols)
	deferredPremiumAggCols.add(d, o)
	d.Opening += o.Opening
}

// ULStatFlows is a US statutory UL reserve's parts for the policies in
// force at each month-end (reserves/us_stat_ul.go; AG 38 applied): the
// Model 585 reserve (UL585), and while a secondary guarantee is in force
// the AG38 increased basic and reduced deficiency reserves (SGBasic, SGDeficiency);
// reserve_eom is the greater of the 585 reserve and the §7 total. Outputs
// ul_585_reserve_eom, sg_basic_reserve_eom, sg_deficiency_reserve_eom.
type ULStatFlows struct {
	UL585, SGBasic, SGDeficiency []float64
}

// ulStatCols are ULStatFlows' monthly columns.
var ulStatCols = colSet[ULStatFlows]{
	{"UL585", func(d *ULStatFlows) *[]float64 { return &d.UL585 }, nil},
	{"SGBasic", func(d *ULStatFlows) *[]float64 { return &d.SGBasic }, nil},
	{"SGDeficiency", func(d *ULStatFlows) *[]float64 { return &d.SGDeficiency }, nil},
}

func (f *ULStatFlows) clone() *ULStatFlows { return cloneFlows(f, ulStatCols) }

// ULStatColumns are the US statutory UL reserve's part columns for the
// reserve basis to fill, zeroed (made on first use); a basis that does not
// call it leaves ULStat nil.
func (c *CashFlows) ULStatColumns() *ULStatFlows {
	d := reuse(&c.ULStat, c.Len(), ulStatCols)
	ulStatCols.clear(d)
	return d
}

// ULStatAggregate is a group's US statutory UL reserve parts by month.
type ULStatAggregate struct {
	UL585, SGBasic, SGDeficiency []float64
}

// ulStatAggCols are ULStatAggregate's monthly columns.
var ulStatAggCols = colSet[ULStatAggregate]{
	{"UL585", func(d *ULStatAggregate) *[]float64 { return &d.UL585 }, nil},
	{"SGBasic", func(d *ULStatAggregate) *[]float64 { return &d.SGBasic }, nil},
	{"SGDeficiency", func(d *ULStatAggregate) *[]float64 { return &d.SGDeficiency }, nil},
}

// ulStatPairs add a policy's UL reserve parts into the group's.
var ulStatPairs = pairsByName(ulStatAggCols, ulStatCols)

// addULStat adds a policy's UL reserve parts; nothing for a policy without.
func (a *Aggregate) addULStat(f *ULStatFlows) {
	if f == nil {
		return
	}
	ulStatPairs.add(orNew(&a.ULStat, a.Len(), ulStatAggCols), f)
}

// mergeULStat adds another aggregate's UL reserve parts.
func (a *Aggregate) mergeULStat(o *ULStatAggregate) {
	if o == nil {
		return
	}
	ulStatAggCols.add(orNew(&a.ULStat, a.Len(), ulStatAggCols), o)
}

// NPRFlows is a VM-20 net premium reserve's reinsurance credit and policy
// minimum NPR for the policies in force at each month-end
// (reserves/us_stat_vm20_npr.go; VM-20 3.E, 8.B): ReinsuranceCredit the
// credit for reinsurance ceded, MinimumNPR the NPR (reserve_eom, the gross
// NPR) less it. Outputs npr_reinsurance_credit_eom, minimum_npr_eom.
//
// DETNetPremiums and DETGrossPremiums are the deterministic exclusion
// test's premiums (VM-20 6.B.2.a, US3b): for the policies in force at the
// valuation date, each future policy year's valuation net premium (6.B.5)
// and guaranteed gross premium (6.B.6), in the month the year starts; the
// last month also holds the years starting after the projection, so the
// columns sum to all future years'. No output writes them; the reporting
// layer's det_net_premium_test sums them.
//
// OpeningCredit is the credit at the valuation date for the policies in
// force then (the opening reserve, the gross NPR, less it is the policy
// minimum NPR at the valuation date, VM-20 3.E; read by the reporting
// layer's VM-20 chapter, US4). No output writes it.
//
// DETDeathsPE and DETDeathsCSO are the interim measure of VM-20 6.B.5.d
// (OT2b, P5): for the policies in force at the valuation date, the present
// value there of their future death claims at the NPR's valuation rate,
// with no lapse, on the projection's mortality (the line's prudent-estimate
// mortality, mortality.toward) and on the NPR's CSO; 0 for a line without
// prudent-estimate mortality. No output writes them; the reporting layer's
// det_net_premium_test compares their sums.
type NPRFlows struct {
	ReinsuranceCredit, MinimumNPR    []float64
	DETNetPremiums, DETGrossPremiums []float64
	OpeningCredit                    float64
	DETDeathsPE, DETDeathsCSO        float64
}

// nprCols are NPRFlows' monthly columns.
var nprCols = colSet[NPRFlows]{
	{"ReinsuranceCredit", func(d *NPRFlows) *[]float64 { return &d.ReinsuranceCredit }, nil},
	{"MinimumNPR", func(d *NPRFlows) *[]float64 { return &d.MinimumNPR }, nil},
	{"DETNetPremiums", func(d *NPRFlows) *[]float64 { return &d.DETNetPremiums }, nil},
	{"DETGrossPremiums", func(d *NPRFlows) *[]float64 { return &d.DETGrossPremiums }, nil},
}

func (f *NPRFlows) clone() *NPRFlows { return cloneFlows(f, nprCols) }

// NPRColumns are the VM-20 NPR credit columns for the reserve basis to
// fill, zeroed (made on first use); a basis that does not call it leaves
// NPR nil.
func (c *CashFlows) NPRColumns() *NPRFlows {
	d := reuse(&c.NPR, c.Len(), nprCols)
	nprCols.clear(d)
	d.OpeningCredit, d.DETDeathsPE, d.DETDeathsCSO = 0, 0, 0
	return d
}

// NPRAggregate is a group's VM-20 NPR credit columns by month, with the
// deterministic exclusion test's premiums (NPRFlows), and the credit at
// the valuation date (OpeningCredit) and 6.B.5.d's interim measure
// (DETDeathsPE, DETDeathsCSO), summed.
type NPRAggregate struct {
	ReinsuranceCredit, MinimumNPR    []float64
	DETNetPremiums, DETGrossPremiums []float64
	OpeningCredit                    float64
	DETDeathsPE, DETDeathsCSO        float64
}

// nprAggCols are NPRAggregate's monthly columns.
var nprAggCols = colSet[NPRAggregate]{
	{"ReinsuranceCredit", func(d *NPRAggregate) *[]float64 { return &d.ReinsuranceCredit }, nil},
	{"MinimumNPR", func(d *NPRAggregate) *[]float64 { return &d.MinimumNPR }, nil},
	{"DETNetPremiums", func(d *NPRAggregate) *[]float64 { return &d.DETNetPremiums }, nil},
	{"DETGrossPremiums", func(d *NPRAggregate) *[]float64 { return &d.DETGrossPremiums }, nil},
}

// nprPairs add a policy's NPR credit columns into the group's.
var nprPairs = pairsByName(nprAggCols, nprCols)

// addNPR adds a policy's NPR credit columns; nothing for a policy without.
func (a *Aggregate) addNPR(f *NPRFlows) {
	if f == nil {
		return
	}
	d := orNew(&a.NPR, a.Len(), nprAggCols)
	nprPairs.add(d, f)
	d.OpeningCredit += f.OpeningCredit
	d.DETDeathsPE += f.DETDeathsPE
	d.DETDeathsCSO += f.DETDeathsCSO
}

// mergeNPR adds another aggregate's NPR credit columns.
func (a *Aggregate) mergeNPR(o *NPRAggregate) {
	if o == nil {
		return
	}
	d := orNew(&a.NPR, a.Len(), nprAggCols)
	nprAggCols.add(d, o)
	d.OpeningCredit += o.OpeningCredit
	d.DETDeathsPE += o.DETDeathsPE
	d.DETDeathsCSO += o.DETDeathsCSO
}

// benefitColumn is one benefit column of an aggregate and its ceded
// counterpart (nil for none), each month's amount.
type benefitColumn struct {
	name         string
	gross, ceded func(a *Aggregate, t int) float64
}

// benefitColumns are the benefits, named once (VM-20 6.A.2.a.iii, VM-22
// 7.C.1.c; US3b): death benefits, surrenders (with partial withdrawals and
// maturities, which Surrenders holds), annuity payments, annuitization
// benefits, living rider claims and policyholder (cash) dividends, each net
// of its ceded part. Premiums, ceded premiums, expenses, allowances, the
// modco adjustment and experience refunds are not benefits.
var benefitColumns = []benefitColumn{
	{"DeathBenefits", func(a *Aggregate, t int) float64 { return a.DeathBenefits[t] }, func(a *Aggregate, t int) float64 { return a.CededDeathBenefits[t] }},
	{"Surrenders", func(a *Aggregate, t int) float64 { return a.Surrenders[t] }, func(a *Aggregate, t int) float64 { return a.CededSurrenders[t] }},
	{"AnnuityPayments", func(a *Aggregate, t int) float64 { return a.AnnuityPayments[t] }, func(a *Aggregate, t int) float64 { return a.CededAnnuityPayments[t] }},
	{"AnnuitizationAV", func(a *Aggregate, t int) float64 { return a.AnnuitizationAV[t] }, func(a *Aggregate, t int) float64 { return a.CededAnnuitizations[t] }},
	{"RiderClaims", func(a *Aggregate, t int) float64 {
		if a.Riders == nil {
			return 0
		}
		return a.Riders.Claims[t]
	}, func(a *Aggregate, t int) float64 { return a.CededRiderClaims[t] }},
	{"CashDividends", func(a *Aggregate, t int) float64 { return a.CashDividends(t) }, nil},
}

// BenefitsNetOfCeded is month t's benefits (benefitColumns) less the
// benefits ceded.
func (a *Aggregate) BenefitsNetOfCeded(t int) float64 {
	b := 0.0
	for _, c := range benefitColumns {
		b += c.gross(a, t)
		if c.ceded != nil {
			b -= c.ceded(a, t)
		}
	}
	return b
}

// GrossBenefits is month t's benefits (benefitColumns) before what is ceded.
func (a *Aggregate) GrossBenefits(t int) float64 {
	b := 0.0
	for _, c := range benefitColumns {
		b += c.gross(a, t)
	}
	return b
}
