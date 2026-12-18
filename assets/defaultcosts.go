package assets

// Default costs from tables by rating (EB1b): the BMA's default and
// downgrade cost tables applied as its Simplified Example's method 1.B,
// "adjusting nominal amount", kept generic enough for VM-20 (the
// amendment of 2026-11-12).
//
//	defaults:
//	  method: nominal_by_year
//	  expected_loss_table: dd_sr_unsecured_expected_loss.csv
//	  expected_loss_annualized: no                        # optional; blank: yes
//	  downgrade_table: dd_sr_unsecured_downgrade.csv      # optional
//	  downgrade_annualized: no                            # optional; blank: yes
//	  downgrade_share: 1                                  # the downgrade table only; blank: 1
//	  rating_columns: dd_rating_columns.csv               # optional
//	  replaces_holding_rates: false                       # blank: no
//
// Each table is long format, read through the holdings table reader
// (assumptions.LoadHoldingTable): a rating column, at most one index
// column, its axis, and rate (decimals). The axis is the table's index
// column: projection_year (a row applying from its year until the next
// row's, the last holding for every later year; no index column is one
// rate per rating in every year; the year is counted from the valuation
// date for a holding held then and from its purchase for a bond bought
// during the projection, costMonth), or wal_at_valuation, the holding's
// weighted average life at the valuation date (at its purchase, for one
// bought later; Holding.walAt), frozen for the projection, its row's rate
// applying in every projection year (VM-20 9.F.1.a).
//
// The cost for a rating and a year is a sum of parts (costPart): today the
// expected loss, and the downgrade rate × downgrade_share rounded to a
// whole basis point, halves up, in decimal arithmetic (phaseIn); a further
// part (VM-20's spread related factor) is one more costPart. Whether a
// table is annualized is a property of the table (*_annualized; blank yes
// on a projection-year table): an annualized table's year-t value is an
// average annual cost over the first t years, so the annualized parts sum
// to c_t, the share outstanding at the end of year t is (1 − c_t)^t, and
// the year's rate is 1 − that share over year t−1's (0 when below 0). A
// plain table's value is the year's rate as given, added to it. A table by
// WAL is never annualized: its value is a rate for every year (blank reads
// it plain; yes is an error). The month's rate within a year is
// 1 − (1 − rate)^(1/12), as monthlyDefault converts an annual rate.
//
// The monthly rate is what par_decrement writes par, book value and accrued
// interest down by (Project's month loop: defaultsVary, scaledDefault), and
// an external asset with apply_defaults is cut by the survival it builds.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// DefaultCosts are defaults under method nominal_by_year, as loaded.
type DefaultCosts struct {
	// ExpectedLossTable, DowngradeTable and RatingColumns are the files
	// read, resolved; "" for one not given.
	ExpectedLossTable, DowngradeTable, RatingColumns string
	// Share is downgrade_share: the multiple of the downgrade table.
	Share float64
	// ReplacesHoldingRates is replaces_holding_rates: every holding reads
	// the tables, its own default rate set aside.
	ReplacesHoldingRates bool

	sha256 []string // the files' hashes, in the order above, those given
	// byWAL reports a part read along the WAL at valuation: each holding's
	// rates are then its own (ratesFor at its WAL).
	byWAL bool
	// byRating are the costs by the holding's rating (as the holdings write
	// it; "" blank). A rating with no entry has no row (checkRating).
	byRating map[string]*ratingCosts
	// missing is why a rating has no rates, by rating.
	missing map[string]string
	// vm is method vm20's own (vm20costs.go): its byRating are keyed by
	// PBR credit rating (PBR1 … PBR21), its parts the baseline, current
	// and long-term spread tables in that order; nil under nominal_by_year.
	vm *vm20Costs
}

// costPart is one summed part of the cost for a rating and a year: a table,
// whether it holds annualized rates, and what is done to its value (scale,
// nil for as given; the downgrade's share).
type costPart struct {
	key, file  string
	rules      *assumptions.HoldingRules[float64]
	annualized bool
	byWAL      bool // read along the WAL at valuation; else by projection year
	scale      func(rate float64, year int) float64
}

// value is the part's rate on schedule s at index x in projection year y.
func (p *costPart) value(s *assumptions.IndexSchedule, x float64, y int) float64 {
	v := s.Value(x)
	if p.scale != nil {
		v = p.scale(v, y)
	}
	return v
}

// partRow is a part's schedule for one rating.
type partRow struct {
	part  *costPart
	sched *assumptions.IndexSchedule
}

// ratingCosts are a rating's costs: the projection-year parts' annual rate
// for each year (yearly, the last for every later year), their monthly
// rates (monthly) when no part reads the WAL, and the WAL parts' rows.
type ratingCosts struct {
	yearly, monthly []float64
	wal             []partRow
}

// Files are the files the default costs read, resolved, in order.
func (k *DefaultCosts) Files() []string {
	var out []string
	files := []string{k.ExpectedLossTable, k.DowngradeTable, k.RatingColumns}
	if v := k.vm; v != nil {
		files = []string{v.PBRRatingTable, v.BaselineTable, v.CurrentSpreadTable, v.LongTermSpreadTable, k.RatingColumns}
	}
	for _, f := range files {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

// ratesFor are the monthly rates by projection year (the rate in year y at
// y−1, the last for every later year) of a holding rated rating whose WAL
// at valuation is wal (read only by a part along it). Without such a part
// they are the rating's own, shared by its holdings.
func (k *DefaultCosts) ratesFor(rating string, wal float64) []float64 {
	rc := k.byRating[rating]
	if rc == nil {
		return nil
	}
	if len(rc.wal) == 0 {
		return rc.monthly
	}
	out := make([]float64, len(rc.yearly))
	for y := range out {
		rate := rc.yearly[y]
		for _, w := range rc.wal {
			rate += w.part.value(w.sched, wal, y+1)
		}
		out[y] = monthlyOf(rate)
	}
	return out
}

// monthlyOf is an annual rate's monthly rate, the rate capped at 1.
func monthlyOf(rate float64) float64 { return 1 - math.Pow(1-min(rate, 1), 1.0/12) }

// monthlyAt is the monthly default rate of a holding rated rating, WAL 0,
// in projection month month (from 1).
func (k *DefaultCosts) monthlyAt(rating string, month int) float64 {
	return rateIn(k.ratesFor(rating, 0), month)
}

// rateIn is the rate of month month (from 1) in rates by year.
func rateIn(v []float64, month int) float64 {
	return v[min(max(month-1, 0)/12, len(v)-1)]
}

// costMonth is the month (from 1) at which bond b reads its rates by year
// in projection month month. A holding at the valuation date reads the
// projection month, whatever its purchase date: its year 1 starts at the
// valuation date (EF P1). A bond bought during the projection reads the
// tables from its purchase (EF D1): bought at the end of month p, its
// first month held is p + 1 and reads month 1, so its first twelve months
// held are the tables' year 1, the next twelve year 2 (P2); a bond sold and
// bought again is a new purchase. Method vm20's grading g(y) stays on the
// projection year for every asset (vm20costs.go).
func (k *DefaultCosts) costMonth(b *Bond, month int) int {
	if k.vm != nil {
		return month
	}
	return month - b.purchased
}

// AnnualRates are the rates for each projection year 1 to n of a holding
// rated rating (the year's share of the nominal outstanding at its start
// written off), at WAL 0, for the tests and the documentation's check; nil
// for a rating with no row.
func (k *DefaultCosts) AnnualRates(rating string, n int) []float64 {
	return k.AnnualRatesAt(rating, 0, n)
}

// AnnualRatesAt is AnnualRates for a holding whose WAL at valuation is wal.
func (k *DefaultCosts) AnnualRatesAt(rating string, wal float64, n int) []float64 {
	v := k.ratesFor(rating, wal)
	if v == nil {
		return nil
	}
	out := make([]float64, n)
	for y := range out {
		out[y] = 1 - math.Pow(1-v[min(y, len(v)-1)], 12)
	}
	return out
}

// checkRating is nil when a holding rated rating reads a row of the
// tables, else the error naming the rating and the files.
func (k *DefaultCosts) checkRating(rating string) error {
	if _, ok := k.byRating[rating]; ok {
		return nil
	}
	return errors.New(k.missing[rating])
}

// costRatings are the ratings the costs are built for: every rating of
// every scale (ratingScales; a new scale is a new entry there and rows in
// a rating_columns file, never a change here), and the blank rating.
func costRatings() []string {
	out := []string{""}
	for _, s := range slices.Sorted(maps.Keys(ratingScales)) {
		out = append(out, ratingScales[s]...)
	}
	return out
}

// loadDefaultCosts reads defaults under method nominal_by_year or vm20
// (vm20costs.go), its paths resolved by resolve.
func loadDefaultCosts(d *defaultsFile, method string, resolve func(string) string) (*DefaultCosts, errList) {
	var errs errList
	k := &DefaultCosts{Share: 1}
	if d.DowngradeShare != nil {
		if k.Share = *d.DowngradeShare; k.Share < 0 || k.Share > 1 {
			errs.addf("defaults.downgrade_share = %v looks wrong (a share of the downgrade costs, from 0 to 1)", k.Share)
		}
	}
	if d.ReplacesHoldingRates != nil {
		k.ReplacesHoldingRates = *d.ReplacesHoldingRates
	}
	file := func(p *string) string {
		if p == nil || strings.TrimSpace(*p) == "" {
			return ""
		}
		return resolve(strings.TrimSpace(*p))
	}
	k.ExpectedLossTable, k.DowngradeTable, k.RatingColumns = file(d.ExpectedLossTable), file(d.DowngradeTable), file(d.RatingColumns)
	hash := func(key, path string) bool {
		body, err := yamlx.ReadFile(path)
		if err != nil {
			errs.addf("defaults.%s: %w", key, err)
			return false
		}
		sum := sha256.Sum256(body)
		k.sha256 = append(k.sha256, hex.EncodeToString(sum[:]))
		return true
	}
	// part reads a table into a part (nil for no table, or one that fails).
	part := func(key, path, annKey string, ann *bool, scale func(float64, int) float64) *costPart {
		if path == "" || !hash(key, path) {
			return nil
		}
		value, indexes, check := "rate", []string{assumptions.IndexProjectionYear, assumptions.IndexWALAtValuation}, func(x float64) error {
			if x < 0 || x >= 1 {
				return fmt.Errorf("defaults.%s %s: rate %v looks wrong (use a decimal, e.g. 0.0011 for 0.11 percentage points)", key, path, x)
			}
			return nil
		}
		if method == DefaultVM20 {
			value, indexes, check = vm20TableShape("defaults", key, path)
		}
		t, err := assumptions.LoadHoldingRateTable(path, "defaults."+key, value, indexes)
		if err == nil && len(t.Indexes()) > 1 {
			err = fmt.Errorf("defaults.%s %s: give one index column for default costs (projection year or weighted average life)", key, path)
		}
		if err == nil && method == DefaultVM20 && t.Index() != assumptions.IndexWALAtValuation {
			err = fmt.Errorf("defaults.%s %s: the table's rows are by WAL: give it the column %s", key, path, assumptions.IndexWALAtValuation)
		}
		if err == nil {
			err = errors.Join(t.Validate(check)...)
		}
		if err != nil {
			errs = append(errs, err)
			return nil
		}
		p := &costPart{key: key, file: path, rules: &t, byWAL: t.Index() == assumptions.IndexWALAtValuation, scale: scale}
		switch {
		case p.byWAL && ann != nil && *ann:
			errs.addf("defaults.%s: %s is by wal_at_valuation, its rate the same in every projection year, so it cannot be annualized: leave this blank or set it to no, or index the table by projection_year", annKey, path)
			return nil
		case p.byWAL:
			k.byWAL = true
		default:
			p.annualized = ann == nil || *ann
		}
		return p
	}
	if method == DefaultNominalByYear && k.ExpectedLossTable == "" && k.DowngradeTable == "" {
		// The table method with no table at all would cost nothing, silently
		// (owner, 2026-12-08: refused, as a file the program does not understand).
		errs.addf("defaults.method is nominal_by_year, which reads its costs from tables, but neither defaults.expected_loss_table nor defaults.downgrade_table is given: give one or both, or choose another method")
		return nil, errs
	}
	var parts []*costPart
	candidates := func() []*costPart {
		return []*costPart{
			part("expected_loss_table", k.ExpectedLossTable, "expected_loss_annualized", d.ExpectedLossAnnualized, nil),
			part("downgrade_table", k.DowngradeTable, "downgrade_annualized", d.DowngradeAnnualized, func(rate float64, _ int) float64 { return phaseIn(rate, k.Share) }),
		}
	}
	ratings := costRatings()
	if method == DefaultVM20 {
		var verrs errList
		k.vm, verrs = loadVM20Files(d, file)
		errs = append(errs, verrs...)
		ratings = pbrRatings
		k.ExpectedLossTable, k.DowngradeTable = "", ""
		candidates = func() []*costPart {
			if k.vm == nil || k.vm.PBRRatingTable != "" && !hash("pbr_rating_table", k.vm.PBRRatingTable) {
				return nil
			}
			if k.vm.PBRRatingTable == "" { // the shipped Table K: its bytes in the hash, as a typed one's
				body, err := shippedTableKBytes()
				if err != nil {
					errs.addf("defaults.pbr_rating_table: %w", err)
					return nil
				}
				sum := sha256.Sum256(body)
				k.sha256 = append(k.sha256, hex.EncodeToString(sum[:]))
			}
			return []*costPart{
				part("baseline_table", k.vm.BaselineTable, "", nil, nil),
				part("current_spread_table", k.vm.CurrentSpreadTable, "", nil, nil),
				part("long_term_spread_table", k.vm.LongTermSpreadTable, "", nil, nil),
			}
		}
	}
	for _, p := range candidates() {
		if p != nil {
			parts = append(parts, p)
		}
	}
	var columns map[string]string
	if k.RatingColumns != "" && hash("rating_columns", k.RatingColumns) {
		var err error
		if columns, err = readRatingColumns(k.RatingColumns, "defaults.rating_columns", ratings); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	for _, rating := range slices.Sorted(maps.Keys(columns)) {
		row := columns[rating]
		for _, p := range parts {
			if partSchedule(p, row) == nil {
				errs.addf("defaults.rating_columns %s: rating %s reads the row %s, which %s has no row for", k.RatingColumns, ratingWord(rating), row, p.file)
			}
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	k.byRating, k.missing = map[string]*ratingCosts{}, map[string]string{}
	for _, rating := range ratings {
		row, mapped := columns[rating]
		if !mapped {
			row = rating
		}
		var rows []partRow
		lacks := ""
		for _, p := range parts {
			s := partSchedule(p, row)
			if s == nil {
				lacks = p.file
				break
			}
			rows = append(rows, partRow{p, s})
		}
		if lacks != "" {
			if k.RatingColumns != "" {
				k.missing[rating] = fmt.Sprintf("rating %s has no row in defaults.rating_columns %s, and %s has no row %s", ratingWord(rating), k.RatingColumns, lacks, ratingWord(rating))
			} else {
				k.missing[rating] = fmt.Sprintf("rating %s has no row in %s (give defaults.rating_columns to say which row it reads)", ratingWord(rating), lacks)
			}
			continue
		}
		rc, err := ratingRates(rows)
		if err != nil {
			errs.addf("defaults: rating %s: %w", ratingWord(rating), err)
			continue
		}
		k.byRating[rating] = rc
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return k, nil
}

// partSchedule is a part's rates for the table row row along its axis
// (a table with no index column one rate, from year 1); nil for no row.
func partSchedule(p *costPart, row string) *assumptions.IndexSchedule {
	h := assumptions.Holding{Rating: row}
	if s := p.rules.Schedule(h); s != nil {
		return s
	}
	if p.rules.Index() != "" || !p.rules.Matches(h) {
		return nil
	}
	v, err := p.rules.ForHolding(h)
	if err != nil {
		return nil
	}
	return &assumptions.IndexSchedule{Index: assumptions.IndexProjectionYear, At: []float64{1}, Values: []float64{v}}
}

// ratingRates are a rating's costs from its parts' rows: the annual rate by
// projection year from the projection-year parts, out to the year after
// the last row of any, from which every year's rate is the last's; their
// monthly rates when no part reads the WAL.
func ratingRates(rows []partRow) (*ratingCosts, error) {
	rc := &ratingCosts{}
	last, annualized := 0.0, false
	var plain, ann []partRow
	for _, r := range rows {
		switch {
		case r.part.byWAL:
			rc.wal = append(rc.wal, r)
			continue
		case r.part.annualized:
			ann, annualized = append(ann, r), true
		default:
			plain = append(plain, r)
		}
		last = max(last, r.sched.At[len(r.sched.At)-1])
	}
	n := int(last) + 1
	rc.yearly = make([]float64, n)
	prev := 1.0 // the share outstanding at the end of year 0
	for y := 1; y <= n; y++ {
		rate := 0.0
		if annualized {
			cost := 0.0
			for _, r := range ann {
				cost += r.part.value(r.sched, float64(y), y)
			}
			if cost >= 1 {
				return nil, fmt.Errorf("the cost in projection year %d is %v, 100%% or more", y, cost)
			}
			share := math.Pow(1-cost, float64(y))
			rate = max(1-share/prev, 0) // a year's rate is never negative (P7)
			prev = share
		}
		for _, r := range plain {
			rate += r.part.value(r.sched, float64(y), y)
		}
		rc.yearly[y-1] = rate
	}
	if len(rc.wal) == 0 {
		rc.monthly = make([]float64, n)
		for y, rate := range rc.yearly {
			rc.monthly[y] = monthlyOf(rate)
		}
	}
	return rc, nil
}

// phaseIn is a downgrade rate times share, rounded to a whole basis point,
// halves up, in decimal arithmetic: each number as its shortest decimal
// (5 basis points at 0.5 is exactly 2.5, so 3).
func phaseIn(rate, share float64) float64 {
	r, _ := new(big.Rat).SetString(strconv.FormatFloat(rate, 'g', -1, 64))
	s, _ := new(big.Rat).SetString(strconv.FormatFloat(share, 'g', -1, 64))
	bps := new(big.Rat).Mul(r, s)
	bps.Mul(bps, big.NewRat(10000, 1))
	bps.Add(bps, big.NewRat(1, 2))
	n := new(big.Int).Quo(bps.Num(), bps.Denom()) // floor: the product is not negative
	out, _ := new(big.Rat).SetFrac(n, big.NewInt(10000)).Float64()
	return out
}

// ratingWord is a rating in a message: "blank" for the blank rating.
func ratingWord(rating string) string {
	if rating == "" {
		return "blank"
	}
	return rating
}

// readRatingColumns reads a rating_columns table, rating,column: which row
// of the cost tables each rating reads, over every rating scale (letters,
// NAIC, commercial mortgage) and the blank rating (an empty rating cell).
func readRatingColumns(path, key string, ratings []string) (map[string]string, error) {
	f, err := yamlx.Open(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	defer f.Close()
	h, err := yamlx.ReadHeadedCSV(f, key+" "+path, `"rating,column"`, "rating", "column")
	if err != nil {
		return nil, err
	}
	h.Max = 2
	out := map[string]string{}
	var errs []error
	for {
		row, err := h.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		given, column := strings.TrimSpace(row[0]), strings.TrimSpace(row[1])
		rating := strings.ToUpper(given)
		switch {
		case rating == "" || slices.Contains(ratings, rating):
		case slices.Equal(ratings, pbrRatings):
			errs = append(errs, h.Errorf("line %d: rating %q is not a PBR credit rating (PBR1 … PBR%d)", h.Line(), given, pbrMax))
			continue
		default:
			errs = append(errs, h.Errorf("line %d: rating %q is in no rating scale (%s)", h.Line(), given, allScaleWords()))
			continue
		}
		if column == "" {
			errs = append(errs, h.Errorf("line %d: rating %s reads no row (the column cell is blank)", h.Line(), ratingWord(rating)))
			continue
		}
		if _, dup := out[rating]; dup {
			errs = append(errs, h.Errorf("line %d: rating %s is given twice", h.Line(), ratingWord(rating)))
			continue
		}
		out[rating] = column
	}
	return out, errors.Join(errs...)
}

// allScaleWords names every rating scale (ratingScales, in order), for a
// message: "the cm …, the letters … or the naic …".
func allScaleWords() string {
	var words []string
	for _, s := range slices.Sorted(maps.Keys(ratingScales)) {
		words = append(words, scaleWords(s))
	}
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1]
}

// costsOf are the default cost tables a bond reads, nil for none: its
// portfolio's (an overlay's, through its holding assumptions) or the
// Config's, unless the holding gives its own default_rate and the tables
// do not replace it.
func (c *Config) costsOf(b *Bond) *DefaultCosts {
	k := c.DefaultCosts
	if b.assumed != nil {
		k = b.assumed.costs
	}
	if k == nil || b.HasDefault && !k.ReplacesHoldingRates || k.vm != nil && b.pbr == 0 {
		return nil
	}
	return k
}

// holdingRates are holding b's monthly default rates by year (read at
// costMonth) at WAL wal (ratesFor; under vm20 by its PBR credit rating,
// vmRates). The WAL is read by a part along it alone; the years run to the
// tables' last row, whatever the bond's life.
func (k *DefaultCosts) holdingRates(b *Bond, wal float64) []float64 {
	if k.vm != nil {
		return k.vmRates(b, wal)
	}
	return k.ratesFor(b.Rating, wal)
}

// checkDefaultCosts checks every holding and template reading the default
// cost tables finds a row for its rating, and says how many holdings'
// own default rates the tables set aside (replaces_holding_rates).
func (c *Config) checkDefaultCosts() errList {
	var errs errList
	if c.vmCosts() != nil {
		errs = append(errs, c.setPBR(true)...)
		if len(errs) > 0 {
			return errs
		}
	}
	aside := 0
	for i := range c.Bonds {
		b := &c.Bonds[i]
		k := c.costsOf(b)
		if k == nil || b.ext != nil && !b.ext.ApplyDefaults {
			continue // reads no table: an external asset without apply_defaults keeps its vendor's flows
		}
		if err := k.checkRating(k.ratingKey(b.Rating, b.pbr)); err != nil {
			errs.addf("asset %s: %w", b.ID, err)
		}
		if b.HasDefault {
			aside++
		}
	}
	for i := range c.Templates {
		tp := &c.Templates[i]
		k := c.DefaultCosts
		if tp.assumed != nil {
			k = tp.assumed.costs
		}
		if k == nil || k.vm != nil && tp.pbr == 0 {
			continue
		}
		if err := k.checkRating(k.ratingKey(tp.Rating, tp.pbr)); err != nil {
			errs.addf("template %s: %w", tp.Name, err)
		}
	}
	if aside > 0 {
		c.Warnings = append(c.Warnings, costsAsideNote(aside))
	}
	if len(errs) == 0 && c.vmCosts() != nil {
		errs = append(errs, c.vm20Segment()...)
	}
	return errs
}

// ratingKey is the rating a holding or template reads the tables by: its
// rating, under vm20 its PBR credit rating's key.
func (k *DefaultCosts) ratingKey(rating string, pbr uint8) string {
	if k.vm != nil {
		return pbrKey(int(pbr))
	}
	return rating
}

// costsAsideNote is the line saying how many holdings' own default rates
// the default cost tables set aside.
func costsAsideNote(n int) string {
	if n == 1 {
		return "1 holding carries its own default rate; the default cost tables are used instead"
	}
	return fmt.Sprintf("%d holdings carry their own default rate; the default cost tables are used instead", n)
}
