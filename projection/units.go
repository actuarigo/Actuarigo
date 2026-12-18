package projection

// Reporting units: the rule set that assigns each in-force record to a
// reporting unit (IFRS 17 cohort, VM-20 reserving category, LDTI
// issue-year cohort, J-GAAP risk category) by rules over its fields. A
// rule set is a file (format_version 1, extends allowed):
//
//	units:
//	  name: ldti_cohort
//	  key:                                # the label is the parts joined by "/"
//	    - {line: name}                    # name | product | entity | block | cohort_product | treaty | treaty_cohort (a reporting basis's: SetEntities, SetLineValues)
//	    - {issue_year: calendar}          # calendar | fiscal (the entity's year end)
//	    - {field: plan_code}
//	    - {attribute: portfolio}          # a layout attribute
//	    - {map: {field: plan_code, values: {T10: term}, default: other}}
//	    - {bands: {field: issue_date, edges: [2017-01-01, 2029-01-01], labels: [a, b, c]}}
//	    - {basis: secondary_guarantees}   # yes | no: the line's basis has a secondary_guarantees block
//
// A map may read several parts instead of one field (of:, each a line,
// issue_year, field, attribute or basis part; their values joined by "/"
// are the text looked up in values):
//
//	    - {map: {of: [{line: product}, {basis: secondary_guarantees}], values: {term/no: term, ul/yes: ulsg}, default: all_other}}
//
// Every part must give a value. A record with none (an unmapped plan code
// without a default, a blank attribute), or with a value containing "/"
// (the character that joins the parts, so two tuples never print the same
// label), is an error from Label; the runner rejects the record with that
// reason. Pure: Label reads its
// arguments only. Stickiness across periods is in unitsfile.go (Assign).
//
// A key part may read a per-record value a run computed:
//
//	    - {result: profitability, from: inception_test}
//
// from names a run step of the plan; result names a column of its lines'
// policy_summary output (VB01_12c), whose text is the part's value. A run
// step over several scenarios needs the part to name one (scenario: 3;
// OT2d); a step with one projection needs none. With
// edges and labels the value is a number put in a band:
//
//	    - {result: pv_outgo_less_premiums, from: base, edges: [0], labels: [profitable, onerous]}
//
// A value on an edge is in the band below it (labels[i] holds the values
// above edges[i-1] up to and including edges[i]), so the line above reads
// "onerous when the PV of net cash flow at issue is above 0". A value that
// is one of the labels the file declares is that band whole: the step that
// read the record put it in the band itself (IFRS 17's fresh start). An edge may
// name a setting the reader supplies (setting.<name>, LoadUnitRulesWith):
// the rule set is then read with that number in, and its SHA256 covers the
// number. A blank setting is allowed for the lowest edge only: that edge is
// minus infinity, so its band below holds no record and is dropped. A
// setting's edge equal to the edge next to it leaves the band between them
// empty: that band is dropped, and the two are one edge.
//
// and the rule set may say sticky: true (a record keeps the unit it was first
// given: groups.csv, unitsfile.go; the line then needs a policy number column).

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// MonthDay is a month and day of the month: an entity's fiscal year end.
// The zero value is 12-31.
type MonthDay struct {
	Month time.Month
	Day   int
}

type unitKind int

const (
	unitLine unitKind = iota
	unitIssueYear
	unitField
	unitAttribute
	unitMap
	unitBands
	unitResult
	unitBasis
)

// UnitBasisAttributes are the attributes of a line's basis a rule may read
// with basis: (US2b): secondary_guarantees, yes when the line's basis has a
// secondary_guarantees block (Line.SecondaryGuarantees), else no.
var UnitBasisAttributes = []string{"secondary_guarantees"}

type unitPart struct {
	kind     unitKind
	arg      string // line: name|product; issue_year: calendar|fiscal; field, attribute, map and bands: the name read; result: the column
	from     string // result: the step that produced the per-record table
	scenario int    // result: the scenario of the step read (0: not named, the step's one projection)
	values   map[string]string
	def      string
	hasDef   bool
	edges    []float64 // bands: dates as Unix days when the field is issue_date; result: the value's bands (nil: the value is the label)
	labels   []string
	declared []string // result: the labels as the file declares them, before a band is dropped
	dateEdge bool
	of       []unitPart // map: the parts whose joined values are looked up (nil: arg is the field)
}

// UnitRules is a loaded rule set.
type UnitRules struct {
	Name   string
	Path   string
	SHA256 string
	parts  []unitPart
	fiscal bool // some part reads the fiscal year
	sticky bool // sticky: true
	// labels are the units' values in words (labels:, US4), by value.
	labels map[string]string
	// entities are each line's entity, by line name (SetEntities): what a
	// line: entity part reads.
	entities map[string]string
	// lineValues are a reporting basis's values of each line for the line
	// parts of UnitLineValues (SetLineValues), by part then line name.
	lineValues map[string]map[string]string
}

// UnitLineValues are the line parts a reporting basis gives each line's
// value of (SetLineValues): IFRS 17's cohort block and product parts (a
// line's block, or (no block) where it is in none; its product type, or
// whole_block) and the treaty of a line's reinsurance held and that
// treaty's cohort.
var UnitLineValues = []string{"block", "cohort_product", "treaty", "treaty_cohort"}

// SetLineValues gives the rule set each line's value of the line part
// part (one of UnitLineValues), by line name; a line given none has no
// value (its records have no unit). Never read from a file: the reporting
// compiler sets it on the rules it loaded.
func (u *UnitRules) SetLineValues(part string, m map[string]string) {
	if u.lineValues == nil {
		u.lineValues = map[string]map[string]string{}
	}
	u.lineValues[part] = maps.Clone(m)
}

// WithLineValues is a copy of the rule set whose line parts of
// UnitLineValues read values (by part) for line, the other lines' values
// as the rule set's: a view a reporting basis assigns one membership of a
// record with (IFRS 17's reinsurance held: one view per treaty of a line).
func (u *UnitRules) WithLineValues(line string, values map[string]string) *UnitRules {
	c := *u
	c.lineValues = map[string]map[string]string{}
	for part, m := range u.lineValues {
		c.lineValues[part] = maps.Clone(m)
	}
	for part, v := range values {
		if c.lineValues[part] == nil {
			c.lineValues[part] = map[string]string{}
		}
		c.lineValues[part][line] = v
	}
	return &c
}

// SetEntities gives the rule set each line's entity, by line name, for its
// line: entity parts (a line of no entity reads DefaultEntity). Never read
// from a file: the reporting compiler sets it on the rules it loaded.
func (u *UnitRules) SetEntities(m map[string]string) { u.entities = maps.Clone(m) }

// Words is a unit value in words: the rule set's labels: entry for it, else
// the value with its underscores as spaces.
func (u *UnitRules) Words(value string) string {
	if u != nil {
		if w, ok := u.labels[value]; ok {
			return w
		}
	}
	return strings.ReplaceAll(value, "_", " ")
}

// Labels are the rule set's labels: (value → words), nil for none.
func (u *UnitRules) Labels() map[string]string {
	if u == nil {
		return nil
	}
	return maps.Clone(u.labels)
}

// UnitFields are the in-force fields a rule may read with field, map and bands.
var UnitFields = []string{"plan_code", "issue_date", "issue_age", "sex", "uw_class", "smoker", "cohort", "treaty"}

type unitsDoc struct {
	Units *unitsBody `yaml:"units"`
}

type unitsBody struct {
	Name   *string       `yaml:"name"`
	Sticky *bool         `yaml:"sticky"`
	Key    []unitPartDoc `yaml:"key"`
	// Labels are the units' values in words (a reporting category's, US4);
	// blank: the value itself.
	Labels map[string]string `yaml:"labels"`
}

type unitPartDoc struct {
	Line      *string       `yaml:"line"`
	IssueYear *string       `yaml:"issue_year"`
	Field     *string       `yaml:"field"`
	Attribute *string       `yaml:"attribute"`
	Map       *unitMapDoc   `yaml:"map"`
	Bands     *unitBandsDoc `yaml:"bands"`
	Result    *string       `yaml:"result"`
	Basis     *string       `yaml:"basis"`
	From      *string       `yaml:"from"`
	Scenario  *int          `yaml:"scenario" blank:"0" blankclass:"feature"` // result only: the scenario of a run step over several (blank: the step's one projection)
	Edges     []string      `yaml:"edges"`                                   // result only: bands of the value
	Labels    []string      `yaml:"labels"`                                  // result only: one more than edges
}

type unitMapDoc struct {
	Field   *string           `yaml:"field"`
	Of      []unitPartDoc     `yaml:"of"`
	Values  map[string]string `yaml:"values"`
	Default *string           `yaml:"default"`
}

type unitBandsDoc struct {
	Field  *string  `yaml:"field"`
	Edges  []string `yaml:"edges"`
	Labels []string `yaml:"labels"`
}

// LoadUnitRules reads and checks the rule set at path.
func LoadUnitRules(path string) (*UnitRules, error) {
	return LoadUnitRulesWith(path, nil)
}

// UnitEdgeSetting is a setting a result part's edge names
// (setting.<name>): its number, or blank.
type UnitEdgeSetting func(name string) (x float64, blank bool, err error)

// LoadUnitRulesWith reads the rule set at path as LoadUnitRules does, with
// setting gives the settings its result parts' edges name (nil: an edge
// naming a setting is an error). The rule set's SHA256 is the file's, and
// the settings' numbers when it names any.
func LoadUnitRulesWith(path string, setting UnitEdgeSetting) (*UnitRules, error) {
	var d unitsDoc
	ld, err := yamlx.LoadWith(path, yamlx.Options{}, &d)
	if err != nil {
		return nil, err
	}
	b := &unitBuild{setting: setting}
	u, err := b.rules(d)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	u.Path, u.SHA256 = path, ld.SHA256
	if len(b.read) > 0 {
		sum := sha256.Sum256([]byte(ld.SHA256 + "\n" + strings.Join(b.read, "\n")))
		u.SHA256 = hex.EncodeToString(sum[:])
	}
	return u, nil
}

// unitBuild reads a rule set: the settings its edges name and what each
// read (name=value, or name blank), in order.
type unitBuild struct {
	setting UnitEdgeSetting
	read    []string
}

// ParseUnitRules reads a rule set from its text (a rule set the program
// writes, such as the US stat rule table's, US2b): checked as LoadUnitRules
// checks a file; path names it in messages and in Path.
func ParseUnitRules(raw []byte, path string) (*UnitRules, error) {
	var d unitsDoc
	if err := yamlx.Decode(raw, &d); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	u, err := (&unitBuild{}).rules(d)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	sum := sha256.Sum256(raw)
	u.Path, u.SHA256 = path, hex.EncodeToString(sum[:])
	return u, nil
}

func (ub *unitBuild) rules(d unitsDoc) (*UnitRules, error) {
	if d.Units == nil {
		return nil, fmt.Errorf("units is required")
	}
	b := d.Units
	if b.Name == nil || strings.TrimSpace(*b.Name) == "" {
		return nil, fmt.Errorf("units.name is required: it names the grouping in the output files")
	}
	if len(b.Key) == 0 {
		return nil, fmt.Errorf("units.key is required: list the parts of the unit label")
	}
	u := &UnitRules{Name: strings.TrimSpace(*b.Name), sticky: b.Sticky != nil && *b.Sticky, labels: maps.Clone(b.Labels)}
	for i, pd := range b.Key {
		p, err := ub.part(pd)
		if err != nil {
			return nil, fmt.Errorf("units.key[%d]: %w", i, err)
		}
		if p.kind == unitIssueYear && p.arg == "fiscal" {
			u.fiscal = true
		}
		for _, sp := range p.of {
			if sp.kind == unitIssueYear && sp.arg == "fiscal" {
				u.fiscal = true
			}
		}
		u.parts = append(u.parts, p)
	}
	return u, nil
}

func checkUnitField(name *string, where string) (string, error) {
	if name == nil || strings.TrimSpace(*name) == "" {
		return "", fmt.Errorf("%s.field is required (one of %s)", where, strings.Join(UnitFields, ", "))
	}
	f := strings.TrimSpace(*name)
	if !slices.Contains(UnitFields, f) {
		return "", fmt.Errorf("%s.field %q is not a field a rule can read (one of %s)", where, f, strings.Join(UnitFields, ", "))
	}
	return f, nil
}

func (ub *unitBuild) part(d unitPartDoc) (unitPart, error) {
	if d.From != nil && d.Result == nil {
		return unitPart{}, fmt.Errorf("from goes with result")
	}
	if d.Scenario != nil && d.Result == nil {
		return unitPart{}, fmt.Errorf("scenario goes with result")
	}
	if (d.Edges != nil || d.Labels != nil) && d.Result == nil {
		return unitPart{}, fmt.Errorf("edges and labels go with result (bands has its own)")
	}
	n := 0
	for _, set := range []bool{d.Line != nil, d.IssueYear != nil, d.Field != nil, d.Attribute != nil, d.Map != nil, d.Bands != nil, d.Result != nil, d.Basis != nil} {
		if set {
			n++
		}
	}
	if n != 1 {
		return unitPart{}, fmt.Errorf("a part has exactly one of line, issue_year, field, attribute, map, bands, result, basis")
	}
	switch {
	case d.Basis != nil:
		a := strings.TrimSpace(*d.Basis)
		if !slices.Contains(UnitBasisAttributes, a) {
			return unitPart{}, fmt.Errorf("basis %q is not an attribute of a line's basis a rule can read (one of %s)", a, strings.Join(UnitBasisAttributes, ", "))
		}
		return unitPart{kind: unitBasis, arg: a}, nil
	case d.Result != nil:
		name := strings.TrimSpace(*d.Result)
		if name == "" {
			return unitPart{}, fmt.Errorf("result needs the name of a column")
		}
		if d.From == nil || strings.TrimSpace(*d.From) == "" {
			return unitPart{}, fmt.Errorf("result %q needs from: the derived step that produces it", name)
		}
		p := unitPart{kind: unitResult, arg: name, from: strings.TrimSpace(*d.From)}
		if d.Scenario != nil {
			if *d.Scenario < 0 { // 0, as blank: not named
				return unitPart{}, fmt.Errorf("result %q: scenario %d: a scenario number, from 1 (0 or blank: none named)", name, *d.Scenario)
			}
			p.scenario = *d.Scenario
		}
		if d.Edges == nil && d.Labels == nil {
			return p, nil
		}
		if len(d.Edges) == 0 {
			return unitPart{}, fmt.Errorf("result %q: labels need edges", name)
		}
		if len(d.Labels) != len(d.Edges)+1 {
			return unitPart{}, fmt.Errorf("result %q: labels has %d labels: %d edges need %d", name, len(d.Labels), len(d.Edges), len(d.Edges)+1)
		}
		for _, l := range d.Labels {
			if strings.TrimSpace(l) == "" {
				return unitPart{}, fmt.Errorf("result %q: labels has a blank label", name)
			}
		}
		p.labels = d.Labels
		p.declared = slices.Clone(d.Labels)
		lastSetting := false // the edge before came from a setting
		// equal drops the band between an edge equal to the one before
		// and that edge (it holds no value) when either edge is a
		// setting's; true when it did.
		equal := func(x float64, fromSetting bool) bool {
			n := len(p.edges)
			if n == 0 || x != p.edges[n-1] || !fromSetting && !lastSetting {
				return false
			}
			p.labels = slices.Delete(slices.Clone(p.labels), n, n+1)
			lastSetting = lastSetting || fromSetting
			return true
		}
		for i, e := range d.Edges {
			e = strings.TrimSpace(e)
			if setting, ok := strings.CutPrefix(e, "setting."); ok {
				if ub.setting == nil {
					return unitPart{}, fmt.Errorf("result %q: edges %q names a setting, which only a basis's rule set reads", name, e)
				}
				x, blank, err := ub.setting(setting)
				switch {
				case err != nil:
					return unitPart{}, fmt.Errorf("result %q: edges %q: %w", name, e, err)
				case blank && i > 0:
					return unitPart{}, fmt.Errorf("result %q: edges %q is blank: only the lowest edge may be", name, e)
				case blank:
					// Minus infinity: no record is in the band below it.
					ub.read = append(ub.read, setting+" blank")
					p.labels = p.labels[1:]
					continue
				}
				ub.read = append(ub.read, setting+"="+strconv.FormatFloat(x, 'g', -1, 64))
				if equal(x, true) {
					continue
				}
				if n := len(p.edges); n > 0 && x <= p.edges[n-1] {
					return unitPart{}, fmt.Errorf("result %q: edges must be increasing: %q (%v) is not above the one before", name, e, x)
				}
				p.edges = append(p.edges, x)
				lastSetting = true
				continue
			}
			x, err := yamlx.ParseFinite(e)
			if err != nil {
				return unitPart{}, fmt.Errorf("result %q: edges %q is not a number", name, e)
			}
			if equal(x, false) {
				continue
			}
			if n := len(p.edges); n > 0 && x <= p.edges[n-1] {
				return unitPart{}, fmt.Errorf("result %q: edges must be increasing: %q is not above the one before", name, e)
			}
			p.edges = append(p.edges, x)
			lastSetting = false
		}
		if len(p.edges) == 0 {
			return unitPart{}, fmt.Errorf("result %q: every edge is blank", name)
		}
		return p, nil
	case d.Line != nil:
		v := strings.TrimSpace(*d.Line)
		if v != "name" && v != "product" && v != "entity" && !slices.Contains(UnitLineValues, v) {
			return unitPart{}, fmt.Errorf("line %q must be name, product, entity, %s", v, strings.Join(UnitLineValues, " or "))
		}
		return unitPart{kind: unitLine, arg: v}, nil
	case d.IssueYear != nil:
		v := strings.TrimSpace(*d.IssueYear)
		if v != "calendar" && v != "fiscal" {
			return unitPart{}, fmt.Errorf("issue_year %q must be calendar or fiscal", v)
		}
		return unitPart{kind: unitIssueYear, arg: v}, nil
	case d.Field != nil:
		f := strings.TrimSpace(*d.Field)
		if !slices.Contains(UnitFields, f) {
			return unitPart{}, fmt.Errorf("field %q is not a field a rule can read (one of %s)", f, strings.Join(UnitFields, ", "))
		}
		return unitPart{kind: unitField, arg: f}, nil
	case d.Attribute != nil:
		a := strings.TrimSpace(*d.Attribute)
		if a == "" {
			return unitPart{}, fmt.Errorf("attribute needs the name of a layout attribute")
		}
		return unitPart{kind: unitAttribute, arg: a}, nil
	case d.Map != nil:
		m := d.Map
		var p unitPart
		if m.Of != nil {
			if m.Field != nil {
				return unitPart{}, fmt.Errorf("map has field or of, not both")
			}
			if len(m.Of) == 0 {
				return unitPart{}, fmt.Errorf("map.of lists the parts whose values are looked up")
			}
			p = unitPart{kind: unitMap}
			for i, od := range m.Of {
				sp, err := ub.part(od)
				if err != nil {
					return unitPart{}, fmt.Errorf("map.of[%d]: %w", i, err)
				}
				switch sp.kind {
				case unitLine, unitIssueYear, unitField, unitAttribute, unitBasis:
				default:
					return unitPart{}, fmt.Errorf("map.of[%d]: a part of a map is a line, issue_year, field, attribute or basis part", i)
				}
				p.of = append(p.of, sp)
			}
		} else {
			f, err := checkUnitField(m.Field, "map")
			if err != nil {
				return unitPart{}, err
			}
			p = unitPart{kind: unitMap, arg: f}
		}
		if len(m.Values) == 0 {
			return unitPart{}, fmt.Errorf("map.values is required")
		}
		p.values = m.Values
		for k, v := range m.Values {
			if strings.TrimSpace(v) == "" {
				return unitPart{}, fmt.Errorf("map.values[%s] is blank: a unit part needs a value", k)
			}
		}
		if m.Default != nil {
			if strings.TrimSpace(*m.Default) == "" {
				return unitPart{}, fmt.Errorf("map.default is blank: write the value or remove it")
			}
			p.def, p.hasDef = *m.Default, true
		}
		return p, nil
	default:
		bd := d.Bands
		f, err := checkUnitField(bd.Field, "bands")
		if err != nil {
			return unitPart{}, err
		}
		if f != "issue_date" && f != "issue_age" {
			return unitPart{}, fmt.Errorf("bands.field %q must be issue_date or issue_age", f)
		}
		if len(bd.Edges) == 0 {
			return unitPart{}, fmt.Errorf("bands.edges is required")
		}
		if len(bd.Labels) != len(bd.Edges)+1 {
			return unitPart{}, fmt.Errorf("bands.labels has %d labels: %d edges need %d", len(bd.Labels), len(bd.Edges), len(bd.Edges)+1)
		}
		for _, l := range bd.Labels {
			if strings.TrimSpace(l) == "" {
				return unitPart{}, fmt.Errorf("bands.labels has a blank label")
			}
		}
		p := unitPart{kind: unitBands, arg: f, labels: bd.Labels, dateEdge: f == "issue_date"}
		for _, e := range bd.Edges {
			var x float64
			if p.dateEdge {
				t, err := time.Parse("2006-01-02", strings.TrimSpace(e))
				if err != nil {
					return unitPart{}, fmt.Errorf("bands.edges %q is not a date (YYYY-MM-DD)", e)
				}
				x = float64(t.Unix() / 86400)
			} else if x, err = yamlx.ParseFinite(strings.TrimSpace(e)); err != nil {
				return unitPart{}, fmt.Errorf("bands.edges %q is not a number", e)
			}
			if n := len(p.edges); n > 0 && x <= p.edges[n-1] {
				return unitPart{}, fmt.Errorf("bands.edges must be increasing: %q is not above the one before", e)
			}
			p.edges = append(p.edges, x)
		}
		return p, nil
	}
}

// Fiscal reports whether a part reads the entity's fiscal year, so the
// caller knows a year end is needed.
func (u *UnitRules) Fiscal() bool { return u.fiscal }

// ReadsLine reports whether a top-level line part reads the line's value
// arg (name, product, entity or one of UnitLineValues).
func (u *UnitRules) ReadsLine(arg string) bool {
	return slices.ContainsFunc(u.parts, func(p unitPart) bool { return p.kind == unitLine && p.arg == arg })
}

// fieldText is a record's field as text; "" when it has no value.
func fieldText(mp *ModelPoint, name string) string {
	switch name {
	case "plan_code":
		return mp.PlanCode
	case "issue_date":
		if mp.IssueDate.IsZero() {
			return ""
		}
		return mp.IssueDate.Format("2006-01-02")
	case "issue_age":
		return strconv.Itoa(mp.IssueAge)
	case "sex":
		return mp.Sex.String()
	case "uw_class":
		return string(mp.UWClass)
	case "smoker":
		return string(mp.Smoker)
	case "cohort":
		return mp.Cohort
	case "treaty":
		return mp.Treaty
	}
	return ""
}

// FiscalYear names the fiscal year containing d on a calendar ending on ye
// (the zero value is 12-31) by the calendar year it ends in (VB01_12e, the
// market convention): with a 03-31 year end, FY2027 runs from 2026-04-01 to
// 2027-03-31, so 2026-02-15 is in FY2026 and 2026-04-01 in FY2027. On a
// calendar year it is d's year. The period label (reporting/period) and unit
// issue_year: fiscal labels both name the year through it.
func FiscalYear(d time.Time, ye MonthDay) int {
	if ye.Month == 0 {
		ye = MonthDay{12, 31}
	}
	if d.Month() > ye.Month || (d.Month() == ye.Month && d.Day() > ye.Day) {
		return d.Year() + 1
	}
	return d.Year()
}

// ResultRef is a per-record run result a rule set reads: column Name of the
// table step From produced, on its scenario Scenario (0: not named, the
// step's one projection; OT2d).
type ResultRef struct {
	Name, From string
	Scenario   int
}

// UnitResults are the per-record run results a rule set reads: for each
// result, record id → the value as text.
type UnitResults map[ResultRef]map[string]string

// Needs lists the run results the rule set reads, once each, in key order.
// A rule set that needs any is a graph step after the steps it names.
func (u *UnitRules) Needs() []ResultRef {
	var out []ResultRef
	for i := range u.parts {
		if p := &u.parts[i]; p.kind == unitResult {
			if r := (ResultRef{p.arg, p.from, p.scenario}); !slices.Contains(out, r) {
				out = append(out, r)
			}
		}
	}
	return out
}

// Sticky reports whether records keep the unit they were first given.
func (u *UnitRules) Sticky() bool { return u.sticky }

// Basis is what the labels rest on, for groups.csv: "fields", or
// "result:<step>" (steps joined by "," when several).
func (u *UnitRules) Basis() string {
	var steps []string
	for _, r := range u.Needs() {
		if !slices.Contains(steps, r.From) {
			steps = append(steps, r.From)
		}
	}
	if len(steps) == 0 {
		return "fields"
	}
	return "result:" + strings.Join(steps, ",")
}

// CheckStickyLine refuses a sticky rule set on a line whose in-force layout
// maps no policy number: the records have no stable id to be remembered by.
func (u *UnitRules) CheckStickyLine(line *Line, l *InforceLayout) error {
	if u.sticky && (l == nil || l.Layout == nil || !l.Maps("id")) {
		return fmt.Errorf("line %s has no policy number column: sticky groups need one", line.Name)
	}
	return nil
}

// Label is the unit mp belongs to, on line, with yearEnd the entity's fiscal
// year end (the zero value is 12-31). An error names the part with no value.
// A rule set with result parts reads them from results (the optional
// argument); a record with none is an error.
func (u *UnitRules) Label(mp *ModelPoint, line *Line, yearEnd MonthDay, results ...UnitResults) (string, error) {
	var arr [96]byte
	b := arr[:0]
	for i := range u.parts {
		p := &u.parts[i]
		if i > 0 {
			b = append(b, '/')
		}
		start := len(b)
		switch p.kind {
		case unitLine:
			v := u.lineText(line, p.arg)
			if v == "" {
				return "", fmt.Errorf("no unit: the line's %s is blank", p.arg)
			}
			b = append(b, v...)
		case unitIssueYear:
			if mp.IssueDate.IsZero() {
				return "", fmt.Errorf("no unit: the record has no issue date (issue_year %s)", p.arg)
			}
			y := mp.IssueDate.Year()
			if p.arg == "fiscal" {
				y = FiscalYear(mp.IssueDate, yearEnd)
			}
			b = strconv.AppendInt(b, int64(y), 10)
		case unitField:
			v := fieldText(mp, p.arg)
			if v == "" {
				return "", fmt.Errorf("no unit: the record has no %s", p.arg)
			}
			b = append(b, v...)
		case unitAttribute:
			v := strings.TrimSpace(mp.Attrs[p.arg])
			if v == "" {
				return "", fmt.Errorf("no unit: the record has no %s attribute", p.arg)
			}
			b = append(b, v...)
		case unitBasis:
			b = append(b, basisText(line, p.arg)...)
		case unitMap:
			v := ""
			if p.of != nil {
				var err error
				if v, err = u.ofText(p.of, mp, line, yearEnd); err != nil {
					return "", err
				}
			} else if v = fieldText(mp, p.arg); v == "" {
				return "", fmt.Errorf("no unit: the record has no %s to map", p.arg)
			}
			m, ok := p.values[v]
			if !ok {
				if !p.hasDef {
					return "", fmt.Errorf("no unit: %s %q is not in the map", p.mapSource(), v)
				}
				m = p.def
			}
			b = append(b, m...)
		case unitResult:
			var v string
			if len(results) > 0 {
				v = strings.TrimSpace(results[0][ResultRef{p.arg, p.from, p.scenario}][mp.ID])
			}
			if v == "" {
				return "", fmt.Errorf("no %s for record %s from %s", p.arg, mp.ID, p.from)
			}
			if p.edges != nil && !slices.Contains(p.declared, v) {
				x, err := yamlx.ParseFinite(v)
				if err != nil {
					return "", fmt.Errorf("no unit: %s %q of record %s from %s is not a finite number", p.arg, v, mp.ID, p.from)
				}
				j, _ := slices.BinarySearch(p.edges, x) // an edge is in the band below it
				v = p.labels[j]
			}
			b = append(b, v...)
		case unitBands:
			var x float64
			if p.dateEdge {
				if mp.IssueDate.IsZero() {
					return "", fmt.Errorf("no unit: the record has no issue date (bands)")
				}
				x = float64(mp.IssueDate.Unix() / 86400)
			} else {
				x = float64(mp.IssueAge)
			}
			j, _ := slices.BinarySearch(p.edges, x)
			if j < len(p.edges) && p.edges[j] == x {
				j++ // an edge belongs to the band it starts
			}
			b = append(b, p.labels[j]...)
		}
		// The parts are joined by "/", so a value holding one could print
		// the same label as another tuple (VB01_13a): refused, naming the part.
		if bytes.IndexByte(b[start:], '/') >= 0 {
			return "", slashInPart(i, p, string(b[start:]))
		}
	}
	return string(b), nil
}

// lineText is a line part's value for line: its name, product, entity
// (SetEntities, DefaultEntity when it has none)
// or a value a reporting basis gave it (SetLineValues); "" without a line.
func (u *UnitRules) lineText(line *Line, arg string) string {
	switch {
	case line == nil:
		return ""
	case arg == "product":
		return line.Product
	case arg == "entity":
		if e := u.entities[line.Name]; e != "" {
			return e
		}
		return DefaultEntity
	case slices.Contains(UnitLineValues, arg):
		return u.lineValues[arg][line.Name]
	}
	return line.Name
}

// basisText is a basis part's value for line: yes or no.
func basisText(line *Line, attr string) string {
	if line != nil && attr == "secondary_guarantees" && line.SecondaryGuarantees {
		return "yes"
	}
	return "no"
}

// ofText is a map's looked-up text: the values of its parts joined by "/".
func (u *UnitRules) ofText(parts []unitPart, mp *ModelPoint, line *Line, yearEnd MonthDay) (string, error) {
	vals := make([]string, 0, len(parts))
	for i := range parts {
		sp := &parts[i]
		v := ""
		switch sp.kind {
		case unitLine:
			v = u.lineText(line, sp.arg)
		case unitIssueYear:
			if !mp.IssueDate.IsZero() {
				y := mp.IssueDate.Year()
				if sp.arg == "fiscal" {
					y = FiscalYear(mp.IssueDate, yearEnd)
				}
				v = strconv.Itoa(y)
			}
		case unitField:
			v = fieldText(mp, sp.arg)
		case unitAttribute:
			v = strings.TrimSpace(mp.Attrs[sp.arg])
		case unitBasis:
			v = basisText(line, sp.arg)
		}
		if v == "" {
			return "", fmt.Errorf("no unit: the record has no value for %s to map", sp.name())
		}
		vals = append(vals, v)
	}
	return strings.Join(vals, "/"), nil
}

// mapSource is what a map part looks up, for a message.
func (p *unitPart) mapSource() string {
	if p.of == nil {
		return p.arg
	}
	names := make([]string, 0, len(p.of))
	for i := range p.of {
		names = append(names, p.of[i].name())
	}
	return strings.Join(names, " / ")
}

// slashInPart is the error for part i's value v containing "/".
func slashInPart(i int, p *unitPart, v string) error {
	return fmt.Errorf("no unit: part %d (%s) has the value %q, which contains \"/\" (the character that joins a unit's parts)", i+1, p.name(), v)
}

// name is the part as the rule set writes it, for a message: "field: plan_code".
func (p *unitPart) name() string {
	switch p.kind {
	case unitLine:
		return "line: " + p.arg
	case unitIssueYear:
		return "issue_year: " + p.arg
	case unitField:
		return "field: " + p.arg
	case unitAttribute:
		return "attribute: " + p.arg
	case unitMap:
		return "map: " + p.mapSource()
	case unitBasis:
		return "basis: " + p.arg
	case unitBands:
		return "bands: " + p.arg
	default:
		if p.scenario > 0 {
			return "result: " + p.arg + " from " + p.from + " scenario " + strconv.Itoa(p.scenario)
		}
		return "result: " + p.arg + " from " + p.from
	}
}

// unitBinding is a rule set bound to a line and its entity's year end.
type unitBinding struct {
	rules   *UnitRules
	line    Line
	yearEnd MonthDay
	results UnitResults // the run results its result parts read (nil: none)
}

func (b *unitBinding) label(mp *ModelPoint) (string, error) {
	return b.rules.Label(mp, &b.line, b.yearEnd, b.results)
}

// SetUnitRules makes the engine's groups reporting units: Group keeps
// records of different units apart, and UnitOf gives a record's unit. nil
// turns them off. results, when given, are the per-record run results the
// rule set's result parts read (a record with none has no unit). Call it
// before the run, not during.
func (e *Engine) SetUnitRules(u *UnitRules, line *Line, yearEnd MonthDay, results ...UnitResults) {
	if u == nil {
		e.units = nil
		return
	}
	e.units = &unitBinding{rules: u, line: *line, yearEnd: yearEnd}
	if len(results) > 0 {
		e.units.results = results[0]
	}
}

// UnitOf is the unit mp belongs to under the engine's unit rules ("" and no
// error without any).
func (e *Engine) UnitOf(mp *ModelPoint) (string, error) {
	if e.units == nil {
		return "", nil
	}
	return e.units.label(mp)
}

// SetUnitCheck makes the reader refuse, as a row error with its reason, every
// record e's unit rules give no unit. Call it with SetProjectionCheck.
func (ir *InforceReader) SetUnitCheck(e *Engine) {
	if e.units == nil {
		return
	}
	ir.RequireUniqueIDs("reporting unit rules")
	ir.unit = func(mp *ModelPoint) error {
		_, err := e.units.label(mp)
		return err
	}
}
