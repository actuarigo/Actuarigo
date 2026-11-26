// Package store is the content-addressed blob store (VB01_1b): any file the
// system must keep is stored once, under the SHA-256 of its bytes, at
// <root>/blobs/<first two hex chars>/<hash>. It decides no retention: Sweep
// removes what the caller says is no longer referenced.
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Hash is the lowercase hex SHA-256 of a blob's bytes, spelled as
// run_inputs.csv spells it.
type Hash string

// Store is a blob store rooted at a folder.
type Store struct{ root string }

// Open returns the store at root, creating root/blobs if missing.
func Open(root string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(root, "blobs"), 0o755); err != nil {
		return nil, err
	}
	return &Store{root: root}, nil
}

func (s *Store) blobs() string { return filepath.Join(s.root, "blobs") }
func (s *Store) tmp() string   { return filepath.Join(s.root, "blobs", "tmp") }

func valid(h Hash) bool {
	if len(h) != 64 {
		return false
	}
	for _, c := range h {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Path is the blob's file name (it may not exist: see Has).
func (s *Store) Path(h Hash) string {
	if !valid(h) {
		return filepath.Join(s.blobs(), "invalid", string(h))
	}
	return filepath.Join(s.blobs(), string(h[:2]), string(h))
}

// Has reports whether the blob is stored.
func (s *Store) Has(h Hash) bool {
	if !valid(h) {
		return false
	}
	st, err := os.Stat(s.Path(h))
	return err == nil && st.Mode().IsRegular()
}

// Put streams r into the store and returns its hash and size. The bytes go
// to a temp file under blobs/tmp, hashed as written, and are renamed into
// place when the blob is new; a reader never sees half a blob.
func (s *Store) Put(r io.Reader) (Hash, int64, error) {
	w, commit, abort, err := yamlx.CreateAtomic(s.tmp())
	if err != nil {
		return "", 0, err
	}
	defer abort()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h), r)
	if err != nil {
		return "", 0, err
	}
	hash := Hash(hex.EncodeToString(h.Sum(nil)))
	if s.Has(hash) {
		return hash, n, nil // abort drops the temp file
	}
	p := s.Path(hash)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", 0, err
	}
	if err := commit(p); err != nil {
		// Another process may have put the same blob first (Windows refuses
		// to rename over an existing file): the blob is there, which is success.
		if s.Has(hash) {
			return hash, n, nil
		}
		return "", 0, err
	}
	return hash, n, nil
}

// PutFile stores the file at path, read through yamlx.Open.
func (s *Store) PutFile(path string) (Hash, error) {
	f, err := yamlx.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h, _, err := s.Put(f)
	return h, err
}

// Open returns the blob's bytes. The reader hashes as it reads and returns
// an error at EOF if the bytes are not the ones the hash names.
func (s *Store) Open(h Hash) (io.ReadCloser, error) {
	if !valid(h) {
		return nil, fmt.Errorf("store: %q is not a blob hash", string(h))
	}
	f, err := os.Open(s.Path(h))
	if err != nil {
		return nil, err
	}
	return &verifying{f: f, h: sha256.New(), want: h}, nil
}

type verifying struct {
	f    *os.File
	h    hash.Hash
	want Hash
}

func (v *verifying) Read(p []byte) (int, error) {
	n, err := v.f.Read(p)
	v.h.Write(p[:n])
	if err == io.EOF {
		if got := Hash(hex.EncodeToString(v.h.Sum(nil))); got != v.want {
			return n, fmt.Errorf("store: blob %s is corrupted (its bytes hash to %s)", v.want, got)
		}
	}
	return n, err
}

func (v *verifying) Close() error { return v.f.Close() }

// Sweep removes the blobs keep rejects (blobs/tmp is left alone) and returns
// how many blobs and bytes it removed.
func (s *Store) Sweep(keep func(Hash) bool) (removed int, bytes int64, err error) {
	entries, err := os.ReadDir(s.blobs())
	if err != nil {
		return 0, 0, err
	}
	for _, d := range entries {
		if !d.IsDir() || d.Name() == "tmp" {
			continue
		}
		dir := filepath.Join(s.blobs(), d.Name())
		files, err := os.ReadDir(dir)
		if err != nil {
			return removed, bytes, err
		}
		for _, e := range files {
			h := Hash(e.Name())
			if e.IsDir() || !valid(h) || keep(h) {
				continue
			}
			info, err := e.Info()
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return removed, bytes, err
			}
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				return removed, bytes, err
			}
			removed++
			if info != nil {
				bytes += info.Size()
			}
		}
	}
	return removed, bytes, nil
}
