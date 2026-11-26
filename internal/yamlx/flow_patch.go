package yamlx

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// ExpandFlowParents makes only the inline map ancestors of the requested
// dotted keys writable by Patch. Other maps keep their style. Comments travel
// with their AST nodes; maps' entries are aligned before block-style rendering.
// With no affected inline parent it returns the original bytes exactly.
func ExpandFlowParents(raw []byte, keys []string) ([]byte, error) {
	file, err := parser.ParseBytes(raw, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	if len(file.Docs) != 1 {
		return raw, nil
	}
	root, ok := file.Docs[0].Body.(*ast.MappingNode)
	if !ok {
		return raw, nil
	}
	expand := map[*ast.MappingNode]bool{}
	for _, key := range keys {
		parts := strings.Split(key, ".")
		node := root
		for i, part := range parts {
			var value ast.Node
			for _, entry := range node.Values {
				if entry.Key.GetToken().Value == part {
					value = entry.Value
					break
				}
			}
			if i == len(parts)-1 || value == nil {
				break
			}
			child, ok := value.(*ast.MappingNode)
			if !ok {
				break
			}
			if child.IsFlowStyle {
				expand[child] = true
			}
			node = child
		}
	}
	if len(expand) == 0 {
		return raw, nil
	}
	var align func(ast.Node, int)
	align = func(node ast.Node, parentColumn int) {
		switch value := node.(type) {
		case *ast.MappingNode:
			if expand[value] {
				value.IsFlowStyle = false
				for _, entry := range value.Values {
					entry.IsFlowStyle = false
					entry.AddColumn(parentColumn + 2 - entry.Key.GetToken().Position.Column)
				}
			}
			for _, entry := range value.Values {
				align(entry.Value, entry.Key.GetToken().Position.Column)
			}
		case *ast.SequenceNode:
			for _, item := range value.Values {
				align(item, item.GetToken().Position.Column)
			}
		}
	}
	align(root, -1)
	next := []byte(file.String())
	var before, after any
	if err := yaml.Unmarshal(raw, &before); err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(next, &after); err != nil {
		return nil, fmt.Errorf("expand inline map: %w", err)
	}
	if !reflect.DeepEqual(before, after) {
		return nil, fmt.Errorf("expanding an inline map changed its values")
	}
	return next, nil
}
