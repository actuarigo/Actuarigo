package period

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A shared run store (OT2d, VB01_13b QA). The run store is the model's,
// store/ beside its projection file (reporting.DefaultStore), so two
// projection files in one folder share it. Retention sees every valuation
// of its own model (chains), not the other model's, so one model's
// sign-off could sweep LCF and node cache entries the other's kept closes
// reference. The store lists the projection files whose closes ran on it
// (storeModelsFile: one path a line, relative to the store's folder,
// written at each run); retention's sweep is refused, with one line in the
// log saying why, while the list names another projection file that still
// exists. Nothing else is refused.
const storeModelsFile = "period_models.txt"

// modelName is the folder's projection file as the store lists it.
func (f *Folder) modelName() (string, error) {
	model, err := filepath.Abs(f.model)
	if err != nil {
		return "", err
	}
	base, err := filepath.Abs(filepath.Dir(f.StoreDir))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, model)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(rel), nil
}

// storeModels are the projection files the store lists.
func (f *Folder) storeModels() ([]string, error) {
	raw, err := yamlx.ReadFile(filepath.Join(f.StoreDir, storeModelsFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range strings.Split(string(raw), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out, nil
}

// claimStore adds the folder's projection file to the store's list, once.
func (f *Folder) claimStore() error {
	if f.model == "" {
		return nil
	}
	name, err := f.modelName()
	if err != nil {
		return err
	}
	names, err := f.storeModels()
	if err != nil || slices.Contains(names, name) {
		return err
	}
	names = append(names, name)
	slices.Sort(names)
	return yamlx.WriteFileAtomic(filepath.Join(f.StoreDir, storeModelsFile), []byte(strings.Join(names, "\n")+"\n"), 0o644)
}

// sharedWith are the other projection files the store lists that still
// exist: while there is one, retention does not sweep.
func (f *Folder) sharedWith() ([]string, error) {
	if f.model == "" {
		return nil, nil
	}
	name, err := f.modelName()
	if err != nil {
		return nil, err
	}
	names, err := f.storeModels()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, n := range names {
		if n == name {
			continue
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(f.StoreDir), filepath.FromSlash(n))); err == nil {
			out = append(out, n)
		}
	}
	return out, nil
}
