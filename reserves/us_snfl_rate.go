// The SNFL nonforfeiture basis' interest rate formula (us_snfl_nonforfeiture.go):
// a band's interest_rate given as {formula: life_nf_125, ...} rather than a
// decimal. Part of the same basis (PRODUCT, VALUATION BASIS and REGULATORY
// REGIME as us_snfl_nonforfeiture.go's header); the arithmetic is USL01_1b's
// LifeNonforfeitureRate (us_stat_rates.go), on integer basis points.
//
//	interest_rate:
//	  formula: life_nf_125           # 125% of the valuation rate, nearest 0.25%
//	  valuation_rate: 0.045          # or {table: rates.csv}: issue_year,duration_band,rate
//	  tie: half_up                   # optional: half_up (default), half_down, half_even
//	  floor: none                    # required: none or a decimal (Model 808's 0.04)
//
// Simplifications to review:
//   - tie defaults to half_up, the reading that reproduces the NY DFS
//     nonforfeiture series (2006–12, ≤10 years: 4.50% → 5.75%); the rounding
//     text of the law was not read for its ties.
//   - floor has no default: the current Model 808 sets 4.00% (§5c(I)(1)); the
//     Arizona and Maine texts read set none. The file says which.
//   - A valuation rate table's guarantee duration band is the us_stat basis'
//     (us_stat_basis.go, guaranteeYears): whole years to the end of cover, the
//     maturity age or the valuation table's end, conversion options not
//     counted.
package reserves

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// nfRateSpec is a band's interest_rate: a decimal (Plain) or a formula.
type nfRateSpec struct {
	Plain         *float64       `yaml:"-"`
	Formula       *string        `yaml:"formula"`
	ValuationRate *valuationSpec `yaml:"valuation_rate"`
	Tie           *string        `yaml:"tie"`
	Floor         *floorSpec     `yaml:"floor"`
}

// UnmarshalYAML accepts a plain number or the formula map.
func (r *nfRateSpec) UnmarshalYAML(unmarshal func(any) error) error {
	var x float64
	if err := unmarshal(&x); err == nil {
		*r = nfRateSpec{Plain: &x}
		return nil
	}
	type plain nfRateSpec
	return unmarshal((*plain)(r))
}

// valuationSpec is a formula's valuation_rate: a decimal or {table: path}.
type valuationSpec struct {
	Fixed *float64 `yaml:"-"`
	Table *string  `yaml:"table"`
}

// UnmarshalYAML accepts a plain number or {table: path}.
func (v *valuationSpec) UnmarshalYAML(unmarshal func(any) error) error {
	var x float64
	if err := unmarshal(&x); err == nil {
		*v = valuationSpec{Fixed: &x}
		return nil
	}
	type plain valuationSpec
	return unmarshal((*plain)(v))
}

// floorSpec is a formula's floor: none or a decimal.
type floorSpec struct {
	None bool
	Rate *float64
}

// UnmarshalYAML accepts a number or the word none.
func (f *floorSpec) UnmarshalYAML(unmarshal func(any) error) error {
	var x float64
	if err := unmarshal(&x); err == nil {
		*f = floorSpec{Rate: &x}
		return nil
	}
	var s string
	if err := unmarshal(&s); err != nil || s != "none" {
		return errors.New("floor must be none or a decimal (0.04 for 4%)")
	}
	*f = floorSpec{None: true}
	return nil
}

// nfFormula is a parsed rate formula.
type nfFormula struct {
	val   usStatRate // fixed or a rate table
	valBP BP         // the fixed valuation rate in basis points
	tie   TieRule
	floor *BP
}

// formula checks and parses the formula form; key names interest_rate.
func (r *nfRateSpec) formula(key, cfgPath string) (*nfFormula, error) {
	var errs []error
	if r.Formula == nil {
		errs = append(errs, yamlx.Missing(key+".formula", "life_nf_125"))
	} else if _, err := yamlx.Choice(key+".formula", *r.Formula, "life_nf_125"); err != nil {
		errs = append(errs, err)
	}
	f := &nfFormula{tie: TieHalfUp}
	if r.Tie != nil {
		t, err := ParseTieRule(*r.Tie)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s.tie: %w", key, err))
		}
		f.tie = t
	}
	switch {
	case r.Floor == nil:
		errs = append(errs, yamlx.Missing(key+".floor", "none or a decimal: there is no default (Model 808 sets 0.04; some states none)"))
	case r.Floor.Rate != nil:
		b, err := decimalBP(*r.Floor.Rate)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s.floor: %w", key, err))
		}
		f.floor = &b
	}
	switch v := r.ValuationRate; {
	case v == nil || (v.Fixed == nil && v.Table == nil):
		errs = append(errs, yamlx.Missing(key+".valuation_rate", "a decimal or {table: <issue_year,duration_band,rate CSV>}"))
	case v.Fixed != nil:
		b, err := decimalBP(*v.Fixed)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s.valuation_rate: %w", key, err))
		}
		f.val, f.valBP = usStatRate{kind: rateFixed, rate: *v.Fixed}, b
	default:
		t, err := loadRateTable(*v.Table, yamlx.Rel(cfgPath, *v.Table))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s.valuation_rate.table: %w", key, err))
		} else {
			for c, rate := range t.cells {
				if _, err := decimalBP(rate); err != nil {
					errs = append(errs, fmt.Errorf("%s.valuation_rate.table: %s, issue year %d, %s: %w", key, t.file, c.year, c.band, err))
				}
			}
		}
		f.val = usStatRate{kind: rateFromTable, table: t}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return f, nil
}

// decimalBP is a decimal rate as whole basis points, exactly (parseBP on
// its shortest decimal form).
func decimalBP(x float64) (BP, error) {
	return parseBP(strconv.FormatFloat(x, 'f', -1, 64))
}

// rateFor is the nonforfeiture rate, as a decimal, for valuation rate val.
func (f *nfFormula) rateFor(val BP) float64 {
	return float64(LifeNonforfeitureRate(val, f.tie, f.floor)) / 10000
}

// policyBand is b with the policy's own rate when the band's rate comes from
// a valuation rate table; b itself otherwise.
func policyBand(b *band, mp *projection.ModelPoint) (*band, error) {
	if b.formula == nil {
		return b, nil
	}
	years, err := guaranteeYears(mp, b.table, b.tableKey)
	if err != nil {
		return nil, err
	}
	v, err := b.formula.val.at(mp.IssueDate.Year(), durationBandOf(years), 0)
	if err != nil {
		return nil, fmt.Errorf("interest_rate.valuation_rate: %w", err)
	}
	bp, err := decimalBP(v)
	if err != nil {
		return nil, err
	}
	pb := *b
	pb.rate, pb.formula = b.formula.rateFor(bp), nil
	return &pb, nil
}
