package yamlx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type destinationInUse struct{ name string }

func (e destinationInUse) Error() string { return e.name + " is already in use. Choose another name." }
func (e destinationInUse) Unwrap() error { return fs.ErrExist }

// DestinationInUse is the refusal for an occupied or reserved destination.
// It matches fs.ErrExist, so callers that choose their own names can retry.
func DestinationInUse(path string) error { return destinationInUse{filepath.Base(path)} }

// CheckDestination checks a prospective new name against both directory
// entries and paths already planned for the same action. Names differing
// only in letter case are treated as occupied so that a model can move
// between case-sensitive and case-insensitive disks. Listing the directory
// also sees names whose symbolic-link targets no longer exist. This is a
// preflight check, not a reservation: use an exclusive write to publish.
func CheckDestination(readDir func(string) ([]fs.DirEntry, error), stat func(string) (fs.FileInfo, error), path string, reserved ...string) error {
	if path == "" {
		return fs.ErrInvalid
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	dir, name := filepath.Dir(abs), filepath.Base(abs)
	for _, p := range reserved {
		if p == "" {
			continue
		}
		if q, err := filepath.Abs(p); err == nil && strings.EqualFold(name, filepath.Base(q)) && SamePath(stat, dir, filepath.Dir(q)) {
			return DestinationInUse(path)
		}
	}
	entries, err := readDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), name) {
			return DestinationInUse(path)
		}
	}
	return nil
}

// SamePath reports whether two names identify the same file. Clean absolute
// names match even if the file is missing. Stat compares actual filesystem
// identity for hard links, symbolic links, and case-insensitive disks. For a
// missing file it can still recognize an alias of the containing directory.
func SamePath(stat func(string) (fs.FileInfo, error), a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a, aerr := filepath.Abs(a)
	b, berr := filepath.Abs(b)
	if aerr != nil || berr != nil {
		return false
	}
	for {
		if a == b {
			return true
		}
		ai, aerr := stat(a)
		bi, berr := stat(b)
		if aerr == nil && berr == nil {
			return os.SameFile(ai, bi)
		}
		if filepath.Base(a) != filepath.Base(b) || filepath.Dir(a) == a || filepath.Dir(b) == b {
			return false
		}
		a, b = filepath.Dir(a), filepath.Dir(b)
	}
}
