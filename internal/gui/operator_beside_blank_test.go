package gui

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// TestOperatorBesideBlankWritten: a file written whole (an every-product
// sensitivity's, a new one over a product) keeps a Scale or Add on every
// input that takes one, alone and beside each other input of the same block
// left blank, and keeps that input's blank. The block was written as
// switched off and the operator lost, or written twice.
func TestOperatorBesideBlankWritten(t *testing.T) {
	dir, pairs, inputs := t.TempDir(), 0, map[string]bool{}
	base := dir + "/base.yaml"
	writeTestFile(t, base, "format_version: 2\n")
	check := func(key, blank string, op fieldOp) {
		t.Helper()
		values := map[string]any{key: nil}
		set := map[string]bool{key: true}
		if blank != "" {
			values[blank], set[blank] = nil, true
		}
		ops := map[string]fieldOp{key: op}
		every, err := emitAllLines(values, set, ops, dir, rulesKept(nil))
		if err != nil {
			t.Fatal(err)
		}
		one, err := emitOverrides(values, set, ops, base, dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range [][]byte{every, one} {
			doc, err := yamlx.ParseText(text, "x.yaml")
			if err != nil {
				t.Errorf("%s %s beside %q: %v", op.Op, key, blank, err)
				continue
			}
			if n := doc.At(key); !yamlx.IsOperator(n) || !strings.Contains(string(text), op.text()) {
				t.Errorf("%s %s beside %q, blank: the operator is not written:\n%s", op.Op, key, blank, text)
			}
			if blank == "" {
				continue
			}
			if n := doc.At(blank); n == nil || n.Kind != yamlx.NullNode {
				t.Errorf("%s %s beside %q: its blank is not written:\n%s", op.Op, key, blank, text)
			}
		}
	}
	for _, f := range assumptionFields {
		if !f.Operator {
			continue
		}
		inputs[f.Key] = true
		for _, op := range []fieldOp{{Op: yamlx.TimesKey, Operand: 1.5}, {Op: yamlx.PlusKey, Operand: 0.25}} {
			check(f.Key, "", op)
			for _, g := range assumptionFields {
				if f.Group == "" || g.Group != f.Group || g.Key == f.Key || strings.HasPrefix(f.Key, g.Key+".") {
					continue
				}
				pairs++
				check(f.Key, g.Key, op)
			}
		}
	}
	// Floors: what the field table held when this was written.
	if len(inputs) < 92 {
		t.Errorf("only %d inputs tried", len(inputs))
	}
	if pairs < 2*1549 {
		t.Errorf("only %d pairs tried", pairs)
	}
}

// TestOperatorBesideBlankRuns: a Scale saved by the page's save on every
// product, beside an input of its block typed and cleared (sent as none),
// runs: the first month's charge is the base's times the factor, the other
// products are the base's, and the results are those of the same Scale
// saved on that product alone.
func TestOperatorBesideBlankRuns(t *testing.T) {
	td := copyTree(t)
	proj := filepath.Join(td, "beside_projection.yaml")
	lines := []string{"ul", "iswl"}
	text := "valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nscenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}\nlines_of_business:\n"
	for _, l := range lines {
		text += fmt.Sprintf("  - {name: %s, product: %s, inforce: modelpoints_%s.csv, inforce_layout: inforce/actuarigo_%s.yaml, assumptions: liability_assumptions_%s.yaml, reserve_method: pv_cash_flows}\n", l, l, l, l, l)
	}
	writeTestFile(t, proj, text)

	type scaled struct {
		line, key, blank, column string
		by                       float64
	}
	cases := []scaled{
		// The input before its blank one in the file, and after it.
		{"ul", "universal_life.coi.scalar", "universal_life.charges.per_premium_charge", "coi_charges", 1.1},
		{"ul", "universal_life.charges.policy_fee_monthly", "universal_life.charges.per_premium_charge", "policy_fees", 1.5},
		{"ul", "universal_life.charges.per_1000_face_monthly_by_policy_year", "universal_life.charges.per_premium_charge", "per_1000_charges", 1.25},
		{"iswl", "interest_sensitive_whole_life.coi.scalar", "interest_sensitive_whole_life.coi.additive", "coi_charges", 1.1},
		{"iswl", "interest_sensitive_whole_life.policy_fee_monthly", "interest_sensitive_whole_life.coi.additive", "policy_fees", 1.5},
	}
	list := "format_version: 2\n\nsensitivities:\n"
	for i, c := range cases {
		list += fmt.Sprintf("  - {name: every_%d, all_lines: sens/every_%d.yaml}\n  - {name: one_%d, lines: {%s: sens/one_%d.yaml}}\n", i, i, i, c.line, i)
	}
	sens := filepath.Join(td, "beside_sensitivities.yaml")
	writeTestFile(t, sens, list)
	run := filepath.Join(td, "beside_run.yaml")
	writeTestFile(t, run, "projection: beside_projection.yaml\nsensitivities: beside_sensitivities.yaml\n")
	s := &Server{prefs: prefs{RunFile: run}}
	save := func(req docReq, c scaled) {
		t.Helper()
		req.Values[c.blank] = nil
		req.Overrides = append(req.Overrides, c.key, c.blank)
		req.Operators = map[string]fieldOp{c.key: {Op: yamlx.TimesKey, Operand: c.by}}
		if out := apiSaveDoc(t, s, req); out["saved"] != true {
			t.Fatalf("%s: not saved: %v", c.key, out["errors"])
		}
	}
	for i, c := range cases {
		every := filepath.Join(td, "sens", fmt.Sprintf("every_%d.yaml", i))
		writeTestFile(t, every, "format_version: 2\n")
		save(docReq{Kind: docLiability, Path: every, AllLines: true, Values: apiGetAllLines(t, s, every).Values}, c)
		one := filepath.Join(td, "sens", fmt.Sprintf("one_%d.yaml", i))
		writeTestFile(t, one, fmt.Sprintf("format_version: 2\nextends: ../liability_assumptions_%s.yaml\n", c.line))
		save(reqFrom(apiGetDoc(t, s, docLiability, one, c.line), c.line), c)
	}

	out := filepath.Join(t.TempDir(), "out")
	if err := runner.Run(context.Background(), runner.Options{Projection: proj, Out: out, Sensitivities: sens,
		Nonforfeiture: "none", Financials: "none", Log: io.Discard}); err != nil {
		t.Fatal(err)
	}
	flows := func(parts ...string) []byte {
		return readFile(t, filepath.Join(append(append([]string{out}, parts...), "aggregate_cashflows.csv")...))
	}
	first := func(raw []byte, column string) float64 {
		t.Helper()
		rows, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
		if err != nil || len(rows) < 2 || !slices.Contains(rows[0], column) {
			t.Fatalf("no %s in the cash flows (%v)", column, err)
		}
		x, err := strconv.ParseFloat(rows[1][slices.Index(rows[0], column)], 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for i, c := range cases {
		every := flows("sensitivities", fmt.Sprintf("every_%d", i), c.line)
		was, is := first(flows(c.line), c.column), first(every, c.column)
		if was == 0 || math.Abs(is/was-c.by) > 1e-6 {
			t.Errorf("%s × %v: %s in the first month is %v, the base's %v", c.key, c.by, c.column, is, was)
		}
		if !bytes.Equal(every, flows("sensitivities", fmt.Sprintf("one_%d", i), c.line)) {
			t.Errorf("%s × %v on every product differs from the same on %s alone", c.key, c.by, c.line)
		}
		for _, l := range lines {
			if l != c.line && !bytes.Equal(flows("sensitivities", fmt.Sprintf("every_%d", i), l), flows(l)) {
				t.Errorf("%s × %v moved %s", c.key, c.by, l)
			}
		}
	}
}

// blankLines are lines whose files between them have and lack each optional
// block: name, product, in-force file, layout, assumptions.
var blankLines = [][5]string{
	{"preneed", "preneed", "modelpoints.csv", "standard", "liability_assumptions.yaml"},
	{"term", "term", "modelpoints_term.csv", "standard", "liability_assumptions_term.yaml"},
	{"term_plt", "term", "modelpoints_term_plt.csv", "term_plt", "liability_assumptions_term_plt.yaml"},
	{"wl", "whole_life", "modelpoints_wl.csv", "standard", "liability_assumptions_wl.yaml"},
	{"endowment", "endowment", "modelpoints_endowment.csv", "standard", "liability_assumptions_endowment.yaml"},
	{"endowment_par", "endowment", "modelpoints_endowment_par.csv", "par", "endowment_par.yaml"},
	{"spia", "spia", "modelpoints_spia.csv", "spia", "liability_assumptions_spia.yaml"},
	{"fda", "fda", "modelpoints_fda.csv", "fda", "liability_assumptions_fda.yaml"},
	{"fia", "fia", "modelpoints_fia.csv", "fia", "liability_assumptions_fia.yaml"},
	{"ul", "ul", "modelpoints_ul.csv", "ul", "liability_assumptions_ul.yaml"},
	{"ulsg", "ul", "modelpoints_ulsg.csv", "ulsg", "liability_assumptions_ulsg.yaml"},
	{"iul", "iul", "modelpoints_iul.csv", "iul", "liability_assumptions_iul.yaml"},
	{"iswl", "iswl", "modelpoints_iswl.csv", "iswl", "liability_assumptions_iswl.yaml"},
}

// blankProjection is a projection of one of blankLines.
func blankProjection(l [5]string) string {
	return "valuation_date: 2026-01-31\nhorizon_years: 1\ntime_step: monthly\nscenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}\nlines_of_business:\n" +
		fmt.Sprintf("  - {name: %s, product: %s, inforce: %s, inforce_layout: inforce/actuarigo_%s.yaml, assumptions: %s, reserve_method: pv_cash_flows}\n", l[0], l[1], l[2], l[3], l[4])
}

// TestClearedInputRunsAsBase (ACT-450): an input typed and cleared, alone in
// its sensitivity, never switches its block off. For every input of every
// block, saved by the page's save on every product and over each product
// that leaves it blank: no block of the file is ~, and each such product
// runs as its base, byte for byte.
func TestClearedInputRunsAsBase(t *testing.T) {
	td := copyTree(t)
	bases := map[string]*yamlx.Node{}
	for _, l := range blankLines {
		doc, _, _, err := yamlx.LoadMergedWith(filepath.Join(td, l[4]), assumptions.Options(nil))
		if err != nil {
			t.Fatal(err)
		}
		bases[l[0]] = doc
		writeTestFile(t, filepath.Join(td, "cleared_"+l[0]+".yaml"), blankProjection(l))
	}
	inBlock := map[string]int{}
	for _, f := range assumptionFields {
		inBlock[f.Group]++
	}
	s := &Server{}
	lists := map[string]string{}
	runs, inputs := map[string]int{}, 0
	for i, f := range assumptionFields {
		if f.Group == "" {
			continue
		}
		inputs++
		noBlockOff := func(file string) {
			t.Helper()
			doc := parsedDoc(readFile(t, file))
			// (A block of one input, dividends.scale, is that input.)
			if g := offAbove(doc, f.Key); g != "" && (g != f.Group || inBlock[g] > 1) {
				t.Errorf("%s cleared: a block above it is written ~:\n%s", f.Key, readFile(t, file))
			}
		}
		every := filepath.Join(td, "sens", fmt.Sprintf("cleared_%d.yaml", i))
		writeTestFile(t, every, "format_version: 2\n")
		req := docReq{Kind: docLiability, Path: every, AllLines: true, Values: apiGetAllLines(t, s, every).Values, Overrides: []string{f.Key}}
		req.Values[f.Key] = nil
		if out := apiSaveDoc(t, s, req); out["saved"] != true {
			t.Errorf("%s cleared on every product: not saved: %v", f.Key, out["errors"])
			continue
		}
		noBlockOff(every)
		for _, l := range blankLines {
			if !productTakes(f.Key, l[1]) || bases[l[0]].At(f.Key) != nil {
				continue
			}
			one := filepath.Join(td, "sens", fmt.Sprintf("cleared_%d_%s.yaml", i, l[0]))
			writeTestFile(t, one, "format_version: 2\nextends: ../"+l[4]+"\n")
			req := reqFrom(apiGetDoc(t, s, docLiability, one, l[1]), l[1])
			req.Values[f.Key] = nil
			req.Overrides = append(req.Overrides, f.Key)
			if out := apiSaveDoc(t, s, req); out["saved"] != true {
				t.Errorf("%s cleared on %s: not saved: %v", f.Key, l[0], out["errors"])
				continue
			}
			noBlockOff(one)
			lists[l[0]] += fmt.Sprintf("  - {name: every_%d, all_lines: sens/cleared_%d.yaml}\n  - {name: one_%d, lines: {%s: sens/cleared_%d_%s.yaml}}\n", i, i, i, l[0], i, l[0])
			runs[l[0]]++
		}
	}
	total := 0
	for _, n := range runs {
		total += n
	}
	if inputs < 180 || total < 700 {
		t.Errorf("only %d inputs and %d runs", inputs, total)
	}
	t.Logf("%d inputs, %d products and inputs run, each on every product and alone", inputs, total)
	t.Run("run", func(t *testing.T) {
		for _, l := range blankLines {
			t.Run(l[0], func(t *testing.T) {
				t.Parallel()
				list := filepath.Join(td, "cleared_"+l[0]+"_sensitivities.yaml")
				writeTestFile(t, list, "format_version: 2\n\nsensitivities:\n"+lists[l[0]])
				out := filepath.Join(t.TempDir(), "out")
				if err := runner.Run(context.Background(), runner.Options{Projection: filepath.Join(td, "cleared_"+l[0]+".yaml"), Out: out, Sensitivities: list,
					Nonforfeiture: "none", Financials: "none", Log: io.Discard, Workers: 1}); err != nil {
					t.Fatal(err)
				}
				base := readFile(t, filepath.Join(out, l[0], "aggregate_cashflows.csv"))
				for i, f := range assumptionFields {
					for _, how := range []string{"every", "one"} {
						name := fmt.Sprintf("%s_%d", how, i)
						if !strings.Contains(lists[l[0]], "{name: "+name+",") {
							continue
						}
						if !bytes.Equal(base, readFile(t, filepath.Join(out, "sensitivities", name, l[0], "aggregate_cashflows.csv"))) {
							t.Errorf("%s cleared (%s): not the base's results", f.Key, how)
						}
					}
				}
			})
		}
	})
}

// TestUniversalLifeClearedAndScaled (ACT-450): the case released in 0.3.0,
// by its figures: the charge per premium paid typed and cleared, alone and
// beside the policy fee scaled by 1.5. 0.3.0 wrote universal_life: ~ for
// both, a reserve of 6,649,077. A file holding that opens as every input of
// the block at Default; one input changed, or put back to Base, and saved
// leaves the file with that change alone.
func TestUniversalLifeClearedAndScaled(t *testing.T) {
	const blank, fee = "universal_life.charges.per_premium_charge", "universal_life.charges.policy_fee_monthly"
	td := copyTree(t)
	s := &Server{}
	every := func(name, text string) (string, docResp) {
		p := filepath.Join(td, "sens", name+".yaml")
		writeTestFile(t, p, text)
		return p, apiGetAllLines(t, s, p)
	}
	save := func(req docReq) {
		t.Helper()
		if out := apiSaveDoc(t, s, req); out["saved"] != true {
			t.Fatalf("not saved: %v", out["errors"])
		}
	}
	const empty, old = "format_version: 2\n", "format_version: 2\nuniversal_life: ~\n"
	scale := map[string]fieldOp{fee: {Op: yamlx.TimesKey, Operand: 1.5}}
	p, d := every("cleared", empty)
	d.Values[blank] = nil
	save(docReq{Kind: docLiability, Path: p, AllLines: true, Values: d.Values, Overrides: []string{blank}})
	p, d = every("scaled", empty)
	d.Values[blank] = nil
	save(docReq{Kind: docLiability, Path: p, AllLines: true, Values: d.Values, Overrides: []string{blank, fee}, Operators: scale})
	every("released", old)

	// As the page opens and sends the old file: each key at none, blanked.
	repair := func(name string, change func(*docReq)) {
		p, d := every(name, old)
		req := docReq{Kind: docLiability, Path: p, AllLines: true, Values: d.Values, Overrides: d.Overrides, Operators: map[string]fieldOp{}, Blanked: slices.Clone(d.Overrides)}
		if !slices.Contains(req.Overrides, fee) || !slices.Contains(req.Overrides, blank) || d.Values[fee] != nil {
			t.Fatalf("a block set to ~ does not open as its inputs at none: %v", req.Overrides)
		}
		change(&req)
		save(req)
	}
	without := func(keys []string) []string {
		return slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return k == fee })
	}
	repair("repaired_scale", func(r *docReq) { r.Blanked, r.Operators = without(r.Blanked), scale })
	repair("repaired_base", func(r *docReq) { r.Blanked, r.Overrides = without(r.Blanked), without(r.Overrides) })

	proj := filepath.Join(td, "ul_projection.yaml")
	writeTestFile(t, proj, `valuation_date: 2026-01-31
horizon_years: 20
time_step: monthly
scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}
lines_of_business:
  - {name: ul, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: liability_assumptions_ul.yaml, reserve_method: pv_cash_flows}
`)
	want := map[string]float64{"base": 6502112, "cleared": 6502112, "scaled": 6471813, "released": 6649077, "repaired_scale": 6471813, "repaired_base": 6502112}
	list := "format_version: 2\n\nsensitivities:\n"
	for name := range want {
		if name != "base" {
			list += fmt.Sprintf("  - {name: %s, all_lines: sens/%s.yaml}\n", name, name)
		}
	}
	sens := filepath.Join(td, "ul_sensitivities.yaml")
	writeTestFile(t, sens, list)
	out := filepath.Join(t.TempDir(), "out")
	if err := runner.Run(context.Background(), runner.Options{Projection: proj, Out: out, Sensitivities: sens, Nonforfeiture: "none", Financials: "none", Log: io.Discard}); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(readFile(t, filepath.Join(out, "sensitivity_summary.csv")))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	name, line, reserve := slices.Index(rows[0], "sensitivity"), slices.Index(rows[0], "line"), slices.Index(rows[0], "opening_reserve")
	seen := 0
	for _, r := range rows[1:] {
		if r[line] != "ul" {
			continue
		}
		seen++
		if x, err := strconv.ParseFloat(r[reserve], 64); err != nil || math.Round(x) != want[r[name]] {
			t.Errorf("%s: opening reserve %s, want %.0f", r[name], r[reserve], want[r[name]])
		}
	}
	if seen != len(want) {
		t.Errorf("%d results, want %d", seen, len(want))
	}
}

// TestOnlyBaseInputCleared: over a base whose block holds one input, that
// input cleared while the page has the feature on is its own blank; with
// the feature off, the same keys switch the block off. The same for a new
// file, one on disk and one written again whole.
func TestOnlyBaseInputCleared(t *testing.T) {
	const key = "policy_loans.charged_rate"
	td := copyTree(t)
	base := filepath.Join(td, "one_loan_rate.yaml")
	writeTestFile(t, base, "format_version: 2\nextends: liability_assumptions_endowment.yaml\npolicy_loans:\n  charged_rate: 0.05\n")
	s := &Server{}
	for _, on := range []bool{true, false} {
		for _, how := range []string{"new", "on disk", "rewritten"} {
			p := filepath.Join(td, "sens", "one_rate.yaml")
			writeTestFile(t, p, "format_version: 2\nextends: ../one_loan_rate.yaml\n")
			d := apiGetDoc(t, s, docLiability, p, "endowment")
			req := reqFrom(d, "endowment")
			for _, f := range assumptionFields {
				if f.Group == "policy_loans" {
					req.Values[f.Key] = nil
				}
			}
			req.Overrides, req.On = []string{key}, nil
			if on {
				req.On = []string{"policy_loans"}
			}
			req.Rewrite = how == "rewritten"
			if how == "new" {
				os.Remove(p)
				req.New = true
			}
			if out := apiSaveDoc(t, s, req); out["saved"] != true {
				t.Fatalf("%s, on %v: not saved: %v", how, on, out["errors"])
			}
			got, blockOff := ownOf(t, p)["policy_loans"], false
			if m, ok := got.(map[string]any); !ok {
				blockOff = got == nil
			} else if v, set := m["charged_rate"]; !set || v != nil || len(m) != 1 {
				t.Errorf("%s, on %v: policy_loans is %v", how, on, got)
			}
			if blockOff == on {
				t.Errorf("%s, on %v: the block is off: %v\n%s", how, on, blockOff, readFile(t, p))
			}
		}
	}
}

// TestOnlyBaseInputEveryBlock: the same for every input of every feature's
// block (the blocks inside dividends too), by the text a save writes, with
// another input of the block at Default beside it as well. An input its
// choice no longer takes (a bonus under the dividend scale) is removed with
// its block, not cleared.
func TestOnlyBaseInputEveryBlock(t *testing.T) {
	dir := t.TempDir()
	s := &Server{}
	base, file := filepath.Join(dir, "base.yaml"), filepath.Join(dir, "file.yaml")
	nested := func(key string) string {
		out, parts := "format_version: 2\n", strings.Split(key, ".")
		for i, p := range parts {
			out += strings.Repeat("  ", i) + p + ":"
			if i < len(parts)-1 {
				out += "\n"
			}
		}
		return out + " 1\n"
	}
	tried, methods := 0, 0
	for _, f := range assumptionFields {
		if f.Group == "" {
			continue
		}
		// (The guarantees' settings stand beside their list, the block.)
		if !strings.HasPrefix(f.Key, f.Group+".") || featureOf(f.Group) == "" {
			continue
		}
		var beside string
		for _, g := range assumptionFields {
			if g.Group == f.Group && g.Key != f.Key && g.Key != g.Group {
				beside = g.Key
				break
			}
		}
		writeTestFile(t, base, nested(f.Key))
		// text is what a save writes: from no file, or over one that
		// extends the base with nothing of its own.
		text := func(onDisk, on bool, blanked []string, values map[string]any) map[string]any {
			t.Helper()
			os.Remove(file)
			if onDisk {
				writeTestFile(t, file, "format_version: 2\nextends: base.yaml\n")
			}
			req := docReq{Kind: docLiability, Path: file, Extends: base, New: !onDisk, Values: map[string]any{}, Overrides: append([]string{f.Key}, blanked...), Blanked: blanked}
			for k, v := range values {
				req.Values[k] = v
			}
			if on {
				req.On = []string{f.Feature}
			}
			out, _, err := s.emitDoc(req)
			if err != nil {
				t.Fatalf("%s: %v", f.Key, err)
			}
			return parsedDoc(out)
		}
		// The choice the input goes with, by its fields' own conditions.
		takes := map[string]any{}
		if f.Method != "" {
			takes["dividends.method"] = f.Method
		}
		for g := f; g.DependsOn != nil && g.DependsOn.Key != "dividends.method"; {
			if len(g.DependsOn.Values) > 0 {
				takes[g.DependsOn.Key] = g.DependsOn.Values[0]
			}
			i := slices.IndexFunc(assumptionFields, func(x assumptionField) bool { return x.Key == g.DependsOn.Key })
			if i < 0 {
				break
			}
			g = assumptionFields[i]
		}
		if !forMethod(f, takes) {
			continue // a condition of another kind
		}
		tried++
		for _, onDisk := range []bool{false, true} {
			for _, blanked := range [][]string{nil, {beside}} {
				if beside == "" && blanked != nil {
					continue
				}
				doc := text(onDisk, true, blanked, takes)
				if g := offAbove(doc, f.Key); g != "" || !childSets(doc, f.Key) {
					t.Errorf("%s cleared, on disk %v, Default %v: not its own blank (off at %q): %v", f.Key, onDisk, blanked, g, doc)
				}
			}
			if doc := text(onDisk, false, nil, nil); offAbove(doc, f.Key) == "" {
				t.Errorf("%s with its feature off, on disk %v: the block is not off: %v", f.Key, onDisk, doc)
			}
			if f.Method != "" && strings.Contains(f.Group, ".") {
				other := map[string]any{"dividends.method": map[bool]string{true: assumptions.DividendMethodScale, false: assumptions.DividendMethodBonus}[f.Method == assumptions.DividendMethodBonus]}
				methods++
				if doc := text(onDisk, true, nil, other); offAbove(doc, f.Key) == "" {
					t.Errorf("%s under the other dividend method, on disk %v: its block is not removed: %v", f.Key, onDisk, doc)
				}
			}
		}
	}
	if tried < 60 || methods < 30 {
		t.Errorf("only %d inputs and %d method changes", tried, methods)
	}
	t.Logf("%d inputs, %d method changes", tried, methods)
}

// TestClearedOverValueRuns: an input the product gives a value, cleared,
// runs as that input's blank written by hand; on every product, one cleared
// alone in a block some product may not have runs as the base. For every
// input of every block a line gives and can run without.
func TestClearedOverValueRuns(t *testing.T) {
	td := copyTree(t)
	s := &Server{}
	type run struct{ name, key, want string }
	runs, lists := map[string][]run{}, map[string]string{}
	compared, moved := 0, map[string]bool{}
	hand := func(key, extends string) string {
		out := "format_version: 2\n" + extends
		parts := strings.Split(key, ".")
		for i, p := range parts {
			out += strings.Repeat("  ", i) + p + ":"
			if i == len(parts)-1 {
				out += " ~"
			}
			out += "\n"
		}
		return out
	}
	for _, l := range blankLines {
		doc, _, _, err := yamlx.LoadMergedWith(filepath.Join(td, l[4]), assumptions.Options(nil))
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(td, "value_"+l[0]+".yaml"), blankProjection(l))
		opts := fixtureOptions(t, filepath.Join("../../testdata", l[4]))
		for i, f := range assumptionFields {
			if f.Group == "" || !productTakes(f.Key, l[1]) || !inherited(doc, f.Key) || strings.HasSuffix(f.Key, ".strategies") || strings.HasSuffix(f.Key, ".default_premium_allocation") {
				continue // (the records read the index strategies)
			}
			at := func(how string) string {
				return filepath.Join(td, "sens", fmt.Sprintf("value_%d_%s_%s.yaml", i, l[0], how))
			}
			extends := "extends: ../" + l[4] + "\n"
			writeTestFile(t, at("hand"), hand(f.Key, extends))
			if _, err := assumptions.LoadBasisWith(at("hand"), opts); err != nil {
				continue // the product cannot run without it
			}
			writeTestFile(t, at("one"), "format_version: 2\n"+extends)
			d := apiGetDoc(t, s, docLiability, at("one"), l[1])
			req := reqFrom(d, l[1])
			req.Values[f.Key], req.Overrides, req.On = nil, append(req.Overrides, f.Key), d.On
			if out := apiSaveDoc(t, s, req); out["saved"] != true {
				t.Errorf("%s cleared on %s: not saved: %v", f.Key, l[0], out["errors"])
				continue
			}
			writeTestFile(t, at("every"), "format_version: 2\n")
			every := docReq{Kind: docLiability, Path: at("every"), AllLines: true, Values: apiGetAllLines(t, s, at("every")).Values, Overrides: []string{f.Key}}
			every.Values[f.Key] = nil
			if out := apiSaveDoc(t, s, every); out["saved"] != true {
				t.Errorf("%s cleared on every product: not saved: %v", f.Key, out["errors"])
				continue
			}
			name := func(how string) string { return fmt.Sprintf("%s_%d", how, i) }
			for _, how := range []string{"hand", "one"} {
				lists[l[0]] += fmt.Sprintf("  - {name: %s, lines: {%s: sens/%s}}\n", name(how), l[0], filepath.Base(at(how)))
			}
			lists[l[0]] += fmt.Sprintf("  - {name: %s, all_lines: sens/%s}\n", name("every"), filepath.Base(at("every")))
			want := name("hand")
			if optionalBlock(f.Group) && !childSets(parsedDoc(readFile(t, at("every"))), f.Key) {
				want = "" // left out: the base
			}
			runs[l[0]] = append(runs[l[0]], run{name("one"), f.Key, name("hand")}, run{name("every"), f.Key, want})
		}
	}
	for _, l := range blankLines {
		if lists[l[0]] == "" {
			continue
		}
		list := filepath.Join(td, "value_"+l[0]+"_sensitivities.yaml")
		writeTestFile(t, list, "format_version: 2\n\nsensitivities:\n"+lists[l[0]])
		out := filepath.Join(t.TempDir(), "out")
		if err := runner.Run(context.Background(), runner.Options{Projection: filepath.Join(td, "value_"+l[0]+".yaml"), Out: out, Sensitivities: list,
			Nonforfeiture: "none", Financials: "none", Log: io.Discard}); err != nil {
			t.Fatalf("%s: %v", l[0], err)
		}
		base := readFile(t, filepath.Join(out, l[0], "aggregate_cashflows.csv"))
		flows := func(name string) []byte {
			if name == "" {
				return base
			}
			return readFile(t, filepath.Join(out, "sensitivities", name, l[0], "aggregate_cashflows.csv"))
		}
		for _, r := range runs[l[0]] {
			compared++
			got := flows(r.name)
			if !bytes.Equal(got, flows(r.want)) {
				t.Errorf("%s on %s, %s: not the results of %q", r.key, l[0], r.name, r.want)
			}
			if !bytes.Equal(got, base) {
				moved[r.key] = true
			}
		}
	}
	if compared < 200 || len(moved) < 20 {
		t.Errorf("only %d results compared, %d inputs that move them", compared, len(moved))
	}
	t.Logf("%d results compared, %d inputs move them", compared, len(moved))
}
