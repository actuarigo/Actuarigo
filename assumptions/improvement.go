package assumptions

import (
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ImprovementType says how mortality improvement is applied over time.
type ImprovementType string

const (
	// Generational improves rates each calendar year:
	// q = q_table × scalar × factor(attained age, calendar year).
	Generational ImprovementType = "generational"
	// Static improves rates to the valuation year and then holds them fixed:
	// q = q_table × scalar × factor(attained age, valuation year).
	Static ImprovementType = "static"
)

func parseImprovementType(s string) (ImprovementType, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "generational", "generation":
		return Generational, nil
	case "static":
		return Static, nil
	}
	// Not Choice: generation is an alias of generational.
	return "", yamlx.ChoiceError("type", s, string(Generational), string(Static))
}

// MortalityImprovement improves table rates from a base year, either at one
// flat annual rate or by a scale of rates by attained age and calendar year.
type MortalityImprovement struct {
	Rate     float64           // flat annual rate (0.01 means rates fall 1% a year); unused with a Scale
	Scale    *ImprovementScale // rates by attained age and calendar year; nil for a flat rate
	Type     ImprovementType
	BaseYear int // calendar year the table rates apply to before improvement
	// LastYear is the last calendar year improvement runs to: later years
	// use its factor. 0 is no limit.
	LastYear int
	// Years is how many years from the valuation date improvement runs:
	// it stops after the calendar year valuation year + Years, and later
	// years use that year's factor. 0 is no limit. A basis gives Years or
	// LastYear, not both.
	Years int
	// flat holds a flat rate's factors by calendar year, worked out once
	// when the improvement is loaded (Factor's pow is the mortality
	// rebuild's costliest step); nil for a scale, a zero rate or an
	// improvement built in code, which work theirs out each time.
	flat *flatFactors
}

// flatFactors are (1 − rate)^(year − base year) for the calendar years
// first, first+1, ..., read-only once built: the same pow on the same
// arguments as Factor's, so the same numbers.
type flatFactors struct {
	rate     float64
	baseYear int
	first    int
	factors  []float64
}

// withFlatFactors returns mi with its flat factors worked out for the
// calendar years an improvement scale holds (scaleFirstYear to
// scaleLastYear).
func (mi MortalityImprovement) withFlatFactors() MortalityImprovement {
	if mi.Scale != nil || mi.Rate == 0 {
		return mi
	}
	f := &flatFactors{rate: mi.Rate, baseYear: mi.BaseYear, first: scaleFirstYear, factors: make([]float64, scaleLastYear-scaleFirstYear+1)}
	for i := range f.factors {
		f.factors[i] = math.Pow(1-mi.Rate, float64(scaleFirstYear+i-mi.BaseYear))
	}
	mi.flat = f
	return mi
}

// ForSex returns the improvement a life of sex s reads: its own sex's
// scale of a sex-distinct scale, or else mi itself.
func (mi MortalityImprovement) ForSex(sex Sex) (MortalityImprovement, error) {
	if !mi.Scale.SexDistinct() {
		return mi, nil
	}
	s := mi.Scale.bySex[sex]
	if s == nil { // no rows for the sex: not improved, the blank meaning (TB D10), counted (TableMisses)
		return MortalityImprovement{Type: mi.Type, BaseYear: mi.BaseYear}, nil
	}
	mi.Scale = s
	return mi, nil
}

// IsZero reports whether the improvement leaves table rates unchanged.
func (mi MortalityImprovement) IsZero() bool { return mi.Scale == nil && mi.Rate == 0 }

// Factor is the multiplier applied to table rates at the given attained age
// and calendar year, given the valuation year (used by static improvement).
// With a flat rate it is (1 − rate)^(year − base year). With a scale it is
// the product of (1 − rate(age, y)) for y = base year + 1 .. year, using the
// rates at the given attained age (divided out for years before the base).
// With a LastYear, years after it use its factor; with Years, years after
// valuation year + Years use that year's factor.
func (mi MortalityImprovement) Factor(attainedAge, calendarYear, valuationYear int) float64 {
	if mi.IsZero() {
		return 1
	}
	year := calendarYear
	if mi.Type == Static {
		year = valuationYear
	}
	if mi.LastYear != 0 && year > mi.LastYear {
		year = mi.LastYear
	}
	if mi.Years != 0 && year > valuationYear+mi.Years {
		year = valuationYear + mi.Years
	}
	if mi.Scale == nil {
		if f := mi.flat; f != nil && f.rate == mi.Rate && f.baseYear == mi.BaseYear {
			if i := year - f.first; i >= 0 && i < len(f.factors) {
				return f.factors[i]
			}
		}
		return math.Pow(1-mi.Rate, float64(year-mi.BaseYear))
	}
	if mi.Scale.bySex != nil {
		panic(ErrSexDistinctScale(mi.Scale))
	}
	return mi.Scale.cumulative(attainedAge, year) / mi.Scale.cumulative(attainedAge, mi.BaseYear)
}

// Calendar years an improvement scale's cumulative factors are held for.
// Years outside are treated as the nearest end.
const (
	scaleFirstYear = 1900
	scaleLastYear  = 2300
	// maxImprovementYears bounds improvement.years.
	maxImprovementYears = scaleLastYear - scaleFirstYear
)

// ImprovementScale is a table of annual improvement rates by attained age
// and calendar year, such as the SOA MP scales, read from a standard table
// (ReadImprovementScaleCSV). Ages beyond the table use the nearest age;
// years after the last row use the last (the ultimate rates), and years
// before the first use the first.
//
// A sex-distinct scale (a sex column) holds a scale per sex; ForSex on the
// improvement picks the policy's. Its rates are read only through it.
type ImprovementScale struct {
	Name     string
	MinAge   int
	MinYear  int
	rates    [][]float64 // [age-MinAge][year-MinYear]
	cumByAge [][]float64 // [age-MinAge][year-scaleFirstYear]: product of (1 − rate) from scaleFirstYear+1
	bySex    map[Sex]*ImprovementScale
	keyed    *stdKeyed[*ImprovementScale] // a scale per sex, for the misses' count; nil for one scale
}

// SexDistinct reports whether the scale has rates per sex.
func (s *ImprovementScale) SexDistinct() bool { return s != nil && s.bySex != nil }

// ErrSexDistinctScale is the error for a sex-distinct scale read without a
// policy's sex.
func ErrSexDistinctScale(s *ImprovementScale) error {
	return fmt.Errorf("%s: a sex-distinct improvement scale can't be read here, as no policy sex picks its rates", s.Name)
}

// Rate returns the improvement rate at an attained age in a calendar year.
func (s *ImprovementScale) Rate(attainedAge, calendarYear int) float64 {
	row := s.rates[clamp(attainedAge-s.MinAge, len(s.rates))]
	return row[clamp(calendarYear-s.MinYear, len(row))]
}

func (s *ImprovementScale) cumulative(attainedAge, year int) float64 {
	c := s.cumByAge[clamp(attainedAge-s.MinAge, len(s.cumByAge))]
	return c[clamp(year-scaleFirstYear, len(c))]
}

// ReadImprovementScaleCSV reads a scale (a standard table,
// standardtable.go) of improvement rates by attained_age and
// calendar_year, as improvementFile's scale field declares: each index
// holds outside its rows (the nearest age; the first year before, the last
// year, the ultimate rates, after). A table with no calendar_year column
// is rates by age only. Its one key column may be sex: a scale per sex
// (ForSex picks the policy's; a policy of a sex the scale has no rows for
// is not improved, its blank meaning, and is counted).
func ReadImprovementScaleCSV(name string, r io.Reader) (*ImprovementScale, error) {
	st, err := parseStandard(name, r, improvementSpec)
	if err != nil {
		return nil, err
	}
	return improvementScaleOf(name, st), nil
}

// improvementSpec is how an improvement scale is read.
var improvementSpec = stdSpecOf(reflect.TypeFor[improvementFile](), "scale", stdSpec{what: "improvement scale", units: yamlx.TableUnitRate, lo: math.Nextafter(-1, 0), hi: math.Nextafter(1, 0), bounds: "a decimal between -1 and 1", sexOnly: true})

// improvementScaleOf builds a scale from its standard table: one scale,
// or one per sex.
func improvementScaleOf(name string, st *stdTable) *ImprovementScale {
	if len(st.tab.cols) == 0 {
		return scaleOfGrid(name, st.grids[0])
	}
	out := &ImprovementScale{Name: name, bySex: map[Sex]*ImprovementScale{}}
	k := &stdKeyed[*ImprovementScale]{tab: st.tab, whens: st.whens}
	for i, g := range st.grids {
		s := scaleOfGrid(name, g)
		out.bySex[*st.whens[i].sex] = s
		k.vals = append(k.vals, s)
	}
	out.keyed = k
	return out
}

// scaleOfGrid is a one-sex scale from its grid (by attained age, then
// calendar year).
func scaleOfGrid(name string, g *stdGrid) *ImprovementScale {
	s := &ImprovementScale{Name: name, MinAge: g.ax[0].first, MinYear: g.ax[1].first}
	for i := range max(g.ax[0].n, 1) {
		s.rates = append(s.rates, g.cells[i*g.cols():(i+1)*g.cols()])
	}
	s.cumByAge = make([][]float64, len(s.rates))
	for i := range s.rates {
		c := make([]float64, scaleLastYear-scaleFirstYear+1)
		c[0] = 1
		for k := 1; k < len(c); k++ {
			c[k] = c[k-1] * (1 - s.Rate(s.MinAge+i, scaleFirstYear+k))
		}
		s.cumByAge[i] = c
	}
	return s
}

func (s *ImprovementScale) standardTables() []stdTabled { return keyedTables(s.keyed) }

// LoadImprovementScaleCSV reads a scale from a file.
func LoadImprovementScaleCSV(path string) (*ImprovementScale, error) {
	st, err := readStandard(path, improvementSpec)
	if err != nil {
		return nil, err
	}
	path = st.tab.file // the file, its between read
	return improvementScaleOf(path, st), nil
}

// improvementFile mirrors one improvement in the YAML.
type improvementFile struct {
	Rate     *float64  `yaml:"rate" blank:"0" blankclass:"rate" blankbeside:"!scale"`
	Scale    *tableRef `yaml:"scale" indexes:"attained_age,calendar_year"` // a table by attained age and calendar year, each holding outside its rows
	Type     *string   `yaml:"type"`
	BaseYear *int      `yaml:"base_year" blank:"2015" blankclass:"feature"`
	// LastYear is optional (default no limit). A float, not an int: the
	// decoder truncates 2040.5 into an int, and build rejects it here.
	LastYear *float64 `yaml:"last_year" blank:"no limit" blankclass:"feature"`
	// Years is optional (default no limit): whole years from the valuation
	// date. A float for the same reason as LastYear.
	Years *float64 `yaml:"years" blank:"no limit" blankclass:"feature"`
}

// build checks an improvement and loads its scale, if any, through load.
func (f improvementFile) build(load func(string) (*ImprovementScale, error)) (MortalityImprovement, error) {
	var mi MortalityImprovement
	b := &block{} // keys of one improvement, named as they are in it
	switch {
	case f.Rate != nil && f.Scale != nil:
		b.add(errors.New("give rate or scale, not both"))
	case f.Rate != nil:
		if mi.Rate = *f.Rate; mi.Rate <= -1 || mi.Rate >= 1 {
			b.add(&yamlx.ValueError{Key: b.at("rate"), Value: mi.Rate, Rule: "must be between -1 and 1"})
		}
	case f.Scale != nil:
		s, err := load(string(*f.Scale))
		if err != nil {
			b.add(fmt.Errorf("scale: %w", err))
		}
		mi.Scale = s
	default: // blank: a rate of 0
	}
	if f.Type == nil { // blank: generational
		mi.Type, _ = parseImprovementType("generational")
	} else {
		t, err := parseImprovementType(*f.Type)
		b.add(err)
		mi.Type = t
	}
	if f.BaseYear == nil { // blank: 2015, as the improvement left out
		mi.BaseYear = 2015
	} else if mi.BaseYear = *f.BaseYear; mi.BaseYear < scaleFirstYear || mi.BaseYear > 2200 {
		b.add(outsideYears(b, "base_year", float64(mi.BaseYear), scaleFirstYear, 2200))
	}
	if f.LastYear != nil {
		y := *f.LastYear
		mi.LastYear = int(y)
		switch {
		case y != math.Trunc(y):
			b.add(yamlx.Worded(fmt.Sprintf("last_year %v is not a whole calendar year", y), &yamlx.ValueError{Key: b.at("last_year"), Value: y, Rule: "must be a whole calendar year"}))
		case y < scaleFirstYear || y > scaleLastYear:
			b.add(outsideYears(b, "last_year", y, scaleFirstYear, scaleLastYear))
		case f.BaseYear != nil && mi.LastYear < mi.BaseYear:
			b.add(fmt.Errorf("last_year %d is before base_year %d", mi.LastYear, mi.BaseYear))
		}
	}
	if f.Years != nil {
		y := *f.Years
		mi.Years = int(y)
		switch {
		case f.LastYear != nil:
			b.add(errors.New("give years or last_year, not both"))
		case y != math.Trunc(y):
			b.add(yamlx.Worded(fmt.Sprintf("years %v is not a whole number of years", y), &yamlx.ValueError{Key: b.at("years"), Value: y, Rule: "must be a whole number of years"}))
		case y < 1 || y > maxImprovementYears:
			b.add(outsideYears(b, "years", y, 1, maxImprovementYears))
		}
	}
	if len(b.errs) > 0 {
		return mi, errors.Join(b.errs...)
	}
	return mi.withFlatFactors(), nil
}

// outsideYears is the error for y at key outside lo to hi, a ValueError.
func outsideYears(b *block, key string, y float64, lo, hi int) error {
	rule := fmt.Sprintf("is outside %d-%d", lo, hi)
	return yamlx.Worded(fmt.Sprintf("%s %v %s", key, y, rule), &yamlx.ValueError{Key: b.at(key), Value: y, Rule: rule})
}

// ReadImprovement reads one mortality.improvement value (a varies-by
// rule's, as YAML text) through the loader's checks, its scale file
// resolved against base (the liability file's path) as the loader does:
// the GUI's read-back puts the value in words from what it builds. The
// reads are its numbers given per policy, each at its default in the
// improvement returned (0, or as left out, without one).
func ReadImprovement(raw []byte, base string) (MortalityImprovement, ItemReads, error) {
	var f improvementItem
	if err := yamlx.Decode(raw, &f); err != nil {
		return MortalityImprovement{}, ItemReads{}, err
	}
	mi, err := f.File.build(cached(base, LoadImprovementScaleCSV))
	return mi, f.Reads, err
}

// improvementItem is one improvement read on its own, with its numbers per
// policy ({from_inforce}, {from_table}: items.go), which the loader's
// Varying reads itself.
type improvementItem struct {
	File  improvementFile
	Reads ItemReads
}

func (f *improvementItem) UnmarshalYAML(unmarshal func(any) error) error {
	var err error
	f.Reads, err = DecodeItem(unmarshal, &f.File)
	return err
}
