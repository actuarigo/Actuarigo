package yamlx

// extends: a YAML file may name one base file it extends, relative to
// itself, and say only what it changes:
//
//	extends: ../liability_assumptions.yaml
//	basis_name: preneed mortality +10%
//	mortality:
//	  scalar: 1.10
//
// Maps merge key by key, the child's value winning; everything else
// (scalars, lists, varies-by rule lists) is replaced whole. A null (~) in
// the child removes the key. A base may extend another (a chain of at most
// MaxExtendsDepth files); a cycle is an error.
//
// Paths in a base keep meaning the file next to the base: before merging,
// every string at one of the loader's path keys in the base is rewritten to
// be relative to the child's folder. Code table paths are resolved once
// the chain is assembled, when the final child's folder is known. The
// strict decode then runs on the merged tree, and its errors name the file
// and line each node came from.
//
// Only loaders that opt in (LoadMerged, LoadExtends) read extends; Load
// rejects it.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
	"github.com/goccy/go-yaml/token"
)

// ExtendsKey is the key that names a file's base.
const ExtendsKey = "extends"

// MaxExtendsDepth is the longest chain of files, the child included.
const MaxExtendsDepth = 8

// NodeKind is the kind of a Node.
type NodeKind int

const (
	MapNode NodeKind = iota
	SeqNode
	ScalarNode
	NullNode
)

// Node is a YAML value with the file and line it came from.
type Node struct {
	Kind NodeKind
	// Keys and Values are a map's entries, in order; KeyPos where each key
	// was written.
	Keys   []string
	Values []*Node
	KeyPos []Pos
	Items  []*Node // a sequence's items
	// A scalar: Str for a string (IsStr), else Raw, its text as written.
	Str   string
	IsStr bool
	Raw   string
	File  string
	Line  int
	// unset marks a rule a link's merge wrote with no value, for records of
	// a base that leaves the key out (rulelinks.go): an operator over it is
	// one over the key left out.
	unset bool
}

// Get returns a map's value at key, or nil.
func (n *Node) Get(key string) *Node {
	if n == nil || n.Kind != MapNode {
		return nil
	}
	for i, k := range n.Keys {
		if k == key {
			return n.Values[i]
		}
	}
	return nil
}

// Delete removes a key from a map.
func (n *Node) Delete(key string) {
	for i, k := range n.Keys {
		if k == key {
			n.Keys = append(n.Keys[:i:i], n.Keys[i+1:]...)
			n.Values = append(n.Values[:i:i], n.Values[i+1:]...)
			n.KeyPos = append(n.KeyPos[:i:i], n.KeyPos[i+1:]...)
			return
		}
	}
}

func (n *Node) set(key string, v *Node, p Pos) {
	for i, k := range n.Keys {
		if k == key {
			n.Values[i], n.KeyPos[i] = v, p
			return
		}
	}
	n.Keys, n.Values, n.KeyPos = append(n.Keys, key), append(n.Values, v), append(n.KeyPos, p)
}

// Extends returns the base a document names, or "".
func Extends(doc *Node) (string, error) {
	v := doc.Get(ExtendsKey)
	if v == nil {
		return "", nil
	}
	if v.Kind != ScalarNode || !v.IsStr || strings.TrimSpace(v.Str) == "" {
		return "", fmt.Errorf("%s:%d: %q must be the path of one base file", v.File, v.Line, ExtendsKey)
	}
	return strings.TrimSpace(v.Str), nil
}

// ParseFile reads a YAML file into a Node tree. An empty file is an empty
// map.
func ParseFile(path string) (*Node, []byte, error) {
	n, raw, err := parseFileBytes(path)
	return n, WithoutMark(raw), err
}

// parseFileBytes is ParseFile returning the file's own bytes, a byte-order
// mark kept, for a caller that hashes them.
func parseFileBytes(path string) (*Node, []byte, error) {
	raw, err := ReadYAMLBytes(path)
	if err != nil {
		return nil, nil, err
	}
	n, err := parseNode(WithoutMark(raw), path)
	return n, raw, err
}

func parseNode(raw []byte, path string) (*Node, error) {
	if err := CheckEncoding(raw, path); err != nil {
		return nil, err
	}
	f, err := parser.ParseBytes(raw, 0)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(f.Docs) > 1 {
		return nil, fmt.Errorf("%s: one YAML document per file", path)
	}
	if len(f.Docs) == 0 || f.Docs[0].Body == nil {
		return &Node{Kind: MapNode, File: path, Line: 1}, nil
	}
	n, err := fromAST(f.Docs[0].Body, path)
	if err != nil {
		return nil, err
	}
	if n.Kind != MapNode {
		return nil, fmt.Errorf("%s: the file must be a mapping of keys", path)
	}
	return n, nil
}

func fromAST(an ast.Node, file string) (*Node, error) {
	line := 0
	if tk := an.GetToken(); tk != nil && tk.Position != nil {
		line = tk.Position.Line
	}
	unsupported := func(what string) error {
		return fmt.Errorf("%s:%d: %s are not supported in a file that extends or is extended", file, line, what)
	}
	switch x := an.(type) {
	case *ast.DocumentNode:
		return fromAST(x.Body, file)
	case *ast.CommentGroupNode:
		return &Node{Kind: NullNode, File: file, Line: line}, nil
	case *ast.MappingNode:
		n := &Node{Kind: MapNode, File: file, Line: line}
		for _, v := range x.Values {
			if err := addEntry(n, v, file); err != nil {
				return nil, err
			}
		}
		return n, nil
	case *ast.MappingValueNode:
		n := &Node{Kind: MapNode, File: file, Line: line}
		return n, addEntry(n, x, file)
	case *ast.SequenceNode:
		n := &Node{Kind: SeqNode, File: file, Line: line}
		for _, v := range x.Values {
			item, err := fromAST(v, file)
			if err != nil {
				return nil, err
			}
			n.Items = append(n.Items, item)
		}
		return n, nil
	case *ast.NullNode:
		return &Node{Kind: NullNode, File: file, Line: line}, nil
	case *ast.StringNode:
		if x.GetToken().Type == token.StringType {
			if _, ok := paddedInteger(x.Value); ok {
				return &Node{Kind: ScalarNode, Raw: x.Value, File: file, Line: line}, nil
			}
		}
		return &Node{Kind: ScalarNode, IsStr: true, Str: x.Value, File: file, Line: line}, nil
	case *ast.LiteralNode:
		return &Node{Kind: ScalarNode, IsStr: true, Str: x.Value.Value, File: file, Line: line}, nil
	case *ast.IntegerNode, *ast.FloatNode, *ast.BoolNode, *ast.InfinityNode, *ast.NanNode:
		return &Node{Kind: ScalarNode, Raw: x.GetToken().Value, File: file, Line: line}, nil
	case *ast.AnchorNode:
		return fromAST(x.Value, file)
	case *ast.AliasNode:
		return nil, unsupported("aliases")
	case *ast.TagNode:
		return nil, unsupported("tags")
	}
	return nil, fmt.Errorf("%s:%d: cannot read this YAML (%s)", file, line, an.Type())
}

func addEntry(n *Node, v *ast.MappingValueNode, file string) error {
	line := 0
	if tk := v.Key.GetToken(); tk != nil && tk.Position != nil {
		line = tk.Position.Line
	}
	if v.Key.IsMergeKey() {
		return fmt.Errorf("%s:%d: merge keys (<<) are not supported in a file that extends or is extended", file, line)
	}
	key := v.Key.GetToken().Value
	if s, ok := v.Key.(*ast.StringNode); ok {
		key = s.Value
	}
	if containsKey(n.Keys, key) {
		return fmt.Errorf("%s:%d: key %q is given twice", file, line, key)
	}
	val, err := fromAST(v.Value, file)
	if err != nil {
		return err
	}
	n.Keys, n.Values, n.KeyPos = append(n.Keys, key), append(n.Values, val), append(n.KeyPos, Pos{File: file, Line: line})
	return nil
}

func containsKey(keys []string, k string) bool {
	for _, x := range keys {
		if x == k {
			return true
		}
	}
	return false
}

// LoadMerged reads the file at path and, when it extends a base, the chain
// of bases, and merges them (see the top of this file). pathKeys are the
// dotted keys whose string values are file paths, rewritten from each
// base's folder to its child's; an entry "key:word1,word2" names values at
// key that are not paths (universal_life.corridor:gpt,none); a part "*"
// is every value of a map whose keys the user names (rate_tables.*). It returns the
// merged tree without the extends key, the files read (the child first) and
// the SHA-256 of the merged canonical YAML. A file that extends nothing
// hashes as its bytes on disk, as Load does.
func LoadMerged(path string, pathKeys []string) (doc *Node, sources []string, sha string, err error) {
	return (&chainLoad{opts: Options{PathKeys: pathKeys}}).merged(path)
}

// chainLoad loads a file and the chain of bases it extends, reading each
// file's format_version and moving its old keys (Options.Moves) before
// merging, so a base in one format version merges with a child in another.
type chainLoad struct {
	opts     Options
	version  int      // the first file's format version
	warnings []string // one per old key read, naming its file
	short    []ShortList
	ops      []string // what each operator resolved to (Loaded.Operators)
}

// ShortList is a list a file merged over a base replaced (lists replace
// whole), leaving out named items the base's list had: its dotted key, the
// file and the names left out, in the base's order. A loader explains with
// it an error on a name the rest of the file still uses.
type ShortList struct {
	Key, File string
	Left      []string
}

// shortLists records the lists child replaces in base that leave out
// named items (a list item's name key).
func (l *chainLoad) shortLists(base, child *Node, file, prefix string) {
	if base == nil || base.Kind != MapNode || child.Kind != MapNode {
		return
	}
	for i, k := range child.Keys {
		cv, bv := child.Values[i], base.Get(k)
		if bv == nil {
			continue
		}
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}
		switch {
		case cv.Kind == MapNode:
			l.shortLists(bv, cv, file, key)
		case cv.Kind == SeqNode && bv.Kind == SeqNode:
			kept := map[string]bool{}
			for _, it := range cv.Items {
				kept[itemName(it)] = true
			}
			var left []string
			for _, it := range bv.Items {
				if n := itemName(it); n != "" && !kept[n] {
					left = append(left, n)
				}
			}
			if len(left) > 0 {
				l.short = append(l.short, ShortList{Key: key, File: file, Left: left})
			}
		}
	}
}

// itemName is a list item's name key, or "".
func itemName(n *Node) string {
	v := n.Get("name")
	if v == nil || v.Kind != ScalarNode {
		return ""
	}
	if v.IsStr {
		return v.Str
	}
	return v.Raw
}

// merged is LoadMerged with the chainLoad's options.
func (l *chainLoad) merged(path string) (doc *Node, sources []string, sha string, err error) {
	doc, sources, raw, err := l.chain(path, nil)
	if err != nil {
		return nil, nil, "", err
	}
	if len(l.opts.Layers) > 0 {
		var files []string
		if doc, files, err = l.layers(doc, path); err != nil {
			return nil, nil, "", err
		}
		sources = append(files, sources...)
	}
	if len(sources) > 1 {
		resolveCodePaths(doc, l.opts.PathKeys, path)
	}
	if len(sources) == 1 {
		sum := sha256.Sum256(raw)
		return doc, sources, hex.EncodeToString(sum[:]), nil
	}
	text, _ := doc.Canonical()
	sum := sha256.Sum256(text)
	return doc, sources, hex.EncodeToString(sum[:]), nil
}

// chain loads path and its bases; seen holds the chain so far (the files
// that extend path, as absolute paths).
func (l *chainLoad) chain(path string, seen []string) (*Node, []string, []byte, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, s := range seen {
		if s == abs {
			return nil, nil, nil, fmt.Errorf("%s: extends cycle: %s", path, strings.Join(append(seen, abs), " -> "))
		}
	}
	seen = append(seen, abs)
	if len(seen) > MaxExtendsDepth {
		return nil, nil, nil, fmt.Errorf("%s: extends chain longer than %d files: %s", path, MaxExtendsDepth, strings.Join(seen, " -> "))
	}
	doc, raw, ver, err := l.read(path)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(seen) == 1 {
		l.version = ver
	}
	basePath, err := Extends(doc)
	if err == nil && basePath == "" && l.opts.Operators {
		if n, key := FindOperator(doc); n != nil {
			err = errNeedsBase(n, key)
		}
	}
	if err == nil && basePath == "" && l.opts.RuleWord != nil {
		if n, key := findRuleLink(doc, ""); n != nil {
			err = errLinkNeedsBase(n, key)
		}
	}
	if err != nil || basePath == "" {
		return doc, []string{path}, raw, err
	}
	doc.Delete(ExtendsKey)
	full := Rel(path, basePath)
	base, sources, _, err := l.chain(full, seen)
	if err != nil {
		return nil, nil, nil, err
	}
	rewritePaths(base, l.opts.PathKeys, filepath.Dir(full), filepath.Dir(path), false)
	dropDependents(base, doc, l.opts.Dependents)
	l.shortLists(base, doc, path, "")
	merged, err := l.merge(base, doc, path)
	if err != nil {
		return nil, nil, nil, err
	}
	return merged, append([]string{path}, sources...), raw, nil
}

// merge merges child over base: Merge, or with operators (Options.
// Operators) mergeOps, keeping what each resolved to. path is the file the
// merged paths are relative to.
func (l *chainLoad) merge(base, child *Node, path string) (*Node, error) {
	from := base
	if l.opts.RuleWord != nil && HasRuleLinks(child) {
		// The base's rules as this file sees them: a code's table, whose
		// path is otherwise resolved after the merge, moves out of codes.
		from = base.clone()
		resolveCodePaths(from, l.opts.PathKeys, path)
	}
	if err := resolveNamedItems(base, from, child, &l.opts); err != nil {
		return nil, err
	}
	if l.opts.RuleWord != nil && HasRuleLinks(child) {
		if err := ResolveRuleLinks(from, child, l.opts.RuleWord, l.opts.LeftOutRules...); err != nil {
			return nil, err
		}
	}
	if !l.opts.Operators {
		return Merge(base, child), nil
	}
	return mergeOps(base, child, "", &l.opts, &l.ops)
}

// read reads one file of a chain or a layer: its tree, checked for NaN and
// ±Inf at the user's own lines, without its format_version (returned), and
// with its moved keys at their new places (one warning each).
func (l *chainLoad) read(path string) (*Node, []byte, int, error) {
	doc, raw, err := parseFileBytes(path)
	if err != nil {
		return nil, nil, 0, err
	}
	if err := CheckFinite(raw, path); err != nil {
		return nil, nil, 0, err
	}
	ver, err := nodeVersion(doc)
	if err != nil {
		return nil, nil, 0, err
	}
	if !l.opts.Operators {
		if err := checkNoOperators(doc); err != nil {
			return nil, nil, 0, err
		}
	} else if err := checkOperatorLists(doc, ""); err != nil {
		return nil, nil, 0, err
	}
	if len(l.opts.Moves) > 0 {
		warns, err := ApplyMoves(doc, l.opts.Moves)
		if err != nil {
			return nil, nil, 0, err
		}
		for _, w := range warns {
			l.warnings = append(l.warnings, filepath.Base(path)+": "+w)
		}
	}
	return doc, raw, ver, nil
}

// Layer is a file merged over a loaded chain (Options.Layers), as a child
// that extends it would be: Merge's rule, its relative paths (Options.
// PathKeys) rewritten from its own folder to the chain's. A layer is read as
// a chain's file is (format_version, moved keys); Edit, when set, then
// changes its tree before it merges (removes keys). A layer must not extend
// another: Edit removes an extends key the caller has already followed. Over,
// when set, then changes the chain the layer merges over: a value's form, for
// a part of it to merge into.
type Layer struct {
	Path string
	Edit func(doc *Node) error
	Over func(chain, layer *Node)
}

// ReadLayer reads a file as a layer is read (format_version, NaN and ±Inf,
// moved keys), without merging it: for a caller that checks a layer's keys
// before it merges.
func ReadLayer(path string, opts Options) (doc *Node, warnings []string, err error) {
	l := &chainLoad{opts: opts}
	doc, _, _, err = l.read(path)
	return doc, l.warnings, err
}

// layers merges opts.Layers, in order, over doc, the chain of the file at
// path; it returns the merged tree and the layers' files, the last first.
func (l *chainLoad) layers(doc *Node, path string) (*Node, []string, error) {
	var files []string
	for _, ly := range l.opts.Layers {
		top, _, _, err := l.read(ly.Path)
		if err != nil {
			return nil, nil, err
		}
		if ly.Edit != nil {
			if err := ly.Edit(top); err != nil {
				return nil, nil, err
			}
		}
		if ly.Over != nil {
			ly.Over(doc, top)
		}
		if v := top.Get(ExtendsKey); v != nil {
			return nil, nil, fmt.Errorf("%s:%d: %q is not supported in this file: it is merged over another, and extends none", ly.Path, v.Line, ExtendsKey)
		}
		rewritePaths(top, l.opts.PathKeys, filepath.Dir(ly.Path), filepath.Dir(path), false)
		dropDependents(doc, top, l.opts.Dependents)
		l.shortLists(doc, top, ly.Path, "")
		if doc, err = l.merge(doc, top, path); err != nil {
			return nil, nil, err
		}
		files = append([]string{ly.Path}, files...)
	}
	return doc, files, nil
}

// At returns the value at a dotted key of a map, or nil.
func (n *Node) At(key string) *Node {
	if parent, i := lookupNode(n, key); parent != nil {
		return parent.Values[i]
	}
	return nil
}

// Merge merges child over base: maps key by key with the child's value
// winning, anything else replaced whole; a null in the child removes the
// key. It changes and returns base.
func Merge(base, child *Node) *Node {
	if base == nil || base.Kind != MapNode || child.Kind != MapNode {
		return child
	}
	for i, k := range child.Keys {
		cv := child.Values[i]
		switch {
		case cv.Kind == NullNode:
			base.Delete(k)
		case base.Get(k) != nil && base.Get(k).Kind == MapNode && cv.Kind == MapNode:
			// The merged map's key is the child's; its entries keep their
			// own positions.
			base.set(k, Merge(base.Get(k), cv), child.KeyPos[i])
		default:
			base.set(k, cv, child.KeyPos[i])
		}
	}
	return base
}

// RewritePaths rewrites every relative path at one of pathKeys in doc from
// relative to fromDir to relative to toDir. A key whose value is a list of
// varies-by rules applies to each rule's value, and the rest of a dotted key
// continues inside it (mortality.improvement.scale in a rule's value). A
// part ending in [] is a list of maps whose every item the rest of the key
// continues in (treaties[].rates.table). In a varies-by code table, entries and
// file-valued defaults are paths, including the declared .file form.
// Absolute paths, and the words an entry "key:word1,word2" names (in any
// case), are left as they are.
func RewritePaths(doc *Node, pathKeys []string, fromDir, toDir string) {
	rewritePaths(doc, pathKeys, fromDir, toDir, true)
}

func rewritePaths(doc *Node, pathKeys []string, fromDir, toDir string, includeCodes bool) {
	eachPath(doc, pathKeys, func(_ string, n *Node, code bool) {
		path := n.Str
		if code {
			if !includeCodes {
				return
			}
			path = strings.TrimSpace(path)
		}
		n.Str = rebasePath(path, fromDir, toDir)
	})
}

// rebasePath makes path, relative to fromDir, relative to toDir. When one
// directory is absolute and the other relative, both are made absolute
// first; a path on another volume becomes absolute.
func rebasePath(path, fromDir, toDir string) string {
	if filepath.IsAbs(path) {
		return path
	}
	if filepath.IsAbs(fromDir) != filepath.IsAbs(toDir) {
		af, err1 := filepath.Abs(fromDir)
		at, err2 := filepath.Abs(toDir)
		if err1 != nil || err2 != nil {
			return path
		}
		fromDir, toDir = af, at
	}
	source := joinSaved(fromDir, path)
	if rel, err := filepath.Rel(toDir, source); err == nil {
		return filepath.ToSlash(rel)
	}
	if filepath.IsAbs(source) {
		return filepath.ToSlash(source) // on another volume
	}
	return path
}

// resolveCodePaths makes each inherited code table path relative to the
// file that supplied it. Wait until after the merge so a default can be
// distinguished from a code using the complete code map.
func resolveCodePaths(doc *Node, pathKeys []string, child string) {
	toDir, err := filepath.Abs(filepath.Dir(child))
	if err != nil {
		return
	}
	eachPath(doc, pathKeys, func(_ string, n *Node, code bool) {
		if !code || n.File == "" {
			return
		}
		path := strings.TrimSpace(n.Str)
		fromDir, err := filepath.Abs(filepath.Dir(n.File))
		if err != nil || path == "" || filepath.IsAbs(path) || fromDir == toDir {
			return
		}
		source := joinSaved(fromDir, path)
		if rel, err := filepath.Rel(toDir, source); err == nil {
			n.Str = filepath.ToSlash(rel)
		} else {
			n.Str = filepath.ToSlash(source) // on another volume
		}
	})
}

// FromTableAnywhere is the path key of every {from_table: file} of a
// document, wherever it stands: a loader whose values can be read from a
// table lists it in its path keys, so a base's tables stay next to the base
// and Loaded.Paths holds each table the loader opens.
const FromTableAnywhere = "**." + FromTableKey

// PathValue is a file a document names at one of its path keys: the key
// (as pathKeys gives it, without its words) and the path, resolved against
// the document's file (Rel).
type PathValue struct {
	Key, Path string
}

// PathsAt are the files doc, read from the file at path, names at pathKeys
// (as RewritePaths finds them; absolute paths too), in key order, each once.
func PathsAt(doc *Node, pathKeys []string, path string) []PathValue {
	var out []PathValue
	seen := map[string]bool{}
	eachPath(doc, pathKeys, func(key string, n *Node, _ bool) {
		p := Rel(path, strings.TrimSpace(n.Str))
		if !seen[p] {
			seen[p] = true
			out = append(out, PathValue{Key: key, Path: p})
		}
	})
	return out
}

// Files are the paths of values (those at one of keys, when any is given),
// sorted, each once.
func Files(values []PathValue, keys ...string) []string {
	var out []string
	for _, v := range values {
		if len(keys) == 0 || slices.Contains(keys, v.Key) {
			out = append(out, v.Path)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// eachPath calls f with every path at one of pathKeys in doc (see
// RewritePaths): a text value that is not blank, not one of its key's
// words and not a number (isNumberText).
func eachPath(doc *Node, pathKeys []string, f func(key string, n *Node, code bool)) {
	for _, pk := range pathKeys {
		key, words, _ := strings.Cut(pk, ":")
		if key == FromTableAnywhere {
			// from_table is a file name inside any varying assumption, including
			// rules and named blocks. Preserve its origin across extends/layers.
			var visit func(*Node)
			visit = func(n *Node) {
				if n == nil {
					return
				}
				if n.Kind == MapNode {
					for i, name := range n.Keys {
						v := n.Values[i]
						if name == "from_table" && v.Kind == ScalarNode && v.IsStr && strings.TrimSpace(v.Str) != "" { // a file whatever its text ("2026")
							f(key, v, false)
						} else {
							visit(v)
						}
					}
				} else if n.Kind == SeqNode {
					for _, v := range n.Items {
						visit(v)
					}
				}
			}
			visit(doc)
			continue
		}
		var keep []string
		if words != "" {
			keep = strings.Split(words, ",")
		}
		pathAt(doc, strings.Split(key, "."), keep, false, func(n *Node, code bool) { f(key, n, code) })
	}
}

func pathAt(n *Node, parts, keep []string, code bool, f func(*Node, bool)) {
	if n == nil {
		return
	}
	switch {
	case n.Kind == SeqNode:
		// A varies-by rule list: each rule's value.
		for _, item := range n.Items {
			if v := item.Get("value"); v != nil {
				pathAt(v, parts, keep, code, f)
			}
		}
	case len(parts) > 0 && n.Kind == MapNode && parts[0] == "*":
		for _, v := range n.Values {
			pathAt(v, parts[1:], keep, code, f)
		}
	case len(parts) > 0 && n.Kind == MapNode && strings.HasSuffix(parts[0], "[]"):
		list := n.Get(strings.TrimSuffix(parts[0], "[]"))
		if by, _ := namedChanges(list); by != nil {
			list = by // items given by name (nameditems.go)
		}
		if list != nil && list.Kind == SeqNode {
			for _, item := range list.Items {
				pathAt(item, parts[1:], keep, code, f)
			}
		}
	case n.Kind == MapNode && !code && (len(parts) == 0 || len(parts) == 1 && parts[0] == "file"):
		codes := n.Get("codes")
		if codes == nil || codes.Kind != MapNode {
			if len(parts) == 1 {
				explicitFile(n.Get(parts[0]), keep, false, f)
			}
			return
		}
		for _, value := range codes.Values {
			pathAt(value, parts, keep, true, f)
		}
		fallback := n.Get("default")
		if fallback == nil || namesCode(fallback, codes) {
			return
		}
		pathAt(fallback, parts, keep, true, f)
	case len(parts) == 1 && parts[0] == "file" && n.Kind == MapNode:
		explicitFile(n.Get("file"), keep, code, f)
	case len(parts) > 0 && n.Kind == MapNode:
		pathAt(n.Get(parts[0]), parts[1:], keep, code, f)
	case len(parts) == 0 && n.Kind == ScalarNode && n.IsStr:
		p := n.Str
		if code {
			p = strings.TrimSpace(p)
		}
		if p == "" || containsKey(keep, strings.ToLower(strings.TrimSpace(p))) || isNumberText(p) {
			return
		}
		f(n, code)
	}
}

// explicitFile visits the value of a mapping's file key: a file whatever
// its text, so a file named by a number ({file: "2026"}) is not taken for a
// flat rate (isNumberText applies to a bare value only).
func explicitFile(n *Node, keep []string, code bool, f func(*Node, bool)) {
	if n == nil || n.Kind != ScalarNode || !n.IsStr {
		return
	}
	p := n.Str
	if code {
		p = strings.TrimSpace(p)
	}
	if strings.TrimSpace(p) == "" || containsKey(keep, strings.ToLower(strings.TrimSpace(p))) {
		return
	}
	f(n, code)
}

// A default can name a code, even one that looks like a path.
func namesCode(value, codes *Node) bool {
	if value.Kind != ScalarNode {
		return false
	}
	name := value.Raw
	if value.IsStr {
		name = value.Str
	}
	name = strings.TrimSpace(name)
	return slices.ContainsFunc(codes.Keys, func(k string) bool { return strings.TrimSpace(k) == name })
}

// isNumberText reports whether a text value at a path key reads as a
// finite number (ParseFinite): a flat rate in place of a table (the
// liability loaders' assumptions.FlatRate), never a file. A number written
// unquoted is not text and is passed by already; quoted ("6.00") it is
// passed by the same way, so it is neither rewritten through extends nor
// listed as a file the document names (PathsAt, Basis.InputFiles).
func isNumberText(s string) bool {
	_, err := ParseFinite(strings.TrimSpace(s))
	return err == nil
}

// Canonical writes the tree as block YAML, one node per line, and returns
// with it the source (file, line) of each output line (index 0 is line 1).
func (n *Node) Canonical() ([]byte, []Pos) {
	var b bytes.Buffer
	var pos []Pos
	line := func(text string, p Pos) {
		b.WriteString(text)
		b.WriteByte('\n')
		pos = append(pos, p)
	}
	var write func(n *Node, ind string)
	write = func(n *Node, ind string) {
		switch n.Kind {
		case MapNode:
			for i, k := range n.Keys {
				v := n.Values[i]
				p := n.KeyPos[i]
				if v.Kind == MapNode && len(v.Keys) > 0 || v.Kind == SeqNode && len(v.Items) > 0 {
					line(ind+keyText(k)+":", p)
					write(v, ind+"  ")
				} else {
					line(ind+keyText(k)+": "+inline(v), p)
				}
			}
		case SeqNode:
			for _, item := range n.Items {
				p := Pos{File: item.File, Line: item.Line}
				if item.Kind == MapNode && len(item.Keys) > 0 || item.Kind == SeqNode && len(item.Items) > 0 {
					line(ind+"-", p)
					write(item, ind+"  ")
				} else {
					line(ind+"- "+inline(item), p)
				}
			}
		}
	}
	if n.Kind == MapNode && len(n.Keys) == 0 {
		line("{}", Pos{File: n.File, Line: n.Line})
	} else {
		write(n, "")
	}
	return b.Bytes(), pos
}

// Pos is where a node came from.
type Pos struct {
	File string
	Line int
}

// Keep the canonical block and flow writers' existing key formatting where
// safe. Canonical bytes also identify the effective basis of an inherited
// model, so an already safe key (such as on) should not gain quotes.
var canonicalPlainKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

func keyText(k string) string {
	if canonicalPlainKey.MatchString(k) && plainWordReadsAsText(k) {
		return k
	}
	return QuoteTextScalar(k)
}

func inline(n *Node) string {
	switch n.Kind {
	case MapNode:
		return "{}"
	case SeqNode:
		return "[]"
	case NullNode:
		return "null"
	}
	if n.IsStr {
		return QuoteTextScalar(n.Str)
	}
	return n.Raw
}

var errPos = regexp.MustCompile(`^\[(\d+):(\d+)\] ?`)

// Decode decodes the tree strictly into v, as Decode does a file. An error
// names the file and line the offending node came from. Every key in error
// is reported, not only the first: after each error the key at its line is
// left out and the tree decoded again, up to MaxDecodeErrors. The error is
// then a *DecodeErrors; when the tree less those keys decoded (Complete),
// v holds that decode, which a loader may read on to report its later
// checks with the decode's.
func (n *Node) Decode(v any) error {
	tree := n
	de := &DecodeErrors{}
	seen := map[string]bool{}
	for len(de.Errs) < MaxDecodeErrors {
		text, pos := tree.Canonical()
		if len(de.Errs) > 0 {
			reset(v) // no part of a failed decode stays
		}
		err := Decode(text, v)
		if err == nil {
			de.Complete = true
			break
		}
		line, e := decodeError(err, text, pos)
		if seen[e.Error()] {
			break
		}
		seen[e.Error()] = true
		de.Errs = append(de.Errs, e)
		if tree == n {
			tree = n.clone()
		}
		key := ""
		if line >= 1 {
			key = tree.dropLine(line)
		}
		if key == "" {
			break
		}
		de.Keys = append(de.Keys, key)
		// An unknown key by its whole path, not its last part.
		if i := strings.Index(err.Error(), "unknown field"); i >= 0 && line <= len(pos) {
			first, _, _ := strings.Cut(err.Error()[i:], "\n")
			de.Errs[len(de.Errs)-1] = fmt.Errorf("%s:%d: %s: %s", pos[line-1].File, pos[line-1].Line, key, first)
		}
	}
	if len(de.Errs) == 0 {
		return nil
	}
	return de
}

// DecodeErrors are a decode's errors (Node.Decode): one per key in error,
// the dotted Keys left out for them, and whether the rest then decoded.
type DecodeErrors struct {
	Errs     []error
	Keys     []string
	Complete bool
}

func (e *DecodeErrors) Error() string   { return errors.Join(e.Errs...).Error() }
func (e *DecodeErrors) Unwrap() []error { return e.Errs }

// Dropped reports whether a dotted key is, or is under, one the decode
// left out.
func (e *DecodeErrors) Dropped(key string) bool {
	for _, k := range e.Keys {
		if key == k || strings.HasPrefix(key, k+".") {
			return true
		}
	}
	return false
}

// reset sets what v points to back to its zero value.
func reset(v any) {
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Pointer && !rv.IsNil() {
		rv.Elem().Set(reflect.Zero(rv.Elem().Type()))
	}
}

// decodeError is the canonical text's line a decode error is on (0 when
// unknown) and the error, pointed at the source.
func decodeError(err error, text []byte, pos []Pos) (int, error) {
	if kt := (*KeyTypeError)(nil); errors.As(err, &kt) && kt.Line >= 1 && kt.Line <= len(pos) {
		return kt.Line, kt.at(pos[kt.Line-1].File, pos[kt.Line-1].Line)
	}
	msg := err.Error()
	// Keep the message's first line, without the decoder's quote of the
	// merged text (it is not what the user wrote), and point at the source.
	first, _, _ := strings.Cut(msg, "\n")
	if m := errPos.FindStringSubmatch(first); m != nil {
		l, _ := strconv.Atoi(m[1])
		rest := strings.TrimSpace(first[len(m[0]):])
		if l >= 1 && l <= len(pos) {
			// Name the key the line sets: the user's file may write it
			// elsewhere (a moved key) or in another form.
			lines := strings.Split(string(text), "\n")
			if key, _, ok := strings.Cut(strings.TrimSpace(lines[l-1]), ":"); ok && key != "" && !strings.HasPrefix(key, "-") {
				return l, fmt.Errorf("%s:%d: %s: %s", pos[l-1].File, pos[l-1].Line, strings.Trim(key, `"`), rest)
			}
			return l, fmt.Errorf("%s:%d: %s", pos[l-1].File, pos[l-1].Line, rest)
		}
		return 0, errors.New(rest)
	}
	return 0, errors.New(first)
}

// Clone is a deep copy of the tree: a caller that changes the copy leaves
// the parsed file as it was.
func (n *Node) Clone() *Node { return n.clone() }

// clone is a deep copy of the tree.
func (n *Node) clone() *Node {
	c := *n
	c.Keys = slices.Clone(n.Keys)
	c.KeyPos = slices.Clone(n.KeyPos)
	c.Values = make([]*Node, len(n.Values))
	for i, v := range n.Values {
		c.Values[i] = v.clone()
	}
	c.Items = make([]*Node, len(n.Items))
	for i, it := range n.Items {
		c.Items[i] = it.clone()
	}
	return &c
}

// dropLine removes from the tree the map entry that writes line l of its
// Canonical text, or, for a list item's line or a key of a varies-by rule,
// the entry holding the list. It returns the removed entry's dotted key
// (list indexes left out), or "" when it removed none.
func (n *Node) dropLine(l int) string {
	if n.Kind == MapNode && len(n.Keys) == 0 {
		return "" // the one line is "{}"
	}
	line := 0
	join := func(prefix, k string) string {
		if prefix == "" {
			return k
		}
		return prefix + "." + k
	}
	var walk func(n *Node, prefix string, owner *Node, ownerKey, ownerPrefix string) string
	walk = func(n *Node, prefix string, owner *Node, ownerKey, ownerPrefix string) string {
		switch n.Kind {
		case MapNode:
			for i, k := range n.Keys {
				line++
				if line == l {
					if owner != nil && n.Get("value") != nil {
						owner.Delete(ownerKey) // a rule: the whole assumption, not one of its keys
						return join(ownerPrefix, ownerKey)
					}
					n.Delete(k)
					return join(prefix, k)
				}
				v := n.Values[i]
				if v.Kind == MapNode && len(v.Keys) > 0 {
					if got := walk(v, join(prefix, k), nil, "", ""); got != "" {
						return got
					}
				} else if v.Kind == SeqNode && len(v.Items) > 0 {
					if got := walk(v, join(prefix, k), n, k, prefix); got != "" {
						return got
					}
				}
			}
		case SeqNode:
			for _, item := range n.Items {
				line++
				if line == l {
					if owner == nil {
						return ""
					}
					owner.Delete(ownerKey)
					return join(ownerPrefix, ownerKey)
				}
				if item.Kind == MapNode && len(item.Keys) > 0 || item.Kind == SeqNode && len(item.Items) > 0 {
					if got := walk(item, prefix, owner, ownerKey, ownerPrefix); got != "" {
						return got
					}
				}
			}
		}
		return ""
	}
	return walk(n, "", nil, "", "")
}

// LoadExtends reads the file at path strictly into v, merging the chain of
// bases it extends (LoadMerged); the File's SHA256 is then the merged hash.
// A file that extends nothing is read exactly as Load reads it.
func LoadExtends(path string, pathKeys []string, v any) (File, []string, error) {
	raw, err := ReadYAML(path)
	if err != nil {
		return File{}, nil, err
	}
	if !HasExtends(raw) {
		f, err := Load(path, v)
		return f, []string{path}, err
	}
	doc, sources, sha, err := LoadMerged(path, pathKeys)
	if err != nil {
		return File{}, nil, err
	}
	if err := doc.Decode(v); err != nil {
		return File{}, nil, err
	}
	text, _ := doc.Canonical()
	return File{Path: path, Raw: text, SHA256: sha}, sources, nil
}

// HasExtends reports whether a file's top level has the extends key.
//
// A file whose text never spells the key has none: without a backslash
// (a double-quoted escape), a ! (a tag, such as !!binary) or a NUL (text
// not UTF-8), no key decodes to "extends" unless the word is in the text,
// so such a file is answered without the decode.
func HasExtends(raw []byte) bool {
	raw = WithoutMark(raw)
	if !bytes.Contains(raw, []byte(ExtendsKey)) && bytes.IndexAny(raw, "\\!\x00") < 0 {
		return false
	}
	var probe map[string]any
	if yaml.Unmarshal(raw, &probe) != nil {
		return false // the decode reports it
	}
	_, ok := probe[ExtendsKey]
	return ok
}
