package yamlx

import (
	"bytes"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
	"github.com/goccy/go-yaml/token"
)

var paddedIntegerText = regexp.MustCompile(`^[+-]?0[0-9_]*[0-9][0-9_]*$`)

// Cheap token-boundary screen so standard dates, rates and integers do not
// cause an extra parse. The AST still decides which matches are scalars.
var possiblePaddedInteger = regexp.MustCompile(`(?m)(^|[ \t\[\]{},:])[+-]?0[0-9_]*[0-9][0-9_]*($|[ \t\r\[\]{},:#])`)

// paddedInteger returns the decimal spelling, without YAML's digit
// separators. Explicit base prefixes and quoted strings do not use this
// rule. The caller keeps the original token for Code and diagnostics.
func paddedInteger(s string) (string, bool) {
	if !paddedIntegerText.MatchString(s) {
		return "", false
	}
	s = strings.ReplaceAll(s, "_", "")
	digits := strings.TrimLeft(strings.TrimLeft(s, "+-"), "0")
	if digits == "" {
		return "0", true
	}
	if s[0] == '-' {
		return "-" + digits, true
	}
	return digits, true
}

func decimalInteger(s string) (any, error) {
	if strings.HasPrefix(s, "-") {
		return strconv.ParseInt(s, 10, 64)
	}
	return strconv.ParseUint(strings.TrimPrefix(s, "+"), 10, 64)
}

// normalizedDecode uses the library's usual decoder for ordinary files.
// When a numeric spelling needs the project's rules, adjust the parsed
// scalar's value rather than its token. A Code then still sees its original
// spelling, including unquoted leading zeros and explicit base prefixes.
func normalizedDecode(raw []byte, v any, opts ...yaml.DecodeOption) error {
	if possiblePaddedInteger.Match(raw) || bytes.Contains(raw, []byte("!!int")) || bytes.Contains(raw, []byte("!!float")) {
		f, err := parser.ParseBytes(raw, 0)
		if err == nil && len(f.Docs) > 0 && f.Docs[0].Body != nil {
			anchors := make(map[string]ast.Node)
			var issue error
			body, changed := normalizeNumbers(f.Docs[0].Body, anchors, &issue)
			if issue != nil {
				return issue
			}
			if changed {
				return yaml.NewDecoder(bytes.NewReader(nil), opts...).DecodeFromNode(body, v)
			}
		}
	}
	return yaml.NewDecoder(bytes.NewReader(raw), opts...).Decode(v)
}

func normalizeNumbers(n ast.Node, anchors map[string]ast.Node, issue *error) (ast.Node, bool) {
	changed := false
	visit := func(next ast.Node) ast.Node {
		value, adjusted := normalizeNumbers(next, anchors, issue)
		changed = changed || adjusted
		return value
	}
	switch x := n.(type) {
	case *ast.MappingNode:
		for _, v := range x.Values {
			visit(v)
		}
	case *ast.MappingValueNode:
		x.Key = visit(x.Key).(ast.MapKeyNode)
		x.Value = visit(x.Value)
	case *ast.MappingKeyNode:
		x.Value = visit(x.Value)
	case *ast.SequenceNode:
		for i, v := range x.Values {
			x.Values[i] = visit(v)
		}
	case *ast.AnchorNode:
		x.Value = visit(x.Value)
		anchors[x.Name.GetToken().Value] = x.Value
	case *ast.TagNode:
		if _, numeric := numericTag(x); numeric {
			v, reason := taggedNumber(x, anchors)
			if v != nil {
				materializeTagNumber(v)
				return v, true
			}
			if *issue == nil {
				*issue = scalarError(x.Value, numericSetting(strings.TrimPrefix(x.GetPath(), "$.")), "", reason)
			}
		} else {
			x.Value = visit(x.Value)
		}
	case *ast.IntegerNode:
		if s, padded := paddedInteger(x.Token.Value); padded {
			if v, err := decimalInteger(s); err == nil {
				x.Value = v
				return x, true
			}
		}
	case *ast.StringNode:
		if x.Token.Type != token.StringType {
			break
		}
		if s, padded := paddedInteger(x.Value); padded {
			if v, err := decimalInteger(s); err == nil {
				return &ast.IntegerNode{BaseNode: x.BaseNode, Token: x.Token, Value: v}, true
			}
		}
	}
	return n, changed
}

func numericTag(n *ast.TagNode) (integer, numeric bool) {
	if n.Directive == nil {
		switch token.ReservedTagKeyword(n.Start.Value) {
		case token.IntegerTag:
			return true, true
		case token.FloatTag:
			return false, true
		}
	}
	return false, false
}

// taggedNumber validates by tag, not by the token class the parser gave
// the underlying value. In particular a quoted value can be a number
// when explicitly tagged. Resolving here avoids the decoder's unchecked
// conversion to zero or saturation and preserves the full integer range.
func taggedNumber(n *ast.TagNode, anchors map[string]ast.Node) (ast.Node, string) {
	return resolveTaggedNumber(n, anchors, 0)
}

func resolveTaggedNumber(n *ast.TagNode, anchors map[string]ast.Node, depth int) (ast.Node, string) {
	integer, _ := numericTag(n)
	text := taggedNumberText(n.Value, anchors, depth+1)
	switch strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(text, "+"), "-")) {
	case ".nan", ".inf":
		return nil, ErrNotFinite.Error()
	}
	if plainNonFinite(text) {
		return nil, ErrNotFinite.Error()
	}
	original := n.Value
	if anchor, ok := original.(*ast.AnchorNode); ok {
		original = anchor.Value
	}
	tk := original.GetToken()
	var scalar ast.Node
	if integer {
		value, err := decimalInteger(text)
		if err != nil {
			return nil, "is not a whole number"
		}
		scalar = &ast.IntegerNode{BaseNode: n.BaseNode, Token: tk, Value: value}
	} else {
		value, err := ParseFinite(text)
		switch {
		case errors.Is(err, strconv.ErrRange):
			return nil, ErrNotFinite.Error()
		case err != nil:
			return nil, "is not a number"
		}
		scalar = &ast.FloatNode{BaseNode: n.BaseNode, Token: tk, Value: value}
	}
	if a, ok := n.Value.(*ast.AnchorNode); ok {
		bound := *a
		bound.Value = scalar
		anchors[a.Name.GetToken().Value] = scalar
		return &bound, ""
	}
	return scalar, ""
}

// The library passes an AST's original token text to byte-based custom
// decoders. Its old text may be a literal block marker, an alias, or a tag
// prefix rather than the checked number. Keep the original position and
// surrounding spacing, but make the replacement node's own token numeric.
func materializeTagNumber(n ast.Node) {
	var text string
	var typ token.Type
	switch x := n.(type) {
	case *ast.AnchorNode:
		materializeTagNumber(x.Value)
		return
	case *ast.IntegerNode:
		typ = token.IntegerType
		switch value := x.Value.(type) {
		case int64:
			text = strconv.FormatInt(value, 10)
		case uint64:
			text = strconv.FormatUint(value, 10)
		}
	case *ast.FloatNode:
		typ = token.FloatType
		text = strconv.FormatFloat(x.Value, 'f', -1, 64)
		if !strings.Contains(text, ".") {
			text += ".0"
		}
	default:
		return
	}
	tk := n.GetToken()
	old := strings.TrimSpace(tk.Origin)
	if old != "" {
		tk.Origin = strings.Replace(tk.Origin, old, text, 1)
	} else {
		tk.Origin += text
	}
	tk.Value, tk.Type = text, typ
}

// taggedNumberText peels wrappers that still hold a single scalar. Limit
// alias and tag recursion separately from the file's syntactic depth.
func taggedNumberText(v ast.Node, anchors map[string]ast.Node, depth int) string {
	if depth > MaxYAMLDepth {
		return ""
	}
	switch x := v.(type) {
	case *ast.AliasNode:
		return taggedNumberText(anchors[x.Value.GetToken().Value], anchors, depth+1)
	case *ast.AnchorNode:
		return taggedNumberText(x.Value, anchors, depth+1)
	case *ast.TagNode:
		if _, numeric := numericTag(x); numeric {
			value, reason := resolveTaggedNumber(x, anchors, depth+1)
			if value != nil {
				if a, ok := value.(*ast.AnchorNode); ok {
					value = a.Value
				}
				switch f := value.(type) {
				case *ast.FloatNode:
					return strconv.FormatFloat(f.Value, 'g', -1, 64)
				default:
					return taggedNumberText(value, anchors, depth+1)
				}
			}
			if reason == ErrNotFinite.Error() {
				return ".nan"
			}
		} else if token.ReservedTagKeyword(x.Start.Value) == token.StringTag {
			if f, ok := x.Value.(*ast.FloatNode); ok {
				return strconv.FormatFloat(f.Value, 'g', -1, 64)
			}
			return taggedNumberText(x.Value, anchors, depth+1)
		}
	case *ast.IntegerNode:
		if s, ok := paddedInteger(x.Token.Value); ok {
			return s
		}
		switch value := x.Value.(type) {
		case int64:
			return strconv.FormatInt(value, 10)
		case uint64:
			return strconv.FormatUint(value, 10)
		}
	case *ast.StringNode:
		return x.Value
	case *ast.LiteralNode:
		return x.Value.Value
	case *ast.FloatNode:
		return x.Token.Value
	case *ast.NanNode, *ast.InfinityNode:
		return ".nan"
	}
	return ""
}
