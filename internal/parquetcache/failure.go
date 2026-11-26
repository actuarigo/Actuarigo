package parquetcache

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ConversionError records a deterministic input failure. Remembered is true
// when this source/recipe already failed, so callers can suppress duplicate
// warnings. Fixing the source or layout changes the key and retries normally.
// The generic converter stays strict: a partial file is never a cache hit.
type ConversionError struct {
	Key        string
	Reason     string
	Remembered bool
}

func (e *ConversionError) Error() string { return "parquetcache: " + e.Reason }

type failureRecord struct{ Key, Reason string }

func rememberedFailure(path, key string) *ConversionError {
	f, err := os.Open(path + ".failure.json")
	if err != nil {
		return nil
	}
	defer f.Close()
	var record failureRecord
	d := json.NewDecoder(io.LimitReader(f, 64*1024))
	if err := d.Decode(&record); err != nil || record.Key != key || record.Reason == "" {
		return nil
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil
	}
	return &ConversionError{Key: key, Reason: record.Reason, Remembered: true}
}

func rememberFailure(root, path, key string, cause error) error {
	reason := cause.Error()
	// Keep malformed cells from making a failure marker source-sized.
	if len(reason) > 8*1024 {
		reason = reason[:8*1024] + "..."
	}
	failure := &ConversionError{Key: key, Reason: reason}
	body, err := json.Marshal(failureRecord{Key: key, Reason: reason})
	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0o755)
	}
	if err == nil {
		var w io.Writer
		var commit func(string) error
		var abort func()
		w, commit, abort, err = yamlx.CreateAtomic(filepath.Join(root, "tmp"))
		if err == nil {
			defer abort()
			_, err = w.Write(body)
			if err == nil {
				err = commit(path + ".failure.json")
			}
		}
	}
	if err != nil {
		return errors.Join(failure, fmt.Errorf("remember conversion failure: %w", err))
	}
	return failure
}
