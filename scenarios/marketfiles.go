package scenarios

// Scenario files from a market data snapshot (VB01_2d): the curves and
// shocks a period needs, written as one interest rate scenario file (a
// layout YAML and its CSV, the shape LoadInterestRates reads) with one
// scenario per name. The values are annual effective spot rates at every
// tenor of the input curves plus yearly tenors beyond the last, so the
// engine reads them as it reads any scenario file (linear between tenors).
// The files carry no date or version, so the same inputs give the same
// bytes (they are stored by hash).

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// RollForwardMode is SetOptions.Roll's value for "month t holds the forward
// curve at t".
const RollForwardMode = "forward"

// SetOptions are WriteScenarioSet's optional arguments.
type SetOptions struct {
	Name string // the files' base name; default "scenarios"
	Roll string // "" holds each curve constant across months; "forward" rolls it
}

// ScenarioSet is what WriteScenarioSet wrote.
type ScenarioSet struct {
	Layout, Data string   // the two files
	Tenors       []Tenor  // the tenors written
	Scenarios    []string // scenario k is Scenarios[k−1]
}

// WriteScenarioSet writes one interest scenario file into dir, one scenario
// per name in the order given. Its tenors are the union of the named curves'
// own tenors, each the built spot (shock applied) at that tenor; no tenor is
// derived from the horizon (VB01_13a). A name is a shock of the snapshot
// (its base curve shocked) or a curve. Each scenario holds its curve
// constant across months: it writes month 0's row only, and the reader
// repeats the last month given. With opt.Roll "forward" it writes a row per
// month 0 to horizonMonths, month t holding the forward curve at t (a curve
// without extrapolation rolls on its last one-month forward, the forward
// generator's rule).
func WriteScenarioSet(s *Snapshot, names []string, horizonMonths int, dir string, opt SetOptions) (*ScenarioSet, error) {
	switch {
	case len(names) == 0:
		return nil, errors.New("name at least one curve or shock")
	case len(names) > yamlx.MaxScenarios:
		return nil, yamlx.OverLimit("scenarios", len(names), yamlx.MaxScenarios, "write fewer")
	case horizonMonths < 0:
		return nil, errors.New("horizon_months must not be negative")
	case horizonMonths > yamlx.MaxMonths:
		return nil, yamlx.OverLimit("horizon_months", horizonMonths, yamlx.MaxMonths, "a projection runs at most 150 years")
	case opt.Roll != "" && opt.Roll != RollForwardMode:
		return nil, yamlx.ChoiceError("roll", opt.Roll, RollForwardMode)
	}
	base := opt.Name
	if base == "" {
		base = "scenarios"
	}
	// the tenors: the union of the curves' own
	type src struct {
		curve *NamedCurve
		shock *ShockDef
	}
	srcs := make([]src, len(names))
	var tenorMonths []int
	for i, n := range names {
		sd, shockErr := s.shock(n)
		c, curveErr := s.Curve(n)
		switch {
		case shockErr == nil && curveErr == nil:
			return nil, fmt.Errorf("%q names both a curve and a shock", n)
		case shockErr == nil:
			bc, err := s.Curve(sd.Base)
			if err != nil {
				return nil, err
			}
			srcs[i] = src{bc, &sd}
			c = bc
		case curveErr == nil:
			srcs[i] = src{c, nil}
		default:
			return nil, fmt.Errorf("%q is neither a curve nor a shock of the snapshot", n)
		}
		for _, t := range c.Tenors {
			if !slices.Contains(tenorMonths, t.Months) {
				tenorMonths = append(tenorMonths, t.Months)
			}
		}
	}
	slices.Sort(tenorMonths)
	maxTerm := tenorMonths[len(tenorMonths)-1]
	need := maxTerm
	if opt.Roll == RollForwardMode {
		need += horizonMonths
	}
	if maxTerm > yamlx.MaxMonths {
		return nil, yamlx.OverLimit("tenor", maxTerm, yamlx.MaxMonths, "a curve runs at most 150 years")
	}
	tenors := make([]Tenor, len(tenorMonths))
	for i, m := range tenorMonths {
		if m%12 == 0 {
			tenors[i] = Tenor{Label: strconv.Itoa(m/12) + "y", Months: m}
		} else {
			tenors[i] = Tenor{Label: strconv.Itoa(m) + "m", Months: m}
		}
	}

	var b strings.Builder
	b.WriteString("scenario,time")
	for _, t := range tenors {
		b.WriteString("," + t.Label)
	}
	b.WriteString("\n")
	for k, sc := range srcs {
		var spots []float64
		var err error
		tail := flatSpot
		if opt.Roll == RollForwardMode {
			tail = flatForward
		}
		if sc.shock != nil {
			spots, _, err = s.shocked(*sc.shock, need, tail)
		} else {
			spots, err = sc.curve.build(nil, need, tail)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", names[k], err)
		}
		var d []float64
		if opt.Roll == RollForwardMode {
			d = Discounts(spots, need)
		}
		last := 0 // held level: month 0, repeated by the reader
		if d != nil {
			last = horizonMonths
		}
		for t := 0; t <= last; t++ {
			fmt.Fprintf(&b, "%d,%d", k+1, t)
			for _, tn := range tenors {
				var v float64
				if d != nil {
					v = math.Pow(d[t+tn.Months]/d[t], -12/float64(tn.Months)) - 1
				} else {
					v = spots[tn.Months]
				}
				if math.IsNaN(v) || math.IsInf(v, 0) {
					return nil, fmt.Errorf("%s: month %d %s rate is not a finite number", names[k], t, tn.Label)
				}
				b.WriteString("," + strconv.FormatFloat(v+0, 'g', -1, 64))
			}
			b.WriteString("\n")
		}
	}

	var l strings.Builder
	l.WriteString("# Interest rate scenarios written from a market data snapshot: do not edit.\n")
	fmt.Fprintf(&l, "# snapshot valuation date: %s\n", s.ValuationDate.Format(yamlx.DateLayout))
	fmt.Fprintf(&l, "# scenarios: %s\n", strings.Join(names, ", "))
	if opt.Roll == RollForwardMode {
		l.WriteString("# month t holds the forward curve at t\n")
	} else {
		l.WriteString("# each curve is constant across months\n")
	}
	fmt.Fprintf(&l, "name: %q\n", base)
	fmt.Fprintf(&l, "file:\n  path: %s.csv\n", base)
	l.WriteString("scenario: {column: scenario}\ntime: {column: time}\n")
	l.WriteString("rates: {type: spot, compounding: annual}\ntenors:\n")
	for _, t := range tenors {
		fmt.Fprintf(&l, "  - {tenor: %s, column: %s}\n", t.Label, t.Label)
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	set := &ScenarioSet{Layout: filepath.Join(dir, base+".yaml"), Data: filepath.Join(dir, base+".csv"), Tenors: tenors, Scenarios: slices.Clone(names)}
	if err := yamlx.WriteFileAtomic(set.Data, []byte(b.String()), 0o644); err != nil {
		return nil, err
	}
	if err := yamlx.WriteFileAtomic(set.Layout, []byte(l.String()), 0o644); err != nil {
		os.Remove(set.Data)
		return nil, err
	}
	if _, err := LoadInterestRates(set.Layout); err != nil {
		os.Remove(set.Layout)
		os.Remove(set.Data)
		return nil, fmt.Errorf("the written scenario file does not load: %w", err)
	}
	return set, nil
}

// setHeading is the first line of a layout WriteScenarioSet writes.
const setHeading = "# Interest rate scenarios written from a market data snapshot: do not edit."

// SetHeader is what a scenario file WriteScenarioSet wrote says of itself
// in its layout's comment lines: the snapshot's valuation date, the curves
// and shocks by scenario, and the roll (SetOptions.Roll).
type SetHeader struct {
	Date  string
	Names []string
	Roll  string
}

// ReadSetHeader reads a scenario layout's header: ok when WriteScenarioSet
// wrote it (its first line and the date, scenarios and roll lines after),
// false for any other file (a scenario file the user gave).
func ReadSetHeader(layout []byte) (SetHeader, bool) {
	lines := strings.Split(strings.ReplaceAll(string(layout), "\r\n", "\n"), "\n")
	if len(lines) < 4 || lines[0] != setHeading {
		return SetHeader{}, false
	}
	var h SetHeader
	date, ok1 := strings.CutPrefix(lines[1], "# snapshot valuation date: ")
	names, ok2 := strings.CutPrefix(lines[2], "# scenarios: ")
	switch lines[3] {
	case "# month t holds the forward curve at t":
		h.Roll = RollForwardMode
	case "# each curve is constant across months":
	default:
		return SetHeader{}, false
	}
	if !ok1 || !ok2 || names == "" {
		return SetHeader{}, false
	}
	h.Date, h.Names = date, strings.Split(names, ", ")
	return h, true
}
