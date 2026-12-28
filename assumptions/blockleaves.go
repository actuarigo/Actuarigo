package assumptions

// Numbers inside a block read from the in-force file. An assumption whose
// value is a block (a Varying whose value is a struct: the crediting rules,
// a market value adjustment, a dynamic lapse, ...) can take any number
// leaf of the block from an in-force attribute, per record, in the same
// form as a whole number assumption:
//
//	crediting:
//	  guarantee_months: 12
//	  stub:    {rate: 0.03}
//	  renewal: {rate: {from_inforce: renewal_rate, default: 0.03}}
//	  floor:   {from_inforce: guaranteed_min_rate, default: 0.01}
//
// The loader finds those leaves by walking the YAML node alongside the
// block's Go type (blockLeafSites): a mapping with from_inforce where the
// type holds a number (float64 or int, through pointers). The block is then
// decoded with each leaf's default (0 without one) in its place, and the
// rule keeps the leaves (leafRead). For (a policy's value) copies the
// decoded block, sets each leaf from the record's attribute, and runs the
// loader's conversions and checks (the rule's read, which MapVarying and
// Validate wrap) on it: once per policy, never in a month loop. A block
// without such a leaf decodes as before and costs nothing more per policy.
//
// The map form is taken only where the leaf is a number: anywhere else
// (a list, text, a nested varies-by assumption, which reads its own) it is
// left to the decoder, which refuses it as an unknown key. Vectors (rates
// by policy year) are out of scope: a per-policy vector is another feature.

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// leafRead is a number leaf of a block read from an in-force attribute.
type leafRead struct {
	key  string // the leaf's dotted key in the block (floor, renewal.rate), for messages
	path []int  // the field indexes from the block's struct to the number, through pointers
	from string // the in-force attribute; "" for a table (UI03: {from_table: file})
	// pending is a from_table decoded and not yet read; table is it read,
	// the leaf's value per policy (resolveTables, ratetable.go).
	pending *pendingTable
	table   *Varying[float64]
	// vector: the leaf is a list by policy year ([]float64, UI03): read
	// from an attribute it is that number for every year, from a table
	// (vtable) the policy's row by policy year.
	vector     bool
	vtable     *Varying[[]float64]
	def        float64
	hasDefault bool
	integer    bool // the leaf is a whole number (guarantee_months)
	// rules: table holds the leaf's own rule list (Varies by…, UI03
	// items.go), not a table's values.
	rules bool
	// blank: the leaf is a pointer given no default, decoded as left out
	// (the item's own blank meaning) in the block the loader builds.
	blank bool
	// idle: the leaf's blank stands for no number beside the block's other
	// keys (yamlx.BlankDefault.Beside), so an operator does not reach it.
	idle bool
	// ops are the operators a file merged over this one applies to the
	// value read (apply, yamlx operators.go: SN1a); a table's are its
	// pending's.
	ops []yamlx.Op
	// leaveOut: a policy the read gives no value (leftOut) has the leaf
	// left out, the item's own blank meaning (ItemReads.LeaveOut), not an
	// error; words name the leaf and meaning says what that is, for the
	// run log's count.
	leaveOut       bool
	words, meaning string
}

// mappingForm is a block type with its own UnmarshalYAML whose mapping form
// decodes into one exported field (a rate source in a credited rate that
// can also be a list): the walk for leaves continues into that field.
type mappingForm interface{ mappingField() string }

var mappingFormType = reflect.TypeFor[mappingForm]()

// leafStruct is a block type with its own UnmarshalYAML whose mapping form
// decodes into the struct itself (an index strategy's index, which may
// also be a name): the walk for leaves continues into its fields.
type leafStruct interface{ LeafStruct() }

var leafStructType = reflect.TypeFor[leafStruct]()

// ownDecoderWalked reports whether a type with its own decoder is walked
// for leaves as a plain struct (leafStruct).
func ownDecoderWalked(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return reflect.PointerTo(t).Implements(leafStructType)
}

// blockType is the struct a Varying's value is, through pointers; nil when
// the value is not a block.
func blockType(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || isVaryingType(t) {
		return nil
	}
	return t
}

// isVaryingType reports whether t is a Varying or HoldingRules, which read
// their own from_inforce.
func isVaryingType(t reflect.Type) bool {
	return t.PkgPath() == "github.com/actuarigo/actuarigo/assumptions" &&
		(strings.HasPrefix(t.Name(), "Varying[") || strings.HasPrefix(t.Name(), "HoldingRules["))
}

// hasOwnDecoder reports whether t (a struct, or a pointer to one) decodes
// itself.
func hasOwnDecoder(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return reflect.PointerTo(t).Implements(unmarshalerType) && !ownDecoderWalked(t)
}

var unmarshalerType = reflect.TypeFor[interface{ UnmarshalYAML(func(any) error) error }]()

// isNumberLeaf reports whether t is a number a leaf can hold (through
// pointers) and whether it is whole.
func isNumberLeaf(t reflect.Type) (ok, integer bool) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Float64:
		return true, false
	case reflect.Int:
		return true, true
	}
	return false, false
}

// isVectorLeaf reports whether t is a list by policy year a leaf can hold
// ([]float64, through pointers).
func isVectorLeaf(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Float64
}

// yamlFieldIndex is the field index path of the key in struct t, through
// inline fields; nil when t has no such key.
func yamlFieldIndex(t reflect.Type, key string) []int {
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if strings.Contains(opts, "inline") {
			ft := f.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				if sub := yamlFieldIndex(ft, key); sub != nil {
					return append([]int{i}, sub...)
				}
			}
			continue
		}
		if name == key {
			return []int{i}
		}
	}
	return nil
}

// BlockLeaf is a number leaf of a block-valued assumption: its key in the
// block and whether it is whole.
type BlockLeaf struct {
	Key     string
	Integer bool
	// Vector: a list by policy year (UI03), read as one number for every
	// year from an attribute, or by policy year from a table.
	Vector bool
}

// BlockLeaves lists every number leaf of block type t that can be read
// from the in-force file, in field order (the inventory: a test keeps it).
func BlockLeaves(t reflect.Type, prefix string) []BlockLeaf {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if hasOwnDecoder(t) {
		if !reflect.PointerTo(t).Implements(mappingFormType) {
			return nil
		}
		f, _ := t.FieldByName(reflect.New(t).Interface().(mappingForm).mappingField())
		return BlockLeaves(f.Type, prefix)
	}
	return fieldLeaves(t, prefix)
}

// fieldLeaves is BlockLeaves of struct t's fields, whatever decodes t.
func fieldLeaves(t reflect.Type, prefix string) []BlockLeaf {
	var out []BlockLeaf
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if strings.Contains(opts, "inline") {
			out = append(out, BlockLeaves(f.Type, prefix)...)
			continue
		}
		if name == "" || name == "-" || f.Tag.Get("deprecated") != "" {
			continue
		}
		if ok, integer := isNumberLeaf(f.Type); ok {
			out = append(out, BlockLeaf{Key: prefix + name, Integer: integer})
			continue
		}
		if isVectorLeaf(f.Type) {
			out = append(out, BlockLeaf{Key: prefix + name, Vector: true})
			continue
		}
		if sub := blockType(f.Type); sub != nil {
			out = append(out, BlockLeaves(sub, prefix+name+".")...)
		}
	}
	return out
}

// BlockNumber is a number inside a block of a liability file that a policy
// can read its own value of: the block or the list item holding it is then
// made anew for each policy (readLeaves, ItemPolicy.For).
type BlockNumber struct {
	Block string // the key of the block or the list ("riders[]")
	BlockLeaf
	// Own: an assumption of its own inside a list's item or a GLWB design
	// (a Varying there), which VariedNumbers leaves out.
	Own bool
}

// BlockNumbers are the numbers inside the liability file's blocks, from the
// file's shape: those of every assumption whose value is a block, and of
// every list item that keeps its reads (ItemReads). Beside VariedNumbers,
// which are the numbers that are a whole assumption.
func BlockNumbers() []BlockNumber {
	var out []BlockNumber
	add := func(block string, leaves []BlockLeaf) {
		for _, l := range leaves {
			out = append(out, BlockNumber{Block: block, BlockLeaf: l})
		}
	}
	reads := reflect.TypeFor[ItemReads]()
	var walk func(t reflect.Type, key string, depth int)
	item := "" // the list item or the design the walk is in
	walk = func(t reflect.Type, key string, depth int) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
			if t.Kind() == reflect.Slice {
				key += "[]"
			}
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || depth > 8 {
			return
		}
		if isVaryingType(t) {
			rules, _ := t.FieldByName("rules")
			value, _ := rules.Type.Elem().FieldByName("value")
			ok, integer := isNumberLeaf(value.Type)
			if b := blockType(value.Type); b != nil {
				add(key, BlockLeaves(b, ""))
			} else if vector := isVectorLeaf(value.Type); item != "" && (ok || vector) {
				out = append(out, BlockNumber{Block: item, BlockLeaf: BlockLeaf{Key: strings.TrimPrefix(key, item+"."), Integer: integer, Vector: vector}, Own: true})
			}
			return
		}
		if t == reflect.TypeFor[glwbBlockFile]() { // one block or a list of designs, in fields of its own
			t = reflect.TypeFor[glwbFile]()
		}
		if f, ok := t.FieldByName("Reads"); ok && f.Type == reads {
			defer func(was string) { item = was }(item)
			item = key
			add(key, fieldLeaves(t, "")) // an item decodes itself (DecodeItem)
		}
		for i := range t.NumField() {
			f := t.Field(i)
			name, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if strings.Contains(opts, "inline") {
				walk(f.Type, key, depth+1)
				continue
			}
			if name == "" || name == "-" || !f.IsExported() || f.Tag.Get("deprecated") != "" {
				continue
			}
			if key != "" {
				name = key + "." + name
			}
			walk(f.Type, name, depth+1)
		}
	}
	walk(reflect.TypeFor[liabilityFile](), "", 0)
	return out
}

// leafSite is a leaf found in a block's YAML node: the mapping entry whose
// value is the from_inforce mapping, and the read.
type leafSite struct {
	entry *ast.MappingValueNode
	read  leafRead
}

// mappingEntries are a mapping node's entries; nil for any other node.
func mappingEntries(n ast.Node) []*ast.MappingValueNode {
	switch m := n.(type) {
	case *ast.MappingNode:
		return m.Values
	case *ast.MappingValueNode:
		return []*ast.MappingValueNode{m}
	}
	return nil
}

// entryKey is a mapping entry's key as text.
func entryKey(e *ast.MappingValueNode) string {
	if e.Key == nil || e.Key.GetToken() == nil {
		return ""
	}
	return strings.TrimSpace(e.Key.GetToken().Value)
}

// isReadMapping reports whether n is a mapping with a from_inforce key.
func isReadMapping(n ast.Node) bool {
	return slices.ContainsFunc(mappingEntries(n), func(e *ast.MappingValueNode) bool { k := entryKey(e); return k == fromInforceKey || k == fromTableKey })
}

// blockLeafSites walks node n alongside struct type t for the number
// leaves given as {from_inforce: a, default: d}.
func blockLeafSites(t reflect.Type, n ast.Node, prefix string, path []int) ([]leafSite, []error) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if hasOwnDecoder(t) {
		if !reflect.PointerTo(t).Implements(mappingFormType) || mappingEntries(n) == nil {
			return nil, nil
		}
		f, _ := t.FieldByName(reflect.New(t).Interface().(mappingForm).mappingField())
		return blockLeafSites(f.Type, n, prefix, append(slices.Clone(path), f.Index...))
	}
	var sites []leafSite
	var errs []error
	for _, e := range mappingEntries(n) {
		key := entryKey(e)
		idx := yamlFieldIndex(t, key)
		if idx == nil || e.Value == nil {
			continue // an unknown key: the decoder's error
		}
		ft := t.FieldByIndex(idx).Type
		at := append(slices.Clone(path), idx...)
		idle := !yamlx.BlankOf(t.FieldByIndex(idx)).Applies(func(name string) bool {
			return slices.ContainsFunc(mappingEntries(n), func(x *ast.MappingValueNode) bool {
				_, null := x.Value.(*ast.NullNode)
				return entryKey(x) == name && x.Value != nil && !null
			})
		})
		if isVectorLeaf(ft) && isReadMapping(e.Value) {
			r, err := decodeLeafRead(e.Value, prefix+key, false)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			r.path, r.vector = at, true
			sites = append(sites, leafSite{entry: e, read: r})
			continue
		}
		if ok, integer := isNumberLeaf(ft); ok {
			if isRuleSeq(e.Value) { // the leaf varies by policy (items.go)
				r, err := decodeLeafRules(e.Value, prefix+key, integer)
				if err != nil {
					errs = append(errs, err)
					continue
				}
				r.path, r.blank, r.idle = at, ft.Kind() == reflect.Pointer, idle
				sites = append(sites, leafSite{entry: e, read: r})
				continue
			}
			if !isReadMapping(e.Value) {
				continue
			}
			r, err := decodeLeafRead(e.Value, prefix+key, integer)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			r.path, r.blank, r.idle = at, ft.Kind() == reflect.Pointer && !r.hasDefault, idle
			sites = append(sites, leafSite{entry: e, read: r})
			continue
		}
		if sub := blockType(ft); sub != nil {
			s, err := blockLeafSites(sub, e.Value, prefix+key+".", at)
			sites, errs = append(sites, s...), append(errs, err...)
		}
	}
	return sites, errs
}

// decodeLeafRead reads a leaf's {from_inforce: a, default: d}.
func decodeLeafRead(n ast.Node, key string, integer bool) (leafRead, error) {
	r := leafRead{key: key, integer: integer}
	var errs []error
	for _, e := range mappingEntries(n) {
		val := ""
		if e.Value != nil && e.Value.GetToken() != nil {
			val = strings.TrimSpace(e.Value.GetToken().Value)
		}
		switch k := entryKey(e); k {
		case fromTableKey:
			if val == "" {
				errs = append(errs, fmt.Errorf("%s: %s takes a file name", key, fromTableKey))
			}
			if r.pending == nil {
				r.pending = &pendingTable{key: key}
			}
			r.pending.file.File = val
		case "columns":
			if r.pending == nil {
				r.pending = &pendingTable{key: key}
			}
			r.pending.file.Columns = map[string]string{}
			for _, c := range mappingEntries(e.Value) {
				if c.Value != nil && c.Value.GetToken() != nil {
					r.pending.file.Columns[entryKey(c)] = strings.TrimSpace(c.Value.GetToken().Value)
				}
			}
		case "between":
			if r.pending == nil {
				r.pending = &pendingTable{key: key}
			}
			var err error
			if r.pending.file.Between, err = checkBetween(key, val); err != nil {
				errs = append(errs, err)
			}
		case fromInforceKey:
			r.from = val
			if err := CheckAttributeName(val); err != nil {
				errs = append(errs, fmt.Errorf("%s: %s: %w", key, fromInforceKey, err))
			}
		case yamlx.ApplyKey: // a sensitivity's × or + over the read (SN1a)
			var raw any
			err := yaml.NodeToValue(e.Value, &raw)
			ops, ok, oerr := opsOf(raw, yamlx.ApplyKey)
			if _, isList := raw.([]any); err != nil || oerr != nil || !ok || !isList {
				errs = append(errs, fmt.Errorf("%s: %s must be a list of operators ([{times: x}, {plus: y}])", key, yamlx.ApplyKey))
				continue
			}
			r.ops = ops
		case "default":
			x, err := yamlx.ParseFinite(val)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: default %q is not a %s", key, val, yamlx.Number(err)))
				continue
			}
			r.def, r.hasDefault = x, true // a whole-number leaf's fraction: wholeDefaults
		default:
			errs = append(errs, fmt.Errorf("%s: unknown key %q with %s (the keys are %s and default)", key, k, fromInforceKey, fromInforceKey))
		}
	}
	if r.pending != nil && (r.from != "" || r.hasDefault) {
		errs = append(errs, fmt.Errorf("%s: give %s or %s, not both", key, fromTableKey, fromInforceKey))
	}
	if r.pending != nil {
		r.pending.ops, r.ops = r.ops, nil
	}
	return r, errors.Join(errs...)
}

// listNode is a list by policy year as a YAML node, in a vector leaf's
// place: [d] with a default, else [].
func listNode(d float64, has bool) (ast.Node, error) {
	text := "[]"
	if has {
		text = "[" + yamlx.FormatNumber(d) + "]"
	}
	f, err := parser.ParseBytes([]byte(text), 0)
	if err != nil {
		return nil, err
	}
	if len(f.Docs) == 0 || f.Docs[0].Body == nil {
		return nil, errors.New("no list node")
	}
	return f.Docs[0].Body, nil
}

// numberNode is a number as a YAML node, to decode in a leaf's place.
func numberNode(x float64) (ast.Node, error) {
	f, err := parser.ParseBytes([]byte(yamlx.FormatNumber(x)), 0)
	if err != nil {
		return nil, err
	}
	if len(f.Docs) == 0 || f.Docs[0].Body == nil {
		return nil, errors.New("no number node")
	}
	return f.Docs[0].Body, nil
}

// nullNode is a YAML null, to decode in a blank leaf's place.
func nullNode() (ast.Node, error) {
	f, err := parser.ParseBytes([]byte("null"), 0)
	if err != nil {
		return nil, err
	}
	if len(f.Docs) == 0 || f.Docs[0].Body == nil {
		return nil, errors.New("no null node")
	}
	return f.Docs[0].Body, nil
}

// decodeBlock decodes a value with un into dst. A block whose number
// leaves read the in-force file ({from_inforce: a, default: d}) decodes
// with each leaf's default in its place, and returns the leaves; any other
// value decodes as it is (the leaves are looked for only when that fails).
func decodeBlock[T any](un func(any) error, dst *T) ([]leafRead, error) {
	return decodeLeaves(un, dst, false)
}

// decodeLeaves is decodeBlock; blanks decodes a pointer leaf given no
// default as left out (a list item's, items.go) rather than as 0. A
// pointer leaf given by rules is decoded as left out in any block: a rule
// with no value leaves it so for its policies (readLeaves), the leaf's own
// blank meaning (a scalar's 1), and every other rule sets it.
func decodeLeaves[T any](un func(any) error, dst *T, blanks bool) ([]leafRead, error) {
	err := un(dst)
	if err == nil {
		return nil, nil
	}
	bt := blockType(reflect.TypeFor[T]())
	if bt == nil {
		return nil, err
	}
	var node nodeOf
	if un(&node) != nil || node.n == nil {
		return nil, err
	}
	sites, errs := blockLeafSites(bt, node.n, "", nil)
	if !blanks { // a block's (an item's are its own: DecodeItem, decodeItem)
		for _, s := range sites {
			errs = append(errs, s.read.wholeDefault())
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	if len(sites) == 0 {
		return nil, err
	}
	saved := make([]ast.Node, len(sites))
	defer func() {
		for i, s := range sites {
			s.entry.Value = saved[i]
		}
	}()
	reads := make([]leafRead, len(sites))
	for i, s := range sites {
		saved[i] = s.entry.Value
		n, nerr := numberNode(s.read.def)
		if s.read.vector {
			n, nerr = listNode(s.read.def, s.read.hasDefault)
		}
		if (blanks || s.read.rules) && s.read.blank {
			n, nerr = nullNode()
		}
		if nerr != nil {
			return nil, nerr
		}
		s.entry.Value = n
		reads[i] = s.read
	}
	var zero T
	*dst = zero
	if err := un(dst); err != nil {
		return nil, err
	}
	return reads, nil
}

// missed reports whether the leaf reads a table that has no row for the
// policy: the leaf then stays as the block holds it without the read.
func (l *leafRead) missed(p Policy) bool {
	switch {
	case l.vtable != nil:
		return l.vtable.table != nil && !l.vtable.matchesAny(p)
	case l.table != nil:
		return l.table.table != nil && !l.table.table.blankScaled && !l.table.matchesAny(p)
	}
	return false
}

// loadRuleTables reads the tables a leaf's own rules name ([{plan: A1,
// from_table: f.csv}, …]), relative to the file at base.
func (l *leafRead) loadRuleTables(base string) error {
	if !l.rules {
		return nil
	}
	return l.table.loadTable(base)
}

// leafTables are the tables the leaves read, for the tally of the records
// they have no row for (TableMisses).
func leafTables(leaves []leafRead) []tabled {
	var out []tabled
	for _, l := range leaves {
		switch {
		case l.vtable != nil && l.vtable.table != nil:
			out = append(out, l.vtable)
		case l.table != nil:
			out = append(out, l.table.readTables()...)
		}
	}
	return out
}

// allDefaults reports whether every leaf has a default: the block then has
// a value for a record whose cells are blank, which the loader checks.
func allDefaults(leaves []leafRead) bool {
	return !slices.ContainsFunc(leaves, func(l leafRead) bool { return !l.hasDefault })
}

// readLeaves is a policy's block: base with each leaf set from the
// record's attribute (a blank cell takes the leaf's default).
func readLeaves[T any](base T, leaves []leafRead, p Policy) (T, error) {
	t := base
	root := reflect.ValueOf(&t).Elem()
	for _, l := range leaves {
		x := l.def
		if l.leaveOut && l.leftOut(p) {
			clearLeaf(root, l.path) // the item's own blank meaning (ItemReads.LeaveOut)
			continue
		}
		if l.missed(p) {
			if l.blank { // never the 0 a block holds in its place (ACT-359)
				clearLeaf(root, l.path)
			}
			continue // no row: the leaf as left out, the block's own blank meaning (TB D10)
		}
		if l.rules && l.table.asLeftOut(p) {
			continue // a rule with no value, or no row in its table: the leaf as left out for this policy, the item's own blank meaning
		}
		if l.vector { // a list by policy year (UI03)
			var xs []float64
			switch {
			case l.vtable != nil:
				var err error
				if xs, err = l.vtable.For(p); err != nil {
					return base, fmt.Errorf("%s: %w", l.key, err)
				}
			default:
				s := strings.TrimSpace(p.Attrs[l.from])
				if s == "" {
					if !l.hasDefault {
						return base, fmt.Errorf("%s: in-force attribute %s is blank, and from_inforce has no default", l.key, l.from)
					}
					xs = []float64{l.def}
					break
				}
				y, err := yamlx.ParseFinite(s)
				if err != nil {
					return base, fmt.Errorf("%s: in-force attribute %s = %q is not a %s", l.key, l.from, s, yamlx.Number(err))
				}
				xs = []float64{yamlx.ApplyOps(y, l.ops)}
			}
			setLeafList(root, l.path, xs)
			continue
		}
		if l.table != nil { // from a table (UI03)
			var err error
			if x, err = l.table.For(p); err != nil {
				return base, fmt.Errorf("%s: %w", l.key, err)
			}
			if l.integer && x != math.Trunc(x) {
				if l.rules {
					return base, fmt.Errorf("%s: the value %v is not a whole number (%s)", l.key, x, l.table.placeFor(p))
				}
				return base, fmt.Errorf("%s: the table's value %v is not a whole number", l.key, x)
			}
			setLeaf(root, l.path, x)
			continue
		}
		s := strings.TrimSpace(p.Attrs[l.from])
		if s == "" {
			if !l.hasDefault {
				return base, fmt.Errorf("%s: in-force attribute %s is blank, and from_inforce has no default", l.key, l.from)
			}
		} else {
			var err error
			if x, err = yamlx.ParseFinite(s); err != nil {
				return base, fmt.Errorf("%s: in-force attribute %s = %q is not a %s", l.key, l.from, s, yamlx.Number(err))
			}
			x = yamlx.ApplyOps(x, l.ops)
			if l.integer && x != math.Trunc(x) {
				return base, fmt.Errorf("%s: in-force attribute %s = %q is not a whole number", l.key, l.from, s)
			}
		}
		setLeaf(root, l.path, x)
	}
	return t, nil
}

// wholeDefault is the error for a whole-number leaf's default that is not
// a whole number (the number left in its place would be cut down); nil
// for any other.
func (l *leafRead) wholeDefault() error {
	if l.integer && l.hasDefault && l.def != math.Trunc(l.def) {
		return yamlx.Worded(fmt.Sprintf("%s: default %v is not a whole number", l.key, l.def), &yamlx.ValueError{Key: l.key, Value: l.def, Rule: "must be a whole number"})
	}
	return nil
}

// leftOut reports whether the leaf's read gives the policy no value: a
// blank cell with no default (or a default of 0), a rule list no rule of
// which matches the policy, a table with no row for it, or a 0 from any of
// them. A value that is not a number is not left out: the read's error.
func (l *leafRead) leftOut(p Policy) bool {
	if l.vector {
		return false
	}
	if l.table != nil {
		if l.missed(p) || (l.rules && (!l.table.matchesAny(p) || l.table.asLeftOut(p))) {
			return true
		}
		x, err := l.table.For(p)
		return err == nil && x == 0
	}
	s := strings.TrimSpace(p.Attrs[l.from])
	if s == "" {
		return !l.hasDefault || l.def == 0
	}
	x, err := yamlx.ParseFinite(s)
	return err == nil && yamlx.ApplyOps(x, l.ops) == 0
}

// clearLeaf sets the pointer at path in v (addressable) to nil: the leaf
// left out. Each pointer above it is copied first, as setLeaf.
func clearLeaf(v reflect.Value, path []int) {
	if len(path) == 0 {
		return
	}
	for _, i := range path[:len(path)-1] {
		v = ownValue(v).Field(i)
	}
	f := ownValue(v).Field(path[len(path)-1])
	f.Set(reflect.Zero(f.Type()))
}

// setLeaf sets the number at path in v (addressable), copying each pointer
// on the way so that the block the rule holds is never written.
func setLeaf(v reflect.Value, path []int, x float64) {
	for _, i := range path {
		v = ownValue(v).Field(i)
	}
	v = ownValue(v)
	if v.Kind() == reflect.Int {
		v.SetInt(int64(x))
		return
	}
	v.SetFloat(x)
}

// setLeafList sets the list at path in v (addressable), copying each
// pointer on the way, as setLeaf.
func setLeafList(v reflect.Value, path []int, xs []float64) {
	for _, i := range path {
		v = ownValue(v).Field(i)
	}
	ownValue(v).Set(reflect.ValueOf(slices.Clone(xs)))
}

// ownValue is v (addressable) through its pointers, each replaced by a
// copy of what it points at (a new zero value for a nil one), so that a
// leaf set below it never writes the block the rule holds.
func ownValue(v reflect.Value) reflect.Value {
	for v.Kind() == reflect.Pointer {
		n := reflect.New(v.Type().Elem())
		if !v.IsNil() {
			n.Elem().Set(v.Elem())
		}
		v.Set(n)
		v = v.Elem()
	}
	return v
}

// leafNote names a policy's leaf reads, for a message about the value they
// make: "floor read from in-force attribute guaranteed_min_rate = 0.25".
func leafNote(leaves []leafRead, p Policy) string {
	parts := make([]string, len(leaves))
	for i, l := range leaves {
		if l.rules {
			x, _ := l.table.For(p)
			parts[i] = l.key + " " + yamlx.FormatNumber(x) + " by its rules"
			continue
		}
		if l.table != nil || l.vtable != nil {
			file := ""
			if l.table != nil {
				file = l.table.table.file
			} else {
				file = l.vtable.table.file
			}
			parts[i] = l.key + " from table " + file
			continue
		}
		s := strings.TrimSpace(p.Attrs[l.from])
		if s == "" {
			s = "blank: default " + yamlx.FormatNumber(l.def)
		}
		parts[i] = fmt.Sprintf("%s read from in-force attribute %s = %s", l.key, l.from, s)
	}
	return strings.Join(parts, ", ")
}
