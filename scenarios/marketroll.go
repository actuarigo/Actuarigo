package scenarios

// The market data snapshot rolled forward (VB01_12b): the analysis of
// change's expected rung values the period's in-force on the prior's market
// as expected at the period's date, so its curves are the prior's forward
// curves at month t (RollForward), not the prior's curves as quoted. The
// file is an ordinary snapshot (LoadSnapshot reads it); it carries no time
// stamp, so the same inputs give the same bytes (they are stored by hash).

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// RolledSpots are curve c's annual effective spots by month term rolled
// forward months months (RollForward), index 0 to n: the curve's spots
// through its extrapolation (SpotsTo) to n, its last tenor or, for a
// Smith-Wilson curve, the later of that and its convergence point; beyond
// n the roll holds the last one-month forward (RollForward's rule).
func RolledSpots(c *NamedCurve, months int) ([]float64, error) {
	if months <= 0 {
		return nil, fmt.Errorf("curve %s: roll forward %d months: give a month above 0", c.Name, months)
	}
	base, err := c.Spots()
	if err != nil {
		return nil, err
	}
	n := len(base) - 1
	if ex := c.Extrapolation; ex != nil && ex.Method == ExtrapSmithWilson {
		n = max(n, ex.ConvergenceMonths)
	}
	if n+months > yamlx.MaxMonths {
		return nil, yamlx.OverLimit("months", n+months, yamlx.MaxMonths, "a curve runs at most 150 years")
	}
	spots, err := c.SpotsTo(n)
	if err != nil {
		return nil, err
	}
	return RollForward(spots[:n+1], months), nil
}

// RolledSnapshot is s rolled forward months months to date (a month-end, the
// rolled snapshot's valuation_date): each curve as RolledSpots, written as
// annual effective spots at every month term 1 to its length, with no
// extrapolation block (flat beyond its last term, as a curve without one
// reads; RolledSpots already carries the extrapolation to that term). The
// parameters and the shocks are kept as they are: a shock applies to its
// rolled base curve.
func RolledSnapshot(s *Snapshot, months int, date time.Time) ([]byte, error) {
	if err := yamlx.MonthEnd("valuation_date", date); err != nil {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# A market data snapshot rolled forward %d months from %s (VB01_12b), written by actuarigo: do not edit.\n", months, s.ValuationDate.Format(yamlx.DateLayout))
	b.WriteString("format_version: 1\n")
	fmt.Fprintf(&b, "valuation_date: %s\n", date.Format(yamlx.DateLayout))
	if len(s.Curves) > 0 {
		b.WriteString("curves:\n")
	}
	for i := range s.Curves {
		c := &s.Curves[i]
		spots, err := RolledSpots(c, months)
		if err != nil {
			return nil, fmt.Errorf("curve %s: %w", c.Name, err)
		}
		if err := writeSpotCurve(&b, c.Name, c.Source, c.Published, spots, "rolled "); err != nil {
			return nil, err
		}
	}
	if len(s.Parameters) > 0 {
		b.WriteString("parameters:\n")
	}
	for _, p := range s.Parameters {
		fmt.Fprintf(&b, "  - name: %s\n    value: %s\n", quote(p.Name), strconv.FormatFloat(p.Value+0, 'g', -1, 64))
		if p.Unit != "" {
			fmt.Fprintf(&b, "    unit: %s\n", p.Unit)
		}
		if p.Source != "" {
			fmt.Fprintf(&b, "    source: %s\n", quote(p.Source))
		}
	}
	if len(s.Shocks) > 0 {
		var shocks []yaml.MapSlice
		for _, sd := range s.Shocks {
			m := yaml.MapSlice{{Key: "name", Value: sd.Name}, {Key: "base", Value: sd.Base}, {Key: "kind", Value: sd.Kind}}
			keys := make([]string, 0, len(sd.Params))
			for k := range sd.Params {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				m = append(m, yaml.MapItem{Key: k, Value: sd.Params[k]})
			}
			shocks = append(shocks, m)
		}
		body, err := yaml.Marshal(yaml.MapSlice{{Key: "shocks", Value: shocks}})
		if err != nil {
			return nil, err
		}
		b.Write(body)
	}
	if len(s.ShockSets) > 0 {
		sets := yaml.MapSlice{}
		for _, set := range s.ShockSets {
			if set.GOES { // a GOES set starts on its file's own curve and date
				goes := yaml.MapSlice{{Key: "set", Value: set.GOESSet}}
				if !set.GOESStart.IsZero() {
					goes = append(goes, yaml.MapItem{Key: "start_date", Value: set.GOESStart.Format(yamlx.DateLayout)})
				}
				if set.GOESFile != "" {
					goes = append(yaml.MapSlice{{Key: "file", Value: set.GOESFile}}, goes...)
				}
				sets = append(sets, yaml.MapItem{Key: set.Name, Value: yaml.MapSlice{{Key: "goes", Value: goes}}})
				continue
			}
			if set.File != "" { // a scenario file is read as given, never rolled (EF1c)
				sets = append(sets, yaml.MapItem{Key: set.Name, Value: yaml.MapSlice{{Key: "file", Value: set.File}}})
				continue
			}
			fields := yaml.MapSlice{{Key: "curve", Value: set.Curve}}
			if set.Deterministic != "" {
				fields = append(fields, yaml.MapItem{Key: "deterministic", Value: set.Deterministic})
				if set.Definition != "" {
					fields = append(fields, yaml.MapItem{Key: "definition", Value: set.Definition})
				}
			} else {
				fields = append(fields, yaml.MapItem{Key: "shocks", Value: set.Shocks})
				if set.Base {
					fields = append(fields, yaml.MapItem{Key: "base", Value: true})
				}
			}
			sets = append(sets, yaml.MapItem{Key: set.Name, Value: fields})
		}
		body, err := yaml.Marshal(yaml.MapSlice{{Key: "shock_sets", Value: sets}})
		if err != nil {
			return nil, err
		}
		b.Write(body)
	}
	return []byte(b.String()), nil
}

// quote is a name as a YAML double-quoted scalar.
func quote(s string) string { return strconv.Quote(s) }

// writeSpotCurve writes one curve of a snapshot's curves: list, its annual
// effective spots by month term (spots[m], m from 1; spots[0] is not
// written: a curve reads its first tenor's rate before it) with no
// extrapolation block. what names the rates in an error ("rolled ").
func writeSpotCurve(b *strings.Builder, name, source string, published time.Time, spots []float64, what string) error {
	fmt.Fprintf(b, "  - name: %s\n", quote(name))
	if source != "" {
		fmt.Fprintf(b, "    source: %s\n", quote(source))
	}
	if !published.IsZero() {
		fmt.Fprintf(b, "    published: %s\n", published.Format(yamlx.DateLayout))
	}
	b.WriteString("    rates: {type: spot, compounding: annual}\n    values: {")
	for m := 1; m < len(spots); m++ {
		v := spots[m]
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("curve %s: the %s%dm rate is not a finite number", name, what, m)
		}
		if m > 1 {
			b.WriteString(", ")
		}
		fmt.Fprintf(b, "%dm: %s", m, strconv.FormatFloat(v+0, 'g', -1, 64))
	}
	b.WriteString("}\n")
	return nil
}

// SpotCurveFile is a snapshot file of one curve (a close's curves file's
// format): its annual effective spots by month term, spots[m] from m = 1,
// at date. A group's locked-in curve is kept as one (IF2a).
func SpotCurveFile(name, source string, date time.Time, spots []float64) ([]byte, error) {
	var b strings.Builder
	b.WriteString("# One curve, written by actuarigo: do not edit.\n")
	b.WriteString("format_version: 1\n")
	fmt.Fprintf(&b, "valuation_date: %s\ncurves:\n", date.Format(yamlx.DateLayout))
	if err := writeSpotCurve(&b, name, source, time.Time{}, spots, ""); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}
