package yamlx

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
)

// User files are written atomically (the project rules, Conventions): a saved YAML,
// a run file, an upgraded file. An archtest forbids os.WriteFile and
// os.Create in internal/gui, internal/runner, internal/upgrade and cmd/
// outside this and the runner's output files (createOutput).

// failAfterTemp makes WriteFileAtomic fail after writing its temp file
// (SetWriteFailureForTest).
var failAfterTemp atomic.Bool

// errInjected is the failure SetWriteFailureForTest injects.
var errInjected = errors.New("injected write failure (SetWriteFailureForTest)")

// WriteFileAtomic writes data to path through a temp file in the same
// folder: write, sync, close, then rename over path, which replaces an
// existing file on every system. On an error the temp file is removed and
// the file at path is as it was. The file gets perm (an existing file's
// permissions are the caller's to pass).
//
// A path that is a symbolic link is written through it: the file it links
// to is replaced, the same way, and the link is kept, so a file shared by
// a link is changed for everything that reads it, never split off into a
// separate copy at the link's name.
//
// A YAML file that starts with a byte-order mark keeps it (KeepMark): the
// readers drop it, so data comes without one.
func WriteFileAtomic(path string, data []byte, perm fs.FileMode) error {
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		target, err := filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		path = target
	}
	return writeFileAtomic(path, KeepMark(path, data), perm, os.Rename)
}

// WriteNewFileAtomic is WriteFileAtomic for creation only. It never
// replaces an existing destination, even if one appears during the write.
func WriteNewFileAtomic(path string, data []byte, perm fs.FileMode) error {
	return writeFileAtomic(path, data, perm, PublishNewFile)
}

func writeFileAtomic(path string, data []byte, perm fs.FileMode, publish func(string, string) error) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(tmp)
		}
	}()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if failAfterTemp.Load() {
		return errInjected
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Chmod(tmp, perm); err != nil {
		return err
	}
	return publish(tmp, path)
}

// PublishNewFile publishes a closed temp file at path without replacing an
// existing name. The two names must be on the same filesystem. An exclusive
// link publishes the whole file at once, then the temporary name is removed.
// On failure, tmp still belongs to the caller.
func PublishNewFile(tmp, path string) error {
	if err := CheckDestination(os.ReadDir, os.Stat, path); err != nil {
		return err
	}
	if err := os.Link(tmp, path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return DestinationInUse(path)
		}
		return err
	}
	os.Remove(tmp)
	return nil
}

// SetWriteFailureForTest makes WriteFileAtomic fail after it has written
// its temp file, as a full disk or a crash would; it returns a function that
// turns it off. For tests only.
func SetWriteFailureForTest() (restore func()) {
	failAfterTemp.Store(true)
	return func() { failAfterTemp.Store(false) }
}

// CreateAtomic starts a streamed atomic write: the bytes go to a temp file
// in tmpDir (created if missing), then commit(path) syncs, closes and
// renames it to path, which must be on the same file system. abort drops
// the temp file; it is safe to call after commit. WriteFileAtomic is the
// whole-slice form; this is the form for files too large to hold in memory
// (the content-addressed store, internal/store).
func CreateAtomic(tmpDir string) (w io.Writer, commit func(path string) error, abort func(), err error) {
	if err = os.MkdirAll(tmpDir, 0o755); err != nil {
		return nil, nil, nil, err
	}
	f, err := os.CreateTemp(tmpDir, "*.tmp")
	if err != nil {
		return nil, nil, nil, err
	}
	tmp := f.Name()
	done := false
	abort = func() {
		if !done {
			done = true
			f.Close()
			os.Remove(tmp)
		}
	}
	commit = func(path string) error {
		if done {
			return errors.New("yamlx.CreateAtomic: already committed or aborted")
		}
		if err := f.Sync(); err != nil {
			abort()
			return err
		}
		if err := f.Close(); err != nil {
			done = true
			os.Remove(tmp)
			return err
		}
		done = true
		if err := os.Chmod(tmp, 0o644); err != nil {
			os.Remove(tmp)
			return err
		}
		if err := os.Rename(tmp, path); err != nil {
			os.Remove(tmp)
			return err
		}
		return nil
	}
	return f, commit, abort, nil
}
