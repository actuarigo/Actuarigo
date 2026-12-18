package yamlx

import (
	"os"
	"path/filepath"
	"testing"
)

// The decimal rule applies to typed and untyped numbers, not identifiers.
func TestLeadingZeroDecimal(t *testing.T) {
	type settings struct {
		N       int            `yaml:"n"`
		F       float64        `yaml:"f"`
		Any     map[string]any `yaml:"untyped"`
		Code    Code           `yaml:"code"`
		Choices map[Code]Code  `yaml:"choices"`
		Octal   int            `yaml:"octal"`
		Text    string         `yaml:"text"`
	}
	p := filepath.Join(t.TempDir(), "base.yaml")
	const src = "n: -010\nf: 010\nuntyped: {decimal: 019, zeros: 000, positive: +020}\ncode: 010\nchoices: {08: 1e3, 010: 010, 10: OCT}\noctal: 0o10\ntext: '010'\n"
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(filepath.Dir(p), "child.yaml")
	if err := os.WriteFile(child, []byte("extends: base.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		load func(*settings) error
	}{
		{"standalone", func(s *settings) error { _, err := Load(p, s); return err }},
		{"inherited", func(s *settings) error { _, _, err := LoadExtends(child, nil, s); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var s settings
			if err := tc.load(&s); err != nil {
				t.Fatal(err)
			}
			if s.N != -10 || s.F != 10 || s.Octal != 8 || s.Code != "010" || s.Text != "010" ||
				s.Choices["08"] != "1e3" || s.Choices["010"] != "010" || s.Choices["10"] != "OCT" {
				t.Errorf("got %+v, want int -10, float 10, octal 8, code 010, text 010 and both exact code choices", s)
			}
			for key, want := range map[string]float64{"decimal": 19, "zeros": 0, "positive": 20} {
				if got, ok := YAMLNumber(s.Any[key]); !ok || got != want {
					t.Errorf("untyped %s = %v (%T), want number %v", key, s.Any[key], s.Any[key], want)
				}
			}
		})
	}
}
