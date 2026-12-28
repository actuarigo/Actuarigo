package gui

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/goccy/go-yaml"
)

// The sweep over every rate drawn in parts (kindVRate): on a file over a
// product, a part put on Default or changed, and a fixed rate switched to a
// scenario rate and back, run what the page shows after the save (ACT-384).
// Every case is saved through /api/doc, reopened, and run as a sensitivity
// beside a control that states the page's value over a product with no rate.

// rateParts are the parts of a rate, each with a value that changes it.
var rateParts = map[string]any{"rate": 0.055, "tenor": "10y", "scalar": 1.35, "spread": 0.03, "floor": 0.08}

// ratePartsNotSwept are the parts a rate does not take, each with the words
// the loader refuses it with: a part that starts to load fails the sweep.
var ratePartsNotSwept = map[string]string{
	"policy_loans.charged_rate floor":                 "takes no floor",
	"policy_loans.charged_rate cap":                   "cap",
	"dividends.accumulation_rate cap":                 "cap",
	"dividends.interest_adjustment.dividend_rate cap": "cap",
}

// rateFixture is a line that reads a rate.
type rateFixture struct{ file, points, layout, with string }

var rateFixtures = map[string]rateFixture{
	"policy_loans.charged_rate":                   {file: "liability_assumptions_wl", points: "modelpoints_wl_loans", layout: "actuarigo_loans"},
	"dividends.accumulation_rate":                 {file: "liability_assumptions_wl_par", points: "modelpoints_wl_par", layout: "actuarigo_par"},
	"dividends.interest_adjustment.dividend_rate": {file: "liability_assumptions_wl_par", points: "modelpoints_wl_par", layout: "actuarigo_par", with: "scale_rate"},
}

// rateBases are the products' rates; a floor is left out of a rate that
// takes none.
var rateBases = []struct {
	name string
	rate map[string]any
}{
	{"scenario", map[string]any{"tenor": "5y", "scalar": 0.9, "spread": 0.02, "floor": 0.01}},
	{"number", map[string]any{"rate": 0.037}},
	{"block", map[string]any{"rate": 0.037}},
	{"absent", map[string]any{}},
	{"fixed", map[string]any{"rate": 0.037, "floor": 0.05}},
	{"tables", map[string]any{"tenor": "5y", "scalar": partTable("scalar"), "spread": partTable("spread"), "floor": partTable("floor")}},
	{"column", map[string]any{"tenor": "5y", "spread": ratePartColumn}},
	{"whole_column", ratePartColumn},
	{"fixed_table", map[string]any{"rate": partTable("rate"), "floor": partTable("floor")}},
}

// ratePartColumn is a part read from a column of the in-force file.
var ratePartColumn = map[string]any{"from_inforce": "rate_part", "default": 0.02}

func partTable(part string) any { return map[string]any{"from_table": "part_" + part + ".csv"} }

// nested is v at a dotted key, as a file holds it.
func nested(key string, v any) map[string]any {
	parts := strings.Split(key, ".")
	for _, p := range slices.Backward(parts) {
		v = map[string]any{p: v}
	}
	return v.(map[string]any)
}

// writtenRate is a rate as the page sends it (rates.js written).
func writtenRate(m map[string]any) any {
	if x, ok := m["rate"].(float64); ok && len(m) == 1 {
		return x
	}
	return m
}

// shownRate is the rate the page shows for a value it opened: its parts,
// none for a blank one.
func shownRate(v any) map[string]any {
	if l, ok := v.([]any); ok && len(l) == 1 {
		r := l[0].(map[string]any)
		if v = r["value"]; r["raw"] != nil {
			v = r["raw"]
			if l, ok := v.([]any); ok && len(l) == 1 {
				v = l[0] // an every-product file's one-rule list
			}
		}
	}
	switch x := jsonRound(v).(type) {
	case float64:
		return map[string]any{"rate": x}
	case map[string]any:
		maps.DeleteFunc(x, func(_ string, p any) bool { return p == nil })
		return x
	}
	return map[string]any{}
}

// with is m with a part at v, or without the part when v is nil.
func with(m map[string]any, part string, v any) map[string]any {
	out := maps.Clone(m)
	if out[part] = v; v == nil {
		delete(out, part)
	}
	return out
}

type rateEdit struct {
	name string
	want map[string]any
	then map[string]any // saved after want, when set: the edit undone
}

// rateEdits are the page's edits of a product's rate.
func rateEdits(base map[string]any, floored bool) []rateEdit {
	var out []rateEdit
	if floored { // the rate on Default beside a floor: a rate of 0, never the product's (ACT-381)
		out = append(out, rateEdit{name: "floor_alone", want: map[string]any{"floor": 0.02}})
	}
	if base["from_inforce"] != nil { // read whole: either way in its place
		return append(out, rateEdit{name: "scenario", want: map[string]any{"tenor": "10y"}}, rateEdit{name: "other_way", want: map[string]any{"rate": 0.055}},
			rateEdit{name: "scenario_and_back", want: map[string]any{"tenor": "10y"}, then: base})
	}
	out = append(out, rateEdit{name: "whole_column", want: ratePartColumn})
	if len(base) == 0 { // the product leaves the rate out
		for _, want := range []map[string]any{{"rate": 0.055}, {"tenor": "10y"}, {"tenor": "10y", "spread": 0.03}, {"rate": 0.055, "floor": 0.08}} {
			if floored || want["floor"] == nil {
				out = append(out, rateEdit{name: fmt.Sprintf("set_%d", len(out)), want: want})
			}
		}
		return out
	}
	// A part the product does not give.
	for _, part := range []string{"scalar", "spread", "floor"} {
		if _, given := base[part]; !given && (part == "floor" && floored || part != "floor" && base["tenor"] != nil) {
			out = append(out, rateEdit{name: part + "_added", want: with(base, part, rateParts[part])})
		}
	}
	for _, part := range slices.Sorted(maps.Keys(base)) {
		if part != "tenor" && part != "rate" { // the page has no Default for a tenor; a rate's is floor_alone
			out = append(out, rateEdit{name: part + "_default", want: with(base, part, nil)})
		}
		out = append(out, rateEdit{name: part + "_changed", want: with(base, part, rateParts[part])})
	}
	// A part read from a table over one read from a column, and the reverse.
	switch src, _ := base["spread"].(map[string]any); {
	case src["from_inforce"] != nil:
		out = append(out, rateEdit{name: "spread_table", want: with(base, "spread", partTable("floor"))})
	case src["from_table"] != nil:
		out = append(out, rateEdit{name: "spread_column", want: with(base, "spread", ratePartColumn)})
	}
	other := map[string]any{"rate": 0.055}
	if base["rate"] != nil {
		other = map[string]any{"tenor": "10y"}
	}
	if floored {
		out = append(out, rateEdit{name: "other_way_no_floor", want: other})
		other = with(other, "floor", base["floor"])
	}
	return append(out, rateEdit{name: "other_way", want: other}, rateEdit{name: "other_way_and_back", want: other, then: base})
}

// rateCase is a file the page saves over a line, and the control that
// states the rate the page shows.
type rateCase struct {
	name, mode, start, control string
	edit                       rateEdit
}

func (c rateCase) shows() map[string]any {
	if c.edit.then != nil {
		return c.edit.then
	}
	return c.edit.want
}

// overProduct is the rate a product at rate runs at under an every-product
// file showing shows: what is not typed is the product's own, where the rate
// comes from as one setting (ACT-464).
func overProduct(shows, rate map[string]any) map[string]any {
	if shows["from_inforce"] != nil {
		return shows // read whole: it replaces the product's
	}
	if rate["from_inforce"] != nil {
		rate = map[string]any{"rate": rate}
	}
	out := maps.Clone(shows)
	typed := shows["rate"] != nil || shows["tenor"] != nil
	for k, v := range rate {
		if out[k] == nil && (k == "floor" || !typed) {
			out[k] = v
		}
	}
	return out
}

// ratePartsLine is one rate (key) of one product (rate) in a model of its own: its
// name keeps its files apart from the other lines'.
type ratePartsLine struct {
	td, name, key string
	fx            rateFixture
	rate          map[string]any
	floored       bool
	s             *Server
}

func (l ratePartsLine) file(c rateCase) string {
	return filepath.Join(l.td, "sens", l.name+"."+c.name+".yaml")
}

// product is the fixture with the line's rate at rate, in a file whose
// folder is dir below the fixture's.
func (l ratePartsLine) product(rate any, dir string) map[string]any {
	m := map[string]any{"extends": dir + l.fx.file + ".yaml", "basis_name": "x"}
	block, leaf := l.key[:strings.LastIndex(l.key, ".")], l.key[strings.LastIndex(l.key, ".")+1:]
	set := map[string]any{leaf: rate}
	if l.fx.with != "" {
		set[l.fx.with] = 0.05
	}
	maps.Copy(m, nested(block, set))
	return m
}

// given is the line's rate as its product's file has it: a plain number, a
// map, or blank (nil) where the product leaves it out.
func (l ratePartsLine) given() any {
	switch {
	case len(l.rate) == 0:
		return nil
	case strings.HasSuffix(l.name, "_number"):
		return l.rate["rate"]
	}
	return l.rate
}

func (l ratePartsLine) write(t *testing.T, name string, m map[string]any) {
	t.Helper()
	b, err := yaml.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(l.td, name), "format_version: 2\n"+string(b))
}

// save edits the rate on the page of c's file to want and saves it; it
// reports whether the save took and the file reopens showing want.
func (l ratePartsLine) save(t *testing.T, c rateCase, want map[string]any) error {
	t.Helper()
	path, product := l.file(c), filepath.Join(l.td, l.name+".yaml")
	open := func() (docResp, error) {
		if c.mode == "every" {
			d, err := l.s.loadAllLinesDoc(path)
			if err != nil {
				return docResp{}, err
			}
			return *d, nil
		}
		return apiGetDoc(t, l.s, docLiability, path, "whole_life"), nil
	}
	d, err := open()
	if err != nil {
		return err
	}
	if c.mode != "every" && !d.Exists {
		d = apiGetDoc(t, l.s, docLiability, product, "whole_life")
		d.Path, d.ExtendsPath, d.Overrides = path, product, []string{"basis_name"}
	}
	if c.mode != "every" && d.ExtendsPath == "" {
		return fmt.Errorf("does not reopen: %v", d.Errors)
	}
	req := reqFrom(d, "whole_life")
	if c.mode == "every" {
		req.Product, req.AllLines, req.Overrides = "", true, d.Overrides
	}
	rule := map[string]any{"when": map[string]any{}, "value": writtenRate(want)}
	if want["from_inforce"] != nil {
		rule = map[string]any{"when": map[string]any{}, "value": nil, "raw": want}
	}
	req.Values[l.key] = []any{rule}
	if !slices.Contains(req.Overrides, l.key) {
		req.Overrides = append(req.Overrides, l.key)
	}
	if out := apiSaveDoc(t, l.s, req); out["saved"] != true || out["ok"] != true {
		return fmt.Errorf("save: %v", out["errors"])
	}
	if d, err = open(); err != nil {
		return err
	}
	if got := shownRate(d.Values[l.key]); !sameValue(got, jsonRound(want)) {
		return fmt.Errorf("saved %v, reopened as %v", want, got)
	}
	return nil
}

// sweep saves every edit of the line's rate from every kind of file, runs
// them, and returns the edits that move the line's run.
func (l ratePartsLine) sweep(t *testing.T) map[string]bool {
	l.write(t, l.name+".yaml", l.product(l.given(), ""))
	// A second product, its rate given the other way: an every-product file
	// is over both.
	second := map[string]any{"rate": 0.03}
	if l.rate["rate"] != nil {
		second = map[string]any{"tenor": "3m", "scalar": 1.5, "spread": 0.04}
	}
	l.write(t, l.name+"_second.yaml", l.product(second, ""))
	var cases []rateCase
	page, all := "", ""
	entry := func(name, file string) string {
		return fmt.Sprintf("  - {name: %s, lines: {%s: %s}}\n", name, l.name, file)
	}
	for _, e := range rateEdits(l.rate, l.floored) {
		control := rateCase{name: "control_" + e.name, edit: e}
		l.write(t, "sens/"+l.name+"."+control.name+".yaml", l.product(control.shows(), "../"))
		all += entry(control.name, l.file(control))
		// An every-product file's: over this product, and over the second.
		for prefix, rate := range map[string]map[string]any{"every_": l.rate, "second_": second} {
			c := rateCase{name: prefix + control.name}
			l.write(t, "sens/"+l.name+"."+c.name+".yaml", l.product(overProduct(control.shows(), rate), "../"))
			all += entry(c.name, l.file(c))
		}
		for _, mode := range []string{"sensitivity", "child", "every"} {
			for _, start := range []string{"new", "held", "whole"} {
				if mode == "every" && start != "whole" || mode == "child" && start != "new" {
					continue // always a new file; the same emitter as a sensitivity's
				}
				c := rateCase{strings.Join([]string{mode, start, e.name}, "_"), mode, start, control.name, e}
				stub := map[string]any{"extends": "../" + l.name + ".yaml", "basis_name": "x"}
				if start == "held" { // the file sets a part of the rate already
					part := map[string]any{"spread": 0.045}
					if l.rate["rate"] != nil {
						part = map[string]any{"rate": 0.044}
					}
					maps.Copy(stub, nested(l.key, part))
				}
				if start != "whole" {
					l.write(t, "sens/"+l.name+"."+c.name+".yaml", stub)
				}
				if mode == "sensitivity" {
					page += entry(c.name, l.file(c))
				}
				cases = append(cases, c)
			}
		}
	}
	// The model names the sensitivities; the children are any other file
	// over a base (the run below names them).
	header := "format_version: 2\nsensitivities:\n"
	proj := filepath.Join(l.td, l.name+"_projection.yaml")
	// Loans with no rate anywhere stop a run, as they should: the line then
	// runs on the second product, each sensitivity still over its own, and
	// the every-product file over the first is compared as loaded (below).
	runs := l.name
	if l.given() == nil && l.key == "policy_loans.charged_rate" {
		runs += "_second"
	}
	writeTestFile(t, proj, fmt.Sprintf("valuation_date: 2026-01-31\nhorizon_years: 4\ntime_step: monthly\nscenarios: {interest: rates_apart.yaml, run: 1}\nlines_of_business:\n"+
		"  - {name: %s, product: whole_life, inforce: %s.csv, inforce_layout: inforce/%s.yaml, assumptions: %s.yaml}\n"+
		"  - {name: %s, product: whole_life, inforce: %s.csv, inforce_layout: inforce/%s.yaml, assumptions: %s.yaml}\n",
		l.name, l.fx.points, l.fx.layout, runs, l.name+"_second", l.fx.points, l.fx.layout, l.name+"_second"))
	run := filepath.Join(l.td, l.name+"_run.yaml")
	writeTestFile(t, run, "projection: "+filepath.Base(proj)+"\nsensitivities: "+l.name+"_page.yaml\n")
	writeTestFile(t, filepath.Join(l.td, l.name+"_page.yaml"), header+page)
	l.s = &Server{prefs: prefs{RunFile: run}}

	fail := func(c rateCase, err error) {
		t.Helper()
		b, _ := os.ReadFile(l.file(c))
		t.Errorf("%s: %v\n%s", c.name, err, b)
	}
	var saved []rateCase
	for _, c := range cases {
		if (c.mode == "sensitivity") != l.s.sensitivityOverride(l.file(c)) {
			t.Fatalf("%s: opened as the wrong kind of file", c.name)
		}
		err := l.save(t, c, c.edit.want)
		if err == nil && c.edit.then != nil {
			err = l.save(t, c, c.edit.then)
		}
		if err != nil {
			fail(c, err)
			continue
		}
		saved = append(saved, c)
		if c.mode == "every" {
			all += fmt.Sprintf("  - {name: %s, all_lines: %s}\n", c.name, l.file(c))
		} else {
			all += entry(c.name, l.file(c))
		}
	}

	// The run: every file saved, and the controls.
	list := filepath.Join(l.td, l.name+"_all.yaml")
	writeTestFile(t, list, header+all)
	out := filepath.Join(t.TempDir(), "out")
	if err := runner.Run(context.Background(), runner.Options{Projection: proj, Out: out, Sensitivities: list,
		Nonforfeiture: filepath.Join(l.td, "nonforfeiture", "preneed_us_snfl.yaml"), Financials: "none", Workers: 1, Log: io.Discard}); err != nil {
		t.Fatalf("the sensitivities do not run: %v", err)
	}
	flowsOf := func(name, line string) []byte {
		return readFile(t, filepath.Join(out, "sensitivities", name, line, "aggregate_cashflows.csv"))
	}
	flows := func(name string) []byte { return flowsOf(name, l.name) }
	product := readFile(t, filepath.Join(out, l.name, "aggregate_cashflows.csv"))
	moves := map[string]bool{}
	for _, c := range saved {
		if !bytes.Equal(flows(c.control), product) {
			moves[c.edit.name] = true
		}
		if c.mode == "every" && runs != l.name {
			loaded := func(path string, layers ...yamlx.Layer) any {
				rates, err := scenarios.LoadInterestRates(filepath.Join(l.td, "rates_apart.yaml"))
				if err != nil {
					t.Fatal(err)
				}
				b, err := assumptions.LoadBasisWith(path, assumptions.LoadOptions{InterestRates: &rates, Layers: layers})
				if err != nil {
					t.Fatal(err)
				}
				return b.PolicyLoans.ChargedRate.Values()
			}
			got, want := loaded(filepath.Join(l.td, l.name+".yaml"), yamlx.Layer{Path: l.file(c)}), loaded(l.file(rateCase{name: "every_" + c.control}))
			if !reflect.DeepEqual(got, want) {
				fail(c, fmt.Errorf("over a product with no rate it loads as %v, want %v", got, want))
			}
		}
		control := c.control
		if c.mode == "every" {
			control = "every_" + control
			// The two products differ only in the rate.
			if !bytes.Equal(flowsOf(c.name, l.name+"_second"), flows("second_"+c.control)) {
				fail(c, fmt.Errorf("the second product does not run at the %v the page shows over its own", c.shows()))
			}
		}
		if !bytes.Equal(flows(c.name), flows(control)) {
			fail(c, fmt.Errorf("does not run at the %v the page shows", c.shows()))
		}
	}
	t.Logf("%d of %d saved files run as the page shows them", len(saved), len(cases))
	return moves
}

func TestRatePartsRunAsShown(t *testing.T) {
	td := copyTree(t)
	// A tenor of its own rate each: a change of tenor moves the run.
	writeTestFile(t, filepath.Join(td, "rates_apart.csv"), "scenario,time,3m,5y,10y\n1,0,0.02,0.05,0.09\n")
	writeTestFile(t, filepath.Join(td, "rates_apart.yaml"), strings.Replace(string(readFile(t, filepath.Join(td, "interest_scenarios_3.yaml"))), "interest_scenarios_3.csv", "rates_apart.csv", 1))
	for part, x := range map[string]float64{"rate": 0.037, "scalar": 0.9, "spread": 0.02, "floor": 0.05} {
		for _, dir := range []string{"", "sens"} {
			writeTestFile(t, filepath.Join(td, dir, "part_"+part+".csv"), fmt.Sprintf("policy_year,rate\n1,%v\n", x))
		}
	}
	// Each fixture's in-force file, with a column a part reads.
	for _, fx := range rateFixtures {
		rows := strings.Split(strings.TrimSpace(string(readFile(t, filepath.Join("../../testdata", fx.points+".csv")))), "\n")
		for i := range rows {
			rows[i] = strings.TrimRight(rows[i], "\r") + map[bool]string{true: ",rate_part", false: ",0.01"}[i == 0]
		}
		writeTestFile(t, filepath.Join(td, fx.points+".csv"), strings.Join(rows, "\n")+"\n")
		layout := string(readFile(t, filepath.Join("../../testdata", "inforce", fx.layout+".yaml")))
		writeTestFile(t, filepath.Join(td, "inforce", fx.layout+".yaml"), layout+"\nattributes:\n  rate_part: {column: rate_part}\n")
	}
	swept := map[string]bool{}
	var mu sync.Mutex
	moves := map[string]bool{}
	t.Run("rates", func(t *testing.T) {
		for _, f := range liabilitySchema().Fields {
			for _, it := range f.Item {
				if it.Kind == kindVRate {
					t.Errorf("%s.%s: a rate inside a list's items is not swept", f.Key, it.Key)
				}
			}
			if f.Kind != kindVRate {
				continue
			}
			fx, ok := rateFixtures[f.Key]
			if !ok {
				t.Errorf("%s: no fixture reads it: add one", f.Key)
				continue
			}
			swept[f.Key] = true
			for _, b := range rateBases {
				rate := b.rate
				if f.Floor == nil {
					rate = with(rate, "floor", nil)
				}
				name := f.Key[strings.LastIndex(f.Key, ".")+1:] + "_" + b.name
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					got := ratePartsLine{td: td, name: name, key: f.Key, fx: fx, rate: rate, floored: f.Floor != nil}.sweep(t)
					mu.Lock()
					defer mu.Unlock()
					for e := range got {
						moves[f.Key+" "+e] = true
					}
				})
			}
		}
	})
	for key, words := range ratePartsNotSwept {
		k, part, _ := strings.Cut(key, " ")
		if !swept[k] {
			t.Errorf("%s: listed as not taken, and no such rate", key)
			continue
		}
		l := ratePartsLine{td: td, key: k, fx: rateFixtures[k]}
		l.write(t, "refused.yaml", l.product(map[string]any{"rate": 0.05, part: 0.1}, ""))
		if _, err := loadFixture(t, filepath.Join(td, "refused.yaml")); err == nil || !strings.Contains(err.Error(), words) {
			t.Errorf("%s: listed as not taken, and the loader says %v", key, err)
		}
	}
	// Each edit moves some line's run, so one that ran as the product
	// would have failed above.
	for key := range swept {
		f, _ := fieldByKey(key)
		if f.Floor != nil && !moves[key+" floor_alone"] {
			t.Errorf("%s floor_alone: moves no line's run, so the sweep proves nothing of it", key)
		}
		for part := range rateParts {
			for _, edit := range []string{part + "_default", part + "_changed"} {
				if edit == "tenor_default" || edit == "rate_default" || part == "floor" && f.Floor == nil {
					continue
				}
				if !moves[key+" "+edit] {
					t.Errorf("%s %s: moves no line's run, so the sweep proves nothing of it", key, edit)
				}
			}
		}
	}
}
