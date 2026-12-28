// Package yamlx reads the YAML input files strictly, the same way for every
// loader: unknown keys are errors (with their line numbers), a missing
// required key has one standard error, and paths in a file are relative to
// that file.
package yamlx

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/goccy/go-yaml"
)

// File is a YAML file as read from disk.
type File struct {
	Path   string
	Raw    []byte // its text, without a byte-order mark
	SHA256 string // hex SHA-256 of the file's bytes, recorded with results
}

// Load reads the YAML file at path and decodes it strictly into v (see
// Decode). A file with an extends key is an error: only the loaders that
// opt in (LoadExtends) read it.
func Load(path string, v any) (File, error) {
	raw, err := ReadYAMLBytes(path)
	if err != nil {
		return File{}, err
	}
	return Parse(raw, path, v)
}

// Parse is Load on a file's bytes: source names it in errors (a path, or
// what the bytes are).
func Parse(raw []byte, path string, v any) (File, error) {
	sum := sha256.Sum256(raw)
	raw = WithoutMark(raw)
	f := File{Path: path, Raw: raw, SHA256: hex.EncodeToString(sum[:])}
	if HasExtends(raw) {
		return File{}, fmt.Errorf("%s: %q is not supported for this kind of file (only liability assumptions, projection settings, financials, reinsurance, new business plan, portfolio assumptions and strategy files can extend another)", path, ExtendsKey)
	}
	if err := CheckFinite(raw, path); err != nil {
		return File{}, err
	}
	if bytes.Contains(raw, []byte(TimesKey)) || bytes.Contains(raw, []byte(PlusKey)) {
		if tree, err := parseNode(raw, path); err == nil {
			if err := checkNoOperators(tree); err != nil {
				return File{}, err
			}
		}
	}
	body, _, err := stripVersion(raw)
	if err != nil {
		return File{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := Decode(body, v); err != nil {
		var kt *KeyTypeError
		first := fmt.Errorf("%s: %w", path, err)
		if errors.As(err, &kt) {
			first = kt.at(path, kt.Line)
		}
		// Every key in error at once (Node.Decode); the first as the
		// decoder reports it when it is the only one.
		tree, perr := parseNode(body, path)
		if perr != nil {
			return File{}, first
		}
		all := tree.Decode(v)
		var de *DecodeErrors
		if !errors.As(all, &de) {
			return File{}, first
		}
		if len(de.Errs) == 1 {
			de.Errs[0] = first
		}
		if de.Complete {
			return f, de // v holds the file less the keys in error
		}
		return File{}, de
	}
	return f, nil
}

// Decode decodes raw into v. Unknown keys are errors, and decoding errors
// give the line and column. A value of the wrong form is a KeyTypeError,
// naming its key path in the file and what the key takes. No document at
// all (an empty file, comments only) decodes as every key blank.
func Decode(raw []byte, v any, opts ...yaml.DecodeOption) error {
	err := normalizedDecode(raw, v, append(opts, yaml.DisallowUnknownField())...)
	if errors.Is(err, io.EOF) {
		// No document: an empty file, comments only, or format_version
		// alone (stripped before this): every key blank, v as it was.
		return nil
	}
	if kt := keyTypeError(raw, err); kt != nil {
		return kt
	}
	if err == nil {
		// The decoder drops a fraction at a whole-number field, and reads a
		// blank in a list of numbers as 0.
		return checkNumbers(raw, v)
	}
	return err
}

// Missing is the error for a missing required key, with an optional hint:
//
//	missing required key "x"
//	missing required key "x" (use [] for none)
func Missing(key string, hint ...string) error {
	return &MissingError{Key: key, Hint: strings.Join(hint, "; ")}
}

// MissingError is a missing required key (Missing).
type MissingError struct {
	Key, Hint string
}

func (e *MissingError) Error() string {
	if e.Hint != "" {
		return fmt.Sprintf("missing required key %q (%s)", e.Key, e.Hint)
	}
	return fmt.Sprintf("missing required key %q", e.Key)
}

// Rel resolves a path given in the YAML file base: relative to the file's
// folder, or as is when it is absolute or empty.
func Rel(base, path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return joinSaved(filepath.Dir(base), path)
}

// Resolve reads a path as written in a file in the folder dir: relative to
// dir, cleaned; empty and "none" (no file) are kept as they are. RelTo is
// its inverse.
func Resolve(dir, value string) string {
	if value == "" || value == "none" {
		return value
	}
	if filepath.IsAbs(value) {
		return filepath.Clean(value)
	}
	return joinSaved(dir, value)
}

// joinSaved joins a relative path as a file writes it to the folder it is
// relative to: the one place a saved path becomes a file's path (Rel,
// Resolve, extends). On Windows \ and / both separate folders, and 0.3.0
// saved some paths there with \ (from_table: sub\t.csv). Elsewhere \ is a
// letter of a file's name, so such a path is read twice: as written, when a
// file has that very name, else with each \ a separator. Only a path holding
// a \ costs the look at the disk, once each time it is resolved (a file's
// load, never a policy). A path written whole for Windows (C:\t.csv,
// \\server\t.csv) is not relative and is left as it is.
func joinSaved(dir, path string) string {
	written := filepath.Join(dir, path)
	if filepath.Separator == '\\' || !strings.Contains(path, `\`) || windowsWhole.MatchString(path) {
		return written
	}
	if _, err := os.Lstat(written); err == nil {
		return written
	}
	return filepath.Join(dir, strings.ReplaceAll(path, `\`, "/"))
}

// windowsWhole finds a Windows drive or server path, at the start or after
// the folders extends put before it.
var windowsWhole = regexp.MustCompile(`(^|/)([A-Za-z]:|\\\\)`)

// RelTo writes path as a file in the folder dir writes it: relative to dir,
// with forward slashes, so the file keeps working when the folder moves.
// Empty and "none" are kept, and so is a path that cannot be made relative
// (one absolute and the other not, or another volume). Resolve is its
// inverse.
func RelTo(dir, path string) string {
	if path == "" || path == "none" || filepath.IsAbs(path) != filepath.IsAbs(dir) {
		return filepath.ToSlash(path)
	}
	if r, err := filepath.Rel(dir, path); err == nil {
		return filepath.ToSlash(r)
	}
	return filepath.ToSlash(path)
}

// KV is one entry of an OrderedMap.
type KV struct {
	Key, Value string
}

// OrderedMap is a mapping of strings to strings, in the order written.
type OrderedMap []KV

// UnmarshalYAML reads a mapping whose values are strings.
func (m *OrderedMap) UnmarshalYAML(raw []byte) error {
	var ms yaml.MapSlice
	if err := Decode(raw, &ms, yaml.UseOrderedMap()); err != nil {
		return err
	}
	out := OrderedMap{}
	for _, it := range ms {
		v, ok := it.Value.(string)
		if !ok && it.Value != nil {
			return fmt.Errorf("%v: expected a file path, got %v", it.Key, it.Value)
		}
		out = append(out, KV{Key: fmt.Sprint(it.Key), Value: v})
	}
	*m = out
	return nil
}
