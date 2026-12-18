//go:build audit

package yamlx

import (
	"os"
	"path/filepath"
	"testing"
)

// yamlx-01: a fraction at a whole-number key is truncated by the decoder
// with no error: in Load, through an extends chain, in a list of whole
// numbers, and when an operator ({times: 1.1}) resolves a whole-number key
// to a fraction.
func TestAuditFractionIntoInt(t *testing.T) {
	type S struct {
		N  int   `yaml:"n"`
		P  *int  `yaml:"p"`
		NS []int `yaml:"ns"`
	}
	dir := t.TempDir()
	for _, src := range []string{"n: 30.5\n", "n: 30.9\n", "p: 2.7\n", "ns: [30.5, 40.9]\n"} {
		p := filepath.Join(dir, "a.yaml")
		os.WriteFile(p, []byte(src), 0o644)
		var s S
		if _, err := Load(p, &s); err == nil {
			t.Errorf("Load %q: no error; n=%d p=%v ns=%v", src, s.N, deref(s.P), s.NS)
		}
		os.WriteFile(filepath.Join(dir, "base.yaml"), []byte("{}\n"), 0o644)
		c := filepath.Join(dir, "c.yaml")
		os.WriteFile(c, []byte("extends: base.yaml\n"+src), 0o644)
		var s2 S
		if _, _, err := LoadExtends(c, nil, &s2); err == nil {
			t.Errorf("LoadExtends %q: no error; n=%d p=%v ns=%v", src, s2.N, deref(s2.P), s2.NS)
		}
	}
	// An operator over a whole number.
	os.WriteFile(filepath.Join(dir, "base.yaml"), []byte("n: 12\n"), 0o644)
	c := filepath.Join(dir, "op.yaml")
	os.WriteFile(c, []byte("extends: base.yaml\nn: {times: 1.1}\n"), 0o644)
	var s S
	ld, err := LoadWith(c, Options{Operators: true}, &s)
	if err == nil {
		t.Errorf("n: 12 then {times: 1.1}: no error; n=%d (operators: %v)", s.N, ld.Operators)
	}
}

func deref(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}
