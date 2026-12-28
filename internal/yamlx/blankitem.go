package yamlx

// A blank inside a list of numbers ([0.1, ~, 0.05], or a "-" with nothing
// after it): the decoder reads it as 0, a number nobody wrote. checkBlankItems
// walks the document beside the destination's type after a decode, as
// checkNumbers does, and refuses it at its key. A list left blank as a
// whole, and an empty one ([]), keep their meanings.

import (
	"bytes"
	"fmt"
	"reflect"
	"regexp"
	"strconv"

	"github.com/goccy/go-yaml/ast"
)

// possibleBlank reports whether raw may hold a blank list item: after a "["
// or a ",", or a "-" that starts an item, a null, a tag, an anchor, an alias
// or a comment, or nothing. A document with none is not parsed for it. (A
// key's own null, which the canonical form writes for each blank key, is not
// one.)
func possibleBlank(raw []byte) bool {
	for i, c := range raw {
		dash := c == '-' && (i == 0 || raw[i-1] == ' ' || raw[i-1] == '\t' || raw[i-1] == '\n')
		if c != '[' && c != ',' && !dash {
			continue
		}
		j := i + 1
		for j < len(raw) && (raw[j] == ' ' || raw[j] == '\t' || raw[j] == '\r' || !dash && raw[j] == '\n') {
			j++
		}
		if j == len(raw) {
			if dash {
				return true
			}
			continue
		}
		switch raw[j] {
		case '~', '!', '&', '*', '#':
			return true
		case '\n':
			return true // (a dash's: skipped above for the others)
		case 'n', 'N':
			if w := raw[j:min(j+4, len(raw))]; bytes.EqualFold(w, []byte("null")) {
				return true
			}
		}
	}
	return false
}

// ruleValue is the path of a rule's value ($.lapse.rates[0].value).
var ruleValue = regexp.MustCompile(`^(.*)\[(\d+)\]\.value$`)

// itemIndex is a list index in a path.
var itemIndex = regexp.MustCompile(`\[(\d+)\]`)

// checkBlankItems is the first blank item of a list of numbers in body, the
// document decoded into v, as a KeyTypeError; nil when there is none.
func checkBlankItems(body ast.Node, v any) error {
	t := reflect.TypeOf(v)
	if t == nil {
		return nil
	}
	b := blanks{anchors: map[string]ast.Node{}}
	ast.Walk(visitFunc(func(n ast.Node) bool {
		if a, ok := n.(*ast.AnchorNode); ok && a.Name != nil {
			b.anchors[a.Name.String()] = a.Value
		}
		return true
	}), body)
	return b.at(body, t, nil)
}

// BlankItemsAt is checkBlankItems for a value a custom UnmarshalYAML decoded
// from node n itself (see WholeNumbersAt).
func BlankItemsAt(n ast.Node, v any) error {
	t := reflect.TypeOf(v)
	if n == nil || t == nil {
		return nil
	}
	return blanks{rules: true}.at(n, t, nil)
}

// blanks is one look for blank items: the document's anchors, for an alias to
// a blank, and whether its nodes are a varying key's rules.
type blanks struct {
	anchors map[string]ast.Node
	rules   bool
}

// blank reports whether an item is one, through its tag, anchor or alias.
func (b blanks) blank(n ast.Node) bool {
	for range 8 { // (an alias may name an alias)
		switch x := n.(type) {
		case *ast.NullNode:
			return true
		case *ast.TagNode:
			n = x.Value
		case *ast.AnchorNode:
			n = x.Value
		case *ast.AliasNode:
			n = b.anchors[x.Value.String()]
		default:
			return false
		}
	}
	return false
}

// at checks node n decoded into type t; at is the place of n in the lists of
// numbers around it, from 1.
func (b blanks) at(n ast.Node, t reflect.Type, at []int) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch x := n.(type) {
	case *ast.TagNode:
		return b.at(x.Value, t, at)
	case *ast.AnchorNode:
		return b.at(x.Value, t, at)
	case *ast.DocumentNode:
		return b.at(x.Body, t, at)
	}
	seq, isList := n.(*ast.SequenceNode)
	if decodesItself(t) && (isList || t.Kind() != reflect.Struct) {
		// A type that reads its own YAML, given a list: what its items are
		// is not declared, so they are read by what they hold.
		if isList && b.listOfNumbers(seq) {
			return b.blankIn(seq, at)
		}
		return nil
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		if !isList {
			return nil
		}
		if isNumberKind(t.Elem().Kind()) && !decodesItself(t.Elem()) {
			return b.blankIn(seq, at)
		}
		if k := t.Elem().Kind(); k != reflect.Slice && k != reflect.Array {
			at = nil // the items' own lists, each under its key
		}
		for i, item := range seq.Values {
			place := at
			if k := t.Elem().Kind(); k == reflect.Slice || k == reflect.Array {
				place = append(append([]int(nil), at...), i+1)
			}
			if err := b.at(item, t.Elem(), place); err != nil {
				return err
			}
		}
	case reflect.Map:
		for _, kv := range mappingValues(n) {
			if err := b.at(kv.Value, t.Elem(), nil); err != nil {
				return err
			}
		}
	case reflect.Struct:
		for _, kv := range mappingValues(n) {
			if kv.Key == nil || kv.Key.GetToken() == nil {
				continue
			}
			if ft, ok := fieldType(t, kv.Key.GetToken().Value); ok {
				if err := b.at(kv.Value, ft, nil); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func isNumberKind(k reflect.Kind) bool {
	return isWholeKind(k) || k == reflect.Float32 || k == reflect.Float64
}

// listOfNumbers reports whether a list holds numbers and blanks only, or
// blanks only.
func (b blanks) listOfNumbers(s *ast.SequenceNode) bool {
	for _, item := range s.Values {
		switch item.(type) {
		case *ast.IntegerNode, *ast.FloatNode:
		default:
			if !b.blank(item) {
				return false
			}
		}
	}
	return true
}

// blankIn is the first blank item of a list of numbers.
func (b blanks) blankIn(s *ast.SequenceNode, at []int) error {
	for i, item := range s.Values {
		if !b.blank(item) {
			continue
		}
		tk := item.GetToken()
		path, rule := s.GetPath(), ""
		if m := ruleValue.FindStringSubmatch(path); b.rules && m != nil { // a varying key's rule
			path, rule = m[1], "rule "+fromOne(m[2])+": "
		}
		if len(at) == 0 { // the items it is in, which the key does not say
			items := ""
			for _, m := range itemIndex.FindAllStringSubmatch(path, -1) {
				items += "item " + fromOne(m[1]) + ": "
			}
			rule = items + rule
		}
		key := keyPath(path)
		if tk == nil || tk.Position == nil {
			tk = s.GetToken()
		}
		if key == "" {
			key = "the list"
		}
		place := fmt.Sprintf("number %d", i+1)
		for j := len(at) - 1; j >= 0; j-- {
			place += fmt.Sprintf(" of item %d", at[j])
		}
		v := &ValueError{Key: key, Rule: rule + place + " in the list is blank: give a number (0 for none)"}
		return &KeyTypeError{Line: tk.Position.Line, Column: tk.Position.Column, Key: key, Msg: v.Error(), value: v}
	}
	return nil
}

// BlankItem is the error for number n (from 1) of the list at key left blank,
// for a list whose loader finds it itself.
func BlankItem(key string, n int) error {
	return &ValueError{Key: key, Rule: fmt.Sprintf("number %d in the list is blank: give a number (0 for none)", n)}
}

// fromOne is a path's index, from 0, as a person counts.
func fromOne(index string) string {
	n, _ := strconv.Atoi(index)
	return strconv.Itoa(n + 1)
}
