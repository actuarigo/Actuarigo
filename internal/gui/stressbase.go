package gui

// What a portfolio stress's page is told about the base (SN1b §3, SN1a
// §3's asset-side twin). A stress's per-holding keys merge over every
// class of a portfolio (assets.ClassLayers), so the base of such a key is
// each class's value, not the portfolio file's:
//
//   - one portfolio (GET /api/doc?kind=portfolio_stress, a file extending
//     the portfolio's assumptions): by_class, per class key, whether the
//     classes that take it agree and each class's value in words; the
//     key's base_values the classes' one value when they agree, and its
//     source the class's file;
//   - every portfolio (all_lines=1): own, per class key, the same across
//     every class of the portfolios the projection selects, and own_on,
//     per class feature (classFeatures), whether it is on in each;
//   - result: an operator's result in words, per key it scales or adds
//     to ("0.1% × 1.5 = 0.15%", "each class's own × 1.5");
//   - GET /api/sensitivities/asset-scope: the portfolios a sensitivity's
//     asset stress reaches and their classes, with each class's type and
//     page.
//
// A class whose type does not take a key (assets.ClassTakes) is left out
// of the key's list, as the run leaves it alone. The words are the
// server's, never an engine key.

import (
	"net/http"
	"net/url"
	"path/filepath"
	"slices"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// stressClass is a class a stress reaches, its spec and its keys' values
// as its own file (and the files it extends) gives them.
type stressClass struct {
	portfolio string
	spec      assets.ClassSpec
	types     []string // assets.ClassSpec.LayerTypes
	values    map[string]any
	err       error
}

// stressScope is the model's portfolios a stress reaches, by name, in
// model order: every portfolio the run selects (all), or those whose
// assumptions file the one-portfolio stress at path extends.
func (s *Server) stressScope(path string, all bool) []assets.PortfolioSpec {
	model := s.modelPath()
	if model == "" {
		return nil
	}
	ps, _, err := modelAssets(s.files(), model)
	if err != nil {
		return nil
	}
	dir := filepath.Dir(model)
	var picked []string
	if all {
		if rf, ok := readRunFileWith(s.files(), s.prefs.RunFile); ok {
			picked = rf.Portfolios
		}
	}
	var out []assets.PortfolioSpec
	for _, p := range ps {
		if p.Assumptions == "" {
			continue
		}
		pa := resolve(dir, p.Assumptions)
		switch {
		case all && len(picked) > 0 && !slices.Contains(picked, p.Name):
			continue
		case all && len(picked) == 0 && portfolioComplete(s.files(), dir, p) != "":
			continue
		case !all:
			if _, err := runner.PortfolioOverrideLayers(path, pa); err != nil {
				continue // the stress does not extend this portfolio's file
			}
		}
		out = append(out, portfolioSpec(dir, p, pa))
	}
	return out
}

// stressClasses are the classes of the portfolios with their keys'
// values (the class file's fields of the stress's schema).
func (s *Server) stressClasses(ps []assets.PortfolioSpec, sch documentSchema) []stressClass {
	var out []stressClass
	for _, p := range ps {
		for _, k := range p.Classes {
			c := stressClass{portfolio: p.Name, spec: k, types: k.LayerTypes(), values: map[string]any{}}
			if k.Assumptions != "" {
				doc, _, _, err := yamlx.LoadMergedWith(k.Assumptions, yamlx.Options{PathKeys: assets.ClassPathKeys, Operators: true})
				if err == nil {
					text, _ := doc.Canonical()
					var v map[string]any
					if v, err = parseGeneric(classFieldsOf(sch), text); err == nil {
						c.values = jsonRoundMap(v)
					}
				}
				c.err = err
			}
			out = append(out, c)
		}
	}
	return out
}

// classFieldsOf are a stress schema's fields a class file takes.
func classFieldsOf(sch documentSchema) []assumptionField {
	cls, _ := schemaFor(docAssetClass)
	var out []assumptionField
	for _, f := range sch.Fields {
		if slices.ContainsFunc(cls.Fields, func(g assumptionField) bool { return g.Key == f.Key }) {
			out = append(out, f)
		}
	}
	return out
}

// takesKey reports whether the class takes key (assets.ClassTakes over its
// types; a class whose type is not known takes every key).
func (c stressClass) takesKey(key string) bool {
	return c.types == nil || slices.ContainsFunc(c.types, func(t string) bool { return assets.ClassTakes(t, key) })
}

// typeWord is the class's type as the page names it ("" when not known).
func (c stressClass) typeWord() string {
	if len(c.types) == 1 {
		return c.types[0]
	}
	return ""
}

// className is the class's name (its own, or its holdings file's).
func (c stressClass) className() string { return c.spec.Label() }

// ownAcross is each class key's base across the classes: the classes that
// take it, whether they agree, and each one's words; across portfolios
// (byPortfolio) or one portfolio's classes.
func ownAcross(sch documentSchema, classes []stressClass, byPortfolio bool) map[string]ownValue {
	out := map[string]ownValue{}
	for _, f := range classFieldsOf(sch) {
		o := ownValue{Same: true}
		first := true
		for _, c := range classes {
			if !c.takesKey(f.Key) {
				continue
			}
			v := c.values[f.Key]
			t := ownByLine{Class: c.className(), Type: c.typeWord(), Text: valueText(f, "", c.spec.Assumptions, v), Value: v}
			if c.err != nil {
				t.Text = "its file does not load"
			}
			if byPortfolio {
				t.Portfolio = c.portfolio
				o.ByPortfolio = append(o.ByPortfolio, t)
			} else {
				o.ByClass = append(o.ByClass, t)
			}
			switch {
			case first:
				o.Value, first = v, false
			case !sameValue(o.Value, v):
				o.Same = false
			}
		}
		if first {
			continue // no class takes it
		}
		if !o.Same {
			o.Value = nil
		} else if len(o.ByClass) > 0 {
			// The classes' one value in words (the field's Base, SN3a).
			o.Text = o.ByClass[0].Text
		} else if len(o.ByPortfolio) > 0 {
			o.Text = o.ByPortfolio[0].Text
		}
		out[f.Key] = o
	}
	return out
}

// rebaseReads is a value with each table it reads ({from_table: f}, a
// path relative to from) named relative to to instead.
func rebaseReads(v any, from, to string) any {
	switch x := v.(type) {
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = rebaseReads(e, from, to)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			if t, ok := e.(string); ok && k == "from_table" && t != "" && !filepath.IsAbs(t) {
				out[k] = relTo(to, filepath.Join(from, t))
				continue
			}
			out[k] = rebaseReads(e, from, to)
		}
		return out
	}
	return v
}

// portfolioFieldsOf are a stress schema's fields a portfolio file takes
// (the rating scheme, the default method, sale priority).
func portfolioFieldsOf(sch documentSchema) []assumptionField {
	port, _ := schemaFor(docPortfolio)
	var out []assumptionField
	for _, f := range sch.Fields {
		if slices.ContainsFunc(port.Fields, func(g assumptionField) bool { return g.Key == f.Key }) {
			out = append(out, f)
		}
	}
	return out
}

// portfoliosOwn is each portfolio-file key's base across the portfolios
// (an every-portfolio file's own, SN3a): whether they agree, the one value
// and each portfolio's in words.
func portfoliosOwn(sch documentSchema, ps []assets.PortfolioSpec) map[string]ownValue {
	fields := portfolioFieldsOf(sch)
	vals := make([]map[string]any, len(ps))
	errs := make([]error, len(ps))
	for i, p := range ps {
		vals[i] = map[string]any{}
		doc, _, _, err := yamlx.LoadMergedWith(p.Assumptions, yamlx.Options{PathKeys: assets.PortfolioPathKeys, Operators: true})
		if err == nil {
			text, _ := doc.Canonical()
			var v map[string]any
			if v, err = parseGeneric(fields, text); err == nil {
				vals[i] = jsonRoundMap(v)
			}
		}
		errs[i] = err
	}
	out := map[string]ownValue{}
	for _, f := range fields {
		o := ownValue{Same: true}
		for i, p := range ps {
			v := vals[i][f.Key]
			t := ownByLine{Portfolio: p.Name, Text: valueText(f, "", p.Assumptions, v)}
			if errs[i] != nil {
				t.Text = "its file does not load"
			}
			o.ByPortfolio = append(o.ByPortfolio, t)
			if i == 0 {
				o.Value = v
			} else if !sameValue(o.Value, v) {
				o.Same = false
			}
		}
		if len(ps) == 0 {
			continue
		}
		if o.Same {
			o.Text = o.ByPortfolio[0].Text
		} else {
			o.Value = nil
		}
		out[f.Key] = o
	}
	return out
}

// onAcross is each class feature's state across the classes that take its
// keys: on in a class when every key of its All has a value.
func onAcross(classes []stressClass) map[string]ownSwitch {
	out := map[string]ownSwitch{}
	for _, ft := range classFeatures {
		o := ownSwitch{Same: true, ByPortfolio: []ownByLine{}}
		first := true
		for _, c := range classes {
			if len(ft.All) == 0 || !c.takesKey(ft.All[0]) {
				continue
			}
			on := !slices.ContainsFunc(ft.All, func(k string) bool { return c.values[k] == nil })
			o.ByPortfolio = append(o.ByPortfolio, ownByLine{Portfolio: c.portfolio, Class: c.className(), Type: c.typeWord(), Text: onWord(on), On: &on})
			switch {
			case first:
				o.On, first = on, false
			case on != o.On:
				o.Same = false
			}
		}
		if !first {
			if !o.Same {
				o.On = false
			}
			out[ft.Name] = o
		}
	}
	return out
}

// addStressBase adds to a one-portfolio stress's answer its classes'
// values (by_class), the classes' one value of a key where its base gives
// none and they agree (base_values, with the class's file as its source),
// and its operators' results.
func (s *Server) addStressBase(resp *docResp, sch documentSchema, path string) {
	classes := s.stressClasses(s.stressScope(path, false), sch)
	if len(classes) == 0 {
		return
	}
	resp.ByClass = ownAcross(sch, classes, false)
	// A table a class's value reads (from_table) is named from the stress's
	// folder, as the page reads the stress's values (SN3a).
	for key, o := range resp.ByClass {
		i := 0
		for _, c := range classes {
			if !c.takesKey(key) {
				continue
			}
			if i < len(o.ByClass) && c.spec.Assumptions != "" {
				o.ByClass[i].Value = rebaseReads(o.ByClass[i].Value, filepath.Dir(c.spec.Assumptions), filepath.Dir(path))
			}
			i++
		}
		if o.Same && len(o.ByClass) > 0 {
			o.Value = o.ByClass[0].Value
		}
		resp.ByClass[key] = o
	}
	if resp.BaseValues == nil {
		resp.BaseValues = map[string]any{}
	}
	if resp.Sources == nil {
		resp.Sources = map[string]string{}
	}
	for key, o := range resp.ByClass {
		if resp.BaseValues[key] != nil {
			continue
		}
		if o.Same {
			resp.BaseValues[key] = o.Value
			for _, c := range classes {
				if c.takesKey(key) && c.spec.Assumptions != "" && c.values[key] != nil {
					resp.Sources[key] = filepath.Base(c.spec.Assumptions)
					break
				}
			}
		}
	}
	resp.Result = stressResults(sch, resp.Operators, resp.ByClass, resp.BaseValues, "each class's own")
	// The class features' state in the base, class by class (the
	// switch's Base, SN3a): own_on, as an every-portfolio file's; base_on
	// those on in every class that takes them.
	resp.OwnOn = onAcross(classes)
	for name, o := range resp.OwnOn {
		if o.Same && o.On {
			resp.BaseOn = append(resp.BaseOn, name)
		}
	}
	slices.Sort(resp.BaseOn)
}

// addAllPortfoliosBase adds to an every-portfolio file's answer each class
// key's base across every class of the portfolios the projection selects
// (own), each class feature's (own_on) and its operators' results.
func (s *Server) addAllPortfoliosBase(resp *docResp, sch documentSchema) {
	scope := s.stressScope("", true)
	classes := s.stressClasses(scope, sch)
	resp.Own = ownAcross(sch, classes, true)
	for k, o := range portfoliosOwn(sch, scope) {
		resp.Own[k] = o
	}
	resp.OwnOn = onAcross(classes)
	base := map[string]any{}
	for k, o := range resp.Own {
		if o.Same {
			base[k] = o.Value
		}
	}
	resp.Result = stressResults(sch, resp.Operators, resp.Own, base, "each portfolio's own")
}

// stressResults are the operators' results in words (SN1a's
// opResultsIn over the stress's fields): over the base's value, or
// spread ("each class's own × 1.5") for a key whose classes differ.
func stressResults(sch documentSchema, ops map[string]fieldOp, own map[string]ownValue, base map[string]any, spread string) map[string]string {
	return opResultsIn(fieldIn(sch), ops, base, func(k string) bool {
		o, ok := own[k]
		return ok && !o.Same
	}, spread)
}

// fieldIn is a schema's field by key.
func fieldIn(sch documentSchema) func(string) (assumptionField, bool) {
	return func(k string) (assumptionField, bool) {
		for _, f := range sch.Fields {
			if f.Key == k {
				return f, true
			}
		}
		return assumptionField{}, false
	}
}

// assetScopeResp is what a sensitivity's asset stress reaches: each
// portfolio and its classes.
type assetScopeResp struct {
	Portfolios []stressScopePortfolio `json:"portfolios"`
}

type stressScopePortfolio struct {
	Name    string             `json:"name"`
	Classes []stressScopeClass `json:"classes"`
}

type stressScopeClass struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Route string `json:"route"`
	// Portfolio is the class's portfolio (a stress page's, SN3a).
	Portfolio string `json:"portfolio,omitempty"`
}

// assetScope answers GET /api/sensitivities/asset-scope?path=&name=: the
// portfolios the sensitivity name of the sensitivities file at path (the
// run's when blank) reaches with its asset stress (every portfolio the run
// selects for all_portfolios, each one it names under portfolios), and
// each one's classes with their type and page. A sensitivity that changes
// only the strategy reaches no class; one that is not in the file, none.
func (s *Server) assetScope(r *http.Request) (any, error) {
	q := r.URL.Query()
	path := q.Get("path")
	if path == "" {
		_, ctx, err := s.sensContext()
		if err != nil {
			return nil, err
		}
		path = ctx.Path
	}
	out := assetScopeResp{Portfolios: []stressScopePortfolio{}}
	list, err := runner.LoadSensitivities(path)
	if err != nil {
		return out, nil
	}
	i := slices.IndexFunc(list, func(x runner.Sensitivity) bool { return x.Name == q.Get("name") })
	if i < 0 {
		return out, nil
	}
	x := list[i]
	var ps []assets.PortfolioSpec
	if x.AllPortfolios != "" {
		ps = s.stressScope("", true)
	} else {
		for _, name := range x.PortfolioOrder {
			for _, p := range s.stressScope(x.Portfolios[name], false) {
				if p.Name == name {
					ps = append(ps, p)
				}
			}
		}
	}
	for _, p := range ps {
		sp := stressScopePortfolio{Name: p.Name, Classes: []stressScopeClass{}}
		for _, k := range p.Classes {
			c := stressClass{spec: k, types: k.LayerTypes()}
			sp.Classes = append(sp.Classes, stressScopeClass{Name: c.className(), Type: c.typeWord(), Route: "#/asset/" + url.PathEscape(c.className())})
		}
		out.Portfolios = append(out.Portfolios, sp)
	}
	return out, nil
}
