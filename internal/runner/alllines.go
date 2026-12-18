package runner

// A sensitivity's all-lines file (all_lines:, sensitivities.go): one file of
// liability assumption keys merged over every line the run projects, new
// business lines included, as a child that extends the line's assumptions
// would be (yamlx.Merge: maps key by key, anything else replaced). So
// lapse.scalar: 1.10 sets each line's scalar to 1.10, whatever it was, and
// lapse.scalar: {times: 1.10} scales each line's own by 1.10 (an operator,
// yamlx operators.go; {plus: x} adds to it).
//
//	sensitivities:
//	  - name: lapse_up_10
//	    all_lines: sens/all_lapse_up_10.yaml
//
// For a line, the order is its assumptions (their extends chain), then the
// all-lines file, then the line's own override in the same sensitivity
// (lines:), whose own keys win; the override's base is then what the
// all-lines file merges over. A key the line's product does not take
// (projection.TakesKey) is left out for that line, and said in the run log
// and the line's load_report.csv; a key no line of the run takes is an
// error, as is a key that is not a liability assumption key. The file names
// no base (extends) and no basis_name: a line's basis name becomes
// <its own>+<sensitivity>. Its relative paths are relative to itself.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// lineOverlay is what a sensitivity merges over a line's assumptions: the
// layers in order, the sensitivity's name (the basis name's suffix), and the
// all-lines keys the line's product does not take. allLines is the
// all-lines file when the first layer is it (nil otherwise).
type lineOverlay struct {
	layers      []yamlx.Layer
	sensitivity string
	notApplied  []string
	allLines    *allLinesFile
}

// lcfOverlayFormat is the overlay listing's first line (Hash).
const lcfOverlayFormat = "overlay 1"

// Hash is the overlay as the LCF key holds it (lcfKey.Overlay): "none"
// when it changes nothing, else the SHA-256 (lowercase hex) of its
// canonical listing, one item a line in the form lcfKey.String writes: for
// the all-lines layer, each key it applies to the line (the file's keys
// down to their values, the keys the line's product does not take left
// out, sorted) with its value as the canonical YAML writer writes it; for
// any other layer (a line's own override's keys), the file's SHA-256.
// So an all-lines file the line's product takes no key of leaves the
// line's key as the base run's, and two sensitivities laying the same keys
// and values over a line share its result. The layers' files are kept out
// of the key's basis hash (lcfKey).
func (ov lineOverlay) Hash() (string, error) {
	var items []string
	for i, l := range ov.layers {
		if i == 0 && ov.allLines != nil {
			var applied []string
			for _, k := range ov.allLines.leaves {
				if slices.ContainsFunc(ov.notApplied, func(n string) bool { return k == n || strings.HasPrefix(k, n+".") }) {
					continue
				}
				applied = append(applied, fmt.Sprintf("all_lines %q %q", k, canonicalValue(ov.allLines.doc.At(k))))
			}
			slices.Sort(applied)
			items = append(items, applied...)
			continue
		}
		sha, err := fileSHA256(l.Path)
		if err != nil {
			return "", err
		}
		items = append(items, "layer "+sha)
	}
	if len(items) == 0 {
		return "none", nil
	}
	sum := sha256.Sum256([]byte(lcfOverlayFormat + "\n" + strings.Join(items, "\n") + "\n"))
	return hex.EncodeToString(sum[:]), nil
}

// canonicalValue is a value as the canonical YAML writer writes it
// (yamlx.Node.Canonical), under a placeholder key.
func canonicalValue(v *yamlx.Node) string {
	if v == nil {
		return ""
	}
	text, _ := (&yamlx.Node{Kind: yamlx.MapNode, Keys: []string{"v"}, Values: []*yamlx.Node{v}, KeyPos: []yamlx.Pos{{}}}).Canonical()
	return string(text)
}

// basisOptions are the loader's options for a line: the run's, with the
// layers a sensitivity merges over the line's assumptions, and the blocks
// its product always has (a block the file leaves out loads blank).
func (sh shared) basisOptions(line projection.Line) assumptions.LoadOptions {
	o := sh.loadOptions()
	o.Blocks = projection.ProductBlocks(line.Product)
	if ov, ok := sh.overlays[line.Name]; ok {
		o.Layers = ov.layers
	}
	return o
}

// allLinesFile is an all-lines file as read and checked against the run's
// lines.
type allLinesFile struct {
	path   string
	doc    *yamlx.Node
	leaves []string // its dotted keys down to the values, in order
}

// liabilityOptions read a liability assumptions file's chain or layer.
var liabilityOptions = assumptions.Options(nil)

// MergedLiability is a liability assumptions file's chain merged, its
// relative paths rewritten relative to the folder dir: what a file written
// in dir that extends it reads (the engine's expense stress files,
// reporting/compile).
func MergedLiability(path, dir string) (*yamlx.Node, error) {
	from, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	to, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	doc, _, _, err := yamlx.LoadMergedWith(path, liabilityOptions)
	if err != nil {
		return nil, err
	}
	yamlx.RewritePaths(doc, liabilityOptions.PathKeys, from, to)
	return doc, nil
}

// readAllLines reads an all-lines file and checks it: no extends or
// basis_name, only liability assumption keys, and each taken by some product
// of products (the run's lines'; not checked when products is nil).
func readAllLines(file string, products []string) (*allLinesFile, error) {
	doc, _, err := yamlx.ReadLayer(file, liabilityOptions)
	if err != nil {
		return nil, err
	}
	for _, k := range []string{yamlx.ExtendsKey, "basis_name"} {
		if v := doc.Get(k); v != nil {
			return nil, fmt.Errorf("%s:%d: %s is not allowed in an all-lines file: it changes every line's basis, so it names no base and no basis (each line's basis name gains +<sensitivity>)", file, v.Line, k)
		}
	}
	if err := assumptions.CheckKeys(doc); err != nil {
		return nil, err
	}
	a := &allLinesFile{path: file, doc: doc, leaves: leafKeys(doc, "")}
	var errs []error
	for _, k := range a.leaves {
		if products == nil {
			break
		}
		if !slices.ContainsFunc(products, func(p string) bool { return projection.TakesKey(p, k) }) {
			errs = append(errs, fmt.Errorf("%s: no line in this run takes %s (products %s)", file, k, strings.Join(products, ", ")))
		}
	}
	return a, errors.Join(errs...)
}

// leafKeys are a map's dotted keys down to the values that are not maps (a
// varies-by rule list is a value).
func leafKeys(n *yamlx.Node, prefix string) []string {
	var out []string
	for i, k := range n.Keys {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}
		if v := n.Values[i]; v.Kind == yamlx.MapNode && len(v.Keys) > 0 && !yamlx.IsOperator(v) {
			out = append(out, leafKeys(v, key)...)
		} else {
			out = append(out, key)
		}
	}
	return out
}

// notApplied are the keys of the file a product does not take: the highest
// key left out, in order (lapse for a product with no lapses, not
// lapse.scalar).
func (a *allLinesFile) notApplied(product string) []string {
	var out []string
	var walk func(n *yamlx.Node, prefix string)
	walk = func(n *yamlx.Node, prefix string) {
		for i, k := range n.Keys {
			key := k
			if prefix != "" {
				key = prefix + "." + k
			}
			switch v := n.Values[i]; {
			case !projection.TakesKey(product, key):
				out = append(out, key)
			case v.Kind == yamlx.MapNode && !yamlx.IsOperator(v):
				walk(v, key)
			}
		}
	}
	walk(a.doc, "")
	return out
}

// layer is the file as a layer of a line of the product: without the keys
// the product does not take (and a map left empty by that).
func (a *allLinesFile) layer(product string) yamlx.Layer {
	drop := a.notApplied(product)
	return yamlx.Layer{Path: a.path, Edit: func(doc *yamlx.Node) error {
		for _, k := range drop {
			deleteKey(doc, k)
		}
		return nil
	}}
}

// deleteKey removes a dotted key from a tree, and the maps above it that it
// leaves empty.
func deleteKey(doc *yamlx.Node, key string) {
	parent, leaf := doc, key
	if i := strings.LastIndexByte(key, '.'); i >= 0 {
		parent, leaf = doc.At(key[:i]), key[i+1:]
	}
	if parent == nil {
		return
	}
	parent.Delete(leaf)
	if len(parent.Keys) == 0 && parent != doc {
		deleteKey(doc, key[:strings.LastIndexByte(key, '.')])
	}
}

// ReplacedValue is a value of a line's assumptions an all-lines file
// replaces that was not neutral: a scale (a key ending scalar) other than 1,
// an additive other than 0, or one varying by policy; or one it scales or
// adds to (an operator, Op).
type ReplacedValue struct {
	Key  string `json:"key"`
	Was  string `json:"was"`  // as written in the line's assumptions ("varying by policy" for a rule list)
	Sets string `json:"sets"` // as written in the all-lines file
	// Op is the operator ("× 1.1", "+ 0.005") when the file scales or adds
	// to the line's value, and Result what that makes it ("0.715"; "each
	// rule × 1.1" for a value varying by policy).
	Op     string `json:"op,omitempty"`
	Result string `json:"result,omitempty"`
}

// replaced are the non-neutral values of the line's assumptions (base, its
// chain) the file replaces for a line of the product. A key the line's own
// override (override, "" for none) sets is the override's, not replaced.
func (a *allLinesFile) replaced(base, override, product string) ([]ReplacedValue, error) {
	doc, _, _, err := yamlx.LoadMergedWith(base, liabilityOptions)
	if err != nil {
		return nil, err
	}
	var own *yamlx.Node
	if override != "" {
		if own, _, err = yamlx.ReadLayer(override, liabilityOptions); err != nil {
			return nil, err
		}
	}
	var out []ReplacedValue
	for _, k := range a.leaves {
		if n := a.doc.At(k); yamlx.IsOperator(n) {
			if !projection.TakesKey(product, k) || own.At(k) != nil {
				continue
			}
			if r, ok := scaled(k, n, doc.At(k)); ok {
				out = append(out, r)
			}
			continue
		}
		last := path.Ext("." + k)[1:] // the key's last part
		neutral := 0.0
		switch {
		case strings.Contains(last, "scalar"):
			neutral = 1
		case strings.Contains(last, "additive"):
		default:
			continue
		}
		if !projection.TakesKey(product, k) || own.At(k) != nil {
			continue
		}
		was := doc.At(k)
		if was == nil {
			continue
		}
		r := ReplacedValue{Key: k, Sets: nodeText(a.doc.At(k))}
		switch was.Kind {
		case yamlx.SeqNode:
			r.Was = "varying by policy"
		case yamlx.ScalarNode:
			if x, err := yamlx.ParseFinite(nodeText(was)); err == nil && x == neutral {
				continue
			}
			r.Was = nodeText(was)
		default:
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

// defaultWas is a ReplacedValue's Was for a key the line's assumptions do
// not set.
const defaultWas = "its default"

// scaled is what an operator (op, at key k) does to a line's value (was,
// nil when the line's assumptions do not set it: the key's default then).
func scaled(k string, op, was *yamlx.Node) (ReplacedValue, bool) {
	o, err := yamlx.ParseOp(op, k)
	if err != nil {
		return ReplacedValue{}, false
	}
	r := ReplacedValue{Key: k, Sets: o.String(), Op: o.Symbol() + " " + o.Text}
	switch {
	case was == nil:
		r.Was, r.Result = defaultWas, defaultWas+" "+r.Op
	case was.Kind == yamlx.ScalarNode && !was.IsStr:
		x, err := yamlx.ParseFinite(was.Raw)
		if err != nil {
			return ReplacedValue{}, false
		}
		r.Was, r.Result = was.Raw, yamlx.FormatNumber(o.Apply(x))
	case was.Kind == yamlx.SeqNode && len(was.Items) > 0 && was.Items[0].Kind == yamlx.MapNode:
		r.Was, r.Result = "varying by policy", "each rule "+r.Op
	case was.Kind == yamlx.SeqNode:
		r.Was, r.Result = "a list by policy year", "each value "+r.Op
	case was.Get("from_inforce") != nil:
		r.Was, r.Result = "read from the in-force file", "each record's value "+r.Op
	default:
		r.Was, r.Result = nodeText(was), r.Op
	}
	return r, true
}

// nodeText is a value as written: a scalar's text, or a rule list's
// "varying by policy".
func nodeText(n *yamlx.Node) string {
	switch {
	case n == nil:
		return ""
	case n.Kind == yamlx.SeqNode:
		return "varying by policy"
	case n.IsStr:
		return n.Str
	}
	return n.Raw
}

// CheckAllLinesFile checks an all-lines file on its own, as the run reads it
// before the run's lines are known: no extends or basis_name, and only
// liability assumption keys.
func CheckAllLinesFile(file string) error {
	_, err := readAllLines(file, nil)
	return err
}

// AllLinesEffect is what an all-lines file does on one line: the keys it
// leaves out (the line's product does not take them) and the non-neutral
// values of the line's own it replaces.
type AllLinesEffect struct {
	Line       string          `json:"line"`
	Product    string          `json:"product"`
	NotApplied []string        `json:"not_applied"`
	Replaced   []ReplacedValue `json:"replaced"`
}

// AllLinesEffects reads an all-lines file and says what it does on each of
// lines (each on its Assumptions): for the GUI's card, as the run log says
// it. overrides are the lines' own override files in the same sensitivity
// (nil for none), whose keys win over the file's.
func AllLinesEffects(file string, lines []projection.Line, overrides map[string]string) ([]AllLinesEffect, error) {
	var products []string
	for _, l := range lines {
		if !slices.Contains(products, l.Product) {
			products = append(products, l.Product)
		}
	}
	a, err := readAllLines(file, products)
	if err != nil {
		return nil, err
	}
	out := []AllLinesEffect{}
	for _, l := range lines {
		base, override := l.Assumptions, overrides[l.Name]
		if override != "" {
			if base, err = overrideBase(override); err != nil {
				return nil, err
			}
		}
		e := AllLinesEffect{Line: l.Name, Product: l.Product, NotApplied: a.notApplied(l.Product)}
		if e.Replaced, err = a.replaced(base, override, l.Product); err != nil {
			return nil, lineErr(l.Name, err)
		}
		if e.NotApplied == nil {
			e.NotApplied = []string{}
		}
		if e.Replaced == nil {
			e.Replaced = []ReplacedValue{}
		}
		out = append(out, e)
	}
	return out, nil
}

// overrideBase is the file a line's override extends.
func overrideBase(override string) (string, error) {
	doc, _, err := yamlx.ParseFile(override)
	if err != nil {
		return "", err
	}
	ext, err := yamlx.Extends(doc)
	if err != nil {
		return "", err
	}
	if ext == "" {
		return "", fmt.Errorf("%s does not extend a base file", override)
	}
	return yamlx.Rel(override, ext), nil
}

// ownKeysLayer is an override file as a layer: its own keys, without the
// base it extends.
func ownKeysLayer(override string) yamlx.Layer {
	return yamlx.Layer{Path: override, Edit: func(doc *yamlx.Node) error {
		doc.Delete(yamlx.ExtendsKey)
		return nil
	}}
}

// notAppliedText is the run log's and the load report's line for a key a
// line's product does not take.
func notAppliedText(sens, line, key string) string {
	return fmt.Sprintf("%s: not applied to %s (it does not take %s)", sens, line, key)
}

// replacedText is the run log's line for a value replaced (or scaled, or
// added to).
func replacedText(sens, line string, r ReplacedValue) string {
	if r.Op != "" {
		return fmt.Sprintf("%s: %s's %s was %s in its assumptions; this sensitivity makes it %s", sens, line, r.Key, r.Was, r.Result)
	}
	return fmt.Sprintf("%s: %s's %s was %s in its assumptions; this sensitivity sets %s", sens, line, r.Key, r.Was, r.Sets)
}

// applyAllLines sets a sensitivity's all-lines file on every line of the
// run: each line's layers (the file, then its own override's keys), checked
// by loading the line's basis on them, and the notes the run log gives.
func (sr *sensitivityRun) applyAllLines(sh shared, lines []projection.Line) error {
	var products []string
	for _, l := range lines {
		if !slices.Contains(products, l.Product) {
			products = append(products, l.Product)
		}
	}
	a, err := readAllLines(sr.AllLines, products)
	if err != nil {
		return err
	}
	if sr.overlays == nil {
		sr.overlays = map[string]lineOverlay{}
	}
	shS := sh
	shS.overlays = sr.overlays
	var errs []error
	for _, line := range lines {
		over := line
		if p, ok := sr.project[line.Name]; ok {
			over = p // its sales plan
		}
		ov := lineOverlay{layers: []yamlx.Layer{a.layer(line.Product)}, sensitivity: sr.Name, notApplied: a.notApplied(line.Product), allLines: a}
		override := sr.Lines[line.Name]
		if override != "" { // below the line's own override: its keys win
			base, err := overrideBase(override)
			if err != nil {
				errs = append(errs, lineErr(line.Name, err))
				continue
			}
			over.Assumptions = base
			ov.layers = append(ov.layers, ownKeysLayer(override))
		} else if inh := sr.inherited[line.Name]; inh != "" { // a parent's override, over its linked line
			ov.layers = append(ov.layers, ownKeysLayer(inh))
			override = inh
		}
		sr.overlays[line.Name] = ov
		basis, err := loadBasis(over, shS)
		if err != nil {
			errs = append(errs, lineErr(line.Name, err))
			continue
		}
		sr.operators[line.Name] = basis.Operators
		rs, err := a.replaced(over.Assumptions, override, line.Product)
		if err != nil {
			errs = append(errs, lineErr(line.Name, err))
			continue
		}
		for _, k := range ov.notApplied {
			sr.notes = append(sr.notes, notAppliedText(sr.Name, line.Name, k))
		}
		for _, r := range rs {
			if r.Op != "" && r.Was == defaultWas {
				continue // the operators line says it
			}
			sr.notes = append(sr.notes, replacedText(sr.Name, line.Name, r))
		}
		sr.project[line.Name] = over
	}
	return errors.Join(errs...)
}
