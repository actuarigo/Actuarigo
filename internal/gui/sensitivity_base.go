package gui

// What a sensitivity's page is told about the base (SN1a §3,
// SN1a_what_a_sensitivity_writes, P3, P7, P10): the base's
// switches and, on an every-product file, each product's own value of
// every field, in the server's words; and what each operator makes of the
// base, in words. GET /api/doc serves them beside what it served before
// (loadDoc for one product's override, loadAllLinesDoc for every product).

import (
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// ownValue is every product's own value of one field (docResp.Own): Same
// when every product that takes it has the same value (Value, Text), and
// each product's words. On a portfolio stress (SN1b, stressbase.go) it
// is every class's: ByClass on one portfolio's, ByPortfolio on an
// every-portfolio file.
type ownValue struct {
	Same        bool        `json:"same"`
	Value       any         `json:"value,omitempty"`
	Text        string      `json:"text,omitempty"`
	ByProduct   []ownByLine `json:"by_product,omitempty"`
	ByClass     []ownByLine `json:"by_class,omitempty"`
	ByPortfolio []ownByLine `json:"by_portfolio,omitempty"`
	// Unset: a list, or a number an operator needs a base for
	// (assumptions.OperatorOver), no product gives: an operator has nothing
	// to apply to, and over one left out the run stops.
	Unset bool `json:"unset,omitempty"`
}

// ownByLine is one line's own value in words (an asset class's: its
// portfolio, class and type).
type ownByLine struct {
	Line      string `json:"line,omitempty"`
	Product   string `json:"product,omitempty"`
	Portfolio string `json:"portfolio,omitempty"`
	Class     string `json:"class,omitempty"`
	Type      string `json:"type,omitempty"`
	Text      string `json:"text"`
	On        *bool  `json:"on,omitempty"` // a switch's state (own_on)
	// Value is an asset class's own value (a stress page's read-back
	// reads it, SN3a).
	Value any `json:"value,omitempty"`
}

// ownSwitch is every product's state of one switch (docResp.OwnOn), or
// every class's (ByPortfolio).
type ownSwitch struct {
	Same        bool        `json:"same"`
	On          bool        `json:"on"`
	ByProduct   []ownByLine `json:"by_product,omitempty"`
	ByPortfolio []ownByLine `json:"by_portfolio,omitempty"`
}

// ---- switches ---------------------------------------------------------

// plainOf is a value as one: a varies-by field's one rule with no
// conditions, its value; anything else as it is.
func plainOf(f assumptionField, v any) any {
	if !strings.HasPrefix(f.Kind, "v_") {
		return v
	}
	if f.Kind == kindVItemList {
		_, shape := listShape(f.Key)
		if shape != kindVList {
			return v
		}
	}
	if l, ok := v.([]any); ok && len(l) == 1 {
		if m, ok := l[0].(map[string]any); ok && m["raw"] == nil {
			if w, _ := m["when"].(map[string]any); len(w) == 0 {
				return m["value"]
			}
		}
	}
	return v
}

// noneValue reports whether a field of a feature is at the feature's
// none-value (blank, or the value its None gives it): form.js isNone.
func noneValue(ft feature, f assumptionField, v any) bool {
	if v == nil {
		return true
	}
	none, ok := ft.None[f.Key]
	if !ok {
		return false
	}
	return sameValue(jsonRound(plainOf(f, v)), jsonRound(none))
}

// featureOnIn reports whether a feature is on in a product's values (the
// page's form): a block switched on still blank (present), every key of
// All holding a value, else any of its fields off its none-value; as
// form.js featureOn reads it.
func featureOnIn(ft feature, values map[string]any, product string, present []string) bool {
	if slices.Contains(present, ft.Name) {
		return true
	}
	if len(ft.All) > 0 {
		for _, k := range ft.All {
			f, ok := fieldByKey(k)
			if !ok || !f.appliesTo(product) || noneValue(ft, f, values[k]) {
				return false
			}
		}
		return true
	}
	for _, f := range assumptionFields {
		if f.Feature == ft.Name && f.appliesTo(product) && !noneValue(ft, f, values[f.Key]) {
			return true
		}
	}
	return false
}

// takesFeature reports whether a product has any field of a feature.
func takesFeature(ft feature, product string) bool {
	return slices.ContainsFunc(assumptionFields, func(f assumptionField) bool { return f.Feature == ft.Name && f.appliesTo(product) })
}

// featuresOnIn are the features a product's values have on, in the
// registry's order.
func featuresOnIn(values map[string]any, product string, present []string) []string {
	out := []string{}
	for _, ft := range features {
		if ft.Page == "" && takesFeature(ft, product) && featureOnIn(ft, values, product, present) {
			out = append(out, ft.Name)
		}
	}
	return out
}

// switchedBy are the features a file over a base switches, and which
// way: a feature one of whose keys the file sets and whose state, as the
// file's merged values have it, is not the base's (baseOn) is "on" or
// "off". A feature the file neither turns on nor off (it sets none of its
// keys, or changes a value inside one the base has on) is absent.
func switchedBy(overrides []string, values map[string]any, product string, present, baseOn []string) map[string]string {
	out := map[string]string{}
	for _, ft := range features {
		if ft.Page != "" || !takesFeature(ft, product) {
			continue
		}
		sets := slices.ContainsFunc(overrides, func(k string) bool {
			f, ok := fieldByKey(k)
			return ok && f.Feature == ft.Name
		})
		if !sets {
			continue
		}
		on := featureOnIn(ft, values, product, present)
		if on == slices.Contains(baseOn, ft.Name) {
			continue
		}
		out[ft.Name] = onWord(on)
	}
	return out
}

// ---- a line's own values ----------------------------------------------

// lineOwn is a liability file's values as its page holds them (its chain
// merged), and the features on in them.
type lineOwn struct {
	values map[string]any
	on     []string        // switched on, still blank (presentFeatures)
	unset  map[string]bool // the keys an operator changes nothing on, its chain giving no value there: whether one needs a base
}

// lineCacheEntry is a file's lineOwn, with the files read and their times.
type lineCacheEntry struct {
	chain []string
	stamp string
	own   *lineOwn
}

var (
	lineCacheMu sync.Mutex
	lineCache   = map[string]lineCacheEntry{} // by path and product
)

// chainStamp is the times and sizes of a chain's files ("" when one cannot
// be read).
func chainStamp(chain []string) string {
	var b strings.Builder
	for _, p := range chain {
		fi, err := disk.Stat(p)
		if err != nil {
			return ""
		}
		fmt.Fprintf(&b, "%s %d %d\n", p, fi.ModTime().UnixNano(), fi.Size())
	}
	return b.String()
}

// readLineOwn reads a line's assumptions as its product page holds them,
// cached by the times of the files of its extends chain.
func readLineOwn(path, product string) (*lineOwn, error) {
	key := product + "\x00" + path
	lineCacheMu.Lock()
	e, ok := lineCache[key]
	lineCacheMu.Unlock()
	if ok && e.stamp != "" && chainStamp(e.chain) == e.stamp {
		return e.own, nil
	}
	doc, chain, _, err := yamlx.LoadMergedWith(path, assumptions.Options(nil))
	if err != nil {
		return nil, err
	}
	text, _ := doc.Canonical()
	values, err := parseAssumptions(text)
	if err != nil {
		return nil, err
	}
	fillBlocks(values, product)
	parsed := parsedDoc(text)
	blankAbsent(values, product, parsed)
	sch, err := schemaFor(docLiability)
	if err != nil {
		return nil, err
	}
	if err := liabilityToPage(sch, values); err != nil {
		return nil, err
	}
	values = jsonRoundMap(values)
	own := &lineOwn{values: values, on: presentFeatures(parsed, values, product), unset: map[string]bool{}}
	for _, k := range assumptions.NumericKeys() {
		if reaches, stops := assumptions.OperatorOver(k.Key, doc, nil); !reaches {
			own.unset[k.Key] = stops || k.NeedsBase // an empty list stops nothing, and has nothing to scale
		}
	}
	lineCacheMu.Lock()
	lineCache[key] = lineCacheEntry{chain: chain, stamp: chainStamp(chain), own: own}
	lineCacheMu.Unlock()
	return own, nil
}

// fillOwn sets an every-product file's Own and OwnOn: each line's own
// value of every field its product takes, and of every switch. A line
// whose file does not load is said once, in Messages.
func (s *Server) fillOwn(resp *docResp) {
	_, ctx, err := s.sensContext()
	if err != nil {
		return
	}
	type read struct {
		line, product, path string
		own                 *lineOwn
	}
	var lines []read
	for _, l := range ctx.Lines {
		own, err := readLineOwn(l.Assumptions, l.Product)
		if err != nil {
			resp.addErr(fmt.Errorf("%s does not load, so what it has is not shown: %w", l.Name, err))
			continue
		}
		lines = append(lines, read{l.Name, l.Product, l.Assumptions, own})
	}
	resp.Own, resp.OwnOn = map[string]ownValue{}, map[string]ownSwitch{}
	for _, f := range assumptionFields {
		if f.Key == "basis_name" {
			continue
		}
		var o ownValue
		var first any
		o.Same, o.Unset = true, true
		for _, l := range lines {
			if !f.appliesTo(l.product) {
				continue
			}
			o.Unset = o.Unset && l.own.unset[f.Key]
			v := l.own.values[f.Key]
			if len(o.ByProduct) == 0 {
				first = v
			} else if !equalToBase(f, v, first, "") {
				o.Same = false
			}
			o.ByProduct = append(o.ByProduct, ownByLine{Line: l.line, Product: l.product, Text: valueText(f, l.product, l.path, v)})
		}
		if len(o.ByProduct) == 0 {
			continue
		}
		if o.Same {
			o.Value, o.Text = first, o.ByProduct[0].Text
		}
		resp.Own[f.Key] = o
	}
	for _, ft := range features {
		if ft.Page != "" {
			continue
		}
		var o ownSwitch
		for _, l := range lines {
			if !takesFeature(ft, l.product) {
				continue
			}
			on := featureOnIn(ft, l.own.values, l.product, l.own.on)
			if len(o.ByProduct) == 0 {
				o.Same, o.On = true, on
			} else if on != o.On {
				o.Same = false
			}
			o.ByProduct = append(o.ByProduct, ownByLine{Line: l.line, Product: l.product, Text: onWord(on), On: &on})
		}
		if len(o.ByProduct) > 0 {
			resp.OwnOn[ft.Name] = o
		}
	}
}

func onWord(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// ---- values in words --------------------------------------------------

// numberText is a number as the page shows it: a rate or share as a
// percentage, a count of months or years with its unit, basis points as
// bps, anything else as written.
func numberText(f assumptionField, x float64) string {
	if f.Rate || percentUnits[f.Unit] {
		return shareWord(x)
	}
	t := timesWord(roundWord(x))
	switch u := f.Unit; {
	case u == "months" || u == "years": // a count, with its unit: "24 months", "1 year"
		if x == 1 {
			return t + " " + strings.TrimSuffix(u, "s")
		}
		return t + " " + u
	case strings.HasPrefix(u, "basis points"):
		return t + " bps"
	}
	return t
}

// percentUnits are the units, beside a rate's (assumptionField.Rate),
// whose numbers read as a percentage: a CPR by loan year ("a year") and a
// balloon extension's trigger ("rate gap"), on an asset class's keys.
var percentUnits = map[string]bool{"a year": true, "rate gap": true}

// roundWord drops a float's last-digit noise (0.1 × 1.1).
func roundWord(x float64) float64 {
	if x == 0 || math.IsInf(x, 0) || math.IsNaN(x) {
		return x
	}
	return math.Round(x*1e10) / 1e10
}

// listText is a list of numbers in words: the first three and "…".
func listText(f assumptionField, xs []any) string {
	if len(xs) == 0 {
		return "none"
	}
	var parts []string
	for i, x := range xs {
		if i == 3 {
			parts = append(parts, "…")
			break
		}
		n, ok := x.(float64)
		if !ok {
			return "a list"
		}
		parts = append(parts, numberText(f, n))
	}
	if len(xs) == 1 {
		return parts[0] + " every year"
	}
	return strings.Join(parts, ", ")
}

// readText is a value read per policy (a from_inforce or from_table
// mapping) in words; "" for any other value. A holding rule's read (an
// asset class key's: f.Rules holdings, from_holdings in its file, which
// the page names from_inforce) is a holdings column.
func readText(f assumptionField, m map[string]any) string {
	switch {
	case m["from_table"] != nil:
		return "table " + filepath.Base(fmt.Sprint(m["from_table"]))
	case m["from_inforce"] != nil && f.Rules == holdingRules:
		return "holdings column " + fmt.Sprint(m["from_inforce"])
	case m["from_holdings"] != nil:
		return "holdings column " + fmt.Sprint(m["from_holdings"])
	case m["from_inforce"] != nil:
		return "in-force column " + fmt.Sprint(m["from_inforce"])
	}
	return ""
}

// readerWord is whose value a read gives, in words: a holding's (an asset
// class key's), else a policy's.
func readerWord(f assumptionField) string {
	if f.Rules == holdingRules {
		return "holding"
	}
	return "policy"
}

// valueText is a field's value in the server's short words (P3, P10):
// "6%", "lapse_ul.csv", "Face less loan", "varies by plan · 3 rules",
// "none"; never raw JSON, an option's value or a key. A choice reads as
// the label the product's page gives it (choiceLabel); a block as its
// read-back's words (the field's describer), else its parts in words.
func valueText(f assumptionField, product, path string, v any) string {
	if t, ok := itemsText(f, product, path, v); ok {
		return t
	}
	page := v
	v = plainOf(f, v)
	switch x := v.(type) {
	case nil:
		return "none"
	case bool:
		return onWord(x)
	case float64:
		if l := choiceLabel(f, product, fmtNum(x)); l != "" {
			return l
		}
		return numberText(f, x)
	case string:
		if x == "" {
			return "none"
		}
		// A corridor's words as its page says them (GPT, None), never the
		// engine's value (P10).
		if f.Kind == kindCorridor {
			switch strings.ToLower(x) {
			case "gpt":
				return "GPT"
			case "none":
				return "None"
			}
		}
		if l := choiceLabel(f, product, x); l != "" {
			return l
		}
		if f.Kind == kindPath || f.Kind == kindVPath || strings.HasSuffix(strings.ToLower(x), ".csv") {
			return filepath.Base(x)
		}
		return plainWord(x)
	case map[string]any:
		if t := readText(f, x); t != "" {
			return t
		}
		if t, ok := blockKindWords(f, x, path); ok {
			return t
		}
		if t := describedText(f, product, path, page); t != "" {
			return t
		}
		return blockText(f, product, path, x)
	case []any:
		if len(x) == 0 {
			return "none"
		}
		if _, ok := x[0].(float64); ok {
			if words, ok := classValueWords[f.Key]; ok { // a class describer's words for it
				if xs, ok := numberList(x); ok {
					return words(xs)
				}
			}
			return listText(f, x)
		}
		return rulesText(f, x)
	}
	return "set on its page"
}

// plainWord is a word a file writes (an option outside any layout's
// list) as it reads in a sentence: face_less_debt is "face less debt".
func plainWord(s string) string { return strings.ReplaceAll(s, "_", " ") }

// choiceLabels are, by product ("" for every product's) and key, the
// labels the pages give each choice's values: a layout item's options
// (choiceItem) and a field's Choices.
var (
	choiceLabelsOnce sync.Once
	choiceLabels     map[string]map[string]string // product + "\x00" + key -> value -> label
)

// choiceLabel is the label the product's page gives a choice's value (any
// product's when the product is ""); "" when no page names it.
func choiceLabel(f assumptionField, product, value string) string {
	choiceLabelsOnce.Do(func() {
		choiceLabels = map[string]map[string]string{}
		put := func(p, key, v, label string) {
			k := p + "\x00" + key
			if choiceLabels[k] == nil {
				choiceLabels[k] = map[string]string{}
			}
			if _, ok := choiceLabels[k][v]; !ok && label != "" {
				choiceLabels[k][v] = label
			}
		}
		products := append([]string{}, productIDs()...)
		sort.Strings(products)
		for _, p := range products {
			layoutFor(p).walk(func(it layoutItem, _ string) {
				for _, o := range it.Options {
					put(p, it.Key, o.Value, o.Label)
					put("", it.Key, o.Value, o.Label)
				}
			})
		}
		for _, g := range assumptionFields {
			for _, c := range g.Choices {
				put("", g.Key, c.ID, c.Label)
			}
		}
	})
	if l := choiceLabels[product+"\x00"+f.Key][value]; l != "" {
		return l
	}
	if l := choiceLabels["\x00"+f.Key][value]; l != "" {
		return l
	}
	for _, c := range f.Choices { // a field of another document's schema (an asset file's)
		if c.ID == value {
			return c.Label
		}
	}
	return ""
}

// describedText is a block's words from its field's describer (the
// read-back its page shows: describeValue), its collapsed summary when it
// has one, else its first sentence; "" when the field has none or its
// value does not load.
func describedText(f assumptionField, product, path string, v any) (text string) {
	d, ok := describers[f.Key]
	if !ok || d.Block != nil || d.Value == nil && d.Values == nil && d.ValueIn == nil {
		return "" // an item describer is itemsText's
	}
	defer func() {
		if recover() != nil {
			text = ""
		}
	}()
	// A describer reads the field's value, or (a block's, as the page
	// posts it: describeCrediting) the page's values by key.
	got, err := describeValue(describeRequest{Product: product, Key: f.Key, Value: v, Values: map[string]any{f.Key: v}, Path: path})
	if err == nil && len(got.Errors) == 0 && got.Text == "" && got.Summary == "" {
		got, err = describeValue(describeRequest{Product: product, Key: f.Key, Value: map[string]any{f.Key: v}, Values: map[string]any{f.Key: v}, Path: path})
	}
	if err != nil || len(got.Errors) > 0 {
		return ""
	}
	return shortWords(got)
}

// shortWords is a describer's words, short: its collapsed summary when it
// has one, else its first sentence.
func shortWords(d described) string {
	if d.Summary != "" {
		return d.Summary
	}
	t := strings.TrimSpace(d.Text)
	if i := strings.Index(t, ". "); i > 0 {
		t = t[:i]
	}
	return strings.TrimSuffix(t, ".")
}

// itemsText is a list or block of items (riders, index strategies,
// secondary guarantees, a GLWB) in its item describer's words (the
// collapsed row's summary each item's page row shows: describeValue with
// the item's index): each item's, the first three and how many more.
// ok false for a field with no item describer.
func itemsText(f assumptionField, product, path string, v any) (string, bool) {
	d, ok := describers[f.Key]
	if !ok || d.Item == nil {
		return "", false
	}
	if g, ok := schemaField(f.Key); ok {
		f = g // with its item schema, which the describer reads
	}
	var items []any
	switch x := v.(type) {
	case nil:
		return "none", true
	case map[string]any:
		items = []any{x}
	case []any:
		items = x
	default:
		return "", false
	}
	if len(items) == 0 {
		return "none", true
	}
	var parts []string
	for i, it := range items {
		if i == 3 {
			parts = append(parts, fmt.Sprintf("and %d more", len(items)-3))
			break
		}
		w := ""
		func() {
			defer func() { recover() }()
			got, err := describeValue(describeRequest{Product: product, Key: f.Key, Index: &i, Value: it, Path: path})
			if err == nil && len(got.Errors) == 0 {
				w = shortWords(got)
			}
		}()
		if w == "" {
			m, _ := it.(map[string]any)
			w = blockText(assumptionField{Key: f.Key, Item: f.Item}, product, path, m)
		}
		parts = append(parts, w)
	}
	return strings.Join(parts, "; "), true
}

// blockText is a block no describer covers in words: each part it sets,
// by its label on the page (placeOf, else its declaration's), its value
// read through its declaration (an item's schema, or the field at its
// dotted key: its unit, choices and kind), in key order.
func blockText(f assumptionField, product, path string, m map[string]any) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		x := m[k]
		if x == nil {
			continue
		}
		sub, declared := partOf(f, k)
		label := sub.Label
		if p, ok := placeOf(f.Key + "." + k); ok {
			label = p.label
		}
		if label == "" {
			if !declared {
				continue // a part no page names is left out of the words
			}
			label = k
		}
		var w string
		if y, ok := x.(map[string]any); ok && sub.Item == nil && !strings.HasPrefix(sub.Kind, "v_") {
			if t := readText(sub, y); t != "" {
				w = t
			} else {
				w = blockText(sub, product, path, y)
			}
		} else {
			w = valueText(sub, product, path, x)
		}
		parts = append(parts, labelInSentence(label, len(parts) == 0)+" "+w)
	}
	if len(parts) == 0 {
		return "set on its page"
	}
	return strings.Join(parts, " · ")
}

// partOf is a block's part's declaration: its item schema's field, else
// the field at its dotted key; ok false when neither declares it.
func partOf(f assumptionField, k string) (assumptionField, bool) {
	for _, g := range f.Item {
		if g.Key == k {
			g.Key = f.Key + "." + k
			return g, true
		}
	}
	if g, ok := fieldByKey(f.Key + "." + k); ok {
		return g, true
	}
	return assumptionField{Key: f.Key + "." + k}, false
}

// blockKindWords is a block kind's words as its page's read-back says them
// (mortality improvement: improvementWords); ok false for a kind with
// none, or a value that does not load.
func blockKindWords(f assumptionField, v map[string]any, path string) (string, bool) {
	switch f.Kind {
	case kindVImprove:
		text, err := emitValue(kindVImprove, v, filepath.Dir(path))
		if err != nil {
			return "", false
		}
		mi, reads, err := assumptions.ReadImprovement([]byte(text), path)
		if err != nil {
			return "", false
		}
		if w := improvementWords(mi, reads, v); w != "" {
			return w, true
		}
		return "none", true
	}
	return "", false
}

// rulesText is a varies-by rule list in words: one read ("in-force column
// rate"), else "varies by plan · 3 rules".
func rulesText(f assumptionField, rules []any) string {
	var dims []string
	for _, r := range rules {
		m, ok := r.(map[string]any)
		if !ok {
			return "varies by policy"
		}
		if raw, ok := m["raw"].(map[string]any); ok && len(rules) == 1 {
			if t := readText(f, raw); t != "" {
				return t
			}
		}
		if raw, ok := m["raw"].([]any); ok && len(rules) == 1 {
			return rulesText(f, rawAsRules(raw))
		}
		when, _ := m["when"].(map[string]any)
		if t := readText(f, m); t != "" && len(rules) == 1 {
			return t
		}
		for k := range when {
			name := ruleDimNames[k]
			if name == "" {
				name = plainWord(k) // an in-force column the layout declares
			}
			name = strings.ToLower(name)
			if !slices.Contains(dims, name) {
				dims = append(dims, name)
			}
		}
	}
	sort.Strings(dims)
	n := fmt.Sprintf("%d rules", len(rules))
	if len(rules) == 1 {
		n = "1 rule"
	}
	if len(dims) == 0 {
		return n
	}
	return "varies by " + strings.Join(dims, ", ") + " · " + n
}

// rawAsRules is a raw rule list (as the file writes it: {plan: A, value})
// as page rules ({when, value}).
func rawAsRules(raw []any) []any {
	out := make([]any, 0, len(raw))
	for _, r := range raw {
		m, _ := r.(map[string]any)
		when := map[string]any{}
		rule := map[string]any{"when": when}
		for k, v := range m {
			switch k {
			case "value", "from_inforce", "from_table", "default", "codes", "between", "apply":
				rule[k] = v
			default:
				when[k] = v
			}
		}
		out = append(out, rule)
	}
	return out
}

// ---- operators in words -------------------------------------------------

// opWords is an operator as the page says it: "× 1.1", "+ 0.5%" on a
// rate.
func opWords(f assumptionField, o fieldOp) string {
	if o.Op == yamlx.TimesKey {
		return "× " + timesWord(o.Operand)
	}
	if o.Operand < 0 {
		return "− " + numberText(f, -o.Operand)
	}
	return "+ " + numberText(f, o.Operand)
}

func applyFieldOp(o fieldOp, x float64) float64 {
	if o.Op == yamlx.TimesKey {
		return x * o.Operand
	}
	return x + o.Operand
}

// opResult says what an operator makes of the base's value (base, as the
// page holds it; nil: the field's default), in words: "6% × 1.1 = 6.6%";
// a list "each year × 1.1: 6.6%, 5.5%, …"; rules "each rule × 1.1"; a
// value read per policy "each policy's value × 1.1".
func opResult(f assumptionField, o fieldOp, base any) string {
	by := opWords(f, o)
	if base == nil {
		if b, ok := assumptions.NumericBlank(f.Key); ok && f.Rules != holdingRules && f.Kind == kindVNumber {
			if _, number := b.Number(); !number && b.From == "" {
				return "not changed: blank (" + b.Value + ")"
			}
		}
		b, _ := assumptions.NumericBlank(f.Key)
		if d, ok := f.Default.(float64); ok && b.From == "" { // else the number of another input, not known here
			return fmt.Sprintf("the default %s %s = %s", numberText(f, d), by, numberText(f, applyFieldOp(o, d)))
		}
		if b.From != "" {
			return "the blank " + blankInput(b) + " " + by
		}
		return "the default " + by
	}
	switch x := plainOf(f, base).(type) {
	case float64:
		return fmt.Sprintf("%s %s = %s", numberText(f, x), by, numberText(f, applyFieldOp(o, x)))
	case []any:
		if len(x) > 0 {
			if _, ok := x[0].(float64); ok {
				ys := make([]any, len(x))
				for i, y := range x {
					n, _ := y.(float64)
					ys[i] = applyFieldOp(o, n)
				}
				return fmt.Sprintf("each year %s: %s", by, listText(f, ys))
			}
			if len(x) == 1 {
				if m, ok := x[0].(map[string]any); ok {
					if raw, ok := m["raw"].(map[string]any); ok && readText(f, raw) != "" {
						return "each " + readerWord(f) + "'s value " + by
					}
				}
			}
			return "each rule " + by + blankRowsText(f, o, x)
		}
	case map[string]any:
		if readText(f, x) != "" {
			return "each " + readerWord(f) + "'s value " + by
		}
	}
	return "the base's value " + by
}

// blankInput names a blank that is another input's number (blankfrom), in
// its declaration's words: "(the common floor, or 0)". The page does not know
// the number.
func blankInput(b yamlx.BlankDefault) string {
	return "(" + strings.ToLower(b.Value[:1]) + strings.TrimSuffix(b.Value[1:], ".") + ")"
}

// blankRowsText is what an operator makes of a rule list's rows left blank,
// "" for none: the number the field's blank stands for, changed, or, for any
// other blank (no maximum, another input's value) and a list's, unchanged.
func blankRowsText(f assumptionField, o fieldOp, rules []any) string {
	blank := func(v any) bool { l, list := v.([]any); return v == nil || list && len(l) == 0 }
	left := slices.ContainsFunc(rules, func(r any) bool {
		m, _ := r.(map[string]any)
		if raw, ok := m["raw"].([]any); ok { // a list the page holds whole
			return slices.ContainsFunc(raw, func(r any) bool {
				m, ok := r.(map[string]any)
				return ok && blank(m["value"]) && readText(f, m) == ""
			})
		}
		return m != nil && m["raw"] == nil && blank(m["value"])
	})
	b, ok := assumptions.NumericBlank(f.Key)
	if !left || !ok || f.Rules == holdingRules {
		return ""
	}
	x, number := b.Number()
	switch {
	case number && f.Kind == kindVNumber:
		return fmt.Sprintf(" (blank rows: %s %s = %s)", numberText(f, x), opWords(f, o), numberText(f, applyFieldOp(o, x)))
	case b.From != "":
		return "; blank rows: " + blankInput(b) + " " + opWords(f, o)
	case number:
		return "; blank rows are not changed"
	}
	return "; blank rows are not changed (" + b.Value + ")"
}

// opResults are the words for each operator of a file (docResp.Result):
// over the base's values (one product), or each product's own.
func opResults(ops map[string]fieldOp, base map[string]any, everyProduct bool) map[string]string {
	return opResultsIn(fieldByKey, ops, base, func(string) bool { return everyProduct }, "each product's own")
}

// opResultsIn are opResults over the fields field gives (a liability
// file's, or another document's schema): over the base's value of each
// key, or, for a key whose value is each one's own (own), spread and the
// operator ("each product's own × 1.1", an asset stress's "each class's
// own × 1.5").
func opResultsIn(field func(string) (assumptionField, bool), ops map[string]fieldOp, base map[string]any, own func(string) bool, spread string) map[string]string {
	if len(ops) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, o := range ops {
		f, ok := field(k)
		if !ok {
			continue
		}
		if own(k) {
			out[k] = spread + " " + opWords(f, o)
			continue
		}
		out[k] = opResult(f, o, base[k])
	}
	return out
}

// numberList is a list's numbers, ok when every item is one.
func numberList(l []any) ([]float64, bool) {
	out := make([]float64, 0, len(l))
	for _, it := range l {
		x, ok := it.(float64)
		if !ok {
			return nil, false
		}
		out = append(out, x)
	}
	return out, len(out) > 0
}

// ---- an operator's result, asked as it is typed (SN2a §3.2) -----------

// opResultReq asks what an operator a sensitivity's page is typing makes
// of the base (POST /api/sensitivities/result): the field, the operator
// and its operand, and the base's value as the page holds it (one
// product's base_values entry; null for none, the field's default), or
// every product's own.
type opResultReq struct {
	Key     string  `json:"key"`
	Op      string  `json:"op"`
	Operand float64 `json:"operand"`
	Base    any     `json:"base"`
	Every   bool    `json:"every"`
	// Path is the every-product file on the page, for the products it does
	// not change.
	Path string `json:"path,omitempty" path:"file"`
}

// sensitivityResult answers POST /api/sensitivities/result with the words
// for one operator ({text}), as the doc's result serves them on open.
func (s *Server) sensitivityResult(r *http.Request) (any, error) {
	req, err := decode[opResultReq](r)
	if err != nil {
		return nil, err
	}
	out, err := opResultText(req)
	if err == nil && req.Every {
		out["text"] += s.notChangedTexts(req.Path, []string{req.Key})[req.Key]
	}
	return out, err
}

// notChangedTexts end the words for an every-product operator on each of
// keys, in the sensitivity file at path, with the products it changes
// nothing on: they run as they are (runner.OperatorSkips, which the run
// uses). "" for none, or where the file or a product's does not load.
func (s *Server) notChangedTexts(path string, keys []string) map[string]string {
	if len(keys) == 0 {
		return nil
	}
	lines, overrides := s.everyProduct(path)
	skips, err := runner.OperatorSkips(path, keys, lines, overrides)
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for k, on := range skips {
		out[k] = "; " + notChangedOn(on)
	}
	return out
}

// everyProduct are the projection's lines, and their own overrides in the
// sensitivity whose every-product file is at path; none where the model does
// not load.
func (s *Server) everyProduct(path string) (lines []projection.Line, overrides map[string]string) {
	rf, ctx, err := s.sensContext()
	if err != nil {
		return nil, nil
	}
	for _, l := range ctx.Lines {
		lines = append(lines, projection.Line{Name: l.Name, Product: l.Product, Assumptions: l.Assumptions})
	}
	if rf.Sensitivities != "" {
		list, _ := runner.LoadSensitivities(ctx.Path)
		for _, x := range list {
			if path != "" && filepath.Clean(x.AllLines) == filepath.Clean(path) {
				return lines, x.Lines
			}
		}
	}
	return lines, nil
}

// notChangedOn names the products an operator changes nothing on, by why.
func notChangedOn(skips []runner.OperatorSkip) string {
	var none, rules []string
	for _, x := range skips {
		if x.ByRules {
			rules = append(rules, x.Line)
		} else {
			none = append(none, x.Line)
		}
	}
	var out []string
	if len(none) > 0 {
		out = append(out, strings.Join(none, ", ")+" (none given)")
	}
	if len(rules) > 0 {
		out = append(out, strings.Join(rules, ", ")+" (given by rules)")
	}
	return "not changed: " + strings.Join(out, "; ")
}

// notChanged are, by key, the products of effects its operator, or its
// settings of a block they have none of, changes nothing on, in one line.
func notChanged(effects []runner.AllLinesEffect) map[string]string {
	skips := map[string][]runner.OperatorSkip{}
	for _, e := range effects {
		for _, b := range e.Absent {
			skips[b] = append(skips[b], runner.OperatorSkip{Line: e.Line})
		}
		for _, k := range e.NotReached {
			if slices.ContainsFunc(e.Absent, func(b string) bool { return k == b || strings.HasPrefix(k, b+".") }) {
				continue // said once, by its block
			}
			skips[k] = append(skips[k], runner.OperatorSkip{Line: e.Line, ByRules: slices.Contains(e.ByRules, k)})
		}
	}
	out := map[string]string{}
	for k, on := range skips {
		out[k] = notChangedOn(on)
	}
	return out
}

// opResultText is the words for one operator over its base (opResults').
func opResultText(req opResultReq) (map[string]string, error) {
	f, ok := fieldByKey(req.Key)
	if !ok {
		return nil, fmt.Errorf("no input %q", req.Key)
	}
	if req.Op != yamlx.TimesKey && req.Op != yamlx.PlusKey {
		return nil, fmt.Errorf("%s is neither scale nor add", req.Op)
	}
	if math.IsNaN(req.Operand) || math.IsInf(req.Operand, 0) {
		return nil, fmt.Errorf("the operand is not a finite number")
	}
	o := fieldOp{Op: req.Op, Operand: req.Operand}
	if req.Every {
		return map[string]string{"text": "each product's own " + opWords(f, o)}, nil
	}
	return map[string]string{"text": opResult(f, o, req.Base)}, nil
}
