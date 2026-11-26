package reporting

// A close's own asset rules (UP2d, UP_overview D3 and P2): the NAIC tables
// VM-20's default costs and reinvestment spreads read are published each
// quarter and belong to the close. A close's at_close entry may name the
// asset rules a chapter of the basis runs under from that close on, under
// the basis's own key, as the valuation file's standing us_stat: block
// names them:
//
//	at_close:
//	  2027-01-31:
//	    market: ../market/2027-01-31.yaml
//	    us_stat:
//	      vm20: {asset_rules: a_stat/asset_rules/2027-01-31.yaml}
//
// A close reads the entry on its date, else the latest earlier one giving
// the chapter's asset rules (carried forward, as the curves file is); with
// none, the standing us_stat: vm20: asset_rules (the one-file form, which
// still loads), else the chapter's built-in rules. An entry's blank asset
// rules (asset_rules: null or "") is the chapter's built-in rules from that
// close on. Setup.AtDate applies it; the path is resolved against the
// valuation file at load, as the curves file's is.

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// CloseBlockKey is the at_close entry's key holding a close's own values
// of the valuation file's us_stat: block (CloseChapterKeys).
const CloseBlockKey = "us_stat"

// CloseChapterKeys are the keys of a chapter (us_stat: <chapter>:) a close's
// entry may give.
var CloseChapterKeys = []string{"asset_rules", CloseOptionPricingKey}

// loadCloseRules reads the us_stat: key of the at_close entry of date d
// (v, as decoded), resolving asset rules against dir and reading option markets.
func (s *Setup) loadCloseRules(dir, d string, v any) error {
	if v == nil {
		return nil
	}
	chapters, ok := v.(map[string]any)
	if !ok {
		return fmt.Errorf("at_close: %s: %s: a chapter's values, such as vm20: {asset_rules: …}", d, CloseBlockKey)
	}
	for _, ch := range slices.Sorted(maps.Keys(chapters)) {
		if !slices.Contains(USStatChapters, ch) {
			return fmt.Errorf("at_close: %s: %s: %s is not a chapter (%s)", d, CloseBlockKey, ch, strings.Join(USStatChapters, ", "))
		}
		if chapters[ch] == nil {
			continue
		}
		keys, ok := chapters[ch].(map[string]any)
		if !ok {
			return fmt.Errorf("at_close: %s: %s: %s: the chapter's values, such as asset_rules: …", d, CloseBlockKey, ch)
		}
		for _, k := range slices.Sorted(maps.Keys(keys)) {
			if k == CloseOptionPricingKey {
				if ch != "vm20" {
					return fmt.Errorf("at_close: %s: %s: %s: option pricing is for VM-20", d, CloseBlockKey, ch)
				}
				if err := s.loadCloseOptionPricing(d, keys[k]); err != nil {
					return fmt.Errorf("at_close: %s: %s: %s: %s: %w", d, CloseBlockKey, ch, k, err)
				}
				continue
			}
			if !slices.Contains(CloseChapterKeys, k) {
				return fmt.Errorf("at_close: %s: %s: %s: %s is not given for each close (available inputs: %s)", d, CloseBlockKey, ch, k, strings.Join(CloseChapterKeys, ", "))
			}
			p := ""
			switch x := keys[k].(type) {
			case nil:
			case string:
				if strings.TrimSpace(x) != "" {
					p = yamlx.Resolve(dir, strings.TrimSpace(x))
				}
			default:
				return fmt.Errorf("at_close: %s: %s: %s: %s: the asset rules file's path", d, CloseBlockKey, ch, k)
			}
			if s.USStat.CloseRules == nil {
				s.USStat.CloseRules = map[string]map[string]string{}
			}
			if s.USStat.CloseRules[d] == nil {
				s.USStat.CloseRules[d] = map[string]string{}
			}
			s.USStat.CloseRules[d][ch] = p
		}
	}
	return nil
}

// USStatChapters are the chapters of the us_stat: block.
var USStatChapters = []string{"vm20"}

// CloseAssetRules is the asset rules file a close on date reads for
// chapter from the at_close entries (a resolved path, "" for the chapter's
// built-in rules), the date of the entry giving it, and whether one does
// (false: the standing us_stat: <chapter>: asset_rules applies).
func (s Setup) CloseAssetRules(date, chapter string) (path, from string, given bool) {
	dates := make([]string, 0, len(s.USStat.CloseRules))
	for d := range s.USStat.CloseRules {
		if d <= date {
			dates = append(dates, d)
		}
	}
	sort.Strings(dates)
	for _, d := range dates {
		if p, ok := s.USStat.CloseRules[d][chapter]; ok {
			path, from, given = p, d, true
		}
	}
	return path, from, given
}

// AtDate is the setup as a close on date reads it: each chapter's asset
// rules and option market from the at_close entries. With no entry
// giving any, the setup itself, unchanged.
func (s Setup) AtDate(date string) Setup {
	var chapters map[string]ChapterChoices
	for _, ch := range USStatChapters {
		p, _, given := s.CloseAssetRules(date, ch)
		pricing, marketGiven := s.closeOptionPricing(date)
		marketGiven = marketGiven && ch == "vm20"
		if !given && !marketGiven {
			continue
		}
		if chapters == nil {
			chapters = maps.Clone(s.USStat.Chapters)
			if chapters == nil {
				chapters = map[string]ChapterChoices{}
			}
		}
		cc := chapters[ch]
		if given {
			cc.AssetRules = p
		}
		if marketGiven {
			cc.OptionPricing = pricing
		}
		chapters[ch] = cc
	}
	if chapters == nil {
		return s
	}
	s.USStat.Chapters = chapters
	return s
}
