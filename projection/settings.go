package projection

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Settings are projection controls, kept separate from liability assumptions.
type Settings struct {
	ValuationDate time.Time
	HorizonYears  int
	TimeStep      string // only "monthly" is supported
	// CashFlowTiming is τ, the share of the month gone when every cash
	// flow of every product is paid (cash_flow_timing; default 0.5).
	CashFlowTiming float64
	Lines          []Line // lines of business, in the order given
	// Portfolios and Strategies are the model's asset_portfolios and
	// asset_strategies, in the order given: plain names, paths and tags,
	// which the runner loads (assets.LoadPool). Nil when the file has none.
	Portfolios []AssetPortfolio
	Strategies []AssetStrategy
	// The projection's scenarios: block, the one world every line and the
	// asset portfolio read. ScenarioRun is the block's run as given ("1"
	// when it leaves it out), "" when the file has no scenarios: block (no
	// line then reads a scenario).
	// InterestRates and IndexLevels are its interest and index files,
	// loaded once (nil when it names none), and ScenarioNums the run
	// resolved against them.
	InterestRates *scenarios.InterestRates
	IndexLevels   *scenarios.IndexLevels
	ScenarioRun   string
	ScenarioNums  []int
	// Reporting are the model's valuations (its valuations: list, EB2a), in
	// the order given: each a name and its valuation file, resolved; nil
	// when the key is absent. The engine never reads them: they are carried
	// for the reporting tree and the GUI.
	Reporting []Valuation
	// Structure is the model's entities, blocks and segments (structure.go);
	// never nil after LoadSettings.
	Structure  *Structure
	SourceFile string
	// CreatedWith is the model file's created_with: the version of
	// Actuarigo that created it, "" when it says none. Never checked.
	CreatedWith string
	// SourceFiles are the files read: the file, then the chain of bases it
	// extends.
	SourceFiles  []string
	SourceSHA256 string
	// withoutIndex: the file's index scenarios are not read
	// (LoadSettingsWithoutIndex).
	withoutIndex bool
}

// HasScenarios reports whether the projection names the scenarios (a
// scenarios: block), which every line and the asset portfolio read.
func (s *Settings) HasScenarios() bool { return s.ScenarioRun != "" }

// ScenarioCount is the number of scenarios in the projection's files (the
// interest file, else the index file), or 0 when it names none.
func (s *Settings) ScenarioCount() int {
	switch {
	case s.InterestRates != nil:
		return len(s.InterestRates.Scenarios)
	case s.IndexLevels != nil:
		return len(s.IndexLevels.Scenarios)
	}
	return 0
}

// ScenarioFile is the projection's scenario file the count is of: its
// interest file, else its index file; "" for none.
func (s *Settings) ScenarioFile() string {
	switch {
	case s.InterestRates != nil:
		return s.InterestRates.LayoutFile
	case s.IndexLevels != nil:
		return s.IndexLevels.LayoutFile
	}
	return ""
}

// Line is a line of business: an in-force file projected on its own liability
// assumptions. Paths are resolved relative to the projection YAML.
type Line struct {
	// AllowDuplicateIDs opts a payout line into independent settlement streams.
	// Reporting units/scoped runs require unique stream IDs instead.
	AllowDuplicateIDs bool
	// SecondaryGuarantees: the line's basis has a secondary_guarantees
	// block. Never read from the projection file: whoever loaded the basis
	// sets it on the copy it passes to unit rules (their basis part, US2b).
	SecondaryGuarantees bool   // next to AllowDuplicateIDs: the two flags share a word
	Name                string // also the name of the line's output folder
	// Tags are labels for selection (a treaty, a legal entity), with no
	// meaning to the engine; printed in the run log.
	Tags          []string
	Product       string // product type, one of ProductTypes
	Inforce       string // in-force (model point) file
	InforceLayout string // layout YAML for the in-force file
	Assumptions   string // liability assumptions YAML
	// Reserve is the line's reserve method and the keys that go with it
	// (reserve_method, reserve_anchor, reserve_anchor_missing_groups,
	// statutory_basis); a blank method is no reserve.
	Reserve ReserveSetting
	// Nonforfeiture is the line's nonforfeiture basis YAML, "none" for
	// none, or "" to use the run's.
	Nonforfeiture string
	// Ledger is the line's ledger CSV (the company's booked opening
	// policies, face, reserve and cash value by group), or "" for none. It
	// feeds the opening reconciliation and, with a reserve basis that
	// anchors, the reserve anchoring (internal/runner).
	Ledger string
	// FundByDepositYear is the line's fund by deposit year CSV
	// (depositfund.go), or "" for none: each record's whole fund from its
	// issue year.
	FundByDepositYear string
	// Reinsurance are the line's reinsurance treaty files, in list order
	// (one file, or a list: reinsurance:), nil for none (there is no
	// run-level default). ReinsuranceFile reads a one-file line's.
	Reinsurance []TreatyFile
	// NewBusiness is the line's sales plan YAML (new_business), or "" for
	// none. On a line with no in-force file (a linked new-sales line, or a
	// new-sales-only line) the line projects the plan's future issues
	// (SalesOnly; internal/runner/newbusiness.go). On an in-force line it is
	// the old form: the runner runs the plan as the linked line <name>_nb.
	NewBusiness string
	// NewSalesOf is set on a linked new-sales line only (new_sales_of, or
	// made from the old form): the name of its parent, the in-force line
	// whose product, cells layout, bases and treaties it takes
	// (InheritFromParents). Its Inforce and Ledger are "".
	NewSalesOf string
	// KeepRecords are the rules on which rows of the in-force file the line
	// uses (keep_records, keep.go), applied in order; nil uses every row.
	// Not on a line with new_business, nor on a new-sales line.
	KeepRecords []KeepRule
}

// SalesOnly reports whether the line projects a sales plan and nothing in
// force: a linked new-sales line or a new-sales-only line.
func (l *Line) SalesOnly() bool { return l.NewBusiness != "" && l.Inforce == "" }

// AssetPortfolio is an asset portfolio of the model (asset_portfolios):
// its asset classes and its assumptions file (the portfolio-wide keys).
// Paths are resolved relative to the projection YAML. Tags are labels for
// selection only.
type AssetPortfolio struct {
	Name        string
	Tags        []string
	Classes     []AssetClass
	Assumptions string
}

// AssetClass is one asset class of a portfolio (classes:): its name
// (unique in the model), its type ("" when read from the format), its
// holdings file and layout (a path, or a built-in layout's reserved name,
// builtin:...), its own assumptions file ("" for none), its companion
// files and, for an external class, its cash flow files.
type AssetClass struct {
	Name, Type   string
	File, Layout string
	Assumptions  string
	Companions   []AssetFile
	Cashflows    []AssetFile
}

// AssetFile is a class's companion or cash flow file and its layout.
type AssetFile struct {
	File, Layout string
}

// Files are the class's holdings, companion and cash flow files, in that
// order.
func (c AssetClass) Files() []AssetFile {
	return append(append([]AssetFile{{File: c.File, Layout: c.Layout}}, c.Companions...), c.Cashflows...)
}

// AssetClassTypes are the types a class entry may name (assets.ClassTypes).
var AssetClassTypes = []string{"bonds", "cml", "cmbs", "clo", "abs", "schedule_ba", "external", "structured"}

// Complete reports whether the portfolio can run: it has a class, and
// each of its classes' holdings, companion and cash flow files exists
// (exists says whether a path does). An incomplete portfolio is left out
// of a projection that selects every portfolio, as a line without
// in-force.
func (p AssetPortfolio) Complete(exists func(string) bool) bool {
	if len(p.Classes) == 0 {
		return false
	}
	for _, c := range p.Classes {
		for _, f := range c.Files() {
			if !exists(f.File) {
				return false
			}
		}
	}
	return true
}

// Valuation is one of the model's valuations (valuations:, EB2a): its name,
// safe as a folder name, and its valuation file.
type Valuation struct {
	Name, File string
}

// ReportingOn reports whether the model lists a valuation.
func (s *Settings) ReportingOn() bool { return len(s.Reporting) > 0 }

// AssetStrategy is a reinvestment strategy of the model (asset_strategies):
// its name and its strategy file.
type AssetStrategy struct {
	Name, File string
}

// BuiltinPrefix starts the reserved name of a built-in layout, which is
// not a path.
const BuiltinPrefix = "builtin:"

// StrategyNone is the strategy name that selects no strategy, and may not
// name one of the model's.
const StrategyNone = "none"

// Product types a line of business can be. The line's product type decides
// how its policies are projected, and which assumption blocks and in-force
// fields it takes (products.go).
const (
	ProductPreneed   = "preneed"
	ProductWholeLife = "whole_life"
	ProductTerm      = "term"
	ProductSPIA      = "spia"      // single premium immediate (payout) annuity
	ProductFDA       = "fda"       // fixed deferred annuity (an account value contract)
	ProductUL        = "ul"        // universal life (an account value contract)
	ProductFIA       = "fia"       // fixed indexed annuity (an account value contract with index strategies)
	ProductEndowment = "endowment" // traditional life paying a maturity benefit (and survival benefits) to survivors
	ProductISWL      = "iswl"      // interest-sensitive whole life (an account value contract with fixed premiums, iswl.go)
	ProductIUL       = "iul"       // indexed universal life (universal life over index strategies)
)

// ProductTypes lists the product types.
var ProductTypes = []string{ProductPreneed, ProductWholeLife, ProductTerm, ProductSPIA, ProductFDA, ProductUL, ProductFIA, ProductEndowment, ProductISWL, ProductIUL}

// productLabels are the product types' names in words, as the app's
// product pages show them (ProductLabel).
var productLabels = map[string]string{
	ProductTerm:      "Term life",
	ProductWholeLife: "Whole life",
	ProductPreneed:   "Preneed (funeral) whole life",
	ProductEndowment: "Endowment",
	ProductUL:        "Universal life (UL)",
	ProductIUL:       "Indexed universal life (IUL)",
	ProductISWL:      "Interest-sensitive whole life (ISWL)",
	ProductFDA:       "Fixed deferred annuity (FDA / MYGA)",
	ProductFIA:       "Fixed indexed annuity (FIA)",
	ProductSPIA:      "Payout annuity (SPIA / DIA)",
}

// ProductLabel is a product type's name in words, "" for a name that is no
// product type.
func ProductLabel(product string) string { return productLabels[product] }

var lineName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// reservedLineName says why a line may not take an output folder's name, in any case.
func reservedLineName(name string) string {
	if strings.EqualFold(name, TotalLabel) {
		return " for the company total"
	}
	if strings.EqualFold(name, "none") {
		// A run file's lines: [none] selects no products (runner.NoLines).
		return ": it means no products in a projection's list"
	}
	if number, ok := strings.CutPrefix(strings.ToLower(name), "scenario_"); ok {
		// The runner names each numbered scenario folder with strconv.Itoa.
		if n, err := strconv.Atoi(number); err == nil && n > 0 && number == strconv.Itoa(n) {
			return " for scenario results"
		}
	}
	return ""
}

func checkNameForm(where, kind, name string, reserved func(string) string) error {
	if !lineName.MatchString(name) {
		return fmt.Errorf("%s: %s name %q may use only letters, digits, _ and -", where, kind, name)
	}
	if reason := reserved(name); reason != "" {
		return fmt.Errorf("%s: %s name %q is reserved%s", where, kind, name, reason)
	}
	return nil
}

// checkName reads a trimmed, nonreserved name and adds it to seen, which
// tracks exact spellings. reserved says why a name may not be used.
func checkName(where, kind, name string, seen map[string]bool, reserved func(string) string) (string, error) {
	name = strings.TrimSpace(name)
	err := checkNameForm(where, kind, name, reserved)
	if err == nil && seen[name] {
		err = fmt.Errorf("%s: %s name %q is used twice", where, kind, name)
	}
	seen[name] = true
	return name, err
}

// Line names are also folder names. Compare them without regard to case but
// keep the original spelling for output paths and error messages.
func checkLineName(index int, name string, seen map[string]string) (string, error) {
	name = strings.TrimSpace(name)
	where := fmt.Sprintf("line %d", index+1)
	if err := checkNameForm(where, "line", name, reservedLineName); err != nil {
		return name, err
	}
	key := strings.ToLower(name) // line names are ASCII
	if first, ok := seen[key]; ok {
		if first == name {
			return name, fmt.Errorf("%s: line name %q is used twice", where, name)
		}
		return name, fmt.Errorf("%s: line names %q and %q differ only in letter case and would share an output folder", where, first, name)
	}
	seen[key] = name
	return name, nil
}

// pathKey reads a key of the projection file whose value is a file: trimmed,
// not blank, and relative to the file's folder dir.
func pathKey(dir, where, key, value string) (string, error) {
	p := strings.TrimSpace(value)
	if p == "" {
		return "", fmt.Errorf("%s.%s: give a file", where, key)
	}
	return yamlx.Resolve(dir, p), nil
}

// Config converts settings into the engine's run configuration for a line
// of business.
func (s *Settings) Config(l *Line) Config {
	c := s.RunConfig()
	c.Product = l.Product
	return c
}

// RunConfig is the run configuration shared by every line: Config with no
// product type.
func (s *Settings) RunConfig() Config {
	tau := s.CashFlowTiming
	return Config{HorizonMonths: s.HorizonYears * 12, ValuationDate: s.ValuationDate, CashFlowTiming: &tau}
}

type settingsFile struct {
	ValuationDate  *string  `yaml:"valuation_date"`
	HorizonYears   *int     `yaml:"horizon_years" blank:"0" blankclass:"feature" blankhelp:"no horizon"`
	TimeStep       *string  `yaml:"time_step"`
	CashFlowTiming *float64 `yaml:"cash_flow_timing" blank:"0.5" blankclass:"feature"` // optional; default 0.5
	Valuations     []struct {
		Name *string `yaml:"name"`
		File *string `yaml:"file"`
	} `yaml:"valuations"` // optional; the model's valuations (EB2a)
	Scenarios *struct {
		Interest *string `yaml:"interest"` // optional; an interest rate scenario layout YAML
		Index    *string `yaml:"index"`    // optional; an index scenario layout YAML
		Run      any     `yaml:"run"`      // optional; all, 7 or 1-3,7; default 1
	} `yaml:"scenarios"` // optional
	Lines []struct {
		Name                       *string          `yaml:"name"`
		Product                    *string          `yaml:"product"`
		AllowDuplicateIDs          *bool            `yaml:"allow_duplicate_ids"`
		Tags                       []string         `yaml:"tags"` // optional; labels for selection
		Inforce                    *string          `yaml:"inforce"`
		InforceLayout              *string          `yaml:"inforce_layout"`
		Assumptions                *string          `yaml:"assumptions"`
		Reserves                   any              `yaml:"reserves" deprecated:"refused"` // removed: read only to say where the setting is now
		ReserveMethod              *string          `yaml:"reserve_method"`                // optional; blank: no reserve
		ReserveAnchor              *string          `yaml:"reserve_anchor"`                // optional; pv_cash_flows: ledger
		ReserveAnchorMissingGroups *string          `yaml:"reserve_anchor_missing_groups"` // optional; with reserve_anchor: error or unscaled
		StatutoryBasis             *string          `yaml:"statutory_basis"`               // optional; the legacy US statutory settings file
		Nonforfeiture              *string          `yaml:"nonforfeiture"`                 // optional
		Ledger                     *string          `yaml:"ledger"`                        // optional
		Reinsurance                *treatyFilesFile `yaml:"reinsurance"`                   // optional; a file or a list; blank, none or [] = no reinsurance
		NewBusiness                *string          `yaml:"new_business"`                  // optional; a sales plan YAML
		NewSalesOf                 *string          `yaml:"new_sales_of"`                  // optional; the parent of a linked new-sales line
		KeepRecords                []keepRuleFile   `yaml:"keep_records"`                  // optional; absent = every row

		FundByDepositYear *string `yaml:"fund_by_deposit_year"` // optional; blank: each fund from its issue year
	} `yaml:"lines_of_business"`
	AssetPortfolios []struct {
		Name        *string          `yaml:"name"`
		Tags        []string         `yaml:"tags"` // optional; labels for selection
		Classes     []assetClassFile `yaml:"classes"`
		Assumptions *string          `yaml:"assumptions"`
		// Holdings and Cashflows are the old keys, read only to say what
		// replaced them (classes:).
		Holdings  any `yaml:"holdings"`
		Cashflows any `yaml:"cashflows"`
	} `yaml:"asset_portfolios"` // optional
	AssetStrategies []struct {
		Name *string `yaml:"name"`
		File *string `yaml:"file"`
	} `yaml:"asset_strategies"` // optional
	Structure *structureBlock `yaml:"structure"` // optional; entity, block and segment files
	// CreatedWith is the version of Actuarigo that created the model
	// (MF1a, P11): read and kept, never checked.
	CreatedWith *string `yaml:"created_with"` // optional
}

// assetClassFile is a portfolio's class entry.
type assetClassFile struct {
	Name        *string         `yaml:"name"`        // optional; blank: the holdings file's name
	Type        *string         `yaml:"type"`        // optional; blank: read from the format
	File        *string         `yaml:"file"`        // the holdings file
	Layout      *string         `yaml:"layout"`      // its format
	Assumptions *string         `yaml:"assumptions"` // optional; blank: every per-holding key blank
	Companions  []assetFileFile `yaml:"companions"`  // optional
	Cashflows   []assetFileFile `yaml:"cashflows"`   // optional; an external class's cash flows
}

// assetFileFile is a class's file entry: {file, layout}.
type assetFileFile struct {
	File   *string `yaml:"file"`
	Layout *string `yaml:"layout"`
}

// SettingsPathKeys are the keys of a projection file whose values are
// files, relative to the file (yamlx extends rewrites them in a base). A
// line's nonforfeiture and reinsurance may be "none".
var SettingsPathKeys = []string{
	"valuations[].file",
	"scenarios.interest",
	"scenarios.index",
	"lines_of_business[].inforce",
	"lines_of_business[].inforce_layout",
	"lines_of_business[].assumptions",
	"lines_of_business[].statutory_basis",
	"lines_of_business[].nonforfeiture:none",
	"lines_of_business[].ledger",
	"lines_of_business[].fund_by_deposit_year",
	"lines_of_business[].reinsurance:none",
	"lines_of_business[].reinsurance[]",
	"lines_of_business[].reinsurance[].file",
	"lines_of_business[].new_business",
	"asset_portfolios[].classes[].file",
	"asset_portfolios[].classes[].layout:builtin:legacy_holdings",
	"asset_portfolios[].classes[].assumptions",
	"asset_portfolios[].classes[].companions[].file",
	"asset_portfolios[].classes[].companions[].layout",
	"asset_portfolios[].classes[].cashflows[].file",
	"asset_portfolios[].classes[].cashflows[].layout:builtin:legacy_external_cashflows",
	"asset_portfolios[].assumptions",
	"asset_strategies[].file",
	"structure.entities",
	"structure.blocks",
	"structure.segments",
}

// DateKeys are a projection's dates: the valuation date, projection
// years, time step and cash flow timing. They are read only from the file
// a run names (the leaf of its extends chain), never from a file it
// extends: a projection's dates are its own (leafDates).
var DateKeys = []string{"valuation_date", "horizon_years", "time_step", "cash_flow_timing"}

// leafDates sets f's dates to those the file at path sets itself: a date
// in a file it extends is not read.
func leafDates(path string, f *settingsFile) error {
	leaf, _, err := yamlx.ParseFile(path)
	if err != nil {
		return err
	}
	own := &yamlx.Node{Kind: yamlx.MapNode}
	for i, k := range leaf.Keys {
		if slices.Contains(DateKeys, k) {
			own.Keys, own.Values, own.KeyPos = append(own.Keys, k), append(own.Values, leaf.Values[i]), append(own.KeyPos, leaf.KeyPos[i])
		}
	}
	var d settingsFile // the leaf's dates alone
	if err := own.Decode(&d); err != nil {
		return err
	}
	f.ValuationDate, f.HorizonYears, f.TimeStep, f.CashFlowTiming = d.ValuationDate, d.HorizonYears, d.TimeStep, d.CashFlowTiming
	return nil
}

// LoadSettings reads projection settings from a YAML file. Unknown keys and
// missing required keys are errors.
//
// A projection file may extend a base (extends: base.yaml) and say only
// what it changes, as liability assumption files do (internal/yamlx): maps
// merge key by key, so a child can set just scenarios.interest or
// scenarios.run. Lists are replaced whole: a child that names
// lines_of_business replaces the base's whole list.
// The dates (DateKeys) are the exception: they are read only from the
// file named, never from a base.
//
// The scenarios: block names the one world of the projection: the
// interest rate scenario file (scenarios.interest) and index scenario file
// (scenarios.index) every line and the asset portfolio read, and the
// scenario numbers to run (scenarios.run: all, 7 or 1-3,7; default 1). Both
// files are loaded here, once.
func LoadSettings(path string) (Settings, error) {
	var s Settings
	if err := inspectSettings(path, &s); err != nil {
		return Settings{}, err
	}
	return s, nil
}

// LoadSettingsWithoutIndex is LoadSettings without the file's index
// scenarios: neither read nor checked, IndexLevels nil (a file naming only
// index scenarios then names none). A valuation's model reads it: a
// valuation names its own index scenarios, never the model's (owner,
// 2026-12-13).
func LoadSettingsWithoutIndex(path string) (*Settings, error) {
	s := &Settings{withoutIndex: true}
	if err := inspectSettings(path, s); err != nil {
		return nil, err
	}
	s.withoutIndex = false
	return s, nil
}

// InspectSettingsWithoutIndex is InspectSettings without the file's index
// scenarios (LoadSettingsWithoutIndex): a valuation's page reads the model
// so.
func InspectSettingsWithoutIndex(path string) (*Settings, error) {
	s := &Settings{withoutIndex: true}
	err := inspectSettings(path, s)
	s.withoutIndex = false
	return s, err
}

// InspectSettings also retains the successfully read fields when validation
// fails, for editing and displaying the loader's own findings. The returned
// view is non-nil even when the file cannot be read. It must never be
// projected unless err is nil; runs use LoadSettings.
func InspectSettings(path string) (*Settings, error) {
	s := new(Settings)
	err := inspectSettings(path, s)
	return s, err
}

func inspectSettings(path string, s *Settings) error {
	var f settingsFile
	yf, sources, err := yamlx.LoadExtends(path, SettingsPathKeys, &f)
	if err != nil {
		return err
	}
	if len(sources) > 1 {
		if err := leafDates(path, &f); err != nil {
			return err
		}
	}
	var errs []error
	// A blank valuation date, horizon or time step, and no lines, load
	// (no input is required): no valuation date (the zero date), no
	// horizon (0), monthly, no products. A value given is checked.
	if f.ValuationDate == nil {
		s.ValuationDate = time.Time{}
	} else if s.ValuationDate, err = yamlx.ParseDate(*f.ValuationDate); err != nil {
		errs = append(errs, fmt.Errorf("valuation_date: %w", err))
	} else if err := yamlx.MonthEnd("valuation_date", s.ValuationDate); err != nil {
		errs = append(errs, err)
	}
	if f.HorizonYears == nil {
		f.HorizonYears = new(int)
	} else if err := yamlx.PositiveInt("horizon_years", *f.HorizonYears); err != nil {
		errs = append(errs, err)
	} else if *f.HorizonYears > yamlx.MaxHorizonYears {
		errs = append(errs, yamlx.OverLimit("horizon_years", *f.HorizonYears, yamlx.MaxHorizonYears, fmt.Sprintf("a projection runs at most %d years", yamlx.MaxHorizonYears)))
	}
	if f.TimeStep == nil {
		f.TimeStep = new(string)
		*f.TimeStep = "monthly"
	} else if step, err := yamlx.Choice("time_step", *f.TimeStep, "monthly"); err != nil {
		errs = append(errs, err)
	} else {
		*f.TimeStep = step
	}
	s.CashFlowTiming = DefaultCashFlowTiming
	if f.CashFlowTiming != nil {
		s.CashFlowTiming = *f.CashFlowTiming
		if err := checkCashFlowTiming(s.CashFlowTiming); err != nil {
			errs = append(errs, err)
		}
	}
	seenValuation := map[string]bool{}
	for i, v := range f.Valuations {
		where := fmt.Sprintf("valuations[%d]", i)
		if v.Name == nil || strings.TrimSpace(*v.Name) == "" {
			errs = append(errs, yamlx.Missing(where+".name"))
			continue
		}
		name, err := checkName(where, "valuation", *v.Name, seenValuation, func(string) string { return "" })
		if err != nil {
			errs = append(errs, err)
		}
		if v.File == nil || strings.TrimSpace(*v.File) == "" {
			errs = append(errs, yamlx.Missing(where+".file", "the valuation's file"))
			continue
		}
		s.Reporting = append(s.Reporting, Valuation{Name: name, File: yamlx.Resolve(filepath.Dir(path), strings.TrimSpace(*v.File))})
	}
	dir := filepath.Dir(path)
	rel := func(p string) string { return yamlx.Resolve(dir, p) }
	if sc := f.Scenarios; sc != nil && !(s.withoutIndex && sc.Interest == nil) {
		index := sc.Index
		if s.withoutIndex {
			index = nil
		}
		errs = append(errs, s.loadScenarios(sc.Interest, index, sc.Run, dir)...)
	}
	seen := map[string]string{}
	for i, l := range f.Lines {
		where := fmt.Sprintf("lines_of_business[%d]", i)
		linked := l.NewSalesOf != nil
		salesOnly := !linked && l.Inforce == nil && l.NewBusiness != nil
		// The keys each kind of line needs: an in-force line its in-force
		// file and layout, a new-sales line its plan (a linked line takes
		// its product and layout from its parent, and its assumptions when
		// it gives none).
		type need struct {
			key   string
			given bool
		}
		needs := []need{{"name", l.Name != nil}, {"product", l.Product != nil}, {"inforce", l.Inforce != nil}, {"inforce_layout", l.InforceLayout != nil}, {"assumptions", l.Assumptions != nil}}
		switch {
		case linked:
			needs = []need{{"name", l.Name != nil}, {"new_business", l.NewBusiness != nil}}
		case salesOnly:
			needs = []need{{"name", l.Name != nil}, {"product", l.Product != nil}, {"assumptions", l.Assumptions != nil}, {"new_business", l.NewBusiness != nil}}
		}
		missing := false
		for _, r := range needs {
			if !r.given {
				hint := ""
				switch r.key {
				case "product":
					hint = "one of " + strings.Join(ProductTypes, ", ")
				case "new_business":
					hint = "a sales plan YAML: a new-sales line projects one"
				}
				errs = append(errs, yamlx.Missing(fmt.Sprintf("%s.%s", where, r.key), hint))
				missing = true
			}
		}
		if missing {
			continue
		}
		name, err := checkLineName(i, *l.Name, seen)
		if err != nil {
			errs = append(errs, err)
		}
		// path reads one of the line's file keys, given.
		path := func(key, v string) string {
			p, err := pathKey(dir, where, key, v)
			if err != nil {
				errs = append(errs, err)
			}
			return p
		}
		if linked {
			// What a linked line takes from its parent, it may not give.
			for _, k := range []struct {
				key   string
				given bool
			}{{"product", l.Product != nil}, {"inforce", l.Inforce != nil}, {"inforce_layout", l.InforceLayout != nil}, {"ledger", l.Ledger != nil},
				{"keep_records", l.KeepRecords != nil}, {"reinsurance", l.Reinsurance != nil}} {
				if k.given {
					errs = append(errs, fmt.Errorf("%s (%s): %s is not allowed on a linked new-sales line: it comes from the parent, %s (new_sales_of)", where, name, k.key, strings.TrimSpace(*l.NewSalesOf)))
				}
			}
		}
		product := ""
		if l.Product != nil {
			var err error
			if product, err = yamlx.Choice(where+": product", *l.Product, ProductTypes...); err != nil {
				errs = append(errs, err)
			}
		}
		// basisFile reads an optional per-line basis file: a path, "none",
		// or "" when the key is left out (the run's basis).
		basisFile := func(key string, v *string) string {
			if v == nil {
				return ""
			}
			if strings.TrimSpace(*v) == "none" {
				return "none"
			}
			return path(key, *v)
		}
		ledger := ""
		if l.Ledger != nil && !linked {
			if salesOnly {
				errs = append(errs, fmt.Errorf("%s (%s): ledger is not allowed on a new-sales-only line: nothing of it is in force at the valuation date", where, name))
			} else {
				ledger = path("ledger", *l.Ledger)
			}
		}
		fund := ""
		if l.FundByDepositYear != nil && !linked && !salesOnly && strings.TrimSpace(*l.FundByDepositYear) != "" {
			fund = path("fund_by_deposit_year", *l.FundByDepositYear)
		}
		plan := ""
		if l.NewBusiness != nil {
			plan = path("new_business", *l.NewBusiness)
		}
		parent := ""
		if linked {
			if parent = strings.TrimSpace(*l.NewSalesOf); parent == "" {
				errs = append(errs, fmt.Errorf("%s: new_sales_of is blank (give the name of the in-force line whose new sales this line is)", where))
			}
		}
		errs = append(errs, checkTags(where, l.Tags)...)
		var keep []KeepRule
		if !linked {
			var kerrs []error
			keep, kerrs = parseKeepRules(where, l.KeepRecords)
			errs = append(errs, kerrs...)
			switch {
			case l.KeepRecords != nil && salesOnly:
				errs = append(errs, fmt.Errorf("%s: keep_records is not allowed on a new-sales-only line (it has no in-force file; its sales plan's cells are not filtered)", where))
			case l.KeepRecords != nil && plan != "":
				errs = append(errs, fmt.Errorf("%s: keep_records is not allowed on a line with new_business (its sales plan's cells are not filtered)", where))
			}
		}
		if l.Reserves != nil {
			errs = append(errs, fmt.Errorf("%s: %w", where, yamlx.ErrReservesMoved))
		}
		reserve := ReserveSetting{Method: trimmed(l.ReserveMethod), Anchor: trimmed(l.ReserveAnchor), AnchorMissingGroups: trimmed(l.ReserveAnchorMissingGroups)}
		for _, c := range []struct {
			key     string
			v       *string
			allowed []string
		}{{"reserve_method", &reserve.Method, ReserveMethods}, {"reserve_anchor", &reserve.Anchor, []string{"ledger"}},
			{"reserve_anchor_missing_groups", &reserve.AnchorMissingGroups, []string{"error", "unscaled"}}} {
			if *c.v == "" {
				continue
			}
			v, err := yamlx.Choice(c.key, *c.v, c.allowed...)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", where, err))
			}
			*c.v = v
		}
		if v := trimmed(l.StatutoryBasis); v != "" {
			reserve.StatutoryBasis = path("statutory_basis", v)
		}
		line := Line{Name: name, Product: product, Tags: l.Tags, Reserve: reserve, Nonforfeiture: basisFile("nonforfeiture", l.Nonforfeiture),
			Ledger: ledger, FundByDepositYear: fund, NewBusiness: plan, NewSalesOf: parent, KeepRecords: keep}
		if l.AllowDuplicateIDs != nil {
			line.AllowDuplicateIDs = *l.AllowDuplicateIDs
		}
		if line.AllowDuplicateIDs && (!ProductSupportsRepeatedIDs(product) || salesOnly || linked) {
			errs = append(errs, fmt.Errorf("%s: allow_duplicate_ids is only supported on in-force payout annuity lines", where))
		}
		if !linked {
			var rerrs []error
			line.Reinsurance, rerrs = treatyFiles(l.Reinsurance, rel, where)
			errs = append(errs, rerrs...)
		}
		if l.Inforce != nil && !linked {
			line.Inforce = path("inforce", *l.Inforce)
		}
		if l.InforceLayout != nil && !linked {
			var err error
			if line.InforceLayout, err = layoutKey(dir, where, "inforce_layout", *l.InforceLayout); err != nil {
				errs = append(errs, err)
			}
		}
		if l.Assumptions != nil {
			line.Assumptions = path("assumptions", *l.Assumptions)
		}
		s.Lines = append(s.Lines, line)
	}
	if len(errs) == 0 {
		var err error
		if s.Lines, err = InheritFromParents(s.Lines); err != nil {
			errs = append(errs, err)
		}
	}
	errs = append(errs, s.loadAssets(&f, dir)...)
	errs = append(errs, s.loadStructure(f.Structure, dir)...)
	s.SourceFile, s.SourceFiles, s.SourceSHA256 = path, sources, yf.SHA256
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	s.HorizonYears, s.TimeStep = *f.HorizonYears, *f.TimeStep
	if f.CreatedWith != nil {
		s.CreatedWith = *f.CreatedWith
	}
	s.SourceFile, s.SourceFiles, s.SourceSHA256 = path, sources, yf.SHA256
	return nil
}

// reservedPortfolioNames may not name a portfolio: they are output column
// suffixes beside the portfolios' (reinvestment: what the strategy bought)
// or the company total. The asset classes are reserved too; the runner
// checks them (this package does not import assets).
var reservedPortfolioNames = []string{"reinvestment", "total", TotalLabel}

// ReservedPortfolioNames are the names no portfolio may take, in any case
// (a copy); the asset classes are reserved too
// (runner.ReservedPortfolioNames).
func ReservedPortfolioNames() []string { return slices.Clone(reservedPortfolioNames) }

// ReservedPortfolioName reports whether name is one of
// ReservedPortfolioNames, in any case.
func ReservedPortfolioName(name string) bool {
	return slices.ContainsFunc(reservedPortfolioNames, func(r string) bool { return strings.EqualFold(r, name) })
}

// ReservedStrategyName reports whether name may not name a strategy: none,
// in any case, which selects no strategy.
func ReservedStrategyName(name string) bool { return strings.EqualFold(name, StrategyNone) }

// checkTags checks a line's or portfolio's tags: letters, digits, _ and -.
func checkTags(where string, tags []string) []error {
	var errs []error
	for _, t := range tags {
		if !lineName.MatchString(t) {
			errs = append(errs, fmt.Errorf("%s: tag %q may use only letters, digits, _ and -", where, t))
		}
	}
	return errs
}

// loadAssets reads the model's asset_portfolios and asset_strategies as
// names, paths and tags: whether the files are there is the run's to say
// (an incomplete portfolio is left out of a projection that selects every
// portfolio).
func (s *Settings) loadAssets(f *settingsFile, dir string) []error {
	var errs []error
	// file reads a file key, given; layout a layout key.
	file := func(where, key, v string) string {
		p, err := pathKey(dir, where, key, v)
		if err != nil {
			errs = append(errs, err)
		}
		return p
	}
	files := func(where string, list []assetFileFile) []AssetFile {
		var out []AssetFile
		for j, e := range list {
			w := fmt.Sprintf("%s[%d]", where, j)
			switch {
			case e.File == nil:
				errs = append(errs, yamlx.Missing(w+".file"))
			case e.Layout == nil:
				errs = append(errs, yamlx.Missing(w+".layout", "its layout file, whose record says the kind, or a built-in layout (builtin:...)"))
			default:
				l, err := layoutKey(dir, w, "layout", *e.Layout)
				if err != nil {
					errs = append(errs, err)
				}
				out = append(out, AssetFile{File: file(w, "file", *e.File), Layout: l})
			}
		}
		return out
	}
	seen, classSeen := map[string]bool{}, map[string]bool{}
	for i, p := range f.AssetPortfolios {
		where := fmt.Sprintf("asset_portfolios[%d]", i)
		if p.Name == nil || strings.TrimSpace(*p.Name) == "" {
			errs = append(errs, yamlx.Missing(where+".name"))
			continue
		}
		name, err := checkName(where, "portfolio", *p.Name, seen, func(n string) string {
			if ReservedPortfolioName(n) {
				return " (it would name an output column beside the portfolios')"
			}
			return ""
		})
		if err != nil {
			errs = append(errs, err)
		}
		errs = append(errs, checkTags(where, p.Tags)...)
		if p.Holdings != nil {
			errs = append(errs, fmt.Errorf("%s: holdings: is now classes: (one entry per holdings file, with its name, type and assumptions)", where))
		}
		if p.Cashflows != nil {
			errs = append(errs, fmt.Errorf("%s: cashflows: is now an external class's own (classes[].cashflows)", where))
		}
		ap := AssetPortfolio{Name: name, Tags: p.Tags}
		for j, c := range p.Classes {
			w := fmt.Sprintf("%s.classes[%d]", where, j)
			switch {
			case c.File == nil:
				errs = append(errs, yamlx.Missing(w+".file", "the class's holdings file"))
				continue
			case c.Layout == nil:
				errs = append(errs, yamlx.Missing(w+".layout", "its layout file, whose record says the kind, or a built-in layout (builtin:...)"))
				continue
			}
			ac := AssetClass{File: file(w, "file", *c.File)}
			l, err := layoutKey(dir, w, "layout", *c.Layout)
			if err != nil {
				errs = append(errs, err)
			}
			ac.Layout = l
			n := ""
			if c.Name != nil {
				n = strings.TrimSpace(*c.Name)
			}
			if n == "" {
				n = classNameOf(ac.File)
			}
			if ac.Name, err = checkClassName(w, n, classSeen); err != nil {
				errs = append(errs, err)
			}
			if c.Type != nil && strings.TrimSpace(*c.Type) != "" {
				t, err := yamlx.Choice(w+".type", strings.ToLower(strings.TrimSpace(*c.Type)), AssetClassTypes...)
				if err != nil {
					errs = append(errs, err)
				}
				ac.Type = t
			}
			if c.Assumptions != nil && strings.TrimSpace(*c.Assumptions) != "" {
				ac.Assumptions = file(w, "assumptions", *c.Assumptions)
			}
			ac.Companions = files(w+".companions", c.Companions)
			ac.Cashflows = files(w+".cashflows", c.Cashflows)
			ap.Classes = append(ap.Classes, ac)
		}
		if p.Assumptions == nil {
			errs = append(errs, yamlx.Missing(where+".assumptions", "the portfolio assumptions YAML"))
		} else {
			ap.Assumptions = file(where, "assumptions", *p.Assumptions)
		}
		s.Portfolios = append(s.Portfolios, ap)
	}
	seen = map[string]bool{}
	for i, st := range f.AssetStrategies {
		where := fmt.Sprintf("asset_strategies[%d]", i)
		if st.Name == nil || strings.TrimSpace(*st.Name) == "" {
			errs = append(errs, yamlx.Missing(where+".name"))
			continue
		}
		name, err := checkName(where, "strategy", *st.Name, seen, func(n string) string {
			if ReservedStrategyName(n) {
				return ": a projection's strategy: none selects no strategy"
			}
			return ""
		})
		if err != nil {
			errs = append(errs, err)
		}
		if st.File == nil {
			errs = append(errs, yamlx.Missing(where+".file", "the strategy YAML"))
			continue
		}
		s.Strategies = append(s.Strategies, AssetStrategy{Name: name, File: file(where, "file", *st.File)})
	}
	return errs
}

// classNameOf is a class's blank name: its holdings file's name without
// the extension, as it is.
func classNameOf(path string) string {
	base := filepath.Base(path)
	return strings.TrimSpace(strings.TrimSuffix(base, filepath.Ext(base)))
}

// checkClassName reads an asset class's name (AC1b): any text, trimmed,
// not blank and without control characters (a line break or tab would
// split the run log's and messages' lines), unique in the model in any
// case (seen holds the names so far, in lower case). Spaces and any other
// character are allowed: where a name goes into a file name or a URL, it
// is encoded there.
func checkClassName(where, name string, seen map[string]bool) (string, error) {
	name = strings.TrimSpace(name)
	key := strings.ToLower(name)
	var err error
	switch {
	case name == "":
		err = fmt.Errorf("%s: give the asset class a name, or a holdings file whose name gives it one", where)
	case strings.ContainsFunc(name, unicode.IsControl):
		err = fmt.Errorf("%s: asset class name %q has a line break, tab or other control character: give it one line of text", where, name)
	case seen[key]:
		err = fmt.Errorf("%s: asset class name %q is used twice (class names are unique in the model, in any case)", where, name)
	}
	seen[key] = true
	return name, err
}

// loadScenarios reads the scenarios: block: loads its files and resolves
// its run against them.
func (s *Settings) loadScenarios(interest, index *string, run any, dir string) []error {
	const key = "scenarios"
	var errs []error
	// given reads a file key, nil when it is left out.
	given := func(name string, p *string) string {
		if p == nil {
			return ""
		}
		f, err := pathKey(dir, "projection."+key, name, *p)
		if err != nil {
			errs = append(errs, err)
		}
		return f
	}
	if p := given("interest", interest); p != "" {
		r, err := scenarios.LoadInterestRates(p)
		if err != nil {
			errs = append(errs, fmt.Errorf("projection.%s.interest: %w", key, err))
		} else {
			s.InterestRates = &r
		}
	}
	if p := given("index", index); p != "" {
		l, err := scenarios.LoadIndexLevels(p)
		if err != nil {
			errs = append(errs, fmt.Errorf("projection.%s.index: %w", key, err))
		} else {
			s.IndexLevels = &l
		}
	}
	s.ScenarioRun = "1"
	switch r := run.(type) {
	case nil:
	case string:
		s.ScenarioRun = strings.TrimSpace(r)
	case uint64, int64, int:
		s.ScenarioRun = fmt.Sprint(r)
	default:
		errs = append(errs, fmt.Errorf("projection.%s.run: %v must be all, a scenario number or a list such as 1-3,7", key, r))
	}
	if s.ScenarioRun == "" {
		errs = append(errs, fmt.Errorf("projection.%s.run is blank (give all, a scenario number or a list such as 1-3,7, or leave it out for scenario 1)", key))
		s.ScenarioRun = "1"
	}
	if interest == nil && index == nil {
		errs = append(errs, fmt.Errorf("projection.%s names no scenario file: give interest (an interest rate scenario layout YAML), index (an index scenario layout YAML) or both, or leave the block out", key))
	}
	if len(errs) > 0 {
		return errs
	}
	if ir, il := s.InterestRates, s.IndexLevels; ir != nil && il != nil && len(ir.Scenarios) != len(il.Scenarios) {
		return []error{fmt.Errorf("projection.%s: the interest rate scenarios (%s) have %d scenarios and the index scenarios (%s) %d; scenario n must mean the same world in both, so give files with the same number",
			key, ir.LayoutFile, len(ir.Scenarios), il.LayoutFile, len(il.Scenarios))}
	}
	nums, err := scenarios.ResolveList(s.ScenarioRun, s.ScenarioCount(), s.ScenarioFile())
	if err != nil {
		return []error{fmt.Errorf("projection.%s.run: %w", key, err)}
	}
	s.ScenarioNums = nums
	return nil
}

// InheritFromParents gives each linked new-sales line (NewSalesOf) what it
// takes from its parent: the product, the in-force layout (its cells'
// layout), the treaties, the reserve and nonforfeiture bases unless it
// gives its own, and the assumptions file when it gives none. The parent
// must be an in-force line of the same list. The lines are returned in
// their order; lines are not changed in place. A line whose parent is
// refused is returned as given, with the error. The GUI reads its lines
// through it too, so the rule is written once.
func InheritFromParents(lines []Line) ([]Line, error) {
	byName := map[string]*Line{}
	for i := range lines {
		byName[lines[i].Name] = &lines[i]
	}
	out := slices.Clone(lines)
	var errs []error
	for i := range out {
		l := &out[i]
		if l.NewSalesOf == "" {
			continue
		}
		p, ok := byName[l.NewSalesOf]
		switch {
		case !ok:
			errs = append(errs, fmt.Errorf("line %s: new_sales_of names %s, which is not a line of this projection", l.Name, l.NewSalesOf))
			continue
		case p.NewSalesOf != "":
			errs = append(errs, fmt.Errorf("line %s: new_sales_of names %s, which is itself a linked new-sales line (of %s): name the in-force line", l.Name, p.Name, p.NewSalesOf))
			continue
		case p.Inforce == "":
			errs = append(errs, fmt.Errorf("line %s: new_sales_of names %s, which is a new-sales-only line: a linked line's parent is an in-force line", l.Name, p.Name))
			continue
		}
		l.Product, l.InforceLayout, l.Reinsurance = p.Product, p.InforceLayout, p.Reinsurance
		if l.Reserve == (ReserveSetting{}) {
			l.Reserve = p.Reserve
		}
		if l.Nonforfeiture == "" {
			l.Nonforfeiture = p.Nonforfeiture
		}
		if l.Assumptions == "" {
			l.Assumptions = p.Assumptions
		}
	}
	return out, errors.Join(errs...)
}

// ReserveSetting is a product's reserve method and the keys that go with it
// (lines_of_business[]: reserve_method, reserve_anchor,
// reserve_anchor_missing_groups, statutory_basis). reserves.New builds the
// basis from it and checks the keys go with the method. A projection uses
// it; a valuation uses its own basis's methods, and reads it only for a
// treaty's ceded reserve.
type ReserveSetting struct {
	Method              string // pv_cash_flows, account_value, cash_value or us_stat; "" for no reserve
	Anchor              string // "ledger" (pv_cash_flows only) or ""
	AnchorMissingGroups string // "error" or "unscaled" (with Anchor), or ""
	// StatutoryBasis is the legacy US statutory settings file (absolute),
	// "" for none: the projection reads it on us_stat; a US statutory
	// valuation reads it whatever Method is.
	StatutoryBasis string
}

// ReserveMethods are the values reserve_method takes: the methods
// registered in package reserves (reserves.Methods; TestMethodsMatchProjection).
var ReserveMethods = []string{"account_value", "cash_value", "pv_cash_flows", "us_stat"}

// trimmed is a string key's value, trimmed; "" when it is left out.
func trimmed(v *string) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(*v)
}

// layoutKey reads a layout key: a built-in layout's reserved name
// (builtin:...), which is not a path, or a file (pathKey).
func layoutKey(dir, where, key, value string) (string, error) {
	if v := strings.TrimSpace(value); strings.HasPrefix(v, BuiltinPrefix) {
		return v, nil
	}
	return pathKey(dir, where, key, value)
}

// CompletedMonths returns the number of whole months from `from` to `to`.
func CompletedMonths(from, to time.Time) int {
	m := (to.Year()-from.Year())*12 + int(to.Month()) - int(from.Month())
	if to.Day() < from.Day() {
		m--
	}
	return m
}

// SettingsFileShape is a zero value of the struct a projection file decodes
// into, for the GUI's document schema (which reads its yaml tags). The
// valuations: list is left out: the GUI shows it only behind the reporting
// flag (VB02 adds the page and puts the key in the shape). So are a
// portfolio's old holdings: and cashflows: keys, read only to say what
// replaced them.
func SettingsFileShape() any {
	t := reflect.TypeOf(settingsFile{})
	var fields []reflect.StructField
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		switch f.Name {
		case "Valuations":
			continue
		case "AssetPortfolios":
			f.Type = reflect.SliceOf(withoutFields(f.Type.Elem(), "Holdings", "Cashflows"))
		}
		fields = append(fields, f)
	}
	return reflect.New(reflect.StructOf(fields)).Elem().Interface()
}

// withoutFields is struct type t less the named fields.
func withoutFields(t reflect.Type, names ...string) reflect.Type {
	var fields []reflect.StructField
	for i := 0; i < t.NumField(); i++ {
		if !slices.Contains(names, t.Field(i).Name) {
			fields = append(fields, t.Field(i))
		}
	}
	return reflect.StructOf(fields)
}
