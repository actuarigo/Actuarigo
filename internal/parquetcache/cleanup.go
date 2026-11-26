package parquetcache

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TempMaxAge is the startup cleanup's grace period. Recent files may belong to
// another process using the same cache and are left alone.
const TempMaxAge = 24 * time.Hour

// SweepTemp removes regular source-* and *.tmp files last modified before
// before from this cache's tmp directory. It does not follow symlinks or touch
// completed artifacts, failure records, subdirectories or unrelated files.
// Services run it once at startup, before their conversions begin. Standalone
// Build callers can run it at their own startup too.
func SweepTemp(root string, before time.Time) (int, error) {
	if root == "" {
		return 0, errors.New("parquetcache: cache root is required")
	}
	dir := filepath.Join(root, "tmp")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var removed int
	var errs []error
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "source-") && !strings.HasSuffix(entry.Name(), ".tmp") {
			continue
		}
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !info.Mode().IsRegular() || !info.ModTime().Before(before) {
			continue
		}
		err = os.Remove(filepath.Join(dir, entry.Name()))
		if err == nil {
			removed++
		} else if !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return removed, errors.Join(errs...)
}
