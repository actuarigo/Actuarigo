package gui

// The SBA asset rules' blocks on a valuation's Assets and Reinvestment
// pages (VP2c): the rows of a block the engine replaces whole (the default
// and downgrade costs, the reinvestment spreads, the strategy) are saved
// together, the block written whole, so that every row still means what it
// says after any save: a blank cost table is the shipped one, a blank
// current spread table each portfolio's own. The shipped cost tables are
// never named by the program's own folder in the valuation's files: with
// both tables Default the rules give no default costs and the basis's own
// apply; with a table of the user's beside a Default one, the shipped one
// is copied beside the rules file (the engine reads one block whole, so
// the rules must name both), and a file whose bytes are the shipped
// table's still reads as Default.

import (
	"bytes"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// costTableKeys are the rules keys of the shipped cost tables a block of
// default costs names (the two tables the page shows and the rating map
// carried with them).
var costTableKeys = []string{"expected_loss_table", "downgrade_table", "rating_columns"}

// shippedTable is the base's (the basis's own rules') file for a
// replace.defaults key, whole; "" for none.
func shippedTable(base map[string]any, key string) string {
	d, _ := base[ruleDefaults].(map[string]any)
	p, _ := d[key].(string)
	return p
}

// sameFile reports whether two files hold the same bytes.
func (s *Server) sameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ra, err1 := s.files().Read(a)
	rb, err2 := s.files().Read(b)
	return err1 == nil && err2 == nil && bytes.Equal(ra, rb)
}

// rulesPath is a value of the rules file made whole against its folder
// ("" for none).
func rulesPathOf(dir string, v any) string {
	p, _ := v.(string)
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = yamlx.Resolve(dir, p)
	}
	return p
}

// isShippedCopy reports whether a cost table the rules name (relative to
// dir) holds the shipped table's bytes: shown as Default.
func (s *Server) isShippedCopy(dir string, v any, base map[string]any, key string) bool {
	return s.sameFile(rulesPathOf(dir, v), shippedTable(base, key))
}

// copyShipped is the shipped table for key copied beside the rules file
// (copyTable), relative to the rules file; the file written is added to
// *made.
func (s *Server) copyShipped(rulesPath string, base map[string]any, key string, made *[]string) (string, error) {
	src := shippedTable(base, key)
	if src == "" {
		return "", fmt.Errorf("the shipped %s cannot be found", costTableWords(key))
	}
	return s.copyTable(rulesPath, src, made)
}

// rulesRel is p relative to the rules file's folder, with forward slashes.
func rulesRel(rulesPath, p string) string {
	if rel, err := filepath.Rel(filepath.Dir(rulesPath), p); err == nil {
		return filepath.ToSlash(rel)
	}
	return p
}

// costTableWords names a cost table key in words.
func costTableWords(key string) string {
	switch key {
	case "expected_loss_table":
		return "expected loss table"
	case "downgrade_table":
		return "cost of downgrade table"
	}
	return "ratings the cost tables read"
}

// ruleBlank: a rules value the engine reads as not given (nil, "", an
// empty map or a map of blanks).
func ruleBlank(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case map[string]any:
		for _, y := range x {
			if !ruleBlank(y) {
				return false
			}
		}
		return true
	}
	return false
}

// normal is a decoded value with every number a float64, for comparing a
// value sent with one read from a file.
func normal(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, y := range x {
			out[k] = normal(y)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = normal(y)
		}
		return out
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case uint64:
		return float64(x)
	case float32:
		return float64(x)
	}
	return v
}

// sameRule reports whether two values are the same once numbers are
// compared as numbers.
func sameRule(a, b any) bool { return reflect.DeepEqual(normal(a), normal(b)) }

// blockOf is a whole-replaced block of the rules file as a map (nil when
// blank or absent).
func blockOf(rules map[string]any, block string) map[string]any {
	m, _ := lookupPath(rules, block).(map[string]any)
	if ruleBlank(m) {
		return nil
	}
	return maps.Clone(m)
}

// ruleEdit is one row's value as sent, with whether it was sent.
type ruleEdits map[string]any

func (e ruleEdits) get(key string, cur any) any {
	if v, ok := e[key]; ok {
		return v
	}
	return cur
}

func (e ruleEdits) has(prefix string) bool {
	for k := range e {
		if k == prefix || strings.HasPrefix(k, prefix+".") {
			return true
		}
	}
	return false
}

// rulesBlocks turns the rows' values sent for the whole-replaced blocks
// (edits, by rules key, each already in the file's type) into the rules
// file's changes: each block touched written whole (wholeValue), or blank
// (wholeValue of nil: "not given", kept a blank key so the file still
// says it leaves the rule to each portfolio); default costs put back to
// Default leave the file (nil), so a close does not say the file leaves
// them blank (ACT-181). A block whose rows are sent unchanged is not
// written. Cost tables copied beside the rules file are
// added to *made.
func (s *Server) rulesBlocks(vc *valuationCtx, rules, base map[string]any, rulesPath string, edits ruleEdits, made *[]string) (map[string]any, error) {
	out := map[string]any{}
	dir := filepath.Dir(rulesPath)
	// Drop the edits equal to what the file gives (a row sent unchanged).
	for k, v := range edits {
		cur := lookupPath(rules, k)
		if k == ruleStrategy {
			cur = s.strategyChoice(vc, rules)
		}
		if strings.HasSuffix(k, "_table") && ruleBlockOf(k) == ruleDefaults && s.isShippedCopy(dir, cur, base, strings.TrimPrefix(k, ruleDefaults+".")) {
			cur = nil
		}
		if sameRule(cur, v) || ruleBlank(cur) && ruleBlank(v) {
			delete(edits, k)
		}
	}
	if edits.has(ruleDefaults) {
		next, err := s.nextDefaults(rules, base, rulesPath, edits, made)
		if err != nil {
			return nil, err
		}
		cur := blockOf(rules, ruleDefaults)
		if !sameRule(cur, next) {
			out[ruleDefaults] = nil
			if !ruleBlank(next) {
				out[ruleDefaults] = wholeOf(next)
			}
		}
	}
	if edits.has(ruleSpreads) {
		next := nextSpreads(rules, edits)
		if !sameRule(blockOf(rules, ruleSpreads), next) {
			out[ruleSpreads] = wholeOf(next)
		}
	}
	if v, ok := edits[ruleStrategy]; ok {
		strategy, templates, err := s.strategyRules(vc, strings.TrimSpace(fmt.Sprint(coalesce(v, ""))))
		if err != nil {
			return nil, err
		}
		out[ruleStrategy], out[ruleTemplates] = wholeOf(strategy), wholeOf(templates)
	}
	for k, v := range out {
		if w, ok := v.(wholeValue); ok && ruleBlank(w.v) && lookupPath(rules, k) == nil {
			if _, _, found := strings.Cut(k, "."); found && !hasKey(rules, k) {
				delete(out, k) // blank and absent: nothing to write
			}
		}
	}
	return out, nil
}

// hasKey reports whether the rules file writes key at all (blank or not).
func hasKey(rules map[string]any, key string) bool {
	parent, last := "", key
	if i := strings.LastIndex(key, "."); i >= 0 {
		parent, last = key[:i], key[i+1:]
	}
	m := rules
	if parent != "" {
		m, _ = lookupPath(rules, parent).(map[string]any)
	}
	_, ok := m[last]
	return ok
}

// nextDefaults is the default costs block after a save: blank with the
// tables method and both tables Default (the basis's own apply); the
// tables method with a table of the user's naming the other table's
// shipped copy; one rate for each rating with the rating map and the rate
// for any other rating (0 when blank: the engine reads a rate with the
// method, and a blank is 0). A method the page does not offer, kept with
// the rows sent laid over it.
func (s *Server) nextDefaults(rules, base map[string]any, rulesPath string, edits ruleEdits, made *[]string) (map[string]any, error) {
	cur := blockOf(rules, ruleDefaults)
	dir := filepath.Dir(rulesPath)
	key := func(k string) string { return ruleDefaults + "." + k }
	method, _ := edits.get(key("method"), cur["method"]).(string)
	method = strings.TrimSpace(method)
	if method != "" && method != methodTables && method != methodRatings {
		next := maps.Clone(cur)
		for k, v := range edits {
			if strings.HasPrefix(k, ruleDefaults+".") {
				setOrDelete(next, strings.TrimPrefix(k, ruleDefaults+"."), v)
			}
		}
		return next, nil
	}
	next := maps.Clone(cur)
	if next == nil {
		next = map[string]any{}
	}
	if method == methodRatings {
		next["method"] = methodRatings
		setOrDelete(next, "by_rating", edits.get(key("by_rating"), cur["by_rating"]))
		rate := edits.get(key("rate"), cur["rate"])
		if ruleBlank(rate) {
			rate = 0.0
		}
		next["rate"] = rate
		return next, nil
	}
	// The tables: each table the user's own, or Default (blank, or a copy
	// of the shipped one).
	own := map[string]any{}
	for _, k := range []string{"expected_loss_table", "downgrade_table"} {
		v := edits.get(key(k), cur[k])
		if cur != nil && cur["method"] == methodTables && !ruleBlank(v) && !s.isShippedCopy(dir, v, base, k) {
			own[k] = v
		} else if _, sent := edits[key(k)]; sent && !ruleBlank(v) {
			own[k] = v
		}
	}
	if len(own) == 0 {
		return nil, nil
	}
	next["method"] = methodTables
	for _, k := range costTableKeys {
		if v, ok := own[k]; ok {
			next[k] = v
			continue
		}
		if k == "rating_columns" && cur != nil && !ruleBlank(cur[k]) {
			continue // the file's own rating map, kept
		}
		p, err := s.copyShipped(rulesPath, base, k, made)
		if err != nil {
			return nil, err
		}
		next[k] = p
	}
	if _, ok := next["replaces_holding_rates"]; !ok {
		d, _ := base[ruleDefaults].(map[string]any)
		if b, ok := d["replaces_holding_rates"]; ok {
			next["replaces_holding_rates"] = b
		}
	}
	return next, nil
}

// sbaBlocks are the valuation's scenario-based blocks (their method sba):
// the blocks whose starting assets a close solves.
func sbaBlocks(vc *valuationCtx) []string {
	var blocks []string
	for _, b := range vc.members.Blocks {
		if blockMethod(vc, b) == "sba" {
			blocks = append(blocks, b)
		}
	}
	return blocks
}

// rulesOverBlocks checks the SBA asset rules at rulesFile as a close will
// apply them (VP2c QA): the basis's own rules and these merged
// (assets.MergeOverlays), applied to each scenario-based block's starting
// segment through the runner's loader and Overlay.Apply
// (runner.Model.OverlayRefusal), the model loaded as the current close
// reads it (compile.PreviewModel). The refusal a block's solve would meet;
// nil when none would, when the valuation has no scenario-based block (no
// solve reads the rules), or when the model or the basis's own rules do
// not load (the close says why: not this page's to refuse).
//
// shares are the scenario-based blocks' downgrade cost phase-in as the
// save leaves them (a block left out, or nil, takes none): a block's share
// is put on the merged rules as a close puts it (compile's downgradeShare:
// Overlay.WithDowngradeShare, when the rules read cost tables), so a share
// the engine refuses is a shareRefused.
func (s *Server) rulesOverBlocks(vc *valuationCtx, rulesFile string, shares map[string]any) error {
	blocks := sbaBlocks(vc)
	if len(blocks) == 0 {
		return nil
	}
	var list []*assets.Overlay
	for _, f := range s.baseRulesFiles(vc) {
		o, err := assets.LoadOverlay(f)
		if err != nil {
			return nil
		}
		list = append(list, o)
	}
	own, err := assets.LoadOverlay(rulesFile)
	if err != nil {
		return err
	}
	ov := assets.MergeOverlays(append(list, own)...)
	model, err := s.valuationPreview(vc, runner.Options{Nonforfeiture: "none", Financials: "none"})
	if err != nil {
		return nil
	}
	for _, b := range blocks {
		bov, share := ov, ""
		if v := shares[b]; v != nil && ov.DefaultCostTables() {
			x, err := yamlx.ParseFinite(strings.TrimSpace(fmt.Sprint(v)))
			if err != nil {
				return shareRefused{b, fmt.Sprint(v)}
			}
			bov, share = ov.WithDowngradeShare(x), fmt.Sprint(v)
		}
		if err := model.OverlayRefusal(b, bov); err != nil {
			if share != "" && strings.Contains(err.Error(), "downgrade_share") {
				return shareRefused{b, share}
			}
			return err
		}
	}
	return nil
}

// shareRefused is a block's downgrade cost phase-in the engine refuses, in
// the row's words.
type shareRefused struct{ block, value string }

func (e shareRefused) Error() string {
	return fmt.Sprintf(textShareRange, textPhaseInLabel, e.block, e.value)
}

// sharesAfter are the valuation's blocks' downgrade cost phase-in as a save
// leaves them (each block's own, else the setting's default; nil for
// none), and whether the save changes one. A phase-in sent for a block not
// on the scenario-based approach is refused: no solve reads it.
func (s *Server) sharesAfter(vc *valuationCtx, h valuationHome, sent map[string]any) (map[string]any, bool, error) {
	def, own := memberValues(vc.setup.Settings[vc.regime][settingShare], "block")
	changed := false
	for m, v := range sent {
		v, err := valuationValue(h, v)
		if err != nil {
			return nil, false, err
		}
		if v != nil && blockMethod(vc, m) != "sba" {
			return nil, false, fmt.Errorf(textShareNotSBA, textPhaseInLabel, m)
		}
		if !sameRule(own[m], v) && !(own[m] == nil && v == nil) {
			changed = true
		}
		if v == nil {
			delete(own, m)
		} else {
			own[m] = v
		}
	}
	out := map[string]any{}
	for _, b := range vc.members.Blocks {
		v, ok := own[b]
		if !ok || v == nil {
			v = def
		}
		out[b] = v
	}
	return out, changed, nil
}

// rulesFileRead is the rules file a close reads for the valuation: its own
// (when written), else the basis's blank rules (its plan's default).
func (s *Server) rulesFileRead(vc *valuationCtx) string {
	if f := valuationRulesFile(vc); f != "" && s.files().Exists(f) {
		return f
	}
	if def, _ := settingDefault(vc.plan, sbaAssetRulesSetting).(string); def != "" && vc.plan != nil {
		if !filepath.IsAbs(def) {
			def = yamlx.Resolve(vc.plan.Dir, def)
		}
		return def
	}
	return ""
}

// wholeOf is a block written whole: a blank (nil map or list) as null, the
// engine's "not given", never an empty map or list (a value: none).
func wholeOf(v any) wholeValue {
	switch x := v.(type) {
	case map[string]any:
		if x == nil {
			return wholeValue{nil}
		}
	case []any:
		if x == nil {
			return wholeValue{nil}
		}
	}
	return wholeValue{plainNumbers(v)}
}

// plainFloat is a number written as a plain decimal (0.000001, never
// 1e-06, which the strict loader reads as text).
type plainFloat float64

func (f plainFloat) MarshalYAML() ([]byte, error) {
	return []byte(strconv.FormatFloat(float64(f), 'f', -1, 64)), nil
}

// plainFloats writes every float a value holds as a plain decimal, in a
// map, a list, a struct or behind a pointer alike: 30000000, never 3e+07,
// and 0.0000001, never 1e-07 (the YAML reader takes a mantissa with no
// decimal point as text). Every value a valuation's save writes into a
// file's text is marshaled with it (patchLeaves, patchCurveItem).
var plainFloats = yaml.CustomMarshaler[float64](func(f float64) ([]byte, error) {
	return plainFloat(f).MarshalYAML()
})

// plainNumbers is v with every float written as a plain decimal.
func plainNumbers(v any) any {
	switch x := v.(type) {
	case float64:
		return plainFloat(x)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, y := range x {
			out[k] = plainNumbers(y)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = plainNumbers(y)
		}
		return out
	}
	return v
}

// coalesce is v, or or for nil.
func coalesce(v, or any) any {
	if v == nil {
		return or
	}
	return v
}

// setOrDelete sets m[k] to v, or deletes it when v is blank.
func setOrDelete(m map[string]any, k string, v any) {
	if ruleBlank(v) {
		delete(m, k)
		return
	}
	m[k] = v
}

// nextSpreads is the spreads block after a save: blank without a current
// spread table (each portfolio's own spreads, long-term table and grade-in
// period with them); else the current table, and the long-term table with
// its grade-in period (a blank one 1 month, the least the engine reads: the
// long-term spreads from the first month) or neither.
func nextSpreads(rules map[string]any, edits ruleEdits) map[string]any {
	cur := blockOf(rules, ruleSpreads)
	key := func(k string) string { return ruleSpreads + "." + k }
	table := edits.get(key("table"), cur["table"])
	if ruleBlank(table) {
		return nil
	}
	next := maps.Clone(cur)
	if next == nil {
		next = map[string]any{}
	}
	next["table"] = table
	long := edits.get(key("long_term_table"), cur["long_term_table"])
	if ruleBlank(long) {
		delete(next, "long_term_table")
		delete(next, "grade_months")
		return next
	}
	next["long_term_table"] = long
	grade := edits.get(key("grade_months"), cur["grade_months"])
	if ruleBlank(grade) {
		grade = 1
	}
	next["grade_months"] = grade
	return next
}

// The strategy choice's values: each block's own (""), a model strategy's
// name, or the rules' own strategy matching none (strategyKept, kept as
// written).
const strategyKept = "~kept"

// strategyMappingKeys are a strategy file's keys the asset rules'
// replace.strategy takes (assets.strategyMapping).
var strategyMappingKeys = []string{"kind", "weights", "shortfall", "min_trade", "targets", "buckets", "tolerance", "rebalance_months", "measure",
	"target", "tolerance_years", "tenors", "first_trade", "weights_by_projection_year", "targets_by_projection_year", "beyond_limit"}

// modelStrategy is one of the model's reinvestment strategies, read: its
// name, file, and the strategy and templates the rules would take; why it
// cannot be chosen ("" for none).
type modelStrategy struct {
	Name, File string
	Strategy   map[string]any
	Templates  []any
	Why        string
}

// modelStrategies are the model's reinvestment strategies (Assets ›
// Strategies), read.
func (s *Server) modelStrategies() []modelStrategy {
	_, list, err := modelAssets(s.files(), s.modelPath())
	if err != nil {
		return nil
	}
	var out []modelStrategy
	for _, st := range list {
		ms := modelStrategy{Name: st.Name, File: st.File}
		path := st.File
		if !filepath.IsAbs(path) {
			path = yamlx.Rel(s.modelPath(), path)
		}
		raw, err := s.files().Read(path)
		var doc map[string]any
		if err == nil {
			err = yamlx.Decode(raw, &doc)
		}
		switch {
		case err != nil:
			ms.Why = textCantRead
		case doc["universe"] != nil:
			ms.Why = textUniverse
		default:
			ms.Strategy = map[string]any{}
			for _, k := range strategyMappingKeys {
				if v, ok := doc[k]; ok && v != nil {
					ms.Strategy[k] = v
				}
			}
			ms.Templates, _ = doc["templates"].([]any)
		}
		out = append(out, ms)
	}
	return out
}

// strategyChoice is the rules' strategy as the choice reads it.
func (s *Server) strategyChoice(_ *valuationCtx, rules map[string]any) string {
	strategy, _ := lookupPath(rules, ruleStrategy).(map[string]any)
	templates := lookupPath(rules, ruleTemplates)
	if ruleBlank(strategy) && lookupPath(rules, ruleStrategy) == nil && (templates == nil || ruleBlank(templates)) {
		return ""
	}
	for _, ms := range s.modelStrategies() {
		if ms.Why == "" && sameRule(ms.Strategy, strategy) && sameRule(any(ms.Templates), templates) {
			return ms.Name
		}
	}
	return strategyKept
}

// strategyRules are the rules' strategy and templates for a choice: none
// for each block's own; a model strategy's, copied (the rules cannot name
// a strategy file).
func (s *Server) strategyRules(vc *valuationCtx, choice string) (map[string]any, []any, error) {
	if choice == "" {
		return nil, nil, nil
	}
	for _, ms := range s.modelStrategies() {
		if ms.Name != choice {
			continue
		}
		if ms.Why != "" {
			return nil, nil, fmt.Errorf("Reinvestment strategy: %s cannot be used for every block: %s", choice, ms.Why)
		}
		return ms.Strategy, ms.Templates, nil
	}
	return nil, nil, fmt.Errorf("Reinvestment strategy: the model has no strategy %s", choice)
}

// strategyOptions are the choice's options: each block's own, the model's
// strategies (one that cannot be chosen left out), and the rules' own
// strategy while it matches none.
func (s *Server) strategyOptions(current string) ([]choiceItem, string) {
	out := []choiceItem{{Value: "", Label: textBlockOwn}}
	var left []string
	for _, ms := range s.modelStrategies() {
		if ms.Why != "" {
			left = append(left, ms.Name+": "+ms.Why)
			continue
		}
		out = append(out, choiceItem{Value: ms.Name, Label: ms.Name})
	}
	if current == strategyKept {
		out = append(out, choiceItem{Value: strategyKept, Label: textKept})
	}
	small := ""
	if len(left) > 0 {
		small = fmt.Sprintf(textNotOffered, strings.Join(left, "; "))
	}
	return out, small
}

// subWords is what a subpage holds, in words, for its row on the section's
// page.
func (s *Server) subWords(vc *valuationCtx, sub string, rules, base map[string]any, dir string) string {
	switch sub {
	case subCosts:
		d := blockOf(rules, ruleDefaults)
		method, _ := d["method"].(string)
		switch {
		case d == nil:
			return "BMA Sr. Unsecured Bonds, method 1.B"
		case method == methodRatings:
			n := 0
			if m, ok := d["by_rating"].(map[string]any); ok {
				n = len(m)
			}
			return fmt.Sprintf("One rate for each rating · %d %s", n, plural(n, "rating", "ratings"))
		case method == methodTables:
			var own []string
			for _, k := range []string{"expected_loss_table", "downgrade_table"} {
				if !ruleBlank(d[k]) && !s.isShippedCopy(dir, d[k], base, k) {
					own = append(own, k)
				}
			}
			switch len(own) {
			case 0:
				return "BMA Sr. Unsecured Bonds, method 1.B"
			case 2:
				return "Your own tables, method 1.B"
			}
			return "Your own " + costTableWords(own[0]) + ", method 1.B"
		}
		return "Another method, kept as it is"
	case subStrategy:
		switch c := s.strategyChoice(vc, rules); c {
		case "":
			return textBlockOwn
		case strategyKept:
			return textKeptShort
		default:
			return c
		}
	}
	// A subpage a page spec summarizes in a file of its own (UP2b).
	if f, ok := valuationSubSummaries[sub]; ok {
		return f(s, vc)
	}
	return ""
}

// valuationsOnBasis are the model's other valuations on the same basis
// (D23: Copy from another valuation…), by name and label.
func (s *Server) valuationsOnBasis(vc *valuationCtx) []choiceItem {
	out := []choiceItem{}
	for _, v := range vc.set.Reporting {
		if v.Name == vc.name {
			continue
		}
		other, err := s.valuationContext(v.Name)
		if err != nil || other.regime != vc.regime || vc.regime == "" {
			continue
		}
		out = append(out, choiceItem{Value: v.Name, Label: valuationLabel(v.Name, other.regime)})
	}
	slices.SortFunc(out, func(a, b choiceItem) int { return strings.Compare(a.Label, b.Label) })
	return out
}
