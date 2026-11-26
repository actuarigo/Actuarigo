package gui

// Engine messages in the page's words (UI02_4, EM_1: messages use plain
// labels, never engine key names). Every engine message a page shows goes
// through uiMessage (an error) or uiText (a message already text): each
// key it names becomes its label, the input's place is returned beside it
// as a ref (the page links the message there), a decoder's quote of the
// file is cut to its line and column, a path to its file name (the full
// path kept for hovering), and the deprecated-key hints are dropped. The
// command line prints the engine's own text: only the GUI translates.
//
// The labels are the GUI's own, read once from every place that names
// an input: the product pages' layouts (their items' labels, and the
// inner keys a block field's widget draws, layoutItem.Parts), the
// assumption fields, the in-force fields, the projection, run, asset,
// portfolio, strategy, treaty and generator documents' rows (docmeta.go),
// and the prefixed forms the loaders write (a product block before a
// key, projection. before a projection key).

import (
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// message is an engine message as a page shows it: Text in the page's
// words, Title the same with the full paths (for hovering; "" when no
// path was shortened), Refs the inputs it names, in order.
type message struct {
	Text  string       `json:"text"`
	Title string       `json:"title,omitempty"`
	Refs  []messageRef `json:"refs,omitempty"`
}

// messageRef is an input a message names: its key, its label, where it
// lives in words ("on Crediting rates", "on the projection's Scenarios
// card") and the route to it. Href may hold {line} (the product the
// message is about), which the page fills in (model.js refHref); "" when
// the input has no page.
type messageRef struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Where string `json:"where,omitempty"`
	Href  string `json:"href,omitempty"`
}

// keyPlace is a key's label and where its input is.
type keyPlace struct {
	label, where, href string
}

var (
	keyPlacesOnce sync.Once
	keyPlaces     map[string]keyPlace
	optionValues  map[string]bool // the choices' values: a word that is one is a value, not a key
	blockPrefixes []string        // product blocks a loader writes before a key, longest first
)

// The places outside the product page.
const (
	whereScenarios  = "on the projection's Scenarios card"
	whereProjection = "on the projection's page"
	hrefProjection  = "#/projection" // the current projection's page
	hrefScenarios   = "#/projection?s=scenarios-card"
	whereInforce    = "on Policies › In-force file"
	hrefInforce     = "#/product/{line}/policies/inforce"
)

// messageKeyPlaces builds the one label map (keyPlaces), once.
func messageKeyPlaces() map[string]keyPlace {
	keyPlacesOnce.Do(func() {
		keyPlaces = map[string]keyPlace{}
		optionValues = map[string]bool{}
		for _, f := range assumptionFields {
			for _, o := range f.Options {
				optionValues[o] = true
			}
		}
		add := func(k, label, where, href string) {
			if label == "" || k == "" {
				return
			}
			if _, ok := keyPlaces[k]; ok {
				return
			}
			keyPlaces[k] = keyPlace{label, where, href}
		}
		// The product pages: each key where a layout places it, with the
		// page's label for it; a block field's inner keys by their parts.
		products := append([]string{}, projection.ProductTypes...)
		sort.Strings(products)
		labelOf := map[string]string{}
		for _, f := range assumptionFields {
			labelOf[f.Key] = f.Label
		}
		for _, p := range products {
			l := layoutFor(p)
			for _, sec := range l.Sections {
				where, href := "on "+sec.Title, "#/product/{line}/"+sec.ID
				one := pageLayout{Sections: []layoutSection{sec}}
				one.walk(func(it layoutItem, _ string) {
					if it.Key == "" || it.Kind == itemView || it.Kind == itemCrumb {
						return
					}
					label := labelOf[it.Key]
					if label == "" {
						label = it.Label
					}
					add(it.Key, label, where, href)
					for _, part := range it.Parts {
						add(it.Key+"."+part.Key, part.Label, where, href)
					}
				})
			}
		}
		for _, f := range assumptionFields {
			add(f.Key, f.Label, "", "")
		}
		for _, f := range projection.Catalogue() {
			add(f.Name, f.Label, whereInforce, hrefInforce)
		}
		for _, c := range assets.Catalogues() { // the holdings and cash flow files' fields
			for _, f := range c.Fields {
				add(f.Name, f.Label, "", "")
			}
		}
		// The projection's keys, as the projection file writes them and
		// as the loaders name them (projection.scenarios.interest).
		for k, m := range projectionMeta {
			where, href := whereProjection, hrefProjection
			if strings.HasPrefix(k, "scenarios.") {
				where, href = whereScenarios, hrefScenarios
			}
			add(k, m.Name, where, href)
			add("projection."+k, m.Name, where, href)
		}
		for k, m := range runMeta {
			add(k, m.Name, whereProjection, hrefProjection)
		}
		// The other documents' keys, and the liability lists' items
		// (strategies[].renewal.budget): no page of their own to link.
		for _, metas := range []map[string]meta{portfolioMeta, strategyMeta, assetMeta, treatyMeta, financialsMeta, planMeta, generatorMeta(), liabilityItemMeta, sensitivityMeta} {
			keys := make([]string, 0, len(metas))
			for k := range metas {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				add(k, metas[k].Name, "", "")
				for _, o := range metas[k].Options {
					optionValues[o] = true
				}
			}
		}
		seen := map[string]bool{}
		for _, p := range projection.ProductTypes {
			for _, b := range projection.ProductBlocks(p) {
				if !seen[b] {
					seen[b] = true
					blockPrefixes = append(blockPrefixes, b+".")
				}
			}
		}
		for _, f := range assumptionFields { // a block of a product type's own (fixed_indexed_annuity, account_value)
			if b, _, ok := strings.Cut(f.Key, "."); ok && f.Group == b && !seen[b] {
				seen[b] = true
				blockPrefixes = append(blockPrefixes, b+".")
			}
		}
		sort.Slice(blockPrefixes, func(i, j int) bool { return len(blockPrefixes[i]) > len(blockPrefixes[j]) })
	})
	return keyPlaces
}

// placeOf is the label and place of a key as a message writes it: the
// key itself, else without a product block's prefix (a key whose
// unprefixed form has a label), else without projection.; ok false when
// none has a label.
func placeOf(key string) (keyPlace, bool) {
	places := messageKeyPlaces()
	if p, ok := places[key]; ok {
		return p, true
	}
	for _, pre := range blockPrefixes {
		if rest, ok := strings.CutPrefix(key, pre); ok {
			if p, ok := places[rest]; ok {
				return p, true
			}
		}
	}
	if rest, ok := strings.CutPrefix(key, "projection."); ok {
		if p, ok := places[rest]; ok {
			return p, true
		}
	}
	return keyPlace{}, false
}

// keyChar is a character that continues a key (or a file name holding
// one).
func keyChar(r byte) bool {
	return r == '_' || r == '.' || r == '/' || r == '\\' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// The engine's phrasings the GUI says in its own words. Each runs on the
// message before its keys become labels.
var (
	// "(or the deprecated universal_life.interest_scenarios)": the command
	// line's hint for older files.
	deprecatedHint = regexp.MustCompile(`\s*\(or the deprecated [^)]*\)`)
	// "x reads a tenor, so give projection.scenarios.interest"; "reads
	// tenor 5y, so give"; "a floater needs the interest rate scenarios:
	// give projection.scenarios.interest"; "is a floater, so give".
	readsTenor    = regexp.MustCompile(`reads a tenor, so give `)
	readsTenorN   = regexp.MustCompile(`reads tenor (\S+), so give `)
	readsIndex    = regexp.MustCompile(`: reads index (\S+) from the index scenarios, so give `)
	needsScenario = regexp.MustCompile(`(?:, so give|: give) (projection\.scenarios\.(?:interest|index))\b`)
	chooseKey     = regexp.MustCompile(`(?:: choose |^choose |; choose )(projection\.scenarios\.(?:interest|index))\b`)
	// "fixed_indexed_annuity.strategies[0] (SP500_CAP).renewal.budget": an
	// item of a list, named.
	listItemKey = regexp.MustCompile(`\b(?:[a-z_]+\.)*([a-z_]+)\[(\d+)\](?: \(([^)]*)\))?((?:\.[a-z_]+)+)`)
	// A header column a file lacks, quoted as the file writes it: the
	// user's own name, never a label.
	quotedColumn = regexp.MustCompile(`column "[^"]*"`)
	cashflowID   = regexp.MustCompile(`cashflow_id (\S+) has`)
	// A US statutory basis with no method for a product (US4 question 10:
	// indexed UL and ISWL on the VM-20 chapter's net premium reserve).
	usStatNoMethod = regexp.MustCompile(`us_stat has no method for product ([a-z_]+)(?: yet \([^)]*\)|: not in this series \([^)]*\))?`)
	// A file that cannot be found or read (yamlx.FileError): its path is
	// kept, for the page names it as the product's file writes it
	// (model.js fileError).
	fileMessage = regexp.MustCompile(`cannot be (found|read)`)
)

// itemWords are the liability lists' items in words.
var itemWords = map[string]string{
	"strategies": "strategy", "secondary_guarantees": "secondary guarantee", "riders": "rider", "glwb": "income rider",
	"survival_benefits": "survival benefit", "treaties": "treaty", "templates": "purchase template",
	"lines_of_business": "product", "asset_portfolios": "asset portfolio",
}

// noMethodWords says a US statutory basis's refusal of a product it has no
// method for in the product's label (uiText's; the reporting words read it
// first, before they name the basis).
func noMethodWords(msg string) string {
	return usStatNoMethod.ReplaceAllStringFunc(msg, func(s string) string {
		return "the US statutory reserve method is not available for " + productLabel(usStatNoMethod.FindStringSubmatch(s)[1]) + " in this version"
	})
}

// uiText is a message the engine wrote, in the page's words.
func uiText(msg string) message {
	full := yamlx.ShortMessage(msg)
	full = deprecatedHint.ReplaceAllString(full, "")
	full = readsIndex.ReplaceAllString(full, " reads index $1 from the index scenarios: choose ")
	full = readsTenor.ReplaceAllString(full, "reads a scenario rate: choose ")
	full = readsTenorN.ReplaceAllString(full, "reads the $1 scenario rate: choose ")
	full = needsScenario.ReplaceAllString(full, ": choose $1")
	full = strings.ReplaceAll(full, "a floater needs the interest rate scenarios: choose", "a floater reads a scenario rate: choose")
	full = strings.ReplaceAll(full, "is a floater, so give", "is a floater, which reads a scenario rate: choose")
	// An external asset's cash flows, named by the holdings file's
	// cashflow_id column (it has no input of its own to name).
	full = cashflowID.ReplaceAllString(full, "its cash flows ($1) have")
	full = noMethodWords(full)
	// A run with no financial statements on a product crediting the
	// portfolio's earned rate: the command line's flag is never named.
	full = strings.ReplaceAll(full, "a crediting earned_rate follows the portfolio's earned rate, so give a financials config (an asset portfolio or a NIER), not -financials none",
		"a product's crediting follows the portfolio's earned rate: choose financial statements with an asset portfolio or a fixed earned rate")
	full = decoderWords(full)
	var refs []messageRef
	ref := func(key string, p keyPlace) {
		if !slices.ContainsFunc(refs, func(r messageRef) bool { return r.Key == key }) {
			refs = append(refs, messageRef{Key: key, Label: p.label, Where: p.where, Href: p.href})
		}
	}
	// A list's item: "Option budget at renewal of strategy SP500_CAP".
	full = listItemKey.ReplaceAllStringFunc(full, func(s string) string {
		m := listItemKey.FindStringSubmatch(s)
		key := m[1] + "[]" + m[4]
		p, ok := placeOf(key)
		for !ok && strings.Contains(key, ".") { // the nearest labelled key above it
			key = key[:strings.LastIndexByte(key, '.')]
			p, ok = placeOf(key)
		}
		if !ok || strings.HasSuffix(key, "[]") {
			return s
		}
		ref(key, p)
		what := itemWords[m[1]]
		if what == "" {
			what = "item"
		}
		name := m[3]
		n, _ := strconv.Atoi(m[2])
		if name == "" {
			name = "number " + strconv.Itoa(n+1)
		}
		return p.label + " of " + what + " " + name
	})
	// "choose projection.scenarios.interest": the label, then where.
	full = chooseKey.ReplaceAllStringFunc(full, func(s string) string {
		m := chooseKey.FindStringSubmatch(s)
		p, ok := placeOf(m[1])
		if !ok {
			return s
		}
		ref(m[1], p)
		lead := strings.TrimSuffix(s, m[1])
		out := lead + labelInSentence(p.label, false)
		if p.where != "" {
			out += " " + p.where
		}
		return out
	})
	// Keep the header columns a file is missing as the file writes them.
	var kept []string
	full = quotedColumn.ReplaceAllStringFunc(full, func(s string) string {
		kept = append(kept, s)
		return "\x00" + strconv.Itoa(len(kept)-1) + "\x00"
	})
	text, title := messageWordsOf(full, ref, !fileMessage.MatchString(full))
	for i, s := range kept {
		mark := "\x00" + strconv.Itoa(i) + "\x00"
		text, title = strings.ReplaceAll(text, mark, s), strings.ReplaceAll(title, mark, s)
	}
	out := message{Text: text, Refs: refs}
	if title != text {
		out.Title = title
	}
	return out
}

// messageWordsOf replaces each key the message names, standing as a word of its
// own, by its label (ref is told each), and each path by its file name;
// text is the message so, title the same with the paths kept. A message
// led by a path and then a key or another path ("<projection file>:
// projection.scenarios.interest: <file>: reason") loses the leading path.
func messageWordsOf(msg string, ref func(string, keyPlace), shorten bool) (text, title string) {
	type tok struct {
		s, e int
		path bool
	}
	var toks []tok
	for i := 0; i < len(msg); {
		if !keyChar(msg[i]) {
			i++
			continue
		}
		j := i
		for j < len(msg) && keyChar(msg[j]) {
			j++
		}
		e := j
		for e > i && msg[e-1] == '.' { // a sentence's full stop
			e--
		}
		t := msg[i:e]
		toks = append(toks, tok{i, e, strings.ContainsAny(t, `/\`) || isFileExt(filepath.Ext(t))})
		i = j
	}
	// The leading path before a key or a path.
	skip := -1
	if shorten && len(toks) > 1 && toks[0].s == 0 && toks[0].path && strings.HasPrefix(msg[toks[0].e:], ": ") && toks[1].s == toks[0].e+2 {
		if _, ok := placeOf(msg[toks[1].s:toks[1].e]); ok || toks[1].path {
			skip = 0
		}
	}
	var tb, hb strings.Builder
	last := 0
	for n, t := range toks {
		word := msg[t.s:t.e]
		tb.WriteString(msg[last:t.s])
		hb.WriteString(msg[last:t.s])
		last = t.e
		switch {
		case n == skip:
			hb.WriteString(word)
			last = t.e + 2 // ": "
			hb.WriteString(": ")
		case t.path && !shorten:
			tb.WriteString(word)
			hb.WriteString(word)
		case t.path:
			tb.WriteString(filepath.Base(filepath.FromSlash(strings.ReplaceAll(word, `\`, "/"))))
			hb.WriteString(word)
		default:
			p, ok := placeOf(word)
			if !ok || !strings.ContainsAny(word, "._") || !strings.Contains(word, ".") && optionValues[word] {
				tb.WriteString(word)
				hb.WriteString(word)
				continue
			}
			ref(word, p)
			quoted := t.s > 0 && msg[t.s-1] == '"'
			tb.WriteString(labelInSentence(p.label, quoted || strings.TrimSpace(tb.String()) == ""))
			hb.WriteString(labelInSentence(p.label, quoted || strings.TrimSpace(hb.String()) == ""))
		}
	}
	tb.WriteString(msg[last:])
	hb.WriteString(msg[last:])
	return tb.String(), hb.String()
}

// isFileExt reports whether ext ends a file name a message names.
func isFileExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".yaml", ".yml", ".csv", ".txt", ".parquet", ".json", ".xlsx", ".tsv", ".dat", ".prn":
		return true
	}
	return false
}

// decoderWords is a YAML decoder's reason in the page's words.
func decoderWords(msg string) string {
	r := strings.NewReplacer(
		"string was used where mapping is expected", "this is not a description file (a line of text where its keys are expected)",
		"string was used where sequence is expected", "a single value where a list is expected",
		"sequence was used where mapping is expected", "a list where keys are expected",
		"mapping was used where sequence is expected", "keys where a list is expected",
	)
	return r.Replace(msg)
}

// uiMessage is an engine error as a page shows it: one message, its
// lines (an errors.Join's errors, each one line once the decoder's quote
// is cut) joined by "; ". A file that cannot be found or read
// (yamlx.FileError) keeps its path: the page names it as the product's
// file writes it (model.js fileError). nil is the empty message.
func uiMessage(err error) message {
	ms := uiMessages(err)
	switch len(ms) {
	case 0:
		return message{}
	case 1:
		return ms[0]
	}
	out := ms[0]
	for _, m := range ms[1:] {
		out.Text += "; " + m.Text
		if out.Title != "" || m.Title != "" {
			t0, t1 := out.Title, m.Title
			if t1 == "" {
				t1 = m.Text
			}
			if t0 == "" {
				t0 = out.Text
			}
			out.Title = t0 + "; " + t1
		}
		for _, r := range m.Refs {
			if !slices.ContainsFunc(out.Refs, func(x messageRef) bool { return x.Key == r.Key }) {
				out.Refs = append(out.Refs, r)
			}
		}
	}
	return out
}

// uiMessages are an engine error's messages as a page shows them: one per
// error it joins (and per line of a single error, its decoder quote cut),
// each in the page's words (uiText), each once.
func uiMessages(err error) []message {
	var out []message
	seen := map[string]bool{}
	for _, raw := range splitErr(err) {
		var fe *yamlx.FileError
		lines := []string{raw}
		if !errors.As(err, &fe) || !strings.Contains(raw, "cannot be") {
			lines = strings.Split(yamlx.ShortMessage(raw), "\n")
		}
		for _, l := range lines {
			if strings.TrimSpace(l) == "" {
				continue
			}
			m := uiText(l)
			if strings.Contains(l, " cannot be found") || strings.Contains(l, " cannot be read") {
				m = message{Text: l} // the page names the file (model.js fileError)
			}
			if !seen[m.Text] {
				seen[m.Text] = true
				out = append(out, m)
			}
		}
	}
	return out
}

// uiTexts are uiMessages' texts.
func uiTexts(err error) []string {
	out := []string{}
	for _, m := range uiMessages(err) {
		out = append(out, m.Text)
	}
	return out
}

// uiErr is uiMessage's text: what a response's error field holds; "" for
// nil.
func uiErr(err error) string {
	if err == nil {
		return ""
	}
	return uiMessage(err).Text
}

// plainMessage is an engine message in the page's words (uiText's text).
func plainMessage(msg string) string { return uiText(msg).Text }

// labelInSentence is a label as it reads in a sentence: lower case but at
// its start, an acronym ("COI table", "GLWB") kept.
func labelInSentence(label string, start bool) string {
	if start || len(label) < 2 {
		return label
	}
	r := []rune(label)
	if unicode.IsUpper(r[1]) {
		return label
	}
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

// plainMessages is plainMessage on each message.
func plainMessages(msgs []string) []string {
	out := make([]string, len(msgs))
	for i, m := range msgs {
		out[i] = plainMessage(m)
	}
	return out
}

// uiMessagesOrEmpty is uiMessages, [] for none (a response's list).
func uiMessagesOrEmpty(err error) []message {
	if ms := uiMessages(err); ms != nil {
		return ms
	}
	return []message{}
}

// addErr adds an engine error's messages to a document's errors.
func (r *docResp) addErr(err error) {
	for _, m := range uiMessages(err) {
		r.Errors = append(r.Errors, m.Text)
		r.Messages = append(r.Messages, m)
	}
}
