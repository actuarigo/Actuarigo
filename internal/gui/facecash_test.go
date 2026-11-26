package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// rules is a value for every policy as the page holds it.
func rules(v any) []any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }

// The face amount over time's read-back, built through the loader.
func TestDescribeDeathBenefit(t *testing.T) {
	growth := map[string]any{"face_growth": map[string]any{"basis": "simple", "step": "annual", "to_policy_year": 10.0, "max_multiple": 1.5}}
	for _, c := range []struct {
		name  string
		value any
		want  string
	}{
		{"blank", nil, faceDefaultWords},
		{"no rules", []any{}, faceDefaultWords},
		{"level", rules(map[string]any{"face_by_policy_year": []any{1.0}}), "Face is level: the face at issue for the life of the policy."},
		{"growth", rules(growth), "Face grows at each policy's own rate, simple, at each anniversary, through policy year 10, never above 1.5 times the face at issue."},
		{"growth, defaults", rules(map[string]any{"face_growth": map[string]any{}}), "Face grows at each policy's own rate, compound, monthly."},
		{"schedule", rules(map[string]any{"face_by_policy_year": []any{1.0, 1.0, 1.0, 0.9, 0.8}}),
			"Face is set by policy year as a multiple of the face at issue: 1 in policy years 1 to 3, 0.9 in year 4, then 0.8."},
		{"two rules", []any{
			map[string]any{"when": map[string]any{"plan": "T10"}, "value": map[string]any{"face_by_policy_year": []any{1.0}}},
			map[string]any{"when": map[string]any{}, "value": growth}},
			"For plan T10: face is level: the face at issue for the life of the policy. Every other policy: face grows at each policy's own rate, simple, at each anniversary, through policy year 10, never above 1.5 times the face at issue."},
	} {
		d, err := describeValue(describeRequest{Product: "term", Key: "death_benefit", Value: c.value})
		if err != nil || len(d.Errors) > 0 || d.Text != c.want {
			t.Errorf("%s: %q %+v %v, want %q", c.name, d.Text, d.Errors, err, c.want)
		}
	}
	d, _ := describeValue(describeRequest{Product: "term", Key: "death_benefit", Value: rules(map[string]any{"face_growth": map[string]any{"max_multiple": -1.0}})})
	if d.Text != "" || len(d.Errors) != 1 || d.Errors[0].Key != "face_growth" || !strings.Contains(d.Errors[0].Message, "max_multiple") {
		t.Errorf("a negative cap: %+v", d)
	}
}

// The cash value paid on lapse's read-back, built through the loader.
func TestDescribeCashValues(t *testing.T) {
	nf := map[string]any{"nonforfeiture_minimum": map[string]any{}}
	grading := map[string]any{"pct_of_face": map[string]any{"by_policy_year": []any{0.0, 0.02, 0.05, 0.08}, "interpolate": true}}
	for _, c := range []struct {
		name  string
		value any
		want  string
	}{
		{"blank", nil, cashDefaultWords},
		{"none", rules(map[string]any{"pct_of_face": map[string]any{"by_policy_year": []any{0.0}}}), "A lapsing policy is paid nothing."},
		{"minimum", rules(nf), "A lapsing policy is paid the nonforfeiture minimum."},
		{"held", rules(map[string]any{"pct_of_face": map[string]any{"by_policy_year": []any{0.0, 0.02, 0.02, 0.05}}}),
			"A lapsing policy is paid a share of face of 0% in policy year 1, 2% in years 2 to 3, then 5%."},
		{"greater of", rules(map[string]any{"greatest_of": []any{nf, grading}}),
			"A lapsing policy is paid the greater of the nonforfeiture minimum and a share of face growing monthly to 2% at the end of year 2, 5% at the end of year 3, then 8%."},
		{"nested", rules(map[string]any{"least_of": []any{nf, map[string]any{"greatest_of": []any{nf, grading}}}}),
			"A lapsing policy is paid the lesser of the nonforfeiture minimum and the greater of the nonforfeiture minimum and a share of face growing monthly to 2% at the end of year 2, 5% at the end of year 3, then 8%."},
	} {
		d, err := describeValue(describeRequest{Product: "whole_life", Key: "cash_values", Value: c.value})
		if err != nil || len(d.Errors) > 0 || d.Text != c.want {
			t.Errorf("%s: %q %+v %v, want %q", c.name, d.Text, d.Errors, err, c.want)
		}
	}
	d, _ := describeValue(describeRequest{Product: "whole_life", Key: "cash_values", Value: rules(map[string]any{"greatest_of": []any{}})})
	if d.Text != "" || len(d.Errors) == 0 || d.Errors[0].Key != "greatest_of" {
		t.Errorf("a greatest of with no parts: %+v", d)
	}
}

// Each value shape the face amount and cash value widgets write is saved,
// loads, and reads back to the page as written.
func TestFaceCashValueShapesRoundTrip(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	tables, _ := filepath.Abs("../../tables")
	src := strings.ReplaceAll(string(raw), "../tables/", filepath.ToSlash(tables)+"/")
	nf := map[string]any{"nonforfeiture_minimum": map[string]any{}}
	share := map[string]any{"pct_of_face": map[string]any{"by_policy_year": []any{0.0, 0.02, 0.05}, "interpolate": true}}
	for _, c := range []struct {
		key   string
		value map[string]any
		want  string
	}{
		{"death_benefit", map[string]any{"face_by_policy_year": []any{1.0}}, "death_benefit: {face_by_policy_year: [1]}"},
		{"death_benefit", map[string]any{"face_growth": map[string]any{}}, "death_benefit: {face_growth: {}}"},
		{"death_benefit", map[string]any{"face_growth": map[string]any{"step": "annual", "max_multiple": 2.0}}, "death_benefit: {face_growth: {step: annual, max_multiple: 2}}"},
		{"death_benefit", map[string]any{"face_by_policy_year": []any{1.0, 0.9, 0.8}}, "death_benefit: {face_by_policy_year: [1, 0.9, 0.8]}"},
		{"cash_values", map[string]any{"pct_of_face": map[string]any{"by_policy_year": []any{0.0}}}, "cash_values: {pct_of_face: {by_policy_year: [0]}}"},
		{"cash_values", nf, "cash_values: {nonforfeiture_minimum: {}}"},
		{"cash_values", share, "cash_values: {pct_of_face: {by_policy_year: [0, 0.02, 0.05], interpolate: true}}"},
		{"cash_values", map[string]any{"greatest_of": []any{nf, share}}, "cash_values: {greatest_of: [{nonforfeiture_minimum: {}}, {pct_of_face: {by_policy_year: [0, 0.02, 0.05], interpolate: true}}]}"},
		{"cash_values", map[string]any{"least_of": []any{share, map[string]any{"greatest_of": []any{nf, share}}}},
			"cash_values: {least_of: [{pct_of_face: {by_policy_year: [0, 0.02, 0.05], interpolate: true}}, {greatest_of: [{nonforfeiture_minimum: {}}, {pct_of_face: {by_policy_year: [0, 0.02, 0.05], interpolate: true}}]}]}"},
	} {
		values, err := parseAssumptions([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		values = viaJSON(t, values)
		values[c.key] = rules(c.value)
		dir := t.TempDir()
		text, err := emitAssumptions(values, dir)
		if err != nil {
			t.Fatalf("%s: %v", c.want, err)
		}
		if !strings.Contains(string(text), "\n"+c.want+"\n") {
			t.Errorf("want %q in\n%s", c.want, text)
			continue
		}
		p := filepath.Join(dir, "out.yaml")
		os.WriteFile(p, text, 0o644)
		if _, err := assumptions.LoadBasis(p); err != nil {
			t.Errorf("%s: %v", c.want, err)
		}
		back, err := parseAssumptions(text)
		if err != nil {
			t.Fatal(err)
		}
		got := viaJSON(t, back)[c.key]
		if !reflect.DeepEqual(got, rules(c.value)) {
			gb, _ := json.Marshal(got)
			wb, _ := json.Marshal(rules(c.value))
			t.Errorf("%s: read back %s, want %s", c.want, gb, wb)
		}
	}
}
