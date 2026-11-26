package assets

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Strategy kinds (strategy.kind in assets.yaml).
const (
	StrategyNone          = "none"             // hold to maturity, leave cash in cash
	StrategyNewMoney      = "invest_new_money" // invest cash by fixed weights; shortfall rule (strategy_fixed.go)
	StrategyTargetMix     = "target_mix"       // rebalance buckets to targets; then as invest_new_money (strategy_mix.go)
	StrategyDurationMatch = "duration_match"   // hook only (strategy_hooks.go)
	StrategyKeyRateMatch  = "key_rate_match"   // hook only (strategy_hooks.go)
)

// Shortfall rules: what a strategy does when cash is below the floor (Cash).
const (
	ShortfallSellProRata  = "sell_pro_rata" // sell every holding by the same fraction
	ShortfallSellShortest = "sell_shortest" // sell holdings by remaining term, shortest first, until covered
	ShortfallSellLongest  = "sell_longest"  // the same, longest first
	ShortfallBorrow       = "borrow"        // leave cash negative (cash.borrowing_rate)
	// sell holdings by unrealised gain per unit of par (market − book
	// value), the largest loss (or gain) first, ties pro rata
	ShortfallSellLossesFirst = "sell_losses_first"
	ShortfallSellGainsFirst  = "sell_gains_first"
)

// When a strategy first trades (strategy.first_trade).
const (
	FirstTradeMonth1    = "month_1"   // at the end of month 1 (the default)
	FirstTradeValuation = "valuation" // also a round at the valuation date, month 0
)

// Bucket measures for target_mix.
const (
	MeasureMarket = "market" // market value + accrued interest
	MeasureBook   = "book"   // book value + accrued interest
)

// Weight is a share of investable cash: in a template, or left in cash
// (Template −1).
type Weight struct {
	Template int // index into Config.Templates, or −1 for cash
	Weight   float64
}

// Bucket is a named set of holdings for target_mix: those whose rating is
// in Ratings (any, if empty) and whose remaining term in years is in
// (TermLo, TermHi]: above the lower end, up to and including the upper, so
// a 5-year bond bought for a [0, 5] bucket is in it. A holding belongs to the
// first bucket it matches; a bucket's templates must land in that bucket
// when bought (checked at load). New
// money for the bucket buys its Templates in equal shares.
type Bucket struct {
	Name           string
	Ratings        []string
	TermLo, TermHi float64
	Templates      []int
	Target         float64
}

// WeightStep is one entry of weights_by_projection_year.
type WeightStep struct {
	FromYear int
	Weights  []Weight
}

// TargetStep is one entry of targets_by_projection_year: a target per
// bucket, in bucket order.
type TargetStep struct {
	FromYear int
	Targets  []float64
}

// year is the projection year of the end of month (months 1 to 12 are
// year 1; the valuation date, month 0, too).
func year(month int) int { return max(month-1, 0)/12 + 1 }

// weightsAt are the weights at the end of month.
func (sp *StrategySpec) weightsAt(month int) []Weight {
	w := sp.Weights
	for _, st := range sp.WeightSteps {
		if st.FromYear <= year(month) {
			w = st.Weights
		}
	}
	return w
}

// targetAt is bucket k's target at the end of month.
func (sp *StrategySpec) targetAt(k, month int) float64 {
	t := sp.Buckets[k].Target
	for _, st := range sp.TargetSteps {
		if st.FromYear <= year(month) {
			t = st.Targets[k]
		}
	}
	return t
}

type stepFile struct {
	FromYear *int               `yaml:"from_year" blank:"no start year declared; existing schedule validation rejects blank" blankclass:"feature"`
	Weights  map[string]float64 `yaml:"weights" blank:"no weights declared; existing loader rejects an active strategy without weights" blankclass:"split"`
	Targets  map[string]float64 `yaml:"targets" blank:"no targets declared; existing loader rejects active target strategies without targets" blankclass:"split"`
}

// checkSteps checks the from_year of steps (key names the list): the first
// 1, then increasing.
func checkSteps(key string, steps []stepFile, errs *errList) {
	if len(steps) == 0 {
		errs.addf("%s is empty", key)
	}
	prev := 0
	for i, st := range steps {
		switch {
		case st.FromYear == nil:
			errs.addf("%s[%d]: missing from_year", key, i)
		case i == 0 && *st.FromYear != 1:
			errs.addf("%s: the first entry must be from_year: 1, not %d", key, *st.FromYear)
		case *st.FromYear <= prev:
			errs.addf("%s[%d]: from_year %d must be after %d", key, i, *st.FromYear, prev)
		default:
			prev = *st.FromYear
		}
	}
}

// StrategySpec is strategy: in assets.yaml.
type StrategySpec struct {
	Kind      string
	Weights   []Weight // in template order, cash last
	Shortfall string
	MinTrade  float64 // trades with less par are skipped
	// WeightSteps is weights_by_projection_year: the weights from each
	// FromYear on (Weights is the first's); TargetSteps is target_mix's
	// targets_by_projection_year, a target per bucket (Bucket.Target is the
	// first's). Nil without them.
	WeightSteps []WeightStep
	TargetSteps []TargetStep
	// FirstTrade is FirstTradeMonth1 or FirstTradeValuation.
	FirstTrade string
	// BeyondLimit is strategy.beyond_limit: the sale rule (a sell_* rule)
	// for borrowing beyond cash.borrowing_limit_pct, or "".
	BeyondLimit string

	// target_mix
	Buckets         []Bucket
	Tolerance       float64
	RebalanceMonths int
	Measure         string

	// duration_match and key_rate_match (hooks, not yet supported)
	Target         string
	ToleranceYears float64
	Tenors         []string
}

type bucketFile struct {
	Name      *string   `yaml:"name"`
	Ratings   []string  `yaml:"ratings"`
	TermBand  []float64 `yaml:"term_band" blank:"0" blankclass:"feature"`
	Templates []string  `yaml:"templates"`
}

// strategyFile is strategy: a mapping, or the old string form "none".
type strategyFile struct {
	strategyMapping
	old string // the string form
}

// strategyMapping is the mapping form's keys (decoded strictly, without
// recursing into strategyFile.UnmarshalYAML).
type strategyMapping struct {
	Kind            *string            `yaml:"kind"`
	Weights         map[string]float64 `yaml:"weights" blank:"no weights declared; existing loader rejects an active strategy without weights" blankclass:"split"`
	Shortfall       *string            `yaml:"shortfall"`
	MinTrade        *float64           `yaml:"min_trade" blank:"0" blankclass:"feature"`
	Targets         map[string]float64 `yaml:"targets" blank:"no targets declared; existing loader rejects active target strategies without targets" blankclass:"split"`
	Buckets         []bucketFile       `yaml:"buckets"`
	Tolerance       *float64           `yaml:"tolerance" blank:"no tolerance declared; existing loader rejects an active target strategy without tolerance" blankclass:"feature"`
	RebalanceMonths *int               `yaml:"rebalance_months" blank:"12" blankclass:"feature"`
	Measure         *string            `yaml:"measure"`
	Target          *string            `yaml:"target"`
	ToleranceYears  *float64           `yaml:"tolerance_years" blank:"0" blankclass:"feature"`
	Tenors          []string           `yaml:"tenors"`
	FirstTrade      *string            `yaml:"first_trade"`
	WeightsByYear   []stepFile         `yaml:"weights_by_projection_year"`
	TargetsByYear   []stepFile         `yaml:"targets_by_projection_year"`
	BeyondLimit     *string            `yaml:"beyond_limit"`
}

func (f *strategyFile) UnmarshalYAML(unmarshal func(any) error) error {
	var s string
	if err := unmarshal(&s); err == nil {
		*f = strategyFile{old: strings.TrimSpace(s)}
		return nil
	}
	var m strategyMapping
	if err := unmarshal(&m); err != nil {
		return err
	}
	*f = strategyFile{strategyMapping: m}
	return nil
}

// build checks the strategy against the templates and rating scheme.
func (f *strategyFile) build(templates []Template, scheme string) (StrategySpec, error) {
	sp := StrategySpec{Kind: StrategyNone, RebalanceMonths: 12, Measure: MeasureMarket, FirstTrade: FirstTradeMonth1}
	if f.old != "" {
		// The string form, kept for files written before strategies: only none.
		if !strings.EqualFold(f.old, StrategyNone) {
			return sp, fmt.Errorf("strategy %q: give strategy: {kind: ...} (%s)", f.old, strings.Join(strategyKinds, ", "))
		}
		return sp, nil
	}
	var errs errList
	if f.Kind == nil {
		return sp, fmt.Errorf("strategy: %w", yamlx.Missing("kind", strings.Join(strategyKinds, ", ")))
	}
	kind, err := yamlx.Choice("kind", *f.Kind, strategyKinds...)
	if err != nil {
		return sp, fmt.Errorf("strategy: %w", err)
	}
	sp.Kind = kind
	invests := sp.Kind == StrategyNewMoney || sp.Kind == StrategyTargetMix
	mix := sp.Kind == StrategyTargetMix
	hook := sp.Kind == StrategyDurationMatch || sp.Kind == StrategyKeyRateMatch
	// Keys for other kinds are errors, so a misplaced key is not ignored.
	not := func(set bool, key string, ok bool) {
		if set && !ok {
			errs.addf("%s is not used by kind %s", key, sp.Kind)
		}
	}
	not(f.Weights != nil, "weights", invests || hook)
	not(f.WeightsByYear != nil, "weights_by_projection_year", invests)
	not(f.TargetsByYear != nil, "targets_by_projection_year", mix)
	not(f.Shortfall != nil, "shortfall", invests || hook)
	not(f.MinTrade != nil, "min_trade", invests || hook)
	not(f.Targets != nil, "targets", mix)
	not(f.Buckets != nil, "buckets", mix)
	not(f.Tolerance != nil, "tolerance", mix)
	not(f.RebalanceMonths != nil, "rebalance_months", mix)
	not(f.Measure != nil, "measure", mix)
	not(f.Target != nil, "target", hook)
	not(f.ToleranceYears != nil, "tolerance_years", hook)
	not(f.Tenors != nil, "tenors", sp.Kind == StrategyKeyRateMatch)
	not(f.FirstTrade != nil, "first_trade", sp.Kind != StrategyNone)
	not(f.BeyondLimit != nil, "beyond_limit", invests || hook)
	if f.FirstTrade != nil {
		if v, err := yamlx.Choice("first_trade", *f.FirstTrade, FirstTradeMonth1, FirstTradeValuation); err != nil {
			errs.addf("%w", err)
		} else {
			sp.FirstTrade = v
		}
	}
	if sp.Kind == StrategyNone {
		return sp, errs.joined("strategy: ")
	}

	index := map[string]int{}
	for i, t := range templates {
		index[t.Name] = i
	}
	if len(templates) == 0 {
		errs.addf("kind %s buys templates, so give templates", sp.Kind)
	}
	switch {
	case f.Weights != nil && f.WeightsByYear != nil:
		errs.addf("give weights or weights_by_projection_year, not both")
	case f.WeightsByYear != nil:
		checkSteps("weights_by_projection_year", f.WeightsByYear, &errs)
		for i, st := range f.WeightsByYear {
			key := fmt.Sprintf("weights_by_projection_year[%d].weights", i)
			if st.Targets != nil {
				errs.addf("weights_by_projection_year[%d]: targets is for targets_by_projection_year", i)
			}
			if st.Weights == nil {
				errs.addf(`%s: missing (a share of investable cash for each template, or cash; they sum to 1)`, key)
			}
			from := 1
			if st.FromYear != nil {
				from = *st.FromYear
			}
			sp.WeightSteps = append(sp.WeightSteps, WeightStep{FromYear: from, Weights: parseWeights(key, st.Weights, index, &errs)})
		}
		if len(sp.WeightSteps) > 0 {
			sp.Weights = sp.WeightSteps[0].Weights
		}
	case f.Weights == nil:
		errs.addf("%w, or weights_by_projection_year", yamlx.Missing("weights", "a share of investable cash for each template, or cash; they sum to 1"))
	default:
		sp.Weights = parseWeights("weights", f.Weights, index, &errs)
	}
	if f.Shortfall == nil {
		errs.addf("%w", yamlx.Missing("shortfall", strings.Join(shortfallRules, ", ")))
	} else if v, err := yamlx.Choice("shortfall", *f.Shortfall, shortfallRules...); err != nil {
		errs.addf("%w", err)
	} else {
		sp.Shortfall = v
	}
	if f.BeyondLimit != nil {
		if v, err := yamlx.Choice("beyond_limit", *f.BeyondLimit, saleRules()...); err != nil {
			errs.addf("%w", yamlx.Hint(err, "a sale rule"))
		} else {
			sp.BeyondLimit = v
		}
	}
	if f.MinTrade != nil {
		sp.MinTrade = *f.MinTrade
		if err := yamlx.NonNegative("min_trade", sp.MinTrade); err != nil {
			errs.addf("%w", err)
		}
	}

	if mix {
		sp.buildMix(f, templates, index, scheme, &errs)
	}
	if hook {
		sp.buildHook(f, &errs)
	}
	return sp, errs.joined("strategy: ")
}

// parseWeights reads a weights mapping (key names it in errors), in
// template order, cash last; they must sum to 1.
func parseWeights(key string, m map[string]float64, index map[string]int, errs *errList) []Weight {
	var out []Weight
	sum := 0.0
	for name, w := range m {
		if err := yamlx.NonNegative(key+"."+name, w); err != nil {
			errs.addf("%w", err)
		}
		sum += w
		k, ok := index[name]
		if name == "cash" {
			k, ok = -1, true
		}
		if !ok {
			errs.addf("%s.%s: no template of that name", key, name)
			continue
		}
		out = append(out, Weight{Template: k, Weight: w})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Template, out[j].Template
		return a >= 0 && (b < 0 || a < b)
	})
	if m != nil && math.Abs(sum-1) > weightTolerance {
		errs.addf("%s sum to %v, not 1", key, sum)
	}
	return out
}

// weightTolerance is the rounding allowed on the sum of 1 of a strategy's
// weights and of its targets (the GUI's TOLERANCE.strategyWeights mirrors
// it).
const weightTolerance = 1e-9

var strategyKinds = []string{StrategyNone, StrategyNewMoney, StrategyTargetMix, StrategyDurationMatch, StrategyKeyRateMatch}
var shortfallRules = []string{ShortfallSellProRata, ShortfallSellShortest, ShortfallSellLongest, ShortfallSellLossesFirst, ShortfallSellGainsFirst, ShortfallBorrow}

// saleRules are the shortfall rules that sell (all but borrow).
func saleRules() []string {
	return slices.DeleteFunc(slices.Clone(shortfallRules), func(r string) bool { return r == ShortfallBorrow })
}

func (sp *StrategySpec) buildMix(f *strategyFile, templates []Template, index map[string]int, scheme string, errs *errList) {
	if f.Tolerance == nil {
		errs.addf("%w", yamlx.Missing("tolerance", "the band around each target weight, e.g. 0.02"))
	} else if sp.Tolerance = *f.Tolerance; sp.Tolerance < 0 || sp.Tolerance >= 1 {
		errs.addf("tolerance = %v must be from 0 to below 1", sp.Tolerance)
	}
	if f.RebalanceMonths != nil {
		sp.RebalanceMonths = *f.RebalanceMonths
		if err := yamlx.AtLeastInt("rebalance_months", sp.RebalanceMonths, 1); err != nil {
			errs.addf("%w", err)
		}
	}
	if f.Measure != nil {
		if v, err := yamlx.Choice("measure", *f.Measure, MeasureMarket, MeasureBook); err != nil {
			errs.addf("%w", err)
		} else {
			sp.Measure = v
		}
	}
	if len(f.Buckets) == 0 {
		errs.addf("%w", yamlx.Missing("buckets"))
	}
	names := map[string]bool{}
	for i, bf := range f.Buckets {
		b := Bucket{TermHi: math.Inf(1)}
		if bf.Name == nil || strings.TrimSpace(*bf.Name) == "" {
			errs.addf("bucket %d has no name", i+1)
			continue
		}
		b.Name = strings.TrimSpace(*bf.Name)
		if names[b.Name] {
			errs.addf("bucket %s appears twice", b.Name)
		}
		names[b.Name] = true
		// A bucket's ratings are in the scheme or the cm scale (a mortgage's
		// CM1 … CM5), as a holding rule's are (checkRatingKey).
		for _, given := range bf.Ratings {
			r, err := checkRatingKey(scheme, given)
			if err != nil {
				errs.addf("bucket %s: %w", b.Name, err)
				r = given
			}
			b.Ratings = append(b.Ratings, r)
		}
		if bf.TermBand != nil {
			if len(bf.TermBand) != 2 || bf.TermBand[0] < 0 || bf.TermBand[1] <= bf.TermBand[0] {
				errs.addf("bucket %s: term_band must be [lo, hi] in years, 0 <= lo < hi", b.Name)
			} else {
				b.TermLo, b.TermHi = bf.TermBand[0], bf.TermBand[1]
			}
		}
		// A bucket of cm ratings only holds mortgages, which are held only
		// (no template rates in the cm scale): it buys nothing.
		if len(bf.Templates) == 0 && !b.heldOnly() {
			errs.addf("bucket %s: give the templates it buys", b.Name)
		}
		for _, t := range bf.Templates {
			k, ok := index[t]
			if !ok {
				errs.addf("bucket %s: no template %s", b.Name, t)
			}
			b.Templates = append(b.Templates, k)
		}
		if f.TargetsByYear == nil {
			w, ok := f.Targets[b.Name]
			if !ok {
				errs.addf("targets has no weight for bucket %s", b.Name)
			}
			b.Target = w
		}
		sp.Buckets = append(sp.Buckets, b)
	}
	// A bucket's own purchases must count in it, or every rebalance sells
	// and buys the same bucket: each template, as bought (its rating, its
	// full term), must fall in the bucket first.
	for k, b := range sp.Buckets {
		for _, t := range b.Templates {
			if t < 0 || t >= len(templates) {
				continue
			}
			tp := templates[t]
			if got := firstBucket(sp.Buckets, tp.Rating, tp.TermYears); got != k {
				where := "in no bucket"
				if got >= 0 {
					where = "in bucket " + sp.Buckets[got].Name
				}
				errs.addf("bucket %s buys %s (rating %s, %v years), which lands %s when bought: match its ratings and term_band (lo, hi] to the bucket's",
					b.Name, tp.Name, tp.Rating, tp.TermYears, where)
			}
		}
	}
	checkTargets := func(key string, m map[string]float64) {
		sum := 0.0
		for name, w := range m {
			if !names[name] {
				errs.addf("%s.%s: no bucket of that name", key, name)
			}
			if err := yamlx.NonNegative(key+"."+name, w); err != nil {
				errs.addf("%w", err)
			}
			sum += w
		}
		if math.Abs(sum-1) > weightTolerance {
			errs.addf("%s sum to %v, not 1", key, sum)
		}
	}
	if f.TargetsByYear == nil {
		checkTargets("targets", f.Targets)
		return
	}
	if f.Targets != nil {
		errs.addf("give targets or targets_by_projection_year, not both")
	}
	checkSteps("targets_by_projection_year", f.TargetsByYear, errs)
	for i, st := range f.TargetsByYear {
		key := fmt.Sprintf("targets_by_projection_year[%d].targets", i)
		if st.Weights != nil {
			errs.addf("targets_by_projection_year[%d]: weights is for weights_by_projection_year", i)
		}
		checkTargets(key, st.Targets)
		step := TargetStep{FromYear: 1, Targets: make([]float64, len(sp.Buckets))}
		if st.FromYear != nil {
			step.FromYear = *st.FromYear
		}
		for k, b := range sp.Buckets {
			w, ok := st.Targets[b.Name]
			if !ok {
				errs.addf("%s has no weight for bucket %s", key, b.Name)
			}
			step.Targets[k] = w
		}
		sp.TargetSteps = append(sp.TargetSteps, step)
	}
	if len(sp.TargetSteps) > 0 {
		for k := range sp.Buckets {
			sp.Buckets[k].Target = sp.TargetSteps[0].Targets[k]
		}
	}
}

// NewStrategy returns the strategy the config describes.
func (c *Config) NewStrategy() Strategy {
	switch c.Strategy.Kind {
	case StrategyNewMoney:
		return &NewMoney{Spec: &c.Strategy}
	case StrategyTargetMix:
		return &TargetMix{NewMoney{Spec: &c.Strategy}}
	}
	return NoTrades{}
}

// sells reports whether the strategy can sell a bond: every kind but none
// and invest_new_money with shortfall: borrow and no beyond_limit.
func (sp *StrategySpec) sells() bool {
	switch sp.Kind {
	case StrategyNone:
		return false
	case StrategyNewMoney:
		return sp.Shortfall != ShortfallBorrow || sp.BeyondLimit != ""
	}
	return true
}

// investsInTemplates reports whether some template has a weight (in some
// year).
func (sp *StrategySpec) investsInTemplates() bool {
	steps := sp.WeightSteps
	if steps == nil {
		steps = []WeightStep{{Weights: sp.Weights}}
	}
	for _, st := range steps {
		if weighsTemplate(st.Weights) {
			return true
		}
	}
	return false
}

// cashOnlyStep is the first step of weights_by_projection_year that gives
// no template a weight (all its weight in cash), or nil.
func (sp *StrategySpec) cashOnlyStep() *WeightStep {
	for i := range sp.WeightSteps {
		if !weighsTemplate(sp.WeightSteps[i].Weights) {
			return &sp.WeightSteps[i]
		}
	}
	return nil
}

// weighsTemplate reports whether some template has a weight in ws.
func weighsTemplate(ws []Weight) bool {
	for _, w := range ws {
		if w.Template >= 0 && w.Weight > 0 {
			return true
		}
	}
	return false
}

// heldOnly reports whether the bucket lists cm ratings only: it holds
// mortgage loans, which no template buys (they are held only), so it
// takes no templates and never buys.
func (b *Bucket) heldOnly() bool {
	if len(b.Ratings) == 0 {
		return false
	}
	for _, r := range b.Ratings {
		if !slices.Contains(ratingScales[RatingsCM], r) {
			return false
		}
	}
	return true
}

// matches reports whether a holding of rating with years to maturity
// belongs to the bucket: rating in Ratings (any, if empty) and
// TermLo < years ≤ TermHi.
func (b *Bucket) matches(rating string, years float64) bool {
	if len(b.Ratings) > 0 && !slices.Contains(b.Ratings, rating) {
		return false
	}
	return years > b.TermLo && years <= b.TermHi
}

// firstBucket is the index of the first bucket a holding of rating with
// years to maturity matches, or −1.
func firstBucket(buckets []Bucket, rating string, years float64) int {
	for k := range buckets {
		if buckets[k].matches(rating, years) {
			return k
		}
	}
	return -1
}

// remaining is the remaining term of a holding at the end of month, in
// years: to its current final principal month (MaturityMonth; after a
// balloon extension, the new one), not its weighted average life, for a
// sinker, a mortgage or a window as for a bullet.
func remaining(h *Holding, month int) float64 {
	return float64(h.MaturityMonth()-month) / 12
}
