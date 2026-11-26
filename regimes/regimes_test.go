package regimes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestBuiltinNames(t *testing.T) {
	if !Is("ebs") || Is("vm20") || Is("") {
		t.Fatalf("names %v", Names())
	}
	for entry, bare := range map[string]bool{"ebs": true, "x": true, "./ebs": false, "regimes/ebs": false, "..": false, `a\b`: false} {
		if Bare(entry) != bare {
			t.Errorf("Bare(%q) = %v", entry, !bare)
		}
	}
	if err := Unknown("nope"); !strings.Contains(err.Error(), "ebs") {
		t.Fatal(err)
	}
}

// The folder is written once, checked before each use (an altered or
// missing file written again, a stray one removed), and named by its hash.
func TestFolderWrittenAndChecked(t *testing.T) {
	store := t.TempDir()
	dir, err := Folder(store, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := Hash("ebs")
	if dir != filepath.Join(store, BuiltinFolder, hash, "ebs") {
		t.Fatal(dir)
	}
	plan := filepath.Join(dir, "plan.yaml")
	want, err := embedded.ReadFile("ebs/plan.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plan, []byte("altered"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stray.yaml"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "README.md")); err != nil {
		t.Fatal(err)
	}
	if again, err := Folder(store, "ebs"); err != nil || again != dir {
		t.Fatal(again, err)
	}
	got, _ := os.ReadFile(plan)
	if string(got) != string(want) {
		t.Fatal("altered plan not written again")
	}
	if _, err := os.Stat(filepath.Join(dir, "README.md")); err != nil {
		t.Fatal("missing file not written again")
	}
	if _, err := os.Stat(filepath.Join(dir, "stray.yaml")); !os.IsNotExist(err) {
		t.Fatal("stray file kept")
	}
	if name, d, ok := In(filepath.Join(dir, "plan.yaml")); !ok || name != "ebs" || d != dir {
		t.Fatal(name, d, ok)
	}
	if _, _, ok := In(filepath.Join(store, "ebs", "plan.yaml")); ok {
		t.Fatal("a folder outside builtin/<hash>/ read as a built-in")
	}
	if _, err := Folder(store, "nope"); err == nil {
		t.Fatal("unknown built-in accepted")
	}
}

// The built-in's file settings are the setup's path keys (kickback 1).
func TestFileSettingKeys(t *testing.T) {
	keys := strings.Join(FileSettingKeys(), " ")
	for _, want := range []string{"settings.sba_asset_rules", "settings.sba_asset_rules.blocks.*"} {
		if !strings.Contains(keys, want) {
			t.Errorf("%s not in %s", want, keys)
		}
	}
	if strings.Contains(keys, "lapse_shock_up") {
		t.Errorf("a rate setting read as a path: %s", keys)
	}
}

// A second embed (the test hook) is a different folder; the first stays.
func TestSwapIsAnotherFolder(t *testing.T) {
	store := t.TempDir()
	first, err := Folder(store, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	restore := Swap(fstest.MapFS{"ebs/plan.yaml": {Data: []byte("# changed\n")}})
	second, err := Folder(store, "ebs")
	restore()
	if err != nil || second == first {
		t.Fatal(first, second, err)
	}
	if _, err := os.Stat(filepath.Join(first, "plan.yaml")); err != nil {
		t.Fatal(err)
	}
}
