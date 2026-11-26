package yamlx

import (
	"bytes"
	"fmt"
	"io"
)

// ReadYAML reads a YAML input file, refusing one over MaxYAMLBytes (it
// reads no more than that) or nested deeper than MaxYAMLDepth (checkDepth),
// before any parser sees it. Load, LoadExtends and ParseFile read through it.
func ReadYAML(path string) ([]byte, error) {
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

// CheckYAML applies the same pre-parser size and nesting limits to bytes
// supplied by a caller's filesystem seam.
func CheckYAML(raw []byte, path string) error {
	if len(raw) > MaxYAMLBytes {
		return fmt.Errorf("%s: %w", path, OverLimit("size", "more than "+fmt.Sprint(MaxYAMLBytes>>20)+" MB", fmt.Sprint(MaxYAMLBytes>>20)+" MB", "a YAML input is settings, not data: put large tables in CSV files"))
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
