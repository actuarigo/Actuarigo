package yamlx

// PreserveListComments reconciles a document patch with the comments on
// named sequence items. Patch's normal map edits stay byte-preserving; a
// changed sequence is rendered with the existing YAML parser's comment AST.
// Items match by name, with positional matching for a renamed item. Adding
// and reordering items retain their annotations; removal is refused rather
// than silently throwing away an item's notes.

import (
	"bytes"
	"fmt"

	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

func PreserveListComments(before, after []byte) ([]byte, error) {
	if bytes.Equal(before, after) {
		return after, nil
	}
	old, err := parser.ParseBytes(before, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	next, err := parser.ParseBytes(after, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	if len(old.Docs) != 1 || len(next.Docs) != 1 {
		return nil, fmt.Errorf("expected one YAML document")
	}
	if err = copyListAnnotations(old.Docs[0].Body, next.Docs[0].Body); err != nil {
		return nil, err
	}
	return []byte(next.String()), nil
}

func copyListAnnotations(old, next ast.Node) error {
	if old == nil || next == nil {
		return nil
	}
	if err := next.SetComment(old.GetComment()); err != nil {
		return err
	}
	switch a := old.(type) {
	case *ast.MappingNode:
		b, ok := next.(*ast.MappingNode)
		if !ok {
			return nil
		}
		b.FootComment = a.FootComment
		used := map[string]bool{}
		for _, nv := range b.Values {
			for _, ov := range a.Values {
				if ov.Key.GetToken().Value == nv.Key.GetToken().Value {
					used[ov.Key.GetToken().Value] = true
					if err := copyListAnnotations(ov, nv); err != nil {
						return err
					}
					break
				}
			}
		}
		// A field deliberately cleared by the user no longer has a value,
		// but its annotation remains with its containing item.
		for _, ov := range a.Values {
			if !used[ov.Key.GetToken().Value] {
				v := &annotationCollector{seen: map[*ast.CommentNode]bool{}}
				ast.Walk(v, ov)
				if len(v.comments) > 0 {
					if len(b.Values) > 0 {
						last := b.Values[len(b.Values)-1]
						if last.FootComment == nil {
							last.FootComment = &ast.CommentGroupNode{}
						}
						last.FootComment.Comments = append(last.FootComment.Comments, v.comments...)
					} else {
						if b.Comment == nil {
							b.Comment = &ast.CommentGroupNode{}
						}
						b.Comment.Comments = append(b.Comment.Comments, v.comments...)
					}
				}
			}
		}
		if b.IsFlowStyle {
			inner := &annotationCollector{seen: map[*ast.CommentNode]bool{}}
			for _, v := range b.Values {
				ast.Walk(inner, v)
				if v.FootComment != nil {
					inner.Visit(v.FootComment)
				}
			}
			if len(inner.comments) > 0 && len(b.Values) > 0 {
				column := b.Values[0].Key.GetToken().Position.Column
				for _, v := range b.Values {
					v.AddColumn(column - v.Key.GetToken().Position.Column)
				}
				b.IsFlowStyle = false
			}
		}
	case *ast.MappingValueNode:
		if b, ok := next.(*ast.MappingValueNode); ok {
			b.FootComment = a.FootComment
			if err := copyListAnnotations(a.Key, b.Key); err != nil {
				return err
			}
			return copyListAnnotations(a.Value, b.Value)
		}
	case *ast.SequenceNode:
		b, ok := next.(*ast.SequenceNode)
		if !ok {
			return nil
		}
		named := len(a.Values) > 0
		for _, ov := range a.Values {
			named = named && annotationItemName(ov) != ""
		}
		if named && len(b.Values) < len(a.Values) {
			return fmt.Errorf("removing structure items is not supported: retain the item and edit its assignment")
		}
		b.FootComment = a.FootComment
		if len(b.ValueHeadComments) < len(b.Values) {
			b.ValueHeadComments = make([]*ast.CommentGroupNode, len(b.Values))
		}
		used := map[int]bool{}
		newNames := map[string]bool{}
		for _, nv := range b.Values {
			if name := annotationItemName(nv); name != "" {
				newNames[name] = true
			}
		}
		for i, nv := range b.Values {
			var ov ast.Node
			oldIndex := -1
			name := annotationItemName(nv)
			for j, candidate := range a.Values {
				if used[j] {
					continue
				}
				if name != "" && annotationItemName(candidate) == name {
					ov = candidate
					oldIndex = j
					break
				}
				if !named && candidate.GetToken().Value == nv.GetToken().Value {
					ov = candidate
					oldIndex = j
					break
				}
			}
			if ov == nil && named && i < len(a.Values) && !used[i] && !newNames[annotationItemName(a.Values[i])] {
				ov = a.Values[i]
				oldIndex = i
			}
			if ov != nil {
				if err := copyListAnnotations(ov, nv); err != nil {
					return err
				}
			}
			if oldIndex >= 0 {
				used[oldIndex] = true
				if oldIndex < len(a.ValueHeadComments) {
					b.ValueHeadComments[i] = a.ValueHeadComments[oldIndex]
				}
			}
		}
		for i, ov := range a.Values {
			if !used[i] {
				v := &annotationCollector{seen: map[*ast.CommentNode]bool{}}
				ast.Walk(v, ov)
				if i < len(a.ValueHeadComments) && a.ValueHeadComments[i] != nil {
					v.Visit(a.ValueHeadComments[i])
				}
				if len(v.comments) > 0 {
					if b.FootComment == nil {
						b.FootComment = &ast.CommentGroupNode{}
					}
					b.FootComment.Comments = append(b.FootComment.Comments, v.comments...)
					b.IsFlowStyle = false
				}
			}
		}
	}
	return nil
}

func annotationItemName(n ast.Node) string {
	if m, ok := n.(*ast.MappingNode); ok {
		for _, v := range m.Values {
			if v.Key.GetToken().Value == "name" {
				return v.Value.GetToken().Value
			}
		}
	}
	return ""
}

type annotationCollector struct {
	comments []*ast.CommentNode
	seen     map[*ast.CommentNode]bool
}

func (v *annotationCollector) Visit(n ast.Node) ast.Visitor {
	if n == nil {
		return v
	}
	if g, ok := n.(*ast.CommentGroupNode); ok {
		for _, c := range g.Comments {
			if !v.seen[c] {
				v.seen[c] = true
				v.comments = append(v.comments, c)
			}
		}
	}
	if c, ok := n.(*ast.CommentNode); ok && !v.seen[c] {
		v.seen[c] = true
		v.comments = append(v.comments, c)
	}
	return v
}
