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
// and the line's load_report.csv; so is an operator on a key the line's
// assumptions give nothing for (unreached): the line runs as it does
// without it, and the others are scaled; and so are some settings of a block
// they have none of (absent); a key no line of the run takes is an
// error, as is a key that is not a liability assumption key. The file names
// no base (extends) and no basis_name: a line's basis name becomes
// <its own>+<sensitivity>. Its relative paths are relative to itself.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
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
	unreached   []string // its operators that change nothing on the line
	byRules     []string // those of them inside a block the line gives by rules
	absent      []string // the blocks the line has none of, their keys unreached too
	allLines    *allLinesFile
}

// lcfOverlayFormat is the overlay listing's first line (Hash).
const lcfOverlayFormat = "overlay 1"

// Hash is the overlay as the LCF key holds it (lcfKey.Overlay): "none"
// when it changes nothing, else the SHA-256 (lowercase hex) of its
// canonical listing, one item a line in the form lcfKey.String writes: for
// the all-lines layer, each key it applies to the line (the file's keys
// down to their values, the keys the line's product does not take and the
// operators that change nothing on it left out, sorted) with its value as the canonical YAML writer writes it; for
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
				if slices.Contains(ov.unreached, k) || slices.ContainsFunc(ov.notApplied, func(n string) bool { return k == n || strings.HasPrefix(k, n+".") }) {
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
	if n, k := yamlx.RuleLink(doc); n != nil {
		return nil, fmt.Errorf("%s:%d: %s: %s is not allowed in an all-lines file: it replaces a rule list whole on every line", file, n.Line, k, yamlx.FromBaseKey)
	}
	if err := assumptions.CheckKeys(doc); err != nil {
		return nil, err
	}
	a := &allLinesFile{path: file, doc: doc, leaves: leafKeys(doc, "")}
	var errs []error
	if products != nil {
		for _, k := range a.untaken(products) {
			errs = append(errs, fmt.Errorf("%s: no line in this run takes %s (products %s)", file, k, strings.Join(products, ", ")))
		}
	}
	return a, errors.Join(errs...)
}

// untaken are the file's keys, down to their values, that none of products
// takes: the run stops on each (readAllLines).
func (a *allLinesFile) untaken(products []string) []string {
	var out []string
	for _, k := range a.leaves {
		if !slices.ContainsFunc(products, func(p string) bool { return projection.TakesKey(p, k) }) {
			out = append(out, k)
		}
	}
	return out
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

// overLines are the lines a file merges over, each on the Assumptions it
// merges over, and the lines' own overrides merged over it (own, by line).
type overLines struct {
	lines []projection.Line
	own   map[string]string
	docs  map[string]*yamlx.Node // the files read, by path
}

// base is a line's assumptions, its chain merged; nil when they do not load
// (their own error says so).
func (o *overLines) base(l projection.Line) *yamlx.Node {
	return o.read(l.Assumptions, func(p string) *yamlx.Node { doc, _, _, _ := yamlx.LoadMergedWith(p, liabilityOptions); return doc })
}

// ownKeys are the keys a line's own override sets; nil for none.
func (o *overLines) ownKeys(l projection.Line) *yamlx.Node {
	if o.own[l.Name] == "" {
		return nil
	}
	return o.read(o.own[l.Name], func(p string) *yamlx.Node { doc, _, _ := yamlx.ReadLayer(p, liabilityOptions); return doc })
}

func (o *overLines) read(path string, load func(string) *yamlx.Node) *yamlx.Node {
	doc, ok := o.docs[path]
	if !ok {
		if o.docs == nil {
			o.docs = map[string]*yamlx.Node{}
		}
		doc = load(path)
		o.docs[path] = doc
	}
	return doc
}

// operatorOver is what an operator on key k in the file does on a line, over
// its assumptions and beside what the file, without the keys the line's
// product does not take, and the line's own override give
// (assumptions.OperatorOver). ok is false for a line that does not load.
func (a *allLinesFile) operatorOver(k string, l projection.Line, on *overLines) (reaches, stops, ok bool) {
	base := on.base(l)
	if base == nil {
		return false, false, false
	}
	file := a.doc.Clone()
	for _, n := range a.notApplied(l.Product) {
		deleteKey(file, n)
	}
	reaches, stops = assumptions.OperatorOver(k, base, file, on.ownKeys(l))
	return reaches, stops, true
}

// byRules are the keys of unreached inside a block the line's assumptions
// give by rules (assumptions.GivenByRules): each rule may give a value, which
// the operator does not reach.
func (o *overLines) byRules(l projection.Line, unreached []string) []string {
	var out []string
	for _, k := range unreached {
		if assumptions.GivenByRules(k, o.base(l)) {
			out = append(out, k)
		}
	}
	return out
}

// OperatorSkip is a line a Scale or Add changes nothing on: it gives none, or
// gives the block the number is in by rules (ByRules).
type OperatorSkip struct {
	Line    string
	ByRules bool
}

// OperatorSkips are, for each of keys, the lines a Scale or Add on it in the
// all-lines file named file changes nothing on, as the run leaves them, for
// the words beside a field: a key may be one the file does not hold yet.
// overrides are the lines' own override files in the same sensitivity.
func OperatorSkips(file string, keys []string, lines []projection.Line, overrides map[string]string) (map[string][]OperatorSkip, error) {
	a := &allLinesFile{path: file, doc: &yamlx.Node{Kind: yamlx.MapNode}}
	if doc, _, err := yamlx.ReadLayer(file, liabilityOptions); err == nil {
		a.doc = doc
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	on, err := overLinesOf(lines, overrides)
	if err != nil {
		return nil, err
	}
	out := map[string][]OperatorSkip{}
	for _, k := range keys {
		for _, l := range on.lines {
			if !projection.TakesKey(l.Product, k) {
				continue
			}
			if reaches, _, ok := a.operatorOver(k, l, on); ok && !reaches {
				out[k] = append(out[k], OperatorSkip{Line: l.Name, ByRules: assumptions.GivenByRules(k, on.base(l))})
			}
		}
	}
	return out, nil
}

// overLinesOf are lines each on the file an all-lines file merges over: the
// base of its own override (overrides, by line), where it has one.
func overLinesOf(lines []projection.Line, overrides map[string]string) (*overLines, error) {
	on := &overLines{lines: slices.Clone(lines), own: overrides}
	for i, l := range on.lines {
		if override := overrides[l.Name]; override != "" {
			var err error
			if on.lines[i].Assumptions, err = overrideBase(override); err != nil {
				return nil, err
			}
		}
	}
	return on, nil
}

// unreached are the file's operators that change nothing on each of the
// lines (by name): the line gives no value there and the key's blank stands
// for no number, or it gives the block by rules (operatorOver). They are left out for the line, which runs as
// it does without them. An operator that changes no line, and that a line
// cannot load, is in none: the run stops on it (NothingToApplyTo).
func (a *allLinesFile) unreached(on *overLines) map[string][]string {
	out := map[string][]string{}
	for _, k := range a.leaves {
		if !yamlx.IsOperator(a.doc.At(k)) {
			continue
		}
		var left []string
		reached, stops := false, false
		for _, l := range on.lines {
			if !projection.TakesKey(l.Product, k) {
				continue
			}
			reaches, stop, ok := a.operatorOver(k, l, on)
			if !ok {
				continue
			}
			reached, stops = reached || reaches, stops || stop
			if !reaches {
				left = append(left, l.Name)
			}
		}
		if stops && !reached {
			continue
		}
		for _, name := range left {
			out[name] = append(out[name], k)
		}
	}
	for _, l := range on.lines {
		for _, block := range a.absent(l, on) {
			for _, k := range a.leaves {
				if (k == block || strings.HasPrefix(k, block+".")) && !slices.Contains(out[l.Name], k) {
					out[l.Name] = append(out[l.Name], k)
				}
			}
		}
	}
	return out
}

// absent are the blocks (a dynamic lapse) the file gives some settings of
// that the line's assumptions have none of, and that those settings do not
// make one (assumptions.StandsAlone): there is nothing to merge them into,
// and run alone the settings left out would read 0. The line runs without
// them.
func (a *allLinesFile) absent(l projection.Line, on *overLines) []string {
	base := on.base(l)
	if base == nil {
		return nil
	}
	var out []string
	var walk func(n *yamlx.Node, prefix string)
	walk = func(n *yamlx.Node, prefix string) {
		for i, k := range n.Keys {
			m, key := n.Values[i], prefix+k
			if m.Kind != yamlx.MapNode || yamlx.IsOperator(m) || !projection.TakesKey(l.Product, key) {
				continue
			}
			was := base.At(key)
			if none := was == nil || was.Kind == yamlx.NullNode; none && sourceOf(m) == nil && m.Get("file") == nil && !assumptions.StandsAlone(key, m, a.doc, base) {
				out = append(out, key)
				continue
			}
			walk(m, key+".")
		}
	}
	walk(a.doc, "")
	return out
}

// PartsAbsent are, for each block an all-lines file gives some settings of,
// the lines that have none and so are not changed, for the page's note.
func PartsAbsent(file string, lines []projection.Line, overrides map[string]string) (map[string][]string, error) {
	doc, _, err := yamlx.ReadLayer(file, liabilityOptions)
	if err != nil {
		return nil, err
	}
	on, err := overLinesOf(lines, overrides)
	if err != nil {
		return nil, err
	}
	a, out := &allLinesFile{path: file, doc: doc}, map[string][]string{}
	for _, l := range on.lines {
		for _, k := range a.absent(l, on) {
			out[k] = append(out[k], l.Name)
		}
	}
	return out, nil
}

// layer is the file as a layer of line l: without the keys its product does
// not take, or its operators that change nothing (unreached), and a map left
// empty by that; its parts of a block as the line's assumptions take them
// (on: the lines the file merges over; fitParts).
func (a *allLinesFile) layer(l projection.Line, on *overLines, unreached []string) yamlx.Layer {
	drop := append(a.notApplied(l.Product), unreached...)
	base, own := on.base(l), on.ownKeys(l) // read now: the lines load at once
	return yamlx.Layer{Path: a.path, Edit: func(doc *yamlx.Node) error {
		for _, k := range drop {
			deleteKey(doc, k)
		}
		return fitParts(doc, base, own)
	}, Over: takeParts}
}

// fitParts makes the parts of a block the file gives (doc: its keys the line
// takes) merge into the line's own block (base; own, its override's keys;
// takeParts). A line that gives the block by rules has none to merge into: a
// map of every setting replaces the rules, as nothing of the line's own is
// left in it, and one of some is an error naming them, unless the line's own
// override replaces the block anyway. A block with no setting given ({})
// changes nothing.
func fitParts(doc, base, own *yamlx.Node) error {
	if base == nil {
		return nil
	}
	base = base.Clone()
	takeParts(base, doc)
	wholeSources(doc, base)
	if err := sourcesClash(doc, base, own, ""); err != nil {
		return err
	}
	parts := map[string][]string{} // by block
	var blocks []string
	for _, k := range leafKeys(doc, "") {
		if n := doc.At(k); n.Kind == yamlx.MapNode && len(n.Keys) == 0 {
			if was := base.At(k); was != nil && was.Kind == yamlx.SeqNode && assumptions.SettingsOf(k) != nil {
				deleteKey(doc, k)
			}
			continue
		}
		block := assumptions.RulesAbove(k, base)
		if block == "" {
			continue
		}
		n := doc.At(block)
		if n == nil || sourceOf(n) != nil || n.Get("file") != nil {
			continue // a table or a column for the whole block: it replaces the rules
		}
		if assumptions.SettingsOf(block) != nil && len(assumptions.RulesLeft(block, n)) == 0 {
			continue
		}
		if assumptions.RulesAbove(k, own) == block {
			deleteKey(doc, k)
			continue
		}
		if parts[block] == nil {
			blocks = append(blocks, block)
		}
		part, _, _ := strings.Cut(k[len(block)+1:], ".")
		if word := partWords(block, part); !slices.Contains(parts[block], word) && (n.Get(part).Kind != yamlx.NullNode || len(parts[block]) == 0) {
			parts[block] = append(parts[block], word)
		}
	}
	var errs []error
	for _, b := range blocks {
		var or string
		if left := assumptions.RulesLeft(b, doc.At(b)); len(left) > 0 {
			for i, k := range left {
				left[i] = partWords(b, k)
			}
			or = fmt.Sprintf(", or give every setting here to replace the rules (not given: %s)", strings.Join(left, ", "))
		}
		errs = append(errs, fmt.Errorf("%s cannot be changed alone here: the product gives %s by rules. Change it on the product's own page of the sensitivity%s", strings.Join(parts[b], ", "), InputLabel(b), or))
	}
	return errors.Join(errs...)
}

// sourcesClash is an error for a rate the file gives another source of than
// the line's own (a rate over a tenor) with the line's not cleared: a map
// written by hand, or saved by a version that replaced the block whole. One
// the line's own override (own) sets as well is left to the loader.
func sourcesClash(doc, base, own *yamlx.Node, prefix string) error {
	var errs []error
	for i, k := range doc.Keys {
		m, key := doc.Values[i], prefix+k
		was := base.At(key)
		if m.Kind != yamlx.MapNode || yamlx.IsOperator(m) || was == nil {
			continue
		}
		if given, lines := assumptions.SourceClash(key, m, was); given != "" && (own == nil || own.At(key) == nil) {
			file := "the sensitivity"
			if m.File != "" {
				file = filepath.Base(m.File)
			}
			errs = append(errs, fmt.Errorf("%s: %s gives %s and the product's own is %s, and a rate comes from one of them. In the sensitivity, choose Base on %s, enter the change again and save", InputLabel(key), file, sourceWords[given], sourceWords[lines], InputLabel(blockOf(key))))
			continue
		}
		errs = append(errs, sourcesClash(m, base, own, key+"."))
	}
	return errors.Join(errs...)
}

// blockOf is the block a page chooses Base on for the rate at key: the one a
// rate is a row of (a crediting's renewal rate), else the rate itself.
func blockOf(key string) string {
	if i := strings.LastIndexByte(key, '.'); i > 0 && PartLabel(key[:i], key[i+1:]) != "" {
		return key[:i]
	}
	return key
}

// sourceWords are where a rate comes from, by its setting.
var sourceWords = map[string]string{"rate": "a fixed rate", "tenor": "a rate from the scenarios", "scale": "a table", "earned_rate": "the earned rate"}

// takeParts puts a line's own blocks (line, its assumptions) in the form the
// parts of them in doc merge into: one rule for every policy is its value,
// and a rate given alone (a number, or a source read whole) is the rate of a
// map, or gives way whole to another rate in doc.
func takeParts(line, doc *yamlx.Node) {
	var walk func(n *yamlx.Node, prefix string)
	walk = func(n *yamlx.Node, prefix string) {
		for i, k := range n.Keys {
			m, key := n.Values[i], prefix+k
			was := line.At(key)
			if m.Kind != yamlx.MapNode || yamlx.IsOperator(m) || was == nil {
				continue
			}
			settings := assumptions.SettingsOf(key)
			if slices.ContainsFunc(m.Keys, func(part string) bool { return slices.Contains(settings, part) }) {
				if v := oneValue(was); v != nil {
					*was = *v
				}
				if assumptions.SourceKeys(key) != nil && (sourceOf(was) != nil || was.Kind == yamlx.ScalarNode && !was.IsStr) {
					v := *was
					*was = yamlx.Node{Kind: yamlx.MapNode, File: v.File, Line: v.Line}
					if m.Get("rate") == nil && m.Get("tenor") == nil {
						was.Keys, was.Values, was.KeyPos = []string{"rate"}, []*yamlx.Node{&v}, []yamlx.Pos{{File: v.File, Line: v.Line}}
					}
				}
			}
			walk(m, key+".")
		}
	}
	walk(doc, "")
}

// oneValue is the value of a list of one rule for every policy (- {value:
// x}, or - {from_inforce: a, default: x}); nil for any other node.
func oneValue(n *yamlx.Node) *yamlx.Node {
	if n.Kind != yamlx.SeqNode || len(n.Items) != 1 || n.Items[0].Kind != yamlx.MapNode {
		return nil
	}
	r := n.Items[0]
	if v := r.Get("value"); v != nil && v.Kind != yamlx.NullNode && len(r.Keys) == 1 {
		return v
	}
	if r.Get("from_inforce") != nil && !slices.ContainsFunc(r.Keys, func(k string) bool { return k != "from_inforce" && k != "default" }) {
		return r
	}
	return nil
}

// partWords is a block's setting in a sentence that names the block: its
// row's label on the pages, else its name in words.
func partWords(block, part string) string {
	if row := PartLabel(block, part); row != "" {
		return row
	}
	words := InputLabel(block + "." + part)
	if in, ok := strings.CutPrefix(words, InputLabel(block)+" ("); ok {
		return strings.TrimSuffix(in, ")")
	}
	return words
}

// sourceOf is what a map reads its number from: a column of the in-force
// file or a table; nil for any other node.
func sourceOf(n *yamlx.Node) *yamlx.Node {
	if n == nil || n.Kind != yamlx.MapNode {
		return nil
	}
	for _, k := range []string{"from_inforce", "from_table"} {
		if x := n.Get(k); x != nil && x.Kind != yamlx.NullNode {
			return x
		}
	}
	return nil
}

// wholeSources makes another source in doc replace the line's: a table over
// a column, or another column, takes none of what was said of the old one.
func wholeSources(doc, base *yamlx.Node) {
	if doc == nil || base == nil || doc.Kind != yamlx.MapNode || base.Kind != yamlx.MapNode {
		return
	}
	if x, was := sourceOf(doc), sourceOf(base); x != nil && was != nil {
		if base.Get("from_inforce") == was != (doc.Get("from_inforce") == x) || x.Str != was.Str {
			clearOthers(doc, base)
		}
		return
	}
	for i, k := range doc.Keys {
		wholeSources(doc.Values[i], base.Get(k))
	}
}

// clearOthers gives m every key of was it does not have, as ~.
func clearOthers(m, was *yamlx.Node) {
	for _, k := range slices.Clone(was.Keys) {
		if m.Get(k) == nil {
			give(m, k, &yamlx.Node{Kind: yamlx.NullNode, File: was.File, Line: was.Line})
		}
	}
}

// give adds a key a map does not have.
func give(m *yamlx.Node, key string, v *yamlx.Node) {
	m.Keys, m.Values, m.KeyPos = append(m.Keys, key), append(m.Values, v.Clone()), append(m.KeyPos, yamlx.Pos{File: v.File, Line: v.Line})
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
	// Then is the line's own operator on the key ("× 1.5"), which its own
	// override applies to Result.
	Then string `json:"then,omitempty"`
}

// replaced are the non-neutral values of the line's assumptions (base, its
// chain) the file replaces for a line of the product. A key the line's own
// override (override, "" for none) sets is the override's, not replaced, nor
// is one the file's operator does not reach there (unreached); one both
// scale or add to is both (Then).
func (a *allLinesFile) replaced(base, override, product string, unreached []string) ([]ReplacedValue, error) {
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
	// An override's rule list that leaves rows to its base (from_base)
	// leaves them to this file too.
	settled := func(k string) bool { n := own.At(k); return n != nil && !yamlx.HasRuleLinks(n) }
	var out []ReplacedValue
	for _, k := range a.leaves {
		if n := a.doc.At(k); yamlx.IsOperator(n) {
			then := own.At(k)
			if !projection.TakesKey(product, k) || settled(k) && !yamlx.IsOperator(then) || slices.Contains(unreached, k) {
				continue
			}
			if r, ok := scaled(k, n, doc.At(k)); ok {
				if yamlx.IsOperator(then) {
					o, err := yamlx.ParseOp(then, k)
					if err != nil {
						return nil, err
					}
					r.Then = o.Symbol() + " " + o.Text
				}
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
		if !projection.TakesKey(product, k) || settled(k) {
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

// AllLinesStop is one reason a sensitivity's all-lines file stops the run:
// a line that no longer loads with the file over it, or (Untaken, Line "") a
// key no line of the run takes. FromKeys: the keys the caller asked about
// bring the line's (AllLinesStops); else it is there without them.
type AllLinesStop struct {
	Untaken  string
	Line     string
	Err      error
	FromKeys bool
}

// AllLinesStops are the reasons the all-lines file named file stops the run
// o: the file merged as applyAllLines merges it, for each sensitivity o runs
// (sensitivities_run) that names it, over each line o loads (its products,
// or its entities and blocks), each checked and set up as the run does it
// (lineEngine) on the run's settings and the sensitivity's own financials.
// at is where the file is read: file itself, or a copy beside it. keys are
// the file's keys to tell apart (FromKeys). No layout, in-force record,
// sales plan or holding is read: what depends on one the run alone says.
//
// What stops the run without the file is not the file's: a line that does
// not load alone is passed over, and so is a table that cannot be found or
// read, which the page shows and the run says. The error is why lines could
// not be checked: the model, the selection or a setting they are set up on
// does not load, so the run stops on that first. A sensitivities file that
// does not load gives neither: whether it names the file is not known.
func AllLinesStops(o Options, file, at string, keys []string) ([]AllLinesStop, error) {
	if o.Sensitivities == "" {
		return nil, nil
	}
	list, err := LoadSensitivities(o.Sensitivities)
	if err == nil {
		list, err = PickSensitivities(list, o.SensitivitiesRun)
	}
	if err != nil {
		return nil, nil
	}
	var over []Sensitivity // those naming the file, each set of overrides and financials once
	for _, x := range list {
		if x.AllLines != "" && filepath.Clean(x.AllLines) == filepath.Clean(file) &&
			!slices.ContainsFunc(over, func(y Sensitivity) bool { return maps.Equal(y.Lines, x.Lines) && y.Financials == x.Financials }) {
			over = append(over, x)
		}
	}
	if len(over) == 0 {
		return nil, nil
	}
	a, err := readAllLines(at, nil)
	if err != nil {
		return nil, nil
	}
	sh, scope, lines, err := selectedLines(o)
	if err != nil {
		return nil, err
	}
	var out []AllLinesStop
	if len(lines) > 0 {
		var products []string
		for _, l := range lines {
			products = append(products, l.Product)
		}
		for _, k := range a.untaken(products) {
			out = append(out, AllLinesStop{Untaken: k, Err: fmt.Errorf("no line in this run takes %s", k)})
		}
	}
	if err := sh.loadCheckSettings(o, scope, lines); err != nil {
		return out, err
	}
	var unchecked []error
	for _, s := range over {
		own := sh.finCfg // the financials the sensitivity's lines are set up on
		if s.Financials != "" {
			if own, err = sh.statements(s.Financials); err != nil {
				unchecked = append(unchecked, err)
				continue
			}
		}
		var bases []projection.Line
		over := map[string]string{}
		for _, l := range lines {
			if p := s.Lines[l.NewSalesOf]; l.NewSalesOf != "" && p != "" {
				over[l.Name] = p // a parent's override, over its linked line
			}
			if p := s.Lines[l.Name]; p != "" {
				over[l.Name] = p
				if l.Assumptions, err = overrideBase(p); err != nil {
					continue
				}
			}
			bases = append(bases, l)
		}
		on := &overLines{lines: bases, own: over}
		unreached := a.unreached(on)
		for _, l := range lines {
			for _, x := range a.stops(sh, own, l, on, s.Lines, keys, unreached[l.Name]) {
				if !slices.ContainsFunc(out, func(y AllLinesStop) bool { return y.Line == x.Line && y.Err.Error() == x.Err.Error() }) {
					out = append(out, x)
				}
			}
		}
	}
	return out, errors.Join(unchecked...)
}

// selectedLines are the lines the run o loads, as load picks them, with the
// projection's settings and its selection by structure (nil for none);
// nothing else of the run is read.
func selectedLines(o Options) (sh shared, scope *runScope, lines []projection.Line, err error) {
	if sh.settings, err = projection.LoadSettings(o.Projection); err != nil {
		return sh, nil, nil, err
	}
	sh.scenario = singleScenario(o, sh.settings)
	if sh.settings.Lines, _, err = oldFormLines(sh.settings.Lines); err != nil {
		return sh, nil, nil, err
	}
	if scope, err = resolveScope(o, &sh.settings); err != nil {
		return sh, nil, nil, err
	}
	if scope == nil {
		lines, err = selectLines(sh.settings.Lines, o.Lines)
	} else {
		scope.view.checkMappedBands(&sh.settings, scope.lines)
		lines, _ = sh.loadable(o, scope)
	}
	return sh, scope, lines, err
}

// loadCheckSettings loads what the run o checks and sets up the lines on
// beside their assumptions: loadLineSettings, its asset portfolios' names
// and its statements' settings.
// A run of no lines reads neither.
func (sh *shared) loadCheckSettings(o Options, scope *runScope, lines []projection.Line) (err error) {
	if len(lines) == 0 {
		return nil
	}
	if err := sh.loadLineSettings(o, scope, lines); err != nil {
		return err
	}
	if err := sh.selectPortfolios(o, scope); err != nil {
		return err
	}
	if o.Financials != "none" {
		sh.finCfg, err = sh.statements(o.Financials)
	}
	return err
}

// statements are the settings of the statements file at path, loaded and
// checked as the run does (loadFinancials) but for the asset holdings, which
// can be large and are not read: the Assets of a run with portfolios are
// empty, and with none the loader refuses, as it does the run's.
func (sh shared) statements(path string) (*financials.Config, error) {
	opts := sh.assetOptions()
	if sh.pool != nil {
		opts.Pool = nil
	}
	cfg, err := financials.LoadConfigWith(path, opts)
	if err != nil {
		return nil, err
	}
	if cfg.InvestmentIncome == financials.IncomeAssetPortfolio {
		cfg.Assets = &assets.Config{ValuationDate: sh.settings.ValuationDate}
	}
	return cfg, sh.checkFinancials(cfg)
}

// stops are the reasons the file stops line l, its own override's keys
// (overrides, by line: a linked new-sales line takes its parent's) over it.
// fin are the sensitivity's financials, sh's or its own: the run checks a
// line on sh's (applyAllLines) and sets it up on fin (checkRecords).
// unreached are the file's operators left out for the line.
func (a *allLinesFile) stops(sh shared, fin *financials.Config, l projection.Line, on *overLines, overrides map[string]string, keys, unreached []string) []AllLinesStop {
	if !slices.ContainsFunc(a.leaves, func(k string) bool { return projection.TakesKey(l.Product, k) }) {
		return nil
	}
	var own []yamlx.Layer
	if p := overrides[l.Name]; p != "" {
		base, err := overrideBase(p)
		if err != nil {
			return nil
		}
		l.Assumptions, own = base, append(own, ownKeysLayer(p))
	} else if p := overrides[l.NewSalesOf]; l.NewSalesOf != "" && p != "" {
		own = append(own, ownKeysLayer(p))
	}
	load := func(layers ...yamlx.Layer) error {
		at := sh
		at.overlays = map[string]lineOverlay{l.Name: {layers: append(layers, own...)}}
		if fin != sh.finCfg {
			if _, err := loadBasis(l, at); err != nil {
				return err
			}
			at.finCfg = fin
		}
		_, err := lineEngine(l, at)
		return err
	}
	full := a.layer(l, on, unreached)
	err := load(full)
	var missing *yamlx.FileError
	if err == nil || errors.As(err, &missing) || load() != nil {
		return nil
	}
	var rest []string // what stops it with keys taken out of the file
	for _, e := range eachError(load(yamlx.Layer{Path: full.Path, Edit: func(doc *yamlx.Node) error {
		for _, k := range keys {
			deleteKey(doc, k)
		}
		return full.Edit(doc)
	}})) {
		rest = append(rest, e.Error())
	}
	var out []AllLinesStop
	for _, e := range eachError(err) {
		out = append(out, AllLinesStop{Line: l.Name, Err: e, FromKeys: !slices.Contains(rest, e.Error())})
	}
	return out
}

// eachError are the errors err joins, or err alone; none for nil.
func eachError(err error) []error {
	if err == nil {
		return nil
	}
	j, ok := err.(interface{ Unwrap() []error })
	if !ok {
		return []error{err}
	}
	var out []error
	for _, e := range j.Unwrap() {
		out = append(out, eachError(e)...)
	}
	return out
}

// AllLinesEffect is what an all-lines file does on one line: the keys it
// leaves out (the line's product does not take them), those it scales or
// adds to that the line gives nothing for (NotReached: the line is not
// changed; ByRules, those of them inside a block the line gives by rules;
// Absent, the blocks it has none of, whose keys are NotReached too) and
// the non-neutral values of the line's own it replaces.
type AllLinesEffect struct {
	Line       string          `json:"line"`
	Product    string          `json:"product"`
	NotApplied []string        `json:"not_applied"`
	NotReached []string        `json:"not_reached,omitempty"`
	ByRules    []string        `json:"by_rules,omitempty"`
	Absent     []string        `json:"absent,omitempty"`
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
	on, err := overLinesOf(lines, overrides)
	if err != nil {
		return nil, err
	}
	unreached := a.unreached(on)
	out := []AllLinesEffect{}
	for _, l := range on.lines {
		e := AllLinesEffect{Line: l.Name, Product: l.Product, NotApplied: a.notApplied(l.Product), NotReached: unreached[l.Name], ByRules: on.byRules(l, unreached[l.Name]), Absent: a.absent(l, on)}
		if e.Replaced, err = a.replaced(l.Assumptions, overrides[l.Name], l.Product, e.NotReached); err != nil {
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

// unreachedTexts are the run log's and the load report's lines for what
// changes nothing on a line, each input by its label: an operator, or the
// settings of a block the line has none of (one line a block).
func (ov lineOverlay) unreachedTexts(sens, line string) []string {
	var out []string
	say := func(key, why string) {
		out = append(out, fmt.Sprintf("%s: %s's %s is not changed (%s)", sens, line, InputLabel(key), why))
	}
	for _, key := range ov.unreached {
		switch {
		case slices.ContainsFunc(ov.absent, func(b string) bool { return key == b || strings.HasPrefix(key, b+".") }):
		case slices.Contains(ov.byRules, key):
			say(key, "its assumptions give it by rules, which Scale and Add do not reach")
		default:
			say(key, "its assumptions give none to scale or add to")
		}
	}
	for _, b := range ov.absent {
		if b == "dividends" { // a rate of dividends the line has none of
			var rates []string
			for _, k := range leafKeys(ov.allLines.doc.At(b), b) {
				if rate := k[:strings.LastIndexByte(k, '.')]; assumptions.SourceKeys(rate) != nil {
					k = rate
				}
				if word := InputLabel(k); !slices.Contains(rates, word) {
					rates = append(rates, word)
				}
			}
			out = append(out, fmt.Sprintf("%s: %s's %s is not used (the product has no dividends)", sens, line, strings.Join(rates, ", ")))
			continue
		}
		why := "its assumptions have none"
		if left := assumptions.RulesLeft(b, ov.allLines.doc.At(b)); len(left) > 0 {
			for i, k := range left {
				left[i] = partWords(b, k)
			}
			why += "; give every setting to add it, not given: " + strings.Join(left, ", ")
		}
		say(b, why)
	}
	return out
}

// InputLabel is an input's label on the pages, by its key, for the run's
// words: the pages' own (internal/gui sets it, for both programs), else the key.
var InputLabel = func(key string) string { return key }

// PartLabel is a block's setting as its row on the pages labels it, "" where
// it has none (internal/gui sets it).
var PartLabel = func(block, part string) string { return "" }

// replacedText is the run log's line for a value replaced (or scaled, or
// added to).
func replacedText(sens, line string, r ReplacedValue) string {
	if r.Op != "" {
		then := ""
		if r.Then != "" {
			then = ", then the line's own change " + r.Then
		}
		return fmt.Sprintf("%s: %s's %s was %s in its assumptions; this sensitivity makes it %s%s", sens, line, r.Key, r.Was, r.Result, then)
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
	var overs []projection.Line // each line as the file merges over it
	own := map[string]string{}  // and the override merged over the file
	for _, line := range lines {
		over := line
		if p, ok := sr.project[line.Name]; ok {
			over = p // its sales plan
		}
		own[line.Name] = sr.inherited[line.Name]
		if override := sr.Lines[line.Name]; override != "" { // below the line's own override: its keys win
			own[line.Name] = override
			base, err := overrideBase(override)
			if err != nil {
				errs = append(errs, lineErr(line.Name, err))
				continue
			}
			over.Assumptions = base
		}
		overs = append(overs, over)
	}
	on := &overLines{lines: overs, own: own}
	unreached := a.unreached(on)
	for _, over := range overs {
		line := over
		ov := lineOverlay{layers: []yamlx.Layer{a.layer(line, on, unreached[line.Name])}, sensitivity: sr.Name, notApplied: a.notApplied(line.Product), unreached: unreached[line.Name], byRules: on.byRules(line, unreached[line.Name]), absent: a.absent(line, on), allLines: a}
		override := sr.Lines[line.Name]
		if override != "" {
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
		rs, err := a.replaced(over.Assumptions, override, line.Product, ov.unreached)
		if err != nil {
			errs = append(errs, lineErr(line.Name, err))
			continue
		}
		for _, k := range ov.notApplied {
			sr.notes = append(sr.notes, notAppliedText(sr.Name, line.Name, k))
		}
		sr.notes = append(sr.notes, ov.unreachedTexts(sr.Name, line.Name)...)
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
