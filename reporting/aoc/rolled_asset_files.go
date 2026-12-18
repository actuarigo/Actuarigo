package aoc

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

type rolledClassKey struct{ portfolio, holdings string }

type rolledClassEdit struct {
	layout            string
	files             map[string]entry
	replaceCompanions bool
	companions        []rolledCompanion
}

type rolledCompanion struct{ data, layout string }

// stageClassFile gives a rolled class its own generated file. It does not
// change an original shared format or become part of the actual close.
func (r *rolled) stageClassFile(st *store.Store, in rollIn, key rolledClassKey, edit *rolledClassEdit, name string, body []byte) (string, error) {
	if edit.files == nil {
		edit.files = map[string]entry{}
	}
	stem := filepath.Join(filepath.Dir(key.holdings), "."+filepath.Base(key.holdings)+".aoc-"+name)
	path := stem
	for i := 2; ; i++ {
		_, prior := in.set.files[path]
		_, current := in.curSet.files[path]
		_, generated := r.generatedAssetFiles[path]
		if !prior && !current && !generated {
			break
		}
		path = stem + "." + strconv.Itoa(i)
	}
	h, err := put(st, body)
	if err != nil {
		return "", err
	}
	edit.files[path] = entry{roles: []string{"holdings"}, hash: h}
	r.generatedAssetFiles[path] = true
	return path, nil
}

// prepareActualCompanions pairs a compatible actual holdings class with
// the current companion declarations and hashes, even if a schedule moved.
func (r *rolled) prepareActualCompanions(in rollIn, key rolledClassKey, prior assets.FileInfo, layout string) error {
	if !r.actualHoldings[key.holdings] || !samePortfolioTopology(in.prior.Structure(), in.current.Structure(), key.portfolio) {
		return nil
	}
	actual := in.current.AssetFiles()
	i := slices.IndexFunc(actual, func(f assets.FileInfo) bool {
		hp, he := filepath.Rel(in.curDir, f.File)
		lp, le := filepath.Rel(in.curDir, f.Layout)
		return he == nil && le == nil && f.Portfolio == key.portfolio && f.Role == prior.Role &&
			f.Record == prior.Record && hp == key.holdings && lp == layout
	})
	if i < 0 {
		return nil
	}
	before := classCompanions(in.prior.AssetFiles(), in.dir, key.portfolio, prior.Class)
	now := classCompanions(actual, in.curDir, key.portfolio, actual[i].Class)
	if slices.Equal(before, now) {
		return nil
	}
	e := rolledClassEdit{replaceCompanions: true, companions: now, files: map[string]entry{}}
	for _, c := range now {
		for _, path := range []string{c.data, c.layout} {
			f, ok := in.curSet.files[path]
			if !ok {
				return fmt.Errorf("current companion input %s is not in the snapshot", path)
			}
			e.files[path] = f
			// These are restored at asset experience, not among the
			// deferred changes to portfolio destinations.
			r.actualHoldings[path] = true
		}
	}
	r.actualAssetEdits[key] = e
	return nil
}

func classCompanions(files []assets.FileInfo, root, portfolio, class string) []rolledCompanion {
	var refs []rolledCompanion
	for _, f := range files {
		if f.Role == "holdings" && f.Portfolio == portfolio && f.Class == class && isRolledCompanion(f.Record) {
			data, de := filepath.Rel(root, f.File)
			layout, le := filepath.Rel(root, f.Layout)
			if de == nil && le == nil {
				refs = append(refs, rolledCompanion{data, layout})
			}
		}
	}
	return refs
}

// bindRolledAssets gives a rung's materialized model the generated files
// its still-rolled classes read. At asset experience, compatible classes
// recover their own original declarations and files.
func (r *rolled) bindRolledAssets(st *store.Store, set InputSet, model string, actual bool) (InputSet, error) {
	edits := map[rolledClassKey]rolledClassEdit{}
	for k, e := range r.rolledAssetEdits {
		if !actual || !r.actualHoldings[k.holdings] {
			edits[k] = e
		}
	}
	if actual {
		for k, e := range r.actualAssetEdits {
			edits[k] = e
		}
	}
	if len(edits) == 0 {
		return set, nil
	}
	// An extends chain replaces a list whole. Amend the nearest
	// asset_portfolios declaration, where its paths are relative.
	out, found, err := amendNearestList(st, set, model, "asset_portfolios", "rolled asset declarations", func(out InputSet, path string, m []any) error {
		return applyRolledAssetClasses(out, path, m, edits)
	})
	if err != nil {
		return InputSet{}, err
	}
	if !found {
		return InputSet{}, fmt.Errorf("rolled asset declarations: no asset portfolios in the model %s", model)
	}
	return out, nil
}

// amendNearestList is set with the nearest declaration of the list key
// along model's extends chain amended by apply (an extends chain replaces a
// list whole, so the nearest declaration is the one read, its paths
// relative to its own file). found is false when no file of the chain
// declares the list; what names the declarations in an error.
func amendNearestList(st *store.Store, set InputSet, model, key, what string, apply func(out InputSet, path string, list []any) error) (InputSet, bool, error) {
	out := set.clone()
	seen := map[string]bool{}
	for path := model; path != "" && !seen[path]; {
		seen[path] = true
		e, ok := set.files[path]
		if !ok {
			return InputSet{}, false, fmt.Errorf("%s: model %s is not in the snapshot", what, path)
		}
		body, err := blobBytes(st, e.hash)
		if err != nil {
			return InputSet{}, false, err
		}
		var doc yaml.MapSlice
		if err := yaml.UnmarshalWithOptions(body, &doc, yaml.UseOrderedMap()); err != nil {
			return InputSet{}, false, err
		}
		m, ok := rolledYAMLField(doc, key).([]any)
		if ok {
			if err := apply(out, path, m); err != nil {
				return InputSet{}, false, err
			}
			b, err := yaml.Marshal(doc)
			if err != nil {
				return InputSet{}, false, err
			}
			e.hash, err = put(st, b)
			if err != nil {
				return InputSet{}, false, err
			}
			out.files[path] = e
			return out, true, nil
		}
		base, _ := rolledYAMLField(doc, "extends").(string)
		if strings.TrimSpace(base) == "" {
			break
		}
		path = yamlx.Resolve(filepath.Dir(path), strings.TrimSpace(base))
	}
	return InputSet{}, false, nil
}

func rolledYAMLField(m yaml.MapSlice, key string) any {
	for _, item := range m {
		if item.Key == key {
			return item.Value
		}
	}
	return nil
}

func setRolledYAMLField(m yaml.MapSlice, key string, v any) yaml.MapSlice {
	for i := range m {
		if m[i].Key == key {
			m[i].Value = v
			return m
		}
	}
	return append(m, yaml.MapItem{Key: key, Value: v})
}

func applyRolledAssetClasses(out InputSet, path string, ports []any, edits map[rolledClassKey]rolledClassEdit) error {
	dir := filepath.Dir(path)
	for _, p := range ports {
		port, _ := p.(yaml.MapSlice)
		name, _ := rolledYAMLField(port, "name").(string)
		classes, _ := rolledYAMLField(port, "classes").([]any)
		for i, c := range classes {
			class, _ := c.(yaml.MapSlice)
			holding, _ := rolledYAMLField(class, "file").(string)
			key := rolledClassKey{strings.TrimSpace(name), yamlx.Resolve(dir, strings.TrimSpace(holding))}
			e, ok := edits[key]
			if !ok {
				continue
			}
			if e.layout != "" {
				lp, err := filepath.Rel(dir, e.layout)
				if err != nil {
					return err
				}
				class = setRolledYAMLField(class, "layout", filepath.ToSlash(lp))
			}
			if e.replaceCompanions {
				list := make([]any, len(e.companions))
				for j, companion := range e.companions {
					list[j] = yaml.MapSlice{
						{Key: "file", Value: yamlx.RelTo(dir, companion.data)},
						{Key: "layout", Value: yamlx.RelTo(dir, companion.layout)},
					}
				}
				class = setRolledYAMLField(class, "companions", list)
			}
			for p, f := range e.files {
				out.files[p] = f
			}
			classes[i] = class
			delete(edits, key)
		}
	}
	if len(edits) > 0 {
		return fmt.Errorf("rolled asset declarations: %d classes have no destination in %s", len(edits), path)
	}
	return nil
}

// Empty inputs are allowed only for a class written by the expected roll,
// and only while the rung still reads that rolled file.
func (r *rolled) emptyHoldingsIn(dir string, actual bool) map[string]bool {
	if r == nil || len(r.emptyAssetFiles) == 0 {
		return nil
	}
	paths := make(map[string]bool, len(r.emptyAssetFiles))
	for path := range r.emptyAssetFiles {
		if !actual || !r.actualHoldings[path] {
			paths[filepath.Join(dir, path)] = true
		}
	}
	return paths
}
