package upgrade

// The asset files' cross-file step (format version 3): a financials file
// naming a legacy asset file (assets:) is split into the model's files. For
// each legacy asset file L, named N after the file (LegacyName), it
//
//   - writes assets/N_assumptions.yaml (the portfolio's: ratings and
//     defaults.method), assets/N_class_assumptions.yaml (its one asset
//     class's, AC1: investment_expense, defaults.rate with
//     defaults.by_rating as rules by rating, the default scalars and
//     require_scenario_cashflows) and strategies/N.yaml (the
//     strategy block's keys at the top level, templates, spreads, cash,
//     trading costs, realized gains, and bought_assets from L's expense and
//     defaults), beside the model;
//   - adds N to the model's asset_portfolios (one class N: L's holdings and
//     external cash flows through the built-in legacy layouts,
//     builtin:legacy_holdings and builtin:legacy_external_cashflows) and
//     asset_strategies;
//   - sets portfolios: [N] and strategy: N in every run file over the model
//     using that financials;
//   - moves opening_assets into the financials and removes assets:;
//   - rewrites a sensitivity's financials override that names another
//     legacy asset file on the same holdings as portfolios: and strategy:
//     overrides (a sensitivity file's portfolio override extends N's
//     assumptions).
//
// It works on the text (yamlx), not through the assets loader: the entries
// it copies keep their comments where they are written one key a line, and
// a block written on one line ({...}) is written again in flow style. A
// legacy file that still names interest_scenarios or scenario is refused:
// actuarigo upgrade-scenarios moves them first. L itself is never written:
// the legacy kind is retired.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Built-in layouts of the legacy files (the assets package's reserved
// names).
const (
	builtinLegacyHoldings  = "builtin:legacy_holdings"
	builtinLegacyCashflows = "builtin:legacy_external_cashflows"
)

// LegacyName is a name from a file's: its name without the extension, any
// character other than a letter, digit, _ or - replaced by _. A legacy
// asset file becomes the portfolio named after its holdings file (as the
// legacy path names its implicit portfolio, assets.LegacyPortfolioName,
// which the outputs carry) and the strategy named after itself.
func LegacyName(path string) string {
	base := filepath.Base(path)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	return strings.Map(func(r rune) rune {
		if r == '_' || r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return '_'
	}, base)
}

// HasLegacyAssets reports whether a financials file's text names a legacy
// asset file (a top-level assets: key), so that only the cross-file step
// upgrades it.
func HasLegacyAssets(raw []byte) bool {
	doc, err := yamlx.ParseText(raw, "")
	return err == nil && doc.Kind == yamlx.MapNode && doc.Get("assets") != nil
}

// ModelAssets is a model whose financials name legacy asset files, and the
// files the step rewrites with it (absolute or relative paths).
type ModelAssets struct {
	Model string
	// Financials are the financials files over the model; those naming a
	// legacy asset file are moved.
	Financials []string
	// Runs are run files over the model: each one whose financials is
	// moved gets portfolios: and strategy:, and its sensitivities file's
	// financials overrides are rewritten.
	Runs []string
	// Pending is the text files will have once an earlier step is written
	// (absolute path to text: a preview's scenario move), read in place of
	// the file on disk.
	Pending map[string][]byte
}

// legacyFile is a legacy asset file as text.
type legacyFile struct {
	path string
	raw  []byte
	doc  *yamlx.Node
	// name is the strategy's (the file's), portfolio the portfolio's (the
	// holdings file's); shared: another legacy file of the model has the
	// same portfolio.
	name, portfolio string
	shared          bool
}

// sameAt reports whether two legacy files name the same file at a key (or
// neither names one).
func sameAt(a, b *legacyFile, key string) bool {
	x, y := a.doc.At(key), b.doc.At(key)
	if x == nil || y == nil {
		return x == y
	}
	return x.IsStr && y.IsStr && yamlx.Rel(a.path, x.Str) == yamlx.Rel(b.path, y.Str)
}

func readLegacy(path string, raw []byte) (*legacyFile, error) {
	doc, err := yamlx.ParseText(raw, path)
	if err != nil {
		return nil, err
	}
	if doc.Kind != yamlx.MapNode {
		return nil, fmt.Errorf("%s: not a map of keys", path)
	}
	for _, k := range []string{"interest_scenarios", "scenario"} {
		if doc.Get(k) != nil {
			return nil, fmt.Errorf("%s still names %s: run actuarigo upgrade-scenarios on the projection first (it moves the scenario keys into the projection), then upgrade again", path, k)
		}
	}
	inforce := doc.Get("inforce")
	if inforce == nil || !inforce.IsStr || strings.TrimSpace(inforce.Str) == "" {
		return nil, fmt.Errorf("%s has no inforce", path)
	}
	return &legacyFile{path: path, raw: raw, doc: doc, name: LegacyName(path), portfolio: LegacyName(strings.TrimSpace(inforce.Str))}, nil
}

// entry is a dotted key's entry as text at column 0, its leading comments
// kept; inside a block written on one line, the key and its value in flow
// style. ok is false when the file lacks the key.
func (l *legacyFile) entry(key string) (string, bool) {
	n := l.doc.At(key)
	if n == nil {
		return "", false
	}
	if text, ok, err := yamlx.EntryText(l.raw, key); err == nil && ok {
		return text, true
	}
	return key[strings.LastIndex(key, ".")+1:] + ": " + n.Flow(), true
}

// indent indents every non-blank line of text by n spaces.
func indent(text string, n int) string {
	pad := strings.Repeat(" ", n)
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "" {
			lines[i] = pad + l
		}
	}
	return strings.Join(lines, "\n")
}

// rateText is defaults.rate as written in a portfolio assumptions file:
// defaults.by_rating as rules by rating, in file order, then the rate as
// the catch-all; the rate's own entry without by_rating.
func (l *legacyFile) rateText() (string, bool) {
	rate := l.doc.At("defaults.rate")
	if rate == nil {
		return "", false
	}
	by := l.doc.At("defaults.by_rating")
	if by == nil || by.Kind != yamlx.MapNode || len(by.Keys) == 0 {
		return l.entry("defaults.rate")
	}
	lines := []string{"rate:"}
	for i, k := range by.Keys {
		lines = append(lines, fmt.Sprintf("  - {rating: %s, value: %s}", (&yamlx.Node{Kind: yamlx.ScalarNode, IsStr: true, Str: k}).Flow(), by.Values[i].Flow()))
	}
	if rate.Kind == yamlx.SeqNode {
		for _, it := range rate.Items {
			lines = append(lines, "  - "+it.Flow())
		}
	} else {
		lines = append(lines, "  - {value: "+rate.Flow()+"}")
	}
	return strings.Join(lines, "\n"), true
}

// portfolioText is the portfolio assumptions file of a legacy file: the
// portfolio-wide keys (ratings, defaults.method).
func (l *legacyFile) portfolioText(from string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Portfolio assumptions upgraded from %s by actuarigo upgrade: the\n# rating scheme and default method. The holdings are the model's\n# (asset_portfolios), what they cost and how they default their class's\n# (%s_class_assumptions.yaml); the strategy, cash and trading are its\n# strategy file's.\n", from, l.portfolio)
	fmt.Fprintf(&b, "format_version: %d\n", yamlx.FormatVersion)
	if t, ok := l.entry("ratings"); ok {
		b.WriteString("\n" + t + "\n")
	}
	if t, ok := l.entry("defaults.method"); ok {
		b.WriteString("\ndefaults:\n" + indent(t, 2) + "\n")
	}
	return b.String()
}

// classText is the asset class assumptions file of a legacy file (AC1):
// the per-holding keys.
func (l *legacyFile) classText(from string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Asset class assumptions upgraded from %s by actuarigo upgrade: what\n# the holdings cost and how they default.\n", from)
	fmt.Fprintf(&b, "format_version: %d\n", yamlx.FormatVersion)
	if t, ok := l.entry("investment_expense"); ok {
		b.WriteString("\n" + t + "\n")
	}
	rate, okRate := l.rateText()
	scalars, okScalars := l.entry("defaults.scalar_by_projection_year")
	if l.doc.Get("defaults") != nil && (okRate || okScalars) {
		b.WriteString("\ndefaults:\n")
		if okRate {
			b.WriteString(indent(rate, 2) + "\n")
		}
		if okScalars {
			b.WriteString(indent(scalars, 2) + "\n")
		}
	}
	if n := l.doc.At("external_cashflows.require_scenario_cashflows"); n != nil {
		b.WriteString("\nrequire_scenario_cashflows: " + n.Flow() + "\n")
	}
	return b.String()
}

// overrideText is a sensitivity's portfolio override of a legacy file,
// extending base: the portfolio's keys and its class's in one file (a run
// merges each over its own file).
func (l *legacyFile) overrideText(from, base string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Portfolio assumptions upgraded from %s by actuarigo upgrade: a\n# sensitivity's, over the portfolio's and its class's.\n", from)
	fmt.Fprintf(&b, "format_version: %d\nextends: %s\n", yamlx.FormatVersion, flowString(base))
	for _, k := range []string{"ratings", "investment_expense"} {
		if t, ok := l.entry(k); ok {
			b.WriteString("\n" + t + "\n")
		}
	}
	if l.doc.Get("defaults") != nil {
		b.WriteString("\ndefaults:\n")
		if t, ok := l.entry("defaults.method"); ok {
			b.WriteString(indent(t, 2) + "\n")
		}
		if t, ok := l.rateText(); ok {
			b.WriteString(indent(t, 2) + "\n")
		}
		if t, ok := l.entry("defaults.scalar_by_projection_year"); ok {
			b.WriteString(indent(t, 2) + "\n")
		}
	}
	if n := l.doc.At("external_cashflows.require_scenario_cashflows"); n != nil {
		b.WriteString("\nrequire_scenario_cashflows: " + n.Flow() + "\n")
	}
	return b.String()
}

// strategyKind is the legacy strategy's kind: none for the old string form.
func (l *legacyFile) strategyKind() string {
	s := l.doc.Get("strategy")
	switch {
	case s == nil:
		return ""
	case s.Kind == yamlx.ScalarNode:
		return strings.ToLower(strings.TrimSpace(s.Str))
	case s.Kind == yamlx.MapNode && s.Get("kind") != nil:
		return strings.ToLower(strings.TrimSpace(s.Get("kind").Str))
	}
	return ""
}

// strategyText is the strategy file of a legacy file, written at dir.
func (l *legacyFile) strategyText(from, dir string) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "# Strategy upgraded from %s by actuarigo upgrade: what the pool does\n# with cash (the old strategy: block's keys at the top level), the new-money\n# spreads, cash, trading, and what a bond bought is charged and defaults at.\n", from)
	fmt.Fprintf(&b, "format_version: %d\n\n", yamlx.FormatVersion)
	s := l.doc.Get("strategy")
	switch {
	case s == nil:
		return "", fmt.Errorf("%s has no strategy", l.path)
	case s.Kind == yamlx.ScalarNode:
		b.WriteString("kind: " + s.Flow() + "\n")
	case s.Kind == yamlx.MapNode:
		for _, k := range s.Keys {
			t, _ := l.entry("strategy." + k)
			b.WriteString(t + "\n")
		}
	default:
		return "", fmt.Errorf("%s: strategy is not a block of keys", l.path)
	}
	for _, k := range []string{"templates", "spreads", "cash", "transaction_costs_bps", "realized_gains"} {
		n := l.doc.Get(k)
		if n == nil {
			continue
		}
		t, _ := l.entry(k)
		if k == "spreads" {
			// Its tables, relative to the strategy file, on a copy: the
			// legacy file's own paths stay relative to it, however often
			// it is rendered.
			n = n.Clone()
			for _, pk := range []string{"table", "long_term_table", "pbr_rating_table", "rating_columns"} {
				if p := n.Get(pk); p != nil && p.IsStr && p.Str != "" && !filepath.IsAbs(p.Str) {
					p.Str = yamlx.RelTo(dir, yamlx.Rel(l.path, p.Str))
				}
			}
			t = "spreads: " + n.Flow()
		}
		b.WriteString("\n" + t + "\n")
	}
	if l.strategyKind() != "none" {
		b.WriteString("\n# What a bond the strategy buys is charged and defaults at: the asset\n# file's investment expense and default rates.\nbought_assets:\n")
		if n := l.doc.Get("investment_expense"); n != nil {
			b.WriteString("  investment_expense: " + n.Flow() + "\n")
		}
		b.WriteString("  defaults:\n")
		if t, ok := l.rateText(); ok {
			b.WriteString(indent(t, 4) + "\n")
		}
		if n := l.doc.At("defaults.scalar_by_projection_year"); n != nil {
			b.WriteString("    scalar_by_projection_year: " + n.Flow() + "\n")
		}
	}
	return b.String(), nil
}

// SplitAssets plans the cross-file step for a model: the files it writes
// (a new file's Old is nil) and rewrites. A model whose financials name no
// legacy asset file gives none.
func SplitAssets(m ModelAssets) ([]*Change, error) {
	model, err := filepath.Abs(m.Model)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(model)
	plan := &assetPlan{model: model, dir: dir, pending: m.Pending, byLegacy: map[string]*legacyFile{}, finOf: map[string]string{}, changes: map[string]*Change{}}
	if err := plan.read(model); err != nil {
		return nil, err
	}
	for _, f := range m.Financials {
		if err := plan.financials(f); err != nil {
			return nil, err
		}
	}
	if len(plan.legacy) == 0 {
		return nil, nil
	}
	for _, r := range m.Runs {
		if err := plan.run(r); err != nil {
			return nil, err
		}
	}
	if err := plan.modelEntries(); err != nil {
		return nil, err
	}
	var out []*Change
	for _, p := range plan.order {
		out = append(out, plan.changes[p])
	}
	return out, nil
}

// assetPlan is SplitAssets' state: the files read, and the changes so far
// by path (the text each file will have).
type assetPlan struct {
	model, dir string
	pending    map[string][]byte // ModelAssets.Pending
	legacy     []*legacyFile
	byLegacy   map[string]*legacyFile
	finOf      map[string]string // financials file -> its legacy asset file
	changes    map[string]*Change
	order      []string
}

// text is a file's text as planned so far.
func (p *assetPlan) text(path string) ([]byte, error) {
	if c, ok := p.changes[path]; ok {
		return c.New, nil
	}
	return p.original(path)
}

// original is a file's text before the step: pending, or on disk.
func (p *assetPlan) original(path string) ([]byte, error) {
	if raw, ok := p.pending[path]; ok {
		return raw, nil
	}
	return os.ReadFile(path)
}

// readLegacy reads a legacy asset file as the step finds it.
func (p *assetPlan) readLegacy(path string) (*legacyFile, error) {
	raw, err := p.original(path)
	if err != nil {
		return nil, err
	}
	return readLegacy(path, raw)
}

// set plans a file's new text; made says what changed.
func (p *assetPlan) set(path, kind string, text []byte, made string) error {
	c, ok := p.changes[path]
	if !ok {
		old, err := p.original(path)
		switch {
		case err == nil:
		case os.IsNotExist(err):
			old = nil
		default:
			return err
		}
		c = &Change{Path: path, Kind: kind, Old: old}
		p.changes[path] = c
		p.order = append(p.order, path)
	}
	c.New = text
	c.Made = append(c.Made, made)
	return nil
}

// read checks the model can take the step.
func (p *assetPlan) read(model string) error {
	kind, err := KindOfFile(model) // a projection that extends a base is one
	if err != nil {
		return err
	}
	if kind != KindProjection {
		return fmt.Errorf("%s is not a projection file", model)
	}
	return nil
}

// financials plans a financials file's move, when it names a legacy asset
// file: the legacy file's portfolio and strategy files, and the
// financials without assets:, with opening_assets.
func (p *assetPlan) financials(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, done := p.finOf[abs]; done {
		return nil
	}
	raw, err := p.text(abs)
	if err != nil {
		return err
	}
	doc, err := yamlx.ParseText(raw, abs)
	if err != nil {
		return err
	}
	a := doc.Get("assets")
	if a == nil || !a.IsStr || strings.TrimSpace(a.Str) == "" {
		return nil
	}
	legacyPath := yamlx.Rel(abs, strings.TrimSpace(a.Str))
	if legacyPath, err = filepath.Abs(legacyPath); err != nil {
		return err
	}
	l, err := p.legacyFile(legacyPath)
	if err != nil {
		return err
	}
	p.finOf[abs] = legacyPath
	pt, err := yamlx.NewPatch(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", abs, err)
	}
	if err := pt.Delete("assets"); err != nil {
		return fmt.Errorf("%s: %w", abs, err)
	}
	made := "assets: moved to the model (portfolio " + l.portfolio + ", strategy " + l.name + ")"
	if oa := l.doc.Get("opening_assets"); oa != nil {
		if err := pt.Set("opening_assets", func(string) string { return " " + oa.Flow() }, []string{"investment_income"}); err != nil {
			return fmt.Errorf("%s: %w", abs, err)
		}
		made += "; opening_assets from " + filepath.Base(legacyPath)
	}
	text, err := yamlx.SetVersion(pt.Bytes(), yamlx.FormatVersion)
	if err != nil {
		return err
	}
	return p.set(abs, KindFinancials, text, made+fmt.Sprintf("; format_version: %d", yamlx.FormatVersion))
}

// legacyFile reads a legacy asset file once and plans its portfolio and
// strategy files.
func (p *assetPlan) legacyFile(path string) (*legacyFile, error) {
	if l := p.byLegacy[path]; l != nil {
		return l, nil
	}
	l, err := p.readLegacy(path)
	if err != nil {
		return nil, err
	}
	from := yamlx.RelTo(p.dir, path)
	files := []struct{ path, kind, text string }{{filepath.Join(p.dir, "assets", l.portfolio+"_assumptions.yaml"), KindPortfolio, l.portfolioText(from)},
		{filepath.Join(p.dir, "assets", l.portfolio+"_class_assumptions.yaml"), KindAssetClass, l.classText(from)}}
	for _, o := range p.legacy {
		switch {
		case o.name == l.name:
			return nil, fmt.Errorf("%s and %s would both become strategy %s: rename one of the files first", o.path, l.path, l.name)
		case o.portfolio != l.portfolio:
		case yamlx.Rel(o.path, o.doc.Get("inforce").Str) != yamlx.Rel(l.path, l.doc.Get("inforce").Str) ||
			o.portfolioText("") != l.portfolioText("") || o.classText("") != l.classText("") || !sameAt(o, l, "external_cashflows.file"):
			return nil, fmt.Errorf("%s and %s would both become portfolio %s, with other holdings or assumptions: rename one's holdings file first", o.path, l.path, l.portfolio)
		default:
			files, l.shared = nil, true // the same portfolio: written once
		}
	}
	p.byLegacy[path], p.legacy = l, append(p.legacy, l)
	strat := filepath.Join(p.dir, "strategies", l.name+".yaml")
	st, err := l.strategyText(from, filepath.Dir(strat))
	if err != nil {
		return nil, err
	}
	for _, f := range append(files, struct{ path, kind, text string }{strat, KindStrategy, st}) {
		if old, err := os.ReadFile(f.path); err == nil && !bytes.Equal(old, []byte(f.text)) {
			return nil, fmt.Errorf("%s exists: move it away, or upgrade %s by hand", f.path, path)
		}
		if err := p.set(f.path, f.kind, []byte(f.text), "new file, from "+from); err != nil {
			return nil, err
		}
	}
	return l, nil
}

// modelEntries adds each legacy file's portfolio and strategy to the
// model.
func (p *assetPlan) modelEntries() error {
	raw, err := p.text(p.model)
	if err != nil {
		return err
	}
	doc, err := yamlx.ParseText(raw, p.model)
	if err != nil {
		return err
	}
	have := func(list, name string) bool {
		l := doc.Get(list)
		return l != nil && l.Kind == yamlx.SeqNode && slices.ContainsFunc(l.Items, func(it *yamlx.Node) bool {
			n := it.Get("name")
			return n != nil && n.Str == name
		})
	}
	var ports, strats []string
	for _, l := range p.legacy {
		if have("asset_portfolios", l.portfolio) || have("asset_strategies", l.name) {
			return fmt.Errorf("%s already has an asset portfolio %s or strategy %s: rename it, or upgrade %s by hand", p.model, l.portfolio, l.name, l.path)
		}
		strats = append(strats, "- name: "+l.name, "  file: "+flowString("strategies/"+l.name+".yaml"))
		if l.shared {
			continue
		}
		item := []string{"- name: " + l.portfolio, "  assumptions: " + flowString("assets/"+l.portfolio+"_assumptions.yaml"), "  classes:"}
		inforce := l.doc.Get("inforce")
		if inforce == nil || !inforce.IsStr {
			return fmt.Errorf("%s has no inforce", l.path)
		}
		item = append(item, "    - name: "+l.portfolio, fmt.Sprintf("      file: %s", flowString(yamlx.RelTo(p.dir, yamlx.Rel(l.path, inforce.Str)))),
			"      layout: "+builtinLegacyHoldings, "      assumptions: "+flowString("assets/"+l.portfolio+"_class_assumptions.yaml"))
		if f := l.doc.At("external_cashflows.file"); f != nil && f.IsStr {
			item = append(item, "      cashflows:", fmt.Sprintf("        - {file: %s, layout: %s}", flowString(yamlx.RelTo(p.dir, yamlx.Rel(l.path, f.Str))), builtinLegacyCashflows))
		}
		ports = append(ports, item...)
	}
	text := string(raw)
	for _, add := range []struct {
		key   string
		items []string
	}{{"asset_portfolios", ports}, {"asset_strategies", strats}} {
		if text, err = appendList(text, add.key, add.items); err != nil {
			return fmt.Errorf("%s: %w", p.model, err)
		}
	}
	var names []string
	for _, l := range p.legacy {
		names = append(names, "portfolio "+l.portfolio+" and strategy "+l.name)
	}
	return p.set(p.model, KindProjection, []byte(text), "asset_portfolios and asset_strategies: "+strings.Join(names, ", "))
}

// flowString writes a string for flow style.
func flowString(s string) string {
	return (&yamlx.Node{Kind: yamlx.ScalarNode, IsStr: true, Str: s}).Flow()
}

// appendList adds items (lines of a block sequence at column 0) to a
// top-level list of a file's text: at the end of the file when it has no
// such key, else after the list's last item, at its indent.
func appendList(text, key string, items []string) (string, error) {
	doc, err := yamlx.ParseText([]byte(text), "")
	if err != nil {
		return "", err
	}
	l := doc.Get(key)
	if l == nil {
		body := strings.TrimRight(text, "\n")
		return body + "\n\n" + key + ":\n" + indent(strings.Join(items, "\n"), 2) + "\n", nil
	}
	if l.Kind == yamlx.SeqNode && len(l.Items) == 0 || l.Kind == yamlx.NullNode {
		pt, err := yamlx.NewPatch([]byte(text))
		if err != nil {
			return "", err
		}
		if err := pt.Set(key, func(string) string { return "\n" + indent(strings.Join(items, "\n"), 2) }, nil); err != nil {
			return "", err
		}
		return string(pt.Bytes()), nil
	}
	entry, ok, err := yamlx.EntryText([]byte(text), key)
	if err != nil || !ok || l.Kind != yamlx.SeqNode {
		return "", fmt.Errorf("%s is not a list written one item a line: add the upgraded entries by hand", key)
	}
	// The list's last line: its key's line, then the value's lines (the
	// entry's lines after the key's).
	el := strings.Split(entry, "\n")
	keyIdx := slices.IndexFunc(el, func(s string) bool { return strings.HasPrefix(s, key+":") })
	keyLine := doc.KeyPos[slices.Index(doc.Keys, key)].Line - 1
	last := keyLine + len(el) - 1 - keyIdx
	lines := strings.Split(text, "\n")
	col := 0
	for _, s := range lines[keyLine+1 : last+1] {
		if t := strings.TrimLeft(s, " "); strings.HasPrefix(t, "- ") {
			col = len(s) - len(t)
			break
		}
	}
	add := strings.Split(indent(strings.Join(items, "\n"), col), "\n")
	return strings.Join(slices.Concat(lines[:last+1], add, lines[last+1:]), "\n"), nil
}

// run plans a run file's portfolios and strategy, when its financials is
// moved, and its sensitivities' financials overrides.
func (p *assetPlan) run(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	raw, err := p.text(abs)
	if err != nil {
		return err
	}
	doc, err := yamlx.ParseText(raw, abs)
	if err != nil {
		return err
	}
	str := func(k string) string {
		if n := doc.Get(k); n != nil && n.IsStr {
			return strings.TrimSpace(n.Str)
		}
		return ""
	}
	proj, fin := str("projection"), str("financials")
	if proj == "" || fin == "" || fin == "none" {
		return nil
	}
	if pa, _ := filepath.Abs(yamlx.Rel(abs, proj)); pa != p.model {
		return nil
	}
	finAbs, _ := filepath.Abs(yamlx.Rel(abs, fin))
	if err := p.financials(finAbs); err != nil {
		return err
	}
	legacy, ok := p.finOf[finAbs]
	if !ok {
		return nil
	}
	l := p.byLegacy[legacy]
	if doc.Get("portfolios") != nil || doc.Get("strategy") != nil {
		return fmt.Errorf("%s already selects portfolios or a strategy, and its financials %s names a legacy asset file: upgrade it by hand", abs, finAbs)
	}
	pt, err := yamlx.NewPatch(raw)
	if err != nil {
		return err
	}
	if err := pt.Set("portfolios", func(string) string { return " [" + l.portfolio + "]" }, []string{"lines"}); err != nil {
		return err
	}
	if err := pt.Set("strategy", func(string) string { return " " + l.name }, []string{"portfolios"}); err != nil {
		return err
	}
	if err := p.set(abs, KindRun, pt.Bytes(), "portfolios: ["+l.portfolio+"], strategy: "+l.name); err != nil {
		return err
	}
	if s := str("sensitivities"); s != "" {
		return p.sensitivities(yamlx.Rel(abs, s), l)
	}
	return nil
}

// sensitivities rewrites each financials override of a sensitivities file
// that names a legacy asset file: the override loses assets: (and is
// upgraded as a financials file); a legacy file other than the run's own,
// on the same holdings, becomes portfolios: {N: ...} (a file extending N's
// assumptions, when they differ) and strategy: (its strategy file, when it
// differs).
func (p *assetPlan) sensitivities(path string, base *legacyFile) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	raw, err := p.text(abs)
	if err != nil {
		return err
	}
	doc, err := yamlx.ParseText(raw, abs)
	if err != nil {
		return err
	}
	list := doc.Get("sensitivities")
	if list == nil || list.Kind != yamlx.SeqNode {
		return nil
	}
	lines := strings.Split(string(raw), "\n")
	type insert struct {
		after int // 0-based line
		text  []string
	}
	var inserts []insert
	var made []string
	for _, it := range list.Items {
		f := it.Get("financials")
		if f == nil || !f.IsStr || strings.TrimSpace(f.Str) == "" {
			continue
		}
		over, _ := filepath.Abs(yamlx.Rel(abs, strings.TrimSpace(f.Str)))
		ovRaw, err := p.text(over)
		if err != nil {
			return err
		}
		ovDoc, err := yamlx.ParseText(ovRaw, over)
		if err != nil {
			return err
		}
		a := ovDoc.Get("assets")
		if a == nil || !a.IsStr {
			continue
		}
		other, _ := filepath.Abs(yamlx.Rel(over, strings.TrimSpace(a.Str)))
		if other == base.path {
			if err := p.financials(over); err != nil {
				return err
			}
			continue
		}
		l2, err := p.readLegacy(other)
		if err != nil {
			return err
		}
		name := ""
		if n := it.Get("name"); n != nil {
			name = n.Str
		}
		if !sameAt(base, l2, "inforce") || !sameAt(base, l2, "external_cashflows.file") {
			return fmt.Errorf("%s: sensitivity %s's financials %s names asset file %s, on other holdings than %s: a sensitivity changes a portfolio's assumptions or the strategy, not its holdings; split it by hand", abs, name, over, other, base.path)
		}
		// The override, without assets: (and with opening_assets).
		ovPatch, err := yamlx.NewPatch(ovRaw)
		if err != nil {
			return err
		}
		if err := ovPatch.Delete("assets"); err != nil {
			return err
		}
		if oa := l2.doc.Get("opening_assets"); oa != nil {
			if err := ovPatch.Set("opening_assets", func(string) string { return " " + oa.Flow() }, []string{"investment_income"}); err != nil {
				return err
			}
		}
		ovText, err := yamlx.SetVersion(ovPatch.Bytes(), yamlx.FormatVersion)
		if err != nil {
			return err
		}
		if err := p.set(over, KindFinancials, ovText, "assets: "+filepath.Base(other)+" as the sensitivity's portfolios: and strategy:"); err != nil {
			return err
		}
		p.finOf[over] = other
		sensDir := filepath.Dir(abs)
		var add []string
		if pt, bt := l2.portfolioText("")+l2.classText(""), base.portfolioText("")+base.classText(""); pt != bt {
			// Beside the financials override, extending the portfolio's
			// assumptions: the portfolio's keys and its class's, each of
			// which a run merges over its own file (AC1).
			ovDir := filepath.Dir(over)
			file := filepath.Join(ovDir, l2.name+"_assumptions.yaml")
			text := l2.overrideText(yamlx.RelTo(ovDir, other), yamlx.RelTo(ovDir, filepath.Join(p.dir, "assets", base.portfolio+"_assumptions.yaml")))
			if err := p.set(file, KindPortfolio, []byte(text), "new file, from "+yamlx.RelTo(ovDir, other)); err != nil {
				return err
			}
			add = append(add, "portfolios:", fmt.Sprintf("  %s: %s", base.portfolio, flowString(yamlx.RelTo(sensDir, file))))
		}
		st2, err := l2.strategyText("", filepath.Join(p.dir, "strategies"))
		if err != nil {
			return err
		}
		if bt, _ := base.strategyText("", filepath.Join(p.dir, "strategies")); st2 != bt {
			file := filepath.Join(p.dir, "strategies", l2.name+".yaml")
			text, _ := l2.strategyText(yamlx.RelTo(p.dir, other), filepath.Dir(file))
			if err := p.set(file, KindStrategy, []byte(text), "new file, from "+yamlx.RelTo(p.dir, other)); err != nil {
				return err
			}
			add = append(add, "strategy: "+flowString(yamlx.RelTo(sensDir, file)))
		}
		if len(add) == 0 {
			continue
		}
		at := f.Line - 1
		col := strings.Index(lines[at], "financials:")
		if col < 0 {
			return fmt.Errorf("%s:%d: write sensitivity %s one key a line to upgrade it", abs, f.Line, name)
		}
		inserts = append(inserts, insert{after: at, text: strings.Split(indent(strings.Join(add, "\n"), col), "\n")})
		made = append(made, "sensitivity "+name+": "+strings.Join(add, " "))
	}
	if len(inserts) == 0 {
		return nil
	}
	for i := len(inserts) - 1; i >= 0; i-- {
		in := inserts[i]
		lines = slices.Concat(lines[:in.after+1], in.text, lines[in.after+1:])
	}
	return p.set(abs, KindSensitivities, []byte(strings.Join(lines, "\n")), strings.Join(made, "; "))
}

// WriteNew writes a change of a new file (Old nil), creating its folder;
// an existing file's change is Write's.
func (c *Change) WriteNew() error {
	if c.Old != nil {
		return c.Write()
	}
	if err := os.MkdirAll(filepath.Dir(c.Path), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(c.Path); err == nil {
		return errors.New(c.Path + " exists")
	}
	return yamlx.WriteFileAtomic(c.Path, c.New, 0o644)
}
