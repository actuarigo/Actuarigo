package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// refundThenShare is SPEC_L2's premium refund then share of face.
var refundThenShare = map[string]any{"periods": []any{
	map[string]any{"to_month": 6.0, "face_share": 1.0, "premiums_multiple": 1.1, "pays": "lesser"},
	map[string]any{"to_month": 12.0, "face_share": 0.35, "premiums_multiple": 1.0},
	map[string]any{"to_month": 24.0, "face_share": 0.75, "premiums_multiple": 1.0},
}}

// The limited death benefit's read-back, built through the loader.
func TestDescribeLimitedDeathBenefit(t *testing.T) {
	for _, c := range []struct {
		name  string
		value any
		want  string
	}{
		{"blank", nil, limitedNoneWords},
		{"none", rules("none"), limitedNoneWords},
		{"refund then share", rules(refundThenShare),
			"In policy months 1 to 6 a death pays the lesser of 1.1 times the premiums paid and 100% of the face; in months 7 to 12, the greater of the premiums paid and 35% of the face; in months 13 to 24, the greater of the premiums paid and 75% of the face. From month 25, the full face."},
		{"open, at issue, accidental", rules(map[string]any{"face": "initial", "accidental_deaths": "full_face", "periods": []any{map[string]any{"face_share": 1.0, "premiums_multiple": 1.0}}}),
			"From issue a death pays the greater of the premiums paid and 100% of the face at issue. Accidental deaths are paid the full face while the benefit is limited."},
		{"by plan", []any{
			map[string]any{"when": map[string]any{"plan": []any{"GI5"}}, "value": map[string]any{"periods": []any{map[string]any{"to_month": 1.0, "face_share": 0.033}, map[string]any{"to_month": 2.0, "face_share": 0.066}}}},
			map[string]any{"when": map[string]any{}, "value": "none"}},
			"For plan GI5: in policy month 1 a death pays 3.3% of the face; in month 2, 6.6% of the face. From month 3, the full face. Every other policy: a death pays the full face from issue."},
	} {
		d, err := describeValue(describeRequest{Product: projection.ProductPreneed, Key: limitedKey, Value: c.value})
		if err != nil || len(d.Errors) > 0 || d.Text != c.want {
			t.Errorf("%s: %q %+v %v,\nwant %q", c.name, d.Text, d.Errors, err, c.want)
		}
	}
	d, _ := describeValue(describeRequest{Product: projection.ProductPreneed, Key: limitedKey,
		Value: rules(map[string]any{"periods": []any{map[string]any{"to_month": 6.0, "face_share": 0.5, "pays": "lesser"}}})})
	if d.Text != "" || len(d.Errors) != 1 || d.Errors[0].Key != "periods" {
		t.Errorf("lesser with no multiple: %+v", d)
	}
}

// Each value shape the limited death benefit and the accidental share
// widgets write is saved as SPEC_L2 writes it, loads, and reads back to the
// page as written.
func TestLimitedDeathBenefitShapesRoundTrip(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	tables, _ := filepath.Abs("../../tables")
	src := strings.ReplaceAll(string(raw), "../tables/", filepath.ToSlash(tables)+"/")
	bands := []any{map[string]any{"to_age": 64.0, "share": 0.1}, map[string]any{"share": 0.04}}
	accidental := map[string]any{"accidental_deaths": "full_face", "periods": []any{map[string]any{"to_month": 24.0, "face_share": 0.5}}}
	for _, c := range []struct {
		values map[string]any
		want   []string
	}{
		{map[string]any{limitedKey: rules("none")}, []string{"limited_death_benefit: none"}},
		{map[string]any{limitedKey: rules(refundThenShare)},
			[]string{"limited_death_benefit: {periods: [{to_month: 6, face_share: 1, premiums_multiple: 1.1, pays: lesser}, {to_month: 12, face_share: 0.35, premiums_multiple: 1}, {to_month: 24, face_share: 0.75, premiums_multiple: 1}]}"}},
		{map[string]any{limitedKey: []any{
			map[string]any{"when": map[string]any{"plan": []any{"GI10"}}, "value": refundThenShare},
			map[string]any{"when": map[string]any{}, "value": "none"}}},
			[]string{"limited_death_benefit:\n  - {plan: GI10, value: {periods: [{to_month: 6, face_share: 1, premiums_multiple: 1.1, pays: lesser}, {to_month: 12, face_share: 0.35, premiums_multiple: 1}, {to_month: 24, face_share: 0.75, premiums_multiple: 1}]}}\n  - {value: none}"}},
		{map[string]any{limitedKey: rules(map[string]any{"face": "initial", "periods": []any{map[string]any{"face_share": 1.0, "premiums_multiple": 1.0}}})},
			[]string{"limited_death_benefit: {face: initial, periods: [{face_share: 1, premiums_multiple: 1}]}"}},
		{map[string]any{limitedKey: rules(accidental), accidentalKey: rules(bands)},
			[]string{"limited_death_benefit: {accidental_deaths: full_face, periods: [{to_month: 24, face_share: 0.5}]}",
				"accidental_death_share: [{to_age: 64, share: 0.1}, {share: 0.04}]"}},
	} {
		values, err := parseAssumptions([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		values = viaJSON(t, values)
		for k, v := range c.values {
			values[k] = v
		}
		dir := t.TempDir()
		text, err := emitAssumptions(values, dir)
		if err != nil {
			t.Fatalf("%s: %v", c.want, err)
		}
		for _, w := range c.want {
			if !strings.Contains(string(text), "\n"+w+"\n") {
				t.Errorf("want %q in\n%s", w, text)
			}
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
		got := viaJSON(t, back)
		for k, v := range c.values {
			if !reflect.DeepEqual(got[k], viaJSON(t, map[string]any{k: v})[k]) {
				gb, _ := json.Marshal(got[k])
				wb, _ := json.Marshal(v)
				t.Errorf("%s: read back %s, want %s", k, gb, wb)
			}
		}
	}
}
