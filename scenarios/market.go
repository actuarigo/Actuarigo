package scenarios

// The market data snapshot: one dated file of every market input a period
// needs for one valuation date (named curves by source, published scalar
// parameters, and the definitions of prescribed shocks). It is the user's
// input; nothing here ships values. A curve is read as the generators'
// starting curve (startcurve.go). Shocks are validated for their kind only;
// the curve builder generates them (VB01_2d).

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// MarketPathKeys are the snapshot's keys whose values are files.
var MarketPathKeys = []string{"curves[].file"}

// ParameterUnits are the units a parameter may carry (read-back only).
var ParameterUnits = []string{"rate", "ratio", "amount", "years"}

// ShockKinds are the kinds of shock a snapshot may define; parseShock
// (shock.go) checks each kind's own keys.
var ShockKinds = []string{"parallel", "by_tenor", "twist"}

// NamedCurve is a snapshot's curve.
type NamedCurve struct {
	Name      string
	Source    string
	Published time.Time // zero when not given
	StartingCurve
	Extrapolation *Extrapolation // nil: flat beyond the last tenor, as today
}

// Parameter is a published scalar.
type Parameter struct {
	Name   string
	Value  float64
	Unit   string
	Source string
}

// ShockDef is a shock's definition: its name, the curve it shocks, its kind
// and the kind's own keys (Params, unchecked here).
type ShockDef struct {
	Name   string
	Base   string
	Kind   string
	Params map[string]any
}

// DeterministicAliases are the deterministic generators a shock set's
// deterministic: may name instead of a definition file (the aliases of
// scenarios/generate, deterministic.go; TestDeterministicAliases).
var DeterministicAliases = []string{"bma_sba", "ny7"}

// GOESSets are the kinds of published GOES file a shock set's goes: and
// the generator goes_import read (scenarios/generate, goes.go): the
// stochastic set, the 16 exclusion-test scenarios (VM-20 App1.F), and
// scenario 12 (VM-20 7.G.1), alone or of an exclusion-test file.
var GOESSets = []string{"stochastic", "exclusion_test", "scenario_12"}

// GOESSetLabels are the kinds in words, declared once: the schema's choices
// for a goes_import config's set, and the scenarios' names
// (GOESScenarioName).
var GOESSetLabels = map[string]string{
	"stochastic":     "Stochastic set",
	"exclusion_test": "The 16 exclusion-test scenarios",
	"scenario_12":    "Scenario 12 (deterministic reserve)",
}

// GOESScenarioName is a GOES scenario's name in the kind's label, by its
// published number: "GOES scenario 9 of the 16 exclusion-test scenarios",
// "GOES scenario 12 (deterministic reserve)".
func GOESScenarioName(set string, n int) string {
	label := GOESSetLabels[set]
	lower := strings.ToLower(label[:1]) + label[1:]
	if set == "scenario_12" {
		return "GOES " + lower
	}
	if !strings.HasPrefix(lower, "the ") {
		lower = "the " + lower
	}
	return fmt.Sprintf("GOES scenario %d of %s", n, lower)
}

// GOESReservedSets are the shock-set names reserved for the US series
// (US1a §4), each a GOES set of one kind: a set of the name must be it.
var GOESReservedSets = map[string]string{
	"vm20_stochastic":    "stochastic",
	"vm20_exclusion":     "exclusion_test",
	"vm20_deterministic": "scenario_12",
}

// ShockSet is a named group of scenarios (VB01_12f): static shocks on one
// curve, each held level (Shocks, with the held-level curve first when
// Base), or a deterministic graded set run from the curve by the
// generators' deterministic engine (Deterministic: an alias, or a
// definition file's path; Definition: the user's file for an alias), or a
// published GOES file imported (GOESFile, of kind GOESSet), which starts on
// the file's own curve and date (no Curve), or a scenario file the user
// gives (File, EF1c: an interest scenario description file, the one a
// projection's scenarios name; its scenarios are the set as given, in the
// file's order, never rolled or shifted; no Curve).
type ShockSet struct {
	Name          string
	Curve         string
	Shocks        []string
	Base          bool
	Deterministic string
	Definition    string
	GOES          bool   // a GOES set (goes:, or a reserved name alone)
	GOESFile      string // "": no file behind it (a plan naming it is a requirement)
	GOESSet       string
	File          string // a scenario file's description (file:); "" for the other kinds
	// GOESStart is the typed start date (goes.start_date); zero: the date
	// in the file's name.
	GOESStart time.Time
}

// Scenarios are a static set's names in scenario order: the curve when
// Base, then its shocks (WriteScenarioSet's names).
func (s *ShockSet) Scenarios() []string {
	var out []string
	if s.Base {
		out = append(out, s.Curve)
	}
	return append(out, s.Shocks...)
}

// Snapshot is a checked market data snapshot.
type Snapshot struct {
	ValuationDate time.Time
	Curves        []NamedCurve
	Parameters    []Parameter
	Shocks        []ShockDef
	ShockSets     []ShockSet // by name
	SHA256        string     // of the merged file (the chain it extends), with each linked curve file's bytes
	Files         []string   // the YAML files read, then the curve CSVs
}

type snapshotFile struct {
	ValuationDate *string                 `yaml:"valuation_date"`
	Curves        []snapshotCurve         `yaml:"curves"`
	Parameters    []snapshotParam         `yaml:"parameters"`
	Shocks        []map[string]any        `yaml:"shocks"`
	ShockSets     map[string]shockSetFile `yaml:"shock_sets"`
}

type shockSetFile struct {
	Curve         *string      `yaml:"curve"`
	Shocks        []string     `yaml:"shocks"`
	Base          *bool        `yaml:"base"`
	Deterministic *string      `yaml:"deterministic"`
	Definition    *string      `yaml:"definition"`
	GOES          *goesSetFile `yaml:"goes"`
	File          *string      `yaml:"file"`
}

// goesSetFile is a shock set's goes: block. Blank file: no file behind the
// set; blank set: the reserved name's kind, else stochastic; blank
// start_date: the eight-digit date in the file's name.
type goesSetFile struct {
	File      *string `yaml:"file"`
	Set       *string `yaml:"set"`
	StartDate *string `yaml:"start_date"`
}

type snapshotCurve struct {
	Name      *string            `yaml:"name"`
	Source    *string            `yaml:"source"`
	Published *string            `yaml:"published"`
	Rates     *RatesBlock        `yaml:"rates"`
	Values    map[string]float64 `yaml:"values" blank:"0" blankclass:"rate"`
	File      *string            `yaml:"file"`

	Extrapolation *struct {
		Method               *string  `yaml:"method"`
		LastLiquidPoint      *string  `yaml:"last_liquid_point"`
		UltimateForwardRate  *float64 `yaml:"ultimate_forward_rate" blank:"0" blankclass:"rate"`
		ConvergencePoint     *string  `yaml:"convergence_point"`
		ConvergenceTolerance *float64 `yaml:"convergence_tolerance" blank:"0" blankclass:"feature"`
	} `yaml:"extrapolation"`
}

type snapshotParam struct {
	Name   *string  `yaml:"name"`
	Value  *float64 `yaml:"value" blank:"0" blankclass:"feature"`
	Unit   *string  `yaml:"unit"`
	Source *string  `yaml:"source"`
}

// linkedSHA256 is the snapshot's identity: the merged file's hash, folded
// with the bytes of each curve file it links, in key order, so a curve
// file revised under the same name is a different snapshot. A snapshot
// that links no file keeps the merged file's hash.
func linkedSHA256(merged string, paths []yamlx.PathValue) (string, error) {
	if len(paths) == 0 {
		return merged, nil
	}
	h := sha256.New()
	fmt.Fprintf(h, "snapshot %s\n", merged)
	for _, p := range paths {
		body, err := yamlx.ReadFile(p.Path)
		if err != nil {
			return "", fmt.Errorf("%s: %w", p.Key, err)
		}
		sum := sha256.Sum256(body)
		fmt.Fprintf(h, "%s %s\n", p.Key, hex.EncodeToString(sum[:]))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// MarketFileShape is the snapshot file's struct, for the GUI's schema.
func MarketFileShape() any { return snapshotFile{} }

// LoadSnapshot reads and checks a market data snapshot. Errors are joined,
// each naming its key.
func LoadSnapshot(path string) (*Snapshot, error) { return loadSnapshot(path, false) }

// LoadSnapshotAsRun is LoadSnapshot for a past close's own copy, which
// nobody can put right once the close is signed: two shock sets whose names
// share result files, refused since 0.3.1, are read as that close read them.
func LoadSnapshotAsRun(path string) (*Snapshot, error) { return loadSnapshot(path, true) }

func loadSnapshot(path string, asRun bool) (*Snapshot, error) {
	var f snapshotFile
	l, err := yamlx.LoadWith(path, yamlx.Options{PathKeys: MarketPathKeys}, &f)
	if err != nil {
		return nil, err
	}
	s := &Snapshot{SHA256: l.SHA256, Files: slices.Clone(l.Sources)}
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if f.ValuationDate == nil {
		add("%w", yamlx.Missing("valuation_date", "YYYY-MM-DD, a month-end"))
	} else if d, err := yamlx.ParseDate(*f.ValuationDate); err != nil {
		add("valuation_date: %w", err)
	} else if err := yamlx.MonthEnd("valuation_date", d); err != nil {
		errs = append(errs, err)
	} else {
		s.ValuationDate = d
	}

	seen := map[string]bool{}
	for i, c := range f.Curves {
		where := fmt.Sprintf("curves[%d]", i)
		nc := NamedCurve{}
		if c.Name == nil || *c.Name == "" {
			add("%s: %w", where, yamlx.Missing("name"))
		} else {
			nc.Name = *c.Name
			where = fmt.Sprintf("curves[%d] %s", i, nc.Name)
			if seen[nc.Name] {
				add("%s: curve name %q is used twice", where, nc.Name)
			}
			seen[nc.Name] = true
		}
		if c.Source != nil {
			nc.Source = *c.Source
		}
		if c.Published != nil {
			if d, err := yamlx.ParseDate(*c.Published); err != nil {
				add("%s: published: %w", where, err)
			} else {
				nc.Published = d
			}
		}
		sc, err := ReadStartingCurve(c.Values, c.File, c.Rates, path)
		if err != nil {
			add("%s: %w", where, err)
		}
		nc.StartingCurve = sc
		if c.Extrapolation != nil && err == nil {
			ex, err := readExtrapolation(sc, c.Extrapolation.Method, c.Extrapolation.LastLiquidPoint, c.Extrapolation.UltimateForwardRate, c.Extrapolation.ConvergencePoint, c.Extrapolation.ConvergenceTolerance)
			if err != nil {
				add("%s: extrapolation: %w", where, err)
			}
			nc.Extrapolation = ex
		}
		s.Curves = append(s.Curves, nc)
	}
	for _, p := range l.Paths {
		if !slices.Contains(s.Files, p.Path) {
			s.Files = append(s.Files, p.Path)
		}
	}
	if len(errs) == 0 { // a curve file that cannot be read is already said
		if sum, err := linkedSHA256(l.SHA256, l.Paths); err != nil {
			errs = append(errs, err)
		} else {
			s.SHA256 = sum
		}
	}

	seen = map[string]bool{}
	for i, p := range f.Parameters {
		where := fmt.Sprintf("parameters[%d]", i)
		var np Parameter
		if p.Name == nil || *p.Name == "" {
			add("%s: %w", where, yamlx.Missing("name"))
		} else {
			np.Name = *p.Name
			where = fmt.Sprintf("parameters[%d] %s", i, np.Name)
			if seen[np.Name] {
				add("%s: parameter name %q is used twice", where, np.Name)
			}
			seen[np.Name] = true
		}
		if p.Value == nil {
			add("%s: %w", where, yamlx.Missing("value"))
		} else if math.IsNaN(*p.Value) || math.IsInf(*p.Value, 0) {
			add("%s: value is not a finite number", where)
		} else {
			np.Value = *p.Value
		}
		if p.Unit != nil {
			if !slices.Contains(ParameterUnits, *p.Unit) {
				errs = append(errs, fmt.Errorf("%s: %w", where, yamlx.ChoiceError("unit", *p.Unit, ParameterUnits...)))
			}
			np.Unit = *p.Unit
		}
		if p.Source != nil {
			np.Source = *p.Source
		}
		s.Parameters = append(s.Parameters, np)
	}

	seen = map[string]bool{}
	for i, m := range f.Shocks {
		where := fmt.Sprintf("shocks[%d]", i)
		sd := ShockDef{Params: map[string]any{}}
		str := func(key string) string {
			v, ok := m[key]
			if !ok {
				add("%s: %w", where, yamlx.Missing(key))
				return ""
			}
			x, ok := v.(string)
			if !ok || x == "" {
				add("%s: %s must be a name", where, key)
			}
			return x
		}
		sd.Name = str("name")
		if sd.Name != "" {
			where = fmt.Sprintf("shocks[%d] %s", i, sd.Name)
			if seen[sd.Name] {
				add("%s: shock name %q is used twice", where, sd.Name)
			}
			seen[sd.Name] = true
		}
		sd.Base = str("base")
		sd.Kind = str("kind")
		if sd.Base != "" {
			if _, err := s.Curve(sd.Base); err != nil {
				add("%s: base: %w", where, err)
			}
		}
		if sd.Kind != "" && !slices.Contains(ShockKinds, sd.Kind) {
			errs = append(errs, fmt.Errorf("%s: %w", where, yamlx.ChoiceError("kind", sd.Kind, ShockKinds...)))
		}
		for k, v := range m {
			if k != "name" && k != "base" && k != "kind" {
				sd.Params[k] = v
			}
		}
		if sd.Kind != "" && slices.Contains(ShockKinds, sd.Kind) {
			if _, err := parseShock(sd); err != nil {
				add("%s: %w", where, err)
			}
		}
		s.Shocks = append(s.Shocks, sd)
	}
	errs = append(errs, s.readShockSets(f.ShockSets, path, asRun)...)
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// ReservedShockSet is the shock-set name a plan reads as <step>.shocks
// (the snapshot step's shocks: set, or every shock): no set may take it
// (VB01_13b), or it would silently replace that meaning.
const ReservedShockSet = "shocks"

// readShockSets checks shock_sets: every curve and shock named exists (a
// shock on the set's curve), each set has exactly one of shocks and
// deterministic, no set is named as a curve or a shock is, and none is
// named shocks (ReservedShockSet). A definition
// file is relative to the snapshot file.
func (s *Snapshot) readShockSets(sets map[string]shockSetFile, path string, asRun bool) []error {
	var errs []error
	names := make([]string, 0, len(sets))
	for n := range sets {
		names = append(names, n)
	}
	slices.Sort(names)
	files := yamlx.FileNames{} // a close names a set's result files by it
	for _, n := range names {
		f := sets[n]
		where := "shock_sets." + n
		add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(where+": "+format, a...)) }
		set := ShockSet{Name: n, Base: true}
		if n == "" {
			add("a shock set needs a name")
		}
		if err := files.Take("shock set", n, "result files"); err != nil && !asRun {
			add("%w", err)
		}
		if n == ReservedShockSet {
			add("%q is reserved: a plan's <step>.shocks names the snapshot step's shocks: set (or every shock); give the set another name", n)
		}
		if _, err := s.Curve(n); err == nil {
			add("the name %q is also a curve's: give the set another name", n)
		}
		if _, err := s.shock(n); err == nil {
			add("the name %q is also a shock's: give the set another name", n)
		}
		reserved, isReserved := GOESReservedSets[n]
		if f.File != nil {
			// A scenario file (EF1c): the file's scenarios as given. Blank:
			// no file, so there is no set of this name here.
			if f.GOES != nil || f.Shocks != nil || f.Deterministic != nil || f.Definition != nil || f.Base != nil || f.Curve != nil {
				add("give file alone: a scenario file's scenarios are read as given, with no curve, shocks, deterministic set or GOES file beside it")
			}
			if isReserved {
				add("%q is kept for the GOES %s set: give goes: {file: <the published file>} (its set is %s)", n, reserved, reserved)
			}
			if *f.File == "" {
				continue
			}
			set.File, set.Base = yamlx.Rel(path, *f.File), false
			// The description and, when it reads, the data file it names
			// are the snapshot's files (a close holds them); one that does
			// not read is said where the set is run.
			named := []string{set.File}
			if data, err := InterestDataFile(set.File); err == nil {
				named = append(named, data)
			}
			for _, p := range named {
				if !slices.Contains(s.Files, p) {
					s.Files = append(s.Files, p)
				}
			}
			s.ShockSets = append(s.ShockSets, set)
			continue
		}
		goes := f.GOES
		if isReserved && goes == nil && f.Shocks == nil && f.Deterministic == nil {
			// A reserved name with nothing else is its GOES set, no file yet.
			goes = &goesSetFile{}
		}
		if isReserved && (goes == nil || goes.Set != nil && *goes.Set != "" && *goes.Set != reserved) {
			add("%q is kept for the GOES %s set: give goes: {file: <the published file>} (its set is %s)", n, reserved, reserved)
		}
		if goes != nil {
			set.GOES = true
			if f.Shocks != nil || f.Deterministic != nil || f.Definition != nil || f.Base != nil {
				add("give goes alone: a GOES set is the published file's scenarios, not shocks or a deterministic set")
			}
			if f.Curve != nil {
				add("curve is not for a GOES set: it starts on the file's own curve; remove it")
			}
			// Blank file: the set has no file behind it, and a plan naming
			// it gets the requirement naming the set (US1a §4).
			if goes.File != nil && *goes.File != "" {
				set.GOESFile = yamlx.Rel(path, *goes.File)
				if !slices.Contains(s.Files, set.GOESFile) {
					s.Files = append(s.Files, set.GOESFile)
				}
			}
			// Blank set: a reserved name's kind, else the stochastic set.
			set.GOESSet = GOESSets[0]
			if isReserved {
				set.GOESSet = reserved
			}
			if goes.Set != nil && *goes.Set != "" {
				if !slices.Contains(GOESSets, *goes.Set) {
					add("goes: %w", yamlx.ChoiceError("set", *goes.Set, GOESSets...))
				} else {
					set.GOESSet = *goes.Set
				}
			}
			// Blank start date: the date in the file's name.
			if goes.StartDate != nil && *goes.StartDate != "" {
				if d, err := yamlx.ParseDate(*goes.StartDate); err != nil {
					add("goes: start_date %q must be a date YYYY-MM-DD", *goes.StartDate)
				} else {
					set.GOESStart = d
				}
			}
			set.Base = false
			s.ShockSets = append(s.ShockSets, set)
			continue
		}
		if f.Curve == nil || *f.Curve == "" {
			add("%w", yamlx.Missing("curve", "the curve the set starts from"))
		} else {
			set.Curve = *f.Curve
			if _, err := s.Curve(set.Curve); err != nil {
				add("curve: %w", err)
			}
		}
		switch {
		case f.Shocks != nil && f.Deterministic != nil:
			add("give either shocks or deterministic, not both")
		case f.Shocks == nil && f.Deterministic == nil:
			add("%w", yamlx.Missing("shocks", "the snapshot's shocks on the curve, deterministic: ny7, bma_sba or a definition file, goes: a published GOES file, or file: a scenario file"))
		case f.Shocks != nil:
			if len(f.Shocks) == 0 {
				add("shocks: name at least one of the snapshot's shocks")
			}
			if f.Base != nil {
				set.Base = *f.Base
			}
			if f.Definition != nil {
				add("definition is for deterministic: ny7 or bma_sba, not a set of shocks")
			}
			for i, sh := range f.Shocks {
				if slices.Contains(f.Shocks[:i], sh) {
					add("shocks: %s is listed twice", sh)
					continue
				}
				sd, err := s.shock(sh)
				if err != nil {
					add("shocks: %w", err)
				} else if set.Curve != "" && sd.Base != set.Curve {
					add("shocks: %s shocks curve %s, not the set's curve %s", sh, sd.Base, set.Curve)
				}
			}
			set.Shocks = slices.Clone(f.Shocks)
			if len(set.Scenarios()) > yamlx.MaxScenarios {
				errs = append(errs, fmt.Errorf("%s: %w", where, yamlx.OverLimit("scenarios", len(set.Scenarios()), yamlx.MaxScenarios, "name fewer shocks")))
			}
		default:
			if f.Base != nil {
				add("base is for a set of shocks; a deterministic set's definition says its scenarios")
			}
			d := *f.Deterministic
			switch {
			case d == "":
				add("deterministic: give ny7, bma_sba or a definition file")
			case slices.Contains(DeterministicAliases, d):
				set.Deterministic = d
				if f.Definition != nil {
					if *f.Definition == "" {
						add("definition: give a definition file")
					} else {
						set.Definition = yamlx.Rel(path, *f.Definition)
					}
				}
			default:
				if f.Definition != nil {
					add("definition is for deterministic: ny7 or bma_sba; deterministic: %s is already a definition file", d)
				}
				set.Deterministic = yamlx.Rel(path, d)
			}
			for _, p := range []string{set.Definition, set.Deterministic} {
				if p != "" && !slices.Contains(DeterministicAliases, p) && !slices.Contains(s.Files, p) {
					s.Files = append(s.Files, p)
				}
			}
		}
		s.ShockSets = append(s.ShockSets, set)
	}
	return errs
}

// ShockSet is the snapshot's shock set of a name.
func (s *Snapshot) ShockSet(name string) (*ShockSet, bool) {
	for i := range s.ShockSets {
		if s.ShockSets[i].Name == name {
			return &s.ShockSets[i], true
		}
	}
	return nil, false
}

// ShockSetNames are the snapshot's shock sets' names, sorted.
func (s *Snapshot) ShockSetNames() []string {
	out := make([]string, len(s.ShockSets))
	for i, x := range s.ShockSets {
		out[i] = x.Name
	}
	return out
}

// Curve is the snapshot's curve of a name.
func (s *Snapshot) Curve(name string) (*NamedCurve, error) {
	for i := range s.Curves {
		if s.Curves[i].Name == name {
			return &s.Curves[i], nil
		}
	}
	names := make([]string, len(s.Curves))
	for i, c := range s.Curves {
		names[i] = c.Name
	}
	return nil, fmt.Errorf("no curve %q in the snapshot (curves: %s)", name, yamlx.OrList(names))
}

// Spots is the curve's annual effective spot rates by month term (index 0
// repeats term 1 month), through AnnualSpots: linear between tenors. The
// slice runs to the last tenor (AnnualSpots); SpotsTo reaches further and
// applies the curve's extrapolation.
func (c *NamedCurve) Spots() ([]float64, error) {
	return AnnualSpots(c.Tenors, c.Values, c.Rates)
}
