package runner

// Asset sensitivities: a sensitivity may change the pool the statements
// project (portfolios.go), and the runner reprojects it, as a financials
// override does:
//
//	sensitivities:
//	  - name: defaults_up_50pct
//	    portfolios:
//	      treaty_a_fw: sens/treaty_a_fw_defaults_up.yaml   # extends the portfolio's assumptions
//	  - name: all_defaults_up
//	    all_portfolios: sens/defaults_up.yaml              # merged over every selected portfolio's
//	  - name: barbell
//	    strategy: barbell                                  # a strategy in the model, or a file
//
// A portfolio's override extends its assumptions file (directly or through
// other files), so an operator ({times: 1.5} on defaults.rate) scales the
// portfolio's own value. all_portfolios names one file of portfolio
// assumption keys merged over every selected portfolio's assumptions, under
// a portfolio's own override; it names no base. strategy: none runs the
// pool with no strategy.

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// errNotExtending is overrideLayers' error for an override that does not
// extend the portfolio's assumptions.
var errNotExtending = errors.New("the override does not extend the portfolio's assumptions")

// PortfolioOverrideLayers are the layers a sensitivity's portfolio
// override over (a file extending the portfolio's assumptions file
// assumptions, directly or through others) merges over a portfolio's
// files: its chain down to that file, each file merged over the one it
// extends. Each layer's portfolio-wide keys merge over the portfolio's
// file and its per-holding keys over every class's (assets.LoadPool).
func PortfolioOverrideLayers(over, assumptions string) ([]yamlx.Layer, error) {
	layers, _, err := overrideLayers(over, assumptions)
	return layers, err
}

// overrideLayers are PortfolioOverrideLayers and the override's files down
// to (not including) the portfolio's, the override first.
func overrideLayers(over, assumptions string) ([]yamlx.Layer, []string, error) {
	_, sources, _, err := yamlx.LoadMergedWith(over, yamlx.Options{Operators: true})
	if err != nil {
		return nil, nil, err
	}
	k := slices.IndexFunc(sources, func(f string) bool { return inChain([]string{f}, assumptions) })
	if k < 1 {
		return nil, nil, errNotExtending
	}
	var layers []yamlx.Layer
	for j := k - 1; j >= 0; j-- {
		layers = append(layers, yamlx.Layer{Path: sources[j], Edit: func(doc *yamlx.Node) error {
			doc.Delete(yamlx.ExtendsKey)
			return nil
		}})
	}
	return layers, sources[:k], nil
}

// changesAssets reports whether the sensitivity changes the asset pool.
func (s *Sensitivity) changesAssets() bool {
	return len(s.PortfolioOrder) > 0 || s.AllPortfolios != "" || s.Strategy != ""
}

// assetPool is the run's pool with the sensitivity's changes, and the run
// log's notes on them.
func (sr *sensitivityRun) assetPool(o Options, sh shared) (*assets.PoolSpec, []string, error) {
	if sh.pool == nil {
		return nil, nil, errors.New("portfolios, all_portfolios and strategy change the asset pool, and this projection selects no asset portfolio")
	}
	spec := *sh.pool
	spec.Portfolios = slices.Clone(sh.pool.Portfolios)
	var notes []string
	var errs []error
	for _, name := range sr.PortfolioOrder {
		if !slices.ContainsFunc(spec.Portfolios, func(p assets.PortfolioSpec) bool { return p.Name == name }) {
			errs = append(errs, fmt.Errorf("portfolio %s is not in this projection's pool", name))
		}
	}
	if sr.AllPortfolios != "" {
		doc, _, err := yamlx.ReadLayer(sr.AllPortfolios, yamlx.Options{Operators: true})
		if err != nil {
			errs = append(errs, err)
		} else if err := CheckAllPortfoliosFile(sr.AllPortfolios, doc); err != nil {
			errs = append(errs, err)
		} else if err := assets.CheckTaken(sr.AllPortfolios, spec.Portfolios, doc); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, nil, err
	}
	for i := range spec.Portfolios {
		p := &spec.Portfolios[i]
		var layers []yamlx.Layer
		if sr.AllPortfolios != "" {
			layers = append(layers, yamlx.Layer{Path: sr.AllPortfolios})
		}
		var on []string // what merges over the assumptions, the last first
		if over, ok := sr.Portfolios[p.Name]; ok {
			own, sources, err := overrideLayers(over, p.Assumptions)
			if err != nil {
				if errors.Is(err, errNotExtending) {
					err = fmt.Errorf("%s does not extend the portfolio's assumptions %s", yamlx.RelTo(filepath.Dir(o.Sensitivities), over), p.Assumptions)
				}
				return nil, nil, fmt.Errorf("portfolio %s: %w", p.Name, err)
			}
			for _, ly := range own {
				doc, err := layerDoc(ly)
				if err == nil {
					err = assets.CheckTaken(ly.Path, spec.Portfolios[i:i+1], doc)
				}
				if err != nil {
					return nil, nil, fmt.Errorf("portfolio %s: %w", p.Name, err)
				}
			}
			layers = append(layers, own...)
			on = append(on, strings.Join(sources, " extends "))
		}
		if len(layers) == 0 {
			continue
		}
		if sr.AllPortfolios != "" {
			on = append(on, sr.AllPortfolios)
		}
		p.Layers = append(slices.Clone(p.Layers), layers...)
		notes = append(notes, fmt.Sprintf("portfolio %s on %s over %s", p.Name, strings.Join(on, " over "), p.Assumptions))
		classNotes, err := notTakenNotes(p.Name, p.Classes, layers)
		if err != nil {
			return nil, nil, fmt.Errorf("portfolio %s: %w", p.Name, err)
		}
		notes = append(notes, classNotes...)
	}
	if name := sr.Strategy; name != "" {
		set := sh.settings
		switch i := slices.IndexFunc(set.Strategies, func(s projection.AssetStrategy) bool { return s.Name == name }); {
		case strings.EqualFold(name, projection.StrategyNone):
			spec.Strategy = nil
			notes = append(notes, "strategy none: holds every bond to maturity")
		case i >= 0:
			spec.Strategy = &assets.StrategyRef{Name: name, File: set.Strategies[i].File}
			notes = append(notes, fmt.Sprintf("strategy %s (%s)", name, set.Strategies[i].File))
		default:
			spec.Strategy = &assets.StrategyRef{Name: name, File: sr.StrategyFile}
			notes = append(notes, fmt.Sprintf("strategy file %s", sr.StrategyFile))
		}
	}
	return &spec, notes, nil
}

// CheckAllPortfoliosFile refuses what an all-portfolios file (doc, read from
// file) cannot say: a base, and rules left to one (from_base), as an
// all-lines file does (readAllLines).
func CheckAllPortfoliosFile(file string, doc *yamlx.Node) error {
	if v := doc.Get(yamlx.ExtendsKey); v != nil {
		return fmt.Errorf("%s:%d: extends is not allowed in an all-portfolios file: it is merged over every portfolio's assumptions, so names no base", file, v.Line)
	}
	if n, k := yamlx.RuleLink(doc); n != nil {
		return fmt.Errorf("%s:%d: %s: %s is not allowed in an all-portfolios file: it replaces a rule list whole on every portfolio", file, n.Line, k, yamlx.FromBaseKey)
	}
	return nil
}

// layerDoc is a layer's tree as it merges (its Edit applied).
func layerDoc(ly yamlx.Layer) (*yamlx.Node, error) {
	doc, _, err := yamlx.ReadLayer(ly.Path, yamlx.Options{Operators: true})
	if err != nil || ly.Edit == nil {
		return doc, err
	}
	return doc, ly.Edit(doc)
}

// notTakenNotes are the run log's lines for the keys of a portfolio's
// layers a class leaves alone (its type does not take them,
// assets.NotTaken): one per class, as an all-lines key a product does not
// take is said per line.
func notTakenNotes(portfolio string, classes []assets.ClassSpec, layers []yamlx.Layer) ([]string, error) {
	var docs []*yamlx.Node
	for _, ly := range layers {
		doc, err := layerDoc(ly)
		if err != nil {
			return nil, err
		}
		docs = append(docs, doc)
	}
	var notes []string
	for _, k := range classes {
		types := k.LayerTypes()
		var keys []string
		for _, doc := range docs {
			for _, key := range assets.NotTaken(types, doc) {
				if !slices.Contains(keys, key) {
					keys = append(keys, key)
				}
			}
		}
		if len(keys) > 0 {
			notes = append(notes, fmt.Sprintf("portfolio %s class %s: %s not applied (a %s class does not take it)", portfolio, k.Label(), strings.Join(keys, ", "), assets.TypesWord(types)))
		}
	}
	return notes, nil
}
