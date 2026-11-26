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
	if !reflect.DeepEqual(got, root) {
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
	if !reflect.DeepEqual(got, want) {
		return nil, fmt.Errorf("source patch changed values")
	}
	return out, nil
}
func sourceInline(n ast.Node) string {
	var value any
	if yaml.Unmarshal([]byte(n.String()), &value) != nil {
		return n.String()
	}
	raw, err := yaml.MarshalWithOptions(value, yaml.Flow(true))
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
		return old.DecodeFromNode(a, &x) == nil && next.DecodeFromNode(b, &y) == nil && reflect.DeepEqual(x, y)
	}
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
func reconcileSourceMap(raw, nextRaw []byte, a, b *ast.MappingNode, equal func(ast.Node, ast.Node) bool) ([]sourceEdit, error) {
	var edits []sourceEdit
	for _, field := range a.Values {
		other := sequenceField(b, field.Key.GetToken().Value)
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
	if len(added) > 0 {
		_, end := sourceSpan(raw, a)
		if a.IsFlowStyle {
			sep := ""
			if len(a.Values) > 0 && len(b.Values) > len(added) {
				sep = ", "
			}
			edits = append(edits, sourceEdit{end - 1, end - 1, sep + strings.Join(added, ", ")})
		} else {
			indent := strings.Repeat(" ", a.Values[0].Key.GetToken().Position.Column-1)
			end = sourceLineEnd(raw, end)
			text := indent + strings.Join(added, "\n"+indent) + "\n"
			if end == len(raw) && len(raw) > 0 && raw[end-1] != '\n' {
				text = "\n" + text
			}
			edits = append(edits, sourceEdit{end, end, text})
		}
	}
	return edits, nil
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
