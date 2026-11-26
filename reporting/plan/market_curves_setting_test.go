package plan

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMarketCurvesSetting(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base.yaml")
	text := "format_version: 1\nregime: curves\nsettings:\n - {name: curve, kind: text, values_from: market.curves}\nsteps:\n - {id: input, kind: snapshot, source: inforce}\n"
	if err := os.WriteFile(base, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(dir, "child", "plan.yaml")
	if err := os.MkdirAll(filepath.Dir(child), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(child, []byte("extends: ../base.yaml\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{base, child} {
		p, err := Load(file)
		if err != nil {
			t.Fatal(err)
		}
		if p.Settings[0].ValuesFrom != "market.curves" {
			t.Fatalf("source rewritten as a path: %q", p.Settings[0].ValuesFrom)
		}
	}
}
