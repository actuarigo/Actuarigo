package gui

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/goccy/go-yaml"
)

// The GUI's copies of the loader's vector kinds, options and defaults are
// tested against the loader by loading minimal files (minimal_test.go).

// fieldProduct is the product a field's checks load it under: the first
// that takes it.
func fieldProduct(f assumptionField) string {
	if len(f.Products) > 0 {
		return f.Products[0]
	}
	return projection.ProductWholeLife
}

// yamlScalar is a GUI value as the file holds it: "true" in a choice of
// "false" and "true" is the boolean, "12" the number.
func yamlScalar(v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	var out any
	if err := yaml.Unmarshal([]byte(s), &out); err != nil || out == nil {
		return s
	}
	switch out.(type) {
	case bool, uint64, int64, float64:
		return out
	}
	return s
}

// contexts are what a block needs before its key loads that its GUI
// defaults leave for the user to fill (an ART rate, a dividend scale), by
// the key or block they apply to; nil removes a key that excludes the one
// under test (the single premium load against the load split).
var contexts = map[string]map[string]any{
	"post_level_term": {"post_level_term.art_premium_per_1000": map[string]any{"start_age": 18, "rates": []any{1.0}},
		"mortality.table": "plt_tables/made_up_uw_male_nonsmoker_anb.csv"}, // deterioration reads select rates
	"dividends.scale": {"dividends.scale.table": "par/div_scale_wl.csv", "dividends.pua_purchase_rate.table": "par/pua_purchase_rate.csv"},
	"dividends.bonus": {"dividends.bonus.cash_value_rate.table": "par/bonus_cv_attained.csv"},
	"lapse.when_guaranteed_zero_av_by_policy_year": {"universal_life.secondary_guarantees": []any{map[string]any{
		"name": "spec", "kind": "specified_premium", "to_age": 121, "specified_premium_annual": 2400, "catch_up": "not_allowed"}}},
	"lapse.scalar_while_guaranteed": {"universal_life.secondary_guarantees": []any{map[string]any{
		"name": "spec", "kind": "specified_premium", "to_age": 121, "specified_premium_annual": 2400, "catch_up": "not_allowed"}}},
	"dividends.terminal_bonus.base":      {"dividends.terminal_bonus.pct_of_total_by_policy_year": []any{0.1}},
	"dividends.terminal_bonus.on":        {"dividends.terminal_bonus.pct_of_total_by_policy_year": []any{0.1}},
	"dividends.terminal_bonus.from_year": {"dividends.terminal_bonus.pct_of_total_by_policy_year": []any{0.1}},
	"universal_life.charges.premium_load_by_policy_year": {"universal_life.charges.premium_load_up_to_target_by_policy_year": nil,
		"universal_life.charges.premium_load_excess_by_policy_year": nil},
	"indexed_universal_life.charges.premium_load_by_policy_year": {"indexed_universal_life.charges.premium_load_up_to_target_by_policy_year": nil,
		"indexed_universal_life.charges.premium_load_excess_by_policy_year": nil},
	"universal_life.charges.guaranteed.premium_load_up_to_target_by_policy_year": {"universal_life.charges.guaranteed.premium_load_excess_by_policy_year": []any{0.05},
		"universal_life.charges.premium_load_up_to_target_by_policy_year": []any{0.1}, "universal_life.charges.premium_load_excess_by_policy_year": []any{0.05}},
	"universal_life.charges.guaranteed.premium_load_excess_by_policy_year": {"universal_life.charges.guaranteed.premium_load_up_to_target_by_policy_year": []any{0.05},
		"universal_life.charges.premium_load_up_to_target_by_policy_year": []any{0.1}, "universal_life.charges.premium_load_excess_by_policy_year": []any{0.05}},
	"indexed_universal_life.charges.guaranteed.premium_load_up_to_target_by_policy_year": {"indexed_universal_life.charges.guaranteed.premium_load_excess_by_policy_year": []any{0.05},
		"indexed_universal_life.charges.premium_load_up_to_target_by_policy_year": []any{0.1}, "indexed_universal_life.charges.premium_load_excess_by_policy_year": []any{0.05}},
	"indexed_universal_life.charges.guaranteed.premium_load_excess_by_policy_year": {"indexed_universal_life.charges.guaranteed.premium_load_up_to_target_by_policy_year": []any{0.05},
		"indexed_universal_life.charges.premium_load_up_to_target_by_policy_year": []any{0.1}, "indexed_universal_life.charges.premium_load_excess_by_policy_year": []any{0.05}},
	"universal_life.coi.guaranteed_rate_basis":         {"universal_life.coi.guaranteed_table": "ul_coi_select_ultimate.csv"},
	"indexed_universal_life.coi.guaranteed_rate_basis": {"indexed_universal_life.coi.guaranteed_table": "ul_coi_select_ultimate.csv"},
	"dividends.bonus.rate_on_bonuses_by_policy_year":   {"dividends.bonus.kind": "super_compound"},
	"premium.pct_by_policy_year":                       {"premium.type": "fixed_pct", "premium.pct_of": "face"},
	"premium.front_end_load_by_policy_year":            {"account_value.premium_type": "flexible"},
	"premium.bonus_by_policy_year":                     {"account_value.premium_type": "flexible"},
}

// contextsFor are the contexts that apply to f: its key's, its block's and
// the blocks' above it, and the dividend scale's or bonus' for a key of
// that method.
func contextsFor(f assumptionField) []map[string]any {
	var out []map[string]any
	for k, ctx := range contexts {
		scale := k == "dividends.scale" && strings.HasPrefix(f.Group, optionalDivKeys) && (f.Method == "" || f.Method == assumptions.DividendMethodScale)
		bonus := k == "dividends.bonus" && f.Method == assumptions.DividendMethodBonus
		if k == f.Key || k == f.Group || strings.HasPrefix(f.Group, k+".") || scale || bonus {
			out = append(out, ctx)
		}
	}
	return out
}

// liabilityWith is product's minimal file with f's optional block (and the
// blocks above it) switched on the way the page writes it: every key of the
// block that the file may not leave out at its GUI default, but for a key
// of the other dividend method or one shown only while another has a value
// (forMethod). f's own DependsOn is met, and f's contexts are applied.
func liabilityWith(t *testing.T, f assumptionField, product string) map[string]any {
	t.Helper()
	doc := minimalLiability(t, product)
	if f.Method != "" {
		setKey(doc, "dividends.method", f.Method)
	}
	if d := f.DependsOn; d != nil && d.Values[0] != "" {
		setKey(doc, d.Key, d.Values[0])
	}
	ctxs := contextsFor(f)
	for _, ctx := range ctxs {
		for k, v := range ctx {
			if s, ok := v.(string); ok && strings.HasSuffix(s, ".csv") {
				v = testdataFile(t, s)
			}
			if v != nil {
				setKey(doc, k, v)
			}
		}
	}
	for _, g := range assumptionFields {
		on := g.Group != "" && f.Group != "" && (g.Group == f.Group || strings.HasPrefix(f.Group, g.Group+"."))
		if !on || g.Default == nil || g.Defaulted || g.Key == f.Key || (len(g.Products) > 0 && !slices.Contains(g.Products, product)) {
			continue
		}
		if _, set := lookupRaw(doc, g.Key); set {
			continue
		}
		values := map[string]any{}
		for _, k := range []string{"dividends.method", depKey(g)} {
			if v, ok := lookupRaw(doc, k); ok {
				values[k] = v
			}
		}
		if !forMethod(g, values) {
			continue
		}
		setKey(doc, g.Key, yamlScalar(g.Default))
	}
	for _, ctx := range ctxs {
		for k, v := range ctx {
			if v == nil {
				deleteKey(doc, k)
			}
		}
	}
	return doc
}

// depKey is the key a field depends on, "" for none.
func depKey(f assumptionField) string {
	if f.DependsOn == nil {
		return ""
	}
	return f.DependsOn.Key
}

// findVectors lists the types of the exported []float64-kind values in v
// equal to want, by path.
func findVectors(v reflect.Value, want []float64, path string, seen map[uintptr]bool, out map[string]reflect.Type) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return
		}
		if v.Kind() == reflect.Pointer {
			if seen[v.Pointer()] {
				return
			}
			seen[v.Pointer()] = true
		}
		findVectors(v.Elem(), want, path, seen, out)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if f := v.Type().Field(i); f.IsExported() {
				findVectors(v.Field(i), want, path+"."+f.Name, seen, out)
			}
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Float64 {
			if v.Len() == len(want) {
				same := true
				for i := range want {
					same = same && v.Index(i).Float() == want[i]
				}
				if same {
					out[path] = v.Type()
				}
			}
			return
		}
		for i := 0; i < v.Len(); i++ {
			findVectors(v.Index(i), want, fmt.Sprintf("%s[%d]", path, i), seen, out)
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			findVectors(v.MapIndex(k), want, fmt.Sprintf("%s[%v]", path, k), seen, out)
		}
	}
}

// The policy-year vector fields: a key the loader tags tail:"zero" (0 after
// its last value) is a kindVVectorEnding field and resolves into an
// assumptions.EndingVector; every other vector key is a kindVVector field
// (the last repeats) and resolves into an assumptions.RepeatingVector. Each
// key is traced to its resolved field by value: the file gives it a
// distinctive vector, and the policy's basis is searched for it.
func TestVectorKindsMatchLoader(t *testing.T) {
	ending := loaderTags(t)["tail"]
	dir := t.TempDir()
	repeating := reflect.TypeOf(assumptions.RepeatingVector(nil))
	end := reflect.TypeOf(assumptions.EndingVector(nil))
	n := 0
	for _, f := range assumptionFields {
		if f.Kind != kindVVector && f.Kind != kindVVectorEnding || f.OmitDefault { // reduced paid-up's keys load at none only
			continue
		}
		n++
		zero := ending[f.Key] == "zero"
		if zero != (f.Kind == kindVVectorEnding) {
			t.Errorf("%s: the loader's tail tag is %q but the GUI kind is %s", f.Key, ending[f.Key], f.Kind)
		}
		want, wantName := repeating, "RepeatingVector"
		if zero {
			want, wantName = end, "EndingVector"
		}
		product := fieldProduct(f)
		var found map[string]reflect.Type
		var lastErr error
		var errs []string
		for _, sentinel := range [][]float64{{0.0123, 0.0234, 0.0345}, {1.0123, 1.0234, 1.0345}} {
			doc := liabilityWith(t, f, product)
			setKey(doc, f.Key, []any{sentinel[0], sentinel[1], sentinel[2]})
			pb, err := loadLiability(product, writeDoc(t, dir, "vector.yaml", doc))
			if lastErr = err; err != nil {
				errs = append(errs, err.Error())
				continue
			}
			found = map[string]reflect.Type{}
			findVectors(reflect.ValueOf(pb), sentinel, "PolicyBasis", map[uintptr]bool{}, found)
			break
		}
		if lastErr != nil {
			t.Errorf("%s (%s): no vector loads:\n%s", f.Key, product, strings.Join(errs, "\n"))
			continue
		}
		if len(found) == 0 {
			t.Errorf("%s (%s): the vector is not in the policy's basis", f.Key, product)
			continue
		}
		for path, typ := range found {
			if typ != want {
				t.Errorf("%s resolves into %s, a %v: want an assumptions.%s", f.Key, path, typ, wantName)
			}
		}
	}
	if n == 0 {
		t.Fatal("no vector fields")
	}
}

// badOption is a value no choice offers.
const badOption = "not_an_option"

// isBoolOptions reports whether a choice's options are booleans: a value
// that isn't one fails in the YAML decoder, not the enum check, so the
// option tests skip them.
func isBoolOptions(opts []string) bool {
	for _, o := range opts {
		if o != "true" && o != "false" {
			return false
		}
	}
	return len(opts) > 0
}

// isNumberOptions reports whether a choice's options are numbers
// (templates[].frequency).
func isNumberOptions(opts []string) bool {
	for _, o := range opts {
		if _, ok := yamlScalar(o).(string); ok {
			return false
		}
	}
	return len(opts) > 0
}

// enumRejected reports whether err is the shared enum check's error for
// value (yamlx.Choice: `<key> "<value>" must be a, b or c`).
func enumRejected(err error, value string) bool {
	return err != nil && strings.Contains(err.Error(), fmt.Sprintf("%q must be ", value))
}

// Every option of every liability choice field loads, in a minimal file of
// a product that takes the key (the first that loads it); a value that
// isn't an option fails with the enum check's error.
func TestAssumptionOptionsMatchLoader(t *testing.T) {
	dir := t.TempDir()
	n := 0
	for _, f := range assumptionFields {
		if f.Kind != kindChoice || isBoolOptions(f.Options) || f.OmitDefault { // reduced paid-up's keys: refused
			continue
		}
		n++
		products := f.Products
		if len(products) == 0 {
			products = []string{projection.ProductWholeLife}
		}
		load := func(product, option string, v any) error {
			g := f
			if f.Key == "dividends.method" { // the method's own keys, not the scale's
				g.Method = option
			}
			doc := liabilityWith(t, g, product)
			for k, cv := range optionContexts[f.Key+"="+option] {
				if s, ok := cv.(string); ok && strings.HasSuffix(s, ".csv") {
					cv = testdataFile(t, s)
				}
				setKey(doc, k, cv)
			}
			setKey(doc, f.Key, v)
			_, err := loadLiability(product, writeDoc(t, dir, "option.yaml", doc))
			return err
		}
		var good string
		for _, o := range f.Options {
			var first error
			for _, p := range products {
				err := load(p, o, yamlScalar(o))
				if err == nil {
					first, good = nil, p
					break
				}
				if first == nil {
					first = err
				}
			}
			if first != nil {
				t.Errorf("%s: the GUI offers %q, which no product that takes it loads: %v", f.Key, o, first)
			}
		}
		if good == "" {
			continue
		}
		if err := load(good, badOption, badOption); !enumRejected(err, badOption) {
			t.Errorf("%s: %q gives %v, want the enum check's error", f.Key, badOption, err)
		}
	}
	if n == 0 {
		t.Fatal("no choice fields")
	}
}

// optionContexts are what an option needs beside it to load (the keys a
// user fills once the option shows them), by key=option.
var optionContexts = map[string]map[string]any{
	"post_level_term.deterioration_method=flat_multiple": {"post_level_term.flat_multiple": []any{1.5}},
	"post_level_term.shock_lapse_basis=total_year": {"post_level_term.shock_lapse_by_jump_ratio": []any{[]any{1.5, 0.2}},
		"post_level_term.shock_lapse_per_jump_ratio": nil, "post_level_term.shock_lapse_max": nil}, // a total is a table's
	"premium.type=fixed_pct":                                {"premium.pct_of": "face", "premium.pct_by_policy_year": []any{0.01}},
	"premium.type=rate_per_1000":                            {"premium.rate_table": "premium_rates_level.csv"},
	"premium.pct_of=face":                                   {"premium.pct_by_policy_year": []any{0.01}},
	"premium.pct_of=account_value":                          {"premium.pct_by_policy_year": []any{0.01}},
	"dividends.pua_scale_by=attained_age":                   {"dividends.pua_scale.table": "par/div_scale_pua_attained.csv"},
	"dividends.interest_adjustment.base.kind=reserve_table": {"dividends.interest_adjustment.base.table": "par/div_reserve_wl.csv"},
	"policy_loans.loan_basis=account_value":                 {"policy_loans.credited_rate_on_collateral": 0.03},
	"policy_loans.type=participating":                       {"policy_loans.credited_rate_on_collateral": nil},
	"dividends.bonus.kind=super_compound":                   {"dividends.bonus.rate_on_bonuses_by_policy_year": []any{0.03}},
	"dividends.terminal_bonus.base=sa_plus_attached":        {"dividends.terminal_bonus.pct_of_total_by_policy_year": []any{0.1}},
	"dividends.terminal_bonus.base=sa":                      {"dividends.terminal_bonus.pct_of_total_by_policy_year": []any{0.1}},
	"dividends.terminal_bonus.base=attached":                {"dividends.terminal_bonus.pct_of_total_by_policy_year": []any{0.1}},
}

// The generic documents' choices (docmeta.go): each option, written into a
// fixture of the document it belongs to (into an item that holds the key,
// or meets the key's DependsOn, for a list's key), loads; a value that
// isn't an option fails with the enum check's error (a number not in a
// numeric list, an error).
func TestDocumentOptionsMatchLoaders(t *testing.T) {
	td := copyTree(t)
	fx := fixtures(t, td)
	byKind := map[docKind][]string{}
	for p, k := range fx {
		if !strings.Contains(p, "gui_emitted") && !strings.Contains(p, "legacy_scenarios") {
			byKind[k] = append(byKind[k], p)
		}
	}
	for _, ps := range byKind {
		slices.Sort(ps)
	}
	metas := []struct {
		kind docKind
		m    map[string]meta
	}{{docReinsurance, treatyMeta}, {docSensitivities, sensitivityMeta},
		{docFinancials, financialsMeta}, {docProjection, projectionMeta}, {docRun, runMeta}, {docLiability, liabilityItemMeta}}
	n := 0
	for _, mk := range metas {
		keys := slices.Sorted(maps.Keys(mk.m))
		for _, key := range keys {
			m := mk.m[key]
			if m.Kind != kindChoice || isBoolOptions(m.Options) {
				continue
			}
			n++
			var good *docSite
			for _, o := range m.Options {
				site, err := loadsWith(t, mk.kind, byKind[mk.kind], key, m, yamlScalar(o), o)
				if err != nil {
					t.Errorf("%s %s: the GUI offers %q, which does not load: %v", mk.kind, key, o, err)
				} else if good == nil {
					good = site
				}
			}
			if good == nil {
				continue
			}
			bad, badText := any(badOption), badOption
			if isNumberOptions(m.Options) {
				bad, badText = 3, "3"
			}
			err := good.load(t, mk.kind, key, bad)
			switch {
			case err == nil:
				t.Errorf("%s %s: %v loads, want an error", mk.kind, key, bad)
			case !isNumberOptions(m.Options) && !enumRejected(err, badText):
				t.Errorf("%s %s: %q gives %v, want the enum check's error", mk.kind, key, badText, err)
			}
		}
	}
	if n == 0 {
		t.Fatal("no choice fields")
	}
}

// docSite is a place in a fixture a document key is written at: the
// fixture, and for a list's key (LIST[].KEY) the item.
type docSite struct {
	path string
	doc  map[string]any
	item map[string]any // nil for a key outside a list
}

// load writes v at key in a copy of the site's fixture, next to it, and
// loads it.
func (s *docSite) load(t *testing.T, kind docKind, key string, v any) error {
	t.Helper()
	doc := deepCopy(s.doc).(map[string]any)
	if strings.HasPrefix(key, "assets.") && kind == docReinsurance {
		// A deal's assets need the deal key and both of their own keys.
		doc["deal"] = "Deal 7"
		doc["assets"] = map[string]any{"kind": "trust", "portfolio": "tr07"}
	}
	if s.item == nil {
		setKey(doc, key, v)
	} else {
		_, inner, _ := strings.Cut(key, "[].")
		item := findItem(doc, s.item)
		setKey(item, inner, v)
	}
	p := writeDoc(t, filepath.Dir(s.path), "zz_option_"+filepath.Base(s.path), doc)
	if kind == docLiability { // on the scenario files its projection names
		_, err := assumptions.LoadBasisWith(p, fixtureOptions(t, s.path))
		return err
	}
	return checkDoc(nil, kind, p)
}

// loadsWith writes v at key in each fixture of the kind (each item of the
// key's list, preferring one that already holds option) until one loads,
// and returns that site, or the first error.
func loadsWith(t *testing.T, kind docKind, paths []string, key string, m meta, v any, option string) (*docSite, error) {
	t.Helper()
	var first error
	var sites []*docSite
	list, _, inList := strings.Cut(key, "[].")
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := yaml.Unmarshal(raw, &doc); err != nil || doc == nil {
			continue
		}
		if !inList {
			sites = append(sites, &docSite{path: p, doc: doc})
			continue
		}
		_, inner, _ := strings.Cut(key, "[].")
		lists := findLists(doc, list)
		if strings.Contains(list, ".") { // a list at a dotted key (expenses.items)
			if l, ok := lookupRaw(doc, list); ok {
				if items, ok := l.([]any); ok {
					lists = [][]any{items}
				}
			}
		}
		for _, items := range lists {
			for _, it := range items {
				item, ok := it.(map[string]any)
				if !ok {
					continue
				}
				if d := m.DependsOn; d != nil && !slices.Contains(d.Values, fmt.Sprint(item[d.Key])) {
					continue
				}
				s := &docSite{path: p, doc: doc, item: item}
				if cur, ok := lookupRaw(item, inner); ok && strings.EqualFold(fmt.Sprint(cur), option) {
					sites = append([]*docSite{s}, sites...)
				} else {
					sites = append(sites, s)
				}
			}
		}
	}
	for _, s := range sites {
		err := s.load(t, kind, key, v)
		if err == nil {
			return s, nil
		}
		if first == nil {
			first = err
		}
	}
	if first == nil {
		first = fmt.Errorf("no fixture has a place for it")
	}
	return nil, first
}

// findLists lists the lists at a key named name anywhere in a YAML tree; a
// block the schema shows as a list's one item (glwb) is a list of itself.
func findLists(v any, name string) [][]any {
	var out [][]any
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if l, ok := e.([]any); ok && k == name {
				out = append(out, l)
			} else if m, ok := e.(map[string]any); ok && k == name {
				out = append(out, []any{m})
			}
			out = append(out, findLists(e, name)...)
		}
	case []any:
		for _, e := range x {
			out = append(out, findLists(e, name)...)
		}
	}
	return out
}

// findItem finds, in a copy of a tree, the item equal to want.
func findItem(v any, want map[string]any) map[string]any {
	switch x := v.(type) {
	case map[string]any:
		if reflect.DeepEqual(x, want) {
			return x
		}
		for _, e := range x {
			if m := findItem(e, want); m != nil {
				return m
			}
		}
	case []any:
		for _, e := range x {
			if m := findItem(e, want); m != nil {
				return m
			}
		}
	}
	return nil
}

// defaultContexts are contexts the default test needs and the vector test
// must not have: the per 1,000 terminal bonus's default ([]) is "none" only
// beside the percentage rates.
var defaultContexts = map[string]map[string]any{
	"dividends.terminal_bonus.per_1000_of_sa_by_policy_year": {"dividends.terminal_bonus.pct_of_total_by_policy_year": []any{0.1}},
}

// ignoredBasisFields are fields of the resolved basis a default test does
// not compare, with why: they say whether the file gave the key, which a
// key written at its default and the key left out differ in by
// construction.
var ignoredBasisFields = map[string]string{
	"HasZeroAVLapse": "whether lapse.when_guaranteed_zero_av_by_policy_year is in the file (even []); the engine reads the vector, empty and absent alike",
}

// ignoredDocFields are the generic documents' fields the default test does
// not compare, with why.
var ignoredDocFields = map[string]string{
	"SourceSHA256": "the SHA-256 of the file's text (provenance), which a key written out changes",
}

// clearIgnored zeroes the fields named in ignored, anywhere in v.
func clearIgnored(v reflect.Value, ignored map[string]string, seen map[uintptr]bool) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() || seen[v.Pointer()] {
			return
		}
		seen[v.Pointer()] = true
		clearIgnored(v.Elem(), ignored, seen)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			f := v.Type().Field(i)
			if !f.IsExported() {
				continue
			}
			if _, ok := ignored[f.Name]; ok && v.Field(i).CanSet() {
				v.Field(i).SetZero()
				continue
			}
			clearIgnored(v.Field(i), ignored, seen)
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			clearIgnored(v.Index(i), ignored, seen)
		}
	}
}

// Every GUI default is the loader's: for a key the file may leave out
// (Defaulted: leaving it out means the default), a minimal file with the
// key at its GUI default resolves, for a test policy, to the same basis as
// the file without it. A Default on a key that isn't Defaulted is the value
// the page starts a new or re-enabled block with (a GLWB, a rider), not a
// claim about the loader, so it is not compared. Both files are written at
// the same path, so the paths the basis records agree; the comparison is
// of exported fields, a nil slice equal to an empty one.
func TestAssumptionDefaultsMatchLoader(t *testing.T) {
	dir := t.TempDir()
	n := 0
	for _, f := range assumptionFields {
		if f.Default == nil || !f.Defaulted {
			continue
		}
		if omitted(f, defaultValue(f), dir) || f.OmitDefault {
			continue // the page writes nothing at the default: the key is left out
		}
		products := f.Products
		if len(products) == 0 {
			products = []string{projection.ProductWholeLife}
		}
		for _, product := range products {
			doc := liabilityWith(t, f, product)
			for k, v := range defaultContexts[f.Key] {
				setKey(doc, k, v)
			}
			deleteKey(doc, f.Key)
			path := writeDoc(t, dir, "default.yaml", doc)
			without, err := loadLiability(product, path)
			if err != nil {
				continue // the key is required here: no loader default
			}
			setKey(doc, f.Key, yamlScalar(f.Default))
			writeDoc(t, dir, "default.yaml", doc)
			with, err := loadLiability(product, path)
			n++
			if err != nil {
				t.Errorf("%s (%s): the GUI default %v does not load: %v", f.Key, product, f.Default, err)
				break
			}
			a, b := reflect.ValueOf(&with).Elem(), reflect.ValueOf(&without).Elem()
			clearIgnored(a, ignoredBasisFields, map[uintptr]bool{})
			clearIgnored(b, ignoredBasisFields, map[uintptr]bool{})
			if d := firstFieldDiff(a, b, "PolicyBasis"); d != "" {
				t.Errorf("%s (%s): the GUI default %v is not the loader's: %s", f.Key, product, f.Default, d)
			}
			break
		}
	}
	if n == 0 {
		t.Fatal("no defaults compared")
	}
	t.Logf("%d defaults compared", n)
}

// firstFieldDiff names the first exported field where two values differ
// ("" for none): a nil slice or map equals an empty one.
func firstFieldDiff(a, b reflect.Value, path string) string {
	if a.Kind() != b.Kind() {
		return path
	}
	switch a.Kind() {
	case reflect.Pointer, reflect.Interface:
		if a.IsNil() || b.IsNil() {
			if a.IsNil() != b.IsNil() {
				return fmt.Sprintf("%s: %v / %v", path, a, b)
			}
			return ""
		}
		return firstFieldDiff(a.Elem(), b.Elem(), path)
	case reflect.Struct:
		for i := 0; i < a.NumField(); i++ {
			if !a.Type().Field(i).IsExported() {
				continue
			}
			if d := firstFieldDiff(a.Field(i), b.Field(i), path+"."+a.Type().Field(i).Name); d != "" {
				return d
			}
		}
		return ""
	case reflect.Slice, reflect.Array:
		if a.Len() != b.Len() {
			return fmt.Sprintf("%s: length %d / %d", path, a.Len(), b.Len())
		}
		for i := 0; i < a.Len(); i++ {
			if d := firstFieldDiff(a.Index(i), b.Index(i), fmt.Sprintf("%s[%d]", path, i)); d != "" {
				return d
			}
		}
		return ""
	case reflect.Map:
		if a.Len() != b.Len() {
			return fmt.Sprintf("%s: %d / %d entries", path, a.Len(), b.Len())
		}
		for _, k := range a.MapKeys() {
			bv := b.MapIndex(k)
			if !bv.IsValid() {
				return fmt.Sprintf("%s[%v]: only with the default", path, k)
			}
			if d := firstFieldDiff(a.MapIndex(k), bv, fmt.Sprintf("%s[%v]", path, k)); d != "" {
				return d
			}
		}
		return ""
	}
	if a.CanInterface() && b.CanInterface() && !reflect.DeepEqual(a.Interface(), b.Interface()) {
		return fmt.Sprintf("%s: %v (default) / %v (left out)", path, a.Interface(), b.Interface())
	}
	return ""
}

// addressable is v in a value whose fields can be set (a loader that
// returns a struct, not a pointer).
func addressable(v any) reflect.Value {
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Pointer {
		return rv
	}
	p := reflect.New(rv.Type())
	p.Elem().Set(rv)
	return p
}

// loadDocValue loads a generic document the way checkDoc does, returning
// what it loads.
func loadDocValue(kind docKind, path string) (any, error) {
	switch kind {
	case docReinsurance:
		return reinsurance.Load(path)
	case docSensitivities:
		return runner.LoadSensitivities(path)
	case docFinancials:
		return financials.LoadConfig(path)
	case docProjection:
		return projection.LoadSettings(path)
	case docRun:
		return runner.LoadRunFile(path)
	}
	return nil, fmt.Errorf("no loader for %s", kind)
}

// The generic documents' defaults (docmeta.go) are the loaders': a fixture
// with the key at its GUI default loads to the same value as the fixture
// without it, both written at the same path.
func TestDocumentDefaultsMatchLoaders(t *testing.T) {
	td := copyTree(t)
	fx := fixtures(t, td)
	metas := map[docKind]map[string]meta{docReinsurance: treatyMeta, docSensitivities: sensitivityMeta,
		docFinancials: financialsMeta, docProjection: projectionMeta, docRun: runMeta}
	n := 0
	for _, p := range slices.Sorted(maps.Keys(fx)) {
		kind := fx[p]
		if strings.Contains(p, "gui_emitted") || strings.Contains(p, "legacy_scenarios") {
			continue
		}
		for _, key := range slices.Sorted(maps.Keys(metas[kind])) {
			m := metas[kind][key]
			if !m.Defaulted || m.Default == nil || strings.Contains(key, "[]") {
				continue
			}
			raw, _ := os.ReadFile(p)
			var doc map[string]any
			if yaml.Unmarshal(raw, &doc) != nil || doc == nil {
				continue
			}
			deleteKey(doc, key)
			path := writeDoc(t, filepath.Dir(p), "zz_default_"+filepath.Base(p), doc)
			without, err := loadDocValue(kind, path)
			if err != nil {
				continue
			}
			setKey(doc, key, yamlScalar(m.Default))
			writeDoc(t, filepath.Dir(p), "zz_default_"+filepath.Base(p), doc)
			with, err := loadDocValue(kind, path)
			n++
			if err != nil {
				t.Errorf("%s %s (%s): the GUI default %v does not load: %v", kind, key, filepath.Base(p), m.Default, err)
				continue
			}
			a, b := addressable(with), addressable(without)
			clearIgnored(a, ignoredDocFields, map[uintptr]bool{})
			clearIgnored(b, ignoredDocFields, map[uintptr]bool{})
			if d := firstFieldDiff(a, b, string(kind)); d != "" {
				t.Errorf("%s %s (%s): the GUI default %v is not the loader's: %s", kind, key, filepath.Base(p), m.Default, d)
			}
		}
	}
	if n == 0 {
		t.Fatal("no defaults compared")
	}
	t.Logf("%d document defaults compared", n)
}
