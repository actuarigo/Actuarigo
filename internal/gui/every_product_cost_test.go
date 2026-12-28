package gui

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

func TestEveryProductCostSources(t *testing.T) {
	for _, list := range []string{"expenses", "commissions"} {
		for _, field := range []struct{ key, value, other string }{
			{"from_policy_year", "2", "1"},
			{"to_policy_year", "2", "1"},
			{"rate", "37", "15"},
			{"rate_by_policy_year", "37", "15"},
			{"inflation", "0.08", "0"},
		} {
			for _, source := range []string{"from_table", "from_inforce"} {
				t.Run(list+"/"+field.key+"/"+source, func(t *testing.T) {
					checkEveryCostSource(t, list, field.key, source, field.value, field.other)
				})
			}
		}
	}
}

func checkEveryCostSource(t *testing.T, list, field, source, value, other string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "all.yaml")
	writeTestFile(t, path, "format_version: 2\ndiscount_rate: 0.04\n")
	s := &Server{}
	d := apiGetAllLines(t, s, path)
	key := list + ".items"
	ref := map[string]string{"from_table": "cost.csv", "from_inforce": "cost"}[source]
	mapping := map[string]any{source: ref}
	rule := map[string]any{"when": map[string]any{}, "raw": mapping}
	item := map[string]any{"name": "Probe", "charged_on": "per_policy", field: []any{rule}}
	fixed := ""
	if field != "rate" && field != "rate_by_policy_year" {
		item["rate"] = float64(24)
		fixed = ", rate: 24"
	}
	d.Values[key] = []any{item}
	req := docReq{Kind: docLiability, Path: path, AllLines: true, Values: d.Values, Overrides: append(d.Overrides, key)}
	proposed, _, err := s.emitDoc(req)
	if err != nil {
		t.Fatal(err)
	}
	body := func(value string) string {
		return fmt.Sprintf("format_version: 2\ndiscount_rate: 0.04\n%s:\n  items: [{name: Probe, charged_on: per_policy%s, %s: %s}]\n", list, fixed, field, value)
	}
	control := body("{" + source + ": " + ref + "}")
	want, err := ownMap([]byte(control))
	if err != nil {
		t.Fatal(err)
	}
	got, err := ownMap(proposed)
	if err != nil || !sameValue(got, want) {
		t.Fatalf("proposed (%v):\n%s\nwant:\n%s", err, proposed, control)
	}
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatal(out)
	}
	if saved := readFile(t, path); !bytes.Equal(saved, proposed) {
		t.Fatalf("saved:\n%s", saved)
	}
	again := apiGetAllLines(t, &Server{}, path)
	items, _ := again.Values[key].([]any)
	if len(again.Errors) > 0 || len(items) != 1 {
		t.Fatalf("reopened: %v %v", items, again.Errors)
	}
	reopened, _ := items[0].(map[string]any)
	if !sameValue(rawRulesOnly(reopened[field]), []any{rule}) {
		t.Fatalf("reopened: %v %v", again.Values[key], again.Errors)
	}
	rule["raw"] = map[string]any{source: ref, "unknown_source_key": 1}
	if out := apiSaveDoc(t, s, req); out["saved"] != false || !bytes.Equal(readFile(t, path), proposed) {
		t.Fatalf("invalid source did not roll back: %v", out)
	}
	table := "plan_code,value\nT10," + value + "\n"
	if field == "rate_by_policy_year" {
		table = "plan_code,policy_year,rate\nT10,1," + value + "\nT10,2,18\n"
	}
	writeTestFile(t, filepath.Join(dir, "cost.csv"), table)
	literal := func(v string) string {
		if field == "rate_by_policy_year" {
			if source == "from_table" {
				v += ", 18"
			}
			v = "[" + v + "]"
		}
		return body(v)
	}
	checkCostProjection(t, dir, value, control, literal(value), literal(other))
}

// The same single policy supplies the table key and the in-force attribute.
// Compare with both a line reading the source and one giving its literal
// value. Changing only that literal must move cash flows.
func checkCostProjection(t *testing.T, dir, value, control, literal, other string) {
	t.Helper()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		writeTestFile(t, p, body)
		return p
	}

	write("policy.csv", "id,plan,cost\nP,T10,"+value+"\n")
	write("layout.yaml", `name: Cost source
file: {type: delimited, delimiter: ",", header: true}
attributes:
  cost: {column: cost}
fields:
  id: {column: id}
  plan_code: {column: plan}
  sex: {value: M}
  issue_age: {value: 30}
  issue_date: {value: 2026-01-01}
  face: {value: 100000}
  policy_count: {value: 1}
  premium_mode: {value: monthly}
  pay_years: {value: 10}
  modal_premium: {value: 30}
  coverage_years: {value: 10}
`)
	base, err := filepath.Abs("../../testdata/liability_assumptions_term.yaml")
	if err != nil {
		t.Fatal(err)
	}
	projection := write("projection.yaml", `valuation_date: 2026-01-31
horizon_years: 3
lines_of_business:
  - name: term
    product: term
    inforce: policy.csv
    inforce_layout: layout.yaml
    assumptions: `+base+"\n")
	for name, body := range map[string]string{"line": control, "literal": literal, "other": other} {
		write(name+".yaml", "extends: "+base+"\n"+body)
	}
	sens := write("sensitivities.yaml", `format_version: 2
sensitivities:
  - {name: every, all_lines: all.yaml}
  - {name: line, lines: {term: line.yaml}}
  - {name: literal, lines: {term: literal.yaml}}
  - {name: other, lines: {term: other.yaml}}
`)
	out := filepath.Join(dir, "out")
	opts := runner.Options{Projection: projection, Sensitivities: sens, Out: out,
		PolicySummary: true, Nonforfeiture: "none", Financials: "none"}
	if err := runner.Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"aggregate_cashflows.csv", "policy_summary.csv"} {
		read := func(name string) []byte { return readFile(t, filepath.Join(out, "sensitivities", name, "term", file)) }
		every := read("every")
		for _, name := range []string{"line", "literal"} {
			if !bytes.Equal(every, read(name)) {
				t.Errorf("%s differs from %s", file, name)
			}
		}
		if file == "aggregate_cashflows.csv" && bytes.Equal(every, read("other")) {
			t.Error("changing only the cost input did not move cash flows")
		}
	}
}
