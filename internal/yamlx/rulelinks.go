package yamlx

// Rules left on the base. In a file merged over a base, a varies-by rule
// list may leave some of its records to the base's own rules instead of
// copying them:
//
//	lapse:
//	  scalar:
//	    - {sex: female, value: 1.2}
//	    - {sex: male, from_base: true}   # the base's rules, for these records
//	    - {value: 1.1}
//
// {from_base: true} with no condition is the base's whole rule list, for
// every record no rule before it takes. The links are resolved before the
// files merge (beside replace_by_name, nameditems.go), so a loader reads an
// ordinary rule list and a later change of the base reaches these records.
// A base with one value, or one read from a table or a column, is one rule
// for every record. A link gives its records what the base gives them, no
// more: over a base that leaves the key blank, a rule with no value, the
// key's blank (marked LeftOut where the loader tells the key left out from
// it: Options.LeftOutRules); where the base has rules and none for them, no
// rule, so the loader says so as it does for the base, not a later rule
// here (noRule).
//
// LinkRules is the way back, for an editor's save: the rules of a list that
// say what the base says are written as links.
//
// Links are for a whole field of the file, or of an item changed by name
// (change_by_name, nameditems.go), whose other settings are the base's too.
// An item given whole, in a list or by replace_by_name, is a copy: a link
// inside one would run the base's rates beside a copy of the item's other
// settings, so it is an error.
//
// Only a loader that names its rule words (Options.RuleWord) reads links.

import (
	"fmt"
	"maps"
	"math"
	"path"
	"slices"
	"strings"
)

// FromBaseKey marks a rule that leaves its records to the base's rules.
const FromBaseKey = "from_base"

// ruleBodyKeys are a rule's keys that are not conditions.
var ruleBodyKeys = []string{"value", "from_inforce", "from_holdings", "codes", "default", ApplyKey, FromTableKey, "between", "past_last_row", "past_last_column", FromBaseKey}

// RuleWord is a condition's value in one spelling (sex: F is female), so
// that two spellings of one value compare equal.
type RuleWord func(key, text string) string

// ruleCond is one condition of a rule, read: the values it takes, or a
// range, inclusive.
type ruleCond struct {
	isRange bool
	lo, hi  float64
	set     []string
}

// linkRule is a rule read for comparison: its node, its conditions and the
// keys that give its value.
type linkRule struct {
	node  *Node
	conds map[string]ruleCond
	link  bool
}

func scalarText(n *Node) string {
	if n.IsStr {
		return n.Str
	}
	return n.Raw
}

func readCond(key string, n *Node, word RuleWord) (ruleCond, bool) {
	number := func(x *Node) (float64, bool) {
		if x == nil || x.Kind != ScalarNode {
			return 0, false
		}
		f, err := ParseFinite(strings.TrimSpace(scalarText(x)))
		return f, err == nil
	}
	switch n.Kind {
	case MapNode:
		c := ruleCond{isRange: true, lo: math.Inf(-1), hi: math.Inf(1)}
		if len(n.Keys) != 1 {
			return c, false
		}
		v, ok := n.Values[0], false
		switch n.Keys[0] {
		case "between":
			if v.Kind != SeqNode || len(v.Items) != 2 {
				return c, false
			}
			var a, b bool
			c.lo, a = number(v.Items[0])
			c.hi, b = number(v.Items[1])
			ok = a && b
		case "at_least":
			c.lo, ok = number(v)
		case "at_most":
			c.hi, ok = number(v)
		}
		return c, ok
	case SeqNode:
		if key == "issue_age" {
			if len(n.Items) != 2 {
				return ruleCond{}, false
			}
			lo, a := number(n.Items[0])
			hi, b := number(n.Items[1])
			return ruleCond{isRange: true, lo: lo, hi: hi}, a && b
		}
		var c ruleCond
		for _, it := range n.Items {
			if it.Kind != ScalarNode {
				return c, false
			}
			c.set = append(c.set, word(key, scalarText(it)))
		}
		return c, len(c.set) > 0
	case ScalarNode:
		return ruleCond{set: []string{word(key, scalarText(n))}}, key != "issue_age"
	}
	return ruleCond{}, false
}

// sameNumber reports whether two texts are one number (3 and 3.0). A
// condition's values are not compared so: a plan's or a cohort's code is
// text (01 is not 1), and only the line's layout says which in-force
// attributes are numbers (unsure).
func sameNumber(a, b string) bool {
	x, err1 := ParseFinite(a)
	y, err2 := ParseFinite(b)
	return err1 == nil && err2 == nil && x == y
}

// unsure reports whether two sets of values of an in-force attribute hold
// two texts of one number: one value to a number attribute, two to any
// other, which a file does not say.
func unsure(key string, a, b ruleCond) bool {
	if a.isRange || b.isRange || key == "plan" || key == "cohort" {
		return false
	}
	return slices.ContainsFunc(a.set, func(x string) bool {
		return slices.ContainsFunc(b.set, func(y string) bool { return x != y && sameNumber(x, y) })
	})
}

func (c ruleCond) takes(word string) bool {
	if !c.isRange {
		return slices.Contains(c.set, word)
	}
	x, err := ParseFinite(word)
	return err == nil && x >= c.lo && x <= c.hi
}

// within reports whether every value c takes is one d takes.
func (c ruleCond) within(d ruleCond) bool {
	if c.isRange {
		return d.isRange && c.lo >= d.lo && c.hi <= d.hi
	}
	return !slices.ContainsFunc(c.set, func(w string) bool { return !d.takes(w) })
}

func readRule(n *Node, word RuleWord) (linkRule, bool) {
	r := linkRule{node: n, conds: map[string]ruleCond{}}
	if n.Kind != MapNode {
		return r, false
	}
	for i, k := range n.Keys {
		if slices.Contains(ruleBodyKeys, k) {
			r.link = r.link || k == FromBaseKey
			continue
		}
		if n.Values[i].Kind == NullNode {
			return r, false
		}
		c, ok := readCond(k, n.Values[i], word)
		if !ok {
			return r, false
		}
		r.conds[k] = c
	}
	return r, true
}

func readRules(items []*Node, word RuleWord) ([]linkRule, bool) {
	out := make([]linkRule, len(items))
	for i, it := range items {
		var ok bool
		if out[i], ok = readRule(it, word); !ok {
			return nil, false
		}
	}
	return out, true
}

// covers reports whether r takes every record s does: with r before it, s
// never applies.
func (r linkRule) covers(s linkRule) bool {
	for k, c := range r.conds {
		d, ok := s.conds[k]
		if !ok || !d.within(c) {
			return false
		}
	}
	return true
}

func (r linkRule) sameConds(s linkRule) bool {
	return len(r.conds) == len(s.conds) && r.covers(s) && s.covers(r)
}

func (r linkRule) same(s linkRule) bool { return r.sameConds(s) && sameBody(r.node, s.node) }

// sameBody reports whether two rules give the same value.
func sameBody(a, b *Node) bool {
	for _, k := range ruleBodyKeys {
		if !sameRuleValue(a.Get(k), b.Get(k)) {
			return false
		}
	}
	return true
}

// sameRuleValue compares two values: numbers by value, files by path, a
// missing key as null, a map's keys in any order.
func sameRuleValue(a, b *Node) bool {
	aNull, bNull := a == nil || a.Kind == NullNode, b == nil || b.Kind == NullNode
	if aNull || bNull {
		return aNull && bNull
	}
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case MapNode:
		for i, k := range a.Keys {
			if !sameRuleValue(a.Values[i], b.Get(k)) {
				return false
			}
		}
		return !slices.ContainsFunc(b.Keys, func(k string) bool { return a.Get(k) == nil && b.Get(k).Kind != NullNode })
	case SeqNode:
		return slices.EqualFunc(a.Items, b.Items, sameRuleValue)
	}
	if a.IsStr != b.IsStr {
		return false
	}
	if a.IsStr {
		return a.Str == b.Str || strings.Contains(a.Str, "/") && path.Clean(a.Str) == path.Clean(b.Str)
	}
	return a.Raw == b.Raw || sameNumber(a.Raw, b.Raw)
}

// isRules reports whether a list is a varies-by rule list, not a list of
// numbers, of named items or of a schedule's entries.
func isRules(n *Node) bool {
	if n == nil || n.Kind != SeqNode || len(n.Items) == 0 {
		return false
	}
	gives := false // a rule may have no value (blank), but not every one
	for _, it := range n.Items {
		if it.Kind != MapNode {
			return false
		}
		gives = gives || slices.ContainsFunc([]string{"value", "from_inforce", "from_holdings", FromTableKey, FromBaseKey}, func(k string) bool { return containsKey(it.Keys, k) })
	}
	return gives
}

// baseRulesOf is a base's value as a rule list.
func baseRulesOf(b *Node, key string) ([]*Node, error) {
	if b == nil || b.Kind == NullNode || b.Kind == SeqNode && len(b.Items) == 0 {
		return nil, nil
	}
	if _, ops, _ := PendingOps(b, key); ops {
		// A scaling of a key nothing sets: the key's default, scaled by the
		// loader (LeftOut, with the operators).
		n := &Node{Kind: MapNode, File: b.File, Line: b.Line}
		n.set(FromBaseKey, &Node{Kind: ScalarNode, IsStr: true, Str: LeftOut, File: b.File, Line: b.Line}, Pos{b.File, b.Line})
		list := b.clone()
		if b.Kind != SeqNode {
			list = &Node{Kind: SeqNode, Items: []*Node{list}, File: b.File, Line: b.Line}
		}
		n.set(ApplyKey, list, Pos{b.File, b.Line})
		return []*Node{n}, nil
	}
	rule := func(keys []string, values ...*Node) *Node {
		n := &Node{Kind: MapNode, File: b.File, Line: b.Line}
		for i, k := range keys {
			at := Pos{b.File, b.Line}
			if v := values[i]; v.File != "" { // the layer that gives it: an error names that
				at = Pos{v.File, v.Line}
			}
			n.set(k, values[i].clone(), at)
		}
		return n
	}
	if isRules(b) {
		out := make([]*Node, len(b.Items))
		for i, it := range b.Items {
			out[i] = it.clone()
		}
		return out, nil
	}
	if b.Kind == MapNode {
		attr := b.Get("from_inforce")
		if attr == nil {
			attr = b.Get("from_holdings")
		}
		if codes := b.Get("codes"); attr != nil && codes != nil && codes.Kind == MapNode {
			// One rule per code, then the default (a code, or a value).
			var out []*Node
			for i, c := range codes.Keys {
				code := &Node{Kind: ScalarNode, IsStr: true, Str: c, File: b.File, Line: b.Line}
				out = append(out, rule([]string{strings.TrimSpace(scalarText(attr)), "value"}, code, codes.Values[i]))
			}
			if d := b.Get("default"); given(d) {
				for i, c := range codes.Keys {
					if namesCode(d, codes) && strings.TrimSpace(c) == strings.TrimSpace(scalarText(d)) {
						d = codes.Values[i]
						break
					}
				}
				out = append(out, rule([]string{"value"}, d))
			}
			return out, nil
		}
		if attr != nil || b.Get(FromTableKey) != nil {
			return []*Node{b.clone()}, nil
		}
	}
	return []*Node{rule([]string{"value"}, b)}, nil
}

// given reports whether a key is there with a value (default: ~ is none).
func given(n *Node) bool { return n != nil && n.Kind != NullNode }

// refusedRead reports whether a value reads each record's own in a form the
// loader refuses: a code with no value, no codes, a key a read does not take.
// As rules it would load, so a link leaves it as it stands.
func refusedRead(b *Node) bool {
	if b == nil || b.Kind != MapNode || readOf(b) == "" {
		return false
	}
	if slices.ContainsFunc(b.Keys, func(k string) bool {
		return !slices.Contains([]string{readOf(b), "codes", "default", ApplyKey}, k)
	}) {
		return true
	}
	codes := b.Get("codes")
	return codes != nil && (codes.Kind != MapNode || len(codes.Keys) == 0 || b.Get(ApplyKey) != nil ||
		slices.ContainsFunc(codes.Values, func(v *Node) bool { return v.Kind == NullNode }))
}

// restrict is the base's rules for the records of a link: each rule with
// the link's conditions added, one that takes none of them left out. An
// error when the two write one number two ways (unsure).
func restrict(base []linkRule, link linkRule, word RuleWord) ([]linkRule, error) {
	var out []linkRule
	for _, b := range base {
		n := &Node{Kind: MapNode, File: b.node.File, Line: b.node.Line, unset: b.node.unset}
		empty := false
		for i, k := range link.node.Keys {
			c, cond := link.conds[k]
			if !cond {
				continue
			}
			v := link.node.Values[i]
			if d, both := b.conds[k]; both {
				if unsure(k, c, d) {
					return nil, fmt.Errorf("%s:%d: %s is %s here and %s in the base's rule: write it as the base does", link.node.File, link.node.Line, k, v.Flow(), b.node.Get(k).Flow())
				}
				if v = meet(k, c, d, v, b.node.Get(k)); v == nil {
					empty = true
					break
				}
			}
			n.set(k, v.clone(), link.node.KeyPos[i])
		}
		if empty {
			continue
		}
		for i, k := range b.node.Keys {
			if n.Get(k) == nil {
				n.set(k, b.node.Values[i].clone(), b.node.KeyPos[i])
			}
		}
		if r, ok := readRule(n, word); ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// meet is the condition both a and b give a key, nil when no value meets
// both; an and bn are the conditions as written.
func meet(key string, a, b ruleCond, an, bn *Node) *Node {
	switch {
	case a.within(b):
		return an
	case b.within(a):
		return bn
	case a.isRange && b.isRange:
		lo, hi := math.Max(a.lo, b.lo), math.Min(a.hi, b.hi)
		if lo > hi {
			return nil
		}
		num := func(x float64) *Node {
			return &Node{Kind: ScalarNode, Raw: FormatNumber(x), File: an.File, Line: an.Line}
		}
		ends := &Node{Kind: SeqNode, Items: []*Node{num(lo), num(hi)}, File: an.File, Line: an.Line}
		if key == "issue_age" {
			return ends
		}
		n := &Node{Kind: MapNode, File: an.File, Line: an.Line}
		n.set("between", ends, Pos{an.File, an.Line})
		return n
	case a.isRange:
		a, b, an, bn = b, a, bn, an
	}
	// a is a set: its values the other takes, as written.
	items := []*Node{an}
	if an.Kind == SeqNode {
		items = an.Items
	}
	n := &Node{Kind: SeqNode, File: an.File, Line: an.Line}
	for i, it := range items {
		if b.takes(a.set[i]) {
			n.Items = append(n.Items, it)
		}
	}
	if len(n.Items) == 0 {
		return nil
	}
	return n
}

// blankRule is a link's records with no value: a rule that gives them the
// key's blank meaning.
func blankRule(link linkRule) linkRule {
	n := &Node{Kind: MapNode, File: link.node.File, Line: link.node.Line}
	for i, k := range link.node.Keys {
		if _, ok := link.conds[k]; ok {
			n.set(k, link.node.Values[i].clone(), link.node.KeyPos[i])
		}
	}
	return linkRule{node: n, conds: link.conds}
}

// blank reports whether a rule gives no value.
func (r linkRule) blank() bool {
	return !slices.ContainsFunc(ruleBodyKeys, func(k string) bool {
		v := r.node.Get(k)
		return v != nil && v.Kind != NullNode && !(k == FromBaseKey && v.IsStr && v.Str == LeftOut)
	})
}

func covered(by []linkRule, r linkRule) bool {
	return slices.ContainsFunc(by, func(e linkRule) bool { return e.covers(r) })
}

// coveredByAll reports whether by together take every record r does (a base
// split by sex, or by age bands that leave no age out): each combination of
// the values their conditions name, and of any other value, is tried. A
// sex is male or female; any other condition's field may be blank or a
// value no rule names. False when there are too many to try.
func coveredByAll(by []linkRule, r linkRule, word RuleWord) bool {
	if covered(by, r) {
		return true
	}
	keys := map[string][]float64{} // a key's range ends
	texts := map[string][]string{}
	for _, x := range append(slices.Clone(by), r) {
		for k, c := range x.conds {
			if c.isRange {
				keys[k] = append(keys[k], c.lo, c.hi)
			} else {
				keys[k] = keys[k]
				texts[k] = append(texts[k], c.set...)
			}
		}
	}
	const other = "\x00"
	cells := []map[string]string{{}}
	for k, ends := range keys {
		var values []string
		switch k {
		case "sex":
			values = []string{word(k, "male"), word(k, "female")}
		case "issue_age": // whole numbers from 0
			points := []float64{0, math.MaxInt32}
			for _, x := range ends {
				points = append(points, x, x+1)
			}
			for _, x := range points {
				if x >= 0 && !math.IsInf(x, 0) {
					values = append(values, FormatNumber(x))
				}
			}
		default:
			values = append(values, other)
			values = append(values, texts[k]...)
			slices.Sort(ends)
			for i, x := range ends {
				if !math.IsInf(x, 0) {
					values = append(values, FormatNumber(x-1), FormatNumber(x), FormatNumber(x+1))
				}
				if i > 0 && !math.IsInf(ends[i-1], 0) && !math.IsInf(x, 0) {
					values = append(values, FormatNumber((ends[i-1]+x)/2))
				}
			}
		}
		slices.Sort(values)
		values = slices.Compact(values)
		if len(cells)*len(values) > 1<<12 {
			return false
		}
		var next []map[string]string
		for _, c := range cells {
			for _, v := range values {
				d := maps.Clone(c)
				d[k] = v
				next = append(next, d)
			}
		}
		cells = next
	}
	takes := func(x linkRule, cell map[string]string) bool {
		for k, c := range x.conds {
			if !c.takes(cell[k]) {
				return false
			}
		}
		return true
	}
	tried := false
	for _, cell := range cells {
		if !takes(r, cell) {
			continue
		}
		if tried = true; !slices.ContainsFunc(by, func(x linkRule) bool { return takes(x, cell) }) {
			return false
		}
	}
	return tried
}

// live is rules without those one before them makes unreachable.
func live(rules []linkRule) []linkRule {
	var out []linkRule
	for _, r := range rules {
		if !covered(out, r) {
			out = append(out, r)
		}
	}
	return out
}

// HasRuleLinks reports whether a rule list, or any value in the tree,
// leaves rules to the base.
func HasRuleLinks(n *Node) bool {
	link, _ := findRuleLink(n, "")
	return link != nil
}

// RuleLink is the first rule in the tree left to the base, and its key.
func RuleLink(n *Node) (*Node, string) { return findRuleLink(n, "") }

func findRuleLink(n *Node, key string) (*Node, string) {
	if n == nil {
		return nil, ""
	}
	if n.Kind == MapNode && n.Get(FromBaseKey) != nil {
		return n, key
	}
	for i, v := range n.Values {
		if got, at := findRuleLink(v, join(key, n.Keys[i])); got != nil {
			return got, at
		}
	}
	for _, v := range n.Items {
		if got, at := findRuleLink(v, key); got != nil {
			return got, at
		}
	}
	return nil, ""
}

func errLinkNeedsBase(n *Node, key string) error {
	return fmt.Errorf("%s:%d: %s: %s needs a base: this file extends nothing", n.File, n.Line, key, FromBaseKey)
}

// ResolveRuleLinks replaces every link in child by the base's rules.
// leftOut are Options.LeftOutRules.
func ResolveRuleLinks(base, child *Node, word RuleWord, leftOut ...string) error {
	return resolveLinks(base, child, "", word, leftOut)
}

// LeftOut marks a rule (its from_base) for records of a base that leaves the
// key out. Any other text marks one for records a base has rules and none
// for: they match no rule, the text the in-force attribute whose codes the
// base lists, "" for a rule list. A link's merge writes both. Beside
// ApplyKey, LeftOut is for records of a base that only scales the key: its
// default, scaled.
const LeftOut = "left out"

// scalesDefault reports whether a merged rule gives its records the key's
// default with a base's operators applied.
func scalesDefault(rule *Node) bool { return isLeftOut(rule) && rule.Get(ApplyKey) != nil }

func isLeftOut(rule *Node) bool {
	v := rule.Get(FromBaseKey)
	return v != nil && v.IsStr && v.Str == LeftOut
}

// blankRuleNode reports whether a rule has no value and reads none.
func blankRuleNode(rule *Node) bool {
	v := rule.Get("value")
	return (v == nil || v.Kind == NullNode) && rule.Get(FromTableKey) == nil && readOf(rule) == ""
}

// overUnset is a rule for records of a base that leaves the key out, under
// an operator (at): theirs is the key's default, scaled, as with no rules.
func overUnset(rule, at *Node) *Node {
	r := withApply(rule, at)
	r.unset = false
	r.set(FromBaseKey, &Node{Kind: ScalarNode, IsStr: true, Str: LeftOut, File: at.File, Line: at.Line}, Pos{at.File, at.Line})
	return r
}

func marked(rule linkRule, text string, link *Node) linkRule {
	rule.node.set(FromBaseKey, &Node{Kind: ScalarNode, IsStr: true, Str: text, File: link.File, Line: link.Line}, Pos{link.File, link.Line})
	return rule
}

func orEmpty(n *Node) *Node {
	if n == nil {
		return &Node{}
	}
	return n
}

func resolveLinks(base, n *Node, key string, word RuleWord, leftOut []string) error {
	switch n.Kind {
	case MapNode:
		for i := 0; i < len(n.Keys); i++ {
			k, v := n.Keys[i], n.Values[i]
			if !HasRuleLinks(v) {
				continue
			}
			b, at := base.Get(k), join(key, k)
			if !isRules(v) {
				if err := resolveLinks(b, v, at, word, leftOut); err != nil {
					return err
				}
				continue
			}
			// Only within a block the base has: with none, the base runs
			// without the block.
			if key != "" && base == nil {
				leftOut = nil
			}
			got, err := resolveRules(b, v, at, word, leftOut, false)
			if err != nil {
				return err
			}
			if got == nil { // a base with no rule, and none here: the key left out
				n.Delete(k)
				i--
				continue
			}
			n.Values[i] = got
		}
	case SeqNode:
		at, _ := findRuleLink(n, key)
		return errLinkInList(at, key)
	}
	return nil
}

func errLinkInList(n *Node, key string) error {
	return fmt.Errorf("%s:%d: %s: %s is for a whole field, not for a value inside a list's item", n.File, n.Line, key, FromBaseKey)
}

// resolveRules is a list with its links resolved; blanks gives records the
// base has no rule for a rule with no value, for comparing lists.
func resolveRules(base, list *Node, key string, word RuleWord, leftOut []string, blanks bool) (*Node, error) {
	if refusedRead(base) {
		return nil, nil // the base's stands, for the loader to refuse in its own words
	}
	bn, err := baseRulesOf(base, key)
	if err != nil {
		return nil, err
	}
	brs, ok := readRules(bn, word)
	if !ok {
		return nil, fmt.Errorf("%s:%d: %s: %s cannot read the base's rules", list.File, list.Line, key, FromBaseKey)
	}
	codes, listed := "", false // the attribute whose codes the base lists, with no default
	if base != nil && base.Kind == MapNode && base.Get("codes") != nil && !given(base.Get("default")) {
		codes, listed = strings.TrimSpace(scalarText(orEmpty(base.Get("from_inforce")))), true
	}
	var out []linkRule
	for i, it := range list.Items {
		r, ok := readRule(it, word)
		if !ok {
			return nil, fmt.Errorf("%s:%d: %s: a rule beside %s has a condition that cannot be read", it.File, it.Line, key, FromBaseKey)
		}
		if !r.link {
			if at, _ := findRuleLink(it, key); at != nil {
				return nil, errLinkInList(at, key)
			}
			out = append(out, r)
			continue
		}
		on := it.Get(FromBaseKey)
		if on.Kind != ScalarNode || on.IsStr || on.Raw != "true" || len(r.conds)+1 != len(it.Keys) {
			return nil, fmt.Errorf("%s:%d: %s: %s is true, with the rule's conditions and no value beside it", it.File, it.Line, key, FromBaseKey)
		}
		theirs, err := restrict(brs, r, word)
		if err != nil {
			return nil, fmt.Errorf("%w (%s: %s)", err, key, FromBaseKey)
		}
		switch blank := blankRule(r); {
		case len(bn) == 0 && slices.Contains(leftOut, key):
			if !coveredByAll(out, blank, word) {
				theirs = append(theirs, marked(blank, LeftOut, it))
			}
		case len(bn) == 0:
			blank.node.unset = true
			theirs = append(theirs, blank)
		case blanks && !coveredByAll(theirs, blank, word):
			theirs = append(theirs, blank)
		case (listed || i < len(list.Items)-1) && !coveredByAll(theirs, blank, word):
			theirs = append(theirs, marked(blank, codes, it))
		}
		for _, b := range theirs {
			if !covered(out, b) {
				out = append(out, b)
			}
		}
	}
	if !slices.ContainsFunc(out, func(r linkRule) bool { return !r.blank() }) {
		return nil, nil
	}
	if r := out[0]; len(out) == 1 && len(r.conds) == 0 {
		// One value for every record: written as one, not as a list.
		switch v := r.node.Get("value"); {
		case scalesDefault(r.node):
			return nil, nil // the base's scaling stands
		case v == nil && len(r.node.Keys) > 0:
			return r.node, nil
		case v != nil && v.Kind != NullNode:
			return v, nil
		}
	}
	n := &Node{Kind: SeqNode, File: list.File, Line: list.Line}
	for _, r := range out {
		n.Items = append(n.Items, r.node)
	}
	return n, nil
}

// RuleLinks says what LinkRules may write as the base's.
type RuleLinks struct {
	Word RuleWord
	// Prior is the value the file held, as written: a rule it held of its
	// own that the list still has stays the file's own, unless Released.
	Prior *Node
	// Released reports whether the user put a prior rule back to the base.
	Released func(rule *Node) bool
	// Kept reports whether the user put a rule on Default: it is the file's
	// own, though the base says the same now.
	Kept func(rule *Node) bool
}

// pins reports whether a rule of a list is the file's own whatever the base
// says: one the file held, or one put on Default.
func (o RuleLinks) pins(list *Node) bool {
	rules, ok1 := readRules(list.Items, o.Word)
	prior, ok2 := readRules(OwnRules(o.Prior), o.Word)
	return ok1 && slices.ContainsFunc(rules, func(r linkRule) bool {
		return o.Kept != nil && o.Kept(r.node) || ok2 && slices.ContainsFunc(prior, func(p linkRule) bool {
			return p.same(r) && (o.Released == nil || !o.Released(p.node))
		})
	})
}

// OwnRules are the rules a value gives itself: its rules that are not
// links, one value as one rule.
func OwnRules(n *Node) []*Node {
	rules, err := baseRulesOf(n, "")
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(rules, func(r *Node) bool { return r.Get(FromBaseKey) != nil })
}

// HeldRules are the rules a value gives itself that say what the base says
// for some of their records now, or that are blank where it gives none: the
// file's own all the same.
func HeldRules(n, base *Node, word RuleWord) []*Node {
	bn, err := baseRulesOf(base, "")
	if err != nil {
		return nil
	}
	own, ok1 := readRules(OwnRules(n), word)
	brs, ok2 := readRules(bn, word)
	if !ok1 || !ok2 {
		return nil
	}
	var out []*Node
	for _, r := range own {
		theirs, err := restrict(brs, r, word)
		if err == nil && (slices.ContainsFunc(live(theirs), func(b linkRule) bool { return sameBody(r.node, b.node) }) ||
			r.blank() && !coveredByAll(theirs, blankRule(r), word)) {
			out = append(out, r.node)
		}
	}
	return out
}

// RuleConditions are a rule's conditions on one line ({} for none): what
// names a rule in its list.
func RuleConditions(rule *Node) string {
	c := &Node{Kind: MapNode}
	for i, k := range rule.Keys {
		if !slices.Contains(ruleBodyKeys, k) {
			c.set(k, rule.Values[i], Pos{})
		}
	}
	return c.Flow()
}

// GivesNone reports whether a rule gives no value (an empty list is none).
func GivesNone(rule *Node) bool {
	v := rule.Get("value")
	return linkRule{node: rule}.blank() || v != nil && v.Kind == SeqNode && len(v.Items) == 0
}

// OwnBlank reports whether a value has a rule of its own with a rule's
// conditions that gives no value.
func OwnBlank(n, rule *Node, word RuleWord) bool {
	own, ok1 := readRules(OwnRules(n), word)
	r, ok2 := readRule(rule, word)
	return ok1 && ok2 && slices.ContainsFunc(own, func(o linkRule) bool { return GivesNone(o.node) && o.sameConds(r) })
}

// LeavesBlank reports whether a base gives the records of a rule's
// conditions no value.
func LeavesBlank(base, rule *Node, word RuleWord) bool {
	bn, err := baseRulesOf(base, "")
	if err != nil {
		return false
	}
	brs, ok1 := readRules(bn, word)
	r, ok2 := readRule(rule, word)
	if !ok1 || !ok2 {
		return false
	}
	theirs, err := restrict(brs, r, word)
	return err == nil && !slices.ContainsFunc(theirs, func(b linkRule) bool { return !b.blank() })
}

// IsRuleList reports whether a value is a varies-by rule list.
func IsRuleList(n *Node) bool { return isRules(n) }

// LinkRules is a rule list with the rules that say what base says written
// as links; nil when there is nothing to link. Resolved against base again,
// the result gives every record what list does.
func LinkRules(list, base *Node, o RuleLinks) *Node {
	if !isRules(list) || HasRuleLinks(list) {
		return nil
	}
	read := func(n *Node) ([]linkRule, bool) {
		items, err := baseRulesOf(n, "")
		if err != nil {
			return nil, false
		}
		return readRules(items, o.Word)
	}
	rules, ok1 := read(list)
	brs, ok2 := read(base)
	if !ok1 || !ok2 || len(rules) == 0 {
		return nil
	}
	if slices.ContainsFunc(rules, linkRule.blank) {
		// The records the base has no value for are blank (resolveRules).
		if blank := (linkRule{node: &Node{Kind: MapNode, File: list.File, Line: list.Line}, conds: map[string]ruleCond{}}); !coveredByAll(brs, blank, o.Word) {
			brs = append(brs, blank)
		}
	}
	rules, brs = live(rules), live(brs)
	prior, _ := readRules(OwnRules(o.Prior), o.Word)
	pinned := make([]bool, len(rules))
	for i, r := range rules {
		pinned[i] = o.Kept != nil && o.Kept(r.node) || slices.ContainsFunc(prior, func(p linkRule) bool {
			return p.same(r) && (o.Released == nil || !o.Released(p.node))
		})
	}
	// takes reports whether rules from i on begin with want, none pinned.
	takes := func(i int, want []linkRule) bool {
		if len(want) == 0 || len(want) > len(rules)-i {
			return false
		}
		for j, w := range want {
			if pinned[i+j] || !rules[i+j].same(w) {
				return false
			}
		}
		return true
	}
	at := Pos{list.File, list.Line}
	linkOf := func(r linkRule, keys ...string) linkRule {
		n := &Node{Kind: MapNode, File: at.File, Line: at.Line}
		for _, k := range keys {
			n.set(k, r.node.Get(k), at)
		}
		n.set(FromBaseKey, &Node{Kind: ScalarNode, Raw: "true", File: at.File, Line: at.Line}, at)
		out, _ := readRule(n, o.Word)
		return out
	}
	hidden := make([]bool, len(brs)) // base rules the rules so far make unreachable
	rest := func() []linkRule {
		var out []linkRule
		for i, b := range brs {
			if !hidden[i] {
				out = append(out, b)
			}
		}
		return out
	}
	if left := rest(); len(left) == len(rules) && takes(0, left) {
		return nil // the base's own list, kept as a list on purpose
	}
	var out []linkRule
	for i := 0; i < len(rules); {
		r := rules[i]
		if left := rest(); len(left) == len(rules)-i && takes(i, left) {
			out = append(out, linkOf(r))
			break
		}
		var keys []string
		for _, k := range r.node.Keys {
			if _, ok := r.conds[k]; ok {
				keys = append(keys, k)
			}
		}
		tries := [][]string{keys}
		if len(keys) > 1 { // several rules of one value (each sex of plan B)
			tries = nil
			for _, k := range keys {
				tries = append(tries, []string{k})
			}
			tries = append(tries, keys)
		}
		n := 0
		for _, ks := range tries {
			if len(ks) == 0 {
				continue
			}
			link := linkOf(r, ks...)
			theirs, err := restrict(brs, link, o.Word)
			if err != nil {
				continue // kept as typed
			}
			var want []linkRule
			for _, b := range live(theirs) {
				if !covered(rules[:i], b) {
					want = append(want, b)
				}
			}
			if takes(i, want) {
				out, n = append(out, link), len(want)
				break
			}
		}
		if n == 0 {
			out, n = append(out, r), 1
		}
		for j, b := range brs {
			hidden[j] = hidden[j] || covered(rules[i:i+n], b)
		}
		i += n
	}
	last := out[len(out)-1]
	if !(last.link && len(last.conds) == 0) && !slices.ContainsFunc(rest(), func(r linkRule) bool { return !r.blank() }) && !slices.ContainsFunc(rules, func(r linkRule) bool { return len(r.conds) == 0 }) {
		// No rule takes every other record: they are the base's too.
		last = linkOf(last)
		out = append(out, last)
	}
	if last.link && len(last.conds) == 0 {
		// A link the whole base's covers in the end says nothing more,
		// unless a rule between them takes some of its records, or the base
		// has no such rule (rows typed as the base's one value).
		kept := func(out []linkRule) bool {
			n := &Node{Kind: SeqNode, File: at.File, Line: at.Line}
			for _, r := range out {
				n.Items = append(n.Items, r.node)
			}
			back, err := resolveRules(base, n, "", o.Word, nil, true)
			if err != nil {
				return false
			}
			got, ok := read(back)
			return ok && !slices.ContainsFunc(rules, func(r linkRule) bool { return !slices.ContainsFunc(got, r.same) })
		}
		for i := len(out) - 2; i >= 0; i-- {
			if out[i].link && !slices.ContainsFunc(out[i+1:len(out)-1], func(r linkRule) bool { return !r.link && r.meets(out[i]) }) {
				if less := slices.Delete(slices.Clone(out), i, i+1); kept(less) {
					out = less
				}
			}
		}
	}
	if !slices.ContainsFunc(out, func(r linkRule) bool { return r.link }) {
		return nil
	}
	n := &Node{Kind: SeqNode, File: at.File, Line: at.Line}
	for _, r := range out {
		n.Items = append(n.Items, r.node)
	}
	return n
}

// meets reports whether some record could match both rules.
func (r linkRule) meets(s linkRule) bool {
	for k, c := range r.conds {
		if d, ok := s.conds[k]; ok && meet(k, c, d, r.node.Get(k), s.node.Get(k)) == nil {
			return false
		}
	}
	return true
}
