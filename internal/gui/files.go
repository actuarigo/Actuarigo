package gui

// Files is the seam between the server's handlers and the disk for the
// GUI's own reads, writes and listings: every file a handler itself reads,
// writes or lists goes through it (TestNoDiskOutsideFiles). The loaders the
// handlers call (assumptions.LoadBasis, yamlx.LoadMergedWith,
// projection.LoadSettings, runner.LoadRunFile and the rest) read the disk
// themselves, outside it. The page's api.js is the matching seam on the
// other side: the one place that calls the server.

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Files reads and writes the files the handlers use.
type Files interface {
	Read(path string) ([]byte, error)
	// Write writes a file, creating its folder, keeping an existing
	// file's permissions.
	Write(path string, data []byte) error
	// WriteNew writes a new file atomically, never replacing another file.
	WriteNew(path string, data []byte) error
	// WriteFrom writes a file from r as it is read, never holding it whole
	// in memory, atomically as Write does (Save model as's copy of a large
	// file, CL3 item 5).
	WriteFrom(path string, r io.Reader) error
	MkdirAll(dir string) error
	Open(path string) (io.ReadCloser, error)
	Stat(path string) (fs.FileInfo, error)
	ReadDir(dir string) ([]fs.DirEntry, error)
	Exists(path string) bool
	// Remove deletes a file (projections.go removes a projection's files
	// only, never a folder).
	Remove(path string) error
}

// disk is the Files the package uses: the local disk.
var disk Files = localFiles{}

// Disk is the local disk, the Files a server uses unless Options.Files is
// set: a test's fake wraps it.
func Disk() Files { return disk }

// localFiles is Files on the local disk.
type localFiles struct{}

// Read drops a YAML file's byte-order mark, which the parser would take
// for part of the first key; Write puts it back (yamlx.KeepMark).
func (localFiles) Read(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	return yamlx.WithoutYAMLMark(path, raw), err
}

// savesInProgress counts the writes going on, so the app does not quit in
// the middle of one (Server.busy).
var savesInProgress atomic.Int32

func (localFiles) Write(path string, data []byte) error {
	savesInProgress.Add(1)
	defer savesInProgress.Add(-1)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	return yamlx.WriteFileAtomic(path, data, mode)
}

func (localFiles) WriteNew(path string, data []byte) error {
	savesInProgress.Add(1)
	defer savesInProgress.Add(-1)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return yamlx.WriteNewFileAtomic(path, data, 0o644)
}

func checkDestination(files Files, path string, reserved ...string) error {
	return yamlx.CheckDestination(files.ReadDir, files.Stat, path, reserved...)
}

func (localFiles) WriteFrom(path string, r io.Reader) error {
	savesInProgress.Add(1)
	defer savesInProgress.Add(-1)
	w, commit, abort, err := yamlx.CreateAtomic(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer abort()
	if _, err := io.Copy(w, r); err != nil {
		return err
	}
	return commit(path)
}

func (localFiles) MkdirAll(dir string) error                 { return os.MkdirAll(dir, 0o755) }
func (localFiles) Open(path string) (io.ReadCloser, error)   { return os.Open(path) }
func (localFiles) Stat(path string) (fs.FileInfo, error)     { return os.Stat(path) }
func (localFiles) ReadDir(dir string) ([]fs.DirEntry, error) { return os.ReadDir(dir) }

func (localFiles) Remove(path string) error {
	savesInProgress.Add(1)
	defer savesInProgress.Add(-1)
	return os.Remove(path)
}

func (localFiles) Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// fileDirectlyIn is the file name in the folder dir, refused when name, built
// from a name the model gives (a product's, a portfolio's), would put it
// anywhere but directly in dir (what names it, for the refusal).
func fileDirectlyIn(dir, name, what string) (string, error) {
	p := filepath.Join(dir, name)
	if filepath.Dir(p) != filepath.Clean(dir) {
		return "", fmt.Errorf("%s can't name a file in the folder %s: give it a name of letters, digits, _ and - only", what, filepath.Base(dir))
	}
	return p, nil
}

// inside reports whether p is in dir or a folder below it.
func inside(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// yamlFilesIn lists the .yaml files in dir (absolute when dir is, sorted).
func yamlFilesIn(dir string) []string {
	paths, _ := filepath.Glob(filepath.Join(dir, "*.yaml"))
	sort.Strings(paths)
	return paths
}

// globFiles lists GUI-owned paths through the Files seam. Each wildcard
// component is expanded with ReadDir, so fake or remote filesystems work too.
func globFiles(files Files, pattern string) ([]string, error) {
	if !strings.ContainsAny(pattern, "*?[") {
		if files.Exists(pattern) {
			return []string{pattern}, nil
		}
		return nil, nil
	}
	dir, leaf := filepath.Split(pattern)
	dir = strings.TrimSuffix(dir, string(filepath.Separator))
	if dir == "" {
		dir = "."
	}
	parents := []string{dir}
	if strings.ContainsAny(dir, "*?[") {
		var err error
		parents, err = globFiles(files, dir)
		if err != nil {
			return nil, err
		}
	}
	out := []string{}
	for _, parent := range parents {
		info, err := files.Stat(parent)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			continue
		}
		entries, err := files.ReadDir(parent)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			matched, err := filepath.Match(leaf, entry.Name())
			if err != nil {
				return nil, err
			}
			if matched {
				out = append(out, filepath.Join(parent, entry.Name()))
			}
		}
	}
	sort.Strings(out)
	return out, nil
}
