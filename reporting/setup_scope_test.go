package reporting

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSetupScopeShape(t *testing.T) {
	for _, tc := range []struct {
		entities string
		valid    bool
		count    int
	}{{"entities: [re]", true, 1}, {"entities: [re, me]", true, 2}, {"entities: []", true, 0}, {"entities: [re, re]", false, 0}, {"entities: {re: 1}", false, 0}} {
		p := filepath.Join(t.TempDir(), "setup.yaml")
		if err := os.WriteFile(p, []byte("basis: ebs\n"+tc.entities+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
		s, err := LoadSetup(p, "v")
		if (err == nil) != tc.valid {
			t.Fatalf("%s: %v", tc.entities, err)
		}
		if tc.valid && (s.Scope["ebs"].Entities == nil || len(s.Scope["ebs"].Entities) != tc.count) {
			t.Fatalf("shape lost: %#v", s.Scope)
		}
	}
}

func TestSetupTemplateOnlyForAbsentTarget(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new", "setup.yaml")
	setup, err := LoadSetupOrTemplate(path, "v")
	if err != nil || setup.File != path || setup.Periods != DefaultCloses(path, "v") || len(setup.Bases) != 0 || len(setup.Settings) != 0 || setup.HorizonYears != DefaultHorizonYears {
		t.Fatalf("template %+v %v", setup, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("reading template wrote a file", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("extends: absent.yaml\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSetupOrTemplate(path, "v"); err == nil {
		t.Fatal("existing file with missing base replaced by a template")
	}
}
