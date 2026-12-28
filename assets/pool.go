package assets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The pool: the one asset portfolio a projection projects, built from the
// portfolios it selects (the model's asset_portfolios) and its one
// strategy. Each portfolio is its asset classes (classes.go: each a
// holdings file read through its layout, whose record says the kind, with
// its companion files, an external class's cash flow files and its own
// assumptions file) and its assumptions file of portfolio-wide keys
// (portfolio.go). The pool holds every selected portfolio's holdings, in
// model order, each with its class's assumptions resolved for it
// (investment expense, default rate, default scalars), and the strategy's
// universe, cash and trading (strategyfile.go); with no strategy it holds
// to maturity and its cash earns nothing. The monthly loop (project.go) is
// the one-portfolio loop: the pool is one portfolio to it.
//
// The selected portfolios must share ratings.scheme and defaults.method.
// An asset ID is unique within a portfolio and across the pool. Every
// external holding finds its flows in its portfolio's cash flow files, and
// every asset in them is a holding of the portfolio: both are errors (up to
// 20 IDs listed), or with reject_rows the holding's rejection and the
// orphans in the load report.

// BuiltinLegacyCashflows is the reserved name of the built-in layout of the
// legacy external cash flow CSV (by cashflow_id).
const BuiltinLegacyCashflows = "builtin:legacy_external_cashflows"

// FileRef is a file and its layout: a path, or a built-in layout's
// reserved name.
type FileRef struct {
	File, Layout string
}

// PortfolioSpec is one portfolio of the pool, its paths resolved.
type PortfolioSpec struct {
	Name    string
	Tags    []string
	Classes []ClassSpec
	// Assumptions is the portfolio's own file: its portfolio-wide keys.
	Assumptions string
	// Layers are files merged over the assumptions (a sensitivity's
	// all_portfolios file and the portfolio's own override): their
	// portfolio-wide keys over the portfolio's file, their per-holding keys
	// over every class's (PortfolioLayers, ClassLayers).
	Layers []yamlx.Layer
	// OmitSegments names row tags held by another legal entity when the
	// portfolio is shared. Standalone projections leave it nil.
	OmitSegments map[string]bool
}

// ClassSpec is one asset class of a portfolio (classes.go), its paths
// resolved.
type ClassSpec struct {
	Name string
	// Type is the class type (ClassTypes); "" reads it from the format.
	Type     string
	Holdings FileRef
	// Assumptions is the class's assumptions file; "" for none (every
	// per-holding key blank).
	Assumptions string
	// Companions are its principal schedule, bond call schedule and
	// mortgage penalty files; Cashflows an external class's cash flows.
	Companions []FileRef
	Cashflows  []FileRef
}

// StrategyRef is the pool's strategy: its name in the model and its file.
type StrategyRef struct {
	Name, File string
}

// PoolSpec is what the pool is made of.
type PoolSpec struct {
	// Source names the pool in messages: the model projection file.
	Source        string
	ValuationDate time.Time
	Portfolios    []PortfolioSpec
	Strategy      *StrategyRef // nil: none
	// RejectRows skips each bad row of a holdings, cash flow or universe
	// file, keeping it in PoolInfo.Rejected, and the load goes on without
	// it (reject_rows); off, a bad row fails the load.
	RejectRows bool
	// OnReject, with RejectRows, also hears each row left out as it is
	// left out, the file's own rejections and those of a holding the
	// portfolio's checks reject (a call date with no price), whether or
	// not the load then succeeds: the Holdings page counts each file's
	// accepted rows as the load does.
	OnReject func(RejectedRow)
}

// RejectedRow is a row a pool's load left out (reject_rows): its file and
// the rejection.
type RejectedRow struct {
	File string
	layout.Rejection
}

// FileInfo is one input file of the pool, for the run log and the load
// report.
type FileInfo struct {
	Portfolio string // "" for the strategy's universe
	Class     string // the asset class whose file it is; "" for the universe
	Role      string // holdings, cashflows or universe
	File      string
	Layout    string   // the layout file, or a built-in's reserved name
	Tables    []string // files read by the layout's derived fields
	Record    string   // the layout's record
	SHA256    string
	Stats     layout.ReadStats
	// Orphans are, for a cash flow file, the asset IDs of flows no holding
	// of the portfolio has (left out, with reject_rows).
	Orphans []string
	// Unread are, for a universe read through the built-in layout, the
	// columns of its header that are not a field (a warning: kept, unread).
	Unread []string
	// Absent are the columns its format names that the file lacks, each
	// read from the column headed with its field's name, as the format's
	// value for a blank, or blank (layout.Reader.Absent); none when it has
	// them all.
	Absent []layout.AbsentColumn
}

// PortfolioInfo is one portfolio of the pool as loaded.
type PortfolioInfo struct {
	Name        string
	Tags        []string
	Files       []FileInfo
	Assumptions *PortfolioAssumptions
	// Classes are its asset classes, in model order.
	Classes []ClassInfo
	// Bonds, External, Mortgages and Structured count its holdings by
	// kind; StructuredBy counts the structured ones by structure (cmbs,
	// clo, abs; nil with none).
	Bonds, External, Mortgages, Structured int
	StructuredBy                           map[string]int
	// SaleTiers are its holdings' sale tiers, when its assumptions give
	// sale_priority (nil otherwise).
	SaleTiers *SaleTiers
	// YellowLine are its structured holdings rated below A, in load order
	// (yellowline.go; nil with none).
	YellowLine []YellowLineHolding
}

// ClassInfo is one asset class of a portfolio as loaded.
type ClassInfo struct {
	Name string
	Type string // as given, or read from the format
	// Assumptions are its assumptions file as loaded (SourceFile "" for
	// none).
	Assumptions *ClassAssumptions
	// Holdings counts its holdings.
	Holdings int
	// TableMisses are its assumption tables' holdings without a row, which
	// ran at the key's blank value (TB1b), by table; nil for none.
	TableMisses []assumptions.HoldingTableMiss
}

// PoolInfo is what a pool was built from.
type PoolInfo struct {
	holdingsFiles map[string]string // original holdings input by asset ID
	Portfolios    []PortfolioInfo
	Strategy      *StrategyInfo // nil: none
	Rejected      []RejectedRow // with reject_rows, the rows left out, in load order
	// YellowLine are the asset IDs of the pool's structured holdings rated
	// below A (YellowLineMessage), portfolio by portfolio in load order;
	// nil with none. For the Assets pages' banner.
	YellowLine []string
}

// HoldingFile is the input file that supplied id, or blank for a purchase.
func (c *Config) HoldingFile(id string) string { return c.Pool.holdingsFiles[id] }

// LoadPool builds the pool: each portfolio's assumptions, holdings and cash
// flows, checked and calibrated on the scenario curve, and the strategy.
// opts.InterestRates is the projection's interest rate scenario file (nil
// for none): floaters, market values and cash rates read it, on scenario 1
// (ForScenario moves it).
func LoadPool(spec PoolSpec, opts LoadOptions) (*Config, error) {
	if len(spec.Portfolios) == 0 {
		return nil, errors.New("assets: the pool has no portfolio")
	}
	c := &Config{ValuationDate: spec.ValuationDate, Scenario: 1, SourceFile: spec.Source, InterestRates: opts.InterestRates, ScaleTo: ScaleNone,
		RealizedGains: GainsImmediate, Pool: &PoolInfo{}, undated: opts.Undated, holdingsDate: opts.HoldingsDate}
	var reject func(string, layout.Rejection)
	if spec.RejectRows {
		reject = func(file string, r layout.Rejection) {
			c.Pool.Rejected = append(c.Pool.Rejected, RejectedRow{File: file, Rejection: r})
			if spec.OnReject != nil {
				spec.OnReject(RejectedRow{File: file, Rejection: r})
			}
		}
	}
	var errs []error
	as := make([]*PortfolioAssumptions, len(spec.Portfolios))
	for i, p := range spec.Portfolios {
		a, err := LoadPortfolioAssumptions(p.Assumptions, p.Layers)
		if err != nil {
			errs = append(errs, fmt.Errorf("portfolio %s: %w", p.Name, err))
			continue
		}
		as[i] = a
		for _, w := range a.Warnings {
			c.Warnings = append(c.Warnings, a.SourceFile+": "+w)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	// Each class's assumptions, the portfolio's layers' per-holding keys
	// over each, the rules checked in the portfolio's rating scheme.
	cls := make([][]*ClassAssumptions, len(spec.Portfolios))
	for i, p := range spec.Portfolios {
		for _, k := range p.Classes {
			a, err := LoadClassAssumptions(k.Assumptions, k.layers(p.Layers))
			if err == nil {
				err = a.checkRules(as[i].RatingScheme)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("portfolio %s: asset class %s: %w", p.Name, k.name(), err))
				continue
			}
			for _, w := range a.Warnings {
				c.Warnings = append(c.Warnings, a.SourceFile+": "+w)
			}
			cls[i] = append(cls[i], a)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	first := as[0]
	for i, a := range as[1:] {
		if a.RatingScheme != first.RatingScheme {
			errs = append(errs, fmt.Errorf("portfolios %s and %s are one pool, and their ratings.scheme differ (%s in %s, %s in %s): give them the same scheme, or select one",
				spec.Portfolios[0].Name, spec.Portfolios[i+1].Name, orNone(first.RatingScheme), first.SourceFile, orNone(a.RatingScheme), a.SourceFile))
		}
		if a.DefaultMethod != first.DefaultMethod {
			errs = append(errs, fmt.Errorf("portfolios %s and %s are one pool, and their defaults.method differ (%s in %s, %s in %s): give them the same method, or select one",
				spec.Portfolios[0].Name, spec.Portfolios[i+1].Name, first.DefaultMethod, first.SourceFile, a.DefaultMethod, a.SourceFile))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	c.RatingScheme, c.DefaultMethod = first.RatingScheme, first.DefaultMethod
	if err := checkSaleCoverage(spec.Portfolios, as); err != nil {
		return nil, err
	}
	c.salePriority = first.HasSalePriority()

	fileOf := map[string]string{} // asset ID -> its holdings file, across the pool
	if opts.TrackHoldingInputs {
		c.Pool.holdingsFiles = fileOf
	}
	var merged *externalFile
	for i, p := range spec.Portfolios {
		bonds, ext, info, err := c.readPortfolio(&p, as[i], cls[i], reject, opts.EmptyRolledHoldings)
		if err != nil {
			errs = append(errs, fmt.Errorf("portfolio %s: %w", p.Name, err))
			continue
		}
		for _, b := range bonds {
			if other, dup := fileOf[b.ID]; dup {
				errs = append(errs, fmt.Errorf("asset_id %q is in %s and in %s: an asset ID must be unique across the portfolios a projection selects", b.ID, other, info.fileOf[b.ID]))
				continue
			}
			fileOf[b.ID] = info.fileOf[b.ID]
		}
		c.Bonds = append(c.Bonds, bonds...)
		c.Portfolios = append(c.Portfolios, p.Name)
		c.Pool.Portfolios = append(c.Pool.Portfolios, info.PortfolioInfo)
		for _, y := range info.YellowLine {
			c.Pool.YellowLine = append(c.Pool.YellowLine, y.ID)
		}
		if ext != nil {
			if merged == nil {
				merged = &externalFile{}
			}
			merged.merge(ext)
		}
		c.Warnings = append(c.Warnings, info.warnings...)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	c.External = merged
	// The holdings files, for the statements' basis line.
	var holdings, sums []string
	for _, p := range c.Pool.Portfolios {
		for _, f := range p.Files {
			if f.Role == "holdings" {
				holdings, sums = append(holdings, f.File), append(sums, f.SHA256)
			}
		}
	}
	c.InforceFile, c.InforceSHA256 = strings.Join(holdings, ", "), sums[0]
	if len(sums) > 1 {
		sum := sha256.Sum256([]byte(strings.Join(sums, "")))
		c.InforceSHA256 = hex.EncodeToString(sum[:])
	}
	if spec.Strategy == nil {
		c.Strategy, _ = (&strategyFile{old: StrategyNone}).build(nil, "")
	} else {
		// What it buys costs what the first portfolio's first class's
		// holdings cost, where bought_assets does not say (AC1; before
		// classes, the first portfolio's).
		info, err := c.loadStrategy(spec.Strategy.Name, spec.Strategy.File, first, cls[0][0], reject)
		if err != nil {
			return nil, fmt.Errorf("strategy %s: %w", spec.Strategy.Name, err)
		}
		c.Pool.Strategy = info
	}
	c.setLabels()
	if c.undated {
		return c, nil
	}
	if err := c.calibrate(); err != nil {
		return nil, fmt.Errorf("%s: %w", spec.Source, err)
	}
	return c, nil
}

// orNone is a rating scheme, or "none".
func orNone(scheme string) string {
	if scheme == "" {
		return "none"
	}
	return scheme
}

// merge adds a portfolio's cash flow files to the pool's: their paths and
// hashes for the run log, their warnings, and require_scenario_cashflows
// when any portfolio sets it.
func (f *externalFile) merge(o *externalFile) {
	if f.path == "" {
		f.path, f.sha256 = o.path, o.sha256
	} else {
		f.path += ", " + o.path
		sum := sha256.Sum256([]byte(f.sha256 + o.sha256))
		f.sha256 = hex.EncodeToString(sum[:])
	}
	f.require = f.require || o.require
	f.warnings = append(f.warnings, o.warnings...)
}

// portfolioRead is a portfolio as read: its info, each holding's file and
// the load's warnings.
type portfolioRead struct {
	PortfolioInfo
	fileOf   map[string]string
	warnings []string
}

// name is the class's name: its own, or its holdings file's name without
// the extension.
func (k *ClassSpec) name() string {
	if k.Name != "" {
		return k.Name
	}
	base := filepath.Base(k.Holdings.File)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// classFileRef is one file of a portfolio's classes, in reading order.
type classFileRef struct {
	FileRef
	class     int  // index into the portfolio's classes
	companion bool // a companion file, not the class's holdings
}

// readPortfolio reads a portfolio's classes' holdings, companion and cash
// flow files, checks them against each other and resolves its assumptions
// for each holding: its sale tier from the portfolio's (a), the rest from
// its class's (cls, one per class). Companion rows attach to the
// portfolio's holdings by asset ID, as before classes.
func (c *Config) readPortfolio(p *PortfolioSpec, a *PortfolioAssumptions, cls []*ClassAssumptions, reject func(string, layout.Rejection), emptyRolled map[string]bool) ([]Bond, *externalFile, *portfolioRead, error) {
	pr := &portfolioRead{PortfolioInfo: PortfolioInfo{Name: p.Name, Tags: p.Tags, Assumptions: a}, fileOf: map[string]string{}}
	if len(p.Classes) == 0 {
		return nil, nil, nil, errors.New("give an asset class (classes:)")
	}
	scope := newHoldingScope(p.OmitSegments)
	types := make([]string, len(p.Classes))
	var refs, flows []classFileRef
	for i := range p.Classes {
		k := &p.Classes[i]
		types[i] = k.Type
		refs = append(refs, classFileRef{FileRef: k.Holdings, class: i})
		for _, f := range k.Companions {
			refs = append(refs, classFileRef{FileRef: f, class: i, companion: true})
		}
		for _, f := range k.Cashflows {
			flows = append(flows, classFileRef{FileRef: f, class: i})
		}
		pr.Classes = append(pr.Classes, ClassInfo{Name: k.name(), Assumptions: cls[i]})
	}
	if scope != nil {
		// Collect foreign holding IDs before any companion is read.
		// A schedule may name a holding in another class of this portfolio.
		slices.SortStableFunc(refs, func(a, b classFileRef) int {
			switch {
			case a.companion == b.companion:
				return 0
			case a.companion:
				return 1
			default:
				return -1
			}
		})
	}
	classOf := map[string]int{} // asset ID -> its class
	inClass := func(i int, err error) error {
		return fmt.Errorf("asset class %s: %w", p.Classes[i].name(), err)
	}
	rejectIn := func(file string) func(layout.Rejection) {
		if reject == nil {
			return nil
		}
		return func(r layout.Rejection) { reject(file, r) }
	}
	read := func(ref classFileRef, role string) ([]byte, *layout.Layout, *FileInfo, error) {
		body, err := yamlx.ReadFile(ref.File)
		if err != nil {
			return nil, nil, nil, err
		}
		sum := sha256.Sum256(body)
		fi := &FileInfo{Portfolio: p.Name, Class: p.Classes[ref.class].name(), Role: role, File: ref.File, Layout: ref.Layout, SHA256: hex.EncodeToString(sum[:])}
		if layout.Builtin(ref.Layout) {
			return body, nil, fi, nil
		}
		l, err := LoadLayout(ref.Layout)
		if err != nil {
			return nil, nil, nil, err
		}
		fi.Record = l.Catalog().RecordName()
		fi.Tables = DerivedFiles(l)
		fi.Absent = absentIn(body, l)
		return body, l, fi, nil
	}
	var bonds []Bond
	var declared []string
	var errs []error
	var sched scheduleRows
	var calls callSchedule // the call schedule files' rows (AM1b); nil: none
	callFile := map[string]string{}
	var penalties penaltySchedule // the mortgage penalties files' rows (AM2a); nil: none
	penaltyFile := map[string]string{}
	emptyClasses := 0
	for _, ref := range refs {
		body, l, fi, err := read(ref, "holdings")
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if err := checkClassFile(&ref, &types[ref.class], l, len(p.Classes[ref.class].Cashflows) > 0); err != nil {
			errs = append(errs, inClass(ref.class, fmt.Errorf("%s: %w", ref.File, err)))
			continue
		}
		var got []Bond
		switch {
		case ref.Layout == BuiltinLegacyHoldings:
			var warnings []string
			before := scope.count()
			got, warnings, err = readLegacyHoldings(body, scope)
			pr.warnings = append(pr.warnings, warnings...)
			fi.Record = "legacy holdings"
			leftOut := scope.count() - before
			fi.Stats = layout.ReadStats{Read: len(got) + leftOut, Accepted: len(got), LeftOut: leftOut}
		case l == nil:
			err = fmt.Errorf("layout %s: no built-in layout of that name for holdings (the built-in is %s)", ref.Layout, BuiltinLegacyHoldings)
		case l.Catalog() == bondHoldingsCatalog:
			var warnings []string
			got, warnings, err = readBondHoldings(bytes.NewReader(body), l, rejectIn(ref.File), &fi.Stats, scope, c.datedAt())
			pr.warnings = append(pr.warnings, warnings...)
		case l.Catalog() == externalHoldingsCatalog:
			got, err = readExternalHoldings(bytes.NewReader(body), l, rejectIn(ref.File), &fi.Stats, scope, c.datedAt())
		case l.Catalog() == mortgageHoldingsCatalog:
			var warnings []string
			got, warnings, err = readMortgageHoldings(bytes.NewReader(body), l, rejectIn(ref.File), &fi.Stats, scope, c.datedAt())
			pr.warnings = append(pr.warnings, warnings...)
		case l.Catalog() == structuredHoldingsCatalog:
			var warnings []string
			got, warnings, err = readStructuredHoldings(bytes.NewReader(body), l, rejectIn(ref.File), &fi.Stats, scope, c.datedAt())
			pr.warnings = append(pr.warnings, warnings...)
		case l.Catalog() == principalScheduleCatalog:
			var rows map[string][]sinkPayment
			if rows, err = readPrincipalSchedule(bytes.NewReader(body), l, c.ValuationDate, rejectIn(ref.File), &fi.Stats, scope); err == nil {
				err = sched.add(ref.File, rows)
			}
		case l.Catalog() == bondCallScheduleCatalog:
			var sch callSchedule
			if sch, err = readCallSchedule(bytes.NewReader(body), l, rejectIn(ref.File), &fi.Stats, scope); err == nil {
				if calls == nil {
					calls = callSchedule{}
				}
				for id, rows := range sch {
					if other, dup := callFile[id]; dup {
						err = fmt.Errorf("the call schedule of %s is in %s too: give each bond's call prices in one file", id, other)
						break
					}
					callFile[id], calls[id] = ref.File, rows
				}
			}
		case l.Catalog() == mortgagePenaltiesCatalog:
			var sch penaltySchedule
			if sch, err = readPenaltySchedule(bytes.NewReader(body), l, rejectIn(ref.File), &fi.Stats, scope); err == nil {
				if penalties == nil {
					penalties = penaltySchedule{}
				}
				for id, rows := range sch {
					if other, dup := penaltyFile[id]; dup {
						err = fmt.Errorf("the penalties of %s are in %s too: give each loan's penalties in one file", id, other)
						break
					}
					penaltyFile[id], penalties[id] = ref.File, rows
				}
			}
		default:
			err = fmt.Errorf("layout %s is a %s layout: a holdings file is read through a %s, %s, %s, %s, %s, %s or %s layout", ref.Layout, fi.Record, RecordBondHoldings, RecordMortgageHoldings, RecordStructuredHoldings, RecordExternalHoldings, RecordPrincipalSchedule, RecordBondCallSchedule, RecordMortgagePenalties)
		}
		if !ref.companion && emptyRolled[ref.File] && errors.Is(err, errNoHoldings) && fi.Stats.Read == 0 {
			emptyClasses++
			err = nil
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", ref.File, err))
			continue
		}
		if l != nil {
			declared = append(declared, l.Attributes()...)
		}
		for _, b := range got {
			if other, dup := pr.fileOf[b.ID]; dup {
				errs = append(errs, fmt.Errorf("asset_id %q is in %s and in %s: give each asset one id", b.ID, other, ref.File))
				continue
			}
			pr.fileOf[b.ID] = ref.File
			classOf[b.ID] = ref.class
			if scope != nil {
				scope.own[b.ID] = true
				if b.ext != nil && b.ext.ID != "" {
					scope.own[b.ext.ID] = true
				}
			}
			bonds = append(bonds, b)
		}
		pr.Files = append(pr.Files, *fi)
	}
	var ext *externalFile
	require := false // require_scenario_cashflows: any external class's
	for _, ref := range flows {
		require = require || cls[ref.class].RequireScenarioCashflows
	}
	for _, ref := range flows {
		body, l, fi, err := read(ref, "cashflows")
		if err != nil {
			errs = append(errs, err)
			continue
		}
		var got map[string]*ExternalAsset
		switch {
		case ref.Layout == BuiltinLegacyCashflows:
			got, err = readLegacyCashFlows(body, c.flowsDate(body, nil), &fi.Stats, scope)
			fi.Record = "legacy external cash flows"
			if scope == nil {
				n := dataRows(body)
				fi.Stats = layout.ReadStats{Read: n, Accepted: n}
			}
		case l == nil:
			err = fmt.Errorf("layout %s: no built-in layout of that name for cash flows (the built-in is %s)", ref.Layout, BuiltinLegacyCashflows)
		case l.Catalog() == externalCashflowsCatalog:
			var warnings []string
			got, warnings, err = readFlows(bytes.NewReader(body), l, c.flowsDate(body, l), "asset_id", rejectIn(ref.File), &fi.Stats, scope)
			pr.warnings = append(pr.warnings, warnings...)
		default:
			err = fmt.Errorf("layout %s is a %s layout: a cash flow file is read through an %s layout", ref.Layout, fi.Record, RecordExternalCashflows)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", ref.File, err))
			continue
		}
		if len(got) == 0 && fi.Stats.LeftOut > 0 {
			pr.Files = append(pr.Files, *fi)
			continue
		}
		if ext == nil {
			ext = &externalFile{assets: map[string]*ExternalAsset{}, require: require}
			ext.path, ext.sha256 = ref.File, fi.SHA256
		} else {
			ext.path += ", " + ref.File
			sum := sha256.Sum256([]byte(ext.sha256 + fi.SHA256))
			ext.sha256 = hex.EncodeToString(sum[:])
		}
		for id, x := range got {
			if _, dup := ext.assets[id]; dup {
				errs = append(errs, fmt.Errorf("%s: the cash flows of %s are in another of the portfolio's cash flow files too: give each asset's flows in one file", ref.File, id))
				continue
			}
			ext.assets[id] = x
		}
		pr.Files = append(pr.Files, *fi)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, nil, nil, err
	}
	for _, at := range a.attributes() {
		if !contains(declared, at) {
			errs = append(errs, fmt.Errorf("%s's rules name the attribute %s, which no holdings layout of the portfolio declares", a.SourceFile, at))
		}
	}
	for i, k := range cls { // a class's rules may name what any layout of the portfolio declares, as before classes
		for _, at := range k.attributes() {
			if !contains(declared, at) {
				errs = append(errs, inClass(i, fmt.Errorf("%s's rules name the attribute %s, which no holdings layout of the portfolio declares", orBlank(k.SourceFile), at)))
			}
		}
	}
	sub := &Config{ValuationDate: c.ValuationDate, undated: c.undated, InterestRates: c.InterestRates, Scenario: 1, RatingScheme: a.RatingScheme, Bonds: bonds,
		InforceFile: p.Classes[0].Holdings.File}
	for i, b := range sub.Bonds {
		if b.Rating == "" {
			continue
		}
		if scale := ratingScaleFor(b.Kind(), sub.RatingScheme); scale == RatingsCM {
			// A mortgage loan rates in the cm scale whatever the scheme.
			if r, err := yamlx.ChoiceUpper("rating", b.Rating, ratingScales[RatingsCM]...); err != nil {
				errs = append(errs, fmt.Errorf("asset %s (%s): rating %q is not in %s: a mortgage loan's rating is in that scale whatever ratings.scheme says (a layout code table can map other codes onto it)",
					b.ID, pr.fileOf[b.ID], strings.TrimSpace(b.Rating), scaleWords(RatingsCM)))
			} else {
				sub.Bonds[i].Rating = r
			}
			continue
		}
		if sub.RatingScheme == "" {
			errs = append(errs, fmt.Errorf("asset %s (%s) has a rating, so give ratings.scheme in %s", b.ID, pr.fileOf[b.ID], a.SourceFile))
		} else if r, err := checkRating(sub.RatingScheme, b.Rating); err != nil {
			errs = append(errs, fmt.Errorf("asset %s (%s): %w", b.ID, pr.fileOf[b.ID], err))
		} else {
			sub.Bonds[i].Rating = r
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, nil, nil, err
	}
	hasExt := slices.ContainsFunc(sub.Bonds, func(b Bond) bool { return b.ext != nil })
	switch {
	case ext == nil && hasExt:
		return nil, nil, nil, errors.New("it holds external assets, so give their cash flow files (cashflows:)")
	case ext != nil && !hasExt:
		return nil, nil, nil, fmt.Errorf("cash flow files %s, but no holding is an external asset: remove them, or add the external holdings", ext.path)
	}
	rejected := map[string]bool{}
	var rejectBond func(*Bond, string)
	if reject != nil {
		rejectBond = func(b *Bond, why string) {
			rejected[b.ID] = true
			reject(pr.fileOf[b.ID], layout.Rejection{Line: b.line, Reason: fmt.Sprintf("asset %s: %s", b.ID, why), Fields: []string{"par"}})
		}
	}
	// Principal schedule rows onto their bonds, then each sinker's
	// PrincipalSchedule built at the valuation date (sinks.go).
	orphans, err := sched.attach(sub.Bonds, rejectBond, func(w string) { pr.warnings = append(pr.warnings, w) })
	if err != nil {
		return nil, nil, nil, err
	}
	for i := range pr.Files {
		if pr.Files[i].Record == RecordPrincipalSchedule {
			pr.Files[i].Orphans = orphansIn(orphans, sched.fileOf, pr.Files[i].File)
		}
	}
	for i := range sub.Bonds {
		if b := &sub.Bonds[i]; !rejected[b.ID] && !c.undated {
			if note := b.buildSinks(c.ValuationDate); note != "" {
				pr.warnings = append(pr.warnings, note)
			}
		}
	}
	if ext != nil {
		if err := sub.loadExternal(ext, rejectBond); err != nil {
			return nil, nil, nil, err
		}
		for i := range pr.Files {
			if pr.Files[i].Role == "cashflows" {
				pr.Files[i].Orphans = ext.orphans
			}
		}
		pr.warnings = append(pr.warnings, ext.warnings...)
		ext.warnings = nil
	}
	// Call schedule rows onto their bonds (calls.go).
	callOrphans, err := attachCalls(sub.Bonds, calls, rejectBond)
	if err != nil {
		return nil, nil, nil, err
	}
	for i := range pr.Files {
		if pr.Files[i].Record == RecordBondCallSchedule {
			pr.Files[i].Orphans = orphansIn(callOrphans, callFile, pr.Files[i].File)
		}
	}
	if len(callOrphans) > 0 {
		pr.warnings = append(pr.warnings, fmt.Sprintf("call schedule rows of %s match no bond holding of the portfolio and are left out (the load report lists them)", listIDs(callOrphans)))
	}
	if note := makeWholeNote(sub.Bonds); note != "" {
		pr.warnings = append(pr.warnings, "portfolio "+p.Name+": "+note)
	}
	// Step-down penalty rows onto their loans (prepayment.go).
	penaltyOrphans, err := attachPenalties(sub.Bonds, penalties, rejectBond)
	if err != nil {
		return nil, nil, nil, err
	}
	for i := range pr.Files {
		if pr.Files[i].Record == RecordMortgagePenalties {
			pr.Files[i].Orphans = orphansIn(penaltyOrphans, penaltyFile, pr.Files[i].File)
		}
	}
	if len(penaltyOrphans) > 0 {
		pr.warnings = append(pr.warnings, fmt.Sprintf("mortgage penalty rows of %s match no holding of the portfolio and are left out (the load report lists them)", listIDs(penaltyOrphans)))
	}
	if note := defeasanceNote(sub.Bonds); note != "" {
		pr.warnings = append(pr.warnings, "portfolio "+p.Name+": "+note)
	}
	if note := wacNote(sub.Bonds); note != "" {
		pr.warnings = append(pr.warnings, "portfolio "+p.Name+": "+note)
	}
	if len(rejected) > 0 {
		sub.Bonds = slices.DeleteFunc(sub.Bonds, func(b Bond) bool { return rejected[b.ID] })
	}
	if len(sub.Bonds) == 0 {
		// An empty portfolio is valid when the close excludes all foreign
		// rows or when the expected roll generated every class with no
		// holdings. Neither case hides a rejected row.
		if (scope.count() == 0 && emptyClasses != len(p.Classes)) || len(rejected) > 0 ||
			slices.ContainsFunc(pr.Files, func(f FileInfo) bool { return f.Role == "holdings" && f.Stats.Rejected > 0 }) {
			return nil, nil, nil, errors.New("every holding was rejected")
		}
	}
	if note := ratingConflictNote(sub.Bonds, c.RatingScheme); note != "" {
		pr.warnings = append(pr.warnings, "portfolio "+p.Name+": "+note)
	}
	if note := cardBulletNote(sub.Bonds); note != "" {
		pr.warnings = append(pr.warnings, "portfolio "+p.Name+": "+note)
	}
	type rates struct {
		expense, defaultRate float64
		tier                 saleTier
		class                int // the scalars are the class's
		// The table rows of an expense or default rate along a holding
		// index (TB1b): holdings share one only on the same row, each
		// reading it on its own clock.
		expenseAt, rateAt *assumptions.IndexSchedule
	}
	cache := map[rates]*holdingAssumptions{} // one per distinct set
	for k := range cls {
		if err := cls[k].checkIndexes(types[k]); err != nil {
			errs = append(errs, inClass(k, err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, nil, nil, err
	}
	misses := make([]*assumptions.HoldingMisses, len(cls)) // per class: the holdings its tables have no row for
	for k := range misses {
		misses[k] = &assumptions.HoldingMisses{}
	}
	for i := range sub.Bonds {
		b := &sub.Bonds[i]
		b.Portfolio = p.Name
		kind := b.Kind()
		switch kind {
		case "external":
			pr.External++
		case KindMortgages:
			pr.Mortgages++
		case KindStructured:
			pr.Structured++
			if pr.StructuredBy == nil {
				pr.StructuredBy = map[string]int{}
			}
			pr.StructuredBy[b.Structured.Structure]++
			if belowYellowLine(b) {
				pr.YellowLine = append(pr.YellowLine, YellowLineHolding{ID: b.ID, Rating: b.Rating})
			}
		default:
			pr.Bonds++
		}
		h := assumptions.Holding{ID: b.ID, File: pr.fileOf[b.ID], Kind: kind, Rating: b.Rating, Sector: b.Class(), Portfolio: p.Name,
			StatementSchedule: b.StatementSchedule, Attrs: b.Attrs}
		k := classOf[b.ID]
		pr.Classes[k].Holdings++
		if d := b.PurchaseDate(); d.After(c.ValuationDate) && !c.undated {
			errs = append(errs, fmt.Errorf("asset %s: purchase_date %s is after the valuation date %s", b.ID, d.Format(yamlx.DateLayout), c.ValuationDate.Format(yamlx.DateLayout)))
			continue
		}
		x, err := a.forHolding(h, cls[k], misses[k])
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if b.call != nil {
			if b.call.threshold, err = cls[k].callThresholdFor(h, misses[k]); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		if b.extension, err = cls[k].extensionFor(h, b, misses[k]); err != nil {
			errs = append(errs, err)
			continue
		}
		cpr, cprAt, err := cls[k].cprFor(h, misses[k])
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if b.Mortgage != nil {
			b.Mortgage.CPR = cpr
			if cprAt != nil && !c.undated {
				b.Mortgage.cprAt, b.Mortgage.cprClock = cprAt, b.clock(c.ValuationDate)
			}
		}
		key := rates{x.expense, x.defaultRate, x.tier, k, x.expenseAt, x.rateAt}
		if cache[key] == nil {
			cache[key] = &x
		}
		b.assumed = cache[key]
	}
	if err := errors.Join(errs...); err != nil {
		return nil, nil, nil, err
	}
	for k, m := range misses { // a holding with no row ran at the key's blank (TB1b, D10)
		pr.Classes[k].TableMisses = m.Summary()
		for _, n := range m.Notes() {
			pr.warnings = append(pr.warnings, fmt.Sprintf("portfolio %s: asset class %s: %s", p.Name, p.Classes[k].name(), n))
		}
	}
	if a.HasSalePriority() {
		pr.SaleTiers = saleTiersOf(sub.Bonds)
	}
	for i := range pr.Classes {
		pr.Classes[i].Type = types[i]
	}
	return sub.Bonds, ext, pr, nil
}

// orBlank names a class's assumptions file, or says it has none.
func orBlank(file string) string {
	if file == "" {
		return "the class (no assumptions file)"
	}
	return file
}

// checkClassFile checks one file of a class against its type (typ, set
// from the holdings file's format when blank): the holdings file's record
// is the type's, a companion's one the type takes; cash flows only on an
// external class (or one read through the built-in legacy layout).
func checkClassFile(ref *classFileRef, typ *string, l *layout.Layout, cashflows bool) error {
	legacy := ref.Layout == BuiltinLegacyHoldings
	if !ref.companion {
		if l == nil && !legacy {
			return nil // an unknown built-in: the read's error
		}
		if *typ == "" {
			switch {
			case legacy && cashflows:
				*typ = ClassExternal
			case legacy:
				*typ = ClassBonds
			default:
				if *typ = ClassTypeOf(l); *typ == "" {
					return fmt.Errorf("its format's record is %s, not a holdings record (bond, mortgage, structured or external holdings)", l.Catalog().RecordName())
				}
			}
		} else if !slices.Contains(ClassTypes, *typ) {
			return fmt.Errorf("type %q is not a class type (%s)", *typ, strings.Join(ClassTypes, ", "))
		}
		if err := checkClassType(*typ, l, legacy); err != nil {
			return err
		}
		if cashflows && *typ != ClassExternal && !legacy {
			return fmt.Errorf("cash flow files are for an external class, and this class is type %s: remove them, or give them to the external class", *typ)
		}
		return nil
	}
	if l == nil {
		return fmt.Errorf("a companion file is read through a format (%s takes %s)", *typ, strings.Join(ClassCompanions(*typ), ", "))
	}
	if rec := l.Catalog().RecordName(); !slices.Contains(ClassCompanions(*typ), rec) {
		takes := "no companion files"
		if t := ClassCompanions(*typ); len(t) > 0 {
			takes = strings.Join(t, " and ") + " files"
		}
		return fmt.Errorf("its format's record is %s, and a %s class takes %s", rec, *typ, takes)
	}
	return nil
}

// orphansIn are the orphans whose rows came from file.
func orphansIn(orphans []string, fileOf map[string]string, file string) []string {
	var out []string
	for _, id := range orphans {
		if fileOf[id] == file {
			out = append(out, id)
		}
	}
	return out
}

// dataRows counts a CSV's non-blank lines after its header.
func dataRows(body []byte) int {
	n := -1
	for _, line := range bytes.Split(body, []byte("\n")) {
		if len(bytes.TrimSpace(line)) > 0 {
			n++
		}
	}
	return max(n, 0)
}

// datedAt is the valuation date a holdings file is read at: an undated
// load's (a page's check) holdings date, zero when it has none.
func (c *Config) datedAt() time.Time {
	if c.undated {
		return c.holdingsDate
	}
	return c.ValuationDate
}
