package scenarios

// A starting curve: one term structure at one date, given as tenor: rate
// values or a tenor,rate CSV, with how the rates are quoted. The scenario
// generators' starting curve and the market data snapshot's curves
// (market.go) are read here, by the same code.

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// StartingCurve is a curve: rates at tenors, quoted as Rates says.
type StartingCurve struct {
	Tenors []Tenor
	Values []float64
	Rates  RateDefinition
}

// ReadStartingCurve checks and builds a curve from a file's keys: exactly
// one of values (tenor: rate) and file (a CSV of tenor,rate, resolved
// against the YAML file at path), and the rates block. The result is checked
// through AnnualSpots.
func ReadStartingCurve(values map[string]float64, file *string, rates *RatesBlock, path string) (StartingCurve, error) {
	var c StartingCurve
	var errs []error
	var err error
	c.Rates, err = rates.Definition()
	errs = append(errs, err)
	type point struct {
		t Tenor
		v float64
	}
	var pts []point
	switch {
	case (values == nil) == (file == nil):
		return c, errors.New("give exactly one of values (tenor: rate) or file (a CSV of tenor,rate)")
	case values != nil:
		for label, v := range values {
			t, err := ParseTenor(label)
			if err != nil {
				errs = append(errs, fmt.Errorf("values: %w", err))
				continue
			}
			pts = append(pts, point{t, v})
		}
	default:
		rows, metadata, err := readCurveWithMetadata(yamlx.Rel(path, *file))
		if err != nil {
			return c, fmt.Errorf("file: %w", err)
		}
		c.Rates.stepTenors = metadata.Between == "step"
		for _, r := range rows {
			pts = append(pts, point{r.t, r.v})
		}
	}
	slices.SortFunc(pts, func(a, b point) int { return a.t.Months - b.t.Months })
	for i, p := range pts {
		if i > 0 && p.t.Months == pts[i-1].t.Months {
			errs = append(errs, SameTerm(pts[i-1].t, p.t))
		}
		if err := yamlx.AboveMinusOne(p.t.Label+" rate", p.v); err != nil {
			errs = append(errs, err)
		}
		c.Tenors = append(c.Tenors, p.t)
		c.Values = append(c.Values, p.v)
	}
	if len(pts) == 0 {
		errs = append(errs, errors.New("give at least one tenor's rate"))
	}
	if err := errors.Join(errs...); err != nil {
		return c, err
	}
	if _, err := AnnualSpots(c.Tenors, c.Values, c.Rates); err != nil {
		return c, err
	}
	return c, nil
}

// readCurveCSV reads a starting curve CSV: tenor,rate rows, with a header
// row naming them.
type curveRow struct {
	t Tenor
	v float64
}

func readCurveCSV(path string) ([]curveRow, error) {
	rows, _, err := readCurveWithMetadata(path)
	return rows, err
}

func readCurveWithMetadata(path string) ([]curveRow, yamlx.TableMetadata, error) {
	fh, err := yamlx.Open(path)
	if err != nil {
		return nil, yamlx.TableMetadata{}, err
	}
	defer fh.Close()
	r, meta, err := yamlx.ReadHeadedTableCSV(fh, path, "tenor,rate", "tenor", "rate")
	if err != nil {
		return nil, meta, err
	}
	if err := meta.CheckUnits(yamlx.TableUnitRate); err != nil {
		return nil, meta, r.Errorf("%w", err)
	}
	if meta.PastLastColumn == "continue_by_attained_age" {
		return nil, meta, r.Errorf("continue by attained age needs issue age and policy year")
	}
	var out []curveRow
	for {
		row, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, meta, err
		}
		t, err := ParseTenor(strings.TrimSpace(row[0]))
		if err != nil {
			return nil, meta, r.Errorf("line %d: %w", r.Line(), err)
		}
		v, err := yamlx.ParseFinite(strings.TrimSpace(row[1]))
		if err != nil {
			return nil, meta, r.Errorf("line %d: rate %q is not a %s", r.Line(), row[1], yamlx.Number(err))
		}
		out = append(out, curveRow{t, v})
	}
	return out, meta, nil
}
