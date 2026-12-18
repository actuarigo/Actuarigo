package compile

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"time"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// Carried is a per-close value a close reads from an earlier close's entry
// (EB2a §3.3, P3): the setting's label and the entry's date.
type Carried struct {
	Name, Label, From string
}

// Text is the carried value's information line: "ECR at valuation carried
// from 30 Sep 2026."
func (c Carried) Text() string {
	return fmt.Sprintf("%s carried from %s.", c.Label, DayText(c.From))
}

// DayText is a YYYY-MM-DD date as a page writes it ("30 Sep 2026"); text
// that is not a date is kept.
func DayText(date string) string {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	return d.Format("2 Jan 2006")
}

// ForClose is setup as the close of date reads it (EB2a §3): each setting
// the basis's plan declares per_close taken from the valuation's at_close
// entry on date, else the latest earlier entry giving it (carried, and
// listed), into the basis's settings; with no entry the setting is blank
// and the basis's own requirement applies. A per-close setting typed under
// settings:, a standing one or an unknown one under at_close: are errors
// naming the key and where it belongs. The curves file (market) is read by
// the caller (reporting.Setup.Market), the actuals file too, on its own
// date only (reporting.Setup.Actuals): it is never carried, so no Carried
// line names it.
func ForClose(setup reporting.Setup, plans []*plan.Plan, date string) (reporting.Setup, []Carried, error) {
	var p *plan.Plan
	for _, q := range plans {
		if q.Regime == setup.Regime {
			p = q
		}
	}
	// A chapter's own asset rules at the close (UP2d): the entries' us_stat:
	// key, read in place of the standing ones.
	setup = setup.AtDate(date)
	if p == nil {
		return setup, nil, nil
	}
	decls := settingDecls(p)
	standing := setup.Settings[p.Regime]
	names := make([]string, 0, len(standing))
	for k := range standing {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		if decls[k].PerClose {
			return setup, nil, fmt.Errorf("%s: settings: %s is given for each close: put it under at_close, by the close's date", setup.File, k)
		}
	}
	dates := make([]string, 0, len(setup.AtClose))
	for d := range setup.AtClose {
		dates = append(dates, d)
	}
	sort.Strings(dates)
	for _, d := range dates {
		keys := make([]string, 0, len(setup.AtClose[d]))
		for k := range setup.AtClose[d] {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if slices.Contains(reporting.CloseFileKeys, k) || k == reporting.CloseBlockKey {
				continue
			}
			decl, ok := decls[k]
			switch {
			case !ok:
				return setup, nil, fmt.Errorf("%s: at_close: %s: %s is not a setting of %s", setup.File, d, k, labelOf(p))
			case !decl.PerClose:
				return setup, nil, fmt.Errorf("%s: at_close: %s: %s is a standing setting: put it under settings", setup.File, d, k)
			}
		}
	}
	values := setup.CloseValues(date)
	var carried []Carried
	merged := maps.Clone(standing)
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if slices.Contains(reporting.CloseFileKeys, k) || k == reporting.CloseBlockKey {
			continue
		}
		v := values[k]
		if merged == nil {
			merged = map[string]any{}
		}
		merged[k] = v.Value
		if v.From != date {
			label := decls[k].Label
			if label == "" {
				label = k
			}
			carried = append(carried, Carried{Name: k, Label: label, From: v.From})
		}
	}
	if merged != nil {
		setup.Settings = maps.Clone(setup.Settings)
		if setup.Settings == nil {
			setup.Settings = map[string]map[string]any{}
		}
		setup.Settings[p.Regime] = merged
	}
	return setup, carried, nil
}

// labelOf is a plan's label, else its regime.
func labelOf(p *plan.Plan) string {
	if p.Label != "" {
		return p.Label
	}
	return p.Regime
}
