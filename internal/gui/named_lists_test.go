package gui

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// inputShapes are the structs every input file decodes into, as each
// loader gives it.
func inputShapes() map[string]any {
	return map[string]any{
		"projection": projection.SettingsFileShape(), "entities": projection.EntitiesFileShape(), "blocks": projection.BlocksFileShape(),
		"segments": projection.SegmentsFileShape(), "layout": projection.LayoutFileShape(), "liability": assumptions.FileShape(),
		"portfolio": assets.PortfolioFileShape(), "class": assets.ClassFileShape(), "layer": assets.PortfolioLayerShape(),
		"strategy": assets.StrategyFileShape(), "overlay": assets.OverlayFileShape(), "treaties": reinsurance.FileShape(),
		"financials": financials.FileShape(), "sensitivities": runner.SensitivitiesFileShape(), "plan": runner.PlanFileShape(),
		"run": runFileShape{}, "generator": generate.FileShape(), "market": scenarios.MarketFileShape(), "valuation": reporting.ValuationFileShape(),
	}
}

// loaderNamedLists are the lists of items a file's user names (an item with a
// name: or, for amounts by group, a group: key), found in the loaders'
// types: "<file>: <dotted key>".
func loaderNamedLists() []string {
	found := map[string]bool{}
	var walk func(at string, t reflect.Type, in []reflect.Type)
	walk = func(at string, t reflect.Type, in []reflect.Type) {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if slices.Contains(in, t) {
			return
		}
		switch t.Kind() {
		case reflect.Struct:
			in = append(slices.Clone(in), t)
			for i := range t.NumField() {
				f := t.Field(i)
				tag, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
				switch {
				case tag == "" && (f.Anonymous || strings.Contains(opts, "inline")):
					walk(at, f.Type, in)
				case tag == "" && (f.Name == "v" || f.Name == "list"): // the value assumptions.Varying varies; GLWB designs, one block or a list
					walk(at, f.Type, in)
				case tag != "" && tag != "-":
					walk(at+"."+tag, f.Type, in)
				}
			}
		case reflect.Map:
			walk(at+".*", t.Elem(), in)
		case reflect.Slice:
			e := t.Elem()
			for e.Kind() == reflect.Pointer {
				e = e.Elem()
			}
			if e.Kind() == reflect.Struct {
				for i := range e.NumField() {
					if tag, _, _ := strings.Cut(e.Field(i).Tag.Get("yaml"), ","); tag == "name" || tag == "group" {
						found[at] = true
					}
				}
			}
			walk(at+"[]", e, in)
		}
	}
	for file, shape := range inputShapes() {
		walk(file+": ", reflect.TypeOf(shape), nil)
	}
	for key, shape := range assumptions.FileShapes() {
		walk("liability: ."+key, reflect.TypeOf(shape), nil)
	}
	found["projection: .valuations"] = true // SettingsFileShape leaves this one list out
	out := slices.Sorted(maps.Keys(found))
	for i := range out {
		out[i] = strings.Replace(out[i], ": .", ": ", 1)
	}
	return out
}

// Two items of one name in a list the user names are refused by the
// loader that reads it, never merged, dropped or run as the last one
// (ACT-441). The lists come from the loaders' types: a new one fails here
// until its refusal is shown. Each file is loaded as it stands, then with
// its list's first item written twice.
func TestNamedListsRefuseOneNameTwice(t *testing.T) {
	root := t.TempDir()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(root, "testdata"), os.DirFS(filepath.Join(repo, "testdata"))); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, "tables"), filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	at := func(p string) string { return filepath.Join(root, "testdata", p) }
	const two = "reporting/us_stat_two_entities/"
	settings := func(string) error { _, err := projection.LoadSettings(at(two + "projection.yaml")); return err }
	rates, err := scenarios.LoadInterestRates(at("interest_scenarios_3.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	levels, err := scenarios.LoadIndexLevels(at("index_scenarios.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	basis := func(p string) error {
		_, err := assumptions.LoadBasisWith(p, assumptions.LoadOptions{InterestRates: &rates, IndexLevels: &levels})
		return err
	}
	valuation := func(p string) error { _, err := reporting.LoadSetup(p, "a_stat"); return err }
	market := func(p string) error { _, err := scenarios.LoadSnapshot(p); return err }
	// A strategy and an overlay's rules are checked when a pool is built.
	pool := func(strategy string) (*assets.Config, error) {
		dir := t.TempDir()
		write := func(name, body string) string {
			p := filepath.Join(dir, name)
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			return p
		}
		return assets.LoadPool(assets.PoolSpec{Source: dir, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC),
			Portfolios: []assets.PortfolioSpec{{Name: "p", Assumptions: write("p.yaml", "ratings: {scheme: letters}\ndefaults: {method: par_decrement}\n"),
				Classes: []assets.ClassSpec{{Name: "p", Holdings: assets.FileRef{File: write("h.csv", "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating\nB1,fixed,1000,1000,1000,0.04,2,2030-01-31,,,A\n"), Layout: assets.BuiltinLegacyHoldings},
					Assumptions: write("c.yaml", "investment_expense: 0\ndefaults: {rate: 0}\n")}}}},
			Strategy: &assets.StrategyRef{Name: "s", File: strategy}}, assets.LoadOptions{InterestRates: &rates})
	}
	strategy := func(p string) error { _, err := pool(p); return err }
	write := func(name, body string) string {
		p := at(name)
		if err := os.WriteFile(p, []byte("format_version: 1\n"+body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	overlay := func(p string) error {
		c, err := pool(at("strategies/assets_mix.yaml"))
		if err != nil {
			return err
		}
		o, err := assets.LoadOverlay(p)
		if err != nil {
			return err
		}
		if p == at("strategies/mix.yaml") { // a reinvestment mix: the company's rules with it
			own, err := assets.LoadOverlay(write("strategies/own.yaml", "asset_overlay: own\nreplace: {investment_expense: 0.001}\n"))
			if err != nil {
				return err
			}
			if o, err = own.WithReinvestmentOf(o); err != nil {
				return err
			}
		}
		_, err = o.Apply(c)
		return err
	}
	mix := map[string]any{}
	raw, err := os.ReadFile(at("strategies/assets_mix.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &mix); err != nil {
		t.Fatal(err)
	}
	rules := map[string]any{"templates": mix["templates"], "strategy": map[string]any{}}
	for _, k := range []string{"kind", "weights", "shortfall", "min_trade", "targets", "buckets", "tolerance", "rebalance_months", "measure"} {
		rules["strategy"].(map[string]any)[k] = mix[k]
	}
	replace, err := yaml.Marshal(map[string]any{"asset_overlay": "named", "replace": rules})
	if err != nil {
		t.Fatal(err)
	}
	overlayFile := write("strategies/overlay.yaml", string(replace))
	usStat := write(two+"a/named.yaml", "extends: valuation.yaml\nus_stat:\n  vm20:\n    exclusion_groups: [{name: b1, blocks: [a_wl]}]\n    subgroups: [{name: pool, blocks: [a_ulsg, a_wl]}]\n    amounts: [{group: a_term/term, pimr: 1}]\n")
	// A weight of 0, so that the first bond twice still sums to 1.
	mixFile := write("strategies/mix.yaml", "asset_overlay: mix\nreinvest_as: {mix: [{name: x, rating: A, weight: 0}, {name: y, rating: AA, weight: 1}]}\n")
	const design = "contract: {glwb: [{name: d1, withdrawal_pct_by_age: [{age: 55, value: 0.05}], utilization_by_policy_year: [0.5], fee_pct_of_benefit_base: 0.01}]}\n"
	fdaDesigns := write("fda_designs.yaml", "extends: fda_glwb.yaml\naccount_value:\n  "+design)
	fiaDesigns := write("fia_designs.yaml", "extends: fia_glwb.yaml\nfixed_indexed_annuity:\n  "+design)
	snapshot := write("reporting/market/named.yaml", "valuation_date: 2026-01-31\ncurves: [{name: c, source: test, values: {1y: 0.04, 10y: 0.04}}]\nparameters: [{name: x, value: 1, source: test}]\n")

	type load struct {
		file string
		with func(string) error
	}
	cases := map[string]load{
		"projection: valuations":                                 {at(two + "projection.yaml"), settings},
		"projection: lines_of_business":                          {at(two + "projection.yaml"), settings},
		"projection: asset_portfolios":                           {at(two + "projection.yaml"), settings},
		"projection: asset_portfolios[].classes":                 {at(two + "projection.yaml"), settings},
		"projection: asset_strategies":                           {at(two + "projection.yaml"), settings},
		"entities: entities":                                     {at(two + "entities.yaml"), settings},
		"blocks: blocks":                                         {at(two + "blocks.yaml"), settings},
		"segments: segments":                                     {at(two + "segments.yaml"), settings},
		"liability: account_value.contract.glwb":                 {fdaDesigns, basis},
		"liability: fixed_indexed_annuity.contract.glwb":         {fiaDesigns, basis},
		"liability: riders":                                      {at("riders_wl.yaml"), basis},
		"liability: expenses.items":                              {at("ec_expenses_ul.yaml"), basis},
		"liability: commissions.items":                           {at("ec_expenses_ul.yaml"), basis},
		"liability: fixed_indexed_annuity.strategies":            {at("liability_assumptions_fia.yaml"), basis},
		"liability: indexed_universal_life.strategies":           {at("liability_assumptions_iul.yaml"), basis},
		"liability: indexed_universal_life.secondary_guarantees": {at("iul_review.yaml"), basis},
		"liability: universal_life.secondary_guarantees":         {at("liability_assumptions_ulsg.yaml"), basis},
		"strategy: templates":                                    {at("strategies/assets_mix.yaml"), strategy},
		"strategy: buckets":                                      {at("strategies/assets_mix.yaml"), strategy},
		"overlay: replace.templates":                             {overlayFile, overlay},
		"overlay: replace.strategy.buckets":                      {overlayFile, overlay},
		"overlay: reinvest_as.mix":                               {mixFile, overlay},
		"treaties: treaties":                                     {at("reinsurance_fda.yaml"), func(p string) error { _, err := reinsurance.Load(p); return err }},
		"sensitivities: sensitivities":                           {at("sensitivities.yaml"), func(p string) error { _, err := runner.LoadSensitivities(p); return err }},
		"market: curves":                                         {snapshot, market},
		"market: parameters":                                     {snapshot, market},
		"valuation: us_stat.vm20.subgroups":                      {usStat, valuation},
		"valuation: us_stat.vm20.exclusion_groups":               {usStat, valuation},
		"valuation: us_stat.vm20.amounts":                        {usStat, valuation},
	}
	lists := loaderNamedLists()
	if got := slices.Sorted(maps.Keys(cases)); !slices.Equal(got, lists) {
		t.Errorf("the lists shown refusing one name twice are not the lists the loaders name:\n%s\nthe loaders':\n%s", strings.Join(got, "\n"), strings.Join(lists, "\n"))
	}
	for list, c := range cases {
		t.Run(list, func(t *testing.T) {
			was, err := os.ReadFile(c.file)
			if err != nil {
				t.Fatal(err)
			}
			defer os.WriteFile(c.file, was, 0o644)
			if err := c.with(c.file); err != nil {
				t.Fatalf("%s as it stands: %v", c.file, err)
			}
			_, key, _ := strings.Cut(list, ": ")
			name, body, err := withFirstTwice(was, strings.Split(strings.ReplaceAll(key, "[]", ".0"), "."))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(c.file, body, 0o644); err != nil {
				t.Fatal(err)
			}
			err = c.with(c.file)
			if err == nil {
				t.Fatalf("%s with %s twice loads", c.file, name)
			}
			said := err.Error()
			if !strings.Contains(said, name) || !strings.Contains(said, "twice") && !strings.Contains(said, "both write") {
				t.Errorf("%s with %s twice: %v", c.file, name, err)
			}
			// Two names a result file's name takes as one: refused, or never
			// part of one.
			if notInFileNames[list] != "" {
				return
			}
			for _, pair := range [][2]string{{"b/1", "b__1"}, {"b=1", "b-1"}} {
				if rungraph.FileName(pair[0]) != rungraph.FileName(pair[1]) {
					t.Fatalf("%v no longer share a file name", pair)
				}
				_, body, err := withFirstTwice(was, strings.Split(strings.ReplaceAll(key, "[]", ".0"), "."), pair[:]...)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(c.file, body, 0o644); err != nil {
					t.Fatal(err)
				}
				err = c.with(c.file)
				if refused := err != nil && (strings.Contains(err.Error(), pair[0]) || strings.Contains(err.Error(), pair[1])); !refused {
					t.Errorf("names %v load (%v): they would share a result file", pair, err)
				}
			}
		})
	}
}

// notInFileNames are the lists whose names no result file's name holds (a
// node's ID names its basis, step, entity, block, line, treaty, exclusion
// test group, subgroup and scenario set, rungraph.FileName makes the file's
// name of it, and a line, segment, valuation or sensitivity has a folder), so that two names it would take as one may both be used:
// what each names instead. Every other list refuses them.
var notInFileNames = map[string]string{
	"liability: riders":                              "a rider's output columns",
	"liability: account_value.contract.glwb":         "a design the in-force file picks",
	"liability: fixed_indexed_annuity.contract.glwb": "a design the in-force file picks",
	"projection: asset_portfolios[].classes":         "a class of holdings",
	"strategy: templates":                            "a bond bought",
	"strategy: buckets":                              "a target's share of the assets",
	"overlay: replace.templates":                     "a bond bought",
	"overlay: replace.strategy.buckets":              "a target's share of the assets",
	"overlay: reinvest_as.mix":                       "a bond bought",
	"market: curves":                                 "a curve a setting picks",
	"market: parameters":                             "a number a formula reads",
	"valuation: us_stat.vm20.amounts":                "a group named elsewhere",
}

// withFirstTwice is the YAML file raw with the first item of the list at
// path written twice, and that item's name; the two renamed names, given.
func withFirstTwice(raw []byte, path []string, names ...string) (string, []byte, error) {
	doc := map[string]any{}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return "", nil, err
	}
	var cur any = doc
	for _, k := range path[:len(path)-1] {
		if l, ok := cur.([]any); ok && k == "0" && len(l) > 0 {
			cur = l[0]
			continue
		}
		m, _ := cur.(map[string]any)
		cur = m[k]
	}
	in, _ := cur.(map[string]any)
	last := path[len(path)-1]
	list, _ := in[last].([]any)
	if len(list) == 0 {
		return "", nil, fmt.Errorf("the file gives no %s", strings.Join(path, "."))
	}
	first, _ := list[0].(map[string]any)
	name := first["name"]
	if name == nil {
		name = first["group"]
	}
	if name == nil {
		return "", nil, errors.New("the list's first item has no name")
	}
	items := append([]any{first}, list...)
	for i, n := range names {
		it := maps.Clone(first)
		if _, group := it["group"]; group {
			it["group"] = n
		} else {
			it["name"] = n
		}
		items[i] = it
	}
	in[last] = items
	out, err := yaml.Marshal(doc)
	return fmt.Sprint(name), out, err
}

// A file with two groups of one name (v0.3.0's pages could write one):
// its page opens, shows both under names of their own and says once why
// the valuation does not run, as Home does, not in red; nothing is written
// until a save, any save writes the names shown, in both lists, and the
// file then loads. The run refuses the file until then.
func TestTwoGroupsOfOneNamePutRight(t *testing.T) {
	s, dir := usStatServer(t)
	file := filepath.Join(dir, "a", "valuation.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const sets = "    subgroups:\n      - {name: ulsg_and_wl, blocks: [a_ulsg, a_wl]}\n"
	two := strings.Replace(string(raw), sets, "    exclusion_groups: [{name: b1, blocks: [a_wl]}, {name: b1, blocks: [a_ulsg]}]\n    subgroups: [{name: p, blocks: [a_wl]}, {name: p, blocks: [a_ulsg]}]\n", 1)
	const why = `Stochastic reserve aggregation: group name "p" is used twice. Give each group its own name. Exclusion test groups: group name "b1" is used twice. Give each group its own name. The valuation does not run until then.`
	names := func() string {
		var out []string
		for _, l := range []string{"exclusion_groups", "subgroups"} {
			now, _ := os.ReadFile(file)
			for _, x := range asList(lookupPath(readYAMLText(t, string(now)), "us_stat.vm20."+l)) {
				m := x.(map[string]any)
				out = append(out, fmt.Sprintf("%v: %s", m["name"], strings.Join(asStrings(m["blocks"]), " ")))
			}
		}
		return strings.Join(out, "; ")
	}
	open := func() map[string]any {
		if err := os.WriteFile(file, []byte(two), 0o644); err != nil {
			t.Fatal(err)
		}
		return usStatPage(t, s, "a_stat")
	}
	page := open()
	if got, want := page["shared_note"], why+" Shown here as “p_2” and “b1_2”. Save writes it so."; got != want {
		t.Errorf("the page says %q, want %q", got, want)
	}
	rows, _ := usStatRows(page, inGroups)
	var shown []string
	for _, m := range rows[0]["members"].([]any) {
		m := m.(map[string]any)
		shown = append(shown, fmt.Sprint(m["name"], m["renamed"] == true))
	}
	if !slices.Contains(shown, "b1false") || !slices.Contains(shown, "b1_2true") {
		t.Errorf("the groups shown: %v", shown)
	}
	home, _ := s.homeValuations()
	if home[0].Error != why || home[0].FileError {
		t.Errorf("Home says %q (red %v), want %q", home[0].Error, home[0].FileError, why)
	}
	if now, _ := os.ReadFile(file); string(now) != two {
		t.Error("the file was written before a save")
	}
	if _, err := reporting.LoadSetup(file, "a_stat"); err == nil {
		t.Error("the run reads the file")
	}
	for _, c := range []struct {
		what, want string
		body       map[string]any
	}{
		{"another row saved", "b1: a_wl; b1_2: a_ulsg; p: a_wl; p_2: a_ulsg", map[string]any{"values": map[string]any{"block:us_stat.vm20.elections.run_set": "true"}}},
		{"the second renamed", "b1: a_wl; b2: a_ulsg; p: a_wl; p_2: a_ulsg", map[string]any{"members": map[string]any{inGroups: map[string]any{"b1_2": nil, "b2": []any{"a_ulsg"}}}, "known": map[string]any{inGroups: []any{"b1", "b1_2"}}}},
		{"the first renamed", "b1_2: a_ulsg; b2: a_wl; p: a_wl; p_2: a_ulsg", map[string]any{"members": map[string]any{inGroups: map[string]any{"b1": nil, "b2": []any{"a_wl"}}}, "known": map[string]any{inGroups: []any{"b1", "b1_2"}}}},
		{"the second taken apart", "b1: a_wl; p: a_wl; p_2: a_ulsg", map[string]any{"members": map[string]any{inGroups: map[string]any{"b1_2": nil}}, "known": map[string]any{inGroups: []any{"b1", "b1_2"}}}},
	} {
		open()
		page := map[string]any{}
		if code := doJSON(t, s, http.MethodPost, "/api/valuation?name=a_stat", c.body, &page); code != http.StatusOK || page["shared_note"] != nil {
			t.Errorf("%s: %d %v %v", c.what, code, page["error"], page["shared_note"])
		}
		if got := names(); got != c.want {
			t.Errorf("%s: the file holds %q, want %q", c.what, got, c.want)
		}
		if _, err := reporting.LoadSetup(file, "a_stat"); err != nil {
			t.Errorf("%s: %v", c.what, err)
		}
	}
}
