package yamlx

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/goccy/go-yaml"
)

// ReadYAML reads a YAML input file, refusing one over MaxYAMLBytes (it
// reads no more than that) or nested deeper than MaxYAMLDepth (checkDepth),
// before any parser sees it. Its text is without the UTF-8 byte-order mark a
// file saved by Windows Notepad can start with (WithoutMark).
func ReadYAML(path string) ([]byte, error) {
	raw, err := ReadYAMLBytes(path)
	return WithoutMark(raw), err
}

// ReadYAMLBytes is ReadYAML with the byte-order mark kept: the file's own
// bytes, for a caller that hashes them or hands them to Parse, which does.
func ReadYAMLBytes(path string) ([]byte, error) {
	f, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, MaxYAMLBytes+1))
	if err != nil {
		return nil, err
	}
	if err := CheckYAML(raw, path); err != nil {
		return nil, err
	}
	return raw, nil
}

// WithoutMark is a YAML file's bytes without a leading UTF-8 byte-order
// mark, which the YAML parser would read as part of the first key.
func WithoutMark(raw []byte) []byte { return bytes.TrimPrefix(raw, []byte(bom)) }

// Unmarshal is the YAML library's Unmarshal of a file's bytes, a leading
// byte-order mark dropped. Every package decodes through it, NewDecoder or
// the strict loaders (TestForbiddenCalls), so no reader can forget the mark.
func Unmarshal(raw []byte, v any, opts ...yaml.DecodeOption) error {
	return yaml.UnmarshalWithOptions(WithoutMark(raw), v, opts...)
}

// NewDecoder is the library's NewDecoder on a file's bytes, as Unmarshal.
func NewDecoder(raw []byte, opts ...yaml.DecodeOption) *yaml.Decoder {
	return yaml.NewDecoder(bytes.NewReader(WithoutMark(raw)), opts...)
}

// WithoutYAMLMark is WithoutMark for a file named as YAML (.yaml, .yml),
// and any other file's bytes as they are: for a reader of both.
func WithoutYAMLMark(path string, raw []byte) []byte {
	if !namedYAML(path) {
		return raw
	}
	return WithoutMark(raw)
}

func namedYAML(path string) bool {
	e := strings.ToLower(filepath.Ext(path))
	return e == ".yaml" || e == ".yml"
}

// KeepMark is data to be written over the file at path: with a byte-order
// mark first when that file is YAML and starts with one, so that a save
// changes nothing the user did not (WriteFileAtomic).
func KeepMark(path string, data []byte) []byte {
	if !namedYAML(path) || bytes.HasPrefix(data, []byte(bom)) {
		return data
	}
	f, err := os.Open(path)
	if err != nil {
		return data
	}
	defer f.Close()
	head := make([]byte, len(bom))
	if _, err := io.ReadFull(f, head); err != nil || string(head) != bom {
		return data
	}
	return append(head, data...)
}

// CheckEncoding refuses a file that starts with a UTF-16 or UTF-32
// byte-order mark, which no YAML message would explain. The message names no
// encoding but the one wanted: UTF-32's mark starts with UTF-16's. (Such a
// file without a mark is left to the parser.)
func CheckEncoding(raw []byte, path string) error {
	if bytes.HasPrefix(raw, []byte("\xff\xfe")) || bytes.HasPrefix(raw, []byte("\xfe\xff")) || bytes.HasPrefix(raw, []byte("\x00\x00\xfe\xff")) {
		return fmt.Errorf("%s: This file is not saved as UTF-8 text. Open it in a text editor and save it with the encoding UTF-8", path)
	}
	return nil
}

// CheckYAML applies the same pre-parser encoding, size and nesting checks to
// bytes supplied by a caller's filesystem seam.
func CheckYAML(raw []byte, path string) error {
	if len(raw) > MaxYAMLBytes {
		return fmt.Errorf("%s: %w", path, OverLimit("size", "more than "+fmt.Sprint(MaxYAMLBytes>>20)+" MB", fmt.Sprint(MaxYAMLBytes>>20)+" MB", "a YAML input is settings, not data: put large tables in CSV files"))
	}
	if err := CheckEncoding(raw, path); err != nil {
		return err
	}
	return checkDepth(raw, path)
}

// checkDepth refuses YAML nested deeper than MaxYAMLDepth, from a scan of the
// text that needs no parser: block nesting by indentation (and "- " items
// opening a level each), plus flow brackets [ and { open outside quotes and
// comments. It is conservative (a block scalar's indented text counts), and
// at 64 levels that is fine; it is linear in the file, so a hostile file of
// thousands of levels fails at once.
func checkDepth(raw []byte, path string) error {
	var indents []int // the open block levels' indentation
	flow := 0
	for n, line := range bytes.Split(raw, []byte("\n")) {
		ind := 0
		for ind < len(line) && line[ind] == ' ' {
			ind++
		}
		rest := line[ind:]
		if flow == 0 && (len(bytes.TrimSpace(rest)) == 0 || rest[0] == '#') {
			continue
		}
		if flow == 0 {
			for len(indents) > 0 && indents[len(indents)-1] >= ind {
				indents = indents[:len(indents)-1]
			}
			indents = append(indents, ind)
			for len(rest) >= 2 && rest[0] == '-' && (rest[1] == ' ' || rest[1] == '\t') { // "- - x" opens a level per dash
				ind += 2
				rest = rest[2:]
				for len(rest) > 0 && rest[0] == ' ' {
					ind++
					rest = rest[1:]
				}
				indents = append(indents, ind)
			}
		}
		var quote byte
		for i, c := range rest {
			switch {
			case quote != 0:
				if c == quote {
					quote = 0
				}
			case c == '"' || c == '\'':
				quote = c
			case c == '#' && (i == 0 || rest[i-1] == ' '):
				goto next
			case c == '[' || c == '{':
				flow++
			case c == ']' || c == '}':
				flow = max(flow-1, 0)
			}
			if len(indents)+flow > MaxYAMLDepth {
				return fmt.Errorf("%s:%d: %w", path, n+1, OverLimit("nesting", fmt.Sprintf("more than %d levels", MaxYAMLDepth), MaxYAMLDepth, "flatten the file"))
			}
		}
	next:
		if len(indents)+flow > MaxYAMLDepth {
			return fmt.Errorf("%s:%d: %w", path, n+1, OverLimit("nesting", fmt.Sprintf("more than %d levels", MaxYAMLDepth), MaxYAMLDepth, "flatten the file"))
		}
	}
	return nil
}
