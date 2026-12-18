package assets

// VM-20's annual default cost factors (US2a; VM-20 9.F.1–9.F.7; VM-22
// reads the same, 4.D.3.a.iii), on EB1b's default cost machinery. Product:
// any fixed income asset; valuation basis: VM-20 (and VM-22) prescribed
// asset assumptions; regime: US statutory. These calculations have not been
// vetted. Do not rely on them for valuation reporting. (VM20Unvetted says
// so in the run's notes.)
//
//	defaults:
//	  method: vm20
//	  pbr_rating_table:                        # Table K; blank: the shipped one (tables.Prescribed)
//	  baseline_table: table_a.csv              # NAIC Table A, this close's
//	  current_spread_table: table_f_g.csv      # NAIC Tables F and G
//	  long_term_spread_table: table_h_i.csv    # NAIC Tables H and I
//	  rating_columns: pbr_rows.csv             # optional: PBR1 … PBR21 to the tables' rows
//	  replaces_holding_rates: false            # blank: no
//
// The NAIC's tables are long format, read through the holdings table
// reader: rating, wal_at_valuation, and rate (Table A) or spread (F to I),
// decimals. A PBR credit rating (pbrrating.go) reads the row of its key
// (PBR9), or the row rating_columns names for it. A table is read at the
// holding's WAL rounded to the nearest WAL the table has, at most 30
// (9.F.2.c; nearestWAL), the WAL at the valuation date, or at purchase for
// an asset bought later (Holding.walAt, as EB1b's WAL tables).
//
// The total annual default cost factor in projection year y is the sum of
// three components (9.F.1), each a share of statement value a year (9.F.7),
// written down monthly as par_decrement's rate is (defaultsVary,
// scaledDefault):
//
//	baseline       A                                       every year (9.F.1.a)
//	spread related S × g(y), S = 25% × (F − H) within [−A, 2A] (9.F.1.b)
//	max net spread M × g(y), one M for the segment's starting assets (9.F.1.c)
//
// g(y) = 1, 2/3, 1/3 in years 1 to 3 and 0 from year 4 (gradeToFour). M:
// each starting asset with an option adjusted spread (oas) has a year-one
// net spread OAS − A − S − its investment expense; their average weighted
// by statement value × min(3, WAL) less the regulatory threshold asset's
// (PBR rating 9, the assets' average WAL, OAS the current benchmark
// spread, expense 0.10%), when positive. An asset without an OAS is left
// out of M (the guidance note under 9.F.2), counted in the notes. Bought
// assets take A and S, never M (9.F.6). A holding without a PBR credit
// rating (no NAIC designation) reads no table: 9.F.5's net yield cap is
// the company's, and it takes its own default rate (counted in the notes).

import (
	"fmt"
	"math"
	"slices"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// VM-20's fixed numbers.
const (
	vm20MaxWAL           = 30    // a table is read at a WAL of at most 30 (9.F.2.c)
	vm20SpreadShare      = 0.25  // the spread related factor's share of the spread difference (9.F.1.b.i)
	vm20ThresholdRating  = 9     // the regulatory threshold asset's PBR rating (9.F.1.c.iii.a)
	vm20ThresholdExpense = 0.001 // its investment expense (9.F.1.c.iii.d)
	vm20MaxSpreadYears   = 3     // the weight's cap on WAL (9.F.1.c.ii)
)

// VM20Unvetted is the note every run on VM-20's asset assumptions carries.
const VM20Unvetted = "VM-20 asset assumptions: " + yamlx.UnvettedNote

// vm20Costs are method vm20's files and the segment's maximum net spread
// adjustment.
type vm20Costs struct {
	// The files read, resolved.
	PBRRatingTable, BaselineTable, CurrentSpreadTable, LongTermSpreadTable string

	tk *tableK
	// m1 is the maximum net spread adjustment in year one (vm20Segment).
	m1 float64
	// notes are the information lines on what the factors left out.
	notes []string
}

// gradeToFour is the share of a year-one amount in projection year y that
// grades linearly in yearly steps to zero in year four (9.F.1.b, 9.F.1.c,
// 9.F.8.c): 1, 2/3, 1/3, then 0.
func gradeToFour(y int) float64 { return float64(max(4-y, 0)) / 3 }

// vm20TableShape is how a vm20 table is read: its value column, its index
// (the WAL) and its values' check.
func vm20TableShape(prefix, key, path string) (string, []string, func(float64) error) {
	if key == "baseline_table" {
		return "rate", []string{assumptions.IndexWALAtValuation}, func(x float64) error {
			if x < 0 || x >= 1 {
				return fmt.Errorf("%s.%s %s: rate %v looks wrong (use a decimal, e.g. 0.0011 for 11 basis points)", prefix, key, path, x)
			}
			return nil
		}
	}
	return "spread", []string{assumptions.IndexWALAtValuation}, func(x float64) error {
		if math.Abs(x) > 0.2 {
			return fmt.Errorf("%s.%s %s: spread %v looks wrong (use a decimal, e.g. 0.0150 for 150 basis points)", prefix, key, path, x)
		}
		return nil
	}
}

// vm20Labels are the tables' plain names, for messages.
var vm20Labels = map[string]string{
	"pbr_rating_table":       "VM-20 Table K, the PBR credit rating conversion (shipped as tables/USA_Assets/vm20_table_k.csv)",
	"baseline_table":         "NAIC Table A, the baseline annual default costs",
	"current_spread_table":   "NAIC Tables F and G, the current market benchmark spreads",
	"long_term_spread_table": "NAIC Tables H and I, the long-term benchmark spreads",
}

// loadVM20Files resolves method vm20's files (file: "" for a blank key) and
// reads Table K (blank: the shipped one). A blank NAIC table is none
// (nothing is required): its component is 0; the notes say which.
func loadVM20Files(d *defaultsFile, file func(*string) string) (*vm20Costs, errList) {
	var errs errList
	v := &vm20Costs{PBRRatingTable: file(d.PBRRatingTable), BaselineTable: file(d.BaselineTable),
		CurrentSpreadTable: file(d.CurrentSpreadTable), LongTermSpreadTable: file(d.LongTermSpreadTable), notes: []string{VM20Unvetted}}
	for _, f := range []struct{ key, path, then string }{
		{"baseline_table", v.BaselineTable, "the baseline default cost is none"},
		{"current_spread_table", v.CurrentSpreadTable, "the current benchmark spreads are none"},
		{"long_term_spread_table", v.LongTermSpreadTable, "the long-term benchmark spreads are none"}} {
		if f.path == "" {
			v.notes = append(v.notes, fmt.Sprintf("VM-20 default costs: no file is given for %s, so %s", vm20Labels[f.key], f.then))
		}
	}
	tk, err := loadTableK(v.PBRRatingTable) // blank: the shipped Table K
	if err != nil {
		errs.addf("defaults.pbr_rating_table: %w", err)
		return nil, errs
	}
	v.tk = tk
	return v, nil
}

// nearestWAL is a schedule along the WAL read at the nearest WAL it has to
// wal, wal at most 30 (9.F.2.c); halfway between two, the longer.
func nearestWAL(s *assumptions.IndexSchedule, wal float64) float64 {
	return s.Values[nearestTerm(s.At, wal)]
}

// nearestTerm is the index of the term in terms (ascending) nearest to x,
// x at most 30; halfway between two, the longer (9.F.2.c).
func nearestTerm(terms []float64, x float64) int {
	x = min(x, vm20MaxWAL)
	best := 0
	for i, at := range terms {
		if d, bd := math.Abs(at-x), math.Abs(terms[best]-x); d < bd || d == bd && at > terms[best] {
			best = i
		}
	}
	return best
}

// vmYearOne are a PBR rating's year-one components at WAL wal: the
// baseline A, the spread related factor S (bounded by −A and 2A) and the
// current benchmark spread F; false for a rating with no rows.
func (k *DefaultCosts) vmYearOne(pbr int, wal float64) (a, s, f float64, ok bool) {
	rc := k.byRating[pbrKey(pbr)]
	if rc == nil {
		return 0, 0, 0, false
	}
	at := func(key string) float64 { // a blank table's value is 0
		for _, r := range rc.wal {
			if r.part.key == key {
				return nearestWAL(r.sched, wal)
			}
		}
		return 0
	}
	a, f = at("baseline_table"), at("current_spread_table")
	h := at("long_term_spread_table")
	s = min(max(vm20SpreadShare*(f-h), -a), 2*a)
	return a, s, f, true
}

// startingAsset reports a holding held at the valuation date (not bought by
// the strategy): the assets 9.F.1.c reads.
func startingAsset(b *Bond) bool { return b.purchased == 0 && b.tmpl == nil }

// vmRates are holding b's monthly default rates by projection year 1 to 4
// (the last for every later year) at WAL wal: A + (S + M) × g(y), M on a
// starting asset only.
func (k *DefaultCosts) vmRates(b *Bond, wal float64) []float64 {
	a, s, _, ok := k.vmYearOne(int(b.pbr), wal)
	if !ok {
		return nil
	}
	m := 0.0
	if startingAsset(b) {
		m = k.vm.m1
	}
	out := make([]float64, 4)
	for y := range out {
		out[y] = monthlyOf(a + (s+m)*gradeToFour(y+1))
	}
	return out
}

// Notes are the information lines on what the VM-20 default costs left
// out (assets without an option adjusted spread, holdings without a PBR
// credit rating), for the close's information; nil under nominal_by_year.
func (k *DefaultCosts) Notes() []string {
	if k == nil || k.vm == nil {
		return nil
	}
	return k.vm.notes
}

// MaxNetSpreadAdjustment is the segment's maximum net spread adjustment in
// year one (9.F.1.c), 0 under nominal_by_year.
func (k *DefaultCosts) MaxNetSpreadAdjustment() float64 {
	if k == nil || k.vm == nil {
		return 0
	}
	return k.vm.m1
}

// Notes are the information lines the config's VM-20 asset rules carry:
// the unvetted notice, the segment's maximum net spread adjustment and
// what the default costs left out (DefaultCosts.Notes); nil without VM-20
// default costs or spreads. In plain labels, each once.
func (c *Config) Notes() []string {
	var out []string
	if s := c.Spreads; s != nil && s.Nearest {
		out = append(out, VM20Unvetted)
	}
	for _, n := range c.DefaultCosts.Notes() {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	if c.alternativeNote != "" {
		out = append(out, c.alternativeNote)
	}
	return out
}

// ConfigNotes are the notes of cfgs (Config.Notes), each once, in order.
func ConfigNotes(cfgs []*Config) []string {
	var out []string
	for _, c := range cfgs {
		if c == nil {
			continue
		}
		for _, n := range c.Notes() {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}

// vmCosts are the config's default costs when they are VM-20's, else nil.
func (c *Config) vmCosts() *DefaultCosts {
	if k := c.DefaultCosts; k != nil && k.vm != nil {
		return k
	}
	return nil
}

// rawCosts are the default cost tables a bond's portfolio gives it, before
// costsOf's checks.
func (c *Config) rawCosts(b *Bond) *DefaultCosts {
	if b.assumed != nil {
		return b.assumed.costs
	}
	return c.DefaultCosts
}

// setPBR sets the PBR credit rating of the templates and, with bonds, of
// every holding reading VM-20 default costs (Table K, 9.F.3), and notes the
// holdings that have none.
func (c *Config) setPBR(bonds bool) errList {
	var errs errList
	k := c.vmCosts()
	if k == nil {
		return nil
	}
	tk := k.vm.tk
	if tk == nil { // no Table K: no PBR credit ratings
		return nil
	}
	for i := range c.Templates {
		tp := &c.Templates[i]
		if n, ok := pbrOfKey(tp.Rating); ok { // rated by its PBR credit rating
			tp.pbr = uint8(n)
			continue
		}
		n, err := tk.ofRating(c.RatingScheme, tp.Rating)
		if err != nil {
			errs.addf("template %s: rating: %w", tp.Name, err)
		}
		tp.pbr = uint8(n)
	}
	if !bonds {
		return errs
	}
	none := 0
	for i := range c.Bonds {
		b := &c.Bonds[i]
		if kb := c.rawCosts(b); kb == nil || kb.vm == nil {
			continue
		}
		n, err := tk.pbrOf(b, c.RatingScheme)
		if err != nil {
			errs.addf("asset %s: %w", b.ID, err)
			continue
		}
		b.pbr = uint8(n)
		if n == 0 && !(b.HasDefault && !k.ReplacesHoldingRates) && !(b.ext != nil && !b.ext.ApplyDefaults) {
			none++
		}
	}
	if none > 0 {
		k.vm.notes = append(k.vm.notes, fmt.Sprintf("VM-20 default costs: %d %s no NAIC designation or agency rating, so no PBR credit rating: the net yield cap for such assets (9.F.5) is yours to set; %s own default rate, else none",
			none, plural(none, "holding has", "holdings have"), plural(none, "it takes its", "they take their")))
	}
	return errs
}

// plural is one when n is 1, else many.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// walAtValuation is a holding's WAL at the valuation date (Holding.walAt
// on its own fresh state).
func walAtValuation(b *Bond) float64 {
	h := Holding{Bond: b, ev: newEvents(b), External: b.ext}
	return h.walAt(0)
}

// vm20Segment sets the segment's maximum net spread adjustment (9.F.1.c)
// from its starting assets reading the VM-20 costs, and notes it and the
// assets left out; the config's warnings say the same.
func (c *Config) vm20Segment() errList {
	var errs errList
	k := c.vmCosts()
	if k.vm.tk == nil {
		c.addNotes(k.vm.notes)
		return nil
	}
	sumW, sumNet, sumWAL := 0.0, 0.0, 0.0
	in, out := 0, 0
	for i := range c.Bonds {
		b := &c.Bonds[i]
		if c.costsOf(b) != k || !startingAsset(b) {
			continue
		}
		if b.credit == nil || !b.credit.hasOAS {
			out++
			continue
		}
		w := walAtValuation(b)
		a, s, _, ok := k.vmYearOne(int(b.pbr), w)
		if !ok {
			continue // checkDefaultCosts has said its rating has no row
		}
		net := b.credit.oas - a - s - c.expenseAt(b, 1)
		wt := b.BookValue * min(vm20MaxSpreadYears, w)
		sumW += wt
		sumNet += wt * net
		sumWAL += w
		in++
	}
	k.vm.m1 = 0
	if in > 0 && sumW > 0 {
		avg := sumWAL / float64(in)
		a9, s9, f9, ok := k.vmYearOne(vm20ThresholdRating, avg)
		if !ok {
			errs.addf("defaults: the VM-20 maximum net spread adjustment reads the regulatory threshold asset, PBR credit rating 9: %s", k.missing[pbrKey(vm20ThresholdRating)])
			return errs
		}
		threshold := f9 - a9 - s9 - vm20ThresholdExpense
		k.vm.m1 = max(sumNet/sumW-threshold, 0)
	}
	note := fmt.Sprintf("VM-20 maximum net spread adjustment: %.4f%% in year one, from %d starting %s", 100*k.vm.m1, in, plural(in, "asset", "assets"))
	if out > 0 {
		note += fmt.Sprintf("; %d %s no option adjusted spread and %s left out", out, plural(out, "asset has", "assets have"), plural(out, "is", "are"))
	}
	k.vm.notes = append(k.vm.notes, note)
	c.addNotes(k.vm.notes)
	return errs
}

// addNotes adds the notes to the config's warnings, each once.
func (c *Config) addNotes(notes []string) {
	for _, n := range notes {
		if !slices.Contains(c.Warnings, n) {
			c.Warnings = append(c.Warnings, n)
		}
	}
}
