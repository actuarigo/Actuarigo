package period

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/adequacy"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

const adequacyPlan = "asset_adequacy_plan"

// Keep this resource outside the discoverable basis folders. Only snapshot
// creation and open-period updates consult the program's copy.
func (f *Folder) adequacyResource() (string, error) {
	dir, err := filepath.Abs(filepath.Join(f.StoreDir, "optional", "aat"))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "plan.yaml")
	if b, err := os.ReadFile(path); err == nil && string(b) == adequacy.Resource {
		return path, nil
	}
	return path, yamlx.WriteFileAtomic(path, []byte(adequacy.Resource), 0644)
}

func (f *Folder) adequacyInputs(setup reporting.Setup, date string) ([]runner.InputFile, error) {
	path, err := f.adequacyResource()
	if err != nil {
		return nil, err
	}
	list := []runner.InputFile{{Role: adequacyPlan, Path: path}}
	for _, id := range slices.Sorted(maps.Keys(setup.USStat.AssetAdequacy)) {
		files := setup.AdequacyFiles[date][id]
		for _, kind := range slices.Sorted(maps.Keys(files)) {
			list = append(list, runner.InputFile{Role: adequacy.Key, Path: files[kind]})
		}
	}
	return list, nil
}

// Use only materialized inputs, even when the original paths still exist.
func (pr *prepared) prepareAdequacy(ctx context.Context, date string, inputs []Input) error {
	held := map[string]Input{}
	var resource string
	var common []string
	for _, in := range inputs {
		path := pr.w.at(in.File)
		held[path] = in
		switch in.Role {
		case adequacyPlan:
			resource = path
		case adequacy.Key:
			continue
		}
		common = append(common, in.Role+"="+string(in.Hash))
	}
	if resource == "" {
		return fmt.Errorf("missing asset adequacy plan in snapshot")
	}
	plan, err := adequacy.Load(resource)
	if err != nil {
		return err
	}
	for _, entity := range slices.Sorted(maps.Keys(pr.setup.USStat.AssetAdequacy)) {
		election, err := pr.setup.USStat.AssetAdequacy[entity].Resolve(entity, pr.model.AssetStructure())
		if err != nil {
			return fmt.Errorf("asset_adequacy: %s: %w", entity, err)
		}
		files := pr.setup.AdequacyFiles[date][entity]
		analysis := compile.Adequacy{Entity: entity, Date: date, Election: election, Plan: plan, Dependencies: common, Hashes: map[string]string{}}
		for _, kind := range slices.Sorted(maps.Keys(files)) {
			path := files[kind]
			in, ok := held[path]
			if !ok || !pr.w.inside(path) {
				return outside(path, adequacy.Key)
			}
			analysis.Hashes[kind] = string(in.Hash)
			file, err := yamlx.OpenShared(path)
			if err != nil {
				return err
			}
			err = adequacy.Read(ctx, kind, file, func(row adequacy.Row) error {
				if _, ok := election.Pools[row.Pool]; !ok && !(kind == "ledger" && (row.Pool == "@entity" || row.Pool == "@outside")) {
					return fmt.Errorf("unknown pool %q", row.Pool)
				}
				return nil
			})
			file.Close()
			if err != nil {
				return fmt.Errorf("asset_adequacy: %s: %s: %w", entity, kind, err)
			}
		}
		pr.adequacy = append(pr.adequacy, analysis)
	}
	return nil
}
