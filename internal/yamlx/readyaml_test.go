package yamlx

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every shipped YAML file is within the size and depth limits.
func TestShippedYAMLWithinLimits(t *testing.T) {
	n := 0
	for _, root := range []string{"../../testdata", "../../examples"} {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".yaml") {
				return err
			}
			n++
			if _, err := ReadYAML(p); err != nil {
				t.Error(err)
			}
			return nil
		})
	}
	if n < 100 {
		t.Fatalf("read %d YAML files: the walk is not finding the fixtures", n)
	}
}

func TestCheckDepth(t *testing.T) {
	ok := "a:\n  b:\n    - c: 1\n      d: [1, {e: [2]}]\n  f: \"[[[[\" # [[[[\n"
	if err := checkDepth([]byte(ok), "f.yaml"); err != nil {
		t.Error(err)
	}
	var block strings.Builder
	for i := range 70 {
		block.WriteString(strings.Repeat(" ", i) + "k:\n")
	}
	for name, text := range map[string]string{
		"flow":   "a: " + strings.Repeat("[", 70) + strings.Repeat("]", 70) + "\n",
		"block":  block.String(),
		"dashes": strings.Repeat("- ", 70) + "x\n",
	} {
		if err := checkDepth([]byte(text), "f.yaml"); err == nil || !strings.Contains(err.Error(), "nesting") {
			t.Errorf("%s: error %v", name, err)
		}
	}
	p := filepath.Join(t.TempDir(), "big.yaml")
	os.WriteFile(p, []byte("a: "+strings.Repeat("x", MaxYAMLBytes)+"\n"), 0o644)
	if _, err := ReadYAML(p); err == nil || !strings.Contains(err.Error(), "is over the limit of 16 MB") {
		t.Errorf("big: error %v", err)
	}
}
