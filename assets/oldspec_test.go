package assets

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// oldPortfolio is a portfolio as the tests wrote it before asset classes
// (AC1): its holdings and companion files in one list, its cash flow files,
// and one assumptions file holding every key.
type oldPortfolio struct {
	Name        string
	Tags        []string
	Holdings    []FileRef
	Cashflows   []FileRef
	Assumptions string
	Layers      []yamlx.Layer
}

// splitFiles are the assumptions files oldSpec has split: each file's
// class file (its per-holding keys), the file itself rewritten with its
// portfolio-wide keys. A file written again with per-holding keys is split
// again.
var splitFiles = struct {
	sync.Mutex
	class map[string]string
}{class: map[string]string{}}

// splitAssumptions splits an old portfolio assumptions file (and the
// chain it extends) in place: the file keeps its portfolio-wide keys, and
// its per-holding keys go to <name>.class.yaml beside it, which extends its
// base's class file. It returns the class file.
func splitAssumptions(path string) string {
	splitFiles.Lock()
	defer splitFiles.Unlock()
	return splitLocked(path)
}

func splitLocked(path string) string {
	doc, _, err := yamlx.ParseFile(path)
	if err != nil {
		panic(err)
	}
	abs, _ := filepath.Abs(path)
	probe := clone(doc)
	splitKeys(probe, true)
	if c, ok := splitFiles.class[abs]; ok && len(slices.DeleteFunc(probe.Keys, func(k string) bool { return k == yamlx.FormatVersionKey || k == yamlx.ExtendsKey })) == 0 {
		return c // split already
	}
	cls := strings.TrimSuffix(path, filepath.Ext(path)) + ".class.yaml"
	port, class := clone(doc), clone(doc)
	splitKeys(port, false)
	splitKeys(class, true)
	if base, _ := yamlx.Extends(doc); base != "" {
		bc := splitLocked(yamlx.Rel(path, base))
		rel, _ := filepath.Rel(filepath.Dir(cls), bc)
		class.Delete(yamlx.ExtendsKey)
		class.Keys = append([]string{yamlx.ExtendsKey}, class.Keys...)
		class.Values = append([]*yamlx.Node{{Kind: yamlx.ScalarNode, Str: rel, IsStr: true}}, class.Values...)
		class.KeyPos = append([]yamlx.Pos{{}}, class.KeyPos...)
	}
	write := func(p string, n *yamlx.Node) {
		text, _ := n.Canonical()
		if err := os.WriteFile(p, text, 0o644); err != nil {
			panic(err)
		}
	}
	write(path, port)
	write(cls, class)
	splitFiles.class[abs] = cls
	return cls
}

// clone copies a tree.
func clone(n *yamlx.Node) *yamlx.Node {
	if n == nil {
		return nil
	}
	c := *n
	c.Keys, c.KeyPos = slices.Clone(n.Keys), slices.Clone(n.KeyPos)
	c.Values, c.Items = nil, nil
	for _, v := range n.Values {
		c.Values = append(c.Values, clone(v))
	}
	for _, v := range n.Items {
		c.Items = append(c.Items, clone(v))
	}
	return &c
}

// oldSpec is o as a portfolio of classes: each holdings file a class (its
// type read from its format), each companion file with the class before it
// whose type takes it, the cash flow files with the first external class
// (or the first class when there is none), every class on one class file
// split from o's assumptions file.
func oldSpec(o oldPortfolio) PortfolioSpec {
	p := PortfolioSpec{Name: o.Name, Tags: o.Tags, Assumptions: o.Assumptions, Layers: o.Layers}
	cls := ""
	if o.Assumptions != "" {
		if _, err := os.Stat(o.Assumptions); err == nil {
			cls = splitAssumptions(o.Assumptions)
		}
	}
	for _, f := range o.Holdings {
		typ, rec := "", ""
		if f.Layout == BuiltinLegacyHoldings {
			typ = ClassBonds
		} else if l, err := LoadLayout(f.Layout); err == nil {
			typ, rec = ClassTypeOf(l), l.Catalog().RecordName()
		}
		if typ == "" && rec != "" {
			attached := false
			for i := len(p.Classes) - 1; i >= 0 && !attached; i-- {
				k := &p.Classes[i]
				t := k.Type
				if t == "" {
					if l, err := LoadLayout(k.Holdings.Layout); err == nil {
						t = ClassTypeOf(l)
					}
				}
				if slices.Contains(ClassCompanions(t), rec) {
					k.Companions = append(k.Companions, f)
					attached = true
				}
			}
			if attached {
				continue
			}
		}
		p.Classes = append(p.Classes, ClassSpec{Holdings: f, Assumptions: cls})
	}
	if len(o.Cashflows) > 0 && len(p.Classes) > 0 {
		k := 0
		for i, c := range p.Classes {
			if c.Holdings.Layout == BuiltinLegacyHoldings {
				k = i
				break
			}
			if l, err := LoadLayout(c.Holdings.Layout); err == nil && ClassTypeOf(l) == ClassExternal {
				k = i
				break
			}
		}
		p.Classes[k].Cashflows = o.Cashflows
	}
	return p
}

// oldAssumptions are an old portfolio assumptions file loaded as the
// portfolio's file and its class file.
type oldAssumptions struct {
	*PortfolioAssumptions
	Class *ClassAssumptions
}

// loadOldAssumptions splits an old portfolio assumptions file
// (splitAssumptions) and loads both parts, the class's rules checked in the
// portfolio's scheme.
func loadOldAssumptions(path string, layers []yamlx.Layer) (*oldAssumptions, error) {
	cls := splitAssumptions(path)
	a, err := LoadPortfolioAssumptions(path, layers)
	if err != nil {
		return nil, err
	}
	c, err := LoadClassAssumptions(cls, layers)
	if err == nil {
		err = c.checkRules(a.RatingScheme)
	}
	if err != nil {
		return nil, err
	}
	return &oldAssumptions{a, c}, nil
}

// fixtureModels are the converted asset fixtures (testdata/asset_models):
// the asset side of a model, which actuarigo upgrade wrote from the old
// single asset files (TD1c), for a projection to extend.
const fixtureModels = "../testdata/asset_models"

// fixturePool loads portfolio of a converted asset fixture (model: trading
// or scaled) under its strategy, on the model's interest rate scenarios
// (modelPool), with layers (YAML texts, as a sensitivity's override)
// merged over its assumptions in order.
func fixturePool(model, portfolio, strategy string, layers ...string) (*Config, error) {
	p, err := filepath.Abs(filepath.Join(fixtureModels, model+".yaml"))
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "assets-fixture-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	proj := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 1\ntime_step: monthly\nextends: "+p+"\nlines_of_business: []\n"), 0o644); err != nil {
		return nil, err
	}
	var ls []yamlx.Layer
	for i, l := range layers {
		p := filepath.Join(dir, fmt.Sprintf("layer_%d.yaml", i))
		if err := os.WriteFile(p, []byte(l), 0o644); err != nil {
			return nil, err
		}
		ls = append(ls, yamlx.Layer{Path: p})
	}
	return modelPool(proj, []string{portfolio}, strategy, LoadOptions{}, ls...)
}

// modelPool is the pool a run of the model proj selects: the portfolios
// named (in the model's asset_portfolios) under the strategy named (in its
// asset_strategies; "" for none), loaded with LoadPool, on the model's
// interest rate scenarios unless opts gives some, with layers merged over
// each portfolio's assumptions.
func modelPool(proj string, portfolios []string, strategy string, opts LoadOptions, layers ...yamlx.Layer) (*Config, error) {
	set, err := projection.LoadSettings(proj)
	if err != nil {
		return nil, err
	}
	spec := PoolSpec{Source: proj, ValuationDate: set.ValuationDate}
	for _, p := range set.Portfolios {
		if !slices.Contains(portfolios, p.Name) {
			continue
		}
		ps := PortfolioSpec{Name: p.Name, Tags: p.Tags, Assumptions: p.Assumptions, Layers: layers}
		for _, c := range p.Classes {
			k := ClassSpec{Name: c.Name, Type: c.Type, Holdings: FileRef{File: c.File, Layout: c.Layout}, Assumptions: c.Assumptions}
			for _, f := range c.Companions {
				k.Companions = append(k.Companions, FileRef{File: f.File, Layout: f.Layout})
			}
			for _, f := range c.Cashflows {
				k.Cashflows = append(k.Cashflows, FileRef{File: f.File, Layout: f.Layout})
			}
			ps.Classes = append(ps.Classes, k)
		}
		spec.Portfolios = append(spec.Portfolios, ps)
	}
	if len(spec.Portfolios) != len(portfolios) {
		return nil, fmt.Errorf("%s lists %d of the portfolios %v", proj, len(spec.Portfolios), portfolios)
	}
	for _, s := range set.Strategies {
		if s.Name == strategy {
			spec.Strategy = &StrategyRef{Name: s.Name, File: s.File}
		}
	}
	if strategy != "" && spec.Strategy == nil {
		return nil, fmt.Errorf("%s has no strategy %s", proj, strategy)
	}
	if opts.InterestRates == nil {
		opts.InterestRates = set.InterestRates
	}
	return LoadPool(spec, opts)
}

// legacyScenarios are the interest_scenarios and scenario keys legacyPool
// took out of each old asset file a test wrote, by its path and the text
// it left.
var legacyScenarios = struct {
	sync.Mutex
	by map[string]legacyKeys
}{by: map[string]legacyKeys{}}

type legacyKeys struct {
	text, interest string
	scenario       int
	costs          string // the defaults block of a default cost method, for the overlay; "" for none
}

// legacyPool loads an old single asset file a test wrote (its text in the
// shape it had before asset portfolios): converted at test time by
// actuarigo upgrade's cross-file step (upgrade.SplitAssets) into a model
// beside it, whose one portfolio and strategy modelPool loads. Its own
// interest_scenarios and scenario keys, which the upgrade leaves to the
// projection, are taken out of the file and read as the old file read them
// (the scenario file in opts unless opts gives one; the scenario through
// ForScenario); its opening_assets.scale_to, which the upgrade moves to the
// financials, is set on the result.
func legacyPool(path string, opts LoadOptions) (*Config, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	doc, err := yamlx.ParseText(raw, abs)
	if err != nil {
		return nil, err
	}
	legacyScenarios.Lock()
	keys, seen := legacyScenarios.by[abs]
	if !seen || keys.text != string(raw) {
		keys = legacyKeys{scenario: 1}
		var kept []string
		for _, l := range strings.Split(string(raw), "\n") {
			switch k, v, _ := strings.Cut(l, ":"); k {
			case "interest_scenarios":
				if v = strings.TrimSpace(v); v != "" && v != "none" {
					keys.interest = yamlx.Rel(abs, v)
				}
				continue
			case "scenario":
				fmt.Sscan(strings.TrimSpace(v), &keys.scenario)
				continue
			}
			kept = append(kept, l)
		}
		keys.text = strings.Join(kept, "\n")
		// Default costs (nominal_by_year, vm20) reach a pool through an
		// asset overlay only: the file keeps a par write-off at 0, and its
		// defaults are the overlay's.
		if m := doc.At("defaults.method"); m != nil && m.IsStr && costMethod(strings.TrimSpace(m.Str)) {
			keys.costs = doc.Get("defaults").Flow()
			pt, err := yamlx.NewPatch([]byte(keys.text))
			if err == nil {
				err = pt.Set("defaults", func(string) string { return " {method: par_decrement, rate: 0}" }, nil)
			}
			if err != nil {
				legacyScenarios.Unlock()
				return nil, err
			}
			keys.text = string(pt.Bytes())
		}
		if err := os.WriteFile(abs, []byte(keys.text), 0o644); err != nil {
			legacyScenarios.Unlock()
			return nil, err
		}
		legacyScenarios.by[abs] = keys
	}
	legacyScenarios.Unlock()
	val := "2026-01-31"
	if n := doc.Get("valuation_date"); n != nil && n.Kind == yamlx.ScalarNode {
		val = strings.TrimSpace(n.Str)
	}
	dir, err := os.MkdirTemp(filepath.Dir(abs), "upgraded-")
	if err != nil {
		return nil, err
	}
	proj, fin := filepath.Join(dir, "projection.yaml"), filepath.Join(dir, "financials.yaml")
	if err := os.WriteFile(proj, []byte("valuation_date: "+val+"\nhorizon_years: 1\ntime_step: monthly\nlines_of_business: []\n"), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(fin, []byte("investment_income: asset_portfolio\nassets: "+abs+"\ninitial_surplus: 0\n"), 0o644); err != nil {
		return nil, err
	}
	changes, err := upgrade.SplitAssets(upgrade.ModelAssets{Model: proj, Financials: []string{fin}})
	if err != nil {
		return nil, err
	}
	for _, c := range changes {
		if err := c.WriteNew(); err != nil {
			return nil, err
		}
	}
	if opts.InterestRates == nil && keys.interest != "" {
		r, err := scenarios.LoadInterestRates(keys.interest)
		if err != nil {
			return nil, fmt.Errorf("interest_scenarios: %w", err)
		}
		opts.InterestRates = &r
	}
	inforce := ""
	if n := doc.Get("inforce"); n != nil {
		inforce = strings.TrimSpace(n.Str)
	}
	c, err := modelPool(proj, []string{upgrade.LegacyName(inforce)}, upgrade.LegacyName(abs), opts)
	if err != nil {
		return nil, err
	}
	if keys.costs != "" {
		// Paths in the block are relative to the old file; the overlay sits beside it.
		ov := dir + ".asset.yaml"
		if err := os.WriteFile(ov, []byte("format_version: 1\nasset_overlay: costs\nreplace:\n  defaults: "+keys.costs+"\n"), 0o644); err != nil {
			return nil, err
		}
		o, err := LoadOverlay(ov)
		if err != nil {
			return nil, err
		}
		if c, err = o.Apply(c); err != nil {
			return nil, err
		}
	}
	if s := doc.At("opening_assets.scale_to"); s != nil && s.IsStr {
		c.ScaleTo = strings.TrimSpace(s.Str)
	}
	return c.ForScenario(keys.scenario)
}
