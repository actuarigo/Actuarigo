package yamlx

import (
	"bytes"
	"errors"
	"fmt"
)

// FileSetFiles is the existing atomic file-write seam. Write must replace one
// file atomically. A set is failure-atomic, not a crash-atomic disk transaction.
type FileSetFiles interface {
	Read(string) ([]byte, error)
	Write(string, []byte) error
	Remove(string) error
	Exists(string) bool
}

type FileChange struct {
	Path string
	Data []byte
}

// WriteFileSet snapshots every destination before writing any. A failed write
// restores completed writes in reverse order, removing newly created files.
// Rollback failures are returned alongside the original error.
func WriteFileSet(files FileSetFiles, changes []FileChange) error {
	type snapshot struct {
		FileChange
		before  []byte
		existed bool
	}
	staged := make([]snapshot, 0, len(changes))
	seen := map[string]bool{}
	for _, change := range changes {
		if seen[change.Path] {
			return fmt.Errorf("duplicate file in save: %s", change.Path)
		}
		seen[change.Path] = true
		old := snapshot{FileChange: change, existed: files.Exists(change.Path)}
		if old.existed {
			var err error
			old.before, err = files.Read(change.Path)
			if err != nil {
				return err
			}
			if bytes.Equal(old.before, change.Data) {
				continue
			}
		}
		staged = append(staged, old)
	}
	for i, change := range staged {
		if err := files.Write(change.Path, change.Data); err != nil {
			errs := []error{fmt.Errorf("save %s: %w", change.Path, err)}
			for j := i - 1; j >= 0; j-- {
				old := staged[j]
				var restore error
				if old.existed {
					restore = files.Write(old.Path, old.before)
				} else {
					restore = files.Remove(old.Path)
				}
				if restore != nil {
					errs = append(errs, fmt.Errorf("restore %s: %w", old.Path, restore))
				}
			}
			return errors.Join(errs...)
		}
	}
	return nil
}
