package yamlx

// Patch edits a YAML file's text key by key, keeping every line it does not
// change: a document saved from the GUI with one edit differs from the file
// on disk in that key's lines only, and one saved with none is the same
// bytes. Each key is a dotted path of block maps.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/lexer"
	"github.com/goccy/go-yaml/token"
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
	doc, err := parseLines([]byte(text))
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

// commentColumn returns the byte offset of the note, not a '#' inside a
// quoted scalar (or an attached '#' within plain text).
func commentColumn(line string) int {
	for _, tk := range lexer.Tokenize(line) {
		if tk.Type == token.CommentType {
			return sourceOffset([]byte(line), tk)
		}
	}
	return -1
}

// replace splices rendered lines into [start, end). Each original CRLF
// leaves its CR on the line before the split. Use the local ending for
// new lines and keep the replaced range's final terminator.
func (p *Patch) replace(start, end int, rendered []string) error {
	lines := p.t.lines
	cr := strings.HasSuffix(lines[max(0, start-1)], "\r")
	for i, line := range rendered {
		if start+i < end {
			cr = strings.HasSuffix(lines[start+i], "\r")
		}
		if i == len(rendered)-1 && end > start {
			cr = strings.HasSuffix(lines[end-1], "\r")
		}
		if cr && (i < len(rendered)-1 || end < len(lines)) && !strings.HasSuffix(line, "\r") {
			rendered[i] += "\r"
		}
	}
	return p.reparse(slices.Concat(lines[:start], rendered, lines[end:]))
}

// Set writes a key's value. render gives the text after "key:" for a key
// at the given indent: " value" for an inline value, or "\n" and indented
// lines for a block. A key the text has is rewritten in place (its leading
// comments kept, and the comment after an inline value when the new value
// is inline too); a key it does not have goes after the last of after (keys
// of the same block, in the order the document writes them) the text has,
// else at the end of its block, which is created when missing.
func (p *Patch) Set(key string, render func(indent string) string, after []string) error {
	if fe, anc, err := p.flowAncestor(key); err != nil {
		return err
	} else if fe != nil {
		// A key inside a block written on one line ({...}): an inline value
		// is written in that line, which stays one line; a block value
		// writes the block one key a line first.
		depth := strings.Count(key, ".") - strings.Count(anc, ".")
		text := render(strings.Repeat(" ", fe.col+2*depth))
		if !strings.Contains(text, "\n") {
			return p.setInFlow(fe, anc, key, &Node{Kind: ScalarNode, Raw: strings.TrimSpace(text)})
		}
		if err := p.expandFlow(fe, anc); err != nil {
			return err
		}
		return p.Set(key, render, after)
	}
	e, err := p.t.find(key)
	if err != nil {
		return err
	}
	leaf := blockKeyText(key[strings.LastIndex(key, ".")+1:])
	lines := p.t.lines
	if e != nil {
		ind := strings.Repeat(" ", e.col)
		text := ind + leaf + ":" + render(ind)
		newLines := strings.Split(text, "\n")
		old := lines[e.keyLine]
		if e.end == e.keyLine && len(newLines) == 1 {
			if col := commentColumn(old); col >= 0 {
				line := newLines[0]
				newLines[0] = line + strings.Repeat(" ", max(1, col-len(line))) + old[col:]
			}
		}
		return p.replace(e.keyLine, e.end+1, newLines)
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
	return p.replace(at, at, newLines)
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
	if col := commentColumn(s); col >= 0 {
		return s[:col]
	}
	return s
}

// Delete removes a key (with the comment lines directly above it), and the
// blocks the removal leaves empty. A key the text lacks is no change.
func (p *Patch) Delete(key string) error {
	if fe, anc, err := p.flowAncestor(key); err != nil {
		return err
	} else if fe != nil {
		return p.setInFlow(fe, anc, key, nil)
	}
	e, err := p.t.find(key)
	if err != nil || e == nil {
		return err
	}
	lines := p.t.lines
	out := slices.Concat(lines[:e.start], lines[e.end+1:])
	// At most one blank line where it was.
	if e.start > 0 && e.start < len(out) && strings.TrimSpace(out[e.start]) == "" && strings.TrimSpace(out[e.start-1]) == "" {
		drop := e.start
		if drop == len(out)-1 {
			drop-- // the last is the file's final newline, not a blank line
		}
		out = slices.Delete(out, drop, drop+1)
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

// flowAncestor is the outermost block of key's ancestors written on one
// line ({...}) as a value of a block map: its entry and dotted key; nil when
// no ancestor is.
func (p *Patch) flowAncestor(key string) (*entry, string, error) {
	parts := strings.Split(key, ".")
	for i := 1; i < len(parts); i++ {
		anc := strings.Join(parts[:i], ".")
		e, err := p.t.find(anc)
		if err != nil || e == nil {
			return nil, "", err
		}
		if n := blockNode(p.t.doc, anc); n != nil && n.Kind == MapNode && len(n.Keys) > 0 && n.KeyPos[0].Line-1 == e.keyLine && e.end == e.keyLine {
			return e, anc, nil
		}
	}
	return nil, "", nil
}

// setInFlow sets key, inside anc, a block written on one line, to v (nil
// removes it, and the blocks the removal leaves empty), rewriting that one
// line: the other values as written, the line's comment kept.
func (p *Patch) setInFlow(e *entry, anc, key string, v *Node) error {
	root := blockNode(p.t.doc, anc).Clone()
	path := []*Node{root}
	parts := strings.Split(strings.TrimPrefix(key, anc+"."), ".")
	cur := root
	for _, part := range parts[:len(parts)-1] {
		next := cur.Get(part)
		if next == nil {
			if v == nil {
				return nil // nothing to remove
			}
			next = &Node{Kind: MapNode}
			cur.Keys, cur.Values, cur.KeyPos = append(cur.Keys, part), append(cur.Values, next), append(cur.KeyPos, Pos{})
		}
		if next.Kind != MapNode {
			return fmt.Errorf("%s is not a block of keys", key)
		}
		cur = next
		path = append(path, cur)
	}
	leaf := parts[len(parts)-1]
	switch i := slices.Index(cur.Keys, leaf); {
	case v == nil && i < 0:
		return nil
	case v == nil:
		cur.Delete(leaf)
		for j := len(path) - 1; j > 0 && len(path[j].Keys) == 0; j-- {
			path[j-1].Delete(parts[j-1])
		}
		if len(root.Keys) == 0 {
			return p.Delete(anc)
		}
	case i < 0:
		cur.Keys, cur.Values, cur.KeyPos = append(cur.Keys, leaf), append(cur.Values, v), append(cur.KeyPos, Pos{})
	default:
		cur.Values[i] = v
	}
	old := p.t.lines[e.keyLine]
	m := keyAt.FindStringSubmatch(old)
	if m == nil {
		return fmt.Errorf("line %d: cannot find the key %s", e.keyLine+1, anc)
	}
	line := m[0] + " " + root.Flow()
	if col := commentColumn(old); col >= 0 {
		// The comment as far after the value as it was.
		line += old[len(strings.TrimRight(old[:col], " ")):]
	}
	return p.replace(e.keyLine, e.keyLine+1, []string{line})
}

// expandFlow writes anc, a block written on one line, one key a line: each
// value in flow style, as written; the line's comment stays on the key's.
func (p *Patch) expandFlow(e *entry, anc string) error {
	n := blockNode(p.t.doc, anc)
	old := p.t.lines[e.keyLine]
	m := keyAt.FindStringSubmatch(old)
	if m == nil {
		return fmt.Errorf("line %d: cannot find the key %s", e.keyLine+1, anc)
	}
	head := m[0]
	if col := commentColumn(old); col >= 0 {
		head += " " + old[col:]
	}
	out := []string{head}
	ind := strings.Repeat(" ", e.col+2)
	for i, k := range n.Keys {
		out = append(out, ind+blockKeyText(k)+": "+n.Values[i].Flow())
	}
	return p.replace(e.keyLine, e.keyLine+1, out)
}
