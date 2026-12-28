package scenarios

// Upgrading a projection tree to name its scenario files once, in the
// projection (projection.scenarios), instead of in every product block and
// the asset portfolio. See UpgradeProjectionTree.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ScenarioBlocks are the liability assumption blocks that named their own
// scenario files (interest_scenarios, index_scenarios, scenario) before the
// projection did.
var ScenarioBlocks = []string{"account_value", "universal_life", "dividends", "interest_sensitive_whole_life",
	"fixed_indexed_annuity", "indexed_universal_life", "policy_loans"}

// scenarioKeys are the keys the upgrade moves out of a block.
var scenarioKeys = []string{"interest_scenarios", "index_scenarios", "scenario"}

// indexAlias matches a strategy's deprecated index: {scenario: NAME} on one
// line.
var indexAlias = regexp.MustCompile(`index:(\s*)\{\s*scenario:\s*["']?([A-Za-z0-9_]+)["']?\s*\}`)

// UpgradeProjectionTree rewrites a projection and the files it reads to
// the projection-level scenarios: it collects every scenario key of the
// liability assumption files in products (and the bases they extend) and
// of the asset assumption files in assets, checks they name one world (one
// interest rate file and at most one index file, by content, and one
// scenario number), writes a scenarios: block onto the projection (run:
// the common number), rewrites each strategy's index: {scenario: NAME} to
// index: NAME and deletes the moved keys. Lines are edited in place, so
// comments elsewhere are kept.
//
// It returns the new text of each file it changes, by path, and writes
// nothing. Keys that disagree are an error listing every one, and nothing
// is changed. A tree with no scenario key gives no changes.
func UpgradeProjectionTree(projection string, products, assets []string) (map[string][]byte, error) {
	var files []string
	var chains [][]string
	for _, p := range products {
		chain, err := extendsChain(p)
		if err != nil {
			return nil, err
		}
		chains = append(chains, chain)
		for _, f := range chain {
			if !slices.Contains(files, f) {
				files = append(files, f)
			}
		}
	}
	var found []foundKey // every key, in every file: all are deleted
	edits := map[string]*fileEdit{}
	edit := func(path string) (*fileEdit, error) {
		if e := edits[path]; e != nil {
			return e, nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		e := &fileEdit{lines: strings.Split(string(yamlx.WithoutMark(raw)), "\n"), drop: map[int]bool{}}
		edits[path] = e
		return e, nil
	}
	var errs []error
	for _, f := range files {
		doc, _, err := yamlx.ParseFile(f)
		if err != nil {
			return nil, err
		}
		for _, block := range ScenarioBlocks {
			b := doc.Get(block)
			if b == nil || b.Kind != yamlx.MapNode {
				continue
			}
			e, err := edit(f)
			if err != nil {
				return nil, err
			}
			line := -1
			for i, k := range doc.Keys {
				if k == block {
					line = doc.KeyPos[i].Line - 1
				}
			}
			fs, err := e.takeKeys(f, block+".", b, line)
			errs = append(errs, err)
			found = append(found, fs...)
			if block == "fixed_indexed_annuity" || block == "indexed_universal_life" {
				errs = append(errs, e.renameIndexes(f, b.Get("strategies")))
			}
		}
	}
	for i, f := range assets {
		if abs, err := filepath.Abs(f); err == nil {
			f, assets[i] = abs, abs
		}
		doc, _, err := yamlx.ParseFile(f)
		if err != nil {
			return nil, err
		}
		e, err := edit(f)
		if err != nil {
			return nil, err
		}
		fs, err := e.takeKeys(f, "", doc, -1)
		errs = append(errs, err)
		found = append(found, fs...)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	if len(found) == 0 {
		for path, e := range edits {
			if !e.changed() {
				delete(edits, path)
			}
		}
		return render(edits), nil
	}

	// The world is what each block reads, its keys as its chain of files
	// merges them (the child's winning): a key in a base that a child
	// overrides is deleted but does not count.
	var reads []reading
	effective := func(chain []string, block string) {
		r := reading{block: block}
		set := map[string]bool{}
		for _, f := range chain {
			for _, k := range found {
				if k.file != f || blockOf(k.key) != block || set[k.key] {
					continue
				}
				set[k.key] = true
				switch {
				case strings.HasSuffix(k.key, "interest_scenarios"):
					r.interest = k
				case strings.HasSuffix(k.key, "index_scenarios"):
					r.index = k
				default:
					r.scenario = k
				}
			}
		}
		if r.interest.value != "" && !strings.EqualFold(r.interest.value, "none") || r.index.value != "" {
			reads = append(reads, r)
		}
	}
	for _, chain := range chains {
		for _, block := range ScenarioBlocks {
			effective(chain, block)
		}
	}
	for _, f := range assets {
		abs, err := filepath.Abs(f)
		if err != nil {
			return nil, err
		}
		for i := range found {
			if found[i].file == f {
				found[i].file = abs
			}
		}
		effective([]string{abs}, "")
	}
	interest, index, run, err := oneWorld(reads)
	if err != nil {
		return nil, err
	}
	pe, err := edit(projection)
	if err != nil {
		return nil, err
	}
	if err := pe.addScenarios(projection, interest, index, run); err != nil {
		return nil, err
	}
	for path, e := range edits {
		if !e.changed() {
			delete(edits, path)
		}
	}
	return render(edits), nil
}

// extendsChain is a file and the bases it extends, as absolute paths.
func extendsChain(path string) ([]string, error) {
	var chain []string
	for p := path; p != ""; {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		if slices.Contains(chain, abs) {
			return nil, fmt.Errorf("%s: extends cycle", path)
		}
		chain = append(chain, abs)
		doc, _, err := yamlx.ParseFile(abs)
		if err != nil {
			return nil, err
		}
		base, err := yamlx.Extends(doc)
		if err != nil {
			return nil, err
		}
		if base == "" {
			break
		}
		p = yamlx.Rel(abs, base)
	}
	return chain, nil
}

// foundKey is one scenario key the upgrade moves.
type foundKey struct {
	file, key string // key is dotted: account_value.interest_scenarios
	value     string // as written; a file path is resolved against file
}

func (k foundKey) String() string { return fmt.Sprintf("%s: %s = %s", k.file, k.key, k.value) }

// fileEdit is a file's lines with the edits to make: lines to drop and
// lines rewritten in place.
type fileEdit struct {
	lines    []string
	drop     map[int]bool // 0-based
	rewrote  bool
	inserted bool
}

func (e *fileEdit) changed() bool { return len(e.drop) > 0 || e.rewrote || e.inserted }

func (e *fileEdit) text() []byte {
	var out []string
	for i, l := range e.lines {
		if !e.drop[i] {
			out = append(out, l)
		}
	}
	return []byte(strings.Join(out, "\n"))
}

func render(edits map[string]*fileEdit) map[string][]byte {
	out := map[string][]byte{}
	for p, e := range edits {
		out[p] = e.text()
	}
	return out
}

// takeKeys drops the scenario keys of the mapping m (a block at prefix,
// whose key is on line blockLine, or the top level of an asset file), each
// on a line of its own. A block left with no key (a file that extends
// another to change only its scenario file) is dropped whole.
func (e *fileEdit) takeKeys(file, prefix string, m *yamlx.Node, blockLine int) ([]foundKey, error) {
	var found []foundKey
	var errs []error
	kept := 0
	for i, k := range m.Keys {
		if !slices.Contains(scenarioKeys, k) {
			kept++
			continue
		}
		v := m.Values[i]
		line := m.KeyPos[i].Line - 1
		if v.Kind != yamlx.ScalarNode && v.Kind != yamlx.NullNode {
			errs = append(errs, fmt.Errorf("%s:%d: %s%s is not a single value; move it by hand", file, line+1, prefix, k))
			continue
		}
		text := ""
		if line >= 0 && line < len(e.lines) {
			text = strings.TrimSpace(e.lines[line])
		}
		if line < 0 || line >= len(e.lines) || !strings.HasPrefix(text, k+":") && !strings.HasPrefix(text, `"`+k+`":`) || v.Kind == yamlx.ScalarNode && v.Line-1 != line {
			errs = append(errs, fmt.Errorf("%s:%d: %s%s is not on a line of its own (a flow mapping?); move it by hand", file, line+1, prefix, k))
			continue
		}
		e.drop[line] = true
		val := "" // a null (~) removes a base's key: it reads no file
		if v.Kind == yamlx.ScalarNode {
			val = v.Raw
			if v.IsStr {
				val = v.Str
			}
		}
		found = append(found, foundKey{file: file, key: prefix + k, value: strings.TrimSpace(val)})
	}
	if block := strings.TrimSuffix(prefix, "."); block != "" && kept == 0 && len(m.Keys) > 0 {
		head := ""
		if blockLine >= 0 && blockLine < len(e.lines) {
			head, _, _ = strings.Cut(e.lines[blockLine], "#")
		}
		if strings.TrimSpace(head) != block+":" {
			errs = append(errs, fmt.Errorf("%s: %s has nothing but scenario keys; remove the block by hand", file, block))
		} else {
			e.drop[blockLine] = true
		}
	}
	return found, errors.Join(errs...)
}

// renameIndexes rewrites each strategy's index: {scenario: NAME} to
// index: NAME.
func (e *fileEdit) renameIndexes(file string, strategies *yamlx.Node) error {
	if strategies == nil || strategies.Kind != yamlx.SeqNode {
		return nil
	}
	var errs []error
	for _, s := range strategies.Items {
		if s.Kind != yamlx.MapNode {
			continue
		}
		var idx *yamlx.Node
		line := 0
		for i, k := range s.Keys {
			if k == "index" {
				idx, line = s.Values[i], s.KeyPos[i].Line-1
			}
		}
		if idx == nil || idx.Kind != yamlx.MapNode || len(idx.Keys) != 1 || idx.Keys[0] != "scenario" {
			continue
		}
		name := idx.Values[0]
		switch {
		case idx.KeyPos[0].Line-1 == line: // {scenario: NAME} on the index line
			if !indexAlias.MatchString(e.lines[line]) {
				errs = append(errs, fmt.Errorf("%s:%d: cannot rewrite index: {scenario: ...}; write index: NAME by hand", file, line+1))
				continue
			}
			e.lines[line] = indexAlias.ReplaceAllString(e.lines[line], "index:${1}${2}")
			e.lines[line] = strings.Replace(e.lines[line], "index:"+name.Str, "index: "+name.Str, 1)
		default: // index:\n  scenario: NAME
			sl := idx.KeyPos[0].Line - 1
			if strings.TrimSpace(e.lines[line]) != "index:" && !strings.HasPrefix(strings.TrimSpace(e.lines[line]), "index: #") {
				errs = append(errs, fmt.Errorf("%s:%d: cannot rewrite index:; write index: NAME by hand", file, line+1))
				continue
			}
			indent := e.lines[line][:len(e.lines[line])-len(strings.TrimLeft(e.lines[line], " "))]
			e.lines[line] = indent + "index: " + name.Str
			e.drop[sl] = true
		}
		e.rewrote = true
	}
	return errors.Join(errs...)
}

// reading is what one block of one product (or an asset file, block "")
// reads: its effective interest_scenarios, index_scenarios and scenario
// keys (zero when it gives none).
type reading struct {
	block                     string
	interest, index, scenario foundKey
}

// oneWorld checks the blocks read one interest rate file, at most one index
// file (by content) and one scenario number, and returns them: the files as
// absolute paths ("" for none) and the number.
func oneWorld(reads []reading) (interest, index string, run int, err error) {
	type world struct {
		path string
		keys []string
	}
	group := func(key func(reading) foundKey, hash func(string) (string, error)) ([]world, error) {
		var ws []world
		bySHA := map[string]int{}
		for _, r := range reads {
			k := key(r)
			if k.value == "" || strings.EqualFold(k.value, "none") {
				continue
			}
			p := yamlx.Rel(k.file, k.value)
			sha, err := hash(p)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
			i, ok := bySHA[sha]
			if !ok {
				i = len(ws)
				bySHA[sha] = i
				ws = append(ws, world{path: p})
			}
			if s := k.String(); !slices.Contains(ws[i].keys, s) {
				ws[i].keys = append(ws[i].keys, s)
			}
		}
		return ws, nil
	}
	iw, err := group(func(r reading) foundKey { return r.interest }, func(p string) (string, error) {
		r, err := LoadInterestRates(p)
		return r.LayoutSHA256 + r.DataSHA256, err
	})
	if err != nil {
		return "", "", 0, err
	}
	xw, err := group(func(r reading) foundKey { return r.index }, func(p string) (string, error) {
		l, err := LoadIndexLevels(p)
		return l.LayoutSHA256 + l.DataSHA256, err
	})
	if err != nil {
		return "", "", 0, err
	}
	var errs []error
	disagree := func(what string, ws []world) {
		var b strings.Builder
		fmt.Fprintf(&b, "the files name %d different %s files; a projection reads one, so make them one file (or split the projection) first:", len(ws), what)
		for _, w := range ws {
			for _, k := range w.keys {
				fmt.Fprintf(&b, "\n  %s", k)
			}
		}
		errs = append(errs, errors.New(b.String()))
	}
	if len(iw) > 1 {
		disagree("interest rate scenario", iw)
	}
	if len(xw) > 1 {
		disagree("index scenario", xw)
	}
	nums := map[int][]string{}
	for _, r := range reads {
		n, where := 1, ""
		if k := r.scenario; k.value != "" {
			var err error
			if n, err = strconv.Atoi(k.value); err != nil {
				errs = append(errs, fmt.Errorf("%s: not a scenario number", k))
				continue
			}
			where = k.String()
		} else {
			file := r.interest.file
			if file == "" {
				file = r.index.file
			}
			where = fmt.Sprintf("%s: %sscenario (left out, so 1)", file, blockPrefix(r.block))
		}
		if !slices.Contains(nums[n], where) {
			nums[n] = append(nums[n], where)
		}
	}
	if len(nums) > 1 {
		var ns []int
		for n := range nums {
			ns = append(ns, n)
		}
		sort.Ints(ns)
		var b strings.Builder
		fmt.Fprintf(&b, "the files run %d different scenario numbers; projection.scenarios.run is one list for every line, so make them one number first:", len(ns))
		for _, n := range ns {
			for _, k := range nums[n] {
				fmt.Fprintf(&b, "\n  %s", k)
			}
		}
		errs = append(errs, errors.New(b.String()))
	}
	if err := errors.Join(errs...); err != nil {
		return "", "", 0, err
	}
	run = 1
	for n := range nums {
		run = n
	}
	if len(iw) == 1 {
		interest = iw[0].path
	}
	if len(xw) == 1 {
		index = xw[0].path
	}
	return interest, index, run, nil
}

// blockOf is the block of a dotted key ("" at the top level).
func blockOf(key string) string {
	b, _, ok := strings.Cut(key, ".")
	if !ok {
		return ""
	}
	return b
}

func blockPrefix(block string) string {
	if block == "" {
		return ""
	}
	return block + "."
}

// addScenarios writes the scenarios: block onto the projection, before
// its lines_of_business (at the end when it has none), paths relative to
// the projection file.
func (e *fileEdit) addScenarios(projection, interest, index string, run int) error {
	doc, _, err := yamlx.ParseFile(projection)
	if err != nil {
		return err
	}
	if doc.Get("scenarios") != nil {
		return fmt.Errorf("%s already has a scenarios block; move the keys by hand", projection)
	}
	if interest == "" && index == "" {
		return nil
	}
	rel := func(p string) (string, error) {
		dir, err := filepath.Abs(filepath.Dir(projection))
		if err != nil {
			return "", err
		}
		r, err := filepath.Rel(dir, p)
		if err != nil {
			return "", err
		}
		return filepath.ToSlash(r), nil
	}
	block := []string{"scenarios:                    # the one world every line and the asset portfolio read"}
	for _, f := range []struct{ key, path string }{{"interest", interest}, {"index", index}} {
		if f.path == "" {
			continue
		}
		r, err := rel(f.path)
		if err != nil {
			return err
		}
		block = append(block, "  "+f.key+": "+r)
	}
	block = append(block, "  run: "+strconv.Itoa(run)+"                      # all, a number or a list such as 1-3,7", "")
	at := len(e.lines)
	for i, k := range doc.Keys {
		if k == "lines_of_business" {
			at = doc.KeyPos[i].Line - 1
		}
	}
	// Keep a comment block that heads lines_of_business with it.
	for at > 0 && at < len(e.lines) && strings.HasPrefix(strings.TrimSpace(e.lines[at-1]), "#") {
		at--
	}
	if at == len(e.lines) && at > 0 && e.lines[at-1] == "" {
		at--
	}
	e.lines = append(e.lines[:at:at], append(block, e.lines[at:]...)...)
	// Line numbers of later edits would move: the projection is edited last
	// and holds no other edit.
	if len(e.drop) > 0 {
		return fmt.Errorf("%s is also a liability or asset file; upgrade it by hand", projection)
	}
	e.inserted = true
	return nil
}
