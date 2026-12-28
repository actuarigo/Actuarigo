package gui

// A sensitivity's own page and the list's rows (SN3b,
// SN3b_list_new_and_sensitivity_page; SN_overview P10, P11, P12): the
// words are the server's, never built in the browser.
//
//   - GET /api/sensitivities/changes?name=: sensitivityPage, the page's
//     Changes rows (SN1a's, each every-product row with its effects on
//     each product), the summary, the kind, the one note, the Pages rows
//     (each file it has or can have, with how many inputs it changes; the
//     Strategy row's place, which draws SN3a's strategyRow).
//   - GET /api/sensitivities/changes (no name): sensitivityList, the
//     list's row per sensitivity: its summary and kind.
//   - POST /api/sensitivities/target: a file added to a sensitivity (a
//     product's, every product's, a portfolio's, every portfolio's), as
//     New sensitivity makes them. Its strategy is SN3a's POST
//     /api/sensitivities/strategy (sensitivity_stress.go).
//   - POST /api/sensitivities/rename: a sensitivity renamed, its files
//     with it when asked; each projection running it by name follows.

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// The keys of changesOf's counts: a sensitivity's every-product file, a
// line's (countLine + the line), its every-portfolio file, a portfolio's
// (countPortfolio + the portfolio), its strategy and its financials.
const (
	countAllLines      = "all_lines"
	countLine          = "line:"
	countAllPortfolios = "all_portfolios"
	countPortfolio     = "portfolio:"
	countStrategy      = "strategy"
	countFinancials    = "financials"
)

// assetCountKey is the count an asset row (assetChanges's, by its Where)
// adds to.
func assetCountKey(where string) string {
	switch where {
	case whereEveryPortfolio:
		return countAllPortfolios
	case "Strategy":
		return countStrategy
	case "Financials":
		return countFinancials
	}
	return countPortfolio + where
}

// pageRow is a change row on the sensitivity's page: an every-product
// row with, under it, what it does to each product (SN3b §1.2: the
// server's sentences, effectSentences).
type pageRow struct {
	changeRow
	Effects []string `json:"effects,omitempty"`
}

// withEffects puts under each every-product row the server's sentences on
// what it does to each product (effectSentences, by the key each is
// about); a sentence no row's key matches goes under the last of them.
func (s *Server) withEffects(x runner.Sensitivity, ctx sensitivitiesResp, rows []changeRow) []pageRow {
	out := make([]pageRow, len(rows))
	var every []int
	for i, r := range rows {
		out[i].changeRow = r
		if r.Where == whereEveryProduct {
			every = append(every, i)
		}
	}
	if len(every) == 0 {
		return out
	}
	var lines []projection.Line
	for _, l := range ctx.Lines {
		lines = append(lines, projection.Line{Name: l.Name, Product: l.Product, Assumptions: l.Assumptions})
	}
	effects, err := runner.AllLinesEffects(x.AllLines, lines, x.Lines)
	if err != nil {
		return out
	}
	under := func(key string) int {
		for _, i := range every {
			if k := rows[i].Key; k == key || strings.HasPrefix(k, key+".") || strings.HasPrefix(key, k+".") {
				return i
			}
		}
		return every[len(every)-1]
	}
	still := notChanged(effects)
	for _, k := range slices.Sorted(maps.Keys(still)) {
		i := under(k)
		out[i].Effects = append(out[i].Effects, still[k])
	}
	for _, e := range effects {
		for _, k := range e.NotApplied {
			i := under(k)
			out[i].Effects = append(out[i].Effects, effectSentences(runner.AllLinesEffect{Line: e.Line, Product: e.Product, NotApplied: []string{k}}).Text...)
		}
		for _, r := range e.Replaced {
			i := under(r.Key)
			out[i].Effects = append(out[i].Effects, effectSentences(runner.AllLinesEffect{Line: e.Line, Product: e.Product, Replaced: []runner.ReplacedValue{r}}).Text...)
		}
	}
	return out
}

// The kinds of thing a sensitivity changes, as the list's filter names
// them, and their words.
const (
	kindLiability = "liability"
	kindAsset     = "asset"
)

// kindsOf are the kinds a sensitivity's changes are (none while it
// changes nothing), and their word on the list.
func kindsOf(n map[string]int) ([]string, string) {
	liab, asset := false, false
	for k, c := range n {
		if c == 0 {
			continue
		}
		if k == countAllLines || strings.HasPrefix(k, countLine) {
			liab = true
		} else {
			asset = true
		}
	}
	switch {
	case liab && asset:
		return []string{kindLiability, kindAsset}, "Liability and asset"
	case liab:
		return []string{kindLiability}, "Liability"
	case asset:
		return []string{kindAsset}, "Asset"
	}
	return []string{}, ""
}

// placeWords is where a change row is, inside a sentence: "every
// product", "fda", "every portfolio", "the financials".
func placeWords(where string) string {
	switch where {
	case whereEveryProduct:
		return "every product"
	case whereEveryPortfolio:
		return "every portfolio"
	case "Financials":
		return "the financials"
	}
	return where
}

// summaryOf is a sensitivity's changes in a few words, the list's small
// line: one change in full ("Lapse scale × 1.1 on every product"), else
// how many on each place ("3 inputs on fda, 1 on every portfolio"); a
// strategy by what it runs ("Strategy: a variant"); "changes nothing yet".
func summaryOf(x runner.Sensitivity, rows []changeRow) string {
	if len(rows) == 0 {
		return "changes nothing yet"
	}
	strategy := "Strategy: " + x.Strategy
	if x.StrategyFile != "" && filepath.Ext(x.Strategy) != "" {
		strategy = "Strategy: a variant"
	}
	if len(rows) == 1 {
		r := rows[0]
		if r.Where == "Strategy" {
			return strategy
		}
		return sensChangeWords(r) + " " + r.Text + " on " + placeWords(r.Where)
	}
	var order []string
	count := map[string]int{}
	for _, r := range rows {
		if count[r.Where] == 0 {
			order = append(order, r.Where)
		}
		count[r.Where]++
	}
	var parts []string
	for _, w := range order {
		if w == "Strategy" {
			parts = append(parts, strategy)
			continue
		}
		n := count[w]
		word := ""
		if len(parts) == 0 || strings.HasPrefix(parts[len(parts)-1], "Strategy:") {
			word = " inputs"
			if n == 1 {
				word = " input"
			}
		}
		parts = append(parts, fmt.Sprintf("%d%s on %s", n, word, placeWords(w)))
	}
	return strings.Join(parts, ", ")
}

// sensListRow is one sensitivity on the list.
type sensListRow struct {
	Name    string   `json:"name"`
	Summary string   `json:"summary"`
	Kinds   []string `json:"kinds"`
	Kind    string   `json:"kind"` // the muted word: Liability, Asset, Liability and asset
	// Missing: a file it names cannot be found (Summary says which; the
	// one red the list may show).
	Missing bool `json:"missing,omitempty"`
}

// missingWords names the files that cannot be found: "File can't be
// found: fda_dup.yaml".
func missingWords(missing map[string]string) string {
	var names []string
	for _, b := range missing {
		if !slices.Contains(names, b) {
			names = append(names, b)
		}
	}
	slices.Sort(names)
	if len(names) == 1 {
		return "File can't be found: " + names[0]
	}
	return "Files can't be found: " + strings.Join(names, ", ")
}

// sensitivityList is the list's rows, in the file's order.
func (s *Server) sensitivityList(path string, ctx sensitivitiesResp) (any, error) {
	out := []sensListRow{}
	if !s.files().Exists(path) {
		return map[string]any{"sensitivities": out, "messages": []message{}}, nil
	}
	list, err := runner.LoadSensitivities(path)
	if err != nil {
		// The file does not read: said as Home says it (SN3b QA).
		return map[string]any{"sensitivities": out, "messages": []message{}, "file_error": uiErr(err)}, nil
	}
	msgs := []message{}
	for _, x := range list {
		rows, m, n, missing := s.changesOf(x, ctx)
		kinds, kind := kindsOf(n)
		r := sensListRow{Name: x.Name, Summary: summaryOf(x, rows), Kinds: kinds, Kind: kind}
		if len(missing) > 0 {
			r.Summary, r.Missing = missingWords(missing), true
		}
		out = append(out, r)
		msgs = append(msgs, m...)
	}
	return map[string]any{"sensitivities": out, "messages": msgs}, nil
}

// sensPageRow is a row of the sensitivity's Pages group: a file it has,
// or can have (Add).
type sensPageRow struct {
	ID    string `json:"id"`   // products, product:<line>, portfolios, portfolio:<name>, strategy, financials
	Kind  string `json:"kind"` // liability or asset
	Label string `json:"label"`
	Small string `json:"small,omitempty"` // a product's type
	Text  string `json:"text"`            // "Changes 3 inputs", "Changes nothing yet", "Not changed"
	Href  string `json:"href,omitempty"`  // its page; "" when not changed
	// Missing: the file it names cannot be found (Text says so).
	Missing bool `json:"missing,omitempty"`
	// Add is the target request (POST /api/sensitivities/target) that
	// makes its file, when it has none.
	Add map[string]any `json:"add,omitempty"`
}

// inputsWords is how many inputs a file changes, in words.
func inputsWords(n int) string {
	switch n {
	case 0:
		return "Changes nothing yet"
	case 1:
		return "Changes 1 input"
	}
	return fmt.Sprintf("Changes %d inputs", n)
}

// sensitivityPage is a sensitivity's page: its changes and the pages it
// can change.
func (s *Server) sensitivityPage(x runner.Sensitivity, ctx sensitivitiesResp) map[string]any {
	rows, msgs, n, missing := s.changesOf(x, ctx)
	kinds, kind := kindsOf(n)
	note := ""
	if len(kinds) == 2 {
		note = "Changes both liabilities and assets."
	}
	// A file that cannot be found: the run stops on it.
	stop := ""
	if len(missing) > 0 {
		stop = missingWords(missing) + ". The run stops on it until it is there again or the sensitivity no longer names it."
	}
	pages := []sensPageRow{}
	key := map[string]string{"products": countAllLines, "portfolios": countAllPortfolios, "financials": countFinancials}
	page := func(id, kind, label, small, file string, count int, href string, add map[string]any) {
		r := sensPageRow{ID: id, Kind: kind, Label: label, Small: small, Text: "Not changed", Add: add}
		k := key[id]
		if rest, ok := strings.CutPrefix(id, "product:"); ok {
			k = countLine + rest
		} else if rest, ok := strings.CutPrefix(id, "portfolio:"); ok {
			k = countPortfolio + rest
		}
		switch {
		case missing[k] != "":
			r.Text, r.Add, r.Missing = "File can't be found: "+missing[k], nil, true
		case file != "":
			r.Text, r.Href, r.Add = inputsWords(count), href, nil
		}
		pages = append(pages, r)
	}
	name := url.PathEscape(x.Name)
	page("products", kindLiability, whereEveryProduct, "", x.AllLines, n[countAllLines], "#/sensitivity/"+name+"/"+everyProductRoute, map[string]any{"target": "all_lines"})
	for _, l := range ctx.Lines {
		page("product:"+l.Name, kindLiability, l.Name, productLabel(l.Product), x.Lines[l.Name], n[countLine+l.Name], "#/sensitivity/"+name+"/product/"+url.PathEscape(l.Name), map[string]any{"target": "line", "line": l.Name})
	}
	ps, _, _ := modelAssets(s.files(), s.modelPath())
	if len(ps) > 0 || x.AllPortfolios != "" || len(x.PortfolioOrder) > 0 || x.Strategy != "" {
		// The asset pages, under the sensitivity's (SN3a's routes).
		page("portfolios", kindAsset, whereEveryPortfolio, "", x.AllPortfolios, n[countAllPortfolios], "#/sensitivity/"+name+"/"+everyPortfolioRoute, map[string]any{"target": "all_portfolios"})
		for _, p := range ps {
			page("portfolio:"+p.Name, kindAsset, p.Name, "", x.Portfolios[p.Name], n[countPortfolio+p.Name], "#/sensitivity/"+name+"/portfolio/"+url.PathEscape(p.Name), map[string]any{"target": "portfolio", "portfolio": p.Name})
		}
		// The Strategy row: SN3a's (sensasset.js strategyRow), placed by
		// the page; its own page is the strategy's.
		pages = append(pages, sensPageRow{ID: "strategy", Kind: kindAsset, Label: "Strategy", Href: "#/sensitivity/" + name + "/strategy"})
	}
	if x.Financials != "" {
		page("financials", kindAsset, "Financials", "", x.Financials, n[countFinancials], "#/sensitivity/"+name+"/financials", nil)
	}
	return map[string]any{"name": x.Name, "rows": s.withEffects(x, ctx, rows), "messages": msgs, "summary": summaryOf(x, rows), "kinds": kinds, "kind": kind,
		"note": note, "stop": stop, "pages": pages}
}

// namedByOthers are the files the sensitivities but name name (cleaned
// paths): a file two of them name is never moved, removed or reused for
// one of them alone.
func namedByOthers(list []sensitivityForm, name string) map[string]bool {
	out := map[string]bool{}
	for _, x := range list {
		if x.Name == name {
			continue
		}
		for _, p := range x.Lines {
			out[filepath.Clean(p)] = true
		}
		for _, p := range x.Portfolios {
			out[filepath.Clean(p)] = true
		}
		for _, p := range []string{x.AllLines, x.Financials, x.AllPortfolios, x.StrategyFile} {
			if p != "" {
				out[filepath.Clean(p)] = true
			}
		}
	}
	return out
}

// freePath is p, or p with _2, _3… before its extension when a file is
// there already (a removed sensitivity's files stay on disk: a new one of
// its name is not refused for them).
func freePath(files Files, p string, also []string) string {
	ext := filepath.Ext(p)
	stem := strings.TrimSuffix(p, ext)
	for i := 1; ; i++ {
		q := p
		if i > 1 {
			q = fmt.Sprintf("%s_%d%s", stem, i, ext)
		}
		if !files.Exists(q) && !slices.Contains(also, q) {
			return q
		}
	}
}

// targetReq adds a file to a sensitivity (its strategy is SN3a's POST
// /api/sensitivities/strategy).
type targetReq struct {
	Path      string `json:"path" path:"file"`
	Name      string `json:"name"`
	Target    string `json:"target"` // all_lines, line, all_portfolios, portfolio
	Line      string `json:"line,omitempty"`
	Portfolio string `json:"portfolio,omitempty"`
}

// sensitivityTarget answers POST /api/sensitivities/target: {ok, href,
// errors}; href the new file's page.
func (s *Server) sensitivityTarget(r *http.Request) (any, error) {
	req, err := decode[targetReq](r)
	if err != nil {
		return nil, err
	}
	_, ctx, err := s.sensContext()
	if err != nil {
		return failed(err), nil
	}
	if req.Path == "" {
		req.Path = ctx.Path
	}
	got, err := runner.LoadSensitivities(req.Path)
	if err != nil {
		return failed(err), nil
	}
	list := make([]sensitivityForm, len(got))
	for i, x := range got {
		list[i] = formOf(x)
	}
	i := slices.IndexFunc(list, func(x sensitivityForm) bool { return x.Name == req.Name })
	if i < 0 {
		return failed(fmt.Errorf("no sensitivity %q in %s", req.Name, filepath.Base(req.Path))), nil
	}
	x := &list[i]
	if x.Lines == nil {
		x.Lines = map[string]string{}
	}
	sensDir := filepath.Join(filepath.Dir(req.Path), "sens")
	name := url.PathEscape(x.Name)
	var path, body, href string
	switch req.Target {
	case "all_lines":
		if x.AllLines != "" {
			return failed(errors.New("it changes every product already")), nil
		}
		path, body = allLinesFile(sensDir, x.Name)
		path = freePath(s.files(), path, nil)
		x.AllLines, href = path, "#/sensitivity/"+name+"/"+everyProductRoute
	case "line":
		if x.Lines[req.Line] != "" {
			return failed(fmt.Errorf("it changes %s already", req.Line)), nil
		}
		path, body, err = lineFile(ctx, sensDir, x.Name, req.Line)
		if err != nil {
			return failed(err), nil
		}
		path = freePath(s.files(), path, nil)
		x.Lines[req.Line], x.LineOrder, href = path, append(x.LineOrder, req.Line), "#/sensitivity/"+name+"/product/"+url.PathEscape(req.Line)
	case "all_portfolios", "portfolio":
		cr := createSensReq{Path: req.Path, Name: x.Name}
		switch req.Target {
		case "all_portfolios":
			if x.AllPortfolios != "" {
				return failed(errors.New("it changes every portfolio already")), nil
			}
			cr.AllPortfolios = true
		case "portfolio":
			if x.Portfolios[req.Portfolio] != "" {
				return failed(fmt.Errorf("it changes %s already", req.Portfolio)), nil
			}
			cr.Portfolios = []string{req.Portfolio}
		}
		add := sensitivityForm{Lines: map[string]string{}}
		made, err := s.assetStress(cr, sensDir, &add)
		if err != nil {
			return failed(err), nil
		}
		if len(made) == 1 {
			path, body = freePath(s.files(), made[0][0], nil), made[0][1]
		}
		switch {
		case add.AllPortfolios != "":
			x.AllPortfolios, href = path, "#/sensitivity/"+name+"/"+everyPortfolioRoute
		case len(add.PortfolioOrder) > 0:
			if x.Portfolios == nil {
				x.Portfolios = map[string]string{}
			}
			x.Portfolios[req.Portfolio], x.PortfolioOrder, href = path, append(x.PortfolioOrder, req.Portfolio), "#/sensitivity/"+name+"/portfolio/"+url.PathEscape(req.Portfolio)
		}
	default:
		return failed(fmt.Errorf("no target %q", req.Target)), nil
	}
	if path != "" {
		if err := s.files().Write(path, []byte(body)); err != nil {
			return failed(err), nil
		}
	}
	if err := s.writeSensitivities(req.Path, list); err != nil {
		return failed(err), nil
	}
	return map[string]any{"ok": true, "errors": []string{}, "href": href}, nil
}

// renameReq renames a sensitivity; Files renames its files with it.
type renameReq struct {
	Path  string `json:"path" path:"file"`
	From  string `json:"from"`
	To    string `json:"to"`
	Files bool   `json:"files"`
}

// sensitivityRename answers POST /api/sensitivities/rename: the name in
// the sensitivities file (the run file's link to it untouched); each
// projection naming it in its sensitivities to run follows; with Files,
// each file of its named after it (<x>_<from>.yaml, as New sensitivity
// makes them) is renamed, its basis name with it. Its results go to a
// folder of the new name on the next run.
func (s *Server) sensitivityRename(r *http.Request) (any, error) {
	req, err := decode[renameReq](r)
	if err != nil {
		return nil, err
	}
	_, ctx, err := s.sensContext()
	if err != nil {
		return failed(err), nil
	}
	if req.Path == "" {
		req.Path = ctx.Path
	}
	got, err := runner.LoadSensitivities(req.Path)
	if err != nil {
		return failed(err), nil
	}
	list := make([]sensitivityForm, len(got))
	for i, x := range got {
		list[i] = formOf(x)
	}
	i := slices.IndexFunc(list, func(x sensitivityForm) bool { return x.Name == req.From })
	switch {
	case i < 0:
		return failed(fmt.Errorf("no sensitivity %q in %s", req.From, filepath.Base(req.Path))), nil
	case !productName.MatchString(req.To):
		return failed(fmt.Errorf("name %q may use only letters, digits, _ and -", req.To)), nil
	case strings.EqualFold(req.To, "base") || slices.ContainsFunc(list, func(x sensitivityForm) bool {
		return !strings.EqualFold(x.Name, req.From) && strings.EqualFold(x.Name, req.To)
	}):
		return failed(fmt.Errorf("name %q is already used", req.To)), nil
	}
	x := &list[i]
	type move struct{ from, to, body string }
	var moves []move
	if req.Files {
		var taken []string
		// A file another sensitivity names too stays where it is, and this
		// one keeps naming it: renaming it would take it from the other.
		shared := namedByOthers(list, req.From)
		rename := func(p string) string {
			base := filepath.Base(p)
			stem, ok := strings.CutSuffix(base, "_"+req.From+filepath.Ext(base))
			if p == "" || !ok || shared[filepath.Clean(p)] {
				return p
			}
			to := freePath(s.files(), filepath.Join(filepath.Dir(p), stem+"_"+req.To+filepath.Ext(base)), taken)
			raw, err := s.files().Read(p)
			if err != nil {
				return p
			}
			body := string(raw)
			if old := stem + " " + req.From; strings.Contains(body, "\nbasis_name: "+yamlString(old)+"\n") {
				body = replaceTopKey(body, "basis_name", yamlString(stem+" "+req.To))
			}
			taken = append(taken, to)
			moves = append(moves, move{p, to, body})
			return to
		}
		for _, l := range x.LineOrder {
			x.Lines[l] = rename(x.Lines[l])
		}
		x.AllLines, x.Financials, x.AllPortfolios = rename(x.AllLines), rename(x.Financials), rename(x.AllPortfolios)
		for _, p := range x.PortfolioOrder {
			x.Portfolios[p] = rename(x.Portfolios[p])
		}
		if x.Strategy != "" && !s.modelStrategy(x.Strategy) {
			if to := rename(x.StrategyFile); to != x.StrategyFile {
				x.Strategy, x.StrategyFile = relTo(filepath.Dir(req.Path), to), to
			}
		}
	}
	x.Name = req.To
	for _, m := range moves {
		if err := s.files().Write(m.to, []byte(m.body)); err != nil {
			return failed(err), nil
		}
	}
	if err := s.writeSensitivities(req.Path, list); err != nil {
		return failed(err), nil
	}
	for _, m := range moves {
		_ = s.files().Remove(m.from) // the copy is written and named: a file left behind is harmless
	}
	// A projection running it by name runs it under its new name.
	for _, p := range s.projections().Projections {
		if !slices.Contains(p.rf.SensitivitiesRun, req.From) || p.rf.Sensitivities == "" || filepath.Clean(resolve(filepath.Dir(p.RunFile), p.rf.Sensitivities)) != filepath.Clean(req.Path) {
			continue
		}
		rf := p.rf
		rf.SensitivitiesRun = slices.Clone(rf.SensitivitiesRun)
		for j, n := range rf.SensitivitiesRun {
			if n == req.From {
				rf.SensitivitiesRun[j] = req.To
			}
		}
		if err := s.writeRunFile(p.RunFile, rf); errors.Is(err, errNoRunFile) {
			continue // gone since it was listed: nothing to update
		} else if err != nil {
			return failed(err), nil
		}
	}
	return map[string]any{"ok": true, "errors": []string{}, "name": req.To}, nil
}
