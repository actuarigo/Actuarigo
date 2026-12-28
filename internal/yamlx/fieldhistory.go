package yamlx

// What the writers that keep a file's own text (keepsource.go,
// sequencepatch.go) share about a field's text and a list's rows.

import (
	"bytes"
	"encoding/json"

	"github.com/goccy/go-yaml/ast"
)

// gapStart is the first of the blank and comment lines directly above at.
func gapStart(lines []string, at int) int {
	for at > 0 && blankOrComment(lines[at-1]) {
		at--
	}
	return at
}

// sameYAML reports whether out says what proposed says, with the empty
// keys put back.
func sameYAML(out, proposed []byte, blanks []func(map[string]any)) bool {
	got, err := sourceValues(out)
	if err != nil {
		return false
	}
	want, err := sourceValues(proposed)
	if err != nil {
		return false
	}
	for _, put := range blanks {
		put(want)
	}
	x, err := json.Marshal(sameNumbers(got))
	if err != nil {
		return false
	}
	y, err := json.Marshal(sameNumbers(want))
	return err == nil && bytes.Equal(x, y)
}

func fieldEnd(raw []byte, f *ast.MappingValueNode, flow bool) int {
	_, end := sourceSpan(raw, f.Value)
	if flow {
		return end
	}
	end = sourceLineEnd(raw, end)
	return len(bytes.TrimRight(raw[:end], "\r\n"))
}

func namedRows(seq *ast.SequenceNode) map[string]int {
	out := map[string]int{}
	for i, n := range seq.Values {
		if _, ok := n.(*ast.MappingNode); !ok {
			continue
		}
		name := sourceName(n)
		if name == "" {
			continue
		}
		if _, ok := out[name]; ok {
			out[name] = -1
		} else {
			out[name] = i
		}
	}
	return out
}
