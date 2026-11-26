package gui

import (
	"errors"
	"reflect"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// premium.mode (UI01_4e) reads and saves through the form as the loader
// reads it: left out (each record's premium_mode), one mode for every
// policy, and varied by an in-force attribute.
func TestPremiumModeRoundTrip(t *testing.T) {
	f, _ := fieldByKey(premiumModeKey)
	for _, c := range []struct {
		name, mode string
		want       []string
	}{
		{"absent", "", []string{""}},
		{"one", "  mode: monthly\n", []string{"monthly"}},
		{"varied", "  mode:\n    - {mode_code: M, value: monthly}\n    - {value: annual}\n", []string{"monthly", "annual"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			values, err := parseAssumptions([]byte("format_version: 2\npremium:\n  type: fixed_amount\n" + c.mode))
			if err != nil {
				t.Fatal(err)
			}
			v := viaJSON(t, values)[premiumModeKey]
			text := ""
			if v != nil {
				s, err := emitField(f, v, "", "")
				if err != nil && !errors.Is(err, errOmit) {
					t.Fatal(err)
				}
				if err == nil {
					text = "mode:" + s + "\n"
				}
			}
			if c.mode == "" && text != "" {
				t.Errorf("absent mode written: %q", text)
			}
			p, err := assumptions.ReadPremium([]byte("type: fixed_amount\n" + text))
			if err != nil {
				t.Fatalf("%v\n%s", err, text)
			}
			if m := p.Mode.Values(); !reflect.DeepEqual(m, c.want) {
				t.Errorf("modes %v, want %v\n%s", m, c.want, text)
			}
		})
	}
}
