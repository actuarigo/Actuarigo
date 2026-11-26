package aoc

import (
	"fmt"
	"slices"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// rollSegments maps ordinary rolled input bytes to their original portfolio
// roles. Ambiguous multi-file destinations are refused rather than guessed.
func (r *rolled) rollSegments(in rollIn, ro *runner.Rolled, rel func(string) (string, error), add addFunc, note noteFunc) error {
	files, legacy := in.prior.AssetFiles()
	if legacy {
		return fmt.Errorf("expected segment roll: legacy asset input has no portfolio roles")
	}

	for _, seg := range ro.Segments {
		for _, p := range seg.Portfolios {
			var hs []assets.FileInfo
			for _, f := range files {
				if f.Portfolio == p.Name && f.Role == "holdings" {
					hs = append(hs, f)
				}
			}
			if len(hs) != 1 || hs[0].Record != "bond_holdings" {
				return fmt.Errorf("expected segment %s portfolio %s: need one bond_holdings input role, found %d", seg.Name, p.Name, len(hs))
			}
			h := hs[0]
			hp, err := rel(h.File)
			if err != nil {
				return err
			}
			lp, err := rel(h.Layout)
			if err != nil {
				return err
			}
			if _, ok := in.set.files[hp]; !ok {
				return fmt.Errorf("expected segment %s: holdings %s is not in snapshot", seg.Name, hp)
			}
			if _, ok := in.set.files[lp]; !ok {
				return fmt.Errorf("expected segment %s: layout %s is not in snapshot", seg.Name, lp)
			}
			hf, lf, _ := assets.RolledHoldingsFiles(in.t)
			for _, f := range p.Files {
				switch f.Name {
				case hf:
					if err := add(hp, f.Body, "holdings"); err != nil {
						return err
					}
				case lf:
					if err := add(lp, f.Body, "holdings"); err != nil {
						return err
					}
				default:
					if f.Name != fmt.Sprintf("cash_t%d.csv", in.t) {
						return fmt.Errorf("expected segment %s: extra rolled record %s has no original destination", seg.Name, f.Name)
					}
				}
			}
			r.holdingsLayouts = append(r.holdingsLayouts, lp)
			note("holdings: segment %s portfolio %s replaced %s and %s with actual held month %d state", seg.Name, p.Name, hp, lp, in.t)
		}
	}
	// Only standalone segments read explicit opening_cash. Pooled cash retains
	// its existing opening-liability balance convention.
	remaining := map[string]float64{}
	for _, s := range ro.Segments {
		if s.Standalone {
			remaining[s.Name] = s.Cash
		}
	}
	for _, path := range in.prior.Structure().Files {
		if len(remaining) == 0 {
			break
		}
		body, err := yamlx.ReadFile(path)
		if err != nil {
			return err
		}

		b, names, err := rolledSegmentCash(body, remaining)
		if err != nil {
			return fmt.Errorf("expected segment file %s: %w", path, err)
		}
		if len(names) > 0 {
			p, err := rel(path)
			if err != nil {
				return err
			}
			if err := add(p, b, "structure"); err != nil {
				return err
			}
			if r.cashFields == nil {
				r.cashFields = map[string][]string{}
			}
			r.cashFields[p] = slices.Clone(names)
			for _, name := range names {
				note("cash: standalone segment %s opening_cash replaced with actual held cash %.17g at month %d", name, remaining[name], in.t)
				delete(remaining, name)
			}
		}

	}
	if len(remaining) != 0 {
		return fmt.Errorf("expected segment cash has no declared segment file destination: %v", remaining)
	}
	return nil
}

// rolledSegmentCash changes only explicitly supplied standalone cash values.
func rolledSegmentCash(body []byte, cashByName map[string]float64) ([]byte, []string, error) {
	var doc yaml.MapSlice
	if err := yaml.UnmarshalWithOptions(body, &doc, yaml.UseOrderedMap()); err != nil {
		return nil, nil, err
	}
	i := slices.IndexFunc(doc, func(x yaml.MapItem) bool { return x.Key == "segments" })
	if i < 0 {
		return body, nil, nil
	}
	list, ok := doc[i].Value.([]any)
	if !ok {
		return nil, nil, fmt.Errorf("invalid segment list")
	}
	var names []string
	for j, v := range list {
		m, ok := v.(yaml.MapSlice)
		if !ok {
			return nil, nil, fmt.Errorf("invalid segment row")
		}
		n := slices.IndexFunc(m, func(x yaml.MapItem) bool { return x.Key == "name" })
		if n < 0 {
			continue
		}
		name, _ := m[n].Value.(string)
		cash, ok := cashByName[name]
		if !ok {
			continue
		}
		k := slices.IndexFunc(m, func(x yaml.MapItem) bool { return x.Key == "opening_cash" })
		if k < 0 {
			m = append(m, yaml.MapItem{Key: "opening_cash", Value: cash})
		} else {
			m[k].Value = cash
		}
		list[j] = m
		names = append(names, name)
	}
	if len(names) == 0 {
		return body, nil, nil
	}
	doc[i].Value = list
	b, err := yaml.Marshal(doc)
	return b, names, err
}
