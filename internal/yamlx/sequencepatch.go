package yamlx

import (
	"bytes"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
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
	out := applySourceEdits(before, edits)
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
	out := applySourceEdits(before, edits)
	got, err := sourceValues(out)
	if err != nil {
		return nil, err
	}
	want, err := sourceValues(rendered)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(sameNumbers(got), sameNumbers(want)) {
		return nil, fmt.Errorf("source patch changed values")
	}
	return out, nil
}

// sourceInline is a value on one line, its keys in the order it has them.
func sourceInline(n ast.Node) string {
	if _, none := n.(*ast.NullNode); none {
		return "~" // as the app writes a blank
	}
	if x, ok := n.(*ast.StringNode); ok && plainExponent.MatchString(x.Value) {
		return QuoteTextScalar(x.Value)
	}
	var value any
	if Decode([]byte(n.String()), &value, yaml.UseOrderedMap()) != nil {
		return n.String()
	}
	// A number is written out: this library reads 5e-05 as text.
	number := yaml.CustomMarshaler(func(v float64) ([]byte, error) {
		s := strconv.FormatFloat(v, 'f', -1, 64)
		if !strings.Contains(s, ".") {
			s += ".0"
		}
		return []byte(s), nil
	})
	raw, err := marshalSourceText(value, yaml.Flow(true), number)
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
	// Numbers compare as the loaders read them: 010 is ten, 1e-3 a number.
	// Only the nodes' values change; every span is still the source's.
	var issue error
	normalizeNumbers(m, map[string]ast.Node{}, &issue)
	if issue != nil {
		return nil, issue
	}
	readExponents(m)
	return m, nil
}

// plainExponent is a number this library's parser takes for text: one with
// an exponent and no decimal point.
var plainExponent = regexp.MustCompile(`^[+-]?[0-9]+[eE][+-]?[0-9]+$`)

// readExponents gives each unquoted value of that form its number.
func readExponents(n ast.Node) {
	number := func(v ast.Node) ast.Node {
		readExponents(v)
		if x, ok := v.(*ast.StringNode); ok && x.Token.Type == token.StringType && plainExponent.MatchString(x.Value) {
			if f, err := ParseFinite(x.Value); err == nil {
				return &ast.FloatNode{BaseNode: x.BaseNode, Token: x.Token, Value: f}
			}
		}
		return v
	}
	switch x := n.(type) {
	case *ast.MappingNode:
		for _, v := range x.Values {
			v.Value = number(v.Value)
		}
	case *ast.SequenceNode:
		for i, v := range x.Values {
			x.Values[i] = number(v)
		}
	}
}

// sourceValues are a text's values, read as sequenceMap reads them.
func sourceValues(raw []byte) (map[string]any, error) {
	m, err := sequenceMap(raw)
	if err != nil {
		return nil, err
	}
	var v map[string]any
	if err := yaml.NewDecoder(bytes.NewReader(nil)).DecodeFromNode(m, &v); err != nil {
		return nil, err
	}
	return v, nil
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

// applySourceEdits splices the edits into raw, each with the line ending of
// the line it is on, so a file with CRLF, LF or both keeps every other line's.
func applySourceEdits(raw []byte, edits []sourceEdit) []byte {
	crlf := bytes.Contains(raw, []byte("\r\n"))
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].start > edits[j].start })
	out := append([]byte(nil), raw...)
	for _, e := range edits {
		if crlf {
			e.text = strings.ReplaceAll(e.text, "\r\n", "\n")
			if crlfAt(raw, e.start) {
				e.text = strings.ReplaceAll(e.text, "\n", "\r\n")
			}
		}
		out = append(append(append([]byte(nil), out[:e.start]...), e.text...), out[e.end:]...)
	}
	return out
}

// crlfAt reports whether at's line ends in CRLF; the last line, with no
// ending, and an insertion after the last ending are as the line before.
func crlfAt(raw []byte, at int) bool {
	i := bytes.IndexByte(raw[at:], '\n')
	if i < 0 {
		i = bytes.LastIndexByte(raw[:at], '\n')
	} else {
		i += at
	}
	return i > 0 && raw[i-1] == '\r'
}

func sourceOffset(raw []byte, t *token.Token) int {
	col, at := 1, 0
	for range t.Position.Line - 1 {
		n := bytes.IndexByte(raw[at:], '\n')
		if n < 0 {
			at = len(raw)
			break
		}
		at += n + 1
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
	type decoded struct {
		value any
		ok    bool
	}
	// Each node once: a list's rows are compared with one another.
	reader := func(d *yaml.Decoder) func(ast.Node) decoded {
		seen := map[ast.Node]decoded{}
		return func(n ast.Node) decoded {
			v, ok := seen[n]
			if !ok {
				var x any
				err := d.DecodeFromNode(n, &x)
				v = decoded{sameNumbers(x), err == nil}
				seen[n] = v
			}
			return v
		}
	}
	was, is := reader(old), reader(next)
	return func(a, b ast.Node) bool {
		x, y := was(a), is(b)
		return x.ok && y.ok && reflect.DeepEqual(x.value, y.value)
	}
}

// sameNumbers is a decoded value with every number a float64, so that a
// number the file writes 1.0 and an emitter 1 compare equal: the file's
// spelling is kept where the value is the same. Nothing else that looks
// alike is: "2" is text, and a list of one rule is not its number.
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
			return reconcileSourceSequence(oldRaw, newRaw, a, b, nil, equal)
		}
	}
	s, e := sourceSpan(oldRaw, old)
	if x, ok := next.(*ast.StringNode); ok && old.GetToken().Type == token.DoubleQuoteType && s < e {
		return []sourceEdit{{s, e, QuoteTextScalar(x.Value)}}, nil // text in quotes stays in them
	}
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
	if scalarKind(ko) == scalarKind(kn) && old.GetToken().Type != token.ImplicitNullType {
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
			lines = append(lines, pad+addedKey(mv.Key)+": "+renderedText(nextRaw, mv.Value))
		}
	default:
		for _, item := range next.(*ast.SequenceNode).Values {
			if fields := mapValues(item); blockItems && len(fields) > 0 {
				for i, mv := range fields {
					lead := pad + "  "
					if i == 0 {
						lead = pad + "- "
					}
					lines = append(lines, lead+addedKey(mv.Key)+": "+renderedText(nextRaw, mv.Value))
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
	if a.IsFlowStyle && addsAndRemoves(a, b) {
		return rebuiltFlowMap(raw, nextRaw, a, b, equal)
	}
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
			added = append(added, addedKey(field.Key)+": "+sourceInline(field.Value))
		}
	}
	kept := len(b.Values) - len(added)
	if len(added) > 0 && a.IsFlowStyle && kept == len(a.Values) && kept > 0 {
		edits = append(edits, flowAdditions(raw, a, b)...)
	} else if len(added) > 0 && a.IsFlowStyle {
		_, end := sourceSpan(raw, a)
		sep := ""
		if len(a.Values) > 0 && len(b.Values) > len(added) {
			sep = ", "
		}
		edits = append(edits, sourceEdit{end - 1, end - 1, sep + strings.Join(added, ", ")})
	} else if len(added) > 0 {
		edits = append(edits, blockAdditions(raw, nextRaw, a, b)...)
	}
	return edits, nil
}

// dateKey is a date as a key, which reads the same without quotes.
var dateKey = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// addedKey is a key as it is written, one in quotes in them. The encoder
// quotes a date; the files write a close's date plain.
func addedKey(key ast.MapKeyNode) string {
	switch t := key.GetToken(); t.Type {
	case token.DoubleQuoteType, token.SingleQuoteType:
		if dateKey.MatchString(t.Value) {
			return t.Value
		}
		return QuoteTextScalar(t.Value)
	default:
		return t.Value
	}
}

// addsAndRemoves reports whether b has a field a lacks and lacks one a has.
func addsAndRemoves(a, b *ast.MappingNode) bool {
	lacks := func(x, y *ast.MappingNode) bool {
		for _, f := range x.Values {
			if sequenceField(y, f.Key.GetToken().Value) == nil {
				return true
			}
		}
		return false
	}
	return lacks(a, b) && lacks(b, a)
}

// rebuiltFlowMap writes the one-line map a with b's fields in b's order,
// those a has in its own text but for what changed in them.
func rebuiltFlowMap(raw, nextRaw []byte, a, b *ast.MappingNode, equal func(ast.Node, ast.Node) bool) ([]sourceEdit, error) {
	var fields []string
	for _, g := range b.Values {
		f := sequenceField(a, g.Key.GetToken().Value)
		if f == nil {
			fields = append(fields, addedKey(g.Key)+": "+sourceInline(g.Value))
			continue
		}
		edits, err := sourceReconcile(raw, nextRaw, f.Value, g.Value, equal)
		if err != nil {
			return nil, err
		}
		start := sourceOffset(raw, f.Key.GetToken())
		_, end := sourceSpan(raw, f.Value)
		for i := range edits {
			edits[i].start -= start
			edits[i].end -= start
		}
		fields = append(fields, string(applySourceEdits(raw[start:end], edits)))
	}
	s, e := sourceSpan(raw, a)
	return []sourceEdit{{s + 1, e - 1, strings.Join(fields, ", ")}}, nil
}

// flowAdditions are the edits adding to the one-line map a, which keeps all
// its fields, the fields of b it lacks, each after the one that comes
// before it in b; one with none before it goes first.
func flowAdditions(raw []byte, a, b *ast.MappingNode) []sourceEdit {
	var edits []sourceEdit
	var run []string
	at := -1
	flush := func() {
		if len(run) == 0 {
			return
		}
		text := strings.Join(run, ", ")
		if at < 0 {
			first := sourceOffset(raw, a.Values[0].Key.GetToken())
			edits = append(edits, sourceEdit{first, first, text + ", "})
		} else {
			edits = append(edits, sourceEdit{at, at, ", " + text})
		}
		run = nil
	}
	for _, field := range b.Values {
		key := field.Key.GetToken().Value
		if f := sequenceField(a, key); f != nil {
			flush()
			_, at = sourceSpan(raw, f.Value)
			continue
		}
		run = append(run, addedKey(field.Key)+": "+sourceInline(field.Value))
	}
	flush()
	return edits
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
func blockAdditions(raw, nextRaw []byte, a, b *ast.MappingNode) []sourceEdit {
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
		run = append(run, addedField(nextRaw, b, field, indent))
	}
	flush()
	return edits
}

// addedField is the text of a field a save adds to a block map, but for the
// first line's indentation: a list of blocks (- file: ...) as the save has
// it, at the new place; anything else on the key's line.
func addedField(nextRaw []byte, b *ast.MappingNode, field *ast.MappingValueNode, indent string) string {
	key := field.Key.GetToken()
	seq, ok := field.Value.(*ast.SequenceNode)
	if !ok || b.IsFlowStyle || seq.IsFlowStyle || len(seq.Values) == 0 || len(mapValues(seq.Values[0])) == 0 || isFlowMap(seq.Values[0]) {
		return addedKey(field.Key) + ": " + sourceInline(field.Value)
	}
	lines := strings.Split(string(nextRaw[sourceOffset(nextRaw, key):fieldEnd(nextRaw, field, false)]), "\n")
	was := strings.Repeat(" ", key.Position.Column-1)
	for i := 1; i < len(lines); i++ {
		lines[i] = indent + strings.TrimPrefix(lines[i], was)
	}
	return strings.Join(lines, "\n")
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

// sequenceMatches assigns each old span at most once. Reserve unchanged
// rows before considering edits, so an insertion cannot steal a later
// rule's annotation. A missing or repeated name is never an identifier. gone
// are the rows of a the save took out, where that is known.
func sequenceMatches(raw []byte, a, b *ast.SequenceNode, gone []int, equal func(ast.Node, ast.Node) bool) map[int]int {
	used := make([]bool, len(a.Values))
	matches, _ := rowOrigins(a, b, equal)
	bind := func(i, j int) { used[i] = true; matches[j] = i }
	for _, i := range matches {
		used[i] = true
	}
	sameSize := len(a.Values) == len(b.Values)
	if sameSize {
		for j, n := range b.Values {
			if _, ok := matches[j]; !ok && !used[j] && equal(a.Values[j], n) {
				bind(j, j)
			}
		}
	}
	if len(a.Values)-len(gone) != len(b.Values) {
		gone = nil // rows were added too, or the file has others
	}
	for j, i := range repeatedRows(raw, a, b, func(i int) bool { return !used[i] }, func(j int) bool { _, ok := matches[j]; return !ok }, gone, equal) {
		bind(i, j)
	}
	// A rule whose value alone changed is the one with its conditions; of
	// several, the first the save did not take out, those of b in turn.
	// (Rows added beside it, sameSize and the rest: by place, below.)
	rest := func(n int, taken func(int) bool) (out []int) {
		for i := range n {
			if !taken(i) {
				out = append(out, i)
			}
		}
		return out
	}
	left := rest(len(a.Values), func(i int) bool { return used[i] })
	right := rest(len(b.Values), func(j int) bool { _, ok := matches[j]; return ok })
	if len(left)*len(right) <= MaxRowPairs {
		for _, last := range []bool{false, true} { // rows the save took out come last
			for _, j := range right {
				if _, ok := matches[j]; ok {
					continue
				}
				for _, i := range left {
					if !used[i] && slices.Contains(gone, i) == last && sameConditions(a.Values[i], b.Values[j], equal) {
						bind(i, j)
						break
					}
				}
			}
		}
	}
	if sameSize {
		for j, n := range b.Values {
			if _, ok := matches[j]; ok || used[j] {
				continue
			}
			_, wasMap := a.Values[j].(*ast.MappingNode)
			_, isMap := n.(*ast.MappingNode)
			_, wasList := a.Values[j].(*ast.SequenceNode)
			_, isList := n.(*ast.SequenceNode)
			// (A map that says nothing the row there said is another row:
			// the note is not its own.)
			// (A number of a list, a rate by year, is its place's.)
			if wasMap && isMap && sharesField(a.Values[j], n, equal) || wasList && isList || isNumber(a.Values[j]) && isNumber(n) {
				bind(j, j)
			}
		}
	}
	copiesInOrder(a, matches)
	return matches
}

// copiesInOrder gives the rows of a that say the same, and that b keeps or
// changes, to b's rows in a's order.
func copiesInOrder(a *ast.SequenceNode, matches map[int]int) {
	kept := map[string][]int{} // b's rows, by what the row of a says
	for _, j := range slices.Sorted(maps.Keys(matches)) {
		text := sourceInline(a.Values[matches[j]])
		kept[text] = append(kept[text], j)
	}
	for _, js := range kept {
		var is []int
		for _, j := range js {
			is = append(is, matches[j])
		}
		slices.Sort(is)
		for n, j := range js {
			matches[j] = is[n]
		}
	}
}

func isNumber(n ast.Node) bool {
	switch n.(type) {
	case *ast.IntegerNode, *ast.FloatNode:
		return true
	}
	return false
}

// sharesField reports whether two rows have a field with one value, or
// nothing but one key.
func sharesField(a, b ast.Node, equal func(ast.Node, ast.Node) bool) bool {
	x, y := mapValues(a), mapValues(b)
	if len(x) == 1 && len(y) == 1 {
		return x[0].Key.GetToken().Value == y[0].Key.GetToken().Value
	}
	for _, f := range x {
		for _, g := range y {
			if f.Key.GetToken().Value == g.Key.GetToken().Value && equal(f.Value, g.Value) {
				return true
			}
		}
	}
	return false
}

// sameConditions reports whether two unnamed rules differ in their value
// at most.
func sameConditions(a, b ast.Node, equal func(ast.Node, ast.Node) bool) bool {
	x, ok := a.(*ast.MappingNode)
	y, ok2 := b.(*ast.MappingNode)
	if !ok || !ok2 || len(x.Values) != len(y.Values) || sequenceField(x, "value") == nil || sequenceField(y, "value") == nil || sourceName(a) != "" || sourceName(b) != "" {
		return false
	}
	for _, f := range x.Values {
		k := f.Key.GetToken().Value
		if g := sequenceField(y, k); g == nil || k != "value" && !equal(f.Value, g.Value) {
			return false
		}
	}
	return true
}

func reconcileSourceSequence(raw, nextRaw []byte, a, b *ast.SequenceNode, gone []int, equal func(ast.Node, ast.Node) bool) ([]sourceEdit, error) {
	matches := sequenceMatches(raw, a, b, gone, equal)
	// With no changes in membership or order, edit in place. In
	// particular there is no need to reconstruct separators or notes.
	aligned := len(a.Values) == len(b.Values) && len(matches) == len(b.Values)
	for j, i := range matches {
		if i != j {
			aligned = false
		}
	}
	if aligned {
		var edits []sourceEdit
		for j, n := range b.Values {
			part, err := sourceReconcile(raw, nextRaw, a.Values[j], n, equal)
			if err != nil {
				return nil, err
			}
			edits = append(edits, part...)
		}
		return edits, nil
	}
	var chunks []string
	for j, n := range b.Values {
		i, found := matches[j]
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
			} else if isMap := len(mapValues(n)) > 0; isMap && !slices.ContainsFunc(a.Values, func(row ast.Node) bool { return !isFlowMap(row) }) {
				// Beside rows on one line each, one more.
				chunk = strings.Repeat(" ", a.Entries[0].Start.Position.Column-1) + "- " + renderedText(nextRaw, n) + "\n"
			} else {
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
		for j := range b.Values {
			gap := ", "
			if i, ok := matches[j]; ok {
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
	// A comment above the first row is that row's where another row has its
	// own above it; else it heads the list, and stays there.
	gap := func(i int) int { // where the lines above row i start
		at := sourceLineStart(raw, sourceOffset(raw, a.Entries[i].Start))
		lines := strings.Split(string(raw[:at]), "\n")
		n := len(lines) - 1
		return at - len(strings.Join(lines[gapStart(lines[:n], n):], "\n"))
	}
	rowsOwn := false
	for i := 1; i < len(a.Values); i++ {
		at := sourceLineStart(raw, sourceOffset(raw, a.Entries[i].Start))
		rowsOwn = rowsOwn || bytes.Contains(raw[gap(i):at], []byte("#"))
	}
	if rowsOwn {
		s = gap(0)
	}
	for j := range b.Values {
		if i, ok := matches[j]; ok {
			at := sourceLineStart(raw, sourceOffset(raw, a.Entries[i].Start))
			prev := at
			if i > 0 {
				_, prev = sourceSpan(raw, a.Values[i-1])
				prev = sourceLineEnd(raw, prev)
			} else if rowsOwn {
				prev = s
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
