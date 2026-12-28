package gui

// Whether a table a save wrote is itself refused, on a document that has
// errors of its own. A loader stops at some errors (a file that is not
// there, a block's first) and says nothing of the ones after them, so the
// document's errors before and after the table was written do not tell: the
// table's can take the place of an earlier one, or stay hidden behind it.
// The document is loaded again with what is in error left out, in a
// temporary folder, so that the table is read whatever else is wrong.

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// tableVerdict is what the check of one table a save wrote found (checkTable).
type tableVerdict struct {
	own   error    // the errors it has on its own account, nil for none
	stops []string // it could not be told: the errors that stop the document from being read
	named bool     // the document names the table
}

// ownTableErrors gives the errors of the tables this save wrote that are
// refused on their own account (checkTable), nil for none, each marked as
// one to take back; else what stopped a table from being checked, nil when
// every one was.
func (s *Server) ownTableErrors(req docReq) (own, stops error) {
	var errs []error
	for _, receipt := range req.Tables {
		m, ok := s.tableSaves.made().get(receipt)
		if !ok || m.broke || !m.asWritten() {
			continue
		}
		if !m.judged {
			s.judge(receipt, &m, s.checkTable(req, m, nil))
		}
		if m.why != nil {
			errs = append(errs, m.why)
		}
		if stops == nil {
			stops = m.stops
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...), nil
	}
	return nil, stops
}

// judge records a table's verdict, once: the save asks and so does the
// judging after it (judgeTables), each check many loads.
func (s *Server) judge(receipt string, m *madeTable, v tableVerdict) {
	m.judged, m.broke, m.why, m.stops = true, m.broke || v.own != nil, v.own, linesError(v.stops)
	s.tableSaves.made().put(receipt, *m)
}

func linesError(ls []string) error {
	if len(ls) == 0 {
		return nil
	}
	return errors.New(strings.Join(ls, "\n"))
}

// checkTable looks for errors the loader has with the table m as the save
// wrote it and not with the table as it was, on the document as text, or as
// it is on disk (nil). A table whose earlier error is put right has none (the
// loader may say only its first, so the next can show). A base that cannot
// be read stops the check, but for what the document alone tells of the table.
func (s *Server) checkTable(req docReq, m madeTable, text []byte) tableVerdict {
	doc, stops := s.tableDoc(req, text)
	if doc == nil {
		return tableVerdict{stops: stops}
	}
	// disk, not the server's Files: the loaders read the real disk, and the
	// folder is the check's own, never the user's.
	dir, err := os.MkdirTemp("", tableCheckFolder)
	if err != nil {
		return tableVerdict{stops: errorLines(err)}
	}
	if req.loads == nil {
		req.loads = &tableLoads{max: maxTableLoads}
	}
	p := &tableProbe{s: s, req: req, dir: dir, table: filepath.ToSlash(filepath.Join(dir, tableCheckFile))}
	defer removeTableCheck(dir)
	eachText(doc, func(n *yamlx.Node) {
		if !tableDocFile.MatchString(n.Str) {
			return
		}
		at := resolve(filepath.Dir(req.Path), n.Str)
		if strings.EqualFold(filepath.Clean(at), filepath.Clean(m.path)) {
			if p.named == "" {
				p.named = n.Str
			}
			at = p.table
		}
		n.Str = filepath.ToSlash(at)
	})
	if p.named == "" {
		return tableVerdict{stops: stops}
	}
	own, stuck := p.search(doc, m)
	if p.out && len(own) == 0 {
		if len(stuck) == 0 {
			stuck = req.loads.stops
		}
		if len(stuck) == 0 {
			stuck = []string{"the check took too long"}
		}
		req.loads.stops = stuck
	}
	if len(stops) == 0 {
		stops = stuck
	}
	v := tableVerdict{named: true}
	if len(own) == 0 {
		v.stops = p.words(stops)
		return v
	}
	v.own = linesError(p.words(own))
	return v
}

// tableDoc is a document's tree over its bases, or as it is when it is one
// the loader merges itself (a file over every product or portfolio). One
// whose base cannot be read is given alone, with why (stops).
func (s *Server) tableDoc(req docReq, text []byte) (doc *yamlx.Node, stops []string) {
	said := func(err error, path string) []string {
		ls := errorLines(err)
		for i := range ls {
			ls[i] = replacePath(ls[i], path, req.Path)
		}
		return ls
	}
	read := func(path string) error {
		var err error
		if !req.AllLines && req.Kind != docPortfolioStress {
			if doc, _, _, err = yamlx.LoadMergedWith(path, tableDocOptions(req.Kind)); err == nil {
				return nil
			}
			stops = said(err, path)
		}
		if doc, _, err = yamlx.ParseFile(path); err != nil {
			doc, stops = nil, said(err, path)
		} else if len(stops) > 0 {
			doc.Delete(yamlx.ExtendsKey)
		}
		return nil
	}
	if text == nil {
		_ = read(req.Path)
	} else if written, _ := s.checkText(req.Path, text, read); !written {
		return nil, []string{"the file's folder cannot be written to"}
	}
	return doc, stops
}

// errorLines are an error's lines in short, none for nil.
func errorLines(err error) (out []string) {
	for _, m := range splitErr(err) {
		out = append(out, strings.Split(yamlx.ShortMessage(m), "\n")...)
	}
	return out
}

// The check's folder in the system's temporary folder, and its table: names
// no file of a model has.
const (
	tableCheckFolder = "actuarigo-table-check-"
	tableCheckFile   = "actuarigo_table_check.csv"
)

// removeTableCheck removes a check's folder: its files, then the folder,
// which is left when anything else is in it.
func removeTableCheck(dir string) {
	files, _ := disk.ReadDir(dir)
	for _, f := range files {
		if !f.IsDir() {
			_ = disk.Remove(filepath.Join(dir, f.Name()))
		}
	}
	_ = disk.Remove(dir)
}

// sweepTableChecks removes the folders of checks that never ended (the
// program was stopped), a day old: another copy of the program may be in one.
func sweepTableChecks(now time.Time) {
	folders, _ := disk.ReadDir(os.TempDir())
	for _, f := range folders {
		if !f.IsDir() || !strings.HasPrefix(f.Name(), tableCheckFolder) {
			continue
		}
		if info, err := f.Info(); err == nil && now.Sub(info.ModTime()) > 24*time.Hour {
			removeTableCheck(filepath.Join(os.TempDir(), f.Name()))
		}
	}
}

// tableDocFile is a value that names a file.
var tableDocFile = regexp.MustCompile(`(?i)\.(csv|ya?ml|xlsx|parquet)$`)

// tableDocOptions are how a document of kind is merged over its bases: the
// keys whose values are paths.
func tableDocOptions(kind docKind) yamlx.Options {
	switch kind {
	case docLiability:
		return assumptions.Options(nil)
	case docPortfolio:
		return assets.FileOptions(assets.PortfolioPathKeys, nil)
	case docAssetClass:
		return assets.FileOptions(assets.ClassPathKeys, nil)
	}
	return assets.FileOptions(overrideKinds[kind], nil)
}

// maxTableLoads is how many times the checks of one save's tables load its
// document (a large product's load is a tenth of a second); a table not told
// by then is said not to be checked.
const maxTableLoads = 30

// tableLoads counts them. stops are the errors that stopped the first table
// not told: a later one's, when no load is left to find its own.
type tableLoads struct {
	n, max int
	stops  []string
}

// spend takes one load, false when none is left.
func (l *tableLoads) spend() bool {
	if l.n >= l.max {
		return false
	}
	l.n++
	return true
}

// tableProbe loads a document's tree over one text of a table.
type tableProbe struct {
	s     *Server
	req   docReq
	dir   string
	table string // the table's copy, as the tree names it
	named string // the table as the document names it
	out   bool   // no load is left: what the last check gave is not to be used
}

// file is where the document's tree is written to be loaded.
func (p *tableProbe) file() string { return filepath.Join(p.dir, filepath.Base(p.req.Path)) }

// search looks for an error the table has as written and not as it was
// (own), leaving out of doc one cut in error after another (doc is changed):
// the one whose errors go and bring no other when there is one, as leaving a
// part out can stop the rest from being read, and those an error names
// first. stops are the document's errors when they cannot be left out, so
// that the table is not told.
func (p *tableProbe) search(doc *yamlx.Node, m madeTable) (own, stops []string) {
	for cut := false; ; cut = true {
		found, other := p.check(doc, m.text)
		if p.out {
			return nil, stops
		}
		if stops == nil {
			stops = other
		}
		added := p.newErrors(doc, m, found, nil)
		// One that does not name the table: a value of it out of its
		// range, said by the key that reads it.
		if len(added) == 0 && len(other) > 0 && !p.out {
			added = p.newErrors(doc, m, found, other)
		}
		if p.out {
			return nil, stops
		}
		if len(added) > 0 {
			return added, nil
		}
		if len(found) == 0 {
			// The product's own needs aside, does the document load? Then the
			// table is read, and only the line's records are left to ask.
			said, loaded := p.records(doc, m.text)
			switch {
			case p.out:
				return nil, stops
			case loaded && len(said) > 0:
				if own, stops = p.recordsRefuse(doc, m, said); p.out {
					return nil, said
				}
				return own, stops
			case loaded && len(other) > 0:
				return nil, nil
			}
		}
		if len(other) == 0 {
			if cut && len(found) == 0 { // is the table still read?
				if read, _ := p.check(doc, []byte("actuarigo_check\nx\n")); len(read) == 0 {
					return nil, stops
				}
			}
			return nil, nil
		}
		var in []tablePart
		named, rest := p.cuts(doc, other)
		for i, c := range append(named, rest...) {
			if i >= len(named) && in != nil {
				break
			}
			put := takeAll(c)
			_, left := p.check(doc, m.text)
			put()
			if p.out {
				return nil, stops
			}
			added, gone := movedLines(other, left)
			if gone && (in == nil || len(added) == 0) {
				in = c
			}
			if gone && len(added) == 0 {
				break
			}
		}
		if in == nil {
			return nil, stops
		}
		takeAll(in)
	}
}

// takeAll leaves parts out in their order; put has them back.
func takeAll(parts []tablePart) (put func()) {
	var puts []func()
	for _, c := range parts {
		puts = append(puts, c.take())
	}
	return func() {
		for _, put := range slices.Backward(puts) {
			put()
		}
	}
}

// records loads the document with the table holding text, its product's own
// needs aside, and gives what the line's records then refuse; loaded is false
// for one that does not load, and for a document that is not a product's.
func (p *tableProbe) records(doc *yamlx.Node, text []byte) (said []string, loaded bool) {
	if p.req.Kind != docLiability || p.req.AllLines || p.req.Template {
		return nil, false
	}
	req, err := p.write(doc, text)
	if err != nil {
		return nil, false
	}
	opts := p.s.runLiabilityOptions()
	opts.Blocks = projection.ProductBlocks(req.Product)
	b, err := assumptions.LoadBasisWith(req.Path, opts)
	if err != nil {
		return nil, false
	}
	if req.Line == "" {
		return nil, true
	}
	errs := []error{p.s.guaranteeEnds(req.Line, guaranteesOf(b)).err}
	if p.s.sensitivityOverride(req.inModel()) {
		errs = append(errs, p.s.parRecords(req.Line, req.Product, b))
	}
	return errorLines(errors.Join(errs...)), true
}

// recordsRefuse is what becomes of a table whose line's records are refused
// (said): refused when they were not with the table as it was, or when the
// refusal names it. With no table before, whose fault it is is not told.
func (p *tableProbe) recordsRefuse(doc *yamlx.Node, m madeTable, said []string) (own, stops []string) {
	for _, l := range said {
		if errorNamesFile(l, p.table) {
			own = append(own, l)
		}
	}
	before, ok := m.before()
	if !ok {
		if len(own) > 0 {
			return own, nil
		}
		return nil, said
	}
	was, loaded := p.records(doc, before)
	if !loaded { // it did not load before: no worse
		return nil, nil
	}
	if added, gone := movedLines(was, said); gone || len(added) == 0 {
		return nil, nil
	}
	return said, nil
}

// movedLines is errorsMoved on errors' lines.
func movedLines(before, after []string) (added []string, gone bool) {
	return errorsMoved(errors.New(strings.Join(before, "\n")), errors.New(strings.Join(after, "\n")))
}

// newErrors are the errors now, of the ones that name the table (own) and,
// when given, the others, when the table as it was does not have them all on
// the same tree and has none that is put right.
func (p *tableProbe) newErrors(doc *yamlx.Node, m madeTable, own, other []string) []string {
	before, ok := m.before()
	if !ok || len(own)+len(other) == 0 {
		return own
	}
	was, wasOther := p.check(doc, before)
	if other != nil {
		was = slices.Concat(was, wasOther)
	}
	added, gone := movedLines(was, slices.Concat(own, other))
	switch {
	case gone || len(added) == 0:
		return nil
	case len(own) > 0:
		return own
	}
	return added
}

// write writes doc and the table holding text to be loaded once, and gives
// the request that names them.
func (p *tableProbe) write(doc *yamlx.Node, text []byte) (docReq, error) {
	req := p.req
	req.as, req.Path = req.Path, p.file()
	if p.out = p.out || !req.loads.spend(); p.out {
		return req, errors.New("no load is left")
	}
	body, _ := doc.Canonical()
	return req, errors.Join(disk.Write(filepath.FromSlash(p.table), text), disk.Write(req.Path, body))
}

// check loads doc with the table holding text, and gives the lines of its
// errors that name the table (own) and the others.
func (p *tableProbe) check(doc *yamlx.Node, text []byte) (own, other []string) {
	req, err := p.write(doc, text)
	if err != nil {
		return nil, errorLines(err)
	}
	req.Line = "" // the records are asked on their own (records)
	for _, l := range errorLines(p.s.saveCheck(req)) {
		l = afterFile(strings.TrimSpace(l), req.Path)
		switch {
		case l == "" || errorCount.MatchString(l):
		case errorNamesFile(l, p.table):
			own = append(own, l)
		default:
			other = append(other, l)
		}
	}
	return own, other
}

// words are errors as the document's own: the table by the name the document
// gives it, no file of the check's.
func (p *tableProbe) words(ls []string) []string {
	var out []string
	for _, l := range ls {
		out = append(out, replacePath(replacePath(l, p.table, p.named), p.file(), p.req.Path))
	}
	return out
}

// slashed is a path or text for comparing: Windows reads either slash and
// any case.
func slashed(text string) string { return strings.ToLower(strings.ReplaceAll(text, "\\", "/")) }

// afterFile is an error's text without the file at path it starts with.
func afterFile(text, path string) string {
	if n := len(path) + 2; len(text) >= n && slashed(text[:n]) == slashed(path)+": " {
		return text[n:]
	}
	return text
}

// replacePath is text with the file at path called name, whichever slashes
// text has it in.
func replacePath(text, path, name string) string {
	var out strings.Builder
	for {
		i := strings.Index(slashed(text), slashed(path))
		if i < 0 || path == "" || len(slashed(text)) != len(text) {
			return out.String() + text
		}
		out.WriteString(text[:i] + name)
		text = text[i+len(path):]
	}
}

// tablePart is a part of a document's tree that can be left out.
type tablePart struct {
	in *yamlx.Node
	at int
}

// take leaves the part out; put has it back.
func (c tablePart) take() (put func()) {
	was := *c.in
	if c.in.Kind == yamlx.MapNode {
		c.in.Delete(c.in.Keys[c.at])
	} else {
		c.in.Items = slices.Delete(slices.Clone(c.in.Items), c.at, c.at+1)
	}
	return func() { *c.in = was }
}

// cuts are what can be left out of doc, none naming the table: every part an
// error names (by its whole key, or by a file it reads) together, then the
// parts those are in, step by step outward (named); and the outermost parts
// one by one, those it names by their own key first (rest). Beside the table's own name only one an error
// names is cut: the others can say how the table is read (columns,
// rate_basis).
func (p *tableProbe) cuts(doc *yamlx.Node, other []string) (named, rest [][]tablePart) {
	names := func(n *yamlx.Node) (yes bool) {
		eachText(n, func(x *yamlx.Node) { yes = yes || x.Str == p.table })
		return yes
	}
	lines := make([]string, len(other))
	for i, l := range other {
		lines[i] = itemNameSaid.ReplaceAllString(l, "]")
	}
	inError := func(key string, c *yamlx.Node) bool {
		return slices.ContainsFunc(lines, func(l string) (yes bool) {
			eachText(c, func(x *yamlx.Node) {
				yes = yes || tableDocFile.MatchString(x.Str) && strings.Contains(slashed(l), slashed(x.Str))
			})
			return yes || strings.Contains(l, key)
		})
	}
	type spot struct {
		part tablePart
		node *yamlx.Node
		key  string
		up   *spot // nil for one on the way to the table
	}
	var said []*spot
	var hinted [][]tablePart  // of rest, those an error names by their own key alone
	inner := map[*spot]bool{} // holds one said
	level := []*spot{{node: doc}}
	onWay := map[*spot]bool{level[0]: true}
	for len(level) > 0 {
		var next []*spot
		for _, a := range level {
			n, children := a.node, a.node.Items
			if n.Kind == yamlx.MapNode {
				children = n.Values
			}
			beside := onWay[a] && slices.ContainsFunc(children, func(c *yamlx.Node) bool { return c.Kind == yamlx.ScalarNode && names(c) })
			for i, c := range children {
				x := &spot{part: tablePart{n, i}, node: c, key: a.key + "[" + strconv.Itoa(i) + "]"}
				if n.Kind == yamlx.MapNode {
					x.key = strings.TrimPrefix(a.key+"."+n.Keys[i], ".")
				}
				next = append(next, x)
				if onWay[a] && names(c) {
					onWay[x] = true
					continue
				}
				if !onWay[a] {
					x.up = a
				}
				if inError(x.key, c) {
					said = append(said, x)
					inner[a] = true
				}
				if !onWay[a] {
					continue
				}
				if hint := n.Kind == yamlx.MapNode && inError(n.Keys[i], c); hint {
					hinted = append(hinted, []tablePart{x.part})
				} else if !beside {
					rest = append(rest, []tablePart{x.part})
				}
			}
		}
		level = next
	}
	// The innermost, the last first: leaving one out moves those after it.
	said = slices.DeleteFunc(said, func(x *spot) bool { return inner[x] })
	slices.Reverse(said)
	for len(said) > 0 {
		cut := make([]tablePart, len(said))
		var up []*spot
		for i, x := range said {
			cut[i] = x.part
			if x.up != nil && !slices.Contains(up, x.up) {
				up = append(up, x.up)
			}
		}
		named, said = append(named, cut), up
	}
	return named, append(hinted, rest...)
}

// itemNameSaid is a list item's name after its place, in an error's key.
var itemNameSaid = regexp.MustCompile(`\] \([^)]*\)`)

// eachText calls do on every text of a tree.
func eachText(n *yamlx.Node, do func(*yamlx.Node)) {
	if n.Kind == yamlx.ScalarNode && n.IsStr {
		do(n)
	}
	for _, c := range n.Values {
		eachText(c, do)
	}
	for _, c := range n.Items {
		eachText(c, do)
	}
}
