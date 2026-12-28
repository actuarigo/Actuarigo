// Package modeltables is the model's tables (P4): the shipped table library
// (tables.Library) and putting one of its tables into a model, read and
// written the same way for the GUI (internal/gui's library and table
// browser) and the command line (cmd/actuarigo). A model's tables/ folder is
// the model's own library (D2). Nothing here knows the GUI's pages: it
// works out what is where and what was done, in plain words, and its
// callers show that as given.
package modeltables

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Files is how the package reads and writes: the GUI passes its own seam
// (internal/gui Files, which a test may fake); the command line passes Disk.
type Files interface {
	Read(path string) ([]byte, error)
	// Write writes a file atomically, creating its folder.
	Write(path string, data []byte) error
	Open(path string) (io.ReadCloser, error)
	Stat(path string) (fs.FileInfo, error)
	Exists(path string) bool
}

// Disk is Files on the local disk; Write goes through
// yamlx.WriteFileAtomic, keeping an existing file's permissions.
var Disk Files = localFiles{}

type localFiles struct{}

// Read drops a YAML file's byte-order mark, as every YAML reader does.
func (localFiles) Read(path string) ([]byte, error) {
	raw, err := yamlx.ReadFile(path)
	return yamlx.WithoutYAMLMark(path, raw), err
}

func (localFiles) Write(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	return yamlx.WriteFileAtomic(path, data, mode)
}

func (localFiles) Open(path string) (io.ReadCloser, error) { return yamlx.Open(path) }
func (localFiles) Stat(path string) (fs.FileInfo, error)   { return os.Stat(path) }

func (localFiles) Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// ModelFolder is the folder a model is (P3): the folder holding config/
// when the projection file sits in a folder named config, else the
// projection file's own folder.
func ModelFolder(projectionFile string) string {
	dir := filepath.Dir(projectionFile)
	if filepath.Base(dir) == "config" {
		return filepath.Dir(dir)
	}
	return dir
}
