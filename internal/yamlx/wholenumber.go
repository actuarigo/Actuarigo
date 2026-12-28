package yamlx

// Whole numbers: the decoder converts a fractional number at a whole-number
// destination by dropping its fraction (30.5 reads 30). checkNumbers
// walks the document beside the destination's type after a decode and
// refuses such a value at its key, so a fraction is never silently rounded
// down: written in a file, inherited through extends, or produced by an
// operator ({times: 1.1} over 12).

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// checkNumbers checks the document raw, decoded into v, against v's type: a
// fractional number at a whole-number field, then a blank in a list of numbers
// (blankitem.go). It is parsed once for both, and not where neither can be.
func checkNumbers(raw []byte, v any) error {
	t := reflect.TypeOf(v)
	if t == nil {
		return nil
	}
	whole, blank := hasWholeNumber(t, map[reflect.Type]bool{}), possibleBlank(raw)
	if !whole && !blank {
		return nil
	}
	f, err := parser.ParseBytes(raw, 0)
	if err != nil || len(f.Docs) == 0 || f.Docs[0].Body == nil {
		return nil
	}
	if whole {
		if err := wholeAt(f.Docs[0].Body, t); err != nil {
			return err
		}
	}
	if blank {
		return checkBlankItems(f.Docs[0].Body, v)
	}
	return nil
}

// WholeNumbersAt is checkNumbers for a value a custom UnmarshalYAML
// decoded from node n itself (the decoder's unmarshal callback skips Decode's
// check): the first fractional number at a whole-number field of v.
func WholeNumbersAt(n ast.Node, v any) error {
	t := reflect.TypeOf(v)
	if n == nil || t == nil || !hasWholeNumber(t, map[reflect.Type]bool{}) {
		return nil
	}
	return wholeAt(n, t)
}

var (
	bytesUnmarshaler     = reflect.TypeOf((*yaml.BytesUnmarshaler)(nil)).Elem()
	bytesUnmarshalerCtx  = reflect.TypeOf((*yaml.BytesUnmarshalerContext)(nil)).Elem()
	ifaceUnmarshaler     = reflect.TypeOf((*yaml.InterfaceUnmarshaler)(nil)).Elem()
	ifaceUnmarshalerCtx  = reflect.TypeOf((*yaml.InterfaceUnmarshalerContext)(nil)).Elem()
	nodeUnmarshaler      = reflect.TypeOf((*yaml.NodeUnmarshaler)(nil)).Elem()
	nodeUnmarshalerCtx   = reflect.TypeOf((*yaml.NodeUnmarshalerContext)(nil)).Elem()
	customUnmarshalTypes = []reflect.Type{bytesUnmarshaler, bytesUnmarshalerCtx, ifaceUnmarshaler, ifaceUnmarshalerCtx, nodeUnmarshaler, nodeUnmarshalerCtx}
)

// decodesItself reports whether t reads its own YAML (an UnmarshalYAML
// method): the check leaves its value to it.
func decodesItself(t reflect.Type) bool {
	p := reflect.PointerTo(t)
	for _, u := range customUnmarshalTypes {
		if t.Implements(u) || p.Implements(u) {
			return true
		}
	}
	return false
}

func isWholeKind(k reflect.Kind) bool {
	switch k {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return true
	}
	return false
}

// hasWholeNumber reports whether a value of type t can hold a whole number
// the decoder fills, so a document with none is not parsed twice.
func hasWholeNumber(t reflect.Type, seen map[reflect.Type]bool) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if seen[t] {
		return false
	}
	seen[t] = true
	if decodesItself(t) {
		return false
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		return hasWholeNumber(t.Elem(), seen)
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			if sf := t.Field(i); sf.IsExported() && hasWholeNumber(sf.Type, seen) {
				return true
			}
		}
		return false
	}
	return isWholeKind(t.Kind())
}

// wholeAt checks node n decoded into type t.
func wholeAt(n ast.Node, t reflect.Type) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if decodesItself(t) {
		return nil
	}
	switch x := n.(type) {
	case *ast.TagNode:
		return wholeAt(x.Value, t)
	case *ast.AnchorNode:
		return wholeAt(x.Value, t)
	case *ast.DocumentNode:
		return wholeAt(x.Body, t)
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		if s, ok := n.(*ast.SequenceNode); ok {
			for _, item := range s.Values {
				if err := wholeAt(item, t.Elem()); err != nil {
					return err
				}
			}
		}
	case reflect.Map:
		for _, kv := range mappingValues(n) {
			if err := wholeAt(kv.Value, t.Elem()); err != nil {
				return err
			}
		}
	case reflect.Struct:
		for _, kv := range mappingValues(n) {
			if kv.Key == nil || kv.Key.GetToken() == nil {
				continue
			}
			if ft, ok := fieldType(t, kv.Key.GetToken().Value); ok {
				if err := wholeAt(kv.Value, ft); err != nil {
					return err
				}
			}
		}
	default:
		if isWholeKind(t.Kind()) {
			return wholeScalar(n)
		}
	}
	return nil
}

func mappingValues(n ast.Node) []*ast.MappingValueNode {
	switch m := n.(type) {
	case *ast.MappingNode:
		return m.Values
	case *ast.MappingValueNode:
		return []*ast.MappingValueNode{m}
	case *ast.TagNode:
		return mappingValues(m.Value)
	case *ast.AnchorNode:
		return mappingValues(m.Value)
	}
	return nil
}

// fieldType is the type of struct t's field for key, as the decoder names
// fields: the yaml (or json) tag's name, else the field name in lower case;
// inline fields are searched through.
func fieldType(t reflect.Type, key string) (reflect.Type, bool) {
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		tag := sf.Tag.Get("yaml")
		if tag == "" {
			tag = sf.Tag.Get("json")
		}
		if tag == "-" {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		inline := false
		for _, o := range strings.Split(opts, ",") {
			inline = inline || o == "inline"
		}
		if inline {
			ft := sf.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				if got, ok := fieldType(ft, key); ok {
					return got, true
				}
			}
			continue
		}
		if name == "" {
			name = strings.ToLower(sf.Name)
		}
		if name == key {
			return sf.Type, true
		}
	}
	return nil, false
}

// wholeScalar refuses a number with a fraction (30.5, or "30.5" in quotes,
// which the decoder also truncates); 30.0 and 3e1 are whole and pass.
func wholeScalar(n ast.Node) error {
	var f float64
	switch x := n.(type) {
	case *ast.FloatNode:
		f = x.Value
	case *ast.StringNode:
		v, err := strconv.ParseFloat(strings.TrimSpace(x.Value), 64)
		if err != nil {
			return nil
		}
		f = v
	default:
		return nil
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || f == math.Trunc(f) {
		return nil
	}
	tk := n.GetToken()
	key := keyPath(n.GetPath())
	if tk == nil || key == "" {
		return nil
	}
	return &KeyTypeError{
		Line: tk.Position.Line, Column: tk.Position.Column, Key: key,
		Msg: fmt.Sprintf("%s takes a whole number, not %s", key, strings.TrimSpace(tk.Value)),
	}
}
