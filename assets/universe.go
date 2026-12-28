package assets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The purchase universe: the bonds a strategy can buy, one row each, read
// through a layout (record purchase_universe) from the file a strategy
// file's universe: names, in place of inline templates:. A row is a
// template (templates.go): its name (what weights and buckets refer to),
// term, coupon type, frequency, rating, spread (optional with a spread
// table), index (floaters) and asset class, and optionally its fixed
// allocation weight and its target-mix bucket. Declared attributes are
// kept, so the strategy's bought_assets rules can match what is bought.

// RecordPurchaseUniverse is the purchase universe's record.
const RecordPurchaseUniverse = "purchase_universe"

// BuiltinPurchaseUniverse is the reserved name of the built-in layout of a
// purchase universe CSV whose header names the catalog's fields.
const BuiltinPurchaseUniverse = "builtin:purchase_universe"

var purchaseUniverseCatalog = &layout.Catalog{
	Record:         RecordPurchaseUniverse,
	Name:           "purchase universe field",
	Records:        "purchase universe",
	CheckAttribute: assumptions.CheckHoldingAttributeName,
	Fields: []layout.Field{
		{Name: "name", Label: "Name", Kind: layout.Text, Required: true,
			Help:    "The row's name, unique in the universe: what the strategy's weights and buckets refer to, and the template of each bond bought from it. Not cash.",
			Aliases: []string{"NAME", "TEMPLATE", "ID", "SECURITY"}},
		{Name: "term_years", Label: "Term", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"}, Required: true,
			Help:    "Term of a bond bought, in years: a whole number of months, and of coupon periods.",
			Aliases: []string{"TERM", "TERMYEARS", "TENOR", "YEARS"}},
		{Name: "coupon_type", Label: "Coupon type", Kind: layout.Text, Choices: []string{"fixed", "float"}, Default: "fixed",
			Help:    "fixed: the par-yield coupon at purchase; float: the index plus a margin set at purchase. Blank: fixed.",
			Aliases: []string{"COUPONTYPE", "RATETYPE", "FIXEDFLOAT"}},
		{Name: "frequency", Label: "Coupons a year", Kind: layout.Integer, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"}, Required: true,
			Help:    "Coupons a year: 1, 2, 4 or 12.",
			Aliases: []string{"FREQ", "FREQUENCY", "CPNFREQ"}},
		{Name: "rating", Label: "Rating", Kind: layout.Text, Required: true,
			Help:    "Credit rating in the pool's ratings.scheme: the spread table's row and what bought_assets rules match.",
			Aliases: []string{"RATING", "RTG"}},
		{Name: "spread", Label: "Spread", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "feature"},
			Help:    "Spread over the curve at purchase, a decimal (0.015 for 150 bps). Blank: the strategy's spreads.table by rating and years to maturity.",
			Aliases: []string{"SPREAD"}},
		{Name: "index", Label: "Index tenor", Kind: layout.Text,
			Help:    "Floaters only: the index tenor in the interest rate scenarios, such as 3m. Blank on a fixed row.",
			Aliases: []string{"INDEX", "INDEXTENOR"}},
		{Name: "asset_class", Label: "Sector", Kind: layout.Text, Choices: AssetClasses,
			Help:    "Sector label of what is bought (treasury, agency, municipal, corporate, private, mbs, mortgage, cmbs, clo, abs, private_credit, other). Blank: other.",
			Aliases: []string{"SECTOR", "CLASS", "ASSETCLASS"}},
		sbaCategoryField,
		{Name: "weight", Label: "Share", Kind: layout.Number, Blank: yamlx.BlankDefault{Value: "0", Class: "split"},
			Help:    "invest_new_money (and target_mix bucket) weight: a share of investable cash, the weights and cash summing to 1. Blank: none here (the strategy file's weights may give it, not both).",
			Aliases: []string{"WEIGHT", "ALLOCATION", "SHARE"}},
		{Name: "bucket", Label: "Bucket", Kind: layout.Text,
			Help:    "target_mix only: the bucket whose new money buys this row (a bucket of the strategy file's buckets). Blank: none.",
			Aliases: []string{"BUCKET"}},
	},
}

// PurchaseUniverseCatalog is the fields a purchase universe layout can
// map.
func PurchaseUniverseCatalog() *layout.Catalog { return purchaseUniverseCatalog }

// universe is a purchase universe as read: its rows as templates, with
// their weights and buckets.
type universe struct {
	templates []templateFile
	weights   map[string]float64  // by row name, the rows that give one
	buckets   map[string][]string // bucket name -> its rows' names, in row order
	file      string
	sha256    string
	layout    string   // the layout file, or BuiltinPurchaseUniverse
	tables    []string // files read by the layout's derived fields
	attrs     []string
	stats     layout.ReadStats
	unread    []string // header columns the built-in layout does not read
	absent    []layout.AbsentColumn
}

// readUniverse reads the purchase universe file at path through the layout
// at layoutPath (BuiltinPurchaseUniverse for the built-in one). reject, when
// set, takes each bad row (reject_rows); nil fails on bad rows. warn takes
// the load's notes: a column the built-in layout does not read.
func readUniverse(path, layoutPath string, reject func(layout.Rejection), warn func(string)) (*universe, error) {
	body, err := yamlx.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("universe: %w", err)
	}
	var l *layout.Layout
	var unread []string
	if layoutPath == BuiltinPurchaseUniverse {
		raw, err := layoutFiles.ReadFile("layouts/purchase_universe.yaml")
		if err == nil {
			l, err = ParseLayout(raw, "built-in layout purchase_universe.yaml")
		}
		if err != nil {
			return nil, err
		}
		// The columns the file has: the built-in maps every field by its
		// name, and a file may leave the optional ones out. A column it does
		// not map is kept (a universe may carry extra columns) but noted, so
		// a misspelled optional column is not silently unread.
		have, unknown, err := readHeader(body, func(h string) bool { return purchaseUniverseCatalog.Field(h) >= 0 })
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		unread = unknown
		for _, h := range unknown {
			warn(fmt.Sprintf("%s: column %q is not a purchase universe field, so it is not read (the fields are %s)", path, h, strings.Join(purchaseUniverseCatalog.FieldNames(), ", ")))
		}
		l = l.Without(absent(l, have)...)
	} else if l, err = LoadLayout(layoutPath); err != nil {
		return nil, err
	}
	if l.Catalog() != purchaseUniverseCatalog {
		return nil, fmt.Errorf("layout %q (%s) is a %s layout, not a %s one", l.Name, l.SourceFile, l.Catalog().RecordName(), RecordPurchaseUniverse)
	}
	sum := sha256.Sum256(body)
	u := &universe{weights: map[string]float64{}, buckets: map[string][]string{}, file: path, sha256: hex.EncodeToString(sum[:]),
		layout: layoutPath, tables: DerivedFiles(l), attrs: l.Attributes(), unread: unread}
	cat := purchaseUniverseCatalog
	rd, err := NewRecordReader(bytes.NewReader(body), l)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	u.absent = rd.Absent()
	rd.SetKey(cat.Field("name"))
	st, err := readRows(rd, func(row *layout.Row) error {
		get := func(name string) string { return row.Fields[cat.Field(name)] }
		tf, weight, bucket, err := parseUniverseRow(get)
		if err != nil {
			return err
		}
		if err := rd.Unique(); err != nil {
			return err
		}
		tf.attrs = row.Attributes()
		u.templates = append(u.templates, tf)
		if weight != nil {
			u.weights[*tf.Name] = *weight
		}
		if bucket != "" {
			u.buckets[bucket] = append(u.buckets[bucket], *tf.Name)
		}
		return nil
	}, reject)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	u.stats = st
	// Unlike holdings and cash flows (noRows), a universe that kept no row
	// is an error even when reject took every row: a strategy needs
	// something to buy.
	if len(u.templates) == 0 {
		return nil, fmt.Errorf("%s: no rows", path)
	}
	return u, nil
}

// parseUniverseRow reads a universe row as a template, its weight (nil for
// none) and its bucket ("" for none). The template's own checks (term,
// frequency, rating, spread) are its build's.
func parseUniverseRow(get func(string) string) (templateFile, *float64, string, error) {
	var tf templateFile
	var errs []error
	num := func(k string) *float64 {
		s := get(k)
		if s == "" {
			return nil
		}
		x, err := yamlx.ParseFinite(s)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s %q is not a %s", k, s, yamlx.Number(err)))
			return nil
		}
		return &x
	}
	name := get("name")
	tf.Name = &name
	tf.TermYears = num("term_years")
	if s := get("frequency"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			tf.Frequency = &n
		}
	}
	rating := get("rating")
	tf.Rating = &rating
	tf.Spread = num("spread")
	index := get("index")
	couponType := "fixed"
	if s := get("coupon_type"); s != "" {
		t, err := yamlx.Choice("coupon_type", s, "fixed", "float")
		if err != nil {
			errs = append(errs, err)
		}
		couponType = t
	}
	switch couponType {
	case "float":
		if index == "" {
			errs = append(errs, errors.New("a float row needs its index tenor (index), such as 3m"))
		}
		tf.Floating = &struct {
			Index *string `yaml:"index"`
		}{Index: &index}
	case "fixed":
		if index != "" {
			errs = append(errs, errors.New("index is for float rows: leave it blank on a fixed one"))
		}
	}
	if c := get("asset_class"); c != "" {
		tf.AssetClass = &c
	}
	if category := get("sba_category"); category != "" {
		tf.SBACategory = &category
	}
	weight := num("weight")
	if weight != nil && (*weight < 0 || *weight > 1 || math.IsNaN(*weight)) {
		errs = append(errs, fmt.Errorf("weight = %v must be from 0 to 1 (a share of investable cash)", *weight))
	}
	if err := errors.Join(errs...); err != nil {
		return tf, nil, "", fmt.Errorf("row %s: %w", name, err)
	}
	return tf, weight, get("bucket"), nil
}

// mergeUniverse puts a universe's rows into a strategy's parts: its rows
// as the templates, each row's weight into the strategy's weights (a row
// weighted both here and in the strategy file's weights is an error, and so
// are row weights with weights_by_projection_year), and each row's bucket
// into that bucket's templates (a bucket listing templates in the file and
// in the universe is an error).
func (p *strategyParts) mergeUniverse() []error {
	u := p.universe
	var errs errList
	if len(p.templates) > 0 {
		errs.addf("give universe or templates, not both")
	}
	p.templates = u.templates
	if p.strategy == nil {
		return errs
	}
	m := &p.strategy.strategyMapping
	if len(u.weights) > 0 {
		switch {
		case m.WeightsByYear != nil:
			errs.addf("%s gives weights by row, and the strategy weights_by_projection_year: give the weights in one place", u.file)
		default:
			if m.Weights == nil {
				m.Weights = map[string]float64{}
			}
			for _, tf := range u.templates {
				w, ok := u.weights[*tf.Name]
				if !ok {
					continue
				}
				if _, dup := m.Weights[*tf.Name]; dup {
					errs.addf("weights.%s is given in the strategy file and in %s's weight column: give it in one place", *tf.Name, u.file)
					continue
				}
				m.Weights[*tf.Name] = w
			}
		}
	}
	known := map[string]bool{}
	for i := range m.Buckets {
		b := &m.Buckets[i]
		if b.Name == nil {
			continue
		}
		name := strings.TrimSpace(*b.Name)
		known[name] = true
		rows := u.buckets[name]
		if len(rows) == 0 {
			continue
		}
		if len(b.Templates) > 0 {
			errs.addf("bucket %s lists its templates in the strategy file and in %s's bucket column: give them in one place", name, u.file)
			continue
		}
		b.Templates = rows
	}
	for _, name := range slices.Sorted(maps.Keys(u.buckets)) {
		if rows := u.buckets[name]; !known[name] {
			errs.addf("%s: rows %s name bucket %s, which the strategy's buckets do not have", u.file, strings.Join(rows, ", "), name)
		}
	}
	return errs
}

// UniverseRow is one row of a purchase universe as read: for showing it
// (the GUI's strategy page). Spread and Weight are nil where the file gives
// none.
type UniverseRow struct {
	Name       string
	TermYears  float64
	CouponType string // fixed or float
	Frequency  int
	Rating     string
	Spread     *float64
	AssetClass string
	Weight     *float64 // the row's weight column
	Bucket     string
}

// ReadUniverseRows reads a purchase universe file through its layout (a
// path, or BuiltinPurchaseUniverse) as a strategy reads it, in row order.
func ReadUniverseRows(path, layoutPath string) ([]UniverseRow, error) {
	u, err := readUniverse(path, layoutPath, nil, func(string) {})
	if err != nil {
		return nil, err
	}
	bucketOf := map[string]string{}
	for b, names := range u.buckets {
		for _, n := range names {
			bucketOf[n] = b
		}
	}
	out := make([]UniverseRow, 0, len(u.templates))
	for _, t := range u.templates {
		r := UniverseRow{CouponType: "fixed", Spread: t.Spread, Bucket: ""}
		if t.Name != nil {
			r.Name = *t.Name
		}
		if t.TermYears != nil {
			r.TermYears = *t.TermYears
		}
		if t.Frequency != nil {
			r.Frequency = *t.Frequency
		}
		if t.Rating != nil {
			r.Rating = *t.Rating
		}
		if t.AssetClass != nil {
			r.AssetClass = *t.AssetClass
		}
		if t.Floating != nil {
			r.CouponType = "float"
		}
		if w, ok := u.weights[r.Name]; ok {
			r.Weight = &w
		}
		r.Bucket = bucketOf[r.Name]
		out = append(out, r)
	}
	return out, nil
}
