package gui

import (
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func TestProbeYamlString(t *testing.T) {
	type S struct {
		K string `yaml:"k"`
	}
	for _, s := range []string{"", "inf", "nan", "trailing ", `an 'apostrophe' and a "quote"`, "010", "1.10", "1.0", "1e3", "0x1F", "0o17", "1_000", ".5", ".inf", "true", "yes", "on", "off", "y", "n", "~", "null", "NaN", "-.inf", "+1", "1:20", "2026-01-01", "a#b", "a: b", "#x", "@x", "`x", "!x", "&x", "*x", "%x", "-", "? x", "[x]", "{x}", "x,y", "Plan A", " x", "0b101", "1e", "12345678901234567890", "-0", "00", "0.", "1."} {
		y := yamlString(s)
		raw := []byte("k: " + y + "\n")
		var v S
		_, err := yamlx.Parse(raw, "a.yaml", &v)
		if err != nil || v.K != s {
			t.Errorf("yamlString(%q) = %s -> %q err=%v", s, y, v.K, err)
		}
		var untyped map[string]any
		if _, err := yamlx.Parse(raw, "a.yaml", &untyped); err != nil || untyped["k"] != s {
			t.Errorf("yamlString(%q) = %s -> %#v err=%v", s, y, untyped["k"], err)
		}
	}
}
