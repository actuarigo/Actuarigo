package gui

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// partProducts are partialMapProducts as written: its own test changes them.
var partProducts = slices.Clone(partialMapProducts)

// typedParts are the parts a user can type in a block of one value (base),
// one number in each changed: a number alone, or the whole source it is in.
func typedParts(f assumptionField, base map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for n := range 12 {
		part, at, ok := onePart(base, n)
		if !ok {
			break
		}
		top, rest, _ := strings.Cut(at, ".")
		source := assumptions.SourceKeys(f.Key+"."+top) != nil
		switch {
		case source: // its tenor or rate with it
			src := jsonRound(base[top]).(map[string]any)
			for k, v := range part[top].(map[string]any) {
				src[k] = v
			}
			part = map[string]any{top: src}
		case f.Kind == kindVRate && top != "floor":
			for _, k := range []string{"rate", "tenor", "scalar", "spread"} {
				if _, typed := part[k]; !typed && base[k] != nil {
					part[k] = base[k]
				}
			}
		case rest != "": // a face pattern's or a cash value's own parts
		}
		out[at] = part
	}
	return out
}

// over is block with part's keys in place of its own, maps inside too, but a
// source whole.
func over(f assumptionField, block, part map[string]any) map[string]any {
	out := jsonRound(block).(map[string]any)
	for k, v := range part {
		m, isMap := v.(map[string]any)
		was, had := out[k].(map[string]any)
		if isMap && had && assumptions.SourceKeys(f.Key+"."+k) == nil {
			out[k] = over(f, was, m)
			continue
		}
		out[k] = v
	}
	return out
}

// besides are the settings the model wants the same as the part typed, by the
// part: typed with it, on every product and by hand.
var besides = map[string]struct{ key, part string }{
	"account_value.crediting.guarantee_months":                     {"account_value.contract.market_value_adjustment", "period_months"},
	"account_value.contract.market_value_adjustment.period_months": {"account_value.crediting", "guarantee_months"},
	"interest_sensitive_whole_life.accumulation_rate.floor":        {"interest_sensitive_whole_life.guaranteed_rate", ""},
}

// A sensitivity extends each product (owner, 2026-12-24): one part of a block
// typed on every product is all the file holds of the block, and the run is
// the run of each product with that part changed by hand. Every number of
// every block of every product, on a file just made.
func TestEveryProductPartRunsAsByHand(t *testing.T) {
	td := copyTree(t)
	runs, moved, blocks := 0, 0, map[string]bool{}
	for _, p := range partProducts {
		file := p.file
		if p.give != "" {
			file = "act464_" + p.name + ".yaml"
			writeTestFile(t, filepath.Join(td, file), "format_version: 2\nextends: "+p.file+"\n"+p.give)
		}
		doc, _, _, err := yamlx.LoadMergedWith(filepath.Join(td, file), assumptions.Options(nil))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range assumptionFields {
			var v any
			if n := doc.At(f.Key); n == nil || n.Decode(&v) != nil {
				continue
			}
			block, ok := jsonRound(plain(v)).(map[string]any)
			if !ok || !mapKinds[f.Kind] && f.Kind != kindVRate {
				continue
			}
			for at, part := range typedParts(f, block) {
				t.Run(p.name+"/"+f.Key+"."+at, func(t *testing.T) {
					dir := t.TempDir()
					projection, all := filepath.Join(dir, "projection.yaml"), filepath.Join(td, "act464_all.yaml")
					os.Remove(all)
					writeTestFile(t, projection, fmt.Sprintf("valuation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\nscenarios: {interest: %[1]s/interest_scenarios_3.yaml, index: %[1]s/index_scenarios.yaml, run: 1}\nlines_of_business:\n"+
						"  - {name: %[2]s, product: %[3]s, inforce: %[1]s/%[4]s, inforce_layout: %[1]s/inforce/%[5]s.yaml, assumptions: %[1]s/%[6]s, reserve_method: pv_cash_flows}\n", td, p.name, p.product, p.inforce, p.layout, file))
					s := &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}
					writeTestFile(t, all, "format_version: 2\n")
					d, err := s.loadAllLinesDoc(all)
					if err != nil {
						t.Fatal(err)
					}
					q := reqFrom(*d, "")
					q.AllLines, q.Overrides = true, []string{f.Key}
					q.Values[f.Key] = []any{map[string]any{"when": map[string]any{}, "value": part}}
					if d := f.DependsOn; d != nil && !d.Keep { // drawn only with it chosen
						q.Overrides, q.Values[d.Key] = append(q.Overrides, d.Key), d.Values[0]
					}
					hand := map[string]any{}
					if b, ok := besides[f.Key+"."+at]; ok {
						same := part[at]
						if b.part != "" {
							same = map[string]any{b.part: same}
						}
						q.Overrides, q.Values[b.key] = append(q.Overrides, b.key), []any{map[string]any{"when": map[string]any{}, "value": same}}
						putPath(hand, b.key, same)
					}
					if out := apiSaveDoc(t, s, q); out["saved"] != true {
						t.Fatalf("not saved: %v", out["errors"])
					}
					text := string(readFile(t, all))
					own, err := ownMap([]byte(text))
					if err != nil {
						t.Fatal(err)
					}
					wrote, _ := lookup(own, f.Key)
					if got := jsonRound(withoutCleared(plain(wrote))); !sameValue(got, jsonRound(part)) {
						t.Errorf("typed %v, the file holds %v", part, wrote)
					}
					// Opened again, the page shows what was typed; saved so, no byte moves.
					d, err = s.loadAllLinesDoc(all)
					if err != nil {
						t.Fatal(err)
					}
					d.Values = jsonRoundMap(d.Values)
					q = reqFrom(*d, "")
					q.AllLines, q.Overrides, q.Operators = true, d.Overrides, d.Operators
					if out := apiSaveDoc(t, s, q); out["saved"] != true || string(readFile(t, all)) != text {
						t.Errorf("an untouched save: %v\n%s", out["errors"], readFile(t, all))
					}

					putPath(hand, f.Key, []any{map[string]any{"value": over(f, block, part)}})
					writeTestFile(t, filepath.Join(td, "act464_hand.yaml"), "format_version: 2\nextends: "+file+"\n"+mapText2(hand))
					sens := filepath.Join(td, "act464_sens.yaml")
					writeTestFile(t, sens, "sensitivities:\n  - {name: saved, all_lines: act464_all.yaml}\n  - {name: hand, lines: {"+p.name+": act464_hand.yaml}}\n")
					out := filepath.Join(dir, "out")
					if err := runner.Run(context.Background(), runner.Options{Projection: projection, Out: out, Sensitivities: sens, Nonforfeiture: "none", Financials: "none", Workers: 2, Log: io.Discard}); err != nil {
						t.Fatalf("%v\n%s", err, text)
					}
					flows := func(at ...string) map[string]string {
						return map[string]string{"flows": string(readFile(t, filepath.Join(append(append([]string{out}, at...), p.name, "aggregate_cashflows.csv")...)))}
					}
					runs++
					blocks[p.name+" "+f.Key] = true
					if diff := cashFlowDiff(flows("sensitivities", "hand"), flows("sensitivities", "saved")); diff != "" {
						t.Errorf("not the run by hand: %s\n%s", diff, text)
					}
					if cashFlowDiff(flows(), flows("sensitivities", "saved")) != "" {
						moved++
					}
				})
			}
		}
	}
	t.Logf("%d runs of %d blocks, %d moving results", runs, len(blocks), moved)
	if runs < 60 || len(blocks) < 26 || moved < 40 {
		t.Errorf("only %d runs of %d blocks, %d moving results", runs, len(blocks), moved)
	}
}

// mapText2 is a map as YAML, a list or a map inside on one line.
func mapText2(m map[string]any) string {
	var b strings.Builder
	for k, v := range m {
		fmt.Fprintf(&b, "%s: %s\n", k, flow(v))
	}
	return b.String()
}

// What a part typed on every product is written as: what it takes the place
// of cleared, nothing else; a block of rules, a rate read whole and a file
// that gives the block as rules already stay rules.
func TestPartsText(t *testing.T) {
	const crediting = "account_value.crediting"
	one := func(v any) any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }
	type m = map[string]any
	for _, c := range []struct {
		name, key string
		value     any
		raw, want string
	}{
		{"a floor", crediting, one(m{"floor": 0.015}), "", "crediting: {floor: 0.015}\n"},
		{"a declared rate", crediting, one(m{"renewal": m{"rate": 0.04}}), "", "crediting: {renewal: {rate: 0.04, tenor: ~, scalar: ~, spread: ~, earned_rate: ~}, hold_stub: ~}\n"},
		{"a scenario rate", crediting, one(m{"renewal": m{"tenor": "5y", "spread": 0.0}}), "", "crediting: {renewal: {tenor: 5y, spread: 0, rate: ~, scalar: ~, earned_rate: ~}, hold_stub: ~}\n"},
		{"the current rate kept", crediting, one(m{"hold_stub": true}), "", "crediting: {hold_stub: true, renewal: ~}\n"},
		{"a flat improvement", "mortality.improvement", one(m{"rate": 0.01, "type": "static"}), "", "improvement: {rate: 0.01, type: static, scale: ~}\n"},
		{"a loan rate", "policy_loans.charged_rate", one(0.05), "", "charged_rate: {rate: 0.05, tenor: ~, scalar: ~, spread: ~}\n"},
		{"rules", crediting, []any{map[string]any{"when": m{"sex": "male"}, "value": m{"floor": 0.01}}, map[string]any{"when": m{}, "value": m{"floor": 0.02}}}, "", "- "},
		{"over a file's rules", crediting, one(m{"floor": 0.02}), "account_value:\n  crediting:\n    - {value: {floor: 0.015}}\n", "- {value: {floor: 0.02}}\n"},
		{"an improvement's base year", "mortality.improvement", one(m{"base_year": 2016}), "", "improvement: {base_year: 2016}\n"},
		{"a start age", "post_level_term.art_premium_per_1000", one(m{"start_age": 41}), "", "art_premium_per_1000: {start_age: 41}\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, err := emitAllLines(map[string]any{c.key: c.value}, map[string]bool{c.key: true}, nil, t.TempDir(), rulesKept([]byte(c.raw)))
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s", out)
			if !strings.Contains(strings.ReplaceAll(string(out), "null", "~"), c.want) {
				t.Errorf("want %q in\n%s", c.want, out)
			}
		})
	}
}

// The kinds written part by part are blocks of settings the loader names, and
// a rate's page draws a floor where its file takes one.
func TestPartKindsHaveSettings(t *testing.T) {
	seen := map[string]bool{}
	for _, f := range assumptionFields {
		if !mapKinds[f.Kind] && f.Kind != kindVRate {
			continue
		}
		seen[f.Kind] = true
		settings := assumptions.SettingsOf(f.Key)
		if len(settings) == 0 {
			t.Errorf("%s: no settings", f.Key)
		}
		if f.Kind == kindVRate && slices.Contains(settings, "floor") != (f.Floor != nil) {
			t.Errorf("%s: settings %v, a floor on the page %v", f.Key, settings, f.Floor != nil)
		}
		if f.Parts != (partKinds[f.Kind] && f.Kind != kindVRate) {
			t.Errorf("%s: parts %v", f.Key, f.Parts)
		}
	}
	for k := range partKinds {
		if !seen[k] {
			t.Errorf("no field of kind %s", k)
		}
	}
	for k := range blockFilled {
		if !partKinds[k] {
			t.Errorf("%s is filled, and not written in parts", k)
		}
	}
}
