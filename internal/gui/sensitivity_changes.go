package gui

// A sensitivity's changes in words (SN1a §4,
// SN1a_what_a_sensitivity_writes, P10): the words are the server's, in
// labels (placeOf, uiMessage's label map), never assembled in the browser
// and never with an engine key.
//
//   - effectSentences: what an every-product file does on each line, as
//     GET /api/sensitivities/effects returns it beside its structured
//     fields: "fda · Mortality scalar: 1.00 × 1.1 = 1.1".
//   - GET /api/sensitivities/changes?path=&name=: for one sensitivity,
//     every input it changes, one row each, with where it lives and the
//     route to its field. The liability rows (every product, a product);
//     SN1b adds the asset rows (a portfolio, Strategy, Financials).

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// effectWords is an every-product file's effect on one line, with its
// sentences (Text) in labels.
type effectWords struct {
	runner.AllLinesEffect
	Text []string `json:"text"`
}

// keyLabel is a key's label on the pages (placeOf); a block of keys with
// no label of its own (lapse, universal_life) is named by the section of
// the product page its inputs are on ("Lapse inputs"), never by its key.
func keyLabel(key string) string {
	if p, ok := placeOf(key); ok {
		return p.label
	}
	if t := blockSection(key); t != "" {
		return t + " inputs"
	}
	return "some of its inputs"
}

// The run log and the load report name an input as the pages do.
func init() { runner.InputLabel, runner.PartLabel = inputLabel, partLabel }

// inputLabel is keyLabel, a number inside a block that is one input on the
// pages (a crediting block's floor) by the block's label and its own name.
func inputLabel(key string) string {
	for at := key; ; {
		if p, ok := placeOf(at); ok {
			if rest := strings.TrimPrefix(key[len(at):], "."); rest != "" {
				return p.label + " (" + strings.NewReplacer("_", " ", ".", " ").Replace(rest) + ")"
			}
			return p.label
		}
		i := strings.LastIndexByte(at, '.')
		if i < 0 {
			return keyLabel(key)
		}
		at = at[:i]
	}
}

// sensChangeLabel is a changed input's label as its page writes it
// (plainName: the Mortality page's "Scale", not "Mortality scalar"); its
// row names the section beside it (12-01 section 4).
func sensChangeLabel(f assumptionField) string {
	if f.Name != "" {
		return f.Name
	}
	return keyLabel(f.Key)
}

// sensChangeWords is a change's label in a sentence with no section beside
// it (the All sensitivities summary): the page's label, led by its
// section where the label alone does not name the input ("Mortality ›
// Scale").
func sensChangeWords(r changeRow) string {
	if f, ok := fieldByKey(r.Key); ok && r.Section != "" && f.Name != f.Label && r.Label == f.Name {
		return r.Section + " › " + r.Label
	}
	return r.Label
}

// blockSection is the section of the product page a block's inputs are
// on: its decrement's (the field whose composite it is), else the one
// most of its keys are on ("" when none is placed).
func blockSection(key string) string {
	for _, f := range assumptionFields {
		if f.Composite == key {
			if p, ok := placeOf(f.Key); ok {
				return strings.TrimPrefix(p.where, "on ")
			}
		}
	}
	count := map[string]int{}
	for k, p := range messageKeyPlaces() {
		if w := strings.TrimPrefix(p.where, "on "); w != "" && strings.HasPrefix(k, key+".") {
			count[w]++
		}
	}
	best := ""
	for _, w := range slices.Sorted(maps.Keys(count)) { // (in one order: a tie is always the same section)
		if count[w] > count[best] {
			best = w
		}
	}
	return best
}

// effectSentences says an every-product file's effect on a line in words; the
// products an operator does not change are said once an input (notChanged).
func effectSentences(e runner.AllLinesEffect) effectWords {
	out := effectWords{AllLinesEffect: e, Text: []string{}}
	for _, k := range e.NotApplied {
		out.Text = append(out.Text, fmt.Sprintf("%s (%s) does not take %s", e.Line, productLabel(e.Product), keyLabel(k)))
	}
	for _, r := range e.Replaced {
		label := keyLabel(r.Key)
		switch {
		case r.Op == "":
			out.Text = append(out.Text, fmt.Sprintf("%s's own %s (%s) is replaced by %s", e.Line, label, r.Was, r.Sets))
		case r.Was == "its default":
			out.Text = append(out.Text, defaultSentence(e.Line, label, r))
		case r.Was != "" && strings.ContainsAny(r.Was[:1], "-+0123456789."):
			out.Text = append(out.Text, fmt.Sprintf("%s · %s: %s %s = %s", e.Line, label, r.Was, r.Op, r.Result))
		default:
			out.Text = append(out.Text, fmt.Sprintf("%s · %s (%s): %s", e.Line, label, r.Was, r.Result))
		}
		if r.Then != "" {
			out.Text[len(out.Text)-1] += "; then its own change " + r.Then
		}
	}
	return out
}

// defaultSentence is an operator over a key a line does not set, in
// words: its default as a number when the key has one ("fda · Lapse
// scalar: 1 × 1.1 = 1.1 (its default)").
func defaultSentence(line, label string, r runner.ReplacedValue) string {
	f, ok := fieldByKey(r.Key)
	d, isNum := f.Default.(float64)
	sym, operand, _ := strings.Cut(r.Op, " ")
	x, err := yamlx.ParseFinite(strings.ReplaceAll(operand, "−", "-"))
	if !ok || !isNum || err != nil || sym != "×" && sym != "+" {
		return fmt.Sprintf("%s · %s: its default %s (it does not set its own)", line, label, r.Op)
	}
	o := fieldOp{Op: yamlx.TimesKey, Operand: x}
	if sym == "+" {
		o.Op = yamlx.PlusKey
	}
	return fmt.Sprintf("%s · %s: %s (its default; it does not set its own)", line, label, opResult(f, o, d))
}

// changeRow is one input a sensitivity changes.
type changeRow struct {
	Where   string `json:"where"`   // Every product, or the product's name
	Section string `json:"section"` // the section of the page the input is on
	Key     string `json:"key"`     // for tests and links; never shown
	Label   string `json:"label"`
	Text    string `json:"text"` // the change in words: "× 1.1", "5% → 6%", "table lapse_up.csv", "none"
	Href    string `json:"href"`
}

// The sensitivity page's routes (SN2b's): a product's sections, and the
// every-product file's.
const (
	whereEveryProduct = "Every product"
	everyProductRoute = "products"
)

// changeHref is the route to an input on a sensitivity's page: the
// product page's place for it (placeOf), under the sensitivity, its field
// named.
func changeHref(name, where, key string) (section, href string) {
	p, ok := placeOf(key)
	if !ok {
		return "", ""
	}
	// A key only a sensitivity's page draws (layout_sensitivity.go): its
	// section there.
	if id, title, ok := sensitivityPlace(key); ok && p.href == "" {
		p.where, p.href = "on "+title, "#/product/{line}/"+id
	}
	section = strings.TrimPrefix(p.where, "on ")
	rest, ok := strings.CutPrefix(p.href, "#/product/{line}/")
	if !ok {
		return section, ""
	}
	return section, "#/sensitivity/" + url.PathEscape(name) + "/" + where + "/" + rest + "?field=" + url.QueryEscape(key)
}

// docChanges are the rows of one liability file of a sensitivity: an
// override over a line's assumptions (base its values) or an every-product
// file (base nil).
func docChanges(d *docResp, name, line, product string, base map[string]any) []changeRow {
	var out []changeRow
	where, route := line, "product/"+line
	if d.AllLines {
		where, route = whereEveryProduct, everyProductRoute
	}
	for _, f := range assumptionFields {
		k := f.Key
		if k == "basis_name" || !slices.Contains(d.Overrides, k) {
			continue
		}
		var text string
		switch op, ok := d.Operators[k]; {
		case ok:
			text = opWords(f, op)
		case d.AllLines || base == nil:
			text = valueText(f, product, d.Path, d.Values[k])
		default:
			text = valueText(f, product, d.Path, base[k]) + " → " + valueText(f, product, d.Path, d.Values[k])
		}
		section, href := changeHref(name, route, k)
		out = append(out, changeRow{Where: where, Section: section, Key: k, Label: sensChangeLabel(f), Text: text, Href: href})
	}
	return out
}

// sensitivityChanges answers GET /api/sensitivities/changes?path=<the
// sensitivities file>&name=<a sensitivity>: {rows, messages} and the
// sensitivity's page (SN3b: summary, kind, note, pages, strategy;
// sensitivity_page.go). With no name, the list's: {sensitivities: [{name,
// summary, kinds, kind}], messages}.
func (s *Server) sensitivityChanges(r *http.Request) (any, error) {
	_, ctx, err := s.sensContext()
	if err != nil {
		return nil, err
	}
	q := r.URL.Query()
	path := q.Get("path")
	if path == "" {
		path = ctx.Path
	}
	if q.Get("name") == "" {
		return s.sensitivityList(path, ctx)
	}
	list, err := runner.LoadSensitivities(path)
	if err != nil {
		// The file does not read: said as Home says it, never as no
		// sensitivity (SN3b QA).
		return map[string]any{"file_error": uiErr(err)}, nil
	}
	i := slices.IndexFunc(list, func(x runner.Sensitivity) bool { return x.Name == q.Get("name") })
	if i < 0 {
		return nil, fmt.Errorf("no sensitivity %q in %s", q.Get("name"), filepath.Base(path))
	}
	out := s.sensitivityPage(list[i], ctx)
	// (UP2b) The valuations that take it as their prudent estimate.
	out["used_by"] = s.prudentEstimateUsers(path, list[i].Name)
	return out, nil
}

// changesOf are every input a sensitivity changes, one row each, how
// many each of its files changes (sensCount's keys), and the files it
// names that cannot be found (by the same keys: the file's name), which
// the run stops on.
func (s *Server) changesOf(x runner.Sensitivity, ctx sensitivitiesResp) ([]changeRow, []message, map[string]int, map[string]string) {
	rows, msgs, n := []changeRow{}, []message{}, map[string]int{}
	missing := s.missingFiles(x)
	if missing[countAllLines] != "" {
		x.AllLines = ""
	}
	if x.AllLines != "" {
		d, err := s.loadAllLinesDoc(x.AllLines)
		if err != nil {
			msgs = append(msgs, uiMessage(err))
		} else {
			got := docChanges(d, x.Name, "", "", nil)
			n[countAllLines] = len(got)
			rows = append(rows, got...)
		}
	}
	for _, line := range x.LineOrder {
		if missing[countLine+line] != "" {
			continue
		}
		product := ""
		if j := slices.IndexFunc(ctx.Lines, func(l sensLine) bool { return l.Name == line }); j >= 0 {
			product = ctx.Lines[j].Product
		}
		d, err := s.loadDoc(docLiability, x.Lines[line], product)
		if err != nil {
			msgs = append(msgs, uiMessage(err))
			continue
		}
		got := docChanges(d, x.Name, line, product, d.BaseValues)
		n[countLine+line] = len(got)
		rows = append(rows, got...)
	}
	// The asset side's (SN1b, sensassetchanges.go), its files that cannot
	// be found left out.
	ax := x
	if missing[countAllPortfolios] != "" {
		ax.AllPortfolios = ""
	}
	if missing[countFinancials] != "" {
		ax.Financials = ""
	}
	if missing[countStrategy] != "" {
		ax.Strategy, ax.StrategyFile = "", ""
	}
	ax.PortfolioOrder = slices.DeleteFunc(slices.Clone(x.PortfolioOrder), func(p string) bool { return missing[countPortfolio+p] != "" })
	assetRows, assetMsgs := s.assetChanges(ax)
	for _, r := range assetRows {
		n[assetCountKey(r.Where)]++
	}
	rows, msgs = append(rows, assetRows...), append(msgs, assetMsgs...)
	return rows, msgs, n, missing
}

// missingFiles are the files a sensitivity names that cannot be found, by
// changesOf's count keys: each one's name as the sensitivities file
// writes it.
func (s *Server) missingFiles(x runner.Sensitivity) map[string]string {
	out := map[string]string{}
	check := func(key, path string) {
		if path != "" && !s.files().Exists(path) {
			out[key] = filepath.Base(path)
		}
	}
	check(countAllLines, x.AllLines)
	for _, l := range x.LineOrder {
		check(countLine+l, x.Lines[l])
	}
	check(countAllPortfolios, x.AllPortfolios)
	for _, p := range x.PortfolioOrder {
		check(countPortfolio+p, x.Portfolios[p])
	}
	check(countFinancials, x.Financials)
	if x.Strategy != "" && !s.modelStrategy(x.Strategy) {
		check(countStrategy, x.StrategyFile)
	}
	return out
}
