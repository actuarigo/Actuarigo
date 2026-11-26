package gui

// What a sensitivity changes on the asset side, in words (SN1b §4): the
// asset rows of SN1a's GET /api/sensitivities/changes
// (sensitivity_changes.go, changeRow). Each input an every-portfolio file
// or a portfolio's stress sets, by where it applies and the class page's
// section ("Every portfolio · Credit · Net default rate: × 1.5"); the
// strategy it runs (a model's, none, or a variant and what the variant
// sets); what a financials override sets and the asset file it points at.
// No engine key: labels and SN1a's words (valueText, opWords). Each href is the input's place under the sensitivity's
// page, as SN1a's are (changeHref): the class page's section for a class
// key, the portfolio's page, the strategy's, the statements'.

import (
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The asset places under a sensitivity's page (SN3a's).
const (
	whereEveryPortfolio = "Every portfolio"
	everyPortfolioRoute = "portfolios" // SN3a's route
)

// sensHref is the route to an input (key; "" for none) at rest under the
// sensitivity name's page.
func sensHref(name, rest, key string) string {
	h := "#/sensitivity/" + url.PathEscape(name) + "/" + rest
	if key != "" {
		h += "?field=" + url.QueryEscape(key)
	}
	return h
}

// assetChanges are a sensitivity's asset rows: its every-portfolio file's,
// each portfolio's stress's, its strategy's and its financials'.
func (s *Server) assetChanges(x runner.Sensitivity) ([]changeRow, []message) {
	rows, msgs := []changeRow{}, []message{}
	stress, _ := schemaFor(docPortfolioStress)
	if x.AllPortfolios != "" {
		if resp, err := s.loadAllPortfoliosDoc(x.AllPortfolios); err != nil {
			msgs = append(msgs, uiMessage(err))
		} else {
			rows = append(rows, stressRows(x.Name, whereEveryPortfolio, everyPortfolioRoute, stress, resp, s.stressScope("", true))...)
		}
	}
	for _, name := range x.PortfolioOrder {
		path := x.Portfolios[name]
		resp, err := s.loadDoc(docPortfolioStress, path, "")
		if err != nil {
			msgs = append(msgs, uiMessage(err))
			continue
		}
		var scope []assets.PortfolioSpec
		for _, p := range s.stressScope(path, false) {
			if p.Name == name {
				scope = append(scope, p)
			}
		}
		rows = append(rows, stressRows(x.Name, name, "portfolio/"+url.PathEscape(name), stress, resp, scope)...)
	}
	if x.Strategy != "" {
		rows = append(rows, s.strategyRows(x)...)
	}
	if x.Financials != "" {
		rows = append(rows, s.financialsRows(x.Name, x.Financials)...)
	}
	return rows, msgs
}

// stressRows are the rows of a portfolio stress's answer (an
// every-portfolio file's, or a portfolio's, at route under the
// sensitivity name's page): each field it sets, under the section of the
// class page that draws it (the portfolio page's for a portfolio-wide
// key), linking to the first class of the scope that takes it.
func stressRows(name, where, route string, sch documentSchema, resp *docResp, scope []assets.PortfolioSpec) []changeRow {
	var rows []changeRow
	set := setOf(resp.Overrides)
	for _, f := range sch.Fields {
		if !set[f.Key] {
			continue
		}
		row := changeRow{Where: where, Section: f.Section, Key: f.Key, Label: f.Name, Text: changeText(f, resp), Href: sensHref(name, route, f.Key)}
		if h, _, ok := classHome(f.Key, scope); ok {
			row.Section = h.sectionTitle()
			// SN3a's route: the class type's section the stress page
			// draws the key on (stressKeyRoute).
			if r, title, ok := stressKeyRoute(f.Key, scope); ok {
				row.Section, row.Href = title, sensHref(name, route+"/"+r, f.Key)
			}
			if h.Label != "" {
				row.Label = h.Label
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// changeText is the change a document makes to a field it sets, in words:
// its operator ("× 1.5"), its value against the base's ("0.1% → 0.2%"),
// or its value alone (an every-portfolio file, or no one base); "none" for
// a value blanked.
func changeText(f assumptionField, resp *docResp) string {
	if op, ok := resp.Operators[f.Key]; ok {
		return opWords(f, op)
	}
	now := valueText(f, "", resp.Path, resp.Values[f.Key])
	if b := resp.BaseValues[f.Key]; b != nil && !resp.AllLines {
		if was := valueText(f, "", resp.Path, b); was != now {
			return was + " → " + now
		}
	}
	return now
}

// stressKeyRoute is where a stress page over scope draws a class key
// (SN3a, stressLayout): the first class type of the scope, in the class
// types' order, whose page holds it; "class/<type>/<section>" and the
// section's title.
func stressKeyRoute(key string, scope []assets.PortfolioSpec) (string, string, bool) {
	has := map[string]bool{}
	for _, p := range scope {
		for _, k := range p.Classes {
			if t := stressPageTypeOf(k); t != "" {
				has[t] = true
			}
		}
	}
	for _, t := range classTypes {
		if !has[t.ID] {
			continue
		}
		for _, sec := range classLayout(t.ID).Sections {
			if slices.Contains(notStressSections, sec.ID) {
				continue
			}
			found := false
			one := pageLayout{Sections: []layoutSection{sec}}
			one.walk(func(it layoutItem, _ string) { found = found || it.Key == key })
			if found {
				return "class/" + url.PathEscape(t.ID) + "/" + sec.ID, sec.Title, true
			}
		}
	}
	return "", "", false
}

// classHome is the class page's home of a class file key on the first
// class of the scope whose type takes it (assetHomes), with that class.
func classHome(key string, scope []assets.PortfolioSpec) (assetHome, assets.ClassSpec, bool) {
	for _, p := range scope {
		for _, k := range p.Classes {
			types := k.LayerTypes()
			for _, h := range assetHomes {
				if len(h.Records) > 0 || h.Key != key {
					continue
				}
				if types == nil || slices.ContainsFunc(types, h.homeFor) {
					return h, k, true
				}
			}
		}
	}
	return assetHome{}, assets.ClassSpec{}, false
}

// sectionTitle is the title of the home's section on the class page.
func (h assetHome) sectionTitle() string {
	for _, si := range assetSectionInfo {
		if si.ID == h.Section {
			return si.Title
		}
	}
	return h.Section
}

// strategyRows are a sensitivity's strategy rows: the run's strategy and
// what it runs instead (a model's, none: hold to maturity), or a variant
// of it, each with what it reinvests in against the run's (the strategy
// describer's Buys); and each field the variant sets.
func (s *Server) strategyRows(x runner.Sensitivity) []changeRow {
	cur := ""
	if rf, err := loadRunFileOrDefault(s.prefs.RunFile); err == nil {
		cur = strings.TrimSpace(rf.Strategy)
	}
	if cur == "" {
		cur = "none"
	}
	model := s.modelPath()
	_, ss, _ := modelAssets(s.files(), model)
	buys := func(file string) string {
		if file == "" {
			return ""
		}
		return describeStrategy(s.files(), filepath.Dir(model), strategyForm{File: file}, "", nil).Buys
	}
	fileOf := func(name string) string {
		for _, st := range ss {
			if st.Name == name {
				return resolve(filepath.Dir(model), st.File)
			}
		}
		return ""
	}
	was := buys(fileOf(cur))
	instead := func(now string) string {
		switch {
		case now == "":
			return ""
		case was == "" || was == now:
			return ": buys " + now
		}
		return ": buys " + now + " instead of " + was
	}
	href := sensHref(x.Name, "strategy", "")
	if s.modelStrategy(x.Strategy) {
		row := changeRow{Where: "Strategy", Section: "Strategy", Label: "Strategy", Text: cur + " → " + x.Strategy + instead(buys(fileOf(x.Strategy))), Href: href}
		if strings.EqualFold(x.Strategy, "none") {
			row.Text = cur + " → none: every bond held to maturity, nothing bought"
		}
		return []changeRow{row}
	}
	rows := []changeRow{{Where: "Strategy", Section: "Strategy", Label: "Strategy", Text: cur + " → a variant" + instead(buys(x.StrategyFile)), Href: href}}
	sch, _ := schemaFor(docStrategy)
	resp, err := s.loadDoc(docStrategy, x.StrategyFile, "")
	if err != nil || resp.ExtendsPath == "" {
		return rows
	}
	set := setOf(resp.Overrides)
	for _, f := range sch.Fields {
		if !set[f.Key] {
			continue
		}
		text := changeText(f, resp)
		if f.Key == "weights" || f.Key == "targets" { // the mix: in the describer's words
			text = strings.TrimPrefix(instead(buys(x.StrategyFile)), ": buys ")
			if now, then, ok := strings.Cut(text, " instead of "); ok {
				text = then + " → " + now
			}
		}
		rows = append(rows, changeRow{Where: "Strategy", Section: f.Section, Key: f.Key, Label: f.Name, Text: text, Href: sensHref(x.Name, "strategy", f.Key)})
	}
	return rows
}

// financialsRows are a financials override's rows: each field it sets, and
// the asset file it points at (a legacy asset file) when it names one.
func (s *Server) financialsRows(name, path string) []changeRow {
	resp, err := s.loadDoc(docFinancials, path, "")
	if err != nil {
		return []changeRow{{Where: "Financials", Label: "Financial statements", Text: "cannot be read", Href: sensHref(name, "financials", "")}}
	}
	sch, _ := schemaFor(docFinancials)
	set := setOf(resp.Overrides)
	var rows []changeRow
	for _, f := range sch.Fields {
		if !set[f.Key] {
			continue
		}
		row := changeRow{Where: "Financials", Section: f.Section, Key: f.Key, Label: f.Name, Text: changeText(f, resp), Href: sensHref(name, "financials", f.Key)}
		if f.Kind == kindPath {
			if v, _ := resp.Values[f.Key].(string); v != "" {
				row.Text = filepath.Base(v)
				if f.Key == "assets" {
					row.Label, row.Href = "Asset portfolio", "#/sensitivities/assets/"+url.PathEscape(yamlx.Rel(path, v))
				}
			}
		}
		rows = append(rows, row)
	}
	return rows
}
