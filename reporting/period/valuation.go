package period

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/regimes"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// ErrNoReporting is the refusal for a model that lists no valuation.
var ErrNoReporting = errors.New("this model lists no valuation")

// ValuationOf is the model's valuation named name (EB2a §1.3): with one
// valuation in the model name may be "", with several it must be one of
// them, and the error names them all.
func ValuationOf(set projection.Settings, name string) (projection.Valuation, error) {
	if !set.ReportingOn() {
		return projection.Valuation{}, ErrNoReporting
	}
	names := make([]string, len(set.Reporting))
	for i, v := range set.Reporting {
		if v.Name == name {
			return v, nil
		}
		names[i] = v.Name
	}
	if name == "" {
		if len(set.Reporting) == 1 {
			return set.Reporting[0], nil
		}
		return projection.Valuation{}, fmt.Errorf("this model lists %d valuations (%s): name one", len(names), strings.Join(names, ", "))
	}
	return projection.Valuation{}, fmt.Errorf("this model lists no valuation %s (its valuations: %s)", name, strings.Join(names, ", "))
}

// LoadValuation loads the model's valuation named name (ValuationOf): its
// file, read as reporting.LoadSetup reads it, with the entities an earlier
// valuation of the model on the same basis lists (EB2a §5, P4): for each
// basis, in the model's order, an entity belongs to the first valuation
// listing it (a blank list lists every entity), and a later one leaves it
// out (Setup.HeldElsewhere). Nothing is refused.
func LoadValuation(set projection.Settings, name string) (reporting.Setup, error) {
	v, err := ValuationOf(set, name)
	if err != nil {
		return reporting.Setup{}, err
	}
	setup, err := reporting.LoadSetup(v.File, v.Name)
	if err != nil {
		return setup, err
	}
	return compile.WithHeld(set, setup)
}

// ValuationLabel is a valuation's name as a page writes it. A valuation
// named after a built-in basis, on that basis or on one not known yet
// (regime ""), is the basis's label (regimes.Label: "us_stat" is "US
// statutory"). Any other name is its words split at _ and -, each
// capitalised, a word that is the basis's regime in capitals
// ("reinsurer_a_ebs" on EBS: "Reinsurer A EBS").
func ValuationLabel(name, regime string) string {
	if regime == "" || regime == name {
		if l := regimes.Label(name); l != "" {
			return l
		}
	}
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '_' || r == '-' })
	for i, w := range words {
		if strings.EqualFold(w, regime) {
			words[i] = strings.ToUpper(w)
			continue
		}
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// withMarket are the snapshot sources with the close's curves file: the
// valuation's at_close entry for date, else the latest earlier one (EB2a
// §3.2); none when no entry gives one.
func withMarket(files map[string][]string, setup reporting.Setup, date string) map[string][]string {
	out := maps.Clone(files)
	if out == nil {
		out = map[string][]string{}
	}
	delete(out, reporting.MarketKey)
	if p, _ := setup.Market(date); p != "" {
		out[reporting.MarketKey] = []string{p}
	}
	return out
}

// recordMarket writes a curves file given to New or Refresh (files'
// market, one file) into the valuation's at_close entry for date (EB2a
// §3.7), unless the entry already names it; an empty market given where the
// close had one (was, the file it snapshotted before) takes the curves file
// out of the date's entry. The files are returned without market: the
// snapshot reads it from the entry.
func (f *Folder) recordMarket(projectionFile string, files map[string][]string, date string, was ...string) (map[string][]string, error) {
	given, present := files[reporting.MarketKey]
	if !present {
		return files, nil
	}
	out := maps.Clone(files)
	delete(out, reporting.MarketKey)
	if slices.Equal(given, was) || len(given) == 0 && len(was) == 0 {
		return out, nil
	}
	if len(given) > 1 {
		return nil, fmt.Errorf("a close reads one curves file, not %d", len(given))
	}
	set, err := projection.LoadSettings(projectionFile)
	if err != nil {
		return nil, err
	}
	setup, err := LoadValuation(set, f.setup.Name)
	if err != nil {
		return nil, err
	}
	if len(given) == 0 {
		return out, reporting.ClearCloseMarket(setup.File, date)
	}
	file, err := filepath.Abs(given[0])
	if err != nil {
		return nil, err
	}
	if p, ok := setup.AtClose[date][reporting.MarketKey].(string); !ok || p != file {
		if err := reporting.SetCloseMarket(setup.File, date, file); err != nil {
			return nil, err
		}
	}
	return out, nil
}
