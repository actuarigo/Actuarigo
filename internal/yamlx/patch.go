package yamlx

// Patch edits a YAML file's text key by key, keeping every line it does not
// change: a document saved from the GUI with one edit differs from the file
// on disk in that key's lines only, and one saved with none is the same
// bytes. Each key is a dotted path of block maps.

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Patch is a file's text being edited.
type Patch struct {
	t *textLines
}

// NewPatch starts editing a file's text.
func NewPatch(raw []byte) (*Patch, error) {
	p := &Patch{}
	return p, p.reparse(strings.Split(string(raw), "\n"))
}

func (p *Patch) reparse(lines []string) error {
	text := strings.Join(lines, "\n")
	doc, err := parseNode([]byte(text), "")
	if err != nil {
		return err
	}
	if doc.Kind == NullNode || doc.Kind == ScalarNode && strings.TrimSpace(text) == "" {
		doc = &Node{Kind: MapNode}
	}
	if doc.Kind != MapNode {
		return fmt.Errorf("the file is not a map of keys")
	}
	p.t = &textLines{lines: lines, doc: doc}
	return nil
}

// Bytes is the text as edited.
func (p *Patch) Bytes() []byte { return []byte(strings.Join(p.t.lines, "\n")) }

// Has reports whether the text has a key.
func (p *Patch) Has(key string) bool {
	e, err := p.t.find(key)
	return err == nil && e != nil
}

// trailingComment matches a comment after an inline value.
var trailingComment = regexp.MustCompile(`\s+#[^"']*$`)

// Set writes a key's value. render gives the text after "key:" for a key
// at the given indent: " value" for an inline value, or "\n" and indented
// lines for a block. A key the text has is rewritten in place (its leading
// comments kept, and the comment after an inline value when the new value
// is inline too); a key it does not have goes after the last of after (keys
// of the same block, in the order the document writes them) the text has,
// else at the end of its block, which is created when missing.
func (p *Patch) Set(key string, render func(indent string) string, after []string) error {
	e, err := p.t.find(key)
	if err != nil {
		return err
	}
	leaf := key[strings.LastIndex(key, ".")+1:]
	lines := p.t.lines
	if e != nil {
		ind := strings.Repeat(" ", e.col)
		text := ind + leaf + ":" + render(ind)
		newLines := strings.Split(text, "\n")
		old := lines[e.keyLine]
		if e.end == e.keyLine && len(newLines) == 1 {
			if m := trailingComment.FindStringIndex(old); m != nil {
				col := m[0] + len(old[m[0]:m[1]]) - len(strings.TrimLeft(old[m[0]:m[1]], " \t"))
				line := newLines[0]
				if len(line) < col {
					line += strings.Repeat(" ", col-len(line))
				} else {
					line += " "
				}
				newLines[0] = line + strings.TrimLeft(old[m[0]:], " \t")
			}
		}
		out := slices.Concat(lines[:e.keyLine], newLines, lines[e.end+1:])
		return p.reparse(out)
	}
	parent := ""
	if i := strings.LastIndex(key, "."); i >= 0 {
		parent = key[:i]
	}
	col, at, err := p.insertPoint(parent, after)
	if err != nil {
		return err
	}
	ind := strings.Repeat(" ", col)
	newLines := strings.Split(ind+leaf+":"+render(ind), "\n")
	if prev := strings.TrimRight(p.t.lines[max(at-1, 0)], " "); parent == "" && at > 0 && prev != "" && (prev[0] == ' ' || prev[0] == '-') {
		newLines = append([]string{""}, newLines...) // a new top-level key: a blank line before it
	}
	lines = p.t.lines
	return p.reparse(slices.Concat(lines[:at], newLines, lines[at:]))
}

// insertPoint is where a new key of a block goes: its column and the line
// to insert before. The block is created when the text lacks it.
func (p *Patch) insertPoint(parent string, after []string) (col, at int, err error) {
	var blk *Node
	limit := len(p.t.lines) - 1
	if parent == "" {
		blk = p.t.doc
	} else {
		e, err := p.t.find(parent)
		if err != nil {
			return 0, 0, err
		}
		if e == nil {
			// Create the block: a key with nothing after the colon.
			if err := p.Set(parent, func(string) string { return "" }, nil); err != nil {
				return 0, 0, err
			}
			e, err = p.t.find(parent)
			if err != nil || e == nil {
				return 0, 0, fmt.Errorf("cannot create %s", parent)
			}
			return e.col + 2, e.keyLine + 1, nil
		}
		blk = blockNode(p.t.doc, parent)
		if blk == nil || blk.Kind == NullNode || blk.Kind == MapNode && len(blk.Keys) == 0 {
			// An empty block (key: or key: {}): write its first key.
			if strings.HasSuffix(strings.TrimSpace(stripComment(p.t.lines[e.keyLine])), "{}") {
				p.t.lines[e.keyLine] = strings.Replace(p.t.lines[e.keyLine], "{}", "", 1)
				p.t.lines[e.keyLine] = strings.TrimRight(p.t.lines[e.keyLine], " ")
			}
			return e.col + 2, e.end + 1, nil
		}
		if blk.Kind != MapNode {
			return 0, 0, fmt.Errorf("%s is not a block of keys", parent)
		}
		if blk.KeyPos[0].Line-1 == e.keyLine {
			return 0, 0, fmt.Errorf("%s is written on one line ({...})", parent)
		}
		limit = e.end
	}
	es, err := p.t.entries(blk, limit)
	if err != nil {
		return 0, 0, err
	}
	if len(es) == 0 {
		return 0, len(p.t.lines), nil
	}
	col = es[0].col
	at = es[len(es)-1].end + 1
	for i := len(after) - 1; i >= 0; i-- {
		leaf := after[i][strings.LastIndex(after[i], ".")+1:]
		if j := slices.IndexFunc(es, func(e entry) bool { return e.key == leaf }); j >= 0 {
			at = es[j].end + 1
			break
		}
	}
	if parent == "" && at == len(p.t.lines) && at > 0 && p.t.lines[at-1] == "" {
		at-- // before the file's final newline
	}
	return col, at, nil
}

func stripComment(s string) string {
	if m := trailingComment.FindStringIndex(s); m != nil {
		return s[:m[0]]
	}
	return s
}

// Delete removes a key (with the comment lines directly above it), and the
// blocks the removal leaves empty. A key the text lacks is no change.
func (p *Patch) Delete(key string) error {
	e, err := p.t.find(key)
	if err != nil || e == nil {
		return err
	}
	lines := p.t.lines
	out := slices.Concat(lines[:e.start], lines[e.end+1:])
	// At most one blank line where it was.
	if e.start > 0 && e.start < len(out) && strings.TrimSpace(out[e.start]) == "" && strings.TrimSpace(out[e.start-1]) == "" {
		out = slices.Delete(out, e.start, e.start+1)
	}
	if err := p.reparse(out); err != nil {
		return err
	}
	if i := strings.LastIndex(key, "."); i >= 0 {
		parent := key[:i]
		if blk := blockNode(p.t.doc, parent); blk == nil || blk.Kind == NullNode || blk.Kind == MapNode && len(blk.Keys) == 0 {
			return p.Delete(parent)
		}
	}
	return nil
}
