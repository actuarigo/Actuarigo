package yamlx

// Upgrading a file's text to the current format version, line by line, so
// the comments and layout a user wrote are kept: RewriteMoves moves each
// old key (with the comment lines directly above it) to its new block,
// re-indented, and SetVersion writes the format_version line.

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// entry is a map entry as lines of a file: the key's line and the lines its
// value takes, plus the comment lines directly above the key.
type entry struct {
	key        string
	start, end int // 0-based lines, inclusive: the leading comments to the value's last line
	keyLine    int
	col        int // the key's column
}

// textLines is a file as lines, with its parsed tree.
type textLines struct {
	lines []string
	doc   *Node
}

// The YAML scanner can count CR and LF separately. Parse a normalized
// copy so key positions address the original lines split on LF.
func parseLines(raw []byte) (*Node, error) {
	if bytes.Contains(raw, []byte("\r\n")) {
		raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	}
	return parseNode(raw, "")
}

func indentOf(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

func blankOrComment(s string) bool {
	t := strings.TrimSpace(s)
	return t == "" || strings.HasPrefix(t, "#")
}

// entries returns a block map's entries as line ranges. limit is the last
// line (0-based, inclusive) the map can reach. A map written in flow style
// ({...} on one line) has no line ranges: an error.
func (t *textLines) entries(m *Node, limit int) ([]entry, error) {
	var out []entry
	for i, k := range m.Keys {
		kl := m.KeyPos[i].Line - 1
		if kl < 0 || kl >= len(t.lines) || kl > limit {
			return nil, fmt.Errorf("cannot locate %s at line %d", k, kl+1)
		}
		if i > 0 && kl == out[len(out)-1].keyLine {
			return nil, fmt.Errorf("line %d: a block written on one line ({...}) cannot be rewritten; write it one key a line", kl+1)
		}
		out = append(out, entry{key: k, keyLine: kl, col: indentOf(t.lines[kl])})
	}
	for i := range out {
		e := &out[i]
		// The value runs to the line before the next key's leading
		// comments, or to the end of the map, without trailing blanks or
		// comments (they belong to what follows).
		next := limit + 1
		if i+1 < len(out) {
			next = out[i+1].keyLine
		}
		end := next - 1
		for end > e.keyLine && blankOrComment(t.lines[end]) {
			end--
		}
		e.end = end
		start := e.keyLine
		prevEnd := -1
		if i > 0 {
			prevEnd = out[i-1].keyLine
		}
		for start-1 > prevEnd && strings.HasPrefix(strings.TrimSpace(t.lines[start-1]), "#") && indentOf(t.lines[start-1]) == e.col {
			start--
		}
		e.start = start
	}
	// The previous entry ends before this one's leading comments.
	for i := 0; i+1 < len(out); i++ {
		if out[i].end >= out[i+1].start {
			out[i].end = out[i+1].start - 1
			for out[i].end > out[i].keyLine && blankOrComment(t.lines[out[i].end]) {
				out[i].end--
			}
		}
	}
	return out, nil
}

// find returns the entry at a dotted key and its siblings' range limit, or
// nil when the file does not have the key.
func (t *textLines) find(key string) (*entry, error) {
	parts := strings.Split(key, ".")
	cur := t.doc
	limit := len(t.lines) - 1
	for i, p := range parts {
		if cur == nil || cur.Kind != MapNode {
			return nil, nil
		}
		es, err := t.entries(cur, limit)
		if err != nil {
			return nil, err
		}
		idx := slices.IndexFunc(es, func(e entry) bool { return e.key == p })
		if idx < 0 {
			return nil, nil
		}
		if i == len(parts)-1 {
			return &es[idx], nil
		}
		limit = es[idx].end
		cur = cur.Values[slices.Index(cur.Keys, p)]
		if cur.Kind == MapNode && len(cur.Keys) > 0 && cur.KeyPos[0].Line-1 == es[idx].keyLine {
			return nil, fmt.Errorf("line %d: %s is written on one line ({...}); write it one key a line to upgrade", es[idx].keyLine+1, strings.Join(parts[:i+1], "."))
		}
	}
	return nil, nil
}

var keyAt = regexp.MustCompile(`^(\s*)([^:#\s][^:#]*?)(\s*:)`)

// RewriteMoves rewrites a file's text so each old key of moves is at its new
// place: the key's lines (and the comment lines directly above it) are cut,
// re-indented and renamed, and put at the end of the new block, or, when the
// file has no such block yet, in a new block where the first of them was.
// It returns the new text and the moves it made ("from -> to"). A file with
// none of the old keys is returned unchanged. A rename (Move.rename) is
// made after the other moves, on the key's own line, wherever it is.
func RewriteMoves(raw []byte, moves []Move) ([]byte, []string, error) {
	var renames, rest []Move
	for _, m := range moves {
		if m.rename() {
			renames = append(renames, m)
		} else {
			rest = append(rest, m)
		}
	}
	out, made, err := rewriteMoves(raw, rest)
	if err != nil || len(renames) == 0 {
		return out, made, err
	}
	out, renamed, err := rewriteRenames(out, renames)
	return out, append(made, renamed...), err
}

// rewriteRenames renames each rename's key on its own line, in place.
func rewriteRenames(raw []byte, renames []Move) ([]byte, []string, error) {
	doc, err := parseLines(raw)
	if err != nil {
		return nil, nil, err
	}
	lines := strings.Split(string(raw), "\n")
	var made []string
	var errs []error
	for _, m := range renames {
		refs := lookupAll(doc, m.From)
		if len(refs) == 0 {
			continue
		}
		key := regexp.MustCompile(`(^|[\s{,])` + regexp.QuoteMeta(leaf(m.From)) + `(\s*:)`)
		done := map[int]bool{}
		for _, r := range refs {
			l := r.parent.KeyPos[r.i].Line - 1
			if r.parent.Get(leaf(m.To)) != nil {
				errs = append(errs, fmt.Errorf("line %d: the file has both %s and %s: keep one", l+1, leaf(m.From), leaf(m.To)))
				continue
			}
			if !done[l] {
				lines[l] = key.ReplaceAllString(lines[l], "${1}"+leaf(m.To)+"${2}")
				done[l] = true
			}
		}
		made = append(made, m.From+" -> "+m.To)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, nil, err
	}
	return []byte(strings.Join(lines, "\n")), made, nil
}

// rewriteMoves is RewriteMoves for moves that are not renames.
func rewriteMoves(raw []byte, moves []Move) ([]byte, []string, error) {
	doc, err := parseLines(raw)
	if err != nil {
		return nil, nil, err
	}
	t := &textLines{lines: strings.Split(string(raw), "\n"), doc: doc}
	type cut struct {
		m     Move
		e     entry
		lines []string
	}
	var cuts []cut
	var errs []error
	for _, m := range moves {
		e, err := t.find(m.From)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", m.From, err))
			continue
		}
		if e == nil {
			continue
		}
		if to, _ := t.find(m.To); to != nil {
			errs = append(errs, fmt.Errorf("the file has both %s and %s: keep one", m.From, m.To))
			continue
		}
		cuts = append(cuts, cut{m: m, e: *e, lines: slices.Clone(t.lines[e.start : e.end+1])})
	}
	if err := errors.Join(errs...); err != nil {
		return nil, nil, err
	}
	if len(cuts) == 0 {
		return raw, nil, nil
	}
	// Group by the new parent block, in move order.
	type group struct {
		parent string
		cuts   []cut
		first  int // the earliest cut's start line
	}
	var groups []*group
	for _, c := range cuts {
		parent := c.m.To[:max(strings.LastIndex(c.m.To, "."), 0)]
		var g *group
		for _, x := range groups {
			if x.parent == parent {
				g = x
			}
		}
		if g == nil {
			g = &group{parent: parent, first: c.e.start}
			groups = append(groups, g)
		}
		g.cuts = append(g.cuts, c)
		g.first = min(g.first, c.e.start)
	}
	// Each line of the file is kept, dropped (cut), or has text inserted
	// before or after it.
	drop := map[int]bool{}
	before := map[int][]string{}
	after := map[int][]string{}
	for _, c := range cuts {
		for i := c.e.start; i <= c.e.end; i++ {
			drop[i] = true
		}
	}
	// A block every key of which moves out goes too (left as "key:" it
	// would be null, which in a file that extends another removes the
	// base's block).
	cutKeys := map[string]bool{}
	keep := map[string]bool{} // blocks a moved key goes into stay
	for _, c := range cuts {
		cutKeys[c.m.From] = true
		parts := strings.Split(c.m.To, ".")
		for i := 1; i < len(parts); i++ {
			keep[strings.Join(parts[:i], ".")] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for key := range cutKeys {
			i := strings.LastIndex(key, ".")
			if i < 0 {
				continue
			}
			parent := key[:i]
			if cutKeys[parent] || keep[parent] {
				continue
			}
			blk := blockNode(doc, parent)
			if blk == nil || blk.Kind != MapNode {
				continue
			}
			all := true
			for _, k := range blk.Keys {
				if !cutKeys[parent+"."+k] {
					all = false
				}
			}
			if !all {
				continue
			}
			e, err := t.find(parent)
			if err != nil || e == nil {
				continue
			}
			for i := e.keyLine; i <= e.end; i++ {
				drop[i] = true
			}
			cutKeys[parent] = true
			changed = true
		}
	}
	for _, g := range groups {
		toParts := strings.Split(g.parent, ".")
		var body []string
		// Where the block goes, and its keys' column.
		var col int
		var at int
		var insertAfter bool
		existing, err := t.find(g.parent)
		if err != nil {
			return nil, nil, err
		}
		var header []string
		if g.parent != "" && existing != nil {
			blk := blockNode(doc, g.parent)
			if blk == nil || blk.Kind != MapNode || len(blk.Keys) == 0 {
				return nil, nil, fmt.Errorf("%s is not a block of keys: move its keys by hand", g.parent)
			}
			col = indentOf(t.lines[blk.KeyPos[0].Line-1])
			at, insertAfter = existing.end, true
		} else {
			// A new block where the first cut was: the deepest existing
			// parent's keys' column, then two spaces a level.
			base, have := 0, 0
			for i := len(toParts) - 1; i >= 1; i-- {
				if e, _ := t.find(strings.Join(toParts[:i], ".")); e != nil {
					if blk := blockNode(doc, strings.Join(toParts[:i], ".")); blk != nil && len(blk.Keys) > 0 {
						base, have = indentOf(t.lines[blk.KeyPos[0].Line-1]), i
					}
					break
				}
			}
			if g.parent != "" {
				for i, p := range toParts[have:] {
					header = append(header, strings.Repeat(" ", base+2*i)+p+":")
				}
				col = base + 2*len(toParts[have:])
			} else {
				col = 0
			}
			if have > 0 && !strings.HasPrefix(g.cuts[0].m.From, strings.Join(toParts[:have], ".")+".") {
				// The new block goes inside an existing one the old keys were
				// not in: at its end.
				e, _ := t.find(strings.Join(toParts[:have], "."))
				at, insertAfter = e.end, true
			} else {
				// Where the first cut at the new block's own level was; with
				// none there (every key comes from deeper down), where the
				// entry holding the first cut was when the move empties it,
				// else at the end of the parent, as the loader adds it
				// (ApplyMoves). Never inside a deeper entry: the block would
				// take that entry's later keys.
				at = -1
				for _, c := range g.cuts {
					if strings.Count(c.m.From, ".") == have && (at < 0 || c.e.start < at) {
						at = c.e.start
					}
				}
				// The entry at that level holding the first cut, when the
				// move empties it: the new block takes its place.
				for _, c := range g.cuts {
					if parts := strings.Split(c.m.From, "."); at < 0 && c.e.start == g.first && len(parts) > have+1 && cutKeys[strings.Join(parts[:have+1], ".")] {
						if e, _ := t.find(strings.Join(parts[:have+1], ".")); e != nil {
							at = e.start
						}
					}
				}
				if at < 0 {
					parent := doc
					if have > 0 {
						parent = blockNode(doc, strings.Join(toParts[:have], "."))
					}
					last := parent.Keys[len(parent.Keys)-1]
					if have > 0 {
						last = strings.Join(toParts[:have], ".") + "." + last
					}
					e, err := t.find(last)
					if err != nil || e == nil {
						return nil, nil, fmt.Errorf("%s: cannot find where to write the new block %s; move its keys by hand", last, g.parent)
					}
					at, insertAfter = e.end, true
				}
			}
		}
		body = append(body, header...)
		for _, c := range g.cuts {
			delta := col - c.e.col
			leaf := c.m.To[strings.LastIndex(c.m.To, ".")+1:]
			for j, l := range c.lines {
				if strings.TrimSpace(l) != "" {
					if delta >= 0 {
						l = strings.Repeat(" ", delta) + l
					} else {
						l = l[min(-delta, indentOf(l)):]
					}
				}
				if c.e.start+j == c.e.keyLine {
					l = keyAt.ReplaceAllString(l, "${1}"+leaf+"${3}")
				}
				body = append(body, l)
			}
		}
		if insertAfter {
			after[at] = append(after[at], body...)
		} else {
			before[at] = append(before[at], body...)
		}
	}
	var out []string
	for i, l := range t.lines {
		out = append(out, before[i]...)
		if !drop[i] {
			// A cut leaves at most one blank line where it was.
			if strings.TrimSpace(l) == "" && i > 0 && drop[i-1] && len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
				continue
			}
			out = append(out, l)
		}
		out = append(out, after[i]...)
	}
	var made []string
	for _, c := range cuts {
		made = append(made, c.m.From+" -> "+c.m.To)
	}
	return []byte(strings.Join(out, "\n")), made, nil
}

// blockNode returns the map at a dotted key, or nil.
func blockNode(doc *Node, key string) *Node {
	cur := doc
	for _, p := range strings.Split(key, ".") {
		cur = cur.Get(p)
		if cur == nil {
			return nil
		}
	}
	return cur
}

// SetVersion writes format_version: v into a file's text: it replaces the
// file's format_version line, or adds one (and a blank line) before the
// first key, after the file's header comments. It returns raw unchanged
// when the file already names v.
func SetVersion(raw []byte, v int) ([]byte, error) {
	line := fmt.Sprintf("%s: %d", FormatVersionKey, v)
	if start, end, vs, ve, ok := versionLoc(raw); ok {
		if string(raw[vs:ve]) == strconv.Itoa(v) {
			return raw, nil // the line's spacing and note are the file's own
		}
		return append(append(append([]byte(nil), raw[:start]...), line...), raw[end:]...), nil
	}
	if n := markLen(raw); n > 0 {
		// A byte-order mark stays the first thing in the file.
		out, err := SetVersion(raw[n:], v)
		return append(slices.Clone(raw[:n]), out...), err
	}
	doc, err := parseLines(raw)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(raw), "\n")
	at := len(lines)
	if doc.Kind == MapNode && len(doc.Keys) > 0 {
		at = doc.KeyPos[0].Line - 1
		// Comment lines directly above the first key belong to it.
		for at > 0 && strings.HasPrefix(strings.TrimSpace(lines[at-1]), "#") {
			at--
		}
		if at == 0 {
			at = doc.KeyPos[0].Line - 1 // the comments are the file's header
		}
	}
	// The added lines end as the file's first line does, so a file with
	// Windows (CRLF) line endings keeps them.
	cr := ""
	if strings.HasSuffix(lines[0], "\r") && len(lines) > 1 {
		cr = "\r"
	}
	blank := cr // the blank line after it; at the end, the file's last newline
	if at == len(lines) {
		blank = ""
	}
	out := append(slices.Clone(lines[:at]), line+cr, blank)
	if at == len(lines) && at > 0 && lines[at-1] == "" {
		out = append(slices.Clone(lines[:at-1]), line+cr, blank)
	}
	out = append(out, lines[at:]...)
	return []byte(strings.Join(out, "\n")), nil
}

// EntryText returns the lines of a dotted key's entry in a file's text (the
// comment lines directly above it, the key and its value), dedented to
// column 0, without a trailing newline; ok is false when the file does not
// have the key. A key inside a block written on one line ({...}) is an
// error: the caller writes its value with Node.Flow.
func EntryText(raw []byte, key string) (text string, ok bool, err error) {
	doc, err := parseLines(raw)
	if err != nil {
		return "", false, err
	}
	t := &textLines{lines: strings.Split(string(raw), "\n"), doc: doc}
	e, err := t.find(key)
	if err != nil || e == nil {
		return "", false, err
	}
	lines := slices.Clone(t.lines[e.start : e.end+1])
	for i, l := range lines {
		if indentOf(l) >= e.col {
			lines[i] = l[e.col:]
		} else {
			lines[i] = strings.TrimLeft(l, " ")
		}
	}
	return strings.Join(lines, "\n"), true, nil
}

// valueAt matches a scalar value after a colon, plain or quoted, to the end
// of the line or the next separator of a block written on one line.
var valueAt = regexp.MustCompile(`(:\s*)(["']?)([A-Za-z_][A-Za-z0-9_]*)(["']?)(\s*(?:[,}\]#]|$))`)

// RewriteEntryValues rewrites the scalar values in a dotted key's entry (the
// key's line and its value's lines, a block written on one line included)
// that are one of old's keys (any case, plain or quoted) to that key's
// value, keeping every other character and line: a value is a scalar after
// a colon, so a map's keys are kept. It returns the new text and the
// rewrites made ("old -> new"); a file without the key is returned as it is.
func RewriteEntryValues(raw []byte, key string, old map[string]string) ([]byte, []string, error) {
	doc, err := parseLines(raw)
	if err != nil {
		return nil, nil, err
	}
	t := &textLines{lines: strings.Split(string(raw), "\n"), doc: doc}
	e, err := t.find(key)
	if err != nil || e == nil {
		return raw, nil, err
	}
	var made []string
	for i := e.keyLine; i <= e.end; i++ {
		t.lines[i] = valueAt.ReplaceAllStringFunc(t.lines[i], func(m string) string {
			g := valueAt.FindStringSubmatch(m)
			to, ok := old[strings.ToLower(g[3])]
			if !ok || g[2] != g[4] {
				return m
			}
			made = append(made, g[3]+" -> "+to)
			return g[1] + g[2] + to + g[4] + g[5]
		})
	}
	if len(made) == 0 {
		return raw, nil, nil
	}
	return []byte(strings.Join(t.lines, "\n")), made, nil
}

// Flow writes a value in flow style, one line: {k: v, ...}, [a, b], a
// number as written, a string plain when it reads back as the same string,
// else double-quoted.
func (n *Node) Flow() string {
	switch n.Kind {
	case MapNode:
		parts := make([]string, len(n.Keys))
		for i, k := range n.Keys {
			parts[i] = keyText(k) + ": " + n.Values[i].Flow()
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case SeqNode:
		parts := make([]string, len(n.Items))
		for i, it := range n.Items {
			parts[i] = it.Flow()
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case NullNode:
		return "null"
	}
	if !n.IsStr {
		return n.Raw
	}
	return TextScalar(n.Str)
}

// ParseText parses a file's text into its tree (source names it in errors).
func ParseText(raw []byte, source string) (*Node, error) {
	return parseNode(WithoutMark(raw), source)
}
