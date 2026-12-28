package yamlx

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// ReplaceByName marks an explicit list of replacements. Plain sequences
// still replace the entire list, including when they are empty.
const ReplaceByName = "replace_by_name"

// ChangeByName marks a list of changes to the base's named items: each names
// an item and gives only the fields it changes. Every other field, and every
// other item, is the base's as it is when the file loads:
//
//	riders:
//	  change_by_name:
//	    - name: ADB
//	      to_age: 65
//	      premium_pct_of_base_premium:
//	        - {sex: male, value: 0.2}
//	        - {from_base: true}      # the base item's rules (rulelinks.go)
//
// Items match by name, never by place. A field merges as a key of a file
// over a base does: a block key by key, ~ removes the field, anything else
// replaces it.
const ChangeByName = "change_by_name"

// namedChanges are the entries of a list given by name and how they are
// given (ReplaceByName or ChangeByName); nil when it is not.
func namedChanges(list *Node) (*Node, string) {
	for _, k := range []string{ReplaceByName, ChangeByName} {
		if n := list.Get(k); n != nil {
			return n, k
		}
	}
	return nil, ""
}

// NamedChanges are the entries of a list given as changes by name
// (ChangeByName), nil for a list given any other way.
func NamedChanges(list *Node) []*Node {
	if n := list.Get(ChangeByName); n != nil && n.Kind == SeqNode {
		return n.Items
	}
	return nil
}

// NamedItemError identifies a replacement that cannot safely be applied.
// An editor can offer to repair the file that actually owns the override.
type NamedItemError struct {
	File              string
	Line              int
	Key, Name, Reason string
}

func (e *NamedItemError) Error() string {
	return fmt.Sprintf("%s:%d: %s replacement %q %s", e.File, e.Line, e.Key, e.Name, e.Reason)
}

// resolveNamedItems replaces the lists child gives by name by the base's
// lists with those items replaced or changed. It runs after rewriting base
// paths and before ordinary merging. A replaced item is replaced whole, so
// mutually exclusive sources (one rate and a schedule, for example) cannot
// be combined; a changed one is the file's own word on every field it gives.
// from is the base as its rules are read for a link (merge).
func resolveNamedItems(base, from, child *Node, opts *Options) error {
	for _, key := range opts.NamedItems {
		if err := resolveNamedList(base, from, child, key, opts); err != nil {
			return err
		}
	}
	return nil
}

func resolveNamedList(base, from, child *Node, key string, opts *Options) error {
	target := child.At(key)
	changes, how := namedChanges(target)
	if changes == nil {
		if block := base.At(key); isBlock(target) && isBlock(block) { // one item, with no name
			return heldApart(block, target, nil, key, opts)
		}
		return nil
	}
	if len(target.Keys) != 1 || changes.Kind != SeqNode || len(changes.Items) == 0 {
		return fmt.Errorf("%s:%d: %s needs only %s with a nonempty list", target.File, target.Line, key, how)
	}
	// Only names selected by the child need an unambiguous match. Leave
	// validation of all other items to the ordinary product loader.
	pending := make(map[string]*Node, len(changes.Items))
	for _, item := range changes.Items {
		name := itemName(item)
		if strings.TrimSpace(name) == "" || pending[name] != nil {
			return &NamedItemError{item.File, item.Line, key, name, "needs a nonempty, unique name"}
		}
		pending[name] = item
	}
	list := func(n *Node) []*Node {
		if n = n.At(key); n != nil && n.Kind == SeqNode {
			return slices.Clone(n.Items)
		}
		return nil
	}
	items, theirs := list(base), list(from)
	for i, item := range items {
		name := itemName(item)
		replacement, selected := pending[name]
		if !selected {
			continue
		}
		if replacement == nil {
			return &NamedItemError{target.File, target.Line, key, name, "matches multiple base items"}
		}
		items[i] = replacement
		if how == ChangeByName {
			changed, err := changedItem(item, theirs[i], replacement, key, opts)
			if err != nil {
				return err
			}
			items[i] = changed
		}
		pending[name] = nil
	}
	for _, item := range changes.Items {
		if name := itemName(item); pending[name] != nil {
			return &NamedItemError{item.File, item.Line, key, name, "has no matching base item"}
		}
	}
	*target = Node{Kind: SeqNode, Items: items, File: target.File, Line: target.Line}
	return nil
}

// changedItem is a base's item with the fields an entry gives. from is the
// item as a link reads its rules.
func changedItem(item, from, entry *Node, key string, opts *Options) (*Node, error) {
	own := entry
	entry = entry.clone()
	if HasRuleLinks(entry) {
		if opts.RuleWord == nil {
			at, k := findRuleLink(entry, key)
			return nil, errLinkInList(at, k)
		}
		if err := resolveLinks(from, entry, key, opts.RuleWord, nil); err != nil {
			return nil, err
		}
	}
	changed := overFields(item.clone(), entry)
	return changed, heldApart(item, own, changed, key, opts)
}

// MixedItemError is a number of an item partly the file's and partly the
// base's, or the base's own, under a key that gives it its meaning (By)
// which the file holds otherwise than the base now: a rate typed as a share
// of premium for some policies, the others' now an amount per policy.
type MixedItemError struct {
	File                 string
	Line                 int
	Key, Name, Field, By string
	// Follows: the whole number is the base's.
	Follows bool
}

func (e *MixedItemError) Error() string {
	what := "is partly the base's"
	if e.Follows {
		what = "is the base's"
	}
	return fmt.Sprintf("%s:%d: %s %q: %s %s, and its %s is not the base's any more", e.File, e.Line, e.Key, e.Name, e.Field, what, e.By)
}

// heldApart checks an entry over a base's item (changed: the result; nil
// for a block with no name, whose other keys any file over it may leave).
func heldApart(item, entry, changed *Node, key string, opts *Options) error {
	if opts.ItemKeys == nil {
		return nil
	}
	keys := opts.ItemKeys(key)
	for _, field := range slices.Sorted(maps.Keys(keys)) {
		mine, theirs := entry.At(field), item.At(field)
		partly := mine != nil && (HasRuleLinks(mine) || isBlock(mine) && isBlock(theirs) &&
			slices.ContainsFunc(theirs.Keys, func(k string) bool { return mine.Get(k) == nil }))
		follows := mine == nil && changed != nil && given(changed.At(field))
		if !partly && !follows {
			continue
		}
		by := keys[field].All()
		if follows { // which kinds take it is the loader's to say
			by = keys[field].Meaning
		}
		for _, k := range by {
			if held := entry.At(k); held != nil && !SameValue(held, item.At(k)) {
				return &MixedItemError{entry.File, entry.Line, key, itemName(entry), field, k, follows}
			}
		}
	}
	return nil
}

// WithRemovals is a block's changes (ItemChanges) as an ordinary file over
// the base gives them, where a map merges key by key: a value that takes the
// place of the base's map whole (a column for a table) has the base's other
// keys at ~. ItemChanges says so of a block itself.
func WithRemovals(changes, base *Node) *Node {
	out := changes.clone()
	for i, k := range out.Keys {
		v, b := out.Values[i], base.Get(k)
		switch {
		case b == nil || b.Kind != MapNode || v.Kind != MapNode || IsOperator(v):
		case isBlock(v) && isBlock(b):
			out.Values[i] = WithRemovals(v, b)
		default:
			for _, gone := range b.Keys {
				if v.Get(gone) == nil {
					v.set(gone, &Node{Kind: NullNode}, Pos{v.File, v.Line})
				}
			}
		}
	}
	return out
}

// HoldItemKeys completes an item's changes (ItemChanges: entry, nil for
// none) so that a number and the keys that give it its meaning (keys) are
// held together: a changed number holds its keys as they are, and a key
// changed now holds the numbers it gives a meaning to, whole. A number put
// back to the base lets go of its keys, and a key of the numbers it held.
// letGo reports that a value the item still has went back to the base.
func HoldItemKeys(entry, item, base, prior *Node, keys map[string]FieldKeys, released func(field string) bool) (out *Node, letGo bool) {
	if entry == nil {
		entry = &Node{Kind: MapNode, File: item.File, Line: item.Line}
	}
	entry = entry.clone()
	numbers := map[string][]string{} // by key
	for _, field := range slices.Sorted(maps.Keys(keys)) {
		for _, k := range keys[field].All() {
			numbers[k] = append(numbers[k], field)
		}
	}
	drop := func(key string) {
		if entry.At(key) != nil {
			entry.deleteAt(key)
			letGo = letGo || !SameValue(item.At(key), base.At(key))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(numbers)) {
		differs := !SameValue(item.At(k), base.At(k))
		if released(k) {
			for _, field := range numbers[k] {
				if SameValue(item.At(field), base.At(field)) {
					drop(field)
				}
			}
		}
		switch held := prior.At(k); {
		case held != nil && SameValue(held, item.At(k)):
			was, gone := 0, 0
			for _, field := range numbers[k] {
				if prior.At(field) != nil {
					was++
					if entry.At(field) == nil {
						gone++
					}
				}
			}
			if was > 0 && gone == was || differs && gone > 0 {
				drop(k)
				if differs { // the others were given for it too
					for _, field := range numbers[k] {
						drop(field)
					}
				}
			}
		case differs:
			for _, field := range numbers[k] {
				if v := item.At(field); given(v) {
					entry.setAt(field, v.clone())
				}
			}
		}
	}
	for _, field := range slices.Sorted(maps.Keys(keys)) {
		if v := entry.At(field); !given(v) {
			continue
		}
		for _, k := range keys[field].All() {
			if entry.At(k) != nil {
				continue
			}
			if v := item.At(k); given(v) {
				entry.setAt(k, v.clone())
			} else {
				entry.setAt(k, &Node{Kind: NullNode})
			}
		}
	}
	if len(entry.Keys) == 0 {
		return nil, letGo
	}
	return entry.inOrderOf(item), letGo
}

// setAt sets a dotted key of a map, making the maps above it.
func (n *Node) setAt(key string, v *Node) {
	k, rest, deep := strings.Cut(key, ".")
	if !deep {
		n.set(k, v, Pos{n.File, n.Line})
		return
	}
	in := n.Get(k)
	if in == nil || in.Kind != MapNode {
		in = &Node{Kind: MapNode, File: n.File, Line: n.Line}
		n.set(k, in, Pos{n.File, n.Line})
	}
	in.setAt(rest, v)
}

// deleteAt removes a dotted key of a map, and a map it leaves empty.
func (n *Node) deleteAt(key string) {
	k, rest, deep := strings.Cut(key, ".")
	if in := n.Get(k); deep && in != nil && in.Kind == MapNode {
		if in.deleteAt(rest); len(in.Keys) > 0 {
			return
		}
	}
	n.Delete(k)
}

// inOrderOf is a map with its keys in another's order, any others after.
func (n *Node) inOrderOf(like *Node) *Node {
	out := &Node{Kind: MapNode, File: n.File, Line: n.Line}
	for _, k := range append(slices.Clone(like.Keys), n.Keys...) {
		if v := n.Get(k); v != nil && out.Get(k) == nil {
			if in := like.Get(k); isBlock(v) && isBlock(in) {
				v = v.inOrderOf(in)
			}
			out.set(k, v, Pos{n.File, n.Line})
		}
	}
	return out
}

// overFields is Merge for an item's fields: a value that reads each record's
// own (a column, a table, codes) is not a block, and is replaced whole.
func overFields(base, child *Node) *Node {
	if base == nil || !isBlock(base) || !isBlock(child) {
		return child
	}
	for i, k := range child.Keys {
		if v := child.Values[i]; v.Kind == NullNode {
			base.Delete(k)
		} else {
			base.set(k, overFields(base.Get(k), v), child.KeyPos[i])
		}
	}
	return base
}

// IsBlock reports whether a value is a block of keys, not one that reads
// each record's own.
func IsBlock(n *Node) bool { return isBlock(n) }

func isBlock(n *Node) bool {
	return n != nil && n.Kind == MapNode && readOf(n) == "" && n.Get(FromTableKey) == nil && n.Get("codes") == nil && !IsOperator(n)
}

// ItemChange says how ItemChanges tells the file's own fields.
type ItemChange struct {
	Word RuleWord
	// Released reports whether the user put a prior field (dotted, in the
	// item), or a rule of it, back to the base; Kept whether they put a rule
	// on Default. rule is nil for the field itself.
	Released, Kept func(field string, rule *Node) bool
	// Varies reports whether a list at a field is a varies-by rule list: a
	// schedule's rows ({age: 60, value: 0.05}) read like rules. Nil: always.
	Varies func(field string) bool
}

// ItemChanges is the way back, for an editor's save: the fields of an item
// (a block) that are not the base item's, as an entry of ChangeByName gives
// them, its rules that say what the base's say written as links. A field
// the file held (prior, its entry before the save) with the value the item
// still has stays its own while the base says the same. Nil for none.
func ItemChanges(item, base, prior *Node, o ItemChange) *Node {
	return itemChanges(item, base, prior, "", o)
}

func itemChanges(item, base, prior *Node, at string, o ItemChange) *Node {
	out := &Node{Kind: MapNode, File: item.File, Line: item.Line}
	keys := slices.Clone(item.Keys)
	for _, k := range base.Keys {
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	if prior != nil {
		for _, k := range prior.Keys {
			if !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	}
	for _, k := range keys {
		mine, theirs, held, field := item.Get(k), base.Get(k), prior.Get(k), join(at, k)
		if held != nil && o.Released != nil && o.Released(field, nil) {
			held = nil
		}
		put := func(v *Node) { out.set(k, v, Pos{item.File, item.Line}) }
		switch {
		case !given(mine):
			if given(theirs) || held != nil && held.Kind == NullNode {
				put(&Node{Kind: NullNode})
			}
		case isBlock(mine) && isBlock(theirs):
			if ch := itemChanges(mine, theirs, held, field, o); ch != nil {
				put(ch)
			}
		case isRules(mine) && (o.Varies == nil || o.Varies(field)) && !(held == nil && SameValue(mine, theirs)):
			rules := RuleLinks{Word: o.Word, Prior: held}
			if o.Released != nil {
				rules.Released = func(r *Node) bool { return o.Released(field, r) }
			}
			if o.Kept != nil {
				rules.Kept = func(r *Node) bool { return o.Kept(field, r) }
			}
			links := LinkRules(mine, theirs, rules)
			switch {
			case links == nil && SameValue(mine, theirs) && !rules.pins(mine):
				// The base's list, none of its rules the file's own.
			case links == nil:
				put(mine)
			case len(OwnRules(links)) > 0:
				put(links)
			}
		case !SameValue(mine, theirs) || held != nil && SameValue(mine, held):
			put(mine)
		}
	}
	if len(out.Keys) == 0 {
		return nil
	}
	return out
}

// SameValue reports whether two values say the same: numbers by value, files
// by path, a missing one as null.
func SameValue(a, b *Node) bool { return sameRuleValue(a, b) }

// ApplyItemChanges is the list at key with entries of ChangeByName applied, as a file
// over it runs.
func ApplyItemChanges(key string, list *Node, entries []*Node, opts Options) (*Node, error) {
	return applyList(key, list, &Node{Kind: MapNode, Keys: []string{ChangeByName}, Values: []*Node{{Kind: SeqNode, Items: entries}}, KeyPos: []Pos{{}}}, opts)
}

// ApplyList is the list, or the one block, at key as a file over it holding
// held there runs, whichever way held gives it (whole, by name, a block's
// keys). A number held apart from its meaning is not refused.
func ApplyList(key string, list, held *Node, opts Options) (*Node, error) {
	opts.ItemKeys = nil
	if changes, _ := namedChanges(held); changes == nil && isBlock(held) && isBlock(list) {
		return ApplyChanges(key, list, held, opts)
	}
	return applyList(key, list, held.clone(), opts)
}

func applyList(key string, list, held *Node, opts Options) (*Node, error) {
	doc := func(n *Node) *Node {
		d := &Node{Kind: MapNode}
		d.setAt(key, n)
		return d
	}
	base, child := doc(list), doc(held)
	if err := resolveNamedList(base, base, child, key, &opts); err != nil {
		return nil, err
	}
	return child.At(key), nil
}

// ApplyChanges is a block with the keys of a file over it applied, its links
// resolved; key is the block's.
func ApplyChanges(key string, block, changes *Node, opts Options) (*Node, error) {
	if err := heldApart(block, changes, nil, key, &opts); err != nil {
		return nil, err
	}
	opts.ItemKeys = nil
	return changedItem(block, block, changes, key, &opts)
}

// FieldKeys are the keys of an item that say what one of its numbers means
// (dotted, in the item): Meaning what the number is (charged on what, for
// what term), Kind the item's kind, some of which alone take it.
type FieldKeys struct{ Kind, Meaning []string }

// All are the kind and meaning keys.
func (k FieldKeys) All() []string { return append(slices.Clone(k.Kind), k.Meaning...) }
