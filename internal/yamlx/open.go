package yamlx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sync/atomic"
)

// Open opens an input file for reading, as os.Open does. Every file a run
// reads (YAML, CSV or XLSX, in every package) is opened here or read by
// ReadFile: the one place a run's inputs are opened (TestForbiddenCalls
// refuses os.Open and os.ReadFile elsewhere in the engine and loaders).
func Open(path string) (*os.File, error) {
	f, err := os.Open(path)
	if err == nil {
		opened(path)
		return f, nil
	}
	return nil, &FileError{Path: path, Err: err}
}

// OpenShared opens an input for background reading while allowing other
// processes to write, rename or replace it. On Windows this explicitly adds
// delete sharing, which os.Open omits. Callers must verify that bytes read
// during concurrent writes still belong to the input they intended to read.
// It uses the same input-open tracking, and the same FileError, as Open.
func OpenShared(path string) (*os.File, error) {
	f, err := openShared(path)
	if err == nil {
		opened(path)
		return f, nil
	}
	return nil, &FileError{Path: path, Err: err}
}

// FileError is an input file that cannot be found or read: the one thing
// that stops a run (the project rules, "Nothing is required"). Its message names
// the file in plain words; it wraps the os error (errors.Is(err,
// fs.ErrNotExist) still holds).
type FileError struct {
	Path string
	Err  error
	Hint string // added in brackets: where a table moved
}

func (e *FileError) Error() string {
	if errors.Is(e.Err, fs.ErrNotExist) {
		hint := e.Hint
		if hint == "" && filepath.Separator != '\\' && windowsDrive.MatchString(e.Path) {
			hint = "its path is on a Windows computer: choose the file again"
		}
		if hint != "" {
			return "the file " + e.Path + " cannot be found (" + hint + ")"
		}
		return "the file " + e.Path + " cannot be found"
	}
	var pe *fs.PathError
	if errors.As(e.Err, &pe) {
		return "the file " + e.Path + " cannot be read: " + pe.Err.Error()
	}
	return "the file " + e.Path + " cannot be read: " + e.Err.Error()
}

// windowsDrive finds a path saved whole on Windows (C:\t.csv, C:/t.csv,
// \\server\t.csv) in one read elsewhere, where it follows the folder of the
// file that names it.
var windowsDrive = regexp.MustCompile(`(^|/)([A-Za-z]:[\\/]|\\\\)`)

func (e *FileError) Unwrap() error { return e.Err }

// ReadFile reads a whole input file, as os.ReadFile does (see Open).
func ReadFile(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err == nil {
		opened(path)
		return raw, nil
	}
	return nil, &FileError{Path: path, Err: err}
}

// openHook is the tests' watch on the seam (SetOpenHook).
var openHook atomic.Pointer[func(path string)]

func opened(path string) {
	if h := openHook.Load(); h != nil {
		(*h)(path)
	}
}

// SetOpenHook is for tests: hook is called with the path of every file
// Open, OpenShared or ReadFile opens, from any goroutine, until restore is called. A
// run's record of its inputs (internal/runner run_inputs.csv) is collected
// from what its loaders return; the tests use the hook to check that the
// record lists every file the run opened.
func SetOpenHook(hook func(path string)) (restore func()) {
	old := openHook.Swap(&hook)
	return func() { openHook.Store(old) }
}
