package gui

// A document's values as the page edits them, and the text saved from them.
//
// Values are by field key (dotted). A Varying field is a list of rules
// ([{when, value}]); a list field a list of items and a block field one
// item, each item's values by the item schema's keys the same way. A value
// with no widget of its own (kindYAML) is the decoded YAML; the page may
// send {"$yaml": text} for one, parsed here.
//
// Saving an existing file patches its text (yamlx.Patch): only the fields
// whose value changed are rewritten, so a save with no edit is the same
// bytes and the user's comments and layout stay. A new file, or one the
// patch cannot edit (a block written on one line), is written whole.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// isVarying reports whether a kind is a Varying one (rules).
func isVarying(kind string) bool {
	return strings.HasPrefix(kind, "v_") && kind != kindVItemList && kind != kindVList
}

// isRuleList reports whether a decoded YAML list is a varies-by rule list
// (maps with a value key) rather than a plain list of items.
func isRuleList(node any) bool {
	list, ok := node.([]any)
	if !ok || len(list) == 0 {
		return false
	}
	m, ok := list[0].(map[string]any)
	if !ok {
		return false
	}
	_, ok = m["value"]
	return ok
}

// lookupRaw returns a decoded YAML map's value at a dotted key; the map may
// be ordered (yaml.MapSlice, as parseGeneric decodes it).
func lookupRaw(doc any, key string) (any, bool) {
	cur := doc
	for _, part := range strings.Split(key, ".") {
		switch m := cur.(type) {
		case map[string]any:
			v, ok := m[part]
			if !ok {
				return nil, false
			}
			cur = v
		case yaml.MapSlice:
			found := false
			for _, it := range m {
				if fmt.Sprint(it.Key) == part {
					cur, found = it.Value, true
					break
				}
			}
			if !found {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	return cur, true
}

func plainValue(v any) any { return plain(v) }

// plain turns an ordered decoded YAML value into plain maps.
func plain(v any) any {
	switch x := v.(type) {
	case rawYAML: // Nested reads must reach liabilityToOld as maps before its JSON round trip.
		return plain(x.v)
	case yaml.MapSlice:
		m := make(map[string]any, len(x))
		for _, it := range x {
			m[fmt.Sprint(it.Key)] = plain(it.Value)
		}
		return m
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, e := range x {
			m[k] = plain(e)
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = plain(e)
		}
		return out
	}
	return v
}

// isVectorKind reports whether a kind is a rate by policy year (the last
// repeating, or 0 after it).
func isVectorKind(kind string) bool { return kind == kindVVector || kind == kindVVectorEnding }

// normalize turns a field's decoded YAML into its page value.
func normalize(f assumptionField, node any) (any, error) {
	switch {
	case f.Shape == kindVList:
		asList := f
		asList.Shape = kindList
		if rules, ok := rawRules(plainValue(node)); ok {
			return rulesJSON(rules), nil
		}
		if !isRuleList(plainValue(node)) {
			items, err := normalize(asList, node)
			return []any{map[string]any{"when": map[string]any{}, "value": items}}, err
		}
		rules, err := toRules(plainValue(node))
		if err != nil {
			return nil, err
		}
		out := rulesJSON(rules)
		for i, r := range rules {
			items, err := normalize(asList, jsonRound(r.Value))
			if err != nil {
				return nil, fmt.Errorf("rule %d: %w", i+1, err)
			}
			out[i].(map[string]any)["value"] = items
		}
		return out, nil
	case f.Kind == kindPairs:
		out := []any{}
		switch m := node.(type) {
		case yaml.MapSlice:
			for _, it := range m {
				out = append(out, []any{fmt.Sprint(it.Key), plain(it.Value)})
			}
		case map[string]any:
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				out = append(out, []any{k, m[k]})
			}
		}
		return out, nil
	case f.Shape == kindItems:
		if node == nil {
			return nil, nil
		}
		if _, ok := node.([]any); !ok {
			return parseItem(f.Item, node)
		}
		return normalize(withShape(f, kindList), node)
	case f.Shape == kindList || f.Kind == kindList:
		list, _ := node.([]any)
		out := []any{}
		for i, it := range list {
			v, err := parseItem(f.Item, it)
			if err != nil {
				return nil, fmt.Errorf("item %d: %w", i+1, err)
			}
			out = append(out, v)
		}
		return out, nil
	case f.Shape == kindBlock || f.Kind == kindBlock:
		if node == nil {
			return nil, nil
		}
		return parseItem(f.Item, node)
	case isVarying(f.Kind):
		v := plain(node)
		if f.WholeScalar {
			v = wideIntegerPageValue(v)
		}
		if f.Rules == holdingRules {
			v = renameRead(v, "from_holdings", "from_inforce")
		}
		rules, err := toRules(v)
		if err != nil {
			return nil, err
		}
		return rulesJSON(rules), nil
	}
	if f.Kind == kindInteger && node != nil {
		text, err := exactIntegerText(node)
		if f.ExactInteger && err == nil {
			return text, nil
		}
		return wideIntegerPageValue(plain(node)), nil
	}
	return canonicalChoice(f, plain(node)), nil
}

// wideIntegerPageValue keeps numbers their old page type in the safe
// range, and uses decimal text where JSON and the browser would round.
func wideIntegerPageValue(v any) any {
	switch v.(type) {
	case int, int32, int64, uint64, float64, string:
		text, err := exactIntegerText(v)
		if err == nil {
			n, _ := strconv.ParseInt(text, 10, 64)
			if !safePageInteger(n) {
				return text
			}
		}
	}
	return v
}

// safePageInteger reports whether a browser Number can hold this integer
// without being able to confuse it with an adjacent integer.
func safePageInteger(n int64) bool {
	const max = (1 << 53) - 1
	return -max <= n && n <= max
}

// exactIntegerText keeps decimal digits without a conversion through float64.
func exactIntegerText(v any) (string, error) {
	text := fmt.Sprint(v)
	if f, ok := v.(float64); ok {
		text = strconv.FormatFloat(f, 'f', -1, 64)
	}
	text = strings.TrimSpace(text)
	if n, err := strconv.ParseInt(text, 10, 64); err == nil {
		return strconv.FormatInt(n, 10), nil
	}
	// Retain whole-number forms the number input already accepted, such
	// as 1.0, 1e3 and 0x10. Fractions written as ratios are not input syntax.
	if !strings.ContainsRune(text, '/') {
		if n, ok := new(big.Rat).SetString(text); ok && n.IsInt() && n.Num().IsInt64() {
			return n.Num().String(), nil
		}
	}
	return "", fmt.Errorf("%v is not a whole number in the signed 64-bit range", v)
}

// canonicalChoice is a choice's value as its option: the loaders read enums
// trimmed and in any case (form: Coinsurance), so the page shows the option
// it matches selected. The original goes through the same mapping when a
// save compares values, so a save with no edit leaves the text as written.
func canonicalChoice(f assumptionField, v any) any {
	s, ok := v.(string)
	if !ok || f.Kind != kindChoice {
		return v
	}
	for _, o := range f.Options {
		if strings.EqualFold(strings.TrimSpace(s), o) {
			return o
		}
	}
	return v
}

// renameRead renames a value read per record (a map with key from, or a
// rule list holding one) to key to: a rule on holdings reads from_holdings
// in the file and from_inforce on the page, where the source field's
// In-force column is the same code on both sides (AC3a).
func renameRead(v any, from, to string) any {
	switch x := v.(type) {
	case map[string]any:
		if r, ok := x[from]; ok {
			out := make(map[string]any, len(x))
			for k, e := range x {
				if k != from {
					out[k] = e
				}
			}
			out[to] = r
			return out
		}
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = renameRead(e, from, to)
		}
		return out
	}
	return v
}

// rulesJSON is rules as the page holds them (decoded JSON).
func rulesJSON(rules []rule) []any {
	b, _ := json.Marshal(rules)
	var out []any
	_ = json.Unmarshal(b, &out)
	return out
}

// parseItem reads one item (or block) by its schema.
func parseItem(fields []assumptionField, m any) (map[string]any, error) {
	out := map[string]any{}
	for _, f := range fields {
		node, ok := lookupRaw(m, f.Key)
		if !ok {
			continue
		}
		v, err := normalize(f, node)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Key, err)
		}
		out[f.Key] = v
	}
	return out, nil
}

// parseGeneric reads a document's text into values by its schema.
func parseGeneric(fields []assumptionField, raw []byte) (map[string]any, error) {
	var doc any
	if err := yamlx.Decode(raw, &doc, yaml.UseOrderedMap()); err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, f := range fields {
		node, ok := lookupRaw(doc, f.Key)
		if !ok {
			out[f.Key] = nil
			continue
		}
		v, err := normalize(f, node)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Key, err)
		}
		switch v.(type) {
		case int, int64, uint64:
			if f.Kind == kindText {
				v = fmt.Sprint(v) // text the file writes as a number (run: 1): what the page types
			}
		}
		out[f.Key] = v
	}
	return out, nil
}

// fromYAMLText parses a value the page sent as {"$yaml": text}.
func fromYAMLText(v any) (any, error) {
	m, ok := v.(map[string]any)
	if !ok || len(m) != 1 {
		return v, nil
	}
	text, ok := m["$yaml"].(string)
	if !ok {
		return v, nil
	}
	var out any
	if err := yamlx.Decode([]byte(text), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// yamlText is a value the page sent as YAML text to write as it is
// ({"$text": text}): a sales plan's mix, whose maps keep the order written.
type yamlText string

// asYAMLText is a page value sent as {"$text": text}, checked to read as
// YAML.
func asYAMLText(v any) (yamlText, bool, error) {
	m, ok := v.(map[string]any)
	if !ok || len(m) != 1 {
		return "", false, nil
	}
	text, ok := m["$text"].(string)
	if !ok {
		return "", false, nil
	}
	var probe any
	if err := yamlx.Decode([]byte(text), &probe); err != nil {
		return "", true, err
	}
	return yamlText(strings.TrimRight(text, "\n")), true, nil
}

// rawOf turns a page value back into the YAML value it stands for.
func rawOf(f assumptionField, v any) (any, error) {
	if r, ok := v.(rawYAML); ok {
		return r, nil
	}
	if t, ok, err := asYAMLText(v); ok {
		return t, err
	}
	v, err := fromYAMLText(v)
	if err != nil || v == nil {
		return v, err
	}
	switch {
	case f.Shape == kindVList:
		asList := f
		asList.Shape = kindList
		rules, err := decodeRules(v)
		if err != nil {
			return nil, err
		}
		if len(rules) == 1 && rules[0].Raw != nil {
			return rawYAML{rules[0].Raw}, nil
		}
		if len(rules) == 0 && f.EmptyList {
			return []any{}, nil // a list saved empty (survival_benefits: [])
		}
		if len(rules) == 1 && len(rules[0].When) == 0 {
			return rawOf(asList, rules[0].Value)
		}
		var out []any
		for _, r := range rules {
			items, err := rawOf(asList, r.Value)
			if err != nil {
				return nil, err
			}
			m := whenRaw(r.When)
			m["value"] = items
			out = append(out, m)
		}
		return out, nil
	case f.Shape == kindItems:
		if _, ok := v.([]any); !ok {
			m, _ := v.(map[string]any)
			return rawItem(f.Item, m)
		}
		return rawOf(withShape(f, kindList), v)
	case f.Shape == kindList || f.Kind == kindList:
		list, _ := v.([]any)
		out := []any{}
		for i, it := range list {
			m, _ := it.(map[string]any)
			r, err := rawItem(f.Item, m)
			if err != nil {
				return nil, fmt.Errorf("item %d: %w", i+1, err)
			}
			out = append(out, r)
		}
		return out, nil
	case f.Shape == kindBlock || f.Kind == kindBlock:
		m, _ := v.(map[string]any)
		return rawItem(f.Item, m)
	case isVarying(f.Kind):
		if text, ok := v.(string); ok && f.WholeScalar {
			if _, err := exactIntegerText(text); err == nil {
				return text, nil
			}
		}
		if _, plainNumber := v.(float64); plainNumber && f.Kind == kindVNumber {
			return v, nil // a number as it is (a list item's number, UI03: one value for every policy)
		}
		rules, err := decodeRules(v)
		if err != nil {
			return nil, err
		}
		if len(rules) == 1 && rules[0].Raw != nil {
			if f.Rules == holdingRules {
				return rawYAML{renameRead(rules[0].Raw, "from_inforce", "from_holdings")}, nil
			}
			return rawYAML{rules[0].Raw}, nil
		}
		if len(rules) == 1 && len(rules[0].When) == 0 {
			return fromYAMLText(rules[0].Value)
		}
		var out []any
		for _, r := range rules {
			m := whenRaw(r.When)
			val, err := fromYAMLText(r.Value)
			if err != nil {
				return nil, err
			}
			m["value"] = val
			out = append(out, m)
		}
		return out, nil
	}
	return v, nil
}

// whenRaw is a rule's conditions as a file writes them: one plan, cohort or
// class as itself rather than a list of one.
func whenRaw(when map[string]any) map[string]any {
	m := map[string]any{}
	for k, x := range when {
		if l, ok := x.([]any); ok && len(l) == 1 && (k == "plan" || k == "cohort" || k == "uw_class") {
			x = l[0]
		}
		if l, ok := x.([]string); ok && len(l) == 1 {
			x = l[0]
		}
		m[k] = x
	}
	return m
}

// blankRate reports whether a rate source (kindRateSource) gives none of
// its parts: blank, its key left out as before it was given. (A scale or
// spread alone is a sensitivity's part over the base's tenor.)
func blankRate(f assumptionField, v any) bool {
	m, ok := v.(map[string]any)
	if !ok || f.Kind != kindRateSource {
		return false
	}
	for _, x := range m {
		if !emptyValue(x) {
			return false
		}
	}
	return true
}

// clearedBlanks is a generic document's save with each field cleared (its box
// emptied, or Value picked and none typed) blank: over a base the key is
// written ~, as the page's Default pick is, so that the field runs as the page
// shows it and not as the base's. The base of a stress's class input is each
// class's file and an every-portfolio file has no one base, so the save does
// not look for the base's value. A list by year that holds nothing is left out
// where there is no base, as in a product's file (emitField): the loaders
// refuse an empty list, and a blank never stops a save. A field with no blank
// meaning is sent as it is (a list with none, Blank, too: a generator's
// shifts, refused in the loader's words).
func clearedBlanks(req docReq) docReq {
	if req.Kind == docLiability {
		return req
	}
	sch, err := schemaFor(req.Kind)
	if err != nil {
		return req
	}
	over := map[string]bool{}
	if req.Extends != "" || req.AllLines {
		over = setOf(req.Overrides)
	}
	req.Values, req.Blanked = maps.Clone(req.Values), slices.Clone(req.Blanked)
	for _, f := range sch.Fields {
		v := req.Values[f.Key]
		_, op := req.Operators[f.Key]
		own := over[f.Key] && !op
		if emptied := f.Blank != "" && emptiedList(f, v); !emptied && !(own && blankValue(v) && (f.Blank != "" || f.BlankDefault != nil)) {
			continue
		}
		req.Values[f.Key] = nil
		if own && !slices.Contains(req.Blanked, f.Key) {
			req.Blanked = append(req.Blanked, f.Key)
		}
	}
	return earnedRateWritten(req)
}

// emptiedList reports whether v, a list by year's value, is a list that holds
// nothing, or one rule for every holding with such a list.
func emptiedList(f assumptionField, v any) bool {
	l, ok := v.([]any)
	switch {
	case !ok:
		return false
	case f.Kind == kindVector:
		return len(l) == 0
	case f.Kind != kindVVector || len(l) != 1:
		return false
	}
	m, _ := l[0].(map[string]any)
	x, ok := m["value"].([]any)
	return ok && len(x) == 0 && blankValue([]any{map[string]any{"when": m["when"], "raw": m["raw"]}})
}

// numberChoices reports whether a field's choices are whole numbers (a
// template's coupons a year), which the page holds as text.
func numberChoices(f assumptionField) bool {
	return len(f.Options) > 0 && !slices.ContainsFunc(f.Options, func(o string) bool { _, err := strconv.Atoi(o); return err != nil })
}

// rawItem is an item's values as the YAML map they stand for.
func rawItem(fields []assumptionField, m map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for _, f := range fields {
		v, ok := m[f.Key]
		if !ok || v == nil || blankRate(f, v) {
			continue
		}
		r, err := rawOf(f, v)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Key, err)
		}
		cur := out
		parts := strings.Split(f.Key, ".")
		for _, p := range parts[:len(parts)-1] {
			next, _ := cur[p].(map[string]any)
			if next == nil {
				next = map[string]any{}
				cur[p] = next
			}
			cur = next
		}
		cur[parts[len(parts)-1]] = r
	}
	return out, nil
}

// flow writes a decoded YAML value as flow YAML: maps with their keys in
// order, strings quoted only when needed.
func flow(v any) string {
	switch x := v.(type) {
	case nil:
		return "~"
	case rawYAML: // a value the page holds as written (a read per policy: {from_inforce}, {from_table})
		return flow(x.v)
	case string:
		return yamlString(x)
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return fmtNum(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = flow(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		reads := x["from_inforce"] != nil || x["from_holdings"] != nil || x["from_table"] != nil
		rank := func(k string) int {
			if i := slices.Index(readKeyOrder, k); reads && i >= 0 {
				return len(flowKeyOrder) + 1 + i
			}
			if i := slices.Index(flowKeyOrder, k); i >= 0 {
				return i
			}
			return len(flowKeyOrder)
		}
		sort.Slice(keys, func(i, j int) bool {
			pi, pj := rank(keys[i]), rank(keys[j])
			if pi != pj {
				return pi < pj
			}
			return keys[i] < keys[j]
		})
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = yamlString(k) + ": " + flow(x[k])
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return yamlString(fmt.Sprint(v))
}

// flowKeyOrder puts the keys of a flow map in the order a person writes
// them (a rate source's tenor before its scalar and spread); other keys
// follow, sorted.
var flowKeyOrder = []string{"name", "rate", "tenor", "table", "scale", "scalar", "spread", "by_issue_age", "type", "base_year", "last_year", "years",
	"fixed_growth", "measure", "dividend_yield", "specified_by_policy_year", "age", "moneyness", "value"}

// readKeyOrder puts a value read from the in-force file or a table last, in
// the order the loader documents it: {channel: bank, from_inforce:
// lapse_adj, default: 1.2}, {from_table: f.csv, columns: {SEG: plan}}.
var readKeyOrder = []string{"from_inforce", "from_holdings", "from_table", "columns", "between", "past_last_row", "past_last_column", "codes", "default", "apply"}

// renderLeaf is the text after "key:" for a field's raw value (rawOf) at
// an indent.
func renderLeaf(f assumptionField, raw any, dir, ind string) (string, error) {
	if f.Kind == kindItems { // a list of items, or one block
		if _, ok := raw.([]any); ok {
			f.Kind = kindList
		} else {
			f.Kind = kindBlock
		}
	}
	if t, ok := raw.(yamlText); ok {
		if tt := strings.TrimSpace(string(t)); !strings.Contains(tt, "\n") && (strings.HasPrefix(tt, "{") || strings.HasPrefix(tt, "[")) {
			return " " + string(t), nil
		}
		var b strings.Builder
		for _, l := range strings.Split(string(t), "\n") {
			b.WriteString("\n" + ind + "  " + l)
		}
		return b.String(), nil
	}
	if r, ok := raw.(rawYAML); ok {
		return " " + flow(r.v), nil
	}
	// A number a file scales or adds to: {times: x} or {plus: x}
	// (overrides mode, ownValues).
	if m, ok := raw.(map[string]any); ok && len(m) == 1 && f.Operator {
		for k, v := range m {
			if n, err := num(v); err == nil && (k == yamlx.TimesKey || k == yamlx.PlusKey) {
				return " " + fieldOp{Op: k, Operand: n}.text(), nil
			}
		}
	}
	if isVarying(f.Kind) {
		if list, ok := raw.([]any); ok && len(list) > 0 {
			// A rule list, its first rule perhaps with no value (a row
			// left blank: the number's blank for its policies).
			if m, ok := list[0].(map[string]any); ok && !isVectorKind(f.Kind) {
				if _, rule := m["value"]; rule {
					return renderRules(f, list, dir, ind)
				}
			}
			if _, ok := list[0].(map[string]any); ok && isVectorKind(f.Kind) {
				return renderRules(f, list, dir, ind)
			}
		}
		inner := f
		inner.Kind = strings.TrimPrefix(f.Kind, "v_")
		switch inner.Kind {
		case "number":
			inner.Kind = kindNumber
			if f.WholeScalar {
				inner.Kind = kindInteger
			}
		case "vector":
			inner.Kind = kindVector
		case "path", "text":
			inner.Kind = kindText
			if f.Kind == kindVPath {
				inner.Kind = kindPath
			}
		default:
			inner.Kind = kindYAML
		}
		return renderLeaf(inner, raw, dir, ind)
	}
	switch f.Kind {
	case kindText, kindChoice, kindDate:
		if f.List {
			return " " + textList(raw), nil
		}
		if _, isText := raw.(string); !isText && f.Kind == kindChoice && numberChoices(f) {
			return " " + flow(raw), nil // a number the file or the page has as one
		}
		return " " + yamlString(fmt.Sprint(raw)), nil
	case kindPath:
		if list, ok := raw.([]any); ok {
			return renderPathList(list, dir, ind), nil
		}
		if x, ok := flatRateOf(raw); ok {
			return " " + x, nil
		}
		if x, ok := tableRefFlow(raw, dir); ok {
			return " " + x, nil
		}
		p := strings.TrimSpace(fmt.Sprint(raw))
		if f.AbsOutside {
			return " " + yamlString(relInside(dir, p)), nil
		}
		return " " + yamlString(relTo(dir, p)), nil
	case kindNumber, kindInteger:
		if file, ok := numberTableOf(f, raw); ok {
			return " {" + yamlx.FromTableKey + ": " + yamlString(relTo(dir, file)) + "}", nil
		}
		if f.Kind == kindInteger {
			text, err := exactIntegerText(raw)
			if err == nil {
				return " " + text, nil
			}
			if f.ExactInteger {
				// The loader's treatment of fractional numbers is unchanged.
				// Only whole numbers take the new exact path.
				if n, numeric := num(raw); numeric == nil && math.Trunc(n) != n {
					return " " + fmtNum(n), nil
				}
				return "", err
			}
		}
		n, err := num(raw)
		if err != nil {
			return "", err
		}
		return " " + fmtNum(n), nil
	case kindBool:
		switch x := raw.(type) {
		case bool:
			return " " + strconv.FormatBool(x), nil
		case string:
			return " " + strings.ToLower(strings.TrimSpace(x)), nil
		}
		return "", fmt.Errorf("%v is not true or false", raw)
	case kindVector:
		s, err := emitVector(raw)
		return " " + s, err
	case kindRateTable:
		return emitRateTable(raw, dir)
	case kindTextList:
		return " " + textList(raw), nil
	case kindList:
		return renderList(f.Item, raw, dir, ind)
	case kindVList:
		if isRuleList(raw) {
			var b strings.Builder
			for i, r := range raw.([]any) {
				m, _ := r.(map[string]any)
				when := map[string]any{}
				for k, v := range m {
					if k != "value" {
						when[k] = v
					}
				}
				cond, err := emitWhen(when)
				if err != nil {
					return "", fmt.Errorf("rule %d: %w", i+1, err)
				}
				fmt.Fprintf(&b, "\n%s  - {%svalue: %s}", ind, cond, flow(m["value"]))
			}
			return b.String(), nil
		}
		return renderList(f.Item, raw, dir, ind)
	case kindPairs:
		pairs, _ := raw.([]any)
		if len(pairs) == 0 {
			return " {}", nil
		}
		var b strings.Builder
		for _, p := range pairs {
			kv, _ := p.([]any)
			if len(kv) != 2 {
				return "", fmt.Errorf("expected [name, value] pairs")
			}
			text := flow(kv[1]) // a block, such as a sales plan override
			if s, ok := kv[1].(string); ok {
				text = yamlString(relTo(dir, strings.TrimSpace(s)))
			}
			fmt.Fprintf(&b, "\n%s  %s: %s", ind, yamlString(fmt.Sprint(kv[0])), text)
		}
		return b.String(), nil
	case kindBlock:
		m, _ := raw.(map[string]any)
		if len(m) == 0 {
			return " {}", nil
		}
		var b strings.Builder
		err := renderMap(&b, f.Item, m, dir, ind+"  ")
		return "\n" + strings.TrimSuffix(b.String(), "\n"), err
	}
	return " " + flow(raw), nil
}

// renderPathList writes a path key given a list (a line's reinsurance: a
// list of treaty files): each item a path, or a map whose file is a path
// and whose other keys are written as they are, file first.
func renderPathList(list []any, dir, ind string) string {
	if len(list) == 0 {
		return " []"
	}
	var b strings.Builder
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			fmt.Fprintf(&b, "\n%s  - %s", ind, yamlString(relTo(dir, strings.TrimSpace(fmt.Sprint(it)))))
			continue
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			if k != "file" {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		lead := ind + "  - "
		if f, ok := m["file"]; ok {
			fmt.Fprintf(&b, "\n%sfile: %s", lead, yamlString(relTo(dir, strings.TrimSpace(fmt.Sprint(f)))))
			lead = ind + "    "
		}
		for _, k := range keys {
			if sub, ok := m[k].(map[string]any); ok && len(sub) > 0 {
				fmt.Fprintf(&b, "\n%s%s:", lead, yamlString(k))
				names := make([]string, 0, len(sub))
				for n := range sub {
					names = append(names, n)
				}
				sort.Strings(names)
				for _, n := range names {
					fmt.Fprintf(&b, "\n%s      %s: %s", ind, yamlString(n), flow(sub[n]))
				}
			} else {
				fmt.Fprintf(&b, "\n%s%s: %s", lead, yamlString(k), flow(m[k]))
			}
			lead = ind + "    "
		}
	}
	return b.String()
}

// renderRules writes a varies-by rule list, one rule a line.
func renderRules(f assumptionField, list []any, dir, ind string) (string, error) {
	var b strings.Builder
	inner := f
	inner.Kind = strings.TrimPrefix(f.Kind, "v_")
	if inner.Kind == "path" {
		inner.Kind = kindPath
	} else if inner.Kind != kindNumber && inner.Kind != kindVector {
		inner.Kind = kindYAML
	}
	for i, r := range list {
		m, _ := r.(map[string]any)
		when := map[string]any{}
		for k, v := range m {
			if k != "value" {
				when[k] = v
			}
		}
		cond, err := emitWhen(when)
		if err != nil {
			return "", fmt.Errorf("rule %d: %w", i+1, err)
		}
		if m["value"] == nil {
			// A rule with no value: the number's own blank for its
			// policies, written as such (the loader reads it so).
			fmt.Fprintf(&b, "\n%s  - {%s}", ind, strings.TrimSuffix(cond, ", "))
			continue
		}
		val, err := renderLeaf(inner, m["value"], dir, ind)
		if err != nil {
			return "", fmt.Errorf("rule %d: %w", i+1, err)
		}
		fmt.Fprintf(&b, "\n%s  - {%svalue:%s}", ind, cond, val)
	}
	return b.String(), nil
}

// renderList writes a list of items in block style, each item's keys in
// the item schema's order.
func renderList(item []assumptionField, raw any, dir, ind string) (string, error) {
	list, _ := raw.([]any)
	if len(list) == 0 {
		return " []", nil
	}
	var b strings.Builder
	for i, it := range list {
		m, _ := it.(map[string]any)
		var ib strings.Builder
		if err := renderMap(&ib, item, m, dir, ind+"    "); err != nil {
			return "", fmt.Errorf("item %d: %w", i+1, err)
		}
		text := ib.String()
		if text == "" {
			fmt.Fprintf(&b, "\n%s  - {}", ind)
			continue
		}
		text = ind + "  - " + strings.TrimPrefix(text, ind+"    ")
		b.WriteString("\n" + strings.TrimSuffix(text, "\n"))
	}
	return b.String(), nil
}

// renderMap writes a raw map's keys by a schema (dotted keys as nested
// blocks), one a line at an indent.
func renderMap(b *strings.Builder, fields []assumptionField, m map[string]any, dir, ind string) error {
	var open []string
	for _, f := range fields {
		v, ok := lookupRaw(m, f.Key)
		if !ok || v == nil {
			continue
		}
		parts := strings.Split(f.Key, ".")
		parents := parts[:len(parts)-1]
		common := 0
		for common < len(open) && common < len(parents) && open[common] == parents[common] {
			common++
		}
		open = open[:common]
		for _, p := range parents[common:] {
			fmt.Fprintf(b, "%s%s%s:\n", ind, indent(len(open)), p)
			open = append(open, p)
		}
		pre := ind + indent(len(open))
		text, err := renderLeaf(f, v, dir, pre)
		if err != nil {
			return fmt.Errorf("%s: %w", f.Key, err)
		}
		fmt.Fprintf(b, "%s%s:%s\n", pre, parts[len(parts)-1], text)
	}
	return nil
}

// emitGeneric writes a generic document from values, whole: a header line
// and every field the values set, in schema order.
func emitGeneric(s documentSchema, values map[string]any, dir string) ([]byte, error) {
	raw := map[string]any{}
	for _, f := range s.Fields {
		v := values[f.Key]
		if v == nil {
			continue
		}
		r, err := rawOf(f, v)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Key, err)
		}
		setRaw(raw, f.Key, r)
	}
	var b strings.Builder
	if s.Header != "" {
		b.WriteString(s.Header)
	} else {
		fmt.Fprintf(&b, "# %s, saved by the Actuarigo GUI. Paths are relative to this file.\n", s.Label)
	}
	if writeFormatVersion && slices.Contains(versionedKinds, s.Kind) {
		fmt.Fprintf(&b, "\n%s: %d\n", yamlx.FormatVersionKey, upgrade.Current(upgradeKind(s.Kind)))
	}
	b.WriteString("\n")
	if s.Kind == docSensitivities {
		if l, _ := raw["sensitivities"].([]any); len(l) == 0 {
			return []byte(fmt.Sprintf("# Sensitivities, saved by the Actuarigo GUI.\n\nformat_version: %d\n\nsensitivities: []\n", upgrade.Current(upgrade.KindSensitivities))), nil
		}
	}
	if err := renderMap(&b, s.Fields, raw, dir, ""); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

// writeFormatVersion is set once the page writes format version 2 files
// (Step 1.6 of the GUI rewrite): until then a file written whole keeps the
// Phase 0 reference layout.
var writeFormatVersion = true

// versionedKinds carry format_version.
var versionedKinds = []docKind{docLiability, docReinsurance, docSensitivities, docFinancials, docGenerator, docPortfolio, docAssetClass, docPortfolioStress, docStrategy, docAssetOverlay, docEntities, docBlocks, docSegments}

func setRaw(m map[string]any, key string, v any) {
	parts := strings.Split(key, ".")
	cur := m
	for _, p := range parts[:len(parts)-1] {
		next, _ := cur[p].(map[string]any)
		if next == nil {
			next = map[string]any{}
			cur[p] = next
		}
		cur = next
	}
	cur[parts[len(parts)-1]] = v
}

// sameValue reports whether two page values are the same, as JSON.
func sameValue(a, b any) bool {
	ja, err1 := json.Marshal(a)
	jb, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(ja, jb)
}

// jsonRoundMap is jsonRound of a map.
func jsonRoundMap(v any) map[string]any { return jsonRound(v).(map[string]any) }

// jsonRound is a value as the page would send it back: through JSON.
func jsonRound(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if json.Unmarshal(b, &out) != nil {
		return v
	}
	return out
}

// patchFields rewrites the fields of a file's text whose values changed:
// set writes one (render gives its text at an indent), and a field whose
// new value is nil is deleted. keys are the fields in the order the
// document writes them, for where a new key goes.
func patchFields(raw []byte, keys []string, changed map[string]bool, render func(key, ind string) (string, error), del func(key string) bool) ([]byte, error) {
	p, err := yamlx.NewPatch(raw)
	if err != nil {
		return nil, err
	}
	var errs []error
	for i, k := range keys {
		if !changed[k] {
			continue
		}
		if del(k) {
			if err := p.Delete(k); err != nil {
				return nil, err
			}
			continue
		}
		var renderErr error
		err := p.Set(k, func(ind string) string {
			s, err := render(k, ind)
			renderErr = err
			return s
		}, siblingsBefore(keys[:i], k))
		if renderErr != nil {
			errs = append(errs, fmt.Errorf("%s: %w", k, renderErr))
			continue
		}
		if err != nil {
			return nil, err
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return p.Bytes(), nil
}

// siblingsBefore are the keys before key, in order, that share its block.
func siblingsBefore(before []string, key string) []string {
	parent := ""
	if i := strings.LastIndex(key, "."); i >= 0 {
		parent = key[:i]
	}
	var out []string
	for _, k := range before {
		kp := ""
		if i := strings.LastIndex(k, "."); i >= 0 {
			kp = k[:i]
		}
		switch {
		case kp == parent:
			out = append(out, k)
		case parent != "" && strings.HasPrefix(kp, parent+"."):
			// A key of a block inside this one: the block's key.
			out = append(out, parent+"."+strings.Split(strings.TrimPrefix(kp, parent+"."), ".")[0])
		case parent == "" && kp != "":
			out = append(out, strings.Split(kp, ".")[0])
		}
	}
	return out
}

// readFile reads a document's file through the server's Files.
func readDoc(files Files, path string) ([]byte, bool, error) {
	raw, err := files.Read(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err == nil {
		err = yamlx.CheckEncoding(raw, path)
	}
	return raw, err == nil, err
}

// docDir is the folder a document's paths are relative to.
func docDir(path string) string { return filepath.Dir(path) }

// withShape is a field with the shape given (an items field read as a list).
func withShape(f assumptionField, shape string) assumptionField {
	f.Shape = shape
	return f
}

// numberTableOf is the table a number field reads in place of its number
// ({from_table: file}: the statements' earned rate by projection year,
// PJ1c), for a field whose loader declares the index it reads a table
// along (f.Indexes): the value as the page holds it, a map, or the one
// rule a table page writes ([{when: {}, raw: {from_table: file}}]).
func numberTableOf(f assumptionField, raw any) (string, bool) {
	if len(f.Indexes) == 0 || isVarying(f.Kind) {
		return "", false
	}
	if list, ok := raw.([]any); ok && len(list) == 1 {
		if r, ok := list[0].(map[string]any); ok {
			raw = r["raw"]
		}
	}
	m, ok := raw.(map[string]any)
	if !ok || len(m) != 1 {
		return "", false
	}
	file, ok := m[yamlx.FromTableKey].(string)
	if !ok || strings.TrimSpace(file) == "" {
		return "", false
	}
	return strings.TrimSpace(file), true
}

// numberTableIndexes are the indexes a number field of a document (not a
// liability assumption) reads its table along, as its loader declares
// them: the statements' earned rate, by projection year (PJ1c). Nil for
// a key with none.
func numberTableIndexes(key string) []string {
	if _, ok := fieldByKey(key); ok {
		return nil
	}
	for _, sch := range documentSchemas {
		for _, f := range sch.Fields {
			if f.Key == key && f.Kind == kindNumber && len(f.Indexes) > 0 {
				return f.Indexes
			}
		}
	}
	return nil
}
