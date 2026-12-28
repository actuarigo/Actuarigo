package gui

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A rule of a varied input saved with no value (Varies by…: a row left
// blank, or a sensitivity's row left on Base) loads as none where none is
// allowed: an item's rule run against Default. Where the loader needs a
// value, the file it would write does not load. On a product's or a
// sensitivity's file that loads, such a save is refused before the file is
// written (blankRulesRefusal), the rows named, the page keeping them
// (ACT-112). A file that does not load yet (a product being finished) and
// a draft are written as before.

// blankRule is a rule with no value, where a save's values hold it: path
// is the key as the loaders write it ("premium.pct_by_policy_year",
// "riders[0] (TERM_SPOUSE).mortality"), n its place in the list from 1,
// of rules; last when it is the list's rule for everyone else. list is the
// whole list, as the page sent it.
type blankRule struct {
	path    string
	n, of   int
	last    bool
	matcher string // path with the items' places taken out: what a loader names
	list    []any
}

// blankRules are the rules in a save's values (the form's {when, value}
// lists, in items too) that have no value: none, "", an empty list or an
// empty block, and no table either. In key order.
func blankRules(values map[string]any) []blankRule {
	var out []blankRule
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		walkBlankRules(k, k, values[k], &out)
	}
	return out
}

func walkBlankRules(path, matcher string, v any, out *[]blankRule) {
	switch x := v.(type) {
	case []any:
		if isFormRules(x) {
			for i, r := range x {
				row := r.(map[string]any)
				if blankRow(row) {
					when, _ := row["when"].(map[string]any)
					*out = append(*out, blankRule{path: path, n: i + 1, of: len(x), last: len(when) == 0 && i == len(x)-1, matcher: matcher, list: x})
				}
			}
			return
		}
		for i, it := range x {
			p := fmt.Sprintf("%s[%d]", path, i)
			if m, ok := it.(map[string]any); ok {
				if name, ok := m["name"].(string); ok && name != "" {
					p += " (" + name + ")"
				}
			}
			walkBlankRules(p, matcher, it, out)
		}
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			walkBlankRules(path+"."+k, matcher+"."+k, x[k], out)
		}
	}
}

// blankRow is a form's rule with no value and no table.
func blankRow(row map[string]any) bool { return emptyValue(row["value"]) && emptyValue(row["raw"]) }

// withoutBlankRules is a save's value with the blank rules left out of each
// list that also has a rule with a value; a list of only blank rules is
// kept, having no other value to try.
func withoutBlankRules(v any) any {
	switch x := v.(type) {
	case []any:
		if isFormRules(x) {
			left := slices.DeleteFunc(slices.Clone(x), func(r any) bool { return blankRow(r.(map[string]any)) })
			if len(left) == 0 {
				return x
			}
			return left
		}
		out := make([]any, len(x))
		for i, it := range x {
			out[i] = withoutBlankRules(it)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, it := range x {
			out[k] = withoutBlankRules(it)
		}
		return out
	}
	return v
}

// isFormRules is a form's list of rules (a save's values): every entry a block
// with when.
func isFormRules(xs []any) bool {
	if len(xs) == 0 {
		return false
	}
	for _, x := range xs {
		m, ok := x.(map[string]any)
		if !ok {
			return false
		}
		if _, ok := m["when"]; !ok {
			return false
		}
	}
	return true
}

func emptyValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

// itemPlace is an item's place in a loader's key ("riders[0] (TERM_SPOUSE)"
// or "riders[0]"): taken out, the key is the one a rule's matcher names.
var itemPlace = regexp.MustCompile(`\[\d+\](?: \([^)]*\))?`)

// blankRulesRefusal is the refusal of a save that has blank rules and whose
// file does not load (loadErr, the file the save would write, checked). For
// each varied input with a blank rule that the refusal names, in the
// loaders' key form (uiMessage says it in the page's labels):
//
//   - a value the loader refuses is said at the rule that holds it
//     (refusedRule);
//   - the blank rules are named when they are the reason: the list has no
//     other rule, or the key is no longer refused once they are left out
//     (left, the check of the same save without them, made when needed);
//   - anything else is said in the loader's own words.
//
// nil when the file loads or none of its refusals is of such an input.
func blankRulesRefusal(rules []blankRule, loadErr error, left func() error) error {
	if loadErr == nil || len(rules) == 0 {
		return nil
	}
	left = sync.OnceValue(left)
	var out []error
	for len(rules) > 0 {
		r, n := rules[0], 1
		for n < len(rules) && rules[n].path == r.path {
			n++
		}
		blank := rules[:n] // the input's blank rules
		rules = rules[n:]
		if err := refusedRule(r, loadErr); err != nil {
			out = append(out, err)
			continue
		}
		said := saidOf(loadErr, r.matcher)
		if len(said) == 0 {
			continue
		}
		if n < r.of {
			without := left()
			if err := refusedRule(r, without); err != nil {
				out = append(out, err) // a value the blank's refusal hid
				continue
			}
			if len(saidOf(without, r.matcher)) > 0 {
				out = append(out, said...)
				continue
			}
		}
		for _, b := range blank {
			which := fmt.Sprintf("rule %d of %d", b.n, b.of)
			if b.last {
				which += " (everyone else)"
			}
			out = append(out, fmt.Errorf("%s: %s has no value; give it one, or remove the rule", b.where(), which))
		}
	}
	return errors.Join(out...)
}

// where is the rule's input as a refusal names it.
func (r blankRule) where() string {
	if w, ok := blankRuleRows[r.path]; ok {
		return w
	}
	// One income rider every policy holds has no place in a list.
	return strings.Replace(r.path, ".glwb.", ".glwb[0].", 1)
}

// saidOf are err's messages that name key.
func saidOf(err error, key string) []error {
	var out []error
	for _, m := range splitErr(err) {
		if mentionsKey(itemPlace.ReplaceAllString(m, ""), key) {
			out = append(out, errors.New(checkPlace.ReplaceAllString(m, "")))
		}
	}
	return out
}

// checkPlace is a decoder's place in the text checkText wrote beside the
// file and removed: no file or line of the user's. (A folder's name can
// hold spaces.)
var checkPlace = regexp.MustCompile(`(?m)^[^\n]*?\.check:\d+: `)

// refusedRule is the first rule of r's list whose value err refuses:
// "mortality.additive: rule 1 of 2 (male): 5 is outside -1 to 1"; nil when
// err refuses none of their values.
func refusedRule(r blankRule, err error) error {
	for _, ve := range yamlx.ValueErrors(err) {
		if !r.named(ve.Key) {
			continue
		}
		for i, x := range r.list {
			row := x.(map[string]any)
			if !holdsValue(row["value"], ve) {
				continue
			}
			which := "everyone else"
			if when, _ := row["when"].(map[string]any); len(when) > 0 {
				which = ruleWho(when)
			}
			return fmt.Errorf("%s: rule %d of %d (%s): %v %s", r.where(), i+1, r.of, which, refusedValue(ve), ruleWords(ve))
		}
	}
	return nil
}

var (
	itemNameIn   = regexp.MustCompile(` \([^)]*\)`)
	itemNamed    = regexp.MustCompile(`\[\d+\] \(([^)]*)\)`)
	elementPlace = regexp.MustCompile(`\[(\d+)\]$`)
	// ruleGives is a secondary guarantee's end read from rules (its
	// ValueError's value, in words: assumptions' NotWhole).
	ruleGives = regexp.MustCompile(`^a Varies by… rule gives (\S+), not a whole number$`)
)

// named reports whether key, a check's, is the list's: the same item where
// it names one (by place, or a rider by name), a value of a list by year at
// its place there. A strategy's list by policy year is checked under its
// one-value key (participation for participation_by_policy_year).
func (r blankRule) named(key string) bool {
	at := elementPlace.ReplaceAllString(key, "")
	is := func(k string) bool {
		return k == r.matcher || k == itemNamed.ReplaceAllString(r.path, " $1") ||
			itemNameIn.ReplaceAllString(k, "") == itemNameIn.ReplaceAllString(r.path, "")
	}
	return is(at) || at != key && is(at+"_by_policy_year")
}

// holdsValue reports whether v, a rule's value, is the one ve refuses: the
// number, or a list by year with the number at the key's place.
func holdsValue(v any, ve *yamlx.ValueError) bool {
	if l, ok := v.([]any); ok {
		m := elementPlace.FindStringSubmatch(ve.Key)
		if m == nil {
			return false
		}
		i, err := strconv.Atoi(m[1])
		if err != nil || i >= len(l) {
			return false
		}
		v = l[i]
	}
	x, err1 := num(v)
	y, err2 := num(refusedValue(ve))
	return err1 == nil && err2 == nil && x == y
}

// refusedValue is the number ve refuses, taken out of its words where a
// rule's is given in words.
func refusedValue(ve *yamlx.ValueError) any {
	if s, ok := ve.Value.(string); ok {
		if m := ruleGives.FindStringSubmatch(s); m != nil {
			return m[1]
		}
	}
	if x, ok := ve.Value.(float64); ok {
		return fmtNum(x) // as the page shows it: 1000000, never 1e+06
	}
	return ve.Value
}

var interval = regexp.MustCompile(`^is outside ([\[(])([^,]+), ([^\])]+)([\])])(?: \([^)]*\))?$`)

// ruleWords is what ve's value breaks, its range in words: "is outside -1 to
// 1", an end that is not itself allowed said when it is the value.
func ruleWords(ve *yamlx.ValueError) string {
	m := interval.FindStringSubmatch(ve.Rule)
	if m == nil {
		return ve.Rule
	}
	out := "is outside " + m[2] + " to " + m[3]
	if v := fmt.Sprint(refusedValue(ve)); m[1] == "(" && v == m[2] || m[4] == ")" && v == m[3] {
		out += " (" + v + " itself is not allowed)"
	}
	return out
}

var ageRange = regexp.MustCompile(`\[(\S+), (\S+)\]`)

// ruleWho is a rule's condition in a few words: "male", "male, issue age 40
// to 59", "plan WL10".
func ruleWho(when map[string]any) string {
	cond, err := emitWhen(when)
	if err != nil {
		return "its own policies"
	}
	who := strings.TrimPrefix(whenWords(cond), "For ")
	for k, v := range when { // a class's code in words: super preferred
		if c, ok := v.(string); ok && (k == "uw_class" || k == "smoker") {
			who = strings.ReplaceAll(who, c, strings.ReplaceAll(c, "_", " "))
		}
	}
	return ageRange.ReplaceAllString(strings.TrimPrefix(who, "sex "), "$1 to $2")
}

// blankRuleRows are the keys a page draws under a row of another name than
// the key's label: the row's name (as premiumShareWords says the loader's
// refusal of the same key).
var blankRuleRows = map[string]string{"premium.pct_by_policy_year": "Scheduled premium"}

// mentionsKey reports whether msg names key as a key of its own (not as
// the start of a longer one).
func mentionsKey(msg, key string) bool {
	for i := 0; ; {
		j := strings.Index(msg[i:], key)
		if j < 0 {
			return false
		}
		at := i + j
		end := at + len(key)
		before := at == 0 || !keyChar(msg[at-1]) || msg[at-1] == '/' || msg[at-1] == '\\'
		after := end == len(msg) || msg[end] == '.' || !keyChar(msg[end])
		if before && after {
			return true
		}
		i = at + 1
	}
}

// checkText checks (check) the text a save would write, the way the save's own
// check loads the file, before anything is written: the text written
// beside the file (a hidden name, removed again). checked is false when
// that file could not be written (nothing was checked).
func (s *Server) checkText(path string, text []byte, check func(tmp string) error) (checked bool, err error) {
	files := s.files()
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".check")
	if werr := files.Write(tmp, text); werr != nil {
		return false, nil
	}
	defer func() { _ = files.Remove(tmp) }()
	return true, check(tmp)
}

// checkBlankRules is the check, before a save writes a product's or a
// sensitivity's file that loads, of the text it would write when the
// save's values hold a blank rule: the text is written beside the file
// (a hidden name, removed again) and loaded the way the save's own check
// loads the file. The refusal (blankRulesRefusal) when its blank rules
// keep it from loading; nil otherwise, the save going on as before.
func (s *Server) checkBlankRules(req docReq, text []byte) error {
	rules := blankRules(req.Values)
	// A field scaled or added to is written as its operator: the value the
	// page sends with it is the base's, blank or not, and no rule of the
	// save's.
	rules = slices.DeleteFunc(rules, func(r blankRule) bool { _, op := req.Operators[r.matcher]; return op })
	var empty []string // keys with no rule or item left
	for k, v := range req.Values {
		if l, ok := v.([]any); ok && len(l) == 0 {
			empty = append(empty, k)
		}
	}
	if len(rules) == 0 && len(empty) == 0 {
		return nil
	}
	checked, err := s.checkText(req.Path, text, func(tmp string) error { return s.liabilityCheck(req, tmp) })
	if !checked {
		// Not checked here: the save's own check after writing still lists
		// what keeps the file from loading.
		return nil
	}
	if err != nil && s.emptied(req, empty) {
		return err
	}
	return blankRulesRefusal(rules, err, func() error {
		less := req
		less.Values = withoutBlankRules(req.Values).(map[string]any)
		text, _, eerr := s.emitDoc(less)
		if eerr != nil {
			return err // not tried: the loader's own words stand
		}
		checked, lerr := s.checkText(less.Path, text, func(tmp string) error { return s.liabilityCheck(less, tmp) })
		if !checked {
			return err
		}
		return lerr
	})
}

// emptied reports whether a save changes one of keys to a list with no rule
// or item (the last one removed, or a feature switched on with none yet).
// Where the file then does not load, the save is refused in the loader's
// words.
func (s *Server) emptied(req docReq, keys []string) bool {
	if len(keys) == 0 {
		return false
	}
	d, err := s.loadDoc(docLiability, req.Path, req.Product)
	return err == nil && slices.ContainsFunc(keys, func(k string) bool { return !sameValue(jsonRound(d.Values[k]), []any{}) })
}

// withoutItems is a save's values and overrides with the settings that go
// with a feature's list (a secondary guarantee's testing and lapses) left
// out while the list holds no item and they are blank or at their defaults:
// switched on with nothing typed, there is nothing yet for them to act on,
// and the loader takes none of them without an item.
func withoutItems(req docReq) docReq {
	var gone []string
	for _, ft := range features {
		if !ft.List {
			continue
		}
		var rest []string
		empty := false
		for _, f := range assumptionFields {
			if f.Feature != ft.Name || !f.appliesTo(req.Product) {
				continue
			}
			v := jsonRound(req.Values[f.Key])
			if f.Kind == kindVItemList {
				l, ok := v.([]any)
				empty = empty || ok && len(l) == 0
			} else if rules := blankRules(map[string]any{f.Key: v}); v != nil && (atDefault(f, v) || len(rules) == 1 && rules[0].of == 1) {
				rest = append(rest, f.Key)
			}
		}
		if empty {
			gone = append(gone, rest...)
		}
	}
	if len(gone) == 0 {
		return req
	}
	req.Values = maps.Clone(req.Values)
	for _, k := range gone {
		req.Values[k] = nil
	}
	req.Overrides = slices.DeleteFunc(slices.Clone(req.Overrides), func(k string) bool { return slices.Contains(gone, k) })
	return req
}
