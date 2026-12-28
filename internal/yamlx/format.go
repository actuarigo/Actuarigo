package yamlx

// File format versions and key moves.
//
// Every editable document (liability assumptions, reinsurance, assets,
// sensitivities, financials, generator configs) may carry a top-level
// format_version. Absent means 1. A file whose version is higher than this
// binary knows is an error. A key that moves to a new home between versions
// is a Move: the loader reads the old key at its new place with one warning
// (the one-release window), and `actuarigo upgrade` rewrites the file
// (RewriteMoves), so a key move is a deprecation plus an upgrade rule, never
// a silent rename.

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// FormatVersion is the newest file format this binary reads and writes.
const FormatVersion = 3

// FormatVersionKey is the top-level key that names a file's format version.
const FormatVersionKey = "format_version"

// versionLine matches a top-level format_version line. Its third group is
// the line's carriage return, if any: in (?m) mode $ matches only before \n,
// so a file with Windows (CRLF) line endings needs \r? before it, and the
// line itself ends where that group starts (versionLoc).
var versionLine = regexp.MustCompile(`(?m)^format_version[ \t]*:[ \t]*([^\s#]*)[ \t]*(#[^\r\n]*)?(\r?)$`)

// markLen is the length of the byte-order mark raw starts with, 0 for none.
func markLen(raw []byte) int {
	if bytes.HasPrefix(raw, []byte(bom)) {
		return len(bom)
	}
	return 0
}

// versionLoc returns the start and end of raw's format_version line,
// without its line ending, and of the version text in it; ok is false when
// raw has none.
func versionLoc(raw []byte) (start, end, valStart, valEnd int, ok bool) {
	n := markLen(raw)
	loc := versionLine.FindSubmatchIndex(raw[n:])
	if loc == nil {
		return 0, 0, 0, 0, false
	}
	return n + loc[0], n + loc[6], n + loc[2], n + loc[3], true
}

// checkVersion parses a format_version value: a whole number from 1 to
// FormatVersion.
func checkVersion(text string) (int, error) {
	v, err := strconv.Atoi(strings.Trim(strings.TrimSpace(text), `"'`))
	switch {
	case err != nil || v < 1:
		return 0, fmt.Errorf("%s %q must be a whole number from 1", FormatVersionKey, text)
	case v > FormatVersion:
		return 0, fmt.Errorf("%s %d is newer than this version of actuarigo reads (%d): upgrade actuarigo", FormatVersionKey, v, FormatVersion)
	}
	return v, nil
}

// Version returns the format version a file's text names: 1 when it names
// none.
func Version(raw []byte) (int, error) {
	_, _, vs, ve, ok := versionLoc(raw)
	if !ok {
		return 1, nil
	}
	return checkVersion(string(raw[vs:ve]))
}

// stripVersion returns raw with its format_version line blanked (so every
// other line keeps its number, and decoding errors their positions) and the
// version it named.
func stripVersion(raw []byte) ([]byte, int, error) {
	start, end, vs, ve, ok := versionLoc(raw)
	if !ok {
		return raw, 1, nil
	}
	v, err := checkVersion(string(raw[vs:ve]))
	if err != nil {
		return nil, 0, err
	}
	out := append([]byte(nil), raw...)
	for i := start; i < end; i++ {
		out[i] = ' '
	}
	return out, v, nil
}

// nodeVersion takes a parsed document's format_version out of it and
// returns the version (1 when absent).
func nodeVersion(doc *Node) (int, error) {
	v := doc.Get(FormatVersionKey)
	if v == nil {
		return 1, nil
	}
	doc.Delete(FormatVersionKey)
	text := v.Raw
	if v.IsStr {
		text = v.Str
	}
	n, err := checkVersion(text)
	if err != nil {
		return 0, fmt.Errorf("%s:%d: %w", v.File, v.Line, err)
	}
	return n, nil
}

// Move is a key that moved: From (dotted, as format version 1 wrote it) is
// read as To (dotted, as the current version writes it).
//
// A move whose From and To differ only in their last part renames a key in
// its own map (rename). Its From may reach into each item of a list with
// "[]" after the list's key, as PathKeys do: a varying assumption's rules
// are block.key[].value.leaf.
type Move struct {
	From, To string
}

// rename reports whether the move renames a key in its own map.
func (m Move) rename() bool {
	i, j := strings.LastIndex(m.From, "."), strings.LastIndex(m.To, ".")
	return i == j && m.From[:max(i, 0)] == m.To[:max(j, 0)]
}

// leaf is the last part of a dotted key.
func leaf(key string) string { return key[strings.LastIndex(key, ".")+1:] }

// nodeRef is a map entry: the map and the index of the key in it.
type nodeRef struct {
	parent *Node
	i      int
}

// lookupAll returns every map entry at a dotted key whose parts may end in
// "[]", which reaches into each item of the list at that key.
func lookupAll(doc *Node, key string) []nodeRef {
	var out []nodeRef
	var walk func(cur *Node, parts []string)
	walk = func(cur *Node, parts []string) {
		p, list := strings.CutSuffix(parts[0], "[]")
		if cur == nil || cur.Kind != MapNode {
			return
		}
		i := slices.Index(cur.Keys, p)
		if i < 0 {
			return
		}
		if len(parts) == 1 {
			out = append(out, nodeRef{cur, i})
			return
		}
		next := cur.Values[i]
		if !list {
			walk(next, parts[1:])
			return
		}
		if next != nil && next.Kind == SeqNode {
			for _, it := range next.Items {
				walk(it, parts[1:])
			}
		}
	}
	walk(doc, strings.Split(key, "."))
	return out
}

// lookupNode returns the map entry at a dotted key: its parent map and the
// index of the key in it, or nil.
func lookupNode(doc *Node, key string) (*Node, int) {
	parts := strings.Split(key, ".")
	cur := doc
	for i, p := range parts {
		if cur == nil || cur.Kind != MapNode {
			return nil, -1
		}
		idx := -1
		for j, k := range cur.Keys {
			if k == p {
				idx = j
			}
		}
		if idx < 0 {
			return nil, -1
		}
		if i == len(parts)-1 {
			return cur, idx
		}
		cur = cur.Values[idx]
	}
	return nil, -1
}

// hasMove reports whether a document has any move's old key.
func hasMove(doc *Node, moves []Move) bool {
	for _, m := range moves {
		if p, _ := lookupNode(doc, m.From); p != nil || m.rename() && len(lookupAll(doc, m.From)) > 0 {
			return true
		}
	}
	return false
}

// applyRename renames the move's key wherever the document has it and
// returns whether it did.
func applyRename(doc *Node, m Move) (bool, error) {
	refs := lookupAll(doc, m.From)
	var errs []error
	for _, r := range refs {
		pos := r.parent.KeyPos[r.i]
		if r.parent.Get(leaf(m.To)) != nil {
			errs = append(errs, fmt.Errorf("%s:%d: %s is the deprecated name of %s: give one of them", pos.File, pos.Line, leaf(m.From), leaf(m.To)))
			continue
		}
		r.parent.Keys[r.i] = leaf(m.To)
	}
	return len(refs) > 0, errors.Join(errs...)
}

// ApplyMoves moves every old key the document has to its new place and
// returns one warning per key moved. A document with both a key and its
// new place is an error. A block left empty by the moves is removed.
func ApplyMoves(doc *Node, moves []Move) ([]string, error) {
	var warns []string
	var errs []error
	for _, m := range moves {
		if m.rename() {
			did, err := applyRename(doc, m)
			if err != nil {
				errs = append(errs, err)
			} else if did {
				warns = append(warns, fmt.Sprintf("%s is deprecated: it is now %s (actuarigo upgrade rewrites the file)", m.From, m.To))
			}
			continue
		}
		parent, i := lookupNode(doc, m.From)
		if parent == nil {
			continue
		}
		v, pos := parent.Values[i], parent.KeyPos[i]
		if p, _ := lookupNode(doc, m.To); p != nil {
			errs = append(errs, fmt.Errorf("%s:%d: %s is the deprecated name of %s: give one of them", pos.File, pos.Line, m.From, m.To))
			continue
		}
		parent.Delete(m.From[strings.LastIndex(m.From, ".")+1:])
		// Create the new place's parents, then set the key.
		parts := strings.Split(m.To, ".")
		cur := doc
		for _, p := range parts[:len(parts)-1] {
			next := cur.Get(p)
			if next == nil || next.Kind == NullNode {
				next = &Node{Kind: MapNode, File: pos.File, Line: pos.Line}
				cur.set(p, next, pos)
			}
			if next.Kind != MapNode {
				errs = append(errs, fmt.Errorf("%s:%d: cannot move %s to %s: %s is not a block", pos.File, pos.Line, m.From, m.To, p))
				cur = nil
				break
			}
			cur = next
		}
		if cur == nil {
			continue
		}
		cur.set(parts[len(parts)-1], v, pos)
		warns = append(warns, fmt.Sprintf("%s is deprecated: it is now %s (actuarigo upgrade rewrites the file)", m.From, m.To))
		if parent != doc && len(parent.Keys) == 0 {
			// The old block is left empty: remove it.
			from := strings.Split(m.From, ".")
			if pp, j := lookupNode(doc, strings.Join(from[:len(from)-1], ".")); pp != nil {
				pp.Delete(pp.Keys[j])
			}
		}
	}
	return warns, errors.Join(errs...)
}

// MoveMap moves the old keys of a decoded YAML map (map[string]any) to
// their new places, as ApplyMoves does a parsed tree; a map that has both
// a key and its new place keeps the new one. It returns the moves made.
func MoveMap(doc map[string]any, moves []Move) []string {
	var made []string
	get := func(key string) (map[string]any, string, bool) {
		parts := strings.Split(key, ".")
		cur := doc
		for _, p := range parts[:len(parts)-1] {
			next, ok := cur[p].(map[string]any)
			if !ok {
				return nil, "", false
			}
			cur = next
		}
		_, ok := cur[parts[len(parts)-1]]
		return cur, parts[len(parts)-1], ok
	}
	for _, m := range moves {
		if m.rename() {
			if renameMap(doc, strings.Split(m.From, "."), leaf(m.To)) {
				made = append(made, m.From+" -> "+m.To)
			}
			continue
		}
		parent, leaf, ok := get(m.From)
		if !ok {
			continue
		}
		v := parent[leaf]
		delete(parent, leaf)
		if len(parent) == 0 && strings.Contains(m.From, ".") {
			if gp, gl, ok := get(m.From[:strings.LastIndex(m.From, ".")]); ok {
				delete(gp, gl)
			}
		}
		if _, _, exists := get(m.To); exists {
			continue
		}
		parts := strings.Split(m.To, ".")
		cur := doc
		for _, p := range parts[:len(parts)-1] {
			next, ok := cur[p].(map[string]any)
			if !ok {
				next = map[string]any{}
				cur[p] = next
			}
			cur = next
		}
		cur[parts[len(parts)-1]] = v
		made = append(made, m.From+" -> "+m.To)
	}
	return made
}

// renameMap renames the key at parts (a dotted key's parts, "[]" reaching
// into a list's items) to to in a decoded YAML map, keeping to where a map
// has both, and reports whether it found the key.
func renameMap(cur map[string]any, parts []string, to string) bool {
	p, list := strings.CutSuffix(parts[0], "[]")
	v, ok := cur[p]
	if !ok {
		return false
	}
	if len(parts) == 1 {
		delete(cur, p)
		if _, has := cur[to]; !has {
			cur[to] = v
		}
		return true
	}
	if !list {
		next, ok := v.(map[string]any)
		return ok && renameMap(next, parts[1:], to)
	}
	items, _ := v.([]any)
	found := false
	for _, it := range items {
		if next, ok := it.(map[string]any); ok && renameMap(next, parts[1:], to) {
			found = true
		}
	}
	return found
}

// LoadMergedWith is LoadMerged reading each file's moved keys (opts.Moves)
// at their new places.
func LoadMergedWith(path string, opts Options) (doc *Node, sources []string, sha string, err error) {
	return (&chainLoad{opts: opts}).merged(path)
}

// Options are what a loader that opts in hands LoadWith: the dotted keys
// whose values are paths (see LoadMerged) and the keys that moved.
type Options struct {
	PathKeys []string
	Moves    []Move
	// Layers are files merged, in order, over the file's chain (Layer):
	// a sensitivity's all-lines file and a line's own override.
	Layers []Layer
	// Dependents are keys that make sense only with another: a file that
	// removes the key (~) over a base removes them too (Dependent).
	Dependents []Dependent
	// Operators: a file merged over a base may scale or add to a number
	// of the base's ({times: x}, {plus: x}; operators.go). Off, a file
	// with one is an error.
	Operators bool
	// NamedItems are the dotted keys of the lists of named items a file may
	// give by name (replace_by_name, change_by_name).
	NamedItems []string
	// ItemKeys, when set, are the keys that give each field of a list's
	// items its meaning (FieldKeys), by list: a file that changes a field
	// and holds such a key otherwise than the base now does not run with
	// some of the number the base's (MixedItemError).
	ItemKeys func(list string) map[string]FieldKeys
	// RuleWord, when set, lets a rule list leave records to the base's
	// rules (from_base, rulelinks.go): a condition's value in one spelling.
	RuleWord RuleWord
	// LeftOutRules are the keys whose loader tells the key left out from a
	// rule with no value (rulelinks.go LeftOut).
	LeftOutRules []string
	// BlankNumber is the number a key's blank stands for, which an operator
	// over a rule or a code left blank applies to. ok is false where it
	// stands for none (no maximum, another input's value) or the key takes a
	// list. Nil: no blank stands for a number.
	BlankNumber func(key string) (x float64, ok bool)
	// BlankIdle reports whether that number is not read beside the block's
	// other keys (beside: whether the merged block gives one): the blank is
	// then left as it is. Nil: never.
	BlankIdle func(key string, beside func(name string) bool) bool
	// BlankFrom reports a key whose blank is another input's number
	// (BlankDefault.From), which the loader finds: an operator over a rule
	// left blank waits for it, as one over the key left out does.
	BlankFrom func(key string) bool
}

// Dependent is a key (dotted) and the keys that go with it: when a file
// merged over a base removes Key with a null, Keys are removed from the
// base too, unless the file sets them itself.
type Dependent struct {
	Key  string
	Keys []string
}

// dropDependents removes from base the keys that go with a key child
// removes (Options.Dependents), before child merges over it.
func dropDependents(base, child *Node, deps []Dependent) {
	for _, d := range deps {
		if v := child.At(d.Key); v == nil || v.Kind != NullNode {
			continue
		}
		for _, k := range d.Keys {
			if child.At(k) != nil {
				continue // the file's own value wins
			}
			if parent, i := lookupNode(base, k); parent != nil {
				parent.Delete(parent.Keys[i])
			}
		}
	}
}

// Loaded is a file read by LoadWith.
type Loaded struct {
	File
	Sources  []string // the files read, the file first (see LoadMerged)
	Version  int      // the file's format version (1 when it names none)
	Warnings []string // one per deprecated key read
	// ShortLists are the lists a file of the chain (or a layer) replaced
	// leaving out named items of its base's (ShortList).
	ShortLists []ShortList
	// Operators are what each operator resolved to (Options.Operators),
	// in merge order, one line each: "lapse.scalar 0.65 × 1.1 = 0.715".
	Operators []string
	// Paths are the files the merged file names at Options.PathKeys
	// (PathsAt): the tables and other files its loader reads.
	Paths []PathValue
}

// LoadWith reads the file at path strictly into v, as LoadExtends does,
// reading its format_version and the moved keys of opts at their new place
// (one warning each), with opts.Layers merged over it. A file with neither
// extends, a moved key nor layers is read exactly as Load reads it. When
// some keys are in error and the rest decoded, the Loaded comes with the
// *DecodeErrors (Complete), for a loader that reads on.
func LoadWith(path string, opts Options, v any) (Loaded, error) {
	doc, raw, err := ParseFile(path)
	if err != nil {
		return Loaded{}, err
	}
	if !HasExtends(raw) && !hasMove(doc, opts.Moves) && len(opts.Layers) == 0 {
		if n, key := FindOperator(doc); n != nil && opts.Operators {
			return Loaded{}, errNeedsBase(n, key)
		}
		f, err := Load(path, v)
		if err != nil && !completeDecode(err) {
			return Loaded{}, err
		}
		ver, _ := Version(raw)
		return Loaded{File: f, Sources: []string{path}, Version: ver, Paths: PathsAt(doc, opts.PathKeys, path)}, err
	}
	l := &chainLoad{opts: opts}
	merged, sources, sha, err := l.merged(path)
	if err != nil {
		return Loaded{}, err
	}
	derr := pendingErrors(merged, merged.Decode(v))
	if derr != nil && !completeDecode(derr) {
		return Loaded{}, derr
	}
	text, _ := merged.Canonical()
	return Loaded{File: File{Path: path, Raw: text, SHA256: sha}, Sources: sources, Version: l.version, Warnings: l.warnings, ShortLists: l.short,
		Operators: l.ops, Paths: PathsAt(merged, opts.PathKeys, path)}, derr
}

// completeDecode reports whether err is a decode's errors after which the
// rest of the file decoded (DecodeErrors.Complete).
func completeDecode(err error) bool {
	var de *DecodeErrors
	return errors.As(err, &de) && de.Complete
}
