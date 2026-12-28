package generate

// Deterministic sets: scenarios defined as shifts of the starting curve,
// read from a definition file (data, not code). One generator; ny7 and
// bma_sba are registry aliases that read an embedded definition, and a
// user in another jurisdiction writes a definition file, not Go.
//
// A definition:
//
//	name: "…"
//	source: {document: "…", version: "…", transcribed: "YYYY-MM-DD"}
//	note: "…"
//	floor: {absolute: 0.0, share_of_initial: 0.5}   # optional; both given, the higher binds
//	cap: {absolute: 0.20}                           # optional
//	base: held                                      # held (default) | forward
//	grading: monthly                                # monthly | annual
//	scenarios:
//	  - {number: 1, name: level, steps: []}
//	  - {number: 2, name: "…", steps: [{months: 120, shift_per_year: 0.005}]}
//	  - {number: 4, name: "…", steps: [{shift_immediate: 0.03}]}
//	  - {number: 8, name: "…", steps: [{months: 120, shift_per_year: {1y: -0.0015, 30y: 0.0015}}]}
//
// Shifts are additive in the starting curve's quoted rates (0.005 = 50 bp,
// on par yields for a par curve), applied tenor by tenor. Month 0 is the
// starting curve in every scenario. Steps run one after another from month
// 0: shift_immediate adds its shift at the next month; {months: M,
// shift_per_year: x} adds x a year over M months, x/12 each month (grading
// monthly) or x at each of the step's anniversaries (grading annual, M a
// multiple of 12). After the last step the curve holds. A shift by tenor is
// linear in the term between the tenors it names and flat outside them.
// With base: forward, shifts are added to the forward-rolled starting
// curve each month; after the last step the shift holds, while the base
// continues rolling. The floor and cap apply after the shift, per tenor
// and month.

import (
	"embed"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// defs are the shipped definitions and parameters.
//
//go:embed defs/*.yaml
var defs embed.FS

// aliases are the deterministic generators that read an embedded
// definition (definition: default).
var aliases = map[string]string{
	"ny7":     "defs/ny7.yaml",
	"bma_sba": "defs/bma_sba.yaml",
}

func (c *Config) defaultNY7() bool {
	return c.Generator == "ny7" && c.Deterministic.Definition == "default"
}

// shiftValue is a shift: one number for every tenor, or a number by tenor.
type shiftValue struct {
	all     *float64
	byTenor map[string]float64
}

func (s *shiftValue) UnmarshalYAML(raw []byte) error {
	var x float64
	if err := yamlx.Decode(raw, &x); err == nil {
		s.all = &x
		return nil
	}
	var m map[string]float64
	if err := yamlx.Decode(raw, &m); err != nil {
		return errors.New("a shift must be a number (every tenor) or tenor: number pairs, such as {1y: -0.0015, 30y: 0.0015}")
	}
	s.byTenor = m
	return nil
}

type definitionFile struct {
	Name   *string `yaml:"name"`
	Source *struct {
		Document    *string `yaml:"document"`
		Version     *string `yaml:"version"`
		Transcribed *string `yaml:"transcribed"`
	} `yaml:"source"`
	Note  *string `yaml:"note"`
	Floor *struct {
		Absolute       *float64 `yaml:"absolute" blank:"0" blankclass:"feature"`
		ShareOfInitial *float64 `yaml:"share_of_initial" blank:"0" blankclass:"feature"`
	} `yaml:"floor"`
	Cap *struct {
		Absolute *float64 `yaml:"absolute" blank:"0" blankclass:"feature"`
	} `yaml:"cap"`
	Base      *string `yaml:"base"`
	Grading   *string `yaml:"grading"`
	Scenarios []struct {
		Number *int    `yaml:"number" blank:"0" blankclass:"feature"`
		Name   *string `yaml:"name"`
		Steps  []struct {
			Months         *int        `yaml:"months" blank:"0" blankclass:"feature"`
			ShiftPerYear   *shiftValue `yaml:"shift_per_year"`
			ShiftImmediate *shiftValue `yaml:"shift_immediate"`
		} `yaml:"steps"`
	} `yaml:"scenarios"`
}

// Definition is a checked deterministic set.
type Definition struct {
	Name, Source, Note   string
	FloorAbs, FloorShare *float64
	CapAbs               *float64
	Base                 string // held (default) or forward
	Annual               bool
	Scenarios            []DetScenario
}

// DetScenario is one scenario of a definition.
type DetScenario struct {
	Number int
	Name   string
	Steps  []Step
}

// Step is one step: an immediate shift (Months 0) or a graded one, its
// shift a year (or the immediate shift) at each starting curve tenor.
type Step struct {
	Months int
	Shift  []float64
}

// LoadDefinition reads a definition file (or, for "embed:NAME", an
// embedded one) against the starting curve's tenors.
func LoadDefinition(path string, tenors []scenarios.Tenor) (*Definition, error) {
	var f definitionFile
	if name, ok := cutPrefix(path, "embed:"); ok {
		raw, err := defs.ReadFile(name)
		if err != nil {
			return nil, err
		}
		if _, err := yamlx.Parse(raw, name, &f); err != nil {
			return nil, err
		}
	} else if _, err := yamlx.Load(path, &f); err != nil {
		return nil, err
	}
	d, err := checkDefinition(f, tenors)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return d, nil
}

func cutPrefix(s, p string) (string, bool) {
	if len(s) >= len(p) && s[:len(p)] == p {
		return s[len(p):], true
	}
	return s, false
}

func checkDefinition(f definitionFile, tenors []scenarios.Tenor) (*Definition, error) {
	d := &Definition{Base: "held"}
	var baseErr error
	if f.Base != nil {
		d.Base, baseErr = yamlx.Choice("base", *f.Base, "held", "forward")
	}
	var errs []error
	errs = append(errs, baseErr)
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if f.Name == nil {
		errs = append(errs, yamlx.Missing("name"))
	} else {
		d.Name = *f.Name
	}
	if s := f.Source; s != nil {
		parts := []string{}
		for _, p := range []*string{s.Document, s.Version} {
			if p != nil {
				parts = append(parts, *p)
			}
		}
		if s.Transcribed != nil {
			parts = append(parts, "transcribed "+*s.Transcribed)
		}
		d.Source = fmt.Sprint(joinNonEmpty(parts, ", "))
	}
	if f.Note != nil {
		d.Note = *f.Note
	}
	if fl := f.Floor; fl != nil {
		d.FloorAbs, d.FloorShare = fl.Absolute, fl.ShareOfInitial
		if fl.ShareOfInitial != nil {
			errs = append(errs, yamlx.NonNegative("floor.share_of_initial", *fl.ShareOfInitial))
		}
	}
	if cp := f.Cap; cp != nil {
		d.CapAbs = cp.Absolute
	}
	if f.Grading == nil {
		errs = append(errs, yamlx.Missing("grading", "monthly or annual"))
	} else {
		g, err := yamlx.Choice("grading", *f.Grading, "monthly", "annual")
		errs = append(errs, err)
		d.Annual = g == "annual"
	}
	if len(f.Scenarios) == 0 {
		errs = append(errs, yamlx.Missing("scenarios", "at least one"))
	}
	for i, s := range f.Scenarios {
		key := fmt.Sprintf("scenarios[%d]", i)
		sc := DetScenario{Number: i + 1}
		if s.Number == nil || *s.Number != i+1 {
			add("%s: number must be %d (scenarios are numbered 1, 2, ... in order)", key, i+1)
		}
		if s.Name != nil {
			sc.Name = *s.Name
		}
		if s.Steps == nil {
			add("%s: %w", key, yamlx.Missing("steps", "use [] for the level scenario"))
		}
		for j, st := range s.Steps {
			skey := fmt.Sprintf("%s.steps[%d]", key, j)
			switch {
			case st.ShiftImmediate != nil && st.ShiftPerYear == nil && st.Months == nil:
				v, err := shiftAt(*st.ShiftImmediate, tenors)
				if err != nil {
					add("%s.shift_immediate: %w", skey, err)
				}
				sc.Steps = append(sc.Steps, Step{Shift: v})
			case st.ShiftPerYear != nil && st.ShiftImmediate == nil && st.Months != nil:
				if *st.Months < 1 {
					add("%s.months %d must be 1 or more", skey, *st.Months)
				} else if *st.Months > yamlx.MaxMonths {
					errs = append(errs, yamlx.OverLimit(skey+".months", *st.Months, yamlx.MaxMonths, "a projection runs at most that many months"))
				} else if d.Annual && *st.Months%12 != 0 {
					add("%s.months %d must be a multiple of 12 with grading: annual", skey, *st.Months)
				}
				v, err := shiftAt(*st.ShiftPerYear, tenors)
				if err != nil {
					add("%s.shift_per_year: %w", skey, err)
				}
				sc.Steps = append(sc.Steps, Step{Months: *st.Months, Shift: v})
			default:
				add("%s: give either shift_immediate, or months with shift_per_year", skey)
			}
		}
		d.Scenarios = append(d.Scenarios, sc)
	}
	if len(d.Scenarios) > yamlx.MaxScenarios {
		errs = append(errs, yamlx.OverLimit("scenarios", len(d.Scenarios), yamlx.MaxScenarios, "define fewer scenarios"))
	}
	return d, errors.Join(errs...)
}

func joinNonEmpty(parts []string, sep string) string {
	out := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		if out != "" {
			out += sep
		}
		out += p
	}
	return out
}

// shiftAt is a shift at each tenor: one number for all, or a shift by
// tenor, linear in the term between the tenors it names and flat outside.
func shiftAt(s shiftValue, tenors []scenarios.Tenor) ([]float64, error) {
	out := make([]float64, len(tenors))
	if s.all != nil {
		for i := range out {
			out[i] = *s.all
		}
		return out, nil
	}
	if len(s.byTenor) == 0 {
		return nil, errors.New("give at least one tenor's shift")
	}
	var at []scenarios.Tenor
	var vals []float64
	type pt struct {
		t scenarios.Tenor
		v float64
	}
	var pts []pt
	for label, v := range s.byTenor {
		t, err := scenarios.ParseTenor(label)
		if err != nil {
			return nil, err
		}
		pts = append(pts, pt{t, v})
	}
	slices.SortFunc(pts, func(a, b pt) int { return a.t.Months - b.t.Months })
	for i, p := range pts {
		if i > 0 && p.t.Months == pts[i-1].t.Months {
			return nil, scenarios.SameTerm(pts[i-1].t, p.t)
		}
		at, vals = append(at, p.t), append(vals, p.v)
	}
	for i, t := range tenors {
		out[i] = scenarios.Interpolate(at, vals, t.Months)
	}
	return out, nil
}

type deterministicGen struct {
	c    *Config
	def  *Definition
	name string
	disc []float64 // populated only for a forward base
}

func newDeterministic(c *Config) (Generator, error) {
	if c.Generator == "bma_sba" && c.Curve.Rates.Type == scenarios.RatePar {
		return nil, fmt.Errorf("generator bma_sba: starting_curve must quote spot rates, not par yields (Schedule XXVI para 28(8))")
	}
	path := c.Deterministic.Definition
	if path == "default" {
		path = "embed:" + aliases[c.Generator]
	}
	d, err := LoadDefinition(path, c.Curve.Tenors)
	if err != nil {
		return nil, err
	}
	g := &deterministicGen{c: c, def: d, name: c.Generator}
	if d.Base == "forward" {
		g.disc, err = c.startDiscounts()
		if err != nil {
			return nil, fmt.Errorf("starting_curve: %w", err)
		}
	}
	return g, nil
}

func (g *deterministicGen) Name() string { return g.name }

func (g *deterministicGen) Plan() Plan {
	note := g.def.Name
	if g.def.Source != "" {
		note += " (" + g.def.Source + ")"
	}
	// Keep legacy held-set headers unchanged; shipped sets carry
	// their definition's limitations alongside its source.
	if g.def.Note != "" && (g.def.Base == "forward" || g.name == "bma_sba" || g.c.defaultNY7()) {
		note += "; " + g.def.Note
	}
	names := make([]string, len(g.def.Scenarios))
	for i, scenario := range g.def.Scenarios {
		names[i] = scenario.Name
	}
	return Plan{
		ScenarioNames: names,
		Generator:     g.name,
		Scenarios:     len(g.def.Scenarios),
		Months:        g.c.Months,
		Tenors:        g.c.Curve.Tenors,
		Rates:         g.c.Curve.Rates,
		Indices:       g.c.Deterministic.EquityIndices,
		Note:          note,
	}
}

func (g *deterministicGen) Generate(k int, out *ScenarioBuf) error {
	cur := slices.Clone(g.c.Curve.Values) // the curve before the bounds
	// The shipped NY7 steps are whole basis points per year. Keep
	// their shifts in twelfths of a basis point until emission so
	// reversals cancel exactly, including at a zero quote.
	const bpMonths = 10000 * 12
	ny7 := g.c.defaultNY7()
	if g.disc != nil || ny7 {
		clear(cur) // accumulate shifts separately from the starting quotes
	}
	month := 0
	emit := func(m int) error {
		for j, v := range cur {
			if ny7 {
				v = g.c.Curve.Values[j] + v/bpMonths
			} else if g.disc != nil {
				v += quote(g.c.Curve.Rates, g.c.Curve.Tenors[j].Months, scenarios.ForwardCurve(g.disc, m))
				if err := checkFinite(v, fmt.Sprintf("month %d %s rate", m, g.c.Curve.Tenors[j].Label)); err != nil {
					return err
				}
			}
			out.Rates[m][j] = g.bound(j, v)
			if ny7 {
				if err := yamlx.AboveMinusOne(g.c.Curve.Tenors[j].Label, v); err != nil {
					return fmt.Errorf("ny7 scenario %d month %d: %w", k, m, err)
				}
			}
		}
		if ny7 && g.c.Curve.Rates.Type == scenarios.RatePar {
			if _, err := scenarios.AnnualSpots(g.c.Curve.Tenors, out.Rates[m], g.c.Curve.Rates); err != nil {
				return fmt.Errorf("ny7 scenario %d month %d: %w", k, m, err)
			}
		}
		return nil
	}
	start := g.c.Curve.Values
	if g.disc != nil {
		start = g.c.startQuotes(g.disc)
	}
	copy(out.Rates[0], start) // month 0 is the starting curve, unbounded
	for _, st := range g.def.Scenarios[k-1].Steps {
		if month >= g.c.Months {
			break
		}
		if st.Months == 0 {
			for j := range cur {
				if ny7 {
					cur[j] += st.Shift[j] * bpMonths
				} else {
					cur[j] += st.Shift[j]
				}
			}
			continue // applies from the next month written
		}
		for i := 1; i <= st.Months && month < g.c.Months; i++ {
			month++
			for j := range cur {
				if ny7 {
					cur[j] += st.Shift[j] * 10000
				} else if g.def.Annual {
					if i%12 == 0 {
						cur[j] += st.Shift[j]
					}
				} else {
					cur[j] += st.Shift[j] / 12
				}
			}
			if err := emit(month); err != nil {
				return err
			}
		}
	}
	for month < g.c.Months {
		month++
		if err := emit(month); err != nil {
			return err
		}
	}
	if out.Levels != nil {
		r := g.c.Deterministic.EquityReturn
		for t := range out.Levels {
			lv := math.Pow(1+r, float64(t)/12)
			for j := range out.Levels[t] {
				out.Levels[t][j] = lv
			}
		}
	}
	return nil
}

// bound applies the floor and cap at tenor j.
func (g *deterministicGen) bound(j int, v float64) float64 {
	d := g.def
	if d.FloorAbs != nil || d.FloorShare != nil {
		fl := math.Inf(-1)
		if d.FloorAbs != nil {
			fl = *d.FloorAbs
		}
		if d.FloorShare != nil {
			fl = max(fl, *d.FloorShare*g.c.Curve.Values[j])
		}
		v = max(v, fl)
	}
	if d.CapAbs != nil {
		v = min(v, *d.CapAbs)
	}
	return v
}
