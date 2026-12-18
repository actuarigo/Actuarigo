package aoc

import (
	"fmt"
	"slices"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// rollSegments maps canonical rolled inputs back to their source classes.
func (r *rolled) rollSegments(st *store.Store, in rollIn, ro *runner.Rolled, rel func(string) (string, error), add addFunc, note noteFunc) error {
	r.rolledAssetEdits = map[rolledClassKey]rolledClassEdit{}
	r.actualAssetEdits = map[rolledClassKey]rolledClassEdit{}
	r.emptyAssetFiles = map[string]bool{}
	r.generatedAssetFiles = map[string]bool{}
	layoutUses := map[string]int{}
	for _, seg := range ro.Segments {
		for _, p := range seg.Portfolios {
			for _, c := range p.Classes {
				layoutUses[c.Input.Layout]++
			}
		}
	}
	for _, seg := range ro.Segments {
		for _, p := range seg.Portfolios {
			for _, c := range p.Classes {
				if err := r.rollAssetClass(st, in, c, layoutUses[c.Input.Layout] > 1, rel, add); err != nil {
					return fmt.Errorf("expected segment %s portfolio %s: %w", seg.Name, p.Name, err)
				}
				note("holdings: segment %s portfolio %s replaced class %s with actual held month %d state", seg.Name, p.Name, c.Input.Class, in.t)
			}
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

// rollAssetClass maps one class's held state and its generated companions
// onto the model used by the expected rung.
func (r *rolled) rollAssetClass(st *store.Store, in rollIn, c runner.RolledAssetClass, sharedLayout bool, rel func(string) (string, error), add addFunc) error {
	hp, err := rel(c.Input.File)
	if err != nil {
		return err
	}
	lp, err := rel(c.Input.Layout)
	if err != nil {
		return err
	}
	for _, path := range []string{hp, lp} {
		if _, ok := in.set.files[path]; !ok {
			return fmt.Errorf("holdings input %s is not in snapshot", path)
		}
	}
	bond, layout, cash := assets.RolledHoldingsFiles(in.t)
	hf, lf := bond, layout
	for _, f := range assets.RolledRecordFiles(in.t) {
		if f.Record == c.Input.Record {
			hf, lf = f.File, f.Layout
		}
	}
	if c.Empty {
		r.emptyAssetFiles[hp] = true
	}
	found := false
	key := rolledClassKey{c.Input.Portfolio, hp}
	if err := r.rollClassCompanions(st, in, key, c); err != nil {
		return err
	}
	if err := r.prepareActualCompanions(in, key, c.Input, lp); err != nil {
		return err
	}
	for _, f := range c.Files {
		switch f.Name {
		case hf:
			found = true
			if err := add(hp, f.Body, "holdings"); err != nil {
				return err
			}
		case lf:
			if sharedLayout {
				e := r.rolledAssetEdits[key]
				dst, err := r.stageClassFile(st, in, key, &e, f.Name, f.Body)
				if err != nil {
					return err
				}
				e.layout = dst
				r.rolledAssetEdits[key] = e
			} else if err := add(lp, f.Body, "holdings"); err != nil {
				return err
			}
		case bond, layout, cash:
			// The common writer emits a bonds header and cash alongside any
			// specialized record. This class reads neither.
		default:
			if !companionFile(f.Name, in.t) {
				return fmt.Errorf("extra rolled record %s has no original destination", f.Name)
			}
		}
	}
	if !found {
		return fmt.Errorf("class %s has no rolled %s records", c.Input.Class, c.Input.Record)
	}
	if !slices.Contains(r.holdingsLayouts, lp) {
		r.holdingsLayouts = append(r.holdingsLayouts, lp)
	}
	return nil
}

func isRolledCompanion(rec string) bool {
	switch rec {
	case assets.RecordPrincipalSchedule, assets.RecordBondCallSchedule, assets.RecordMortgagePenalties:
		return true
	}
	return false
}

func companionFile(name string, t int) bool {
	for _, f := range assets.RolledRecordFiles(t) {
		if isRolledCompanion(f.Record) && (f.File == name || f.Layout == name) {
			return true
		}
	}
	return false
}

// A schedule is state, not an input assumption. Attach just the rolled
// rows to the canonical class: the original schedule may refer to repaid
// or sold principal and some inline sinking funds had no separate file.
func (r *rolled) rollClassCompanions(st *store.Store, in rollIn, key rolledClassKey, c runner.RolledAssetClass) error {
	e := r.rolledAssetEdits[key]
	for _, old := range classCompanions(in.prior.AssetFiles(), in.dir, key.portfolio, c.Input.Class) {
		e.replaceCompanions = true
		if !slices.Contains(r.holdingsLayouts, old.layout) {
			r.holdingsLayouts = append(r.holdingsLayouts, old.layout)
		}
	}
	byName := make(map[string][]byte, len(c.Files))
	for _, f := range c.Files {
		byName[f.Name] = f.Body
	}
	for _, f := range assets.RolledRecordFiles(in.t) {
		if !isRolledCompanion(f.Record) || byName[f.File] == nil {
			continue
		}
		layout := byName[f.Layout]
		if layout == nil {
			return fmt.Errorf("no format for rolled companion %s", f.File)
		}
		hp, err := r.stageClassFile(st, in, key, &e, f.File, byName[f.File])
		if err != nil {
			return err
		}
		lp, err := r.stageClassFile(st, in, key, &e, f.Layout, layout)
		if err != nil {
			return err
		}
		e.replaceCompanions = true
		e.companions = append(e.companions, rolledCompanion{hp, lp})
	}
	if e.replaceCompanions {
		r.rolledAssetEdits[key] = e
	}
	return nil
}
