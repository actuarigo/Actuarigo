package yamlx

import (
	"bytes"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
	"github.com/goccy/go-yaml/token"
)

// PatchNamedSequence reconciles a top-level named sequence with rendered values.
// Existing items and fields are copied from source, not re-emitted. Only changed
// values, removed entries, and added fields/items acquire new text. Comments and
// whitespace outside those edits remain byte-identical, including flow lists.
func PatchNamedSequence(before, rendered []byte, key string) ([]byte, error) {
	old, err := sequenceMap(before)
	if err != nil {
		return nil, err
	}
	next, err := sequenceMap(rendered)
	if err != nil {
		return nil, err
	}
	a, b := sequenceField(old, key), sequenceField(next, key)
	if a == nil || b == nil {
		return nil, fmt.Errorf("missing sequence %s", key)
	}
	edits, err := sourceReconcile(before, rendered, a.Value, b.Value, sourceComparison(before, rendered))
	if err != nil {
		return nil, err
	}
	out := sameLineEnds(before, applySourceEdits(before, edits))
	// Verify splicing itself, independently of the emitter, before any file write.
	var got, want any
	if err := yaml.Unmarshal(out, &got); err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(before, &want); err != nil {
		return nil, err
	}
	var desired map[string]any
	if err := yaml.Unmarshal(rendered, &desired); err != nil {
		return nil, err
	}
	root, ok := want.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("expected YAML map")
	}
	root[key] = desired[key]
	if !reflect.DeepEqual(sameNumbers(got), sameNumbers(root)) {
		return nil, fmt.Errorf("sequence patch changed unrelated values")
	}
	return out, nil
}

// PatchSourceValues keeps source formatting while applying rendered map values.
// It shares the same source splices as named sequence edits.
func PatchSourceValues(before, rendered []byte) ([]byte, error) {
	a, err := sequenceMap(before)
	if err != nil {
		return nil, err
	}
	b, err := sequenceMap(rendered)
	if err != nil {
		return nil, err
	}
	edits, err := sourceReconcile(before, rendered, a, b, sourceComparison(before, rendered))
	if err != nil {
		return nil, err
	}
	out := sameLineEnds(before, applySourceEdits(before, edits))
	var got, want any
	if err := yaml.Unmarshal(out, &got); err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(rendered, &want); err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(sameNumbers(got), sameNumbers(want)) {
		return nil, fmt.Errorf("source patch changed values")
	}
	return out, nil
}
func sourceInline(n ast.Node) string {
	var value any
	if Decode([]byte(n.String()), &value) != nil {
		return n.String()
	}
	raw, err := MarshalText(value, yaml.Flow(true))
	if err != nil {
		return n.String()
	}
	return strings.TrimSpace(string(raw))
}
func sequenceMap(raw []byte) (*ast.MappingNode, error) {
	// Parse line endings consistently while retaining raw bytes for every splice.
	// The parser's CRLF token line numbers drift after comments/quoted scalars.
	// Comments stay in raw spans; attaching them to alias-name nodes would
	// make DecodeFromNode mistake the annotation for part of the anchor name.
	f, err := parser.ParseBytes(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), 0)
	if err != nil {
		return nil, err
	}
	if len(f.Docs) != 1 {
		return nil, fmt.Errorf("expected one YAML document")
	}
	m, ok := f.Docs[0].Body.(*ast.MappingNode)
	if !ok {
		return nil, fmt.Errorf("expected YAML map")
	}
	return m, nil
}
func sequenceField(m *ast.MappingNode, key string) *ast.MappingValueNode {
	for _, v := range m.Values {
		if v.Key.GetToken().Value == key {
			return v
		}
	}
	return nil
}

type sourceEdit struct {
	start, end int
	text       string
}

func applySourceEdits(raw []byte, edits []sourceEdit) []byte {
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].start > edits[j].start })
	out := append([]byte(nil), raw...)
	for _, e := range edits {
		out = append(append(append([]byte(nil), out[:e.start]...), e.text...), out[e.end:]...)
	}
	return out
}
func sourceOffset(raw []byte, t *token.Token) int {
	line, col, at := 1, 1, 0
	for at < len(raw) && line < t.Position.Line {
		if raw[at] == '\n' {
			line++
		}
		at++
	}
	for at < len(raw) && col < t.Position.Column {
		_, size := utf8.DecodeRune(raw[at:])
		at += size
		col++
	}
	return at
}

func sourceSpan(raw []byte, n ast.Node) (int, int) {
	start := sourceOffset(raw, n.GetToken())
	switch v := n.(type) {
	case *ast.AnchorNode:
		_, end := sourceSpan(raw, v.Value)
		return start, end
	case *ast.AliasNode:
		_, end := sourceSpan(raw, v.Value)
		return start, end
	case *ast.LiteralNode:
		// Literal/folded content is part of its item even when it is the last
		// field. Never leave the body behind when that entry is deleted.
		at := sourceLineEnd(raw, start)
		bodyIndent := -1
		header := raw[sourceLineStart(raw, start):start]
		parentIndent := len(header) - len(bytes.TrimLeft(header, " "))
		end := start + len(v.Start.Value)
		for at < len(raw) {
			lineEnd := sourceLineEnd(raw, at)
			line := strings.TrimRight(string(raw[at:lineEnd]), "\r\n")
			if strings.TrimSpace(line) == "" {
				at = lineEnd
				continue
			}
			indent := len(line) - len(strings.TrimLeft(line, " "))
			if bodyIndent < 0 {
				if indent <= parentIndent {
					break
				}
				bodyIndent = indent
			}
			if indent < bodyIndent {
				break
			}
			end = at + len(line)
			at = lineEnd
		}
		return start, end

	case *ast.MappingNode:
		if v.IsFlowStyle {
			return sourceOffset(raw, v.Start), sourceOffset(raw, v.End) + 1
		}
		if len(v.Values) > 0 {
			start = sourceOffset(raw, v.Values[0].Key.GetToken())
		}
		end := start
		for _, field := range v.Values {
			_, e := sourceSpan(raw, field.Value)
			if e > end {
				end = e
			}
		}
		return start, end
	case *ast.SequenceNode:
		if v.IsFlowStyle {
			return sourceOffset(raw, v.Start), sourceOffset(raw, v.End) + 1
		}
		end := start
		for _, item := range v.Values {
			_, e := sourceSpan(raw, item)
			if e > end {
				end = e
			}
		}
		return start, end
	}
	// Plain tokens already contain their full scalar spelling, including
	// commas in block scalars. Quoted scalars are scanned below for escapes.
	if text := n.GetToken().Value; text != "" && start < len(raw) && raw[start] != '\'' && raw[start] != '"' && bytes.HasPrefix(raw[start:], []byte(text)) {
		return start, start + len(text)
	}
	at := start
	if at < len(raw) && (raw[at] == '\'' || raw[at] == '"') {
		quote := raw[at]
		at++
		for at < len(raw) {
			if raw[at] == quote {
				at++
				if quote == '\'' && at < len(raw) && raw[at] == quote {
					at++
					continue
				}
				break
			}
			if quote == '"' && raw[at] == '\\' {
				at++
			}
			at++
		}
		return start, at
	}
	for at < len(raw) && !strings.ContainsRune(",]}\r\n", rune(raw[at])) {
		if raw[at] == '#' && (at == start || raw[at-1] == ' ' || raw[at-1] == '\t') {
			break
		}
		at++
	}
	for at > start && (raw[at-1] == ' ' || raw[at-1] == '\t') {
		at--
	}
	return start, at
}

// Decode the existing AST with its complete document context. Re-parsing a
// node's rendered String loses cross-row anchors and literal terminal newlines.
// Each decoder initializes once, then serves the recursive value comparisons.
func sourceComparison(before, rendered []byte) func(ast.Node, ast.Node) bool {
	old, next := yaml.NewDecoder(bytes.NewReader(before)), yaml.NewDecoder(bytes.NewReader(rendered))
	return func(a, b ast.Node) bool {
		var x, y any
		return old.DecodeFromNode(a, &x) == nil && next.DecodeFromNode(b, &y) == nil && reflect.DeepEqual(sameNumbers(x), sameNumbers(y))
	}
}

// sameNumbers is a decoded value with every number a float64, so that a
// number the file writes 1.0 and an emitter 1 compare equal: the file's
// spelling is kept where the value is the same.
func sameNumbers(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = sameNumbers(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = sameNumbers(e)
		}
		return out
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case uint64:
		return float64(x)
	case float32:
		return float64(x)
	}
	return v
}

func sourceReconcile(oldRaw, newRaw []byte, old, next ast.Node, equal func(ast.Node, ast.Node) bool) ([]sourceEdit, error) {
	if equal(old, next) {
		return nil, nil
	}
	if a, ok := old.(*ast.MappingNode); ok {
		if b, ok := next.(*ast.MappingNode); ok {
			return reconcileSourceMap(oldRaw, newRaw, a, b, equal)
		}
	}
	if a, ok := old.(*ast.SequenceNode); ok {
		if b, ok := next.(*ast.SequenceNode); ok {
			return reconcileSourceSequence(oldRaw, newRaw, a, b, equal)
		}
	}
	s, e := sourceSpan(oldRaw, old)
	return []sourceEdit{{s, e, sourceInline(next)}}, nil
}

// kindSwap writes a field of a block map whose value changes kind (a
// number, a map such as a column's or a table's read, a list of maps such
// as rules, a list of numbers), so that putting the earlier value back
// gives the file as it was. The value written takes its form from the
// value it replaces: on the key's line where that one was (a number, a
// flow list or map), as a block below the key where that one was one, at
// that block's own indentation whatever the file's other values use (a
// number replacing a block stands below its key, at the block's column).
// The file's other block lists of the kind (the item's first, then the
// file's) give only what the value replaced cannot: a list's items' form
// (rules as {...} or as key: value lines), the indentation of a block
// below an empty key, and a list at the key's own column where a map or a
// number had to stand 2 in. The key line's note (# ...) stays on the key's
// line through every change, and an empty value (key:) put back over a
// block is written empty.
func kindSwap(raw, nextRaw []byte, a *ast.MappingNode, field, other *ast.MappingValueNode) (sourceEdit, bool) {
	if a.IsFlowStyle {
		return sourceEdit{}, false
	}
	old, next := field.Value, other.Value
	ko, kn := valueKind(old), valueKind(next)
	if scalarKind(ko) == scalarKind(kn) {
		return sourceEdit{}, false
	}
	kt := field.Key.GetToken()
	colon := sourceOffset(raw, kt) + len(kt.Value)
	for colon < len(raw) && raw[colon] != ':' {
		colon++
	}
	colon++
	keyEnd := lineEndNoBreak(raw, colon)
	keyCol := sourceOffset(raw, kt) - sourceLineStart(raw, sourceOffset(raw, kt))
	// Where the old value stands, and the key line's note.
	var oldEnd int
	oldBlock, empty := false, false
	if ko == "null" && strings.TrimSpace(noteless(string(raw[colon:keyEnd]))) == "" {
		oldBlock, empty, oldEnd = true, true, keyEnd
	} else {
		var oldStart int
		oldStart, oldEnd = sourceSpan(raw, old)
		oldBlock = oldStart > keyEnd
	}
	tail := ""
	if oldBlock {
		tail = keyNote(string(raw[colon:keyEnd]))
	} else {
		tail = keyNote(string(raw[oldEnd:lineEndNoBreak(raw, oldEnd)]))
	}
	// The note at the end of a block's last line (# ...) stays at the end
	// of the last line written in its place.
	lastNote := ""
	if oldBlock && !empty {
		lastNote = keyNote(string(raw[oldEnd:lineEndNoBreak(raw, oldEnd)]))
	}
	editEnd := sourceLineEnd(raw, oldEnd)
	if empty {
		editEnd = sourceLineEnd(raw, keyEnd)
	}
	nl := editEnd > 0 && raw[editEnd-1] == '\n'
	finish := func(text string) (sourceEdit, bool) {
		if nl {
			text += "\n"
		}
		return sourceEdit{colon, editEnd, text}, true
	}
	style, styled := fileStyle(raw, a, field, kn)
	// The column a block below the key starts at: the old value's where it
	// stood below the key (its own indentation, whatever the file's other
	// values use), else the file's for the kind, else 2 in.
	col := keyCol + 2
	if empty && styled {
		col = keyCol + style.offset
	}
	if oldBlock && !empty {
		at, _ := sourceSpan(raw, old)
		col = at - sourceLineStart(raw, at)
		if k := firstKeyToken(old); k != nil && !isFlowMap(old) {
			at := sourceOffset(raw, k)
			col = at - sourceLineStart(raw, at)
		}
	}
	if kn == "scalar" || kn == "null" {
		v := sourceInline(next)
		switch {
		case kn == "null" && (oldBlock || emptyNulls(raw)):
			return finish(tail)
		case oldBlock && !empty: // below the key, where the block stood: rules put back over it are a block again
			if col <= keyCol {
				col = keyCol + 2
			}
			return finish(tail + "\n" + strings.Repeat(" ", col) + v + lastNote)
		}
		return finish(" " + v + tail)
	}
	// An empty list or map has no lines: [] or {}, below the key where a
	// block stood (as a number would), else on the key's line.
	if len(mapValues(next)) == 0 && kn == "map" || kn == "list" && len(next.(*ast.SequenceNode).Values) == 0 {
		v := "[]"
		if kn == "map" {
			v = "{}"
		}
		if oldBlock && !empty {
			if col <= keyCol {
				col = keyCol + 2
			}
			return finish(tail + "\n" + strings.Repeat(" ", col) + v + lastNote)
		}
		return finish(" " + v + tail)
	}
	if !oldBlock {
		return finish(" " + sourceInline(next) + tail)
	}
	blockItems := style.blockItems
	seq, _ := old.(*ast.SequenceNode)
	switch {
	case seq != nil && !seq.IsFlowStyle && len(seq.Values) > 0:
		// A block list: its dash's column, its items' form for rules.
		if ko == "rules" {
			blockItems = !isFlowMap(seq.Values[0])
		}
	case kn != "map" && styled && style.offset == 0 && col == keyCol+2:
		// The file's lists start at the key's own column, where a map or a
		// number could not stand: the list goes back there.
		col = keyCol
	}
	if kn == "map" && col <= keyCol {
		col = keyCol + 2
	}
	pad := strings.Repeat(" ", col)
	var lines []string
	switch kn {
	case "map":
		for _, mv := range mapValues(next) {
			lines = append(lines, pad+mv.Key.GetToken().Value+": "+renderedText(nextRaw, mv.Value))
		}
	default:
		for _, item := range next.(*ast.SequenceNode).Values {
			if fields := mapValues(item); blockItems && len(fields) > 0 {
				for i, mv := range fields {
					lead := pad + "  "
					if i == 0 {
						lead = pad + "- "
					}
					lines = append(lines, lead+mv.Key.GetToken().Value+": "+renderedText(nextRaw, mv.Value))
				}
				continue
			}
			lines = append(lines, pad+"- "+renderedText(nextRaw, item))
		}
	}
	return finish(tail + "\n" + strings.Join(lines, "\n") + lastNote)
}

// valueKind is a value's kind for kindSwap: map, rules (a list of maps),
// list, null or scalar.
func valueKind(n ast.Node) string {
	switch v := n.(type) {
	case *ast.MappingNode, *ast.MappingValueNode:
		return "map"
	case *ast.SequenceNode:
		if len(v.Values) > 0 && mapValues(v.Values[0]) != nil {
			return "rules"
		}
		return "list"
	case *ast.NullNode:
		return "null"
	}
	return "scalar"
}

func scalarKind(k string) string {
	if k == "null" {
		return "scalar"
	}
	return k
}

// mapValues are a map node's fields, nil for any other node.
func mapValues(n ast.Node) []*ast.MappingValueNode {
	switch v := n.(type) {
	case *ast.MappingNode:
		return v.Values
	case *ast.MappingValueNode:
		return []*ast.MappingValueNode{v}
	}
	return nil
}

func isFlowMap(n ast.Node) bool {
	m, ok := n.(*ast.MappingNode)
	return ok && m.IsFlowStyle
}

func firstKeyToken(n ast.Node) *token.Token {
	if fs := mapValues(n); len(fs) > 0 {
		return fs[0].Key.GetToken()
	}
	return nil
}

// renderedText is a rendered value's text on one line: its own where it is
// written on one (a number, a flow map or list), else made inline.
func renderedText(raw []byte, n ast.Node) string {
	switch v := n.(type) {
	case *ast.MappingNode:
		if !v.IsFlowStyle {
			return sourceInline(n)
		}
	case *ast.MappingValueNode:
		return sourceInline(n)
	case *ast.SequenceNode:
		if !v.IsFlowStyle {
			return sourceInline(n)
		}
	}
	s, e := sourceSpan(raw, n)
	if t := strings.TrimSpace(string(raw[s:e])); t != "" && !strings.Contains(t, "\n") {
		return t
	}
	return sourceInline(n)
}

// lineEndNoBreak is the end of at's line, before its line break.
func lineEndNoBreak(raw []byte, at int) int {
	for at < len(raw) && raw[at] != '\n' && raw[at] != '\r' {
		at++
	}
	return at
}

// keyNote is the note at the end of a key's line (its spaces and # ...),
// "" when there is none.
func keyNote(rest string) string {
	if i := noteAt(rest); i >= 0 {
		j := i
		for j > 0 && (rest[j-1] == ' ' || rest[j-1] == '\t') {
			j--
		}
		return rest[j:]
	}
	return ""
}

func noteless(s string) string {
	if i := noteAt(s); i >= 0 {
		return s[:i]
	}
	return s
}

// noteAt is where a note starts in a line's text (# at its start or after
// a space), -1 when none.
func noteAt(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return i
		}
	}
	return -1
}

// emptyNulls reports whether the file writes a key with no value (key:,
// nothing after it on its line nor a block below) more often than null or
// ~: the form a key put back to none takes where it stood on its line.
func emptyNulls(raw []byte) bool {
	m, err := sequenceMap(raw)
	if err != nil {
		return false
	}
	empty, spelled := 0, 0
	var walk func(n ast.Node)
	walk = func(n ast.Node) {
		for _, mv := range mapValues(n) {
			if _, ok := mv.Value.(*ast.NullNode); ok {
				k := mv.Key.GetToken()
				at := sourceOffset(raw, k) + len(k.Value)
				for at < len(raw) && raw[at] != ':' {
					at++
				}
				if strings.TrimSpace(noteless(string(raw[at+1:lineEndNoBreak(raw, at)]))) == "" {
					empty++
				} else {
					spelled++
				}
				continue
			}
			walk(mv.Value)
		}
		if s, ok := n.(*ast.SequenceNode); ok {
			for _, item := range s.Values {
				walk(item)
			}
		}
	}
	walk(m)
	return empty > spelled
}

// blockStyle is how a file writes a list or map of a kind under a key.
type blockStyle struct {
	block      bool // below the key, not on its line
	offset     int  // the items' (or keys') indentation past the key's
	blockItems bool // rules' items as key: value lines, not {…}
}

// fileStyle is the form the file gives lists or maps of kind (rules, list
// or map: a read, from_inforce or from_table) under a key: the first such value in the item a (other than
// field), else the file's first; else rules below the key, 2 in, as {…},
// and a list or map on the key's line.
func fileStyle(raw []byte, a *ast.MappingNode, field *ast.MappingValueNode, kind string) (blockStyle, bool) {
	def := blockStyle{block: kind == "rules", offset: 2}
	styleOf := func(mv *ast.MappingValueNode) (blockStyle, bool) {
		if mv == field || sourceOffset(raw, mv.Key.GetToken()) == sourceOffset(raw, field.Key.GetToken()) || valueKind(mv.Value) != kind {
			return blockStyle{}, false
		}
		if kind == "rules" {
			for _, item := range mv.Value.(*ast.SequenceNode).Values {
				for _, f := range mapValues(item) {
					if f.Key.GetToken().Value == "name" { // a list of named items, not rules
						return blockStyle{}, false
					}
				}
			}
		}
		if kind == "map" { // a read (from_inforce, from_table, …), not a block of settings
			read := false
			for _, f := range mapValues(mv.Value) {
				read = read || strings.HasPrefix(f.Key.GetToken().Value, "from_")
			}
			if !read {
				return blockStyle{}, false
			}
		}
		k := mv.Key.GetToken()
		kAt := sourceOffset(raw, k)
		vAt := sourceOffset(raw, mv.Value.GetToken())
		if kind == "map" {
			if t := firstKeyToken(mv.Value); t != nil {
				vAt = sourceOffset(raw, t)
			}
		}
		st := blockStyle{block: vAt > lineEndNoBreak(raw, kAt), offset: 2}
		if !st.block { // on the key's line: no indentation or items' form to give
			return blockStyle{}, false
		}
		if st.block {
			if off := (vAt - sourceLineStart(raw, vAt)) - (kAt - sourceLineStart(raw, kAt)); off >= 0 {
				st.offset = off
			}
		}
		if s, ok := mv.Value.(*ast.SequenceNode); ok && kind == "rules" && len(s.Values) > 0 {
			st.blockItems = !isFlowMap(s.Values[0])
		}
		return st, true
	}
	for _, mv := range a.Values {
		if st, ok := styleOf(mv); ok {
			return st, true
		}
	}
	m, err := sequenceMap(raw)
	if err != nil {
		return def, false
	}
	var found *blockStyle
	var walk func(n ast.Node)
	walk = func(n ast.Node) {
		if found != nil {
			return
		}
		for _, mv := range mapValues(n) {
			if st, ok := styleOf(mv); ok {
				found = &st
				return
			}
			walk(mv.Value)
		}
		if s, ok := n.(*ast.SequenceNode); ok {
			for _, item := range s.Values {
				walk(item)
			}
		}
	}
	walk(m)
	if found != nil {
		return *found, true
	}
	return def, false
}

func reconcileSourceMap(raw, nextRaw []byte, a, b *ast.MappingNode, equal func(ast.Node, ast.Node) bool) ([]sourceEdit, error) {
	var edits []sourceEdit
	for _, field := range a.Values {
		other := sequenceField(b, field.Key.GetToken().Value)
		if other != nil && (emptiedBlockList(field.Value, other.Value) || emptiedBlockMap(field.Value, other.Value)) {
			// A block list emptied: key: [] on the key's line, as an
			// emitter writes it, its items (and their notes) gone; a block
			// map emptied, key: {}.
			k := field.Key.GetToken()
			colon := sourceOffset(raw, k) + len(k.Value)
			for colon < len(raw) && raw[colon] != ':' {
				colon++
			}
			_, end := sourceSpan(raw, field.Value)
			empty := " []\n"
			if emptiedBlockMap(field.Value, other.Value) {
				empty = " {}\n"
			}
			edits = append(edits, sourceEdit{colon + 1, sourceLineEnd(raw, end), empty})
			continue
		}
		if other != nil && !equal(field.Value, other.Value) {
			if e, ok := kindSwap(raw, nextRaw, a, field, other); ok {
				edits = append(edits, e)
				continue
			}
		}
		if other != nil {
			part, err := sourceReconcile(raw, nextRaw, field.Value, other.Value, equal)
			if err != nil {
				return nil, err
			}
			edits = append(edits, part...)
			continue
		}
		start := sourceOffset(raw, field.Key.GetToken())
		_, end := sourceSpan(raw, field.Value)
		if a.IsFlowStyle {
			continue
		}
		line := sourceLineStart(raw, start)
		prefix := string(raw[line:start])
		end = sourceLineEnd(raw, end)
		replacement := ""
		if strings.Contains(prefix, "-") {
			replacement = prefix + "\n"
		}
		edits = append(edits, sourceEdit{line, end, replacement})
	}
	// Remove contiguous flow-field runs together so adjacent deletions cannot
	// overlap or consume a surviving field's delimiter.
	if a.IsFlowStyle {
		for i := 0; i < len(a.Values); {
			if sequenceField(b, a.Values[i].Key.GetToken().Value) != nil {
				i++
				continue
			}
			first := i
			for i < len(a.Values) && sequenceField(b, a.Values[i].Key.GetToken().Value) == nil {
				i++
			}
			start := sourceOffset(raw, a.Values[first].Key.GetToken())
			_, end := sourceSpan(raw, a.Values[i-1].Value)
			if i < len(a.Values) {
				end = sourceOffset(raw, a.Values[i].Key.GetToken())
			} else if first > 0 {
				_, start = sourceSpan(raw, a.Values[first-1].Value)
			}
			edits = append(edits, sourceEdit{start, end, ""})
		}
	}

	var added []string
	for _, field := range b.Values {
		if sequenceField(a, field.Key.GetToken().Value) == nil {
			added = append(added, field.Key.GetToken().Value+": "+sourceInline(field.Value))
		}
	}
	if len(added) > 0 && a.IsFlowStyle {
		_, end := sourceSpan(raw, a)
		sep := ""
		if len(a.Values) > 0 && len(b.Values) > len(added) {
			sep = ", "
		}
		edits = append(edits, sourceEdit{end - 1, end - 1, sep + strings.Join(added, ", ")})
	} else if len(added) > 0 {
		edits = append(edits, blockAdditions(raw, a, b)...)
	}
	return edits, nil
}

// emptiedBlockList reports whether a, a block list with items, becomes b,
// an empty list.
// emptiedBlockMap reports whether a block map (a read written as a block)
// becomes an empty one.
func emptiedBlockMap(a, b ast.Node) bool {
	return valueKind(a) == "map" && !isFlowMap(a) && len(mapValues(a)) > 0 && valueKind(b) == "map" && len(mapValues(b)) == 0
}

func emptiedBlockList(a, b ast.Node) bool {
	x, ok := a.(*ast.SequenceNode)
	y, ok2 := b.(*ast.SequenceNode)
	return ok && ok2 && !x.IsFlowStyle && len(x.Values) > 0 && len(y.Values) == 0
}

// blockAdditions are the edits adding to the block map a the fields of b
// it lacks, each on its own line after the field that comes before it in
// b and that a keeps (in b's order), so a field put back returns to its
// place; a field with none before it goes first. (The field a deletes
// there is deleted first: its edit, at the same offset, comes earlier.)
func blockAdditions(raw []byte, a, b *ast.MappingNode) []sourceEdit {
	indent := strings.Repeat(" ", a.Values[0].Key.GetToken().Position.Column-1)
	var edits []sourceEdit
	var run []string
	at := sourceLineStart(raw, sourceOffset(raw, a.Values[0].Key.GetToken()))
	flush := func() {
		if len(run) == 0 {
			return
		}
		text := indent + strings.Join(run, "\n"+indent) + "\n"
		if at == len(raw) && len(raw) > 0 && raw[at-1] != '\n' {
			text = "\n" + text
		}
		edits = append(edits, sourceEdit{at, at, text})
		run = nil
	}
	for _, field := range b.Values {
		key := field.Key.GetToken().Value
		if kept := sequenceField(a, key); kept != nil {
			flush()
			_, end := sourceSpan(raw, kept.Value)
			at = sourceLineEnd(raw, end)
			continue
		}
		run = append(run, key+": "+sourceInline(field.Value))
	}
	flush()
	return edits
}
func sourceLineStart(raw []byte, at int) int {
	for at > 0 && raw[at-1] != '\n' {
		at--
	}
	return at
}
func sourceLineEnd(raw []byte, at int) int {
	for at < len(raw) && raw[at] != '\n' {
		at++
	}
	if at < len(raw) {
		at++
	}
	return at
}
func sourceName(n ast.Node) string {
	m, ok := n.(*ast.MappingNode)
	if !ok {
		return sourceInline(n)
	}
	f := sequenceField(m, "name")
	if f == nil {
		return ""
	}
	var name string
	_ = yaml.Unmarshal([]byte(f.Value.String()), &name)
	return name
}
func reconcileSourceSequence(raw, nextRaw []byte, a, b *ast.SequenceNode, equal func(ast.Node, ast.Node) bool) ([]sourceEdit, error) {
	// Named objects and scalar membership both retain the exact source spans
	// of surviving entries, including each entry's inline annotation.
	old := map[string]int{}
	for i, n := range a.Values {
		old[sourceName(n)] = i
	}
	// A same-position unmatched name is a rename only when the item count is
	// unchanged. Deletion never transfers a removed item's notes to another.
	if len(a.Values) == len(b.Values) && len(a.Values) > 0 {
		_, mapped := a.Values[0].(*ast.MappingNode)
		if mapped {
			nextNames := map[string]bool{}
			for _, n := range b.Values {
				nextNames[sourceName(n)] = true
			}
			for i, n := range b.Values {
				name := sourceName(n)
				if _, found := old[name]; !found && !nextNames[sourceName(a.Values[i])] {
					old[name] = i
				}
			}
		}
	}
	var chunks []string
	for _, n := range b.Values {
		i, found := old[sourceName(n)]
		if found {
			start, end := sourceSpan(raw, a.Values[i])
			if !a.IsFlowStyle {
				start = sourceLineStart(raw, sourceOffset(raw, a.Entries[i].Start))
				end = sourceLineEnd(raw, end)
			}
			edits, err := sourceReconcile(raw, nextRaw, a.Values[i], n, equal)
			if err != nil {
				return nil, err
			}
			for j := range edits {
				edits[j].start -= start
				edits[j].end -= start
			}
			chunks = append(chunks, string(applySourceEdits(raw[start:end], edits)))
		} else {
			s, e := sourceSpan(nextRaw, n)
			chunk := string(nextRaw[s:e])
			if a.IsFlowStyle {
				chunk = sourceInline(n)
			}
			if !a.IsFlowStyle {
				indent := a.Start.Position.Column - 1
				if len(a.Entries) > 0 {
					indent = a.Entries[0].Start.Position.Column - 1
				}
				// The emitter's new item may be a block map; indent it relative to its
				// first field rather than changing existing items' indentation.
				col := n.GetToken().Position.Column - 1
				if m, ok := n.(*ast.MappingNode); ok && !m.IsFlowStyle && len(m.Values) > 0 {
					col = m.Values[0].Key.GetToken().Position.Column - 1
				}
				lines := strings.Split(chunk, "\n")
				for j := 1; j < len(lines); j++ {
					lines[j] = strings.TrimPrefix(lines[j], strings.Repeat(" ", col))
				}
				chunk = strings.Repeat(" ", indent) + "- " + strings.Join(lines, "\n"+strings.Repeat(" ", indent+2)) + "\n"
			}
			chunks = append(chunks, chunk)
		}
	}
	s, e := sourceSpan(raw, a)
	if a.IsFlowStyle {
		var text strings.Builder
		for j, n := range b.Values {
			gap := ", "
			if i, ok := old[sourceName(n)]; ok {
				start, _ := sourceSpan(raw, a.Values[i])
				prev := s + 1
				if i > 0 {
					_, prev = sourceSpan(raw, a.Values[i-1])
				}
				gap = string(raw[prev:start])
				if j == 0 {
					if at := strings.IndexByte(gap, ','); at >= 0 {
						gap = gap[at+1:]
					}
				} else if !strings.Contains(gap, ",") {
					gap = ", " + gap
				}
			} else if j == 0 {
				gap = ""
			}
			text.WriteString(gap)
			text.WriteString(chunks[j])
		}
		if len(a.Values) > 0 && len(chunks) > 0 {
			_, last := sourceSpan(raw, a.Values[len(a.Values)-1])
			text.Write(raw[last : e-1])
		}
		return []sourceEdit{{s + 1, e - 1, text.String()}}, nil
	}
	if len(a.Values) == 0 {
		return nil, fmt.Errorf("cannot patch empty block sequence")
	}
	s = sourceLineStart(raw, sourceOffset(raw, a.Entries[0].Start))
	e = sourceLineEnd(raw, e)
	if len(chunks) == 0 {
		return []sourceEdit{{s, e, strings.Repeat(" ", a.Start.Position.Column-1) + "[]\n"}}, nil
	}
	// Preserve all existing gaps (including comments) by attaching each gap to
	// the following retained item. Removed items own their own annotations.
	for j, n := range b.Values {
		if i, ok := old[sourceName(n)]; ok {
			at := sourceLineStart(raw, sourceOffset(raw, a.Entries[i].Start))
			prev := at
			if i > 0 {
				_, prev = sourceSpan(raw, a.Values[i-1])
				prev = sourceLineEnd(raw, prev)
			}
			if prev < at {
				chunks[j] = string(raw[prev:at]) + chunks[j]
			}
		}
	}
	out := []byte(strings.Join(chunks, ""))
	if bytes.Equal(raw[s:e], out) {
		return nil, nil
	}
	return []sourceEdit{{s, e, string(out)}}, nil
}

// sameLineEnds gives the lines a patch inserted the file's own ends: a file
// written with CRLF (Windows) keeps CRLF on every line, the new ones too.
func sameLineEnds(before, out []byte) []byte {
	if !bytes.Contains(before, []byte("\r\n")) {
		return out
	}
	lf := bytes.ReplaceAll(out, []byte("\r\n"), []byte("\n"))
	return bytes.ReplaceAll(lf, []byte("\n"), []byte("\r\n"))
}
