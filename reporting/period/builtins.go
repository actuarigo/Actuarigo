package period

import (
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/regimes"
)

// takeBuiltins is an open close's update to the program's built-in bases
// before a run (EB1a, P1): a close snapshots a built-in's files from the
// run store like any input, so a signed close keeps the steps it was signed
// on (Verify materializes them from its blobs). An open close whose
// snapshot holds a built-in's files that differ from the program's takes
// the program's files instead (as Refresh does for a changed input, for
// the built-in's files only), and says so in one information line each. It
// asks nothing.
func (p *Period) takeBuiltins(in []Input) ([]Input, []string, error) {
	held := map[string]string{}                // name → the snapshot's folder
	sums := map[string]map[string]store.Hash{} // name → rel → hash
	optional := -1
	for i, r := range in {
		if r.Role == adequacyPlan {
			optional = i
		}
		if r.Role != RolePlan {
			continue
		}
		name, dir, ok := regimes.In(r.File)
		if !ok {
			continue
		}
		if old, seen := held[name]; seen && old != dir {
			continue // a second copy: not a basis this close reads
		}
		held[name] = dir
		rel, err := filepath.Rel(dir, r.File)
		if err != nil {
			return nil, nil, err
		}
		if sums[name] == nil {
			sums[name] = map[string]store.Hash{}
		}
		sums[name][filepath.ToSlash(rel)] = r.Hash
	}
	var lines []string
	changed := false
	if optional >= 0 {
		r := in[optional]
		path, err := p.f.adequacyResource()
		if err != nil {
			return nil, nil, err
		}
		h, n, err := p.f.put(path)
		if err != nil {
			return nil, nil, err
		}
		if h != r.Hash {
			in = slices.Clone(in)
			in[optional] = Input{Role: adequacyPlan, File: path, Hash: h, Size: n}
			changed = true
			lines = append(lines, "The asset adequacy plan was updated with the program.")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(held)) {
		dir, err := regimes.Folder(p.f.StoreDir, name)
		if err != nil {
			return nil, nil, err
		}
		if dir, err = filepath.Abs(dir); err != nil { // as the snapshot records files
			return nil, nil, err
		}
		now, err := p.f.folderInputs(dir)
		if err != nil {
			return nil, nil, err
		}
		// Content, not paths: a model or store moved keeps its steps (kickback 1).
		if sameSums(now, sums[name], dir) {
			continue
		}
		old := held[name]
		in = slices.DeleteFunc(slices.Clone(in), func(r Input) bool {
			n, d, ok := regimes.In(r.File)
			return r.Role == RolePlan && ok && n == name && d == old
		})
		in = append(in, now...)
		changed = true
		lines = append(lines, fmt.Sprintf("The %s calculation was updated with the program since this close last ran.", strings.ToUpper(name)))
	}
	if !changed {
		return in, nil, nil
	}
	if err := writeInputs(p.Dir, in); err != nil {
		return nil, nil, err
	}
	p.Meta.Inputs = map[string][]store.Hash{}
	for _, r := range in {
		p.Meta.Inputs[r.Role] = append(p.Meta.Inputs[r.Role], r.Hash)
	}
	return in, lines, nil
}

// folderInputs stores every file of a built-in's folder, as the snapshot
// does (role plan), in path order.
func (f *Folder) folderInputs(dir string) ([]Input, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.Type().IsRegular() {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	out := make([]Input, 0, len(files))
	for _, path := range files {
		h, n, err := f.put(path)
		if err != nil {
			return nil, err
		}
		out = append(out, Input{Role: RolePlan, File: path, Hash: h, Size: n})
	}
	return out, nil
}

func sameSums(now []Input, held map[string]store.Hash, dir string) bool {
	if len(now) != len(held) {
		return false
	}
	for _, r := range now {
		rel, err := filepath.Rel(dir, r.File)
		if err != nil || held[filepath.ToSlash(rel)] != r.Hash {
			return false
		}
	}
	return true
}
