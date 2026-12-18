package assets

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Template is a new-money bond a strategy can buy at the end of any month:
// a bullet bond of TermMonths, bought at par, with its coupon set at
// purchase to the scenario curve at its term (fixed) or index (floater)
// plus its spread.
type Template struct {
	Name        string
	TermYears   float64
	TermMonths  int
	Frequency   int
	Rating      string
	Spread      *float64 // overrides the spread table when set
	Floating    bool
	SBACategory SBACategory // explicit purchase eligibility; blank remains unspecified
	Index       string      // floater: index tenor, such as 3m
	IndexMonths int
	AssetClass  string // the asset_class label of what it buys, or ""
	// Attrs are a purchase universe row's declared attributes (universe.go),
	// by name; nil for an inline template.
	Attrs map[string]string

	// assumed is what a bond bought from it is charged and defaults at:
	// the strategy's bought_assets (strategyfile.go); nil: the Config's.
	assumed *holdingAssumptions
	// pbr is the PBR credit rating of what it buys, under VM-20 default
	// costs or spreads (pbrrating.go); 0 for none.
	pbr uint8

	val time.Time // the valuation date, for the maturity date
}

type templateFile struct {
	Name      *string  `yaml:"name"`
	TermYears *float64 `yaml:"term_years" blank:"0" blankclass:"feature"`
	Frequency *int     `yaml:"frequency" blank:"0" blankclass:"feature"`
	Rating    *string  `yaml:"rating"`
	Spread    *float64 `yaml:"spread" blank:"0" blankclass:"additive"`
	Floating  *struct {
		Index *string `yaml:"index"`
	} `yaml:"floating"`
	SBACategory *string `yaml:"sba_category"` // optional explicit user classification
	AssetClass  *string `yaml:"asset_class"`  // optional: a label (AssetClasses)

	attrs map[string]string // a purchase universe row's attributes (universe.go)
}

func (f templateFile) build(i int, scheme string, spreads *SpreadTable, floatersOK bool, val time.Time) (Template, error) {
	t := Template{val: val, Attrs: f.attrs}
	var errs errList
	if f.Name == nil || strings.TrimSpace(*f.Name) == "" || strings.TrimSpace(*f.Name) == "cash" {
		errs.addf("name is missing (and cannot be cash)")
	} else {
		t.Name = strings.TrimSpace(*f.Name)
	}
	if f.TermYears == nil || *f.TermYears <= 0 || *f.TermYears > 100 {
		errs.addf("term_years must be more than 0 and at most 100")
	} else {
		t.TermYears = *f.TermYears
		m := t.TermYears * 12
		if t.TermMonths = int(math.Round(m)); math.Abs(m-float64(t.TermMonths)) > 1e-9 || t.TermMonths < 1 {
			errs.addf("term_years %v is not a whole number of months", t.TermYears)
		}
	}
	if f.Frequency == nil || (*f.Frequency != 1 && *f.Frequency != 2 && *f.Frequency != 4 && *f.Frequency != 12) {
		errs.addf("frequency must be 1, 2, 4 or 12")
	} else {
		t.Frequency = *f.Frequency
		if t.TermMonths > 0 && t.TermMonths%(12/t.Frequency) != 0 {
			errs.addf("term_years %v is not a whole number of coupon periods", t.TermYears)
		}
	}
	if f.Rating == nil {
		errs.addf("rating is missing")
	} else if n, ok := pbrOfKey(*f.Rating); ok {
		// A PBR credit rating (PBR1 to PBR21), whatever the scheme: what it
		// buys carries it for VM-20's default costs and spreads.
		t.Rating, t.pbr = pbrKey(n), uint8(n)
	} else if t.Rating = strings.TrimSpace(*f.Rating); scheme == "" {
		errs.addf("rating %s needs ratings.scheme", t.Rating)
	} else if r, err := checkRating(scheme, t.Rating); err != nil {
		errs = append(errs, err)
	} else {
		t.Rating = r
	}
	if f.Spread != nil {
		if math.Abs(*f.Spread) > 0.2 {
			errs.addf("spread = %v looks wrong (use a decimal, e.g. 0.0150 for 150 bps)", *f.Spread)
		}
		s := *f.Spread
		t.Spread = &s
	} else if spreads == nil {
		errs.addf("give a spread, or spreads.table")
	} else if _, ok := spreads.At(t.Rating, t.TermYears); !ok && t.Rating != "" {
		errs.addf("spreads.table has no row for rating %s, so give the template a spread", t.Rating)
	} else if _, ok := spreads.AtMonth(t.Rating, t.TermYears, spreads.GradeMonths); !ok && t.Rating != "" {
		errs.addf("spreads.long_term_table has no row for rating %s, so give the template a spread", t.Rating)
	}
	if f.Floating != nil {
		t.Floating = true
		if f.Floating.Index == nil {
			errs.addf("floating.index is missing")
		} else if tn, err := scenarios.ParseTenor(strings.TrimSpace(*f.Floating.Index)); err != nil {
			errs.addf("floating.index: %w", err)
		} else {
			t.Index, t.IndexMonths = tn.Label, tn.Months
		}
		if !floatersOK {
			errs.addf("a floater needs the interest rate scenarios: give %s", projectionInterestKey)
		}
	}
	if f.SBACategory != nil {
		var valid bool
		t.SBACategory, valid = parseSBACategory(*f.SBACategory)
		if !valid {
			errs = append(errs, yamlx.ChoiceError("sba_category", *f.SBACategory, sbaCategoryField.Choices...))
		}
	}
	if f.AssetClass != nil {
		class, err := checkClass(*f.AssetClass)
		if err != nil {
			errs = append(errs, err)
		}
		t.AssetClass = class
	}
	if err := errors.Join(errs...); err != nil {
		name := t.Name
		if name == "" {
			name = fmt.Sprintf("%d", i+1)
		}
		return t, fmt.Errorf("template %s: %w", name, err)
	}
	return t, nil
}

// spreadAt is the template's spread at years to maturity at the end of
// projection month: its own spread (whatever the years and month), else the
// spread table's for its rating and the years, graded to the long-term
// table by month when there is one (SpreadTable.AtMonth).
func (t *Template) spreadAt(spreads *SpreadTable, years float64, month int) float64 {
	if t.Spread != nil {
		return *t.Spread
	}
	s, _ := spreads.AtMonth(t.Rating, years, month)
	return s
}

// spread is the template's spread bought at the end of month, for its full term.
func (t *Template) spread(spreads *SpreadTable, month int) float64 {
	return t.spreadAt(spreads, t.TermYears, month)
}

// Bond is the template bought at the end of projection month, at par on its
// purchase spread s (spread): coupons every 12/frequency months from the
// purchase, maturity TermMonths after it, and the coupon rate the par yield
// on the curve at the month plus s,
//
//	coupon = frequency × (1 − D_n) / Σ D_k,   D_k = (1 + r(month, m_k) + s)^(−m_k/12)
//
// for the coupon dates m_k months after the purchase (D_n at maturity), so
// that the bond's contractual cash flows discounted at the curve + s are
// worth exactly par: its market spread at purchase is s.
//
// A floater pays the index plus a margin m: its first coupon the index rate
// (the curve at its index tenor) at the month + m, later periods reset to
// the index then + m. The margin prices it at par on s with the periods
// after the first valued at the curve's forward index rates f_k
// (Bond.valuedRate; f_1 the index today):
//
//	Σ (f_k + m) / frequency × D_k + D_n = 1
//	m = (frequency × (1 − D_n) − Σ f_k D_k) / Σ D_k
//
// (the price is linear in m). On a curve flat at the index this is the
// fixed bond's par yield less the index. After purchase, the bond's market
// spread follows the template (Bond.marketSpread). Par is the caller's; the
// purchase sets book and market value to par and the book yield at the month.
func (t *Template) Bond(month int, cv Curve, spreads *SpreadTable) Bond {
	s := t.spread(spreads, month)
	b := Bond{ID: fmt.Sprintf("%s@%d", t.Name, month), Template: t.Name, SBACategory: t.SBACategory, Rating: t.Rating, AssetClass: t.AssetClass, StatementSchedule: ScheduleBonds, Floating: t.Floating,
		Frequency: t.Frequency, Maturity: addMonths(t.val, month+t.TermMonths), purchased: month, tmpl: t, spreads: spreads,
		Portfolio: PortfolioReinvestment, assumed: t.assumed, pbr: t.pbr}
	for m := month + b.step(); m <= month+t.TermMonths; m += b.step() {
		b.couponMonths = append(b.couponMonths, m)
	}
	sum, dn := 0.0, 0.0
	for _, m := range b.couponMonths {
		dn = discount(1+cv.Rate(month, m-month)+s, m-month)
		sum += dn
	}
	b.CouponRate = float64(t.Frequency) * (1 - dn) / sum
	if t.Floating {
		b.Index, b.IndexMonths = t.Index, t.IndexMonths
		fd := 0.0
		for _, m := range b.couponMonths {
			fd += forward(cv, month, m-b.step()-month, t.IndexMonths) * discount(1+cv.Rate(month, m-month)+s, m-month)
		}
		b.Spread = (float64(t.Frequency)*(1-dn) - fd) / sum
		b.CouponRate = cv.Rate(month, t.IndexMonths) + b.Spread
	}
	return b
}
