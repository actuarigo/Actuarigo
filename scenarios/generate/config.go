package generate

// The generator config: one YAML file naming the generator, its settings,
// the starting curve and the output files. It loads strictly through
// internal/yamlx, carries format_version and may extend another config.

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// configFile is the config as written.
type configFile struct {
	Generator     *string        `yaml:"generator"`
	Seed          *int64         `yaml:"seed" blank:"no generator setting declared; existing generator loader rejects blank" blankclass:"feature"`
	Scenarios     *scenarioCount `yaml:"scenarios"`
	Months        *int           `yaml:"months" blank:"goes_import: every month in the file; the other generators: no generator setting declared, the existing loader rejects blank" blankclass:"feature"`
	ValuationDate *string        `yaml:"valuation_date"`
	StartingCurve *curveFile     `yaml:"starting_curve"`
	AIRG          *airgFile      `yaml:"airg"`
	Deterministic *detFile       `yaml:"deterministic"`
	Forward       *fwdFile       `yaml:"forward"`
	Output        *outFile       `yaml:"output"`

	// goes_import's keys (goes.go).
	File  *string           `yaml:"file"`
	Set   *string           `yaml:"set"`
	Funds map[string]string `yaml:"funds"`
}

// scenarioCount is scenarios: the AIRG's count (a whole number), or
// goes_import's list of the file's scenarios ("1-1000", "1,5,9"; blank:
// every scenario), kept as written.
type scenarioCount string

func (s *scenarioCount) UnmarshalYAML(raw []byte) error {
	var n int
	if err := yamlx.Decode(raw, &n); err == nil {
		*s = scenarioCount(strconv.Itoa(n))
		return nil
	}
	var text string
	if err := yamlx.Decode(raw, &text); err != nil {
		return errors.New("scenarios must be a whole number (airg) or a scenario list such as 1-1000 (goes_import)")
	}
	*s = scenarioCount(text)
	return nil
}

type curveFile struct {
	Rates  *scenarios.RatesBlock `yaml:"rates"`
	Values map[string]float64    `yaml:"values" blank:"0" blankclass:"rate"`
	File   *string               `yaml:"file"`
}

type mrpFile struct {
	Value   *float64 `yaml:"value" blank:"0" blankclass:"feature"`
	History *string  `yaml:"history"`
}

type airgFile struct {
	Parameters         *string  `yaml:"parameters"`
	MeanReversionPoint *mrpFile `yaml:"mean_reversion_point"`
	Funds              []string `yaml:"funds"`
	Subset             any      `yaml:"subset"`
}

type equityFile struct {
	Indices       []string `yaml:"indices"`
	ReturnPerYear *float64 `yaml:"return_per_year" blank:"0" blankclass:"feature"`
}

type detFile struct {
	Definition *string     `yaml:"definition"`
	Equity     *equityFile `yaml:"equity"`
}

type fwdFile struct {
	Shifts        []float64 `yaml:"shifts" blank:"0" blankclass:"feature"`
	Floor         *float64  `yaml:"floor" blank:"no floor" blankclass:"rate"`
	Extrapolation *string   `yaml:"extrapolation"`
}

type outFile struct {
	Interest *string `yaml:"interest"`
	Index    *string `yaml:"index"`
	Stats    *string `yaml:"stats"`
}

// FileShape is the generator config's file struct, for the GUI's schema.
func FileShape() any { return configFile{} }

// PathKeys are the config's keys whose values are files, relative to the
// config (rewritten when a config extends one in another folder).
var PathKeys = []string{
	"starting_curve.file", "airg.parameters", "airg.mean_reversion_point.history",
	"deterministic.definition", "output.interest", "output.index", "output.stats", "file",
}

// Config is a checked generator config.
type Config struct {
	Path          string
	Generator     string
	Seed          uint64
	Scenarios     int // the AIRG's count; 0 for the others (they write all of theirs)
	Months        int
	ValuationDate time.Time
	Curve         Curve
	// Spots, when set, are the starting curve's annual effective spots by
	// month term with a market curve's extrapolation applied
	// (scenarios.NamedCurve.SpotsTo). The forward-based generators discount
	// on them in place of the curve's own tenors (flat forward beyond the
	// last), and month 0 is quoted from them. nil: the curve's tenors.
	Spots         []float64
	AIRG          AIRGSettings
	Deterministic DeterministicSettings
	Forward       ForwardSettings
	GOES          GOESSettings
	Output        OutputPaths
	inputFiles    []string // the settings chain and the starting curve file, if read
}

// Curve is a starting curve: rates at tenors, quoted as Rates says
// (scenarios.StartingCurve).
type Curve = scenarios.StartingCurve

// AIRGSettings are the airg block's settings.
type AIRGSettings struct {
	Parameters string   // "default" or a path
	MRP        *float64 // the mean reversion point given as a value
	History    string   // or the 20-year history it is computed from
	Funds      []string // the fund columns written, in the model's order
}

// DeterministicSettings are the deterministic block's settings.
type DeterministicSettings struct {
	Definition    string // "default" (the alias's embedded file) or a path
	EquityIndices []string
	EquityReturn  float64
}

// ForwardSettings are the forward block's settings.
type ForwardSettings struct {
	Shifts []float64
	Floor  *float64
}

// OutputPaths are the files written, resolved from the config.
type OutputPaths struct {
	Interest, Index, Stats string
}

// owners says which generators take each block or key.
var owners = map[string][]string{
	"seed":          {"airg"},
	"scenarios":     {"airg", "goes_import"},
	"file":          {"goes_import"},
	"set":           {"goes_import"},
	"funds":         {"goes_import"},
	"airg":          {"airg"},
	"deterministic": {"deterministic", "ny7", "bma_sba"},
	"forward":       {"forward"},
	"output.stats":  {"airg"},
}

// Load reads and checks a generator config. Errors are joined, each naming
// its key.
func Load(path string) (*Config, error) {
	return readConfig(path, true)
}

// ReadSettings loads the generator settings without checking for names in
// use. A destination is checked when generation starts, not while viewing
// or editing the settings.
func ReadSettings(path string) (*Config, error) {
	return readConfig(path, false)
}

func readConfig(path string, checkNames bool) (*Config, error) {
	var f configFile
	loaded, err := yamlx.LoadWith(path, yamlx.Options{PathKeys: PathKeys}, &f)
	if err != nil {
		return nil, err
	}
	c, err := check(f, path)
	if checkNames && c != nil {
		err = errors.Join(err, checkOutputNames(c))
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c.inputFiles = loaded.Sources
	if cv := f.StartingCurve; cv != nil && cv.File != nil {
		c.inputFiles = append(c.inputFiles, yamlx.Rel(path, *cv.File))
	}
	return c, nil
}

func check(f configFile, path string) (*Config, error) {
	c := &Config{Path: path}
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if f.Generator == nil {
		return nil, yamlx.Missing("generator", yamlx.OrList(Names()))
	}
	c.Generator = *f.Generator
	if hint, ok := hooks[c.Generator]; ok {
		return nil, fmt.Errorf("generator %s is not yet supported (%s)", c.Generator, hint)
	}
	if _, ok := registry[c.Generator]; !ok {
		return nil, yamlx.ChoiceError("generator", c.Generator, Names()...)
	}
	given := map[string]bool{
		"seed": f.Seed != nil, "scenarios": f.Scenarios != nil, "airg": f.AIRG != nil,
		"deterministic": f.Deterministic != nil, "forward": f.Forward != nil,
		"output.stats": f.Output != nil && f.Output.Stats != nil,
		"file":         f.File != nil, "set": f.Set != nil, "funds": f.Funds != nil,
	}
	for _, key := range []string{"seed", "scenarios", "airg", "deterministic", "forward", "output.stats", "file", "set", "funds"} {
		if given[key] && !slices.Contains(owners[key], c.Generator) {
			add("%s is for generator %s, not %s: remove it", key, yamlx.OrList(owners[key]), c.Generator)
		}
	}

	goes := c.Generator == "goes_import"
	if f.Months == nil {
		if !goes { // goes_import: blank is every month of the file
			add("%w", yamlx.Missing("months", fmt.Sprintf("projection months written, 1 to %d", yamlx.MaxMonths)))
		}
	} else if *f.Months > yamlx.MaxMonths {
		errs = append(errs, yamlx.OverLimit("months", *f.Months, yamlx.MaxMonths, "a projection runs at most that many months"))
	} else if err := yamlx.PositiveInt("months", *f.Months); err != nil {
		errs = append(errs, err)
	} else {
		c.Months = *f.Months
	}
	if goes {
		// The file's own curve is the scenarios' (US1a §3); they start on
		// the date in the file's name, a typed date overriding it (OT1e).
		if f.ValuationDate != nil && *f.ValuationDate != "" {
			if d, err := yamlx.ParseDate(*f.ValuationDate); err != nil {
				add("valuation_date %q must be a date YYYY-MM-DD", *f.ValuationDate)
			} else {
				c.ValuationDate = d
			}
		}
		if f.StartingCurve != nil {
			add("starting_curve is not for generator goes_import: the scenarios start on the file's own curve; remove it")
		}
		c.GOES, errs = checkGOES(f, path, errs)
	} else if f.ValuationDate == nil {
		add("%w", yamlx.Missing("valuation_date", "YYYY-MM-DD"))
	} else if d, err := yamlx.ParseDate(*f.ValuationDate); err != nil {
		add("valuation_date %q must be a date YYYY-MM-DD", *f.ValuationDate)
	} else {
		c.ValuationDate = d
	}

	switch {
	case goes:
	case f.StartingCurve == nil:
		add("%w", yamlx.Missing("starting_curve", "rates and values (tenor: rate), or file (a CSV of tenor,rate)"))
	default:
		if cv, err := scenarios.ReadStartingCurve(f.StartingCurve.Values, f.StartingCurve.File, f.StartingCurve.Rates, path); err != nil {
			add("starting_curve: %w", err)
		} else {
			c.Curve = cv
		}
	}

	if c.Generator == "airg" {
		if f.Seed == nil {
			add("%w", yamlx.Missing("seed", "a whole number; scenario k depends only on the seed and k"))
		} else if err := yamlx.NonNegativeInt("seed", int(*f.Seed)); err != nil {
			errs = append(errs, err)
		} else {
			c.Seed = uint64(*f.Seed)
		}
		n, err := 0, error(nil)
		if f.Scenarios != nil {
			if n, err = strconv.Atoi(string(*f.Scenarios)); err != nil {
				err = fmt.Errorf("scenarios %q must be a whole number for generator airg", string(*f.Scenarios))
			}
		}
		switch {
		case f.Scenarios == nil:
			add("%w", yamlx.Missing("scenarios", fmt.Sprintf("how many, 1 to %d", yamlx.MaxScenarios)))
		case err != nil:
			errs = append(errs, err)
		case n > yamlx.MaxScenarios:
			errs = append(errs, yamlx.OverLimit("scenarios", n, yamlx.MaxScenarios, "generate fewer scenarios"))
		case n < 1:
			errs = append(errs, yamlx.PositiveInt("scenarios", n))
		default:
			c.Scenarios = n
		}
		a, err := checkAIRG(f.AIRG, path)
		errs = append(errs, err)
		c.AIRG = a
	}
	if c.Generator == "deterministic" || c.Generator == "ny7" || c.Generator == "bma_sba" {
		d := DeterministicSettings{Definition: "default"}
		if b := f.Deterministic; b != nil {
			if b.Definition != nil {
				d.Definition = *b.Definition
			}
			if e := b.Equity; e != nil {
				d.EquityIndices = e.Indices
				if len(e.Indices) == 0 {
					add("deterministic.equity.indices: give at least one index name")
				}
				for _, n := range e.Indices {
					if !validIndex(n) {
						add("deterministic.equity.indices: %q must be letters, digits and _ only", n)
					}
				}
				if e.ReturnPerYear == nil {
					add("%w", yamlx.Missing("deterministic.equity.return_per_year", "an annual effective rate, such as 0.04"))
				} else if err := yamlx.AboveMinusOne("deterministic.equity.return_per_year", *e.ReturnPerYear); err != nil {
					errs = append(errs, err)
				} else {
					d.EquityReturn = *e.ReturnPerYear
				}
			}
		}
		if d.Definition == "default" {
			if c.Generator == "deterministic" {
				add("%w", yamlx.Missing("deterministic.definition", "a definition file: generator deterministic has no default set"))
			}
		} else {
			d.Definition = yamlx.Rel(path, d.Definition)
		}
		c.Deterministic = d
	}
	if c.Generator == "forward" {
		fw := ForwardSettings{Shifts: []float64{0}}
		if b := f.Forward; b != nil {
			if b.Shifts != nil {
				fw.Shifts = b.Shifts
				if len(b.Shifts) == 0 {
					add("forward.shifts: give at least one shift (0 for the forward curve itself)")
				}
				if len(b.Shifts) > yamlx.MaxScenarios {
					errs = append(errs, yamlx.OverLimit("forward.shifts", len(b.Shifts), yamlx.MaxScenarios, "give fewer shifts"))
				}
			}
			fw.Floor = b.Floor
			if b.Extrapolation != nil {
				if _, err := yamlx.Choice("forward.extrapolation", *b.Extrapolation, "flat_forward"); err != nil {
					errs = append(errs, err)
				}
			}
		}
		c.Forward = fw
	}

	if f.Output == nil || f.Output.Interest == nil || *f.Output.Interest == "" {
		add("%w", yamlx.Missing("output.interest", "the interest rate layout YAML to write; its CSV is written next to it"))
	} else {
		c.Output.Interest = yamlx.Rel(path, *f.Output.Interest)
	}
	if f.Output != nil {
		if f.Output.Index != nil {
			c.Output.Index = yamlx.Rel(path, *f.Output.Index)
		}
		if f.Output.Stats != nil {
			c.Output.Stats = yamlx.Rel(path, *f.Output.Stats)
		}
	}
	// goes_import: a blank output.index writes no index file, whatever
	// funds says (newGOES says so in the plan's note).
	writesIndex := c.Generator == "airg" || len(c.Deterministic.EquityIndices) > 0
	switch {
	case goes && c.Output.Index != "" && !writesIndex:
		// goes_import: the file's funds under their published names (newGOES).
	case c.Output.Index != "" && !writesIndex:
		add("output.index: generator %s writes no index levels here (only airg, or deterministic.equity)", c.Generator)
	case c.Output.Index == "" && writesIndex:
		add("%w", yamlx.Missing("output.index", "the index levels layout YAML the funds (airg, goes_import) or deterministic.equity are written to"))
	}
	if p := c.Output.Interest; p != "" && strings.ToLower(filepath.Ext(p)) != ".yaml" && strings.ToLower(filepath.Ext(p)) != ".yml" {
		add("output.interest %q must be a layout .yaml (its CSV is written next to it)", p)
	}
	if p := c.Output.Index; p != "" && strings.ToLower(filepath.Ext(p)) != ".yaml" && strings.ToLower(filepath.Ext(p)) != ".yml" {
		add("output.index %q must be a layout .yaml (its CSV is written next to it)", p)
	}
	return c, errors.Join(errs...)
}

// checkOutputNames preserves Load's checks for an output named as the
// config or another output.
func checkOutputNames(c *Config) error {
	seen := map[string]string{}
	self, _ := filepath.Abs(c.Path)
	var errs []error
	for _, o := range []struct{ key, path string }{
		{"output.interest", c.Output.Interest}, {"output.interest (its CSV)", csvBeside(c.Output.Interest)},
		{"output.index", c.Output.Index}, {"output.index (its CSV)", csvBeside(c.Output.Index)},
		{"output.stats", c.Output.Stats},
	} {
		if o.path == "" {
			continue
		}
		abs, _ := filepath.Abs(o.path)
		if abs == self {
			errs = append(errs, fmt.Errorf("%s would overwrite this config", o.key))
		}
		if other, ok := seen[abs]; ok {
			errs = append(errs, fmt.Errorf("%s and %s are the same file", other, o.key))
		}
		seen[abs] = o.key
	}
	return errors.Join(errs...)
}

// csvBeside is a layout's CSV: the same stem, .csv.
func csvBeside(layout string) string {
	if layout == "" {
		return ""
	}
	return strings.TrimSuffix(layout, filepath.Ext(layout)) + ".csv"
}

func checkAIRG(f *airgFile, path string) (AIRGSettings, error) {
	a := AIRGSettings{Parameters: "default", Funds: slices.Clone(fundNames)}
	var errs []error
	if f == nil {
		return a, yamlx.Missing("airg.mean_reversion_point", "{value: 0.0375}, or {history: ust20_history.csv} for the NAIC blend")
	}
	if f.Parameters != nil && *f.Parameters != "default" {
		a.Parameters = yamlx.Rel(path, *f.Parameters)
	}
	switch m := f.MeanReversionPoint; {
	case m == nil:
		errs = append(errs, yamlx.Missing("airg.mean_reversion_point", "{value: 0.0375}, or {history: ust20_history.csv} for the NAIC blend"))
	case (m.Value == nil) == (m.History == nil):
		errs = append(errs, errors.New("airg.mean_reversion_point: give exactly one of value or history"))
	case m.Value != nil:
		if err := yamlx.Positive("airg.mean_reversion_point.value", *m.Value); err != nil {
			errs = append(errs, err)
		}
		a.MRP = m.Value
	default:
		a.History = yamlx.Rel(path, *m.History)
	}
	if f.Funds != nil {
		a.Funds = nil
		for _, n := range f.Funds {
			if !slices.Contains(fundNames, n) {
				errs = append(errs, yamlx.ChoiceError("airg.funds", n, fundNames...))
				continue
			}
			if slices.Contains(a.Funds, n) {
				errs = append(errs, fmt.Errorf("airg.funds: %s is listed twice", n))
			}
			a.Funds = append(a.Funds, n)
		}
		if len(f.Funds) == 0 {
			errs = append(errs, fmt.Errorf("airg.funds: give at least one of %s", strings.Join(fundNames, ", ")))
		}
		// Written in the model's order, whatever the order given.
		slices.SortFunc(a.Funds, func(x, y string) int { return slices.Index(fundNames, x) - slices.Index(fundNames, y) })
	}
	switch s := f.Subset; s := s.(type) {
	case nil:
	case string:
		if s != "none" {
			errs = append(errs, fmt.Errorf("airg.subset %q must be none (the significance-based picker, {method: significance, n: 200}, is not yet supported)", s))
		}
	case map[string]any:
		if s["method"] == "significance" {
			errs = append(errs, errors.New("airg.subset: the significance-based scenario picker is not yet supported; use none"))
		} else {
			errs = append(errs, errors.New("airg.subset must be none"))
		}
	default:
		errs = append(errs, errors.New("airg.subset must be none"))
	}
	return a, errors.Join(errs...)
}

// checkGOES reads goes_import's keys (US1a §2): the file (relative to the
// config), the kind of set, the scenario list and the fund mapping. The
// file itself is read when the generator is built (newGOES).
func checkGOES(f configFile, path string, errs []error) (GOESSettings, []error) {
	g := GOESSettings{}
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	// Blank file: nothing is imported (Describe says so in one line);
	// blank set: the stochastic set.
	if f.File != nil && *f.File != "" {
		g.File = yamlx.Rel(path, *f.File)
	}
	g.Set = GOESStochastic
	if f.Set != nil && *f.Set != "" {
		if _, err := yamlx.Choice("set", *f.Set, GOESSets...); err != nil {
			errs = append(errs, err)
		} else {
			g.Set = *f.Set
		}
	}
	if f.Scenarios != nil {
		g.Scenarios = strings.TrimSpace(string(*f.Scenarios))
		if g.Scenarios != "" {
			if _, _, err := scenarios.ParseList(g.Scenarios); err != nil {
				add("scenarios: %w", err)
			}
		}
	}
	if f.Funds != nil {
		g.Funds = map[string]string{}
		for _, name := range slices.Sorted(maps.Keys(f.Funds)) {
			published := strings.TrimSpace(f.Funds[name])
			if published == "" { // blank: the published fund of the same name
				published = name
			}
			if !validIndex(name) {
				add("funds: %q must be letters, digits and _ only (an index column name)", name)
			} else {
				g.Funds[name] = published
			}
		}
		if len(g.Funds) == 0 && len(f.Funds) == 0 { // funds: {} reads as blank: every fund
			g.Funds = nil
		}
	}
	return g, errs
}

func validIndex(n string) bool {
	if n == "" {
		return false
	}
	for _, r := range n {
		if !(r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}
