package modeltables

// The places where a model's documents name a table file (the Used-by
// walk, CL4b; XL2a step 0): its lines' assumption files (each through the
// files it extends) and treaties, its asset classes' and strategies'
// files, its sensitivities' own copies, its reserve and nonforfeiture
// bases (each line's and each run file's) and its valuations (each
// valuation file and every YAML file it links: asset rules, market data,
// overlays, a prudent estimate's sensitivities). Each link says where it
// is in plain facts (a line, a class, a valuation's name, the key that
// names the file); internal/gui's tableUses puts each in its pages' words
// and links, and UsedTables (used.go) lists the files for an export. A close is
// never read: the walks never enter a valuation's closes folder, a run's
// output folder or the run store, known from the folders' names and the
// run files alone (Skip), nothing inside them opened. The walk needs
// nothing of the GUI's schema: a table is any value ending .csv.

import (
	"io/fs"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
)

// Reader is how the walk reads a model's files: the GUI passes its cached
// reads (its own Files seam); the command line DiskReader.
type Reader interface {
	Read(path string) ([]byte, error)
	ReadDir(dir string) ([]fs.DirEntry, error)
	Exists(path string) bool
	// Doc is a YAML file parsed for its table links (plain maps and
	// lists); false when it cannot be read or parsed. The tree is shared:
	// the walk only reads it.
	Doc(path string) (any, bool)
	// Lines are the lines of the projection file at path, a linked
	// new-sales line's taken from its parent (projection.InheritFromParents).
	Lines(path string) ([]Line, error)
	// ExtendsChain is a liability file and the files it extends, the file
	// first, as clean absolute paths.
	ExtendsChain(path string) []string
	// ProjectionChain is a projection file and the files it extends, the
	// file first, the root last.
	ProjectionChain(path string) []string
}

// Line is what the walk reads of a line of business: its name and the
// files it names, as written.
type Line struct {
	Name, Product, Assumptions, StatutoryBasis, Nonforfeiture string
	// Reinsurance is the key as written: a treaty file, or a list of them,
	// each a path or {file, allowance_overrides} (TreatyPaths).
	Reinsurance any
}

// The places a link is in.
const (
	PlaceLine          = "line"          // Line's assumptions, or a file it extends
	PlaceTreaty        = "treaty"        // a treaty of Line (Name, Treaty)
	PlaceClass         = "class"         // the asset class Name's assumptions file
	PlaceStrategy      = "strategy"      // the strategy Name's file
	PlaceSensitivity   = "sensitivity"   // the sensitivity Name's file for Line ("" for every line)
	PlaceReserve       = "reserve"       // the legacy US statutory settings file Name (its base name, a product's statutory_basis), or a file it links
	PlaceNonforfeiture = "nonforfeiture" // the nonforfeiture basis Name, or a file it links
	PlaceValuation     = "valuation"     // the valuation Name, or a file it links
)

// Link is a table file a model's document names, and where.
type Link struct {
	Place string
	// Line is the line (PlaceLine, PlaceTreaty, PlaceSensitivity).
	Line string
	// Name is the treaty's, class's, strategy's, sensitivity's or
	// valuation's name, or the basis file's base name.
	Name string
	// Treaty is a treaty's place among the line's treaties (0 first).
	Treaty int
	// File is the YAML file whose key names the table, Depth how many
	// links the walk followed from its place's own file to reach it (a
	// basis's and a valuation's), Overlay whether it is an asset overlay.
	File    string
	Depth   int
	Overlay bool
	// Key is the dotted key holding the table (a treaty's: its table key,
	// rates), Path the table file, cleaned and absolute.
	Key  string
	Path string
}

// DocLink is a table file a document names: the dotted key holding it and
// the file, resolved against the document's folder and cleaned.
type DocLink struct {
	Key  string
	Path string
}

// DocTableLinks are the table files a parsed YAML document (v, at prefix)
// names, each under its dotted key (a string ending .csv, relative to
// dir): a key's own value, a {file, columns} mapping's file, a from_table
// anywhere (a rule's, a block leaf's), a rule list's values. A list's
// items count under the list's key. A file need not exist to be named.
func DocTableLinks(v any, prefix, dir string) []DocLink {
	var out []DocLink
	switch x := v.(type) {
	case string:
		if prefix != "" && strings.HasSuffix(strings.ToLower(x), ".csv") {
			out = append(out, DocLink{Key: prefix, Path: filepath.Clean(yamlx.Resolve(dir, x))})
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			p := k
			if prefix != "" {
				p = prefix + "." + k
			}
			// A table named under file, from_table, table or value counts as
			// the key holding it.
			if k == "file" || k == "from_table" || k == "value" {
				p = prefix
			}
			// A sensitivity's items given by name are the list's items.
			if k == yamlx.ReplaceByName || k == yamlx.ChangeByName {
				p = prefix
			}
			out = append(out, DocTableLinks(x[k], p, dir)...)
		}
	case []any:
		for _, it := range x {
			out = append(out, DocTableLinks(it, prefix, dir)...)
		}
	}
	return out
}

// ChainLinks are the table links of a liability file and the files it
// extends (CL4b: a table its base names is the line's too), the file's own
// first; a base's link under a key a file before it in the chain sets is
// not read (the later file's value replaces it), unless some of its rules
// are left to the base (from_base).
func ChainLinks(r Reader, file string) []DocLink {
	var out []DocLink
	var set []any // the documents read so far, the file first
	for _, f := range r.ExtendsChain(file) {
		doc, ok := r.Doc(f)
		if !ok {
			break
		}
		for _, ln := range DocTableLinks(doc, "", filepath.Dir(f)) {
			if !slices.ContainsFunc(set, func(d any) bool { return DocHas(d, ln.Key) && !leavesRules(d, ln.Key) }) {
				out = append(out, ln)
			}
		}
		set = append(set, doc)
	}
	return out
}

// leavesRules reports whether a document's rule list at the dotted key
// leaves records to its base's rules (yamlx rulelinks.go).
func leavesRules(doc any, key string) bool {
	for _, k := range strings.Split(key, ".") {
		m, _ := doc.(map[string]any)
		doc = m[k]
	}
	rules, _ := doc.([]any)
	return slices.ContainsFunc(rules, func(r any) bool { m, _ := r.(map[string]any); return m[yamlx.FromBaseKey] != nil })
}

// DocHas reports whether a parsed document sets the dotted key.
func DocHas(doc any, key string) bool {
	for _, k := range strings.Split(key, ".") {
		m, ok := doc.(map[string]any)
		if !ok {
			return false
		}
		if doc, ok = m[k]; !ok {
			return false
		}
	}
	return true
}

// TreatyPaths are the treaty files a line's reinsurance key names, as
// written: none for a blank key or none, one for a file, the list's files
// for a list.
func TreatyPaths(v any) []string {
	switch x := v.(type) {
	case string:
		if p := strings.TrimSpace(x); p != "" && p != "none" {
			return []string{p}
		}
	case []any:
		var out []string
		for _, it := range x {
			if m, ok := it.(map[string]any); ok {
				it = m["file"]
			}
			if p, ok := it.(string); ok && strings.TrimSpace(p) != "" {
				out = append(out, strings.TrimSpace(p))
			}
		}
		return out
	}
	return nil
}

// TreatyTableKeys are the treaty keys that name a table (a YRT treaty's
// rates).
var TreatyTableKeys = []string{"rates"}

// TreatyLinks are the tables a line's treaties name (the line's
// reinsurance key, as written; files relative to projDir), each with the
// treaty's place among the line's treaties, every file in turn. read
// reads a treaty file.
func TreatyLinks(read func(string) ([]byte, error), line string, reinsurance any, projDir string) []Link {
	var out []Link
	n := -1
	for _, rel := range TreatyPaths(reinsurance) {
		file := yamlx.Resolve(projDir, rel)
		raw, err := read(file)
		if err != nil {
			continue
		}
		var doc struct {
			Treaties []map[string]any `yaml:"treaties"`
		}
		if yamlx.Unmarshal(raw, &doc) != nil {
			continue
		}
		for _, t := range doc.Treaties {
			n++
			name, _ := t["name"].(string)
			for _, key := range TreatyTableKeys {
				for _, ln := range DocTableLinks(map[string]any{key: t[key]}, "", filepath.Dir(file)) {
					if ln.Key != key && !strings.HasPrefix(ln.Key, key+".") {
						continue
					}
					out = append(out, Link{Place: PlaceTreaty, Line: line, Name: name, Treaty: n, File: file, Key: key, Path: ln.Path})
				}
			}
		}
	}
	return out
}

// LineLinks are the tables the lines of the projection file proj name:
// each line's treaties' (TreatyLinks), then its assumptions file's and
// those of the files it extends (ChainLinks), line by line.
func LineLinks(r Reader, proj string) []Link {
	var out []Link
	lines, err := r.Lines(proj)
	if err != nil {
		return out
	}
	for _, l := range lines {
		out = append(out, TreatyLinks(r.Read, l.Name, l.Reinsurance, filepath.Dir(proj))...)
		if l.Assumptions == "" {
			continue
		}
		file := yamlx.Resolve(filepath.Dir(proj), l.Assumptions)
		for _, ln := range ChainLinks(r, file) {
			out = append(out, Link{Place: PlaceLine, Line: l.Name, File: file, Key: ln.Key, Path: ln.Path})
		}
	}
	return out
}

// NamedFile is a model's asset class or strategy: its name and its file as
// written.
type NamedFile struct{ Name, File string }

// Assets are the model's asset classes (their assumptions files) and
// strategies (their files), whatever else the projection file holds.
func Assets(r Reader, model string) (classes, strategies []NamedFile, err error) {
	raw, err := r.Read(model)
	if err != nil {
		return nil, nil, err
	}
	var m struct {
		Portfolios []struct {
			Classes []struct {
				Name        string `yaml:"name"`
				Assumptions string `yaml:"assumptions"`
			} `yaml:"classes"`
		} `yaml:"asset_portfolios"`
		Strategies []struct {
			Name string `yaml:"name"`
			File string `yaml:"file"`
		} `yaml:"asset_strategies"`
	}
	if err := yamlx.Unmarshal(raw, &m); err != nil {
		return nil, nil, err
	}
	for _, p := range m.Portfolios {
		for _, c := range p.Classes {
			classes = append(classes, NamedFile{c.Name, c.Assumptions})
		}
	}
	for _, s := range m.Strategies {
		strategies = append(strategies, NamedFile{s.Name, s.File})
	}
	return classes, strategies, nil
}

// ClassLinks are the tables the model's asset classes' assumptions files
// name (a key's from_table, a rule's).
func ClassLinks(r Reader, model string) []Link {
	var out []Link
	classes, _, err := Assets(r, model)
	if err != nil {
		return out
	}
	for _, c := range classes {
		if c.File == "" {
			continue
		}
		file := yamlx.Resolve(filepath.Dir(model), c.File)
		doc, ok := r.Doc(file)
		if !ok {
			continue
		}
		for _, ln := range DocTableLinks(doc, "", filepath.Dir(file)) {
			out = append(out, Link{Place: PlaceClass, Name: c.Name, File: file, Key: ln.Key, Path: ln.Path})
		}
	}
	return out
}

// StrategyLinks are the tables the model's strategy files name (a spread
// table, VP1b).
func StrategyLinks(r Reader, model string) []Link {
	var out []Link
	_, sts, err := Assets(r, model)
	if err != nil {
		return out
	}
	for _, st := range sts {
		if st.File == "" {
			continue
		}
		file := yamlx.Resolve(filepath.Dir(model), st.File)
		doc, ok := r.Doc(file)
		if !ok {
			continue
		}
		for _, ln := range DocTableLinks(doc, "", filepath.Dir(file)) {
			out = append(out, Link{Place: PlaceStrategy, Name: st.Name, File: file, Key: ln.Key, Path: ln.Path})
		}
	}
	return out
}

// SensitivityLinks are the tables the liability files of the
// sensitivities file at path name (a sensitivity's own copy, SN2b §5):
// each sensitivity's file for every line, then its lines' own, in order.
func SensitivityLinks(r Reader, path string) []Link {
	var out []Link
	list, err := runner.LoadSensitivities(path)
	if err != nil {
		return out
	}
	add := func(file, name, line string) {
		doc, ok := r.Doc(file)
		if !ok {
			return
		}
		for _, ln := range DocTableLinks(doc, "", filepath.Dir(file)) {
			out = append(out, Link{Place: PlaceSensitivity, Name: name, Line: line, File: file, Key: ln.Key, Path: ln.Path})
		}
	}
	for _, x := range list {
		if x.AllLines != "" {
			add(x.AllLines, x.Name, "")
		}
		for _, line := range x.LineOrder {
			if f := x.Lines[line]; f != "" {
				add(f, x.Name, line)
			}
		}
	}
	return out
}

// Where a model's run files are (beside its projection file, and in its
// projections/ folder), and the projection files a projection there keeps
// of its own, which are not run files.
const (
	ProjectionsDir      = "projections"
	OwnProjectionSuffix = ".projection.yaml"
)

// RunFileCandidates are the YAML files where a model's run files are: its
// projection file's folder and its projections/ folder, own projection
// files left out.
func RunFileCandidates(r interface {
	ReadDir(string) ([]fs.DirEntry, error)
}, model string) []string {
	mdir := filepath.Dir(model)
	var cands []string
	for _, dir := range []string{mdir, filepath.Join(mdir, ProjectionsDir)} {
		des, err := r.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, de := range des {
			n := de.Name()
			if de.IsDir() || strings.HasPrefix(n, ".") || !strings.HasSuffix(n, ".yaml") || strings.HasSuffix(n, OwnProjectionSuffix) {
				continue
			}
			cands = append(cands, filepath.Join(dir, n))
		}
	}
	return cands
}

// RunFileMark is the key every run file has, for a quick look before the
// strict read.
var RunFileMark = regexp.MustCompile(`(?m)^projection:`)

// ReadRunFile reads a run file; ok is false when it is not one (strict: a
// projection or assumptions file is not).
func ReadRunFile(r interface{ Read(string) ([]byte, error) }, path string) (runner.RunFile, bool) {
	var rf runner.RunFile
	raw, err := r.Read(path)
	if err != nil || !RunFileMark.Match(raw) {
		return rf, false
	}
	if _, err := yamlx.Parse(raw, path, &rf); err != nil {
		return rf, false
	}
	return rf, true
}

// RunFile is one of a model's run files, read.
type RunFile struct {
	Path string
	RF   runner.RunFile
}

// Skip is what the walks never enter, worked out without opening anything
// inside: each projection's run output folder (from its run file), the run
// store, each valuation's closes folder (its closes: key, added as the
// valuation walk reaches it) and any folder named closes. Runs are the
// model's run files (each read once; their outputs never looked at).
type Skip struct {
	Dirs map[string]bool
	Runs []RunFile
}

// NewSkip reads the run files of model (open is the projection file open,
// whose run store is left out; "" for none) for what the walks leave out.
func NewSkip(r Reader, open, model string) *Skip {
	sk := &Skip{Dirs: map[string]bool{}}
	if open == "" {
		return sk
	}
	sk.Dirs[filepath.Clean(reporting.DefaultStore(open))] = true
	if model == "" {
		return sk
	}
	for _, path := range RunFileCandidates(r, model) {
		rf, ok := ReadRunFile(r, path)
		if !ok || !slices.Contains(r.ProjectionChain(yamlx.Resolve(filepath.Dir(path), rf.Projection)), model) {
			continue // not a run file, or another model's
		}
		sk.Runs = append(sk.Runs, RunFile{path, rf})
		if strings.TrimSpace(rf.Out) == "" {
			continue
		}
		if o, err := filepath.Abs(rf.Options(path).Out); err == nil {
			sk.Dirs[filepath.Clean(o)] = true
		}
	}
	return sk
}

// Under reports a path inside (or at) a folder the walks never enter.
func (sk *Skip) Under(p string) bool {
	for d := filepath.Clean(p); ; d = filepath.Dir(d) {
		if sk.Dirs[d] || filepath.Base(d) == "closes" {
			return true
		}
		if filepath.Dir(d) == d {
			return false
		}
	}
}

// MaxLinkDepth is how many YAML links a place's walk follows.
const MaxLinkDepth = 6

// placeWalk walks documents for the table files they name, each in a
// place, keeping the files already read.
type placeWalk struct {
	r    Reader
	seen map[string]bool
	skip *Skip
	out  []Link
	// files are the YAML files read, each once, in the order read.
	files []string
}

// file reads a YAML file a place names (place, name: the place, as Link
// has them): each table it (and the files it extends) names is a link;
// each YAML file it names is read in turn, in the same place.
func (w *placeWalk) file(file, place, name string, depth int) {
	file = filepath.Clean(file)
	key := place + "\x00" + name + "\x00" + file
	if w.seen[key] || depth > MaxLinkDepth || w.skip.Under(file) {
		return
	}
	w.seen[key] = true
	doc, ok := w.r.Doc(file)
	if !ok {
		return
	}
	if !slices.Contains(w.files, file) {
		w.files = append(w.files, file)
	}
	m, _ := doc.(map[string]any)
	_, overlay := m["asset_overlay"]
	for _, ln := range ChainLinks(w.r, file) {
		// A market's scenario files (shock_sets) are scenarios, not tables.
		if slices.Contains(strings.Split(ln.Key, "."), "shock_sets") {
			continue
		}
		w.out = append(w.out, Link{Place: place, Name: name, File: file, Depth: depth, Overlay: overlay, Key: ln.Key, Path: ln.Path})
	}
	for _, p := range YAMLLinks(doc, "", filepath.Dir(file)) {
		if !w.skip.Under(p) && w.r.Exists(p) {
			w.file(p, place, name, depth+1)
		}
	}
}

// YAMLLinks are the YAML files a parsed document names (a string ending
// .yaml or .yml, relative to dir), but its extends (read with the file,
// ChainLinks) and its financials (the statements' file, which names no
// table of a place).
func YAMLLinks(v any, key, dir string) []string {
	var out []string
	switch x := v.(type) {
	case string:
		l := strings.ToLower(strings.TrimSpace(x))
		if key != "extends" && key != "financials" && (strings.HasSuffix(l, ".yaml") || strings.HasSuffix(l, ".yml")) {
			out = append(out, filepath.Clean(yamlx.Resolve(dir, strings.TrimSpace(x))))
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			out = append(out, YAMLLinks(x[k], k, dir)...)
		}
	case []any:
		for _, it := range x {
			out = append(out, YAMLLinks(it, key, dir)...)
		}
	}
	return out
}

// ReserveLinks are the tables the model's reserve and nonforfeiture bases
// name: each line's legacy US statutory settings file (statutory_basis)
// and nonforfeiture basis, and each of sk's run files' nonforfeiture basis,
// each a place named by its file's base name.
func ReserveLinks(r Reader, model string, sk *Skip) []Link {
	if model == "" {
		return nil
	}
	w := &placeWalk{r: r, seen: map[string]bool{}, skip: sk}
	add := func(dir, p, place string) {
		p = strings.TrimSpace(p)
		if p == "" || p == "none" {
			return
		}
		f := yamlx.Resolve(dir, p)
		w.file(f, place, filepath.Base(f), 0)
	}
	if lines, err := r.Lines(model); err == nil {
		for _, l := range lines {
			add(filepath.Dir(model), l.StatutoryBasis, PlaceReserve)
			add(filepath.Dir(model), l.Nonforfeiture, PlaceNonforfeiture)
		}
	}
	for _, p := range sk.Runs {
		add(filepath.Dir(p.Path), p.RF.Nonforfeiture, PlaceNonforfeiture)
	}
	return w.out
}

// Valuation is one of a model's valuations: its name and its file,
// resolved.
type Valuation struct{ Name, File string }

// Valuations are the model's valuations (its valuations: list), each with
// its file resolved; none named with no file.
func Valuations(r Reader, model string) []Valuation {
	raw, err := r.Read(model)
	if err != nil {
		return nil
	}
	var doc struct {
		Valuations []struct{ Name, File string } `yaml:"valuations"`
	}
	if yamlx.Unmarshal(raw, &doc) != nil {
		return nil
	}
	var out []Valuation
	for _, v := range doc.Valuations {
		if strings.TrimSpace(v.File) == "" {
			continue
		}
		out = append(out, Valuation{v.Name, yamlx.Resolve(filepath.Dir(model), v.File)})
	}
	return out
}

// ValuationLinks are the tables the model's valuations name: each
// valuation file (its settings and at_close entries) and every file it
// links (asset rules, market data, overlays), each a place of the
// valuation. No close is read: each valuation's closes folder joins sk.
func ValuationLinks(r Reader, model string, sk *Skip) []Link {
	if model == "" {
		return nil
	}
	return valuationWalk(r, model, sk).out
}

// valuationWalk is ValuationLinks' walk: its links, and the YAML files it
// read.
func valuationWalk(r Reader, model string, sk *Skip) *placeWalk {
	w := &placeWalk{r: r, seen: map[string]bool{}, skip: sk}
	for _, v := range Valuations(r, model) {
		// Its closes folder, whatever its name, is never entered.
		if vd, ok := r.Doc(v.File); ok {
			m, _ := vd.(map[string]any)
			if c, _ := m["closes"].(string); strings.TrimSpace(c) != "" {
				sk.Dirs[filepath.Clean(yamlx.Resolve(filepath.Dir(v.File), strings.TrimSpace(c)))] = true
			}
		}
		w.file(v.File, PlaceValuation, v.Name, 0)
	}
	return w
}
