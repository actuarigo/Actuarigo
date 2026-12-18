package yamlx

// Operators: in a file merged over a base (extends, a layer), a number key
// may scale or add to the base's value instead of replacing it:
//
//	mortality:
//	  scalar: {times: 1.2}   # base 0.65 -> 0.78
//	lapse:
//	  additive: {plus: 0.005}
//
// Only a loader that opts in (Options.Operators: liability assumptions)
// reads them; any other file with one is an error. A plain value keeps
// meaning "replace". The operator applies to the value the key has in the
// merged base below the file, and is resolved on the tree where it can be:
//
//	a number                   the number × or + the operand
//	a list of numbers          element by element
//	a varies-by rule list      each rule's value (or its list, element by element);
//	                           a from_inforce rule as below
//	{from_inforce: a, ...}     kept for the loader, as apply: [{times: x}], applied
//	                           to each record's value when it is read; the default too
//	{from_inforce: a, codes}   each code's value, and the default when it is a number
//	                           (from_holdings, on an asset holding, as from_inforce)
//	{from_table: t, ...}       kept for the loader, as apply: [{times: x}], applied to
//	                           each value the table gives, as it is read (SN1a); a
//	                           rule's own from_table likewise
//	absent                     kept as it is, for the loader's default step: a key
//	                           with a default takes it, any other is an error
//
// Operators compose in chain order: base 0.65, then {times: 1.1}, then
// {times: 1.2} is 0.65 × 1.1 × 1.2. A resolved number is written with the
// fewest digits that read back as the same float64, so the canonical text
// (the run log, the audit hash) shows the number that runs. Resolved nodes
// keep the operator's file and line for errors.

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// The operator keys, and the key a from_inforce read keeps its operators
// under.
const (
	TimesKey = "times"
	PlusKey  = "plus"
	ApplyKey = "apply"
)

// Op is one operator: × (Times) or + its operand.
type Op struct {
	Times   bool
	Operand float64
	Text    string // the operand as written
}

// Apply is x × or + the operand.
func (o Op) Apply(x float64) float64 {
	if o.Times {
		return x * o.Operand
	}
	return x + o.Operand
}

// Symbol is "×" or "+".
func (o Op) Symbol() string {
	if o.Times {
		return "×"
	}
	return "+"
}

// Key is the operator's YAML key, times or plus.
func (o Op) Key() string {
	if o.Times {
		return TimesKey
	}
	return PlusKey
}

// String is the operator as written in a file: {times: 1.2}.
func (o Op) String() string { return "{" + o.Key() + ": " + o.Text + "}" }

// ApplyOps applies operators in order.
func ApplyOps(x float64, ops []Op) float64 {
	for _, o := range ops {
		x = o.Apply(x)
	}
	return x
}

// OpsText is operators as a phrase: "× 1.1 × 1.2".
func OpsText(ops []Op) string {
	parts := make([]string, len(ops))
	for i, o := range ops {
		parts[i] = o.Symbol() + " " + o.Text
	}
	return strings.Join(parts, " ")
}

// FormatNumber writes a resolved number with the fewest digits that read
// back as the same float64, without an exponent unless it is very small.
func FormatNumber(x float64) string {
	if x != 0 && math.Abs(x) < 1e-6 {
		return strconv.FormatFloat(x, 'g', -1, 64)
	}
	return strconv.FormatFloat(x, 'f', -1, 64)
}

// IsOperator reports whether a node is written as an operator: a map
// whose only keys are times and plus.
func IsOperator(n *Node) bool {
	if n == nil || n.Kind != MapNode || len(n.Keys) == 0 {
		return false
	}
	for _, k := range n.Keys {
		if k != TimesKey && k != PlusKey {
			return false
		}
	}
	return true
}

// ParseOp reads an operator node (IsOperator): one of times or plus, its
// operand one finite number. key names it in errors.
func ParseOp(n *Node, key string) (Op, error) {
	if len(n.Keys) != 1 {
		return Op{}, fmt.Errorf("%s:%d: %s: one operator per key (times or plus); chain files to combine", n.File, n.Line, key)
	}
	v := n.Values[0]
	if v.Kind != ScalarNode || v.IsStr {
		return Op{}, fmt.Errorf("%s:%d: %s: %s: the operand must be one number", n.File, n.Line, key, n.Keys[0])
	}
	x, err := ParseFinite(v.Raw)
	if err != nil {
		return Op{}, fmt.Errorf("%s:%d: %s: %s = %s: the operand must be one %s", n.File, n.Line, key, n.Keys[0], v.Raw, Number(err))
	}
	return Op{Times: n.Keys[0] == TimesKey, Operand: x, Text: v.Raw}, nil
}

// PendingOps reads a node the merge left for the loader's default step: an
// operator, or a list of them (operators over an absent base, in chain
// order). ok is false for any other node.
func PendingOps(n *Node, key string) (ops []Op, ok bool, err error) {
	switch {
	case IsOperator(n):
		o, err := ParseOp(n, key)
		return []Op{o}, true, err
	case n != nil && n.Kind == SeqNode && len(n.Items) > 0 && !slices.ContainsFunc(n.Items, func(it *Node) bool { return !IsOperator(it) }):
		for _, it := range n.Items {
			o, err := ParseOp(it, key)
			if err != nil {
				return nil, true, err
			}
			ops = append(ops, o)
		}
		return ops, true, nil
	}
	return nil, false, nil
}

// FindOperator returns the first operator in a tree (a map's values and a
// list's items, depth first), with its dotted key, or nil.
func FindOperator(n *Node) (*Node, string) {
	var walk func(n *Node, prefix string) (*Node, string)
	walk = func(n *Node, prefix string) (*Node, string) {
		if n == nil {
			return nil, ""
		}
		if IsOperator(n) {
			return n, prefix
		}
		switch n.Kind {
		case MapNode:
			for i, k := range n.Keys {
				if got, at := walk(n.Values[i], join(prefix, k)); got != nil {
					return got, at
				}
			}
		case SeqNode:
			for _, it := range n.Items {
				if got, at := walk(it, prefix); got != nil {
					return got, at
				}
			}
		}
		return nil, ""
	}
	return walk(n, "")
}

// OperandsOnly is a copy of the tree with every operator replaced by its
// operand: for a strict check of a file's keys before it merges over a
// base (an all-lines file), where an operator stands for a number.
func OperandsOnly(n *Node) *Node {
	c := n.clone()
	var walk func(n *Node)
	walk = func(n *Node) {
		for i, v := range n.Values {
			if IsOperator(v) {
				n.Values[i] = v.Values[0]
				continue
			}
			walk(v)
		}
		for i, it := range n.Items {
			if IsOperator(it) {
				n.Items[i] = it.Values[0]
				continue
			}
			walk(it)
		}
	}
	walk(c)
	return c
}

func join(prefix, k string) string {
	if prefix == "" {
		return k
	}
	return prefix + "." + k
}

// errOperatorsNotHere is the error for an operator in a file whose loader
// does not take them.
func errOperatorsNotHere(n *Node, key string) error {
	return fmt.Errorf("%s:%d: %s: times/plus are only allowed in liability (and asset) assumption files", n.File, n.Line, key)
}

// errNeedsBase is the error for an operator in a file that extends nothing.
func errNeedsBase(n *Node, key string) error {
	return fmt.Errorf("%s:%d: %s: %s needs a base: this file extends nothing", n.File, n.Line, key, opText(n))
}

// opText is an operator node as written ({times: 1.2}), for messages.
func opText(n *Node) string {
	var parts []string
	for i, k := range n.Keys {
		parts = append(parts, k+": "+inline(n.Values[i]))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// checkNoOperators is the error for a file whose loader takes no operators
// that has one.
func checkNoOperators(doc *Node) error {
	if n, key := FindOperator(doc); n != nil {
		return errOperatorsNotHere(n, key)
	}
	return nil
}

// NothingToApplyTo is the error for an operator left over an absent base
// on a key with no default.
func NothingToApplyTo(key string, ops []Op) error {
	return fmt.Errorf("%s: %s has nothing to apply to (the base does not set it)", key, opsWritten(ops))
}

func opsWritten(ops []Op) string {
	parts := make([]string, len(ops))
	for i, o := range ops {
		parts[i] = o.String()
	}
	return strings.Join(parts, " then ")
}

// mergeOps is Merge reading operators (see the top of this file): pathKeys
// name the keys whose values are files (for the error on one), and each
// operator resolved adds a line to notes.
func mergeOps(base, child *Node, prefix string, pathKeys []string, notes *[]string) (*Node, error) {
	if base == nil || base.Kind != MapNode || child.Kind != MapNode {
		return child, nil
	}
	var errs []error
	for i, k := range child.Keys {
		cv, bv, key := child.Values[i], base.Get(k), join(prefix, k)
		switch {
		case IsOperator(cv):
			op, err := ParseOp(cv, key)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			res, note, err := applyOp(bv, cv, op, key, pathKeys)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if note != "" {
				*notes = append(*notes, note)
			}
			base.set(k, res, child.KeyPos[i])
		case cv.Kind == NullNode:
			base.Delete(k)
		case bv != nil && bv.Kind == MapNode && cv.Kind == MapNode && !IsOperator(bv):
			m, err := mergeOps(bv, cv, key, pathKeys, notes)
			if err != nil {
				errs = append(errs, err)
			}
			base.set(k, m, child.KeyPos[i])
		default:
			base.set(k, cv, child.KeyPos[i])
		}
	}
	return base, errors.Join(errs...)
}

// applyOp applies op (written at node at) to base, the key's value in the
// merged base (nil when absent), and returns the key's new value and the
// run log's line for it ("" when left for the loader).
func applyOp(base, at *Node, op Op, key string, pathKeys []string) (*Node, string, error) {
	if base == nil || base.Kind == NullNode {
		return at, "", nil // the loader's default step
	}
	if _, ok, _ := PendingOps(base, key); ok {
		// Over an operator still waiting for the loader's default: both wait.
		list := &Node{Kind: SeqNode, File: at.File, Line: at.Line}
		if base.Kind == SeqNode {
			list.Items = append(list.Items, base.Items...)
		} else {
			list.Items = append(list.Items, base)
		}
		list.Items = append(list.Items, at)
		return list, "", nil
	}
	notNumber := func(what string) error {
		return fmt.Errorf("%s:%d: times/plus apply to numbers; %s is %s", at.File, at.Line, key, what)
	}
	num := func(n *Node) (*Node, float64, bool) {
		if n == nil || n.Kind != ScalarNode || n.IsStr {
			return nil, 0, false
		}
		x, err := ParseFinite(n.Raw)
		if err != nil {
			return nil, 0, false
		}
		y := op.Apply(x)
		return &Node{Kind: ScalarNode, Raw: FormatNumber(y), File: at.File, Line: at.Line}, x, true
	}
	// numList applies op to each item of a list of numbers.
	numList := func(n *Node) (*Node, bool) {
		out := &Node{Kind: SeqNode, File: at.File, Line: at.Line}
		for _, it := range n.Items {
			r, _, ok := num(it)
			if !ok {
				return nil, false
			}
			out.Items = append(out.Items, r)
		}
		return out, true
	}
	// value applies op to a rule's (or a code's) value: a number or a
	// list of numbers.
	value := func(n *Node) (*Node, bool) {
		if n != nil && n.Kind == SeqNode {
			return numList(n)
		}
		r, _, ok := num(n)
		return r, ok
	}
	// fromInforce adds op to a from_inforce (from_holdings) read's operators and applies it
	// to its default (a number); a copy.
	fromInforce := func(m *Node) (*Node, error) {
		c := withApply(m, at)
		if d := c.Get("default"); d != nil {
			r, ok := value(d)
			if !ok {
				return nil, notNumber("text")
			}
			c.set("default", r, Pos{File: at.File, Line: at.Line})
		}
		return c, nil
	}
	sym := op.Symbol() + " " + op.Text
	switch base.Kind {
	case ScalarNode:
		r, _, ok := num(base)
		if !ok {
			return nil, "", notNumber(describeValue(base, key, pathKeys))
		}
		return r, fmt.Sprintf("%s %s %s = %s", key, base.Raw, sym, r.Raw), nil
	case SeqNode:
		if len(base.Items) == 0 || base.Items[0].Kind != MapNode {
			r, ok := numList(base)
			if !ok {
				return nil, "", notNumber("a list that is not of numbers")
			}
			return r, fmt.Sprintf("%s: each of %d values %s", key, len(base.Items), sym), nil
		}
		// A varies-by rule list: each rule's value, keeping its conditions.
		out := &Node{Kind: SeqNode, File: base.File, Line: base.Line}
		reads, readKey := 0, ""
		for _, rule := range base.Items {
			if rule.Kind != MapNode {
				return nil, "", notNumber("a list that is not of numbers")
			}
			switch {
			case rule.Get("value") != nil:
				r, ok := value(rule.Get("value"))
				if !ok {
					return nil, "", notNumber(describeValue(rule.Get("value"), key, pathKeys))
				}
				c := rule.clone()
				c.set("value", r, Pos{File: at.File, Line: at.Line})
				out.Items = append(out.Items, c)
			case rule.Get(FromTableKey) != nil:
				// A rule's own table (TB2a): kept for the loader.
				out.Items = append(out.Items, withApply(rule, at))
				reads++
				if readKey == "" {
					readKey = FromTableKey
				}
			case readOf(rule) != "":
				readKey = readOf(rule)
				c, err := fromInforce(rule)
				if err != nil {
					return nil, "", err
				}
				out.Items = append(out.Items, c)
				reads++
			default:
				return nil, "", notNumber("a list that is not of numbers")
			}
		}
		note := fmt.Sprintf("%s: each of %d rules %s", key, len(base.Items), sym)
		if reads > 0 {
			note += fmt.Sprintf(" (%d read %s: each record's value)", reads, readKey)
		}
		return out, note, nil
	case MapNode:
		if t := base.Get(FromTableKey); t != nil {
			// A table: its values scaled as the loader reads them.
			return withApply(base, at), fmt.Sprintf("%s: %s %s %s", key, FromTableKey, inline(t), sym), nil
		}
		readKey := readOf(base)
		attr := base.Get(readKey)
		if attr == nil {
			return nil, "", notNumber(describeValue(base, key, pathKeys))
		}
		codes := base.Get("codes")
		if codes == nil {
			c, err := fromInforce(base)
			if err != nil {
				return nil, "", err
			}
			note := fmt.Sprintf("%s: %s %s %s", key, readKey, inline(attr), sym)
			if d := c.Get("default"); d != nil {
				note += fmt.Sprintf(" (default %s)", d.Raw)
			}
			return c, note, nil
		}
		c := base.clone()
		cc := c.Get("codes")
		if cc.Kind != MapNode {
			return nil, "", notNumber(describeValue(cc, key, pathKeys))
		}
		for i, v := range cc.Values {
			r, ok := value(v)
			if !ok {
				return nil, "", notNumber(describeValue(v, key, pathKeys))
			}
			cc.Values[i] = r
		}
		note := fmt.Sprintf("%s: each of %d codes", key, len(cc.Keys))
		if d := c.Get("default"); d != nil {
			if r, ok := value(d); ok {
				c.set("default", r, Pos{File: at.File, Line: at.Line})
				note += " and the default"
			} else if !d.IsStr || !slices.Contains(cc.Keys, strings.TrimSpace(d.Str)) {
				return nil, "", notNumber(describeValue(d, key, pathKeys))
			}
		}
		return c, note + " " + sym, nil
	}
	return nil, "", notNumber(describeValue(base, key, pathKeys))
}

// ApplyOperator is base, a value as a merged file holds it, with op
// applied as an operator written over it applies (a number or a list of
// numbers resolved, a table or an in-force read keeping it in apply:); key
// names it in errors. A value inside a list item, where an operator is
// refused, is changed this way by the engine's own files (the expense stress
// of reporting/compile).
func ApplyOperator(base *Node, op Op, key string) (*Node, error) {
	at := &Node{Kind: MapNode, Keys: []string{op.Key()}, KeyPos: []Pos{{}}, Values: []*Node{{Kind: ScalarNode, Raw: op.Text}}}
	r, _, err := applyOp(base, at, op, key, nil)
	return r, err
}

// FromTableKey is the key of a value read from a table (a rate table
// named by any number or list: {from_table: file}).
const FromTableKey = "from_table"

// withApply is a copy of a read (from_inforce, from_holdings, from_table)
// with the operator at added to the operators it keeps (apply).
func withApply(m, at *Node) *Node {
	c := m.clone()
	list := c.Get(ApplyKey)
	if list == nil {
		list = &Node{Kind: SeqNode, File: at.File, Line: at.Line}
		c.set(ApplyKey, list, Pos{File: at.File, Line: at.Line})
	}
	list.Items = append(list.Items, at)
	return c
}

// describeValue names what a value that is not a number is, for the error.
func describeValue(n *Node, key string, pathKeys []string) string {
	for _, pk := range pathKeys {
		k, _, _ := strings.Cut(pk, ":")
		if k == key {
			return "a file"
		}
	}
	switch {
	case n == nil:
		return "not set"
	case n.Kind == MapNode:
		return "a block of keys"
	case n.Kind == SeqNode:
		return "a list that is not of numbers"
	case n.IsStr:
		return "text"
	case n.Raw == "true" || n.Raw == "false":
		return "true or false"
	}
	return "not a number"
}

// pendingErrors rewrites the decode errors of keys whose merged value is an
// operator left over an absent base (a key the decoder does not take an
// operator on: a plain number, a list, a block) as NothingToApplyTo.
func pendingErrors(merged *Node, err error) error {
	var de *DecodeErrors
	if !errors.As(err, &de) {
		return err
	}
	for i, key := range de.Keys {
		if i >= len(de.Errs) {
			break
		}
		// The key in error, or a map above it (the decoder may name the
		// operator's own key: rates.times).
		for k := key; k != ""; k = parentKey(k) {
			n := merged.At(k)
			if ops, ok, perr := PendingOps(n, k); ok && perr == nil {
				de.Errs[i] = fmt.Errorf("%s:%d: %w", n.File, n.Line, NothingToApplyTo(k, ops))
				break
			}
		}
	}
	return de
}

// parentKey is a dotted key less its last part ("" for a top-level key).
func parentKey(k string) string {
	i := strings.LastIndexByte(k, '.')
	if i < 0 {
		return ""
	}
	return k[:i]
}

// readOf is the key a varies-by mapping reads its value from per record:
// from_inforce (a policy's) or from_holdings (an asset holding's); "" for
// neither.
func readOf(n *Node) string {
	for _, k := range []string{"from_inforce", "from_holdings"} {
		if n.Get(k) != nil {
			return k
		}
	}
	return ""
}
