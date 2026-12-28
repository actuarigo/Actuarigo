package reporting

// A valuation's file (EB2a, P2): what each entry of the model's valuations:
// list names. One basis, the entities it values, its horizon, its closes
// folder, its standing settings and its values by close date (at_close).
// A valuation is what a reporting setup with one basis was; this is that
// loader, extended (the type keeps its name, Setup).

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/regimes"
	"github.com/actuarigo/actuarigo/reporting/adequacy"
)

// FormatVersion is the format version of the valuation file.
const FormatVersion = 1

// DefaultHorizonYears is a valuation's horizon when its file leaves
// horizon_years blank: the model key's own blank (projection's
// horizon_years, blank:"50").
const DefaultHorizonYears = 50

// MarketKey is the per-close value naming the close's curves file (the
// market snapshot, EB2a §3): every basis takes it, no plan declares it.
const MarketKey = "market"

// ActualsKey is the per-close value naming the close's actuals file (IF1c:
// the period's actual cash flows, bound to the snapshot source actuals).
// Every basis takes it and no plan declares it. Unlike the curves file it is
// never carried: a close reads the entry on its own date only, since the
// next close's period is a different period (Actuals, CloseValues).
const ActualsKey = "actuals"

// IndexScenariosKey is the per-close value naming the valuation's index
// scenario set (its layout YAML, a resolved path; owner, 2026-12-13): the
// paths every indexed strategy of a close credits from. Every basis takes
// it and no plan declares it; it is carried to a later close as the curves
// file is (CloseValues), until a close's entry gives another or "" (blank
// from that close on). None is a flat index, 0% returns: a valuation never
// reads the index file the model's projection names.
const IndexScenariosKey = "index_scenarios"

// CloseFileKeys are the per-close values every basis takes and no plan
// declares: the files a close reads beside its settings.
var CloseFileKeys = []string{MarketKey, ActualsKey, IndexScenariosKey}

// SetupPathKeys are the keys of a valuation file whose values are paths,
// relative to the file (extends rewrites them in a base). A built-in basis's
// name in basis: is a name, never a path (EB1a); a built-in's file setting
// (kind: file) is a path, relative to the file that writes it.
var SetupPathKeys = slices.Concat([]string{"basis:" + strings.Join(regimes.Names(), ","), "closes", "nonforfeiture:none", "financials:none", "at_close.*." + MarketKey, "at_close.*." + ActualsKey, "at_close.*." + IndexScenariosKey, "at_close.*." + CloseBlockKey + ".vm20.asset_rules"}, regimes.FileSettingKeys(), adequacy.PathKeys())

// Setup is a loaded valuation file; its paths are resolved against the
// file's folder.
type Setup struct {
	// Name is the valuation's name in the model's valuations: list.
	Name string
	// Bases are the valuation's basis, one entry (a built-in's bare name,
	// kept as written; compile.BasisFolder resolves it, an unknown one an
	// error; or a plan folder, resolved against the file's folder), or none
	// when the file names no basis. A list for the compiler's loops.
	Bases []string
	// Regime is the basis's regime (its plan's regime:), "" for none: the
	// key the settings, scope and history_from below are filed under.
	Regime string
	// Periods is the closes folder.
	Periods string
	// HorizonYears is the valuation's horizon (EB2a §2): every run of a
	// close projects to it, whatever the model's own file says.
	HorizonYears int
	// HorizonGiven: the file gives horizon_years (blank, HorizonYears is
	// DefaultHorizonYears).
	HorizonGiven bool
	// Settings are the basis's standing settings, by regime then setting
	// name: the valuation file's settings: under Regime. The compiler
	// checks them strictly against the plan's declared settings (VB01_5a).
	// A per-member declaration also accepts {default:, blocks:} or
	// {default:, entities:}; missing values become member requirements.
	Settings map[string]map[string]any
	// AtClose are the values by close date (YYYY-MM-DD → name → value):
	// each per-close setting the plan declares and the close's curves file
	// (MarketKey, a resolved path). A close reads the entry on its date,
	// else the latest earlier one giving the value (P3, CloseValues); the
	// actuals file (ActualsKey, a resolved path) only on its date.
	AtClose map[string]map[string]any
	// AdequacyFiles holds the exact date and entity only. No carry.
	AdequacyFiles map[string]map[string]adequacy.Files `json:",omitempty" yaml:",omitempty"`
	// Scope optionally selects the entities the basis values, by regime.
	// Absent means all.
	Scope map[string]BasisScope
	// AsRun is a past close's file read as that close ran it (LoadSetupAsRun):
	// what a run now refuses is taken as the close took it.
	AsRun bool `json:",omitempty" yaml:",omitempty"`
	// HeldElsewhere are the entities this valuation leaves out because an
	// earlier valuation of the model on the same basis lists them (EB2a
	// §5, P4): entity → that valuation's name. Filled by the caller that
	// reads the model's list (period.LoadValuation).
	HeldElsewhere map[string]string
	// Others are the files of the model's earlier valuations read for
	// HeldElsewhere (each file and what it extends): a close snapshots
	// them with its own.
	Others []string
	// HistoryFrom is the date the basis's history starts at, inclusive (VB01_7b; VB01_13b), by
	// regime: business older than the first signed period is covered by
	// the opening import's ratios (LDTI's need). YYYY-MM-DD; absent: from
	// the chain's start.
	HistoryFrom map[string]string
	// FirstDate is the valuation's own date before it has a close
	// (first_valuation_date, YYYY-MM-DD; "" for none): the date its pages
	// show and edit per-close settings at, and its first close's default.
	// A valuation's dates are its own: none is read from the model or a
	// projection (PJ1a).
	FirstDate string
	// Nonforfeiture and Financials are a close's runner defaults for lines
	// that name no basis of their own (VB01_13b, Q76: a period never reads
	// config/ implicitly): resolved paths, or "none" when the file says
	// none or leaves the key out. A valuation has no reserve setting: it
	// uses its own basis's methods (runner.Options.Valuation).
	Nonforfeiture, Financials string
	// USStat is the valuation file's us_stat: key (US2b §4): the US stat
	// basis's choices beside its plan settings (the asset split, each
	// chapter's subgroups, exclusion-test groups and test elections). A
	// blank or absent key is every blank meaning.
	USStat USStat
	// IFRS17 is the valuation file's ifrs17: key (IF1a §3): a product's
	// IFRS 17 facts by line, the groups' margin and the opening. A blank or
	// absent key is every blank meaning.
	IFRS17 IFRS17
	// File is the valuation file's path.
	File string
	// Sources are the files read: the file, then the files it extends (a
	// close snapshots them, VB01_6a).
	Sources []string
}

// BasisScope is a generic basis selection. Nil Entities means all; an empty list means none.
type BasisScope struct {
	Entities []string `yaml:"entities,omitempty"`
}

// Basis is the valuation's basis as written ("" for none).
func (s Setup) Basis() string {
	if len(s.Bases) == 0 {
		return ""
	}
	return s.Bases[0]
}

// Standing are the basis's standing settings (nil for none).
func (s Setup) Standing() map[string]any { return s.Settings[s.Regime] }

type setupFile struct {
	Basis    *string   `yaml:"basis"`
	Entities *[]string `yaml:"entities"`
	Horizon  *int      `yaml:"horizon_years" blank:"50" blankclass:"feature"`
	Closes   *string   `yaml:"closes"`
	// Settings: setting → value, the basis's standing settings.
	Settings map[string]any `yaml:"settings"`
	// AtClose: YYYY-MM-DD → setting → value.
	AtClose     map[string]map[string]any `yaml:"at_close"`
	HistoryFrom *string                   `yaml:"history_from"`
	// FirstDate: the valuation's own date before its first close.
	FirstDate *string `yaml:"first_valuation_date"`
	// Reserves is the removed valuation-wide reserve fallback, read only to
	// say where the setting is now.
	Reserves any `yaml:"reserves" deprecated:"refused"`
	// A close's runner defaults: a file, or none.
	Nonforfeiture string `yaml:"nonforfeiture"`
	Financials    string `yaml:"financials"`
	// The US stat basis's choices (US2b §4).
	USStat *usStatFile `yaml:"us_stat"`
	// The IFRS 17 basis's facts by line (IF1a §3).
	IFRS17 *ifrs17File `yaml:"ifrs17"`
}

// Asset split drivers (US2b §5, P3): how a block holding records of more
// than one chapter shares its starting assets between them.
const (
	SplitStatutoryReserve = "statutory_reserve" // each chapter's opening statutory reserve (the blank)
	SplitPVLiability      = "pv_liability"      // each chapter's PV of the block's net liability outgo at a curve
	SplitSpecified        = "specified"         // a share per chapter, given
)

// SplitDrivers are the asset split's drivers.
var SplitDrivers = []string{SplitStatutoryReserve, SplitPVLiability, SplitSpecified}

// USStat is a valuation's us_stat: key, loaded (US2b §4).
type USStat struct {
	AssetAdequacy map[string]adequacy.Election `json:",omitempty" yaml:",omitempty"`
	// AssetSplit is the split of a block's starting assets between its
	// chapters (§5).
	AssetSplit AssetSplit
	// Chapters are each chapter's choices, by chapter (vm20).
	Chapters map[string]ChapterChoices
	// CloseRules are the asset rules the at_close entries name, by close
	// date then chapter (a resolved path, "" for the chapter's built-in
	// rules): a close reads them through AtDate (UP2d,
	// setup_close_rules.go).
	CloseRules map[string]map[string]string
	// CloseOptionMarkets are the dated VM-20 markets, including explicit blanks.
	CloseOptionMarkets map[string]OptionPricing
}

// AssetSplit is the asset split's driver and its inputs. Driver is one of
// SplitDrivers (blank: statutory_reserve); Curve the market snapshot's
// curve pv_liability discounts at (blank: the driver falls back to
// statutory_reserve, said once); Shares each chapter's share for
// specified (a chapter given none has none; none given at all: the
// driver falls back to statutory_reserve, said once).
type AssetSplit struct {
	Driver string
	Curve  string
	Shares map[string]float64
}

// ChapterChoices are a PBR chapter's choices in the valuation's file (D5):
// its SR aggregation subgroups and its exclusion-test groups (blank: each
// block alone; each category within each block) and its test elections
// (blank: run the test, P9).
type ChapterChoices struct {
	Subgroups       []BlockGroup
	ExclusionGroups []BlockGroup
	// Tests are the exclusion tests' elections by name (run_set,
	// run_det): true runs the test. A test the file leaves blank runs.
	Tests map[string]bool
	// SetCertified and DetCertified are the exclusion test groups the
	// actuary certifies as passing the stochastic (VM-20 6.A.1.a.iii) and
	// the deterministic (6.B.2.b) exclusion test by the certification
	// method, an election not a calculation (US3b); NonMaterialSG the ULSG
	// groups whose secondary guarantee meets the definition of a
	// non-material secondary guarantee (6.B.1.a). Blank: none.
	SetCertified, DetCertified, NonMaterialSG []string
	// AltDemonstrated is the election that the company has demonstrated
	// its investment strategy's reserve is at least the alternative's
	// (VM-20 7.E.1.g's guidance note): the alternative is not run. Blank:
	// not demonstrated, both run (US4).
	AltDemonstrated bool
	// PrudentEstimate is the liability overlay from each line's
	// anticipated assumptions to prudent estimate (VM-20 9; a sensitivity
	// file, relative to the valuation file), "" for none: the lines' own
	// assumptions. PrudentEstimateName (UP2b) is the one sensitivity of
	// that file it is, by its name ("" for the old form: a file holding
	// one sensitivity). AssetRules is the company's own asset rules (an asset
	// overlay) over the segments' assumptions, "" for the chapter's
	// built-in (US4).
	PrudentEstimate, AssetRules string
	PrudentEstimateName         string
	// NPRRates are the NPR's valuation interest rate inputs (VM-20 3.C.2:
	// the Moody's averages series and its seed), nil when not given.
	NPRRates *NPRRates
	// Amounts are what the company supplies by group (an exclusion test
	// group's name, "<block>/<category>" for a blank one): the stochastic
	// reserve's additional amount (5.E) and the allocated PIMR (4.A, 5.F,
	// 7.D.7); a group given none has 0 of each (US4).
	Amounts map[string]GroupAmounts
	// IndexFunds maps the model's named indices to the published GOES funds.
	IndexFunds map[string]string
	// OptionPricing is the dated market selected by AtDate.
	OptionPricing OptionPricing
}

// NPRRates are the VM-20 NPR's valuation interest rate inputs (3.C.2):
// Series the Moody's averages file (relative to the valuation file), Seed
// the life series' rates of SeedYear by guarantee duration (the keys le10,
// 10to20, gt20).
type NPRRates struct {
	Series   string
	SeedYear int
	Seed     map[string]float64
}

// NPRSeedKeys are the NPR rates seed's duration keys.
var NPRSeedKeys = []string{"le10", "10to20", "gt20"}

// GroupAmounts are a group's company-supplied amounts (US4): Additional
// the stochastic reserve's additional amount (VM-20 5.E), PIMR the
// allocated PIMR (4.A, 5.F, 7.D.7). Blank 0.
type GroupAmounts struct {
	Additional, PIMR float64
}

// GroupElections are a PBR chapter's elections that name exclusion test
// groups (US3b): the setup page offers the valuation's groups for them.
var GroupElections = []string{"set_certified", "det_certified", "non_material_sg"}

// Certified reports whether the group is in the election's list
// (set_certified, det_certified, non_material_sg).
func (c ChapterChoices) Certified(election, group string) bool {
	switch election {
	case "set_certified":
		return slices.Contains(c.SetCertified, group)
	case "det_certified":
		return slices.Contains(c.DetCertified, group)
	case "non_material_sg":
		return slices.Contains(c.NonMaterialSG, group)
	}
	return false
}

// BlockGroup is a named group of blocks.
type BlockGroup struct {
	Name   string
	Blocks []string
}

// ChapterTests are a chapter's exclusion test elections (US2b §4; US3b
// runs them): run_set the stochastic exclusion test (VM-20 6.A), run_det
// the deterministic (6.B).
var ChapterTests = []string{"run_set", "run_det"}

// Runs reports whether the chapter's test runs: blank (not given) runs it.
func (c ChapterChoices) Runs(test string) bool {
	run, given := c.Tests[test]
	return !given || run
}

type usStatFile struct {
	AssetAdequacy map[string]adequacy.Election `yaml:"asset_adequacy"`
	AssetSplit    *assetSplitFile              `yaml:"asset_split"`
	VM20          *chapterFile                 `yaml:"vm20"`
}

type assetSplitFile struct {
	Driver *string             `yaml:"driver"`
	Curve  *string             `yaml:"curve"`
	Shares map[string]*float64 `yaml:"shares" blank:"no share for that method; none given at all: the split is by opening statutory reserve" blankclass:"split"`
}

type chapterFile struct {
	Subgroups       []blockGroupFile `yaml:"subgroups"`
	ExclusionGroups []blockGroupFile `yaml:"exclusion_groups"`
	Elections       *testsFile       `yaml:"elections"`
	// US4: the chapter's inputs.
	PrudentEstimate *prudentEstimateFile `yaml:"prudent_estimate"`
	AssetRules      *string              `yaml:"asset_rules"`
	NPRRates        *nprRateFile         `yaml:"npr_rates"`
	Amounts         []amountFile         `yaml:"amounts"`
	IndexFunds      map[string]*string   `yaml:"index_funds" blank:"Products crediting on this index are not valued under VM-20" blankclass:"feature"`
}

// prudentEstimateFile is the prudent estimate's sensitivity (US4; UP2b):
// a sensitivities file holding one sensitivity, by its path (the old
// form), or one of the model's sensitivities by its name and the
// sensitivities file it is in ({sensitivity: <name>, file: <path>}, the
// form the valuation's page writes). A name with no file is none.
type prudentEstimateFile struct {
	path              string
	Sensitivity, File *string
}

func (f *prudentEstimateFile) UnmarshalYAML(unmarshal func(any) error) error {
	var path string
	if err := unmarshal(&path); err == nil {
		*f = prudentEstimateFile{path: path}
		return nil
	}
	var named struct {
		Sensitivity *string `yaml:"sensitivity"`
		File        *string `yaml:"file"`
	}
	if err := unmarshal(&named); err != nil {
		return fmt.Errorf("prudent_estimate: a sensitivities file, or {sensitivity: <name>, file: <sensitivities file>}: %w", err)
	}
	*f = prudentEstimateFile{Sensitivity: named.Sensitivity, File: named.File}
	return nil
}

// choice is the file and the sensitivity's name it gives ("" for the
// old form's file holding one), "" and "" for none.
func (f *prudentEstimateFile) choice() (file, name string) {
	trim := func(p *string) string {
		if p == nil {
			return ""
		}
		return strings.TrimSpace(*p)
	}
	if f.Sensitivity == nil && f.File == nil {
		return strings.TrimSpace(f.path), ""
	}
	file, name = trim(f.File), trim(f.Sensitivity)
	if file == "" {
		return "", "" // a name with no file: nothing to read it from
	}
	return file, name
}

type nprRateFile struct {
	Series *string      `yaml:"series"`
	Seed   *nprSeedFile `yaml:"seed"`
}

type nprSeedFile struct {
	Year    *int     `yaml:"year" blank:"0" blankclass:"feature"`
	LE10    *float64 `yaml:"le10" blank:"0" blankclass:"additive"`
	T10to20 *float64 `yaml:"10to20" blank:"0" blankclass:"additive"`
	GT20    *float64 `yaml:"gt20" blank:"0" blankclass:"additive"`
}

type amountFile struct {
	Group      string   `yaml:"group"`
	Additional *float64 `yaml:"additional_amount" blank:"0" blankclass:"additive"`
	PIMR       *float64 `yaml:"pimr" blank:"0" blankclass:"additive"`
}

type blockGroupFile struct {
	Name   string   `yaml:"name"`
	Blocks []string `yaml:"blocks"`
}

type testsFile struct {
	RunSet *bool `yaml:"run_set"`
	RunDet *bool `yaml:"run_det"`
	// The certification methods and the non-material secondary guarantee
	// groups (US3b), by exclusion test group name; blank none.
	SetCertified  []string `yaml:"set_certified"`
	DetCertified  []string `yaml:"det_certified"`
	NonMaterialSG []string `yaml:"non_material_sg"`
	// VM-20 7.E.1.g's demonstration (US4); blank no.
	AltStrategyDemonstrated *bool `yaml:"alt_strategy_demonstrated"`
}

// Repair is something in a valuation file that stops its run and that its
// page puts right: what the page shows in its place, and Save writes.
type Repair struct {
	Key   string // the list, a key of the file: us_stat.vm20.exclusion_groups
	Index int    // the item's place in it
	Name  string // its name in the file, less the spaces around it
	Said  string // why the valuation does not run, in words
	// Shown is, for a group whose name an earlier group of its list has, or
	// whose result files would be written over that one's (yamlx.FileNames:
	// b/1 and b__1), a name of its own: "b1_2". The engine keeps groups by
	// name, so two of one name (Merged) would be tested or pooled as one.
	Shown  string
	Merged bool
	// Blocks are, for a set listing a block twice, its blocks once each.
	Blocks []string
	// Dropped is, for a group's amounts given twice, the later entry, left
	// out: the first is the group's.
	Dropped *GivenAmounts
}

// GivenAmounts are the amounts an entry of Amounts by group gives, nil for
// one it does not.
type GivenAmounts struct{ Additional, PIMR *float64 }

// groupLists are the valuation file's lists of named groups, by key, as the
// pages name them.
var groupLists = []struct{ key, called string }{
	{"us_stat.vm20.subgroups", "Stochastic reserve aggregation"},
	{"us_stat.vm20.exclusion_groups", "Exclusion test groups"},
}

// notInAName is what the app's rule for a name (letters, digits, _ and -)
// leaves out.
var notInAName = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// sharedGroupNames are the list's groups whose name an earlier one has. A
// blank name is not a name: it is not counted.
func sharedGroupNames(key, called string, groups []blockGroupFile) []Repair {
	files, seen := yamlx.FileNames{}, map[string]bool{}
	var out []Repair
	for i, g := range groups {
		name := strings.TrimSpace(g.Name)
		if name == "" {
			continue
		}
		if err := files.Take("group", name, "result files"); err != nil {
			out = append(out, Repair{Key: key, Index: i, Name: name, Merged: seen[name], Said: fmt.Sprintf("%s: %v. Give each group its own name.", called, err)})
		}
		seen[name] = true
	}
	for i := range out {
		for n := 2; out[i].Shown == ""; n++ {
			if shown := fmt.Sprintf("%s_%d", notInAName.ReplaceAllString(out[i].Name, "-"), n); files.Take("group", shown, "") == nil {
				out[i].Shown = shown
			}
		}
	}
	return out
}

// subgroupBlocksTwice are the subgroups listing a block twice: its reserve
// would be solved twice in the one pool. (An exclusion test group listing
// one twice tests it once, as if listed once: not refused.)
func subgroupBlocksTwice(groups []blockGroupFile) []Repair {
	var out []Repair
	for i, g := range groups {
		name := strings.TrimSpace(g.Name)
		var once, twice []string
		for _, b := range g.Blocks {
			switch {
			case !slices.Contains(once, b):
				once = append(once, b)
			case !slices.Contains(twice, b):
				twice = append(twice, b)
			}
		}
		for _, b := range twice {
			out = append(out, Repair{Key: "us_stat.vm20.subgroups", Index: i, Name: name, Blocks: once,
				Said: fmt.Sprintf("Stochastic reserve aggregation: group %q lists block %s twice. List each block once.", name, b)})
		}
	}
	return out
}

// reading is what a load does with something a page puts right (Repair):
// nothing given, the file is refused; repairs, it is loaded as the page shows
// it and added to them (ReadSetup); asRun, it is loaded as it stands
// (LoadSetupAsRun).
type reading struct {
	repairs *[]Repair
	asRun   bool
}

// loadUSStat checks and loads the us_stat: key.
func loadUSStat(f *usStatFile, how reading) (USStat, error) {
	out := USStat{AssetSplit: AssetSplit{Driver: SplitStatutoryReserve}}
	if f == nil {
		return out, nil
	}
	var errs []error
	if a := f.AssetSplit; a != nil {
		if a.Driver != nil && strings.TrimSpace(*a.Driver) != "" {
			d := strings.TrimSpace(*a.Driver)
			if !slices.Contains(SplitDrivers, d) {
				errs = append(errs, fmt.Errorf("us_stat: asset_split: driver %q is not one of %s", d, strings.Join(SplitDrivers, ", ")))
			}
			out.AssetSplit.Driver = d
		}
		if a.Curve != nil {
			out.AssetSplit.Curve = strings.TrimSpace(*a.Curve)
		}
		for ch, v := range a.Shares {
			if v == nil {
				continue // blank: no share given
			}
			if *v < 0 || math.IsNaN(*v) || math.IsInf(*v, 0) {
				errs = append(errs, fmt.Errorf("us_stat: asset_split: shares: %s: a share is a number 0 or more", ch))
				continue
			}
			if out.AssetSplit.Shares == nil {
				out.AssetSplit.Shares = map[string]float64{}
			}
			out.AssetSplit.Shares[ch] = *v
		}
	}
	if c := f.VM20; c != nil {
		cc := ChapterChoices{}
		for index, fund := range c.IndexFunds {
			if fund == nil || strings.TrimSpace(*fund) == "" {
				continue
			}
			if cc.IndexFunds == nil {
				cc.IndexFunds = map[string]string{}
			}
			cc.IndexFunds[index] = strings.TrimSpace(*fund)
		}
		// repair is whether x is read as its page shows it, not refused.
		repair := func(x Repair) bool {
			switch {
			case how.asRun:
				return false
			case how.repairs == nil:
				errs = append(errs, errors.New(x.Said))
				return false
			}
			*how.repairs = append(*how.repairs, x)
			return true
		}
		for _, x := range subgroupBlocksTwice(c.Subgroups) {
			if repair(x) {
				c.Subgroups[x.Index].Blocks = x.Blocks
			}
		}
		for _, l := range groupLists {
			groups := c.Subgroups
			if l.key == "us_stat.vm20.exclusion_groups" {
				groups = c.ExclusionGroups
			}
			for _, x := range sharedGroupNames(l.key, l.called, groups) {
				if repair(x) {
					groups[x.Index].Name = x.Shown
				}
			}
		}
		for _, g := range c.Subgroups {
			cc.Subgroups = append(cc.Subgroups, BlockGroup{Name: strings.TrimSpace(g.Name), Blocks: slices.Clone(g.Blocks)})
		}
		for _, g := range c.ExclusionGroups {
			cc.ExclusionGroups = append(cc.ExclusionGroups, BlockGroup{Name: strings.TrimSpace(g.Name), Blocks: slices.Clone(g.Blocks)})
		}
		if e := c.Elections; e != nil {
			cc.Tests = map[string]bool{}
			if e.RunSet != nil {
				cc.Tests["run_set"] = *e.RunSet
			}
			if e.RunDet != nil {
				cc.Tests["run_det"] = *e.RunDet
			}
			trim := func(xs []string) []string {
				var out []string
				for _, x := range xs {
					if x = strings.TrimSpace(x); x != "" {
						out = append(out, x)
					}
				}
				return out
			}
			cc.SetCertified, cc.DetCertified, cc.NonMaterialSG = trim(e.SetCertified), trim(e.DetCertified), trim(e.NonMaterialSG)
			cc.AltDemonstrated = e.AltStrategyDemonstrated != nil && *e.AltStrategyDemonstrated
		}
		if c.PrudentEstimate != nil {
			cc.PrudentEstimate, cc.PrudentEstimateName = c.PrudentEstimate.choice()
		}
		if c.AssetRules != nil {
			cc.AssetRules = strings.TrimSpace(*c.AssetRules)
		}
		if r := c.NPRRates; r != nil && r.Series != nil && strings.TrimSpace(*r.Series) != "" {
			nr := &NPRRates{Series: strings.TrimSpace(*r.Series), Seed: map[string]float64{}}
			if sd := r.Seed; sd != nil {
				if sd.Year != nil {
					nr.SeedYear = *sd.Year
				}
				for _, k := range NPRSeedKeys {
					v := map[string]*float64{"le10": sd.LE10, "10to20": sd.T10to20, "gt20": sd.GT20}[k]
					if v == nil {
						continue
					}
					// A band's rate is a decimal from 0 to 0.20, the bound
					// the US statutory basis puts on a valuation rate; a
					// Moody's average below 0 has never occurred (IV1b).
					if err := yamlx.Within("us_stat.vm20.npr_rates.seed."+k, *v, 0, 0.2); err != nil {
						errs = append(errs, err)
						continue
					}
					nr.Seed[k] = *v
				}
			}
			cc.NPRRates = nr
		}
		for i, a := range c.Amounts {
			g := strings.TrimSpace(a.Group)
			if g == "" {
				continue // no group named: nothing to supply it to
			}
			if cc.Amounts == nil {
				cc.Amounts = map[string]GroupAmounts{}
			}
			var ga GroupAmounts
			if a.Additional != nil {
				ga.Additional = *a.Additional
			}
			if a.PIMR != nil {
				ga.PIMR = *a.PIMR
			}
			if _, dup := cc.Amounts[g]; dup {
				repair(Repair{Key: "us_stat.vm20.amounts", Index: i, Name: g, Dropped: &GivenAmounts{a.Additional, a.PIMR},
					Said: fmt.Sprintf("Amounts by group: group %q is given twice. Give each group's amounts once.", g)})
				continue
			}
			cc.Amounts[g] = ga
		}
		out.Chapters = map[string]ChapterChoices{"vm20": cc}
	}
	return out, errors.Join(errs...)
}

// ValuationFileShape is the valuation file as its yaml tags give it, for
// the schema (internal/gui).
func ValuationFileShape() any { return setupFile{} }

// DefaultStore is the run store folder of a model: store/ in the folder
// holding the model's projection file. Every valuation of the model uses it
// (EB2a §4, D2).
func DefaultStore(projectionFile string) string {
	return filepath.Join(filepath.Dir(projectionFile), "store")
}

// StoreFolder is the model's run store (DefaultStore): a valuation names
// none of its own.
func (s Setup) StoreFolder(projectionFile string) string { return DefaultStore(projectionFile) }

// orNone is a setup path resolved against dir, "none" when absent.
func orNone(dir, p string) string {
	if p == "" || p == "none" {
		return "none"
	}
	return yamlx.Resolve(dir, p)
}

// DefaultCloses is a valuation's closes folder when its file leaves closes
// blank: <name>/closes beside the file.
func DefaultCloses(path, name string) string {
	return filepath.Join(filepath.Dir(path), name, "closes")
}

// LoadSetup reads the valuation file at path, the valuation named name in
// the model's list, strictly: unknown keys are errors (the old setup's
// bases:, scope:, periods: and store: among them). Nothing is required: a
// blank basis is none, blank entities every entity, a blank horizon 50, a
// blank closes folder DefaultCloses.
func LoadSetup(path, name string) (Setup, error) { return loadSetup(path, name, reading{}) }

// ReadSetup is LoadSetup for everything but a run: a file holding something
// its page puts right (Repair) is read as that page shows it, each repair
// returned. What runs, verifies or closes a valuation reads LoadSetup,
// which refuses the file.
func ReadSetup(path, name string) (Setup, []Repair, error) {
	s, err := LoadSetup(path, name)
	if err == nil {
		return s, nil, nil
	}
	var repairs []Repair
	if read, readErr := loadSetup(path, name, reading{repairs: &repairs}); readErr == nil && len(repairs) > 0 {
		return read, repairs, nil
	}
	return s, nil, err
}

// LoadSetupAsRun is LoadSetup for a past close's own copy of the file, which
// no page can put right once the close is signed (its read-back, the next
// close's analysis of change): two groups of one name are one, the first of
// two amounts is the group's, as the version that ran the close took them.
func LoadSetupAsRun(path, name string) (Setup, error) {
	return loadSetup(path, name, reading{asRun: true})
}

// ReadSetupOrTemplate is ReadSetup, a file not written yet the template
// (LoadSetupOrTemplate).
func ReadSetupOrTemplate(path, name string) (Setup, []Repair, error) {
	if s, repairs, err := ReadSetup(path, name); err == nil {
		return s, repairs, nil
	}
	s, err := LoadSetupOrTemplate(path, name)
	return s, nil, err
}

func loadSetup(path, name string, how reading) (Setup, error) {
	var f setupFile
	_, sources, err := yamlx.LoadExtends(path, SetupPathKeys, &f)
	if err != nil {
		return Setup{}, err
	}
	raw, err := yamlx.ReadYAML(path)
	if err != nil {
		return Setup{}, err
	}
	if v, err := yamlx.Version(raw); err != nil {
		return Setup{}, fmt.Errorf("%s: %w", path, err)
	} else if v > FormatVersion {
		return Setup{}, fmt.Errorf("%s: %s %d is newer than this version of actuarigo reads for a valuation file (%d): upgrade actuarigo", path, yamlx.FormatVersionKey, v, FormatVersion)
	}
	dir := filepath.Dir(path)
	s := Setup{Name: name, File: path, AsRun: how.asRun, Sources: sources, Settings: map[string]map[string]any{}, HorizonYears: DefaultHorizonYears}
	var errs []error
	if f.Basis != nil && strings.TrimSpace(*f.Basis) != "" {
		b := strings.TrimSpace(*f.Basis)
		if !regimes.Bare(b) {
			b = yamlx.Resolve(dir, b)
		}
		s.Bases = []string{b}
		if s.Regime, err = regimes.Regime(b); err != nil {
			errs = append(errs, fmt.Errorf("basis: %w", err))
		}
	}
	if f.Entities != nil {
		seen := map[string]bool{}
		list := []string{}
		for _, e := range *f.Entities {
			if e == "" || seen[e] {
				errs = append(errs, errors.New("entities: entity names must be nonempty and unique"))
			}
			seen[e] = true
			list = append(list, e)
		}
		// The key blank or left out is every entity; an empty list
		// (entities: []) is none, as a scope listing none always was.
		if s.Regime != "" {
			s.Scope = map[string]BasisScope{s.Regime: {Entities: list}}
		}
	}
	if f.Horizon != nil {
		if err := yamlx.PositiveInt("horizon_years", *f.Horizon); err != nil {
			errs = append(errs, err)
		} else if *f.Horizon > yamlx.MaxHorizonYears {
			errs = append(errs, yamlx.OverLimit("horizon_years", *f.Horizon, yamlx.MaxHorizonYears, fmt.Sprintf("a projection runs at most %d years", yamlx.MaxHorizonYears)))
		} else {
			s.HorizonYears, s.HorizonGiven = *f.Horizon, true
		}
	}
	if f.Closes == nil || strings.TrimSpace(*f.Closes) == "" {
		s.Periods = DefaultCloses(path, name)
	} else {
		s.Periods = yamlx.Resolve(dir, strings.TrimSpace(*f.Closes))
	}
	// With no basis the settings stay in the file and nothing reads them.
	if len(f.Settings) > 0 && s.Regime != "" {
		s.Settings[s.Regime] = f.Settings
	}
	dates := make([]string, 0, len(f.AtClose))
	for d := range f.AtClose {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	for _, d := range dates {
		if _, err := time.Parse(time.DateOnly, d); err != nil {
			errs = append(errs, fmt.Errorf("at_close: %q: a close's date as YYYY-MM-DD", d))
			continue
		}
		if s.AtClose == nil {
			s.AtClose = map[string]map[string]any{}
		}
		entry := map[string]any{}
		for k, v := range f.AtClose[d] {
			entry[k] = v
		}
		if raw, ok := entry[adequacy.Key]; ok {
			delete(entry, adequacy.Key)
			paths, err := adequacy.Dated(dir, raw)
			if err != nil {
				errs = append(errs, fmt.Errorf("at_close: %s: asset_adequacy: %w", d, err))
			}
			if s.Regime == "us_stat" && len(paths) > 0 {
				if s.AdequacyFiles == nil {
					s.AdequacyFiles = map[string]map[string]adequacy.Files{}
				}
				s.AdequacyFiles[d] = paths
			}
		}
		if v, ok := entry[CloseBlockKey]; ok {
			if err := s.loadCloseRules(dir, d, v); err != nil {
				errs = append(errs, err)
			}
		}
		// The curves file and the actuals file (IF1c) are paths; the actuals
		// file is read by the close of this date only, never carried.
		for _, k := range []struct{ key, what string }{{MarketKey, "the curves file's path"}, {ActualsKey, "the actuals file's path"}, {IndexScenariosKey, "the index scenario set's path"}} {
			m, ok := entry[k.key]
			if !ok {
				continue
			}
			p, isText := m.(string)
			switch {
			case k.key == IndexScenariosKey && isText && strings.TrimSpace(p) == "":
				entry[k.key] = "" // blank on this close: a flat index, not an earlier close's set
			case m == nil || (isText && strings.TrimSpace(p) == ""):
				delete(entry, k.key)
			case !isText:
				errs = append(errs, fmt.Errorf("at_close: %s: %s: %s", d, k.key, k.what))
			default:
				entry[k.key] = yamlx.Resolve(dir, strings.TrimSpace(p))
			}
		}
		s.AtClose[d] = entry
	}
	if f.Reserves != nil {
		errs = append(errs, yamlx.ErrReservesMoved)
	}
	s.Nonforfeiture, s.Financials = orNone(dir, f.Nonforfeiture), orNone(dir, f.Financials)
	closeRules, closeOptionMarkets := s.USStat.CloseRules, s.USStat.CloseOptionMarkets // read with at_close: above
	if s.USStat, err = loadUSStat(f.USStat, how); err != nil {
		errs = append(errs, err)
	}
	if f.USStat != nil {
		for _, id := range slices.Sorted(maps.Keys(f.USStat.AssetAdequacy)) {
			e := f.USStat.AssetAdequacy[id]
			if s.Regime != "us_stat" {
				if e.Enabled {
					errs = append(errs, fmt.Errorf("asset_adequacy: entity %q requires the us_stat basis", id))
				}
				continue
			}
			if strings.TrimSpace(id) == "" {
				errs = append(errs, errors.New("asset_adequacy: blank entity"))
			}
			if err := e.Validate(); err != nil {
				errs = append(errs, fmt.Errorf("asset_adequacy: %s: %w", id, err))
			}
			if !e.Enabled {
				continue
			}
			if held := s.Scope[s.Regime].Entities; held != nil && !slices.Contains(held, id) {
				errs = append(errs, fmt.Errorf("asset_adequacy: entity %q is not held", id))
			}
			if s.USStat.AssetAdequacy == nil {
				s.USStat.AssetAdequacy = map[string]adequacy.Election{}
			}
			s.USStat.AssetAdequacy[id] = e
		}
	}
	s.USStat.CloseRules = closeRules
	s.USStat.CloseOptionMarkets = closeOptionMarkets
	if s.IFRS17, err = loadIFRS17(f.IFRS17); err != nil {
		errs = append(errs, err)
	}
	if f.HistoryFrom != nil && *f.HistoryFrom != "" {
		if _, err := time.Parse(time.DateOnly, *f.HistoryFrom); err != nil {
			errs = append(errs, fmt.Errorf("history_from: %q: a date as YYYY-MM-DD", *f.HistoryFrom))
		} else if s.Regime != "" {
			s.HistoryFrom = map[string]string{s.Regime: *f.HistoryFrom}
		}
	}
	if f.FirstDate != nil && *f.FirstDate != "" {
		if _, err := yamlx.ParseDate(*f.FirstDate); err != nil {
			errs = append(errs, fmt.Errorf("first_valuation_date: %q: a date as YYYY-MM-DD", *f.FirstDate))
		} else {
			s.FirstDate = *f.FirstDate
		}
	}
	if err := errors.Join(errs...); err != nil {
		return Setup{}, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// CloseValue is one per-close value as a close reads it (P3): the value
// and the date of the at_close entry it was read from.
type CloseValue struct {
	Value any
	From  string
}

// CloseValues are the per-close values a close on date reads (EB2a §3.2):
// for each name, the entry on date, else the latest earlier entry giving
// it; an entry dated after the close is not read. A name no entry on or
// before date gives is absent. The actuals file (ActualsKey) is never
// carried: it is read from the entry on date only (IF1c).
func (s Setup) CloseValues(date string) map[string]CloseValue {
	dates := make([]string, 0, len(s.AtClose))
	for d := range s.AtClose {
		if d <= date {
			dates = append(dates, d)
		}
	}
	sort.Strings(dates)
	out := map[string]CloseValue{}
	for _, d := range dates {
		for k, v := range s.AtClose[d] {
			if k == ActualsKey && d != date {
				continue
			}
			out[k] = CloseValue{Value: v, From: d}
		}
	}
	return out
}

// Actuals is the actuals file the close on date reads: its own entry's,
// never an earlier one's (IF1c); "" for none.
func (s Setup) Actuals(date string) string {
	p, _ := s.AtClose[date][ActualsKey].(string)
	return p
}

// Market is the curves file a close on date reads ("" for none) and the
// date of the entry it comes from.
func (s Setup) Market(date string) (path, from string) {
	v, ok := s.CloseValues(date)[MarketKey]
	if !ok {
		return "", ""
	}
	p, _ := v.Value.(string)
	return p, v.From
}

// IndexScenarios is the index scenario set a close on date reads ("" for
// none: a flat index) and the date of the entry it comes from.
func (s Setup) IndexScenarios(date string) (path, from string) {
	v, ok := s.CloseValues(date)[IndexScenariosKey]
	if !ok {
		return "", ""
	}
	p, _ := v.Value.(string)
	return p, v.From
}

// SetupTemplateBytes is a first valuation file: no basis, no prescribed
// assumptions.
func SetupTemplateBytes() []byte { return []byte("format_version: 1\n") }

// LoadSetupOrTemplate serves the opt-in first-save GUI flow. An existing file
// with an invalid/missing extends source remains an error; only the target
// file itself being absent produces an unwritten empty template.
func LoadSetupOrTemplate(path, name string) (Setup, error) {
	s, err := LoadSetup(path, name)
	if err == nil {
		return s, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return s, err
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		return s, err
	}
	return Setup{Name: name, File: path, Periods: DefaultCloses(path, name), HorizonYears: DefaultHorizonYears, Settings: map[string]map[string]any{}, Nonforfeiture: "none", Financials: "none"}, nil
}

// SetCloseMarket writes the curves file into the at_close entry of date in
// the valuation file at path (EB2a §3.7), relative to the file as its own
// paths are: comments and the rest of the file are kept; the entry and
// at_close: are made when missing.
func SetCloseMarket(path, date, file string) error { return SetCloseFile(path, date, MarketKey, file) }

// ClearCloseMarket takes the curves file out of the at_close entry of date
// in the valuation file at path, when the file itself writes one there: the
// close then reads an earlier entry's, or none.
func ClearCloseMarket(path, date string) error { return ClearCloseFile(path, date, MarketKey) }

// SetCloseFile writes a file's path as the value key of the at_close entry
// of date in the valuation file at path, relative to the file as its own
// paths are: comments and the rest of the file are kept; the entry and
// at_close: are made when missing.
func SetCloseFile(path, date, key, file string) error {
	raw, err := yamlx.ReadYAML(path)
	if err != nil {
		return err
	}
	rel := yamlx.RelTo(filepath.Dir(path), file)
	if !plainPath.MatchString(rel) {
		rel = strconv.Quote(rel)
	}
	key = "at_close." + date + "." + key
	if raw, err = yamlx.ExpandFlowParents(raw, []string{key}); err != nil {
		return err
	}
	patch, err := yamlx.NewPatch(raw)
	if err != nil {
		return err
	}
	if err := patch.Set(key, func(string) string { return " " + rel }, nil); err != nil {
		return err
	}
	out := patch.Bytes()
	if len(out) == 0 || out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	return yamlx.WriteFileAtomic(path, out, 0o644)
}

// ClearCloseFile takes the value key out of the at_close entry of date in
// the valuation file at path, when the file itself writes one there.
func ClearCloseFile(path, date, key string) error {
	raw, err := yamlx.ReadYAML(path)
	if err != nil {
		return err
	}
	key = "at_close." + date + "." + key
	if raw, err = yamlx.ExpandFlowParents(raw, []string{key}); err != nil {
		return err
	}
	patch, err := yamlx.NewPatch(raw)
	if err != nil {
		return err
	}
	if !patch.Has(key) {
		return nil
	}
	if err := patch.Delete(key); err != nil {
		return err
	}
	out := patch.Bytes()
	if len(out) == 0 || out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	return yamlx.WriteFileAtomic(path, out, 0o644)
}

// plainPath is a path YAML reads as written, with no quotes.
var plainPath = regexp.MustCompile(`^[A-Za-z0-9_./][A-Za-z0-9_./-]*$`)
