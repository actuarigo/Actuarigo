// Package regimes carries the reporting bases built into the program (EB1a,
// D1): each one's calculation, settings, labels, notice and shipped tables,
// embedded from the folder of its name beside this file. A model never holds
// a copy: the program writes a built-in's files once into the model's run
// store (Folder) and the loaders read them there, so a close snapshots them
// like any input (P1).
package regimes

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

//go:embed all:ebs all:us_stat all:ifrs17
var embedded embed.FS

var (
	mu    sync.RWMutex
	files fs.FS = embedded
)

// BuiltinFolder is the folder of the run store the built-ins are written
// into: <store>/builtin/<hash>/<name>/.
const BuiltinFolder = "builtin"

// Swap replaces the built-ins' files (a test hook: a second embed, so a
// test can change the program's EBS files); the returned func restores them.
func Swap(fsys fs.FS) (restore func()) {
	mu.Lock()
	old := files
	files = fsys
	mu.Unlock()
	return func() {
		mu.Lock()
		files = old
		mu.Unlock()
	}
}

func current() fs.FS {
	mu.RLock()
	defer mu.RUnlock()
	return files
}

// Names are the built-in bases, sorted: each a top-level folder of the
// embed holding a plan.yaml.
func Names() []string {
	entries, err := fs.ReadDir(current(), ".")
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			if _, err := fs.Stat(current(), e.Name()+"/plan.yaml"); err == nil {
				out = append(out, e.Name())
			}
		}
	}
	sort.Strings(out)
	return out
}

// Is reports whether name is a built-in basis.
func Is(name string) bool { return slices.Contains(Names(), name) }

// Bare reports whether a setup's bases: entry is a bare name (a built-in's,
// or an unknown one) rather than a folder: no path separator, not . or ..
func Bare(entry string) bool {
	return entry != "" && entry != "." && entry != ".." && !strings.ContainsAny(entry, `/\`)
}

// FileSettingKeys are a valuation file's keys whose values are paths
// because a built-in plan declares the setting kind: file:
// settings.<name>, its default: and its members' values, and, for a
// setting declared per_close, at_close.<date>.<name> (EB2a; kickback 1 of
// EB1a: a valuation file's extends rewrites them in a base, as its other
// path keys). The embedded plans are read once per call; a plan that does
// not decode adds none.
func FileSettingKeys() []string {
	var out []string
	for _, name := range Names() {
		raw, err := fs.ReadFile(current(), name+"/plan.yaml")
		if err != nil {
			continue
		}
		var doc map[string]any
		if err := yamlx.Decode(raw, &doc); err != nil {
			continue
		}
		settings, _ := doc["settings"].([]any)
		for _, s := range settings {
			m, _ := s.(map[string]any)
			if kind, _ := m["kind"].(string); kind != "file" {
				continue
			}
			key, _ := m["name"].(string)
			if key == "" {
				continue
			}
			if perClose, _ := m["per_close"].(bool); perClose {
				out = append(out, "at_close.*."+key)
				continue
			}
			base := "settings." + key
			out = append(out, base, base+".default", base+".blocks.*", base+".entities.*")
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Regime is the regime a basis's plan names (its plan.yaml's regime:, or
// its base's through extends): for a built-in's bare name the embedded
// plan's, for anything else the plan.yaml in that folder. A valuation file
// holds one basis's settings, filed under that regime (EB2a).
func Regime(basis string) (string, error) {
	if Bare(basis) {
		if !Is(basis) {
			return "", Unknown(basis)
		}
		return regimeIn(current(), basis+"/plan.yaml", 0)
	}
	return regimeIn(nil, filepath.Join(basis, "plan.yaml"), 0)
}

// Label is a built-in basis's plain name, its plan's label: ("US
// statutory" for us_stat, "Bermuda EBS" for ebs); "" for a name that is no
// built-in or a plan that gives none.
func Label(name string) string {
	if !Bare(name) || !Is(name) {
		return ""
	}
	raw, err := fs.ReadFile(current(), name+"/plan.yaml")
	if err != nil {
		return ""
	}
	var doc map[string]any
	if err := yamlx.Decode(raw, &doc); err != nil {
		return ""
	}
	l, _ := doc["label"].(string)
	return l
}

// regimeIn reads the regime: key of the plan file at path (in fsys, or on
// disk for nil), following extends when the file gives none.
func regimeIn(fsys fs.FS, path string, depth int) (string, error) {
	if depth > yamlx.MaxExtendsDepth {
		return "", fmt.Errorf("%s: extends chain longer than %d files", path, yamlx.MaxExtendsDepth)
	}
	var raw []byte
	var err error
	if fsys != nil {
		raw, err = fs.ReadFile(fsys, path)
	} else {
		raw, err = yamlx.ReadFile(path)
	}
	if err != nil {
		return "", err
	}
	var doc map[string]any
	if err := yamlx.Decode(raw, &doc); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	if r, _ := doc["regime"].(string); r != "" {
		return r, nil
	}
	if base, _ := doc["extends"].(string); base != "" {
		next := base
		if fsys != nil {
			next = filepath.ToSlash(filepath.Join(filepath.Dir(path), base))
		} else if !filepath.IsAbs(base) {
			next = filepath.Join(filepath.Dir(path), base)
		}
		return regimeIn(fsys, next, depth+1)
	}
	return "", fmt.Errorf("%s: %w", path, yamlx.Missing("regime", "the regime's short name, e.g. ebs"))
}

// Unknown is the error for a bare name that is no built-in.
func Unknown(name string) error {
	return fmt.Errorf("%q is not a built-in basis (the built-ins: %s); a basis of your own is a folder holding a plan.yaml, named by its path", name, strings.Join(Names(), ", "))
}

// file is one built-in file: its path relative to the built-in's folder
// (slash-separated) and its bytes.
type file struct {
	rel  string
	data []byte
}

func filesOf(name string) ([]file, error) {
	fsys := current()
	var out []file
	err := fs.WalkDir(fsys, name, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		out = append(out, file{rel: strings.TrimPrefix(path, name+"/"), data: data})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out, err
}

// Hash is the first 12 hex digits of the SHA-256 of a built-in's files
// (each file's path and its own SHA-256, in path order): the folder its
// files are written to in a store.
func Hash(name string) (string, error) {
	fl, err := filesOf(name)
	if err != nil {
		return "", err
	}
	return hashOf(fl), nil
}

func hashOf(fl []file) string {
	h := sha256.New()
	for _, f := range fl {
		sum := sha256.Sum256(f.data)
		fmt.Fprintf(h, "%s\x00%s\n", f.rel, hex.EncodeToString(sum[:]))
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

var writeMu sync.Mutex

// Folder is the built-in's folder in the run store, written there when it
// is missing: <store>/builtin/<hash>/<name>/. Before each use the folder's
// files are checked against the program's: a missing or altered file is
// written again, a file the program does not carry removed, so the folder
// holds exactly the program's files. A new folder is written through a
// temporary folder and a rename, each file through yamlx.WriteFileAtomic.
func Folder(store, name string) (string, error) {
	if !Is(name) {
		return "", Unknown(name)
	}
	fl, err := filesOf(name)
	if err != nil {
		return "", err
	}
	if len(fl) == 0 {
		return "", fmt.Errorf("built-in basis %s has no files", name)
	}
	parent := filepath.Join(store, BuiltinFolder, hashOf(fl))
	dir := filepath.Join(parent, name)
	writeMu.Lock()
	defer writeMu.Unlock()
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return "", err
		}
		tmp, err := os.MkdirTemp(parent, ".tmp-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(tmp)
		if err := write(filepath.Join(tmp, name), fl); err != nil {
			return "", err
		}
		if err := os.Rename(filepath.Join(tmp, name), dir); err != nil {
			// Another process may have written it first: check it below.
			if _, statErr := os.Stat(dir); statErr != nil {
				return "", err
			}
		}
	} else if err != nil {
		return "", err
	}
	return dir, check(dir, fl)
}

func write(dir string, fl []file) error {
	for _, f := range fl {
		path := filepath.Join(dir, filepath.FromSlash(f.rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := yamlx.WriteFileAtomic(path, f.data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// check writes again each file of dir that is missing or differs from the
// program's, and removes each file the program does not carry.
func check(dir string, fl []file) error {
	want := map[string]bool{}
	for _, f := range fl {
		want[filepath.FromSlash(f.rel)] = true
		path := filepath.Join(dir, filepath.FromSlash(f.rel))
		got, err := os.ReadFile(path)
		if err == nil && string(got) == string(f.data) {
			continue
		}
		if err := write(dir, []file{f}); err != nil {
			return err
		}
	}
	var extra []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if !want[rel] {
			extra = append(extra, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, path := range extra {
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

var hashPart = regexp.MustCompile(`^[0-9a-f]{12}$`)

// In is the built-in folder a file sits in: for a path
// …/builtin/<hash>/<name>/<rel> with name a built-in, the name and the
// folder …/builtin/<hash>/<name>. A close's run finds its snapshot's
// built-in files this way, wherever they were materialized.
func In(path string) (name, dir string, ok bool) {
	parts := strings.Split(filepath.ToSlash(filepath.Clean(path)), "/")
	for i := len(parts) - 3; i >= 0; i-- {
		if parts[i] == BuiltinFolder && i+3 < len(parts) && hashPart.MatchString(parts[i+1]) && Is(parts[i+2]) {
			return parts[i+2], filepath.FromSlash(strings.Join(parts[:i+3], "/")), true
		}
	}
	return "", "", false
}

// Same reports whether the files under dir (each path relative to it) with
// the given contents are exactly the program's files of name.
func Same(name string, have map[string][]byte) (bool, error) {
	fl, err := filesOf(name)
	if err != nil {
		return false, err
	}
	if len(fl) != len(have) {
		return false, nil
	}
	for _, f := range fl {
		got, ok := have[f.rel]
		if !ok || string(got) != string(f.data) {
			return false, nil
		}
	}
	return true, nil
}
