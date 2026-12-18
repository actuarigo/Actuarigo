package assets

// The asset overlay (VB01_2h): a regime's prescribed rules for the asset
// side of a valuation (the reinvestment mix and spreads, default costs by
// rating, no borrowing, which assets are sold first), applied on top of a
// segment's own asset assumptions and strategy for a solve, without editing
// them. It changes no liability cash flow, so no LCF key reads it; the solve
// node's key does (SHA256).
//
//	format_version: 1
//	asset_overlay: bma_sba_prescribed
//	label: Prescribed reinvestment and defaults (user-entered values)
//	replace:                      # keys of the asset assumptions file, replaced whole
//	  defaults: {method: par_decrement, rate: 0.0020, by_rating: {AAA: 0.0002, A: 0.0010}}
//	  spreads: {table: ../tables/reinvest_spreads.csv}
//	  templates: [...]
//	  strategy: {kind: invest_new_money, weights: {...}, shortfall: sell_pro_rata}
//	  investment_expense: 0.0015
//	cash:                         # keys of the cash block, replaced one by one
//	  borrowing_limit_pct: 0
//	forbid: [borrowing]           # checks on the overlaid config, never a change
//
// The values are the user's: a regime package ships an overlay with the keys
// and no prescribed numbers.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// OverlayFormatVersion is the newest asset overlay format this binary reads.
const OverlayFormatVersion = 1

// What an overlay's forbid: may name.
const (
	ForbidBorrowing     = "borrowing"      // shortfall: borrow, unless cash.borrowing_limit_pct is 0
	ForbidExternalSales = "external_sales" // a sale of an external, vendor-projected asset (bonds may be sold)
	// A purchase of a template marked sba_category: not_eligible: not
	// made, the amount the strategy gives it held in cash, with one note
	// (owner, 2026-12-02, group 28; LIM-EBS-004).
	ForbidNotEligiblePurchases = "not_eligible_purchases"
)

// ForbidChecks are the forbid: values.
var ForbidChecks = []string{ForbidBorrowing, ForbidExternalSales, ForbidNotEligiblePurchases}

// OverlayReplaceable are the asset assumption keys replace: may name.
var OverlayReplaceable = []string{"defaults", "spreads", "templates", "strategy", "investment_expense", "transaction_costs_bps", "realized_gains"}

// overlayFixed are the keys an overlay may not override, with the reason.
var overlayFixed = map[string]string{
	"inforce":            "the holdings are the segment's own",
	"holdings":           "the holdings are the segment's own",
	"external_cashflows": "external cash flows belong to the segment's holdings",
	"ratings":            "ratings.scheme is the scheme the segment's holdings are rated in",
	"interest_scenarios": "the scenarios are the projection's",
	"scenario":           "the scenarios are the projection's",
	"valuation_date":     "the valuation date is the run's",
	"opening_assets":     "the segment's opening position is the structure's (VB01_2e, VB01_4e)",
	"cash":               "the cash keys are replaced one by one in the overlay's own cash: block, beside replace:",
}

// OverlayPathKeys are the keys of an overlay whose values are files,
// relative to the overlay.
var OverlayPathKeys = []string{"replace.spreads.table", "replace.spreads.long_term_table",
	"replace.spreads.pbr_rating_table", "replace.spreads.rating_columns",
	"replace.defaults.expected_loss_table", "replace.defaults.downgrade_table", "replace.defaults.rating_columns",
	"replace.defaults.pbr_rating_table", "replace.defaults.baseline_table", "replace.defaults.current_spread_table", "replace.defaults.long_term_spread_table"}

// overlayFile is an asset overlay as written.
type overlayFile struct {
	AssetOverlay *string       `yaml:"asset_overlay"`
	Label        *string       `yaml:"label"`
	Replace      *overlayParts `yaml:"replace"`
	Cash         *cashFile     `yaml:"cash"`
	Forbid       []string      `yaml:"forbid"`
	// ReinvestAs is a reinvestment mix (US4: VM-20 7.E.1.g's alternative),
	// run in place of another set of rules' strategy (WithReinvestmentOf).
	ReinvestAs *reinvestMixFile `yaml:"reinvest_as"`
}

// overlayParts are the asset assumption keys an overlay replaces.
type overlayParts struct {
	Defaults          *defaultsFile  `yaml:"defaults"`
	Spreads           *spreadsFile   `yaml:"spreads"`
	Templates         []templateFile `yaml:"templates"`
	Strategy          *strategyFile  `yaml:"strategy"`
	InvestmentExpense *float64       `yaml:"investment_expense" blank:"0" blankclass:"additive"`
	TransactionCosts  *float64       `yaml:"transaction_costs_bps" blank:"0" blankclass:"feature"`
	RealizedGains     *string        `yaml:"realized_gains"`
}

// OverlayFileShape is a zero value of the struct an asset overlay decodes
// into, for the GUI's document schema.
func OverlayFileShape() any { return overlayFile{} }

// Overlay is an asset overlay file, read and checked (LoadOverlay).
type Overlay struct {
	Name, Label string
	File        string
	// Tables are the files the overlay names (its spread tables and
	// default cost tables), resolved.
	Tables []string
	Forbid []string
	// Blank are the replace: and cash: keys written blank, in order
	// ("replace.defaults", "cash.borrowing_limit_pct"; "replace" for a blank
	// replace: as a whole): not overridden, the segment keeps its own.
	Blank []string
	// Files are the overlay files read, in order: one for a loaded
	// overlay, each of a merged one's (MergeOverlays).
	Files []string
	// DefaultsFrom is the file whose defaults the overlay applies, "" when
	// none gives them.
	DefaultsFrom string

	sha256    string
	replace   overlayParts
	templates bool // replace: names templates (an empty list included)
	cash      *cashFile
	// share is a downgrade share given from outside the file
	// (WithDowngradeShare), replacing the file's; nil for the file's.
	share *float64
	// reinvestAs is this file's own reinvestment mix (its reinvest_as:
	// key); alternative is another file's, which replaces the reinvestment
	// strategy once this overlay is applied (WithReinvestmentOf).
	reinvestAs, alternative *reinvestMix
}

// SHA256 is the hash of the overlay file and every file it names, in order,
// and of a downgrade share given from outside (WithDowngradeShare): what a
// solve node's key holds for it.
func (o *Overlay) SHA256() string { return o.sha256 }

// WithDowngradeShare returns a copy of the overlay whose default cost tables
// (defaults.method nominal_by_year) take downgrade share share in place of
// the file's (EB1b §4: each block's solve its own), its hash including the
// share. The share is checked when the copy is applied, as the file's is;
// an overlay whose defaults read no cost tables does not read it.
func (o *Overlay) WithDowngradeShare(share float64) *Overlay {
	cp := *o
	cp.share = &share
	sum := sha256.Sum256([]byte(o.sha256 + "\x00downgrade_share=" + strconv.FormatFloat(share, 'g', -1, 64)))
	cp.sha256 = hex.EncodeToString(sum[:])
	return &cp
}

// A reinvestment mix (reinvest_as:, US4): an overlay file that declares
// the reinvestment another set of asset rules is to be run under instead
// of its own strategy, at that strategy's weighted average life: VM-20
// 7.E.1.g's alternative investment strategy (public non-callable corporates,
// 50% PBR credit rating 6, 50% PBR credit rating 3) is one file, VM-22
// 4.D.3.b's (5% / 15% / 80%) another.
//
//	reinvest_as:
//	  label: VM-20 7.E.1.g alternative investment strategy
//	  frequency: 2                       # coupons a year (blank: 2)
//	  mix:
//	    - {name: alternative_a, rating: A, weight: 0.5}
//	    - {name: alternative_aa, rating: AA, weight: 0.5}
type reinvestMixFile struct {
	Label     *string `yaml:"label"`
	Frequency *int    `yaml:"frequency" blank:"2" blankclass:"feature"`
	Mix       []struct {
		Name   *string  `yaml:"name"`
		Rating *string  `yaml:"rating"`
		Weight *float64 `yaml:"weight" blank:"0" blankclass:"split"`
	} `yaml:"mix"`
}

type reinvestMix struct {
	label     string
	frequency int
	names     []string
	ratings   []string
	weights   []float64
}

func loadReinvestMix(f *reinvestMixFile, errs *errList) *reinvestMix {
	if f == nil {
		return nil
	}
	m := &reinvestMix{frequency: 2}
	if f.Label != nil {
		m.label = strings.TrimSpace(*f.Label)
	}
	if f.Frequency != nil && *f.Frequency > 0 {
		m.frequency = *f.Frequency
	}
	sum := 0.0
	for i, x := range f.Mix {
		if x.Name == nil || strings.TrimSpace(*x.Name) == "" || x.Rating == nil || strings.TrimSpace(*x.Rating) == "" {
			continue // a row with no bond named or rated is left out
		}
		w := 0.0
		if x.Weight != nil {
			w = *x.Weight
		}
		if w < 0 {
			errs.addf("reinvest_as.mix[%d]: a weight is 0 or more", i)
		}
		m.names, m.ratings, m.weights = append(m.names, strings.TrimSpace(*x.Name)), append(m.ratings, strings.TrimSpace(*x.Rating)), append(m.weights, w)
		sum += w
	}
	if len(m.names) == 0 || math.Abs(sum-1) > 1e-9 {
		errs.addf("reinvest_as.mix: its weights sum to %g, not 1", sum)
	}
	return m
}

// WithReinvestmentOf returns a copy of the overlay that, once applied,
// replaces the reinvestment templates and strategy by alt's reinvestment
// mix (its reinvest_as:): one bullet template per mix entry, all of one
// term, the weighted average life of the company strategy's reinvestment
// templates as the company run builds them (a purchase universe merged in;
// by its weights, the first projection year's under
// weights_by_projection_year; equal weights for a strategy with none) in
// whole coupon periods, bought by an invest-new-money of the mix's weights
// keeping the company strategy's shortfall rule and minimum trade. A
// segment that reinvests nothing (no strategy, or no templates) is left as
// it is, and so is one whose templates carry no weight (no weighted average
// life: the alternative is not run for it, its note says so). Its hash is
// the overlay's and alt's. An alt with no mix is an error.
func (o *Overlay) WithReinvestmentOf(alt *Overlay) (*Overlay, error) {
	if alt == nil || alt.reinvestAs == nil {
		return nil, fmt.Errorf("asset rules %s declare no reinvest_as: mix", alt.File)
	}
	cp := *o
	cp.alternative = alt.reinvestAs
	sum := sha256.Sum256([]byte(o.sha256 + "\x00reinvest_as=" + alt.sha256))
	cp.sha256 = hex.EncodeToString(sum[:])
	return &cp, nil
}

// altOutcome is what applying a reinvestment mix did: the company
// strategy's weighted average life (0 when the parts were left as they
// are), whether it was read on the first projection year's weights, and
// why the alternative was not run when the segment reinvests but no
// weighted average life can be found ("" otherwise).
type altOutcome struct {
	wal       float64
	firstYear bool
	refused   string
}

// apply is WithReinvestmentOf's change to the parts an overlay has
// applied. The company strategy's templates and weights are read as its
// build reads them: a purchase universe is merged into a copy of the parts
// (mergeUniverse, the build's own merge; its errors are the company
// build's to report).
func (m *reinvestMix) apply(parts *strategyParts, rating func(string) string) altOutcome {
	st := parts.strategy
	if st == nil || st.old != "" || st.Kind != nil && strings.TrimSpace(*st.Kind) == StrategyNone {
		return altOutcome{}
	}
	built := parts
	if parts.universe != nil {
		cp := parts.clone()
		_ = cp.mergeUniverse()
		built = &cp
	}
	if len(built.templates) == 0 {
		return altOutcome{}
	}
	var out altOutcome
	weights := built.strategy.Weights
	if by := built.strategy.WeightsByYear; len(by) > 0 {
		weights, out.firstYear = by[0].Weights, true // from_year 1: the valuation date's reinvestment
	}
	var sum, wsum float64
	for _, t := range built.templates {
		if t.Name == nil || t.TermYears == nil || *t.TermYears <= 0 {
			continue
		}
		w := 1.0
		if len(weights) > 0 {
			w = weights[strings.TrimSpace(*t.Name)]
		}
		if w > 0 {
			sum, wsum = sum+w**t.TermYears, wsum+w
		}
	}
	if wsum <= 0 {
		return altOutcome{refused: "is not run for this segment: the company strategy puts no weight on a reinvestment asset with a term, so the weighted average life of its reinvestment assets cannot be found, and the company strategy's reserve is used"}
	}
	f := float64(m.frequency)
	out.wal = max(math.Round(sum/wsum*f), 1) / f // whole coupon periods
	mixWeights := map[string]float64{}
	parts.templates, parts.universe = nil, nil
	for i, n := range m.names {
		name, rating, term, freq := n, rating(m.ratings[i]), out.wal, m.frequency
		parts.templates = append(parts.templates, templateFile{Name: &name, Rating: &rating, TermYears: &term, Frequency: &freq})
		mixWeights[n] = m.weights[i]
	}
	kind := StrategyNewMoney
	alt := strategyFile{strategyMapping: strategyMapping{Kind: &kind, Weights: mixWeights, Shortfall: st.Shortfall, MinTrade: st.MinTrade}}
	parts.strategy = &alt
	return out
}

// alternativeRating is how the alternative's bonds are rated on c, its
// spreads sp: a rating as the mix writes it where the spreads are read by
// PBR credit rating (spreads.method vm20); on spreads by the scheme's
// ratings (a segment's own table), a PBR credit rating is written as the
// first of the scheme's ratings with that PBR credit rating in Table K (the
// one c's VM-20 default costs read; the shipped one when they read none),
// so the table's rows are read as they were: under letters, PBR 6 is A and
// PBR 3 is AA. A PBR credit rating no scheme rating has is left as it is.
func (c *Config) alternativeRating(sp *spreadsFile) func(string) string {
	same := func(r string) string { return r }
	if sp != nil && sp.Method != nil && strings.EqualFold(strings.TrimSpace(*sp.Method), SpreadsVM20) {
		return same
	}
	var tk *tableK
	if k := c.vmCosts(); k != nil {
		tk = k.vm.tk
	}
	if tk == nil {
		var err error
		if tk, err = loadTableK(""); err != nil {
			return same
		}
	}
	return func(r string) string {
		n, ok := pbrOfKey(r)
		if !ok {
			return r
		}
		for _, s := range ratingScales[c.RatingScheme] {
			if m, err := tk.ofRating(c.RatingScheme, s); err == nil && m == n {
				return s
			}
		}
		return r
	}
}

// note is the mix's line in the config's notes.
func (m *reinvestMix) note(r altOutcome) string {
	label := m.label
	if label == "" {
		label = "the alternative reinvestment"
	}
	switch {
	case r.refused != "":
		return label + " " + r.refused
	case r.wal == 0:
		return label + ": this segment reinvests nothing, so it is the company strategy"
	}
	var parts []string
	for i, n := range m.names {
		rating := m.ratings[i]
		if k, ok := pbrOfKey(rating); ok {
			rating = "PBR credit rating " + strconv.Itoa(k)
		}
		parts = append(parts, fmt.Sprintf("%s%% %s (%s)", strconv.FormatFloat(100*m.weights[i], 'f', -1, 64), rating, n))
	}
	s := fmt.Sprintf("%s: reinvestment in %s of %s years, the company strategy's weighted average life", label, strings.Join(parts, ", "), strconv.FormatFloat(r.wal, 'f', -1, 64))
	if r.firstYear {
		s += ". The weighted average life is taken on the company strategy's weights for the first projection year, the reinvestment it makes at the valuation date"
	}
	return s
}

// HasNotes reports an overlay whose rules carry information lines on the
// configs they are applied to (Config.Notes): VM-20's default costs or
// spreads.
func (o *Overlay) HasNotes() bool {
	d, s := o.replace.Defaults, o.replace.Spreads
	return o.alternative != nil || slices.Contains(o.Forbid, ForbidNotEligiblePurchases) || d != nil && strings.EqualFold(strings.TrimSpace(strOr(d.Method)), DefaultVM20) ||
		s != nil && strings.EqualFold(strings.TrimSpace(strOr(s.Method)), SpreadsVM20)
}

// DefaultCostTables reports whether the overlay's defaults read default
// cost tables (defaults.method nominal_by_year): what a downgrade share
// given from outside scales.
func (o *Overlay) DefaultCostTables() bool {
	d := o.replace.Defaults
	return d != nil && d.Method != nil && strings.EqualFold(strings.TrimSpace(*d.Method), DefaultNominalByYear)
}

// defaults are the defaults the overlay replaces, with a share given from
// outside (WithDowngradeShare) in place of the file's; nil for none.
func (o *Overlay) defaults() *defaultsFile {
	d := o.replace.Defaults
	if d == nil || o.share == nil {
		return d
	}
	cp := *d
	cp.DowngradeShare = o.share
	return &cp
}

// MergeOverlays is the overlays applied in order as one (EB2b §1.1): a
// replace: key a later overlay gives replaces the earlier one's whole, a
// cash: key the earlier one's of that name, and a key a later overlay
// leaves blank or omits keeps the earlier one's (the meaning a blank has
// in one file, Apply); forbid: is every overlay's, each once; a downgrade
// share given from outside is the last one given, as are a reinvestment
// mix (reinvest_as:) and an alternative reinvestment (WithReinvestmentOf). The name, label and file
// are the last overlay's; Files and Tables every overlay's, in order.
// Blank are the keys left blank in some overlay that no overlay gives. The
// hash is the overlays' hashes in order. One overlay is itself.
func MergeOverlays(list ...*Overlay) *Overlay {
	switch len(list) {
	case 0:
		return nil
	case 1:
		return list[0]
	}
	m := &Overlay{}
	var sums []string
	given := map[string]bool{}
	var blank []string
	for _, o := range list {
		m.Name, m.Label, m.File = o.Name, o.Label, o.File
		m.Files = append(m.Files, o.Files...)
		m.Tables = append(m.Tables, o.Tables...)
		for _, f := range o.Forbid {
			if !slices.Contains(m.Forbid, f) {
				m.Forbid = append(m.Forbid, f)
			}
		}
		sums = append(sums, o.sha256)
		if o.share != nil {
			m.share = o.share
		}
		if o.reinvestAs != nil {
			m.reinvestAs = o.reinvestAs
		}
		if o.alternative != nil {
			m.alternative = o.alternative
		}
		r := &o.replace
		set := func(key string, ok bool) {
			if ok {
				given[key] = true
			}
		}
		if r.Defaults != nil {
			m.replace.Defaults, m.DefaultsFrom = r.Defaults, o.DefaultsFrom
		}
		set("replace.defaults", r.Defaults != nil)
		if r.Spreads != nil {
			m.replace.Spreads = overSpreads(m.replace.Spreads, r.Spreads)
		}
		set("replace.spreads", r.Spreads != nil)
		if o.templates {
			m.replace.Templates, m.templates = r.Templates, true
		}
		set("replace.templates", o.templates)
		if r.Strategy != nil {
			m.replace.Strategy = r.Strategy
		}
		set("replace.strategy", r.Strategy != nil)
		if r.InvestmentExpense != nil {
			m.replace.InvestmentExpense = r.InvestmentExpense
		}
		set("replace.investment_expense", r.InvestmentExpense != nil)
		if r.TransactionCosts != nil {
			m.replace.TransactionCosts = r.TransactionCosts
		}
		set("replace.transaction_costs_bps", r.TransactionCosts != nil)
		if r.RealizedGains != nil {
			m.replace.RealizedGains = r.RealizedGains
		}
		set("replace.realized_gains", r.RealizedGains != nil)
		if oc := o.cash; oc != nil {
			c := &cashFile{}
			if m.cash != nil {
				*c = *m.cash
			}
			m.cash = c
			if oc.Rate != nil {
				c.Rate = oc.Rate
			}
			if oc.BorrowingRate != nil {
				c.BorrowingRate = oc.BorrowingRate
			}
			set("cash.rate", oc.Rate != nil)
			set("cash.borrowing_rate", oc.BorrowingRate != nil)
			for _, kv := range []struct {
				key      string
				dst, src **float64
			}{{"cash.minimum", &c.Minimum, &oc.Minimum}, {"cash.minimum_pct", &c.MinimumPct, &oc.MinimumPct},
				{"cash.maximum_pct", &c.MaximumPct, &oc.MaximumPct}, {"cash.borrowing_limit_pct", &c.BorrowingLimitPct, &oc.BorrowingLimitPct}} {
				if *kv.src != nil {
					*kv.dst = *kv.src
					given[kv.key] = true
				}
			}
		}
		for _, b := range o.Blank {
			if !slices.Contains(blank, b) {
				blank = append(blank, b)
			}
		}
	}
	for _, b := range blank {
		part := false // a whole replace: or cash: blank, some key under it given
		for k := range given {
			part = part || strings.HasPrefix(k, b+".")
		}
		if !given[b] && !part {
			m.Blank = append(m.Blank, b)
		}
	}
	sum := sha256.Sum256([]byte("merged asset overlays\x00" + strings.Join(sums, "\x00")))
	m.sha256 = hex.EncodeToString(sum[:])
	return m
}

// LoadOverlay reads the asset overlay at path, strictly. The values it
// replaces are checked when it is applied (Apply), by the asset loader's
// own checks against the config they land in.
func LoadOverlay(path string) (*Overlay, error) {
	doc, _, err := yamlx.ParseFile(path)
	if err != nil {
		return nil, err
	}
	var errs errList
	// A blank key (null, empty, or a map of blanks) is not overridden, exactly
	// like an omitted key: the segment keeps its own value (a blank is a
	// value, the project rules). The blanks are kept, in order, for the information
	// line (Blank, BlankText); the file's hash still tells them from values.
	var blank []string
	for _, root := range []string{"replace", "cash"} {
		node := doc.Get(root)
		switch {
		case node == nil:
		case node.Kind != yamlx.MapNode:
			if blankNode(node) {
				blank = append(blank, root)
			}
		default:
			for i, key := range node.Keys {
				if blankNode(node.Values[i]) {
					blank = append(blank, root+"."+key)
				}
			}
		}
	}
	if v := doc.Get(yamlx.FormatVersionKey); v != nil && v.Kind == yamlx.ScalarNode && strings.TrimSpace(v.Raw+v.Str) != "1" {
		errs.addf("%s %s: an asset overlay is at format version %d", yamlx.FormatVersionKey, strings.TrimSpace(v.Raw+v.Str), OverlayFormatVersion)
	}
	rep := doc.Get("replace")
	for _, k := range slices.Sorted(maps.Keys(overlayFixed)) {
		if rep.Get(k) != nil {
			errs.addf("replace.%s cannot be overridden by an asset overlay: %s", k, overlayFixed[k])
		}
		if k != "cash" && doc.Get(k) != nil {
			errs.addf("%s cannot be overridden by an asset overlay: %s", k, overlayFixed[k])
		}
	}
	if rep != nil {
		for _, k := range rep.Keys {
			if _, fixed := overlayFixed[k]; !fixed && !slices.Contains(OverlayReplaceable, k) {
				errs.addf("replace.%s is not a key an asset overlay replaces (it may name %s)", k, strings.Join(OverlayReplaceable, ", "))
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var f overlayFile
	yf, err := yamlx.Load(path, &f)
	if err != nil {
		return nil, err
	}
	f.dropBlank(blank)
	o := &Overlay{File: path, Files: []string{path}, cash: f.Cash, Blank: blank}
	if f.AssetOverlay == nil || strings.TrimSpace(*f.AssetOverlay) == "" {
		errs = append(errs, yamlx.Missing("asset_overlay", "the overlay's name, e.g. sba_prescribed"))
	} else {
		o.Name = strings.TrimSpace(*f.AssetOverlay)
	}
	if f.Label != nil {
		o.Label = strings.TrimSpace(*f.Label)
	}
	if f.Replace != nil {
		o.replace = *f.Replace
		o.templates = rep.Get("templates") != nil && !slices.Contains(blank, "replace.templates")
	}
	for _, name := range f.Forbid {
		v, err := yamlx.Choice("forbid", name, ForbidChecks...)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if slices.Contains(o.Forbid, v) {
			errs.addf("forbid lists %s twice", v)
		}
		o.Forbid = append(o.Forbid, v)
	}
	o.reinvestAs = loadReinvestMix(f.ReinvestAs, &errs)
	if doc.Get("replace") == nil && doc.Get("cash") == nil && doc.Get("forbid") == nil && doc.Get("reinvest_as") == nil {
		errs.addf("the overlay replaces nothing and forbids nothing: give replace:, cash: or forbid:")
	}
	sums := []string{yf.SHA256}
	abs := func(key string, p *string) *string {
		if p == nil || strings.TrimSpace(*p) == "" {
			return p
		}
		a, err := filepath.Abs(yamlx.Rel(path, strings.TrimSpace(*p)))
		if err != nil {
			errs.addf("replace.%s: %w", key, err)
			return p
		}
		body, err := yamlx.ReadFile(a)
		if err != nil {
			errs.addf("replace.%s: %w", key, err)
			return &a
		}
		sum := sha256.Sum256(body)
		sums = append(sums, hex.EncodeToString(sum[:]))
		o.Tables = append(o.Tables, a)
		return &a
	}
	if sp := o.replace.Spreads; sp != nil {
		cp := *sp
		cp.Table, cp.LongTermTable = abs("spreads", cp.Table), abs("spreads", cp.LongTermTable)
		cp.PBRRatingTable, cp.RatingColumns = abs("spreads", cp.PBRRatingTable), abs("spreads", cp.RatingColumns)
		o.replace.Spreads = &cp
	}
	if d := o.replace.Defaults; d != nil {
		// The default cost tables (nominal_by_year, vm20), read and hashed
		// as the spread tables are; under the other methods they are not read.
		if m, err := yamlx.Choice("defaults.method", strOr(d.Method), DefaultNominalByYear, DefaultVM20); err == nil {
			cp := *d
			if m == DefaultNominalByYear {
				cp.ExpectedLossTable, cp.DowngradeTable = abs("defaults", cp.ExpectedLossTable), abs("defaults", cp.DowngradeTable)
			} else {
				cp.PBRRatingTable, cp.BaselineTable = abs("defaults", cp.PBRRatingTable), abs("defaults", cp.BaselineTable)
				cp.CurrentSpreadTable, cp.LongTermSpreadTable = abs("defaults", cp.CurrentSpreadTable), abs("defaults", cp.LongTermSpreadTable)
			}
			cp.RatingColumns = abs("defaults", cp.RatingColumns)
			o.replace.Defaults = &cp
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if o.replace.Defaults != nil {
		o.DefaultsFrom = path
	}
	o.sha256 = yf.SHA256
	if len(sums) > 1 {
		sum := sha256.Sum256([]byte(strings.Join(sums, "")))
		o.sha256 = hex.EncodeToString(sum[:])
	}
	return o, nil
}

// blankNode reports whether a key's value is blank: null, an empty scalar, or
// a map whose every value is blank. An explicit empty list or map is a value.
func blankNode(n *yamlx.Node) bool {
	switch {
	case n == nil:
		return false
	case n.Kind == yamlx.NullNode:
		return true
	case n.Kind == yamlx.ScalarNode:
		return strings.TrimSpace(n.Raw+n.Str) == ""
	case n.Kind == yamlx.MapNode && len(n.Keys) > 0:
		for _, v := range n.Values {
			if !blankNode(v) {
				return false
			}
		}
		return true
	}
	return false
}

// dropBlank removes the blank keys from the decoded file, so that each is
// not overridden, as if omitted.
func (f *overlayFile) dropBlank(blank []string) {
	for _, path := range blank {
		switch path {
		case "replace":
			f.Replace = nil
		case "cash":
			f.Cash = nil
		}
		if r := f.Replace; r != nil {
			switch path {
			case "replace.defaults":
				r.Defaults = nil
			case "replace.spreads":
				r.Spreads = nil
			case "replace.templates":
				r.Templates = nil
			case "replace.strategy":
				r.Strategy = nil
			case "replace.investment_expense":
				r.InvestmentExpense = nil
			case "replace.transaction_costs_bps":
				r.TransactionCosts = nil
			case "replace.realized_gains":
				r.RealizedGains = nil
			}
		}
		if c := f.Cash; c != nil {
			switch path {
			case "cash.rate":
				c.Rate = nil
			case "cash.borrowing_rate":
				c.BorrowingRate = nil
			case "cash.minimum":
				c.Minimum = nil
			case "cash.minimum_pct":
				c.MinimumPct = nil
			case "cash.maximum_pct":
				c.MaximumPct = nil
			case "cash.borrowing_limit_pct":
				c.BorrowingLimitPct = nil
			}
		}
	}
}

// blankLabels are the plain words for an overlay's keys, for BlankText.
var blankLabels = map[string]string{
	"replace":                       "asset assumptions",
	"replace.defaults":              "default costs",
	"replace.spreads":               "reinvestment spreads",
	"replace.templates":             "reinvestment assets",
	"replace.strategy":              "reinvestment strategy",
	"replace.investment_expense":    "investment expense",
	"replace.transaction_costs_bps": "transaction costs",
	"replace.realized_gains":        "realized gains treatment",
	"cash":                          "cash rules",
	"cash.rate":                     "cash interest rate",
	"cash.borrowing_rate":           "borrowing rate",
	"cash.minimum":                  "minimum cash",
	"cash.minimum_pct":              "minimum cash share",
	"cash.maximum_pct":              "maximum cash share",
	"cash.borrowing_limit_pct":      "borrowing limit",
}

// BlankText says in plain words which of the overlay's keys were left blank
// and so kept the segment's own values ("default costs and reinvestment
// spreads"), "" when none was.
func (o *Overlay) BlankText() string {
	var words []string
	for _, path := range o.Blank {
		w := blankLabels[path]
		if w == "" {
			w = path
		}
		if !slices.Contains(words, w) {
			words = append(words, w)
		}
	}
	switch len(words) {
	case 0:
		return ""
	case 1:
		return words[0]
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// configSource is what a config's strategy was built from (applyStrategy),
// kept so that an overlay can rebuild it with some parts replaced.
type configSource struct {
	parts strategyParts // as read, before a universe merges into them
	path  string        // the file the parts' paths are relative to
	// A pool's strategy file's bought_assets and the portfolio whose costs
	// what it buys takes (loadStrategy).
	bought *boughtFile
	port   *PortfolioAssumptions
	cls    *ClassAssumptions // the per-holding assumptions whose costs it takes
}

// clone copies the parts mergeUniverse writes into, so that the parts can
// be built again.
func (p *strategyParts) clone() strategyParts {
	cp := *p
	cp.templates = slices.Clone(p.templates)
	if p.strategy != nil {
		s := *p.strategy
		s.Weights = maps.Clone(s.Weights)
		s.Buckets = slices.Clone(s.Buckets)
		cp.strategy = &s
	}
	return cp
}

// overSpreads is base with each spread key over gives in its place: a
// spread override changes only what it names and inherits the rest from the
// overlay before it, or from the segment's own spreads (owner, 2026-12-02).
// A path inherited from the segment stays relative to the segment's
// strategy file; the overlay's own are already absolute (LoadOverlay).
func overSpreads(base, over *spreadsFile) *spreadsFile {
	m := spreadsFile{}
	if base != nil {
		m = *base
	}
	for _, kv := range []struct{ dst, src **string }{
		{&m.Method, &over.Method}, {&m.Table, &over.Table}, {&m.LongTermTable, &over.LongTermTable},
		{&m.PBRRatingTable, &over.PBRRatingTable}, {&m.RatingColumns, &over.RatingColumns},
	} {
		if *kv.src != nil {
			*kv.dst = *kv.src
		}
	}
	if over.GradeMonths != nil {
		m.GradeMonths = over.GradeMonths
	}
	return &m
}

// Apply returns a copy of c with the overlay applied: each replaced key
// replaces c's whole, each cash key the one it names, and the result is
// checked as the asset loader checks a whole file (the strategy against
// the templates and cash, the defaults against the rating scheme), then
// against forbid:. c is not changed. A holding's own default_rate, being
// the holding's, is kept.
func (o *Overlay) Apply(c *Config) (*Config, error) {
	cp := *c
	cp.Warnings = slices.Clone(c.Warnings)
	var errs errList
	r := &o.replace
	if r.InvestmentExpense != nil {
		errs = append(errs, cp.applyExpense(r.InvestmentExpense)...)
	}
	if r.Defaults != nil {
		cp.DefaultRate, cp.DefaultsByRating, cp.DefaultScalars, cp.DefaultMethod, cp.DefaultCosts = 0, nil, nil, "", nil
		errs = append(errs, cp.applyDefaults(o.defaults(), func(p string) string { return yamlx.Rel(o.File, p) })...)
	}

	src := c.source
	if src == nil { // a pool with no strategy file: hold to maturity
		src = &configSource{parts: strategyParts{strategy: &strategyFile{old: StrategyNone}}}
	}
	parts := src.parts.clone()
	if r.Spreads != nil {
		parts.spreads = overSpreads(parts.spreads, r.Spreads)
	}
	if o.templates {
		parts.templates, parts.universe = slices.Clone(r.Templates), nil
	}
	if r.Strategy != nil {
		s := *r.Strategy
		s.Weights, s.Buckets = maps.Clone(s.Weights), slices.Clone(s.Buckets)
		parts.strategy = &s
	}
	if r.TransactionCosts != nil {
		parts.transactionCosts = r.TransactionCosts
	}
	if r.RealizedGains != nil {
		parts.realizedGains = r.RealizedGains
	}
	var alt altOutcome
	if o.alternative != nil {
		alt = o.alternative.apply(&parts, cp.alternativeRating(parts.spreads))
	}
	if oc := o.cash; oc != nil {
		var cf cashFile
		if parts.cash != nil {
			cf = *parts.cash
		}
		set := func(dst **float64, v *float64) {
			if v != nil {
				*dst = v
			}
		}
		if oc.Rate != nil {
			cf.Rate = oc.Rate
		}
		if oc.BorrowingRate != nil {
			cf.BorrowingRate = oc.BorrowingRate
		}
		set(&cf.Minimum, oc.Minimum)
		set(&cf.MinimumPct, oc.MinimumPct)
		set(&cf.MaximumPct, oc.MaximumPct)
		set(&cf.BorrowingLimitPct, oc.BorrowingLimitPct)
		parts.cash = &cf
	}
	cp.Spreads, cp.Templates, cp.Cash, cp.TransactionCostsBps, cp.Strategy = nil, nil, Cash{}, 0, StrategySpec{}
	errs = append(errs, cp.applyStrategy(&parts, func(p string) string { return yamlx.Rel(src.path, p) })...)
	cp.source.path, cp.source.bought, cp.source.port, cp.source.cls = src.path, src.bought, src.port, src.cls
	if len(errs) == 0 && cp.Strategy.Kind != StrategyNone {
		errs = append(errs, cp.applyBought(src.bought, parts.universe, src.port, src.cls)...)
	}
	if len(errs) == 0 {
		cp.overlayAssumed(r.InvestmentExpense != nil, r.Defaults != nil)
		if r.Defaults != nil {
			errs = append(errs, cp.checkDefaultCosts()...)
		} else {
			errs = append(errs, cp.setPBR(false)...) // the templates are rebuilt; the holdings keep theirs
		}
		errs = append(errs, cp.checkForbid(o.Forbid)...)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("asset overlay %s: %w", o.File, err)
	}
	cp.setLabels()
	if o.alternative != nil {
		cp.alternativeNote = o.alternative.note(alt)
	}
	return &cp, nil
}

// overlayAssumed puts a replaced investment expense and defaults into the
// holdings and templates that carry their own (a pool's holding rules, a
// strategy's bought_assets), so the overlay's values apply to them too.
func (c *Config) overlayAssumed(expense, defaults bool) {
	if !expense && !defaults {
		return
	}
	over := func(x *holdingAssumptions, rating string) *holdingAssumptions {
		if x == nil {
			return nil
		}
		y := *x
		if expense {
			y.expense, y.expenseAt = c.InvestmentExpense, nil
		}
		if defaults {
			y.defaultRate, y.scalars, y.rateAt, y.costs = c.DefaultRate, c.DefaultScalars, nil, c.DefaultCosts
			if q, ok := c.DefaultsByRating[rating]; ok && rating != "" {
				y.defaultRate = q
			}
		}
		return &y
	}
	bonds := slices.Clone(c.Bonds)
	for i := range bonds {
		bonds[i].assumed = over(bonds[i].assumed, bonds[i].Rating)
	}
	c.Bonds = bonds
	for i := range c.Templates {
		c.Templates[i].assumed = over(c.Templates[i].assumed, c.Templates[i].Rating)
	}
}

// checkForbid refuses c for each forbid: check it fails; external_sales is
// checked at each sale instead (c is marked for it).
func (c *Config) checkForbid(forbid []string) errList {
	var errs errList
	for _, f := range forbid {
		switch f {
		case ForbidBorrowing:
			c.forbidBorrowing = true
			if c.Strategy.Kind != StrategyNone && c.Strategy.Shortfall == ShortfallBorrow && !(c.Cash.HasBorrowingLimit && c.Cash.BorrowingLimitPct == 0) {
				limit := "no cash.borrowing_limit_pct"
				if c.Cash.HasBorrowingLimit {
					limit = fmt.Sprintf("cash.borrowing_limit_pct %v", c.Cash.BorrowingLimitPct)
				}
				errs.addf("forbid: borrowing, and the strategy (with the overlay) borrows: shortfall: borrow with %s. Replace the strategy with a sale rule, or set cash.borrowing_limit_pct: 0 in the overlay", limit)
			}
		case ForbidExternalSales:
			// A sale of an external, vendor-projected asset only (VB01_12d,
			// Q34): the strategy may sell bonds. The built-in strategies
			// sell only what State.Sellable allows, never an external (nor
			// a holding in sale_priority's never tier); a
			// sale of one (a Go strategy) is refused when it is made, with
			// this check's name (executor.sell).
			c.forbidExternalSales = true
		case ForbidNotEligiblePurchases:
			// Not a refusal: the executor skips such a purchase (executor.buy),
			// leaving its amount in cash, and the solve says so once.
			c.forbidNotEligible = true
			var names []string
			for _, t := range c.Templates {
				if t.SBACategory == SBANotEligible {
					names = append(names, t.Name)
				}
			}
			if len(names) > 0 {
				c.Warnings = append(c.Warnings, fmt.Sprintf("reinvestment is held in cash where the strategy buys assets marked not eligible (%s)", strings.Join(names, ", ")))
			}
		}
	}
	return errs
}

// strOr is *p, "" for nil.
func strOr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
