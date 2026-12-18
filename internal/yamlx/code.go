package yamlx

import (
	"strings"

	"github.com/goccy/go-yaml/ast"
)

// Code reads the text of a YAML scalar used as an identifier. It keeps the
// spelling of an unquoted scalar rather than formatting the number or flag
// that YAML normally reads from it. Only surrounding whitespace is removed.
type Code string

func (c *Code) UnmarshalYAML(unmarshal func(any) error) error {
	var n ast.Node
	if err := unmarshal(&n); err != nil {
		return err
	}
	switch x := n.(type) {
	case *ast.StringNode:
		*c = Code(strings.TrimSpace(x.Value))
	case *ast.LiteralNode:
		*c = Code(strings.TrimSpace(x.Value.Value))
	case *ast.IntegerNode, *ast.FloatNode, *ast.BoolNode, *ast.InfinityNode, *ast.NanNode:
		*c = Code(strings.TrimSpace(n.GetToken().Value))
	default:
		// Let the decoder handle nulls, aliases and explicitly tagged
		// values as before, or report a non-scalar where a code is needed.
		var text string
		if err := unmarshal(&text); err != nil {
			return err
		}
		*c = Code(strings.TrimSpace(text))
	}
	return nil
}
