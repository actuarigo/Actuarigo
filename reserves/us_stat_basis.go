// =============================================================================
// PRODUCT:            Every product a us_stat statutory method covers (see
//
//	us_stat.go, usStatMethods); the file lists bands per
//	product kind.
//
// VALUATION BASIS:    The valuation-basis file of the us_stat reserve
//
//	method: per product, issue-date bands, each with its
//	valuation mortality, valuation interest rate and (life
//	products) nonforfeiture interest rate.
//
// REGULATORY REGIME:  US statutory (NAIC), formulaic; not vetted
// CONFIG:             the product's statutory_basis (reserve_method: us_stat)
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// The file (strict YAML, format_version, extends allowed):
//
//	label: {valuation_basis: "...", regulatory_regime: "..."}
//	rate_tables:                  # optional: named rate tables
//	  ny_table_a: rates/ny_table_a.csv
//	products:
//	  whole_life:
//	    bands:
//	      - {name: A, issued_from: 1989-01-01, issued_to: 2008-12-31,
//	         mortality: ../tables/USA_Mortality/1980_cso_ultimate_alb.csv,
//	         valuation_rate: {fixed: 0.045}, nonforfeiture_rate: {fixed: 0.0575}}
//
// A band covers issue dates from issued_from to issued_to, both inclusive
// (the SNFL basis' lookup, valuation_bands.go); bands of one product may not
// overlap. Its mortality is a valuation table (must end with q = 1), read
// once per file. A rate is exactly one of {fixed: <decimal>} or {table:
// <rate_tables name>} or a formula (USL01_2a, through us_stat_rates.go):
//
//	valuation_rate:     {formula: life_svl, series: <rate_tables name>,
//	                     seed: {year: 1981, le10: 0.045, 10to20: 0.045, gt20: 0.045},
//	                     tie: half_down}            # tie optional, default half_down
//	nonforfeiture_rate: {formula: life_nf_125, floor: none | <decimal>,
//	                     tie: half_up}              # floor required; tie default half_up
//
// An fda band (us_stat_carvm.go) takes no valuation_rate: its rates are per
// benefit, surrender_rate and plan_a_rate (fixed, table, or {formula:
// annuity, series, plan, tie}), with annuity_rate_basis (issue_year, or
// change_in_fund: each deposit year's part of the fund on its year's rates,
// us_stat_carvm_cif.go) and the CARVM options.
//
//	valuation_rate:     {formula: vm20_npr, series: <rate_tables name>,
//	                     seed: {year: 2019, le10: 0.035, 10to20: 0.035, gt20: 0.035}}
//
// vm20_npr is VM-20 3.C.2.b's rate (a vm20_npr term band, us_stat_vm20_npr.go):
// the life_svl series, which is 3.C.2.a's calendar-year rate (ties down, no
// tie key), plus 1.5%, not above 125% of it, nearest 0.25% ties up
// (VM20NPRRate); its seed is the 3.C.2.a rates of the seed year.
//
// life_svl iterates the SVL dynamic rate (LifeValuationSeries) from the
// seed over a reference series with columns moodys_12m and moodys_36m (the
// averages ending June 30 of the year); life_nf_125 is 125% of the policy's
// valuation rate. A rate table is a CSV issue_year,duration_band,rate
// (lines starting with # are comments), duration_band one of le10, 10to20,
// gt20: the policy's guarantee duration band (a spia band's table may give
// le5 and 5to10 instead of le10 for a year: the annuity bands, read by
// atGuarantee); a rate_tables file whose
// header starts with year is a reference series. options: are the band's
// method options: the life products' are us_stat_life.go's (method and the
// age bases required); other products take none yet.
//
// Guarantee duration (life products: preneed, whole life, term, endowment):
// the whole years from issue to the end of cover (term: coverage years or
// to coverage_to_age), the maturity age (endowment, a maturity age), or the
// valuation table's end (its last age + 1 − issue age: whole life,
// preneed, endowment to the table's end), whichever is first. Bands: ≤ 10
// years, over 10 and ≤ 20, over 20.
//
// Simplifications to review:
//   - Conversion options are not counted in the guarantee duration (Ohio
//     R.C. 3903.724(C) counts them).
//   - The table's last age is the block's for the policy's sex, smoker and
//     class (TableKey), on the table's own age basis (before any conversion
//     to the policies' basis, us_stat_life.go).
//   - A guarantee duration that is not whole years is rounded up to whole
//     years (cover and ages are whole years in the in-force today).
//   - Rates are user inputs: published rates (NY DFS Table A, the SVL
//     dynamic rates) are never defaults. The prescribed-rate calculators are
//     USL01_1b's.
package reserves

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// USStatBasisPathKeys are the valuation-basis file's keys that are file
// paths (rewritten through extends).
var USStatBasisPathKeys = []string{"rate_tables.*", "products.*.bands[].mortality", "products.*.bands[].mortality.file",
	"products.*.bands[].options.mortality_improvement.scale", "products.*.bands[].valuation_rate.series", "products.*.bands[].valuation_rate.rates",
	"products.*.bands[].surrender_rate.series", "products.*.bands[].plan_a_rate.series"}

// durationBand is a guarantee-duration band.
type durationBand string

const (
	durLE10   durationBand = "le10"   // 10 years or less
	dur10To20 durationBand = "10to20" // over 10, up to 20
	durGT20   durationBand = "gt20"   // over 20
	// The annuity bands within le10 (USL01_4a): a spia band's rate table
	// may split 10 years or less into 5 or less and over 5 to 10, the
	// annuity guarantee-duration bands (AnnuityBandOf).
	durLE5   durationBand = "le5"   // 5 years or less
	dur5To10 durationBand = "5to10" // over 5, up to 10
)

// durationBandOf bands a guarantee duration in years.
func durationBandOf(years int) durationBand {
	switch {
	case years <= 10:
		return durLE10
	case years <= 20:
		return dur10To20
	}
	return durGT20
}

// usStatBasis is a loaded valuation-basis file.
type usStatBasis struct {
	label    projection.ReserveLabel
	products map[string][]usStatBand
	// sourceFiles is the file and the files it extends; rateFiles the
	// rate_tables files (run_inputs.csv).
	sourceFiles, rateFiles []string
	SourceFile             string
	SourceSHA256           string
}

// usStatBand is one issue-date band of a product.
type usStatBand struct {
	issueDates
	name          string
	table         *assumptions.SelectUltimateTable
	tableKey      string // the input naming the table (its band's mortality), for a keyed table's error
	tableFile     string
	valuation     usStatRate
	nonforfeiture usStatRate // unset (kind rateUnset) for a product without one
	// life is the band's method options (a life product's); nil otherwise.
	life *usStatLifeOptions
	// payout is a spia band's payout options (us_stat_payout.go); nil
	// otherwise.
	payout *payoutBand
	// carvm is an fda band's rates and options (us_stat_carvm.go); nil
	// otherwise.
	carvm *carvmBand
	ag35  *ag35Pricing
	// ag36IndexMarkets override the flat band market for named IUL indices.
	ag36IndexMarkets map[string]*indexOptionMarket
	ag36IndexNames   []string
	// A spia band's AG IX rates (us_stat_ag9.go): the deferred annuity rate
	// of a contract failing the immediate annuity test, and the IX-C level
	// Plan Type A rate; unset (kind rateUnset) when not given.
	deferred, ixc usStatRate
	// notes are the band's run-log notes (an age-basis conversion; term
	// under XXX).
	notes []string
}

// xxxDate is the issue date from which Regulation XXX (Model 830) applies
// to term by default (a band's model_830 option, us_stat_xxx.go).
var xxxDate = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// InputFiles are the files the basis read, by run_inputs.csv role: the
// file and the files it extends, its rate tables and its valuation tables.
func (b *usStatBasis) InputFiles() map[string][]string {
	var tables, series []string
	seen, seenSeries := map[string]bool{}, map[string]bool{}
	for _, product := range sortedNames(b.products) {
		for _, bd := range b.products[product] {
			if !seen[bd.tableFile] {
				seen[bd.tableFile] = true
				tables = append(tables, bd.tableFile)
			}
			// A spia band's improvement scale (us_stat_payout.go) and its
			// rates' series (spia_080, vmv).
			if bd.payout != nil && bd.payout.scaleFile != "" && !seen[bd.payout.scaleFile] {
				seen[bd.payout.scaleFile] = true
				tables = append(tables, bd.payout.scaleFile)
			}
			for _, r := range []usStatRate{bd.valuation, bd.nonforfeiture, bd.deferred, bd.ixc} {
				if r.series != nil && !seenSeries[r.series.Path] {
					seenSeries[r.series.Path] = true
					series = append(series, r.series.Path)
				}
			}
		}
	}
	return map[string][]string{"valuation_basis": b.sourceFiles, "rate_table": append(slices.Clone(b.rateFiles), series...), "table": tables}
}

// Notes are the run-log notes of the product's bands, each naming its band.
func (b *usStatBasis) Notes(product string) []string {
	var out []string
	for _, bd := range b.products[product] {
		for _, n := range bd.notes {
			out = append(out, fmt.Sprintf("band %s (%s): %s", bd.name, product, n))
		}
	}
	return out
}

// usStatRate is a band's rate: fixed, from a named rate table, or by a
// prescribed formula (us_stat_rates.go): a life band's life_svl and
// life_nf_125, a spia band's spia_080 and vmv (us_stat_payout.go).
type usStatRate struct {
	kind  rateKind
	rate  float64    // fixed
	table *rateTable // table
	svl   *svlRates  // formula: life_svl
	tie   TieRule    // formula: life_nf_125, spia_080
	floor *BP        // formula: life_nf_125; nil for floor: none
	// spia_080: the reference series and its 12-month average column;
	// vmv: the quarterly rates by bucket, used below jumbo.
	series *RateSeries
	column string
	jumbo  float64
	// annuity: the plan type and the reference series' 12- and 36-month
	// averages by year (tie above).
	plan       AnnuityPlan
	averages   map[int]RateAverages
	seriesName string
	// cashSettlement: the stream the rate values has cash settlement (a
	// Plan A rate on a market value adjusted surrender); every other Plan A
	// use has none, and plans B and C always have it.
	cashSettlement bool
}

type rateKind int

// formulaVM20NPR is the valuation_rate formula of VM-20 3.C.2.b.
const formulaVM20NPR = "vm20_npr"

const (
	rateUnset rateKind = iota
	rateFixed
	rateFromTable
	rateLifeSVL   // formula: life_svl
	rateVM20NPR   // formula: vm20_npr, VM-20 3.C.2.b on the life_svl series (3.C.2.a)
	rateLifeNF125 // formula: life_nf_125, 125% of the band's valuation rate
	rateSPIA080   // formula: spia_080 (a spia band; payoutRate)
	rateVMV       // formula: vmv (a spia band; payoutRate)
	rateAnnuity   // formula: annuity (an fda band; carvmRate, us_stat_carvm.go)
)

// svlRates is a life_svl series iterated from its seed (LifeValuationSeries)
// over a reference series' 12- and 36-month averages: the rate by issue
// year and life duration band.
type svlRates struct {
	series string // the rate_tables name
	seed   LifeSeed
	rates  map[int]LifeRates
}

// The life_svl reference series' columns: the 12- and 36-month averages
// ending June 30 of the year (the SVL's reference, Moody's Monthly Average
// of Corporate Bond Yields).
const (
	svlColumn12 = "moodys_12m"
	svlColumn36 = "moodys_36m"
)

// rateTable is a named rate table: rate by issue year and duration band.
type rateTable struct {
	name, file string
	cells      map[rateCell]float64
}

type rateCell struct {
	year int
	band durationBand
}

// usStatPolicyBasis is a policy's resolved valuation basis: its band, its
// guarantee duration and the rates for it.
type usStatPolicyBasis struct {
	ag38Section       ag38Section // selected per policy, used by the UL output label
	section7          bool        // the UL secondary-guarantee basis, not direct non-UL term
	xxxCounted        bool        // one Model 830 run note per record, even with several guarantees
	band              *usStatBand
	guaranteeYears    int          // 0 for a product without one
	durationBand      durationBand // "" for a product without one
	valuationRate     float64
	nonforfeitureRate float64
	hasNonforfeiture  bool
	pricing           *assumptions.Basis // the line's best-estimate basis (us_stat_ag9.go); nil when unbound
	tally             *ag9Tally          // the line's AG IX run-log tally (us_stat_ag9.go); nil when unbound
	blocks            *ag9bBlocks        // the line's AG IX-B blocks (us_stat_ag9b.go); nil when unbound
	zeros             *zeroFloorTally    // the line's zero-floor count (us_stat_life.go); nil when unbound
	xxx               *xxxTally          // the line's Model 830 tally (us_stat_xxx.go); nil when unbound
	strategies        strategiesCase     // AG 35 on several strategies: the policy's case and the line's tally (us_stat_ag35_strategies.go)
	indexedAggregate  string             // AG35: one-term option, expected credit later
	indexedMinimum    string             // AG35: minimum value reduced pro-rata for withdrawals when applicable
	mva               string             // CARVM: the market value adjustment's words for the label, with their separator (UC2e); "" none
}

// YAML forms.
type usStatBasisFile struct {
	Label *struct {
		ValuationBasis string `yaml:"valuation_basis"`
		Regime         string `yaml:"regulatory_regime"`
	} `yaml:"label"`
	RateTables map[string]string             `yaml:"rate_tables"`
	Products   map[string]*usStatProductSpec `yaml:"products"`
}

type usStatProductSpec struct {
	Bands []usStatBandSpec `yaml:"bands"`
}

type usStatBandSpec struct {
	AG35Method        *string               `yaml:"ag35_method"`
	AG35Pricing       *ag35PricingSpec      `yaml:"ag35_pricing"`
	Name              *string               `yaml:"name"`
	IssuedFrom        *string               `yaml:"issued_from"`
	IssuedTo          *string               `yaml:"issued_to"`
	Mortality         *assumptions.TableRef `yaml:"mortality"`
	ValuationRate     *rateSpec             `yaml:"valuation_rate"`
	NonforfeitureRate *rateSpec             `yaml:"nonforfeiture_rate"`
	// An fda band's per-benefit rates and rate basis (us_stat_carvm.go),
	// in place of valuation_rate.
	SurrenderRate    *rateSpec `yaml:"surrender_rate"`
	PlanARate        *rateSpec `yaml:"plan_a_rate"`
	AnnuityRateBasis *string   `yaml:"annuity_rate_basis"`
	// A spia band's AG IX rates (us_stat_ag9.go).
	DeferredValuationRate *rateSpec `yaml:"deferred_valuation_rate"`
	IXCRate               *rateSpec `yaml:"ix_c_rate"`
	// Options are the band's method options: a life band's
	// (parseOptions, us_stat_life.go), a spia band's (parsePayoutOptions,
	// us_stat_payout.go); another product takes none yet.
	Options map[string]any `yaml:"options"`
}

type rateSpec struct {
	Fixed   *float64 `yaml:"fixed" blank:"0" blankclass:"feature"`
	Table   *string  `yaml:"table"`
	Formula *string  `yaml:"formula"` // life_svl (valuation_rate), life_nf_125 (nonforfeiture_rate)
	Series  *string  `yaml:"series"`  // life_svl: a rate_tables reference series
	Seed    *struct {
		Year   *int     `yaml:"year" blank:"0" blankclass:"feature"`
		LE10   *float64 `yaml:"le10" blank:"0" blankclass:"feature"`
		Over10 *float64 `yaml:"10to20" blank:"0" blankclass:"feature"`
		Over20 *float64 `yaml:"gt20" blank:"0" blankclass:"feature"`
	} `yaml:"seed"` // life_svl: the rates of the year the series starts from
	Tie   *string `yaml:"tie"`   // life_svl (default half_down), life_nf_125 (default half_up), spia_080 (default half_up)
	Floor any     `yaml:"floor"` // life_nf_125: none or a decimal (required)
	// A spia band's formula (us_stat_payout.go): spia_080 with series (a
	// path), column and tie; vmv with rates and jumbo_threshold.
	Column         *string  `yaml:"column"`
	Rates          *string  `yaml:"rates"`
	JumboThreshold *float64 `yaml:"jumbo_threshold" blank:"0" blankclass:"feature"`
	// An fda band's annuity formula (us_stat_carvm.go): the plan type.
	Plan *string `yaml:"plan"`
}

// loadUSStatBasis reads a valuation-basis file. Unknown or missing keys are
// errors; table paths are relative to the file.
func loadUSStatBasis(path string) (*usStatBasis, error) {
	return loadUSStatBasisWith(path, false)
}

func loadUSStatBasisWith(path string, allowAG38MethodII bool) (*usStatBasis, error) {
	var f usStatBasisFile
	yf, chain, err := yamlx.LoadExtends(path, USStatBasisPathKeys, &f)
	if err != nil {
		return nil, err
	}
	var errs []error
	b := &usStatBasis{SourceFile: path, SourceSHA256: yf.SHA256, products: map[string][]usStatBand{}, sourceFiles: chain}
	if f.Label == nil || f.Label.ValuationBasis == "" || f.Label.Regime == "" {
		errs = append(errs, yamlx.Missing("label", "valuation_basis, regulatory_regime"))
	}
	rates := rateSources{tables: map[string]*rateTable{}, series: map[string]*RateSeries{}}
	for _, name := range sortedNames(f.RateTables) {
		rp := yamlx.Rel(path, f.RateTables[name])
		b.rateFiles = append(b.rateFiles, rp)
		if err := rates.load(name, rp); err != nil {
			errs = append(errs, fmt.Errorf("rate_tables.%s: %w", name, err))
		}
	}
	if len(f.Products) == 0 {
		errs = append(errs, yamlx.Missing("products", "a product kind with its bands"))
	}
	tables := valuationTables{}
	for _, product := range sortedNames(f.Products) {
		if _, err := yamlx.Choice("products", product, projection.ProductTypes...); err != nil {
			errs = append(errs, err)
			continue
		}
		key := "products." + product + ".bands"
		spec := f.Products[product]
		if spec == nil || len(spec.Bands) == 0 {
			errs = append(errs, yamlx.Missing(key))
			continue
		}
		bands, berrs := loadUSStatBands(key, path, product, spec.Bands, tables, rates, allowAG38MethodII)
		errs = append(errs, berrs...)
		b.products[product] = bands
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if f.Label != nil {
		b.label = projection.ReserveLabel{Product: strings.Join(sortedNames(f.Products), ", "), ValuationBasis: f.Label.ValuationBasis, Regime: f.Label.Regime}
	}
	return b, nil
}

// loadUSStatBands checks and loads one product's bands.
func loadUSStatBands(key, cfgPath, product string, specs []usStatBandSpec, tables valuationTables, rates rateSources, allowAG38MethodII bool) ([]usStatBand, []error) {
	var out []usStatBand
	var errs []error
	life := projection.ProductStatLife(product)
	ulBand := projection.ProductStatUniversalLife(product) // a life band's options, no nonforfeiture rate required (us_stat_ul.go)
	names := map[string]int{}
	for i, s := range specs {
		k := func(s string) string { return fmt.Sprintf("%s[%d].%s", key, i, s) }
		var missing bool
		fda := usStatFDAProduct(product)
		_, indexed := usStatMethods[product].(usStatIndexedCARVM)
		_, iul := usStatMethods[product].(usStatIUL) // ag35_pricing alone (us_stat_iul.go)
		var byIndex map[string]ag36IndexPricingSpec
		if s.AG35Pricing != nil {
			byIndex = s.AG35Pricing.ByIndex
		}
		if !iul && len(byIndex) != 0 {
			errs = append(errs, fmt.Errorf("%s: index-specific pricing is for indexed universal life", k("ag35_pricing.by_index")))
		}
		if !indexed && !iul && (s.AG35Method != nil || s.AG35Pricing != nil) {
			errs = append(errs, fmt.Errorf("%s: ag35_method and ag35_pricing are only for fia", k("ag35_method")))
		}
		required := []struct {
			key   string
			given bool
		}{{"name", s.Name != nil && *s.Name != ""}, {"issued_from", s.IssuedFrom != nil}, {"issued_to", s.IssuedTo != nil},
			{"mortality", s.Mortality != nil}}
		if fda { // rates per benefit (AG33), in place of valuation_rate
			required = append(required, []struct {
				key   string
				given bool
			}{{"surrender_rate", s.SurrenderRate != nil}, {"plan_a_rate", s.PlanARate != nil}, {"annuity_rate_basis", s.AnnuityRateBasis != nil}}...)
			if s.ValuationRate != nil {
				errs = append(errs, fmt.Errorf("%s: an fda band's rates are per benefit: surrender_rate (the contract's plan type) and plan_a_rate (death and annuitization)", k("valuation_rate")))
			}
		} else {
			required = append(required, struct {
				key   string
				given bool
			}{"valuation_rate", s.ValuationRate != nil})
			for _, x := range []struct {
				key   string
				given bool
			}{{"surrender_rate", s.SurrenderRate != nil}, {"plan_a_rate", s.PlanARate != nil}, {"annuity_rate_basis", s.AnnuityRateBasis != nil}} {
				if x.given {
					errs = append(errs, fmt.Errorf("%s: only an fda band takes it", k(x.key)))
				}
			}
		}
		for _, r := range required {
			if !r.given {
				errs, missing = append(errs, yamlx.Missing(k(r.key))), true
			}
		}
		switch {
		case life && s.NonforfeitureRate == nil && s.Options["method"] != methodVM20NPR: // the VM-20 NPR reads none (us_stat_vm20_npr.go)
			errs, missing = append(errs, yamlx.Missing(k("nonforfeiture_rate"), "a life product's nonforfeiture interest rate")), true
		case !life && !ulBand && s.NonforfeitureRate != nil:
			errs = append(errs, fmt.Errorf("%s: product %s takes no nonforfeiture_rate", k("nonforfeiture_rate"), product))
		}
		payout := usStatPayoutProduct(product)
		var lifeOpts *usStatLifeOptions
		if !payout {
			for _, r := range []struct {
				key   string
				given bool
			}{{"deferred_valuation_rate", s.DeferredValuationRate != nil}, {"ix_c_rate", s.IXCRate != nil}} {
				if r.given {
					errs = append(errs, fmt.Errorf("%s: product %s takes no %s (a spia band's, us_stat_ag9.go)", k(r.key), product, r.key))
				}
			}
		}
		if m, _ := s.Options["method"].(string); m == methodVM20NPR {
			if err := vm20NotBuilt(product); err != nil { // us_stat_vm20_other.go
				errs = append(errs, fmt.Errorf("%s: %w", k("options.method"), err))
				continue
			}
		}
		if !payout && !fda {
			var oerrs []error
			lifeOpts, oerrs = parseOptions(k("options"), product, life || ulBand, s.Options, allowAG38MethodII)
			errs = append(errs, oerrs...)
		}
		if missing {
			continue
		}
		var bd usStatBand
		bd.name = *s.Name
		bd.life = lifeOpts
		if j, dup := names[bd.name]; dup {
			errs = append(errs, fmt.Errorf("%s %q is also the name of %s[%d]", k("name"), bd.name, key, j))
		}
		names[bd.name] = i
		var derrs []error
		bd.issueDates, derrs = parseIssueDates(k, *s.IssuedFrom, *s.IssuedTo)
		errs = append(errs, derrs...)
		var err error
		switch {
		case fda: // surrender_rate and plan_a_rate, with the table (parseCARVMBand)
		case payout:
			bd.valuation, err = parsePayoutRate(k("valuation_rate"), cfgPath, s.ValuationRate, rates)
		default:
			bd.valuation, err = parseRate(k("valuation_rate"), s.ValuationRate, rates, cfgPath)
		}
		if err != nil {
			errs = append(errs, err)
		}
		if bd.life != nil && err == nil {
			if err := bd.life.checkVM20Rate(bd.valuation); err != nil { // us_stat_vm20_other.go
				errs = append(errs, fmt.Errorf("%s: %w", k("valuation_rate"), err))
			}
		}
		if bd.valuation.kind == rateLifeNF125 {
			errs = append(errs, fmt.Errorf("%s.formula: life_nf_125 is a nonforfeiture_rate formula", k("valuation_rate")))
		}
		// A spia band's AG IX rates (us_stat_ag9.go): fixed or a rate table.
		for _, r := range []struct {
			key  string
			spec *rateSpec
			dst  *usStatRate
		}{{"deferred_valuation_rate", s.DeferredValuationRate, &bd.deferred}, {"ix_c_rate", s.IXCRate, &bd.ixc}} {
			if r.spec == nil || !payout {
				continue
			}
			if r.spec.Formula != nil || r.spec.Series != nil || r.spec.Column != nil || r.spec.Rates != nil || r.spec.JumboThreshold != nil || r.spec.Seed != nil || r.spec.Tie != nil || r.spec.Floor != nil {
				errs = append(errs, fmt.Errorf("%s: give {fixed: <decimal>} or {table: <rate_tables name>}", k(r.key)))
				continue
			}
			if *r.dst, err = parseRate(k(r.key), r.spec, rates, cfgPath); err != nil {
				errs = append(errs, err)
			}
		}
		if s.NonforfeitureRate != nil {
			if bd.nonforfeiture, err = parseRate(k("nonforfeiture_rate"), s.NonforfeitureRate, rates, cfgPath); err != nil {
				errs = append(errs, err)
			} else if f := s.NonforfeitureRate.Formula; bd.nonforfeiture.kind == rateLifeSVL || bd.nonforfeiture.kind == rateVM20NPR {
				errs = append(errs, fmt.Errorf("%s.formula: %s is a valuation rate formula; the nonforfeiture rate's is life_nf_125", k("nonforfeiture_rate"), *f))
			}
		}
		if bd.life != nil {
			if err := bd.life.checkDates(k("options"), bd.issueDates); err != nil {
				errs = append(errs, err)
			}
		}
		t, p, err := tables.load(cfgPath, *s.Mortality)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", k("mortality"), err))
			continue
		}
		bd.table, bd.tableFile, bd.tableKey = t, p, k("mortality")
		if payout {
			var perrs []error
			bd.payout, perrs = parsePayoutOptions(k, cfgPath, s.Options, t)
			errs = append(errs, perrs...)
		}
		if fda {
			var cerrs []error
			bd.carvm, cerrs = parseCARVMBand(k, cfgPath, &s, rates, t)
			if indexed {
				var err error
				bd.ag35, err = parseAG35(k, cfgPath, &s)
				if err == nil {
					bd.notes = append(bd.notes, "AG35 CARVM-UMV Type 2: "+yamlx.UnvettedNote+" To review: grid convergence, contractual guarantees and annual valuation / monthly interpolation (not a monthly option revaluation); interpolated binding detail is blank unless a current floor binds; Attachment 4 quarterly option-assumption certification is required outside the engine")
				}
				if err != nil {
					cerrs = append(cerrs, err)
				}
			}
			errs = append(errs, cerrs...)
		}
		if iul {
			bd.notes = append(bd.notes, iulNote)
			bd.ag36IndexNames = sortedNames(byIndex)
			if bd.ag35, bd.ag36IndexMarkets, err = ag36Markets(k, cfgPath, &s, byIndex); err != nil {
				errs = append(errs, err)
			} else if bd.ag35 == nil && len(bd.ag36IndexMarkets) == 0 {
				bd.notes = append(bd.notes, iulNoPricingNote)
			}
		}
		if bd.life != nil {
			note, err := bd.life.convert(t, p)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", k("options"), err))
			}
			if note != "" {
				bd.notes = append(bd.notes, note)
			}
			if bd.life.method == methodVM20NPR {
				bd.notes = append(bd.notes, bd.life.vm20Note())
			}
		}
		for j, prev := range out {
			if bd.overlaps(prev.issueDates) {
				errs = append(errs, overlapErr(key, i, j))
			}
		}
		out = append(out, bd)
	}
	return out, errs
}

// parseRate reads a band's rate: exactly one of fixed, table and formula.
func parseRate(key string, s *rateSpec, rates rateSources, cfgPath string) (usStatRate, error) {
	if s.Plan != nil {
		return usStatRate{}, fmt.Errorf("%s.plan: only an fda band's annuity formula takes a plan (us_stat_carvm.go)", key)
	}
	if s.Column != nil || s.Rates != nil || s.JumboThreshold != nil {
		return usStatRate{}, fmt.Errorf("%s: column, rates and jumbo_threshold are for a spia band (us_stat_payout.go)", key)
	}
	given := 0
	for _, g := range []bool{s.Fixed != nil, s.Table != nil, s.Formula != nil} {
		if g {
			given++
		}
	}
	if s.Formula == nil {
		for _, extra := range []struct {
			name  string
			given bool
		}{{"series", s.Series != nil}, {"seed", s.Seed != nil}, {"tie", s.Tie != nil}, {"floor", s.Floor != nil}} {
			if extra.given {
				return usStatRate{}, fmt.Errorf("%s.%s: only a formula rate takes it", key, extra.name)
			}
		}
	}
	switch {
	case given > 1:
		if s.Formula == nil {
			return usStatRate{}, fmt.Errorf("%s: give one of fixed and table, not both", key)
		}
		return usStatRate{}, fmt.Errorf("%s: give one of fixed, table and formula", key)
	case s.Fixed != nil:
		if r := *s.Fixed; r <= -1 || r > 0.2 {
			return usStatRate{}, fmt.Errorf("%s.fixed = %v looks wrong (a decimal: 0.045 for 4.5%%)", key, r)
		}
		return usStatRate{kind: rateFixed, rate: *s.Fixed}, nil
	case s.Table != nil:
		t := rates.tables[*s.Table]
		if t == nil {
			if rates.series[*s.Table] != nil {
				return usStatRate{}, fmt.Errorf("%s.table: %q is a reference series (year,...), not a rate table: use it as a formula's series", key, *s.Table)
			}
			return usStatRate{}, fmt.Errorf("%s.table: no rate table %q in rate_tables (%s)", key, *s.Table, strings.Join(rates.names(), ", "))
		}
		return usStatRate{kind: rateFromTable, table: t}, nil
	case s.Formula != nil:
		return parseFormula(key, s, rates, cfgPath)
	}
	return usStatRate{}, yamlx.Missing(key, "fixed, table or formula")
}

// parseFormula reads a formula rate: life_svl (valuation) or life_nf_125
// (nonforfeiture), through USL01_1b's calculators.
func parseFormula(key string, s *rateSpec, rates rateSources, cfgPath string) (usStatRate, error) {
	if *s.Formula == formulaAnnuity {
		return usStatRate{}, fmt.Errorf("%s.formula: annuity is for an fda band's surrender_rate and plan_a_rate (us_stat_carvm.go); a life band's are life_svl and life_nf_125", key)
	}
	if *s.Formula == formulaSPIA080 || *s.Formula == formulaVMV {
		return usStatRate{}, fmt.Errorf("%s.formula: %s is for a spia band (us_stat_payout.go); a life band's are life_svl and life_nf_125", key, *s.Formula)
	}
	f, err := yamlx.Choice(key+".formula", *s.Formula, "life_svl", "life_nf_125", formulaVM20NPR)
	if err != nil {
		return usStatRate{}, err
	}
	tieKey := key + ".tie"
	switch f {
	case "life_svl", formulaVM20NPR:
		if s.Floor != nil {
			return usStatRate{}, fmt.Errorf("%s.floor: %s takes no floor (life_nf_125 does)", key, f)
		}
		tie := TieHalfDown // the reading that reproduces NY Table A (us_stat_rates.go); VM-20 3.C.2.a's
		if s.Tie != nil && f == formulaVM20NPR {
			return usStatRate{}, fmt.Errorf("%s: vm20_npr's rounding is prescribed (VM-20 3.C.2.a ties down, 3.C.2.b ties up): give no tie", tieKey)
		}
		if s.Tie != nil {
			if tie, err = ParseTieRule(*s.Tie); err != nil {
				return usStatRate{}, fmt.Errorf("%s: %w", tieKey, err)
			}
		}
		if s.Series == nil {
			return usStatRate{}, yamlx.Missing(key+".series", "a rate_tables reference series with columns "+svlColumn12+" and "+svlColumn36)
		}
		series, err := rates.seriesFor(*s.Series, cfgPath)
		if err != nil {
			return usStatRate{}, fmt.Errorf("%s.series: %w", key, err)
		}
		sd := s.Seed
		if sd == nil || sd.Year == nil || sd.LE10 == nil || sd.Over10 == nil || sd.Over20 == nil {
			return usStatRate{}, yamlx.Missing(key+".seed", "year, le10, 10to20, gt20: the rates of the year the series starts from")
		}
		seed := LifeSeed{Year: *sd.Year}
		for b, v := range []*float64{sd.LE10, sd.Over10, sd.Over20} {
			if seed.Rates[b], err = rateBP(*v); err != nil {
				return usStatRate{}, fmt.Errorf("%s.seed: %w", key, err)
			}
		}
		avgs, err := series.Averages(svlColumn12, svlColumn36)
		if err != nil {
			return usStatRate{}, fmt.Errorf("%s.series: %w", key, err)
		}
		years, err := LifeValuationSeries(seed, avgs, tie)
		if err != nil {
			return usStatRate{}, fmt.Errorf("%s: %w", key, err)
		}
		r := &svlRates{series: *s.Series, seed: seed, rates: map[int]LifeRates{seed.Year: seed.Rates}}
		for _, y := range years {
			r.rates[y.Year] = y.Rates
		}
		if f == formulaVM20NPR {
			return usStatRate{kind: rateVM20NPR, svl: r}, nil
		}
		return usStatRate{kind: rateLifeSVL, svl: r}, nil
	default: // life_nf_125
		if s.Series != nil || s.Seed != nil {
			return usStatRate{}, fmt.Errorf("%s: life_nf_125 takes no series or seed: it is 125%% of the band's valuation rate", key)
		}
		tie := TieHalfUp // the reading that reproduces NY Table A's nonforfeiture rates (us_stat_rates.go)
		if s.Tie != nil {
			if tie, err = ParseTieRule(*s.Tie); err != nil {
				return usStatRate{}, fmt.Errorf("%s: %w", tieKey, err)
			}
		}
		out := usStatRate{kind: rateLifeNF125, tie: tie}
		switch v := s.Floor.(type) {
		case nil:
			return usStatRate{}, yamlx.Missing(key+".floor", "none, or a decimal floor such as Model 808's 0.04: there is no default")
		case string:
			if v != "none" {
				return usStatRate{}, fmt.Errorf("%s.floor: %q is not none or a decimal", key, v)
			}
		default:
			x, ok := yamlx.YAMLNumber(v)
			if !ok {
				return usStatRate{}, fmt.Errorf("%s.floor: %v is not none or a decimal", key, v)
			}
			bp, err := rateBP(x)
			if err != nil {
				return usStatRate{}, fmt.Errorf("%s.floor: %w", key, err)
			}
			out.floor = &bp
		}
		return out, nil
	}
}

// rateBP is a decimal rate as whole basis points, exactly (decimalBP,
// us_snfl_rate.go: its shortest decimal form, no float rounding), checked
// to look like a decimal rate; more than four decimal places is an error.
func rateBP(x float64) (BP, error) {
	if x <= -1 || x > 0.2 {
		return 0, fmt.Errorf("%v looks wrong (a decimal: 0.045 for 4.5%%)", x)
	}
	return decimalBP(x)
}

// rateSources are the basis file's rate_tables: rate tables
// (issue_year,duration_band,rate) and reference series (year,<column>,...),
// told apart by the header.
type rateSources struct {
	tables map[string]*rateTable
	series map[string]*RateSeries
}

// seriesFor is a life_svl series: a rate_tables name, or a reference series
// file relative to the basis file (as a spia band's series is). The file
// loader rewrites valuation_rate.series as a path through extends, so a
// name may come back as <base folder>/<name>: a path that is no file
// whose base name is a rate_tables series is that series.
func (r rateSources) seriesFor(s, cfgPath string) (*RateSeries, error) {
	if rs := r.series[s]; rs != nil {
		return rs, nil
	}
	p := yamlx.Rel(cfgPath, s)
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return LoadRateSeries(p)
	}
	if rs := r.series[filepath.Base(s)]; rs != nil {
		return rs, nil
	}
	return nil, fmt.Errorf("no reference series %q in rate_tables (%s), and no such file", s, strings.Join(r.names(), ", "))
}

func (r rateSources) names() []string {
	return append(sortedNames(r.tables), sortedNames(r.series)...)
}

// load reads rate_tables entry name: a reference series when its header's
// first column is year, else a rate table.
func (r rateSources) load(name, path string) error {
	f, err := yamlx.Open(path)
	if err != nil {
		return err
	}
	cr := yamlx.NewCSVReader(f)
	cr.Comment, cr.TrimLeadingSpace, cr.FieldsPerRecord = '#', true, -1
	head, _ := cr.Read()
	f.Close()
	if len(head) > 0 && strings.TrimSpace(head[0]) == "year" {
		s, err := LoadRateSeries(path)
		if err != nil {
			return err
		}
		r.series[name] = s
		return nil
	}
	t, err := loadRateTable(name, path)
	if err != nil {
		return err
	}
	r.tables[name] = t
	return nil
}

// loadRateTable reads a rate table CSV: issue_year,duration_band,rate.
func loadRateTable(name, path string) (*rateTable, error) {
	f, err := yamlx.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := yamlx.NewCSVReader(f)
	r.Comment = '#'
	r.FieldsPerRecord = 3
	r.TrimLeadingSpace = true
	t := &rateTable{name: name, file: path, cells: map[rateCell]float64{}}
	header := true
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		line, _ := r.FieldPos(0)
		if header {
			if want := []string{"issue_year", "duration_band", "rate"}; !slices.Equal(trimAll(row), want) {
				return nil, fmt.Errorf("%s: the header must be %s", path, strings.Join(want, ","))
			}
			header = false
			continue
		}
		year, err := strconv.Atoi(strings.TrimSpace(row[0]))
		if err != nil {
			return nil, fmt.Errorf("%s:%d: issue_year %q is not a whole number", path, line, row[0])
		}
		band := durationBand(strings.TrimSpace(row[1]))
		if _, err := yamlx.Choice("duration_band", string(band), string(durLE10), string(dur10To20), string(durGT20), string(durLE5), string(dur5To10)); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		rate, err := yamlx.ParseFinite(strings.TrimSpace(row[2]))
		if err != nil {
			return nil, fmt.Errorf("%s:%d: rate %q is not a %s", path, line, row[2], yamlx.Number(err))
		}
		if rate <= -1 || rate > 0.2 {
			return nil, fmt.Errorf("%s:%d: rate %v looks wrong (a decimal: 0.045 for 4.5%%)", path, line, rate)
		}
		c := rateCell{year, band}
		if _, dup := t.cells[c]; dup {
			return nil, fmt.Errorf("%s:%d: issue year %d, duration band %s is given twice", path, line, year, band)
		}
		t.cells[c] = rate
		_, le10 := t.cells[rateCell{year, durLE10}]
		_, le5 := t.cells[rateCell{year, durLE5}]
		_, to10 := t.cells[rateCell{year, dur5To10}]
		if le10 && (le5 || to10) {
			return nil, fmt.Errorf("%s:%d: issue year %d gives le10 and the annuity bands le5 / 5to10: give one or the other", path, line, year)
		}
	}
	if header {
		return nil, fmt.Errorf("%s: empty: the header issue_year,duration_band,rate and a row per issue year and duration band", path)
	}
	return t, nil
}

func trimAll(row []string) []string {
	out := make([]string, len(row))
	for i, s := range row {
		out[i] = strings.TrimSpace(s)
	}
	return out
}

// at is the rate for a policy issued in year with guarantee duration band
// d; val is the policy's valuation rate (life_nf_125 reads it).
func (r usStatRate) at(year int, d durationBand, val float64) (float64, error) {
	switch r.kind {
	case rateFixed:
		return r.rate, nil
	case rateLifeSVL, rateVM20NPR:
		name := "life_svl"
		if r.kind == rateVM20NPR {
			name = formulaVM20NPR
		}
		lb, ok := lifeBand(d)
		if !ok {
			return 0, fmt.Errorf("formula %s is by guarantee duration band, which the product does not have", name)
		}
		rates, ok := r.svl.rates[year]
		if !ok {
			return 0, fmt.Errorf("formula %s on series %s has no rate for issue year %d (the seed is %d; the series reaches the year after its last average)", name, r.svl.series, year, r.svl.seed.Year)
		}
		if r.kind == rateVM20NPR {
			return bpRate(VM20NPRRate(rates[lb])), nil // 3.C.2.b on the calendar-year rate of 3.C.2.a
		}
		return bpRate(rates[lb]), nil
	case rateSPIA080, rateVMV:
		return 0, errors.New("a spia band's formula rate is the payout method's (payoutRate)")
	case rateAnnuity:
		return 0, errors.New("an fda band's annuity formula rate is the CARVM method's (carvmRate)")
	case rateLifeNF125:
		v, err := decimalBP(val)
		if err != nil {
			return 0, fmt.Errorf("formula life_nf_125: the valuation rate %w", err)
		}
		return bpRate(LifeNonforfeitureRate(v, r.tie, r.floor)), nil
	}
	if d == "" {
		return 0, fmt.Errorf("rate table %s is by guarantee duration band, which the product does not have", r.table.name)
	}
	v, ok := r.table.cells[rateCell{year, d}]
	if !ok {
		return 0, fmt.Errorf("rate table %s (%s) has no rate for issue year %d, duration band %s", r.table.name, r.table.file, year, d)
	}
	return v, nil
}

// atGuarantee is a spia band's fixed or table rate for a contract issued
// (its rate year) in year with a guarantee duration of years whole years:
// a table's annuity band (le5, 5to10) for 10 years or less when the table
// gives them for the year, else the le10, 10to20, gt20 band.
func (r usStatRate) atGuarantee(year, years int) (float64, error) {
	if r.kind == rateFromTable && years <= 10 {
		d := durLE5
		if AnnuityBandOf(years) == AnnuityBand5To10 {
			d = dur5To10
		}
		if v, ok := r.table.cells[rateCell{year, d}]; ok {
			return v, nil
		}
	}
	return r.at(year, durationBandOf(years), 0)
}

// bpRate is a rate in basis points as a decimal.
func bpRate(b BP) float64 { return float64(b) / 10000 }

// lifeBand is a guarantee-duration band as the rate calculators' band.
func lifeBand(d durationBand) (DurationBand, bool) {
	switch d {
	case durLE10:
		return LifeBand10OrLess, true
	case dur10To20:
		return LifeBand10To20, true
	case durGT20:
		return LifeBandOver20, true
	}
	return 0, false
}

// bands are the product's bands; an error when the file has none for it.
func (b *usStatBasis) bands(product string) ([]usStatBand, error) {
	bands, ok := b.products[product]
	if !ok {
		return nil, fmt.Errorf("valuation basis %s has no bands for product %s", b.SourceFile, product)
	}
	return bands, nil
}

// resolve finds a policy's band and works out its guarantee duration and
// rates.
func (b *usStatBasis) resolve(product string, mp *projection.ModelPoint) (*usStatPolicyBasis, error) {
	bands, err := b.bands(product)
	if err != nil {
		return nil, err
	}
	band, err := findUSStatBand(bands, mp.IssueDate)
	if err != nil {
		return nil, err
	}
	pb := &usStatPolicyBasis{band: band, section7: projection.ProductStatUniversalLife(product)}
	if band.payout != nil || band.carvm != nil {
		return pb, nil // the payout and CARVM methods find their own rates (payoutRate, carvmRate)
	}
	var nfBand durationBand
	if projection.ProductStatLife(product) || projection.ProductStatUniversalLife(product) {
		years := guaranteeYears
		if band.life != nil && band.life.method == methodVM20NPR {
			years = termGuaranteeYears
		}
		if pb.guaranteeYears, err = years(mp, band.table, band.tableKey); err != nil {
			return nil, fmt.Errorf("band %s: %w", band.name, err)
		}
		// Separately specified nonforfeiture rates retain their existing
		// duration basis; life_nf_125 reads the resolved valuation rate.
		nfBand = durationBandOf(pb.guaranteeYears)
		if band.life != nil && projection.ProductValuedByModel830(product) && band.life.xxx.appliesTo(mp) {
			pb.guaranteeYears = model830ContractYears(mp, pb.guaranteeYears)
		}
		pb.durationBand = durationBandOf(pb.guaranteeYears)
	}
	year := mp.IssueDate.Year()
	if pb.valuationRate, err = band.valuation.at(year, pb.durationBand, 0); err != nil {
		return nil, fmt.Errorf("band %s valuation_rate: %w", band.name, err)
	}
	if band.nonforfeiture.kind != rateUnset {
		pb.hasNonforfeiture = true
		if pb.nonforfeitureRate, err = band.nonforfeiture.at(year, nfBand, pb.valuationRate); err != nil {
			return nil, fmt.Errorf("band %s nonforfeiture_rate: %w", band.name, err)
		}
	}
	return pb, nil
}

// findUSStatBand is the band covering an issue date (findBand's rule).
func findUSStatBand(bands []usStatBand, issue time.Time) (*usStatBand, error) {
	for i := range bands {
		if bands[i].covers(issue) {
			return &bands[i], nil
		}
	}
	return nil, noBandErr(issue)
}

// guaranteeYears is a life policy's guarantee duration in whole years: to
// the end of cover, the maturity age or the valuation table's end,
// whichever is first (the reach of the SNFL basis' stream, buildStream).
func guaranteeYears(mp *projection.ModelPoint, table *assumptions.SelectUltimateTable, input string) (int, error) {
	if mp.IssueDate.IsZero() {
		return 0, errors.New("needs an issue date")
	}
	tbl, err := table.For(input, mp.TableKey())
	if err != nil {
		return 0, err
	}
	if mp.IssueAge > tbl.LastAge() {
		return 0, fmt.Errorf("issue age %d is beyond the valuation table", mp.IssueAge)
	}
	months := (tbl.LastAge() + 1 - mp.IssueAge) * 12
	if cm := mp.CoverageMonths(); cm >= 0 && cm < months {
		months = cm
	}
	if mm := mp.MaturityMonths(); mm > 0 && mm < months {
		months = mm
	}
	return (months + 11) / 12, nil
}

// sortedNames are a map's keys in order.
func sortedNames[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
