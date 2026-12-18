package period

import (
	"fmt"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// PageCloseDate is the close a page shows and edits a valuation's per-close
// settings at (EB2a §6.2): its latest close, or, with none yet, its own
// first valuation date (first_valuation_date); with neither, the zero
// date, which no page shows. A valuation's dates are its own: no model's
// or projection's date is read (PJ1a).
func PageCloseDate(setup reporting.Setup) string {
	if idx, err := Scan(setup.Periods); err == nil && len(idx.Periods) > 0 {
		return idx.Periods[len(idx.Periods)-1].Date
	}
	if setup.FirstDate != "" {
		return setup.FirstDate
	}
	return time.Time{}.Format(time.DateOnly)
}

// SetupReadbackReader inspects declarations using the same compiler as a
// period. It reads no folder of the model's or beside the executable for a
// basis: a basis is the program's (regimes) or a plan folder the valuation
// names (EB1a, P10).
type SetupReadbackReader struct {
	ModelPath string
}

func (s SetupReadbackReader) Decorate(setup reporting.Setup, active, catalog []*plan.Plan, bound *Period, out *SetupReadback, periodDate string) (*SetupReadback, error) {
	var err error
	provided := map[string][]string{}
	curves := []string{}
	var marketErr error
	if bound != nil {
		provided, err = bound.BoundInputs()
		if err != nil {
			return nil, err
		}
		curves, err = bound.MarketCurves()
		if err != nil {
			marketErr = err
			curves = []string{}
		}
		periodDate = bound.Date
	}
	markets := provided["market"]
	if markets == nil {
		markets = []string{}
	}
	set, err := compile.ModelSettings(s.ModelPath)
	if err != nil {
		return nil, err
	}
	structure := set.Structure
	req := compile.Requirements{}
	// The valuation compiles as the close the page edits reads it (EB2a):
	// the bound close's, else the latest close's, else its own first date.
	date := periodDate
	if date == "" {
		date = PageCloseDate(setup)
	}
	if at, err := compile.PreviewSetup(set, setup, active, date); err != nil {
		req.Inputs = append(req.Inputs, compile.MissingInput{Kind: "input", What: err.Error()})
	} else {
		setup = at
	}
	model, loadErr := compile.PreviewModel(runner.Options{Valuation: true, StatutoryValuation: setup.Regime == "us_stat", Projection: s.ModelPath, Nonforfeiture: setup.Nonforfeiture, Financials: setup.Financials, Select: OwnLines(set, setup), ValuationIndex: compile.ValuationIndex(setup, date)}, date, setup.HorizonYears)
	if loadErr == nil {
		structure = model.Structure()
		for ch, names := range compile.ExclusionGroupNames(setup, active, model) {
			for _, e := range reporting.GroupElections {
				if out.PickLists == nil {
					out.PickLists = map[string][]string{}
				}
				out.PickLists["us_stat."+ch+".elections."+e] = names
			}
			// The amounts the company supplies, by the same groups (US4).
			key := "us_stat." + ch + ".amounts"
			out.PickLists[key] = names
			var elected []string
			for _, g := range setup.USStat.Chapters[ch].ExclusionGroups {
				elected = append(elected, g.Name)
			}
			labels, cats := map[string]string{}, compile.CategoryWords(active...)
			for _, n := range names {
				w := compile.GroupWords(n, elected, cats)
				labels[n] = strings.ToUpper(w[:1]) + w[1:]
			}
			if out.PickLabels == nil {
				out.PickLabels = map[string]map[string]string{}
			}
			out.PickLabels[key] = labels
		}
		_, req, err = compile.Compile(setup, active, model, compile.Inputs{Files: map[string][]string{"market": markets}})
		if err != nil {
			if marketErr == nil {
				return nil, err
			}
			if err.Error() != marketErr.Error() {
				req.Inputs = append(req.Inputs, compile.MissingInput{Kind: "input", What: err.Error()})
			}
		}
	} else {
		req.Inputs = append(req.Inputs, compile.MissingInput{Kind: "input", What: loadErr.Error()})
	}
	if marketErr != nil {
		req.Inputs = append(req.Inputs, compile.MissingInput{Kind: "file", Source: "market", What: marketErr.Error()})
	}
	entities, blocks := []SetupEntityReadback{}, []SetupBlockReadback{}
	if st := structure; st != nil {
		for _, e := range st.Entities {
			entities = append(entities, SetupEntityReadback{Name: e.Name, Label: e.Label})
		}
		for _, b := range st.Blocks {
			blocks = append(blocks, SetupBlockReadback{Name: b.Name, Entity: b.Entity})
		}
	}
	describe := func(p *plan.Plan) (*SetupBasisReadback, error) {
		decls := []SetupSettingReadback{}
		own := map[string]bool{}
		for _, d := range p.Settings {
			own[d.Name] = true
		}
		all := slices.Clone(p.Settings)
		for _, d := range p.Registered {
			if !own[d.Name] {
				all = append(all, d)
			}
		}
		for _, d := range all {
			values, err := compile.SettingValues(d)
			if err != nil {
				return nil, err
			}
			if d.ValuesFrom == "market.curves" {
				values = curves
			}
			decls = append(decls, SetupSettingReadback{Name: d.Name, Kind: d.Kind, Label: setupLabel(d.Label, d.Name), Per: d.Per, Values: values, ValuesFrom: d.ValuesFrom, Default: d.Default, Registered: !own[d.Name], Blank: d.Blank, Requirements: SetupMemberRequirements(p.Regime, d, req)})
		}
		unvetted, note := p.Notice()
		relative := yamlx.RelTo(filepath.Dir(setup.File), p.Dir)
		if p.Builtin != "" {
			relative = p.Builtin
		}
		return &SetupBasisReadback{Regime: p.Regime, Label: p.Label, Path: p.Dir, RelativePath: relative, Unvetted: unvetted, Note: note, Settings: decls, Output: p.Output, Movements: movementDeclarations(p), Enabled: slices.Contains(setup.Bases, compile.Basis(p))}, nil
	}
	bases := []SetupBasisReadback{}
	for _, p := range active {
		v, err := describe(p)
		if err != nil {
			return nil, err
		}
		for _, old := range out.Bases {
			if old.Regime == p.Regime {
				v.Subtitle = old.Subtitle
			}
		}
		bases = append(bases, *v)
	}
	available := []SetupBasisReadback{}
	for _, p := range catalog {
		v, err := describe(p)
		if err != nil {
			return nil, err
		}
		available = append(available, *v)
	}
	out.Bases, out.Catalog, out.Structure = bases, available, SetupStructureReadback{Entities: entities, Blocks: blocks}
	scope := map[string]SetupScopeReadback{}
	for regime, value := range setup.Scope {
		scope[regime] = SetupScopeReadback{Entities: value.Entities}
	}
	out.Scope = scope
	out.Curves, out.MarketFiles, out.Checks = curves, markets, SetupChecks(req)
	out.QuietNote = SetupQuietNote(req)
	out.updateExplanation()
	sourceViews := []SetupSourceReadback{}
	marketMessage := ""
	for _, source := range compile.SourceBindings(active, model, provided) {
		sourceViews = append(sourceViews, SetupSourceReadback{Role: source.Role, Label: source.Label, RequiredBy: source.RequiredBy, Files: source.Files, Origin: source.Origin, CanBind: source.CanBind, Message: source.Message})
		if source.Role == "market" {
			marketMessage = source.Message
		}
	}
	if marketErr != nil {
		marketMessage = marketErr.Error()
	}
	target := "reporting/periods"
	if periodDate != "" {
		target = "period/" + periodDate + "?inputs=1"
	}
	out.Sources, out.SourcePeriod, out.MarketMessage, out.SourceTarget = sourceViews, periodDate, marketMessage, target
	out.PeriodsRelative = yamlx.RelTo(filepath.Dir(setup.File), setup.Periods)
	return out, nil
}
func SetupMemberRequirements(basis string, d plan.SettingDecl, req compile.Requirements) map[string][]string {
	out := map[string][]string{}
	for _, in := range req.Inputs {
		if in.Kind == "setting" && in.Basis == basis && in.Ref == d.Name {
			_, member, ok := strings.Cut(in.Member, "=")
			if ok {
				out[member] = append(out[member], in.What)
			}
		}
	}
	return out
}
func SetupChecks(req compile.Requirements) []string {
	out := []string{}
	for _, in := range req.Inputs {
		if in.Kind == "setting" {
			out = append(out, compile.Requirements{Inputs: []compile.MissingInput{in}}.Sentences()...)
		} else if in.Kind == "input" || in.Kind == "file" {
			if in.Basis == "" {
				out = append(out, in.What)
			} else {
				out = append(out, compile.Requirements{Inputs: []compile.MissingInput{in}}.Sentences()...)
			}
		}
	}
	return out
}

func HomePeriodReadback(p *Period, e Entry, raw []byte, present bool, v *PageReadback) (*HomePeriodReadbackValue, error) {
	var err error

	signedBy, signedAt := "", ""
	labels := p.Meta.Labels
	if labels == nil {
		labels = map[string]string{}
	}
	if p.Meta.Signed != nil {
		signedBy, signedAt = p.Meta.Signed.By, p.Meta.Signed.At
	}
	entries := []RequirementEntry{}
	if present {
		entries, err = DecodeRequirementEntries(raw)
		if err != nil {
			return nil, err
		}
	}
	needs := map[string]int{}
	known := present
	for _, basis := range e.Bases {
		needs[basis] = 0
	}
	for _, entry := range entries {
		if entry.Category != "open" && entry.Category != "failed" {
			continue
		}
		if _, declared := needs[entry.Basis]; entry.Basis == "" || !declared {
			known = false
			continue
		}
		needs[entry.Basis]++
	}
	status := map[string]HomeBasisStatusReadback{}
	for _, basis := range e.Bases {
		var count *int
		text := "Not run"
		if present {
			text = "See requirements"
		}
		if known {
			n := needs[basis]
			count = &n
			text = fmt.Sprint(needs[basis])
		}
		status[basis] = HomeBasisStatusReadback{State: e.State, Requirements: count, RequirementsKnown: known, NeedsText: text, NeedsWarning: needs[basis] > 0 || (!known && present)}
	}
	return &HomePeriodReadbackValue{Date: e.Date, Label: e.Label, Labels: labels, Bases: e.Bases, Entities: e.Entities, State: e.State, Prior: e.Prior, Requirements: e.Requirements, Failed: e.Failed, Restatements: e.Restated, Note: e.Note, SignedBy: signedBy, SignedAt: signedAt, BasisStatus: status, SnapshotDate: p.Meta.Created, Waiting: v.Waiting}, nil
}

func pluralBlock(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// A summary of declared per-block choices, using the compiler's effective
// values. No setting name, default or member-resolution rule lives in the GUI.
func SettingSubtitle(structure *projection.Structure, scope compile.ScopeMembers, values []compile.SettingValue) string {
	parts := []string{}
	if structure != nil {
		entities := map[string]bool{}
		for _, name := range scope.Entities {
			entities[name] = true
		}
		for _, entity := range structure.Entities {
			if entities[entity.Name] {
				parts = append(parts, entity.Label)
			}
		}
	}
	count := len(scope.Blocks)
	parts = append(parts, fmt.Sprintf("%d block%s", count, pluralBlock(count)))
	choices := map[string]map[string]int{}
	for _, value := range values {
		declaration := value.Declaration
		if declaration.Per != "block" || declaration.Kind != "choice" || !value.Set {
			continue
		}
		member, ok := strings.CutPrefix(value.Member, "block=")
		if !ok || !slices.Contains(scope.Blocks, member) {
			continue
		}
		label := declaration.Label
		if label == "" {
			label = declaration.Name
		}
		if choices[label] == nil {
			choices[label] = map[string]int{}
		}
		choices[label][fmt.Sprint(value.Value)]++
	}
	labels := []string{}
	for label := range choices {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	for _, label := range labels {
		values := []string{}
		for value := range choices[label] {
			values = append(values, value)
		}
		sort.Strings(values)
		counts := []string{}
		for _, value := range values {
			counts = append(counts, fmt.Sprintf("%s %d", value, choices[label][value]))
		}
		parts = append(parts, label+": "+strings.Join(counts, ", "))
	}
	return strings.Join(parts, " · ")
}

// SetupQuietNote states the material result consequence once, without an input checklist.
func SetupQuietNote(req compile.Requirements) string {
	if len(req.Open()) > 0 || len(req.Missing) > 0 || len(req.Capabilities) > 0 {
		return "Some reporting results are unavailable with the current inputs."
	}
	return ""
}

func HomeSetupReadback(setup reporting.Setup, plans []*plan.Plan, st projection.Settings, bases []SetupBasisReadback, view *Inspection) (*SetupSharedReadback, error) {
	structure := st.Structure
	effective := map[string][]compile.SettingValue{}
	scopes := map[string]compile.ScopeMembers{}
	for _, plan := range plans {
		values, err := compile.EffectiveStructureSettings(setup, plan, structure)
		if err != nil {
			return nil, err
		}
		effective[plan.Regime] = values
		members, err := compile.EffectiveScope(setup, plan, structure, st.Lines)
		if err != nil {
			return nil, err
		}
		scopes[plan.Regime] = members
	}
	if view != nil {
		structure = view.Structure
		for regime, values := range view.Settings {
			effective[regime] = values
		}
		for regime, members := range view.Scopes {
			scopes[regime] = members
		}
	}
	for i := range bases {
		basis := &bases[i]
		regime := basis.Regime
		members, ok := scopes[regime]
		if !ok {
			return nil, fmt.Errorf("reporting scope for %s is unavailable", regime)
		}
		basis.Subtitle = SettingSubtitle(structure, members, effective[regime])
	}
	return &SetupSharedReadback{ValuationDate: PageCloseDate(setup)}, nil
}

func setupLabel(label, key string) string {
	if label != "" {
		return label
	}
	return strings.Join(strings.FieldsFunc(key, func(r rune) bool { return r == '_' || r == '.' || r == '-' }), " ")
}

func (out *SetupReadback) SetConsequences(req compile.Requirements) {
	out.Checks = SetupChecks(req)
	out.QuietNote = SetupQuietNote(req)
	out.updateExplanation()
}

// updateExplanation keeps the page's material consequence and every active
// basis's reliability notice together. Individual notices remain in the DTO
// and source artifacts for explicit provenance.
func (out *SetupReadback) updateExplanation() {
	parts := []string{}
	if out.QuietNote != "" {
		parts = append(parts, out.QuietNote)
	}
	for _, basis := range out.Bases {
		if !basis.Unvetted || basis.Note == "" {
			continue
		}
		label := setupLabel(basis.Label, basis.Regime)
		parts = append(parts, label+": "+basis.Note)
	}
	for i, part := range parts {
		last := strings.TrimSpace(part)
		if !strings.HasSuffix(last, ".") && !strings.HasSuffix(last, "!") && !strings.HasSuffix(last, "?") {
			parts[i] += "."
		}
	}
	out.Explanation = strings.Join(parts, " ")
}
