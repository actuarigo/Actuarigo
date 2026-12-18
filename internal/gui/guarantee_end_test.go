package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// sgEndModel is a model with the ULSG test line, its in-force file with a
// column SG_END (the attribute sg_end) holding cells (one per record), its
// assumptions the ULSG test basis (product.yaml) and a sensitivity
// "ends" of the line (sens/ulsg.yaml, extending it). It returns the
// server and the folder.
func sgEndModel(t *testing.T, cells []string) (*Server, string) {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(td, "modelpoints_ulsg.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(cells) != len(rows)-1 {
		t.Fatalf("%d cells for %d records", len(cells), len(rows)-1)
	}
	rows[0] += ",SG_END"
	for i := range cells {
		rows[i+1] += "," + cells[i]
	}
	os.WriteFile(filepath.Join(dir, "inforce.csv"), []byte(strings.Join(rows, "\n")+"\n"), 0o644)
	lay, _ := os.ReadFile(filepath.Join(td, "inforce/actuarigo_ulsg.yaml"))
	os.WriteFile(filepath.Join(dir, "layout.yaml"), append(lay, []byte("\nattributes:\n  sg_end: {column: SG_END, kind: number}\n")...), 0o644)
	basis, _ := os.ReadFile(filepath.Join(td, "liability_assumptions_ulsg.yaml"))
	text := strings.ReplaceAll(string(basis), "../tables/", filepath.Join(td, "../tables")+"/")
	for _, f := range []string{"ul_coi_select_ultimate.csv", "ul_sc_per_1000.csv", "ulsg_coi.csv", "ulsg_min_prem.csv"} {
		text = strings.ReplaceAll(text, " "+f, " "+filepath.Join(td, f))
	}
	os.WriteFile(filepath.Join(dir, "product.yaml"), []byte(text), 0o644)
	os.WriteFile(filepath.Join(dir, "ends.csv"), []byte("sex,value\nM,92\nF,90\n"), 0o644)
	os.MkdirAll(filepath.Join(dir, "sens"), 0o755)
	os.WriteFile(filepath.Join(dir, "sens", "ulsg.yaml"), []byte("format_version: 2\n\nextends: ../product.yaml\nbasis_name: ends\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "sens", "ends.csv"), []byte("sex,value\nM,92\nF,90\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "sensitivities.yaml"), []byte("sensitivities:\n  - name: ends\n    lines:\n      ulsg: sens/ulsg.yaml\n"), 0o644)
	proj := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nscenarios: {interest: " + filepath.Join(td, "interest_scenarios_3.yaml") + ", run: 1}\n" +
		"lines_of_business:\n  - name: ulsg\n    product: ul\n    inforce: inforce.csv\n    inforce_layout: layout.yaml\n    assumptions: product.yaml\n    reserve_method: account_value\n"
	os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644)
	run := filepath.Join(dir, "run.yaml")
	if err := runner.SaveRunFile(run, runner.RunFile{Projection: "projection.yaml", Out: "out", Sensitivities: "sensitivities.yaml"}); err != nil {
		t.Fatal(err)
	}
	return &Server{prefs: prefs{RunFile: run}}, dir
}

// sgCells are the 16 records' cells: x, blank at the places given.
func sgCells(x string, blank ...int) []string {
	out := make([]string, 16)
	for i := range out {
		out[i] = x
	}
	for _, i := range blank {
		out[i] = ""
	}
	return out
}

// withNLG is the page's values with the nlg guarantee's end set (key
// to_age or to_policy_year; v the page's value, nil to clear it).
func withNLG(t *testing.T, values map[string]any, key string, v any) map[string]any {
	t.Helper()
	var out map[string]any
	raw, _ := json.Marshal(values)
	json.Unmarshal(raw, &out)
	list, _ := out[sgListKey(ulPrefix)].([]any)
	for _, it := range list {
		m := it.(map[string]any)
		if m["name"] != "nlg" {
			continue
		}
		delete(m, "to_age")
		delete(m, "to_policy_year")
		delete(m, "lifetime")
		if v != nil {
			m[key] = v
		}
		return out
	}
	t.Fatal("no guarantee nlg on the page")
	return nil
}

// sgPageRead is a value read per policy as the page holds it.
func sgPageRead(raw map[string]any) []any {
	return []any{map[string]any{"when": map[string]any{}, "value": nil, "raw": raw}}
}

// sgBlockValues are the block's values by key from a document's values.
func sgBlockValues(values map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range []string{sgListKey(ulPrefix), ulPrefix + "test_frequency", ulPrefix + "zero_av_charges", ulPrefix + "deficit_interest_rate", sgLapseByYearKey, sgLapseScalarKey} {
		out[k] = values[k]
	}
	return out
}

// The block's read-back on the line's records says once, with the count,
// the policies a To age read from a column gives none (decision 2); a
// read-back with no line says what such a policy has.
func TestGuaranteeEndReadBackCount(t *testing.T) {
	s, dir := sgEndModel(t, sgCells("92", 3, 7))
	path := filepath.Join(dir, "product.yaml")
	d := apiGetDoc(t, s, docLiability, path, "ul")
	values := withNLG(t, d.Values, "to_age", sgPageRead(map[string]any{"from_inforce": "sg_end"}))
	req := describeRequest{Product: "ul", Key: sgBlockKey(ulPrefix), Value: sgBlockValues(values), Path: path, Line: "ulsg"}
	got := s.describeGuaranteesOnLine(req)
	const want = "No guarantee nlg for 2 of 16 policies, whose To age is a blank cell, matches no rule, has no table row or is 0."
	if len(got.Errors) > 0 || strings.Count(got.Text, want) != 1 || strings.Count(got.Text, "No guarantee") != 1 {
		t.Errorf("read-back on the line:\n%s\n%v\nwant once: %s", got.Text, got.Errors, want)
	}
	if !strings.Contains(got.Text, "nlg (Shadow account · to age from column sg_end") {
		t.Errorf("the summary does not name the column: %s", got.Text)
	}
	req.Line = ""
	plain, err := describeValue(req)
	if err != nil || !strings.Contains(plain.Text, "No guarantee nlg for a policy whose To age is a blank cell, matches no rule, has no table row or is 0.") {
		t.Errorf("read-back with no line: %v\n%s", err, plain.Text)
	}
	// Every cell given: nothing to say.
	s, dir = sgEndModel(t, sgCells("92"))
	req.Line, req.Path = "ulsg", filepath.Join(dir, "product.yaml")
	if got := s.describeGuaranteesOnLine(req); strings.Contains(got.Text, "No guarantee") {
		t.Errorf("every policy has an end, yet: %s", got.Text)
	}
}

// A To age or Policy years that is not a whole number, from an in-force
// column, a column's fallback, a table, a rule, or typed, on the product
// and in the sensitivity, is said by Save and check naming the field (its
// label on the page) and the source in plain words (decision 4); the run
// on a file holding it stops with the same sentence. Neither names an
// engine key.
func TestGuaranteeEndNotWholeSaveAndRun(t *testing.T) {
	cells := sgCells("92")
	cells[2] = "92.5"
	s, dir := sgEndModel(t, cells)
	os.WriteFile(filepath.Join(dir, "half.csv"), []byte("sex,value\nM,92.5\nF,90\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "sens", "half.csv"), []byte("sex,value\nM,92.5\nF,90\n"), 0o644)
	keys := []string{"to_age", "to_policy_year", "secondary_guarantees", "universal_life", "from_inforce", "from_table", "default"}
	noKeys := func(name, msg string) {
		for _, k := range keys {
			if strings.Contains(msg, k) {
				t.Errorf("%s: the message names the key %s: %s", name, k, msg)
			}
		}
	}
	type source struct {
		name  string
		value any
		file  string // the source in the file
		words string
	}
	for _, key := range []string{"to_age", "to_policy_year"} {
		field := map[string]string{"to_age": "To age", "to_policy_year": "Policy years"}[key] + " of secondary guarantee nlg: "
		for _, c := range []source{
			{"column", sgPageRead(map[string]any{"from_inforce": "sg_end"}), "{from_inforce: sg_end}", "the in-force column sg_end gives 92.5, not a whole number"},
			{"fallback", sgPageRead(map[string]any{"from_inforce": "sg_end", "default": 92.5}), "{from_inforce: sg_end, default: 92.5}", "the fallback, 92.5, is not a whole number"},
			{"table", sgPageRead(map[string]any{"from_table": "half.csv"}), "{from_table: half.csv}", "the table half.csv gives 92.5, not a whole number"},
			{"rule", []any{map[string]any{"when": map[string]any{"sex": "male"}, "value": 1.5}, map[string]any{"when": map[string]any{}, "value": 90.0}}, "[{sex: male, value: 1.5}, {value: 90}]", "a Varies by… rule gives 1.5, not a whole number"},
			{"typed", []any{map[string]any{"when": map[string]any{}, "value": 92.5}}, "92.5", "the value typed, 92.5, is not a whole number"},
		} {
			for _, place := range []string{"product.yaml", "sens/ulsg.yaml"} {
				name := key + " " + c.name + " " + place
				path := filepath.Join(dir, place)
				before, _ := os.ReadFile(path)
				d := apiGetDoc(t, s, docLiability, path, "ul")
				req := reqFrom(d, "ul")
				req.Values, req.Line = withNLG(t, d.Values, key, c.value), "ulsg"
				if req.Extends != "" {
					req.Overrides = append(append([]string{}, req.Overrides...), sgListKey(ulPrefix))
				}
				out := apiSaveDoc(t, s, req)
				msgs, _ := json.Marshal(out["errors"])
				if out["ok"] != false || !strings.Contains(string(msgs), field+c.words) {
					t.Errorf("%s: ok %v, errors %s; want %q", name, out["ok"], msgs, field+c.words)
				}
				noKeys(name+" (Save and check)", string(msgs))
				os.WriteFile(path, before, 0o644)
			}
			// The run on the product's file holding the source stops with the
			// same sentence, as the engine gives it and in the page's words.
			path := filepath.Join(dir, "product.yaml")
			before, _ := os.ReadFile(path)
			const typed = "    - name: nlg\n      kind: shadow_account\n      to_age: 100\n"
			text := strings.Replace(string(before), typed, "    - name: nlg\n      kind: shadow_account\n      "+key+": "+c.file+"\n", 1)
			if text == string(before) {
				t.Fatal("the product's nlg guarantee is not as the test expects")
			}
			os.WriteFile(path, []byte(text), 0o644)
			err := runner.Run(context.Background(), runner.Options{Projection: filepath.Join(dir, "projection.yaml"), Nonforfeiture: "none", Financials: "none", Out: filepath.Join(dir, "out")})
			if err == nil || !strings.Contains(err.Error(), field+c.words) || !strings.Contains(uiErr(err), field+c.words) {
				t.Errorf("%s: the run: %v\nin the page's words: %v", key+" "+c.name, err, err != nil && strings.Contains(uiErr(err), field+c.words))
			} else {
				noKeys(key+" "+c.name+" (the run)", err.Error())
				noKeys(key+" "+c.name+" (the run, the page's words)", uiErr(err))
			}
			os.WriteFile(path, before, 0o644)
		}
	}
	// A typed whole number saves.
	path := filepath.Join(dir, "product.yaml")
	d := apiGetDoc(t, s, docLiability, path, "ul")
	req := reqFrom(d, "ul")
	req.Values, req.Line = withNLG(t, d.Values, "to_age", []any{map[string]any{"when": map[string]any{}, "value": 92.0}}), "ulsg"
	if out := apiSaveDoc(t, s, req); out["saved"] != true || out["ok"] != true {
		t.Errorf("to age 92 typed: %v", out)
	}
}

// Each source of To age and Policy years (an in-force column, with and
// without a fallback, a table, three rules, five rules), on the product
// and in the sensitivity, saves, reopens as chosen, and putting the
// original back leaves the file byte for byte as it was on disk (done
// means e): the product's hand-written guarantees too, since a save
// writes only the item's field that changed.
func TestGuaranteeEndSaveReopenRestore(t *testing.T) {
	s, dir := sgEndModel(t, sgCells("92", 3))
	rule := func(when map[string]any, v float64) map[string]any {
		return map[string]any{"when": when, "value": v}
	}
	three := func(n float64) []any {
		return []any{rule(map[string]any{"sex": "male"}, n), rule(map[string]any{"sex": "female", "plan": []any{"UL1"}}, n-2), rule(map[string]any{}, n-4)}
	}
	five := func(n float64) []any {
		return []any{rule(map[string]any{"sex": "female", "uw_class": []any{"preferred"}}, n), rule(map[string]any{"sex": "female"}, n-1),
			rule(map[string]any{"plan": []any{"UL1"}, "issue_age": []any{0.0, 49.0}}, n-2), rule(map[string]any{"plan": []any{"UL1"}}, n-3), rule(map[string]any{}, n-4)}
	}
	for _, place := range []string{"product.yaml", "sens/ulsg.yaml"} {
		path := filepath.Join(dir, place)
		before, _ := os.ReadFile(path)
		d := apiGetDoc(t, s, docLiability, path, "ul")
		orig := reqFrom(d, "ul")
		orig.Line = "ulsg"
		for _, key := range []string{"to_age", "to_policy_year"} {
			n := 92.0
			if key == "to_policy_year" {
				n = 25
			}
			for _, c := range []struct {
				name string
				v    any
			}{
				{"column", sgPageRead(map[string]any{"from_inforce": "sg_end"})},
				{"column with fallback", sgPageRead(map[string]any{"from_inforce": "sg_end", "default": n})},
				{"table", sgPageRead(map[string]any{"from_table": "ends.csv"})},
				{"three rules", three(n)},
				{"five rules", five(n)},
			} {
				req := reqFrom(d, "ul")
				req.Line = "ulsg"
				req.Values = withNLG(t, d.Values, key, c.v)
				if req.Extends != "" {
					req.Overrides = append(append([]string{}, req.Overrides...), sgListKey(ulPrefix))
				}
				if out := apiSaveDoc(t, s, req); out["saved"] != true || out["ok"] != true {
					t.Errorf("%s %s %s: %v", place, key, c.name, out)
					continue
				}
				again := apiGetDoc(t, s, docLiability, path, "ul")
				if got := nlgOf(t, again.Values)[key]; !reflect.DeepEqual(jsonRound(got), jsonRound(c.v)) {
					t.Errorf("%s %s %s reopens as %v, want %v", place, key, c.name, got, c.v)
				}
				if out := apiSaveDoc(t, s, orig); out["saved"] != true {
					t.Fatalf("%s: putting the original back: %v", place, out)
				}
				if after, _ := os.ReadFile(path); !bytes.Equal(after, before) {
					t.Errorf("%s %s %s: the original put back is not the file as it was:\n%s\nwas:\n%s", place, key, c.name, after, before)
				}
			}
		}
	}
}

// nlgOf is the nlg guarantee of a document's page values.
func nlgOf(t *testing.T, values map[string]any) map[string]any {
	t.Helper()
	list, _ := values[sgListKey(ulPrefix)].([]any)
	for _, it := range list {
		if m, _ := it.(map[string]any); m["name"] == "nlg" {
			return m
		}
	}
	t.Fatal("no guarantee nlg")
	return nil
}
