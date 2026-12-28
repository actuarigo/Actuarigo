package gui

// The Sensitivities page lists the run's sensitivities file (runner
// sensitivities.go), and creates, duplicates and removes sensitivities. A
// new sensitivity gets, for each line it changes, an override file in sens/
// next to the sensitivities file that only extends the line's assumptions
// and names itself; the assumption manager then edits it in overrides mode.
// An asset stress (spec 19) is one of: every portfolio (one
// all-portfolios file, sens/all_portfolios_<name>.yaml, merged over each
// selected portfolio's assumptions, edited in overrides mode on the
// portfolio form), chosen portfolios (an override per portfolio extending
// its assumptions, sens/<portfolio>_<name>.yaml), or another strategy (one
// of the model's, or a variant of the projection's: sens/strategy_<name>.yaml
// extending its file, opened on the strategy page). A financials override
// (a NIER stress) is made as before. A
// sensitivity on every line gets one all-lines file, sens/all_<name>.yaml
// (internal/runner alllines.go), which the liability form edits in all-lines
// mode (loadAllLinesDoc); the list's card says what it does on each line
// (sensitivityEffects).

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// sensitivityForm is one sensitivity as the page edits it: absolute paths.
type sensitivityForm struct {
	Name       string            `json:"name"`
	Lines      map[string]string `json:"lines"`
	LineOrder  []string          `json:"line_order"`
	Financials string            `json:"financials"`
	AllLines   string            `json:"all_lines"`
	// The asset pool's changes (spec 18a): each portfolio's override
	// file, in PortfolioOrder; the all-portfolios file; the strategy as
	// written (a model strategy's name, none, or a file relative to the
	// sensitivities file) and StrategyFile, that file resolved.
	Portfolios     map[string]string `json:"portfolios"`
	PortfolioOrder []string          `json:"portfolio_order"`
	AllPortfolios  string            `json:"all_portfolios"`
	Strategy       string            `json:"strategy"`
	StrategyFile   string            `json:"strategy_file"`
}

// formOf is a loaded sensitivity as the page edits it.
func formOf(x runner.Sensitivity) sensitivityForm {
	return sensitivityForm{Name: x.Name, Lines: x.Lines, LineOrder: x.LineOrder, Financials: x.Financials, AllLines: x.AllLines,
		Portfolios: x.Portfolios, PortfolioOrder: x.PortfolioOrder, AllPortfolios: x.AllPortfolios, Strategy: x.Strategy, StrategyFile: x.StrategyFile}
}

// readSensitivityForms are a sensitivities file's sensitivities (none when
// it does not load).
func readSensitivityForms(path string) []sensitivityForm {
	got, err := runner.LoadSensitivities(path)
	if err != nil {
		return nil
	}
	out := make([]sensitivityForm, len(got))
	for i, x := range got {
		out[i] = formOf(x)
	}
	return out
}

type sensLine struct {
	Name        string `json:"name"`
	Product     string `json:"product"`
	Assumptions string `json:"assumptions"` // absolute
}

// sensitivitiesResp is the run's sensitivities file and what a new
// sensitivity can override.
type sensitivitiesResp struct {
	Path          string            `json:"path"` // absolute; "" when the run names none
	Default       string            `json:"default"`
	Exists        bool              `json:"exists"`
	Sensitivities []sensitivityForm `json:"sensitivities"`
	Lines         []sensLine        `json:"lines"`
	Financials    string            `json:"financials"` // the run's, absolute; "" or none when off
	Errors        []string          `json:"errors"`
}

// sensContext reads the run file and its projection: the lines, the run's
// financials and its sensitivities file.
func (s *Server) sensContext() (runner.RunFile, sensitivitiesResp, error) {
	run := s.prefs.RunFile
	resp := sensitivitiesResp{Sensitivities: []sensitivityForm{}, Lines: []sensLine{}, Errors: []string{}}
	rf, err := loadRunFileOrDefault(run)
	if err != nil {
		return rf, resp, err
	}
	dir := filepath.Dir(run)
	resp.Default = filepath.Join(dir, "sensitivities.yaml")
	if rf.Sensitivities != "" {
		resp.Path = resolve(dir, rf.Sensitivities)
	}
	if rf.Financials != "none" {
		resp.Financials = resolve(dir, rf.Financials)
	}
	projPath := resolve(dir, rf.Projection)
	// The lines are those of the file nearest the leaf that lists them: a
	// projection's own file (its dates) extends the model's, which does.
	for _, p := range projectionChain(s.files(), projPath) {
		if s.parsed.top(s.files(), p).hasLines {
			projPath = p
			break
		}
	}
	if lines, err := projectionLines(projPath); err == nil {
		// A projection file of its own extends the model's: its lines
		// are the base's (mergedLines, paths relative to projPath).
		if merged := mergedLines(projPath); merged != nil {
			lines = merged
		}
		for _, l := range lines {
			resp.Lines = append(resp.Lines, sensLine{Name: l.Name, Product: l.Product, Assumptions: resolve(filepath.Dir(projPath), l.Assumptions)})
		}
	} else {
		resp.Errors = append(resp.Errors, "cannot read the projection file "+projPath+": "+uiErr(err))
	}
	return rf, resp, nil
}

// sensitivitiesHeader starts a sensitivities file written by the page.
const sensitivitiesHeader = `# Sensitivities, saved by the Actuarigo GUI. Each names the lines it changes and the
# assumptions file to use for each; an override file extends the line's assumptions and
# changes one thing. Paths are relative to this file.
`

// emitSensitivities writes a sensitivities file, paths relative to it.
func emitSensitivities(path string, list []sensitivityForm) []byte {
	dir := filepath.Dir(path)
	var b bytes.Buffer
	b.WriteString(`# Sensitivities, saved by the Actuarigo GUI. Each names the lines it changes and the
# assumptions file to use for each; an override file extends the line's assumptions and
# changes one thing. Paths are relative to this file.

format_version: 2

sensitivities:
`)
	if len(list) == 0 {
		b.Reset()
		b.WriteString("# Sensitivities, saved by the Actuarigo GUI.\n\nformat_version: 2\n\nsensitivities: []\n")
	}
	for _, x := range list {
		fmt.Fprintf(&b, "  - name: %s\n", yamlString(x.Name))
		if len(x.LineOrder) > 0 {
			b.WriteString("    lines:\n")
			for _, l := range x.LineOrder {
				fmt.Fprintf(&b, "      %s: %s\n", yamlString(l), yamlString(relTo(dir, x.Lines[l])))
			}
		}
		if x.AllLines != "" {
			fmt.Fprintf(&b, "    all_lines: %s\n", yamlString(relTo(dir, x.AllLines)))
		}
		if x.Financials != "" {
			fmt.Fprintf(&b, "    financials: %s\n", yamlString(relTo(dir, x.Financials)))
		}
		if len(x.PortfolioOrder) > 0 {
			b.WriteString("    portfolios:\n")
			for _, p := range x.PortfolioOrder {
				fmt.Fprintf(&b, "      %s: %s\n", yamlString(p), yamlString(relTo(dir, x.Portfolios[p])))
			}
		}
		if x.AllPortfolios != "" {
			fmt.Fprintf(&b, "    all_portfolios: %s\n", yamlString(relTo(dir, x.AllPortfolios)))
		}
		if x.Strategy != "" {
			fmt.Fprintf(&b, "    strategy: %s\n", yamlString(x.Strategy))
		}
	}
	return b.Bytes()
}

// writeSensitivities saves the list and points the run file at it.
func (s *Server) writeSensitivities(path string, list []sensitivityForm) error {
	if err := s.saveSensitivityList(path, list, false); err != nil {
		return err
	}
	return s.pointRunFile(path)
}

// saveSensitivityList publishes the list itself. An action creating a list
// must not replace a file that appeared after it checked the destination.
func (s *Server) saveSensitivityList(path string, list []sensitivityForm, creating bool) error {
	if !filepath.IsAbs(path) {
		return errors.New("internal error: path must be absolute")
	}
	seen := map[string]bool{}
	for _, x := range list {
		if !productName.MatchString(x.Name) {
			return fmt.Errorf("name %q may use only letters, digits, _ and -", x.Name)
		}
		if x.Name == "base" || seen[x.Name] {
			return fmt.Errorf("name %q is already used", x.Name)
		}
		seen[x.Name] = true
	}
	raw := emitSensitivities(path, list)
	if creating {
		return s.files().WriteNew(path, raw)
	}
	if was, exists, err := readDoc(s.files(), path); err == nil && exists {
		raw, _ = patchedOnto(was, raw) // the others keep their text and notes
	}
	return s.files().Write(path, raw)
}

// pointRunFile sets the run file's sensitivities key to path.
func (s *Server) pointRunFile(path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("internal error: path must be absolute")
	}
	run := s.prefs.RunFile
	if !s.files().Exists(run) {
		return nil // no projection: a projection names the file when it is made
	}
	rf, err := loadRunFileOrDefault(run)
	if err != nil {
		return err
	}
	if rel := relTo(filepath.Dir(run), path); rf.Sensitivities != rel {
		rf.Sensitivities = rel
		return s.writeRunFile(run, rf)
	}
	return nil
}

type createSensReq struct {
	Path       string   `json:"path" path:"file"`
	Name       string   `json:"name"`
	Lines      []string `json:"lines"`
	Financials bool     `json:"financials"`
	// AllLines stresses every line: one all-lines file,
	// sens/all_<name>.yaml, holding format_version only (Lines are then
	// ignored).
	AllLines bool `json:"all_lines,omitempty"`
	// The asset pool (spec 19): AllPortfolios, one all-portfolios file
	// over every selected portfolio, sens/all_portfolios_<name>.yaml;
	// Portfolios, an override per portfolio named extending its
	// assumptions, sens/<portfolio>_<name>.yaml; Strategy, one of the
	// model's strategies, or with StrategyVariant a file extending the
	// projection's strategy, sens/strategy_<name>.yaml.
	AllPortfolios   bool     `json:"all_portfolios,omitempty"`
	Portfolios      []string `json:"portfolios,omitempty"`
	Strategy        string   `json:"strategy,omitempty"`
	StrategyVariant bool     `json:"strategy_variant,omitempty"`
	// From duplicates another sensitivity: its override files are copied
	// (Lines and Financials are then ignored).
	From string `json:"from,omitempty"`
}

// sensitivityCopies plans the files for a single new or duplicated
// sensitivity. Each reference gets its own reserved path, before anything
// is written, even when two overrides suggested the same name.
type sensitivityCopies struct {
	files Files
	// dir is the folder every planned file is directly in (the list's
	// sens/): a name from the model that would put one elsewhere is
	// refused.
	dir      string
	reserved []string
	writes   []struct{ path, body string }
	err      error
}

func (c *sensitivityCopies) stage(path, body string) string {
	if c.err != nil {
		return ""
	}
	if c.dir != "" && filepath.Dir(filepath.Clean(path)) != filepath.Clean(c.dir) {
		c.err = fmt.Errorf("a product or portfolio name can't name a file in the folder %s: give it a name of letters, digits, _ and - only", filepath.Base(c.dir))
		return ""
	}
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	candidate := path
	for i := 2; ; i++ {
		err := checkDestination(c.files, candidate, c.reserved...)
		if errors.Is(err, fs.ErrExist) {
			// Removed sensitivities leave files behind. Keep taking the
			// next free name for these generated destinations.
			candidate = fmt.Sprintf("%s_%d%s", stem, i, ext)
			continue
		}
		if err != nil {
			c.err = err
			return ""
		}
		c.reserved = append(c.reserved, candidate)
		c.writes = append(c.writes, struct{ path, body string }{candidate, body})
		return candidate
	}
}

func (c *sensitivityCopies) copy(src, dst string, pathKeys []string, basisName string) string {
	if c.err != nil {
		return ""
	}
	body, err := rebaseCopy(c.files, src, dst, pathKeys)
	if err != nil {
		c.err = err
		return ""
	}
	if basisName != "" {
		body = replaceTopKey(body, "basis_name", yamlString(basisName))
	}
	return c.stage(dst, body)
}

// createSensitivity adds a sensitivity: for each line it changes, a new
// override file sens/<line>_<name>.yaml that extends the line's
// assumptions and gives only its basis_name (sens/financials_<name>.yaml
// for the financials, with sens/assets_<name>.yaml for an asset stress).
// Duplicating copies the other sensitivity's files.
func (s *Server) createSensitivity(r *http.Request) (any, error) {
	req, err := decode[createSensReq](r)
	if err != nil {
		return nil, err
	}
	_, ctx, err := s.sensContext()
	if err != nil {
		return failed(err), nil
	}
	if req.Path == "" {
		req.Path = ctx.Default
	}
	files := s.files()
	var list []sensitivityForm
	creatingList := false
	if _, err := files.Stat(req.Path); err == nil {
		got, err := runner.LoadSensitivities(req.Path)
		if err != nil {
			return failed(fmt.Errorf("fix %s first: %w", filepath.Base(req.Path), err)), nil
		}
		for _, x := range got {
			list = append(list, formOf(x))
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return failed(err), nil
	} else {
		creatingList = true
		if err := checkDestination(files, req.Path); err != nil {
			return failed(err), nil
		}
	}
	switch {
	case !productName.MatchString(req.Name):
		return failed(fmt.Errorf("name %q may use only letters, digits, _ and -", req.Name)), nil
	case strings.EqualFold(req.Name, "base") || slices.ContainsFunc(list, func(x sensitivityForm) bool { return strings.EqualFold(x.Name, req.Name) }):
		return failed(fmt.Errorf("name %q is already used", req.Name)), nil
	}
	listDir := filepath.Dir(req.Path)
	sensDir := filepath.Join(listDir, "sens")
	add := sensitivityForm{Name: req.Name, Lines: map[string]string{}}
	copies := sensitivityCopies{files: files, dir: sensDir, reserved: []string{req.Path}}
	for p := range namedByOthers(list, "") {
		copies.reserved = append(copies.reserved, p)
	}
	if req.From != "" {
		i := slices.IndexFunc(list, func(x sensitivityForm) bool { return x.Name == req.From })
		if i < 0 {
			return failed(fmt.Errorf("no sensitivity %q to duplicate", req.From)), nil
		}
		from := list[i]
		for _, l := range from.LineOrder {
			p := filepath.Join(sensDir, l+"_"+req.Name+".yaml")
			add.Lines[l] = copies.copy(from.Lines[l], p, assumptions.PathKeys, l+" "+req.Name)
			add.LineOrder = append(add.LineOrder, l)
		}
		if from.AllLines != "" {
			p := filepath.Join(sensDir, "all_"+req.Name+".yaml")
			add.AllLines = copies.copy(from.AllLines, p, assumptions.PathKeys, "")
		}
		if from.Financials != "" {
			p := filepath.Join(sensDir, "financials_"+req.Name+".yaml")
			add.Financials = copies.copy(from.Financials, p, nil, "")
		}
		if len(from.PortfolioOrder) > 0 {
			add.Portfolios = map[string]string{}
		}
		for _, pf := range from.PortfolioOrder {
			p := filepath.Join(sensDir, pf+"_"+req.Name+".yaml")
			add.Portfolios[pf] = copies.copy(from.Portfolios[pf], p, assets.PortfolioPathKeys, "")
			add.PortfolioOrder = append(add.PortfolioOrder, pf)
		}
		if from.AllPortfolios != "" {
			p := filepath.Join(sensDir, "all_portfolios_"+req.Name+".yaml")
			add.AllPortfolios = copies.copy(from.AllPortfolios, p, assets.PortfolioPathKeys, "")
		}
		add.Strategy = from.Strategy
		if from.Strategy != "" && !s.modelStrategy(from.Strategy) {
			p := filepath.Join(sensDir, "strategy_"+req.Name+".yaml")
			add.StrategyFile = copies.copy(from.StrategyFile, p, assets.StrategyPathKeys, "")
			add.Strategy = relTo(listDir, add.StrategyFile)
		}
	} else {
		if req.AllLines {
			req.Lines = nil
		}
		// The projection's own strategy is the base's: no strategy key.
		if cur := s.runStrategy(); req.Strategy != "" && (strings.EqualFold(req.Strategy, cur) || cur == "" && strings.EqualFold(req.Strategy, "none")) {
			req.Strategy = ""
		}
		assetStress := req.AllPortfolios || len(req.Portfolios) > 0 || req.Strategy != "" || req.StrategyVariant
		if len(req.Lines) == 0 && !req.Financials && !req.AllLines && !assetStress {
			// Nothing ticked (SN3b §3.4): it changes nothing yet. The loader
			// takes no sensitivity without a file, so it gets an
			// every-product file holding nothing, which runs as the base.
			req.AllLines = true
		}
		if assetStress {
			if err := s.stageAssetStress(req, sensDir, &add, copies.stage); err != nil {
				return map[string]any{"ok": false, "errors": uiTexts(err), "link": "#/assets/portfolios"}, nil
			}
		}
		if req.AllLines {
			p, body := allLinesFile(sensDir, req.Name)
			add.AllLines = copies.stage(p, body)
		}
		for _, name := range req.Lines {
			p, body, err := lineFile(ctx, sensDir, req.Name, name)
			if err != nil {
				return failed(err), nil
			}
			add.Lines[name], add.LineOrder = copies.stage(p, body), append(add.LineOrder, name)
		}
		if req.Financials {
			if ctx.Financials == "" {
				return failed(errors.New("this projection has no financial statements to change: choose a statements file under Statements, with Advanced on, on the projection's page")), nil
			}
			p := filepath.Join(sensDir, "financials_"+req.Name+".yaml")
			body := fmt.Sprintf("# Sensitivity %s on the financials: extends the run's; add only what it changes.\n\nformat_version: 2\n\n%s: %s\n",
				req.Name, yamlx.ExtendsKey, yamlString(relTo(sensDir, ctx.Financials)))
			add.Financials = copies.stage(p, body)
		}
	}
	if copies.err != nil {
		return failed(copies.err), nil
	}
	var made []string
	defer func() {
		for _, p := range made {
			files.Remove(p)
		}
	}()
	for _, f := range copies.writes {
		if err := files.WriteNew(f.path, []byte(f.body)); err != nil {
			return failed(err), nil
		}
		made = append(made, f.path)
	}
	if err := s.saveSensitivityList(req.Path, append(list, add), creatingList); err != nil {
		return failed(err), nil
	}
	made = nil // the saved list now references the copies
	if err := s.pointRunFile(req.Path); err != nil {
		return failed(err), nil
	}
	return map[string]any{"ok": true, "errors": []string{}, "path": req.Path, "sensitivity": add}, nil
}

// allLinesBody is a new every-product file of sensitivity name: format
// version only (it changes nothing yet).
func allLinesBody(name string) string {
	return fmt.Sprintf("# Sensitivity %s on every product: merged over each product's assumptions; add only what it changes.\n# A product that does not take a value is left alone. Paths are relative to this file.\n\nformat_version: 2\n", name)
}

// allLinesFile is a new every-product file of sensitivity name in
// sensDir: its path and text.
func allLinesFile(sensDir, name string) (string, string) {
	return filepath.Join(sensDir, "all_"+name+".yaml"), allLinesBody(name)
}

// lineFile is a new override file of sensitivity name on line (one of
// the run's, ctx) in sensDir, extending the line's assumptions: its path
// and text.
func lineFile(ctx sensitivitiesResp, sensDir, name, line string) (string, string, error) {
	i := slices.IndexFunc(ctx.Lines, func(l sensLine) bool { return l.Name == line })
	if i < 0 {
		return "", "", fmt.Errorf("the model has no product %s", line)
	}
	return filepath.Join(sensDir, line+"_"+name+".yaml"), fmt.Sprintf("# Sensitivity %s on product %s: based on the product's assumptions; add only what it changes.\n\nformat_version: 2\n\n%s: %s\nbasis_name: %s\n",
		name, line, yamlx.ExtendsKey, yamlString(relTo(sensDir, ctx.Lines[i].Assumptions)), yamlString(line+" "+name)), nil
}

// sensitivityEffects answers what each sensitivity with an all-lines file
// does on the run's lines (runner.AllLinesEffects), by name: the lines it
// is not applied to and why, and the values of a line's own it replaces.
// GET /api/sensitivities/effects?path=<the sensitivities file>.
func (s *Server) sensitivityEffects(r *http.Request) (any, error) {
	_, ctx, err := s.sensContext()
	if err != nil {
		return nil, err
	}
	path := r.URL.Query().Get("path")
	if path == "" {
		path = ctx.Path
	}
	out := map[string]any{}
	if _, err := disk.Stat(path); err != nil {
		return out, nil
	}
	list, err := runner.LoadSensitivities(path)
	if err != nil {
		return nil, err
	}
	var lines []projection.Line
	for _, l := range ctx.Lines {
		lines = append(lines, projection.Line{Name: l.Name, Product: l.Product, Assumptions: l.Assumptions})
	}
	for _, x := range list {
		if x.AllLines == "" {
			continue
		}
		e, err := runner.AllLinesEffects(x.AllLines, lines, x.Lines)
		if err != nil {
			out[x.Name] = map[string]any{"effects": []effectWords{}, "errors": uiTexts(err)}
			continue
		}
		words := make([]effectWords, len(e))
		for i := range e {
			words[i] = effectSentences(e[i])
		}
		still := []string{} // one line an input
		for k, text := range notChanged(e) {
			still = append(still, inputLabel(k)+": "+text)
		}
		slices.Sort(still)
		out[x.Name] = map[string]any{"effects": words, "not_changed": still, "errors": []string{}}
	}
	return out, nil
}

// replaceTopKey sets a top-level scalar key's value in YAML text, adding
// the key when the text has none.
func replaceTopKey(text, key, value string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, key+":") {
			lines[i] = key + ": " + value
			return strings.Join(lines, "\n")
		}
	}
	return strings.TrimRight(text, "\n") + "\n" + key + ": " + value + "\n"
}

// runStrategy is the strategy the projection runs ("" for none).
func (s *Server) runStrategy() string {
	rf, err := loadRunFileOrDefault(s.prefs.RunFile)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(rf.Strategy)
}

// errNoPortfolio is the answer to an asset stress on a model with no asset
// portfolio.
var errNoPortfolio = errors.New("this model has no asset portfolios to change: set one up on Assets")

// modelStrategy reports whether a sensitivity's strategy names one of the
// model's strategies (or none), not a file.
func (s *Server) modelStrategy(name string) bool {
	if strings.EqualFold(name, "none") {
		return true
	}
	_, ss, err := modelAssets(s.files(), s.modelPath())
	return err == nil && slices.ContainsFunc(ss, func(x strategyForm) bool { return x.Name == name })
}

// assetStress fills a new sensitivity's asset changes and gives the files
// to write ({path, body}).
func (s *Server) assetStress(req createSensReq, sensDir string, add *sensitivityForm) ([][2]string, error) {
	var out [][2]string
	err := s.stageAssetStress(req, sensDir, add, func(path, body string) string {
		out = append(out, [2]string{path, body})
		return path
	})
	return out, err
}

// stageAssetStress assigns each new file's path after staging it.
func (s *Server) stageAssetStress(req createSensReq, sensDir string, add *sensitivityForm, stage func(path, body string) string) error {
	model := s.modelPath()
	if model == "" {
		return errNoModel
	}
	ps, ss, err := modelAssets(s.files(), model)
	if err != nil {
		return err
	}
	if len(ps) == 0 {
		return errNoPortfolio
	}
	dir := filepath.Dir(model)
	v := upgrade.Current(upgrade.KindPortfolio)
	if req.AllPortfolios {
		p := filepath.Join(sensDir, "all_portfolios_"+req.Name+".yaml")
		body := fmt.Sprintf("# Sensitivity %s on every portfolio: merged over each selected portfolio's assumptions; add only\n# what it changes ({times: 1.5} on defaults.rate scales each portfolio's own).\n\nformat_version: %d\n", req.Name, v)
		add.AllPortfolios = stage(p, body)
	}
	for _, name := range req.Portfolios {
		i := slices.IndexFunc(ps, func(p portfolioForm) bool { return p.Name == name })
		if i < 0 || ps[i].Assumptions == "" {
			return fmt.Errorf("no portfolio %q with an assumptions file in the model", name)
		}
		p := filepath.Join(sensDir, name+"_"+req.Name+".yaml")
		body := fmt.Sprintf("# Sensitivity %s on portfolio %s: extends its assumptions; add only what it changes.\n\nformat_version: %d\n%s: %s\n",
			req.Name, name, v, yamlx.ExtendsKey, yamlString(relTo(sensDir, resolve(dir, ps[i].Assumptions))))
		if add.Portfolios == nil {
			add.Portfolios = map[string]string{}
		}
		add.Portfolios[name], add.PortfolioOrder = stage(p, body), append(add.PortfolioOrder, name)
	}
	switch {
	case req.StrategyVariant:
		rf, err := loadRunFileOrDefault(s.prefs.RunFile)
		if err != nil {
			return err
		}
		cur := strings.TrimSpace(rf.Strategy)
		i := slices.IndexFunc(ss, func(x strategyForm) bool { return x.Name == cur })
		if i < 0 {
			return errors.New("this projection runs no strategy to vary: choose one on Projections › Settings, or choose another strategy")
		}
		p := filepath.Join(sensDir, "strategy_"+req.Name+".yaml")
		body := fmt.Sprintf("# Sensitivity %s: strategy %s with the changes below.\n\nformat_version: %d\n%s: %s\n",
			req.Name, cur, upgrade.Current(upgrade.KindStrategy), yamlx.ExtendsKey, yamlString(relTo(sensDir, resolve(dir, ss[i].File))))
		add.StrategyFile = stage(p, body)
		add.Strategy = relTo(filepath.Dir(req.Path), add.StrategyFile)
	case req.Strategy != "":
		if !s.modelStrategy(req.Strategy) {
			return fmt.Errorf("the model has no strategy %s", req.Strategy)
		}
		add.Strategy = req.Strategy
	}
	return nil
}
