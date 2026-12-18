package assumptions

// Prudent-estimate mortality (US1d): the company's experience table
// weighted toward an industry table by policy year, each with its margin,
// built once when the assumption loads into one select-and-ultimate table
// per block, which the projection reads as any mortality table (nothing in
// the month loop changes):
//
//	mortality:
//	  table: company_2024.csv   # the company's experience curve
//	  toward:
//	    table: ../tables/USA_Mortality/2015_vbt_anb.csv   # the industry table
//	    weights: vm20           # vm20 | a file of the weight by policy year; blank: vm20
//	    credibility: 0.96       # VM-20 9.C.5's score, typed; blank: 0
//	    claims_duration: 22     # D (9.C.7.b.ii); blank: 0
//	    company_to: 30          # E; blank: M
//	    grade_to: 45            # G; blank: Z
//	    margins: vm20           # vm20 | none; blank: vm20 with vm20 weights, else none
//	    credibility_method: buhlmann   # buhlmann | limited_fluctuation; blank: buhlmann
//	    experience_date: 2019-07-01    # the central point of the company experience
//	    table_date: 2015-07-01         # the industry table's date
//
// The rate in policy year t of a life issued at x is
//
//	W_t · com(x, t)·(1 + company margin) + (1 − W_t) · ind(x, t)·(1 + industry margin)
//
// (MortalityBlend, the one weighted operation; VM-20's weights, 9.C.7.b.vi,
// are one way of setting W, a file of W by policy year another, VM-22
// 11.C's company procedure among them). The assumption's scalar, additive
// and improvement apply to the result as they apply to any table: the
// improvement, one factor by attained age and calendar year from its base
// year, multiplies both rates alike.
//
// Each rate is improved from its own date (OT1c): the company rates from
// the central point of the experience (9.C.2.h), the industry rates from
// the table's date (9.C.3.g), each before its margin and the weighting.
// The table built here holds each rate improved from its date to the
// improvement's base year (com and ind above are those), so the one
// factor the projection applies from the base year completes each: the
// product is the improvement from the table's own date. A blank date is
// the table's own where its file gives one (its "# table date:" header
// line, yearOf), else the improvement's base year (no change to the
// rate). Improvement works in whole calendar years, so a date is read as
// its calendar year. Where one improvement cannot be told for a table
// (it varies by policy, or its scale is by sex and the tables are not),
// the dates are not used, said in the run log.
//
// Product: every product that reads the mortality assumption. Valuation
// basis: VM-20's prudent-estimate mortality (9.C.6, 9.C.7); regime: US
// statutory (NAIC Valuation Manual, Jan. 1, 2026 edition). These calculations have not been vetted. Do not rely on them for valuation reporting.
// The weights and margins are VM-20's. The credibility is
// typed (9.C.5's Limited Fluctuation and Bühlmann methods are not
// calculated); 9.C.6.d–e's margin changes are not built.

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/tables"
)

// MortalityBlend is the one weighted-mortality operation: a company
// experience table graded toward an industry table by policy year, each
// rate with its margin.
type MortalityBlend struct {
	// Company is the company experience table; nil weighs nothing on it
	// (the industry table alone).
	Company *SelectUltimateTable
	// Industry is the industry table.
	Industry *SelectUltimateTable
	// Weights are W_t, the weight on the company rate, for a life issued
	// at issueAge in policy years 1, 2, ...; the last weight holds after.
	// It must end on the same weight at every issue age. nil, or no
	// weights, is 0: the industry table alone.
	Weights func(issueAge int) []float64
	// CompanyMargin and IndustryMargin are each rate's margin at an
	// attained age, a share added to the rate (0.137: × 1.137); nil is
	// none.
	CompanyMargin, IndustryMargin func(attainedAge int) float64
	// CompanyImprovement and IndustryImprovement give each rate's
	// improvement factor at an attained age, applied before its margin,
	// for a block of the given sex (bySex false: neither table has a sex
	// column); nil, or a nil factor, is none.
	CompanyImprovement, IndustryImprovement func(sex Sex, bySex bool) func(attainedAge int) float64
}

// Table builds the weighted table, named name. A keyed table (either) is
// built block by block: each company block with the industry blocks that
// agree with it on the key columns both have, keyed by every key column
// either has.
func (b *MortalityBlend) Table(name string) (*SelectUltimateTable, error) {
	if b.Industry == nil {
		return nil, errors.New("weighted mortality: no industry table")
	}
	if !b.Company.IsAgeTable() || !b.Industry.IsAgeTable() {
		return nil, errors.New("weighted mortality needs tables by attained age or issue age and policy year")
	}
	com := b.Company
	if com == nil {
		com = b.Industry // not read: every weight is 0
	}
	if !com.Keyed() && !b.Industry.Keyed() {
		return b.block(name, b.Company, b.Industry, 0, false)
	}
	ck, cKeys, cBlocks := blocksOf(com)
	ik, iKeys, iBlocks := blocksOf(b.Industry)
	if b.Company == nil {
		ck, cKeys, cBlocks = keyColumns{}, []TableKey{{}}, []*SelectUltimateTable{nil}
	}
	union := keyColumns{sex: ck.sex || ik.sex, smoker: ck.smoker || ik.smoker, class: ck.class || ik.class}
	var keys []string
	for _, c := range []struct {
		on   bool
		name string
	}{{union.sex, "sex"}, {union.smoker, "smoker"}, {union.class, "uw_class"}} {
		if c.on {
			keys = append(keys, c.name)
		}
	}
	out := &SelectUltimateTable{Name: name, blocks: newTableBlocks[*SelectUltimateTable](name, keys)}
	var errs []error
	for i, kc := range cKeys {
		for j, ki := range iKeys {
			if ck.sex && ik.sex && kc.Sex != ki.Sex || ck.smoker && ik.smoker && kc.Smoker != ki.Smoker || ck.class && ik.class && kc.UWClass != ki.UWClass {
				continue
			}
			k := ki
			if ck.sex {
				k.Sex = kc.Sex
			}
			if ck.smoker {
				k.Smoker = kc.Smoker
			}
			if ck.class {
				k.UWClass = kc.UWClass
			}
			t, err := b.block(name, cBlocks[i], iBlocks[j], k.Sex, union.sex)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", union.describe(k), err))
				continue
			}
			out.blocks.add(k, t)
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	if len(out.blocks.order) == 0 {
		return nil, fmt.Errorf("weighted mortality: the company table (%s) and the industry table (%s) have no block in common", com.Name, b.Industry.Name)
	}
	return out, nil
}

// blocksOf is a table's key columns, its blocks' keys and its blocks, in
// file order: an unkeyed table is its one block, with no key columns.
func blocksOf(t *SelectUltimateTable) (keyColumns, []TableKey, []*SelectUltimateTable) {
	if !t.Keyed() {
		return keyColumns{}, []TableKey{{}}, []*SelectUltimateTable{t}
	}
	return t.blocks.keyed, slices.Clone(t.blocks.order), t.blocks.all()
}

// issueAges are the issue ages a table (a block) covers: a select table's
// rows, an ultimate table's ages (QxStrict's).
func issueAges(t *SelectUltimateTable) (first, last int) {
	if t.SelectPeriod == 0 {
		return t.MinIssueAge, t.LastAge()
	}
	return t.MinIssueAge, t.MinIssueAge + len(t.sel) - 1
}

// marginRate is an unkeyed table's rate, improved (improve, nil: not) and
// then with its margin, kept within [0, 1]: 1 where the table has ended
// (SelectUltimateTable.Ended).
func marginRate(t *SelectUltimateTable, improve, margin func(int) float64, issueAge, year int) float64 {
	if t.Ended(issueAge, year) {
		return 1
	}
	q := t.Qx(issueAge, year)
	if improve != nil {
		q = ScaledQ(q, improve(issueAge+year-1))
	}
	if margin == nil {
		return q
	}
	return ScaledQ(q, 1+margin(issueAge+year-1))
}

// block weighs one company block (nil: none) toward one industry block.
// The result is a select table over the issue ages both cover, its select
// period long enough that every later rate depends on the attained age
// alone: past the weights' last policy year, and past the select period of
// each table the last weight leans on. sex is the block's (bySex false:
// neither table has a sex column), for the improvements.
func (b *MortalityBlend) block(name string, com, ind *SelectUltimateTable, sex Sex, bySex bool) (*SelectUltimateTable, error) {
	// The weights over the industry table's issue ages; the company
	// table's narrow them only where a weight leans on it.
	ilo, ihi := issueAges(ind)
	ws := make([][]float64, ihi-ilo+1)
	years, tail, leans := 0, math.NaN(), false
	for x := ilo; x <= ihi; x++ {
		var w []float64
		if b.Weights != nil && com != nil {
			w = b.Weights(x)
		}
		last := 0.0
		if len(w) > 0 {
			last = w[len(w)-1]
		}
		if !math.IsNaN(tail) && last != tail {
			return nil, fmt.Errorf("the weights end on %g at issue age %d but %g at issue age %d: they must end on one weight", tail, ilo, last, x)
		}
		tail, ws[x-ilo], years = last, w, max(years, len(w))
		leans = leans || slices.ContainsFunc(w, func(v float64) bool { return v != 0 })
	}
	lo, hi := ilo, ihi
	if leans {
		cl, ch := issueAges(com)
		lo, hi = max(lo, cl), min(hi, ch)
		if lo > hi {
			return nil, fmt.Errorf("the company table (%s) and the industry table (%s) share no issue age", com.Name, ind.Name)
		}
	}
	weight := func(x, t int) float64 {
		w := ws[x-ilo]
		if t <= len(w) {
			return w[t-1]
		}
		return tail
	}
	period := years
	if tail < 1 {
		period = max(period, ind.SelectPeriod)
	}
	lastAge := ind.LastAge()
	if tail > 0 {
		period = max(period, com.SelectPeriod)
		lastAge = com.LastAge()
		if tail < 1 {
			lastAge = min(lastAge, ind.LastAge())
		}
	}
	var ci, ii func(int) float64
	if b.CompanyImprovement != nil && leans {
		ci = b.CompanyImprovement(sex, bySex)
	}
	if b.IndustryImprovement != nil {
		ii = b.IndustryImprovement(sex, bySex)
	}
	rate := func(x, t int) float64 {
		switch w := weight(x, t); w {
		case 0:
			return marginRate(ind, ii, b.IndustryMargin, x, t)
		case 1:
			return marginRate(com, ci, b.CompanyMargin, x, t)
		default:
			return w*marginRate(com, ci, b.CompanyMargin, x, t) + (1-w)*marginRate(ind, ii, b.IndustryMargin, x, t)
		}
	}
	out := &SelectUltimateTable{Name: name, MinIssueAge: lo, SelectPeriod: period}
	if period == 0 { // an ultimate table: a row per age, read as attained ages
		hi = lastAge
	}
	out.sel = make([][]float64, hi-lo+1)
	for x := lo; x <= hi; x++ {
		row := make([]float64, period)
		for t := 1; t <= period; t++ {
			row[t-1] = rate(x, t)
		}
		out.sel[x-lo] = row
	}
	if period == 0 {
		out.ult = make([]float64, hi-lo+1)
		for i := range out.ult {
			out.ult[i] = rate(lo+i, 1)
		}
		return out, nil
	}
	// The ultimate column: attained ages lo + period to the last age, each
	// read for issue age lo past the select period (rates there depend on
	// the attained age alone).
	n := max(1, lastAge-(lo+period)+1)
	out.ult = make([]float64, n)
	for i := range out.ult {
		out.ult[i] = rate(lo, period+1+i)
	}
	return out, nil
}

// towardFile is the mortality block's toward block: the industry table
// the company table is weighted toward, and how.
type towardFile struct {
	// Table is the industry table: a shipped table or a file. Blank: none,
	// the company table as given.
	Table *tableRef `yaml:"table"`
	// Weights is vm20 (9.C.7.b's grading) or a file of the weight on the
	// company rate by policy year. Blank: vm20.
	Weights     *string  `yaml:"weights"`
	Credibility *float64 `yaml:"credibility" blank:"0" blankclass:"feature" blankhelp:"under 20%, the industry table alone"`
	// ClaimsDuration is D: the last policy duration with 50 or more claims.
	ClaimsDuration *int `yaml:"claims_duration" blank:"0" blankclass:"feature"`
	// CompanyTo is E and GradeTo G, capped at M and Z.
	CompanyTo *int `yaml:"company_to" blank:"the most VM-20 permits (M)" blankclass:"feature"`
	GradeTo   *int `yaml:"grade_to" blank:"the most VM-20 permits (Z)" blankclass:"feature"`
	// Margins is vm20 (9.C.6) or none. Blank: vm20 with vm20 weights, else
	// none.
	Margins *string `yaml:"margins"`
	// CredibilityMethod is how the credibility was found, which picks
	// 9.C.6.b's company margin table: buhlmann (9.C.6.b.ii) or
	// limited_fluctuation (9.C.6.b.iii). Blank: buhlmann.
	CredibilityMethod *string `yaml:"credibility_method"`
	// ExperienceDate is the central point of the experience behind the
	// company table and TableDate the industry table's date (YYYY-MM-DD):
	// each rate is improved from its date's calendar year. Blank: the
	// table's own date where it is a shipped table that has one, else the
	// improvement's base year.
	ExperienceDate *string `yaml:"experience_date"`
	TableDate      *string `yaml:"table_date"`
}

// The toward block's choices.
const (
	towardVM20               = "vm20"
	towardNone               = "none"
	credibilityBuhlmann      = "buhlmann"
	credibilityLimitedFluct  = "limited_fluctuation"
	towardKey                = "mortality.toward"
	vm20CredibilityThreshold = 20 // percent: below it, the industry table alone (9.C.7.a)
)

// mortalityToward is a loaded toward block: what weighs each company
// table it is given (blend), and the run-log lines it collected.
type mortalityToward struct {
	industry *SelectUltimateTable
	weights  func(issueAge int) []float64
	cm, im   func(attainedAge int) float64
	grading  *vm20Grading // nil for a weights file
	notes    []string
	// comYear and indYear are the calendar years the company and the
	// industry rates are improved from (0: the improvement's base year);
	// a blank experience date is each company table's own (yearOf).
	comYear, indYear int
	// base is the assumptions file the block is read from: a company
	// table's path is relative to it, as its loader reads it (cached).
	base string
	// improvement is the basis's one mortality improvement (nil: none
	// set, or one that cannot be told for a table); varying are its
	// values where it differs by policy.
	improvement *MortalityImprovement
	varying     []MortalityImprovement
	mu          sync.Mutex
	said        []string // run-log lines on dates not used, once each
}

// yearOf is the calendar year a table's rates are improved from: typed
// (the year of the date given), else the table's own date where its file
// gives one (its "# table date:" header line, CL4a: the shipped 2015
// VBT's, VM-20 9.C.3.g's 2015-07-01), else 0 (the improvement's base
// year).
func yearOf(typed int, file string) int {
	if typed != 0 {
		return typed
	}
	f, err := yamlx.Open(strings.TrimSpace(TableRef(file).Filename()))
	if err != nil {
		return 0
	}
	defer f.Close()
	m, err := yamlx.ReadTableMetadata(f)
	if err != nil || m.TableDate == "" {
		return 0
	}
	if t, err := yamlx.ParseDate(m.TableDate); err == nil {
		return t.Year()
	}
	return 0
}

// improveFrom gives the toward block the basis's mortality improvement,
// which improves each table from its own date (historical).
func (t *mortalityToward) improveFrom(v Varying[MortalityImprovement]) {
	vals := v.Values()
	if v.IsFlat() && len(vals) == 1 {
		t.improvement = &vals[0]
		return
	}
	t.varying = vals
}

// say keeps a run-log line, once.
func (t *mortalityToward) say(line string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !slices.Contains(t.said, line) {
		t.said = append(t.said, line)
	}
}

// historical is the improvement of a table's rates from the calendar year
// they are dated (year; 0: the improvement's base year, none) to the
// improvement's base year, from which the projection's factor carries on:
// together, the improvement from the table's own date (9.C.2.h, 9.C.3.g).
// nil where there is none to apply. The dates are not used, with a
// run-log line, where one improvement cannot be told for the table: it
// varies by policy, or its scale is by sex and the tables are not.
func (t *mortalityToward) historical(year int) func(sex Sex, bySex bool) func(attainedAge int) float64 {
	if year == 0 {
		return nil
	}
	const unused = "so each table's own date is not used: every rate is improved from the improvement's base year"
	if slices.ContainsFunc(t.varying, func(mi MortalityImprovement) bool { return !mi.IsZero() && mi.BaseYear != year }) {
		t.say("prudent-estimate mortality: mortality improvement varies by policy, " + unused)
		return nil
	}
	if t.improvement == nil || t.improvement.IsZero() || t.improvement.BaseYear == year {
		return nil
	}
	return func(sex Sex, bySex bool) func(int) float64 {
		mi := *t.improvement
		if mi.Scale.SexDistinct() {
			if !bySex {
				t.say("prudent-estimate mortality: the improvement scale is by sex and the mortality tables are not, " + unused)
				return nil
			}
			if mi, _ = mi.ForSex(sex); mi.IsZero() { // no rows for the sex: not improved
				return nil
			}
		}
		// The table's rates applying in year, improved year by year to
		// the base year: Factor's own arithmetic, with no limit of years.
		from := MortalityImprovement{Rate: mi.Rate, Scale: mi.Scale, Type: Generational, BaseYear: year}
		base := mi.BaseYear
		return func(age int) float64 { return from.Factor(age, base, base) }
	}
}

// choices are what decide which of VM-20's prescribed tables the toward
// block reads: its weights (vm20, or a file; blank: vm20), its margins
// (vm20 or none; blank: vm20 with vm20 weights, else none) and its
// credibility in whole percent (the tables read it rounded to the nearest
// whole percent). build and prescribedReads read them here, once.
func (f *towardFile) choices() (weights, margins string, pct int, err error) {
	margins, err = optionalChoice(f.Margins, towardKey+".margins", towardNone, towardVM20, towardNone)
	weights = towardVM20
	if f.Weights != nil && strings.TrimSpace(*f.Weights) != "" {
		weights = strings.TrimSpace(*f.Weights)
	}
	if f.Margins == nil && weights == towardVM20 {
		margins = towardVM20
	}
	pct = int(math.Round(yamlx.DeclaredValue(f, "Credibility", f.Credibility) * 100))
	return weights, margins, pct, err
}

// prescribedReads are the prescribed tables (their paths in
// tables.Prescribed) a run reads for the toward block (build): VM-20's
// Grading Table when it weighs by VM-20 at a credibility of 20% or more
// (newVM20Grading), and the three margin tables when its margins are
// VM-20's (vm20Margins reads the three at once); none when the block gives
// no industry table.
func (f *towardFile) prescribedReads() []string {
	if f == nil || f.Table == nil || strings.TrimSpace(string(*f.Table)) == "" {
		return nil
	}
	weights, margins, pct, _ := f.choices()
	var out []string
	if weights == towardVM20 && pct >= vm20CredibilityThreshold {
		out = append(out, vm20GradingFile)
	}
	if margins == towardVM20 {
		out = append(out, vm20BuhlmannFile, vm20LimitedFluct, vm20IndustryMargin)
	}
	return out
}

// PrescribedTablesRead are the prescribed tables (their paths in
// tables.Prescribed, the read in prescribedRows) a run reads for the
// liability assumptions file at path, loaded as a run loads it (its
// extends chain merged): its mortality's toward block's (prescribedReads).
// None for a file with no toward block, or one that does not load. XL2a's
// export lists them for a model whose lines or sensitivities name the
// file.
func PrescribedTablesRead(path string) []string {
	var f liabilityFile
	_, err := yamlx.LoadWith(path, Options(nil), &f)
	if decoded := (*yamlx.DecodeErrors)(nil); err != nil && (!errors.As(err, &decoded) || !decoded.Complete) {
		return nil
	}
	if f.Mortality == nil {
		return nil
	}
	return f.Mortality.Toward.prescribedReads()
}

// build reads the toward block of the file at path (nil when the block
// gives no industry table: the company table as given).
func (f *towardFile) build(path string) (*mortalityToward, error) {
	if f == nil {
		return nil, nil
	}
	var errs []error
	at := func(k string) string { return towardKey + "." + k }
	weights, margins, pct, err := f.choices()
	errs = append(errs, err)
	method, err := optionalChoice(f.CredibilityMethod, at("credibility_method"), credibilityBuhlmann, credibilityBuhlmann, credibilityLimitedFluct)
	errs = append(errs, err)
	if f.Table == nil || strings.TrimSpace(string(*f.Table)) == "" { // no industry table: the company table as given
		return nil, errors.Join(errs...)
	}
	t := &mortalityToward{base: path}
	if t.industry, err = LoadSelectUltimateCSV(TablePath(path, strings.TrimSpace(string(*f.Table)))); err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", at("table"), err))
	}
	cred := yamlx.DeclaredValue(f, "Credibility", f.Credibility)
	if cred < 0 || cred > 1 {
		errs = append(errs, fmt.Errorf("%s: %v is a share from 0 to 1 (0.96 is 96%%)", at("credibility"), cred))
	}
	whole := func(k string, p *int) int {
		if p != nil && *p < 0 {
			errs = append(errs, fmt.Errorf("%s: %d is a number of policy years, 0 or more", at(k), *p))
			return 0
		}
		if p == nil {
			return 0
		}
		return *p
	}
	date := func(k string, p *string) int {
		if p == nil || strings.TrimSpace(*p) == "" {
			return 0
		}
		d, err := yamlx.ParseDate(*p)
		if err == nil && (d.Year() < scaleFirstYear || d.Year() > 2200) {
			err = fmt.Errorf("%s is outside %d-2200", strings.TrimSpace(*p), scaleFirstYear)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", at(k), err))
			return 0
		}
		return d.Year()
	}
	t.comYear = date("experience_date", f.ExperienceDate)
	t.indYear = yearOf(date("table_date", f.TableDate), TablePath(path, strings.TrimSpace(string(*f.Table))))
	d := whole("claims_duration", f.ClaimsDuration)
	whole("company_to", f.CompanyTo)
	whole("grade_to", f.GradeTo)
	if weights == towardVM20 {
		g, err := newVM20Grading(pct, d, f.CompanyTo, f.GradeTo)
		errs = append(errs, err)
		t.grading = g
		if g != nil {
			t.weights = g.weights
		}
	} else {
		w, err := weightsFile(path, weights)
		errs = append(errs, err)
		t.weights = func(int) []float64 { return w }
	}
	if margins == towardVM20 {
		m, err := vm20Margins()
		errs = append(errs, err)
		if m != nil {
			company := m.buhlmann
			if method == credibilityLimitedFluct {
				company = m.limitedFluctuation
			}
			t.cm = func(age int) float64 { return company.at(age, pct) }
			t.im = func(age int) float64 { return m.industry.at(age, 0) }
		}
		if pct < vm20CredibilityThreshold {
			// 9.C.7.a: under 20%, the industry table with its margin,
			// whatever weighs the company table (a weights file too: the
			// company rates and their margin are not read).
			t.weights = nil
		}
	}
	if weights == towardVM20 || margins == towardVM20 {
		t.notes = append(t.notes, "prudent-estimate mortality on VM-20's grading and margins (9.C.6, 9.C.7): "+yamlx.UnvettedNote)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return t, nil
}

// blend weighs the company table (nil: none, the industry table alone),
// read from file, toward the industry table.
func (t *mortalityToward) blend(com *SelectUltimateTable, file string) (*SelectUltimateTable, error) {
	b := MortalityBlend{Company: com, Industry: t.industry, Weights: t.weights, CompanyMargin: t.cm, IndustryMargin: t.im,
		IndustryImprovement: t.historical(t.indYear)}
	if com != nil && t.weights != nil {
		b.CompanyImprovement = t.historical(yearOf(t.comYear, TablePath(t.base, file)))
	}
	name := t.industry.Name
	if com != nil {
		name = com.Name + " toward " + t.industry.Name
	}
	out, err := b.Table(name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", towardKey, err)
	}
	if t.grading != nil && !t.grading.industryOnly && com != nil {
		t.grading.record(out)
	}
	return out, nil
}

// over is load (the company table at a path) with each table read weighed
// toward the industry table, once per path; a blank path is no company
// table (the industry table alone).
func (t *mortalityToward) over(load func(string) (*SelectUltimateTable, error)) func(string) (*SelectUltimateTable, error) {
	seen := map[string]*SelectUltimateTable{}
	return func(p string) (*SelectUltimateTable, error) {
		p = strings.TrimSpace(p)
		if b, ok := seen[p]; ok {
			return b, nil
		}
		var com *SelectUltimateTable
		if p != "" {
			c, err := load(p)
			if err != nil {
				return nil, err
			}
			com = c
		}
		b, err := t.blend(com, p)
		if err != nil {
			return nil, err
		}
		seen[p] = b
		return b, nil
	}
}

// warnings are the run-log lines: the unvetted note, and where the company
// period or the grading was capped at what VM-20 permits.
func (t *mortalityToward) warnings() []string {
	out := slices.Clone(t.notes)
	if t.grading != nil {
		out = append(out, t.grading.capNotes()...)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return append(out, t.said...)
}

// weightsFile reads a file of the weight on the company rate by policy
// year (policy_year,rate), each from 0 to 1, the last holding after; it
// varies by policy year only.
func weightsFile(path, file string) ([]float64, error) {
	key := towardKey + ".weights"
	v, err := loadRateTableReading(path, &rateTableFile{File: file}, key, []string{IndexPolicyYear}, false)
	if err != nil {
		return nil, err
	}
	if len(v.rules) != 1 || v.table != nil && len(v.table.cols) > 0 || v.rules[0].ages != nil || v.rules[0].grid != nil {
		return nil, fmt.Errorf("%s (%s): the weights vary by policy year only (policy_year,rate)", key, file)
	}
	w := v.rules[0].value
	for i, x := range w {
		if x < 0 || x > 1 {
			return nil, fmt.Errorf("%s (%s): policy year %d's weight %g is not from 0 to 1", key, file, i+1, x)
		}
	}
	return w, nil
}

// vm20Grading is VM-20 9.C.7.b's grading for one credibility: A, B and C
// from the Grading Table, D, and the company's E and G (nil: the most
// permitted); record notes where E or G was capped.
type vm20Grading struct {
	industryOnly bool // credibility under 20% (9.C.7.a)
	a, b, c, d   int
	e, g         *int
	mu           sync.Mutex
	cappedE      [2]int // first and last issue age E was capped at, {-1, -1} for none
	cappedG      [2]int
	raisedG      [2]int // first and last issue age G, typed below E, was raised to it
}

// newVM20Grading is the grading for a credibility of pct percent (rounded
// to the nearest whole percent), D, E and G.
func newVM20Grading(pct, d int, e, g *int) (*vm20Grading, error) {
	v := &vm20Grading{d: d, e: e, g: g, cappedE: [2]int{-1, -1}, cappedG: [2]int{-1, -1}, raisedG: [2]int{-1, -1}}
	if pct < vm20CredibilityThreshold {
		v.industryOnly = true
		return v, nil
	}
	rows, err := vm20GradingTable()
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.from <= pct {
			v.a, v.b, v.c = r.a, r.b, r.c
		}
	}
	return v, nil
}

// limits are S, M and Z for a life issued at x (9.C.7.b.iii–iv), and E and
// G as given, capped at M and Z (G no less than E).
func (v *vm20Grading) limits(x int) (s, m, z, e, g int) {
	s = min(v.a, v.d)
	m = max(0, min(s+v.b, 100-x))
	z = max(0, min(s+v.c, 100-x))
	e, g = m, z
	if v.e != nil {
		e = min(*v.e, m)
	}
	if v.g != nil {
		g = min(*v.g, z)
	}
	return s, m, z, e, max(g, e)
}

// weights are W_t for a life issued at x, t = 1 to G + 1 (9.C.7.b.vi): 1
// to E, grading linearly to 0 by G + 1, and 0 after.
func (v *vm20Grading) weights(x int) []float64 {
	if v.industryOnly {
		return nil
	}
	_, _, _, e, g := v.limits(x)
	w := make([]float64, g+1)
	for t := 1; t <= g; t++ {
		if t <= e {
			w[t-1] = 1
		} else {
			w[t-1] = float64(g+1-t) / float64(g+1-e)
		}
	}
	return w
}

// record notes the issue ages of a table built on the grading where E or
// G was capped, or G raised to E (capNotes).
func (v *vm20Grading) record(t *SelectUltimateTable) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, b := range t.Blocks() {
		lo, hi := issueAges(b)
		if b.SelectPeriod == 0 {
			continue // an ultimate table: no weight leans on the company
		}
		for x := lo; x <= hi; x++ {
			_, m, z, e, _ := v.limits(x)
			if v.e != nil && *v.e > m {
				v.cappedE = widen(v.cappedE, x)
			}
			if v.g != nil && *v.g > z {
				v.cappedG = widen(v.cappedG, x)
			}
			if v.g != nil && *v.g < e {
				v.raisedG = widen(v.raisedG, x)
			}
		}
	}
}

// widen is the span r of issue ages, with x in it.
func widen(r [2]int, x int) [2]int {
	if r[0] < 0 || x < r[0] {
		r[0] = x
	}
	r[1] = max(r[1], x)
	return r
}

// capNotes say, once each, where E and G were above the most VM-20
// permits (9.C.7.b.iv) and were capped, and where G, typed below E, was
// raised to it.
func (v *vm20Grading) capNotes() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []string
	ages := func(r [2]int) string {
		if r[0] == r[1] {
			return fmt.Sprintf("issue age %d", r[0])
		}
		return fmt.Sprintf("issue ages %d to %d", r[0], r[1])
	}
	note := func(what string, given *int, r [2]int, limit string) {
		if r[0] < 0 {
			return
		}
		out = append(out, fmt.Sprintf("prudent-estimate mortality: the %s (policy year %d) is past the most VM-20 9.C.7.b.iv permits (%s) at %s; it is capped there", what, *given, limit, ages(r)))
	}
	note("last year on company rates", v.e, v.cappedE, "M")
	note("last year of the grading", v.g, v.cappedG, "Z")
	if v.raisedG[0] >= 0 {
		out = append(out, fmt.Sprintf("prudent-estimate mortality: the last year of the grading (policy year %d) is before the last year on company rates at %s; it is raised to that year", *v.g, ages(v.raisedG)))
	}
	return out
}

// VM-20's prescribed tables, embedded (tables.Prescribed).
const (
	vm20GradingFile    = "USA_Mortality/vm20_grading.csv"
	vm20BuhlmannFile   = "USA_Mortality/vm20_margins/company_buhlmann.csv"
	vm20LimitedFluct   = "USA_Mortality/vm20_margins/company_limited_fluctuation.csv"
	vm20IndustryMargin = "USA_Mortality/vm20_margins/industry.csv"
)

// gradingRow is a row of the Grading Table: from its credibility (whole
// percent) to the next row's, A, B and C.
type gradingRow struct{ from, a, b, c int }

// vm20GradingTable is the Grading Table (9.C.7.b.i), read once.
var vm20GradingTable = sync.OnceValues(func() ([]gradingRow, error) {
	rows, err := prescribedRows(vm20GradingFile, "credibility", "a", "b", "c")
	if err != nil {
		return nil, err
	}
	out := make([]gradingRow, len(rows))
	for i, r := range rows {
		out[i] = gradingRow{int(r[0]), int(r[1]), int(r[2]), int(r[3])}
	}
	return out, nil
})

// bandTable is a margin table: a margin by attained age and credibility,
// each band from its row's value to the next row's (ages and creds
// ascending; one credibility band, 0, for the industry table).
type bandTable struct {
	ages, creds []int
	cells       []float64 // [age band][credibility band]
}

// at is the margin at an attained age and credibility (whole percent):
// the last band starting at or below each; below the first, the first.
func (t *bandTable) at(age, cred int) float64 {
	band := func(xs []int, v int) int {
		i, _ := slices.BinarySearch(xs, v+1)
		return max(0, i-1)
	}
	return t.cells[band(t.ages, age)*len(t.creds)+band(t.creds, cred)]
}

// vm20MarginTables are 9.C.6's margins for the 2015 VBT.
type vm20MarginTables struct{ buhlmann, limitedFluctuation, industry *bandTable }

// vm20Margins are 9.C.6's margin tables, read once.
var vm20Margins = sync.OnceValues(func() (*vm20MarginTables, error) {
	company := func(file string) (*bandTable, error) {
		rows, err := prescribedRows(file, "attained_age", "credibility", "margin")
		if err != nil {
			return nil, err
		}
		t := &bandTable{}
		for _, r := range rows {
			if a := int(r[0]); len(t.ages) == 0 || t.ages[len(t.ages)-1] != a {
				t.ages = append(t.ages, a)
			}
			if c := int(r[1]); len(t.ages) == 1 {
				t.creds = append(t.creds, c)
			}
			t.cells = append(t.cells, r[2])
		}
		if len(t.cells) != len(t.ages)*len(t.creds) || !slices.IsSorted(t.ages) || !slices.IsSorted(t.creds) {
			return nil, fmt.Errorf("%s: not a full grid of attained ages by credibility", file)
		}
		return t, nil
	}
	m := &vm20MarginTables{}
	var err error
	if m.buhlmann, err = company(vm20BuhlmannFile); err != nil {
		return nil, err
	}
	if m.limitedFluctuation, err = company(vm20LimitedFluct); err != nil {
		return nil, err
	}
	rows, err := prescribedRows(vm20IndustryMargin, "attained_age", "margin")
	if err != nil {
		return nil, err
	}
	m.industry = &bandTable{creds: []int{0}}
	for _, r := range rows {
		m.industry.ages = append(m.industry.ages, int(r[0]))
		m.industry.cells = append(m.industry.cells, r[1])
	}
	if !slices.IsSorted(m.industry.ages) {
		return nil, fmt.Errorf("%s: attained ages out of order", vm20IndustryMargin)
	}
	return m, nil
})

// prescribedRows reads an embedded prescribed table (after its source
// line) whose header is header: every cell a finite number, the band
// columns (all but the last) whole numbers.
func prescribedRows(file string, header ...string) ([][]float64, error) {
	f, err := tables.Prescribed.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	recs, lines, err := readTableRows(f.(fs.File))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if len(recs) < 2 || !slices.Equal(recs[0], header) {
		return nil, fmt.Errorf("%s: the header must be %s", file, strings.Join(header, ","))
	}
	out := make([][]float64, 0, len(recs)-1)
	for i, rec := range recs[1:] {
		if len(rec) != len(header) {
			return nil, fmt.Errorf("%s line %d: want %d cells", file, lines[i+1], len(header))
		}
		row := make([]float64, len(rec))
		for j, c := range rec {
			x, err := yamlx.ParseFinite(strings.TrimSpace(c))
			if err != nil || j < len(rec)-1 && x != math.Trunc(x) {
				return nil, fmt.Errorf("%s line %d: bad cell %q", file, lines[i+1], c)
			}
			row[j] = x
		}
		out = append(out, row)
	}
	return out, nil
}
