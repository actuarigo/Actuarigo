package yamlx

// Type mismatches: the decoder's "cannot unmarshal []interface {} into Go
// struct field liabilityFile.PostLevelTerm of type string" names Go types
// and fields, not the file's keys. Decode turns it into a KeyTypeError,
// which names the key path in the file and what the key takes.

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
	"github.com/goccy/go-yaml/token"
)

// KeyTypeError is a value of the wrong form for its key: the key path in
// the file (dotted, without list indexes) and its position.
type KeyTypeError struct {
	Line, Column int
	Key          string
	Msg          string // the key path and what it takes
	// value is the check the value broke, when it is one (a blank in a list
	// of numbers): a save on the page is then refused, not only reported.
	value *ValueError
}

// at is the error at its place in the user's file.
func (e *KeyTypeError) at(file string, line int) error {
	if e.value != nil {
		return fmt.Errorf("%s:%d: %w", file, line, e.value)
	}
	return fmt.Errorf("%s:%d: %s", file, line, e.Msg)
}

func (e *KeyTypeError) Error() string {
	return fmt.Sprintf("[%d:%d] %s", e.Line, e.Column, e.Msg)
}

// keyTypeError reads a decoder TypeError against the document it came
// from; nil when err is not one, or its node is not found.
func keyTypeError(raw []byte, err error) *KeyTypeError {
	var te *yaml.TypeError
	var ne *yaml.UnexpectedNodeTypeError
	var tk *token.Token
	switch {
	case errors.As(err, &te):
		tk = te.Token
	case errors.As(err, &ne):
		tk = ne.Token
	}
	if tk == nil {
		return nil
	}
	pos := tk.Position
	f, perr := parser.ParseBytes(raw, 0)
	if perr != nil {
		return nil
	}
	var found ast.Node
	for _, d := range f.Docs {
		ast.Walk(visitFunc(func(n ast.Node) bool {
			if found != nil {
				return false
			}
			if tk := n.GetToken(); tk != nil && tk.Position.Line == pos.Line && tk.Position.Column == pos.Column {
				if _, isKV := n.(*ast.MappingValueNode); !isKV {
					found = n
					return false
				}
			}
			return true
		}), d)
	}
	if found == nil {
		return nil
	}
	key := keyPath(found.GetPath())
	if key == "" {
		return nil
	}
	msg := ""
	if te != nil {
		msg = typeMessage(key, found, te.DstType)
	} else {
		msg = fmt.Sprintf("%s takes %s, not %s", key, describeNodeType(ne.Expected), describeNode(found))
	}
	return &KeyTypeError{Line: pos.Line, Column: pos.Column, Key: key, Msg: msg}
}

type visitFunc func(ast.Node) bool

func (f visitFunc) Visit(n ast.Node) ast.Visitor {
	if !f(n) {
		return nil
	}
	return f
}

// keyPath is a node's path ($.a.b[0].c) as a dotted key (a.b.c).
func keyPath(p string) string {
	p = strings.TrimPrefix(strings.TrimPrefix(p, "$"), ".")
	var b strings.Builder
	depth := 0
	for _, r := range p {
		switch {
		case r == '[':
			depth++
		case r == ']':
			depth--
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), ".")
}

// typeMessage says what a key takes, given the value written there.
func typeMessage(key string, got ast.Node, want reflect.Type) string {
	for want.Kind() == reflect.Pointer {
		want = want.Elem()
	}
	if s, ok := got.(*ast.SequenceNode); ok && isScalar(want) {
		if len(s.Values) > 0 && isRule(s.Values[0]) {
			return fmt.Sprintf("%s takes one value; it cannot vary by rule", key)
		}
		return fmt.Sprintf("%s takes one value (%s), not a list", key, describe(want))
	}
	return fmt.Sprintf("%s takes %s, not %s", key, describe(want), describeNode(got))
}

func isScalar(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.String, reflect.Bool, reflect.Float32, reflect.Float64,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return true
	}
	return false
}

// isRule reports whether a list item is a rule: a mapping with a value key.
func isRule(n ast.Node) bool {
	var vs []*ast.MappingValueNode
	switch m := n.(type) {
	case *ast.MappingNode:
		vs = m.Values
	case *ast.MappingValueNode:
		vs = []*ast.MappingValueNode{m}
	}
	for _, v := range vs {
		if v.Key != nil && v.Key.GetToken() != nil && v.Key.GetToken().Value == "value" {
			return true
		}
	}
	return false
}

func describe(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return "a word or text"
	case reflect.Bool:
		return "true or false"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "a whole number"
	case reflect.Slice, reflect.Array:
		return "a list of " + plural(t.Elem())
	case reflect.Struct, reflect.Map:
		return "a block of keys"
	}
	return "a value of another form"
}

func plural(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return "words"
	case reflect.Bool:
		return "true or false values"
	case reflect.Float32, reflect.Float64:
		return "numbers"
	case reflect.Slice, reflect.Array:
		return "lists"
	case reflect.Struct, reflect.Map:
		return "blocks"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "whole numbers"
	}
	return "values"
}

func describeNode(n ast.Node) string {
	switch n.(type) {
	case *ast.SequenceNode:
		return "a list"
	case *ast.MappingNode, *ast.MappingValueNode:
		return "a block of keys"
	case *ast.BoolNode:
		return "true or false"
	case *ast.IntegerNode, *ast.FloatNode:
		return "a number"
	case *ast.NullNode:
		return "an empty value"
	}
	if tk := n.GetToken(); tk != nil {
		return fmt.Sprintf("%q", tk.Value)
	}
	return "this value"
}

func describeNodeType(t ast.NodeType) string {
	switch t {
	case ast.SequenceType:
		return "a list"
	case ast.MappingType, ast.MappingValueType:
		return "a block of keys"
	case ast.StringType:
		return "a word or text"
	case ast.IntegerType, ast.FloatType:
		return "a number"
	case ast.BoolType:
		return "true or false"
	}
	return "a value of another form"
}
