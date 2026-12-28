package gui

import (
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// fileRead is a named use of a file, either direct or through its bases.
type fileRead struct {
	user     removeUser
	path     string
	inherits bool
}

// fileUsers finds the named readers of its targets, in encounter order.
// Each caller supplies the relevant file references and the chain
// reader for that kind of file. Direct and inherited uses share the same
// comparison, including distinct paths that actually refer to the same file.
func fileUsers(files Files, reads []fileRead, chain func(string) []string, targets ...string) []removeUser {
	isTarget := func(path string) bool {
		return slices.ContainsFunc(targets, func(target string) bool {
			return target != "" && target != "none" && yamlx.SamePath(files.Stat, path, target)
		})
	}
	var users []removeUser
	seen := map[removeUser]bool{}
	for _, read := range reads {
		if read.path == "" || read.path == "none" || seen[read.user] {
			continue
		}
		if isTarget(read.path) || read.inherits && chain != nil && slices.ContainsFunc(chain(read.path), isTarget) {
			users = append(users, read.user)
			seen[read.user] = true
		}
	}
	return users
}

type lineFileSet struct {
	path          string
	projection    string // empty for the editable model's lines
	lines         []lineForm
	sensitivities []string
}

type projectionFileRead struct {
	run, settings, sensitivities string
}

// projectionFileReads is the local run-file inventory before it is narrowed
// to the rows displayed for one model on Home. The dependency check must
// also see valid run files whose projection key is quoted or in a flow map.
func projectionFileReads(files Files, model string) []projectionFileRead {
	var reads []projectionFileRead
	if model != "" {
		for _, run := range runFileCandidates(files, model) {
			if rf, ok := readDependencyRunFile(files, run); ok {
				dir := filepath.Dir(run)
				reads = append(reads, projectionFileRead{run, resolve(dir, rf.Projection), resolve(dir, rf.Sensitivities)})
			}
		}
	}
	return reads
}

func readDependencyRunFile(files Files, path string) (runner.RunFile, bool) {
	var rf runner.RunFile
	r, err := files.Open(path)
	if err != nil {
		return rf, false
	}
	defer r.Close()
	raw, err := io.ReadAll(io.LimitReader(r, yamlx.MaxYAMLBytes+1))
	if err != nil || yamlx.CheckYAML(raw, path) != nil {
		return rf, false
	}
	_, err = yamlx.Parse(raw, path, &rf)
	return rf, err == nil && strings.TrimSpace(rf.Projection) != ""
}

// lineFileSets includes the editable model and any projection of it with
// a hand-written replacement of its product list. A list replaces the
// inherited list whole, so only the nearest list to a run is effective.
func (s *Server) lineFileSets(model string, lines []lineForm) []lineFileSet {
	sets := []lineFileSet{{path: model, lines: lines}}
	files := s.files()
	byPath := map[string]int{model: 0}
	for _, run := range projectionFileReads(files, model) {
		chain := projectionChainOf(&s.parsed, files, run.settings)
		i := slices.IndexFunc(chain, func(path string) bool { return yamlx.SamePath(files.Stat, path, model) })
		if i < 0 {
			continue
		}
		// Relative paths in the model are interpreted from the path the
		// run reads, including when it is an alias in a different folder.
		path := model
		if filepath.Dir(chain[i]) != filepath.Dir(model) {
			path = chain[i]
		}
		for _, base := range chain[:i] {
			if s.parsed.top(files, base).hasLines {
				path = base
				break
			}
		}
		j, known := byPath[path]
		if !known {
			b, err := files.Read(path)
			if err != nil {
				continue
			}
			ls, err := linesOf(b)
			if err != nil {
				continue
			}
			j = len(sets)
			byPath[path] = j
			sets = append(sets, lineFileSet{path: path, projection: projectionNameOf(run.run), lines: ls})
		}
		set := &sets[j]
		if f := run.sensitivities; f != "" && f != "none" && !slices.Contains(set.sensitivities, f) {
			set.sensitivities = append(set.sensitivities, f)
		}
	}
	return sets
}

const salesMixUser = "sales_mix"

func (set lineFileSet) user(line, kind string) removeUser {
	if set.projection != "" {
		return removeUser{Name: set.projection, Kind: "projection"}
	}
	return removeUser{Name: line, Kind: kind}
}

type salesPlanFile struct {
	line *lineForm
	path string
}

// salesPlanFiles are the model's plans, including the replacements a
// sensitivity can set on a new-sales line.
func (set lineFileSet) salesPlanFiles(cache map[string][]runner.Sensitivity) []salesPlanFile {
	var plans []salesPlanFile
	for i := range set.lines {
		l := &set.lines[i]
		if plan := strings.TrimSpace(l.NewBusiness); plan != "" && plan != "none" {
			plans = append(plans, salesPlanFile{l, resolve(filepath.Dir(set.path), plan)})
		}
	}
	for _, path := range set.sensitivities {
		list, known := cache[path]
		if !known {
			list, _ = runner.LoadSensitivities(path)
			cache[path] = list
		}
		for _, sens := range list {
			for _, line := range sens.LineOrder {
				if p := sens.Plans[line]; p != "" && p != "none" {
					if i := slices.IndexFunc(set.lines, func(l lineForm) bool { return l.Name == line && l.salesOnly() }); i >= 0 {
						plans = append(plans, salesPlanFile{&set.lines[i], p})
					}
				}
			}
		}
	}
	return plans
}

// inforceFormatUsers includes both a line's layout and the format of its
// sales cells. Keep these as different uses even if they are on the same
// line: reattaching in-force data must not replace a sales mix's format.
func (s *Server) inforceFormatUsers(model string, lines []lineForm, path string) []removeUser {
	var reads []fileRead
	plans := map[string]salesPlanRead{}
	sens := map[string][]runner.Sensitivity{}
	for _, set := range s.lineFileSets(model, lines) {
		dir := filepath.Dir(set.path)
		layoutFor := func(l lineForm) string { return resolve(dir, strings.TrimSpace(l.InforceLayout)) }
		for _, l := range set.lines {
			reads = append(reads, fileRead{user: set.user(l.Name, "line"), path: layoutFor(l)})
		}
		for _, sale := range set.salesPlanFiles(sens) {
			plan := readSalesPlan(plans, sale.path)
			cellsLayout := plan.layout
			if plan.lineLayout || plan.parentLayout && sale.line.NewSalesOf != "" {
				// The model's layout is the default format for CSV cells,
				// or the way a linked mix reads its parent's records.
				cellsLayout = layoutFor(*sale.line)
			}
			reads = append(reads, fileRead{user: set.user(sale.line.Name, salesMixUser), path: cellsLayout})
		}
	}
	return fileUsers(s.files(), reads, nil, path)
}

type salesPlanRead struct {
	cells, layout string
	lineLayout    bool // tabular cells without a layout of their own
	parentLayout  bool // inline or standard cells can inherit values from parent records
}

// readSalesPlan takes the plan's effective paths from the runner's plan
// reader, which rebases paths to the child over an extends chain.
func readSalesPlan(cache map[string]salesPlanRead, path string) (read salesPlanRead) {
	if path == "" || path == "none" {
		return read
	}
	if read, ok := cache[path]; ok {
		return read
	}
	defer func() { cache[path] = read }()
	p, err := runner.ReadPlanParts(path)
	if err != nil {
		return read
	}
	if cells := strings.TrimSpace(p.Cells); p.Mix != nil || cells == "" {
		read.parentLayout = true
		return read
	} else {
		read.cells = yamlx.Rel(path, cells)
	}
	if ref := strings.TrimSpace(p.CellsLayout); layout.Builtin(ref) {
		read.parentLayout = ref == projection.BuiltinStandardLayout
	} else {
		read.layout = yamlx.Rel(path, ref)
		read.lineLayout = ref == ""
	}
	return read
}

// salesMixUsers names the other lines that would see a mix edit. A child
// with its own cells does not share its base plan's table, even if it
// still inherits the sales schedule. The editing line is passed as except.
func (s *Server) salesMixUsers(model string, lines []lineForm, path, except string) []string {
	var users []string
	seen := map[string]bool{except: true}
	plans := map[string]salesPlanRead{}
	sens := map[string][]runner.Sensitivity{}
	cells := readSalesPlan(plans, path).cells
	resolved := map[string]string{}
	canonical := func(p string) string {
		if _, ok := resolved[p]; !ok {
			resolved[p] = salesWritePath(p)
		}
		return resolved[p]
	}
	same := func(a, b string) bool {
		return a != "" && b != "" && sameSalesDestination(s.files(), canonical(a), canonical(b))
	}
	for _, set := range s.lineFileSets(model, lines) {
		for _, sale := range set.salesPlanFiles(sens) {
			name := sale.line.Name
			if seen[name] {
				continue
			}
			theirCells := readSalesPlan(plans, sale.path).cells
			if same(theirCells, cells) || cells == "" && theirCells == "" && (same(sale.path, path) || readsInlineMix(sale.path, path, same)) {
				users = append(users, name)
				seen[name] = true
			}
		}
	}
	return users
}

// sameSalesDestination compares writable directory entries, with symbolic
// paths already resolved. Different hard-link names are not the same
// destination. Different spellings can name one entry on a disk that
// ignores letter case.
func sameSalesDestination(files Files, a, b string) bool {
	if a == b {
		return true
	}
	if !strings.EqualFold(filepath.Base(a), filepath.Base(b)) ||
		!yamlx.SamePath(files.Stat, filepath.Dir(a), filepath.Dir(b)) || !yamlx.SamePath(files.Stat, a, b) {
		return false
	}
	entries, err := files.ReadDir(filepath.Dir(a))
	if err != nil {
		return false
	}
	matches := 0
	for _, e := range entries {
		if strings.EqualFold(e.Name(), filepath.Base(a)) {
			matches++
		}
	}
	return matches == 1
}

// readsInlineMix reports whether a descendant reads inline mix values at
// or above the edited plan in its chain. The values in a fully overridden
// mix come from the descendant's side of that boundary instead.
func readsInlineMix(descendant, edited string, same func(string, string) bool) bool {
	doc, chain, _, err := yamlx.LoadMerged(descendant, runner.PlanPathKeys())
	if err != nil {
		return false
	}
	i := slices.IndexFunc(chain, func(path string) bool { return same(path, edited) })
	if i < 0 {
		return false
	}
	var inherited func(*yamlx.Node) bool
	inherited = func(n *yamlx.Node) bool {
		if n == nil {
			return false
		}
		if n.Kind == yamlx.MapNode && len(n.Values) != 0 {
			return slices.ContainsFunc(n.Values, inherited)
		}
		return slices.ContainsFunc(chain[i:], func(path string) bool { return same(n.File, path) })
	}
	return inherited(doc.Get("mix"))
}

// inheritedDealUsers names the treaties a deal deletion would break.
// The writable model's direct assignments are unlinked by the deletion
// itself, so only those same references are exempt from the lookup.
func (s *Server) inheritedDealUsers(model, path string) ([]string, error) {
	lines, err := s.parsed.projectionLines(model)
	if err != nil {
		return nil, err
	}
	var reads []fileRead
	for _, set := range s.lineFileSets(model, lines) {
		for _, l := range set.lines {
			for _, p := range treatyPaths(l.Reinsurance) {
				p := resolve(filepath.Dir(set.path), p)
				if set.projection == "" && p == path {
					continue
				}
				reads = append(reads, fileRead{removeUser{Name: filepath.Base(p), Kind: "treaty"}, p, true})
			}
		}
	}
	return fileUserNames(fileUsers(s.files(), reads, s.inputExtendsChain, path)), nil
}

func (s *Server) inputExtendsChain(path string) []string { return extendsChain(&s.parsed, path) }

func fileUserNames(users []removeUser) []string {
	var names []string
	for _, u := range users {
		names = append(names, u.Name)
	}
	return names
}

// projectionSettingsShared reports whether a different run still reads
// this projection's settings, as its own file or anywhere in its bases.
func (s *Server) projectionSettingsShared(list projectionsResp, p *projectionRow) bool {
	var reads []fileRead
	seen := map[string]bool{p.RunFile: true}
	for _, q := range list.Projections {
		if q.RunFile != p.RunFile {
			reads = append(reads, fileRead{removeUser{Name: q.Name, Kind: "projection"}, q.ProjectionFile, true})
			seen[q.RunFile] = true
		}
	}
	files := s.files()
	// A run can use the settings through an alias even when Home did not
	// list it as a projection of this model.
	for _, q := range projectionFileReads(files, list.Model) {
		if !seen[q.run] {
			reads = append(reads, fileRead{removeUser{Name: projectionNameOf(q.run), Kind: "projection"}, q.settings, true})
		}
	}
	chain := func(path string) []string { return projectionChainOf(&s.parsed, files, path) }
	return len(fileUsers(files, reads, chain, p.ProjectionFile)) > 0
}
